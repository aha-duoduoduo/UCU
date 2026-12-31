package platform

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/image/draw"
)

const (
	pwRenderFullContent = 2
	srcCopy             = 0x00CC0020
	halftone            = 4
)

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xppm, yppm    int32
	clrUsed       uint32
	clrImportant  uint32
}

// CaptureWindow returns a PNG of one window, as the user sees its frame, scaled to width x
// height pixels. A covered window shows its own content: DWM's picture of it, or the
// window drawing itself where that is unavailable.
func CaptureWindow(wid uint32, width, height int) ([]byte, error) {
	img, err := windowPicture(hwnd(wid), width, height, true)
	if err != nil {
		return nil, err
	}
	return encodePNG(img)
}

func windowPicture(h hwnd, width, height int, compose bool) (*image.NRGBA, error) {
	if !h.valid() {
		return nil, errors.New("the window is gone")
	}
	if h.iconic() {
		return nil, errors.New("the window is minimized and has no picture")
	}
	if showPages(h) {
		time.Sleep(400 * time.Millisecond) // the page draws again
		compose = true
	}
	wr, fr := h.rect(), h.frame()
	ww, wh := wr.Right-wr.Left, wr.Bottom-wr.Top
	if ww <= 0 || wh <= 0 {
		return nil, errors.New("the window has no size")
	}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	crop := rect{fr.Left - wr.Left, fr.Top - wr.Top, fr.Right - wr.Left, fr.Bottom - wr.Top}
	if compose {
		if img, err := composedPicture(screen, h, ww, wh, crop, width, height); err == nil {
			return img, nil
		}
	}
	// PrintWindow ended layered windows' processes (Cua's notes), and the window hears of it.
	// A file dialog is Windows' own: WeChat's, covered since it opened, was black (2026-12-12).
	var img *image.NRGBA
	if h.exStyle()&wsExLayered == 0 && (!Quiet(h.pid()) || h.class() == dialogClass) {
		var err error
		if img, err = printedPicture(screen, h, ww, wh, crop, width, height); err != nil {
			return nil, err
		}
	}
	onTop := uncovered(h, fr) && coverState.window.Load() == 0 // behind the cover copies of the screen are black
	if img == nil && !onTop {
		return nil, errors.New("Windows has no picture of it while other windows cover it")
	}
	if (img == nil || allBlack(img)) && onTop {
		// Some windows draw nothing for PrintWindow (hardware-accelerated content); one in
		// front can be copied from the screen instead.
		src, done := memoryDC(screen, ww, wh)
		defer done()
		withoutCursors(func() {
			procBitBlt.Call(src, 0, 0, uintptr(ww), uintptr(wh), screen, uintptr(wr.Left), uintptr(wr.Top), srcCopy)
		})
		var err error
		if img, err = scaleDC(screen, src, crop, width, height); err != nil {
			return nil, err
		}
	}
	return img, nil
}

// memoryDC is a device context with a picture of that size to draw in.
func memoryDC(screen uintptr, w, h int32) (dc uintptr, done func()) {
	dc, _, _ = procCreateCompatibleDC.Call(screen)
	bmp, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	old, _, _ := procSelectObject.Call(dc, bmp)
	return dc, func() {
		procSelectObject.Call(dc, old)
		procDeleteObject.Call(bmp)
		procDeleteDC.Call(dc)
	}
}

// printedPicture is the window drawing itself, nil when it does not. One that Windows scales
// up draws in its own, smaller units: a message box of Phone Dialer came in the top left
// quarter of a black picture, and a point taken from it was wrong (200%, 2026-12-14).
func printedPicture(screen uintptr, h hwnd, ww, wh int32, crop rect, width, height int) (*image.NRGBA, error) {
	src, done := memoryDC(screen, ww, wh)
	defer done()
	if r, _, _ := procPrintWindow.Call(uintptr(h), src, pwRenderFullContent); r == 0 {
		return nil, nil
	}
	if width <= 0 || height <= 0 {
		width, height = int(crop.Right-crop.Left), int(crop.Bottom-crop.Top)
	}
	if dpi, _, _ := procGetDpiForWindow.Call(uintptr(h)); dpi != 0 {
		own := float64(dpi) / 96 / monitorScale(h)
		of := func(v int32) int32 { return int32(math.Round(float64(v) * own)) }
		crop = rect{of(crop.Left), of(crop.Top), of(crop.Right), of(crop.Bottom)}
	}
	return scaleDC(screen, src, crop, width, height)
}

// composedPicture is the window as DWM composes it (see wgcCapture), cropped to its visible
// frame when the picture includes the invisible resize borders.
func composedPicture(screen uintptr, h hwnd, ww, wh int32, crop rect, width, height int) (*image.NRGBA, error) {
	pix, w, ht, err := wgcCapture(h)
	if err != nil {
		return nil, err
	}
	if int32(w) != ww || int32(ht) != wh {
		crop = rect{0, 0, int32(w), int32(ht)}
	}
	bi := bitmapInfoHeader{width: int32(w), height: -int32(ht), planes: 1, bits: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return nil, errors.New("could not make a picture of that size")
	}
	defer procDeleteObject.Call(dib)
	copy(unsafe.Slice((*byte)(bits), len(pix)), pix)
	src, _, _ := procCreateCompatibleDC.Call(screen)
	defer procDeleteDC.Call(src)
	old, _, _ := procSelectObject.Call(src, dib)
	defer procSelectObject.Call(src, old)
	img, err := scaleDC(screen, src, crop, width, height)
	if err == nil && allBlack(img) {
		err = errors.New("the composed picture is black")
	}
	return img, err
}

// scaleDC copies part of a device context into a width x height image, with smoothing.
func scaleDC(screen, src uintptr, from rect, width, height int) (*image.NRGBA, error) {
	if width <= 0 || height <= 0 {
		width, height = int(from.Right-from.Left), int(from.Bottom-from.Top)
	}
	bi := bitmapInfoHeader{width: int32(width), height: -int32(height), planes: 1, bits: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return nil, errors.New("could not make a picture of that size")
	}
	defer procDeleteObject.Call(dib)
	dst, _, _ := procCreateCompatibleDC.Call(screen)
	defer procDeleteDC.Call(dst)
	old, _, _ := procSelectObject.Call(dst, dib)
	defer procSelectObject.Call(dst, old)
	procSetStretchBltMode.Call(dst, halftone)
	procSetBrushOrgEx.Call(dst, 0, 0, 0)
	procStretchBlt.Call(dst, 0, 0, uintptr(width), uintptr(height), src, uintptr(from.Left), uintptr(from.Top),
		uintptr(from.Right-from.Left), uintptr(from.Bottom-from.Top), srcCopy)
	procGdiFlush.Call()
	px := unsafe.Slice((*byte)(bits), width*height*4)
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(px); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = px[i+2], px[i+1], px[i], 255
	}
	return img, nil
}

func allBlack(img *image.NRGBA) bool {
	p := img.Pix
	step := max(4, len(p)/4/2000*4)
	for i := 0; i+2 < len(p); i += step {
		if p[i] > 8 || p[i+1] > 8 || p[i+2] > 8 {
			return false
		}
	}
	return true
}

// uncovered reports whether the window is the one on top at its center and corners.
func uncovered(h hwnd, f rect) bool {
	in := int32(4)
	for _, p := range []point{{(f.Left + f.Right) / 2, (f.Top + f.Bottom) / 2}, {f.Left + in, f.Top + in},
		{f.Right - in, f.Top + in}, {f.Left + in, f.Bottom - in}, {f.Right - in, f.Bottom - in}} {
		if windowAtPoint(p).root() != h.root() {
			return false
		}
	}
	return true
}

func windowAtPoint(p point) hwnd {
	r, _, _ := procWindowFromPoint.Call(uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32)
	return hwnd(r)
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// EncodeJPEG re-encodes a lossless PNG screenshot into JPEG at quality (1-100, default 85).
func EncodeJPEG(pngBytes []byte, quality int) ([]byte, error) {
	if len(pngBytes) == 0 {
		return nil, nil
	}
	if quality < 1 || quality > 100 {
		quality = 85
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CaptureDisplay returns a PNG of one display (the primary first) scaled to width x height,
// with a note about missing windows or lost transparency in a composite.
func CaptureDisplay(index, width, height int, titles func(App) bool) ([]byte, string, error) {
	screens, err := Screens()
	if err != nil {
		return nil, "", err
	}
	if index < 0 || index >= len(screens) {
		return nil, "", errors.New("no such display")
	}
	s := screens[index]
	img, note, err := screenPicture(rect{int32(s.X), int32(s.Y), int32(s.X + s.W), int32(s.Y + s.H)}, width, height, titles)
	if err != nil {
		return nil, "", err
	}
	data, err := encodePNG(img)
	return data, note, err
}

// screenPicture is part of the screen, without the cursors, scaled to width x height. Behind
// the cover, where copies of the screen are black, it is put together from the windows.
func screenPicture(r rect, width, height int, titles func(App) bool) (img *image.NRGBA, note string, err error) {
	if coverState.window.Load() == 0 {
		screen, _, _ := procGetDC.Call(0)
		defer procReleaseDC.Call(0, screen)
		withoutCursors(func() { img, err = scaleDC(screen, screen, r, width, height) })
		return img, "", err
	}
	area := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	if width <= 0 || height <= 0 {
		width, height = area.Dx(), area.Dy()
	}
	type layer struct {
		p     image.Image
		from  image.Point // where on the screen the picture's 0, 0 is
		at    image.Rectangle
		solid bool
	}
	var layers []layer // the top one first
	var issues []string
	windows := allTopWindows()
	placeTaskbars(windows)
	for _, h := range windows {
		f := h.frame()
		at := image.Rect(int(f.Left), int(f.Top), int(f.Right), int(f.Bottom))
		in := at.Intersect(area)
		if in.Empty() || !h.visible() || h.cloaked() || h.iconic() || h.class() == "SysShadow" ||
			h.exStyle()&wsExTransparent != 0 && (h.pid() == os.Getpid() || h.class() == "UCUCover") ||
			slices.ContainsFunc(layers, func(l layer) bool { return l.solid && in.In(l.at) }) {
			continue
		}
		invisible, approximate := layerTransparency(h)
		if invisible {
			continue
		}
		pid, class := h.pid(), h.class()
		report := func(problem string) {
			name := fmt.Sprintf("PID %d", pid)
			if path := processPath(pid); path != "" {
				name = fileDescription(path)
			}
			if titles != nil {
				if title := h.title(); title != "" && titles(appFor(pid, 0)) {
					name += fmt.Sprintf(" %q", title)
				}
			}
			box := in.Sub(area.Min)
			issues = append(issues, fmt.Sprintf("%s: %s (window %d, %s) @%d,%d–%d,%d", problem, name, h, class,
				box.Min.X*width/area.Dx(), box.Min.Y*height/area.Dy(),
				(box.Max.X*width-1)/area.Dx(), (box.Max.Y*height-1)/area.Dy()))
		}
		p, from, solid, err := windowLayer(h, at)
		if err != nil {
			debugf("no picture of %s for the screen: %v", class, err)
			report("missing window")
			continue
		}
		if !h.visible() {
			report("window disappeared during capture")
			continue
		}
		if p == nil {
			continue
		}
		const browserOverlay = wsExTransparent | wsExToolWindow | wsExNoRedirection
		if h.exStyle()&browserOverlay == browserOverlay && h.chromium() {
			report("browser overlay may appear black while fading")
			solid = false
		} else if approximate {
			report("transparency may be wrong")
			solid = false
		}
		layers = append(layers, layer{p, from, at, solid})
	}
	whole := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(whole, whole.Rect, image.Black, image.Point{}, draw.Src)
	for _, l := range slices.Backward(layers) {
		draw.Draw(whole, l.p.Bounds().Add(l.from.Sub(area.Min)), l.p, l.p.Bounds().Min, draw.Over)
	}
	img = image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(img, img.Rect, whole, whole.Rect, draw.Src, nil)
	return img, strings.Join(issues, "; "), nil
}

// On Windows 11 the cover strips the taskbar of its topmost status and
// puts it behind ordinary windows (2026-12-31). Keep full-screen and
// topmost windows above it, and leave auto-hidden bars in system order.
func placeTaskbars(windows []hwnd) {
	for i, bar := range windows {
		class := bar.class()
		if (class != "Shell_TrayWnd" && class != "Shell_SecondaryTrayWnd") || !bar.visible() || bar.exStyle()&wsExTopmost != 0 {
			continue
		}
		mon, _, _ := procMonitorFromWindow.Call(uintptr(bar), monitorDefaultToNearest)
		info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 || info.work == info.monitor {
			continue
		}
		screen := info.monitor
		pos := i
		for j := i - 1; j >= 0; j-- {
			h := windows[j]
			if !h.visible() || h.iconic() || h.cloaked() {
				continue
			}
			if h.exStyle()&wsExTopmost != 0 {
				break
			}
			f := h.frame()
			if f.Left <= screen.Left && f.Top <= screen.Top && f.Right >= screen.Right && f.Bottom >= screen.Bottom {
				break
			}
			pos = j
		}
		copy(windows[pos+1:i+1], windows[pos:i])
		windows[pos] = bar
	}
}

var procGetLayeredWindowAttributes = user32.NewProc("GetLayeredWindowAttributes")

func layerTransparency(h hwnd) (invisible, approximate bool) {
	if h.exStyle()&wsExLayered == 0 {
		return false, false
	}
	const alpha = 2
	var opacity byte
	var flags uint32
	if ok, _, _ := procGetLayeredWindowAttributes.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&opacity)), uintptr(unsafe.Pointer(&flags))); ok == 0 {
		return false, false
	}
	return flags&alpha != 0 && opacity == 0, flags&alpha != 0 && opacity < 255
}

// Only the icon layer needs plain PrintWindow: full content gives the icons an opaque
// black background, while plain printing loses the taskbar (Windows 11, 2026-12-31).
func desktopIcons(h hwnd, w, height int) (*image.RGBA, error) {
	bi := bitmapInfoHeader{width: int32(w), height: -int32(height), planes: 1, bits: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return nil, errors.New("could not create a bitmap for desktop icons")
	}
	defer procDeleteObject.Call(dib)
	dc, _, _ := procCreateCompatibleDC.Call(0)
	defer procDeleteDC.Call(dc)
	old, _, _ := procSelectObject.Call(dc, dib)
	defer procSelectObject.Call(dc, old)
	if ok, _, _ := procPrintWindow.Call(uintptr(h), dc, 0); ok == 0 {
		return nil, errors.New("could not draw desktop icons")
	}
	procGdiFlush.Call()
	m := image.NewRGBA(image.Rect(0, 0, w, height))
	pix := unsafe.Slice((*byte)(bits), len(m.Pix))
	for i := 0; i < len(pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = pix[i+2], pix[i+1], pix[i], pix[i+3]
	}
	return m, nil
}

// windowLayer is a window's picture, where on the screen its 0, 0 is, and whether it hides what
// is behind the window. A fully transparent layer contributes nothing and has no error.
func windowLayer(h hwnd, at image.Rectangle) (p image.Image, from image.Point, solid bool, err error) {
	if h.class() == "WorkerW" && slices.ContainsFunc(enumChildren(h), func(c hwnd) bool { return c.class() == "SHELLDLL_DefView" }) {
		icons, err := desktopIcons(h, at.Dx(), at.Dy())
		return icons, at.Min, false, err
	}
	if pix, w, ht, err := wgcCapture(h); err == nil {
		m := image.NewRGBA(image.Rect(0, 0, w, ht))
		blank, clear, invisible := true, 0, true
		for i := 0; i+3 < len(pix) && i+3 < len(m.Pix); i += 4 {
			m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = pix[i+2], pix[i+1], pix[i], pix[i+3]
			invisible = invisible && pix[i+3] == 0
			blank = blank && pix[i]|pix[i+1]|pix[i+2] == 0
			if pix[i+3] != 255 {
				clear++
			}
		}
		if invisible {
			return nil, from, false, nil
		}
		if !blank || clear > 0 {
			from, solid = at.Min, clear*100 < w*ht
			if wr := h.rect(); w == int(wr.Right-wr.Left) && ht == int(wr.Bottom-wr.Top) { // with the resize borders
				from = image.Pt(int(wr.Left), int(wr.Top))
			}
			if clear == 0 && h.exStyle()&wsExNoRedirection != 0 {
				return withoutMargins(m), from, false, nil
			}
			return m.SubImage(at.Sub(from)), from, solid, nil
		}
	}
	img, err := windowPicture(h, at.Dx(), at.Dy(), false)
	if err != nil {
		return nil, from, false, err
	}
	if h.exStyle()&wsExNoRedirection != 0 {
		return withoutMargins(img), at.Min, false, nil
	}
	return img, at.Min, true, nil
}

// withoutMargins cuts off the black rows and columns around a picture: the see-through margin
// of a notification comes as solid black (2026-12-28).
func withoutMargins(img interface {
	image.Image
	SubImage(image.Rectangle) image.Image
}) image.Image {
	b := img.Bounds()
	black := func(r image.Rectangle) bool {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); r|g|b != 0 {
					return false
				}
			}
		}
		return true
	}
	for !b.Empty() && black(image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+1)) {
		b.Min.Y++
	}
	for !b.Empty() && black(image.Rect(b.Min.X, b.Max.Y-1, b.Max.X, b.Max.Y)) {
		b.Max.Y--
	}
	for !b.Empty() && black(image.Rect(b.Min.X, b.Min.Y, b.Min.X+1, b.Max.Y)) {
		b.Min.X++
	}
	for !b.Empty() && black(image.Rect(b.Max.X-1, b.Min.Y, b.Max.X, b.Max.Y)) {
		b.Max.X--
	}
	return img.SubImage(b)
}
