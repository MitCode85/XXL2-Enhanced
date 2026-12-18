package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// The camera fix's fourth part, the boss camera's release for the mouse: the
// code as the play-tested build has it without its recorder, where the
// allocator puts it, what it relies on in the game found and pinned, put in,
// recognised and taken out on the synthetic image; left out, and nothing
// else, where a build does not have what it needs; added to what version
// 0.1.16 installed; and, with the game files, the same on the two builds.

// Where the fields of the template are, restated, each with the bytes of the
// instruction before it: two places where the code subtracts its own address,
// twelve addresses relative to the image, and the two jumps that leave.
var bossFields = []struct {
	at     int
	before string
	what   string
}{
	{0x20, "E8 00 00 00 00 5D 81 ED", "first piece: its own address"},
	{0x26, "83 BD", "the capture state"},
	{0x33, "8B 95", "the game's state"},
	{0x5f, "8B 85", "the mouse movement"},
	{0x75, "81 F9", "the game's own camera class"},
	{0x7d, "81 F9", "the boss camera class"},
	{0x89, "3B 95", "whose history it is"},
	{0x93, "F3 0F 58 85", "the sum"},
	{0x9b, "F3 0F 59 85", "the sensitivity"},
	{0xc5, "61 9D E9", "back into the game"},
	{0xda, "9C 60 E8 00 00 00 00 5D 81 ED", "second piece: its own address"},
	{0xe0, "8D BD", "the state"},
	{0xe6, "83 BD", "the capture state"},
	{0x10e, "8D 85", "the boss camera class"},
	{0x141, "8B 85", "the mouse movement"},
	{0x1c7, "61 9D E9", "on to the blend routine"},
}

// The template is the code of docs/boss-camera.s with its fields left zero.
// What it displaces is what it replays; each piece saves the flags and every
// register before anything else and restores them last; and of the recorder
// that the play-tested build carried, nothing is in it.
func TestBossTemplate(t *testing.T) {
	if len(bossTemplate) != 0x1cb || bossSize != 0x1cb || offBossHistory != 0xd0 || digest(bossTemplate) != "420cc9f07aee02ae8b21f218c538bce4cfdce981c31b2277c3f49a6f6e15857b" {
		t.Fatal(len(bossTemplate), digest(bossTemplate))
	}
	for i, f := range bossFields {
		b := hexbytes(f.before)
		if !bytes.Equal(bossTemplate[f.at:f.at+4], []byte{0, 0, 0, 0}) || !bytes.Equal(bossTemplate[f.at-len(b):f.at], b) || i > 0 && bossFields[i-1].at+4 > f.at-len(b) {
			t.Fatalf("%s: field at %#x", f.what, f.at)
		}
	}
	// The constants in boss.go are those places.
	if got := []int{offBossHere + 3, offBossCapture, offBossRoot, offBossMoved, offBossOwn, offBossAxis, offBossCamera, offBossRecent, offBossNumber, offBossBack,
		offBossHere2 + 3, offBossState, offBossCapture2, offBossAxis2, offBossMoved2, offBossBlend}; len(got) != len(bossFields) {
		t.Fatal("fields unaccounted for")
	} else {
		for i, f := range bossFields {
			if got[i] != f.at {
				t.Fatalf("%s: boss.go has %#x, the template %#x", f.what, got[i], f.at)
			}
		}
	}
	// Each "own address" is that of the pop after a call of the next
	// instruction, which is what the code subtracts to find the image.
	if bossTemplate[offBossHere] != 0x5d || bossTemplate[offBossHere2] != 0x5d {
		t.Fatal("no pop where the code takes its own address")
	}
	// First piece: the two displaced instructions, then flags and registers
	// saved; at the end both restored and the jump back; filler up to the
	// second piece, which begins and ends the same way.
	d := compileSig(bossDisplaced).b
	if !bytes.Equal(bossTemplate[:len(d)+2], append(bytes.Clone(d), 0x9c, 0x60)) || !bytes.Equal(bossTemplate[offBossBack+4:offBossHistory], bytes.Repeat([]byte{0xcc}, offBossHistory-offBossBack-4)) ||
		!bytes.Equal(bossTemplate[offBossHistory:offBossHistory+2], []byte{0x9c, 0x60}) || offBossBlend+4 != len(bossTemplate) {
		t.Fatal("how the two pieces begin and end")
	}
	// One pushfd and pushad and one popad and popfd in each piece, the latter
	// immediately before its one jump out.
	for _, piece := range [][]byte{bossTemplate[:offBossHistory], bossTemplate[offBossHistory:]} {
		if bytes.Count(piece, []byte{0x9c, 0x60}) != 1 || bytes.Count(piece, []byte{0x61, 0x9d, 0xe9}) != 1 || bytes.Count(piece, []byte{0x9c}) != 1 || bytes.Count(piece, []byte{0x61, 0x9d}) != 1 {
			t.Fatal("flags and registers are saved and restored once in each piece")
		}
	}
	// The numbers: what it takes (2.0), what a zero becomes (1.0), how old a
	// movement may be (0.12 s, in the two places that go by it), 32 slots, and
	// the camera manager's two fields.
	for what, n := range map[string]int{
		"3D 00 00 00 40":       1, // cmp eax, 2.0
		"B8 00 00 80 3F":       1, // mov eax, 1.0
		"3D 8F C2 F5 3D":       1, // cmp eax, 0.12
		"81 FA 8F C2 F5 3D":    1, // cmp edx, 0.12
		"83 E1 1F":             2, // and ecx, 31
		"83 F8 20":             1, // cmp eax, 32
		"83 BA 24 03 00 00 00": 1, // cmp dword [edx+324h], 0
		"8B 92 28 03 00 00":    1, // mov edx, [edx+328h]
		"83 B9 24 03 00 00 00": 1, // cmp dword [ecx+324h], 0
		"8B 91 28 03 00 00":    1, // mov edx, [ecx+328h]
		"8B 52 64":             1, // mov edx, [edx+64h]
	} {
		if bytes.Count(bossTemplate, hexbytes(what)) != n {
			t.Fatalf("% X occurs %d times", hexbytes(what), bytes.Count(bossTemplate, hexbytes(what)))
		}
	}
	// The play-tested build left a mark for its recorder in each piece: a store
	// of 1 through ebp, and a store of 0 at the state's fifth word. Neither
	// instruction is here, the slots begin where that word was, and the state is
	// sixteen bytes and 32 slots of eight.
	if bytes.Contains(bossTemplate, hexbytes("C7 85")) || bytes.Contains(bossTemplate, hexbytes("C7 47")) || bytes.Contains(bossTemplate, hexbytes("C7 05")) {
		t.Fatal("a store of a constant: the recorder's mark")
	}
	for what, n := range map[string]int{"89 44 CF 10": 1, "F3 0F 11 4C CF 14": 1, "F3 0F 58 44 CF 10": 1, "F3 0F 58 54 CF 14": 1, "CF 20": 0, "CF 24": 0} {
		if bytes.Count(bossTemplate, hexbytes(what)) != n {
			t.Fatalf("slots: % X occurs %d times", hexbytes(what), bytes.Count(bossTemplate, hexbytes(what)))
		}
	}
	if bossStateSize != 0x10+32*8 || offStateRecent != 0xc {
		t.Fatal("the state's size")
	}
	// It writes to memory in these places and no others: through edi, which is
	// the state, and on the stack. No instruction stores through ebp (the image),
	// edx (the camera manager or a camera), ecx or esi.
	for _, store := range []string{"89 85", "89 95", "89 8D", "89 02", "89 0A", "89 42", "89 4A", "89 82", "89 8A", "89 81", "89 91", "F3 0F 11 85", "F3 0F 11 82", "F3 0F 11 81", "C6 85", "C6 82", "88 85"} {
		if bytes.Contains(bossTemplate, hexbytes(store)) {
			t.Fatalf("a store outside the state: % X", hexbytes(store))
		}
	}
}

// Where the two pieces and their state are, by what else the sections hold,
// restated as plain numbers like the places of the other pieces. A code section
// that holds them is two pages; everything that was in the first page is where
// it was, and the data follows one page later.
var bossPlacesFor = map[bool]struct{ code, used int }{
	false: {0xe50, 0x101b}, // beside the mouse code and the camera code
	true:  {0xf20, 0x10eb}, // and the timer's
}

const bossStateAt, bossDataUsed = 0x100, 0x210

func TestBossLayout(t *testing.T) {
	const code = 0x2092000
	for _, timer := range []bool{false, true} {
		w := payload{Timer: timer, Mouse: true, Camera: true, Boss: true, M: defaultMouse}
		pl, e := layout(code, w)
		want := bossPlacesFor[timer]
		if e != nil || pl.boss != code+uint32(want.code) || pl.code.used != want.used || pl.code.room != 0x2000 || codeRoom(w) != 0x2000 ||
			pl.data.rva != code+0x2000 || pl.bossState != code+0x2000+bossStateAt || pl.data.used != bossDataUsed || pl.data.room != 0x1000 {
			t.Fatalf("%+v: %v code %#x used %#x, state %#x used %#x", w, e, pl.boss-code, pl.code.used, pl.bossState-pl.data.rva, pl.data.used)
		}
		// Without it: one page, the same places for everything else in the
		// code, and the same places in the data one page earlier.
		v := w
		v.Boss = false
		was, e := layout(code, v)
		if e != nil || codeRoom(v) != 0x1000 || was.code.room != 0x1000 || was.data.rva != code+0x1000 || was.boss != 0 || was.bossState != 0 {
			t.Fatal(e)
		}
		if [8]uint32{pl.head, pl.request, pl.release, pl.names, pl.gate, pl.look, pl.capture, pl.zoom} != [8]uint32{was.head, was.request, was.release, was.names, was.gate, was.look, was.capture, was.zoom} ||
			pl.numbers != was.numbers || pl.camera != was.camera || pl.camera != code+uint32(cameraPlaces[[2]bool{timer, true}].code) {
			t.Fatalf("%+v: a piece of code moved", w)
		}
		for i, at := range []uint32{pl.timerState, pl.mouseState, pl.cameraState} {
			old := []uint32{was.timerState, was.mouseState, was.cameraState}[i]
			if (at == 0) != (old == 0) || at != 0 && at != old+0x1000 {
				t.Fatalf("%+v: data %d at %#x, was %#x", w, i, at, old)
			}
		}
		// The page versions 0.1.15 and 0.1.16 had does not hold it: that is why
		// there are two.
		free := 0x1000 - want.code
		if _, e = layoutIn(code, w, 0x1000, 0x1000); e == nil || free >= bossSize || e.Error() != fmt.Sprintf(".xxlcode is full: boss camera code needs 459 bytes and %d are free", free) {
			t.Fatalf("%+v: one page: %v", w, e)
		}
		if _, e = layoutIn(code, w, want.used-1, 0x1000); e == nil || !strings.Contains(e.Error(), "boss camera code needs 459 bytes and 458 are free") {
			t.Fatal(e)
		}
		if _, e = layoutIn(code, w, want.used, 0x1000); e != nil {
			t.Fatal("exactly full is not too full:", e)
		}
		if _, e = layoutIn(code, w, 0x2000, bossDataUsed-1); e == nil || e.Error() != ".xxldata is full: boss camera state needs 272 bytes and 271 are free" {
			t.Fatal(e)
		}
		// In order, none overlapping, each as large as what is written there.
		end := 0
		for _, p := range pl.code.pieces {
			if p.at < end {
				t.Fatalf("%+v", pl.code.pieces)
			}
			end = p.at + p.size
		}
		last := pl.code.pieces[len(pl.code.pieces)-1]
		if last.name != "boss camera code" || last.size != bossSize || last.at != want.code || pl.data.pieces[len(pl.data.pieces)-1] != (piece{"boss camera state", bossStateAt, bossStateSize}) {
			t.Fatalf("%+v %+v", last, pl.data.pieces)
		}
	}
	// What is in use leaves most of the second page, and most of the data
	// page, for what comes later.
	if pl, _ := layout(code, payload{Timer: true, Mouse: true, Camera: true, Boss: true}); 0x2000-pl.code.used < 0xf00 || dataRoom-pl.data.used < 0xdf0 {
		t.Fatal("less room left than this version is meant to leave")
	}
}

// What the two bytes after the mark may say. Of the thirty-two values with
// only known bits, zero means nothing and is not written; the boss camera's
// code is there only beside the camera code and the mouse code, and the ramp
// ceiling code only beside the camera code; and any other bit is something
// this version does not know.
func TestBossPayloadBits(t *testing.T) {
	sound := 0
	for b := 0; b < 0x10000; b++ {
		w, ok := payloadOf(uint16(b))
		want := b > 0 && b < 128 && (b&8 == 0 || b&6 == 6) && (b&16 == 0 || b&4 != 0) && (b&32 == 0 || b&4 != 0) && (b&64 == 0 || b&4 != 0)
		if ok != want {
			t.Fatalf("%#x: %v", b, ok)
		}
		if !ok {
			continue
		}
		sound++
		if w.bits() != uint16(b) || w.Timer != (b&1 != 0) || w.Mouse != (b&2 != 0) || w.Camera != (b&4 != 0) || w.Boss != (b&8 != 0) || w.Ramp != (b&16 != 0) || w.Gap != (b&32 != 0) || w.Seam != (b&64 != 0) || codeRoom(w) != map[bool]int{false: 0x1000, true: 0x2000}[w.Boss || w.Gap || w.Seam] {
			t.Fatalf("%#x: %+v", b, w)
		}
	}
	if sound != 51 {
		t.Fatal(sound)
	}
	// Asked for by itself, or beside only one of the two: refused before
	// anything is looked at.
	asGame(t)
	core := bare(t, mock{})
	for _, w := range []payload{{Boss: true}, {Camera: true, Boss: true}, {Mouse: true, Boss: true, M: defaultMouse}, {Timer: true, Boss: true}, {Timer: true, Camera: true, Boss: true}} {
		if _, e := inject(core, w); e == nil || !strings.Contains(e.Error(), "only beside the camera code and the mouse code") && !strings.Contains(e.Error(), "nothing to add") {
			t.Fatalf("%+v: %v", w, e)
		}
	}
}

// On the synthetic image, beside the mouse code and the camera code, with and
// without the timer's: the two pieces where the allocator puts them, every
// field what it has to be, the two detours, nothing else of the game changed,
// nothing else in the first page changed but where the data is, nothing for
// Windows to fix up, and all of it out again.
func TestBossOnSyntheticImage(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	p := mustParse(t, core)
	if bl, e := resolveBoss(p, mockCam); e != nil || bl != mockBoss {
		t.Fatalf("%+v %v", bl, e)
	}
	if e := bossFits(core); e != nil {
		t.Fatal(e)
	}
	for _, w := range []payload{{Mouse: true, Camera: true, Boss: true, M: defaultMouse}, {Timer: true, Mouse: true, Camera: true, Boss: true, M: mouseSettings{0.3, 12, true}}} {
		out := mustAdd(t, core, w)
		im := checkLoaderRules(t, out)
		want := bossPlacesFor[w.Timer]
		code, data, rel := im.sections[8], im.sections[9], im.sections[10]
		if len(im.sections) != 11 || code.name != ".xxlcode" || code.rsize != 0x2000 || code.vsize != 0x2000 || code.flags != 0x60000020 ||
			data.rva != code.rva+0x2000 || data.vsize != 0x1000 || data.rsize != 0x200 || data.flags != 0xc0000040 || rel.rva != data.rva+0x1000 || im.relocRVA != rel.rva {
			t.Fatalf("%+v: sections %+v", w, im.sections[8:])
		}
		ad, e := inspect(out)
		if e != nil || ad.layout != 2 || ad.w != w || ad.used != want.used {
			t.Fatalf("%+v: %+v %v", w, ad.w, e)
		}
		sec := out[code.raw : code.raw+0x2000]
		if bits := byte(map[bool]int{false: 0x0e, true: 0x0f}[w.Timer]); sec[14] != bits || sec[15] != 0 {
			t.Fatalf("%+v: the section says it holds %#x", w, sec[14])
		}
		at := code.rva + uint32(want.code)
		piece := sec[want.code : want.code+bossSize]
		state := data.rva + bossStateAt
		mouse := placesFor(payload{Timer: w.Timer, Mouse: true})
		capture := data.rva + map[bool]uint32{false: 0, true: 4}[w.Timer]
		// The fields.
		for f, v := range map[int]uint32{
			0x20: at + 0x1d, 0x26: capture, 0x33: mMenu, 0x5f: mDX, 0x75: mCamTable, 0x7d: mBossTable, 0x89: state, 0x93: state + 0xc, 0x9b: code.rva + uint32(mouse.numbers),
			0xda: at + 0xd7, 0xe0: state, 0xe6: capture, 0x10e: mBossTable, 0x141: mDX,
		} {
			if u32(piece, f) != v {
				t.Fatalf("%+v: the field at %#x is %#x, not %#x", w, f, u32(piece, f), v)
			}
		}
		if got := rel32(piece, at, 0xc5); got != mockBoss.site+7 {
			t.Fatalf("%+v: the first piece goes back to %#x", w, got)
		}
		if got := rel32(piece, at, 0x1c7); got != mBossBlend {
			t.Fatalf("%+v: the second piece goes on to %#x", w, got)
		}
		// The capture state and the sensitivity are the ones the mouse code
		// itself goes by: the capture stub stores its state there, and the look
		// stub multiplies by that number.
		if !bytes.Equal(sec[mouse.numbers:mouse.numbers+8], mouseNumbers(w.M)) {
			t.Fatalf("%+v: the mouse numbers are not where the boss code reads them", w)
		}
		stubs := sec[mouse.gate:mouse.numbers]
		if n := bytes.Count(stubs, b32(mBase+capture)); n < 1 {
			t.Fatalf("%+v: the mouse code names the capture state %d times", w, n)
		}
		if n := bytes.Count(stubs, b32(mBase+code.rva+uint32(mouse.numbers))); n < 1 {
			t.Fatalf("%+v: the mouse code names its sensitivity %d times", w, n)
		}
		// Apart from its fields the piece is the template, and the rest of the
		// section after it is filler.
		blank := bytes.Clone(piece)
		for _, f := range bossFields {
			copy(blank[f.at:], []byte{0, 0, 0, 0})
		}
		if !bytes.Equal(blank, bossTemplate) || !bytes.Equal(sec[want.used:], bytes.Repeat([]byte{0xcc}, 0x2000-want.used)) {
			t.Fatalf("%+v: the piece is not the template, or something follows it", w)
		}
		// Its state is in the part of the data that is not in the file: zero
		// when the game starts, like the rest.
		if !bytes.Equal(out[data.raw:data.raw+data.rsize], make([]byte, 0x200)) || bossStateAt+bossStateSize > 0x1000 {
			t.Fatalf("%+v: the data in the file is not zero", w)
		}
		// The two detours.
		site, call := mockOff(int(mockBoss.site)), mockOff(int(mockBoss.call))
		if j := out[site : site+7]; j[0] != 0xe9 || mockBoss.site+5+u32(j, 1) != at || j[5] != 0x90 || j[6] != 0x90 {
			t.Fatalf("%+v: the detour in the sector routine: % X", w, j)
		}
		if c := out[call : call+5]; c[0] != 0xe8 || mockBoss.call+5+u32(c, 1) != at+offBossHistory {
			t.Fatalf("%+v: the manager's call: % X", w, c)
		}
		// Against the same without this part (what v0.1.16 wrote): of the game's
		// own bytes, the seven at the site and the four of the call's
		// displacement, and nothing else.
		v := w
		v.Boss = false
		was := mustAdd(t, core, v)
		expected := map[int]bool{}
		for k := 0; k < 7; k++ {
			expected[site+k] = true
		}
		for k := 1; k < 5; k++ {
			expected[call+k] = true
		}
		changed := changedOffsets(was[:mockOff(mReloc)], out[:mockOff(mReloc)])
		for _, off := range changed {
			if off >= 0x400 && !expected[off] {
				t.Fatalf("%+v: byte %#x of the game changed", w, off)
			}
		}
		// (A byte of a displacement can be what it was: at least the seven at
		// the site and one of the call's.)
		if n := len(changedOffsets(was[0x400:mockOff(mReloc)], out[0x400:mockOff(mReloc)])); n < 8 || n > 11 {
			t.Fatalf("%+v: %d bytes of the game changed", w, n)
		}
		// In the first page of the added code: what the section says it holds,
		// and every address of something in the data, which is one page further
		// on. Nothing else.
		oldSec := was[code.raw : code.raw+0x1000]
		oldUsed := cameraPlaces[[2]bool{w.Timer, true}].used
		if !bytes.Equal(oldSec[oldUsed:], bytes.Repeat([]byte{0xcc}, 0x1000-oldUsed)) || !bytes.Equal(sec[oldUsed:want.code], oldSec[oldUsed:want.code]) {
			t.Fatalf("%+v: the two pieces do not begin in what was filler", w)
		}
		for off := 0; off < oldUsed; off++ {
			if sec[off] == oldSec[off] {
				continue
			}
			if off == 14 {
				continue
			}
			// The first byte that differs of a four-byte address: one page
			// more, whichever byte of it this is.
			found := false
			for start := max(off-3, 0); start <= off; start++ {
				if u32(sec, start) == u32(oldSec, start)+0x1000 && (u32(oldSec, start)&^0x400000) >= data.rva-0x1000 && (u32(oldSec, start)&^0x400000) < data.rva {
					found = true
				}
			}
			if !found {
				t.Fatalf("%+v: byte %#x of the first page differs and is no address in the data", w, off)
			}
		}
		// The relocation table that goes with it is the same but for where it
		// sits: no entry was added for the two pieces.
		oldIm := readRaw(t, was)
		if !bytes.Equal(out[rel.raw:rel.raw+rel.rsize], was[oldIm.sections[10].raw:oldIm.sections[10].raw+oldIm.sections[10].rsize]) || im.relocSize != oldIm.relocSize {
			t.Fatalf("%+v: the relocation table differs", w)
		}
		pp := mustParse(t, out)
		relocs, other, e := pp.relocEntries()
		if e != nil || len(other) != 0 {
			t.Fatal(e)
		}
		for _, r := range relocs {
			if r+3 >= at && r < at+bossSize || r+3 >= state && r < state+bossStateSize || r+3 >= mockBoss.site && r < mockBoss.site+7 || r+3 >= mockBoss.call && r < mockBoss.call+5 {
				t.Fatalf("%+v: a relocation in the boss camera code, its state or a detour at %#x", w, r)
			}
		}
		// Loaded somewhere else, the two pieces are the same bytes: they hold
		// no address of their own.
		m := mapImage(im, out)
		relocate(t, im, m, 0x10000000)
		if !bytes.Equal(m[at:at+bossSize], piece) {
			t.Fatalf("%+v: the pieces change when the image is loaded elsewhere", w)
		}
		// And out again: the image it was added to, and what it held.
		back, got, e := strip(out)
		clean := bytes.Clone(core)
		put32(clean, p.opt+64, 0)
		if e != nil || got != w || !bytes.Equal(back, clean) {
			t.Fatalf("%+v: taking it out again: %v", w, e)
		}
		// What bossUndo reads back from the pieces is what was changed.
		sites, _, e := cameraDisplaced(sec[cameraPlaces[[2]bool{w.Timer, true}].code:][:cameraSize], code.rva+uint32(cameraPlaces[[2]bool{w.Timer, true}].code))
		if e != nil {
			t.Fatal(e)
		}
		s, d, c, bl := bossUndo(piece, at, sites)
		if s != mockBoss.site || c != mockBoss.call || bl != mockBoss.blend || !bytes.Equal(d, compileSig(bossDisplaced).b) {
			t.Fatalf("%+v: read back: site %#x, call %#x, blend %#x", w, s, c, bl)
		}
	}
	if digest(bossTemplate) != "420cc9f07aee02ae8b21f218c538bce4cfdce981c31b2277c3f49a6f6e15857b" {
		t.Fatal("the template was written to")
	}
}

// One change to what this part needs in the game, and it is left out: the row
// says why, the rest of the camera fix and everything else goes in as version
// 0.1.16 installed it, nothing of this part is written, and the row then
// reads installed with the reason, with nothing left to do.
func TestBossRefusals(t *testing.T) {
	asGame(t)
	le := binary.LittleEndian
	flip := func(rva int) func(b []byte) { return func(b []byte) { b[mockOff(rva)] ^= 1 } }
	rel := func(next, target int) uint32 { return uint32(int32(target - next)) }
	rdataEntry := mockOff(mReloc) + mRelocSize - 2*len(mockPad2Fixups) - 8 - 4 // the entry for the boss camera table's update slot
	if e := le.Uint16(mock{}.build()[rdataEntry:]); e != 0x3000|(mBossTable+4-mRdata) {
		t.Fatalf("the synthetic image's relocation entry for the table is not where this test takes it to be: %#x", e)
	}
	for label, c := range map[string]struct {
		change func(b []byte)
		reason string
	}{
		"the sector routine begins otherwise":    {flip(mBossSector + 3), "camera sector signature found 0 times"},
		"the sector routine twice":               {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mBossSector):mockOff(mBossSector)+10]) }, "camera sector signature found 2 times"},
		"a byte of the sector routine":           {flip(mBossSector + 0x1d), "camera sector code differs from the known builds"},
		"its last byte":                          {flip(mBossSector + 0x2f), "camera sector code differs from the known builds"},
		"what the detour displaces":              {flip(mBossSector + 0x17), "camera sector code differs from the known builds"},
		"the reading is not fetched by a call":   {func(b []byte) { b[mockOff(mBossSector)+0x10] = 0xe9 }, "camera sector code differs from the known builds"},
		"another routine reads the stick":        {func(b []byte) { le.PutUint32(b[mockOff(mBossSector)+0x11:], rel(mBossSector+0x15, mBossBlend)) }, "camera code calls something other than the known stick reading routine"},
		"a byte of the reading routine":          {flip(mBossReading + 0x05), "camera code calls something other than the known stick reading routine"},
		"the reading routine returns otherwise":  {flip(mBossReading + 0x13), "camera code calls something other than the known stick reading routine"},
		"the call leads outside the file":        {func(b []byte) { le.PutUint32(b[mockOff(mBossSector)+0x11:], rel(mBossSector+0x15, mEmpty+0x10)) }, "camera code calls something other than the known stick reading routine"},
		"the sector names no relocated address":  {func(b []byte) { copy(b[mockPad2Reloc(mBossSector+0x0a):], []byte{0, 0}) }, "camera sector code differs from the known builds"},
		"its game state is in read-only data":    {func(b []byte) { le.PutUint32(b[mockOff(mBossSector)+0x0a:], mBase+mRdata+0x100) }, "game state in camera sector: address is not in the expected kind of section"},
		"its game state is not the camera's":     {func(b []byte) { le.PutUint32(b[mockOff(mBossSector)+0x0a:], mBase+mMenu+4) }, "the camera sector routine and the camera routines do not read the same game state"},
		"a byte of the blend routine":            {flip(mBossBlend + 0x04), "camera code calls something other than the known blend routine"},
		"the blend routine returns otherwise":    {flip(mBossBlend + 0x14), "camera code calls something other than the known blend routine"},
		"no boss camera class":                   {flip(mBossMake + 0x01), "boss camera class signature found 0 times"},
		"the boss camera class twice":            {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mBossMake):mockOff(mBossMake)+14]) }, "boss camera class signature found 2 times"},
		"its table is not a relocated address":   {func(b []byte) { copy(b[mockPad2Reloc(mBossMake+0x07):], []byte{0, 0}) }, "boss camera class table: operand is not a relocated address"},
		"its table is in writable data":          {func(b []byte) { le.PutUint32(b[mockOff(mBossMake)+0x07:], mBase+mData+0x100) }, "boss camera class table: address is not in the expected kind of section"},
		"its table is in code":                   {func(b []byte) { le.PutUint32(b[mockOff(mBossMake)+0x07:], mBase+mBossUpdate) }, "boss camera class table: address is not in the expected kind of section"},
		"its table is below the image":           {func(b []byte) { le.PutUint32(b[mockOff(mBossMake)+0x07:], 0x1000) }, "boss camera class table: address below the image"},
		"the class's update begins otherwise":    {flip(mBossUpdate + 0x03), "boss camera update signature found 0 times"},
		"the class's update twice":               {func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mBossUpdate):mockOff(mBossUpdate)+12]) }, "boss camera update signature found 2 times"},
		"a byte of the class's update":           {flip(mBossUpdate + 0x0d), "boss camera update code differs from the known builds"},
		"the last byte of the class's update":    {flip(mBossUpdate + 0x1f), "boss camera update code differs from the known builds"},
		"the table leads elsewhere":              {func(b []byte) { le.PutUint32(b[mockOff(mBossTable)+4:], mBase+mBossMake) }, "the boss camera class's table does not lead to its update routine"},
		"the table's entry is not relocated":     {func(b []byte) { copy(b[rdataEntry:], []byte{0, 0}) }, "the boss camera class's table does not lead to its update routine"},
		"the table is the other end of the data": {func(b []byte) { le.PutUint32(b[mockOff(mBossMake)+0x07:], mBase+mRdata+0x1fc) }, "the boss camera class's table does not lead to its update routine"},
		"the two classes are one":                {func(b []byte) { le.PutUint32(b[mockOff(mCamClass)+gameCamera.offTable:], mBase+mBossTable) }, "the boss camera's class is the game's own camera class"},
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
		if _, e = resolveBoss(p, cam); e == nil || e.Error() != c.reason {
			t.Fatalf("%s: the resolver says %v", label, e)
		}
		// Offered, with the reason this part is left out.
		f := cameraStatus(b)
		if f.Status != ready || !f.Sections || f.Update || !strings.Contains(f.Detail, "The boss camera's release for the mouse cannot be added to this executable ("+c.reason+") and is left out.") {
			t.Fatalf("%s: %+v", label, f)
		}
		out, names, e := buildReleaseBundle(b, a, everything)
		if e != nil || !slices.Contains(names, cameraName) || !slices.Contains(names, nativeName) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		ad, e := inspect(out)
		if e != nil || ad.w != (payload{Timer: true, Mouse: true, Camera: true, Ramp: true, M: defaultMouse}) {
			t.Fatalf("%s: the sections hold %+v (%v)", label, ad.w, e)
		}
		// Nothing of this part: one page of code, the two places as they were.
		// The other part that an executable may lack is not held up by it.
		im := readRaw(t, out)
		site, call := mockOff(int(mockBoss.site)), mockOff(int(mockBoss.call))
		if im.sections[8].rsize != 0x1000 || !bytes.Equal(out[site:site+7], b[site:site+7]) || !bytes.Equal(out[call:call+5], b[call:call+5]) {
			t.Fatalf("%s: something of the boss camera's release was written", label)
		}
		// Installed, with the reason; nothing left to do, and Apply again adds
		// nothing.
		after := releaseFixes(out, mustAnalyze(t, out))
		if f := after[rowCamera]; f.Status != applied || f.Update || !strings.Contains(f.Detail, "The boss camera's release for the mouse cannot be added to this executable ("+c.reason+"); the rest of the camera fix stays as it is.") {
			t.Fatalf("%s: afterwards %+v", label, f)
		}
		if planCount(after, everything) != 0 {
			t.Fatalf("%s: something left to do", label)
		}
		if again, names, e := buildReleaseBundle(out, mustAnalyze(t, out), everything); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
			t.Fatalf("%s: Apply again: %v %v", label, e, names)
		}
		// Asked for outright, it is refused with the same reason.
		core, w, e := strip(out)
		if e != nil {
			t.Fatal(e)
		}
		w.Boss = true
		if _, e = addSections(core, w); e == nil || e.Error() != c.reason {
			t.Fatalf("%s: asked for outright: %v", label, e)
		}
	}
	// The detours check what they are about to change for themselves.
	core := bare(t, mock{})
	p := mustParse(t, core)
	for label, wrong := range map[string]bossLayout{
		"a site one byte on":            {site: mockBoss.site + 1, call: mockBoss.call, blend: mockBoss.blend, axis: mockBoss.axis},
		"a site outside the image":      {site: mImage + 0x100, call: mockBoss.call, blend: mockBoss.blend, axis: mockBoss.axis},
		"a call that leads elsewhere":   {site: mockBoss.site, call: mockBoss.call, blend: mockBoss.blend + 1, axis: mockBoss.axis},
		"a call that is somewhere else": {site: mockBoss.site, call: mockBoss.call + 1, blend: mockBoss.blend, axis: mockBoss.axis},
	} {
		if e := bossDetours(p, bytes.Clone(core), wrong, mImage+0xf20); e == nil {
			t.Fatalf("%s: written", label)
		}
	}
	// A plan that puts the detour beside the two instructions: the routine is
	// the known one, and it is the instructions that say no.
	shifted := mockBossPlan()
	shifted.site++
	boss = shifted
	if _, e := resolveBoss(p, mockCam); e == nil || e.Error() != "camera sector code at the hook does not match" {
		t.Fatal(e)
	}
	// One that looks for the manager's call where there is none.
	shifted = mockBossPlan()
	shifted.call++
	boss = shifted
	if _, e := resolveBoss(p, mockCam); e == nil || e.Error() != "the camera manager does not call its blend routine where expected" {
		t.Fatal(e)
	}
	boss = mockBossPlan()
	// The real plan on the synthetic image finds nothing, and says so.
	boss = gameBoss
	if _, e := resolveBoss(p, mockCam); e == nil || e.Error() != "camera sector signature found 0 times" {
		t.Fatal(e)
	}
	boss = mockBossPlan()
}

// A game as version 0.1.16 left it: the camera fix without its fourth part.
// The row offers the update, one Apply adds it and nothing else, the result is
// the file a first installation gives, and the mouse settings are kept. An
// installation of any other shape reaches the same file.
func TestBossAddedToAnEarlierInstallation(t *testing.T) {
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
	// What v0.1.16 wrote for the same rows.
	v16 := whole.w
	v16.Boss, v16.Ramp = false, false
	was := mustAdd(t, whole.core, v16)
	fs := releaseFixes(was, mustAnalyze(t, was))
	f := fs[rowCamera]
	if f.Status != ready || !f.Update || !f.Sections || !strings.HasPrefix(f.Detail, "The camera fix of an earlier build is installed. This version adds the boss camera's release for the mouse and the ramp ceiling correction;") {
		t.Fatalf("%+v", f)
	}
	if rowText(fs, nil, rowCamera, defaultOptions) != "Update ready" || planCount(fs, defaultOptions) != 1 || !canApply(fs, aspectStatus(was), mouseStatus(was), defaultOptions, false) {
		t.Fatal("the window does not offer the update")
	}
	for i, g := range fs {
		if i != rowCamera && i != rowLAA && g.Status != applied {
			t.Fatalf("row %d (%s) reads %s on an installation of v0.1.16: %s", i, g.Name, g.Status, g.Detail)
		}
	}
	if s := summary(fs, aspectStatus(was), mouseStatus(was), installState{base: "x"}, defaultOptions, false, savedSame); !strings.Contains(s, "Camera fix") {
		t.Fatal(s)
	}
	up, names, e := buildReleaseBundle(was, mustAnalyze(t, was), defaultOptions)
	if e != nil || !slices.Equal(names, []string{cameraName}) || !bytes.Equal(up, fresh) {
		t.Fatal("an installation of v0.1.16 brought up to date differs from a first installation", e, names)
	}
	if e = verifyBundle(was, fs, mouseStatus(was), up, defaultOptions); e != nil {
		t.Fatal(e)
	}
	// A verification that would let the update be skipped does not.
	if e = verifyBundle(was, fs, mouseStatus(was), was, defaultOptions); e == nil || !strings.Contains(e.Error(), "cannot verify "+cameraName) {
		t.Fatal(e)
	}
	// With mouse settings of the player's own: kept, and read by the new code
	// from where they are.
	custom := mouseSettings{0.2, 30, true}
	v16.M = custom
	mine := mustAdd(t, whole.core, v16)
	up, names, e = buildReleaseBundle(mine, mustAnalyze(t, mine), defaultOptions)
	if e != nil || !slices.Equal(names, []string{cameraName}) || mouseStatus(up).Cur != custom {
		t.Fatal(e, names)
	}
	if want, _, _ := buildReleaseBundle(stock, a, essentials(Options{Mouse: custom})); !bytes.Equal(up, want) {
		t.Fatal("with the player's mouse settings the update differs from a first installation with them")
	}
	// Changed in the same Apply: the update and the new numbers.
	up, names, e = buildReleaseBundle(was, mustAnalyze(t, was), essentials(Options{Mouse: custom}))
	if e != nil || len(names) != 2 || names[0] != cameraName || mouseStatus(up).Cur != custom {
		t.Fatal(e, names)
	}
	// Every other shape an installation can have, brought up to date with the
	// usual selection, is that same file.
	for label, w := range map[string]payload{
		"the engine timing fix alone (v0.1.15 without the modern controls)": {Timer: true},
		"timer and mouse code (v0.1.15)":                                    {Timer: true, Mouse: true, M: defaultMouse},
		"mouse code alone":                                                  {Mouse: true, M: defaultMouse},
		"camera code alone":                                                 {Camera: true},
		"timer and camera code":                                             {Timer: true, Camera: true},
		"mouse and camera code without the timer":                           {Mouse: true, Camera: true, M: defaultMouse},
		"mouse, camera and boss camera code without the timer":              {Mouse: true, Camera: true, Boss: true, M: defaultMouse},
	} {
		b := mustAdd(t, whole.core, w)
		up, _, e := buildReleaseBundle(b, mustAnalyze(t, b), defaultOptions)
		if e != nil || !bytes.Equal(up, fresh) {
			t.Fatalf("%s: brought up to date it is another file (%v)", label, e)
		}
	}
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

// Installed, and then one bit different: in either piece, in a detour, in what
// the section says it holds, in the filler of the second page, or in the game's
// code the pieces were built on. None of it is taken for this patcher's work,
// and nothing is added to it or changed in it.
func TestBossDamaged(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	out, names, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil || !slices.Contains(names, cameraName) {
		t.Fatal(e, names)
	}
	im := readRaw(t, out)
	code := int(im.sections[8].raw)
	at := code + bossPlacesFor[true].code
	places := map[string]int{
		"the first displaced instruction": at + 1, "its own address": at + 0x20, "the capture state": at + 0x26, "the game's state": at + 0x33, "a field of the manager": at + 0x4a,
		"the mouse movement": at + 0x5f, "the game's own class": at + 0x75, "the boss camera class": at + 0x7d, "whose history": at + 0x89, "the sum": at + 0x93, "the sensitivity": at + 0x9b,
		"what it takes": at + 0xaf, "what a zero becomes": at + 0xbd, "the jump back": at + 0xc5, "filler between the pieces": at + 0xcc, "the second piece's first byte": at + 0xd0,
		"the state": at + 0xe0, "the window": at + 0x129, "a slot": at + 0x15a, "the jump on": at + 0x1c7, "the last byte": at + bossSize - 1, "the byte after it": at + bossSize,
		"filler in the second page": code + 0x1800, "the last byte of the section": code + 0x1fff, "what the section says it holds": code + 14,
		"the sector routine before the site": mockOff(mBossSector) + 0x12, "the reading routine": mockOff(mBossReading) + 3, "the blend routine": mockOff(mBossBlend) + 7,
		"the boss camera class in the game": mockOff(mBossMake) + 2, "its update": mockOff(mBossUpdate) + 0x0e, "its table": mockOff(mBossTable) + 4,
	}
	site, call := mockOff(int(mockBoss.site)), mockOff(int(mockBoss.call))
	for k := 0; k < 7; k++ {
		places["the detour, byte "+string(rune('0'+k))] = site + k
	}
	for k := 0; k < 5; k++ {
		places["the manager's call, byte "+string(rune('0'+k))] = call + k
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
	// A section that says it holds this part and is one page: what v0.1.16
	// wrote with one bit more.
	ad, e := inspect(out)
	if e != nil {
		t.Fatal(e)
	}
	v16 := ad.w
	v16.Boss = false
	lies := mustAdd(t, ad.core, v16)
	lies[int(readRaw(t, lies).sections[8].raw)+14] |= 8
	if f := cameraStatus(lies); f.Status != unsupported || !strings.Contains(f.Detail, "code section of another size") {
		t.Fatalf("%+v", f)
	}
	// One that holds it and says it does not: two pages without the bit.
	hides := bytes.Clone(out)
	hides[code+14] &^= 8
	if f := cameraStatus(hides); f.Status != unsupported || !strings.Contains(f.Detail, "code section of another size") {
		t.Fatalf("%+v", f)
	}
	// One that says it holds something no version writes.
	for _, bits := range []byte{0xff, 0x8f, 0x08, 0x0a, 0x0c, 0x10, 0x12, 0x1a, 0x20, 0x42, 0x61, 0x00} {
		odd := bytes.Clone(out)
		odd[code+14] = bits
		if f := cameraStatus(odd); f.Status != unsupported || !strings.Contains(f.Detail, "holds something this version does not know") {
			t.Fatalf("%#x: %+v", bits, f)
		}
	}
	odd := bytes.Clone(out)
	odd[code+15] = 1
	if f := cameraStatus(odd); f.Status != unsupported || !strings.Contains(f.Detail, "holds something this version does not know") {
		t.Fatalf("%+v", f)
	}
	// The jump back made to point outside the image: said, not followed.
	far := bytes.Clone(out)
	binary.LittleEndian.PutUint32(far[at+0xc5:], 0x70000000)
	if f := cameraStatus(far); f.Status != unsupported || !strings.Contains(f.Detail, "the added code points outside the image") {
		t.Fatalf("%+v", f)
	}
	// A code section of three pages, or of a page and a half.
	for _, size := range []uint32{0x3000, 0x1800} {
		big := bytes.Clone(out)
		hdr := 0x40 + 24 + 224 + 8*40
		binary.LittleEndian.PutUint32(big[hdr+16:], size)
		if f := cameraStatus(big); f.Status != unsupported {
			t.Fatalf("%#x: %+v", size, f)
		}
	}
}

// The two builds, by what was found in each by hand for this part: the sector
// routine, the routine that makes a boss camera and that camera's update; the
// two detours, the blend routine and the boss camera class's table; and the
// SHA-256 of what the window installs, without and with the 4 GB flag.
var bossBuilds = []struct {
	name       string
	fn         [3]uint32
	layout     bossLayout
	usual, all string
}{
	{"GOG", [3]uint32{0x559470, 0x4bc1a0, 0x4bbc40}, bossLayout{site: 0x5594f2, call: 0x4b97e3, blend: 0x4b5840, axis: 0x9cc198},
		"a9e008614bac1c4368fd178d3cf37474d4fe17410ddd953785f411a9f0163f42", "2cf2d0448d37967b913a3aafb52b13ffc7c9d7113085d648629f3267bd5d2bb9"},
	{"Steam", [3]uint32{0x5599b0, 0x4bc840, 0x4bc2e0}, bossLayout{site: 0x559a32, call: 0x4b9e83, blend: 0x4b5ee0, axis: 0x9cd208},
		"d1a9ffa83da427361ffa9e3d127a72f0b6a2bf5ec40b2ca4f2b7fe7b689226af", "e7c1b19d7580c44b1645821544a24f032f56e2df44989c22d1969e494549f031"},
}

// On the real builds: the signatures lead to the places found by hand, every
// routine is the pinned code, the pieces are filled in for those places and
// for the mouse code's own cells, and what is written differs from what
// version 0.1.16 wrote by this part and nothing else.
func TestBossOnTheGame(t *testing.T) {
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
		k, cam, n := bossBuilds[im.k], cameraBuilds[im.k], knownBuilds[im.k]
		p := mustParse(t, im.b)
		for i, sig := range []string{gameBoss.sigSector, gameBoss.sigMake, gameBoss.sigUpdate} {
			if hits := p.find(compileSig(sig)); len(hits) != 1 || hits[0] != k.fn[i] {
				t.Fatalf("%s: routine %d at %#x", k.name, i, hits)
			}
		}
		bl, e := resolveBoss(p, cam.layout)
		if e != nil || bl != k.layout {
			t.Fatalf("%s: %+v %v", k.name, bl, e)
		}
		// The site is in the sector routine and the call in the manager's
		// update, at the same distance in both builds.
		if bl.site-k.fn[0] != 0x82 || bl.call-cam.fn[3] != 0x5a3 {
			t.Fatalf("%s: site %#x, call %#x", k.name, bl.site-k.fn[0], bl.call-cam.fn[3])
		}
		// Before the call the game loads the time step into xmm1 and the manager
		// into ecx; at the site it has just called the routine that reads the
		// stick, and compares the reading with zero after changing its sign.
		at, _ := p.off(int(bl.call)-7, 12)
		if !bytes.Equal(im.b[at:at+8], hexbytes("F3 0F 10 4D FC 8B CB E8")) {
			t.Fatalf("%s: before the call: % X", k.name, im.b[at:at+8])
		}
		at, _ = p.off(int(bl.site)-5, 24)
		if im.b[at] != 0xe8 || !bytes.Equal(im.b[at+5:at+15], hexbytes("0F 57 C9 F3 0F 10 00 0F 57 05")) || !bytes.Equal(im.b[at+19:at+22], hexbytes("0F 2E C8")) || u32(im.b, at+15) != p.base+n.layout.signMask {
			t.Fatalf("%s: around the site: % X", k.name, im.b[at:at+24])
		}
		// What the window installs holds the camera fix's fifth part as well
		// (TestRampOnTheGame pins that file). This test is about the fourth:
		// with the fifth taken out again, the file is the one the first build
		// of this version wrote, and everything below is about that file.
		a := mustAnalyze(t, im.b)
		whole, _, e := buildReleaseBundle(im.b, a, defaultOptions)
		if e != nil {
			t.Fatal(k.name, e)
		}
		whole = withoutFloor(t, whole)
		usual := withoutRamp(t, whole)
		if digest(usual) != k.usual {
			t.Fatal(k.name, digest(usual))
		}
		if whole, _, e = buildReleaseBundle(im.b, a, everything); e != nil {
			t.Fatal(k.name, e)
		}
		all := withoutRamp(t, withoutFloor(t, whole))
		if digest(all) != k.all {
			t.Fatal(k.name, digest(all))
		}
		for i, out := range [][]byte{usual, all} {
			ad, e := inspect(out)
			if e != nil || ad.layout != 2 || ad.w != (payload{Timer: true, Mouse: true, Camera: true, Boss: true, M: defaultMouse}) || ad.used != 0x10eb {
				t.Fatalf("%s: %+v %v", k.name, ad.w, e)
			}
			op := mustParse(t, out)
			code, data, rel := op.sections[8], op.sections[9], op.sections[10]
			if len(op.sections) != 11 || code.name != ".xxlcode" || code.size != 0x2000 || data.rva != code.rva+0x2000 || data.size != 0x200 || rel.rva != data.rva+0x1000 {
				t.Fatalf("%s: sections %+v", k.name, op.sections[8:])
			}
			pieceAt := uint32(code.rva) + 0xf20
			piece := out[code.raw+0xf20 : code.raw+0xf20+bossSize]
			state := uint32(data.rva) + 0x100
			for f, v := range map[int]uint32{
				0x20: pieceAt + 0x1d, 0x26: uint32(data.rva) + 4, 0x33: cam.layout.root, 0x5f: n.layout.dx, 0x75: cam.layout.table, 0x7d: bl.axis, 0x89: state, 0x93: state + 0xc,
				0x9b: uint32(code.rva) + 0x1e8, 0xda: pieceAt + 0xd7, 0xe0: state, 0xe6: uint32(data.rva) + 4, 0x10e: bl.axis, 0x141: n.layout.dx,
			} {
				if u32(piece, f) != v {
					t.Fatalf("%s: the field at %#x is %#x, not %#x", k.name, f, u32(piece, f), v)
				}
			}
			if rel32(piece, pieceAt, 0xc5) != bl.site+7 || rel32(piece, pieceAt, 0x1c7) != bl.blend {
				t.Fatalf("%s: the pieces leave to %#x and %#x", k.name, rel32(piece, pieceAt, 0xc5), rel32(piece, pieceAt, 0x1c7))
			}
			blank := bytes.Clone(piece)
			for _, f := range bossFields {
				copy(blank[f.at:], []byte{0, 0, 0, 0})
			}
			if !bytes.Equal(blank, bossTemplate) || !bytes.Equal(out[code.raw+0x10eb:code.raw+0x2000], bytes.Repeat([]byte{0xcc}, 0x2000-0x10eb)) {
				t.Fatalf("%s: the piece is not the template, or something follows it", k.name)
			}
			// The sensitivity it reads is the number the mouse code has, as
			// installed: minus 0.05, the camera turning the usual way.
			if !bytes.Equal(out[code.raw+0x1e8:code.raw+0x1f0], mouseNumbers(defaultMouse)) || !bytes.Equal(out[code.raw+0x1e8:code.raw+0x1ec], hexbytes("CD CC 4C BD")) {
				t.Fatalf("%s: the mouse numbers: % X", k.name, out[code.raw+0x1e8:code.raw+0x1f0])
			}
			// The two detours.
			so, _ := op.off(int(bl.site), 7)
			co, _ := op.off(int(bl.call), 5)
			if j := out[so : so+7]; j[0] != 0xe9 || bl.site+5+u32(j, 1) != pieceAt || j[5] != 0x90 || j[6] != 0x90 {
				t.Fatalf("%s: the detour: % X", k.name, j)
			}
			if c := out[co : co+5]; c[0] != 0xe8 || bl.call+5+u32(c, 1) != pieceAt+offBossHistory {
				t.Fatalf("%s: the call: % X", k.name, c)
			}
			// Against what v0.1.16 wrote for the same rows: in the game's own
			// sections, those eleven bytes.
			w := ad.w
			w.Boss = false
			was, e := addSections(ad.core, w)
			if want := []string{cam.usual, cam.all}[i]; e != nil || digest(was) != want {
				t.Fatalf("%s: without this part the output is not what v0.1.16 wrote", k.name)
			}
			wp := mustParse(t, was)
			first := wp.sections[0].raw
			var diff []int
			for off := first; off < wp.sections[8].raw; off++ {
				if was[off] != out[off] {
					diff = append(diff, off)
				}
			}
			var want []int
			for j := 0; j < 7; j++ {
				want = append(want, so+j)
			}
			for j := 1; j < 5; j++ {
				want = append(want, co+j)
			}
			slices.Sort(want)
			// A displacement can share a byte with the one it replaces.
			for _, off := range diff {
				if !slices.Contains(want, off) {
					t.Fatalf("%s: byte %#x of the game differs from what v0.1.16 left", k.name, off)
				}
			}
			if len(diff) < 8 {
				t.Fatalf("%s: only %d bytes of the game differ", k.name, len(diff))
			}
			// In the first page of the added code: what it says it holds, and
			// the addresses of things in the data, each one page further on.
			wc := wp.sections[8]
			changed := 0
			if !bytes.Equal(was[wc.raw+0xf11:wc.raw+0x1000], bytes.Repeat([]byte{0xcc}, 0x1000-0xf11)) || !bytes.Equal(out[code.raw+0xf11:code.raw+0xf20], bytes.Repeat([]byte{0xcc}, 15)) {
				t.Fatalf("%s: the two pieces do not begin in what was filler", k.name)
			}
			for off := 0; off < 0xf11; off++ {
				if was[wc.raw+off] == out[code.raw+off] {
					continue
				}
				changed++
				if off == 14 {
					continue
				}
				found := false
				for start := max(off-3, 0); start <= off; start++ {
					o, v := u32(was, wc.raw+start), u32(out, code.raw+start)
					if v == o+0x1000 && (o&^0x400000) >= uint32(wp.sections[9].rva) && (o&^0x400000) < uint32(wp.sections[9].rva)+0x1000 {
						found = true
					}
				}
				if !found {
					t.Fatalf("%s: byte %#x of the first page differs and is no address in the data", k.name, off)
				}
			}
			if changed == 0 {
				t.Fatal("nothing in the first page differs")
			}
			// The relocation table is the same.
			if !bytes.Equal(out[rel.raw:rel.raw+rel.size], was[wp.sections[10].raw:wp.sections[10].raw+wp.sections[10].size]) {
				t.Fatalf("%s: the relocation table differs", k.name)
			}
			relocs, _, e := op.relocEntries()
			if e != nil {
				t.Fatal(e)
			}
			for _, r := range relocs {
				if r+3 >= pieceAt && r < pieceAt+bossSize || r+3 >= state && r < state+bossStateSize || r+3 >= bl.site && r < bl.site+7 || r+3 >= bl.call && r < bl.call+5 {
					t.Fatalf("%s: a relocation in the boss camera code, its state or a detour at %#x", k.name, r)
				}
			}
			// What v0.1.16 left reads as an update, everything else as
			// installed; and it comes out again as the same game.
			fs := releaseFixes(was, mustAnalyze(t, was))
			if f := fs[rowCamera]; f.Status != ready || !f.Update || rowText(fs, nil, rowCamera, defaultOptions) != "Update ready" {
				t.Fatalf("%s: %+v", k.name, f)
			}
			for r, f := range fs {
				if r != rowCamera && f.Status != applied && !(r == rowLAA && i == 0) {
					t.Fatalf("%s: row %d (%s) reads %s on an installation of v0.1.16", k.name, r, f.Name, f.Status)
				}
			}
			// The first build's own installation holds what it says, and now
			// reads as an update itself: the fifth part is to add.
			if s := cameraHolds(ad); s != "The camera code and boss camera release are in .xxlcode (0x10EB of 0x2000 bytes in use), reached from eleven places; their state is 0x200 bytes of .xxldata." {
				t.Fatalf("%s: %s", k.name, s)
			}
			after := releaseFixes(out, mustAnalyze(t, out))
			if f := after[rowCamera]; f.Status != ready || !f.Update || !strings.Contains(f.Detail, "This version adds the ramp ceiling correction, "+gapPart+" and "+seamPart+";") {
				t.Fatalf("%s: %+v", k.name, f)
			}
			back, got, e := strip(out)
			if e != nil || got != ad.w || !bytes.Equal(back, ad.core) {
				t.Fatalf("%s: taking it out: %v", k.name, e)
			}
			if back16, _, e := strip(was); e != nil || !bytes.Equal(back16, back) {
				t.Fatalf("%s: what v0.1.16 wrote and what this version writes do not come out as the same game", k.name)
			}
		}
	}
}
