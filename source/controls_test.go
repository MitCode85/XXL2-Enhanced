package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

// The modern layouts as bytes, restated: W S A D (Z Q S D for French layouts),
// left and right mouse button, Shift, Space, Tab, E, wheel up, wheel down, 1, 2.
var (
	wantKeys   = hexbytes("17000000 13000000 01000000 04000000 55000000 56000000 4B000000 4E000000 4F000000 05000000 5C000000 5D000000 1C000000 1D000000")
	wantKeysFR = hexbytes("1A000000 13000000 11000000 04000000 55000000 56000000 4B000000 4E000000 4F000000 05000000 5C000000 5D000000 1C000000 1D000000")
)

func TestControlsStatus(t *testing.T) {
	b := mock{}.build()
	f := controlsStatus(b)
	if f.Status != ready || len(f.Edits) != 2 || f.Edits[0].Off != mockOff(mKeys) || f.Edits[1].Off != mockOff(mKeysFR) ||
		!bytes.Equal(f.Edits[0].Data, wantKeys) || !bytes.Equal(f.Edits[1].Data, wantKeysFR) {
		t.Fatalf("%+v", f)
	}
	routine := bytes.Clone(b[mockOff(mDefault) : mockOff(mDefault)+100])
	const o = 0x40 + 24
	for label, c := range map[string]struct {
		change func([]byte)
		want   string
	}{
		"no such routine":                  {func(b []byte) { b[mockOff(mDefault)+16] = 0x3e }, "found 0"},
		"two of them":                      {func(b []byte) { copy(b[mockOff(mSpare):], routine) }, "found 2"},
		"another layout id":                {func(b []byte) { b[mockOff(mDefault)+17] = 0x0d }, "found 0"},
		"another second layout id":         {func(b []byte) { b[mockOff(mDefault)+25] = 0x09 }, "found 0"},
		"another third layout id":          {func(b []byte) { b[mockOff(mDefault)+32] = 0x19 }, "found 0"},
		"table address not relocated":      {func(b []byte) { binary.LittleEndian.PutUint16(b[mockRelocEntry(mDefault+0x32):], 0) }, "default table: operand is not a relocated address"},
		"French address not relocated":     {func(b []byte) { binary.LittleEndian.PutUint16(b[mockRelocEntry(mDefault+0x52):], 0) }, "French default table: operand is not a relocated address"},
		"table in writable data":           {func(b []byte) { put(b, mDefault+0x32, mBase+mData+0x80) }, "default table: address is not in the expected kind of section"},
		"table in code":                    {func(b []byte) { put(b, mDefault+0x52, mBase+mSpare) }, "French default table: address is not in the expected kind of section"},
		"both operands name one table":     {func(b []byte) { put(b, mDefault+0x52, mBase+mKeys) }, "not two separate pieces"},
		"tables overlap":                   {func(b []byte) { put(b, mDefault+0x52, mBase+mKeys+0x20) }, "not two separate pieces"},
		"table runs past the data":         {func(b []byte) { put(b, mDefault+0x32, mBase+mRdata+0x3e0) }, "not two separate pieces"},
		"French table runs past the data":  {func(b []byte) { put(b, mDefault+0x52, mBase+mRdata+0x3e0) }, "not two separate pieces"},
		"one id already changed":           {func(b []byte) { put(b, mKeys+4*9, 0x06) }, "neither the game's layout nor this patcher's"},
		"French table already changed":     {func(b []byte) { put(b, mKeysFR, 0x1a) }, "neither the game's layout nor this patcher's"},
		"one table modern, one as shipped": {func(b []byte) { copy(b[mockOff(mKeys):], wantKeys) }, "neither the game's layout nor this patcher's"},
		"no relocation table":              {func(b []byte) { binary.LittleEndian.PutUint32(b[o+140:], 0) }, "invalid relocation directory"},
	} {
		x := mock{}.build()
		c.change(x)
		f := controlsStatus(x)
		if f.Status != unsupported || len(f.Edits) != 0 || !strings.Contains(f.Detail, c.want) {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	if f := controlsStatus(mock{noControls: true}.build()); f.Status != unsupported {
		t.Fatal(f)
	}
	both := mock{}.build()
	copy(both[mockOff(mKeys):], wantKeys)
	copy(both[mockOff(mKeysFR):], wantKeysFR)
	if f := controlsStatus(both); f.Status != applied || len(f.Edits) != 0 {
		t.Fatalf("%+v", f)
	}
	if controlsStatus([]byte("not a PE")).Status != unsupported {
		t.Fatal("offered for a non-executable")
	}
}

// The default controls go in with the mouse controls and not without them.
func TestControlsSelection(t *testing.T) {
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	// Where the mouse controls cannot be installed, the box cannot be ticked and
	// the status line does not suggest ticking anything for it.
	fs := releaseFixes(stock, a)
	if fs[rowControls].Status != ready || !controlsBlocked(fs, defaultOptions) || rowText(fs, nil, rowControls, defaultOptions) != "Needs mouse look" || planCount(fs, everything) != 4 {
		t.Fatal(rowText(fs, nil, rowControls, defaultOptions), planCount(fs, everything))
	}
	out, names, e := buildReleaseBundle(stock, a, everything)
	if e != nil || len(names) != 4 || !bytes.Equal(out[mockOff(mKeys):mockOff(mKeys)+56], stock[mockOff(mKeys):mockOff(mKeys)+56]) {
		t.Fatal("default controls installed without the mouse controls", e, names)
	}
	if d := diagnostics(stock, fs, nil, defaultOptions, false, nil); !strings.Contains(d, controlsName+": Needs mouse look") || !strings.Contains(d, "\nModern controls: Unsupported\n") {
		t.Fatal(d)
	}
	// Being blocked is about that one row: the 4 GB box beside it is still an
	// ordinary optional item.
	if got := rowText(fs, nil, rowLAA, Options{}); got != "Not selected" {
		t.Fatal(got)
	}
	// With the other four installed, the blocked part is not something the
	// summary offers. It does say that essential features are left out: on
	// this image (not made to count as the game) the mouse code and the camera
	// fix cannot be verified.
	rest := releaseFixes(out, mustAnalyze(t, out))
	if got := summary(rest, aspectStatus(out), mouseStatus(out), installState{base: "x"}, defaultOptions, false, savedOther); got != "All selected changes are applied. No changes needed. 2 essential fix(es) cannot be verified on this build and will be left out; see Details." {
		t.Fatal(got)
	}
	// Tables that already hold the modern layout read as installed whether or not
	// the mouse controls are there.
	modern := bytes.Clone(out)
	copy(modern[mockOff(mKeys):], wantKeys)
	copy(modern[mockOff(mKeysFR):], wantKeysFR)
	fm := releaseFixes(modern, mustAnalyze(t, modern))
	if got := rowText(fm, nil, rowControls, defaultOptions); fm[rowControls].Status != applied || got != displayStatus(fm[rowControls]) || got == "Needs mouse look" {
		t.Fatal(got)
	}

	asGame(t)
	fs = releaseFixes(stock, a)
	// Tables the patcher does not recognise are not written and not reported.
	odd := mock{noControls: true}.build()
	if _, names, e := buildReleaseBundle(odd, mustAnalyze(t, odd), everything); e != nil || len(names) != 6 || names[4] != cameraName || names[5] != nativeName {
		t.Fatal("default controls reported for tables that were left alone", e, names)
	}
	// Mouse controls unticked: blocked, whatever the box says.
	if !controlsBlocked(fs, Options{Controls: true}) || planCount(fs, Options{Controls: true}) != 3 || rowText(fs, nil, rowControls, Options{Controls: true}) != "Needs mouse look" {
		t.Fatal("offered without the mouse controls ticked")
	}
	// Ticked together: one Apply, both in. (The build to compare with has
	// everything but the tables.)
	four, _, e := buildReleaseBundle(stock, a, Options{LAA: true, Native: true, Camera: true})
	if e != nil {
		t.Fatal(e)
	}
	all, names, e := buildReleaseBundle(stock, a, everything)
	if e != nil || len(names) != 7 || names[4] != cameraName || names[5] != nativeName || names[6] != controlsName {
		t.Fatal(e, names)
	}
	if !bytes.Equal(all[mockOff(mKeys):mockOff(mKeys)+56], wantKeys) || !bytes.Equal(all[mockOff(mKeysFR):mockOff(mKeysFR)+56], wantKeysFR) {
		t.Fatal("tables do not hold the modern layout")
	}
	// Nothing but the two tables differs from the build without them: thirteen
	// ids change in each, Space stays where it was.
	diff := changedOffsets(four, all)
	if len(diff) != 26 {
		t.Fatalf("%d bytes changed", len(diff))
	}
	for _, off := range diff {
		if !(off >= mockOff(mKeys) && off < mockOff(mKeys)+56) && !(off >= mockOff(mKeysFR) && off < mockOff(mKeysFR)+56) {
			t.Fatalf("change outside the tables at %#x", off)
		}
	}
	fa := releaseFixes(all, mustAnalyze(t, all))
	if word, ticked, free := modernRow(fa, Options{}, false); !releaseInstalled(fa) || word != "Installed" || !ticked || free ||
		summary(fa, aspectStatus(all), mouseStatus(all), installState{base: "x"}, defaultOptions, false, savedOther) != "All selected changes are applied. No changes needed." {
		t.Fatal(fa)
	}
	again, names, e := buildReleaseBundle(all, mustAnalyze(t, all), everything)
	if e != nil || len(names) != 0 || !bytes.Equal(again, all) {
		t.Fatal("not idempotent", e, names)
	}
	// Added later to a game that already has the mouse controls: the same file.
	ff := releaseFixes(four, mustAnalyze(t, four))
	if controlsBlocked(ff, Options{}) || rowText(ff, nil, rowControls, Options{}) != "Not selected" || planCount(ff, Options{Controls: true}) != 1 {
		t.Fatal("not offered beside installed mouse controls")
	}
	later, names, e := buildReleaseBundle(four, mustAnalyze(t, four), Options{Controls: true})
	if e != nil || len(names) != 1 || names[0] != controlsName || !bytes.Equal(later, all) {
		t.Fatal(e, names)
	}
	// The last look before writing catches a plan that was not carried out.
	before := releaseFixes(stock, a)
	if e := verifyBundle(stock, before, mouseStatus(stock), four, everything); e == nil || !strings.Contains(e.Error(), "cannot verify "+controlsName) {
		t.Fatal("tables not written, accepted:", e)
	}
	if e := verifyBundle(stock, before, mouseStatus(stock), all, fullBundle); e == nil || !strings.Contains(e.Error(), "cannot verify "+controlsName) {
		t.Fatal("tables written though not selected, accepted:", e)
	}
	// Through the transaction layer, and back to the game as found.
	thereAndBack(t, stock, four, all)
}

// On the real executables: the two tables are where the routine says, hold the
// game's layout, and with every row ticked nothing but those tables differs from
// the known all-fixes output.
func TestControlsOnTheGame(t *testing.T) {
	type image struct {
		name          string
		b             []byte
		other, french int
		pinned, all   string
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{"GOG", b, 0x99cb30, 0x99c590, knownBuilds[0].installed, knownBuilds[0].everything})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{"Steam", b, 0x99e570, 0x99dfd0, knownBuilds[1].installed, knownBuilds[1].everything})
	}
	for _, im := range images {
		f := controlsStatus(im.b)
		if f.Status != ready || len(f.Edits) != 2 || f.Edits[0].Off != im.other || f.Edits[1].Off != im.french {
			t.Fatalf("%s: %+v", im.name, f)
		}
		a := mustAnalyze(t, im.b)
		out, names, e := buildReleaseBundle(im.b, a, rows15)
		if e != nil || names[len(names)-1] != controlsName || !bytes.Equal(out[im.other:im.other+56], wantKeys) || !bytes.Equal(out[im.french:im.french+56], wantKeysFR) {
			t.Fatal(im.name, e, names)
		}
		if d := digest(out); d != im.all {
			t.Fatalf("%s: output with every row of v0.1.15 is %s, not the pinned %s", im.name, d, im.all)
		}
		undo := bytes.Clone(out)
		copy(undo[im.other:], im.b[im.other:im.other+56])
		copy(undo[im.french:], im.b[im.french:im.french+56])
		if digest(undo) != im.pinned {
			t.Fatalf("%s: more than the two tables differs from the known output", im.name)
		}
		if fs := releaseFixes(out, mustAnalyze(t, out)); !releaseInstalled(fs[:rowCamera]) || fs[rowCamera].Status != ready {
			t.Fatal(im.name, fs)
		}
	}
}
