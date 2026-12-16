package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Mouse settings. The injected code reads two numbers that are the player's to
// choose: the factor that turns horizontal mouse movement into camera rotation,
// whose sign is the direction of the turn, and the factor by which a notch of
// the wheel zooms further than a key press does. They are data at the end of the
// stub; no instruction changes with them.
//
// The executable is the only place they are kept. The window shows what the
// installed patch holds, and Apply writes what the window shows; there is no
// configuration file, and the installation record says nothing about them.

const mouseName = "Mouse settings"

type mouseSettings struct {
	Sensitivity float32 // camera rotation per unit of mouse movement
	Zoom        float32 // how much further the wheel zooms than a key
	Invert      bool    // turn the camera the other way
}

// What every version so far has installed, and what Reset puts in the fields.
var defaultMouse = mouseSettings{Sensitivity: 0.05, Zoom: 69}

// What the two numbers may be. A value outside these ranges is neither written
// nor believed when read: code that holds one was not written by this patcher.
// They are eight bytes among the added code, the rotation factor first; where,
// the layout says (inject.go). In the layout of versions 0.1.5 to 0.1.14 they
// are at the two offsets given here.
const (
	offMouseRotation = 0x1f0
	offMouseZoom     = 0x1f4

	sensitivityMin, sensitivityMax = 0.001, 1
	zoomMin, zoomMax               = 1, 500
)

// valid is false for a NaN as well: every comparison with one is false.
func (m mouseSettings) valid() bool {
	return m.Sensitivity >= sensitivityMin && m.Sensitivity <= sensitivityMax && m.Zoom >= zoomMin && m.Zoom <= zoomMax
}

// rotation is the first number as the stub has it. The game turns the camera
// the natural way for a negative factor.
func (m mouseSettings) rotation() float32 {
	if m.Invert {
		return m.Sensitivity
	}
	return -m.Sensitivity
}

// mouseNumbers is the settings as the code reads them: eight bytes.
func mouseNumbers(m mouseSettings) []byte {
	return append(b32(math.Float32bits(m.rotation())), b32(math.Float32bits(m.Zoom))...)
}

// mouseFromNumbers reads the settings back out of those eight bytes.
func mouseFromNumbers(b []byte) (mouseSettings, error) {
	if len(b) < 8 {
		return mouseSettings{}, fmt.Errorf("the mouse settings are not there")
	}
	r := math.Float32frombits(u32(b, 0))
	m := mouseSettings{Sensitivity: float32(math.Abs(float64(r))), Zoom: math.Float32frombits(u32(b, 4)), Invert: r > 0}
	if !m.valid() {
		return mouseSettings{}, fmt.Errorf("the mouse settings in it are not values this patcher writes")
	}
	return m, nil
}

// number writes a setting the shortest way that reads back as the same value.
func number(v float32) string { return strconv.FormatFloat(float64(v), 'f', -1, 32) }

// parseNumber reads what was typed into a field: digits with at most one
// decimal point or comma, and nothing else.
func parseNumber(s string) (float32, bool) {
	s = strings.Replace(strings.TrimSpace(s), ",", ".", 1)
	if s == "" || len(s) > 12 || strings.Count(s, ".") > 1 || strings.Trim(s, "0123456789.") != "" || strings.Trim(s, ".") == "" {
		return 0, false
	}
	v, e := strconv.ParseFloat(s, 32)
	return float32(v), e == nil
}

// mouseFromText turns the two fields and the tick box into settings, or into a
// sentence that says what is wrong with them.
func mouseFromText(sensitivity, zoom string, invert bool) (mouseSettings, string) {
	m := mouseSettings{Invert: invert}
	var ok bool
	if m.Sensitivity, ok = parseNumber(sensitivity); !ok || m.Sensitivity < sensitivityMin || m.Sensitivity > sensitivityMax {
		return mouseSettings{}, fmt.Sprintf("Mouse look sensitivity must be a number from %s to %s (default %s).", number(sensitivityMin), number(sensitivityMax), number(defaultMouse.Sensitivity))
	}
	if m.Zoom, ok = parseNumber(zoom); !ok || m.Zoom < zoomMin || m.Zoom > zoomMax {
		return mouseSettings{}, fmt.Sprintf("Wheel zoom multiplier must be a number from %s to %s (default %s).", number(zoomMin), number(zoomMax), number(defaultMouse.Zoom))
	}
	return m, ""
}

func (m mouseSettings) text() string {
	s := "sensitivity " + number(m.Sensitivity) + ", zoom multiplier " + number(m.Zoom)
	if m.Invert {
		s += ", horizontal movement inverted"
	}
	return s
}

// mouseState is what an executable says about the mouse settings.
type mouseState struct {
	Found  bool          // the native controls are installed, and are the ones this version writes
	Off    int           // file offset of the two numbers
	Cur    mouseSettings // what they hold
	Detail string
}

func mouseStatus(b []byte) mouseState {
	if _, e := parsePE(b); e != nil {
		return mouseState{Detail: "Set when mouse look is installed."}
	}
	ad, e := inspect(b)
	switch {
	case e != nil:
		return mouseState{Detail: "The mouse look code in this executable is not what this version writes."}
	case !ad.w.Mouse:
		return mouseState{Detail: "Set when mouse look is installed."}
	}
	return mouseState{Found: true, Off: ad.numbers, Cur: ad.w.M, Detail: fmt.Sprintf("Two numbers the injected code reads, at file offset 0x%X.", ad.numbers)}
}

// pending reports whether Apply would change the settings of an installed
// patch: settings have been chosen, and they are not what it holds.
func (s mouseState) pending(o Options) bool {
	return s.Found && o.Mouse.valid() && o.Mouse != s.Cur
}

// installing reports that Apply would install the native controls for this
// selection, so that the settings chosen go in with them.
func installingNative(fs []Fix, o Options) bool {
	return len(fs) > rowNative && fs[rowNative].Status == ready && o.Native
}

// mouseEditable reports whether the fields mean anything: the native controls
// are installed, or are about to be.
func mouseEditable(s mouseState, fs []Fix, o Options) bool {
	return s.Found || installingNative(fs, o)
}

// mouseShown is what the fields show: the player's choice once one has been
// made, otherwise what is installed, otherwise the defaults.
func mouseShown(s mouseState, o Options) mouseSettings {
	switch {
	case o.Mouse.valid():
		return o.Mouse
	case s.Found:
		return s.Cur
	}
	return defaultMouse
}

// mousePlan is the sentence the status line is given about the settings: a
// change to an installed patch, or settings other than the defaults going in
// with a new one.
func mousePlan(s mouseState, fs []Fix, o Options) string {
	if s.pending(o) || installingNative(fs, o) && o.mouse() != defaultMouse {
		return "Mouse settings will be set to " + o.mouse().text() + "."
	}
	return ""
}

// mouseDisplay is the line for Details.
func mouseDisplay(s mouseState, fs []Fix, o Options) string {
	switch {
	case s.pending(o):
		return "Ready to change from " + s.Cur.text()
	case s.Found:
		return "Currently " + s.Cur.text()
	case installingNative(fs, o):
		return "Will be installed with " + o.mouse().text()
	}
	return "Not installed"
}

// mouseChange names the change in the installation record and in messages.
func mouseChange(from, to mouseSettings) string {
	return fmt.Sprintf("%s: %s (was %s)", mouseName, to.text(), from.text())
}

// mouseInstalled names settings other than the defaults that went in with a
// new installation of the native controls.
func mouseInstalled(m mouseSettings) string {
	return fmt.Sprintf("%s: %s", mouseName, m.text())
}
