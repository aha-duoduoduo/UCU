package platform

import (
	"math"
	"sync/atomic"
	"time"
	"unsafe"
)

// What the cover shows on Windows: small layered windows over the black one, one for the
// clock and one for each mark, so that a frame redraws no more than a mark.

const coverFrameMS = 33

var coverShown struct { // of the cover's thread
	clock *coverPiece
	marks map[string]*coverPiece
}

// coverWanted is the picture last asked for.
var coverWanted atomic.Pointer[coverPicture]

// coverPiece is one of these windows and its drawing surface.
type coverPiece struct {
	h       hwnd
	x, y    int32
	w, side int32 // its width, and its height
	dib, dc uintptr
	bits    []byte // of the surface
	pix     []byte // what is drawn: greys, over black

	mark      coverMark
	bright, t float64
	last      time.Time
}

// CoverDraw shows the time and the agents on the cover.
func CoverDraw(agents []CoverAgent, now time.Time) {
	screens, err := Screens()
	if err != nil {
		return
	}
	s := screens[0]
	unit := s
	unit.Scale = 1 // lengths are in pixels here
	p := layCover(unit, agents, now)
	for i := range p.Dots {
		p.Dots[i].X, p.Dots[i].Y = p.Dots[i].X+s.X, p.Dots[i].Y+s.Y
	}
	for i := range p.Marks {
		p.Marks[i].X, p.Marks[i].Y = p.Marks[i].X+s.X, p.Marks[i].Y+s.Y
	}
	coverWanted.Store(&p)
	if h := coverState.window.Load(); h != 0 {
		procPostMessageW.Call(h, wmCoverDraw, 0, 0)
	}
}

func newCoverPiece(x, y, w, side int32) *coverPiece {
	p := &coverPiece{x: x, y: y, w: w, side: side}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	bi := bitmapInfoHeader{width: w, height: -side, planes: 1, bits: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	p.dib, _, _ = procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if p.dib == 0 || bits == nil {
		return nil
	}
	p.dc, _, _ = procCreateCompatibleDC.Call(screen)
	procSelectObject.Call(p.dc, p.dib)
	p.bits = unsafe.Slice((*byte)(bits), int(w)*int(side)*4)
	p.pix = make([]byte, len(p.bits))
	h, _, _ := procCreateWindowExW.Call(wsExLayered|wsExTransparent|wsExNoActivate|wsExToolWindow|wsExTopmost,
		uintptr(unsafe.Pointer(coverClass)), 0, wsPopup, uintptr(x), uintptr(y), uintptr(w), uintptr(side), 0, 0, 0, 0)
	procSetWindowDisplayAffinity.Call(h, coverAffinity)
	p.h = hwnd(h)
	return p
}

func (p *coverPiece) close() {
	procDestroyWindow.Call(uintptr(p.h))
	procDeleteDC.Call(p.dc)
	procDeleteObject.Call(p.dib)
}

func (p *coverPiece) put() {
	procGdiFlush.Call()
	for i := 0; i < len(p.pix); i += 4 {
		p.bits[i], p.bits[i+1], p.bits[i+2], p.bits[i+3] = 255, keyed(p.pix[i]), 255, 255
	}
	at, size, from := point{p.x, p.y}, point{p.w, p.side}, point{}
	blend := uint32(255)<<16 | uint32(acSrcAlpha)<<24
	procUpdateLayeredWindow.Call(uintptr(p.h), 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&size)),
		p.dc, uintptr(unsafe.Pointer(&from)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	procShowWindow.Call(uintptr(p.h), swShowNoActivate)
}

// coverRedraw shows the picture last asked for.
func coverRedraw() {
	want := coverWanted.Load()
	if want == nil || len(want.Dots) == 0 {
		return
	}
	left, top, right, bottom := math.Inf(1), math.Inf(1), 0.0, 0.0
	for i, d := range want.Dots {
		if i == 0 {
			right, bottom = d.X, d.Y
		}
		left, top, right, bottom = min(left, d.X), min(top, d.Y), max(right, d.X+d.S), max(bottom, d.Y+d.S)
	}
	x, y, w, h := int32(left), int32(top), int32(right-left), int32(bottom-top)
	if c := coverShown.clock; c == nil || c.x != x || c.y != y || c.w != w || c.side != h {
		was := c
		coverShown.clock = newCoverPiece(x, y, w, h)
		if was != nil {
			defer was.close() // after the new one shows
		}
	}
	if c := coverShown.clock; c != nil {
		clear(c.pix)
		for _, d := range want.Dots {
			v := byte(math.Round(d.A * 255))
			for j := int32(d.Y) - y; j < int32(d.Y+d.S)-y; j++ {
				for i := int32(d.X) - x; i < int32(d.X+d.S)-x; i++ {
					k := (int(j)*int(w) + int(i)) * 4
					c.pix[k], c.pix[k+1], c.pix[k+2], c.pix[k+3] = v, v, v, v
				}
			}
		}
		c.put()
	}
	marks := map[string]*coverPiece{}
	for _, m := range want.Marks {
		side := int32(math.Ceil(m.S * markRoom))
		x, y := int32(math.Round(m.X))-side/2, int32(math.Round(m.Y))-side/2
		p := coverShown.marks[m.Name]
		if p == nil || p.side != side {
			if p != nil {
				p.close()
			}
			if p = newCoverPiece(x, y, side, side); p == nil {
				continue
			}
			p.last = time.Now()
		}
		p.x, p.y, p.mark = x, y, m
		marks[m.Name] = p
	}
	for name, p := range coverShown.marks {
		if marks[name] == nil {
			p.close()
		}
	}
	coverShown.marks = marks
	coverFrame()
	procSetTimer.Call(coverState.window.Load(), coverFrameTimer, coverFrameMS, 0)
}

// coverFrame draws the marks a frame further, and stops the timer once all of them rest.
func coverFrame() {
	now, moving := time.Now(), false
	for _, p := range coverShown.marks {
		dt := now.Sub(p.last).Seconds()
		p.last = now
		target := 0.3
		if p.mark.Working {
			target = 1
			p.t += dt // it stops, and goes on, where it is
		}
		if step := dt / 0.6; math.Abs(target-p.bright) <= step {
			p.bright = target
		} else {
			p.bright += math.Copysign(step, target-p.bright)
			moving = true
		}
		moving = moving || p.mark.Working
		drawMark(p.pix, int(p.side), p.mark.S, p.mark.CoverAgent, p.t, p.bright)
		p.put()
	}
	if !moving {
		procKillTimer.Call(coverState.window.Load(), coverFrameTimer)
	}
}

// coverDrawings are the windows of the clock and the marks.
func coverDrawings() []hwnd {
	var out []hwnd
	if coverShown.clock != nil {
		out = append(out, coverShown.clock.h)
	}
	for _, p := range coverShown.marks {
		out = append(out, p.h)
	}
	return out
}

func coverUndraw() {
	if coverShown.clock != nil {
		coverShown.clock.close()
	}
	for _, p := range coverShown.marks {
		p.close()
	}
	coverShown.clock, coverShown.marks = nil, nil
	coverWanted.Store(nil)
}
