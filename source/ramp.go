package main

import (
	"bytes"
	"fmt"
)

// The camera fix, fifth part: a ceiling holds the camera down and does not
// pull it up.
//
// When the camera manager has smoothed where the camera is, it runs a routine
// that keeps the camera clear of what is around it. One path through that
// routine, taken when what is overhead is a surface of a particular kind, sets
// the camera's height to just under that surface whatever the height was:
// also when the camera was lower already. On a sloping path under an overhang
// the overhang rises as the player walks up, and the view jumps up after it.
// This part changes the one height that path hands on, to the lower of the
// two: the game's limit, or the height that came in. A ceiling lower than the
// camera still pushes it down at once, as shipped; one that is higher leaves
// the camera where the game's own smoothing had it, and that smoothing brings
// the view up. It was written and play-tested outside this patcher (on the GOG
// edition, 16 December 2026) and is carried here as that build has it, without
// the lines that served the test's recorder.
//
//   - It is reached from one place: the jump that ends that path. The five
//     other ways to the routine's way out are not touched.
//   - It does something only for the camera the manager owns, as the rest of
//     the camera code decides that (the owner check in the camera code,
//     entered where it leaves out its own test of the manager's flags), and
//     only while those flags have no bit set but 0x800 and 0x8000. The game
//     sets 0x800 while something is overhead, which is when this is wanted;
//     0x8000 the owner check allows as well. With any other bit the game's
//     height stands.
//   - Neither height may be an infinity or not a number, and equal heights
//     leave the game's.
//   - It keeps nothing: no state, no timer, no smoothing of its own. It reads
//     the manager's flags and the routine's own frame, changes one register
//     (xmm1) and writes only the stack.
//
// It is 75 bytes with two relative branches and nothing else that depends on
// where it sits. It goes in beside the camera code, whose owner check it
// calls, and needs neither the mouse code nor the boss camera's release.

const rampSize = 0x4b // bytes of code

// rampTemplate is the code with its two fields left zero.
// docs/ramp-ceiling.s is its source.
var rampTemplate = hexbytes("" +
	// 0x00: flags and registers kept; the manager's flags: nothing but 0x800 and 0x8000
	"9C 60 FC 89 FB F7 83 20 03 00 00 FF 77 FF FF 75 33 " +
	// 0x11: the camera code's owner check, which answers with the camera or with nothing
	"E8 00 00 00 00 85 C9 74 2A " +
	// 0x1a: the game's limit and the height that came in: each a finite number
	"66 0F 7E C8 25 00 00 80 7F 3D 00 00 80 7F 74 1A 8B 45 E4 25 00 00 80 7F 3D 00 00 80 7F 74 0B " +
	// 0x39: a limit above the height that came in: that height instead
	"0F 2E 4D E4 76 05 F3 0F 10 4D E4 " +
	// 0x44: flags and registers back; on to where the game's jump led
	"61 9D E9 00 00 00 00")

const (
	offRampOwner = 0x12 // the call of the owner check
	offRampBack  = 0x47 // the jump on to the routine's way out

	// offOwnerAnyFlags is where, in the camera code, its owner check is
	// entered without the test of the manager's flags: the answer then says
	// only whose camera it is. Everything else the check does follows.
	offOwnerAnyFlags = 7
)

// rampPlan is what the code relies on in the game, beyond what the camera
// plan pins already (the camera manager's update, which calls the routine):
// the routine that keeps the camera clear, pinned like the camera routines,
// with the six calls that leave the block of camera code left out of the sum;
// in it the jump the code is reached from and where that leads, the game's
// state as the camera routines read it, and the small number the limit is
// lowered by; and the routine its two probes call, by how it begins. The GOG
// and Steam builds give the same values throughout.
type rampPlan struct {
	sig  string // how the routine begins
	span int
	far  []int
	sum  string
	site int // in it: the jump that ends the path for a special surface overhead
	cont int // in it: where that jump leads, the way out that writes the three coordinates
	root int // in it: the address of the game's state

	limit     int    // in it: the address of the number taken off the limit last
	clearance uint32 // that number: 0.01, as bits

	probe    []int  // in it: the displacements of the two calls that look for what is overhead
	sumProbe string // how the routine behind them begins

	call int // in the camera manager's update: its call of the routine
}

var gameRamp = rampPlan{
	sig:  "55 8B EC 81 EC A0 00 00 00 57 8B F9 8B 8F 28 03 00 00 8B 41 0C 89 45 F8 C1 E8 0C A8 01 0F 84 25 08 00 00 56 8B 35 ?? ?? ?? ??",
	span: 0x84f,
	far:  []int{0x95, 0x1aa, 0x3c0, 0x4c1, 0x579, 0x5fe},
	sum:  "218d1c93b84656fb17f54c7fa10316c1c551873cd0d1e213442331f067c17bd7",
	site: 0x2a0,
	cont: 0x82c,
	root: 0x26,

	limit:     0x29c,
	clearance: 0x3c23d70a,

	probe:    []int{0x1aa, 0x4c1},
	sumProbe: "b6a6e4b36d0e40753705714a0c9d7ed55ef464d24fc41ebbb6edecbce80ac637",

	call: 0x4b6,
}

// ramp is what resolveRamp checks against; tests point it at a synthetic image.
var ramp = gameRamp

// rampLayout is where the jump is and where it leads, in one image, relative
// to the image base.
type rampLayout struct {
	site uint32 // the jump the code is reached from
	cont uint32 // the routine's way out, where that jump led and the code goes on to
}

// resolveRamp finds that in an image that carries neither the camera code nor
// this, given the camera routines found there. Any missing, repeated or
// inconsistent match is an error.
func resolveRamp(p *peImage, c cameraLayout) (rampLayout, error) {
	var rl rampLayout
	relocs, e := p.relocations()
	if e != nil {
		return rl, e
	}
	r := &resolver{p: p, relocs: relocs}
	k := ramp
	fn := r.unique("camera clearance", k.sig)
	r.pinned("camera clearance", r.sum(fn, k.span, k.far...), k.sum)
	for _, d := range k.probe {
		r.callee("overhead probe", fn+uint32(d), k.sumProbe)
	}
	if r.err != nil {
		return rl, r.err
	}
	// The camera manager's update, which the camera plan has pinned, is what
	// runs the routine after it has smoothed the camera's place.
	call := c.manager + uint32(k.call)
	at, e := p.off(int(call), 5)
	if e != nil || p.b[at] != 0xe8 || call+5+u32(p.b, at+1) != fn {
		return rl, fmt.Errorf("the camera manager does not call the clearance routine where expected")
	}
	// It reads the game's state as the camera routines do; the owner check
	// this code calls walks from there to the camera manager.
	if root := r.address("game state in camera clearance", fn+uint32(k.root), true); r.err == nil && root != c.root {
		return rl, fmt.Errorf("the clearance routine and the camera routines do not read the same game state")
	}
	// What the path takes off the height of what is overhead, last of all.
	r.constant("camera clearance margin", r.address("camera clearance margin", fn+uint32(k.limit), false), k.clearance)
	if r.err != nil {
		return rl, r.err
	}
	// The jump itself: a direct one, to the way out.
	rl.site, rl.cont = fn+uint32(k.site), fn+uint32(k.cont)
	at, e = p.off(int(rl.site), 5)
	if e != nil || p.b[at] != 0xe9 || rl.site+5+u32(p.b, at+1) != rl.cont {
		return rl, fmt.Errorf("camera clearance code at the hook does not match")
	}
	return rl, nil
}

// rampCode fills in the piece for where it is, where the camera code's owner
// check is entered, and where the game's jump led.
func rampCode(at, owner uint32, rl rampLayout) []byte {
	m := codeBuilder{rva: at, b: bytes.Clone(rampTemplate)}
	m.rel(offRampOwner, owner)
	m.rel(offRampBack, rl.cont)
	return m.b
}

// rampDetour leads the one jump to the piece instead of the routine's way out.
func rampDetour(p *peImage, out []byte, rl rampLayout, at uint32) error {
	off, e := p.off(int(rl.site), 5)
	if e != nil || p.b[off] != 0xe9 {
		return fmt.Errorf("hook signature mismatch")
	}
	return redirect(p, out, rl.site+1, rl.cont, at)
}

// rampUndo reads back, from the piece itself, what rampDetour changed: the
// piece ends by going where the game's jump went, and the jump is a known
// distance before that.
func rampUndo(piece []byte, at uint32) (site uint32, jump []byte, e error) {
	cont := branchTarget(piece, offRampBack, at+offRampBack)
	back := uint32(ramp.cont - ramp.site)
	if ramp.cont <= ramp.site+5 || cont < back {
		return 0, nil, fmt.Errorf("the added code points outside the image")
	}
	site = cont - back
	return site, append([]byte{0xe9}, b32(back-5)...), nil
}
