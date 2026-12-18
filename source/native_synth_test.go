package main

// Native-controls tests that need no game file. The synthetic image from
// synthetic_test.go carries the six signatures, the cross-references between
// them and a relocation table, in an image of the shape the code that adds sections expects
// (eight sections, .reloc last, spare section-header space). So the whole path
// runs here: finding the hooks by signature, the refusals, section surgery,
// detours, the relocation-table rewrite, taking the patch out again, and the
// selection logic.
//
// What this cannot show is anything about the game itself. The code behind the
// signatures is pinned to the real builds (gameRecipe), so by default the
// synthetic image is refused; asGame pins it to the mock's own filler instead.
// That the signatures lead to the right places in the real executables, and
// that the output is the one that has been played, is checked by the
// private-fixture tests in native_test.go.

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"
)

// What the resolver must find in the synthetic image.
var mockNative = nativeLayout{mouseSite: mMouse, captureSite: mCapture, zoomSite: mZoom, toggle: mToggle,
	menu: mMenu, dx: mDX, fullCircle: mFull, signMask: mSignMask, wheelUp: mWheelUp, wheelDown: mWheelDown}

// mockRecipe pins the synthetic image's functions. It is worked out from the
// image's own description, not by the code under test: the bytes, with the
// operands the mock relocates and the two call displacements zeroed, followed by
// the offset of each relocated operand.
func mockRecipe() nativeRecipe {
	b := mock{}.build()
	region := func(rva, n int, relocated []int, displacements ...int) string {
		c := bytes.Clone(b[mockOff(rva) : mockOff(rva)+n])
		for _, z := range append(append([]int{}, relocated...), displacements...) {
			copy(c[z:z+4], make([]byte, 4))
		}
		for _, z := range relocated {
			c = binary.LittleEndian.AppendUint32(c, uint32(z))
		}
		return digest(c)
	}
	return nativeRecipe{
		camera:  region(mMouse, 0x215, []int{0x07, 0x0e, 0x23, 0x41, 0x9f}, 0xec, 0x10c),
		capture: region(mCapture, 0x173, []int{0xc2}),
		toggle:  region(mToggle, 0x22b, []int{0x8f}),
		rotate:  region(mRotate, 0x40, nil),
		input:   region(mInput, 0x40, nil),
	}
}

// asGame makes the synthetic image count as the game until the test ends.
func asGame(t testing.TB) {
	t.Helper()
	saved, plan, third, fourth := recipe, camera, boss, ramp
	recipe, camera, boss, ramp = mockRecipe(), mockCamera(), mockBossPlan(), mockRampPlan()
	t.Cleanup(func() { recipe, camera, boss, ramp = saved, plan, third, fourth })
}

// What the camera resolver must find in the synthetic image.
var mockCam = cameraLayout{
	site: [9]uint32{mCamUpdate + 0x10, mCamUpdate + 0x18, mCamUpdate + 0x20, mCamPlace + 0x15, mCamFocus + 0x10, mCamFocus + 0x20, mCamManager + 0x10, mCamManager + 0x18, mCamManager + 0x20},
	ja:   mCamPlace + 0x28, jne: mCamFocus + 0x2c, skip: mCamFocus + 0x2c, collide: mCamCollide, table: mCamTable, root: mMenu, manager: mCamManager,
}

// And what the resolver of the boss camera's release must find there.
var mockBoss = bossLayout{site: mBossSector + 0x15, call: mCamManager + 0x0a, blend: mBossBlend, axis: mBossTable}

// And the resolver of the ramp ceiling code.
var mockRamp = rampLayout{site: mRamp + 0x25, cont: mRamp + 0x2f}

// mockRampPlan is the plan of the synthetic image's stand-ins for what the
// ramp ceiling code relies on, worked out from the image's description like
// the others: the routine's bytes with its two relocated operands and the
// call that leaves it zeroed, the operands' places appended.
func mockRampPlan() rampPlan {
	b := mock{}.build()
	region := func(rva, n int, relocated []int, far ...int) string {
		c := bytes.Clone(b[mockOff(rva) : mockOff(rva)+n])
		for _, z := range append(slices.Clone(relocated), far...) {
			copy(c[z:z+4], make([]byte, 4))
		}
		for _, z := range relocated {
			c = binary.LittleEndian.AppendUint32(c, uint32(z))
		}
		return digest(c)
	}
	return rampPlan{
		sig:  "55 8B EC 81 EC A0 00 00 00 57 8B F9 56 8B 35",
		span: 0x40,
		far:  []int{0x14},
		sum:  region(mRamp, 0x40, []int{0x0f, 0x21}, 0x14),
		site: 0x25,
		cont: 0x2f,
		root: 0x0f,

		limit:     0x21,
		clearance: 0x3c23d70a,

		probe:    []int{0x14},
		sumProbe: region(mRampProbe, calleeSpan, nil),

		call: 0x28,
	}
}

// mockBossPlan is the plan of the synthetic image's stand-ins for what the
// boss camera's release relies on, worked out from the image's description
// like mockCamera.
func mockBossPlan() bossPlan {
	b := mock{}.build()
	region := func(rva, n int, relocated []int, far ...int) string {
		c := bytes.Clone(b[mockOff(rva) : mockOff(rva)+n])
		for _, z := range append(slices.Clone(relocated), far...) {
			copy(c[z:z+4], make([]byte, 4))
		}
		for _, z := range relocated {
			c = binary.LittleEndian.AppendUint32(c, uint32(z))
		}
		return digest(c)
	}
	return bossPlan{
		sigSector:  "53 8B DC 83 EC 08 83 E4 F8 A1",
		spanSector: 0x30,
		farSector:  []int{0x11},
		sumSector:  region(mBossSector, 0x30, []int{0x0a}, 0x11),
		site:       0x15,
		root:       0x0a,
		reading:    0x11,
		sumReading: region(mBossReading, calleeSpan, nil),

		call:     0x0a,
		sumBlend: region(mBossBlend, calleeSpan, nil),

		sigMake:    "51 6A 4C 8B D0 C7 02 ?? ?? ?? ?? 8B C2 C3",
		offMake:    0x07,
		slot:       4,
		sigUpdate:  "55 8B EC 51 56 57 8B F9 83 7F 44 00",
		spanUpdate: 0x20,
		sumUpdate:  region(mBossUpdate, 0x20, nil),
	}
}

// mockCamera is the plan of the synthetic image's camera routines: short ones,
// each with what the camera fix displaces at a place of its own. Like
// mockRecipe it is worked out from the image's description: the bytes of each
// routine, the one address in them that Windows fixes up zeroed and its place
// appended, the one call that leaves them zeroed.
func mockCamera() cameraPlan {
	b := mock{}.build()
	region := func(rva, n int, zeroed ...int) string {
		c := bytes.Clone(b[mockOff(rva) : mockOff(rva)+n])
		for _, z := range zeroed {
			copy(c[z:z+4], make([]byte, 4))
		}
		if rva == mCamPlace {
			c = append(c, 0x0c, 0, 0, 0)
		}
		return digest(c)
	}
	return cameraPlan{
		sig:  [4]string{"55 8B EC 83 EC 38 53 56 57 8B F9", "55 8B EC 81 EC 8C 01 00 00 8B D1 A1", "55 8B EC 83 EC 68 56 8B F1", "55 8B EC 83 EC 60 53 8B D9"},
		span: [4]int{0x30, 0x30, 0x30, 0x30},
		far:  [4][]int{nil, {0x11}, nil, nil},
		sum:  [4]string{region(mCamUpdate, 0x30), region(mCamPlace, 0x30, 0x0c, 0x11), region(mCamFocus, 0x30), region(mCamManager, 0x30)},
		site: [9]int{0x10, 0x18, 0x20, 0x15, 0x10, 0x20, 0x10, 0x18, 0x20},
		skip: 0x2c,
		root: 0x0c,

		spanCollide: 0x20,
		sumCollide:  region(mCamCollide, 0x20),

		sigTable: gameCamera.sigTable,
		offTable: gameCamera.offTable,
	}
}

func mustResolve(t *testing.T, b []byte) (nativeLayout, error) {
	t.Helper()
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	return resolveNative(p)
}

func mockCore(t *testing.T) []byte {
	t.Helper()
	stock := mock{}.build()
	core, _, e := buildBundle(stock, mustAnalyze(t, stock))
	if e != nil {
		t.Fatal(e)
	}
	return core
}

func put(b []byte, rva int, v uint32) { binary.LittleEndian.PutUint32(b[mockOff(rva):], v) }

type rawSection struct {
	name                          string
	vsize, rva, rsize, raw, flags uint32
}
type rawImage struct {
	opt                                         int
	sectionAlign, fileAlign, imageSize, headers uint32
	relocRVA, relocSize                         uint32
	sections                                    []rawSection
}

// readRaw parses the headers independently of parsePE, straight from the layout
// in the PE specification.
func readRaw(t *testing.T, b []byte) rawImage {
	t.Helper()
	le := binary.LittleEndian
	h := int(le.Uint32(b[60:]))
	o := h + 24
	n := int(le.Uint16(b[h+6:]))
	im := rawImage{opt: o, sectionAlign: le.Uint32(b[o+32:]), fileAlign: le.Uint32(b[o+36:]), imageSize: le.Uint32(b[o+56:]),
		headers: le.Uint32(b[o+60:]), relocRVA: le.Uint32(b[o+136:]), relocSize: le.Uint32(b[o+140:])}
	table := o + int(le.Uint16(b[h+20:]))
	if table+40*n > int(im.headers) {
		t.Fatalf("section table ends at %#x, beyond SizeOfHeaders %#x", table+40*n, im.headers)
	}
	for i := 0; i < n; i++ {
		s := table + 40*i
		im.sections = append(im.sections, rawSection{strings.TrimRight(string(b[s:s+8]), "\x00"), le.Uint32(b[s+8:]), le.Uint32(b[s+12:]), le.Uint32(b[s+16:]), le.Uint32(b[s+20:]), le.Uint32(b[s+36:])})
	}
	return im
}

// checkLoaderRules applies the layout rules the Windows image loader enforces:
// sections start right after the headers, are contiguous and aligned in memory,
// their file data is sector-aligned and inside the file, and SizeOfImage ends
// exactly at the last section.
func checkLoaderRules(t *testing.T, b []byte) rawImage {
	t.Helper()
	im := readRaw(t, b)
	up := func(v, a uint32) uint32 { return (v + a - 1) / a * a }
	next := up(im.headers, im.sectionAlign)
	for _, s := range im.sections {
		if s.rva != next {
			t.Fatalf("%s: virtual address %#x, loader expects %#x (sections must be contiguous)", s.name, s.rva, next)
		}
		span := s.vsize
		if span == 0 {
			span = s.rsize
		}
		if span == 0 {
			t.Fatalf("%s: empty in memory and on disk", s.name)
		}
		next += up(span, im.sectionAlign)
		if s.rsize > 0 {
			if s.raw%im.fileAlign != 0 || s.rsize%im.fileAlign != 0 {
				t.Fatalf("%s: raw data not file-aligned (%#x, %#x)", s.name, s.raw, s.rsize)
			}
			if uint64(s.raw)+uint64(s.rsize) > uint64(len(b)) || s.raw < im.headers {
				t.Fatalf("%s: raw data outside the file or inside the headers", s.name)
			}
		}
	}
	if im.imageSize != next {
		t.Fatalf("SizeOfImage %#x, sections end at %#x", im.imageSize, next)
	}
	return im
}

// mapImage lays the file out as the loader would at its preferred base.
func mapImage(im rawImage, b []byte) []byte {
	m := make([]byte, im.imageSize)
	copy(m, b[:im.headers])
	for _, s := range im.sections {
		n := min(s.rsize, s.vsize)
		copy(m[s.rva:], b[s.raw:s.raw+n])
	}
	return m
}

// relocate applies the base-relocation directory for a load at preferred+delta
// and returns how many HIGHLOW fixups it applied.
func relocate(t *testing.T, im rawImage, m []byte, delta uint32) int {
	t.Helper()
	le := binary.LittleEndian
	applied := 0
	seen := map[uint32]bool{}
	dir := m[im.relocRVA : im.relocRVA+im.relocSize]
	for pos := 0; pos < len(dir); {
		page, size := le.Uint32(dir[pos:]), int(le.Uint32(dir[pos+4:]))
		if size < 8 || size%4 != 0 || pos+size > len(dir) {
			t.Fatalf("relocation block at %#x: bad size %d", pos, size)
		}
		for i := pos + 8; i < pos+size; i += 2 {
			e := le.Uint16(dir[i:])
			switch e >> 12 {
			case 0: // IMAGE_REL_BASED_ABSOLUTE: padding
			case 3: // IMAGE_REL_BASED_HIGHLOW
				at := page + uint32(e&0xfff)
				if seen[at] {
					t.Fatalf("address %#x relocated twice", at)
				}
				seen[at] = true
				le.PutUint32(m[at:], le.Uint32(m[at:])+delta)
				applied++
			default:
				t.Fatalf("unexpected relocation type %d", e>>12)
			}
		}
		pos += size
	}
	return applied
}

func TestSyntheticResolve(t *testing.T) {
	// The signatures all match, but the code around them is not the game's.
	if _, e := mustResolve(t, mock{}.build()); e == nil || !strings.Contains(e.Error(), "camera code differs from the known builds") {
		t.Fatal("look-alike accepted:", e)
	}
	asGame(t)
	// Found the same way whatever else is or is not installed: each fix stands on
	// its own signature.
	for label, m := range map[string]mock{"stock": {}, "performance already patched": {perfPatched: true}, "4 GB flag set": {laa: true},
		"keyboard loop not recognised": {dupPoll: true}, "no product name": {noName: true}, "neither core signature": {noPoll: true, noPerf: true}} {
		b := m.build()
		if l, e := mustResolve(t, b); e != nil || l != mockNative {
			t.Fatalf("%s: %+v %v", label, l, e)
		}
		if f := nativeStatus(b); f.Status != ready || f.Detail == "" {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	if l, e := mustResolve(t, mockCore(t)); e != nil || l != mockNative {
		t.Fatal("after the core fixes:", l, e)
	}
	// Addresses are read from the image, not assumed: move one and the layout follows.
	moved := mock{}.build()
	put(moved, mMouse+0x23, mBase+mData+0x100)
	want := mockNative
	want.menu = mData + 0x100
	if l, e := mustResolve(t, moved); e != nil || l != want {
		t.Fatal("moved address:", l, e)
	}
	// Data that only exists in memory (beyond the section's bytes on disk) is fine.
	bss := mock{}.build()
	put(bss, mMouse+0x23, mBase+mEmpty+0x800)
	if l, e := mustResolve(t, bss); e != nil || l.menu != mEmpty+0x800 {
		t.Fatal("address in uninitialised data:", l, e)
	}
}

func TestResolveRefusals(t *testing.T) {
	asGame(t)
	copyTo := func(dst, src, n int) func([]byte) {
		return func(b []byte) { copy(b[mockOff(dst):], bytes.Clone(b[mockOff(src):mockOff(src)+n])) }
	}
	flip := func(rva int) func([]byte) { return func(b []byte) { b[mockOff(rva)] ^= 1 } }
	point := func(rva int, v uint32) func([]byte) { return func(b []byte) { put(b, rva, v) } }
	disp := func(site, target int) uint32 { return uint32(int32(target - (site + 4))) }
	unrelocate := func(rva int) func([]byte) {
		return func(b []byte) { binary.LittleEndian.PutUint16(b[mockRelocEntry(rva):], 0) }
	}
	const o = 0x40 + 24
	for _, c := range []struct {
		label, want string
		change      func([]byte)
	}{
		// A signature must lead to exactly one place.
		{"second mouse-look site", "mouse-look signature found 2 times", copyTo(mSpare, mMouse, 0x37)},
		{"second mouse-update function", "cursor-capture signature found 2 times", copyTo(mSpare, mCapture, 50)},
		{"second capture routine", "capture-routine signature found 2 times", copyTo(mSpare, mToggle, 48)},
		{"second wheel update", "wheel signature found 2 times", copyTo(mSpare, mWheel, 29)},
		{"no mouse-look site", "mouse-look signature found 0 times", flip(mMouse)},
		{"no mouse-update function", "cursor-capture signature found 0 times", flip(mCapture + 20)},
		{"no capture routine", "capture-routine signature found 0 times", flip(mToggle + 43)},
		{"no wheel update", "wheel signature found 0 times", flip(mWheel + 28)},
		{"re-entry point differs", "camera code after the mouse hook does not match", flip(mMouse + 0x9b + 8)},
		{"re-entry instruction differs", "camera code after the mouse hook does not match", flip(mMouse + 0xb5)},
		{"zoom step differs", "camera code after the mouse hook does not match", flip(mMouse + 0x18d)},
		{"zoom hook differs", "camera code after the mouse hook does not match", flip(mZoom + 7)},
		// An operand only counts as an address if the image relocates it.
		{"sign mask not relocated", "sign mask: operand is not a relocated address", unrelocate(mMouse + 0x07)},
		{"game state not relocated", "game state: operand is not a relocated address", unrelocate(mMouse + 0x23)},
		{"full circle not relocated", "full circle: operand is not a relocated address", unrelocate(mMouse + 0x9f)},
		{"mouse delta not relocated", "mouse delta: operand is not a relocated address", unrelocate(mCapture + 0xc2)},
		{"wheel-up flags not relocated", "wheel-up flags: operand is not a relocated address", unrelocate(mWheel + 0x02)},
		{"wheel-down flags not relocated", "wheel-down flags: operand is not a relocated address", unrelocate(mWheel + 0x11)},
		// ... and points at the right kind of memory.
		{"game state in read-only data", "game state: address is not in the expected kind of section", point(mMouse+0x23, mBase+mSignMask)},
		{"sign mask in writable data", "sign mask: address is not in the expected kind of section", point(mMouse+0x07, mBase+mDX)},
		{"mouse delta in code", "mouse delta: address is not in the expected kind of section", point(mCapture+0xc2, mBase+mSpare)},
		{"sign mask in code", "sign mask: address is not in the expected kind of section", point(mMouse+0x07, mBase+mSpare)},
		{"full circle below the image", "full circle: address below the image", point(mMouse+0x9f, 0x1000)},
		{"wheel flags beyond the image", "wheel-up flags: address is not in the expected kind of section", point(mWheel+0x02, mBase+mImage+0x1000)},
		// The cross-checks between the signatures.
		{"two sign masks", "camera code reads two different sign masks", point(mMouse+0x41, mBase+mFull)},
		{"capture routine writes another delta", "capture routine and mouse update disagree on the mouse delta", point(mToggle+0x8f, mBase+mMenu)},
		{"wheel flags not one record apart", "wheel flag addresses are inconsistent", point(mWheel+0x11, mBase+mWheelUp+4)},
		{"earlier read is of something else", "wheel flag addresses are inconsistent", point(mWheel-0x5e, mBase+mMenu)},
		// The two constants must hold what the stubs assume.
		{"full circle is zero", "full circle: unexpected value", point(mFull, 0)},
		{"full circle is 180", "full circle: unexpected value", point(mFull, 0x43340000)},
		{"sign mask cleared", "sign mask: unexpected value", point(mSignMask, 0)},
		{"sign mask, last lane", "sign mask: unexpected value", point(mSignMask+12, 0)},
		{"full circle is not in the file", "full circle: not initialised data", func(b []byte) {
			binary.LittleEndian.PutUint32(b[o+224+5*40+8:], 0x1000) // .pad1 larger in memory than on disk
			put(b, mMouse+0x9f, mBase+mPad1+0x800)
		}},
		// The two calls whose displacements are not part of the function's hash must
		// still reach the known routines.
		{"rotation call sent into the headers", "camera code calls something other than the known rotation routine", point(mMouse+0xec, disp(mMouse+0xec, 0x100))},
		{"rotation call sent to other code", "camera code calls something other than the known rotation routine", point(mMouse+0xec, disp(mMouse+0xec, mSpare))},
		{"rotation call sent to the other routine", "camera code calls something other than the known rotation routine", point(mMouse+0xec, disp(mMouse+0xec, mInput))},
		{"rotation call sent past the image", "camera code calls something other than the known rotation routine", point(mMouse+0xec, 0x7fff0000)},
		{"rotation routine changed", "camera code calls something other than the known rotation routine", flip(mRotate + 6)},
		{"rotation routine changed, last pinned byte", "camera code calls something other than the known rotation routine", flip(mRotate + 0x3f)},
		{"zoom-input call sent into the headers", "camera code calls something other than the known zoom-input routine", point(mMouse+0x10c, disp(mMouse+0x10c, 0x100))},
		{"zoom-input routine changed", "camera code calls something other than the known zoom-input routine", flip(mInput)},
		// A relocated operand must be where the known builds have one: an operand
		// that is zero and no longer relocated would otherwise look the same.
		{"operand reads zero and is no longer relocated", "camera code differs from the known builds", func(b []byte) {
			put(b, mMouse+0x0e, 0)
			binary.LittleEndian.PutUint16(b[mockRelocEntry(mMouse+0x0e):], 0)
		}},
		// The rest of each function, beyond the signature bytes.
		{"camera function body", "camera code differs from the known builds", flip(mMouse + 0x60)},
		{"call replaced by a jump", "camera code differs from the known builds", flip(mMouse + 0xeb)},
		{"camera function, last byte", "camera code differs from the known builds", flip(mMouse + 0x214)},
		{"mouse-update function body", "mouse-update code differs from the known builds", flip(mCapture + 0x100)},
		{"mouse-update function, last byte", "mouse-update code differs from the known builds", flip(mCapture + 0x172)},
		{"capture routine returns without removing its argument", "capture-routine code differs from the known builds", func(b []byte) { b[mockOff(mToggle+0x228)] = 0xc3 }},
		{"capture routine, early exit", "capture-routine code differs from the known builds", flip(mToggle + 0x1ff)},
		{"capture routine, last byte", "capture-routine code differs from the known builds", flip(mToggle + 0x22a)},
		// A relocation where the known builds have none shows up the same way.
		{"extra relocation in the camera function", "camera code differs from the known builds", func(b []byte) {
			binary.LittleEndian.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mMouse+0x70-mText)))
		}},
		{"extra relocation on bytes that read zero", "camera code differs from the known builds", func(b []byte) {
			put(b, mMouse+0x70, 0)
			binary.LittleEndian.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mMouse+0x70-mText)))
		}},
		// A relocation table that cannot be read.
		{"relocation block size", "invalid reloc block", func(b []byte) { binary.LittleEndian.PutUint32(b[mockOff(mReloc)+4:], 6) }},
		{"relocation table cut short", "truncated reloc block", func(b []byte) { binary.LittleEndian.PutUint32(b[o+140:], mRelocSize-16) }},
		{"no relocation table", "invalid relocation directory", func(b []byte) { binary.LittleEndian.PutUint32(b[o+140:], 0) }},
	} {
		b := mock{}.build()
		c.change(b)
		_, e := mustResolve(t, b)
		if e == nil || !strings.Contains(e.Error(), c.want) {
			t.Fatalf("%s: got %v, want an error mentioning %q", c.label, e, c.want)
		}
		f := nativeStatus(b)
		if f.Status != unsupported || !strings.Contains(f.Detail, c.want) {
			t.Fatalf("%s: status %+v", c.label, f)
		}
		// Apply still installs what it can and leaves the native part alone.
		a, e := analyze(b)
		if e != nil {
			continue
		}
		out, names, e := buildReleaseBundle(b, a, fullBundle)
		if e != nil || mouseStatus(out).Found || strings.Contains(strings.Join(names, ","), nativeName) || len(out) != len(b) && len(out) != len(b)+0x1200 {
			t.Fatalf("%s: fallback %v %v", c.label, e, names)
		}
	}
	// Differences that do not matter: where the two called routines are (they sit
	// at different distances in the real builds), the byte after each pinned span,
	// and anything in the rest of the file.
	moved := func(routine, site int) func([]byte) {
		return func(b []byte) {
			copy(b[mockOff(mSpare+0x80):], bytes.Clone(b[mockOff(routine):mockOff(routine)+0x40]))
			put(b, site, disp(site, mSpare+0x80))
		}
	}
	for label, change := range map[string]func([]byte){
		"rotation routine elsewhere":                          moved(mRotate, mMouse+0xec),
		"zoom-input routine elsewhere":                        moved(mInput, mMouse+0x10c),
		"byte after the pinned start of the rotation routine": flip(mRotate + 0x40),
		"byte after the camera function":                      flip(mMouse + 0x215),
		"byte after the mouse update":                         flip(mCapture + 0x173),
		"byte after the capture routine":                      flip(mToggle + 0x22b),
		"byte before the mouse hook":                          flip(mMouse - 1),
		"unrelated code":                                      flip(mSpare + 0x40),
		"unrelated data":                                      flip(mPad1 + 0x10),
		"signature bytes in a data section":                   copyTo(mPad1+0x40, mWheel, 29),
	} {
		b := mock{}.build()
		change(b)
		if l, e := mustResolve(t, b); e != nil || l != mockNative {
			t.Fatalf("%s: %+v %v", label, l, e)
		}
	}
}

func TestSyntheticNativeSelection(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	fs := releaseFixes(stock, a)
	if fs[rowNative].Status != ready {
		t.Fatal(fs[rowNative])
	}
	for o, want := range map[Options]int{{}: 3, {LAA: true}: 4, {Native: true}: 4, {LAA: true, Native: true}: 5} {
		if planCount(fs, o) != want {
			t.Fatalf("%+v: plan %d, want %d", o, planCount(fs, o), want)
		}
	}
	// As the patcher starts: the camera fix, mouse controls and the default
	// controls included, the 4 GB flag offered.
	if planCount(fs, defaultOptions) != 6 || rowText(fs, nil, rowCamera, defaultOptions) != "Ready to install" || rowText(fs, nil, rowCamera, Options{}) != "Not selected" || rowText(fs, nil, rowNative, defaultOptions) != "Ready to install" || rowText(fs, nil, rowControls, defaultOptions) != "Ready to install" ||
		rowText(fs, nil, rowLAA, defaultOptions) != "Not selected" || rowText(fs, nil, rowNative, Options{}) != "Not selected" {
		t.Fatal("default selection")
	}
	started, names, e := buildReleaseBundle(stock, a, defaultOptions)
	if e != nil || len(names) != 6 || names[2] != pacingName || names[3] != cameraName || names[4] != nativeName || names[5] != controlsName || started[0x40+22]&0x20 != 0 {
		t.Fatal(e, names)
	}
	// The rest of this test is about the mouse controls and the 4 GB flag.
	nat, names, e := buildReleaseBundle(stock, a, Options{Native: true})
	if e != nil || len(names) != 4 || names[3] != nativeName || nat[0x40+22]&0x20 != 0 {
		t.Fatal(e, names)
	}
	checkLoaderRules(t, nat)
	an := mustAnalyze(t, nat)
	fn := releaseFixes(nat, an)
	if statuses(an) != [4]string{applied, applied, applied, ready} || fn[rowNative].Status != applied {
		t.Fatal(fn)
	}
	if s := summary(fn, aspectStatus(nat), mouseStatus(nat), installState{base: "x"}, Options{Native: true}, false, savedNone); s != "All selected changes are applied. No changes needed." {
		t.Fatal(s)
	}
	// Both boxes unticked: no header flag, and of the sections only the two the
	// engine timing fix needs, for code and for data. The relocation table is
	// where it was.
	plain, names, e := buildReleaseBundle(stock, a, Options{})
	if e != nil || len(names) != 3 || len(plain) != len(stock)+0x1200 || plain[0x40+22]&0x20 != 0 {
		t.Fatal(e, names)
	}
	if im := checkLoaderRules(t, plain); len(im.sections) != 10 || im.sections[8].name != ".xxlcode" || im.sections[9].name != ".xxldata" || im.relocRVA != mReloc || im.relocSize != mRelocSize {
		t.Fatalf("%+v", im.sections)
	}
	// The same image is reached by installing the core fixes first and adding the
	// mouse controls on a later run (the upgrade path from an earlier release),
	// or the mouse controls first and the core fixes later.
	later, names, e := buildReleaseBundle(plain, mustAnalyze(t, plain), Options{Native: true})
	if e != nil || len(names) != 1 || !bytes.Equal(later, nat) {
		t.Fatal("upgrade path differs", e, names)
	}
	alone, e := addNative(stock, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	first, names, e := buildReleaseBundle(alone, mustAnalyze(t, alone), Options{})
	if e != nil || len(names) != 3 || !bytes.Equal(first, nat) {
		t.Fatal("mouse controls first, core fixes later differs", e, names)
	}
	// Adding the flag afterwards gives exactly the everything-ticked image.
	full, names, e := buildReleaseBundle(stock, a, fullBundle)
	if e != nil || len(names) != 5 {
		t.Fatal(e, names)
	}
	add, names, e := buildReleaseBundle(nat, an, Options{LAA: true})
	if e != nil || len(names) != 1 || !bytes.Equal(add, full) {
		t.Fatal("adding the flag after native controls differs", e, names)
	}
	af := mustAnalyze(t, full)
	ff := releaseFixes(full, af)
	if !releaseInstalled(ff[:rowControls]) || planCount(ff, fullBundle) != 0 || releaseInstalled(ff) {
		t.Fatal(ff)
	}
	again, names, e := buildReleaseBundle(full, af, fullBundle)
	if e != nil || len(names) != 0 || !bytes.Equal(again, full) {
		t.Fatal("not idempotent", e, names)
	}
	// Through the transaction layer, and back to the game as found.
	thereAndBack(t, stock, nat)
}

// Available means installable. An image the signatures accept but the installer
// cannot extend is reported as not offered, with the reason, and Apply still
// installs the other fixes.
func TestInstallNativeRefusals(t *testing.T) {
	asGame(t)
	const o = 0x40 + 24
	le := binary.LittleEndian
	for _, c := range []struct {
		label, want string
		timer       bool // the engine timing fix, which adds no relocations, is still offered
		change      func([]byte) []byte
	}{
		// No room left in the header for three more section headers.
		{"occupied header space", "no section header space", false, func(b []byte) []byte { b[o+224+8*40+5] = 1; return b }},
		{"room for two section headers", "no section header space", false, func(b []byte) []byte { b[o+224+10*40+39] = 1; return b }},
		// A certificate table named in the header, wherever it says it is: the
		// sections would go where a signature belongs, and it would no longer hold.
		{"certificate table in the header", "unexpected native PE layout", false, func(b []byte) []byte {
			le.PutUint32(b[o+128:], 0x400)
			le.PutUint32(b[o+132:], 8)
			return b
		}},
		{"certificate table, size alone", "unexpected native PE layout", false, func(b []byte) []byte { le.PutUint32(b[o+132:], 8); return b }},
		// A file alignment other than the game's: the layout is worked out for
		// 0x200. (Another section alignment is refused too, but an image has to
		// be built for it from the start: with this one the parser, which wants
		// the sections to fill the image at the alignment stated, says no first.)
		{"another file alignment", "unexpected native PE layout", false, func(b []byte) []byte { le.PutUint32(b[o+36:], 0x400); return b }},
		// The headers end before there is room for three more section headers,
		// although the bytes after them happen to be zero.
		{"headers end before the room", "no section header space", false, func(b []byte) []byte { le.PutUint32(b[o+60:], uint32(o+224+8*40+119)); return b }},
		// The last section is not the relocation section by name.
		{"last section under another name", "unexpected overlay", false, func(b []byte) []byte { copy(b[o+224+7*40:], ".rel0c\x00\x00"); return b }},
		// Data after the last section (for example a signature or installer payload).
		{"overlay", "unexpected overlay", false, func(b []byte) []byte { return append(b, 0) }},
		{"image larger than its sections", "unexpected image size or relocation directory", false, func(b []byte) []byte { le.PutUint32(b[o+56:], mImage+0x1000); return b }},
		// Installable, but the result could not be told apart from a foreign patch
		// afterwards: an (empty) relocation block for a page beyond the image looks
		// like one of the patch's own. Never write what would not be recognised.
		{"relocation block beyond the image", "could not be taken out again cleanly", true, func(b []byte) []byte {
			at := mockOff(mReloc) + mRelocSize
			le.PutUint32(b[at:], mImage)
			le.PutUint32(b[at+4:], 8)
			le.PutUint32(b[o+140:], mRelocSize+8)
			return b
		}},
		{"relocation table not at the start of .reloc", "unexpected image size or relocation directory", false, func(b []byte) []byte {
			// The same table four bytes further in, behind an empty first slot.
			at := mockOff(mReloc)
			copy(b[at+4:], bytes.Clone(b[at:at+mRelocSize]))
			copy(b[at:], make([]byte, 4))
			le.PutUint32(b[o+136:], mReloc+4)
			return b
		}},
	} {
		b := c.change(mock{}.build())
		if l, e := mustResolve(t, b); e != nil || l != mockNative {
			t.Fatalf("%s: the signatures should still resolve: %v", c.label, e)
		}
		if _, e := addNative(b, defaultMouse); e == nil || !strings.Contains(e.Error(), c.want) {
			t.Fatalf("%s: got %v, want an error mentioning %q", c.label, e, c.want)
		}
		f := nativeStatus(b)
		if f.Status != unsupported || !strings.Contains(f.Detail, c.want) {
			t.Fatalf("%s: %+v", c.label, f)
		}
		// What needs no sections still goes in. The engine timing fix needs two,
		// for code and data, so it is offered only where the mouse code's third,
		// the relocation table, was the one thing in the way.
		a := mustAnalyze(t, b)
		timing := a.Fixes[rowPacing]
		if c.timer != (timing.Status == ready) || !c.timer && !strings.Contains(timing.Detail, "The timer request cannot be added to this executable: "+c.want) {
			t.Fatalf("%s: %+v", c.label, timing)
		}
		out, names, e := buildReleaseBundle(b, a, fullBundle)
		if e != nil || c.timer && (len(names) != 4 || len(out) != len(b)+0x1200) || !c.timer && (len(names) != 3 || len(out) != len(b)) {
			t.Fatalf("%s: the other fixes should still install: %v %v", c.label, e, names)
		}
	}
	// The detours themselves re-check what they are about to displace.
	core := bare(t, mock{})
	p := mustParse(t, core)
	wrong := mockNative
	wrong.captureSite = mZoom
	if e := detour(p, bytes.Clone(core), wrong, mousePlaces{}); e == nil || !strings.Contains(e.Error(), "hook signature mismatch") {
		t.Fatal("wrong hook site:", e)
	}
	// So does a redirected call or jump: it must lead where it is expected to.
	if e := redirect(p, bytes.Clone(core), mEntry+6, mCookie, mImage+0x10); e == nil || !strings.Contains(e.Error(), "does not lead where it is expected to") {
		t.Fatal("redirected a jump that leads somewhere else:", e)
	}
	if e := redirect(p, bytes.Clone(core), mImage+0x100, mMain, mImage+0x10); e == nil {
		t.Fatal("redirected something outside the image")
	}
	// The mouse code needs the relocation it is about to retire ...
	noReloc := bytes.Clone(core)
	le.PutUint16(noReloc[mockRelocEntry(mMouse+0x07):], 0)
	if _, e := inject(noReloc, payload{Mouse: true, M: defaultMouse}); e == nil || !strings.Contains(e.Error(), "sign mask: operand is not a relocated address") {
		t.Fatal("missing relocation:", e)
	}
	if _, e := nativeRelocs(core[mockOff(mReloc):mockOff(mReloc)+mRelocSize], mMouse+0x08, nil); e == nil || !strings.Contains(e.Error(), "expected one original detour relocation") {
		t.Fatal("no relocation to retire:", e)
	}
	// ... and both kinds of code only know the game's preferred base.
	rebased := bytes.Clone(core)
	le.PutUint32(rebased[o+28:], 0x500000)
	for _, w := range []payload{{Timer: true}, {Mouse: true, M: defaultMouse}} {
		if _, e := inject(rebased, w); e == nil || !strings.Contains(e.Error(), "unexpected native PE layout") {
			t.Fatal("other image base:", e)
		}
	}
}

// Found by the fuzz target. A broken import descriptor named a DLL at an address
// just past the image, where the new sections land. Installing the mouse
// controls made that address readable, and the keyboard fix went from
// unsupported to available as a side effect, so a second Apply would have done
// more than the first one showed. Apply re-reads the finished image and refuses.
func TestOneChangeMustNotAlterAnotherRow(t *testing.T) {
	asGame(t)
	b := mock{}.build()
	put(b, mRdata+12, mImage+0x1000) // KERNEL32's name: inside what will be .xxldata
	a := mustAnalyze(t, b)
	fs := releaseFixes(b, a)
	if a.Fixes[0].Status != unsupported || fs[rowNative].Status != ready {
		t.Fatal(a.Fixes[0], fs[rowNative])
	}
	if _, _, e := buildReleaseBundle(b, a, Options{Native: true}); e == nil || !strings.Contains(e.Error(), "cannot verify Keyboard input fix after patching") {
		t.Fatal("side effect on the keyboard row accepted:", e)
	}
	// Without the mouse controls nothing interferes, and what does not need the
	// import table still installs: here the aspect ratio. (The three essential
	// fixes all read imports, and none of them is offered.)
	out, names, e := buildReleaseBundle(b, a, Options{Aspect: 2.4})
	if e != nil || len(names) != 1 || statuses(mustAnalyze(t, out)) != [4]string{unsupported, unsupported, unsupported, ready} {
		t.Fatal(e, names)
	}
}

// verifyBundle is the last look at an image before Apply writes it. It is given
// finished images that do not match the plan, which the builder itself never
// produces, to show that each mismatch is caught.
func TestVerifyBundle(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	before := releaseFixes(stock, a)
	wide := float32(43) / 18
	o := Options{LAA: true, Native: true, Aspect: wide}
	good, _, e := buildReleaseBundle(stock, a, o)
	if e != nil || verifyBundle(stock, before, mouseStatus(stock), good, o) != nil {
		t.Fatal(e)
	}
	at := mockOff(mAspect) + 6
	disp := func(target, next int) []byte { return b32(uint32(target - next)) }
	for label, c := range map[string]struct {
		o      Options
		change func(out []byte) []byte
		want   string
	}{
		"aspect ratio selected but not written":    {o, func(out []byte) []byte { copy(out[at:], stock[at:at+4]); return out }, "cannot verify the minimum picture ratio"},
		"aspect ratio written wrongly":             {o, func(out []byte) []byte { out[at] ^= 1; return out }, "cannot verify the minimum picture ratio"},
		"aspect ratio changed though not selected": {Options{LAA: true, Native: true}, func(out []byte) []byte { return out }, "cannot verify the minimum picture ratio"},
		"aspect instruction gone from the result":  {o, func(out []byte) []byte { out[at-6] = 0x90; return out }, "cannot verify the minimum picture ratio"},
		"pump correction missing from the result": {o, func(out []byte) []byte {
			copy(out[mockOff(mPump)+0x56:], stock[mockOff(mPump)+0x56:mockOff(mPump)+0x5d])
			return out
		}, "cannot verify " + pumpName},
		"pump correction altered in the result":   {o, func(out []byte) []byte { out[mockOff(mPump)+0x65] = 0xf0; return out }, "cannot verify " + pumpName},
		"timer request not reached in the result": {o, func(out []byte) []byte { copy(out[mockOff(mEntry)+6:], disp(mMain, mEntry+10)); return out }, "cannot verify " + pacingName},
		"release not reached in the result":       {o, func(out []byte) []byte { copy(out[mockOff(mLeave)+25:], disp(mExit, mLeave+29)); return out }, "cannot verify " + pacingName},
		"workaround in the result":                {o, func(out []byte) []byte { copy(out[mockOff(mPerf):], perfNew); return out }, "cannot verify " + pacingName},
		"4 GB flag set though not selected":       {Options{Native: true, Aspect: wide}, func(out []byte) []byte { return out }, "cannot verify Extended memory support (4 GB)"},
		// The engine timing fix is in the same sections, and its row comes first.
		"added sections damaged in the result": {o, func(out []byte) []byte { out[len(out)-1] ^= 1; return out }, "cannot verify " + pacingName},
		"result is not an executable":          {o, func(out []byte) []byte { return out[:0x30] }, "PE"},
	} {
		if e := verifyBundle(stock, before, mouseStatus(stock), c.change(bytes.Clone(good)), c.o); e == nil || !strings.Contains(e.Error(), c.want) {
			t.Fatalf("%s: got %v, want an error mentioning %q", label, e, c.want)
		}
	}
	// A plan with nothing selected for the aspect ratio expects the old value back.
	plain, _, e := buildReleaseBundle(stock, a, fullBundle)
	if e != nil || verifyBundle(stock, before, mouseStatus(stock), plain, fullBundle) != nil {
		t.Fatal("unchanged aspect ratio not accepted", e)
	}
}

// The installer does not depend on the number of sections, only on .reloc being
// the last one. Here an extra, uninitialised section sits before it.
func TestNativeWithAnotherSectionCount(t *testing.T) {
	asGame(t)
	b := mock{}.build()
	le := binary.LittleEndian
	const o, table = 0x40 + 24, 0x40 + 24 + 224
	copy(b[table+8*40:], bytes.Clone(b[table+7*40:table+8*40])) // .reloc moves down one slot
	extra := b[table+7*40 : table+8*40]
	copy(extra, make([]byte, 40))
	copy(extra, ".extra")
	le.PutUint32(extra[8:], 0x1000)      // virtual size
	le.PutUint32(extra[12:], mReloc)     // takes the address .reloc had
	le.PutUint32(extra[36:], 0xc0000080) // uninitialised, read/write
	le.PutUint32(b[table+8*40+12:], mReloc+0x1000)
	le.PutUint32(b[o+136:], mReloc+0x1000) // relocation directory
	le.PutUint32(b[o+56:], mImage+0x1000)  // SizeOfImage
	le.PutUint16(b[0x40+6:], 9)
	checkLoaderRules(t, b)
	if l, e := mustResolve(t, b); e != nil || l != mockNative {
		t.Fatal(l, e)
	}
	out, e := addNative(b, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	im := checkLoaderRules(t, out)
	if len(im.sections) != 12 || im.sections[9].name != ".xxlcode" || im.sections[11].name != ".xxlrel" || im.sections[9].rva != mImage+0x1000 {
		t.Fatalf("%+v", im.sections)
	}
	if f := nativeStatus(out); f.Status != applied {
		t.Fatal(f)
	}
	back, w, e := strip(out)
	want := bytes.Clone(b)
	le.PutUint32(want[o+64:], 0)
	if e != nil || !bytes.Equal(back, want) || w != (payload{Mouse: true, M: defaultMouse}) {
		t.Fatal("removal does not give back the nine-section image", e)
	}
	// Loaded at another base, the stubs are still right.
	m := mapImage(im, out)
	relocate(t, im, m, 0x10000000-mBase)
	code, state := im.sections[9], im.sections[10]
	at := mouseAlone
	stubs, _ := mouseCode(0x10000000, mousePlaces{code.rva + uint32(at.gate), code.rva + uint32(at.look), code.rva + uint32(at.capture), code.rva + uint32(at.zoom), code.rva + uint32(at.numbers), code.rva + uint32(at.numbers) + 4, state.rva, 0}, mockNative)
	for i, off := range []int{at.gate, at.look, at.capture, at.zoom} {
		if !bytes.Equal(m[int(code.rva)+off:int(code.rva)+off+len(stubs[i])], stubs[i]) {
			t.Fatal("relocated stubs differ from stubs generated for the new base")
		}
	}
	// The engine timing fix on the same image: two sections more, after the nine.
	both, e := withTimer(out)
	if e != nil {
		t.Fatal(e)
	}
	if im = checkLoaderRules(t, both); len(im.sections) != 12 || im.sections[9].rva != mImage+0x1000 || im.sections[9].rsize != 0x1000 {
		t.Fatalf("%+v", im.sections)
	}
	if back, w, e = strip(both); e != nil || !bytes.Equal(back, want) || !w.Timer || !w.Mouse {
		t.Fatal("removal of both does not give back the nine-section image", e)
	}
}
