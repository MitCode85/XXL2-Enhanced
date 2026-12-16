package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func f32(b string) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(hexbytes(b))) }
func bitsOf(v float32) uint32 {
	return math.Float32bits(v)
}

// The bytes each entry of the list writes, worked out separately. Where the
// published hex edit lists a value, it is the same one.
func TestAspectValues(t *testing.T) {
	want := map[string]string{
		"5:4":                "00 00 A0 3F",
		"4:3":                "AB AA AA 3F",
		"16:10":              "CD CC CC 3F", // PCGamingWiki: 16:10
		"15:9":               "55 55 D5 3F", // PCGamingWiki: 15:9
		"16:9":               "39 8E E3 3F", // the game's own constant
		"21:9 (2560 x 1080)": "26 B4 17 40", // PCGamingWiki: 21:9
		"21:9 (3440 x 1440)": "8E E3 18 40",
		"21:9 (3840 x 1600)": "9A 99 19 40",
		"32:9":               "39 8E 63 40",
	}
	if len(aspectPresets) != len(want) {
		t.Fatal("preset list changed: add the new entry's bytes here")
	}
	for _, p := range aspectPresets {
		if got := bitsOf(p.value()); want[p.label] == "" || got != bitsOf(f32(want[p.label])) {
			t.Fatalf("%s writes %08X, want bytes %s", p.label, got, want[p.label])
		}
	}
	if bitsOf(f32("39 8E E3 3F")) != gameAspectBits {
		t.Fatal("game default constant")
	}
	// Every preset is offered once, in ascending order, and inside the accepted range.
	for i, p := range aspectPresets {
		if p.value() < aspectMin || p.value() > aspectMax || i > 0 && p.value() <= aspectPresets[i-1].value() {
			t.Fatal("preset order or range:", p.label)
		}
		if ratioText(p.value()) != p.label {
			t.Fatalf("%s is described as %s", p.label, ratioText(p.value()))
		}
	}
	if ratioText(1.9) != "1.900:1" || ratioText(2.3885) != "21:9 (3440 x 1440)" || ratioText(2.38) != "2.380:1" {
		t.Fatal(ratioText(1.9), ratioText(2.3885), ratioText(2.38))
	}
}

func TestDisplayRatio(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want float32 // zero: not offered
	}{
		{1920, 1080, float32(16) / 9}, {2560, 1440, float32(16) / 9}, {3840, 2160, float32(16) / 9},
		{1366, 768, float32(16) / 9},       // a 16:9 panel whose size is not exactly 16:9
		{1360, 768, float32(1360) / 768},   // far enough off to be taken literally
		{1920, 1200, float32(16) / 10},     // 16:10
		{1280, 768, float32(15) / 9},       // 15:9
		{1280, 1024, float32(5) / 4},       // 5:4
		{1024, 768, float32(4) / 3},        // 4:3
		{2560, 1080, float32(64) / 27},     // the three shapes sold as 21:9
		{3440, 1440, float32(43) / 18},     //
		{3840, 1600, float32(12) / 5},      //
		{2293, 960, float32(43) / 18},      // 3440 x 1440 as a 150% scaled desktop reports it
		{5120, 1440, float32(32) / 9},      // 32:9
		{3553, 1000, float32(32) / 9},      // 0.07% off 32:9: the tolerance is relative, not absolute
		{5760, 1080, float32(5760) / 1080}, // three 16:9 screens side by side
		{3000, 2000, float32(3000) / 2000}, // 3:2, no preset: the exact ratio
		{1080, 1920, 0}, {1000, 1000, 0},   // portrait and square: nothing to offer
		{0, 1080, 0}, {1920, 0, 0}, {-1920, 1080, 0}, {-1920, -1080, 0}, {10000, 1000, 0},
	} {
		got, ok := displayRatio(c.w, c.h)
		if ok != (c.want != 0) || bitsOf(got) != bitsOf(c.want) {
			t.Fatalf("%d x %d: got %v (%v), want %v", c.w, c.h, got, ok, c.want)
		}
	}
}

func TestAspectStatus(t *testing.T) {
	b := mock{}.build()
	s := aspectStatus(b)
	if !s.Found || s.Off != mockOff(mAspect)+6 || bitsOf(s.Cur) != gameAspectBits || !strings.Contains(s.Detail, "0x546") {
		t.Fatalf("%+v", s)
	}
	if aspectDisplay(s) != "Current: 16:9" {
		t.Fatal(aspectDisplay(s))
	}
	instruction := bytes.Clone(b[mockOff(mAspect) : mockOff(mAspect)+20])
	for label, c := range map[string]struct {
		change func([]byte)
		want   string
	}{
		"no such instruction":     {func(b []byte) { copy(b[mockOff(mAspect):], make([]byte, 20)) }, "found 0"},
		"two of them":             {func(b []byte) { copy(b[mockOff(mSpare):], instruction) }, "found 2"},
		"other field":             {func(b []byte) { b[mockOff(mAspect)+2] = 0xa8 }, "found 0"},
		"second store differs":    {func(b []byte) { b[mockOff(mAspect)+19] = 0x40 }, "found 0"},
		"value is zero":           {func(b []byte) { put(b, mAspect+6, 0) }, "not a plausible ratio"},
		"value is an integer":     {func(b []byte) { put(b, mAspect+6, 16) }, "not a plausible ratio"},
		"value is not a number":   {func(b []byte) { put(b, mAspect+6, 0x7fc00000) }, "not a plausible ratio"},
		"value is negative":       {func(b []byte) { put(b, mAspect+6, bitsOf(-1.7777778)) }, "not a plausible ratio"},
		"value is far too large":  {func(b []byte) { put(b, mAspect+6, bitsOf(100)) }, "not a plausible ratio"},
		"value just out of range": {func(b []byte) { put(b, mAspect+6, bitsOf(8.01)) }, "not a plausible ratio"},
	} {
		x := mock{}.build()
		c.change(x)
		s := aspectStatus(x)
		if s.Found || !strings.Contains(s.Detail, c.want) {
			t.Fatalf("%s: %+v", label, s)
		}
		// Nothing can be selected, and a selection made anyway is ignored.
		o := Options{Aspect: 2.4}
		if s.pending(o) || aspectDisplay(s) != "Unsupported" || aspectPlan(s, o) != "" {
			t.Fatalf("%s: offered", label)
		}
		a := mustAnalyze(t, x)
		with, n1, e1 := buildReleaseBundle(x, a, o)
		without, n2, e2 := buildReleaseBundle(x, a, Options{})
		if e1 != nil || e2 != nil || !bytes.Equal(with, without) || len(n1) != len(n2) {
			t.Fatalf("%s: selection changed the output", label)
		}
	}
	// Already edited by hand to some other ratio: read back as it is.
	edited := mock{}.build()
	put(edited, mAspect+6, bitsOf(f32("26 B4 17 40")))
	if s := aspectStatus(edited); !s.Found || aspectDisplay(s) != "Current: 21:9 (2560 x 1080)" {
		t.Fatalf("%+v", s)
	}
	put(edited, mAspect+6, bitsOf(2.2))
	if s := aspectStatus(edited); !s.Found || aspectDisplay(s) != "Current: 2.200:1" {
		t.Fatalf("%+v", s)
	}
	// The same bytes in a data section are not code.
	data := mock{}.build()
	copy(data[mockOff(mPad1)+0x80:], instruction)
	if s := aspectStatus(data); !s.Found || s.Off != mockOff(mAspect)+6 {
		t.Fatalf("%+v", s)
	}
	if aspectStatus([]byte("not a PE")).Found {
		t.Fatal("found in a non-executable")
	}
}

func TestAspectSelection(t *testing.T) {
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	wide := float32(43) / 18
	s := aspectStatus(stock)
	// Opt-in: nothing selected by default, so nothing pending and nothing written.
	if defaultOptions.Aspect != 0 || s.pending(defaultOptions) || aspectPlan(s, defaultOptions) != "" {
		t.Fatal("aspect ratio selected by default")
	}
	plain, _, e := buildReleaseBundle(stock, a, Options{})
	if e != nil || aspectStatus(plain).Cur != s.Cur {
		t.Fatal(e)
	}
	// Selected: the four value bytes change, on top of whatever else Apply does.
	o := Options{Aspect: wide}
	// What is selected is said in the summary; beside the list stands what the game holds.
	if !s.pending(o) || aspectDisplay(s) != "Current: 16:9" || aspectPlan(s, o) != "Minimum picture ratio will be set to 21:9 (3440 x 1440)." {
		t.Fatal(aspectDisplay(s), aspectPlan(s, o))
	}
	out, names, e := buildReleaseBundle(stock, a, o)
	if e != nil || len(names) != 4 || names[3] != "Minimum picture ratio 21:9 (3440 x 1440) (was 16:9)" {
		t.Fatal(e, names)
	}
	at := mockOff(mAspect) + 6
	if got := changedOffsets(plain, out); len(got) != 4 || got[0] != at || got[3] != at+3 || !bytes.Equal(out[at:at+4], hexbytes("8E E3 18 40")) {
		t.Fatalf("changed %#x, value % X", got, out[at:at+4])
	}
	if bytes.Equal(stock[at:at+4], out[at:at+4]) {
		t.Fatal("input modified in place")
	}
	// Afterwards: read back, nothing pending for the same choice, idempotent.
	s2 := aspectStatus(out)
	if !s2.Found || s2.Cur != wide || s2.pending(o) || aspectDisplay(s2) != "Current: 21:9 (3440 x 1440)" {
		t.Fatalf("%+v %s", s2, aspectDisplay(s2))
	}
	again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), o)
	if e != nil || len(names) != 0 || !bytes.Equal(again, out) {
		t.Fatal("not idempotent", e, names)
	}
	// Back to the game's default on a later run: one change, and the same file as
	// if the ratio had never been touched.
	back, names, e := buildReleaseBundle(out, mustAnalyze(t, out), Options{Aspect: float32(16) / 9})
	if e != nil || len(names) != 1 || names[0] != "Minimum picture ratio 16:9 (was 21:9 (3440 x 1440))" || !bytes.Equal(back, plain) {
		t.Fatal(e, names)
	}
	// A selection that is not a believable ratio is no selection.
	for _, v := range []float32{0.1, 0.49, 8.5, 1000, -2, float32(math.NaN()), float32(math.Inf(1))} {
		bad := Options{Aspect: v}
		got, names, e := buildReleaseBundle(stock, a, bad)
		if s.pending(bad) || e != nil || len(names) != 3 || !bytes.Equal(got, plain) {
			t.Fatal("accepted the ratio", v)
		}
	}
	// With everything else: six changes, and the order they are made in does not matter.
	asGame(t)
	all := Options{LAA: true, Native: true, Aspect: wide}
	full, names, e := buildReleaseBundle(stock, a, all)
	if e != nil || len(names) != 6 || names[4] != nativeName || !strings.HasPrefix(names[5], aspectName) {
		t.Fatal(e, names)
	}
	four, _, e := buildReleaseBundle(stock, a, fullBundle)
	if e != nil {
		t.Fatal(e)
	}
	later, names, e := buildReleaseBundle(four, mustAnalyze(t, four), Options{Aspect: wide})
	if e != nil || len(names) != 1 || !bytes.Equal(later, full) || len(changedOffsets(four, full)) != 4 {
		t.Fatal("aspect ratio after the other fixes differs", e, names)
	}
	first, _, e := buildReleaseBundle(stock, a, Options{Aspect: wide, Native: false})
	if e != nil {
		t.Fatal(e)
	}
	rest, names, e := buildReleaseBundle(first, mustAnalyze(t, first), fullBundle)
	if e != nil || len(names) != 2 || !bytes.Equal(rest, full) {
		t.Fatal("aspect ratio before the mouse controls differs", e, names)
	}
	if f := nativeStatus(full); f.Status != applied {
		t.Fatal("mouse controls not recognised beside a changed aspect ratio:", f)
	}
	// Through the transaction layer: the fixes, then the ratio as a change of its
	// own, and removal all the way back to the game as found.
	dst := filepath.Join(t.TempDir(), exeName)
	if e = os.WriteFile(dst, stock, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = applyTransaction(dst, stock, four, []string{"the fixes"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	r, e := applyTransaction(dst, four, full, []string{aspectChange(s.Cur, wide)}, os.Rename)
	if e != nil || len(r.Fixes) != 1 || r.Fixes[0] != "Minimum picture ratio 21:9 (3440 x 1440) (was 16:9)" || r.Baseline != digest(stock) {
		t.Fatal(e, r.Fixes)
	}
	if e = removeTransaction(dst, os.Rename); e != nil || verify(dst, digest(stock)) != nil {
		t.Fatal("removal", e)
	}
}

func TestAspectInDetails(t *testing.T) {
	b := mock{}.build()
	fs := releaseFixes(b, mustAnalyze(t, b))
	screenW, screenH = 3440, 1440
	defer func() { screenW, screenH = 0, 0 }()
	d := diagnostics(b, fs, nil, Options{Aspect: float32(43) / 18}, false, nil)
	for _, want := range []string{"Minimum picture ratio: Current: 16:9", "value at file offset 0x546. Display: 3440 x 1440."} {
		if !strings.Contains(d, want) {
			t.Fatalf("missing %q in:\n%s", want, d)
		}
	}
	d = diagnostics(mock{noAspect: true}.build(), fs, nil, Options{}, false, nil)
	if !strings.Contains(d, "Minimum picture ratio: Unsupported\n   Expected the aspect-ratio instruction once; found 0.") {
		t.Fatal(d)
	}
}

// On the real executables: the instruction is where the published hex edit
// finds its bytes, and selecting 21:9 writes exactly the value it gives.
func TestAspectOnTheGame(t *testing.T) {
	type image struct {
		name    string
		b       []byte
		off     int
		pinned  string
		private bool
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{"GOG", b, 0x6238db, knownBuilds[0].installed, true})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{"Steam", b, 0x623ecb, knownBuilds[1].installed, true})
	}
	wiki := hexbytes("26 B4 17 40")
	for _, im := range images {
		s := aspectStatus(im.b)
		if !s.Found || s.Off != im.off || bitsOf(s.Cur) != gameAspectBits || !bytes.Equal(im.b[s.Off:s.Off+4], hexbytes("39 8E E3 3F")) {
			t.Fatalf("%s: %+v", im.name, s)
		}
		a := mustAnalyze(t, im.b)
		o := fullBundle
		o.Aspect = float32(64) / 27
		out, names, e := buildReleaseBundle(im.b, a, o)
		if e != nil || names[len(names)-1] != "Minimum picture ratio 21:9 (2560 x 1080) (was 16:9)" || !bytes.Equal(out[im.off:im.off+4], wiki) {
			t.Fatal(im.name, e, names)
		}
		// The known all-fixes output with those four bytes changed, and nothing else.
		undo := bytes.Clone(out)
		copy(undo[im.off:], hexbytes("39 8E E3 3F"))
		if digest(undo) != im.pinned || len(changedOffsets(undo, out)) != 4 {
			t.Fatalf("%s: more than the aspect value differs from the known output", im.name)
		}
		fs := releaseFixes(out, mustAnalyze(t, out))
		if !releaseInstalled(fs[:rowControls]) || aspectDisplay(aspectStatus(out)) != "Current: 21:9 (2560 x 1080)" {
			t.Fatal(im.name, "state after applying")
		}
		// The aspect ratio alone, on a game that already has everything else.
		four, _, e := buildReleaseBundle(im.b, a, fullBundle)
		if e != nil || digest(four) != im.pinned {
			t.Fatal(im.name, e)
		}
		only, names, e := buildReleaseBundle(four, mustAnalyze(t, four), Options{Aspect: o.Aspect})
		if e != nil || len(names) != 1 || !bytes.Equal(only, out) {
			t.Fatal(im.name, "aspect ratio alone", e, names)
		}
		thereAndBack(t, im.b, four, only)
	}
}
