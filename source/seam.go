package main

import (
	"bytes"
	"fmt"
)

// The floor seam correction, new in version 0.2.0. The maintainer played it on
// the GOG edition on 18 December 2026, in a test build with exactly this code.
//
// The game keeps a hero on the floor by asking, for the place each step would
// take him to, which triangle of the floor meshes is under it. A place that is
// inside no triangle has no floor, and the step is refused whole: the hero
// stays where he is and his speed is set to nothing. The meshes have seams,
// narrow slivers between triangles that should meet and do not quite (in the
// recorded arena up to 0.034 units wide and eleven units long). A step that
// ends in one is refused like a step off the edge of the world, the hero
// starts again from no speed, takes a step a tenth as long, lands in the same
// sliver, and so on: he sticks on a line that is not there.
//
// This piece stands where the game calls its validation of a whole step. It
// asks the game first, and its answer stands unless the game found no floor at
// all. Then it looks for floor the hero would have reached:
//
//   - ahead, along the step, at sixteen places 0.0125 units apart (0.2 units
//     in all), asking the game's validation about each in turn. The first the
//     game takes is the step. Floor that the game refuses (too high, a ledge)
//     ends the search: nothing is carried past it.
//   - if there is none ahead, to the left and to the right of the place asked
//     for, at 0.0125 to 0.05 units, with the game's floor query. Only when
//     there is floor on both sides, which a seam has and the edge of a floor
//     has not, the nearer of the two is put to the game's validation.
//
// Whatever is taken was taken by the game's own validation, with its limits on
// height, its ledges and its rule about staying on one object; the hero is
// never put where the game has no floor for him. When nothing is taken the
// last thing done is the game's own call with the place as it was asked for,
// so what it leaves behind is what it always left.
//
// The routine is reached only from the update of the hero class (one call,
// from the routine that class's table names), so this is about the heroes.
//
// docs/floor-seam.s is its source.

const seamSize = 0x1f6 // bytes of code

// seamTemplate is the code with its two fields left zero.
var seamTemplate = hexbytes("" +
	// 0x000: the actor, the place asked for and where the actor is; the game's own answer first
	"55 89 E5 83 EC 24 53 56 57 89 CF 8B 75 0C 8B 5D 10 8B 06 89 45 FC 89 45 EC 8B 46 08 89 45 F8 89 " +
	"45 E8 E8 4E 01 00 00 84 C0 " +
	// 0x029: nothing more unless the game found no floor at all, for a whole step
	"0F 85 3D 01 00 00 83 BF 78 03 00 00 04 0F 85 30 01 00 00 80 7D 14 00 0F 85 26 01 00 00 " +
	// 0x046: which way the step went: a finite length, and not too short to follow
	"F3 0F 10 45 FC F3 0F 5C 03 F3 0F 10 4D F8 F3 0F 5C 4B 08 0F 28 D0 F3 0F 59 D2 0F 28 D9 F3 0F 59 " +
	"DB F3 0F 58 D3 66 0F 7E D1 81 F9 77 CC 2B 32 0F 8C F1 00 00 00 81 F9 00 00 80 7F 0F 8D E5 00 00 " +
	"00 " +
	// 0x087: one length of reach along the step
	"F3 0F 51 D2 B9 CD CC 4C 3C 66 0F 6E D9 F3 0F 5E DA F3 0F 59 C3 F3 0F 59 CB F3 0F 11 45 F4 F3 0F " +
	"11 4D F0 C7 45 E4 10 00 00 00 " +
	// 0x0b1: ahead: the place moved on along the step and the game's answer for it, sixteen times at most
	"F3 0F 10 45 EC F3 0F 58 45 F4 F3 0F 11 45 EC F3 0F 11 06 F3 0F 10 45 E8 F3 0F 58 45 F0 F3 0F 11 " +
	"45 E8 F3 0F 11 46 08 E8 98 00 00 00 84 C0 0F 85 87 00 00 00 83 BF 78 03 00 00 04 75 6E FF 4D E4 " +
	"75 BE " +
	// 0x0f3: none ahead: is there floor to the left and to the right of the place, at one to four lengths of reach
	"31 C0 89 45 E0 89 45 DC 40 89 45 E4 83 7D E0 00 75 10 8B 45 E4 E8 A6 00 00 00 74 06 8B 45 E4 89 " +
	"45 E0 83 7D DC 00 75 12 8B 45 E4 F7 D8 E8 8E 00 00 00 74 06 8B 45 E4 89 45 DC " +
	// 0x12d: floor on both sides: the nearer, and the game's answer for it
	"8B 45 E0 8B 4D DC 85 C0 74 1C 85 C9 74 18 39 C8 7E 04 89 C8 F7 D8 E8 3D 00 00 00 E8 28 00 00 00 " +
	"84 C0 75 1B EB 09 FF 45 E4 83 7D E4 04 7E A3 " +
	// 0x15c: otherwise the place as it was asked for, and the game's own refusal of it
	"8B 45 FC 89 06 8B 45 F8 89 46 08 E8 09 00 00 00 " +
	// 0x16c: out
	"5F 5E 5B 89 EC 5D C2 10 00 " +
	// 0x175: the game's validation, with the arguments this was called with
	"FF 75 14 53 56 FF 75 08 89 F9 E8 00 00 00 00 C3 " +
	// 0x185: the place asked for, moved to the side by so many lengths of reach
	"F3 0F 2A D0 F3 0F 10 45 F0 F3 0F 59 C2 F3 0F 10 4D FC F3 0F 5C C8 F3 0F 11 0E F3 0F 10 45 F4 F3 " +
	"0F 59 C2 F3 0F 58 45 F8 F3 0F 11 46 08 C3 " +
	// 0x1b3: is there floor there: the game's floor query, with a result block of its own
	"E8 CD FF FF FF 83 EC 2C 31 C0 89 04 24 C7 44 24 04 FF FF FF FF C7 44 24 14 04 00 00 00 8A 87 8C " +
	"03 00 00 89 44 24 28 89 E0 6A 01 56 50 8D 87 54 03 00 00 50 E8 00 00 00 00 83 7C 24 14 04 8D 64 " +
	"24 2C C3")

const (
	offSeamValidate = 0x180 // the call of the game's validation
	offSeamQuery    = 0x1e8 // the call of the game's floor query
)

// seamPlan is what the code relies on in the game: the routine that takes a
// step on the floor, by how it begins and by its code up to where it writes
// the new position; in it the two calls of the validation, which must lead to
// one routine; that routine, whole; and the floor query it calls, by how it
// begins. The GOG and Steam builds give the same values throughout.
type seamPlan struct {
	sig  string // how the step routine begins
	span int
	far  []int
	sum  string
	site int // in it: the call of the validation for a whole step
	also int // in it: the other call of the validation

	apart     int // how far that call is from the start of the validation
	spanCheck int
	farCheck  []int
	sumCheck  string
	query     int    // in the validation: the displacement of its call of the floor query
	sumQuery  string // how the floor query begins
}

var gameSeam = seamPlan{
	sig:  "55 8B EC 51 53 56 8B F1 8B 86 64 03 00 00 8D 9E 64 03 00 00 89 86 90 03 00 00 8D 8E 90 03 00 00",
	span: 0x110,
	far:  []int{0x70, 0x98, 0xd5},
	sum:  "d5a36d3a3889a377cd2fd8b621cc951e4be6bb8adfdb286466d10883c53e5c2d",
	site: 0x6f,
	also: 0x97,

	apart:     0x39f,
	spanCheck: 0x2c6,
	farCheck:  []int{0x1c, 0xfb, 0x10e, 0x147, 0x168, 0x276, 0x27d},
	sumCheck:  "777dc0490e5569052d1e7d100481025d539e49aaea153a03fcab3b13738492fa",
	query:     0x1c,
	sumQuery:  "b6a6e4b36d0e40753705714a0c9d7ed55ef464d24fc41ebbb6edecbce80ac637",
}

// seam is what resolveSeam checks against.
var seam = gameSeam

// seamLayout is where, in one image, the call is and what the code calls,
// relative to the image base.
type seamLayout struct {
	site     uint32 // the call the code is reached from
	validate uint32 // the game's validation of a step, which that call led to
	query    uint32 // the game's floor query
}

// resolveSeam finds that in an image that carries none of the added code. Any
// missing, repeated or inconsistent match is an error.
func resolveSeam(p *peImage) (seamLayout, error) {
	var sl seamLayout
	relocs, e := p.relocations()
	if e != nil {
		return sl, e
	}
	r := &resolver{p: p, relocs: relocs}
	k := seam
	fn := r.unique("floor step", k.sig)
	r.pinned("floor step", r.sum(fn, k.span, k.far...), k.sum)
	if r.err != nil {
		return sl, r.err
	}
	// Both calls of the validation: direct calls, to one routine, which is
	// where the plan says it is and is the code of the known builds.
	target := func(at uint32) (uint32, bool) {
		off, e := p.off(int(at), 5)
		if e != nil || p.b[off] != 0xe8 {
			return 0, false
		}
		return at + 5 + u32(p.b, off+1), true
	}
	sl.site = fn + uint32(k.site)
	v, ok := target(sl.site)
	v2, ok2 := target(fn + uint32(k.also))
	if !ok || !ok2 || v != v2 || sl.site-v != uint32(k.apart) {
		return sl, fmt.Errorf("the floor step routine does not call the validation where expected")
	}
	sl.validate = v
	r.pinned("floor validation", r.sum(v, k.spanCheck, k.farCheck...), k.sumCheck)
	if r.err != nil {
		return sl, r.err
	}
	// The floor query the validation calls, by how it begins.
	off, e := p.off(int(v)+k.query-1, 5)
	if e != nil || p.b[off] != 0xe8 {
		return sl, fmt.Errorf("the floor validation does not call the floor query where expected")
	}
	sl.query = v + uint32(k.query) + 4 + u32(p.b, off+1)
	if r.sum(sl.query, calleeSpan) != k.sumQuery {
		return sl, fmt.Errorf("the floor validation calls something other than the known floor query")
	}
	return sl, nil
}

// seamCode fills in the piece for where it is and what it calls.
func seamCode(at uint32, sl seamLayout) []byte {
	m := codeBuilder{rva: at, b: bytes.Clone(seamTemplate)}
	m.rel(offSeamValidate, sl.validate)
	m.rel(offSeamQuery, sl.query)
	return m.b
}

// seamDetour leads the one call to the piece instead of the validation.
func seamDetour(p *peImage, out []byte, sl seamLayout, at uint32) error {
	off, e := p.off(int(sl.site), 5)
	if e != nil || p.b[off] != 0xe8 {
		return fmt.Errorf("hook signature mismatch")
	}
	return redirect(p, out, sl.site+1, sl.validate, at)
}

// seamUndo reads back, from the piece itself, what seamDetour changed: the
// piece calls the validation, and the game's call is a known distance from
// where that begins.
func seamUndo(piece []byte, at uint32) (site uint32, call []byte, e error) {
	v := branchTarget(piece, offSeamValidate, at+offSeamValidate)
	site = v + uint32(seam.apart)
	if site < v {
		return 0, nil, fmt.Errorf("the added code points outside the image")
	}
	return site, append([]byte{0xe8}, b32(v-(site+5))...), nil
}
