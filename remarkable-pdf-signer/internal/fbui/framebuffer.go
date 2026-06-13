// Package fbui implements the on-screen ("dedicated button") UI for the
// reMarkable Paper Pro: it draws to the EPDC framebuffer and reads touch
// input via evdev.
//
// CALIBRATION NOTE
// ----------------
// The Paper Pro ("ferrari", i.MX8 class) uses a newer, only partially
// documented color e-ink stack. Screen geometry is read at runtime from
// sysfs (robust), but the EPDC refresh ioctl number and struct layout, and
// the touch-panel coordinate mapping, can differ between firmware versions.
// Everything that may need per-device tuning is collected in this file and in
// input.go and marked "CALIBRATE". Run scripts/probe-device.sh on the device
// and feed the output back to lock these constants down.
package fbui

import (
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Framebuffer is an mmap'd view of /dev/fb0 plus the EPDC refresh path.
type Framebuffer struct {
	fd     int
	mem    []byte
	Width  int
	Height int
	Bpp    int // bits per pixel (16 or 32)
	Stride int // bytes per row

	// refreshIoctl is the ioctl request number that worked for this device;
	// 0 means "not yet determined / unavailable".
	refreshIoctl uintptr
}

// OpenFramebuffer opens dev (e.g. /dev/fb0), reading geometry from sysfs.
func OpenFramebuffer(dev string) (*Framebuffer, error) {
	node := strings.TrimPrefix(dev, "/dev/") // e.g. "fb0"
	w, h, err := readVirtualSize(node)
	if err != nil {
		return nil, err
	}
	bpp := readIntFile(sysfsPath(node, "bits_per_pixel"), 16)
	stride := readIntFile(sysfsPath(node, "stride"), w*bpp/8)

	fd, err := unix.Open(dev, unix.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dev, err)
	}
	size := stride * h
	mem, err := unix.Mmap(fd, 0, size, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("mmap %s (%d bytes): %w", dev, size, err)
	}
	return &Framebuffer{fd: fd, mem: mem, Width: w, Height: h, Bpp: bpp, Stride: stride}, nil
}

// Close unmaps and closes the framebuffer.
func (f *Framebuffer) Close() error {
	if f.mem != nil {
		unix.Munmap(f.mem)
		f.mem = nil
	}
	return unix.Close(f.fd)
}

// Blit copies the given RGBA canvas into the framebuffer, converting to the
// device pixel format, then asks the EPDC to refresh the affected region.
func (f *Framebuffer) Blit(canvas *image.RGBA, r image.Rectangle) {
	r = r.Intersect(image.Rect(0, 0, f.Width, f.Height))
	if r.Empty() {
		return
	}
	switch f.Bpp {
	case 32:
		f.blit32(canvas, r)
	default: // 16-bit RGB565 is the common e-ink case
		f.blit16(canvas, r)
	}
	f.Refresh(r)
}

func (f *Framebuffer) blit16(canvas *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := y * f.Stride
		for x := r.Min.X; x < r.Max.X; x++ {
			c := canvas.RGBAAt(x, y)
			v := uint16(c.R>>3)<<11 | uint16(c.G>>2)<<5 | uint16(c.B>>3)
			off := row + x*2
			f.mem[off] = byte(v)
			f.mem[off+1] = byte(v >> 8)
		}
	}
}

func (f *Framebuffer) blit32(canvas *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := y * f.Stride
		for x := r.Min.X; x < r.Max.X; x++ {
			c := canvas.RGBAAt(x, y)
			off := row + x*4
			// Assume BGRA/XRGB little-endian, the usual i.MX layout.
			f.mem[off+0] = c.B
			f.mem[off+1] = c.G
			f.mem[off+2] = c.R
			f.mem[off+3] = 0xFF
		}
	}
}

// --- EPDC refresh ----------------------------------------------------------

type mxcfbRect struct{ Top, Left, Width, Height uint32 }

// mxcfbUpdateData mirrors the i.MX EPDC struct mxcfb_update_data as used by the
// reMarkable kernels. CALIBRATE: the trailing alt_buffer_data is omitted; if a
// future firmware requires it, extend this struct.
type mxcfbUpdateData struct {
	UpdateRegion mxcfbRect
	WaveformMode uint32
	UpdateMode   uint32
	UpdateMarker uint32
	Temp         int32
	Flags        uint32
	DitherMode   int32
	QuantBit     int32
	// alt_buffer_data intentionally omitted (Flags must not request it).
}

const (
	waveformModeAuto = 257 // WAVEFORM_MODE_AUTO on reMarkable kernels
	updateModeFull   = 1   // UPDATE_MODE_FULL
	tempUseAmbient   = 0x1000
)

// CALIBRATE: candidate ioctl request numbers for MXCFB_SEND_UPDATE.
//   - 0x4048462e is the reMarkable-prefixed value (REMARKABLE_PREFIX | 0x2e).
//   - the second is the generic _IOW('F', 0x2e, sizeof(mxcfbUpdateData)).
var sendUpdateCandidates = []uintptr{
	0x4048462e,
	iow('F', 0x2e, unsafe.Sizeof(mxcfbUpdateData{})),
}

var updateMarker uint32

// Refresh asks the panel to redraw region r. It is best-effort: on devices
// where the ioctl differs or is unavailable, it fails silently and relies on
// any automatic refresh. The first ioctl that succeeds is remembered.
func (f *Framebuffer) Refresh(r image.Rectangle) {
	updateMarker++
	data := mxcfbUpdateData{
		UpdateRegion: mxcfbRect{
			Top:    uint32(r.Min.Y),
			Left:   uint32(r.Min.X),
			Width:  uint32(r.Dx()),
			Height: uint32(r.Dy()),
		},
		WaveformMode: waveformModeAuto,
		UpdateMode:   updateModeFull,
		UpdateMarker: updateMarker,
		Temp:         tempUseAmbient,
	}
	if f.refreshIoctl != 0 {
		ioctl(f.fd, f.refreshIoctl, unsafe.Pointer(&data))
		return
	}
	for _, req := range sendUpdateCandidates {
		if ioctl(f.fd, req, unsafe.Pointer(&data)) == nil {
			f.refreshIoctl = req
			return
		}
	}
}

// --- helpers ---------------------------------------------------------------

func sysfsPath(node, attr string) string {
	return "/sys/class/graphics/" + node + "/" + attr
}

func readVirtualSize(node string) (int, int, error) {
	b, err := os.ReadFile(sysfsPath(node, "virtual_size"))
	if err != nil {
		return 0, 0, fmt.Errorf("reading screen size: %w", err)
	}
	parts := strings.Split(strings.TrimSpace(string(b)), ",")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("unexpected virtual_size %q", string(b))
	}
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	if w == 0 || h == 0 {
		return 0, 0, fmt.Errorf("invalid virtual_size %q", string(b))
	}
	return w, h, nil
}

func readIntFile(path string, def int) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n == 0 {
		return def
	}
	return n
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

// iow encodes a Linux _IOW(type, nr, size) ioctl request number.
func iow(typ, nr uintptr, size uintptr) uintptr {
	const (
		iocWrite  = 1
		nrbits    = 8
		typebits  = 8
		sizebits  = 14
		nrshift   = 0
		typeshift = nrshift + nrbits
		sizeshift = typeshift + typebits
		dirshift  = sizeshift + sizebits
	)
	return (iocWrite << dirshift) | (typ << typeshift) | (nr << nrshift) | (size << sizeshift)
}
