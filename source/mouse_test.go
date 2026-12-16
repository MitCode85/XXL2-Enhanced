package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The settings as numbers: what is accepted, how it is written in the stub and
// on screen, and what may be typed.
func TestMouseSettingsValues(t *testing.T) {
	if !defaultMouse.valid() || bitsOf(defaultMouse.rotation()) != bitsOf(-0.05) || bitsOf(defaultMouse.Zoom) != bitsOf(69) {
		t.Fatal("the defaults are not the two numbers every earlier version wrote")
	}
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, m := range []mouseSettings{
		{}, {Sensitivity: 0.05}, {Zoom: 69}, {0.0009, 69, false}, {1.001, 69, false}, {-0.05, 69, false}, {nan, 69, false}, {inf, 69, false},
		{0.05, 0.99, false}, {0.05, 500.1, false}, {0.05, -69, false}, {0.05, nan, false}, {0.05, inf, true},
	} {
		if m.valid() {
			t.Fatalf("%+v accepted", m)
		}
	}
	for _, m := range []mouseSettings{{0.001, 1, false}, {1, 500, true}, {0.05, 69, true}, {0.3, 12.5, false}} {
		r := m.rotation()
		if !m.valid() || (r > 0) != m.Invert || float32(math.Abs(float64(r))) != m.Sensitivity {
			t.Fatalf("%+v", m)
		}
		// What is written reads back as the same settings: eight bytes, the
		// rotation factor first.
		numbers := append(b32(bitsOf(r)), b32(bitsOf(m.Zoom))...)
		if got, e := mouseFromNumbers(numbers); e != nil || got != m || !bytes.Equal(mouseNumbers(m), numbers) {
			t.Fatalf("%+v read back as %+v (%v)", m, got, e)
		}
	}
	for _, c := range []struct{ rotation, zoom float32 }{{0, 69}, {float32(math.Copysign(0, -1)), 69}, {nan, 69}, {-inf, 69}, {-2, 69}, {0.0005, 69}, {-0.05, 0}, {-0.05, -69}, {-0.05, nan}, {-0.05, 1000}} {
		if m, e := mouseFromNumbers(append(b32(bitsOf(c.rotation)), b32(bitsOf(c.zoom))...)); e == nil || m != (mouseSettings{}) {
			t.Fatalf("%v, %v believed: %+v", c.rotation, c.zoom, m)
		}
	}
	if m, e := mouseFromNumbers(mouseNumbers(defaultMouse)[:7]); e == nil || m != (mouseSettings{}) {
		t.Fatal("seven bytes read as two numbers")
	}

	for s, want := range map[string]float32{"0.05": 0.05, "0,05": 0.05, " 69 ": 69, ".5": 0.5, "5.": 5, "007": 7, "0.050": 0.05, "123456789012": 123456789012} {
		if v, ok := parseNumber(s); !ok || v != want {
			t.Fatalf("%q read as %v, %v", s, v, ok)
		}
	}
	for _, s := range []string{"", " ", ".", ",", "1.2.3", "1,2,3", "1,2.3", "-1", "+1", "1e3", "0x10", "inf", "NaN", "1_0", "1 0", "٣", "0.05f", "1234567890123"} {
		if v, ok := parseNumber(s); ok {
			t.Fatalf("%q accepted as %v", s, v)
		}
	}
	// Every value is shown in a way that reads back as exactly that value.
	for bits := bitsOf(0.001); bits <= bitsOf(500); bits += 104729 {
		v := math.Float32frombits(bits)
		if back, ok := parseNumber(number(v)); !ok || back != v || len(number(v)) > 12 {
			t.Fatalf("%v shown as %q", v, number(v))
		}
	}
	if number(0.05) != "0.05" || number(69) != "69" || number(0.001) != "0.001" || number(12.5) != "12.5" {
		t.Fatal(number(0.05), number(69), number(0.001))
	}

	if m, problem := mouseFromText(" 0,08 ", "120", true); problem != "" || m != (mouseSettings{0.08, 120, true}) {
		t.Fatal(m, problem)
	}
	for _, c := range []struct{ sens, zoom, want string }{
		{"", "69", "Mouse look sensitivity must be a number from 0.001 to 1 (default 0.05)."},
		{"fast", "69", "Mouse look sensitivity must be"}, {"0", "69", "Mouse look sensitivity must be"}, {"1.5", "69", "Mouse look sensitivity must be"}, {"0.0001", "69", "Mouse look sensitivity must be"},
		{"0.05", "", "Wheel zoom multiplier must be a number from 1 to 500 (default 69)."},
		{"0.05", "0.5", "Wheel zoom multiplier must be"}, {"0.05", "501", "Wheel zoom multiplier must be"}, {"0.05", "x", "Wheel zoom multiplier must be"},
	} {
		if m, problem := mouseFromText(c.sens, c.zoom, false); !strings.HasPrefix(problem, c.want) || m != (mouseSettings{}) {
			t.Fatalf("%q, %q: %+v %q", c.sens, c.zoom, m, problem)
		}
	}
	if s := (mouseSettings{0.08, 120, true}).text(); s != "sensitivity 0.08, zoom multiplier 120, horizontal movement inverted" {
		t.Fatal(s)
	}
	if s := mouseChange(defaultMouse, mouseSettings{0.1, 69, false}); s != "Mouse settings: sensitivity 0.1, zoom multiplier 69 (was sensitivity 0.05, zoom multiplier 69)" {
		t.Fatal(s)
	}
}

// What an executable says about the settings: nothing until the native
// controls are installed, then the two numbers in the stub, and nothing again if
// those are not numbers this patcher writes.
func TestMouseStatus(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	if s := mouseStatus(stock); s.Found || s.Detail != "Set when mouse look is installed." {
		t.Fatal(s)
	}
	if s := mouseStatus([]byte("not an executable")); s.Found {
		t.Fatal(s)
	}
	out, e := addNative(stock, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	at := int(readRaw(t, out).sections[8].raw) + mouseAlone.numbers
	if s := mouseStatus(out); !s.Found || s.Cur != defaultMouse || s.Off != at || !bytes.Equal(out[at:at+8], append(b32(bitsOf(-0.05)), b32(bitsOf(69))...)) {
		t.Fatalf("%+v", s)
	}
	// Other settings are other values of the same eight bytes, and nothing else.
	custom := mouseSettings{0.125, 40, true}
	other, e := addNative(stock, custom)
	if e != nil {
		t.Fatal(e)
	}
	for _, off := range changedOffsets(out, other) {
		if off < at || off >= at+8 {
			t.Fatalf("settings changed the byte at %#x", off)
		}
	}
	if s := mouseStatus(other); !s.Found || s.Cur != custom || nativeStatus(other).Status != applied {
		t.Fatalf("%+v", s)
	}
	if _, e = addNative(stock, mouseSettings{Sensitivity: 5, Zoom: 69}); e == nil || !strings.Contains(e.Error(), "mouse settings out of range") {
		t.Fatal("installed settings outside the range:", e)
	}
	// Numbers in the stub that this patcher would not have written: the patch is
	// not taken for one of its own, whatever the rest of it looks like.
	for label, c := range map[string]struct {
		off  int
		bits uint32
	}{
		"sensitivity zero": {0, 0}, "sensitivity too large": {0, bitsOf(-1.5)}, "sensitivity not a number": {0, 0x7fc00000}, "sensitivity tiny": {0, 1},
		"zoom zero": {4, 0}, "zoom negative": {4, bitsOf(-69)}, "zoom too large": {4, bitsOf(501)}, "zoom infinite": {4, 0x7f800000},
	} {
		bad := bytes.Clone(out)
		put32(bad, at+c.off, c.bits)
		f := nativeStatus(bad)
		if f.Status != unsupported || !strings.Contains(f.Detail, "the mouse settings in it are not values this patcher writes") || !strings.Contains(f.Detail, "Use Remove XXL 2 Enhanced, or have Steam or GOG verify the game files") {
			t.Fatalf("%s: %+v", label, f)
		}
		if s := mouseStatus(bad); s.Found || s.Cur != (mouseSettings{}) {
			t.Fatalf("%s: %+v", label, s)
		}
		// And Apply does not write settings into it.
		o := Options{Mouse: custom}
		res, names, e := buildReleaseBundle(bad, mustAnalyze(t, bad), o)
		if e != nil || !bytes.Equal(res[at:at+8], bad[at:at+8]) || strings.Contains(strings.Join(names, ","), mouseName) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
	}
	// A patch with one of its instructions changed has no settings either.
	bad := bytes.Clone(out)
	bad[at-mouseAlone.numbers+mouseAlone.look+5] ^= 1
	if s := mouseStatus(bad); s.Found || !strings.Contains(s.Detail, "is not what this version writes") {
		t.Fatalf("%+v", s)
	}
}

// Apply and the settings: they go in with a new installation, and are changed
// in place on an installed one, eight bytes and nothing else.
func TestMouseSelection(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	custom := mouseSettings{0.08, 120, false}

	// Installed for the first time with settings of the player's choosing.
	o := everything
	o.Mouse = custom
	first, names, e := buildReleaseBundle(stock, a, o)
	if e != nil || strings.Join(names[len(names)-3:], "|") != nativeName+"|Mouse settings: sensitivity 0.08, zoom multiplier 120|"+controlsName {
		t.Fatal(e, names)
	}
	if s := mouseStatus(first); !s.Found || s.Cur != custom {
		t.Fatalf("%+v", s)
	}
	// With nothing chosen, or the defaults chosen, it is the image every earlier
	// version wrote, and the settings are not mentioned.
	plain, names, e := buildReleaseBundle(stock, a, everything)
	if e != nil || strings.Contains(strings.Join(names, ","), mouseName) {
		t.Fatal(e, names)
	}
	o.Mouse = defaultMouse
	same, names, e := buildReleaseBundle(stock, a, o)
	if e != nil || !bytes.Equal(same, plain) || strings.Contains(strings.Join(names, ","), mouseName) {
		t.Fatal("choosing the defaults differs from choosing nothing", e, names)
	}

	// Changed afterwards: the same image as installing with them, one name, and
	// only the two numbers differ from the installed image.
	ap := mustAnalyze(t, plain)
	fp := releaseFixes(plain, ap)
	s := mouseStatus(plain)
	o = Options{Mouse: custom}
	if planCount(fp, o) != 0 || !s.pending(o) || !canApply(fp, aspectStatus(plain), s, o, false) {
		t.Fatal("Apply is not offered for changed mouse settings on a fully patched game")
	}
	later, names, e := buildReleaseBundle(plain, ap, o)
	if e != nil || len(names) != 1 || names[0] != "Mouse settings: sensitivity 0.08, zoom multiplier 120 (was sensitivity 0.05, zoom multiplier 69)" || !bytes.Equal(later, first) {
		t.Fatal(e, names)
	}
	diff := changedOffsets(plain, later)
	if len(diff) == 0 || len(diff) > 8 || diff[0] < s.Off || diff[len(diff)-1] >= s.Off+8 {
		t.Fatal("changed bytes:", diff)
	}
	if f := nativeStatus(later); f.Status != applied {
		t.Fatal(f)
	}
	// The same settings again: nothing to do, nothing written.
	al := mustAnalyze(t, later)
	sl := mouseStatus(later)
	again, names, e := buildReleaseBundle(later, al, o)
	if e != nil || len(names) != 0 || !bytes.Equal(again, later) || sl.pending(o) || canApply(releaseFixes(later, al), aspectStatus(later), sl, o, false) {
		t.Fatal("identical settings are a change", e, names)
	}
	// Nothing chosen leaves them as they are.
	if again, names, e = buildReleaseBundle(later, al, Options{}); e != nil || len(names) != 0 || !bytes.Equal(again, later) {
		t.Fatal(e, names)
	}
	// Back to the defaults is back to the first image, byte for byte.
	back, names, e := buildReleaseBundle(later, al, Options{Mouse: defaultMouse})
	if e != nil || len(names) != 1 || !bytes.Equal(back, plain) {
		t.Fatal("resetting does not give the default image", e, names)
	}
	// Direction alone is one bit.
	inv, names, e := buildReleaseBundle(plain, ap, Options{Mouse: mouseSettings{0.05, 69, true}})
	if e != nil || len(names) != 1 || !strings.Contains(names[0], "horizontal movement inverted (was") || len(changedOffsets(plain, inv)) != 1 || inv[s.Off+3] != plain[s.Off+3]^0x80 {
		t.Fatal(e, names)
	}
	// Together with other things, it is still one image and one list.
	o = Options{LAA: true, Aspect: 2.4, Mouse: custom}
	core, _, e := buildReleaseBundle(stock, a, Options{Native: true})
	if e != nil {
		t.Fatal(e)
	}
	both, names, e := buildReleaseBundle(core, mustAnalyze(t, core), o)
	if e != nil || len(names) != 3 || mouseStatus(both).Cur != custom {
		t.Fatal(e, names)
	}

	// Settings that are not settings are refused outright, not replaced by defaults.
	for _, m := range []mouseSettings{{5, 69, false}, {0.05, 0, false}, {0, 69, false}, {0.05, float32(math.NaN()), false}, {Invert: true}} {
		if _, _, e := buildReleaseBundle(stock, a, Options{Native: true, Mouse: m}); e == nil || !strings.Contains(e.Error(), "mouse settings out of range") {
			t.Fatalf("%+v: %v", m, e)
		}
		if _, _, e := buildReleaseBundle(plain, ap, Options{Mouse: m}); e == nil {
			t.Fatalf("%+v accepted on an installed patch", m)
		}
	}
	// Chosen, but the mouse controls are neither installed nor selected: nothing
	// is written for them.
	none, names, e := buildReleaseBundle(stock, a, Options{Mouse: custom})
	if e != nil || len(none) != len(stock)+0x1200 || strings.Contains(strings.Join(names, ","), mouseName) || mouseStatus(none).Found {
		t.Fatal(e, names)
	}
}

// The last look at the finished image covers the settings too.
func TestVerifyBundleMouse(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := mouseSettings{0.2, 30, true}
	plain, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil {
		t.Fatal(e)
	}
	before, s := releaseFixes(plain, mustAnalyze(t, plain)), mouseStatus(plain)
	o := Options{Mouse: custom}
	good, _, e := buildReleaseBundle(plain, mustAnalyze(t, plain), o)
	if e != nil || verifyBundle(plain, before, s, good, o) != nil {
		t.Fatal(e)
	}
	for label, c := range map[string]struct {
		o   Options
		out []byte
	}{
		"selected but not written":    {o, plain},
		"written though not selected": {Options{}, good},
		"other settings written":      {Options{Mouse: mouseSettings{0.2, 31, true}}, good},
		"direction not written":       {Options{Mouse: mouseSettings{0.2, 30, false}}, good},
	} {
		if e := verifyBundle(plain, before, s, c.out, c.o); e == nil || !strings.Contains(e.Error(), "cannot verify the mouse settings") {
			t.Fatalf("%s: %v", label, e)
		}
	}
	// A new installation must come out with the settings chosen for it.
	stockFixes, none := releaseFixes(stock, mustAnalyze(t, stock)), mouseStatus(stock)
	o = everything
	o.Mouse = custom
	fresh, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), o)
	if e != nil || verifyBundle(stock, stockFixes, none, fresh, o) != nil {
		t.Fatal(e)
	}
	if e := verifyBundle(stock, stockFixes, none, plain, o); e == nil || !strings.Contains(e.Error(), "cannot verify the mouse settings") {
		t.Fatal("default settings accepted where others were chosen:", e)
	}
	if e := verifyBundle(stock, stockFixes, none, fresh, everything); e == nil || !strings.Contains(e.Error(), "cannot verify the mouse settings") {
		t.Fatal("chosen settings accepted where the defaults were expected:", e)
	}
}

// What the window shows and says about the settings.
func TestMouseInTheWindow(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	fs, none := releaseFixes(stock, mustAnalyze(t, stock)), mouseStatus(stock)
	custom := mouseSettings{0.08, 120, false}
	// Not installed: the fields show the defaults, and can be used once the mouse
	// controls are ticked.
	if mouseShown(none, Options{}) != defaultMouse || mouseEditable(none, fs, Options{}) || !mouseEditable(none, fs, defaultOptions) {
		t.Fatal("fields before installation")
	}
	o := defaultOptions
	o.Mouse = custom
	if mouseShown(none, o) != custom || mousePlan(none, fs, o) != "Mouse settings will be set to sensitivity 0.08, zoom multiplier 120." || mouseDisplay(none, fs, o) != "Will be installed with sensitivity 0.08, zoom multiplier 120" {
		t.Fatal(mousePlan(none, fs, o), mouseDisplay(none, fs, o))
	}
	if mousePlan(none, fs, defaultOptions) != "" || mouseDisplay(none, fs, Options{}) != "Not installed" || none.pending(o) {
		t.Fatal("defaults on a new installation are announced as a change")
	}
	o.Native = false // unticked: the settings have nowhere to go
	if mousePlan(none, fs, o) != "" || mouseEditable(none, fs, o) {
		t.Fatal(mousePlan(none, fs, o))
	}

	full, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil {
		t.Fatal(e)
	}
	ff, s, asp := releaseFixes(full, mustAnalyze(t, full)), mouseStatus(full), aspectStatus(full)
	patched := installState{base: "x"}
	if !mouseEditable(s, ff, Options{}) || mouseShown(s, Options{}) != defaultMouse || mouseDisplay(s, ff, Options{}) != "Currently sensitivity 0.05, zoom multiplier 69" {
		t.Fatal(mouseDisplay(s, ff, Options{}))
	}
	// Everything installed and nothing chosen, or what is installed chosen:
	// nothing for Apply to do.
	for _, o := range []Options{{}, {Mouse: defaultMouse}, defaultOptions} {
		if got := summary(ff, asp, s, patched, o, false, savedOther); canApply(ff, asp, s, o, false) || mousePlan(s, ff, o) != "" || got != "All selected changes are applied. No changes needed." {
			t.Fatalf("%+v: %s", o, got)
		}
	}
	// Other settings in the fields: Apply has something to do, and says what.
	o = Options{Mouse: custom}
	if got := summary(ff, asp, s, patched, o, false, savedOther); !canApply(ff, asp, s, o, false) || got != "Mouse settings will be set to sensitivity 0.08, zoom multiplier 120." ||
		mouseDisplay(s, ff, o) != "Ready to change from sensitivity 0.05, zoom multiplier 69" {
		t.Fatal(got)
	}
	o.Aspect = 2.4
	if got := summary(ff, asp, s, patched, o, false, savedOther); got != "Mouse settings will be set to sensitivity 0.08, zoom multiplier 120. Minimum picture ratio will be set to 21:9 (3840 x 1600)." {
		t.Fatal(got)
	}
	// Once other settings are installed, those are what the fields show, until
	// the player types something else.
	changed, _, e := buildReleaseBundle(full, mustAnalyze(t, full), Options{Mouse: custom})
	if e != nil {
		t.Fatal(e)
	}
	sc := mouseStatus(changed)
	if mouseShown(sc, Options{}) != custom || mouseShown(sc, Options{Mouse: defaultMouse}) != defaultMouse || mouseShown(sc, Options{Mouse: mouseSettings{Sensitivity: 9, Zoom: 69}}) != custom {
		t.Fatal("fields after a change")
	}
	// An open settings step alone still enables Apply.
	if !canApply(ff, asp, s, Options{}, true) {
		t.Fatal("pending step")
	}
	// Details names them.
	text := diagnostics(full, ff, nil, Options{Mouse: custom}, false, nil)
	if !strings.Contains(text, "Mouse settings: Ready to change from sensitivity 0.05, zoom multiplier 69\n   Two numbers the injected code reads, at file offset 0x") {
		t.Fatal(text)
	}
	if text = diagnostics(stock, fs, nil, Options{}, false, nil); !strings.Contains(text, "Mouse settings: Not installed\n   Set when mouse look is installed.") {
		t.Fatal(text)
	}
}

// One click on Apply with only the mouse settings changed, as the window does
// it: the executable is updated and nothing more is kept for it. Remove
// XXL 2 Enhanced still goes back to the game as found.
func TestApplyMouseSettings(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	g := newInstall(t, stock, settingsWith(stockOther, ""))
	g.apply(everything, false, idle, os.Rename)
	installed, _ := g.current()
	files := len(g.kept())

	// The same settings: nothing to do, and nothing written.
	if names, _ := g.apply(Options{Mouse: defaultMouse}, false, idle, os.Rename); names != nil || len(g.kept()) != files {
		t.Fatal("identical settings made a transaction:", names)
	}
	// Other settings: the executable changes, and the folder holds what it held:
	// the game as found, the record, and the copy of the settings file.
	custom := mouseSettings{0.08, 120, true}
	names, note := g.apply(Options{Mouse: custom}, false, idle, os.Rename)
	now, _ := g.current()
	r := g.record()
	if len(names) != 1 || note != "" || r == nil || len(r.Fixes) != 1 || !strings.HasPrefix(r.Fixes[0], "Mouse settings: sensitivity 0.08, zoom multiplier 120, horizontal movement inverted (was") ||
		r.Current != digest(now) || r.Baseline != digest(stock) || r.Status != statusInstalled || r.Settings == nil || r.Settings.Original != stockOther ||
		mouseStatus(now).Cur != custom || len(g.kept()) != files || files != 3 || g.bindings() != modernOther {
		t.Fatal(names, note, len(g.kept()))
	}
	g.intact()
	// Setting them back is another change like it, and gives the installed
	// executable again, byte for byte.
	g.apply(Options{Mouse: defaultMouse}, false, idle, os.Rename)
	if back, _ := g.current(); !bytes.Equal(back, installed) || mouseStatus(back).Cur != defaultMouse || len(g.kept()) != files {
		t.Fatal("setting the mouse settings back did not give the installed executable")
	}
	// Install, change, set back: the sequence after which Restore backup used to
	// go round in circles. Removal gives the game as found, in one click.
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") {
		t.Fatal(note)
	}
	if end, _ := g.current(); !bytes.Equal(end, stock) || g.bindings() != stockOther {
		t.Fatal("removal did not give the game as found")
	}
	// Several things at once are one transaction too: the game as found, the
	// record, and the copy of the settings file.
	g = newInstall(t, stock, settingsWith(stockOther, ""))
	o := everything
	o.Mouse, o.Aspect = custom, 2.4
	names, _ = g.apply(o, false, idle, os.Rename)
	kept := g.kept()
	if len(names) != 9 || kept[baselineName(digest(stock))] != string(stock) || kept[recordName] == "" || g.copies() != 1 || len(kept) != 3 {
		t.Fatal(names, len(kept))
	}
	// Nothing of it is beside the executable.
	if by := folder(t, filepath.Dir(g.exe)); len(by) != 1 {
		t.Fatal("files beside the executable: ", len(by))
	}
}

// On the real builds: the default installation is the pinned one, other
// settings differ from it in the two numbers only, and resetting gives the
// pinned file again.
func TestMouseOnTheGame(t *testing.T) {
	type image struct {
		name   string
		b      []byte
		pinned string
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{"GOG", b, knownBuilds[0].everything})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{"Steam", b, knownBuilds[1].everything})
	}
	custom := mouseSettings{0.08, 120, true}
	for _, im := range images {
		full, _, e := buildReleaseBundle(im.b, mustAnalyze(t, im.b), rows15)
		if e != nil || digest(full) != im.pinned {
			t.Fatal(im.name, e)
		}
		s := mouseStatus(full)
		p, _ := parsePE(full)
		if !s.Found || s.Cur != defaultMouse || s.Off != p.sections[8].raw+timerMouse.numbers {
			t.Fatalf("%s: %+v", im.name, s)
		}
		out, names, e := buildReleaseBundle(full, mustAnalyze(t, full), Options{Mouse: custom})
		if e != nil || len(names) != 1 {
			t.Fatal(im.name, e, names)
		}
		diff := changedOffsets(full, out)
		if len(diff) == 0 || len(diff) > 8 || diff[0] < s.Off || diff[len(diff)-1] >= s.Off+8 || len(out) != len(full) {
			t.Fatalf("%s: bytes changed: %v", im.name, diff)
		}
		if got := mouseStatus(out); got.Cur != custom || !releaseInstalled(releaseFixes(out, mustAnalyze(t, out))[:rowCamera]) {
			t.Fatalf("%s: %+v", im.name, got)
		}
		t.Logf("%s with %s: %s, %d byte(s) at file offset %#x differ from the default installation", im.name, custom.text(), digest(out), len(diff), s.Off)
		// Installing with them from the start gives the same file.
		o := rows15
		o.Mouse = custom
		fresh, _, e := buildReleaseBundle(im.b, mustAnalyze(t, im.b), o)
		if e != nil || !bytes.Equal(fresh, out) {
			t.Fatal(im.name, "installing with the settings differs from setting them afterwards", e)
		}
		// Reset.
		reset, names, e := buildReleaseBundle(out, mustAnalyze(t, out), Options{Mouse: defaultMouse})
		if e != nil || len(names) != 1 || digest(reset) != im.pinned {
			t.Fatal(im.name, "reset does not give the pinned file", e)
		}
		// Through the transaction layer: installed, the settings changed, set back,
		// and removal to the game as found.
		thereAndBack(t, im.b, full, out, reset)
	}
}

// Whatever is typed into the two fields is either turned into settings that
// are in range, show as text that reads back as themselves and survive being
// written into a stub, or is refused with a sentence and no settings at all.
func FuzzMouseText(f *testing.F) {
	for _, s := range []string{"0.05", "69", "0,08", "", ".", "1e3", "999999999999", "0.0000001", " 1 ", "0x1p-2", "١"} {
		f.Add(s, s, false)
		f.Add(s, "69", true)
		f.Add("0.05", s, false)
	}
	f.Fuzz(func(t *testing.T, sensitivity, zoom string, invert bool) {
		m, problem := mouseFromText(sensitivity, zoom, invert)
		if problem != "" {
			if m != (mouseSettings{}) {
				t.Fatalf("refused, but returned %+v", m)
			}
			return
		}
		if !m.valid() || m.Invert != invert {
			t.Fatalf("%q, %q accepted as %+v", sensitivity, zoom, m)
		}
		if back, again := mouseFromText(number(m.Sensitivity), number(m.Zoom), m.Invert); again != "" || back != m {
			t.Fatalf("%+v shown as %q, %q, which reads as %+v (%s)", m, number(m.Sensitivity), number(m.Zoom), back, again)
		}
		if got, e := mouseFromNumbers(mouseNumbers(m)); e != nil || got != m {
			t.Fatalf("%+v read back from its eight bytes as %+v (%v)", m, got, e)
		}
	})
}
