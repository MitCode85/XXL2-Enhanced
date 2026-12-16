package main

import (
	"bytes"
	"fmt"
)

// Code and data the patcher adds to the game go into sections of its own,
// after the game's last: .xxlcode for code, which the game may read and run
// and not write; .xxldata for what that code keeps, which it may write and not
// run; and, only when a piece of the code holds an address that Windows has to
// fix up, .xxlrel, a copy of the relocation table with the new entries at its
// end. The names are those versions 0.1.5 to 0.1.14 used. The header of both
// known builds has room for three more sections and not for a fourth.
//
// Those versions wrote one layout: 0x200 bytes of code with every piece at a
// fixed place in it (native.go keeps that layout, to recognise it and to take
// it out). The image gives each section a whole page whatever its size, so
// this version uses the page: 0x1000 bytes of code. No address in memory
// changes by that. .xxldata and .xxlrel stay on the pages they had and only
// move in the file, and no section of the game moves at all.
//
// Nothing in the sections has a fixed place. Each piece asks an arena for
// room; the arena gives it the next free bytes on the alignment asked for and
// refuses when the section is full. The pieces are asked for in one order, so
// a game with the same things added is the same file whatever was installed
// first, and what a file holds can be checked by building it again.
const (
	codeSection = ".xxlcode"
	dataSection = ".xxldata"
	relSection  = ".xxlrel"

	codeRoom = 0x1000 // .xxlcode: one page of the image, all of it in the file
	dataRoom = 0x1000 // .xxldata: one page of the image, zero when the game starts
	dataFile = 0x200  // how much of .xxldata is in the file; the rest is not stored

	// .xxlcode begins with this, and two bytes that say what the section holds.
	layoutMark = "XXL2_CODE_002\x00"
	headSize   = len(layoutMark) + 2

	holdsTimer  = 1 // bits of those two bytes
	holdsMouse  = 2
	holdsCamera = 4
)

// payload is what the sections are to hold.
type payload struct {
	Timer  bool          // the timer request and its release: the engine timing fix
	Mouse  bool          // mouse look, cursor capture and wheel zoom
	Camera bool          // the camera fix
	M      mouseSettings // the two numbers the mouse code reads; only with Mouse
}

// arena hands out the room of one section.
type arena struct {
	name   string // of the section, for messages
	rva    uint32 // where the section is in memory
	room   int    // how many bytes it has
	used   int
	pieces []piece
}

type piece struct {
	name     string
	at, size int // within the section
}

// take reserves size bytes on a multiple of align (a power of two) and returns
// their address in memory. It never gives the same byte twice and never one
// outside the section.
func (a *arena) take(name string, size, align int) (uint32, error) {
	if size <= 0 || align <= 0 || align&(align-1) != 0 {
		return 0, fmt.Errorf("invalid request for room in %s (%s: %d bytes, aligned to %d)", a.name, name, size, align)
	}
	at := (a.used + align - 1) &^ (align - 1)
	if at > a.room || size > a.room-at {
		return 0, fmt.Errorf("%s is full: %s needs %d bytes and %d are free", a.name, name, size, max(0, a.room-at))
	}
	a.pieces = append(a.pieces, piece{name, at, size})
	a.used = at + size
	return a.rva + uint32(at), nil
}

// plan is where everything goes for one payload: an address in memory,
// relative to the image base, for every piece that is in, and 0 for the rest.
type plan struct {
	code, data arena
	head       uint32

	request, release, names, timerState uint32

	gate, look, capture, zoom, numbers, mouseState uint32

	camera, cameraState uint32
}

// layout places the pieces of a payload in sections that begin at code.
func layout(code uint32, w payload) (plan, error) { return layoutIn(code, w, codeRoom, dataRoom) }

// layoutIn does so for sections of a given size. The order here is the order
// in the file.
func layoutIn(code uint32, w payload, codeRoom, dataRoom int) (plan, error) {
	pl := plan{
		code: arena{name: codeSection, rva: code, room: codeRoom},
		data: arena{name: dataSection, rva: code + alignUp(uint32(codeRoom), 0x1000), room: dataRoom},
	}
	var err error
	take := func(a *arena, name string, size, align int) uint32 {
		if err != nil {
			return 0
		}
		var at uint32
		at, err = a.take(name, size, align)
		return at
	}
	pl.head = take(&pl.code, "layout mark", headSize, 1)
	if w.Timer {
		pl.request = take(&pl.code, "timer request", requestSize, 16)
		pl.release = take(&pl.code, "timer release", releaseSize, 16)
		pl.names = take(&pl.code, "timer names", len(timerNames), 4)
		pl.timerState = take(&pl.data, "timer state", 4, 4)
	}
	if w.Mouse {
		pl.gate = take(&pl.code, "mouse gate", len(gateCode), 16)
		pl.look = take(&pl.code, "mouse look", len(lookCode), 16)
		pl.capture = take(&pl.code, "cursor capture", len(captureCode), 16)
		pl.zoom = take(&pl.code, "wheel zoom", len(zoomCode), 16)
		pl.numbers = take(&pl.code, "mouse numbers", 8, 4)
		pl.mouseState = take(&pl.data, "capture state", 4, 4)
	}
	if w.Camera {
		pl.camera = take(&pl.code, "camera code", cameraSize, 16)
		pl.cameraState = take(&pl.data, "camera state", cameraStateSize, 16)
	}
	return pl, err
}

// extendable reports where sections can be added to an image: the file offset
// of the first free section header, and the address the first new section
// gets. The new sections go where the image ends, which the loader requires to
// be the end of the last section; that section must be the relocation table,
// at the end of the file, so that the table can be put back where it was.
func (p *peImage) extendable() (hdr int, at uint32, e error) {
	o, n := p.opt, len(p.sections)
	if p.base != 0x400000 || p.dirs < 6 || p.certOff != 0 || p.certSize != 0 || p.optSize != 224 || u32(p.b, o+32) != 0x1000 || u32(p.b, o+36) != 0x200 {
		return 0, 0, fmt.Errorf("unexpected native PE layout")
	}
	sh := o + p.optSize + n*40
	if sh+120 > p.headerEnd || !bytes.Equal(p.b[sh:sh+120], make([]byte, 120)) {
		return 0, 0, fmt.Errorf("no section header space")
	}
	last := p.sections[n-1]
	if last.name != ".reloc" || last.raw+last.size != len(p.b) {
		return 0, 0, fmt.Errorf("unexpected overlay")
	}
	end := u32(p.b, o+56)
	if end != alignUp(uint32(last.rva)+uint32(last.vsize), 0x1000) || u32(p.b, o+136) != uint32(last.rva) {
		return 0, 0, fmt.Errorf("unexpected image size or relocation directory")
	}
	return sh, end, nil
}

type newSection struct {
	name              string
	rva, vsize, flags uint32
	data              []byte
}

// appendSections writes the headers at hdr and the contents at the end of the
// file, each padded to the file alignment.
func appendSections(out []byte, hdr int, secs []newSection) []byte {
	for i, s := range secs {
		at := hdr + 40*i
		size := alignUp(uint32(len(s.data)), 0x200)
		copy(out[at:at+8], s.name)
		put32(out, at+8, s.vsize)
		put32(out, at+12, s.rva)
		put32(out, at+16, size)
		put32(out, at+20, uint32(len(out)))
		put32(out, at+36, s.flags)
		out = append(out, s.data...)
		out = append(out, make([]byte, int(size)-len(s.data))...)
	}
	return out
}

// redirect makes a direct call or jump lead somewhere else. at is the address
// of its four-byte displacement, which must lead to old now.
func redirect(p *peImage, out []byte, at, old, to uint32) error {
	off, e := p.off(int(at), 4)
	if e != nil || at+4+u32(p.b, off) != old {
		return fmt.Errorf("the instruction at %X does not lead where it is expected to", at-1)
	}
	put32(out, off, to-(at+4))
	return nil
}

// inject writes the sections for a payload into an image that has none. It
// checks again every byte it replaces in the game's own code.
func inject(core []byte, w payload) ([]byte, error) {
	if !w.Timer && !w.Mouse && !w.Camera {
		return nil, fmt.Errorf("nothing to add")
	}
	if w.Mouse && !w.M.valid() {
		return nil, fmt.Errorf("mouse settings out of range")
	}
	if !w.Mouse {
		w.M = mouseSettings{}
	}
	p, e := parsePE(core)
	if e != nil {
		return nil, e
	}
	hdr, code, e := p.extendable()
	if e != nil {
		return nil, e
	}
	pl, e := layout(code, w)
	if e != nil {
		return nil, e
	}
	o, n := p.opt, len(p.sections)
	out := bytes.Clone(core)
	blob := bytes.Repeat([]byte{0xcc}, codeRoom)
	put := func(at uint32, x []byte) { copy(blob[at-code:], x) }
	head := []byte(layoutMark)
	var bits uint16
	if w.Timer {
		bits |= holdsTimer
	}
	if w.Mouse {
		bits |= holdsMouse
	}
	if w.Camera {
		bits |= holdsCamera
	}
	put(pl.head, append(head, byte(bits), byte(bits>>8)))

	if w.Timer {
		s, e := p.timerSites()
		if e != nil {
			return nil, e
		}
		t := timerPlaces{pl.request, pl.release, pl.names, pl.timerState, s.getModule, s.getProc, s.main, s.exit}
		put(pl.request, timerRequest(t))
		put(pl.release, timerRelease(t))
		put(pl.names, []byte(timerNames))
		if e = redirect(p, out, s.jump, s.main, pl.request); e != nil {
			return nil, e
		}
		if e = redirect(p, out, s.call, s.exit, pl.release); e != nil {
			return nil, e
		}
	}

	// The mouse code and the camera code are in the same routines of the
	// game, and both go by where those are.
	var l nativeLayout
	if w.Mouse || w.Camera {
		if l, e = resolveNative(p); e != nil {
			return nil, e
		}
	}
	if w.Camera {
		c, e := resolveCamera(p)
		if e != nil {
			return nil, e
		}
		if c.root != l.menu {
			return nil, fmt.Errorf("the camera routines and the mouse routine do not read the same game state")
		}
		put(pl.camera, cameraCode(pl.camera, pl.cameraState, c, l))
		if e = cameraDetours(p, out, c, pl.camera); e != nil {
			return nil, e
		}
	}

	var rel []byte
	if w.Mouse {
		at := mousePlaces{pl.gate, pl.look, pl.capture, pl.zoom, pl.numbers, pl.numbers + 4, pl.mouseState, 0}
		if w.Camera {
			at.yaw = pl.camera + offCameraYaw
		}
		stubs, fixups := mouseCode(p.base, at, l)
		for i, where := range []uint32{pl.gate, pl.look, pl.capture, pl.zoom} {
			put(where, stubs[i])
		}
		put(pl.numbers, mouseNumbers(w.M))
		if e = detour(p, out, l, at); e != nil {
			return nil, e
		}
		ro, e := p.off(int(u32(core, o+136)), int(u32(core, o+140)))
		if e != nil {
			return nil, e
		}
		if rel, e = nativeRelocs(core[ro:ro+int(u32(core, o+140))], l.mouseSite+offSignMask, fixups); e != nil {
			return nil, e
		}
	}

	data := code + alignUp(codeRoom, 0x1000)
	secs := []newSection{{codeSection, code, codeRoom, 0x60000020, blob}, {dataSection, data, dataRoom, 0xc0000040, make([]byte, dataFile)}}
	end := data + alignUp(dataRoom, 0x1000)
	if rel != nil {
		secs = append(secs, newSection{relSection, end, uint32(len(rel)), 0x42000040, rel})
		put32(out, o+136, end)
		put32(out, o+140, uint32(len(rel)))
		put32(out, o+8, u32(out, o+8)+alignUp(uint32(len(rel)), 0x200))
		end = alignUp(end+uint32(len(rel)), 0x1000)
	}
	out = appendSections(out, hdr, secs)
	put16(out, o-24+6, uint16(n+len(secs)))
	put32(out, o+4, u32(out, o+4)+codeRoom)
	put32(out, o+8, u32(out, o+8)+dataFile)
	put32(out, o+56, end)
	put32(out, o+64, 0)
	if _, e = parsePE(out); e != nil {
		return nil, e
	}
	return out, nil
}

// addedSections finds the sections the patcher adds: the index of .xxlcode
// and how many there are. Without any, count is 0. An image that has one of
// the three names anywhere else, or in another order, is an error.
func addedSections(p *peImage) (first, count int, e error) {
	names := []string{codeSection, dataSection, relSection}
	n, ours := len(p.sections), 0
	for _, s := range p.sections {
		if s.name == codeSection || s.name == dataSection || s.name == relSection {
			ours++
		}
	}
	if ours == 0 {
		return 0, 0, nil
	}
	for count = 2; count <= 3; count++ {
		if ours != count || n <= count {
			continue
		}
		ok := true
		for i := 0; i < count; i++ {
			ok = ok && p.sections[n-count+i].name == names[i]
		}
		if ok {
			return n - count, count, nil
		}
	}
	return 0, 0, fmt.Errorf("sections of XXL 2 Enhanced are in the executable, but not as any version adds them")
}

// branchTarget reads where the direct call or jump whose displacement is at
// off in a section's bytes leads; rva is the address of that displacement.
func branchTarget(sec []byte, off int, rva uint32) uint32 { return rva + 4 + u32(sec, off) }

// strip reverses inject: it puts the redirected and displaced instructions
// back, removes the sections and restores the header, leaving the image as it
// was before apart from the PE checksum field, which inject clears. It reads
// what the sections hold from the first sixteen bytes of .xxlcode and from the
// mouse numbers. It checks only what it needs in order not to read out of
// bounds: whether the sections are genuine is decided by inspect, which builds
// them again from the result and compares.
func strip(b []byte) ([]byte, payload, error) {
	var w payload
	p, e := parsePE(b)
	if e != nil {
		return nil, w, e
	}
	first, count, e := addedSections(p)
	if e != nil || count == 0 || p.dirs < 6 {
		return nil, w, fmt.Errorf("no sections of this version's layout")
	}
	code := p.sections[first]
	if code.size != codeRoom || code.raw+codeRoom > len(b) {
		return nil, w, fmt.Errorf("code section of another size")
	}
	blob := b[code.raw : code.raw+codeRoom]
	if string(blob[:len(layoutMark)]) != layoutMark {
		return nil, w, fmt.Errorf("code section without this version's mark")
	}
	bits := u16(blob, len(layoutMark))
	if bits == 0 || bits&^(holdsTimer|holdsMouse|holdsCamera) != 0 {
		return nil, w, fmt.Errorf("code section holds something this version does not know")
	}
	w.Timer, w.Mouse, w.Camera = bits&holdsTimer != 0, bits&holdsMouse != 0, bits&holdsCamera != 0
	if w.Mouse != (count == 3) {
		return nil, w, fmt.Errorf("unexpected number of sections")
	}
	pl, e := layout(uint32(code.rva), w)
	if e != nil {
		return nil, w, e
	}
	in := func(rva uint32) int { return int(rva) - code.rva }
	out := bytes.Clone(b[:code.raw])
	restore := func(site uint32, old []byte) error {
		off, e := p.off(int(site), len(old))
		if e != nil || off+len(old) > len(out) {
			return fmt.Errorf("the added code points outside the image")
		}
		copy(out[off:], old)
		return nil
	}

	if w.Timer {
		// Each of the two pieces ends by going where the instruction that now
		// leads to it went before.
		entry := u32(b, p.opt+16)
		main := branchTarget(blob, in(pl.request)+offRequestJmp+1, pl.request+offRequestJmp+1)
		exit := branchTarget(blob, in(pl.release)+offReleaseJmp+1, pl.release+offReleaseJmp+1)
		hits := p.find(compileSig(sigLeave))
		if len(hits) != 1 {
			return nil, w, fmt.Errorf("the way out of the startup code was found %d times", len(hits))
		}
		call := hits[0] + offLeaveExit
		if e = restore(entry+offEntryJmp, b32(main-(entry+offEntryJmp+4))); e != nil {
			return nil, w, e
		}
		if e = restore(call, b32(exit-(call+4))); e != nil {
			return nil, w, e
		}
	}

	if w.Mouse {
		if w.M, e = mouseFromNumbers(blob[in(pl.numbers):]); e != nil {
			return nil, w, e
		}
		// Each stub ends by jumping back to just after its hook; that is where
		// the hooks are. The sign-mask operand is still in the stub's copy of
		// the displaced instruction.
		back := func(stub uint32, jmp, displaced int) uint32 {
			return branchTarget(blob, in(stub)+jmp+1, stub+uint32(jmp)+1) - uint32(displaced)
		}
		mask := blob[in(pl.look)+offLookMask : in(pl.look)+offLookMask+4]
		for _, x := range []struct {
			site uint32
			old  []byte
		}{
			{back(pl.look, offLookBack, len(mouseDisplaced)+4), append(bytes.Clone(mouseDisplaced), mask...)},
			{back(pl.capture, offCaptureBack, len(captureDisplaced)), captureDisplaced},
			{back(pl.zoom, offZoomBack, len(zoomDisplaced)), zoomDisplaced},
		} {
			if e = restore(x.site, x.old); e != nil {
				return nil, w, e
			}
		}
	}

	if w.Camera {
		sites, old, e := cameraDisplaced(blob[in(pl.camera):in(pl.camera)+cameraSize], pl.camera)
		if e != nil {
			return nil, w, e
		}
		for i := range sites {
			if e = restore(sites[i], old[i]); e != nil {
				return nil, w, e
			}
		}
	}

	o := p.opt
	sh := code.hdr
	copy(out[sh:sh+40*count], make([]byte, 40*count))
	put16(out, o-24+6, uint16(len(p.sections)-count))
	put32(out, o+4, u32(b, o+4)-codeRoom)
	put32(out, o+8, u32(b, o+8)-dataFile)
	put32(out, o+56, uint32(code.rva))
	if count == 3 {
		// The new relocation table is the old one followed by blocks for the
		// page of the added code; the first such block marks where the old
		// one ended.
		old, size, e := oldRelocs(p, first, uint32(code.rva))
		if e != nil {
			return nil, w, e
		}
		put32(out, o+8, u32(out, o+8)-uint32(p.sections[first+2].size))
		put32(out, o+136, old)
		put32(out, o+140, size)
	}
	return out, w, nil
}

// oldRelocs finds the relocation table as it was before sections were added
// after it: the section before the first added one, and as much of the present
// table as comes before the first block for an address in the added code.
func oldRelocs(p *peImage, first int, code uint32) (rva, size uint32, e error) {
	o := p.opt
	n := int(u32(p.b, o+140))
	dir, e := p.off(int(u32(p.b, o+136)), n)
	if e != nil || first == 0 {
		return 0, 0, fmt.Errorf("invalid relocation directory")
	}
	table := p.b[dir : dir+n]
	for pos := 0; pos < len(table); {
		if !span(table, pos, 8) {
			return 0, 0, fmt.Errorf("truncated reloc block")
		}
		if u32(table, pos) >= code {
			return uint32(p.sections[first-1].rva), uint32(pos), nil
		}
		size := int(u32(table, pos+4))
		if size < 8 || !span(table, pos, size) {
			return 0, 0, fmt.Errorf("invalid reloc block")
		}
		pos += size
	}
	return 0, 0, fmt.Errorf("cannot find the original relocation table")
}

// addSections installs a payload in an image without sections and proves that
// the result can be taken out again to give the starting image and the same
// payload.
func addSections(core []byte, w payload) ([]byte, error) {
	p, e := parsePE(core)
	if e != nil {
		return nil, e
	}
	out, e := inject(core, w)
	if e != nil {
		return nil, e
	}
	if !w.Mouse {
		w.M = mouseSettings{}
	}
	want := bytes.Clone(core)
	put32(want, p.opt+64, 0)
	if back, got, e := strip(out); e != nil || got != w || !bytes.Equal(back, want) {
		return nil, fmt.Errorf("the added sections could not be taken out again cleanly")
	}
	return out, nil
}

// added is what an image says about the sections the patcher adds.
type added struct {
	layout  int     // 0: none. 1: as versions 0.1.5 to 0.1.14 wrote them. 2: as this version does.
	w       payload // what they hold
	core    []byte  // the image with them taken out; nil when there are none
	numbers int     // file offset of the two mouse numbers, with Mouse
	state   uint32  // address of the timer's state byte relative to the image base, with Timer
	used    int     // bytes of .xxlcode in use
}

// without is the image with the sections taken out.
func (ad added) without(b []byte) []byte {
	if ad.layout == 0 {
		return b
	}
	return ad.core
}

// inspect reads the sections the patcher adds and accepts them only if they
// are, byte for byte, what is written for the image without them and for what
// they claim to hold: by this version, or in the one layout earlier versions
// had. The mouse numbers are the one part that is not fixed; they are read,
// checked on their own and built in again.
func inspect(b []byte) (added, error) {
	p, e := parsePE(b)
	if e != nil {
		return added{}, e
	}
	first, count, e := addedSections(p)
	if e != nil || count == 0 {
		return added{}, e
	}
	code := p.sections[first]
	if count == 3 && code.size == earlierCodeRoom {
		core, e := stripEarlier(b)
		if e != nil {
			return added{}, e
		}
		m, e := mouseFromNumbers(b[code.raw+offMouseRotation:])
		if e != nil {
			return added{}, e
		}
		if again, e := addEarlier(core, m); e != nil || !bytes.Equal(again, b) {
			return added{}, differs(e)
		}
		return added{layout: 1, w: payload{Mouse: true, M: m}, core: core, numbers: code.raw + offMouseRotation, used: earlierCodeRoom}, nil
	}
	core, w, e := strip(b)
	if e != nil {
		return added{}, e
	}
	if again, e := addSections(core, w); e != nil || !bytes.Equal(again, b) {
		return added{}, differs(e)
	}
	pl, _ := layout(uint32(code.rva), w) // strip has laid it out already
	ad := added{layout: 2, w: w, core: core, state: pl.timerState, used: pl.code.used}
	if w.Mouse {
		ad.numbers = code.raw + int(pl.numbers) - code.rva
	}
	return ad, nil
}

func differs(e error) error {
	if e != nil {
		return e
	}
	return fmt.Errorf("contents differ from what is written for this executable")
}

// withTimer returns the image with the timer request and its release in the
// added sections, beside whatever the sections held; withCamera and withMouse
// the same for the camera code and the mouse code. Sections in the earlier
// layout come out in this version's.
func withTimer(b []byte) ([]byte, error) {
	ad, e := inspect(b)
	if e != nil {
		return nil, e
	}
	ad.w.Timer = true
	return addSections(ad.without(b), ad.w)
}

func withCamera(b []byte) ([]byte, error) {
	ad, e := inspect(b)
	if e != nil {
		return nil, e
	}
	ad.w.Camera = true
	return addSections(ad.without(b), ad.w)
}

func withMouse(b []byte, m mouseSettings) ([]byte, error) {
	ad, e := inspect(b)
	if e != nil {
		return nil, e
	}
	ad.w.Mouse, ad.w.M = true, m
	return addSections(ad.without(b), ad.w)
}
