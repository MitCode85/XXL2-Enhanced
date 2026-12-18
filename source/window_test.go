package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// What the window says: the one row for the modern controls, the summary above
// the buttons, the line about this display, and the smaller labels. All of it
// is decided here, away from the window, so that it can be tested without one.

// rows makes fix rows with the given states, in window order: keyboard, low
// frame rate, 4 GB, mouse look, default bindings.
// rows makes the rows of the window from six states, in the order they are
// kept, or from seven: the camera fix came last, and rows from before it have
// none.
func rows(states ...string) []Fix {
	names := []string{"Keyboard input fix", pumpName, pacingName, "Extended memory support (4 GB)", nativeName, controlsName, cameraName}
	fs := make([]Fix, len(states))
	for i := range fs {
		fs[i] = Fix{Name: names[i], Status: states[i]}
	}
	return fs
}

func TestModernRow(t *testing.T) {
	both, neither := Options{Native: true, Controls: true}, Options{}
	for _, c := range []struct {
		look, keys string
		o          Options
		pending    bool
		word       string
		ticked     bool
		free       bool
	}{
		// Nothing of it in the executable: a choice, ticked by default.
		{ready, ready, both, false, "Ready to install", true, true},
		{ready, ready, neither, false, "Not selected", false, true},
		{ready, ready, defaultOptions, false, "Ready to install", true, true},
		// All of it: ticked and locked. With the saved bindings still to do, it is not done.
		{applied, applied, both, false, "Installed", true, false},
		{applied, applied, neither, false, "Installed", true, false},
		{applied, applied, both, true, "Setup incomplete", true, false},
		// Part of it, from a version that had only that part or by choice then: Apply
		// completes it unless the box is unticked, and it is never called installed.
		{applied, ready, both, false, "Update ready", true, true},
		{applied, ready, defaultOptions, false, "Update ready", true, true},
		{applied, ready, neither, false, "Partly installed", false, true},
		{ready, applied, both, false, "Update ready", true, true},
		{ready, applied, neither, false, "Partly installed", false, true},
		// Part of it, and the rest cannot go in on this build.
		{applied, unsupported, both, false, "Partly installed", true, false},
		{unsupported, applied, both, false, "Partly installed", true, false},
		// Mouse look can go in and the bindings cannot: still a choice.
		{ready, unsupported, both, false, "Ready to install", true, true},
		{ready, unsupported, neither, false, "Not selected", false, true},
		// The box stands for both parts and sets both; if they ever differ, the
		// word follows the part that is missing, which is what Apply would add.
		{applied, ready, Options{Native: true}, false, "Partly installed", false, true},
		{ready, applied, Options{Controls: true}, false, "Partly installed", false, true},
		// Mouse look cannot: nothing to choose, the bindings need it.
		{unsupported, ready, both, false, "Unsupported", false, false},
		{unsupported, unsupported, both, false, "Unsupported", false, false},
	} {
		word, ticked, free := modernRow(rows(applied, applied, applied, ready, c.look, c.keys), c.o, c.pending)
		if word != c.word || ticked != c.ticked || free != c.free {
			t.Errorf("look %q, keys %q, %+v, pending %v: %q ticked=%v free=%v", c.look, c.keys, c.o, c.pending, word, ticked, free)
		}
	}
	// A newer form of the mouse look code is an update, not an installation.
	fs := rows(applied, applied, applied, ready, ready, ready)
	fs[rowNative].Update = true
	if word, _, _ := modernRow(fs, both, false); word != "Update ready" {
		t.Fatal(word)
	}
	// The box names the keys Apply would install for the keyboard in use.
	if modernSays(false) != "WASD, mouse look, wheel zoom and modern key bindings." || modernSays(true) != "ZQSD, mouse look, wheel zoom and modern key bindings." ||
		strings.Contains(modernSays(false)+modernName+cameraSays, "Beta") {
		t.Fatal(modernSays(false), modernSays(true))
	}
	// The line about key bindings says they will be replaced only while they would be.
	for state, want := range map[string]string{
		ready:       "Replaces existing key bindings, which can be customised in-game.",
		applied:     "Key bindings can be customised in-game; the patcher does not replace them again.",
		unsupported: "The modern key bindings cannot be verified on this build and are left out.",
	} {
		if got := modernHint(rows(applied, applied, applied, ready, applied, state), false); got != want {
			t.Errorf("%s: %q", state, got)
		}
	}
	// ... and not that they will not be, while they have still to be.
	if got := modernHint(rows(applied, applied, applied, ready, applied, applied), true); got != "The saved key bindings have still to be replaced with the modern layout." {
		t.Fatal(got)
	}
	if got := modernHint(rows(applied, applied, applied, ready, applied, ready), true); got != "Replaces existing key bindings, which can be customised in-game." {
		t.Fatal(got)
	}
}

func TestSummary(t *testing.T) {
	const (
		kept     = " A copy of the game as found is kept in XXL2Fix-Backups first."
		replaced = " Saved key bindings will be replaced with the modern layout; a copy of the settings file is kept."
		done     = "All selected changes are applied. No changes needed."
	)
	found, patched := installState{found: true}, installState{base: "x"}
	none, installed := mouseState{}, mouseState{Found: true, Cur: defaultMouse}
	asp := aspectState{Found: true, Cur: 16.0 / 9}
	both := Options{Native: true, Controls: true}
	fresh, full := rows(ready, ready, ready, ready, ready, ready), rows(applied, applied, applied, applied, applied, applied)
	// replacing marks the engine timing fix as an update: the low frame rate
	// workaround is in the game and Apply will replace it.
	replacing := func(fs []Fix) []Fix { fs[rowPacing].Update, fs[rowPacing].Replaces = true, true; return fs }
	// As 0.1.10 left a game: the keyboard fix without the modifier-key
	// correction, the workaround in, the pump as shipped.
	old := replacing(rows(ready, ready, ready, ready, applied, applied))
	old[0].Update = true
	// As 0.1.11 to 0.1.13 left one: the workaround in, the pump as shipped.
	earlier := func(laa string) []Fix { return replacing(rows(applied, ready, ready, laa, applied, applied)) }
	for label, c := range map[string]struct {
		fs      []Fix
		mouse   mouseState
		st      installState
		o       Options
		pending bool
		saved   int
		want    string
	}{
		"first time":                     {fresh, none, found, defaultOptions, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Modern controls." + replaced + kept},
		"first time, nothing saved yet":  {fresh, none, found, defaultOptions, false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Modern controls." + kept},
		"first time, bindings modern":    {fresh, none, found, defaultOptions, false, savedSame, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Modern controls." + kept},
		"first time, settings not known": {fresh, none, found, defaultOptions, false, savedUnknown, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Modern controls. The saved settings are not in a form this patcher knows and will be left as they are." + kept},
		"everything ticked":              {fresh, none, found, Options{LAA: true, Native: true, Controls: true}, false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Extended memory support (4 GB), Modern controls." + kept},
		"essential fixes only":           {fresh, none, found, Options{}, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix." + kept},
		"nothing to do":                  {full, installed, patched, defaultOptions, false, savedOther, done},
		"an option left out is no gap":   {rows(applied, applied, applied, ready, applied, applied), installed, patched, defaultOptions, false, savedOther, done},
		"modern controls left out":       {rows(applied, applied, applied, ready, ready, ready), none, patched, Options{}, false, savedOther, done},
		"mouse settings":                 {full, installed, patched, Options{Mouse: mouseSettings{0.08, 69, false}}, false, savedOther, "Mouse settings will be set to sensitivity 0.08, zoom multiplier 69."},
		"ratio":                          {full, installed, patched, Options{Aspect: 1.6}, false, savedOther, "Minimum picture ratio will be set to 16:10."},
		"ratio on a game as found":       {rows(applied, applied, applied, ready, unsupported, unsupported), none, found, Options{Aspect: 1.6}, false, savedOther, "Minimum picture ratio will be set to 16:10." + kept + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		// With the camera fix among the rows: it is named after the fixes made in
		// place and before everything else, and counts as essential where it
		// does not fit; so do the modern controls.
		"first time, with the camera fix": {rows(ready, ready, ready, ready, ready, ready, ready), none, found, defaultOptions, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Camera fix, Modern controls." + replaced + kept},
		"... and the 4 GB flag":           {rows(ready, ready, ready, ready, ready, ready, ready), none, found, essentials(Options{LAA: true}), false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Camera fix, Extended memory support (4 GB), Modern controls." + kept},
		"only the camera fix to add":      {rows(applied, applied, applied, ready, applied, applied, ready), installed, patched, defaultOptions, false, savedSame, "Ready to install: Camera fix."},
		"the camera fix does not fit":     {rows(applied, applied, applied, ready, applied, applied, unsupported), installed, patched, defaultOptions, false, savedSame, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"neither it nor the controls fit": {rows(ready, ready, ready, ready, unsupported, unsupported, unsupported), none, found, defaultOptions, false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix." + kept + " 2 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"everything is in":                {rows(applied, applied, applied, applied, applied, applied, applied), installed, patched, defaultOptions, false, savedSame, done},
		// The modern controls are one essential feature of two parts: either
		// part that cannot be verified counts, once.
		"mouse look does not fit, keys in": {rows(applied, applied, applied, ready, unsupported, applied, applied), none, patched, defaultOptions, false, savedSame, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"the key bindings do not fit":      {rows(applied, applied, applied, ready, applied, unsupported, applied), installed, patched, defaultOptions, false, savedSame, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"... nor on a game as found":       {rows(ready, ready, ready, ready, ready, unsupported, ready), none, found, defaultOptions, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Camera fix, Modern controls." + kept + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"the 4 GB flag later":              {rows(applied, applied, applied, ready, applied, applied), installed, patched, Options{LAA: true}, false, savedOther, "Ready to install: Extended memory support (4 GB)."},
		"an older keyboard fix":            {old, installed, patched, defaultOptions, false, savedOther, "Ready to install: Gameplay update fix. Ready to update: Keyboard input fix, Engine timing fix. " + workaroundPlan},
		"an installation of 0.1.13":        {earlier(applied), installed, patched, defaultOptions, false, savedSame, "Ready to install: Gameplay update fix. Ready to update: Engine timing fix. " + workaroundPlan},
		"... without the 4 GB flag":        {earlier(ready), installed, patched, defaultOptions, false, savedSame, "Ready to install: Gameplay update fix. Ready to update: Engine timing fix. " + workaroundPlan},
		"a game found with the workaround": {replacing(rows(ready, ready, ready, ready, ready, ready)), none, found, Options{}, false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix. Ready to update: Engine timing fix. " + workaroundPlan + kept},
		"only the workaround to replace":   {replacing(rows(applied, applied, ready, applied, applied, applied)), installed, patched, defaultOptions, false, savedSame, "Ready to update: Engine timing fix. " + workaroundPlan},
		"only the timer request to add":    {rows(applied, applied, ready, applied, applied, applied), installed, patched, defaultOptions, false, savedSame, "Ready to install: Engine timing fix."},
		"only the pump to correct":         {rows(applied, ready, applied, applied, applied, applied), installed, patched, defaultOptions, false, savedSame, "Ready to install: Gameplay update fix."},
		"timing cannot go in, workaround":  {rows(applied, applied, unsupported, applied, applied, applied), installed, patched, defaultOptions, false, savedSame, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"the timer request does not fit":   {rows(applied, applied, unsupported, ready, applied, applied), installed, patched, defaultOptions, false, savedSame, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"... on a game as found":           {rows(ready, ready, unsupported, ready, ready, ready), none, found, Options{}, false, savedNone, "Ready to install: Keyboard input fix, Gameplay update fix." + kept + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"mouse look without the bindings":  {rows(applied, applied, applied, ready, applied, ready), installed, patched, defaultOptions, false, savedOther, "Ready to update: Modern controls." + replaced},
		"... and the update declined":      {rows(applied, applied, applied, ready, applied, ready), installed, patched, Options{}, false, savedOther, done},
		"bindings without mouse look":      {rows(applied, applied, applied, ready, ready, applied), none, patched, both, false, savedOther, "Ready to update: Modern controls."},
		"bindings cannot go in":            {rows(ready, ready, ready, ready, ready, unsupported), none, found, both, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Modern controls." + kept + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"settings step open":               {full, installed, patched, defaultOptions, true, savedOther, pendingNote},
		"settings step open, and more":     {rows(applied, applied, applied, ready, applied, applied), installed, patched, Options{LAA: true}, true, savedOther, pendingNote + " Ready to install: Extended memory support (4 GB)."},
		"one essential fix does not fit":   {rows(unsupported, ready, ready, ready, ready, ready), none, found, defaultOptions, false, savedNone, "Ready to install: Gameplay update fix, Engine timing fix, Modern controls." + kept + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"... and the rest is in":           {rows(unsupported, applied, applied, ready, applied, applied), installed, patched, defaultOptions, false, savedNone, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"nothing fits":                     {rows(unsupported, unsupported, unsupported, unsupported, unsupported, unsupported), none, found, defaultOptions, false, savedNone, "Nothing can be applied to this executable: its code is not what the fixes expect. See Details."},
		"an option that does not fit":      {rows(applied, applied, applied, unsupported, applied, applied), installed, patched, defaultOptions, false, savedNone, done},
		"only the modern controls are in":  {rows(unsupported, unsupported, unsupported, unsupported, applied, applied), installed, patched, defaultOptions, false, savedNone, done + " 3 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"the other essential fixes are in": {rows(unsupported, applied, applied, ready, ready, ready), none, patched, Options{}, false, savedNone, done + " 1 essential fix(es) cannot be verified on this build and will be left out; see Details."},
		"install, update and a new ratio":  {rows(ready, ready, ready, ready, applied, ready), installed, found, Options{Controls: true, Native: true, Aspect: 1.25, Mouse: mouseSettings{0.1, 69, true}}, false, savedOther, "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix. Ready to update: Modern controls. Mouse settings will be set to sensitivity 0.1, zoom multiplier 69, horizontal movement inverted. Minimum picture ratio will be set to 5:4." + replaced + kept},
	} {
		if got := summary(c.fs, asp, c.mouse, c.st, c.o, c.pending, c.saved); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", label, got, c.want)
		}
	}
	// Whatever the state, an option that is not ticked is never called missing,
	// and replacing key bindings is mentioned only when Apply would install them.
	for _, fs := range [][]Fix{fresh, full, old, rows(applied, applied, applied, ready, applied, ready), rows(ready, ready, ready, ready, unsupported, ready)} {
		for _, o := range []Options{{}, defaultOptions, {LAA: true}, {Native: true}, {Aspect: 2.4}} {
			s := summary(fs, asp, none, found, o, false, savedOther)
			if strings.Contains(s, "Tick ") || strings.Contains(s, "missing") {
				t.Errorf("%+v: %q", o, s)
			}
			eff := o.effective(fs)
			if will := fs[rowControls].Status == ready && eff.Controls; strings.Contains(s, "key bindings will be replaced") != will {
				t.Errorf("%+v: bindings replaced %v, but: %q", o, will, s)
			}
		}
	}
	// The whole line: what is wrong with a typed number takes the summary's
	// place, and what there is to say about removal follows either.
	unfinished := removalLine(installState{found: true, unfinished: true})
	if statusLine(done, "") != done || statusLine(done, unfinished) != done+" "+unfinished || statusLine("", unfinished) != unfinished {
		t.Fatal(statusLine(done, unfinished))
	}
}

// The summary on the synthetic game, through the states one installation goes through.
func TestSummaryOnTheImage(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	said := func(b []byte, o Options, pending bool, saved int) string {
		t.Helper()
		fs := releaseFixes(b, mustAnalyze(t, b))
		st := installState{found: len(ownMarks(b)) == 0}
		return summary(fs, aspectStatus(b), mouseStatus(b), st, o, pending, saved)
	}
	if s := said(stock, defaultOptions, false, savedOther); s != "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix, Camera fix, Modern controls. Saved key bindings will be replaced with the modern layout; a copy of the settings file is kept. A copy of the game as found is kept in XXL2Fix-Backups first." {
		t.Fatal(s)
	}
	full, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), defaultOptions)
	if e != nil {
		t.Fatal(e)
	}
	if s := said(full, defaultOptions, false, savedSame); s != "All selected changes are applied. No changes needed." {
		t.Fatal(s)
	}
	if s := said(full, defaultOptions, true, savedOther); s != pendingNote {
		t.Fatal(s)
	}
	// An installation from before the default bindings: mouse look only (and
	// the camera fix, so that only the bindings are missing).
	look, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{Native: true, Camera: true})
	if e != nil {
		t.Fatal(e)
	}
	fs := releaseFixes(look, mustAnalyze(t, look))
	if word, ticked, free := modernRow(fs, defaultOptions, false); word != "Update ready" || !ticked || !free {
		t.Fatal(word, ticked, free)
	}
	if s := said(look, defaultOptions, false, savedOther); s != "Ready to update: Modern controls. Saved key bindings will be replaced with the modern layout; a copy of the settings file is kept." {
		t.Fatal(s)
	}
	if !canApply(fs, aspectStatus(look), mouseStatus(look), defaultOptions, false) || canApply(fs, aspectStatus(look), mouseStatus(look), Options{}, false) {
		t.Fatal("Apply does not follow the box on a partly installed game")
	}
	// The earlier form of the keyboard fix: the import redirect without the
	// modifier-key correction, as versions before 0.1.11 left it.
	earlier := bytes.Clone(full)
	at := mockOff(mHeld) + heldAt
	copy(earlier[at:at+len(heldNew)], stock[at:at+len(heldNew)])
	if s := said(earlier, defaultOptions, false, savedSame); s != "Ready to update: Keyboard input fix." {
		t.Fatal(s)
	}
	// As 0.1.11 to 0.1.13 left a game: everything but the pump's correction and
	// the timer request, and the low frame rate workaround in.
	before := withWorkaround(t, full)
	p, _ := parsePE(stock)
	request, _ := p.request()
	for _, f := range []Fix{p.pump(), request} {
		for _, ed := range f.Edits {
			copy(before[ed.Off:], stock[ed.Off:ed.Off+len(ed.Data)])
		}
	}
	if s := said(before, defaultOptions, false, savedSame); s != "Ready to install: Gameplay update fix. Ready to update: Engine timing fix. The low frame rate workaround in this game will be replaced." {
		t.Fatal(s)
	}
	// Apply turns it into the file a first installation gives.
	if out, names, e := buildReleaseBundle(before, mustAnalyze(t, before), defaultOptions); e != nil || !bytes.Equal(out, full) || len(names) != 2 || names[0] != pumpName || names[1] != pacingReplaces {
		t.Fatal(e, names)
	}
}

func TestBarsLine(t *testing.T) {
	stock := aspectState{Found: true, Cur: 16.0 / 9}
	full := savedPicture{Read: true} // the settings say: full screen at the display's own resolution
	line := func(shape, value string) string {
		return "Your current display is " + shape + ". The game's current minimum picture ratio of " + value + " results in black bars above and below the picture."
	}
	for _, c := range []struct {
		w, h int
		cur  float32
		want string
	}{
		// Narrower than the value the game holds: the wording agreed for it.
		{1920, 1200, 16.0 / 9, line("16:10", "16:9")},
		{1280, 1024, 16.0 / 9, line("5:4", "16:9")},
		{1024, 768, 16.0 / 9, line("4:3", "16:9")},
		{2256, 1504, 16.0 / 9, line("3:2", "16:9")},
		{1920, 1080, 43.0 / 18, line("16:9", "21:9 (3440 x 1440)")}, // a value set wider than the display
		{2560, 1080, 43.0 / 18, line("21:9 (2560 x 1080)", "21:9 (3440 x 1440)")},
		{1360, 768, 16.0 / 9, line("1.771:1", "16:9")}, // by the numbers, whatever it is sold as
		// As wide as the value, or wider: the value does nothing there, and nothing is said.
		{1920, 1080, 16.0 / 9, ""}, {3840, 2160, 16.0 / 9, ""}, {1366, 768, 16.0 / 9, ""},
		{3440, 1440, 16.0 / 9, ""}, {5120, 1440, 16.0 / 9, ""},
		{1920, 1200, 1.6, ""}, {1920, 1200, 1.25, ""}, {1280, 1024, 1.25, ""},
		{3440, 1440, 43.0 / 18, ""},
		// Narrower by less than a pixel's worth of bar: the game draws none.
		{1365, 768, 16.0 / 9, ""},
		// No usable size.
		{0, 0, 16.0 / 9, ""}, {1920, 0, 16.0 / 9, ""}, {-1, 1080, 16.0 / 9, ""},
	} {
		s := aspectState{Found: true, Cur: c.cur}
		if got := barsLine(s, c.w, c.h, 1, full); got != c.want {
			t.Errorf("%d x %d with %v:\n got  %q\n want %q", c.w, c.h, c.cur, got, c.want)
		}
		// Whether a line appears does not depend on what is known about the game's picture, only its wording does.
		for _, p := range []savedPicture{{}, {Read: true, Window: true}, {Read: true, W: 800, H: 600}} {
			for _, monitors := range []int{0, 1, 2} {
				if got := barsLine(s, c.w, c.h, monitors, p); (got == "") != (c.want == "") {
					t.Errorf("%d x %d with %v, %+v on %d monitors: %q", c.w, c.h, c.cur, p, monitors, got)
				}
			}
		}
	}
	// The comparison is on the numbers. Two shapes with one name: 2560 x 1080 and
	// 3440 x 1440 are both sold as 21:9, and the first is the narrower.
	if barsLine(aspectState{Found: true, Cur: 64.0 / 27}, 3440, 1440, 1, full) != "" || barsLine(aspectState{Found: true, Cur: 43.0 / 18}, 2560, 1080, 1, full) == "" {
		t.Fatal("compared by name")
	}

	// The size of the display is the size of the game's picture only when the
	// saved settings say full screen at the display's resolution and there is
	// one display. In every other case the sentence says on what condition it holds.
	plain := line("16:10", "16:9")
	iff := func(which string) string {
		return "Your " + which + " display is 16:10. If the game runs full screen at that display's resolution, its current minimum picture ratio of 16:9 results in black bars above and below the picture."
	}
	for label, c := range map[string]struct {
		p        savedPicture
		monitors int
		want     string
	}{
		"full screen, no size":                {full, 1, plain},
		"full screen at the size it has":      {savedPicture{Read: true, W: 1920, H: 1200}, 1, plain},
		"full screen at another size":         {savedPicture{Read: true, W: 1920, H: 1080}, 1, iff("current")},
		"a window":                            {savedPicture{Read: true, Window: true}, 1, iff("current")},
		"a window of the size of the display": {savedPicture{Read: true, Window: true, W: 1920, H: 1200}, 1, iff("current")},
		"no settings, or none that are known": {savedPicture{}, 1, iff("current")},
		"two monitors, full screen":           {full, 2, iff("primary")},
		"two monitors, nothing known":         {savedPicture{}, 2, iff("primary")},
		"three monitors, a window":            {savedPicture{Read: true, Window: true}, 3, iff("primary")},
		"number of monitors unknown":          {full, 0, iff("current")},
		"number of monitors unknown, no file": {savedPicture{}, 0, iff("current")},
		"number of monitors negative":         {full, -1, iff("current")},
	} {
		if got := barsLine(stock, 1920, 1200, c.monitors, c.p); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", label, got, c.want)
		}
	}
	// Nothing to read the value from: nothing is said.
	if barsLine(aspectState{}, 1920, 1200, 1, full) != "" || barsLine(aspectState{Cur: 16.0 / 9}, 1920, 1200, 1, full) != "" {
		t.Fatal("a line without a value")
	}
	// A statement, never advice.
	for _, w := range []string{"recommend", "should", "select", "choose", "set the", "try"} {
		if strings.Contains(strings.ToLower(barsLine(stock, 1280, 1024, 1, full)+barsLine(stock, 1280, 1024, 3, full)+barsLine(stock, 1280, 1024, 1, savedPicture{})), w) {
			t.Fatalf("the line gives advice: %q", w)
		}
	}
}

func TestEdition(t *testing.T) {
	b := mock{}.build()
	if got := edition(b); got != "a build this patcher has not seen; each fix is checked on its own" {
		t.Fatal(got)
	}
	p, _ := parsePE(b)
	for stamp, want := range map[uint32]string{linkedGOG: "GOG edition", linkedSteam: "Steam edition"} {
		put32(b, p.opt-24+8, stamp)
		if got := edition(b); got != want {
			t.Fatal(got)
		}
	}
	if edition([]byte("not a PE")) != "" {
		t.Fatal("an edition for something that is not an executable")
	}
	// Patching does not change which build it is.
	asGame(t)
	stock := mock{}.build()
	put32(stock, p.opt-24+8, linkedSteam)
	out, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil || edition(out) != "Steam edition" {
		t.Fatal(e, edition(out))
	}
	if d := diagnostics(out, releaseFixes(out, mustAnalyze(t, out)), nil, Options{}, false, nil); !strings.Contains(d, "\nBuild: Steam edition\n") {
		t.Fatal(d)
	}
}

// On the real executables: each is named for what it is.
func TestEditionOnTheGame(t *testing.T) {
	gog, steam := os.Getenv("XXL2_TEST_BACKUP"), os.Getenv("XXL2_TEST_STEAM")
	if gog == "" || steam == "" {
		t.Skip("no game fixtures")
	}
	for path, want := range map[string]string{gog: "GOG edition", steam: "Steam edition"} {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if got := edition(b); got != want {
			t.Fatalf("%s: %q", filepath.Base(path), got)
		}
	}
}

func TestChoices(t *testing.T) {
	c := choices{}
	if c.of(`C:\Games\A\oXXL2Game.exe`) != defaultOptions {
		t.Fatal("an installation never seen does not start from the defaults")
	}
	mine := Options{LAA: true, Aspect: 1.6, Mouse: mouseSettings{0.08, 69, true}}
	c.keep(`C:\Games\A\oXXL2Game.exe`, mine)
	c.keep("", Options{LAA: true}) // no installation selected: nothing to remember
	if c.of(`c:\games\a\OXXL2GAME.EXE`) != mine || c.of(`C:\Games\B\oXXL2Game.exe`) != defaultOptions || len(c) != 1 {
		t.Fatalf("%+v", c)
	}
	c.forget(`C:\GAMES\A\oXXL2Game.exe`)
	if c.of(`C:\Games\A\oXXL2Game.exe`) != defaultOptions || len(c) != 0 {
		t.Fatal("still remembered after it was done")
	}
}

func TestSavedBindings(t *testing.T) {
	for label, c := range map[string]struct {
		settings []byte
		layout   keyTable
		want     int
	}{
		"no settings file":          {nil, modernOther, savedNone},
		"the game's own defaults":   {settingsWith(stockOther, ""), modernOther, savedOther},
		"the player's own":          {settingsWith(keyTable{1, 2, 3}, "x"), modernOther, savedOther},
		"the layout already":        {settingsWith(modernOther, ""), modernOther, savedSame},
		"the other modern layout":   {settingsWith(modernOther, ""), modernFrench, savedOther},
		"French, and French":        {settingsWith(modernFrench, ""), modernFrench, savedSame},
		"not a settings file":       {[]byte("something else"), modernOther, savedUnknown},
		"a settings file cut short": {settingsWith(stockOther, "")[:60], modernOther, savedUnknown},
	} {
		exe, path := gameWithSettings(t, c.settings)
		if got := savedBindings(exe, c.layout); got != c.want {
			t.Errorf("%s: %d", label, got)
		}
		// Looking changes nothing, and what it sees is what Apply would do.
		if b, _ := os.ReadFile(path); string(b) != string(c.settings) {
			t.Errorf("%s: the settings file was written", label)
		}
	}
	// A folder where the file should be: not readable as settings, left alone.
	exe, path := gameWithSettings(t, nil)
	os.Mkdir(path, 0700)
	if got := savedBindings(exe, modernOther); got != savedUnknown {
		t.Fatal(got)
	}
}

func TestWhatNext(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, exeName)
	os.WriteFile(p, []byte("x"), 0600)
	windows := windowsCodes
	defer func() { windowsCodes = windows }()
	wrap := func(code syscall.Errno) error {
		return fmt.Errorf("replacement failed; the game executable is unchanged: %w", &os.PathError{Op: "replace", Path: p, Err: code})
	}
	windowsCodes = true
	// The codes are Windows' own: ERROR_ACCESS_DENIED, ERROR_SHARING_VIOLATION,
	// ERROR_HANDLE_DISK_FULL and ERROR_DISK_FULL.
	for code, want := range map[syscall.Errno]string{
		5:   "Windows refused access to the game folder.",
		32:  "Another program has the file open",
		39:  "The disk is full.",
		112: "The disk is full.",
	} {
		cause := wrap(code)
		e := whatNext(p, cause)
		// What failed and the state come first, unchanged; then what to do; and
		// the cause can still be found in it.
		if !strings.HasPrefix(e.Error(), cause.Error()+"\n\n"+want) || !strings.HasSuffix(e.Error(), "try again.") || !errors.Is(e, code) {
			t.Errorf("%d: %v", code, e)
		}
	}
	// Anything else is passed on as it is: no advice is better than a guess.
	for _, cause := range []error{wrap(1), wrap(2), errors.New("verification failed"), fmt.Errorf("wrapped: %w", errors.New("no code in it"))} {
		if e := whatNext(p, cause); e != cause {
			t.Errorf("advice for %v: %v", cause, e)
		}
	}
	// The codes mean this on Windows only.
	windowsCodes = false
	if cause := wrap(5); whatNext(p, cause) != cause {
		t.Fatal("a Windows meaning read into another system's error code")
	}
	if whatNext(p, nil) != nil {
		t.Fatal("advice without an error")
	}
	// The whole message: the error, then the advice for it, or what is always safe.
	windowsCodes = true
	if got := failure(p, wrap(32)); !strings.Contains(got, "Another program has the file open") || strings.Contains(got, "report it") {
		t.Fatal(got)
	}
	plain := errors.New("the game executable changed before it could be replaced; nothing was changed")
	if got := failure(p, plain); got != plain.Error()+"\n\nYou can try again. If it keeps happening, please report it with the text from Details." {
		t.Fatal(got)
	}
	// A file marked read-only is named as the cause, whatever the code.
	windowsCodes = true
	os.Chmod(p, 0400)
	cause := wrap(5)
	if e := whatNext(p, cause); !strings.Contains(e.Error(), exeName+" is marked read-only. Clear Read-only in the file's Properties, then try again.") || strings.Contains(e.Error(), "administrator") || !errors.Is(e, cause) {
		t.Fatal(e)
	}
}

// What is said about the low frame rate workaround, and when.
func TestWorkaroundWording(t *testing.T) {
	rows := func(status string, replaces bool) []Fix {
		return []Fix{{Status: applied}, {Status: applied}, {Name: pacingName, Status: status, Update: replaces, Replaces: replaces}, {Status: applied}, {Status: applied}, {Status: applied}}
	}
	// It is about to be replaced only where the row is to be applied and says
	// so. An update for another reason, such as the timer request of v0.1.14
	// being replaced by this version's, says nothing about the workaround.
	if fs := rows(ready, false); true {
		fs[rowPacing].Update = true
		if hadWorkaround(fs) {
			t.Fatal("an update that replaces no workaround")
		}
	}
	for _, c := range []struct {
		status string
		update bool
		want   bool
	}{{ready, true, true}, {ready, false, false}, {applied, false, false}, {applied, true, false}, {unsupported, true, false}, {unsupported, false, false}} {
		if hadWorkaround(rows(c.status, c.update)) != c.want {
			t.Fatalf("%s, update %v", c.status, c.update)
		}
	}
	if hadWorkaround(nil) || hadWorkaround(rows(ready, true)[:rowPacing]) {
		t.Fatal("rows that are not there")
	}
	// The way back: said where there is one, and not where there is none.
	found, later := installState{found: true}, installState{}
	kept := Record{Baseline: digest(nil), BaselineFile: baselineName(digest(nil))}
	for _, st := range []installState{found, later} {
		if with, without := wayBack(st, kept, true), wayBack(st, kept, false); !strings.HasSuffix(with, " "+workaroundBack) || strings.Contains(without, "workaround") || !strings.HasPrefix(with, without) {
			t.Fatal(with)
		}
		if s := wayBack(st, Record{}, true); s != wayBack(st, Record{}, false) || strings.Contains(s, "workaround") || !strings.Contains(s, "Remove XXL 2 Enhanced is not available") {
			t.Fatal(s)
		}
	}
	// The question before removal: said there too, except when only the saved
	// bindings are left to deal with.
	if q := removalQuestion(later, true); !strings.Contains(q, workaroundBack) || !strings.HasSuffix(q, "Remove XXL 2 Enhanced?") && !strings.Contains(q, "?") {
		t.Fatal(q)
	}
	if q := removalQuestion(later, false); strings.Contains(q, "workaround") {
		t.Fatal(q)
	}
	if q := removalQuestion(installState{unfinished: true}, true); strings.Contains(q, "workaround") || !strings.Contains(q, "Finish removing XXL 2 Enhanced?") {
		t.Fatal(q)
	}
}

func TestAboutText(t *testing.T) {
	a := aboutText()
	for _, want := range []string{version, "XXL 2 Enhanced " + version + "\nUnofficial Performance, Camera & Controls Overhaul\n", "Formerly XXL2 Community Fix", "keyboard input fix, gameplay update fix, engine timing fix, camera fix and modern controls: MitCode85", "Low frame rate workaround, which the engine timing fix replaces and which led to it: ccollomb (Steam, 2020)", "The camera fix and the modern controls (mouse look, wheel zoom and the key bindings that go with them) are among them", "a controller works as it did", "Minimum picture ratio (experimental)", "not an ultrawide fix", "Remove XXL 2 Enhanced puts that back", "Saved games are never touched"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, gone := range []string{"Performance fix", "Low frame rate fix", "Native mouse controls", "worked out for the display", "Restore backup", "one choice", "can be left out", "ticked by default"} {
		if strings.Contains(a, gone) {
			t.Errorf("still says %q", gone)
		}
	}
}

// The answer to the question about removal is acted on only if it still fits
// the installation as it stands once the folder is locked: the same executable
// going back to the same game as found, removable, and the same question.
func TestAnswerStillFitsTheInstallation(t *testing.T) {
	then := installState{hash: "a", base: "b"}
	if !then.removable() || !stillAsked(then, then, false) {
		t.Fatal("the same installation")
	}
	// The record's settings part may have moved on; the question is the same.
	later := then
	later.settings = &SettingsRecord{Installed: modernOther}
	if !stillAsked(then, later, false) {
		t.Fatal("a change the question does not mention")
	}
	for label, now := range map[string]installState{
		"another executable":                  {hash: "c", base: "b"},
		"another game to go back to":          {hash: "a", base: "d"},
		"nothing to go back to any more":      {hash: "a"},
		"the game is back as found already":   {hash: "a", base: "b", found: true},
		"changed by something else meanwhile": {hash: "a", base: "b", outside: true, caution: cautionOutside},
		"removal half done by another click":  {hash: "a", base: "b", found: true, unfinished: true},
	} {
		if stillAsked(then, now, false) {
			t.Fatalf("%s: the old answer was taken for it", label)
		}
	}
	// With the workaround in the game as found, the question says so; an answer
	// to it is an answer to that.
	if !stillAsked(then, then, true) || removalQuestion(then, true) == removalQuestion(then, false) {
		t.Fatal("the question about a game that had the workaround")
	}
}
