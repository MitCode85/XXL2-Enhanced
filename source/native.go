package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

const nativeName = "Modern controls: mouse look and wheel zoom"

// Everything the injected code needs to know about the game: three hook sites,
// one function to call and six data addresses. All ten are found by signature
// (resolveNative); nothing is tied to one build or to a whole-file hash.
type nativeLayout struct {
	mouseSite, captureSite, zoomSite, toggle, menu, dx, fullCircle, signMask, wheelUp, wheelDown uint32
}

// Signatures, as in the keyboard fix: hex bytes, ?? for an address operand that
// differs between builds. Each must match exactly once in executable code.
const (
	// Camera rotation, at the mouse hook: load the stick/key input, negate it, test
	// for zero, then read the game-state root. Captures signMask and menu.
	sigMouse = "F3 0F 10 00 0F 57 05 ?? ?? ?? ?? 0F 2E 05 ?? ?? ?? ?? F3 0F 11 44 24 08 9F F6 C4 44 0F 8B D5 00 00 00 A1 ?? ?? ?? ?? 8B 88 80 00 00 00 8B 01 8B 80 DC 00 00 00 FF D0"
	// Same function, where the mouse path rejoins it: load 360.0, clamp and store
	// the angular velocity, then the wrap-around loop. Captures fullCircle.
	sigReentry = "F3 0F 10 05 ?? ?? ?? ?? F3 0F 5D D9 F3 0F 11 9E 94 00 00 00 F3 0F 59 5C 24 0C 0F 2F D3 76 0C 0F 1F 00 F3 0F 58 D8 0F 2F D3 77 F7"
	// Same function, the zoom step: scale by frame time, store, take the magnitude.
	sigZoom = "F3 0F 59 C5 F3 0F 11 44 24 0C 81 64 24 0C FF FF FF 7F 0F 2F CA 76 1E"
	// Start of the input manager's mouse-position update, where capture is enforced.
	sigCapture = "55 8B EC 83 EC 10 53 56 8B F1 57 8B 7D 08 80 BE A3 00 00 00 00 74 5E A1 ?? ?? ?? ?? 85 C0 74 06 FF D0 84 C0 74 4F 8D 45 F4 B3 01 50 FF 15 ?? ?? ?? ??"
	// Start of the engine's own set-cursor-capture routine, which the stub calls.
	sigToggle = "55 8B EC 8A 45 08 83 EC 10 56 8B F1 38 86 A3 00 00 00 0F 84 0C 02 00 00 88 86 A3 00 00 00 84 C0 0F 84 AA 01 00 00 8D 45 F0 50 FF 15 ?? ?? ?? ??"
	// Key-state update: store the wheel-up flags, then test the wheel delta for
	// wheel-down. Captures both flag bytes.
	sigWheel = "88 0D ?? ?? ?? ?? 83 BF 9C 00 00 00 00 8A 4B 64 A0 ?? ?? ?? ?? 0F 9C C2 24 E6 80 E1 01"
)

// Offsets within the matched code. The first group is relative to the mouse hook.
const (
	offSignMask   = 0x07  // operand of the negate
	offMenu       = 0x23  // operand of the game-state read
	offSignMask2  = 0x41  // the same constant, read again further down
	offReentrySig = 0x9b  // where sigReentry must match
	offFullCircle = 0x9f  // operand of the 360.0 load
	offReentry    = 0xb5  // where the mouse path rejoins the original code
	offMouseStill = 0xf7  // where the game goes on when the mouse has not moved: where its own jump at 0x1c leads
	offFarCall1   = 0xec  // displacement of the call that applies the rotation
	offFarCall2   = 0x10c // and of the call that fetches the zoom input
	offZoomSig    = 0x18d // where sigZoom must match
	offZoom       = 0x197 // the zoom hook
	cameraSpan    = 0x215 // mouse hook to the end of the function

	offCaptureDX = 0xc2  // operand of the horizontal mouse-delta store
	captureSpan  = 0x173 // the whole function

	offToggleDX = 0x8f  // the same delta, written by the capture routine
	toggleSpan  = 0x22b // the whole function

	offWheelUp   = 0x02
	offWheelDown = 0x11
	offWheelRead = -0x5e // an earlier read of the wheel-up flags
	wheelSlot    = 12    // key-state records are twelve bytes apart

	calleeSpan = 0x40 // how much of each routine behind those two calls is pinned
)

// What the two constants the stubs use must hold.
const (
	fullCircleBits = 0x43b40000 // 360.0
	signMaskBits   = 0x80000000 // in each of the four lanes
)

// The signatures find the code; nativeRecipe pins the rest of what the stubs rely
// on (register use after each hook, both RET 4 exits of the capture routine). It
// is the SHA-256 of each function with every relocated operand, and the two
// far-call displacements, zeroed, followed by the positions of those relocated
// operands: in effect a signature as long as the function. Because the two call
// displacements are not part of it, the start of each routine they lead to is
// pinned the same way (rotate, input). The GOG and Steam builds give the same
// five values, because their code differs only in those addresses.
type nativeRecipe struct{ camera, capture, toggle, rotate, input string }

var gameRecipe = nativeRecipe{
	camera:  "7219d2c2454989dfc48dcaea18ec172ccc376cb9d576f09027ffd3af281174a2",
	capture: "5c957cc996cd64e116b1f1c13b7d51935583887b13cc7ab034d5317c359046bc",
	toggle:  "57befa2640da8252c9e0b6e57603499816dfebd5bd88f7d9b59d996ffb0b753b",
	rotate:  "8e08361d344d3b0430087139a26ac13a501be851a58f8969a2fc952e090165f3",
	input:   "ba4c843c12068f8023da2337f1e621c3cceb68e20a36eb560d5b1e62c714d069",
}

// recipe is what resolveNative checks against; tests point it at a synthetic image.
var recipe = gameRecipe

type signature struct {
	b      []byte
	fixed  []bool
	key    []byte // longest run of fixed bytes, used to find candidates quickly
	keyOff int
}

func compileSig(s string) signature {
	var g signature
	for _, x := range strings.Fields(s) {
		if x == "??" {
			g.b, g.fixed = append(g.b, 0), append(g.fixed, false)
		} else {
			g.b, g.fixed = append(g.b, hexbytes(x)[0]), append(g.fixed, true)
		}
	}
	for i := 0; i < len(g.b); {
		j := i
		for j < len(g.b) && g.fixed[j] {
			j++
		}
		if j-i > len(g.key) {
			g.key, g.keyOff = g.b[i:j], i
		}
		i = j + 1
	}
	return g
}
func (g signature) matches(b []byte) bool {
	if len(b) < len(g.b) {
		return false
	}
	for i, v := range g.b {
		if g.fixed[i] && b[i] != v {
			return false
		}
	}
	return true
}

// find returns the RVA of every match in executable sections.
func (p *peImage) find(g signature) []uint32 {
	var hits []uint32
	for _, s := range p.sections {
		if !s.exec {
			continue
		}
		b := p.b[s.raw : s.raw+s.size]
		for at := 0; ; at++ {
			k := bytes.Index(b[at:], g.key)
			if k < 0 {
				break
			}
			at += k
			if start := at - g.keyOff; start >= 0 && g.matches(b[start:]) {
				hits = append(hits, uint32(s.rva+start))
			}
		}
	}
	return hits
}
func (p *peImage) matchAt(g signature, rva uint32) bool {
	off, e := p.off(int(rva), len(g.b))
	return e == nil && g.matches(p.b[off:])
}

// relocations lists, in ascending order, every address that carries a 32-bit base
// relocation. A relocated operand is an absolute address by construction, which
// is what tells an address apart from a constant that happens to look like one.
func (p *peImage) relocations() ([]uint32, error) {
	out, _, e := p.relocEntries()
	return out, e
}

// relocEntries reads the base relocation table: the addresses of the 32-bit
// fixups (type 3, the only kind a PE32 image normally has), sorted, and those
// of entries of any other type but 0, which is padding.
func (p *peImage) relocEntries() (out, other []uint32, e error) {
	if p.dirs < 6 {
		return nil, nil, fmt.Errorf("no relocation directory")
	}
	n := int(u32(p.b, p.opt+140))
	off, e := p.off(int(u32(p.b, p.opt+136)), n)
	if e != nil || n == 0 {
		return nil, nil, fmt.Errorf("invalid relocation directory")
	}
	t := p.b[off : off+n]
	for pos := 0; pos < len(t); {
		if !span(t, pos, 8) {
			return nil, nil, fmt.Errorf("truncated reloc block")
		}
		page, size := u32(t, pos), int(u32(t, pos+4))
		if size < 8 || size%4 != 0 || !span(t, pos, size) {
			return nil, nil, fmt.Errorf("invalid reloc block")
		}
		for i := pos + 8; i < pos+size; i += 2 {
			switch v := u16(t, i); v >> 12 {
			case 3:
				out = append(out, page+uint32(v&0xfff))
			case 0:
			default:
				other = append(other, page+uint32(v&0xfff))
			}
		}
		pos += size
	}
	slices.Sort(out)
	return out, other, nil
}

// sectionFlags returns the characteristics of the section whose memory range
// holds rva. Data the stubs touch can lie beyond a section's raw data (.bss), so
// this uses the virtual size, not the file size.
func (p *peImage) sectionFlags(rva uint32) (uint32, bool) {
	for i := range p.sections {
		s := p.opt + p.optSize + i*40
		start, size := u32(p.b, s+12), max(u32(p.b, s+8), u32(p.b, s+16))
		if rva >= start && rva-start < size {
			return u32(p.b, s+36), true
		}
	}
	return 0, false
}

type resolver struct {
	p      *peImage
	relocs []uint32
	err    error
}

func (r *resolver) fail(format string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format, a...)
	}
}

// unique finds a signature that must occur exactly once.
func (r *resolver) unique(what, sig string) uint32 {
	if r.err != nil {
		return 0
	}
	hits := r.p.find(compileSig(sig))
	if len(hits) != 1 {
		r.fail("%s signature found %d times", what, len(hits))
		return 0
	}
	return hits[0]
}
func (r *resolver) relocated(rva uint32) bool {
	i := sort.Search(len(r.relocs), func(i int) bool { return r.relocs[i] >= rva })
	return i < len(r.relocs) && r.relocs[i] == rva
}

// address reads a 32-bit absolute operand and returns it as an RVA. The operand
// must be relocated and must point into a section of the expected kind.
func (r *resolver) address(what string, rva uint32, writable bool) uint32 {
	if r.err != nil {
		return 0
	}
	off, e := r.p.off(int(rva), 4)
	if e != nil || !r.relocated(rva) {
		r.fail("%s: operand is not a relocated address", what)
		return 0
	}
	v := u32(r.p.b, off)
	if v < r.p.base {
		r.fail("%s: address below the image", what)
		return 0
	}
	flags, ok := r.p.sectionFlags(v - r.p.base)
	if !ok || flags&0x20000000 != 0 || (flags&0x80000000 != 0) != writable {
		r.fail("%s: address is not in the expected kind of section", what)
		return 0
	}
	return v - r.p.base
}

// sum hashes n bytes of code at rva with address operands masked out, followed
// by where those operands are. Without the positions, an operand whose relocation
// had been removed and whose bytes were zero would hash the same as a relocated one.
func (r *resolver) sum(rva uint32, n int, displacements ...int) string {
	off, e := r.p.off(int(rva), n)
	if e != nil {
		return ""
	}
	b := bytes.Clone(r.p.b[off : off+n])
	first := sort.Search(len(r.relocs), func(i int) bool { return uint64(r.relocs[i])+3 >= uint64(rva) })
	for _, x := range r.relocs[first:] {
		at := int64(x) - int64(rva)
		if at >= int64(n) {
			break
		}
		for k := at; k < at+4; k++ {
			if k >= 0 && k < int64(n) {
				b[k] = 0
			}
		}
		b = append(b, b32(uint32(at))...)
	}
	for _, d := range displacements {
		copy(b[d:d+4], []byte{0, 0, 0, 0})
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (r *resolver) pinned(what string, got, want string) {
	if r.err == nil && got != want {
		r.fail("%s code differs from the known builds", what)
	}
}

// constant requires initialised data at rva to hold the given 32-bit values.
func (r *resolver) constant(what string, rva uint32, want ...uint32) {
	if r.err != nil {
		return
	}
	off, e := r.p.off(int(rva), 4*len(want))
	if e != nil {
		r.fail("%s: not initialised data", what)
		return
	}
	for i, w := range want {
		if u32(r.p.b, off+4*i) != w {
			r.fail("%s: unexpected value", what)
			return
		}
	}
}

// callee follows a call whose displacement is masked out of the function's hash
// and requires the routine it reaches to start like the known one.
func (r *resolver) callee(what string, site uint32, want string) {
	if r.err != nil {
		return
	}
	off, e := r.p.off(int(site), 4)
	if e != nil || r.sum(site+4+u32(r.p.b, off), calleeSpan) != want {
		r.fail("camera code calls something other than the known %s routine", what)
	}
}

// resolveNative finds the hook sites and addresses in an image that does not yet
// carry the native patch. Any missing, repeated or inconsistent match is an error.
func resolveNative(p *peImage) (nativeLayout, error) {
	var l nativeLayout
	relocs, e := p.relocations()
	if e != nil {
		return l, e
	}
	r := &resolver{p: p, relocs: relocs}

	m := r.unique("mouse-look", sigMouse)
	if r.err == nil && (!p.matchAt(compileSig(sigReentry), m+offReentrySig) || !p.matchAt(compileSig(sigZoom), m+offZoomSig)) {
		r.fail("camera code after the mouse hook does not match")
	}
	l.mouseSite, l.zoomSite = m, m+offZoom
	l.signMask = r.address("sign mask", m+offSignMask, false)
	l.menu = r.address("game state", m+offMenu, true)
	l.fullCircle = r.address("full circle", m+offFullCircle, false)
	if r.err == nil && r.address("sign mask", m+offSignMask2, false) != l.signMask {
		r.fail("camera code reads two different sign masks")
	}
	r.constant("sign mask", l.signMask, signMaskBits, signMaskBits, signMaskBits, signMaskBits)
	r.constant("full circle", l.fullCircle, fullCircleBits)
	r.pinned("camera", r.sum(m, cameraSpan, offFarCall1, offFarCall2), recipe.camera)
	r.callee("rotation", m+offFarCall1, recipe.rotate)
	r.callee("zoom-input", m+offFarCall2, recipe.input)

	c := r.unique("cursor-capture", sigCapture)
	l.captureSite = c
	l.dx = r.address("mouse delta", c+offCaptureDX, true)
	r.pinned("mouse-update", r.sum(c, captureSpan), recipe.capture)

	t := r.unique("capture-routine", sigToggle)
	l.toggle = t
	if r.err == nil && r.address("mouse delta", t+offToggleDX, true) != l.dx {
		r.fail("capture routine and mouse update disagree on the mouse delta")
	}
	// The pinned bytes include both exits, each a RET 4: the stub relies on the
	// routine removing its one argument.
	r.pinned("capture-routine", r.sum(t, toggleSpan), recipe.toggle)

	w := r.unique("wheel", sigWheel)
	l.wheelUp = r.address("wheel-up flags", w+offWheelUp, true)
	l.wheelDown = r.address("wheel-down flags", w+offWheelDown, true)
	if r.err == nil && (l.wheelDown-l.wheelUp != wheelSlot || r.address("wheel-up flags", uint32(int(w)+offWheelRead), true) != l.wheelUp) {
		r.fail("wheel flag addresses are inconsistent")
	}
	return l, r.err
}

// The mouse code: four stubs, as in the three successful debugger experiments
// they came from, and the two numbers the player sets. The bytes are the same
// in every layout; what differs is where each piece is, and so the addresses
// written into it.
var (
	// Mouse input: gate on the capture state, and keep the game's own input path otherwise.
	gateCode = hexbytes("9C 80 3D 00 00 00 00 01 75 06 9D E9 00 00 00 00 9D E9 00 00 00 00")
	lookCode = hexbytes("F7 05 00 00 00 00 FF FF FF 7F 74 26 F3 0F 10 1D 00 00 00 00 F3 0F 59 1D 00 00 00 00 0F 57 D2 F3 0F 10 05 00 00 00 00 89 BE 94 00 00 00 E9 00 00 00 00 F3 0F 10 00 0F 57 05 00 00 00 00 E9 00 00 00 00")
	// The same menu chain and capture toggle as the tested AutoMenu script. The
	// guard is zero until the first input update. Flags, general registers and
	// the x87/MMX/SSE state are kept across the engine's own call.
	captureCode = hexbytes("9C 60 31 D2 A1 00 00 00 00 85 C0 74 17 8B 40 44 85 C0 74 10 8B 40 04 85 C0 74 09 8B 40 30 85 C0 75 02 B2 01 88 15 00 00 00 00 38 91 A3 00 00 00 74 1B 89 E3 81 EC 10 02 00 00 83 E4 F0 0F AE 04 24 52 E8 00 00 00 00 0F AE 0C 24 89 DC 61 9D 55 89 E5 83 EC 10 E9 00 00 00 00")
	// Wheel zoom. xmm0 is the signed zoom step at the displaced instruction and
	// is dead until overwritten on either branch. Gated on capture and on the
	// engine's own wheel flags, not on keys.
	zoomCode = hexbytes("80 3D 00 00 00 00 01 75 20 F6 05 00 00 00 00 04 75 09 F6 05 00 00 00 00 04 74 0E F3 0F 59 05 00 00 00 00 F3 0F 11 44 24 0C 81 64 24 0C FF FF FF 7F E9 00 00 00 00")

	// What each hook displaces. The first is followed by the address of the
	// sign mask, which differs between builds.
	mouseDisplaced   = hexbytes("F3 0F 10 00 0F 57 05")
	captureDisplaced = hexbytes("55 8B EC 83 EC 10")
	zoomDisplaced    = hexbytes("81 64 24 0C FF FF FF 7F")
)

// Offsets in those stubs that taking them out again relies on.
const (
	offLookSecond  = 0x32 // the second way into the look stub: the displaced instruction
	offLookMask    = 0x39 // its sign-mask operand
	offLookBack    = 0x3d // the jump back to after the mouse hook
	offCaptureBack = 0x55 // the jump back to after the capture hook
	offZoomBack    = 0x31 // the jump back to after the zoom hook
)

// mousePlaces is where the pieces of the mouse code are, relative to the image base.
type mousePlaces struct {
	gate, look, capture, zoom uint32 // the four stubs
	rotation, wheel           uint32 // the two numbers
	state                     uint32 // the capture state, a writable byte
	yaw                       uint32 // where a turn is sent first when the camera fix is there; zero without it
}

// Each absolute operand is recorded as an IMAGE_REL_BASED_HIGHLOW fixup.
// Relative branches stay valid when Windows loads the image somewhere else.
type codeBuilder struct {
	base, rva uint32
	b         []byte
	reloc     []uint32
}

func (c *codeBuilder) abs(off int, target uint32) {
	put32(c.b, off, c.base+target)
	c.reloc = append(c.reloc, c.rva+uint32(off))
}
func (c *codeBuilder) rel(off int, target uint32) { put32(c.b, off, target-(c.rva+uint32(off)+4)) }

// mouseCode fills in the four stubs for where they are and for the game's
// addresses, and lists the addresses of the operands Windows has to fix up.
func mouseCode(base uint32, at mousePlaces, l nativeLayout) (stubs [4][]byte, fixups []uint32) {
	build := func(i int, rva uint32, code []byte, fill func(m *codeBuilder)) {
		m := codeBuilder{base: base, rva: rva, b: bytes.Clone(code)}
		fill(&m)
		stubs[i], fixups = m.b, append(fixups, m.reloc...)
	}
	build(0, at.gate, gateCode, func(m *codeBuilder) {
		m.abs(3, at.state)
		m.rel(12, at.look)
		m.rel(18, at.look+offLookSecond)
	})
	build(1, at.look, lookCode, func(m *codeBuilder) {
		m.abs(2, l.dx)
		m.abs(0x10, l.dx)
		m.abs(0x18, at.rotation)
		m.abs(0x23, l.fullCircle)
		// A turn of the mouse goes back into the game where the game applies it,
		// or first through the camera fix, which may leave it out.
		turn := l.mouseSite + offReentry
		if at.yaw != 0 {
			turn = at.yaw
		}
		m.rel(0x2e, turn)
		m.abs(offLookMask, l.signMask)
		m.rel(offLookBack+1, l.mouseSite+uint32(len(mouseDisplaced))+4)
	})
	build(2, at.capture, captureCode, func(m *codeBuilder) {
		m.abs(5, l.menu)
		m.abs(0x26, at.state)
		m.rel(0x43, l.toggle)
		m.rel(offCaptureBack+1, l.captureSite+uint32(len(captureDisplaced)))
	})
	build(3, at.zoom, zoomCode, func(m *codeBuilder) {
		m.abs(2, at.state)
		m.abs(11, l.wheelUp)
		m.abs(20, l.wheelDown)
		m.abs(31, at.wheel)
		m.rel(offZoomBack+1, l.zoomSite+uint32(len(zoomDisplaced)))
	})
	return stubs, fixups
}

// detour replaces the three instructions the mouse code hooks with jumps to
// its stubs, after checking that they are the instructions it expects.
func detour(p *peImage, out []byte, l nativeLayout, at mousePlaces) error {
	for _, x := range []struct {
		rva, dest uint32
		old       []byte
	}{
		{l.mouseSite, at.gate, append(bytes.Clone(mouseDisplaced), b32(p.base+l.signMask)...)},
		{l.captureSite, at.capture, captureDisplaced},
		{l.zoomSite, at.zoom, zoomDisplaced},
	} {
		off, e := p.off(int(x.rva), len(x.old))
		if e != nil || !bytes.Equal(p.b[off:off+len(x.old)], x.old) {
			return fmt.Errorf("native hook signature mismatch at %x", x.rva)
		}
		out[off] = 0xe9
		put32(out, off+1, x.dest-(x.rva+5))
		for i := 5; i < len(x.old); i++ {
			out[off+i] = 0x90
		}
	}
	return nil
}

// The layout versions 0.1.5 to 0.1.14 wrote: three sections, 0x200 bytes of
// code with the four stubs, a marker and the two numbers each at a fixed
// place, and one byte of state at the start of .xxldata. Nothing writes it any
// more. It is kept so that a game those versions patched is recognised for
// what it is (inspect builds it again and compares), and so that its code can
// be taken out and put into this version's layout.
const (
	earlierCodeRoom = 0x200
	earlierMarker   = "XXL2_NATIVE_015"
	offEarlierMark  = 0x1d0
)

// Where the earlier layout has its pieces, relative to the start of .xxlcode
// (the state is the first byte of the section after it).
var earlierPlaces = mousePlaces{gate: 0, look: 0x20, capture: 0x80, zoom: 0x100, rotation: offMouseRotation, wheel: offMouseZoom, state: 0x1000}

func earlierCode(base, code uint32, l nativeLayout, mouse mouseSettings) ([]byte, []uint32) {
	at := earlierPlaces
	for _, v := range []*uint32{&at.gate, &at.look, &at.capture, &at.zoom, &at.rotation, &at.wheel, &at.state} {
		*v += code
	}
	blob := bytes.Repeat([]byte{0xcc}, earlierCodeRoom)
	stubs, fixups := mouseCode(base, at, l)
	for i, where := range []uint32{at.gate, at.look, at.capture, at.zoom} {
		copy(blob[where-code:], stubs[i])
	}
	copy(blob[offMouseRotation:], mouseNumbers(mouse))
	copy(blob[offEarlierMark:], earlierMarker)
	return blob, fixups
}

// installEarlier writes the earlier layout for a layout of the game that
// resolveNative produced from this same image.
func installEarlier(core []byte, l nativeLayout, mouse mouseSettings) ([]byte, error) {
	p, e := parsePE(core)
	if e != nil {
		return nil, e
	}
	sh, code, e := p.extendable()
	if e != nil {
		return nil, e
	}
	o, n := p.opt, len(p.sections)
	state := code + 0x1000
	relRVA := state + 0x1000
	blob, fixups := earlierCode(p.base, code, l, mouse)
	ro, e := p.off(int(u32(core, o+136)), int(u32(core, o+140)))
	if e != nil {
		return nil, e
	}
	rel, e := nativeRelocs(core[ro:ro+int(u32(core, o+140))], l.mouseSite+offSignMask, fixups)
	if e != nil {
		return nil, e
	}
	out := bytes.Clone(core)
	at := earlierPlaces
	at.gate, at.capture, at.zoom = at.gate+code, at.capture+code, at.zoom+code
	if e = detour(p, out, l, at); e != nil {
		return nil, e
	}
	out = appendSections(out, sh, []newSection{
		{codeSection, code, uint32(len(blob)), 0x60000020, blob},
		{dataSection, state, 0x200, 0xc0000040, make([]byte, 0x200)},
		{relSection, relRVA, uint32(len(rel)), 0x42000040, rel},
	})
	put16(out, o-24+6, uint16(n+3))
	put32(out, o+4, u32(core, o+4)+0x200)
	put32(out, o+8, u32(core, o+8)+0x200+alignUp(uint32(len(rel)), 0x200))
	put32(out, o+56, alignUp(relRVA+uint32(len(rel)), 0x1000))
	put32(out, o+64, 0)
	put32(out, o+136, relRVA)
	put32(out, o+140, uint32(len(rel)))
	if _, e = parsePE(out); e != nil {
		return nil, e
	}
	return out, nil
}

// stripEarlier reverses installEarlier: it removes the three sections, puts
// the displaced instructions back and restores the header, leaving the image
// as it was before apart from the PE checksum field, which installEarlier
// clears. It only checks what it needs in order not to read out of bounds.
func stripEarlier(b []byte) ([]byte, error) {
	p, e := parsePE(b)
	if e != nil {
		return nil, e
	}
	first, count, e := addedSections(p)
	if e != nil || count != 3 || p.dirs < 6 {
		return nil, fmt.Errorf("no native-controls sections")
	}
	o := p.opt
	code, rel := p.sections[first], p.sections[first+2]
	if code.size < earlierCodeRoom {
		return nil, fmt.Errorf("stub section too small")
	}
	stub := b[code.raw : code.raw+earlierCodeRoom]
	back := func(piece uint32, jmp, displaced int) uint32 {
		at := int(piece) + jmp + 1
		return branchTarget(stub, at, uint32(code.rva)+uint32(at)) - uint32(displaced)
	}
	mask := stub[int(earlierPlaces.look)+offLookMask : int(earlierPlaces.look)+offLookMask+4]
	out := bytes.Clone(b[:code.raw])
	for _, x := range []struct {
		site uint32
		old  []byte
	}{
		{back(earlierPlaces.look, offLookBack, len(mouseDisplaced)+4), append(bytes.Clone(mouseDisplaced), mask...)},
		{back(earlierPlaces.capture, offCaptureBack, len(captureDisplaced)), captureDisplaced},
		{back(earlierPlaces.zoom, offZoomBack, len(zoomDisplaced)), zoomDisplaced},
	} {
		off, e := p.off(int(x.site), len(x.old))
		if e != nil || off+len(x.old) > len(out) {
			return nil, fmt.Errorf("stub points outside the image")
		}
		copy(out[off:], x.old)
	}
	oldRel, oldSize, e := oldRelocs(p, first, uint32(code.rva))
	if e != nil {
		return nil, e
	}
	sh := code.hdr
	if u32(b, o+4) < 0x200 || u32(b, o+8) < 0x200+uint32(rel.size) {
		return nil, fmt.Errorf("header totals smaller than the added sections") // see strip
	}
	copy(out[sh:sh+120], make([]byte, 120))
	put16(out, o-24+6, uint16(len(p.sections)-3))
	put32(out, o+4, u32(b, o+4)-0x200)
	put32(out, o+8, u32(b, o+8)-0x200-uint32(rel.size))
	put32(out, o+56, uint32(code.rva))
	put32(out, o+136, oldRel)
	put32(out, o+140, oldSize)
	return out, nil
}

// addEarlier builds the earlier layout on an image without sections, as those
// versions did, and proves that it comes out again.
func addEarlier(core []byte, m mouseSettings) ([]byte, error) {
	if !m.valid() {
		return nil, fmt.Errorf("mouse settings out of range")
	}
	p, e := parsePE(core)
	if e != nil {
		return nil, e
	}
	l, e := resolveNative(p)
	if e != nil {
		return nil, e
	}
	out, e := installEarlier(core, l, m)
	if e != nil {
		return nil, e
	}
	want := bytes.Clone(core)
	put32(want, p.opt+64, 0)
	if back, e := stripEarlier(out); e != nil || !bytes.Equal(back, want) {
		return nil, fmt.Errorf("the patch could not be taken out again cleanly")
	}
	return out, nil
}

// addNative installs the mouse code, with the given settings, in an image
// that has no sections of the patcher's yet.
func addNative(core []byte, m mouseSettings) ([]byte, error) {
	return addSections(core, payload{Mouse: true, M: m})
}

// nativeStatus reports the row for the mouse code. It depends only on the
// image, not on whether the other fixes are installed.
func nativeStatus(b []byte) Fix {
	f := Fix{Name: nativeName, Status: unsupported, Detail: "Not a readable executable."}
	if _, e := parsePE(b); e != nil {
		return f
	}
	ad, e := inspect(b)
	if e != nil {
		f.Detail = "Code of XXL 2 Enhanced is present but is not what any version writes (" + e.Error() + "). Use Remove XXL 2 Enhanced, or have Steam or GOG verify the game files, before installing this version."
		return f
	}
	if ad.w.Mouse {
		f.Status = applied
		f.Detail = "Installed: sections, detours and relocations are exactly what this version writes."
		if ad.layout == 1 {
			f.Detail = "Installed, in the layout of versions 0.1.5 to 0.1.14 (0x200 bytes of code): sections, detours and relocations are exactly what those versions wrote. They are moved into this version's layout when the engine timing fix is installed."
		}
		return f
	}
	// Available means more than "the signatures match": the code is installed
	// in memory and taken out again here, so an image the installer cannot
	// extend is reported now and not when Apply is clicked.
	w := ad.w
	w.Mouse, w.M = true, defaultMouse
	if _, e = addSections(ad.without(b), w); e != nil {
		f.Detail = "Not offered for this executable: " + e.Error() + "."
		return f
	}
	f.Status = ready
	f.Detail = "Hook sites and addresses found by signature; the hooked code matches the known builds."
	return f
}
func releaseFixes(b []byte, a Analysis) []Fix {
	return append(append([]Fix{}, a.Fixes[:]...), nativeStatus(b), controlsStatus(b), cameraStatus(b))
}
func releaseCount(fs []Fix) int {
	n := 0
	for _, f := range fs {
		if f.Status == ready {
			n++
		}
	}
	return n
}
func releaseInstalled(fs []Fix) bool {
	for _, f := range fs {
		if f.Status != applied {
			return false
		}
	}
	return true
}

// buildReleaseBundle prepares everything Apply would write for the given
// selection: the keyboard, gameplay update and engine timing fixes always; the 4 GB flag, the
// native controls, the default controls, an aspect ratio and mouse settings
// only when selected. The result is always a new slice; b is not modified.
func buildReleaseBundle(b []byte, a Analysis, o Options) ([]byte, []string, error) {
	if o.Mouse != (mouseSettings{}) && !o.Mouse.valid() {
		return nil, nil, fmt.Errorf("mouse settings out of range")
	}
	before := releaseFixes(b, a)
	o = o.effective(before)
	out, n, e := buildSelected(b, a, [4]bool{true, true, true, o.LAA})
	if e != nil {
		return nil, nil, e
	}
	if i := slices.Index(n, pacingName); i >= 0 && hadWorkaround(before) {
		n[i] = pacingReplaces // what was done is on record, and in the message
	}
	// The camera fix goes into the added sections, beside whatever they hold.
	if o.Camera && before[rowCamera].Status == ready {
		if out, e = withCamera(out); e != nil {
			return nil, nil, e
		}
		n = append(n, cameraName)
	}
	mouse := mouseStatus(b)
	if installingNative(before, o) {
		if out, e = withMouse(out, o.mouse()); e != nil {
			return nil, nil, e
		}
		n = append(n, nativeName)
		if o.mouse() != defaultMouse {
			n = append(n, mouseInstalled(o.mouse()))
		}
	}
	// Mouse settings of code that is already installed: the two numbers, in
	// place. The engine timing fix may just have moved them, so they are
	// looked up in the image as it is now; verifyBundle checks all of it again.
	if mouse.pending(o) {
		now := mouseStatus(out)
		if !now.Found {
			return nil, nil, fmt.Errorf("cannot find the mouse settings after patching")
		}
		copy(out[now.Off:], mouseNumbers(o.Mouse))
		n = append(n, mouseChange(mouse.Cur, o.Mouse))
	}
	if o.Controls && before[rowControls].Status == ready {
		for _, ed := range before[rowControls].Edits {
			copy(out[ed.Off:], ed.Data)
		}
		n = append(n, controlsName)
	}
	// Last, the aspect ratio. Nothing above moves or touches these four bytes: the
	// fixed bytes on either side of them cannot be part of anything else patched.
	if s := aspectStatus(b); s.pending(o) {
		put32(out, s.Off, math.Float32bits(o.Aspect))
		n = append(n, aspectChange(s.Cur, o.Aspect))
	}
	if len(n) == 0 {
		return out, n, nil
	}
	if e = verifyBundle(b, before, mouse, out, o); e != nil {
		return nil, nil, e
	}
	return out, n, nil
}

// verifyBundle reads the finished image again from scratch and compares it with
// the plan. Everything installed must read as installed, and every other row
// exactly as it did before, including the ones that could not be offered: one
// change must never alter what the patcher makes of another part of the file.
// The aspect ratio must read back as the one selected, or else as it was, and
// so must the mouse settings.
func verifyBundle(b []byte, before []Fix, mouse mouseState, out []byte, o Options) error {
	after, e := analyze(out)
	if e != nil {
		return e
	}
	for i, f := range releaseFixes(out, after) {
		want := before[i].Status
		if want == ready && o.selected(i) {
			want = applied
		}
		if f.Status != want {
			return fmt.Errorf("cannot verify %s after patching", f.Name)
		}
	}
	was, now := aspectStatus(b), aspectStatus(out)
	value := was.Cur
	if was.pending(o) {
		value = o.Aspect
	}
	if now.Found != was.Found || math.Float32bits(now.Cur) != math.Float32bits(value) {
		return fmt.Errorf("cannot verify the minimum picture ratio after patching")
	}
	switch {
	case installingNative(before, o):
		mouse = mouseState{Found: true, Cur: o.mouse()}
	case mouse.pending(o):
		mouse.Cur = o.Mouse
	}
	if have := mouseStatus(out); have.Found != mouse.Found || have.Cur != mouse.Cur {
		return fmt.Errorf("cannot verify the mouse settings after patching")
	}
	return nil
}

func alignUp(n, a uint32) uint32        { return (n + a - 1) & ^(a - 1) }
func put32(b []byte, off int, v uint32) { copy(b[off:], b32(v)) }
func put16(b []byte, off int, v uint16) { b[off] = byte(v); b[off+1] = byte(v >> 8) }

// Copy the complete original relocation table; neutralise precisely the one
// relocation whose operand the mouse detour overwrites. Append new fixups in a
// page-aligned block and redirect the PE relocation directory to the copy.
func nativeRelocs(old []byte, remove uint32, add []uint32) ([]byte, error) {
	out := bytes.Clone(old)
	removed := 0
	for pos := 0; pos < len(out); {
		if !span(out, pos, 8) {
			return nil, fmt.Errorf("truncated reloc block")
		}
		page, n := u32(out, pos), int(u32(out, pos+4))
		if n < 8 || n%4 != 0 || !span(out, pos, n) {
			return nil, fmt.Errorf("invalid reloc block")
		}
		for i := pos + 8; i < pos+n; i += 2 {
			v := u16(out, i)
			if v>>12 != 0 && page+uint32(v&0xfff) == remove {
				if v>>12 != 3 {
					return nil, fmt.Errorf("unexpected relocation type")
				}
				put16(out, i, v&0xfff)
				removed++
			}
		}
		pos += n
	}
	if removed != 1 {
		return nil, fmt.Errorf("expected one original detour relocation, found %d", removed)
	}
	sort.Slice(add, func(i, j int) bool { return add[i] < add[j] })
	for i := 0; i < len(add); {
		page := add[i] & 0xfffff000
		j := i
		for j < len(add) && add[j]&0xfffff000 == page {
			j++
		}
		n := int(alignUp(uint32(8+2*(j-i)), 4))
		blk := make([]byte, n)
		put32(blk, 0, page)
		put32(blk, 4, uint32(n))
		for k := i; k < j; k++ {
			if k > i && add[k] == add[k-1] {
				return nil, fmt.Errorf("duplicate fixup")
			}
			put16(blk, 8+(k-i)*2, uint16(0x3000|(add[k]&0xfff)))
		}
		out = append(out, blk...)
		i = j
	}
	return out, nil
}
