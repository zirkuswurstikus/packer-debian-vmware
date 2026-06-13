package fbui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/config"
	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/signer"
)

// Options controls the on-screen UI.
type Options struct {
	FBDevice      string      // default /dev/fb0
	TouchDevice   string      // empty = auto-detect
	Calibration   Calibration // touch orientation tuning
	ManageXochitl bool        // stop/start xochitl around the UI
}

var (
	colBG       = color.RGBA{255, 255, 255, 255}
	colFG       = color.RGBA{0, 0, 0, 255}
	colSelect   = color.RGBA{200, 200, 200, 255}
	colButton   = color.RGBA{0, 0, 0, 255}
	colButtonFG = color.RGBA{255, 255, 255, 255}
	colDisabled = color.RGBA{150, 150, 150, 255}
)

type button struct {
	rect    image.Rectangle
	label   string
	enabled bool
}

func (b button) hit(x, y int) bool {
	return b.enabled && x >= b.rect.Min.X && x < b.rect.Max.X && y >= b.rect.Min.Y && y < b.rect.Max.Y
}

// Run launches the full-screen signing UI. It blocks until the user quits.
func Run(cfg *config.Config, opt Options) error {
	if opt.FBDevice == "" {
		opt.FBDevice = "/dev/fb0"
	}
	if opt.TouchDevice == "" {
		dev, err := DetectTouchDevice()
		if err != nil {
			return err
		}
		opt.TouchDevice = dev
	}

	// Unlock the signing identity up front so a tap on SIGN is instant and we
	// fail early on a bad password.
	id, err := signer.LoadIdentity(cfg.PKCS12Path, cfg.PKCS12Password)
	if err != nil {
		return err
	}

	if opt.ManageXochitl {
		stopXochitl()
		defer startXochitl()
	}

	fb, err := OpenFramebuffer(opt.FBDevice)
	if err != nil {
		return err
	}
	defer fb.Close()

	touch, err := OpenTouch(opt.TouchDevice, fb.Width, fb.Height, opt.Calibration)
	if err != nil {
		return err
	}
	defer touch.Close()

	app := &uiApp{
		cfg:    cfg,
		id:     id,
		fb:     fb,
		canvas: image.NewRGBA(image.Rect(0, 0, fb.Width, fb.Height)),
		status: "Select a PDF, then tap SIGN.",
	}
	app.loadFiles()
	app.layout()
	app.redraw()

	ch := make(chan Touch, 64)
	go touch.Events(ch)
	for ev := range ch {
		if ev.Kind != TouchUp {
			continue
		}
		if app.handleTap(ev.X, ev.Y) {
			return nil // quit requested
		}
	}
	return nil
}

type uiApp struct {
	cfg    *config.Config
	id     *signer.Identity
	fb     *Framebuffer
	canvas *image.RGBA

	files    []string
	selected int
	status   string

	rowH     int
	listTop  int
	signBtn  button
	quitBtn  button
	rowRects []image.Rectangle
}

func (a *uiApp) loadFiles() {
	matches, _ := filepath.Glob(filepath.Join(a.cfg.InputDir, "*.pdf"))
	sort.Strings(matches)
	a.files = matches
	a.selected = -1
	if len(a.files) > 0 {
		a.selected = 0
	}
}

func (a *uiApp) layout() {
	w, h := a.fb.Width, a.fb.Height
	a.rowH = h / 18
	a.listTop = a.rowH * 2 // below the header
	btnH := a.rowH * 2
	margin := w / 20
	// SIGN button (left) and QUIT button (right) along the bottom.
	a.signBtn = button{
		rect:    image.Rect(margin, h-btnH-margin, w/2-margin/2, h-margin),
		label:   "SIGN",
		enabled: a.selected >= 0,
	}
	a.quitBtn = button{
		rect:    image.Rect(w/2+margin/2, h-btnH-margin, w-margin, h-margin),
		label:   "QUIT",
		enabled: true,
	}
}

func (a *uiApp) handleTap(x, y int) (quit bool) {
	switch {
	case a.quitBtn.hit(x, y):
		return true
	case a.signBtn.hit(x, y):
		a.doSign()
	default:
		for i, r := range a.rowRects {
			if x >= r.Min.X && x < r.Max.X && y >= r.Min.Y && y < r.Max.Y {
				a.selected = i
				a.signBtn.enabled = true
				a.status = "Selected: " + filepath.Base(a.files[i])
				break
			}
		}
	}
	a.redraw()
	return false
}

func (a *uiApp) doSign() {
	if a.selected < 0 || a.selected >= len(a.files) {
		a.status = "No file selected."
		return
	}
	src := a.files[a.selected]
	dst := a.cfg.OutputPath(src)
	a.status = "Signing " + filepath.Base(src) + " ..."
	a.redraw()
	if err := signer.Sign(src, dst, a.id, a.cfg); err != nil {
		a.status = "ERROR: " + err.Error()
		return
	}
	a.status = "Signed -> " + filepath.Base(dst)
}

// --- drawing ---------------------------------------------------------------

func (a *uiApp) redraw() {
	full := a.canvas.Bounds()
	draw.Draw(a.canvas, full, &image.Uniform{colBG}, image.Point{}, draw.Src)

	// Header.
	a.text(a.fb.Width/40, a.rowH, "reMarkable PDF Signer", colFG, 4)

	// File list.
	a.rowRects = a.rowRects[:0]
	if len(a.files) == 0 {
		a.text(a.fb.Width/40, a.listTop+a.rowH, "No PDFs in "+a.cfg.InputDir, colDisabled, 3)
	}
	for i, f := range a.files {
		top := a.listTop + i*a.rowH
		r := image.Rect(0, top, a.fb.Width, top+a.rowH)
		if top+a.rowH > a.signBtn.rect.Min.Y {
			break // ran out of vertical space
		}
		a.rowRects = append(a.rowRects, r)
		if i == a.selected {
			draw.Draw(a.canvas, r, &image.Uniform{colSelect}, image.Point{}, draw.Src)
		}
		a.text(a.fb.Width/40, top+a.rowH*3/4, filepath.Base(f), colFG, 3)
	}

	a.drawButton(a.signBtn)
	a.drawButton(a.quitBtn)

	// Status line just above the buttons.
	a.text(a.fb.Width/40, a.signBtn.rect.Min.Y-a.rowH/2, a.status, colFG, 2)

	a.fb.Blit(a.canvas, full)
}

func (a *uiApp) drawButton(b button) {
	bg := colButton
	if !b.enabled {
		bg = colDisabled
	}
	draw.Draw(a.canvas, b.rect, &image.Uniform{bg}, image.Point{}, draw.Src)
	// Centred label.
	tw := len(b.label) * 7 * 4
	tx := b.rect.Min.X + (b.rect.Dx()-tw)/2
	ty := b.rect.Min.Y + b.rect.Dy()/2 + 13*4/2
	a.text(tx, ty, b.label, colButtonFG, 4)
}

// text draws s with baseline at (x,y), integer-scaled by factor for e-ink
// legibility, using the built-in 7x13 bitmap font.
func (a *uiApp) text(x, y int, s string, c color.Color, factor int) {
	if factor < 1 {
		factor = 1
	}
	face := basicfont.Face7x13
	// Render into a tight temp image, then nearest-neighbour scale onto canvas.
	w := font.MeasureString(face, s).Ceil()
	if w <= 0 {
		return
	}
	h := face.Metrics().Height.Ceil() + 2
	tmp := image.NewRGBA(image.Rect(0, 0, w, h))
	d := &font.Drawer{
		Dst:  tmp,
		Src:  &image.Uniform{c},
		Face: face,
		Dot:  fixed.P(0, face.Metrics().Ascent.Ceil()),
	}
	d.DrawString(s)
	for sy := 0; sy < h; sy++ {
		for sx := 0; sx < w; sx++ {
			if _, _, _, alpha := tmp.At(sx, sy).RGBA(); alpha == 0 {
				continue
			}
			dx0 := x + sx*factor
			dy0 := y - face.Metrics().Ascent.Ceil()*factor + sy*factor
			for fy := 0; fy < factor; fy++ {
				for fx := 0; fx < factor; fx++ {
					a.canvas.Set(dx0+fx, dy0+fy, c)
				}
			}
		}
	}
}

// --- xochitl lifecycle -----------------------------------------------------

func stopXochitl() {
	run("systemctl", "stop", "xochitl")
}

func startXochitl() {
	run("systemctl", "start", "xochitl")
}

func run(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s %v: %v\n", name, args, err)
	}
}
