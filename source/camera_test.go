package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"strings"
	"testing"
)

// The camera fix: the code as the release candidate has it, placed by the
// allocator; found, put in, recognised and taken out on the synthetic image;
// and, with the game files, tied to the release candidate itself.

// Where the fields of the template are, restated: three places where the code
// subtracts its own address, three addresses relative to the image, and
// sixteen jumps and calls that leave the piece.
var (
	cameraHereFields = []int{0x3b, 0x61, 0xd2}
	cameraRelFields  = []int{0x20e, 0x2e7, 0x315, 0x337, 0x444, 0x48f, 0x4cb, 0x4d5, 0x4e2, 0x704, 0x7cc, 0x7d1, 0xa73, 0xa98, 0xb9a, 0xbae}
)

const cameraMenuField, cameraTableField, cameraStateField = 0x41, 0x66, 0xd7

// Where the camera code is in .xxlcode, how much of the section is then in
// use, and where its data is in .xxldata, by what else the sections hold
// (timer, mouse). Plain numbers, like the places of the other pieces.
var cameraPlaces = map[[2]bool]struct{ code, used, state int }{
	{false, false}: {0x10, 0xd31, 0x00},
	{true, false}:  {0xe0, 0xe01, 0x10},
	{false, true}:  {0x120, 0xe41, 0x10},
	{true, true}:   {0x1f0, 0xf11, 0x10},
}

// The template is the release candidate's code with its fields left zero. Its
// SHA-256 is that of the bytes taken from the release candidate; what the
// hooks displace is what they replay; and each of the three places that work
// out where the image is has the instructions for that.
func TestCameraTemplate(t *testing.T) {
	if len(cameraTemplate) != 0xd21 || cameraSize != 0xd21 || digest(cameraTemplate) != "9c8728544ac0f221fb5f995b5210dc7c6705cd1398f7b3f2954a0e0e37800df3" {
		t.Fatal(len(cameraTemplate), digest(cameraTemplate))
	}
	fields := slices.Concat(cameraHereFields, cameraRelFields, []int{cameraMenuField, cameraTableField, cameraStateField})
	slices.Sort(fields)
	for i, f := range fields {
		if !bytes.Equal(cameraTemplate[f:f+4], []byte{0, 0, 0, 0}) || i > 0 && fields[i-1]+4 > f {
			t.Fatalf("field at %#x", f)
		}
	}
	for i, pop := range cameraHere {
		if !bytes.Equal(cameraTemplate[pop-5:pop+2], hexbytes("E8 00 00 00 00 58 2D")) || pop+2 != cameraHereFields[i] {
			t.Fatalf("no call and pop at %#x", pop)
		}
	}
	// After the first of those: mov eax, [eax+menu]. After the second: add eax,
	// table. After the third: add eax, state; ret.
	if !bytes.Equal(cameraTemplate[0x3f:0x41], hexbytes("8B 80")) || cameraTemplate[0x65] != 0x05 || cameraTemplate[0xd6] != 0x05 || cameraTemplate[0xdb] != 0xc3 ||
		offCamRoot != cameraMenuField || offCamTable != cameraTableField || offCamState != cameraStateField {
		t.Fatal("the three addresses are not where the code reads them")
	}
	// Every hook saves the flags and the registers first, and so does the gate
	// the mouse stub goes through.
	for _, h := range cameraHooks {
		if !bytes.Equal(cameraTemplate[h.entry:h.entry+2], hexbytes("9C 60")) {
			t.Fatalf("%s: hook does not begin by saving flags and registers", h.name)
		}
	}
	if !bytes.Equal(cameraTemplate[offCameraYaw:offCameraYaw+2], hexbytes("9C 60")) {
		t.Fatal("the gate for the mouse")
	}
	// What a hook displaces it replays, immediately before it jumps back. The
	// two conditional jumps are replayed in their long form.
	replay := map[int]string{
		hookPlace: "83 F8 03 0F 87 00 00 00 00",                      // cmp eax, 3; ja
		hookSteep: "A8 01 0F 85 00 00 00 00 F3 0F 10 86 EC 03 00 00", // test al, 1; jne; movss xmm0, [esi+3ECh]
	}
	// Which code belongs to which place, restated: two of the places displace
	// the same instruction, and the code for one would do harm at the other.
	entries := [9][3]int{{fnUpdate, 0x2eb, 0x315}, {fnUpdate, 0x319, 0x337}, {fnUpdate, 0x33b, 0x444}, {fnPlace, 0x4e6, 0x7d1}, {fnFocus, 0x493, 0x4e2},
		{fnFocus, 0xb24, 0xbae}, {fnManager, 0x1de, 0x20e}, {fnManager, 0x212, 0x2e7}, {fnManager, 0x448, 0x48f}}
	for i, h := range cameraHooks {
		if [3]int{h.fn, h.entry, h.back} != entries[i] {
			t.Fatalf("%s: the code of another place", h.name)
		}
	}
	seen := map[int]bool{}
	for i, h := range cameraHooks {
		want := compileSig(h.displaced).b
		if r, ok := replay[i]; ok {
			want = hexbytes(r)
		}
		at := h.back - 1 - len(want)
		if cameraTemplate[h.back-1] != 0xe9 || !bytes.Equal(cameraTemplate[at:h.back-1], want) || !slices.Contains(cameraRelFields, h.back) || seen[h.back] || seen[h.entry] {
			t.Fatalf("%s: % X", h.name, cameraTemplate[at:h.back])
		}
		seen[h.back], seen[h.entry] = true, true
	}
	if offCamJa != cameraHooks[hookPlace].back-5 || offCamJne != cameraHooks[hookSteep].back-13 || cameraTemplate[offCamJa-2] != 0x0f || cameraTemplate[offCamJa-1] != 0x87 ||
		cameraTemplate[offCamJne-2] != 0x0f || cameraTemplate[offCamJne-1] != 0x85 {
		t.Fatal("the two displaced conditional jumps")
	}
	// The other five ways out: two jumps on to where the focus routine leaves
	// its work out, the call of the collision routine, and the two ways the
	// gate for the mouse lets a turn go.
	for off, op := range map[int]byte{offCamSkip1: 0xe9, offCamSkip2: 0xe9, offCamCollide: 0xe8, offCamReject: 0xe9, offCamAccept: 0xe9} {
		if cameraTemplate[off-1] != op || !slices.Contains(cameraRelFields, off) || seen[off] {
			t.Fatalf("at %#x", off)
		}
		seen[off] = true
	}
	if len(seen) != 9+9+5 || len(cameraRelFields) != 9+2+5 {
		t.Fatal("fields unaccounted for")
	}
}

// rel32 is where a jump or call whose displacement is at field leads.
func rel32(piece []byte, at uint32, field int) uint32 {
	return at + uint32(field) + 4 + binary.LittleEndian.Uint32(piece[field:])
}

// On the synthetic image, for everything the sections can hold beside it: the
// camera code where the allocator puts it, every field what it has to be, the
// nine detours, the mouse stub's turn, nothing else of the game changed,
// nothing for Windows to fix up, and all of it out again.
func TestCameraOnSyntheticImage(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	p := mustParse(t, core)
	if c, e := resolveCamera(p); e != nil || c != mockCam {
		t.Fatalf("%+v %v", c, e)
	}
	lens := [9]int{6, 5, 8, 9, 12, 8, 7, 6, 6}
	for _, w := range []payload{{Camera: true}, {Timer: true, Camera: true}, {Mouse: true, Camera: true, M: defaultMouse}, {Timer: true, Mouse: true, Camera: true, M: mouseSettings{0.3, 12, true}}} {
		out := mustAdd(t, core, w)
		im := checkLoaderRules(t, out)
		want := cameraPlaces[[2]bool{w.Timer, w.Mouse}]
		code, data := im.sections[8], im.sections[9]
		if n := map[bool]int{false: 10, true: 11}[w.Mouse]; len(im.sections) != n || code.rsize != 0x1000 || data.vsize != 0x1000 {
			t.Fatalf("%+v: %d sections", w, len(im.sections))
		}
		ad, e := inspect(out)
		if e != nil || ad.layout != 2 || ad.w != w || ad.used != want.used {
			t.Fatalf("%+v: %+v %v", w, ad.w, e)
		}
		sec := out[code.raw : code.raw+0x1000]
		bits := byte(4)
		if w.Timer {
			bits |= 1
		}
		if w.Mouse {
			bits |= 2
		}
		if sec[14] != bits || sec[15] != 0 {
			t.Fatalf("%+v: the section says it holds %#x", w, sec[14])
		}
		at := code.rva + uint32(want.code)
		piece := sec[want.code : want.code+cameraSize]
		// The fields.
		for i, f := range cameraHereFields {
			if u32(piece, f) != at+uint32(cameraHere[i]) {
				t.Fatalf("%+v: the address at %#x is not that of the pop before it", w, f)
			}
		}
		if u32(piece, cameraMenuField) != mMenu || u32(piece, cameraTableField) != mCamTable || u32(piece, cameraStateField) != data.rva+uint32(want.state) {
			t.Fatalf("%+v: menu %#x, table %#x, state %#x", w, u32(piece, cameraMenuField), u32(piece, cameraTableField), u32(piece, cameraStateField))
		}
		for i, h := range cameraHooks {
			if got := rel32(piece, at, h.back); got != mockCam.site[i]+uint32(lens[i]) {
				t.Fatalf("%+v: the %s hook goes back to %#x", w, h.name, got)
			}
		}
		for f, target := range map[int]uint32{offCamSkip1: mCamFocus + 0x2c, offCamSkip2: mCamFocus + 0x2c, offCamJne: mCamFocus + 0x2c, offCamJa: mCamPlace + 0x28,
			offCamCollide: mCamCollide, offCamReject: mMouse + 0xf7, offCamAccept: mMouse + 0xb5} {
			if got := rel32(piece, at, f); got != target {
				t.Fatalf("%+v: the branch at %#x leads to %#x, not %#x", w, f, got, target)
			}
		}
		// Apart from its fields the piece is the template, and the rest of the
		// section after it is filler.
		blank := bytes.Clone(piece)
		for _, f := range slices.Concat(cameraHereFields, cameraRelFields, []int{cameraMenuField, cameraTableField, cameraStateField}) {
			copy(blank[f:], []byte{0, 0, 0, 0})
		}
		if !bytes.Equal(blank, cameraTemplate) || !bytes.Equal(sec[want.used:], bytes.Repeat([]byte{0xcc}, 0x1000-want.used)) {
			t.Fatalf("%+v: the piece is not the template, or something follows it", w)
		}
		// The detours: a jump to the hook's code, and NOPs over the rest of what
		// was displaced.
		expected := map[int]bool{}
		for i, h := range cameraHooks {
			off := mockOff(int(mockCam.site[i]))
			j := out[off : off+lens[i]]
			if j[0] != 0xe9 || mockCam.site[i]+5+u32(j, 1) != at+uint32(h.entry) || !bytes.Equal(j[5:], bytes.Repeat([]byte{0x90}, lens[i]-5)) {
				t.Fatalf("%+v: detour of the %s hook: % X", w, h.name, j)
			}
			for k := 0; k < lens[i]; k++ {
				expected[off+k] = true
			}
		}
		// The mouse stub's turn: through the gate with the camera fix. (Without
		// it, straight back: TestSectionsOnSyntheticImage.)
		if w.Mouse {
			look := placesFor(payload{Timer: w.Timer, Mouse: true}).look
			if got := rel32(sec, code.rva, look+0x2e); got != at+offCameraYaw {
				t.Fatalf("%+v: a turn of the mouse goes to %#x", w, got)
			}
		}
		// Of the game's own bytes, the detours and what the other pieces change.
		without := w
		without.Camera = false
		base := core
		if without.Timer || without.Mouse {
			base = mustAdd(t, core, without)[:len(core)]
		}
		for _, off := range changedOffsets(base[:mockOff(mReloc)], out[:mockOff(mReloc)]) {
			if !expected[off] && off >= 0x400 {
				t.Fatalf("%+v: byte %#x of the game changed", w, off)
			}
		}
		// Nothing for Windows to fix up: no entry of the relocation table is in
		// the piece, or in what the detours replaced.
		pp := mustParse(t, out)
		relocs, other, e := pp.relocEntries()
		if e != nil || len(other) != 0 {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if r+3 >= at && r < at+cameraSize {
				t.Fatalf("%+v: a relocation in the camera code at %#x", w, r)
			}
			for i := range cameraHooks {
				if r+3 >= mockCam.site[i] && r < mockCam.site[i]+uint32(lens[i]) {
					t.Fatalf("%+v: a relocation in a detour at %#x", w, r)
				}
			}
		}
		// And out again: the image it was added to, and what it held.
		back, got, e := strip(out)
		clean := bytes.Clone(core)
		put32(clean, p.opt+64, 0)
		if e != nil || got != w || !bytes.Equal(back, clean) {
			t.Fatalf("%+v: taking it out again: %v", w, e)
		}
	}
	// Four pieces were filled in from the template, and it is as it was.
	if digest(cameraTemplate) != "9c8728544ac0f221fb5f995b5210dc7c6705cd1398f7b3f2954a0e0e37800df3" {
		t.Fatal("the template was written to")
	}
}

// The same file however it was reached: the camera code first or last, in one
// step or three, and from the layout of earlier versions. Reached this way the
// camera fix is whole: its fourth part goes in as soon as the camera code and
// the mouse code are both there, and its fifth with the camera code.
func TestCameraHoweverReached(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	all := payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}
	want := mustAdd(t, core, all)
	step := func(b []byte, e error, next func([]byte) ([]byte, error)) ([]byte, error) {
		if e != nil {
			return nil, e
		}
		return next(b)
	}
	mouse := func(b []byte) ([]byte, error) { return withMouse(b, defaultMouse) }
	for label, order := range map[string][]func([]byte) ([]byte, error){
		"timer, mouse, camera": {withTimer, mouse, withCamera},
		"camera, mouse, timer": {withCamera, mouse, withTimer},
		"mouse, camera, timer": {mouse, withCamera, withTimer},
		"camera, timer, mouse": {withCamera, withTimer, mouse},
	} {
		b, e := core, error(nil)
		for _, next := range order {
			b, e = step(b, e, next)
		}
		if e != nil || !bytes.Equal(b, want) {
			t.Fatalf("%s: %v", label, e)
		}
	}
	// From the mouse code in the layout of v0.1.5 to v0.1.14.
	old, e := addEarlier(core, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	if f := cameraStatus(old); f.Status != ready || !f.Sections {
		t.Fatalf("%+v", f)
	}
	up, e := withCamera(old)
	if e != nil || !bytes.Equal(up, mustAdd(t, core, payload{Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse})) {
		t.Fatal("the earlier layout with the camera code added", e)
	}
	// Adding it twice adds it once.
	if again, e := withCamera(want); e != nil || !bytes.Equal(again, want) {
		t.Fatal(e)
	}
	// The mouse settings are kept through it.
	custom := mouseSettings{0.2, 30, true}
	had := mustAdd(t, core, payload{Timer: true, Mouse: true, M: custom})
	if up, e = withCamera(had); e != nil || mouseStatus(up).Cur != custom {
		t.Fatal("mouse settings lost when the camera code went in", e)
	}
}

// Ways of not being offered. Each is one change to the game as the camera fix
// needs it; the row says why, nothing of the camera fix is written, and the
// rest goes in as ever.
func TestCameraRefusals(t *testing.T) {
	asGame(t)
	le := binary.LittleEndian
	flip := func(rva int) func(b []byte) { return func(b []byte) { b[mockOff(rva)] ^= 1 } }
	cannot := "The camera fix cannot be added to this executable: "
	const otherState = "the camera routines and the mouse routine do not read the same game state"
	rel := func(next, target int) uint32 { return uint32(int32(target - next)) }
	for label, c := range map[string]struct {
		change func(b []byte)
		reason string
	}{
		"the update routine begins otherwise":     {flip(mCamUpdate + 3), "camera update signature found 0 times"},
		"the placement routine begins otherwise":  {flip(mCamPlace + 5), "camera placement signature found 0 times"},
		"the focus routine begins otherwise":      {flip(mCamFocus + 4), "camera focus signature found 0 times"},
		"the manager begins otherwise":            {flip(mCamManager + 8), "camera manager signature found 0 times"},
		"the update routine twice":                {func(b []byte) { copy(b[mockOff(mPad2)+0x140:], b[mockOff(mCamUpdate):mockOff(mCamUpdate)+11]) }, "camera update signature found 2 times"},
		"the manager twice":                       {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mCamManager):mockOff(mCamManager)+9]) }, "camera manager signature found 2 times"},
		"a byte of the update routine":            {flip(mCamUpdate + 0x2a), "camera update code differs from the known builds"},
		"its last byte":                           {flip(mCamUpdate + 0x2f), "camera update code differs from the known builds"},
		"a byte of the placement routine":         {flip(mCamPlace + 0x29), "camera placement code differs from the known builds"},
		"a byte of the focus routine":             {flip(mCamFocus + 0x1d), "camera focus code differs from the known builds"},
		"a byte of the manager":                   {flip(mCamManager + 0x17), "camera manager code differs from the known builds"},
		"what the first hook displaces":           {flip(mCamUpdate + 0x12), "camera update code differs from the known builds"},
		"where the conditional jump leads":        {flip(mCamPlace + 0x1a), "camera placement code differs from the known builds"},
		"the collision routine is not called":     {func(b []byte) { b[mockOff(mCamPlace)+0x10] = 0xe9 }, "camera placement code differs from the known builds"},
		"another routine is called":               {func(b []byte) { le.PutUint32(b[mockOff(mCamPlace)+0x11:], rel(mCamPlace+0x15, mCamFocus)) }, "collision code differs from the known builds"},
		"a byte of the collision routine":         {flip(mCamCollide + 0x0c), "collision code differs from the known builds"},
		"the collision routine returns otherwise": {flip(mCamCollide + 0x0f), "collision code differs from the known builds"},
		"the call leads outside the file":         {func(b []byte) { le.PutUint32(b[mockOff(mCamPlace)+0x11:], rel(mCamPlace+0x15, mEmpty+0x10)) }, "collision code differs from the known builds"},
		"no camera class":                         {flip(mCamClass + 0x1f), "camera class signature found 0 times"},
		"the camera class twice":                  {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mCamClass):mockOff(mCamClass)+0x40]) }, "camera class signature found 2 times"},
		"its table is not a relocated address":    {func(b []byte) { copy(b[mockPad2Reloc(mCamClass+gameCamera.offTable):], []byte{0, 0}) }, "camera class table: operand is not a relocated address"},
		"its table is in writable data":           {func(b []byte) { le.PutUint32(b[mockOff(mCamClass)+0x21:], mBase+mData+0x100) }, "camera class table: address is not in the expected kind of section"},
		"its table is in code":                    {func(b []byte) { le.PutUint32(b[mockOff(mCamClass)+0x21:], mBase+mCamUpdate) }, "camera class table: address is not in the expected kind of section"},
		"its table is below the image":            {func(b []byte) { le.PutUint32(b[mockOff(mCamClass)+0x21:], 0x1000) }, "camera class table: address below the image"},
		"the mouse routine differs":               {flip(mMouse + 0x60), "camera code differs from the known builds"},
		"placement names no relocated address":    {func(b []byte) { copy(b[mockPad2Reloc(mCamPlace+0x0c):], []byte{0, 0}) }, "camera placement code differs from the known builds"},
		"its game state is in read-only data":     {func(b []byte) { le.PutUint32(b[mockOff(mCamPlace)+0x0c:], mBase+mRdata+0x100) }, "game state in camera placement: address is not in the expected kind of section"},
		"its game state is not the mouse's":       {func(b []byte) { le.PutUint32(b[mockOff(mCamPlace)+0x0c:], mBase+mMenu+4) }, otherState},
		"no room for sections":                    {func(b []byte) { b[0x40+24+224+8*40+5] = 1 }, "no section header space"},
	} {
		b := mock{}.build()
		c.change(b)
		a, e := analyze(b)
		if e != nil {
			t.Fatal(label, e)
		}
		f := cameraStatus(b)
		if f.Status != unsupported || f.Sections || !strings.HasPrefix(f.Detail, cannot) || !strings.Contains(f.Detail, c.reason) {
			t.Fatalf("%s: %+v", label, f)
		}
		p := mustParse(t, b)
		if _, e := resolveNative(p); e == nil {
			// Two of these are not for the resolver to see: both sets of
			// routines are found, and the image cannot take the code.
			if _, e = resolveCamera(p); (e == nil) != (c.reason == "no section header space" || c.reason == otherState) {
				t.Fatalf("%s: the resolver says %v", label, e)
			}
		}
		// The other things go in, and nothing of this one with them.
		out, names, e := buildReleaseBundle(b, a, everything)
		if e != nil || slices.Contains(names, cameraName) || len(names) < 3 {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		for i := range cameraHooks {
			off := mockOff(int(mockCam.site[i]))
			if !bytes.Equal(out[off:off+5], b[off:off+5]) {
				t.Fatalf("%s: a detour was written", label)
			}
		}
		if ad, e := inspect(out); e == nil && ad.w.Camera {
			t.Fatalf("%s: camera code in the result", label)
		}
	}
	// A code section too small for it: refused by the allocator, by name.
	if _, e := layoutIn(0x9000, payload{Timer: true, Mouse: true, Camera: true}, 0xf10, 0x1000); e == nil || e.Error() != ".xxlcode is full: camera code needs 3361 bytes and 3360 are free" {
		t.Fatal(e)
	}
	if _, e := layoutIn(0x9000, payload{Timer: true, Mouse: true, Camera: true}, 0xf11, 0x1000); e != nil {
		t.Fatal("exactly full is not too full:", e)
	}
	if _, e := layoutIn(0x9000, payload{Timer: true, Mouse: true, Camera: true}, 0x1000, 0xff); e == nil || e.Error() != ".xxldata is full: camera state needs 240 bytes and 239 are free" {
		t.Fatal(e)
	}
	// The detours check what they are about to displace for themselves.
	core := bare(t, mock{})
	wrong := mockCam
	wrong.site[6] = mCamManager + 0x11
	if e := cameraDetours(mustParse(t, core), bytes.Clone(core), wrong, mImage+0x10); e == nil || !strings.Contains(e.Error(), "hook signature mismatch") {
		t.Fatal(e)
	}
	wrong = mockCam
	wrong.site[2] = mImage + 0x100
	if e := cameraDetours(mustParse(t, core), bytes.Clone(core), wrong, mImage+0x10); e == nil {
		t.Fatal("a detour outside the image")
	}
	// A plan that puts a detour beside the instructions its hook replays: the
	// routine is the known one, and it is the instructions that say no.
	shifted := mockCamera()
	shifted.site[2]++
	camera = shifted
	if f := cameraStatus(mock{}.build()); f.Status != unsupported || !strings.Contains(f.Detail, "camera code at the distance recovering hook does not match") {
		t.Fatalf("%+v", f)
	}
	camera = mockCamera()
}

// Reading the detours back from a piece. The short conditional jump that one
// hook displaced is put back for every target a short jump reaches; a piece
// whose replayed jump leads further off is refused, by this and by whatever
// takes the sections out.
func TestCameraDisplacedJumps(t *testing.T) {
	asGame(t)
	l, e := mustResolve(t, mock{}.build())
	if e != nil {
		t.Fatal(e)
	}
	const at, state = mImage + 0x10, mImage + 0x1000
	for _, c := range []struct {
		d    int
		fine bool
	}{{0x18, true}, {0, true}, {127, true}, {-128, true}, {128, false}, {-129, false}, {0x4000, false}} {
		lay := mockCam
		lay.jne = uint32(int(mockCam.site[hookSteep]) + 4 + c.d)
		sites, old, e := cameraDisplaced(cameraCode(at, state, lay, l), at)
		if !c.fine {
			if e == nil || !strings.Contains(e.Error(), "points outside the image") {
				t.Fatalf("a jump of %d: %v", c.d, e)
			}
			continue
		}
		want := bytes.Clone(compileSig(cameraHooks[hookSteep].displaced).b)
		want[offSteepJne] = byte(int8(c.d))
		if e != nil || sites != mockCam.site || !bytes.Equal(old[hookSteep], want) {
			t.Fatalf("a jump of %d: %v % X", c.d, e, old[hookSteep])
		}
	}
	// In a file: the camera code with its replayed jump sent far off is not
	// taken out as if nothing were wrong.
	out := mustAdd(t, bare(t, mock{}), payload{Camera: true})
	p := mustParse(t, out)
	code := p.sections[len(p.sections)-2]
	field := code.raw + cameraPlaces[[2]bool{false, false}].code + offCamJne
	put32(out, field, u32(out, field)+0x4000)
	if _, _, e = strip(out); e == nil || !strings.Contains(e.Error(), "points outside the image") {
		t.Fatal("taking out a piece whose jump leads far off: ", e)
	}
}

// Installed, and then one bit different: in the piece, in a detour, in the
// mouse stub's turn, or in the game's code the piece was built on. None of it
// is taken for this patcher's work, and nothing is added to it or changed in
// it.
func TestCameraDamaged(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	out, names, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil || !slices.Contains(names, cameraName) {
		t.Fatal(e, names)
	}
	im := readRaw(t, out)
	code, data := int(im.sections[8].raw), int(im.sections[9].raw)
	at := code + cameraPlaces[[2]bool{true, true}].code
	look := code + timerMouse.look
	places := map[string]int{
		"the first address": at + 0x3b, "the menu": at + 0x41, "the table": at + 0x66, "the state": at + 0xd7, "the owner check": at + 0x10, "filler in the piece": at + 0x100,
		"a hook's first byte": at + 0x2eb, "a jump back": at + 0x315, "a displaced jump": at + 0x4d5, "the call of the collision routine": at + 0x704, "a constant": at + 0x39b,
		"the gate for the mouse": at + offCameraYaw + 3, "a turn left out": at + 0xa73, "the last byte of the piece": at + cameraSize - 1, "the byte after it": at + cameraSize,
		"the mouse stub's turn": look + 0x2e, "its data": data + 0x10,
		"a routine of the game the piece is built on": mockOff(mCamUpdate) + 0x2b, "the collision routine": mockOff(mCamCollide) + 0x0c, "the camera class": mockOff(mCamClass) + 0x10,
	}
	for i, h := range cameraHooks {
		off := mockOff(int(mockCam.site[i]))
		places["detour of "+h.name] = off + 1
		places["filler of the detour of "+h.name] = off + 5
	}
	for label, off := range places {
		bad := bytes.Clone(out)
		bad[off] ^= 1
		a, e := analyze(bad)
		if e != nil {
			t.Fatal(label, e)
		}
		fs := releaseFixes(bad, a)
		if fs[rowCamera].Status != unsupported || fs[rowNative].Status != unsupported || fs[rowPacing].Status != unsupported || mouseStatus(bad).Found {
			t.Fatalf("%s changed: camera %q, mouse code %q, timing %q", label, fs[rowCamera].Status, fs[rowNative].Status, fs[rowPacing].Status)
		}
		if !strings.Contains(fs[rowCamera].Detail, "is not what any version writes") {
			t.Fatalf("%s: %s", label, fs[rowCamera].Detail)
		}
		res, names, e := buildReleaseBundle(bad, a, essentials(Options{Mouse: mouseSettings{0.2, 30, false}}))
		if e != nil || len(names) != 0 || !bytes.Equal(res, bad) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		if marks := ownMarks(bad); !slices.Contains(marks, "added sections") {
			t.Fatalf("%s: %v", label, marks)
		}
	}
	// A section that says it holds the camera code and does not.
	lies := mustAdd(t, bare(t, mock{}), payload{Timer: true, Mouse: true, M: defaultMouse})
	lies[int(readRaw(t, lies).sections[8].raw)+14] |= 4
	if f := cameraStatus(lies); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
		t.Fatalf("%+v", f)
	}
	// One that holds it and says it does not: the same.
	hides := bytes.Clone(out)
	hides[code+14] &^= 4
	if f := cameraStatus(hides); f.Status != unsupported {
		t.Fatalf("%+v", f)
	}
	// A hook made to point outside the image: said, not followed.
	far := bytes.Clone(out)
	binary.LittleEndian.PutUint32(far[at+0x315:], 0x70000000)
	if f := cameraStatus(far); f.Status != unsupported || !strings.Contains(f.Detail, "the added code points outside the image") {
		t.Fatalf("%+v", f)
	}
	// The displaced short jump cannot be put back if the code claims a target
	// too far for it.
	short := bytes.Clone(out)
	binary.LittleEndian.PutUint32(short[at+offCamJne:], 0x1000)
	if f := cameraStatus(short); f.Status != unsupported {
		t.Fatalf("%+v", f)
	}
}

// What the window makes of it: offered on a game as found, named in its place
// in the summary and in the record, installed with one Apply, and nothing left
// to do afterwards; on a game patched by v0.1.15 it is the one thing to add,
// and the result is the file a first installation gives.
func TestCameraInTheWindow(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	fs := releaseFixes(stock, a)
	if len(fs) != rowCamera+1 || fs[rowCamera].Name != cameraName || fs[rowCamera].Status != ready || !fs[rowCamera].Sections || len(fs[rowCamera].Edits) != 0 ||
		rowText(fs, nil, rowCamera, defaultOptions) != "Ready to install" || rowText(fs, nil, rowCamera, Options{}) != "Not selected" || !defaultOptions.selected(rowCamera) || optional(rowCamera) || !optional(rowLAA) {
		t.Fatalf("%+v", fs[rowCamera])
	}
	out, names, e := buildReleaseBundle(stock, a, defaultOptions)
	if e != nil || !slices.Equal(names, []string{"Keyboard input fix", pumpName, pacingName, cameraName, nativeName, controlsName}) {
		t.Fatal(e, names)
	}
	if e = verifyBundle(stock, fs, mouseStatus(stock), out, defaultOptions); e != nil {
		t.Fatal(e)
	}
	after := releaseFixes(out, mustAnalyze(t, out))
	if f := after[rowCamera]; f.Status != applied || rowText(after, fs, rowCamera, defaultOptions) != "Installed" ||
		f.Detail != "The camera code with its boss and ramp parts is in .xxlcode (0x113B of 0x2000 bytes in use), reached from twelve places; its state is 0x200 bytes of .xxldata."+floorStaysOut {
		t.Fatalf("%+v", f)
	}
	// Details is a message box and taller than some screens: what the row says
	// is no longer than what version 0.1.16 said in the same two states, so
	// that the box is no taller for this version's sake.
	const said16, offered16 = "The camera code is in .xxlcode (0xF11 of 0x1000 bytes in use) and is reached from nine places in the game's camera routines; its state is 0xF0 bytes of .xxldata.",
		"The game's four camera routines, its collision routine and the camera class found by signature, each the code of the known builds; the camera code goes into .xxlcode."
	// (The synthetic game of this test does not take the floor gap code and the floor seam code, and the row
	// says so, which the game's own files do not make it say: that is left out
	// of the count here, and TestFloorOnTheGame counts what the game gets.)
	said, offered := strings.TrimSuffix(after[rowCamera].Detail, floorStaysOut), strings.TrimSuffix(fs[rowCamera].Detail, floorLeftOut)
	if len(said) > len(said16) || len(offered) > len(offered16) || said == after[rowCamera].Detail || offered == fs[rowCamera].Detail {
		t.Fatalf("the camera row says more than it did: %d and %d characters, against %d and %d", len(said), len(offered), len(said16), len(offered16))
	}
	if planCount(after, defaultOptions) != 0 || canApply(after, aspectStatus(out), mouseStatus(out), defaultOptions, false) {
		t.Fatal("something left to do after installing everything")
	}
	if again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), defaultOptions); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
		t.Fatal("not idempotent", e, names)
	}
	// Details: with the essential fixes, after the engine timing fix.
	d := diagnostics(out, after, fs, defaultOptions, false, nil)
	timing, cam, laa := strings.Index(d, pacingName+": Installed"), strings.Index(d, cameraName+": Installed"), strings.Index(d, "Extended memory support (4 GB): ")
	if timing < 0 || cam < timing || laa < cam || !strings.HasPrefix(d, "XXL 2 Enhanced "+version+"\n") {
		t.Fatal(d)
	}
	// A verification that would let a missing camera fix pass does not.
	without, _, e := buildReleaseBundle(stock, a, Options{Native: true, Controls: true})
	if e != nil {
		t.Fatal(e)
	}
	if e = verifyBundle(stock, fs, mouseStatus(stock), without, defaultOptions); e == nil || !strings.Contains(e.Error(), "cannot verify "+cameraName) {
		t.Fatal(e)
	}
	// A game as v0.1.15 left it: everything installed but this.
	fw := releaseFixes(without, mustAnalyze(t, without))
	if planCount(fw, defaultOptions) != 1 || fw[rowCamera].Status != ready {
		t.Fatal(fw[rowCamera])
	}
	if s := summary(fw, aspectStatus(without), mouseStatus(without), installState{base: "x"}, defaultOptions, false, savedSame); s != "Ready to install: Camera fix." {
		t.Fatal(s)
	}
	up, names, e := buildReleaseBundle(without, mustAnalyze(t, without), defaultOptions)
	if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, out) {
		t.Fatal("adding the camera fix to an installation of v0.1.15 differs from a first installation", e, names)
	}
	// Mouse settings changed in the same Apply land where the numbers are then.
	custom := mouseSettings{0.2, 30, true}
	both, names, e := buildReleaseBundle(without, mustAnalyze(t, without), essentials(Options{Mouse: custom}))
	if e != nil || len(names) != 2 || names[0] != cameraName || mouseStatus(both).Cur != custom {
		t.Fatal(e, names)
	}
	if fresh, _, _ := buildReleaseBundle(stock, a, essentials(Options{Mouse: custom})); !bytes.Equal(both, fresh) {
		t.Fatal("with mouse settings changed in the same step")
	}
	// On the image not made to count as the game, the row says why not.
	recipe, camera = gameRecipe, gameCamera
	if f := cameraStatus(stock); f.Status != unsupported || !strings.Contains(f.Detail, "The camera fix cannot be added to this executable: ") {
		t.Fatalf("%+v", f)
	}
}

// The two builds, by what was found in each by hand: the four routines, the
// nine detours, where the two displaced jumps lead, where the focus routine
// leaves its work out, the collision routine and the camera class's table;
// and the SHA-256 of what the window of v0.1.16 installed, without and with
// the 4 GB flag. Taken apart again below, each of those is the pinned output
// of v0.1.15 for the same rows and the camera fix. What this version's window
// installs has the camera fix's fourth part too, and is pinned in
// boss_test.go; without that part it is what v0.1.16 installed.
var cameraBuilds = []struct {
	name       string
	fn         [4]uint32
	layout     cameraLayout
	usual, all string
	before     string // what v0.1.15 wrote for the selection the window started with
}{
	{"GOG", [4]uint32{0x4ac1f0, 0x4ada20, 0x4b4d60, 0x4b9240},
		cameraLayout{site: [9]uint32{0x4ac28f, 0x4ac2a1, 0x4ac327, 0x4ae6af, 0x4b4e09, 0x4b4f89, 0x4b92fd, 0x4b95a7, 0x4b95bd}, ja: 0x4ae87d, jne: 0x4b4e4b, skip: 0x4b502c, collide: 0x4ce910, table: 0x9cc908, root: 0xb584fc, manager: 0x4b9240},
		"626493c9e9ee1f9716ce0faf3c63e273eee60b6eaa75b9f66f4df909733d2e31", "e56ca1189b3e28223e3e430018f5af76f735988b1f3be55809e2f4025d5d9ac7", "374ca07a2bdecbccc1e6d5c0d45a425b58dc667ff6e13054fe8fa21c66434aa5"},
	{"Steam", [4]uint32{0x4ac890, 0x4ae0c0, 0x4b5400, 0x4b98e0},
		cameraLayout{site: [9]uint32{0x4ac92f, 0x4ac941, 0x4ac9c7, 0x4aed4f, 0x4b54a9, 0x4b5629, 0x4b999d, 0x4b9c47, 0x4b9c5d}, ja: 0x4aef1d, jne: 0x4b54eb, skip: 0x4b56cc, collide: 0x4cef90, table: 0x9cd978, root: 0xb597fc, manager: 0x4b98e0},
		"b5a29852d170512c088807f8e0793dde2a748b5663c0b0fdc513e37958eff920", "c7a1515fdf8fd9d4fdf639db383c9ac3ff4a3f28b2a8f78cb202e66e41fc1fff", "b6a4d692028c6c599819c3a05392f8543f72dc0b66f59c5aae61131379e90b99"},
}

// On the real builds: the signatures lead to the places found by hand, every
// routine is the pinned code, and what is written is the output of v0.1.15
// with the camera code added and nothing else.
func TestCameraOnTheGame(t *testing.T) {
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
	lens := [9]int{6, 5, 8, 9, 12, 8, 7, 6, 6}
	for _, im := range images {
		k, n := cameraBuilds[im.k], knownBuilds[im.k]
		p := mustParse(t, im.b)
		for i, sig := range gameCamera.sig {
			if hits := p.find(compileSig(sig)); len(hits) != 1 || hits[0] != k.fn[i] {
				t.Fatalf("%s: routine %d at %#x", k.name, i, hits)
			}
		}
		c, e := resolveCamera(p)
		if e != nil || c != k.layout {
			t.Fatalf("%s: %+v %v", k.name, c, e)
		}
		a := mustAnalyze(t, im.b)
		fs := releaseFixes(im.b, a)
		if f := fs[rowCamera]; f.Status != ready || !f.Sections {
			t.Fatalf("%s: %+v", k.name, f)
		}
		usual, names, e := buildReleaseBundle(im.b, a, defaultOptions)
		if e != nil || !slices.Contains(names, cameraName) {
			t.Fatal(k.name, e, names)
		}
		all, _, e := buildReleaseBundle(im.b, a, everything)
		if e != nil {
			t.Fatal(k.name, e)
		}
		usualNow, allNow := usual, all // with the floor gap code and the floor seam code, as the window installs it now
		usual, all = withoutFloor(t, usual), withoutFloor(t, all)
		if digest(usual) != rampBuilds[im.k].usual || digest(all) != rampBuilds[im.k].all {
			t.Fatalf("%s: the window's installation is %s, with the 4 GB flag %s", k.name, digest(usual), digest(all))
		}
		for i, whole := range [][]byte{usual, all} {
			// Without the camera fix's fourth and fifth parts: what v0.1.16
			// installed.
			wd, e := inspect(whole)
			if e != nil || wd.layout != 2 || wd.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}) || wd.used != 0x113b {
				t.Fatalf("%s: %+v %v", k.name, wd.w, e)
			}
			w := wd.w
			w.Boss, w.Ramp = false, false
			out, e := addSections(wd.core, w)
			if want := []string{k.usual, k.all}[i]; e != nil || digest(out) != want {
				t.Fatalf("%s: without its fourth and fifth parts the output is %s, not what v0.1.16 wrote (%s)", k.name, digest(out), want)
			}
			// With the camera code taken out of the sections as well: what
			// v0.1.15 wrote for the same rows.
			ad, e := inspect(out)
			if e != nil || ad.layout != 2 || ad.w != (payload{Timer: true, Mouse: true, Camera: true, M: defaultMouse}) || ad.used != 0xf11 {
				t.Fatalf("%s: %+v %v", k.name, ad.w, e)
			}
			w = ad.w
			w.Camera = false
			before, e := addSections(ad.core, w)
			if want := []string{k.before, n.everything}[i]; e != nil || digest(before) != want {
				t.Fatalf("%s: without the camera code the output is %s, not what v0.1.15 wrote (%s)", k.name, digest(before), want)
			}
			// And the other way: a game as v0.1.15 left it, and one as v0.1.16
			// left it, get the camera fix and nothing else, and are then what
			// this version installs.
			for _, earlier := range [][]byte{before, out} {
				up, names, e := buildReleaseBundle(earlier, mustAnalyze(t, earlier), []Options{defaultOptions, everything}[i])
				if e == nil {
					up = withoutFloor(t, up)
				}
				if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, whole) {
					t.Fatalf("%s: an installation of v0.1.15 or v0.1.16 brought up to date: %v %v", k.name, e, names)
				}
			}
			// Of the game's own bytes the two differ in the nine detours only.
			op := mustParse(t, out)
			code, data := op.sections[8], op.sections[9]
			inDetour := func(off int) bool {
				for j := range c.site {
					if at, _ := op.off(int(c.site[j]), lens[j]); off >= at && off < at+lens[j] {
						return true
					}
				}
				return false
			}
			changed := changedOffsets(before[:code.raw], out[:code.raw])
			for _, off := range changed {
				if !inDetour(off) {
					t.Fatalf("%s: byte %#x of the game differs from the output of v0.1.15", k.name, off)
				}
			}
			if len(changed) == 0 || len(changed) > 67 {
				t.Fatalf("%s: %d bytes changed in the detours", k.name, len(changed))
			}
			// The piece, where the allocator has it, with every field for this build.
			at := uint32(code.rva) + 0x1f0
			piece := out[code.raw+0x1f0 : code.raw+0x1f0+cameraSize]
			for j, f := range cameraHereFields {
				if u32(piece, f) != at+uint32(cameraHere[j]) {
					t.Fatalf("%s: address field %d", k.name, j)
				}
			}
			if u32(piece, cameraMenuField) != n.layout.menu || u32(piece, cameraTableField) != c.table || u32(piece, cameraStateField) != uint32(data.rva)+0x10 {
				t.Fatalf("%s: menu, table or state", k.name)
			}
			for j, h := range cameraHooks {
				if rel32(piece, at, h.back) != c.site[j]+uint32(lens[j]) {
					t.Fatalf("%s: the %s hook does not go back to after its detour", k.name, h.name)
				}
				off, _ := op.off(int(c.site[j]), 5)
				if out[off] != 0xe9 || c.site[j]+5+u32(out, off+1) != at+uint32(h.entry) {
					t.Fatalf("%s: detour of the %s hook", k.name, h.name)
				}
			}
			for f, target := range map[int]uint32{offCamSkip1: c.skip, offCamSkip2: c.skip, offCamJne: c.jne, offCamJa: c.ja, offCamCollide: c.collide,
				offCamReject: n.layout.mouseSite + 0xf7, offCamAccept: n.layout.mouseSite + 0xb5} {
				if rel32(piece, at, f) != target {
					t.Fatalf("%s: the branch at %#x", k.name, f)
				}
			}
			if rel32(out[code.raw:], uint32(code.rva), timerMouse.look+0x2e) != at+offCameraYaw {
				t.Fatalf("%s: a turn of the mouse does not go through the camera code", k.name)
			}
		}
		if e = verifyBundle(im.b, fs, mouseStatus(im.b), usualNow, defaultOptions); e != nil {
			t.Fatal(k.name, e)
		}
		thereAndBack(t, im.b, usualNow, allNow)
		t.Logf("%s: essential features %s, with the 4 GB flag %s", k.name, digest(usual), digest(all))
	}
}

// The release candidate the camera code came from, by its SHA-256. It is not
// among the files the tests have: it is made here from the GOG game as
// shipped. First the executable the maintainer ran on Windows on 14 December
// (the research build's timer request, every row of v0.1.13, the pump
// corrected, the worker threads as shipped), by its own SHA-256; then this
// patcher's camera code and detours added to that the way the release
// candidate has them, which is not the way this version lays sections out:
// the mouse code in the layout of v0.1.5 to v0.1.14, the code section a whole
// page in the file, the camera code at 0x200 in it with its data at 0x100 of
// the data section, and the mouse stub's turn sent through it.
//
// That the result is the release candidate, byte for byte, says that the
// camera code, its fields and its detours as this patcher writes them are the
// release candidate's, and that the release candidate holds nothing else.
const (
	releaseCandidate = "ecce838bf4d6143a8c11e178e7530427f3eeb5070f7987c05ecc97e122f01a7c"
	rcCameraAt       = 0x200 // in its code section
	rcStateAt        = 0x100 // in its data section
)

func TestCameraReleaseCandidate(t *testing.T) {
	stock := fixtures(t)[1]
	if digest(stock) != "aaec444d4c0aa988229ba009d875c3d811422b9003a21b68c234d9ec1712d46b" {
		t.Skip("the second fixture is not the GOG executable as shipped")
	}
	// The executable that was run: as TestPacingResearchBuild makes it.
	k := pacedBuilds[0]
	b := bytes.Clone(stock)
	copy(b[k.entryOff:], b32(k.at))
	copy(b[k.sizeOff:], b32(0x98d343))
	copy(b[k.atOff:], researchStub(k.at, k.getModule, k.getProc, 0x98f560, k.entry))
	fs := releaseFixes(b, mustAnalyze(t, b))
	core := bytes.Clone(b)
	for _, row := range []int{0, rowPump, rowLAA, rowControls} {
		for _, ed := range fs[row].Edits {
			copy(core[ed.Off:], ed.Data)
		}
	}
	ran, e := addEarlier(core, defaultMouse)
	if e != nil || digest(ran) != ranOnWindows {
		t.Fatal(e, digest(ran))
	}
	// The release candidate's layout, from this patcher's pieces.
	p := mustParse(t, ran)
	n := len(p.sections)
	code, data, rel := p.sections[n-3], p.sections[n-2], p.sections[n-1]
	if code.name != codeSection || code.size != 0x200 || data.name != dataSection || rel.name != relSection {
		t.Fatal("sections of the executable that was run")
	}
	rc := slices.Concat(ran[:code.raw+0x200], bytes.Repeat([]byte{0xcc}, 0xe00), ran[code.raw+0x200:])
	put32(rc, code.hdr+8, 0x1000)                  // the code section's size in memory,
	put32(rc, code.hdr+16, 0x1000)                 // and in the file
	put32(rc, data.hdr+20, uint32(data.raw)+0xe00) // the two sections after it are further on in the file
	put32(rc, rel.hdr+20, uint32(rel.raw)+0xe00)   //
	put32(rc, p.opt+4, u32(rc, p.opt+4)+0xe00)     // size of code
	cp := mustParse(t, core)
	l, e := resolveNative(cp)
	if e != nil {
		t.Fatal(e)
	}
	c, e := resolveCamera(cp)
	if e != nil || c != cameraBuilds[0].layout {
		t.Fatal(e)
	}
	at := uint32(code.rva) + rcCameraAt
	copy(rc[code.raw+rcCameraAt:], cameraCode(at, uint32(data.rva)+rcStateAt, c, l))
	if e = cameraDetours(cp, rc, c, at); e != nil {
		t.Fatal(e)
	}
	turn := earlierPlaces.look + 0x2e // the displacement of the mouse stub's jump back into the game
	put32(rc, code.raw+int(turn), at+offCameraYaw-(uint32(code.rva)+turn+4))
	if digest(rc) != releaseCandidate || len(rc) != 13274624 {
		t.Fatalf("this patcher's camera code laid out as the release candidate has it is %s (%d bytes), not the release candidate", digest(rc), len(rc))
	}
	// What this version makes of the executable that was run: the camera fix is
	// the one thing to add; the research request stays as it is; and the result
	// holds the same camera code as the release candidate, at another place.
	ar := mustAnalyze(t, ran)
	out, names, e := buildReleaseBundle(ran, ar, everything)
	if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(out[k.atOff:k.atOff+researchSize], ran[k.atOff:k.atOff+researchSize]) {
		t.Fatal(e, names)
	}
	out = withoutFloor(t, out)
	ad, e := inspect(out)
	if e != nil || ad.layout != 2 || ad.w != (payload{Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}) {
		t.Fatalf("%+v %v", ad.w, e)
	}
	op := mustParse(t, out)
	mine := out[op.sections[8].raw+0x120 : op.sections[8].raw+0x120+cameraSize]
	theirs := rc[code.raw+rcCameraAt : code.raw+rcCameraAt+cameraSize]
	blank := func(piece []byte) []byte {
		c := bytes.Clone(piece)
		for _, f := range slices.Concat(cameraHereFields, cameraRelFields, []int{cameraMenuField, cameraTableField, cameraStateField}) {
			copy(c[f:], []byte{0, 0, 0, 0})
		}
		return c
	}
	if !bytes.Equal(blank(mine), blank(theirs)) || bytes.Equal(mine, theirs) {
		t.Fatal("the camera code in this version's layout is not the release candidate's code")
	}
	// Every jump and call that leaves the piece leads to the same place in the
	// game from either place.
	for _, f := range cameraRelFields {
		if rel32(mine, uint32(op.sections[8].rva)+0x120, f) != rel32(theirs, at, f) {
			t.Fatalf("the branch at %#x leads somewhere else in this version's layout", f)
		}
	}
	// The release candidate itself is not something this version takes over:
	// its sections are in a layout of its own. Nothing is written to it.
	arc := mustAnalyze(t, rc)
	frc := releaseFixes(rc, arc)
	if frc[rowCamera].Status != unsupported || frc[rowNative].Status != unsupported || !strings.Contains(frc[rowNative].Detail, "is not what any version writes") {
		t.Fatalf("%+v", frc[rowCamera])
	}
	if same, names, e := buildReleaseBundle(rc, arc, everything); e != nil || len(names) != 0 || !bytes.Equal(same, rc) {
		t.Fatal("something was written to the release candidate", e, names)
	}
}
