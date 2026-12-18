package main

// Tests of the two parts version 0.2.0 added: the camera fix's sixth part
// (the camera keeps its place over a gap in the floor, gap.go) and the floor
// seam correction (a hero's step is carried over a seam in the floor,
// seam.go). On the synthetic game, which has stand-ins for the routines they
// need, and, with the game's files, on both builds.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every other test takes the synthetic game's clearance routine to end before
// the stand-in for what the floor gap code needs, and has no plan for the
// routines of the floor seam code, so there every row with the camera fix
// installed says that these two stay out, and why: what an executable this
// version does not know gets.
const (
	floorStaysOut = " The floor gap correction cannot be added to this executable (the clearance routine is shorter than the places in it); the rest of the camera fix stays as it is." +
		" The floor seam correction cannot be added to this executable (floor step signature found 0 times); the rest of the camera fix stays as it is."
	floorLeftOut = " The floor gap correction cannot be added to this executable (the clearance routine is shorter than the places in it) and is left out." +
		" The floor seam correction cannot be added to this executable (floor step signature found 0 times) and is left out."
)

// What the two resolvers must find in the synthetic image.
var (
	mockGap  = gapLayout{site: mRamp + 0x87, back: mRamp + 0xa0, keep: mRamp + 0xb0, ray: mRay}
	mockSeam = seamLayout{site: mStep + 0x10, validate: mCheck, query: mRampProbe}
)

// mockRegion is the sum the resolver computes over a stretch of the synthetic
// image: the bytes with relocated operands and the displacements that leave
// zeroed, the operands' places appended.
func mockRegion(b []byte, rva, n int, relocated []int, far ...int) string {
	c := bytes.Clone(b[mockOff(rva) : mockOff(rva)+n])
	for _, z := range append(slices.Clone(relocated), far...) {
		copy(c[z:z+4], make([]byte, 4))
	}
	for _, z := range relocated {
		c = binary.LittleEndian.AppendUint32(c, uint32(z))
	}
	return digest(c)
}

// mockRampLong is the ramp plan for the synthetic clearance routine taken at
// its full length, with the stand-in for what the floor gap code needs.
func mockRampLong() rampPlan {
	k := mockRampPlan()
	k.span, k.far = 0xc0, []int{0x14, 0x8e}
	k.sum = mockRegion(mock{}.build(), mRamp, 0xc0, []int{0x0f, 0x21}, 0x14, 0x8e)
	return k
}

func mockGapPlan() gapPlan {
	return gapPlan{site: 0x87, back: 0xa0, keep: 0xb0, ray: 0x8e, sumRay: mockRegion(mock{}.build(), mRay, calleeSpan, nil)}
}

func mockSeamPlan() seamPlan {
	b := mock{}.build()
	return seamPlan{
		sig:  "55 8B EC 51 53 56 8B F1 8D 9E 64 03 00 00 6A 00",
		span: 0x28,
		far:  []int{0x11, 0x1c},
		sum:  mockRegion(b, mStep, 0x28, nil, 0x11, 0x1c),
		site: 0x10,
		also: 0x1b,

		apart:     0x40,
		spanCheck: 0x22,
		farCheck:  []int{0x0e},
		sumCheck:  mockRegion(b, mCheck, 0x22, nil, 0x0e),
		query:     0x0e,
		sumQuery:  mockRegion(b, mRampProbe, calleeSpan, nil),
	}
}

// asGameWithFloor makes the synthetic image count as the game, the two parts'
// routines included, until the test ends.
func asGameWithFloor(t testing.TB) {
	t.Helper()
	asGame(t)
	g, s := gap, seam
	ramp, gap, seam = mockRampLong(), mockGapPlan(), mockSeamPlan()
	t.Cleanup(func() { gap, seam = g, s })
}

// withoutFloor is an installed file with the two parts taken out again: what
// the second test build of version 0.1.17 wrote. The tests of the game's files
// that are about the earlier parts go by that file, as they did.
func withoutFloor(t *testing.T, b []byte) []byte {
	t.Helper()
	ad, e := inspect(b)
	if e != nil || !ad.w.Gap || !ad.w.Seam {
		t.Fatalf("no floor gap code and floor seam code to take out: %+v %v", ad.w, e)
	}
	w := ad.w
	w.Gap, w.Seam = false, false
	return mustAdd(t, ad.core, w)
}

// The two templates are the code of docs/camera-floor-gap.s and
// docs/floor-seam.s with their fields left zero: these are the sums of what
// GNU as 2.42 gives for those files, and of the code the maintainer played.
func TestFloorTemplates(t *testing.T) {
	for _, c := range []struct {
		name string
		b    []byte
		size int
		sum  string
		zero []int
	}{
		{"camera floor gap", gapTemplate, gapSize, "17fba32e48dbaf8617f133dad2a302723027bc3a40276b4dfd814c381963d791", []int{offGapOwner, offGapRay, offGapKeep, offGapBack}},
		{"floor seam", seamTemplate, seamSize, "55edee9acbb1d02dd431f21bb58e7ea7fc88236cf12c013394d8e32057d4ce77", []int{offSeamValidate, offSeamQuery}},
	} {
		h := sha256.Sum256(c.b)
		if len(c.b) != c.size || hex.EncodeToString(h[:]) != c.sum {
			t.Fatalf("%s: %d bytes, %x", c.name, len(c.b), h)
		}
		for _, off := range c.zero {
			if !bytes.Equal(c.b[off:off+4], []byte{0, 0, 0, 0}) || (c.b[off-1] != 0xe8 && c.b[off-1] != 0xe9) {
				t.Fatalf("%s: the field at %#x is not the empty displacement of a call or jump", c.name, off)
			}
		}
	}
	// What the numbers in the seam piece are: the shortest step followed
	// (1e-8 as a single, squared length), the reach (0.0125), sixteen places
	// ahead and four to either side.
	for _, c := range []struct {
		at   int
		want []byte
	}{
		{0x6f, hexbytes("81 F9 77 CC 2B 32")}, {0x8b, hexbytes("B9 CD CC 4C 3C")}, {0xaa, hexbytes("C7 45 E4 10 00 00 00")}, {0x156, hexbytes("83 7D E4 04")},
	} {
		if !bytes.Equal(seamTemplate[c.at:c.at+len(c.want)], c.want) {
			t.Fatalf("the seam piece at %#x: % X", c.at, seamTemplate[c.at:c.at+len(c.want)])
		}
	}
}

// A payload with one of the two parts but no camera code is not written and is
// not read as something a version wrote.
func TestFloorNeedsTheCameraCode(t *testing.T) {
	asGameWithFloor(t)
	core := bare(t, mock{})
	if e := gapFits(core); e != nil {
		t.Fatal(e)
	}
	if e := seamFits(core); e != nil {
		t.Fatal(e)
	}
	for _, w := range []payload{{Gap: true}, {Seam: true}, {Timer: true, Gap: true}, {Mouse: true, Seam: true, M: defaultMouse}, {Timer: true, Mouse: true, Gap: true, Seam: true, M: defaultMouse}} {
		if w.sound() {
			t.Fatalf("%+v reads as sound", w)
		}
		if _, ok := payloadOf(w.bits()); ok {
			t.Fatalf("%+v is read back as something a version wrote", w)
		}
		if _, e := addSections(core, w); e == nil {
			t.Fatalf("%+v was written", w)
		}
	}
}

// On the synthetic image: both resolvers find what they should; the pieces go
// in after everything else, as the templates with their fields filled; the
// game's jump and call lead to them; against the same file without them
// nothing else differs; nothing for Windows to fix up; and all of it out again.
func TestFloorOnSyntheticImage(t *testing.T) {
	asGameWithFloor(t)
	core := bare(t, mock{})
	p := mustParse(t, core)
	if gl, e := resolveGap(p, mockCam); e != nil || gl != mockGap {
		t.Fatalf("%+v %v", gl, e)
	}
	if sl, e := resolveSeam(p); e != nil || sl != mockSeam {
		t.Fatalf("%+v %v", sl, e)
	}
	if rl, e := resolveRamp(p, mockCam); e != nil || rl != mockRamp {
		t.Fatalf("the ramp ceiling code with the routine at its full length: %+v %v", rl, e)
	}
	jump, call := mockOff(int(mockGap.site)), mockOff(int(mockSeam.site))
	if j := core[jump : jump+6]; j[0] != 0x0f || j[1] != 0x84 || mockGap.site+6+u32(j, 2) != mockGap.back {
		t.Fatalf("the synthetic image's jump: % X", j)
	}
	if c := core[call : call+5]; c[0] != 0xe8 || mockSeam.site+5+u32(c, 1) != mockSeam.validate {
		t.Fatalf("the synthetic image's call: % X", c)
	}
	for _, w := range []payload{
		{Camera: true, Gap: true},
		{Camera: true, Seam: true},
		{Camera: true, Ramp: true, Gap: true, Seam: true},
		{Timer: true, Camera: true, Gap: true, Seam: true},
		{Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, M: defaultMouse},
		{Mouse: true, Camera: true, Boss: true, Ramp: true, Seam: true, M: defaultMouse},
		{Timer: true, Mouse: true, Camera: true, Ramp: true, Gap: true, Seam: true, M: defaultMouse},
		{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, Seam: true, M: mouseSettings{0.3, 12, true}},
	} {
		out := mustAdd(t, core, w)
		im := checkLoaderRules(t, out)
		pl, e := layout(mImage, w)
		if e != nil {
			t.Fatal(e)
		}
		room := codeRoom(w)
		code := im.sections[8]
		if room != 0x2000 || code.name != ".xxlcode" || int(code.rsize) != room || len(im.sections) != map[bool]int{false: 10, true: 11}[w.Mouse] {
			t.Fatalf("%+v: sections %+v", w, im.sections[8:])
		}
		ad, e := inspect(out)
		if e != nil || ad.layout != 2 || ad.w != w || ad.used != pl.code.used {
			t.Fatalf("%+v: %+v %v", w, ad.w, e)
		}
		sec := out[code.raw : int(code.raw)+room]
		if sec[14] != byte(w.bits()) || sec[15] != 0 || (sec[14]&0x20 != 0) != w.Gap || (sec[14]&0x40 != 0) != w.Seam {
			t.Fatalf("%+v: the section says it holds %#x", w, sec[14])
		}
		if !bytes.Equal(sec[pl.code.used:], bytes.Repeat([]byte{0xcc}, room-pl.code.used)) {
			t.Fatalf("%+v: something follows the last piece", w)
		}
		type span struct{ at, n int } // what may differ from the same file without the two parts, as file offsets
		differ := []span{{int(code.raw) + 14, 1}}
		if w.Gap {
			at := pl.gap
			piece := sec[at-mImage : at-mImage+gapSize]
			if rel32(piece, at, offGapOwner) != pl.camera+7 || rel32(piece, at, offGapRay) != mockGap.ray || rel32(piece, at, offGapKeep) != mockGap.keep || rel32(piece, at, offGapBack) != mockGap.back {
				t.Fatalf("%+v: the floor gap piece calls %#x and %#x and goes on to %#x or %#x", w, rel32(piece, at, offGapOwner), rel32(piece, at, offGapRay), rel32(piece, at, offGapKeep), rel32(piece, at, offGapBack))
			}
			blank := bytes.Clone(piece)
			for _, f := range []int{offGapOwner, offGapRay, offGapKeep, offGapBack} {
				copy(blank[f:], []byte{0, 0, 0, 0})
			}
			if !bytes.Equal(blank, gapTemplate) {
				t.Fatalf("%+v: the floor gap piece is not the template", w)
			}
			// The jump: the same instruction, led to the piece.
			if j := out[jump : jump+6]; j[0] != 0x0f || j[1] != 0x84 || mockGap.site+6+u32(j, 2) != at {
				t.Fatalf("%+v: the jump: % X", w, j)
			}
			differ = append(differ, span{jump + 2, 4}, span{int(code.raw) + int(at-mImage), gapSize})
		} else if !bytes.Equal(out[jump:jump+6], core[jump:jump+6]) {
			t.Fatalf("%+v: the jump changed without the floor gap code", w)
		}
		if w.Seam {
			at := pl.seam
			piece := sec[at-mImage : at-mImage+seamSize]
			if rel32(piece, at, offSeamValidate) != mockSeam.validate || rel32(piece, at, offSeamQuery) != mockSeam.query {
				t.Fatalf("%+v: the floor seam piece calls %#x and %#x", w, rel32(piece, at, offSeamValidate), rel32(piece, at, offSeamQuery))
			}
			blank := bytes.Clone(piece)
			copy(blank[offSeamValidate:], []byte{0, 0, 0, 0})
			copy(blank[offSeamQuery:], []byte{0, 0, 0, 0})
			if !bytes.Equal(blank, seamTemplate) {
				t.Fatalf("%+v: the floor seam piece is not the template", w)
			}
			// The call: the same instruction, led to the piece; the game's
			// other call of the validation as it was.
			if c := out[call : call+5]; c[0] != 0xe8 || mockSeam.site+5+u32(c, 1) != at {
				t.Fatalf("%+v: the call: % X", w, c)
			}
			if other := mockOff(mStep + 0x1b); !bytes.Equal(out[other:other+5], core[other:other+5]) {
				t.Fatalf("%+v: the game's second call of the validation changed", w)
			}
			differ = append(differ, span{call + 1, 4}, span{int(code.raw) + int(at-mImage), seamSize})
		} else if !bytes.Equal(out[call:call+5], core[call:call+5]) {
			t.Fatalf("%+v: the call changed without the floor seam code", w)
		}
		// The two pieces come last, in that order, each on a multiple of sixteen.
		if w.Gap && w.Seam && (pl.seam <= pl.gap || pl.gap%16 != 0 || pl.seam%16 != 0 || pl.seam != (pl.gap+gapSize+15)&^15) {
			t.Fatalf("%+v: the pieces at %#x and %#x", w, pl.gap, pl.seam)
		}
		// Against the same without the two parts, where that is a file of the
		// same size (the section is two pages either way with the boss
		// camera's code): nothing differs but what is listed above.
		v := w
		v.Gap, v.Seam = false, false
		was := mustAdd(t, core, v)
		if w.Boss {
			if len(was) != len(out) {
				t.Fatalf("%+v: the file is %d bytes longer for the two parts", w, len(out)-len(was))
			}
			for _, off := range changedOffsets(was, out) {
				if !slices.ContainsFunc(differ, func(s span) bool { return off >= s.at && off < s.at+s.n }) {
					t.Fatalf("%+v: byte %#x of the file differs for the two parts", w, off)
				}
			}
			if n := len(changedOffsets(was[0x400:code.raw], out[0x400:code.raw])); n < 1 || n > 8 {
				t.Fatalf("%+v: %d bytes of the game changed", w, n)
			}
		} else if len(out)-len(was) != 0x1000 {
			t.Fatalf("%+v: the file is %#x bytes longer for the two parts, not one page", w, len(out)-len(was))
		}
		// No address in the pieces, the jump or the call for Windows to fix
		// up; loaded somewhere else, the pieces are the same bytes.
		pp := mustParse(t, out)
		relocs, other, e := pp.relocEntries()
		if e != nil || len(other) != 0 {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if w.Gap && (r+3 >= pl.gap && r < pl.gap+gapSize || r+3 >= mockGap.site && r < mockGap.site+6) ||
				w.Seam && (r+3 >= pl.seam && r < pl.seam+seamSize || r+3 >= mockSeam.site && r < mockSeam.site+5) {
				t.Fatalf("%+v: a relocation in one of the pieces, the jump or the call at %#x", w, r)
			}
		}
		m := mapImage(im, out)
		before := bytes.Clone(m[pl.code.rva : pl.code.rva+uint32(pl.code.used)])
		relocate(t, im, m, 0x10000000)
		for _, s := range []struct {
			in bool
			at uint32
			n  int
		}{{w.Gap, pl.gap, gapSize}, {w.Seam, pl.seam, seamSize}} {
			if s.in && !bytes.Equal(m[s.at:s.at+uint32(s.n)], before[s.at-pl.code.rva:s.at-pl.code.rva+uint32(s.n)]) {
				t.Fatalf("%+v: a piece changes when the image is loaded elsewhere", w)
			}
		}
		// And out again: the image it was added to (its checksum, which the
		// patcher clears, aside), and what it held.
		back, got, e := strip(out)
		clean := bytes.Clone(core)
		put32(clean, p.opt+64, 0)
		if e != nil || got != w || !bytes.Equal(back, clean) {
			t.Fatalf("%+v: taking it out: %v", w, e)
		}
		// What the two read back from their pieces is what was changed.
		if w.Gap {
			at := pl.gap
			s, j, e := gapUndo(sec[at-mImage:at-mImage+gapSize], at)
			if e != nil || s != mockGap.site || !bytes.Equal(j, core[jump:jump+6]) {
				t.Fatalf("%+v: read back: site %#x, jump % X (%v)", w, s, j, e)
			}
		}
		if w.Seam {
			at := pl.seam
			s, c, e := seamUndo(sec[at-mImage:at-mImage+seamSize], at)
			if e != nil || s != mockSeam.site || !bytes.Equal(c, core[call:call+5]) {
				t.Fatalf("%+v: read back: site %#x, call % X (%v)", w, s, c, e)
			}
		}
	}
}

// What an executable gets whose routines are not the known ones: each part is
// left out for its own reason, the rest goes in, the row says which check
// failed, and nothing of a part that is left out is written.
func TestFloorRefusals(t *testing.T) {
	asGameWithFloor(t)
	le := binary.LittleEndian
	flip := func(rva int) func([]byte) { return func(b []byte) { b[mockOff(rva)] ^= 0x10 } }
	rel := func(at, target int) uint32 { return uint32(target - (at + 4)) }
	const clearance, ray = "camera clearance code differs from the known builds", "camera code calls something other than the known ray routine"
	const step, check, query = "floor step code differs from the known builds", "floor validation code differs from the known builds", "the floor validation calls something other than the known floor query"
	const calls = "the floor step routine does not call the validation where expected"
	for label, c := range map[string]struct {
		damage    func(b []byte)
		gap, seam string // why each part is left out; "" when it goes in
	}{
		"the test of what the floor query found":   {flip(mRamp + 0x82), clearance, ""},
		"the jump to the fallback is not taken so": {func(b []byte) { b[mockOff(mRamp+0x88)] = 0x85 }, clearance, ""},
		"the jump leads elsewhere":                 {flip(mRamp + 0x89), clearance, ""},
		"the fallback begins otherwise":            {flip(mRamp + 0xa1), clearance, ""},
		"the way out begins otherwise":             {flip(mRamp + 0xb2), clearance, ""},
		"the ray is not called":                    {func(b []byte) { b[mockOff(mRamp+0x8d)] = 0xe9 }, clearance, ""},
		"its game state is not the camera's":       {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x0f:], mBase+mMenu+4) }, "the clearance routine and the camera routines do not read the same game state", ""},
		"another routine is the ray":               {func(b []byte) { le.PutUint32(b[mockOff(mRamp+0x8e):], rel(mRamp+0x8e, mBossBlend)) }, ray, ""},
		"a byte of the ray routine":                {flip(mRay + 0x06), ray, ""},
		"the ray routine returns otherwise":        {flip(mRay + 0x12), ray, ""},
		"the ray routine is outside the file":      {func(b []byte) { le.PutUint32(b[mockOff(mRamp+0x8e):], rel(mRamp+0x8e, mEmpty+0x10)) }, ray, ""},
		"the step routine begins otherwise":        {flip(mStep + 3), "", "floor step signature found 0 times"},
		"the step routine twice":                   {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mStep):mockOff(mStep)+16]) }, "", "floor step signature found 2 times"},
		"a byte of the step routine":               {flip(mStep + 0x16), "", step},
		"its last byte":                            {flip(mStep + 0x27), "", step},
		"the first call is a jump":                 {func(b []byte) { b[mockOff(mStep+0x10)] = 0xe9 }, "", step},
		"the first call leads elsewhere":           {func(b []byte) { le.PutUint32(b[mockOff(mStep+0x11):], rel(mStep+0x11, mBossBlend)) }, "", calls},
		"the second call leads elsewhere":          {func(b []byte) { le.PutUint32(b[mockOff(mStep+0x1c):], rel(mStep+0x1c, mBossBlend)) }, "", calls},
		"both calls lead to another routine": {func(b []byte) {
			le.PutUint32(b[mockOff(mStep+0x11):], rel(mStep+0x11, mBossBlend))
			le.PutUint32(b[mockOff(mStep+0x1c):], rel(mStep+0x1c, mBossBlend))
		}, "", calls},
		"a byte of the validation":               {flip(mCheck + 0x05), "", check},
		"the validation reads another field":     {flip(mCheck + 0x14), "", check},
		"the validation does not call the query": {func(b []byte) { b[mockOff(mCheck+0x0d)] = 0xe9 }, "", check},
		"another routine is the floor query":     {func(b []byte) { le.PutUint32(b[mockOff(mCheck+0x0e):], rel(mCheck+0x0e, mBossBlend)) }, "", query},
		"the floor query is outside the file":    {func(b []byte) { le.PutUint32(b[mockOff(mCheck+0x0e):], rel(mCheck+0x0e, mEmpty+0x10)) }, "", query},
	} {
		b := mock{}.build()
		c.damage(b)
		p := mustParse(t, b)
		cam, e := resolveCamera(p)
		if e != nil {
			t.Fatalf("%s: the camera routines: %v", label, e)
		}
		if _, e = resolveGap(p, cam); (e == nil) != (c.gap == "") || e != nil && e.Error() != c.gap {
			t.Fatalf("%s: the floor gap resolver says %v", label, e)
		}
		if _, e = resolveSeam(p); (e == nil) != (c.seam == "") || e != nil && e.Error() != c.seam {
			t.Fatalf("%s: the floor seam resolver says %v", label, e)
		}
		// Offered, with the reason the part is left out.
		f := cameraStatus(b)
		gapSays := " The floor gap correction cannot be added to this executable (" + c.gap + ") and is left out."
		seamSays := " The floor seam correction cannot be added to this executable (" + c.seam + ") and is left out."
		if f.Status != ready || !f.Sections || f.Update || strings.Contains(f.Detail, gapSays) != (c.gap != "") || strings.Contains(f.Detail, seamSays) != (c.seam != "") ||
			strings.Count(f.Detail, "floor gap correction") != map[bool]int{true: 1, false: 0}[c.gap != ""] || strings.Count(f.Detail, "floor seam correction") != map[bool]int{true: 1, false: 0}[c.seam != ""] {
			t.Fatalf("%s: %+v", label, f)
		}
		a := mustAnalyze(t, b)
		out, names, e := buildReleaseBundle(b, a, everything)
		if e != nil || !slices.Contains(names, cameraName) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		ad, e := inspect(out)
		if e != nil || ad.w.Gap != (c.gap == "") || ad.w.Seam != (c.seam == "") || !ad.w.Camera || !ad.w.Mouse {
			t.Fatalf("%s: installed %+v %v", label, ad.w, e)
		}
		// Nothing of the part that is left out was written: its place in
		// the game is as it was.
		jump, call := mockOff(int(mockGap.site)), mockOff(int(mockSeam.site))
		if c.gap != "" && !bytes.Equal(out[jump:jump+6], b[jump:jump+6]) || c.seam != "" && !bytes.Equal(out[call:call+5], b[call:call+5]) {
			t.Fatalf("%s: something of the part that is left out was written", label)
		}
		// Installed, with the reason: it does not read as whole, there is
		// nothing left to do, and Apply again adds nothing.
		after := releaseFixes(out, mustAnalyze(t, out))
		stays := "); the rest of the camera fix stays as it is."
		if f := after[rowCamera]; f.Status != applied || f.Update ||
			strings.Contains(f.Detail, " The floor gap correction cannot be added to this executable ("+c.gap+stays) != (c.gap != "") ||
			strings.Contains(f.Detail, " The floor seam correction cannot be added to this executable ("+c.seam+stays) != (c.seam != "") {
			t.Fatalf("%s: afterwards %+v", label, f)
		}
		if again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), everything); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
			t.Fatalf("%s: Apply again: %v %v", label, e, names)
		}
		// And out again as it was found.
		if back, _, e := strip(out); e != nil || !bytes.Equal(back, ad.core) {
			t.Fatalf("%s: taking it out: %v", label, e)
		}
	}
	// A plan that asks for places the routine does not have is refused by
	// the resolver itself, whatever the sums say.
	core := bare(t, mock{})
	p := mustParse(t, core)
	for label, c := range map[string]struct {
		change func(g *gapPlan)
		want   string
	}{
		"a jump that is the call of the ray":  {func(g *gapPlan) { g.site = 0x8d }, "camera clearance code at the floor query does not match"},
		"a jump that leads elsewhere":         {func(g *gapPlan) { g.back = 0xa1 }, "camera clearance code at the floor query does not match"},
		"a ray call that is not a call":       {func(g *gapPlan) { g.ray = 0x88 }, "the clearance routine does not call the ray routine where expected"},
		"a way out beyond the routine":        {func(g *gapPlan) { g.keep = 0xc0 }, "the clearance routine is shorter than the places in it"},
		"a jump at the routine's last bytes":  {func(g *gapPlan) { g.site = 0xbb }, "the clearance routine is shorter than the places in it"},
		"a ray call at the routine's end":     {func(g *gapPlan) { g.ray = 0xbd }, "the clearance routine is shorter than the places in it"},
		"another routine as the ray, by plan": {func(g *gapPlan) { g.sumRay = mockRegion(core, mBossBlend, calleeSpan, nil) }, ray},
	} {
		g := mockGapPlan()
		c.change(&g)
		gap = g
		if _, e := resolveGap(p, mockCam); e == nil || e.Error() != c.want {
			t.Fatalf("%s: %v", label, e)
		}
	}
	gap = mockGapPlan()
	for label, c := range map[string]struct {
		change func(s *seamPlan)
		want   string
	}{
		"a first call that is not a call":    {func(s *seamPlan) { s.site = 0x15 }, calls},
		"a second call that is not a call":   {func(s *seamPlan) { s.also = 0x19 }, calls},
		"the validation at another distance": {func(s *seamPlan) { s.apart = 0x41 }, calls},
		"a query call that is not a call":    {func(s *seamPlan) { s.query = 0x15 }, "the floor validation does not call the floor query where expected"},
		"another floor query, by plan":       {func(s *seamPlan) { s.sumQuery = mockRegion(core, mBossBlend, calleeSpan, nil) }, query},
	} {
		s := mockSeamPlan()
		c.change(&s)
		seam = s
		if _, e := resolveSeam(p); e == nil || e.Error() != c.want {
			t.Fatalf("%s: %v", label, e)
		}
	}
	seam = mockSeamPlan()
}

// An installation that is not what this version writes is never read as
// installed, whichever byte of the two parts was changed.
func TestFloorDamaged(t *testing.T) {
	asGameWithFloor(t)
	core := bare(t, mock{})
	w := payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, Seam: true, M: defaultMouse}
	out := mustAdd(t, core, w)
	if f := cameraStatus(out); f.Status != applied {
		t.Fatalf("%+v", f)
	}
	pl, e := layout(mImage, w)
	if e != nil {
		t.Fatal(e)
	}
	code := int(readRaw(t, out).sections[8].raw)
	in := func(at uint32, off int) int { return code + int(at-mImage) + off }
	jump, call := mockOff(int(mockGap.site)), mockOff(int(mockSeam.site))
	for label, off := range map[string]int{
		"the floor gap piece, first byte":         in(pl.gap, 0),
		"the floor gap piece, the ray's filter":   in(pl.gap, 0xa9),
		"the floor gap piece, the flag it clears": in(pl.gap, 0xd4),
		"the floor gap piece, its owner check":    in(pl.gap, offGapOwner),
		"the floor gap piece, its ray":            in(pl.gap, offGapRay),
		"the floor gap piece, its way out":        in(pl.gap, offGapKeep),
		"the floor gap piece, its fallback":       in(pl.gap, offGapBack),
		"the floor gap piece, last byte":          in(pl.gap, gapSize-1),
		"between the two pieces":                  in(pl.gap, gapSize),
		"the floor seam piece, first byte":        in(pl.seam, 0),
		"the floor seam piece, the reach":         in(pl.seam, 0x8d),
		"the floor seam piece, how many ahead":    in(pl.seam, 0xad),
		"the floor seam piece, its validation":    in(pl.seam, offSeamValidate),
		"the floor seam piece, its floor query":   in(pl.seam, offSeamQuery),
		"the floor seam piece, last byte":         in(pl.seam, seamSize-1),
		"after the last piece":                    in(pl.seam, seamSize),
		"the game's jump":                         jump + 2,
		"the game's jump, its kind":               jump + 1,
		"the game's call":                         call + 1,
		"the game's call, its kind":               call,
	} {
		b := bytes.Clone(out)
		b[off] ^= 0x04
		fs := releaseFixes(b, mustAnalyze(t, b))
		if f := fs[rowCamera]; f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("%s: %+v", label, f)
		}
		if _, e := inspect(b); e == nil {
			t.Fatalf("%s: read as an installation", label)
		}
		if planCount(fs, defaultOptions) != 0 {
			t.Fatalf("%s: something is offered for it", label)
		}
	}
	// What the section says it holds against what it holds.
	for label, bits := range map[string]byte{
		"says it holds neither":            byte(w.bits()) &^ 0x60,
		"says it holds no floor gap code":  byte(w.bits()) &^ 0x20,
		"says it holds no floor seam code": byte(w.bits()) &^ 0x40,
	} {
		b := bytes.Clone(out)
		b[code+14] = bits
		if f := cameraStatus(b); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	// And the other way: the second test build's file, said to hold them.
	second := w
	second.Gap, second.Seam = false, false
	for _, bits := range []byte{0x20, 0x40, 0x60} {
		b := mustAdd(t, core, second)
		b[code+14] |= bits
		if f := cameraStatus(b); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("bits %#x on a file without the pieces: %+v", bits, f)
		}
	}
}

// What earlier builds left: each reads as an update that names what is added,
// one Apply names the camera fix alone and gives the file a first installation
// gives, and the mouse settings stay what they were.
func TestFloorAddedToAnEarlierInstallation(t *testing.T) {
	asGameWithFloor(t)
	stock := mock{}.build()
	fresh, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), defaultOptions)
	if e != nil {
		t.Fatal(e)
	}
	whole, e := inspect(fresh)
	if e != nil || whole.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, Seam: true, M: defaultMouse}) || whole.used != 0x1426 {
		t.Fatalf("%+v %#x %v", whole.w, whole.used, e)
	}
	custom := mouseSettings{0.11, 40, true}
	for label, c := range map[string]struct {
		w    payload
		adds string
	}{
		"version 0.1.16":                         {payload{Timer: true, Mouse: true, Camera: true, M: defaultMouse}, bossPart + ", " + rampPart + ", " + gapPart + " and " + seamPart},
		"the first test build of 0.1.17":         {payload{Timer: true, Mouse: true, Camera: true, Boss: true, M: defaultMouse}, rampPart + ", " + gapPart + " and " + seamPart},
		"the second test build of 0.1.17":        {payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}, gapPart + " and " + seamPart},
		"a test build with the seam code only":   {payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Seam: true, M: defaultMouse}, gapPart},
		"a test build with the gap code only":    {payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, M: defaultMouse}, seamPart},
		"the second test build, other settings":  {payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: custom}, gapPart + " and " + seamPart},
		"version 0.1.16, other mouse settings":   {payload{Timer: true, Mouse: true, Camera: true, M: custom}, bossPart + ", " + rampPart + ", " + gapPart + " and " + seamPart},
		"the camera code without the mouse code": {payload{Timer: true, Camera: true}, rampPart + ", " + gapPart + " and " + seamPart},
	} {
		was := mustAdd(t, whole.core, c.w)
		fs := releaseFixes(was, mustAnalyze(t, was))
		f := fs[rowCamera]
		want := "The camera fix of an earlier build is installed. This version adds " + c.adds + "; what that needs in the game was found by signature and is the code of the known builds."
		if !c.w.Mouse {
			want += " " + sentence(bossPart) + " goes in with the mouse code."
		}
		if f.Status != ready || !f.Update || !f.Sections || f.Detail != want {
			t.Fatalf("%s: %+v", label, f)
		}
		if rowText(fs, nil, rowCamera, defaultOptions) != "Update ready" {
			t.Fatalf("%s: the row reads %q", label, rowText(fs, nil, rowCamera, defaultOptions))
		}
		o := defaultOptions
		o.Mouse = c.w.M
		if !c.w.Mouse {
			o = Options{Camera: true}
		}
		up, names, e := buildReleaseBundle(was, mustAnalyze(t, was), o)
		if e != nil || !slices.Equal(names, []string{cameraName}) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		ad, e := inspect(up)
		wantW := c.w
		wantW.Ramp, wantW.Gap, wantW.Seam = true, true, true
		wantW.Boss = c.w.Mouse
		if e != nil || ad.w != wantW {
			t.Fatalf("%s: brought up to date it holds %+v (%v)", label, ad.w, e)
		}
		if c.w.M == defaultMouse && c.w.Mouse && !bytes.Equal(up, fresh) {
			t.Fatalf("%s: brought up to date it is not the file a first installation gives", label)
		}
		if again, names, e := buildReleaseBundle(up, mustAnalyze(t, up), o); e != nil || len(names) != 0 || !bytes.Equal(again, up) {
			t.Fatalf("%s: something left to do afterwards: %v %v", label, e, names)
		}
	}
	// Installing the mouse code beside a camera fix that lacks the two does
	// not add them by itself: the camera fix's row was not asked.
	alone := mustAdd(t, whole.core, payload{Timer: true, Camera: true, Ramp: true})
	up, names, e := buildReleaseBundle(alone, mustAnalyze(t, alone), Options{Native: true, Controls: true})
	if ad, e2 := inspect(up); e != nil || e2 != nil || slices.Contains(names, cameraName) || ad.w.Gap || ad.w.Seam || !ad.w.Boss {
		t.Fatalf("%v %v %v", e, e2, names)
	}
}

// What the window says: the row, the details in no more words than version
// 0.1.16 used, and nothing left to do.
func TestFloorInTheWindow(t *testing.T) {
	asGameWithFloor(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	fs := releaseFixes(stock, a)
	const offered16 = "The game's four camera routines, its collision routine and the camera class found by signature, each the code of the known builds; the camera code goes into .xxlcode."
	if f := fs[rowCamera]; f.Status != ready || f.Update || len(f.Detail) > len(offered16) || strings.Contains(f.Detail, "floor") {
		t.Fatalf("%+v", f)
	}
	out, names, e := buildReleaseBundle(stock, a, defaultOptions)
	if e != nil || !slices.Contains(names, cameraName) {
		t.Fatal(e, names)
	}
	after := releaseFixes(out, mustAnalyze(t, out))
	const said16 = "The camera code is in .xxlcode (0xF11 of 0x1000 bytes in use) and is reached from nine places in the game's camera routines; its state is 0xF0 bytes of .xxldata."
	if f := after[rowCamera]; f.Status != applied || rowText(after, fs, rowCamera, defaultOptions) != "Installed" || len(f.Detail) > len(said16) ||
		f.Detail != "The camera code, its three parts and the floor seam code are in .xxlcode (0x1426 of 0x2000 bytes in use), reached from 14 places; state: 0x200 bytes of .xxldata." {
		t.Fatalf("%+v", f)
	}
	if planCount(after, defaultOptions) != 0 || canApply(after, aspectStatus(out), mouseStatus(out), defaultOptions, false) {
		t.Fatal("something left to do after installing everything")
	}
	// The sentence for every other combination that can be installed.
	whole, e := inspect(out)
	if e != nil {
		t.Fatal(e)
	}
	for want, w := range map[string]payload{
		"The camera code and its three parts are in .xxlcode (0x1229 of 0x2000 bytes in use), reached from 13 places; state: 0x200 bytes of .xxldata.":                              {Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, M: defaultMouse},
		"The camera code, its boss and ramp parts and the floor seam code are in .xxlcode (0x1336 of 0x2000 bytes in use), reached from 13 places; state: 0x200 bytes of .xxldata.": {Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Seam: true, M: defaultMouse},
		"The camera code, its ramp and gap parts and the floor seam code are in .xxlcode (0x1256 of 0x2000 bytes in use), reached from 12 places; state: 0xF0 bytes of .xxldata.":   {Timer: true, Mouse: true, Camera: true, Ramp: true, Gap: true, Seam: true, M: defaultMouse},
		"The camera code and its gap part are in .xxlcode (0xE29 of 0x2000 bytes in use), reached from 10 places; state: 0xF0 bytes of .xxldata.":                                   {Camera: true, Gap: true},
		"The camera code and the floor seam code are in .xxlcode (0xF36 of 0x2000 bytes in use), reached from 10 places; state: 0xF0 bytes of .xxldata.":                            {Camera: true, Seam: true},
	} {
		x := mustAdd(t, whole.core, w)
		ad, e := inspect(x)
		if e != nil || cameraHolds(ad) != want {
			t.Fatalf("%+v: %q (%v)", w, cameraHolds(ad), e)
		}
	}
}

// On the real builds: the routines are where they were found by hand and are
// the pinned code, the same in both builds; the jump and the call are what
// the notes describe; what is written is pinned; the file without the two
// parts is the second test build's; every earlier build's file is brought to
// the same file; and damage is noticed.
var floorBuilds = []struct {
	name                      string
	fn, step, validate, query uint32
	ray                       uint32
	usual, all                string
	seamOnly, gapOnly         string
}{
	{"GOG", 0x4b8440, 0x58ca60, 0x58c730, 0x4d03c0, 0x4ce610,
		"085620729af0ce0a32103d42bab0347d0481bdd0400c3bd7c0bf515ae0625307", "5f841a3e116a484f56dbc33c9ad3c76cf80cc305bee8f96c86a0f2b0ba718892",
		"203c30d4daab7b8aa4543f8e211a573032e8c39739eb78bbdd5426c2c9594abf", "6cbcdcc4b1f015cedb67d6aff30f61ea96b2076e9d649a2b228396214371942f"},
	{"Steam", 0x4b8ae0, 0x58cf90, 0x58cc60, 0x4d0a40, 0x4cec90,
		"e8385bdf0faf21e8fd3a9a488dc63db1efbd69ff4a72aa790c074e478ebc3c62", "6dfbe4e8a64a2784e9473efee48e78a0495ca6075a7c647a3a31c04602485803",
		"15db9f37752690b84aafeff4a282579b8207d918cb01e06dcdf87ed261e34aff", "352dd96e8eb1b394fcd7c49f52e53055d3a8f5fa89539e02b3ec06e4834623fb"},
}

func TestFloorOnTheGame(t *testing.T) {
	type image struct {
		k int
		b []byte
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{0, b})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{1, b})
	}
	for _, im := range images {
		k, second := floorBuilds[im.k], rampBuilds[im.k]
		p := mustParse(t, im.b)
		// Where the routines are, and that each is found once.
		if hits := p.find(compileSig(gameSeam.sig)); len(hits) != 1 || hits[0] != k.step {
			t.Fatalf("%s: the floor step routine at %#x", k.name, hits)
		}
		cam, e := resolveCamera(p)
		if e != nil {
			t.Fatal(k.name, e)
		}
		gl, e := resolveGap(p, cam)
		if e != nil || gl != (gapLayout{site: k.fn + 0x1b5, back: k.fn + 0x7f8, keep: k.fn + 0x827, ray: k.ray}) {
			t.Fatalf("%s: %+v %v", k.name, gl, e)
		}
		sl, e := resolveSeam(p)
		if e != nil || sl != (seamLayout{site: k.step + 0x6f, validate: k.validate, query: k.query}) {
			t.Fatalf("%s: %+v %v", k.name, sl, e)
		}
		// The game's own bytes at the two places and around them.
		at := func(rva uint32, n int) []byte {
			off, e := p.off(int(rva), n)
			if e != nil {
				t.Fatal(k.name, e)
			}
			return im.b[off : off+n]
		}
		if !bytes.Equal(at(gl.site-7, 13), hexbytes("83 BF 10 05 00 00 04 0F 84 3D 06 00 00")) {
			t.Fatalf("%s: the test of what the floor query found and the jump: % X", k.name, at(gl.site-7, 13))
		}
		if !bytes.Equal(at(gl.back, 6), hexbytes("8B 87 28 03 00 00")) || !bytes.Equal(at(gl.keep, 10), hexbytes("F3 0F 10 4D E4 F3 0F 10 45 FC")) {
			t.Fatalf("%s: the fallback and the way out do not begin as they are taken to", k.name)
		}
		// Before the call: the flag that says a whole step, where the actor
		// is, the place asked for, the argument passed on, the actor. After
		// it: the game goes by the answer.
		if !bytes.Equal(at(sl.site-15, 15), hexbytes("6A 00 88 41 28 8D 45 0C 57 50 FF 75 08 8B CE")) || !bytes.Equal(at(sl.site+5, 4), hexbytes("84 C0 75 61")) {
			t.Fatalf("%s: around the call: % X | % X", k.name, at(sl.site-15, 15), at(sl.site+5, 4))
		}
		// The validation reads the kind of floor found from the actor, where
		// the piece reads it, and returns its four arguments.
		if !bytes.Equal(at(sl.validate+0x20, 6), hexbytes("8B 97 78 03 00 00")) || !bytes.Equal(at(sl.validate+0x2c3, 3), hexbytes("C2 10 00")) {
			t.Fatalf("%s: the validation does not read and return as it is taken to", k.name)
		}
		relocs, _, e := p.relocEntries()
		if e != nil {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if r+3 >= gl.site && r < gl.site+6 || r+3 >= sl.site && r < sl.site+5 {
				t.Fatalf("%s: a relocation in the jump or the call at %#x", k.name, r)
			}
		}
		// What the window installs.
		a := mustAnalyze(t, im.b)
		usual, names, e := buildReleaseBundle(im.b, a, defaultOptions)
		if e != nil || !slices.Contains(names, cameraName) || digest(usual) != k.usual {
			t.Fatal(k.name, e, digest(usual))
		}
		all, _, e := buildReleaseBundle(im.b, a, everything)
		if e != nil || digest(all) != k.all {
			t.Fatal(k.name, e, digest(all))
		}
		for i, out := range [][]byte{usual, all} {
			ad, e := inspect(out)
			if e != nil || ad.layout != 2 || ad.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, Gap: true, Seam: true, M: defaultMouse}) || ad.used != 0x1426 || codeRoom(ad.w) != 0x2000 {
				t.Fatalf("%s: %+v %#x %v", k.name, ad.w, ad.used, e)
			}
			op := mustParse(t, out)
			code := op.sections[8]
			if len(op.sections) != 11 || code.name != ".xxlcode" || code.size != 0x2000 {
				t.Fatalf("%s: sections %+v", k.name, op.sections[8:])
			}
			// Without the two parts: the second test build's file, byte for
			// byte, and against it nothing differs but the jump's and the
			// call's displacement, what the section says it holds, and the
			// two pieces in what was filler.
			was := withoutFloor(t, out)
			if want := []string{second.usual, second.all}[i]; digest(was) != want {
				t.Fatalf("%s: without the two parts the output is %s, not the second test build's", k.name, digest(was))
			}
			jump, _ := op.off(int(gl.site), 6)
			call, _ := op.off(int(sl.site), 5)
			for _, off := range changedOffsets(was, out) {
				switch {
				case off >= jump+2 && off < jump+6, off >= call+1 && off < call+5, off == code.raw+14,
					off >= code.raw+0x1140 && off < code.raw+0x1140+gapSize, off >= code.raw+0x1230 && off < code.raw+0x1230+seamSize:
				default:
					t.Fatalf("%s: byte %#x of the file differs for the two parts", k.name, off)
				}
			}
			gapAt, seamAt := uint32(code.rva)+0x1140, uint32(code.rva)+0x1230
			if j := out[jump : jump+6]; j[0] != 0x0f || j[1] != 0x84 || gl.site+6+u32(j, 2) != gapAt {
				t.Fatalf("%s: the jump: % X", k.name, j)
			}
			if c := out[call : call+5]; c[0] != 0xe8 || sl.site+5+u32(c, 1) != seamAt {
				t.Fatalf("%s: the call: % X", k.name, c)
			}
			sec := out[code.raw : code.raw+0x2000]
			if was[code.raw+14] != 0x1f || out[code.raw+14] != 0x7f || !bytes.Equal(was[code.raw+0x113b:code.raw+0x2000], bytes.Repeat([]byte{0xcc}, 0x2000-0x113b)) || !bytes.Equal(sec[0x1426:], bytes.Repeat([]byte{0xcc}, 0x2000-0x1426)) {
				t.Fatalf("%s: the mark or the filler", k.name)
			}
			gp, sp := sec[0x1140:0x1140+gapSize], sec[0x1230:0x1230+seamSize]
			// The owner check the piece calls is the camera code's, by its
			// second way in; the camera code is where the ramp part has it.
			if rel32(gp, gapAt, offGapOwner) != rel32(sec[0x10f0:], uint32(code.rva)+0x10f0, offRampOwner) || rel32(gp, gapAt, offGapRay) != k.ray || rel32(gp, gapAt, offGapKeep) != gl.keep || rel32(gp, gapAt, offGapBack) != gl.back {
				t.Fatalf("%s: what the floor gap piece calls and leads to", k.name)
			}
			if rel32(sp, seamAt, offSeamValidate) != k.validate || rel32(sp, seamAt, offSeamQuery) != k.query {
				t.Fatalf("%s: what the floor seam piece calls", k.name)
			}
			// What each earlier build left reads as an update, and one Apply
			// names the camera fix alone and gives this file.
			o := []Options{defaultOptions, everything}[i]
			for label, c := range map[string]struct {
				change func(w *payload)
				want   string
				adds   string
			}{
				"the second test build":       {func(w *payload) { w.Gap, w.Seam = false, false }, []string{second.usual, second.all}[i], gapPart + " and " + seamPart},
				"the first test build":        {func(w *payload) { w.Ramp, w.Gap, w.Seam = false, false, false }, []string{bossBuilds[im.k].usual, bossBuilds[im.k].all}[i], rampPart + ", " + gapPart + " and " + seamPart},
				"version 0.1.16":              {func(w *payload) { w.Boss, w.Ramp, w.Gap, w.Seam = false, false, false, false }, []string{cameraBuilds[im.k].usual, cameraBuilds[im.k].all}[i], bossPart + ", " + rampPart + ", " + gapPart + " and " + seamPart},
				"a build with the seam alone": {func(w *payload) { w.Gap = false }, []string{k.seamOnly, ""}[i], gapPart},
				"a build with the gap alone":  {func(w *payload) { w.Seam = false }, []string{k.gapOnly, ""}[i], seamPart},
			} {
				w := ad.w
				c.change(&w)
				old := mustAdd(t, ad.core, w)
				if c.want != "" && digest(old) != c.want {
					t.Fatalf("%s: %s: the file is %s", k.name, label, digest(old))
				}
				fs := releaseFixes(old, mustAnalyze(t, old))
				if f := fs[rowCamera]; f.Status != ready || !f.Update || rowText(fs, nil, rowCamera, o) != "Update ready" || !strings.Contains(f.Detail, "This version adds "+c.adds+";") {
					t.Fatalf("%s: %s: %+v", k.name, label, f)
				}
				for r, f := range fs {
					if r != rowCamera && f.Status != applied && !(r == rowLAA && i == 0) {
						t.Fatalf("%s: %s: row %d (%s) reads %s", k.name, label, r, f.Name, f.Status)
					}
				}
				up, names, e := buildReleaseBundle(old, mustAnalyze(t, old), o)
				if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, out) {
					t.Fatalf("%s: %s brought up to date: %v %v", k.name, label, e, names)
				}
			}
			// Installed: the row says so in no more words than before, and
			// there is nothing left to do.
			after := releaseFixes(out, mustAnalyze(t, out))
			if f := after[rowCamera]; f.Status != applied || f.Update || len(f.Detail) > 161 ||
				f.Detail != "The camera code, its three parts and the floor seam code are in .xxlcode (0x1426 of 0x2000 bytes in use), reached from 14 places; state: 0x200 bytes of .xxldata." {
				t.Fatalf("%s: %+v", k.name, f)
			}
			if again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), o); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
				t.Fatalf("%s: something left to do: %v %v", k.name, e, names)
			}
			back, got, e := strip(out)
			if e != nil || got != ad.w || !bytes.Equal(back, ad.core) {
				t.Fatalf("%s: taking it out: %v", k.name, e)
			}
			// Damage to either piece, to the jump or to the call is noticed.
			for label, off := range map[string]int{"the floor gap piece": code.raw + 0x1140 + 0x70, "the floor seam piece": code.raw + 0x1230 + 0x90, "the jump": jump + 3, "the call": call + 2} {
				b := bytes.Clone(out)
				b[off] ^= 0x01
				if f := cameraStatus(b); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
					t.Fatalf("%s: %s changed: %+v", k.name, label, f)
				}
			}
		}
		// A build whose routines differ gets the rest, and is told why.
		for label, c := range map[string]struct {
			rva  uint32
			says string
		}{
			"the validation":   {sl.validate + 0x30, " The floor seam correction cannot be added to this executable (floor validation code differs from the known builds) and is left out."},
			"the step routine": {sl.site + 0x30, " The floor seam correction cannot be added to this executable (floor step code differs from the known builds) and is left out."},
			"the ray routine":  {gl.ray + 0x20, " The floor gap correction cannot be added to this executable (camera code calls something other than the known ray routine) and is left out."},
		} {
			b := bytes.Clone(im.b)
			off, _ := p.off(int(c.rva), 1)
			b[off] ^= 0x01
			f := cameraStatus(b)
			if f.Status != ready || !strings.Contains(f.Detail, c.says) {
				t.Fatalf("%s: %s changed: %+v", k.name, label, f)
			}
			out, _, e := buildReleaseBundle(b, mustAnalyze(t, b), defaultOptions)
			if e != nil {
				t.Fatal(k.name, label, e)
			}
			if ad, e := inspect(out); e != nil || ad.w.Gap == strings.Contains(c.says, "gap") || ad.w.Seam == strings.Contains(c.says, "seam") || !ad.w.Ramp || !ad.w.Boss {
				t.Fatalf("%s: %s changed: installed %+v %v", k.name, label, ad.w, e)
			}
		}
	}
}
