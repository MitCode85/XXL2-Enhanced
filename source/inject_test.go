package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The sections the patcher adds: the allocator, the three things .xxlcode can
// hold, that the same game with the same things added is the same file however
// it got there, that everything comes out again, and that what earlier
// versions wrote is recognised and brought into this version's layout.

// Where the pieces are in .xxlcode for each thing it can hold, restated as
// plain numbers on purpose: the allocator must arrive at them, and a change to
// it, or to the size of a piece, fails these tests until the numbers have been
// looked at again.
type places struct{ request, release, names, gate, look, capture, zoom, numbers, used int }

var (
	timerAlone = places{request: 0x10, release: 0x60, names: 0xac, used: 0xd4}
	mouseAlone = places{gate: 0x10, look: 0x30, capture: 0x80, zoom: 0xe0, numbers: 0x118, used: 0x120}
	timerMouse = places{request: 0x10, release: 0x60, names: 0xac, gate: 0xe0, look: 0x100, capture: 0x150, zoom: 0x1b0, numbers: 0x1e8, used: 0x1f0}
)

func placesFor(w payload) places {
	switch {
	case w.Timer && w.Mouse:
		return timerMouse
	case w.Timer:
		return timerAlone
	}
	return mouseAlone
}

// The allocator: the next free bytes on the alignment asked for, never the same
// byte twice, never one outside the section, and a refusal that says what did
// not fit.
func TestArena(t *testing.T) {
	a := arena{name: ".xxlcode", rva: 0x9000, room: 0x100}
	for i, c := range []struct {
		size, align int
		want        uint32
	}{{16, 1, 0x9000}, {22, 16, 0x9010}, {1, 1, 0x9026}, {4, 4, 0x9028}, {66, 16, 0x9030}, {8, 4, 0x9074}, {0x84, 4, 0x907c}} {
		at, e := a.take(fmt.Sprint("piece ", i), c.size, c.align)
		if e != nil || at != c.want {
			t.Fatalf("piece %d: %#x %v", i, at, e)
		}
	}
	if a.used != 0x100 || len(a.pieces) != 7 {
		t.Fatalf("%+v", a)
	}
	// Full to the last byte: nothing more, of any size.
	if _, e := a.take("one more", 1, 1); e == nil || e.Error() != ".xxlcode is full: one more needs 1 bytes and 0 are free" {
		t.Fatal(e)
	}
	// What is handed out does not overlap and lies inside the section.
	for i, p := range a.pieces {
		if p.at < 0 || p.at+p.size > a.room {
			t.Fatalf("%+v outside", p)
		}
		for _, q := range a.pieces[:i] {
			if overlap(p.at, p.size, q.at, q.size) {
				t.Fatalf("%+v and %+v overlap", p, q)
			}
		}
	}
	// A refusal changes nothing, and what fits afterwards still fits.
	b := arena{name: ".xxldata", rva: 0x1000, room: 0x20}
	if _, e := b.take("too large", 0x21, 1); e == nil || !strings.Contains(e.Error(), "needs 33 bytes and 32 are free") || b.used != 0 || len(b.pieces) != 0 {
		t.Fatal(e, b)
	}
	if _, e := b.take("first", 0x1d, 1); e != nil {
		t.Fatal(e)
	}
	// Alignment that runs past the end is a refusal too, not a piece at the end.
	if _, e := b.take("aligned", 2, 16); e == nil || !strings.Contains(e.Error(), "needs 2 bytes and 0 are free") || b.used != 0x1d {
		t.Fatal(e, b)
	}
	if at, e := b.take("last", 3, 1); e != nil || at != 0x101d || b.used != 0x20 {
		t.Fatal(at, e)
	}
	// Requests that make no sense.
	for _, c := range [][2]int{{0, 1}, {-1, 1}, {4, 0}, {4, 3}, {4, -4}} {
		c := c
		x := arena{name: "x", room: 0x100}
		if _, e := x.take("bad", c[0], c[1]); e == nil || !strings.Contains(e.Error(), "invalid request") || x.used != 0 {
			t.Fatalf("%v: %v", c, e)
		}
	}
	// A section whose size is not a multiple of anything in particular.
	odd := arena{name: "odd", room: 37}
	if _, e := odd.take("a", 30, 1); e != nil {
		t.Fatal(e)
	}
	if _, e := odd.take("b", 6, 4); e == nil { // would start at 32 and end at 38
		t.Fatal("handed out a byte beyond the section")
	}
	if at, e := odd.take("c", 5, 4); e != nil || at != 32 {
		t.Fatal(at, e)
	}
	// Full, and the next aligned start lies beyond the end: that is "nothing
	// free", not a piece out there.
	if _, e := odd.take("d", 1, 4); e == nil || e.Error() != "odd is full: d needs 1 bytes and 0 are free" || odd.used != 37 || len(odd.pieces) != 2 {
		t.Fatal(e, odd)
	}
}

// The layout of each thing the sections can hold is the restated one, the same
// every time, and independent of the mouse numbers.
func TestLayout(t *testing.T) {
	const code = 0x2092000
	for _, w := range []payload{{Timer: true}, {Mouse: true, M: defaultMouse}, {Timer: true, Mouse: true, M: mouseSettings{0.3, 12, true}}} {
		pl, e := layout(code, w)
		if e != nil {
			t.Fatal(e)
		}
		want := placesFor(w)
		rel := func(v uint32) int {
			if v == 0 {
				return 0
			}
			return int(v - code)
		}
		got := places{rel(pl.request), rel(pl.release), rel(pl.names), rel(pl.gate), rel(pl.look), rel(pl.capture), rel(pl.zoom), rel(pl.numbers), pl.code.used}
		if got != want || pl.head != code || pl.code.rva != code || pl.data.rva != code+0x1000 || pl.code.room != 0x1000 || pl.data.room != 0x1000 {
			t.Fatalf("%+v: %+v, want %+v", w, got, want)
		}
		// Data: four bytes for each, the timer's first.
		state := map[bool]uint32{false: 0, true: code + 0x1000}
		if pl.timerState != state[w.Timer] || (pl.mouseState != 0) != w.Mouse || w.Mouse && pl.mouseState != code+0x1000+uint32(pl.data.used)-4 || pl.data.used != 4*len(pl.data.pieces) {
			t.Fatalf("%+v: data %+v", w, pl.data)
		}
		again, _ := layout(code, w)
		if fmt.Sprint(again) != fmt.Sprint(pl) {
			t.Fatal("not the same twice")
		}
		// Every piece in ascending order, none overlapping, and each as large
		// as what is written there.
		sizes := map[string]int{"layout mark": 16, "timer request": 78, "timer release": 76, "timer names": 40,
			"mouse gate": 22, "mouse look": 66, "cursor capture": 90, "wheel zoom": 54, "mouse numbers": 8}
		end := 0
		for _, p := range pl.code.pieces {
			if p.at < end || p.at+p.size > codeRoom(w) || p.size != sizes[p.name] {
				t.Fatalf("%+v", pl.code.pieces)
			}
			end = p.at + p.size
		}
		if n := map[bool]int{false: 0, true: 3}[w.Timer] + map[bool]int{false: 0, true: 5}[w.Mouse] + 1; len(pl.code.pieces) != n {
			t.Fatalf("%d pieces of code, want %d", len(pl.code.pieces), n)
		}
	}
	// A section too small for what is asked: refused, saying which piece.
	if _, e := layoutIn(code, payload{Timer: true, Mouse: true}, 0x1e8, 0x1000); e == nil || e.Error() != ".xxlcode is full: mouse numbers needs 8 bytes and 0 are free" {
		t.Fatal(e)
	}
	if _, e := layoutIn(code, payload{Timer: true, Mouse: true}, 0x1f0, 0x1000); e != nil {
		t.Fatal("exactly full is not too full:", e)
	}
	if _, e := layoutIn(code, payload{Timer: true}, 0x5d, 0x1000); e == nil || !strings.Contains(e.Error(), "timer request needs 78 bytes and 77 are free") {
		t.Fatal(e)
	}
	if _, e := layoutIn(code, payload{Timer: true, Mouse: true}, 0x1000, 7); e == nil || e.Error() != ".xxldata is full: capture state needs 4 bytes and 3 are free" {
		t.Fatal(e)
	}
	if _, e := layoutIn(code, payload{Mouse: true}, 8, 0x1000); e == nil || !strings.Contains(e.Error(), "layout mark needs 16 bytes and 8 are free") {
		t.Fatal(e)
	}
	// What is in use now leaves most of the page free for what comes later.
	if pl, _ := layout(code, payload{Timer: true, Mouse: true}); codePage-pl.code.used < 0xe00 || dataRoom-pl.data.used < 0xff0 {
		t.Fatal("less room left than this version is meant to leave")
	}
}

// bare is the synthetic image with the fixes that change bytes in place, and
// nothing added: what the sections are built on.
func bare(t *testing.T, m mock) []byte {
	t.Helper()
	b := m.build()
	out, _, e := buildSelected(b, mustAnalyze(t, b), [4]bool{true, true, false, false})
	if e != nil {
		t.Fatal(e)
	}
	return out
}

// The three payloads on the synthetic image, each checked the same way: the
// loader's rules, what the headers say, which bytes of the game changed, where
// every piece is, what Windows would fix up when it loads the image somewhere
// else, and that it all comes out again.
func TestSectionsOnSyntheticImage(t *testing.T) {
	asGame(t)
	le := binary.LittleEndian
	core := bare(t, mock{})
	const o, table = 0x40 + 24, 0x40 + 24 + 224
	for _, w := range []payload{{Timer: true}, {Mouse: true, M: defaultMouse}, {Timer: true, Mouse: true, M: mouseSettings{0.125, 40, true}}} {
		label := fmt.Sprintf("%+v", w)
		out, e := addSections(core, w)
		if e != nil {
			t.Fatal(label, e)
		}
		at := placesFor(w)
		im := checkLoaderRules(t, out)
		want := []string{".text", ".rdata", ".data", ".empty", ".rsrc", ".pad1", ".pad2", ".reloc", ".xxlcode", ".xxldata"}
		if w.Mouse {
			want = append(want, ".xxlrel")
		}
		var names []string
		for _, s := range im.sections {
			names = append(names, s.name)
		}
		if !slices.Equal(names, want) {
			t.Fatal(label, names)
		}
		// A second, unrelated PE parser must accept the result too.
		f, e := pe.NewFile(bytes.NewReader(out))
		if e != nil || len(f.Sections) != len(want) || f.Sections[8].Name != ".xxlcode" || f.Sections[8].Size != 0x1000 || f.Sections[9].VirtualSize != 0x1000 {
			t.Fatal(label, e)
		}
		code, data := im.sections[8], im.sections[9]
		// One page each: all of the code in the file, 0x200 bytes of the data.
		if code.rva != mImage || code.vsize != 0x1000 || code.rsize != 0x1000 || code.raw != mFileSize || code.flags != 0x60000020 ||
			data.rva != mImage+0x1000 || data.vsize != 0x1000 || data.rsize != 0x200 || data.raw != mFileSize+0x1000 || data.flags != 0xc0000040 {
			t.Fatalf("%s: %+v %+v", label, code, data)
		}
		// Header accounting, against the image the sections were added to.
		sum := func(b []byte, off int) uint32 { return le.Uint32(b[off:]) }
		wantData, wantImage, wantSize := sum(core, o+8)+0x200, uint32(mImage+0x2000), mFileSize+0x1200
		if w.Mouse {
			rel := im.sections[10]
			if rel.rva != mImage+0x2000 || rel.flags != 0x42000040 || rel.rsize != 0x200 || rel.raw != mFileSize+0x1200 || im.relocRVA != rel.rva || im.relocSize != rel.vsize || rel.vsize != mRelocSize+32 {
				t.Fatalf("%s: %+v, directory %#x %#x", label, rel, im.relocRVA, im.relocSize)
			}
			wantData, wantImage, wantSize = wantData+0x200, wantImage+0x1000, wantSize+0x200
		} else if im.relocRVA != mReloc || im.relocSize != mRelocSize {
			t.Fatal(label, "relocation directory moved though nothing needs relocating")
		}
		if sum(out, o+4) != sum(core, o+4)+0x1000 || sum(out, o+8) != wantData || im.imageSize != wantImage || len(out) != wantSize || sum(out, o+64) != 0 || int(le.Uint16(out[0x40+6:])) != len(want) {
			t.Fatalf("%s: code %#x data %#x image %#x file %#x", label, sum(out, o+4), sum(out, o+8), im.imageSize, len(out))
		}
		// Of the image as it was, only these bytes differ: header fields, the new
		// section headers, the displacements of the two redirected instructions,
		// and the three detours.
		allowed := map[int]bool{}
		mark := func(off, n int) {
			for i := 0; i < n; i++ {
				allowed[off+i] = true
			}
		}
		for _, r := range [][2]int{{0x40 + 6, 2}, {o + 4, 4}, {o + 8, 4}, {o + 56, 4}, {o + 64, 4}, {table + 8*40, 40 * (len(want) - 8)}} {
			mark(r[0], r[1])
		}
		if w.Timer {
			mark(mockOff(mEntry)+6, 4)
			mark(mockOff(mLeave)+25, 4)
		}
		if w.Mouse {
			mark(o+136, 8)
			mark(mockOff(mMouse), 11)
			mark(mockOff(mCapture), 6)
			mark(mockOff(mZoom), 8)
		}
		diff := changedOffsets(core, out[:len(core)])
		for _, off := range diff {
			if !allowed[off] {
				t.Fatalf("%s: unexpected edit at file offset %#x", label, off)
			}
		}
		// The original relocation table is still in the file, unmodified, and
		// the state starts as zeros.
		if !bytes.Equal(out[mockOff(mReloc):mockOff(mReloc)+mRelocSize], core[mockOff(mReloc):mockOff(mReloc)+mRelocSize]) || !bytes.Equal(out[data.raw:data.raw+data.rsize], make([]byte, data.rsize)) {
			t.Fatal(label, "relocation table or state")
		}

		// .xxlcode: the mark, what it holds, each piece where the layout puts
		// it, and int3 everywhere else.
		blob := out[code.raw : code.raw+code.rsize]
		used := make([]bool, len(blob))
		piece := func(off int, want []byte, what string) {
			if !bytes.Equal(blob[off:off+len(want)], want) {
				t.Fatalf("%s: %s at +%#x is % X", label, what, off, blob[off:off+len(want)])
			}
			for i := range want {
				if used[off+i] {
					t.Fatalf("%s: %s overlaps another piece", label, what)
				}
				used[off+i] = true
			}
		}
		bits := byte(0)
		if w.Timer {
			bits |= 1
		}
		if w.Mouse {
			bits |= 2
		}
		piece(0, append([]byte("XXL2_CODE_002\x00"), bits, 0), "mark")
		state := uint32(mImage + 0x1000)
		if w.Timer {
			tp := timerPlaces{mImage + uint32(at.request), mImage + uint32(at.release), mImage + uint32(at.names), state, mKIAT + 4, mKIAT + 8, mMain, mExit}
			piece(at.request, timerRequest(tp), "request")
			piece(at.release, timerRelease(tp), "release")
			piece(at.names, []byte("WINMM.dll\x00timeBeginPeriod\x00timeEndPeriod\x00"), "names")
			// The startup code's jump leads to the request and the call after
			// WinMain to the release; each of them goes on where that one went.
			leads := func(rva int) uint32 { return uint32(rva) + 4 + le.Uint32(out[mockOff(rva):]) }
			if leads(mEntry+6) != code.rva+uint32(at.request) || leads(mLeave+25) != code.rva+uint32(at.release) {
				t.Fatalf("%s: redirected to %#x and %#x", label, leads(mEntry+6), leads(mLeave+25))
			}
			if blob[at.request+0x49] != 0xe9 || code.rva+uint32(at.request)+0x4e+le.Uint32(blob[at.request+0x4a:]) != mMain ||
				blob[at.release+0x47] != 0xe9 || code.rva+uint32(at.release)+0x4c+le.Uint32(blob[at.release+0x48:]) != mExit {
				t.Fatal(label, "the pieces do not go on to the startup routine and to exit")
			}
			state += 4
		}
		var mp mousePlaces
		if w.Mouse {
			mp = mousePlaces{mImage + uint32(at.gate), mImage + uint32(at.look), mImage + uint32(at.capture), mImage + uint32(at.zoom), mImage + uint32(at.numbers), mImage + uint32(at.numbers) + 4, state, 0}
			stubs, fixups := mouseCode(mBase, mp, mockNative)
			for i, off := range []int{at.gate, at.look, at.capture, at.zoom} {
				piece(off, stubs[i], "mouse stub")
			}
			piece(at.numbers, mouseNumbers(w.M), "numbers")
			if len(fixups) != 12 {
				t.Fatal(len(fixups))
			}
			// Detours: a five-byte jump to the matching stub, padded with NOPs.
			for _, d := range []struct{ site, n, stub int }{{mMouse, 11, at.gate}, {mCapture, 6, at.capture}, {mZoom, 8, at.zoom}} {
				off := mockOff(d.site)
				if out[off] != 0xe9 || uint32(d.site)+5+le.Uint32(out[off+1:]) != code.rva+uint32(d.stub) || !bytes.Equal(out[off+5:off+d.n], bytes.Repeat([]byte{0x90}, d.n-5)) {
					t.Fatalf("%s: detour at %#x", label, d.site)
				}
			}
		}
		for i, v := range blob {
			if !used[i] && v != 0xcc {
				t.Fatalf("%s: byte %#x of .xxlcode is %#x and belongs to nothing", label, i, v)
			}
		}
		if n := bytes.Count(blob, []byte{0xcc}); n < 0xe00 {
			t.Fatal(label, "less free room than expected:", n)
		}

		// Loaded at another base, as ASLR would: every absolute address in the
		// mouse stubs is fixed up and they are the stubs generated for that base;
		// the timer code holds no address and is not touched; the redirected
		// instructions and the detours are relative and are not touched either.
		const newBase = 0x10000000
		m := mapImage(im, out)
		before := bytes.Clone(m)
		n := relocate(t, im, m, newBase-mBase)
		wantFixups := mFixups
		if w.Mouse {
			wantFixups = mFixups - 1 + 12
			stubs, _ := mouseCode(newBase, mp, mockNative)
			for i, off := range []int{at.gate, at.look, at.capture, at.zoom} {
				if !bytes.Equal(m[int(code.rva)+off:int(code.rva)+off+len(stubs[i])], stubs[i]) {
					t.Fatalf("%s: relocated stub %d differs from the stub generated for the new base", label, i)
				}
			}
			if !bytes.Equal(m[mMouse:mMouse+11], before[mMouse:mMouse+11]) {
				t.Fatal(label, "the loader would corrupt the mouse detour")
			}
		}
		if n != wantFixups {
			t.Fatalf("%s: %d fixups applied, want %d", label, n, wantFixups)
		}
		if w.Timer {
			for _, r := range [][2]int{{int(code.rva) + at.request, 0x4e}, {int(code.rva) + at.release, 0x4c}, {int(code.rva) + at.names, 40}, {mEntry, 10}, {mLeave + 4 + 3, 31}} {
				if !bytes.Equal(m[r[0]:r[0]+r[1]], before[r[0]:r[0]+r[1]]) {
					t.Fatalf("%s: loading elsewhere changes bytes at %#x", label, r[0])
				}
			}
		}
		for at, target := range map[int]uint32{mPoll + 2: mIAT, mPoll + 39: mMenu, mPointers: mDX, mGame + 4: mApp, mLeave + 3: 0} {
			if le.Uint32(m[at:]) != newBase+target {
				t.Fatalf("%s: original fixup at %#x lost", label, at)
			}
		}

		// Out again: the image it was added to, but for the checksum, and what it held.
		back, got, e := strip(out)
		wantBack := bytes.Clone(core)
		le.PutUint32(wantBack[o+64:], 0)
		wantW := w
		if !w.Mouse {
			wantW.M = mouseSettings{}
		}
		if e != nil || got != wantW || !bytes.Equal(back, wantBack) {
			t.Fatalf("%s: taken out as %+v, %d byte(s) different (%v)", label, got, len(changedOffsets(back, wantBack)), e)
		}
		ad, e := inspect(out)
		if e != nil || ad.layout != 2 || ad.w != wantW || !bytes.Equal(ad.core, wantBack) || ad.used != at.used {
			t.Fatalf("%s: %+v %v", label, ad.w, e)
		}
		if w.Mouse && ad.numbers != int(code.raw)+at.numbers || !w.Mouse && ad.numbers != 0 || w.Timer && ad.state != mImage+0x1000 {
			t.Fatalf("%s: numbers at %#x, state at %#x", label, ad.numbers, ad.state)
		}
		// Twice gives the same bytes; on an image that has sections it is refused.
		if again, e := addSections(core, w); e != nil || !bytes.Equal(again, out) {
			t.Fatal(label, "not the same twice", e)
		}
		if _, e := addSections(out, w); e == nil {
			t.Fatal(label, "added to an image that has sections")
		}
	}
	// Nothing to add, or settings that are no settings.
	if _, e := addSections(core, payload{}); e == nil || !strings.Contains(e.Error(), "nothing to add") {
		t.Fatal(e)
	}
	if _, e := addSections(core, payload{Mouse: true, M: mouseSettings{Sensitivity: 5, Zoom: 69}}); e == nil || !strings.Contains(e.Error(), "mouse settings out of range") {
		t.Fatal(e)
	}
	// The mouse numbers of a payload without mouse code are not part of it.
	a, _ := addSections(core, payload{Timer: true})
	b, e := addSections(core, payload{Timer: true, M: mouseSettings{0.3, 12, true}})
	if e != nil || !bytes.Equal(a, b) {
		t.Fatal("numbers without mouse code changed the file", e)
	}
}

// The same game with the same things added is the same file, whichever went
// in first and whatever layout it came from.
func TestSectionsAreTheSameHoweverReached(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	m := mouseSettings{0.08, 120, false}
	both, e := addSections(core, payload{Timer: true, Mouse: true, M: m})
	if e != nil {
		t.Fatal(e)
	}
	timer, _ := addSections(core, payload{Timer: true})
	mouse, _ := addSections(core, payload{Mouse: true, M: m})
	earlier, e := addEarlier(core, m)
	if e != nil {
		t.Fatal(e)
	}
	for label, step := range map[string]func() ([]byte, error){
		"timer, then mouse":               func() ([]byte, error) { return withMouse(timer, m) },
		"mouse, then timer":               func() ([]byte, error) { return withTimer(mouse) },
		"earlier layout, then timer":      func() ([]byte, error) { return withTimer(earlier) },
		"both, then the timer again":      func() ([]byte, error) { return withTimer(both) },
		"both, then the same mouse again": func() ([]byte, error) { return withMouse(both, m) },
		"both with other numbers, then m": func() ([]byte, error) {
			o, _ := addSections(core, payload{Timer: true, Mouse: true, M: defaultMouse})
			return withMouse(o, m)
		},
		"mouse with other numbers, timer…": func() ([]byte, error) {
			o, _ := withTimer(mustAdd(t, core, payload{Mouse: true, M: defaultMouse}))
			return withMouse(o, m)
		},
	} {
		if out, e := step(); e != nil || !bytes.Equal(out, both) {
			t.Fatalf("%s: differs from adding both at once (%v)", label, e)
		}
	}
	// Other numbers are other values of the same eight bytes and nothing else.
	other, _ := addSections(core, payload{Timer: true, Mouse: true, M: defaultMouse})
	diff := changedOffsets(both, other)
	at := mFileSize + timerMouse.numbers
	if len(diff) == 0 || diff[0] < at || diff[len(diff)-1] >= at+8 {
		t.Fatal(diff)
	}
	// Taking the mouse code's earlier layout out and this version's out give
	// the same image.
	a, e1 := stripEarlier(earlier)
	b, _, e2 := strip(mouse)
	if e1 != nil || e2 != nil || !bytes.Equal(a, b) {
		t.Fatal(e1, e2)
	}
}

func mustAdd(t *testing.T, core []byte, w payload) []byte {
	t.Helper()
	out, e := addSections(core, w)
	if e != nil {
		t.Fatal(e)
	}
	return out
}

// What is recognised as this version's: exactly what it writes for the image
// without the sections. One bit anywhere in them, in a header field they set,
// or in an instruction they redirect, and nothing is recognised: neither row
// reads as installed, nothing is added on top, and the other fixes still go in.
func TestSectionsDamaged(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	out, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{Native: true})
	if e != nil {
		t.Fatal(e)
	}
	im := readRaw(t, out)
	code, data, rel := int(im.sections[8].raw), int(im.sections[9].raw), int(im.sections[10].raw)
	const table = 0x40 + 24 + 224
	at := timerMouse
	for label, off := range map[string]int{
		"mark": code + 3, "what it holds": code + 14, "what it holds, high byte": code + 15,
		"request": code + at.request + 0x20, "request's jump": code + at.request + 0x4b, "release": code + at.release + 0x10, "release's jump": code + at.release + 0x49,
		"a name": code + at.names + 12, "gate": code + at.gate + 2, "look stub": code + at.look + 5, "capture stub": code + at.capture + 0x10, "zoom stub": code + at.zoom + 0x10,
		"padding between pieces": code + at.request + 0x4e, "free room": code + 0x800, "last byte of the code": code + 0xfff,
		"state": data + 3, "copied relocation table": rel + 9, "new relocation block": rel + mRelocSize + 8, "last byte of the file": len(out) - 1,
		"startup jump": mockOff(mEntry) + 6, "call of exit": mockOff(mLeave) + 26,
		// Not the patcher's bytes, but what its two pieces are reached from and go on to.
		"the routine the startup code calls first": mockOff(mCookie) + 3, "the runtime's exit": mockOff(mExit) + 6, "WinMain": mockOff(mWinMain) + 24,
		"mouse detour": mockOff(mMouse) + 1, "mouse detour padding": mockOff(mMouse) + 6, "capture detour": mockOff(mCapture) + 2, "zoom detour": mockOff(mZoom) + 7,
		"section count": 0x40 + 6, "image size": 0x40 + 24 + 57, "checksum": 0x40 + 24 + 64,
		"relocation directory address": 0x40 + 24 + 136, "relocation directory size": 0x40 + 24 + 140,
		"code section name": table + 8*40 + 1, "code section size in memory": table + 8*40 + 9, "code section size in the file": table + 8*40 + 17, "code section protection": table + 8*40 + 39,
		"data section address": table + 9*40 + 13, "data section size in memory": table + 9*40 + 9, "relocation section name": table + 10*40 + 4,
	} {
		bad := bytes.Clone(out)
		bad[off] ^= 1
		a, e := analyze(bad)
		if e != nil {
			continue // not an image at all any more
		}
		fs := releaseFixes(bad, a)
		if fs[rowNative].Status != unsupported || fs[rowPacing].Status != unsupported || mouseStatus(bad).Found {
			t.Fatalf("%s changed: mouse code %q, timing %q", label, fs[rowNative].Status, fs[rowPacing].Status)
		}
		if !strings.Contains(fs[rowNative].Detail, "is not what any version writes") || !strings.Contains(fs[rowNative].Detail, "Use Remove XXL 2 Enhanced, or have Steam or GOG verify the game files") ||
			!strings.Contains(fs[rowPacing].Detail, "is not what any version writes") {
			t.Fatalf("%s: %s / %s", label, fs[rowNative].Detail, fs[rowPacing].Detail)
		}
		// Apply must not put a second copy on top, nor write numbers into it.
		res, names, e := buildReleaseBundle(bad, a, Options{LAA: true, Native: true, Mouse: mouseSettings{0.2, 30, false}})
		if e != nil || len(res) != len(bad) || len(names) != 1 || !bytes.Equal(res[code:], bad[code:]) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		if marks := ownMarks(bad); !slices.Contains(marks, "added sections") || slices.Contains(marks, "timer request") {
			t.Fatalf("%s: %v", label, marks)
		}
	}
	// The frame limiter changed under the sections, by something else: the
	// timing row says what is wrong with the game, the sections are not taken
	// for this patcher's work either, and nothing is written into them.
	lim := bytes.Clone(out)
	lim[mockOff(mLimiter)+30] = 0x10
	la := mustAnalyze(t, lim)
	lf := releaseFixes(lim, la)
	if lf[rowPacing].Status != unsupported || lf[rowPacing].Detail != "Expected the game's frame limiter once; found 0." || lf[rowNative].Status != unsupported ||
		!strings.Contains(lf[rowNative].Detail, "is not what any version writes (expected the game's frame limiter once; found 0)") || mouseStatus(lim).Found {
		t.Fatalf("limiter changed: %+v / %+v", lf[rowPacing], lf[rowNative])
	}
	if res, names, e := buildReleaseBundle(lim, la, Options{LAA: true, Native: true, Mouse: mouseSettings{0.2, 30, false}}); e != nil || len(names) != 1 || !bytes.Equal(res[code:], lim[code:]) {
		t.Fatal("limiter changed: something was written into the sections", e, names)
	}
	if marks := ownMarks(lim); !slices.Contains(marks, "added sections") || slices.Contains(marks, "timer request") {
		t.Fatal("limiter changed:", marks)
	}
	// A byte more at the end of the file.
	if f := nativeStatus(append(bytes.Clone(out), 0)); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
		t.Fatal("trailing byte:", f)
	}
	// Damage aimed at the code that takes the sections out: a stub that claims
	// its hook is inside the added code, sections cut short, and a relocation
	// table that would send a careless reader past the end or round in circles.
	loop := bytes.Clone(out)
	binary.LittleEndian.PutUint32(loop[code+at.capture+0x56:], 0x2c)
	if f := nativeStatus(loop); f.Status != unsupported || !strings.Contains(f.Detail, "the added code points outside the image") {
		t.Fatal("hook inside the added code:", f)
	}
	for label, c := range map[string]struct {
		at    int
		value uint32
		want  string
	}{
		"block of size zero":               {rel + 4, 0, "invalid reloc block"},
		"block longer than the table":      {rel + 4, 0x1000, "invalid reloc block"},
		"table ends inside a block header": {0x40 + 24 + 140, mRelocSize + 2, "truncated reloc block"},
		"table larger than the file":       {0x40 + 24 + 140, 0x7fffffff, "invalid relocation directory"},
		"empty table":                      {0x40 + 24 + 140, 0, "cannot find the original relocation table"},
		"code section of 0x200 bytes":      {table + 8*40 + 16, 0x200, ""},
		"code section of 0x800 bytes":      {table + 8*40 + 16, 0x800, "code section of another size"},
		"something else in the code":       {code + 14, 8, "holds something this version does not know"},
		"camera code said to be there":     {code + 14, 7, ""},
		"nothing in the code":              {code + 14, 0, "holds something this version does not know"},
		"mouse code said not to be there":  {code + 14, 1, "unexpected number of sections"},
		"another mark":                     {code, 0x314c5858, "without this version's mark"},
	} {
		bad := bytes.Clone(out)
		if c.at == code+14 {
			bad[c.at], bad[c.at+1] = byte(c.value), 0 // the two bytes that say what the section holds
		} else {
			binary.LittleEndian.PutUint32(bad[c.at:], c.value)
		}
		if f := nativeStatus(bad); f.Status != unsupported || !strings.Contains(f.Detail, c.want) {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	// The sections of a file that holds only the timer: two, and a third
	// name anywhere is one too many.
	plain, _, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{})
	if _, count, e := addedSections(mustParse(t, plain)); e != nil || count != 2 {
		t.Fatal(count, e)
	}
	for label, change := range map[string]func(b []byte){
		"a section of the game named like one of them": func(b []byte) { copy(b[table+5*40:], ".xxlrel\x00") },
		"the two in the other order":                   func(b []byte) { copy(b[table+8*40:], ".xxldata"); copy(b[table+9*40:], ".xxlcode") },
		"the code section alone":                       func(b []byte) { copy(b[table+9*40:], ".other\x00\x00") },
	} {
		bad := bytes.Clone(plain)
		change(bad)
		if _, _, e := addedSections(mustParse(t, bad)); e == nil || !strings.Contains(e.Error(), "not as any version adds them") {
			t.Fatal(label, e)
		}
		a := mustAnalyze(t, bad)
		if fs := releaseFixes(bad, a); fs[rowPacing].Status != unsupported || fs[rowNative].Status != unsupported || !slices.Contains(ownMarks(bad), "added sections") {
			t.Fatalf("%s: %v", label, fs)
		}
	}
	// Changes outside the sections do not matter, before or after: adding to an
	// edited image gives the same bytes as editing the image with them added.
	edit := func(b []byte) []byte {
		c := bytes.Clone(b)
		c[mockOff(mPad1)+0x10] ^= 0xff
		c[mockOff(mSpare)+0x80] = 0x90
		c[0x40+22] |= 0x20
		return c
	}
	core := bare(t, mock{})
	w := payload{Timer: true, Mouse: true, M: defaultMouse}
	if after, e := addSections(edit(core), w); e != nil || !bytes.Equal(after, edit(mustAdd(t, core, w))) {
		t.Fatal("adding after an unrelated edit differs from editing after adding", e)
	}
	if f := nativeStatus(edit(out)); f.Status != applied {
		t.Fatal("no longer recognised after an unrelated edit:", f)
	}
}

func mustParse(t *testing.T, b []byte) *peImage {
	t.Helper()
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

// The layout versions 0.1.5 to 0.1.14 wrote. It is recognised for what it is,
// byte for byte; the mouse settings in it can still be read and changed; and
// when the engine timing fix goes in, its code moves into this version's
// layout, to the very file a first installation gives.
func TestEarlierLayout(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	// As v0.1.13 left a game: keyboard fix, workaround, mouse code in 0x200 bytes.
	old := withWorkaround(t, stock)
	old, _, e := buildSelected(old, mustAnalyze(t, old), [4]bool{true, false, false, false})
	if e != nil {
		t.Fatal(e)
	}
	custom := mouseSettings{0.08, 120, true}
	old, e = addEarlier(old, custom)
	if e != nil {
		t.Fatal(e)
	}
	im := checkLoaderRules(t, old)
	code := im.sections[8]
	if len(im.sections) != 11 || code.rsize != 0x200 || code.vsize != 0x200 || im.sections[9].vsize != 0x200 || len(old) != mFileSize+0x600 ||
		string(old[code.raw+0x1d0:code.raw+0x1df]) != "XXL2_NATIVE_015" || !bytes.Equal(old[code.raw+0x1f0:code.raw+0x1f8], mouseNumbers(custom)) {
		t.Fatalf("%+v", im.sections)
	}
	ad, e := inspect(old)
	if e != nil || ad.layout != 1 || ad.w != (payload{Mouse: true, M: custom}) || ad.numbers != int(code.raw)+0x1f0 {
		t.Fatalf("%+v %v", ad.w, e)
	}
	a := mustAnalyze(t, old)
	fs := releaseFixes(old, a)
	if fs[rowNative].Status != applied || !strings.Contains(fs[rowNative].Detail, "in the layout of versions 0.1.5 to 0.1.14") || fs[rowPacing].Status != ready || !fs[rowPacing].Update || !fs[rowPacing].Sections {
		t.Fatalf("%+v", fs)
	}
	if s := mouseStatus(old); !s.Found || s.Cur != custom || s.Off != int(code.raw)+0x1f0 {
		t.Fatalf("%+v", s)
	}
	if m := ownMarks(old); !slices.Equal(m, []string{"keyboard import redirect", "modifier-key correction", "added sections"}) {
		t.Fatal(m)
	}
	// Apply: the same file as a first installation with those settings.
	o := Options{Native: true, Mouse: custom}
	fresh, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), o)
	if e != nil {
		t.Fatal(e)
	}
	up, names, e := buildReleaseBundle(old, a, Options{})
	if e != nil || !bytes.Equal(up, fresh) || !slices.Equal(names, []string{pumpName, pacingReplaces}) {
		t.Fatal("the upgrade differs from a first installation", e, names)
	}
	if ad, e = inspect(up); e != nil || ad.layout != 2 || ad.w != (payload{Timer: true, Mouse: true, M: custom}) {
		t.Fatalf("%+v %v", ad.w, e)
	}
	// With other settings chosen in the same Apply: they are written where the
	// numbers are now, not where they were.
	other := mouseSettings{0.2, 30, false}
	up2, names, e := buildReleaseBundle(old, a, Options{Mouse: other})
	want, _, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{Native: true, Mouse: other})
	if e != nil || !bytes.Equal(up2, want) || len(names) != 3 || !strings.HasPrefix(names[2], mouseName) {
		t.Fatal("upgrade with new settings", e, names)
	}
	// One bit of it different: not what those versions wrote, so not recognised.
	for label, off := range map[string]int{"a stub": int(code.raw) + 0x25, "the marker": int(code.raw) + 0x1d2, "padding": int(code.raw) + 0x1c0, "a detour": mockOff(mCapture) + 2, "its relocations": int(im.sections[10].raw) + mRelocSize + 9} {
		bad := bytes.Clone(old)
		bad[off] ^= 1
		if f := nativeStatus(bad); f.Status != unsupported || !strings.Contains(f.Detail, "is not what any version writes") {
			t.Fatalf("%s: %+v", label, f)
		}
		if f := mustAnalyze(t, bad).Fixes[rowPacing]; f.Status != unsupported || !strings.Contains(f.Detail, "nothing is added to it") {
			t.Fatalf("%s: %+v", label, f)
		}
	}
	// A code section of the earlier size that says it is this version's, and
	// the other way round.
	bad := bytes.Clone(old)
	copy(bad[code.raw:], "XXL2_CODE_002\x00\x02\x00")
	if _, e := inspect(bad); e == nil {
		t.Fatal("this version's mark in the earlier layout accepted")
	}
	// Where the engine timing fix is not offered the earlier layout stays as
	// it is, and the settings in it can still be changed, in place.
	stuck, e := addEarlier(mock{noLeave: true}.build(), defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	as := mustAnalyze(t, stuck)
	if f := as.Fixes[rowPacing]; f.Status != unsupported || !strings.Contains(f.Detail, "The timer request cannot be added to this executable: the way out of the startup routine was found 0 times") {
		t.Fatalf("%+v", f)
	}
	res, names, e := buildReleaseBundle(stuck, as, Options{Mouse: custom})
	if e != nil || len(res) != len(stuck) || len(names) != 3 || !strings.HasPrefix(names[2], mouseName) {
		t.Fatal(e, names)
	}
	if ad, e = inspect(res); e != nil || ad.layout != 1 || ad.w.M != custom {
		t.Fatalf("%+v %v", ad.w, e)
	}
	diff := changedOffsets(stuck[mFileSize:], res[mFileSize:])
	if len(diff) == 0 || diff[0] < 0x1f0 || diff[len(diff)-1] >= 0x1f8 {
		t.Fatal(diff)
	}
}

// The timer request as v0.1.14-beta wrote it, after the game's code: it comes
// out again exactly, and the game ends as the very file a first installation
// gives, with and without the workaround and the mouse code of that version.
func TestRequestOfTheVersionBefore(t *testing.T) {
	asGame(t)
	const entryField, sizeField = 0x40 + 24 + 16, 0x40 + 24 + 224 + 8
	slack := func(b []byte) []byte { // what v0.1.14 wrote for the request
		c := bytes.Clone(b)
		copy(c[entryField:], b32(mPace))
		copy(c[sizeField:], b32(mPace+pacingSize-mText))
		copy(c[mockOff(mPace):], pacingStub(mPace, mKIAT+4, mKIAT+8, mEntry))
		return c
	}
	stock := mock{}.build()
	fresh, _, e := buildSelected(stock, mustAnalyze(t, stock), [4]bool{false, false, true, false})
	if e != nil {
		t.Fatal(e)
	}
	b := slack(stock)
	a := mustAnalyze(t, b)
	f := a.Fixes[rowPacing]
	if f.Status != ready || !f.Update || !f.Sections || f.Replaces || len(f.Edits) != 3 || !strings.Contains(f.Detail, "The timer request of v0.1.14-beta is at the entry point") || hadWorkaround(releaseFixes(b, a)) {
		t.Fatalf("%+v", f)
	}
	// The three edits put back exactly what that version changed.
	want := []Edit{{entryField, b32(mEntry)}, {sizeField, b32(mCodeEnd)}, {mockOff(mPace), make([]byte, pacingSize)}}
	for i, ed := range f.Edits {
		if ed.Off != want[i].Off || !bytes.Equal(ed.Data, want[i].Data) {
			t.Fatalf("edit %d: %#x % X", i, ed.Off, ed.Data)
		}
	}
	if m := ownMarks(b); !slices.Equal(m, []string{"timer request"}) {
		t.Fatal(m)
	}
	if rowText(releaseFixes(b, a), nil, rowPacing, Options{}) != "Update ready" {
		t.Fatal(rowText(releaseFixes(b, a), nil, rowPacing, Options{}))
	}
	out, names, e := buildSelected(b, a, [4]bool{false, false, true, false})
	if e != nil || !slices.Equal(names, []string{pacingName}) || !bytes.Equal(out, fresh) {
		t.Fatal("replacing the request of v0.1.14 differs from a first installation", e, names)
	}
	// With the workaround beside it, and with everything v0.1.14 installed.
	wb := withWorkaround(t, b)
	wa := mustAnalyze(t, wb)
	if f = wa.Fixes[rowPacing]; f.Status != ready || !f.Update || !f.Replaces || len(f.Edits) != 4 {
		t.Fatalf("%+v", f)
	}
	if out, _, e = buildSelected(wb, wa, [4]bool{false, false, true, false}); e != nil || !bytes.Equal(out, fresh) {
		t.Fatal("with the workaround beside it", e)
	}
	full14 := slack(bare(t, mock{}))
	full14, e = addEarlier(full14, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	all, _, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{Native: true})
	up, names, e := buildReleaseBundle(full14, mustAnalyze(t, full14), Options{})
	if e != nil || !bytes.Equal(up, all) || !slices.Equal(names, []string{pacingName}) {
		t.Fatal("everything of v0.1.14", e, names)
	}
	// The code section's size when the game's code ends on a multiple of
	// sixteen, one byte before one and one byte after one: each comes back.
	for _, end := range []int{0xef0, 0xeff, 0xef1, 0xefa} {
		s := mock{}.build()
		copy(s[sizeField:], b32(uint32(end)))
		for i := min(end, mCodeEnd); i < 0x1000; i++ {
			s[mockOff(mText)+i] = 0
			if i < end {
				s[mockOff(mText)+i] = 0xcc
			}
		}
		start := mText + (end+15)&^15
		c := bytes.Clone(s)
		copy(c[entryField:], b32(uint32(start)))
		copy(c[sizeField:], b32(uint32(start+pacingSize-mText)))
		copy(c[mockOff(start):], pacingStub(uint32(start), mKIAT+4, mKIAT+8, mEntry))
		f := mustAnalyze(t, c).Fixes[rowPacing]
		if f.Status != ready || len(f.Edits) != 3 || !bytes.Equal(f.Edits[1].Data, b32(uint32(end))) {
			t.Fatalf("code ending at %#x: %+v", end, f)
		}
		back := bytes.Clone(c)
		for _, ed := range f.Edits {
			copy(back[ed.Off:], ed.Data)
		}
		if !bytes.Equal(back, s) {
			t.Fatalf("code ending at %#x: the request did not come out exactly", end)
		}
	}
	// Code that ends in a zero byte. Up to fifteen bytes of padding lie before
	// the request, so fifteen zero bytes before it are padding and the sixteenth
	// is the game's: one byte after a multiple of sixteen the size still comes
	// back exactly. Anywhere else the zero byte is taken for padding and the
	// section comes back a byte shorter, which the notes say and no known build
	// has (both end in C3).
	for _, c := range []struct{ end, back int }{{0xef1, 0xef1}, {0xefa, 0xef9}} {
		s := mock{}.build()
		copy(s[sizeField:], b32(uint32(c.end)))
		for i := min(c.end, mCodeEnd); i < 0x1000; i++ {
			s[mockOff(mText)+i] = 0
			if i < c.end {
				s[mockOff(mText)+i] = 0xcc
			}
		}
		s[mockOff(mText)+c.end-1] = 0
		start := mText + (c.end+15)&^15
		v := bytes.Clone(s)
		copy(v[entryField:], b32(uint32(start)))
		copy(v[sizeField:], b32(uint32(start+pacingSize-mText)))
		copy(v[mockOff(start):], pacingStub(uint32(start), mKIAT+4, mKIAT+8, mEntry))
		if f := mustAnalyze(t, v).Fixes[rowPacing]; f.Status != ready || len(f.Edits) != 3 || !bytes.Equal(f.Edits[1].Data, b32(uint32(c.back))) {
			t.Fatalf("code ending in a zero byte at %#x: %+v", c.end, f)
		}
	}
	// Not quite that request, or a code section of another size than that
	// version left: nothing is taken out.
	for label, change := range map[string]func(c []byte){
		"one byte of it":            func(c []byte) { c[mockOff(mPace)+0x31] ^= 1 },
		"code section a byte more":  func(c []byte) { copy(c[sizeField:], b32(mPace+pacingSize-mText+1)) },
		"code section to its end":   func(c []byte) { copy(c[sizeField:], b32(0x1000)) },
		"entered one byte later":    func(c []byte) { copy(c[entryField:], b32(mPace+1)) },
		"startup code changed":      func(c []byte) { c[mockOff(mCookie)+20] ^= 1 },
		"it goes on somewhere else": func(c []byte) { copy(c[mockOff(mPace)+offPacingJmp+1:], b32(0xffffff14)) },
	} {
		c := slack(stock)
		change(c)
		ac := mustAnalyze(t, c)
		if f := ac.Fixes[rowPacing]; f.Status != unsupported || len(f.Edits) != 0 || f.Sections {
			t.Fatalf("%s: %+v", label, f)
		}
		if res, _, e := buildBundle(c, ac); e != nil || !bytes.Equal(res[mockOff(mPace):mockOff(mPace)+0x100], c[mockOff(mPace):mockOff(mPace)+0x100]) || u32(res, entryField) != u32(c, entryField) || len(res) != len(c) {
			t.Fatalf("%s: something was written over it (%v)", label, e)
		}
	}
	// Where the fix is no longer right for the game, because the frame limiter
	// is not the one it is for, the request stays too; it is this patcher's
	// mark all the same.
	nolimit := slack(mock{noLimiter: true}.build())
	if f := mustAnalyze(t, nolimit).Fixes[rowPacing]; f.Status != unsupported || len(f.Edits) != 0 || !strings.Contains(f.Detail, "The timer request of v0.1.14-beta is at the entry point. Expected the game's frame limiter once; found 0. It is left as it is.") {
		t.Fatalf("%+v", f)
	}
	if m := ownMarks(nolimit); !slices.Equal(m, []string{"timer request"}) {
		t.Fatal(m)
	}
	// It cannot be replaced where the sections cannot be added: then it stays.
	c := append(slack(stock), 0)
	if f := mustAnalyze(t, c).Fixes[rowPacing]; f.Status != unsupported || len(f.Edits) != 0 || !strings.Contains(f.Detail, "It cannot be replaced by this version's: unexpected overlay. It is left as it is.") {
		t.Fatalf("%+v", f)
	}
}

// The code that adds sections and takes them out, given what it does not
// expect: something that is no executable, an image without sections, sections
// in the other layout, and damage aimed at the reading itself. It refuses;
// it does not read past anything, and it writes nothing.
func TestSectionCodeRefusals(t *testing.T) {
	asGame(t)
	le := binary.LittleEndian
	garbage := []byte("not an executable")
	stock := mock{}.build()
	for label, e := range map[string]error{
		"strip":        third(strip(garbage)),
		"stripEarlier": second(stripEarlier(garbage)),
		"addSections":  second(addSections(garbage, payload{Timer: true})),
		"inject":       second(inject(garbage, payload{Timer: true})),
		"addEarlier":   second(addEarlier(garbage, defaultMouse)),
		"installEarly": second(installEarlier(garbage, mockNative, defaultMouse)),
		"inspect":      second(inspect(garbage)),
		"withTimer":    second(withTimer(garbage)),
		"withMouse":    second(withMouse(garbage, defaultMouse)),
	} {
		if e == nil {
			t.Fatal(label, "accepted something that is no executable")
		}
	}
	if _, _, e := strip(stock); e == nil || !strings.Contains(e.Error(), "no sections of this version's layout") {
		t.Fatal(e)
	}
	if _, e := stripEarlier(stock); e == nil || !strings.Contains(e.Error(), "no native-controls sections") {
		t.Fatal(e)
	}
	if ad, e := inspect(stock); e != nil || ad.layout != 0 || ad.core != nil || !bytes.Equal(ad.without(stock), stock) {
		t.Fatal(ad.layout, e)
	}
	// The earlier layout: settings that are none, a game that is not the game,
	// and an image the sections cannot be added to.
	if _, e := addEarlier(stock, mouseSettings{Sensitivity: 5, Zoom: 69}); e == nil || !strings.Contains(e.Error(), "mouse settings out of range") {
		t.Fatal(e)
	}
	other := bytes.Clone(stock)
	other[mockOff(mMouse)+0x60] ^= 1
	if _, e := addEarlier(other, defaultMouse); e == nil || !strings.Contains(e.Error(), "camera code differs from the known builds") {
		t.Fatal(e)
	}
	if _, e := installEarlier(append(bytes.Clone(stock), 0), mockNative, defaultMouse); e == nil || !strings.Contains(e.Error(), "unexpected overlay") {
		t.Fatal(e)
	}
	wrong := mockNative
	wrong.zoomSite = mCapture
	if _, e := installEarlier(stock, wrong, defaultMouse); e == nil || !strings.Contains(e.Error(), "hook signature mismatch") {
		t.Fatal(e)
	}
	noReloc := bytes.Clone(stock)
	le.PutUint16(noReloc[mockRelocEntry(mMouse+0x07):], 0)
	if _, e := installEarlier(noReloc, mockNative, defaultMouse); e == nil || !strings.Contains(e.Error(), "expected one original detour relocation") {
		t.Fatal(e)
	}
	// Each layout through the code for the other.
	old, e := addEarlier(stock, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e := strip(old); e == nil || !strings.Contains(e.Error(), "code section of another size") {
		t.Fatal(e)
	}
	timer := mustAdd(t, stock, payload{Timer: true})
	if _, e := stripEarlier(timer); e == nil || !strings.Contains(e.Error(), "no native-controls sections") {
		t.Fatal(e)
	}
	// The earlier layout, damaged where taking it out reads: a stub that says
	// its hook is inside the stub section, a stub section cut short, and a
	// relocation table without the patcher's block.
	im := readRaw(t, old)
	code, table := int(im.sections[8].raw), 0x40+24+224
	loop := bytes.Clone(old)
	le.PutUint32(loop[code+0xd6:], 0x2c)
	if f := nativeStatus(loop); f.Status != unsupported || !strings.Contains(f.Detail, "stub points outside the image") {
		t.Fatal(f)
	}
	short := bytes.Clone(old)
	le.PutUint32(short[table+8*40+16:], 0x100)
	if _, e := stripEarlier(short); e == nil || !strings.Contains(e.Error(), "stub section too small") {
		t.Fatal(e)
	}
	none := bytes.Clone(old)
	le.PutUint32(none[0x40+24+140:], mRelocSize)
	if _, e := stripEarlier(none); e == nil || !strings.Contains(e.Error(), "cannot find the original relocation table") {
		t.Fatal(e)
	}
	// This version's, damaged where taking it out reads: the way out is no
	// longer in the game's code, or twice; the entry point is nowhere; the mouse
	// numbers are not numbers; the sections end before the file does.
	gone := bytes.Clone(timer)
	gone[mockOff(mLeave)+13] ^= 1
	if _, _, e := strip(gone); e == nil || !strings.Contains(e.Error(), "the way out of the startup code was found 0 times") {
		t.Fatal(e)
	}
	twice := bytes.Clone(timer)
	copy(twice[mockOff(mSpare):], twice[mockOff(mLeave):mockOff(mLeave)+38])
	if _, _, e := strip(twice); e == nil || !strings.Contains(e.Error(), "found 2 times") {
		t.Fatal(e)
	}
	lost := bytes.Clone(timer)
	le.PutUint32(lost[0x40+24+16:], mImage+0x3000)
	if _, _, e := strip(lost); e == nil || !strings.Contains(e.Error(), "the added code points outside the image") {
		t.Fatal(e)
	}
	both := mustAdd(t, stock, payload{Timer: true, Mouse: true, M: defaultMouse})
	numbers := bytes.Clone(both)
	le.PutUint32(numbers[mFileSize+timerMouse.numbers:], 0)
	if _, _, e := strip(numbers); e == nil || !strings.Contains(e.Error(), "the mouse settings in it are not values this patcher writes") {
		t.Fatal(e)
	}
	exit := bytes.Clone(timer)
	le.PutUint32(exit[mFileSize+timerAlone.release+0x48:], 0x70000000)
	if _, e := inspect(exit); e == nil || !strings.Contains(e.Error(), "the call after WinMain does not lead to the runtime's exit") {
		t.Fatal(e)
	}
	filler := bytes.Clone(timer)
	filler[mFileSize+0x900] = 0x90
	if _, e := inspect(filler); e == nil || !strings.Contains(e.Error(), "contents differ from what is written for this executable") {
		t.Fatal(e)
	}
	// Adding to sections that are not recognised adds nothing.
	for _, bad := range [][]byte{gone, lost, numbers, exit, filler, loop} {
		if _, e := withTimer(bad); e == nil {
			t.Fatal("the timer code was added to sections that are not recognised")
		}
		if _, e := withMouse(bad, defaultMouse); e == nil {
			t.Fatal("the mouse code was added to sections that are not recognised")
		}
	}
	// A layout that does not fit is refused before anything is built.
	if _, e := mouseFromNumbers(nil); e == nil {
		t.Fatal("no bytes read as two numbers")
	}
}

func second[T any](_ T, e error) error        { return e }
func third[T, U any](_ T, _ U, e error) error { return e }

// The header keeps two totals, the size of all code and of all initialised
// data, and adding the sections adds to both. A file in which one of them is
// smaller than what the sections account for was not written this way, and is
// not taken for this patcher's work, in either layout. (Before v0.1.17 taking
// the sections out wrapped such a total round, and building them again
// wrapped it back, so that the file was recognised all the same; an
// independent review of v0.1.16 pointed at the subtraction.)
func TestHeaderTotalsSmallerThanWhatWasAdded(t *testing.T) {
	asGame(t)
	core := bare(t, mock{})
	p := mustParse(t, core)
	old, e := addEarlier(core, defaultMouse)
	if e != nil {
		t.Fatal(e)
	}
	files := map[string][]byte{"the layout of v0.1.5 to v0.1.14": old}
	for name, w := range map[string]payload{
		"timer":                {Timer: true},
		"mouse":                {Mouse: true, M: defaultMouse},
		"camera":               {Camera: true},
		"everything, one page": {Timer: true, Mouse: true, Camera: true, M: defaultMouse},
		"everything":           {Timer: true, Mouse: true, Camera: true, Boss: true, M: defaultMouse},
	} {
		files[name] = mustAdd(t, core, w)
	}
	for name, out := range files {
		if _, e := inspect(out); e != nil {
			t.Fatal(name, e)
		}
		for what, off := range map[string]int{"code": p.opt + 4, "initialised data": p.opt + 8} {
			added := u32(out, off) - u32(core, off)
			if added == 0 || added > 0x100000 {
				t.Fatalf("%s: the sections add %#x to the size of %s", name, added, what)
			}
			for _, v := range []uint32{0, 0x10, added - 1} {
				bad := bytes.Clone(out)
				put32(bad, off, v)
				ad, e := inspect(bad)
				if e == nil || e.Error() != "header totals smaller than the added sections" || ad.layout != 0 {
					t.Fatalf("%s: size of %s %#x: %v", name, what, v, e)
				}
				if f := nativeStatus(bad); f.Status == applied || f.Status == ready {
					t.Fatalf("%s: size of %s %#x: the mouse code reads %s", name, what, v, f.Status)
				}
				if f := cameraStatus(bad); f.Status != unsupported {
					t.Fatalf("%s: size of %s %#x: the camera fix reads %s", name, what, v, f.Status)
				}
			}
			// Exactly what was added, on a game whose own total is nothing, is
			// still in order: nothing is taken below zero.
			zero := bytes.Clone(core)
			put32(zero, off, 0)
			if name != "the layout of v0.1.5 to v0.1.14" {
				ad, _ := inspect(out)
				again, e := addSections(zero, ad.w)
				if e != nil || u32(again, off) != added {
					t.Fatalf("%s: on a game with no %s of its own: %v", name, what, e)
				}
				if _, e = inspect(again); e != nil {
					t.Fatalf("%s: %v", name, e)
				}
			}
		}
	}
}
