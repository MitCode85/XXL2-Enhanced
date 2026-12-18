package main

import (
	"bytes"
	"fmt"
)

// The camera fix's sixth part, new in version 0.2.0: the camera over a gap in
// the floor. The maintainer played it on the GOG edition on 18 December 2026,
// in a test build with exactly this code.
//
// Each frame the camera manager smooths the camera's place towards where the
// camera's track wants it, and hands the result to the routine that keeps the
// camera clear of the ground (the one the ramp ceiling part is in). That
// routine first asks the game's floor query what ground is under the place.
// When there is none, because the place is over a seam in the floor mesh or
// beyond the mesh's edge, it gives up on the smoothed place altogether: the
// camera is put at the track's own place, a jump of up to five units in one
// frame in the records, and two flags are set that switch the player's control
// of the camera off until ground is found again. In the records this is every
// one of the camera's hitches along the wall (eleven single frames), and
// around the carriage it is the state of the camera for seconds at a time.
//
// This piece stands where that jump to the fallback is. It asks one thing the
// game does not: is the view clear? It casts the game's own ray, the one the
// game's camera placement uses and with the same filter, from the point the
// camera looks at to the smoothed place. With nothing in the way, the smoothed
// place is kept and the routine leaves by its ordinary way out, with the flag
// cleared that it clears whenever ground is found; the frame is then a frame
// like any other. With something in the way, or for a camera that is not the
// manager's own, the game's fallback runs as it always did.
//
// It does not go round an obstacle and it does nothing in frames where ground
// is found: there the camera is exactly the game's.
//
// docs/camera-floor-gap.s is its source.

const gapSize = 0xe9 // bytes of code

// gapTemplate is the code with its four fields left zero.
var gapTemplate = hexbytes("" +
	// 0x000: flags and registers kept; the camera code's owner check, which answers with the camera or with nothing
	"9C 60 FC 89 FB E8 00 00 00 00 85 C9 0F 84 D0 00 00 00 " +
	// 0x012: the ray: from the point the camera looks at to the place the smoothing gave
	"8B 55 14 83 EC 30 F3 0F 10 02 F3 0F 10 4A 04 F3 0F 10 52 08 F3 0F 11 44 24 18 F3 0F 11 4C 24 1C " +
	"F3 0F 11 54 24 20 F3 0F 10 5D E8 F3 0F 5C D8 F3 0F 11 5C 24 24 F3 0F 10 5D E4 F3 0F 5C D9 F3 0F " +
	"11 5C 24 28 F3 0F 10 5D FC F3 0F 5C DA F3 0F 11 5C 24 2C " +
	// 0x065: six finite numbers, or the game's own fallback
	"8D 74 24 18 B9 06 00 00 00 AD 25 00 00 80 7F 3D 00 00 80 7F 74 64 49 75 F0 " +
	// 0x07e: what the ray reports and what it may hit, as the game's own camera rays have them; the game's ray
	"C7 04 24 FF FF 7F 7F C7 44 24 04 00 00 00 00 C7 44 24 08 FF FF FF FF C7 44 24 0C 00 00 00 00 C7 " +
	"44 24 10 01 00 00 00 C7 44 24 14 80 00 00 00 8D 44 24 10 8D 0C 24 8D 54 24 18 50 6A 00 6A 00 51 " +
	"52 8B 4D C0 E8 00 00 00 00 " +
	// 0x0c7: nothing in the way: the manager's flag as when ground is found, and out by the way that keeps the place
	"84 C0 75 14 83 C4 30 81 A3 20 03 00 00 FF BF FF FF 61 9D E9 00 00 00 00 " +
	// 0x0df: something in the way, or not this camera: flags and registers back, and on to where the game's jump led
	"83 C4 30 61 9D E9 00 00 00 00")

const (
	offGapOwner = 0x06 // the call of the owner check
	offGapRay   = 0xc3 // the call of the game's ray
	offGapKeep  = 0xdb // the jump to the routine's way out that keeps the place it was given
	offGapBack  = 0xe5 // the jump on to the game's fallback
)

// gapPlan is what the code relies on in the game beyond what the ramp plan
// pins, which is the clearance routine itself, whole: in it the conditional
// jump taken when the floor query finds nothing, where that leads, the way out
// that keeps the place the routine was given, and the routine's own call of
// the game's ray, which says where that routine is; and the ray routine, by
// how it begins. The GOG and Steam builds give the same values throughout.
type gapPlan struct {
	site   int    // in the clearance routine: the conditional jump to the fallback
	back   int    // in it: the fallback, where that jump leads
	keep   int    // in it: the way out that keeps the place
	ray    int    // in it: the displacement of its call of the ray routine
	sumRay string // how the ray routine begins
}

var gameGap = gapPlan{
	site:   0x1b5,
	back:   0x7f8,
	keep:   0x827,
	ray:    0x5fe,
	sumRay: "870c15608e2f37b434866b98db2ffa6b925fc65b037493f4a94d2470eec666ff",
}

// gap is what resolveGap checks against.
var gap = gameGap

// gapLayout is where those are in one image, relative to the image base.
type gapLayout struct {
	site uint32 // the conditional jump the code is reached from
	back uint32 // the game's fallback, where it led
	keep uint32 // the way out that keeps the place
	ray  uint32 // the game's ray routine
}

// resolveGap finds that in an image that carries none of the added code, given
// the camera routines found there. Any missing, repeated or inconsistent match
// is an error.
func resolveGap(p *peImage, c cameraLayout) (gapLayout, error) {
	var gl gapLayout
	relocs, e := p.relocations()
	if e != nil {
		return gl, e
	}
	r := &resolver{p: p, relocs: relocs}
	k, g := ramp, gap
	fn := r.unique("camera clearance", k.sig)
	r.pinned("camera clearance", r.sum(fn, k.span, k.far...), k.sum)
	if r.err != nil {
		return gl, r.err
	}
	if g.keep >= k.span || g.back >= k.span || g.site+6 > k.span || g.ray+4 > k.span {
		return gl, fmt.Errorf("the clearance routine is shorter than the places in it")
	}
	// It reads the game's state as the camera routines do; the owner check
	// this code calls walks from there to the camera manager.
	if root := r.address("game state in camera clearance", fn+uint32(k.root), true); r.err == nil && root != c.root {
		return gl, fmt.Errorf("the clearance routine and the camera routines do not read the same game state")
	}
	if r.err != nil {
		return gl, r.err
	}
	// The jump: a conditional one, to the fallback.
	gl.site, gl.back, gl.keep = fn+uint32(g.site), fn+uint32(g.back), fn+uint32(g.keep)
	at, e := p.off(int(gl.site), 6)
	if e != nil || p.b[at] != 0x0f || p.b[at+1] != 0x84 || gl.site+6+u32(p.b, at+2) != gl.back {
		return gl, fmt.Errorf("camera clearance code at the floor query does not match")
	}
	// The routine's own call of the ray, and the routine behind it.
	at, e = p.off(int(fn)+g.ray-1, 5)
	if e != nil || p.b[at] != 0xe8 {
		return gl, fmt.Errorf("the clearance routine does not call the ray routine where expected")
	}
	gl.ray = fn + uint32(g.ray) + 4 + u32(p.b, at+1)
	r.callee("ray", fn+uint32(g.ray), g.sumRay)
	return gl, r.err
}

// gapCode fills in the piece for where it is, where the camera code's owner
// check is entered, and what it calls and leads to in the game.
func gapCode(at, owner uint32, gl gapLayout) []byte {
	m := codeBuilder{rva: at, b: bytes.Clone(gapTemplate)}
	m.rel(offGapOwner, owner)
	m.rel(offGapRay, gl.ray)
	m.rel(offGapKeep, gl.keep)
	m.rel(offGapBack, gl.back)
	return m.b
}

// gapDetour leads the one conditional jump to the piece instead of the
// fallback.
func gapDetour(p *peImage, out []byte, gl gapLayout, at uint32) error {
	off, e := p.off(int(gl.site), 6)
	if e != nil || p.b[off] != 0x0f || p.b[off+1] != 0x84 {
		return fmt.Errorf("hook signature mismatch")
	}
	return redirect(p, out, gl.site+2, gl.back, at)
}

// gapUndo reads back, from the piece itself, what gapDetour changed: the piece
// ends by going where the game's jump went, and the jump is a known distance
// before that.
func gapUndo(piece []byte, at uint32) (site uint32, jump []byte, e error) {
	back := branchTarget(piece, offGapBack, at+offGapBack)
	far := uint32(gap.back - gap.site)
	if gap.back <= gap.site+6 || back < far {
		return 0, nil, fmt.Errorf("the added code points outside the image")
	}
	site = back - far
	return site, append([]byte{0x0f, 0x84}, b32(far-6)...), nil
}
