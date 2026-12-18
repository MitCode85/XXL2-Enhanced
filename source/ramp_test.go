package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The camera fix's fifth part, the ceiling that does not pull the camera up:
// the code as the play-tested build has it without its recorder, where the
// allocator puts it, what it relies on in the game found and pinned, put in,
// recognised and taken out on the synthetic image; left out, and nothing else,
// where a build does not have what it needs; added to what the first build of
// this version and version 0.1.16 installed; and, with the game files, the
// same on the two builds.

// The template is the code of docs/ramp-ceiling.s with its two fields left
// zero: the bytes of the hand-off's reference, whose SHA-256 this is. It saves
// the flags and every register first and restores them last, and the way into
// the camera code's owner check that it uses is the one that leaves out the
// test of the manager's flags and nothing else.
func TestRampTemplate(t *testing.T) {
	if len(rampTemplate) != 0x4b || rampSize != 0x4b || digest(rampTemplate) != "c884afcf9cf01f8fb8e3d018923206cbfdc5730978f4178fe27290859260532f" {
		t.Fatal(len(rampTemplate), digest(rampTemplate))
	}
	for _, f := range []struct {
		at     int
		before string
	}{{offRampOwner, "75 33 E8"}, {offRampBack, "61 9D E9"}} {
		b := hexbytes(f.before)
		if !bytes.Equal(rampTemplate[f.at:f.at+4], []byte{0, 0, 0, 0}) || !bytes.Equal(rampTemplate[f.at-len(b):f.at], b) {
			t.Fatalf("field at %#x", f.at)
		}
	}
	if offRampOwner != 0x12 || offRampBack != 0x47 || offRampBack+4 != rampSize {
		t.Fatal("the fields are not where the hand-off has them")
	}
	// First and last: pushfd, pushad, cld; popad, popfd, and the jump on.
	if !bytes.HasPrefix(rampTemplate, hexbytes("9C 60 FC 89 FB")) || !bytes.Equal(rampTemplate[0x44:0x47], hexbytes("61 9D E9")) {
		t.Fatal("the code does not begin and end by keeping the flags and the registers")
	}
	// The manager's flags: every bit but 0x800 and 0x8000 sends it straight to
	// the end. Every other way to the end goes there too, and nothing jumps
	// anywhere else.
	if !bytes.Equal(rampTemplate[5:0x0f], hexbytes("F7 83 20 03 00 00 FF 77 FF FF")) || ^uint32(0xffff77ff) != 0x8800 {
		t.Fatal("the test of the manager's flags")
	}
	for _, j := range []int{0x0f, 0x18, 0x28, 0x37, 0x3d} {
		if op := rampTemplate[j]; (op != 0x74 && op != 0x75 && op != 0x76) || j+2+int(rampTemplate[j+1]) != 0x44 {
			t.Fatalf("the jump at %#x does not lead to the end", j)
		}
	}
	// The height that came in is the routine's own local, read three times
	// and never written; xmm1 is the one register that changes.
	if n := bytes.Count(rampTemplate, hexbytes("4D E4")) + bytes.Count(rampTemplate, hexbytes("45 E4")); n != 3 {
		t.Fatalf("the local at -1Ch is named %d times", n)
	}
	if !bytes.Equal(rampTemplate[0x3f:0x44], hexbytes("F3 0F 10 4D E4")) || bytes.Contains(rampTemplate, hexbytes("F3 0F 11")) || bytes.Contains(rampTemplate, hexbytes("89 45")) || bytes.Contains(rampTemplate, hexbytes("89 83")) {
		t.Fatal("the code stores something, or does not take the height that came in")
	}
	// The owner check, as the camera code has it: its usual way in loads the
	// mask of the flags it refuses and jumps over the second way in, which
	// loads none; what follows is one and the same. Neither was changed for
	// this part (TestCameraTemplate holds the template's SHA-256).
	if offOwnerAnyFlags != 7 || !bytes.HasPrefix(cameraTemplate, hexbytes("B8 FF 7F FF FF EB 05 B8 00 00 00 00 31 C9 31 FF")) {
		t.Fatal("the camera code's owner check does not begin as this part takes it to")
	}
	// Filled in: the two fields and nothing else, each leading where it is told.
	for _, at := range []uint32{0x2093000 + 0x10f0, 0x7000 + 0xd40, 0x7fff0000} {
		owner, cont := at-0xf00+offOwnerAnyFlags, uint32(0x4b8c6c)
		piece := rampCode(at, owner, rampLayout{site: 0x4b86e0, cont: cont})
		if rel32(piece, at, offRampOwner) != owner || rel32(piece, at, offRampBack) != cont {
			t.Fatalf("at %#x: the fields lead to %#x and %#x", at, rel32(piece, at, offRampOwner), rel32(piece, at, offRampBack))
		}
		copy(piece[offRampOwner:], []byte{0, 0, 0, 0})
		copy(piece[offRampBack:], []byte{0, 0, 0, 0})
		if !bytes.Equal(piece, rampTemplate) {
			t.Fatalf("at %#x: something else than the two fields was filled in", at)
		}
	}
	if digest(rampTemplate) != "c884afcf9cf01f8fb8e3d018923206cbfdc5730978f4178fe27290859260532f" {
		t.Fatal("the template was written to")
	}
}

// Where the allocator puts it, for everything the sections can hold: last,
// on a multiple of sixteen, in the one page where the boss camera's code is
// not there and in the second where it is. Nothing else moves for it, the
// data is the same, and no payload needs more room than it has.
func TestRampLayout(t *testing.T) {
	const code = 0x2092000
	seen := 0
	for b := 1; b < 32; b++ {
		w, ok := payloadOf(uint16(b))
		if !ok || !w.Ramp {
			continue
		}
		seen++
		if w.Mouse {
			w.M = defaultMouse
		}
		pl, e := layout(code, w)
		v := w
		v.Ramp = false
		was, e2 := layout(code, v)
		if e != nil || e2 != nil {
			t.Fatalf("%+v: %v %v", w, e, e2)
		}
		room := map[bool]int{false: 0x1000, true: 0x2000}[w.Boss]
		last := pl.code.pieces[len(pl.code.pieces)-1]
		if codeRoom(w) != room || pl.code.room != room || was.code.room != room || last.name != "ramp ceiling code" || last.size != 0x4b || last.at != (was.code.used+15)&^15 ||
			pl.ramp != code+uint32(last.at) || pl.code.used != last.at+0x4b || pl.code.used > room || was.ramp != 0 {
			t.Fatalf("%+v: the piece %+v, %#x of %#x in use (%#x without it)", w, last, pl.code.used, room, was.code.used)
		}
		// Everything else where it was, and the data untouched.
		pl.ramp, pl.code.used, pl.code.pieces = 0, was.code.used, pl.code.pieces[:len(pl.code.pieces)-1]
		if !slices.Equal(pl.code.pieces, was.code.pieces) || !slices.Equal(pl.data.pieces, was.data.pieces) {
			t.Fatalf("%+v: something else moved", w)
		}
		if !reflect.DeepEqual(pl, was) {
			t.Fatalf("%+v: the plan differs in more than this piece:\n%+v\n%+v", w, pl, was)
		}
	}
	if seen != 6 {
		t.Fatal(seen)
	}
	// The numbers for the layouts that matter most.
	for _, c := range []struct {
		w        payload
		at, used int
	}{
		{payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}, 0x10f0, 0x113b}, // what the window installs
		{payload{Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}, 0x1020, 0x106b},
		{payload{Timer: true, Mouse: true, Camera: true, Ramp: true, M: defaultMouse}, 0xf20, 0xf6b}, // where a build does not take the boss camera's release
		{payload{Camera: true, Ramp: true}, 0xd40, 0xd8b},
	} {
		pl, e := layout(code, c.w)
		if e != nil || pl.ramp != code+uint32(c.at) || pl.code.used != c.used {
			t.Fatalf("%+v: %v at %#x, %#x in use", c.w, e, pl.ramp-code, pl.code.used)
		}
	}
	// It is asked for by itself, or beside the mouse code only: refused before
	// anything is looked at.
	asGame(t)
	core := bare(t, mock{})
	for _, w := range []payload{{Ramp: true}, {Timer: true, Ramp: true}, {Mouse: true, Ramp: true, M: defaultMouse}} {
		if _, e := inject(core, w); e == nil || !strings.Contains(e.Error(), "the ramp ceiling code goes in only beside the camera code") && !strings.Contains(e.Error(), "nothing to add") {
			t.Fatalf("%+v: %v", w, e)
		}
	}
}

// On the synthetic image, beside the camera code alone and beside everything:
// the piece where the allocator puts it, its two fields what they have to be,
// the one jump led to it, nothing else of the game changed, nothing else in
// the sections changed but what they say they hold, nothing for Windows to
// fix up, and all of it out again.
func TestRampOnSyntheticImage(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	p := mustParse(t, core)
	if rl, e := resolveRamp(p, mockCam); e != nil || rl != mockRamp {
		t.Fatalf("%+v %v", rl, e)
	}
	if e := rampFits(core); e != nil {
		t.Fatal(e)
	}
	site := mockOff(int(mockRamp.site))
	if j := core[site : site+5]; j[0] != 0xe9 || mockRamp.site+5+u32(j, 1) != mockRamp.cont {
		t.Fatalf("the synthetic image's jump: % X", j)
	}
	for _, w := range []payload{
		{Camera: true, Ramp: true},
		{Timer: true, Camera: true, Ramp: true},
		{Mouse: true, Camera: true, Ramp: true, M: defaultMouse},
		{Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse},
		{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: mouseSettings{0.3, 12, true}},
	} {
		out := mustAdd(t, core, w)
		im := checkLoaderRules(t, out)
		pl, e := layout(mImage, w)
		if e != nil {
			t.Fatal(e)
		}
		room := codeRoom(w)
		code := im.sections[8]
		if code.name != ".xxlcode" || int(code.rsize) != room || len(im.sections) != map[bool]int{false: 10, true: 11}[w.Mouse] {
			t.Fatalf("%+v: sections %+v", w, im.sections[8:])
		}
		ad, e := inspect(out)
		if e != nil || ad.layout != 2 || ad.w != w || ad.used != pl.code.used {
			t.Fatalf("%+v: %+v %v", w, ad.w, e)
		}
		sec := out[code.raw : int(code.raw)+room]
		if sec[14] != byte(w.bits()) || sec[14]&0x10 == 0 || sec[15] != 0 {
			t.Fatalf("%+v: the section says it holds %#x", w, sec[14])
		}
		at := pl.ramp
		piece := sec[at-mImage : at-mImage+rampSize]
		if rel32(piece, at, offRampOwner) != pl.camera+7 || rel32(piece, at, offRampBack) != mockRamp.cont {
			t.Fatalf("%+v: the piece calls %#x and goes on to %#x", w, rel32(piece, at, offRampOwner), rel32(piece, at, offRampBack))
		}
		// What it calls is the owner check's second way in: five bytes that
		// load no mask, and then what the first way in jumps to.
		if owner := sec[pl.camera-mImage:]; !bytes.Equal(owner[7:14], hexbytes("B8 00 00 00 00 31 C9")) || owner[5] != 0xeb || 7+int(owner[6]) != 12 {
			t.Fatalf("%+v: the owner check is not where the piece calls it", w)
		}
		blank := bytes.Clone(piece)
		copy(blank[offRampOwner:], []byte{0, 0, 0, 0})
		copy(blank[offRampBack:], []byte{0, 0, 0, 0})
		if !bytes.Equal(blank, rampTemplate) || !bytes.Equal(sec[pl.code.used:], bytes.Repeat([]byte{0xcc}, room-pl.code.used)) {
			t.Fatalf("%+v: the piece is not the template, or something follows it", w)
		}
		// The jump: the same instruction, led to the piece.
		if j := out[site : site+5]; j[0] != 0xe9 || mockRamp.site+5+u32(j, 1) != at {
			t.Fatalf("%+v: the jump: % X", w, j)
		}
		// Against the same without this part: of the game's own bytes the four
		// of the jump's displacement and nothing else; in the added code what
		// the section says it holds and the piece, which lies in what was
		// filler; the data and the relocation table the same.
		v := w
		v.Ramp = false
		was := mustAdd(t, core, v)
		if len(was) != len(out) {
			t.Fatalf("%+v: the file is %d bytes longer for it", w, len(out)-len(was))
		}
		for _, off := range changedOffsets(was, out) {
			switch {
			case off > site && off < site+5, off == int(code.raw)+14, off >= int(code.raw)+int(at-mImage) && off < int(code.raw)+int(at-mImage)+rampSize:
			default:
				t.Fatalf("%+v: byte %#x of the file differs for this part", w, off)
			}
		}
		if n := len(changedOffsets(was[0x400:code.raw], out[0x400:code.raw])); n < 1 || n > 4 {
			t.Fatalf("%+v: %d bytes of the game changed", w, n)
		}
		if oldSec := was[code.raw : int(code.raw)+room]; !bytes.Equal(oldSec[at-mImage:at-mImage+rampSize], bytes.Repeat([]byte{0xcc}, rampSize)) {
			t.Fatalf("%+v: the piece is not in what was filler", w)
		}
		// No address in the piece or in the jump for Windows to fix up; loaded
		// somewhere else, the piece is the same bytes.
		pp := mustParse(t, out)
		relocs, other, e := pp.relocEntries()
		if e != nil || len(other) != 0 {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if r+3 >= at && r < at+rampSize || r+3 >= mockRamp.site && r < mockRamp.site+5 {
				t.Fatalf("%+v: a relocation in the ramp ceiling code or its jump at %#x", w, r)
			}
		}
		m := mapImage(im, out)
		relocate(t, im, m, 0x10000000)
		if !bytes.Equal(m[at:at+rampSize], piece) {
			t.Fatalf("%+v: the piece changes when the image is loaded elsewhere", w)
		}
		// And out again: the image it was added to, and what it held.
		back, got, e := strip(out)
		clean := bytes.Clone(core)
		put32(clean, p.opt+64, 0)
		if e != nil || got != w || !bytes.Equal(back, clean) {
			t.Fatalf("%+v: taking it out again: %v", w, e)
		}
		// What rampUndo reads back from the piece is what was changed.
		s, j, e := rampUndo(piece, at)
		if e != nil || s != mockRamp.site || !bytes.Equal(j, core[site:site+5]) {
			t.Fatalf("%+v: read back: site %#x, jump % X (%v)", w, s, j, e)
		}
	}
	// A piece that claims to go on to somewhere before the image begins.
	bad := rampCode(mImage+0xd40, mImage+0x17, rampLayout{cont: 3})
	if _, _, e := rampUndo(bad, mImage+0xd40); e == nil {
		t.Fatal("followed")
	}
	if digest(rampTemplate) != "c884afcf9cf01f8fb8e3d018923206cbfdc5730978f4178fe27290859260532f" {
		t.Fatal("the template was written to")
	}
}

// One change to what this part needs in the game, and it is left out: the row
// says which part and why, the rest of the camera fix and everything else goes
// in, nothing of this part is written, and the row then reads installed with
// the reason, with nothing left to do.
func TestRampRefusals(t *testing.T) {
	asGame(t)
	le := binary.LittleEndian
	flip := func(rva int) func(b []byte) { return func(b []byte) { b[mockOff(rva)] ^= 1 } }
	rel := func(next, target int) uint32 { return uint32(int32(target - next)) }
	const differs, probe = "camera clearance code differs from the known builds", "camera code calls something other than the known overhead probe routine"
	for label, c := range map[string]struct {
		change func(b []byte)
		reason string
	}{
		"the routine begins otherwise":       {flip(mRamp + 3), "camera clearance signature found 0 times"},
		"the routine twice":                  {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mRamp):mockOff(mRamp)+15]) }, "camera clearance signature found 2 times"},
		"a byte of the routine":              {flip(mRamp + 0x1a), differs},
		"its last byte":                      {flip(mRamp + 0x3f), differs},
		"the path keeps another local":       {flip(mRamp + 0x2e), differs},
		"the way out writes another field":   {flip(mRamp + 0x37), differs},
		"the jump is a call":                 {func(b []byte) { b[mockOff(mRamp)+0x25] = 0xe8 }, differs},
		"the jump leads elsewhere":           {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x26:], 0) }, differs},
		"the jump leads one byte on":         {flip(mRamp + 0x26), differs},
		"the probe is not a call":            {func(b []byte) { b[mockOff(mRamp)+0x13] = 0xe9 }, differs},
		"another routine is the probe":       {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x14:], rel(mRamp+0x18, mBossBlend)) }, probe},
		"a byte of the probe":                {flip(mRampProbe + 0x05), probe},
		"the probe returns otherwise":        {flip(mRampProbe + 0x0f), probe},
		"the probe is outside the file":      {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x14:], rel(mRamp+0x18, mEmpty+0x10)) }, probe},
		"its game state is not relocated":    {func(b []byte) { copy(b[mockPad2Reloc(mRamp+0x0f):], []byte{0, 0}) }, differs},
		"its game state is read-only data":   {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x0f:], mBase+mRdata+0x100) }, "game state in camera clearance: address is not in the expected kind of section"},
		"its game state is not the camera's": {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x0f:], mBase+mMenu+4) }, "the clearance routine and the camera routines do not read the same game state"},
		"the margin is not relocated":        {func(b []byte) { copy(b[mockPad2Reloc(mRamp+0x21):], []byte{0, 0}) }, differs},
		"the margin is in writable data":     {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x21:], mBase+mData+0x100) }, "camera clearance margin: address is not in the expected kind of section"},
		"the margin is in code":              {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x21:], mBase+mRampProbe) }, "camera clearance margin: address is not in the expected kind of section"},
		"the margin is below the image":      {func(b []byte) { le.PutUint32(b[mockOff(mRamp)+0x21:], 0x1000) }, "camera clearance margin: address below the image"},
		"the margin is another number":       {func(b []byte) { le.PutUint32(b[mockOff(mRampGap):], 0x3dcccccd) }, "camera clearance margin: unexpected value"},
		"the margin is nothing":              {func(b []byte) { le.PutUint32(b[mockOff(mRampGap):], 0) }, "camera clearance margin: unexpected value"},
	} {
		b := mock{}.build()
		c.change(b)
		a, e := analyze(b)
		if e != nil {
			t.Fatal(label, e)
		}
		p := mustParse(t, b)
		cam, e := resolveCamera(p)
		if e != nil {
			t.Fatalf("%s: the camera routines themselves are not found: %v", label, e)
		}
		if _, e = resolveRamp(p, cam); e == nil || e.Error() != c.reason {
			t.Fatalf("%s: the resolver says %v", label, e)
		}
		// Offered, with the reason this part is left out, and no word about
		// the other.
		f := cameraStatus(b)
		if f.Status != ready || !f.Sections || f.Update || !strings.Contains(f.Detail, " The ramp ceiling correction cannot be added to this executable ("+c.reason+") and is left out.") || strings.Contains(f.Detail, "boss camera's release") {
			t.Fatalf("%s: %+v", label, f)
		}
		out, names, e := buildReleaseBundle(b, a, everything)
		if e != nil || !slices.Contains(names, cameraName) || !slices.Contains(names, nativeName) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		// The rest is whole: the boss camera's release is not held up by it.
		ad, e := inspect(out)
		if e != nil || ad.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, M: defaultMouse}) {
			t.Fatalf("%s: the sections hold %+v (%v)", label, ad.w, e)
		}
		site := mockOff(int(mockRamp.site))
		if !bytes.Equal(out[site:site+5], b[site:site+5]) || ad.used != bossPlacesFor[true].used {
			t.Fatalf("%s: something of the ramp ceiling code was written", label)
		}
		// Installed, with the reason: it does not read as whole, there is
		// nothing left to do, and Apply again adds nothing.
		after := releaseFixes(out, mustAnalyze(t, out))
		if f := after[rowCamera]; f.Status != applied || f.Update || !strings.HasPrefix(f.Detail, "The camera code and boss camera release are in .xxlcode") ||
			!strings.Contains(f.Detail, " The ramp ceiling correction cannot be added to this executable ("+c.reason+"); the rest of the camera fix stays as it is.") {
			t.Fatalf("%s: afterwards %+v", label, f)
		}
		if planCount(after, everything) != 0 {
			t.Fatalf("%s: something left to do", label)
		}
		if again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), everything); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
			t.Fatalf("%s: Apply again: %v %v", label, e, names)
		}
		// Asked for outright, it is refused with the same reason.
		w := ad.w
		w.Ramp = true
		if _, e = addSections(ad.core, w); e == nil || e.Error() != c.reason {
			t.Fatalf("%s: asked for outright: %v", label, e)
		}
	}
	// An executable that takes neither part: each is named with its reason,
	// and the camera fix is what version 0.1.16 installed.
	b := mock{}.build()
	flip(mRamp + 0x1a)(b)
	flip(mBossSector + 0x1d)(b)
	f := cameraStatus(b)
	if f.Status != ready || !strings.Contains(f.Detail, "The boss camera's release for the mouse cannot be added to this executable (camera sector code differs from the known builds) and is left out.") ||
		!strings.Contains(f.Detail, " The ramp ceiling correction cannot be added to this executable ("+differs+") and is left out.") {
		t.Fatalf("%+v", f)
	}
	out, _, e := buildReleaseBundle(b, mustAnalyze(t, b), everything)
	if e != nil {
		t.Fatal(e)
	}
	ad, e := inspect(out)
	if e != nil || ad.w != (payload{Timer: true, Mouse: true, Camera: true, M: defaultMouse}) {
		t.Fatalf("%+v %v", ad.w, e)
	}
	if f = cameraStatus(out); f.Status != applied || !strings.HasPrefix(f.Detail, "The camera code is in .xxlcode") || strings.Count(f.Detail, "the rest of the camera fix stays as it is.") != 4 { // the two parts damaged here, and the floor gap and floor seam corrections, which the synthetic game of this test does not take
		t.Fatalf("%+v", f)
	}
	// The detour checks what it is about to change for itself.
	core := bare(t, mock{})
	p := mustParse(t, core)
	for label, wrong := range map[string]rampLayout{
		"a site one byte on":              {site: mockRamp.site + 1, cont: mockRamp.cont},
		"a site outside the image":        {site: mImage + 0x100, cont: mockRamp.cont},
		"a jump that leads elsewhere":     {site: mockRamp.site, cont: mockRamp.cont + 1},
		"a site that is the probe's call": {site: mRamp + 0x13, cont: mRampProbe},
	} {
		if e := rampDetour(p, bytes.Clone(core), wrong, mImage+0xd40); e == nil {
			t.Fatalf("%s: written", label)
		}
	}
	// A plan that puts the jump one byte on: the routine is the known one,
	// and it is the instruction that says no. One that looks for the manager's
	// call where there is none. And the real plan, which finds nothing here.
	for reason, change := range map[string]func(k *rampPlan){
		"camera clearance code at the hook does not match":                        func(k *rampPlan) { k.site++ },
		"the camera manager does not call the clearance routine where expected":   func(k *rampPlan) { k.call++ },
		"camera clearance signature found 0 times":                                func(k *rampPlan) { *k = gameRamp },
		"camera clearance margin: unexpected value":                               func(k *rampPlan) { k.clearance++ },
		"camera clearance margin: operand is not a relocated address":             func(k *rampPlan) { k.limit-- },
		"game state in camera clearance: operand is not a relocated address":      func(k *rampPlan) { k.root++ },
		"camera code calls something other than the known overhead probe routine": func(k *rampPlan) { k.probe = []int{0x14, 0x26} },
	} {
		k := mockRampPlan()
		change(&k)
		ramp = k
		if _, e := resolveRamp(p, mockCam); e == nil || e.Error() != reason {
			t.Fatalf("want %q, got %v", reason, e)
		}
	}
	ramp = mockRampPlan()
	// The manager's call led somewhere else: the manager is then not the
	// known one, and nothing of the camera fix is offered.
	b = mock{}.build()
	le.PutUint32(b[mockOff(mCamManager)+0x29:], rel(mCamManager+0x2d, mRampProbe))
	if f := cameraStatus(b); f.Status != unsupported || !strings.Contains(f.Detail, "camera manager code differs from the known builds") {
		t.Fatalf("%+v", f)
	}
}

// A game as the first build of this version left it: the camera fix with its
// fourth part and without its fifth. The row offers the update, one Apply adds
// it and nothing else, the result is the file a first installation gives, and
// the mouse settings are kept. So for what version 0.1.16 left, where both
// parts are added at once, and for every other shape an installation can have.
func TestRampAddedToAnEarlierInstallation(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	fresh, _, e := buildReleaseBundle(stock, a, defaultOptions)
	if e != nil {
		t.Fatal(e)
	}
	whole, e := inspect(fresh)
	if e != nil || whole.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}) {
		t.Fatalf("%+v %v", whole.w, e)
	}
	// What the first build of this version wrote for the same rows.
	first := whole.w
	first.Ramp = false
	was := mustAdd(t, whole.core, first)
	fs := releaseFixes(was, mustAnalyze(t, was))
	f := fs[rowCamera]
	if f.Status != ready || !f.Update || !f.Sections || f.Detail != "The camera fix of an earlier build is installed. This version adds the ramp ceiling correction; what that needs in the game was found by signature and is the code of the known builds."+floorStaysOut {
		t.Fatalf("%+v", f)
	}
	if rowText(fs, nil, rowCamera, defaultOptions) != "Update ready" || planCount(fs, defaultOptions) != 1 || !canApply(fs, aspectStatus(was), mouseStatus(was), defaultOptions, false) {
		t.Fatal("the window does not offer the update")
	}
	for i, g := range fs {
		if i != rowCamera && i != rowLAA && g.Status != applied {
			t.Fatalf("row %d (%s) reads %s on an installation of the first build: %s", i, g.Name, g.Status, g.Detail)
		}
	}
	if s := summary(fs, aspectStatus(was), mouseStatus(was), installState{base: "x"}, defaultOptions, false, savedSame); s != "Ready to update: Camera fix." {
		t.Fatal(s)
	}
	up, names, e := buildReleaseBundle(was, mustAnalyze(t, was), defaultOptions)
	if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, fresh) {
		t.Fatal("an installation of the first build brought up to date differs from a first installation", e, names)
	}
	if e = verifyBundle(was, fs, mouseStatus(was), up, defaultOptions); e != nil {
		t.Fatal(e)
	}
	// A verification that would let the update be skipped does not.
	if e = verifyBundle(was, fs, mouseStatus(was), was, defaultOptions); e == nil || !strings.Contains(e.Error(), "cannot verify "+cameraName) {
		t.Fatal(e)
	}
	// Apply again: nothing to do, the same file.
	if again, names, e := buildReleaseBundle(up, mustAnalyze(t, up), defaultOptions); e != nil || len(names) != 0 || !bytes.Equal(again, up) {
		t.Fatal("not idempotent", e, names)
	}
	// With mouse settings of the player's own: kept.
	custom := mouseSettings{0.2, 30, true}
	first.M = custom
	mine := mustAdd(t, whole.core, first)
	up, names, e = buildReleaseBundle(mine, mustAnalyze(t, mine), defaultOptions)
	if e != nil || !slices.Equal(names, []string{cameraName}) || mouseStatus(up).Cur != custom {
		t.Fatal(e, names)
	}
	want, _, _ := buildReleaseBundle(stock, a, essentials(Options{Mouse: custom}))
	if !bytes.Equal(up, want) {
		t.Fatal("with the player's mouse settings the update differs from a first installation with them")
	}
	// Changed in the same Apply: the update and the new numbers.
	up, names, e = buildReleaseBundle(was, mustAnalyze(t, was), essentials(Options{Mouse: custom}))
	if e != nil || len(names) != 2 || names[0] != cameraName || !bytes.Equal(up, want) {
		t.Fatal(e, names)
	}
	// Mouse settings changed afterwards, and the 4 GB flag set: neither part
	// is dropped for it.
	up, names, e = buildReleaseBundle(fresh, mustAnalyze(t, fresh), Options{LAA: true, Native: true, Controls: true, Camera: true, Mouse: custom})
	if ad, e2 := inspect(up); e != nil || e2 != nil || len(names) != 2 || !ad.w.Boss || !ad.w.Ramp || ad.w.M != custom {
		t.Fatal(e, e2, names)
	}
	// Every other shape an installation can have, brought up to date with the
	// usual selection, is that same file; each reads as something to do first.
	for label, w := range map[string]payload{
		"what v0.1.16 wrote":                       {Timer: true, Mouse: true, Camera: true, M: defaultMouse},
		"camera code alone":                        {Camera: true},
		"camera code and this part":                {Camera: true, Ramp: true},
		"timer, camera code and this part":         {Timer: true, Camera: true, Ramp: true},
		"mouse code, camera code and this part":    {Mouse: true, Camera: true, Ramp: true, M: defaultMouse},
		"everything but the boss camera's release": {Timer: true, Mouse: true, Camera: true, Ramp: true, M: defaultMouse},
		"the first build's without the timer":      {Mouse: true, Camera: true, Boss: true, M: defaultMouse},
		"the whole camera fix without the timer":   {Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse},
		"the engine timing fix alone":              {Timer: true},
		"timer and mouse code (v0.1.15)":           {Timer: true, Mouse: true, M: defaultMouse},
	} {
		b := mustAdd(t, whole.core, w)
		fs := releaseFixes(b, mustAnalyze(t, b))
		if planCount(fs, defaultOptions) == 0 {
			t.Fatalf("%s: nothing to do", label)
		}
		// Where the camera code is there and a part is missing that this
		// executable takes, the row reads as an update.
		if f := fs[rowCamera]; w.Camera && (!w.Ramp || w.Mouse && !w.Boss) && (f.Status != ready || !f.Update) {
			t.Fatalf("%s: %+v", label, f)
		}
		up, _, e := buildReleaseBundle(b, mustAnalyze(t, b), defaultOptions)
		if e != nil || !bytes.Equal(up, fresh) {
			t.Fatalf("%s: brought up to date it is another file (%v)", label, e)
		}
	}
	// The camera code and this part without the mouse code: installed, and the
	// row says what the fourth part waits for.
	lone := mustAdd(t, whole.core, payload{Camera: true, Ramp: true})
	if f := cameraStatus(lone); f.Status != applied || f.Update || f.Detail != "The camera code and ramp ceiling correction are in .xxlcode (0xD8B of 0x1000 bytes in use), reached from ten places; its state is 0xF0 bytes of .xxldata. The boss camera's release for the mouse goes in with the mouse code."+floorStaysOut {
		t.Fatalf("%+v", f)
	}
	// Selections the window does not offer. The camera fix not asked for, on
	// the first build's installation: nothing is added to it, and new mouse
	// settings still go in. And the mouse code added to the camera code alone
	// with the camera fix not asked for: it brings the fourth part, which
	// waits for it, and not the fifth, which the row was not asked for; the
	// row reads as it did.
	notCamera := Options{Native: true, Controls: true, Mouse: custom}
	up, names, e = buildReleaseBundle(was, mustAnalyze(t, was), notCamera)
	if ad, e2 := inspect(up); e != nil || e2 != nil || len(names) != 1 || ad.w.Ramp || !ad.w.Boss || ad.w.M != custom || cameraStatus(up).Status != ready {
		t.Fatal(e, e2, names)
	}
	alone := mustAdd(t, whole.core, payload{Timer: true, Camera: true})
	if f := cameraStatus(alone); f.Status != ready || !f.Update || !strings.Contains(f.Detail, "The boss camera's release for the mouse goes in with the mouse code.") {
		t.Fatalf("%+v", f)
	}
	up, names, e = buildReleaseBundle(alone, mustAnalyze(t, alone), Options{Native: true, Controls: true})
	if ad, e2 := inspect(up); e != nil || e2 != nil || !slices.Contains(names, nativeName) || slices.Contains(names, cameraName) || !ad.w.Boss || ad.w.Ramp {
		t.Fatal(e, e2, names)
	}
	if f := cameraStatus(up); f.Status != ready || !f.Update {
		t.Fatalf("%+v", f)
	}
	// From the layout of v0.1.5 to v0.1.14.
	old, e := addEarlier(whole.core, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	if up, _, e := buildReleaseBundle(old, mustAnalyze(t, old), defaultOptions); e != nil || !bytes.Equal(up, fresh) {
		t.Fatal("from the layout of v0.1.5 to v0.1.14:", e)
	}
	// Removing it all gives the game back whichever way it came.
	if back, _, e := strip(fresh); e != nil || !bytes.Equal(back, whole.core) {
		t.Fatal(e)
	}
}

// Installed, and then one bit different: in the piece, in the jump that leads
// to it, in what the section says it holds, or in the game's code and data the
// piece was built on. None of it is taken for this patcher's work, and nothing
// is added to it or changed in it.
func TestRampDamaged(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	out, names, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil || !slices.Contains(names, cameraName) {
		t.Fatal(e, names)
	}
	ad, e := inspect(out)
	if e != nil || !ad.w.Ramp || ad.used != 0x113b {
		t.Fatalf("%+v %v", ad.w, e)
	}
	code := int(readRaw(t, out).sections[8].raw)
	at := code + 0x10f0
	site := mockOff(int(mockRamp.site))
	places := map[string]int{
		"its first byte": at, "the mask of the flags": at + 0x0c, "the first jump to the end": at + 0x10, "the call of the owner check": at + 0x12, "its last byte": at + 0x15,
		"the test of the answer": at + 0x17, "a test for a number": at + 0x21, "the local": at + 0x2c, "the comparison": at + 0x3b, "its jump": at + 0x3d, "what it takes": at + 0x42,
		"the registers back": at + 0x44, "the jump on": at + 0x47, "the last byte": at + rampSize - 1, "the byte after it": at + rampSize, "filler before it": at - 1,
		"what the section says it holds": code + 14, "the owner check's second way in": code + 0x1f0 + 8,
		"the routine before the jump": mockOff(mRamp) + 0x1a, "the path beside it": mockOff(mRamp) + 0x2b, "the way out": mockOff(mRamp) + 0x33, "the probe": mockOff(mRampProbe) + 3, "the margin": mockOff(mRampGap) + 1,
	}
	for k := 0; k < 5; k++ {
		places["the jump, byte "+string(rune('0'+k))] = site + k
	}
	for label, off := range places {
		for _, mask := range []byte{1, 0x80} {
			bad := bytes.Clone(out)
			bad[off] ^= mask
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
		}
	}
	// A section that holds this part and says it does not, and one that says
	// it does and holds the first build's.
	hides := bytes.Clone(out)
	hides[code+14] &^= 0x10
	first := ad.w
	first.Ramp = false
	lies := mustAdd(t, ad.core, first)
	lies[code+14] |= 0x10
	for label, b := range map[string][]byte{"hides": hides, "lies": lies} {
		if f := cameraStatus(b); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	// The jump on made to point far beyond the image, and before it begins:
	// said, not followed.
	end := uint32(mImage + 0x10f0 + rampSize)
	for _, d := range []uint32{0x70000000, 3 - end} {
		far := bytes.Clone(out)
		binary.LittleEndian.PutUint32(far[at+offRampBack:], d)
		if f := cameraStatus(far); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("%#x: %+v", d, f)
		}
	}
}

// The two builds, by what was found in each by hand for this part: the
// clearance routine, the jump and where it leads; and the SHA-256 of what the
// window installs, without and with the 4 GB flag.
var rampBuilds = []struct {
	name       string
	fn         uint32
	layout     rampLayout
	usual, all string
}{
	{"GOG", 0x4b8440, rampLayout{site: 0x4b86e0, cont: 0x4b8c6c},
		"5075d60859de8488f42e64d2b96f93a25bbd97f9a82621da1ac5c141cae1ab05", "edcc09cf0e1026156e99f62ca05f9bfb72959fe2170882609bf90929ec433acd"},
	{"Steam", 0x4b8ae0, rampLayout{site: 0x4b8d80, cont: 0x4b930c},
		"ad2d4b24e2b02b471836702787d24fe9f49f4ba5905a8e0bb697115b7ad389c8", "60774e2159ff7777029d785bb2e7828bf53f6168e7ae55badcd42deb255f30ad"},
}

// withoutRamp is an installation with the camera fix's fifth part taken out
// again: what the first build of this version wrote for the same rows.
func withoutRamp(t *testing.T, b []byte) []byte {
	t.Helper()
	ad, e := inspect(b)
	if e != nil || !ad.w.Ramp {
		t.Fatalf("no ramp ceiling code to take out: %+v %v", ad.w, e)
	}
	w := ad.w
	w.Ramp = false
	return mustAdd(t, ad.core, w)
}

// On the real builds: the signature leads to the routine found by hand, which
// is the pinned code, the same in both builds apart from six calls that leave
// it; the jump, where it leads and what stands around it are what the
// hand-off describes; and what is written differs from what the first build
// of this version wrote by this part and nothing else.
func TestRampOnTheGame(t *testing.T) {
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
		k, first, cam := rampBuilds[im.k], bossBuilds[im.k], cameraBuilds[im.k]
		p := mustParse(t, im.b)
		if hits := p.find(compileSig(gameRamp.sig)); len(hits) != 1 || hits[0] != k.fn {
			t.Fatalf("%s: the routine at %#x", k.name, hits)
		}
		rl, e := resolveRamp(p, cam.layout)
		if e != nil || rl != k.layout || rl.site-k.fn != 0x2a0 || rl.cont-k.fn != 0x82c {
			t.Fatalf("%s: %+v %v", k.name, rl, e)
		}
		// The routine ends with its return 0x84F bytes on, the camera
		// manager's update calls it 0x4B6 bytes in, and the game's blend
		// routine calls it too: two calls in the whole image, and no jump to
		// it. The hook is in the routine, so it serves both.
		at, _ := p.off(int(k.fn), 0x850)
		fn := im.b[at : at+0x850]
		if !bytes.Equal(fn[0x848:0x84f], hexbytes("5F 8B E5 5D C2 14 00")) || fn[0x84f] != 0xcc {
			t.Fatalf("%s: the routine does not end where it is taken to", k.name)
		}
		var callers []uint32
		for _, s := range p.sections {
			if !s.exec {
				continue
			}
			for i := 0; i+5 <= s.size; i++ {
				if op := im.b[s.raw+i]; (op == 0xe8 || op == 0xe9) && uint32(s.rva+i+5)+u32(im.b, s.raw+i+1) == k.fn {
					callers = append(callers, uint32(s.rva+i))
				}
			}
		}
		if !slices.Equal(callers, []uint32{first.layout.blend + 0x4c4, cam.fn[3] + 0x4b6}) {
			t.Fatalf("%s: the routine is reached from %#x", k.name, callers)
		}
		// Before the jump: the height of what is overhead, less the camera's
		// own allowance, less 0.01, into xmm1. After it, where it leads: the
		// three coordinates written, xmm1 as the height. The other path to
		// the way out, five bytes before it, loads the height that came in
		// from the local this part reads.
		if !bytes.Equal(fn[0x28e:0x29c], hexbytes("F3 0F 10 4D F0 F3 0F 5C 4D E0 F3 0F 5C 0D")) || !bytes.Equal(fn[0x2a0:0x2a5], hexbytes("E9 87 05 00 00")) ||
			!bytes.Equal(fn[0x827:0x84f], hexbytes("F3 0F 10 4D E4 F3 0F 10 45 FC 8B 45 08 F3 0F 10 55 E8 5E F3 0F 11 10 F3 0F 11 48 04 F3 0F 11 40 08 5F 8B E5 5D C2 14 00")) {
			t.Fatalf("%s: around the jump and at the way out", k.name)
		}
		// The path is the one for a surface with bit 8 of the byte at 32h set
		// in what the first probe found; the manager is in edi throughout.
		if !bytes.Equal(fn[0x9:0xc], hexbytes("57 8B F9")) || !bytes.Equal(fn[0x1c5:0x1d9], hexbytes("8B B7 FC 04 00 00 8A 46 32 C0 E8 03 A8 01 8B 87 10 05 00 00")) || !bytes.Equal(fn[0x1d9:0x1df], hexbytes("0F 84 C6 00 00 00")) {
			t.Fatalf("%s: the special path does not begin as it is taken to", k.name)
		}
		// Six ways to the way out, of which this is the first; none of the
		// others is touched.
		var ways []int
		for i := 0; i < 0x82c; i++ {
			switch {
			case fn[i] == 0xe9 && i+5+int(int32(u32(fn, i+1))) == 0x82c:
				ways = append(ways, i)
			case fn[i] == 0x0f && fn[i+1]&0xf0 == 0x80 && i+6+int(int32(u32(fn, i+2))) == 0x82c:
				ways = append(ways, i)
			}
		}
		if !slices.Equal(ways, []int{0x2a0, 0x399, 0x3ab, 0x3b4, 0x669, 0x741}) {
			t.Fatalf("%s: ways to the way out: %#x", k.name, ways)
		}
		// No address Windows fixes up lies in the jump.
		relocs, _, e := p.relocEntries()
		if e != nil {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if r+3 >= rl.site && r < rl.site+5 {
				t.Fatalf("%s: a relocation in the jump at %#x", k.name, r)
			}
		}
		a := mustAnalyze(t, im.b)
		usual, names, e := buildReleaseBundle(im.b, a, defaultOptions)
		if e == nil {
			usual = withoutFloor(t, usual)
		}
		if e != nil || !slices.Contains(names, cameraName) || digest(usual) != k.usual {
			t.Fatal(k.name, e, digest(usual))
		}
		all, _, e := buildReleaseBundle(im.b, a, everything)
		if e == nil {
			all = withoutFloor(t, all)
		}
		if e != nil || digest(all) != k.all {
			t.Fatal(k.name, e, digest(all))
		}
		for i, out := range [][]byte{usual, all} {
			ad, e := inspect(out)
			if e != nil || ad.layout != 2 || ad.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, Ramp: true, M: defaultMouse}) || ad.used != 0x113b {
				t.Fatalf("%s: %+v %v", k.name, ad.w, e)
			}
			op := mustParse(t, out)
			code := op.sections[8]
			if len(op.sections) != 11 || code.name != ".xxlcode" || code.size != 0x2000 {
				t.Fatalf("%s: sections %+v", k.name, op.sections[8:])
			}
			pieceAt := uint32(code.rva) + 0x10f0
			piece := out[code.raw+0x10f0 : code.raw+0x10f0+rampSize]
			if rel32(piece, pieceAt, offRampOwner) != uint32(code.rva)+0x1f0+7 || rel32(piece, pieceAt, offRampBack) != rl.cont {
				t.Fatalf("%s: the piece calls %#x and goes on to %#x", k.name, rel32(piece, pieceAt, offRampOwner), rel32(piece, pieceAt, offRampBack))
			}
			blank := bytes.Clone(piece)
			copy(blank[offRampOwner:], []byte{0, 0, 0, 0})
			copy(blank[offRampBack:], []byte{0, 0, 0, 0})
			if !bytes.Equal(blank, rampTemplate) {
				t.Fatalf("%s: the piece is not the template", k.name)
			}
			// Without this part: the file the first build of this version
			// wrote, by its SHA-256. Against that file: four bytes of the
			// game at most (the jump's displacement), one byte of what the
			// section says it holds, and the piece in what was filler.
			was := withoutRamp(t, out)
			if want := []string{first.usual, first.all}[i]; digest(was) != want || len(was) != len(out) {
				t.Fatalf("%s: without this part the output is %s, not the first build's", k.name, digest(was))
			}
			site, _ := op.off(int(rl.site), 5)
			for _, off := range changedOffsets(was, out) {
				switch {
				case off > site && off < site+5, off == code.raw+14, off >= code.raw+0x10f0 && off < code.raw+0x113b:
				default:
					t.Fatalf("%s: byte %#x of the file differs for this part", k.name, off)
				}
			}
			if j := out[site : site+5]; j[0] != 0xe9 || rl.site+5+u32(j, 1) != pieceAt || was[code.raw+14] != 0x0f || out[code.raw+14] != 0x1f ||
				!bytes.Equal(was[code.raw+0x10eb:code.raw+0x2000], bytes.Repeat([]byte{0xcc}, 0x2000-0x10eb)) || !bytes.Equal(out[code.raw+0x113b:code.raw+0x2000], bytes.Repeat([]byte{0xcc}, 0x2000-0x113b)) {
				t.Fatalf("%s: the jump, the mark or the filler", k.name)
			}
			// What the first build left reads as an update and nothing else is
			// to do; one Apply names the camera fix alone and gives this file.
			fs := releaseFixes(was, mustAnalyze(t, was))
			if f := fs[rowCamera]; f.Status != ready || !f.Update || rowText(fs, nil, rowCamera, defaultOptions) != "Update ready" || !strings.Contains(f.Detail, "This version adds the ramp ceiling correction, "+gapPart+" and "+seamPart+";") {
				t.Fatalf("%s: %+v", k.name, f)
			}
			for r, f := range fs {
				if r != rowCamera && f.Status != applied && !(r == rowLAA && i == 0) {
					t.Fatalf("%s: row %d (%s) reads %s on an installation of the first build", k.name, r, f.Name, f.Status)
				}
			}
			o := []Options{defaultOptions, everything}[i]
			up, names, e := buildReleaseBundle(was, mustAnalyze(t, was), o)
			if e == nil {
				up = withoutFloor(t, up)
			}
			if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, out) {
				t.Fatalf("%s: the first build's installation brought up to date: %v %v", k.name, e, names)
			}
			// And what v0.1.16 left: both parts in one Apply, the same file.
			v16 := ad.w
			v16.Boss, v16.Ramp = false, false
			old := mustAdd(t, ad.core, v16)
			if want := []string{cam.usual, cam.all}[i]; digest(old) != want {
				t.Fatalf("%s: without both parts the output is %s, not v0.1.16's", k.name, digest(old))
			}
			if f := cameraStatus(old); f.Status != ready || !f.Update || !strings.Contains(f.Detail, "This version adds the boss camera's release for the mouse, the ramp ceiling correction, "+gapPart+" and "+seamPart+";") {
				t.Fatalf("%s: %+v", k.name, f)
			}
			up, names, e = buildReleaseBundle(old, mustAnalyze(t, old), o)
			if e == nil {
				up = withoutFloor(t, up)
			}
			if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, out) {
				t.Fatalf("%s: v0.1.16's installation brought up to date: %v %v", k.name, e, names)
			}
			// The second build's own installation holds what it says, and now
			// reads as an update itself: the floor gap and floor seam corrections are to add.
			after := releaseFixes(out, mustAnalyze(t, out))
			if f := after[rowCamera]; f.Status != ready || !f.Update || !strings.Contains(f.Detail, "This version adds "+gapPart+" and "+seamPart+";") ||
				cameraHolds(ad) != "The camera code with its boss and ramp parts is in .xxlcode (0x113B of 0x2000 bytes in use), reached from twelve places; its state is 0x200 bytes of .xxldata." {
				t.Fatalf("%s: %+v", k.name, f)
			}
			back, got, e := strip(out)
			if e != nil || got != ad.w || !bytes.Equal(back, ad.core) {
				t.Fatalf("%s: taking it out: %v", k.name, e)
			}
		}
	}
}
