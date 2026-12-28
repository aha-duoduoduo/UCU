package platform

import (
	"math"
	"strings"
	"time"
)

// What the cover shows on the main display, the others staying black: at the lower left the
// time, weekday and date in dots, at the lower right the marks of the agents. Both systems
// draw this layout. Lengths are of the display's own units, from its upper left corner.

type coverPicture struct {
	Dots  []coverDot  `json:"dots"`
	Marks []coverMark `json:"marks"`
}

type coverDot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	S float64 `json:"s"`
	A float64 `json:"a"` // brightness, 0 to 1
}

type coverMark struct {
	CoverAgent
	X float64 `json:"x"` // of its center
	Y float64 `json:"y"`
	S float64 `json:"s"`
}

func layCover(s Screen, agents []CoverAgent, now time.Time) coverPicture {
	unit := min(s.W, s.H) / 1080
	// A row of dots starts and steps on whole pixels, or some dots come out blurred.
	px := func(v float64) float64 { return math.Round(v*unit*s.Scale) / s.Scale }
	margin := px(72)
	p := coverPicture{Marks: []coverMark{}} // never null in JSON
	line := func(text string, bottom, pitch, bright float64) (top float64) {
		x := margin
		top = bottom - 7*pitch
		size := math.Max(math.Round(pitch*0.6*s.Scale), 1) / s.Scale
		for _, c := range text {
			rows := strings.Fields(coverFont[c])
			for j, row := range rows {
				for i, on := range row {
					if on == '1' {
						p.Dots = append(p.Dots, coverDot{X: x + float64(i)*pitch, Y: top + float64(j)*pitch, S: size, A: bright})
					}
				}
			}
			if len(rows) > 0 {
				x += float64(len(rows[0])+1) * pitch
			} else {
				x += 3 * pitch
			}
		}
		return top
	}
	big, small, least := px(15), px(7), px(4)
	top := line(strings.ToUpper(now.Format("2 Jan")), s.H-margin, least, 0.35)
	top = line(strings.ToUpper(now.Weekday().String()), top-px(26), small, 0.6)
	line(now.Format("15:04"), top-px(44), big, 1)

	size, gap := px(76), px(40)
	x := s.W - margin - size/2 - float64(len(agents)-1)*(size+gap)
	for _, a := range agents {
		p.Marks = append(p.Marks, coverMark{CoverAgent: a, X: x, Y: s.H - margin - size/2, S: size})
		x += size + gap
	}
	return p
}

// coverFont has the letters of the weekdays and months, the digits and the colon, seven
// rows each, after the clock the user gave as the model.
var coverFont = map[rune]string{
	'0': "01110 10001 10001 10001 10001 10001 01110", '1': "010 110 010 010 010 010 111", '2': "01110 10001 00001 00010 00100 01000 11111",
	'3': "01110 10001 00001 00110 00001 10001 01110", '4': "00010 00110 01010 10010 11111 00010 00010", '5': "11111 10000 11110 00001 00001 10001 01110",
	'6': "01110 10000 10000 11110 10001 10001 01110", '7': "11111 00001 00010 00100 01000 01000 01000", '8': "01110 10001 10001 01110 10001 10001 01110",
	'9': "01110 10001 10001 01111 00001 00001 01110", ':': "0 0 0 1 0 0 0",
	'A': "01110 10001 10001 11111 10001 10001 10001", 'B': "11110 10001 10001 11110 10001 10001 11110", 'C': "01110 10001 10000 10000 10000 10001 01110",
	'D': "11110 10001 10001 10001 10001 10001 11110", 'E': "11111 10000 10000 11110 10000 10000 11111", 'F': "11111 10000 10000 11110 10000 10000 10000",
	'G': "01110 10001 10000 10111 10001 10001 01110", 'H': "10001 10001 10001 11111 10001 10001 10001", 'I': "111 010 010 010 010 010 111",
	'J': "00111 00010 00010 00010 00010 10010 01100", 'L': "10000 10000 10000 10000 10000 10000 11111", 'M': "10001 11011 10101 10101 10001 10001 10001",
	'N': "10001 11001 10101 10011 10001 10001 10001", 'O': "01110 10001 10001 10001 10001 10001 01110", 'P': "11110 10001 10001 11110 10000 10000 10000",
	'R': "11110 10001 10001 11110 10100 10010 10001", 'S': "01111 10000 10000 01110 00001 00001 11110", 'T': "11111 00100 00100 00100 00100 00100 00100",
	'U': "10001 10001 10001 10001 10001 10001 01110", 'V': "10001 10001 10001 10001 01010 01010 00100", 'W': "10001 10001 10001 10101 10101 11011 10001",
	'Y': "10001 10001 01010 00100 00100 00100 00100",
}
