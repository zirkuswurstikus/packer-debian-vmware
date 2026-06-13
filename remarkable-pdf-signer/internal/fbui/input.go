package fbui

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

// evdev event type/codes we care about.
const (
	evSyn = 0x00
	evAbs = 0x03

	synReport = 0x00

	absMTSlot       = 0x2f
	absMTPositionX  = 0x35
	absMTPositionY  = 0x36
	absMTTrackingID = 0x39
)

// TouchKind classifies a touch event.
type TouchKind int

const (
	TouchDown TouchKind = iota
	TouchMove
	TouchUp
)

// Touch is a single finger event already mapped to screen coordinates.
type Touch struct {
	Kind TouchKind
	X, Y int
}

// Calibration maps raw touch-panel coordinates to screen pixels. Min/Max are
// auto-filled from the kernel's ABS axis info; the orientation flags usually
// need per-device tuning (CALIBRATE).
type Calibration struct {
	MinX, MaxX int
	MinY, MaxY int
	SwapXY     bool
	InvertX    bool
	InvertY    bool
}

// TouchReader reads multitouch (type B) events from an evdev device.
type TouchReader struct {
	f                *os.File
	screenW, screenH int
	cal              Calibration

	curX, curY int
	tracking   int
	down       bool
}

// touchNameHints are substrings that identify the capacitive touch panel as
// opposed to the Wacom pen digitizer. CALIBRATE: extend if probe shows a
// different panel name.
var touchNameHints = []string{"touch", "multitouch", "cyttsp", "ft5", "goodix", "mt"}

// DetectTouchDevice scans /dev/input for the capacitive touchscreen and
// returns its device path.
func DetectTouchDevice() (string, error) {
	nodes, _ := filepath.Glob("/dev/input/event*")
	var seen []string
	for _, dev := range nodes {
		name := inputDeviceName(dev)
		seen = append(seen, fmt.Sprintf("%s (%s)", dev, name))
		lname := strings.ToLower(name)
		for _, h := range touchNameHints {
			if strings.Contains(lname, h) {
				return dev, nil
			}
		}
	}
	return "", fmt.Errorf("no touch device matched; candidates: %s", strings.Join(seen, ", "))
}

func inputDeviceName(dev string) string {
	node := filepath.Base(dev)
	b, err := os.ReadFile("/sys/class/input/" + node + "/device/name")
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

// OpenTouch opens dev and queries its axis ranges. screenW/H are the display
// dimensions used for coordinate mapping.
func OpenTouch(dev string, screenW, screenH int, cal Calibration) (*TouchReader, error) {
	f, err := os.Open(dev)
	if err != nil {
		return nil, fmt.Errorf("open touch %s: %w", dev, err)
	}
	if cal.MaxX == 0 {
		if info, err := absInfo(f, absMTPositionX); err == nil {
			cal.MinX, cal.MaxX = int(info.minimum), int(info.maximum)
		}
	}
	if cal.MaxY == 0 {
		if info, err := absInfo(f, absMTPositionY); err == nil {
			cal.MinY, cal.MaxY = int(info.minimum), int(info.maximum)
		}
	}
	if cal.MaxX == 0 {
		cal.MaxX = screenW
	}
	if cal.MaxY == 0 {
		cal.MaxY = screenH
	}
	return &TouchReader{f: f, screenW: screenW, screenH: screenH, cal: cal, tracking: -1}, nil
}

// Close closes the touch device.
func (t *TouchReader) Close() error { return t.f.Close() }

// Events streams mapped touch events to ch until the device is closed or an
// error occurs. It is meant to run in its own goroutine.
func (t *TouchReader) Events(ch chan<- Touch) error {
	// struct input_event on 64-bit: 16-byte timeval + u16 type + u16 code + s32 value.
	const evSize = 24
	buf := make([]byte, evSize*64)
	for {
		n, err := t.f.Read(buf)
		if err != nil {
			return err
		}
		for off := 0; off+evSize <= n; off += evSize {
			rec := buf[off : off+evSize]
			etype := binary.LittleEndian.Uint16(rec[16:18])
			code := binary.LittleEndian.Uint16(rec[18:20])
			value := int32(binary.LittleEndian.Uint32(rec[20:24]))
			t.handle(etype, code, value, ch)
		}
	}
}

func (t *TouchReader) handle(etype, code uint16, value int32, ch chan<- Touch) {
	switch etype {
	case evAbs:
		switch code {
		case absMTTrackingID:
			if value == -1 {
				if t.down {
					t.down = false
					ch <- Touch{Kind: TouchUp, X: t.mapX(), Y: t.mapY()}
				}
			} else {
				t.tracking = int(value)
			}
		case absMTPositionX:
			t.curX = int(value)
		case absMTPositionY:
			t.curY = int(value)
		case absMTSlot:
			// Single-finger UI: ignore additional slots.
		}
	case evSyn:
		if code == synReport {
			if !t.down && t.tracking >= 0 {
				t.down = true
				ch <- Touch{Kind: TouchDown, X: t.mapX(), Y: t.mapY()}
			} else if t.down {
				ch <- Touch{Kind: TouchMove, X: t.mapX(), Y: t.mapY()}
			}
		}
	}
}

func (t *TouchReader) mapX() int {
	raw, mn, mx := t.curX, t.cal.MinX, t.cal.MaxX
	if t.cal.SwapXY {
		raw, mn, mx = t.curY, t.cal.MinY, t.cal.MaxY
	}
	v := scale(raw, mn, mx, t.screenW)
	if t.cal.InvertX {
		v = t.screenW - 1 - v
	}
	return v
}

func (t *TouchReader) mapY() int {
	raw, mn, mx := t.curY, t.cal.MinY, t.cal.MaxY
	if t.cal.SwapXY {
		raw, mn, mx = t.curX, t.cal.MinX, t.cal.MaxX
	}
	v := scale(raw, mn, mx, t.screenH)
	if t.cal.InvertY {
		v = t.screenH - 1 - v
	}
	return v
}

func scale(raw, mn, mx, size int) int {
	if mx <= mn {
		return raw
	}
	if raw < mn {
		raw = mn
	}
	if raw > mx {
		raw = mx
	}
	return (raw - mn) * (size - 1) / (mx - mn)
}

// --- input_absinfo ioctl ---------------------------------------------------

type inputAbsinfo struct {
	value, minimum, maximum, fuzz, flat, resolution int32
}

func absInfo(f *os.File, axis uintptr) (inputAbsinfo, error) {
	var info inputAbsinfo
	req := ior('E', 0x40+axis, unsafe.Sizeof(info)) // EVIOCGABS(axis)
	if err := ioctl(int(f.Fd()), req, unsafe.Pointer(&info)); err != nil {
		return info, err
	}
	return info, nil
}

func ior(typ, nr, size uintptr) uintptr {
	const (
		iocRead   = 2
		nrbits    = 8
		typebits  = 8
		sizebits  = 14
		typeshift = nrbits
		sizeshift = typeshift + typebits
		dirshift  = sizeshift + sizebits
	)
	return (iocRead << dirshift) | (typ << typeshift) | nr | (size << sizeshift)
}
