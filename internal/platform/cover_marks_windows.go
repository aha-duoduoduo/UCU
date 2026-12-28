package platform

import (
	"image"
	"image/draw"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/vector"
)

// The agents' marks on the cover, drawn by UCU itself, moving as cover_art.m has them move.

// A markPath is a mark's outline as steps of 'M', 'L', 'C' and 'Z', and the box around it.
type markPath struct {
	steps      []markStep
	x, y, w, h float64
}

type markStep struct {
	op byte
	p  [3]vec
}

var markTokens = regexp.MustCompile(`[MLHVCZ]|-?[0-9.]+`)

// parseMark reads the absolute M, L, H, V, C and Z the marks are made of.
func parseMark(d string) markPath {
	var out markPath
	low, high := vec{math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1)}
	reach := func(p vec) {
		low, high = vec{min(low.x, p.x), min(low.y, p.y)}, vec{max(high.x, p.x), max(high.y, p.y)}
	}
	tokens := markTokens.FindAllString(d, -1)
	num := func() float64 {
		v, _ := strconv.ParseFloat(tokens[0], 64)
		tokens = tokens[1:]
		return v
	}
	var op byte
	var at vec
	for len(tokens) > 0 {
		if c := tokens[0][0]; c >= 'A' && c <= 'Z' {
			op, tokens = c, tokens[1:]
			if op == 'Z' {
				out.steps = append(out.steps, markStep{op: 'Z'})
				continue
			}
		}
		s := markStep{op: 'L'}
		switch op {
		case 'M', 'L':
			at = vec{num(), num()}
			s.op, op = op, 'L'
		case 'H':
			at.x = num()
		case 'V':
			at.y = num()
		case 'C':
			s = markStep{op: 'C', p: [3]vec{{num(), num()}, {num(), num()}}}
			at = vec{num(), num()}
			s.p[2] = at
		}
		if s.op != 'C' {
			s.p[0] = at
		}
		reach(at)
		out.steps = append(out.steps, s)
	}
	out.x, out.y, out.w, out.h = low.x, low.y, high.x-low.x, high.y-low.y
	return out
}

var coverMarks = sync.OnceValue(func() map[string]markPath {
	return map[string]markPath{
		"claude code": parseMark(sparkPath), "codex": parseMark(codexPath), "antigravity": parseMark(antigravityPath),
		// The mark is a cloud, the cursor line and the prompt, in this order.
		"codex cursor": parseMark("M" + strings.Split(codexPath, "M")[2]),
	}
})

// piDots are the dots of Pi's mark in the order a pen would write it.
var piDots = [][2]float64{{0, 0}, {1, 0}, {2, 0}, {2, 1}, {1, 2}, {0, 1}, {0, 2}, {0, 3}, {3, 2}, {3, 3}}

// markRoom is the side of a mark's window over the mark's own: it turns and floats, and the
// dot of one that waits for the user sits outside its corner.
const markRoom = 1.4

// drawMark draws a mark of the given size in the middle of a side by side picture, white,
// premultiplied (every channel the same), t seconds into its motion. bright is 0 to 1.
func drawMark(pix []byte, side int, size float64, m CoverAgent, t, bright float64) {
	clear(pix)
	mid := float64(side) / 2
	there := func(period float64) float64 { return 0.5 - 0.5*math.Cos(2*math.Pi*t/period) }
	mask := image.NewAlpha(image.Rect(0, 0, side, side))
	// add lays what the rasterizer holds over the picture.
	add := func(r *vector.Rasterizer, alpha float64) {
		clear(mask.Pix)
		r.DrawOp = draw.Src
		r.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
		for i, c := range mask.Pix {
			if c != 0 {
				v := int(math.Round(float64(c) * alpha))
				for j := range 4 {
					pix[i*4+j] = byte(min(int(pix[i*4+j])+v, 255)) // edges that meet add up to no seam
				}
			}
		}
	}
	fill := func(p, fit markPath, turn, zoom, dy, alpha float64) {
		k := size / max(fit.w, fit.h) * zoom
		sin, cos := math.Sincos(turn)
		at := func(v vec) (float32, float32) {
			x, y := (v.x-fit.x-fit.w/2)*k, (v.y-fit.y-fit.h/2)*k
			return float32(mid + x*cos - y*sin), float32(mid + dy + x*sin + y*cos)
		}
		r := vector.NewRasterizer(side, side)
		for _, s := range p.steps {
			ax, ay := at(s.p[0])
			switch s.op {
			case 'M':
				r.MoveTo(ax, ay)
			case 'L':
				r.LineTo(ax, ay)
			case 'C':
				bx, by := at(s.p[1])
				cx, cy := at(s.p[2])
				r.CubeTo(ax, ay, bx, by, cx, cy)
			case 'Z':
				r.ClosePath()
			}
		}
		add(r, alpha)
	}
	oval := func(cx, cy, radius, alpha float64) {
		const k = 0.5523
		r := vector.NewRasterizer(side, side)
		f := func(x, y float64) (float32, float32) { return float32(cx + x*radius), float32(cy + y*radius) }
		x, y := f(1, 0)
		r.MoveTo(x, y)
		for _, q := range [][6]float64{{1, k, k, 1, 0, 1}, {-k, 1, -1, k, -1, 0}, {-1, -k, -k, -1, 0, -1}, {k, -1, 1, -k, 1, 0}} {
			ax, ay := f(q[0], q[1])
			bx, by := f(q[2], q[3])
			cx, cy := f(q[4], q[5])
			r.CubeTo(ax, ay, bx, by, cx, cy)
		}
		r.ClosePath()
		add(r, alpha)
	}
	shape := coverMarks()[m.Name]
	switch m.Name {
	case "claude code":
		zoom := 1.0
		if m.Working {
			zoom = 0.96 + 0.06*there(3)
		}
		fill(shape, shape, 2*math.Pi*t/36, zoom, 0, bright)
	case "codex":
		fill(shape, shape, 0, 1, 0, bright)
		if m.Working {
			fill(coverMarks()["codex cursor"], shape, 0, 1, 0, bright*clamp((0.5-math.Cos(2*math.Pi*t/1.5))*4, 0, 1))
		}
	case "antigravity":
		dy := 0.0
		if m.Working {
			dy = -0.05 * size * there(3)
		}
		fill(shape, shape, 0, 1, dy, bright)
	case "pi":
		cell := size * 0.86 / 4
		for i, d := range piDots {
			a := bright
			if m.Working {
				since := math.Mod(t/3*10-float64(i)+100*10, 10)
				a *= 0.55 + 0.45*max(0, 1-since/5)
			}
			half, round := cell*0.41, cell*0.18
			x, y := mid-size*0.43+(d[0]+0.5)*cell, mid-size*0.43+(d[1]+0.5)*cell
			r := vector.NewRasterizer(side, side)
			f := func(dx, dy float64) (float32, float32) { return float32(x + dx), float32(y + dy) }
			ax, ay := f(half-round, -half)
			r.MoveTo(ax, ay)
			for _, q := range [][6]float64{ // each corner, then the side to the next
				{half, -half, half, -half + round, half, half - round},
				{half, half, half - round, half, -half + round, half},
				{-half, half, -half, half - round, -half, -half + round},
				{-half, -half, -half + round, -half, half - round, -half},
			} {
				bx, by := f(q[0], q[1])
				cx, cy := f(q[2], q[3])
				r.QuadTo(bx, by, cx, cy)
				cx, cy = f(q[4], q[5])
				r.LineTo(cx, cy)
			}
			r.ClosePath()
			add(r, a)
		}
	}
	if m.Asking {
		oval(mid+size*0.545, mid-size*0.555, size*0.065, 1)
	}
}
