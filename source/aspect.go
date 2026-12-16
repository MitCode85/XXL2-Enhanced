package main

import (
	"fmt"
	"math"
)

// Minimum picture ratio. One instruction in the game stores 16:9 as a float,
// and the widescreen fix documented on PCGamingWiki is a hex edit of those four
// bytes. What the game does with the value (read from its code; see the
// technical notes) is compare it with the shape of the surface it draws on: on
// a surface narrower than the value the picture is drawn at that ratio in a
// band, with black bars above and below; on one as wide or wider the value does
// nothing. So it is the narrowest picture the game will draw. Lowering it
// removes the bars on narrower screens; raising it only adds bars. It is not an
// ultrawide fix. Here the instruction is found by signature, so the value can
// be read back whatever it has been set to. It is never changed unless the user
// selects a ratio, and the patcher suggests none.

const aspectName = "Minimum picture ratio"

// mov dword [edi+1A0h], ratio ; mov dword [edi+1A4h], 1.0
const (
	sigAspect      = "C7 87 A0 01 00 00 ?? ?? ?? ?? C7 87 A4 01 00 00 00 00 80 3F"
	offAspectValue = 6
)

// 16:9 as the game has it: 39 8E E3 3F.
const gameAspectBits = 0x3fe38e39

// A value outside this range is neither believed when read nor written.
const aspectMin, aspectMax = 0.5, 8

type aspectPreset struct {
	label string
	w, h  int
}

func (p aspectPreset) value() float32 { return float32(p.w) / float32(p.h) }

// Standard ratios, narrowest first. "21:9" is three different shapes in practice.
var aspectPresets = []aspectPreset{
	{"5:4", 5, 4}, {"4:3", 4, 3}, {"16:10", 16, 10}, {"15:9", 15, 9}, {"16:9", 16, 9},
	{"21:9 (2560 x 1080)", 64, 27}, {"21:9 (3440 x 1440)", 43, 18}, {"21:9 (3840 x 1600)", 12, 5}, {"32:9", 32, 9},
}

// The size of the primary display, set by the window at start-up; zero when unknown.
var screenW, screenH int

// near reports whether a is within the given fraction of b.
func near(a, b, fraction float32) bool {
	return math.Abs(float64(a-b)) <= float64(fraction*b)
}

// A shape that displays have and that is not offered as a value: named when met.
var otherShapes = []aspectPreset{{"3:2", 3, 2}}

// ratioText names a ratio the way people do when it is a standard one.
func ratioText(v float32) string {
	for _, list := range [][]aspectPreset{aspectPresets, otherShapes} {
		for _, p := range list {
			if near(v, p.value(), 0.001) {
				return p.label
			}
		}
	}
	return fmt.Sprintf("%.3f:1", v)
}

type aspectState struct {
	Found  bool
	Off    int     // file offset of the four-byte value
	Cur    float32 // the ratio the executable is set to
	Detail string
}

func aspectStatus(b []byte) aspectState {
	p, e := parsePE(b)
	if e != nil {
		return aspectState{Detail: "Not a readable executable."}
	}
	hits := p.find(compileSig(sigAspect))
	if len(hits) != 1 {
		return aspectState{Detail: fmt.Sprintf("Expected the aspect-ratio instruction once; found %d.", len(hits))}
	}
	off, _ := p.off(int(hits[0])+offAspectValue, 4) // inside the match, so always mapped
	cur := math.Float32frombits(u32(b, off))
	if !(cur >= aspectMin && cur <= aspectMax) {
		return aspectState{Detail: "The value in the aspect-ratio instruction is not a plausible ratio."}
	}
	return aspectState{Found: true, Off: off, Cur: cur, Detail: fmt.Sprintf("Unique instruction; value at file offset 0x%X.", off)}
}

// pending reports whether Apply would change the ratio: one is selected, it is a
// believable ratio, and it is not what the executable already has.
func (s aspectState) pending(o Options) bool {
	return s.Found && o.Aspect >= aspectMin && o.Aspect <= aspectMax && math.Float32bits(o.Aspect) != math.Float32bits(s.Cur)
}

// aspectDisplay is the text beside the selector: the value the executable
// holds. What is selected is said in the summary, not here.
func aspectDisplay(s aspectState) string {
	if !s.Found {
		return displayStatus(Fix{Status: unsupported})
	}
	return "Current: " + ratioText(s.Cur)
}

// aspectChange names the change in the installation record and in messages.
func aspectChange(from, to float32) string {
	return fmt.Sprintf("%s %s (was %s)", aspectName, ratioText(to), ratioText(from))
}

// displayRatio turns a screen size into the ratio to offer for it. A size within
// 0.1% of a standard ratio is taken to be that ratio (1366 x 768 is a 16:9
// panel; a scaled desktop can be a pixel off). Portrait and implausible sizes
// are not offered.
func displayRatio(w, h int) (float32, bool) {
	if w <= 0 || h <= 0 {
		return 0, false
	}
	r := float32(w) / float32(h)
	if r < 1.2 || r > 6 {
		return 0, false
	}
	for _, p := range aspectPresets {
		if near(r, p.value(), 0.001) {
			return p.value(), true
		}
	}
	return r, true
}

// barsLine states one fact about a display and the value the executable holds:
// that the game draws its picture in a band there. It makes the comparison the
// game makes, on the numbers and not on the names of the ratios, and is empty
// unless the display is the narrower of the two by enough for a bar of at
// least one pixel. It suggests nothing.
//
// w and h are the current mode of the primary display. That is the size of the
// game's picture only if the game draws full screen at the resolution of the
// display, which the saved settings say or do not say (p), and only if there is
// one display for it to be on. Then the sentence is the plain statement. In
// every other case (a window, a resolution chosen in the game, another monitor,
// no settings to go by) it says on what condition it holds.
func barsLine(s aspectState, w, h, monitors int, p savedPicture) string {
	if !s.Found || w <= 0 || h <= 0 {
		return ""
	}
	// What the game works out: the picture is w wide and w/value high, and half
	// of what is left of the height goes above it. On a display as wide as the
	// value or wider that is nothing, or less.
	if bar := math.Round(float64(float32(h)-float32(w)/s.Cur) * 0.5); bar < 1 {
		return ""
	}
	shape, bars := ratioText(float32(w)/float32(h)), "current minimum picture ratio of "+ratioText(s.Cur)+" results in black bars above and below the picture."
	if monitors == 1 && p.atDisplay(w, h) {
		return "Your current display is " + shape + ". The game's " + bars
	}
	which := "current"
	if monitors > 1 {
		which = "primary"
	}
	return "Your " + which + " display is " + shape + ". If the game runs full screen at that display's resolution, its " + bars
}
