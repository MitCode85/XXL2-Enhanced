package main

import (
	"bytes"
	"fmt"
)

// The camera fix, fourth part: a boss camera lets go for the mouse.
//
// In some boss fights the game puts a camera of another class in charge, one
// that keeps the player and the boss on one axis. The game lets go of it when
// the right stick is pushed sideways, and comes back to it by itself. The
// mouse-look code does not reach that camera, so with the mouse the view stays
// tied to the boss. This part gives the mouse the stick's way out and nothing
// else: where the game's camera-sector routine reads how far the stick is held
// sideways, a reading of zero becomes 1.0 when the player has plainly moved
// the mouse, and the game's own comparison and everything after it run as
// shipped. It was written and play-tested outside this patcher (on the GOG
// edition, 16 December 2026) and is carried here as that build has it, without
// the lines that served the test's recorder.
//
//   - A reading that is not zero is the player's own and is never touched.
//   - The mouse has to be captured, no camera may be waiting to take over, and
//     the camera in charge has to be of one of two classes, by its table.
//   - For the boss camera, this frame's sideways movement of the mouse (which
//     must not be zero) and the movement of about the last tenth of a second,
//     each counted without its sign, times the mouse sensitivity without its
//     sign, has to come to 2.0: forty counts at the usual sensitivity, in one
//     sweep or in a wiggle. A nudge does not let go.
//   - For the game's own camera, which is in charge once the boss camera has
//     let go, any sideways movement this frame counts, as in the test.
//
// The history is kept by a second piece, reached once every update of the
// camera manager in place of its call of the blend routine, which it then goes
// on to with every register, the flags and the time step as they were. It
// notes the size of this update's movement and the time step in a ring of 32,
// and adds up those whose age will be within 0.12 s at the next question,
// taking this update's step as the time until then. Without the mouse
// captured, with a camera waiting, with any other camera in charge, or with a
// time step that is not above 0 and below 0.12 s, the history is emptied.
//
// Nothing here changes how long the game blends between cameras, when it goes
// back to the boss camera, or any of its flags. Like the rest of the camera
// code the two pieces work out where the image is by themselves, so they hold
// no address Windows has to fix up. They read the mouse code's capture state
// and its sensitivity, so they go in only beside the mouse code.

const (
	bossSize      = 0x1cb // bytes of code: the two pieces, the second at offBossHistory
	bossStateSize = 0x110 // bytes of data: camera, next slot, slots in use, sum; then 32 of (movement, time step)

	offBossHistory = 0xd0
)

// bossTemplate is the code with every field that depends on where it sits, or
// on the game's addresses, left zero. docs/boss-camera.s is its source.
var bossTemplate = hexbytes("" +
	// 0x000: the two instructions displaced; a reading that is not zero is left alone; where the image is
	"0F 57 C9 F3 0F 10 00 9C 60 66 0F 7E C0 25 FF FF FF 7F 0F 85 AA 00 00 00 E8 00 00 00 00 5D 81 ED " +
	"00 00 00 00 " +
	// 0x024: the mouse captured, the game's state, its camera manager, no camera waiting, the camera in charge
	"83 BD 00 00 00 00 01 0F 85 91 00 00 00 8B 95 00 00 00 00 85 D2 0F 84 83 00 00 00 8B 52 64 85 D2 " +
	"74 7C 83 BA 24 03 00 00 00 75 73 8B 92 28 03 00 00 85 D2 74 69 " +
	// 0x059: its class; the mouse's sideways movement this frame; the two classes
	"8B 0A 29 E9 8B 85 00 00 00 00 25 FF FF FF 7F 3D 00 00 80 7F 73 53 85 C0 74 4F 81 F9 00 00 00 00 " +
	"74 3E 81 F9 00 00 00 00 75 3F " +
	// 0x083: the boss camera: movement and history, times the sensitivity, against 2.0
	"66 0F 6E C0 3B 95 00 00 00 00 75 08 F3 0F 58 85 00 00 00 00 F3 0F 59 85 00 00 00 00 66 0F 7E C0 " +
	"25 FF FF FF 7F 0F 57 C0 3D 00 00 00 40 72 10 3D 00 00 80 7F 73 09 " +
	// 0x0b9: the reading becomes 1.0; back into the game
	"B8 00 00 80 3F 66 0F 6E C0 61 9D E9 00 00 00 00 CC CC CC CC CC CC CC " +
	// 0x0d0: history: where the image is, the state, the mouse captured
	"9C 60 E8 00 00 00 00 5D 81 ED 00 00 00 00 8D BD 00 00 00 00 83 BD 00 00 00 00 01 0F 85 C6 00 00 " +
	"00 " +
	// 0x0f1: no camera waiting, the boss camera in charge, a time step above 0 and below 0.12; another camera starts afresh
	"83 B9 24 03 00 00 00 0F 85 B9 00 00 00 8B 91 28 03 00 00 85 D2 0F 84 AB 00 00 00 8D 85 00 00 00 " +
	"00 39 02 0F 85 9D 00 00 00 66 0F 7E C8 85 C0 0F 8E 91 00 00 00 3D 8F C2 F5 3D 0F 83 86 00 00 00 " +
	"39 17 74 0A 89 17 31 C0 89 47 04 89 47 08 " +
	// 0x13f: this update's movement and time step into the ring
	"8B 85 00 00 00 00 25 FF FF FF 7F 3D 00 00 80 7F 72 02 31 C0 8B 4F 04 89 44 CF 10 F3 0F 11 4C CF " +
	"14 41 83 E1 1F 89 4F 04 8B 47 08 83 F8 20 73 04 40 89 47 08 " +
	// 0x173: the movements whose age will be within 0.12 s, added up
	"83 EC 20 0F 11 04 24 0F 11 54 24 10 0F 57 C0 0F 28 D1 66 0F 7E D2 81 FA 8F C2 F5 3D 77 13 49 83 " +
	"E1 1F F3 0F 58 44 CF 10 F3 0F 58 54 CF 14 48 75 E1 F3 0F 11 47 0C 0F 10 04 24 0F 10 54 24 10 83 " +
	"C4 20 EB 0D " +
	// 0x1b7: or the history emptied; on to the game's blend routine
	"31 C0 89 07 89 47 04 89 47 08 89 47 0C 61 9D E9 00 00 00 00")

// Where the fields are. Each address is relative to the image base; the code
// adds where the image is.
const (
	offBossHere    = 0x1d // first piece: the pop that follows the call of the next instruction; its own address is subtracted
	offBossCapture = 0x26 // the mouse code's capture state
	offBossRoot    = 0x33 // the game's state, from which it walks to the camera manager
	offBossMoved   = 0x5f // the game's sideways mouse movement of this frame
	offBossOwn     = 0x75 // the table of functions of the game's own camera class
	offBossAxis    = 0x7d // and of the boss camera's
	offBossCamera  = 0x89 // the state: whose history it is
	offBossRecent  = 0x93 // the state: the sum
	offBossNumber  = 0x9b // the mouse code's sensitivity
	offBossBack    = 0xc5 // back into the game, after the two instructions displaced

	offBossHere2    = 0xd7 // second piece, as above
	offBossState    = 0xe0 // the state
	offBossCapture2 = 0xe6
	offBossAxis2    = 0x10e
	offBossMoved2   = 0x141
	offBossBlend    = 0x1c7 // on to the game's blend routine

	offStateRecent = 0xc // within the state: the sum
)

// bossDisplaced is what the detour in the sector routine displaces.
const bossDisplaced = "0F 57 C9 F3 0F 10 00" // xorps xmm1, xmm1; movss xmm0, [eax]

// bossPlan is what the code relies on in the game, beyond what the camera
// plan pins already (the camera manager's update, in which the call of the
// blend routine is): the sector routine, pinned like the camera routines;
// the routine it calls for the stick's reading and the blend routine, by how
// they begin; and the boss camera's class, by the routine that makes such a
// camera and names its table, and by the class's own update routine, which
// that table has to lead to. The GOG and Steam builds give the same values
// throughout.
type bossPlan struct {
	sigSector  string // how the sector routine begins
	spanSector int
	farSector  []int
	sumSector  string
	site       int    // in it: the two instructions displaced
	root       int    // in it: the address of the game's state
	reading    int    // in it: the displacement of the call that reads the stick
	sumReading string // how the routine behind that call begins

	call     int    // in the camera manager's update: its call of the blend routine
	sumBlend string // how the blend routine begins

	sigMake    string // the routine that makes a boss camera
	offMake    int    // where in that the table is named
	slot       int    // which entry of the table is the camera's update
	sigUpdate  string // how that update begins
	spanUpdate int
	sumUpdate  string
}

var gameBoss = bossPlan{
	sigSector:  "53 8B DC 83 EC 08 83 E4 F8 83 C4 04 55 8B 6B 04 89 6C 24 04 8B EC 83 EC 24 56 8B F1 C7 45 E0 00 00 00 00 C7 45 E4 00 00 00 00 C7 45 E8 00 00 00 00 C7 45 EC 00 00 00 00 8B 86 7C 02 00 00 C1 E8 09",
	spanSector: 0x27e,
	farSector:  []int{0x7e, 0x117, 0x18a, 0x1ea},
	sumSector:  "e4c58a2de37d972d3ec22973b54bf707c1ce8edf51565fe9119a212b3fc37675",
	site:       0x82,
	root:       0x58,
	reading:    0x7e,
	sumReading: "ba4c843c12068f8023da2337f1e621c3cceb68e20a36eb560d5b1e62c714d069",

	call:     0x5a3,
	sumBlend: "416dba6782cb7a938a145128a14b8a49d0dfaa60596349ae7e3220533512aefb",

	sigMake:    "55 8B EC 6A FF 68 ?? ?? ?? ?? 64 A1 00 00 00 00 50 64 89 25 00 00 00 00 51 6A 4C E8 ?? ?? ?? ?? 8B D0 83 C4 04 89 55 F0 C7 45 FC 00 00 00 00 8B CA E8 ?? ?? ?? ?? C6 45 FC 01 C7 02 ?? ?? ?? ?? C7 45 FC FF FF FF FF 8B C2 8B 4D F4 64 89 0D 00 00 00 00 8B E5 5D C3 CC CC CC CC CC CC CC CC CC 55 8B EC 53 57 FF 75 0C 8B 7D 08 8B D9 57 E8",
	offMake:    0x3c,
	slot:       0x5c,
	sigUpdate:  "55 8B EC 6A FF 68 ?? ?? ?? ?? 64 A1 00 00 00 00 50 64 89 25 00 00 00 00 51 56 57 8B F9 83 7F 44 00 0F 84 52 01 00 00 A1 ?? ?? ?? ??",
	spanUpdate: 0x18b,
	sumUpdate:  "96ab940f02bfa56574a8262af892e7e20fe8993a2f3b8b15916f35bb47f3d4dd",
}

// boss is what resolveBoss checks against; tests point it at a synthetic image.
var boss = gameBoss

// bossLayout is where the two detours and the things the code reaches are, in
// one image, relative to the image base.
type bossLayout struct {
	site  uint32 // the detour in the sector routine
	call  uint32 // the camera manager's call of the blend routine
	blend uint32 // the blend routine
	axis  uint32 // the boss camera class's table of functions
}

// resolveBoss finds all of that in an image that carries neither the camera
// code nor this, given the camera routines found there. Any missing, repeated
// or inconsistent match is an error.
func resolveBoss(p *peImage, c cameraLayout) (bossLayout, error) {
	var bl bossLayout
	relocs, e := p.relocations()
	if e != nil {
		return bl, e
	}
	r := &resolver{p: p, relocs: relocs}
	k := boss
	fn := r.unique("camera sector", k.sigSector)
	r.pinned("camera sector", r.sum(fn, k.spanSector, k.farSector...), k.sumSector)
	r.callee("stick reading", fn+uint32(k.reading), k.sumReading)
	if r.err != nil {
		return bl, r.err
	}
	bl.site = fn + uint32(k.site)
	if !p.matchAt(compileSig(bossDisplaced), bl.site) {
		return bl, fmt.Errorf("camera sector code at the hook does not match")
	}
	// The code finds the camera manager as the sector routine does, and as the
	// rest of the camera code does: through the game's state.
	if root := r.address("game state in camera sector", fn+uint32(k.root), true); r.err == nil && root != c.root {
		return bl, fmt.Errorf("the camera sector routine and the camera routines do not read the same game state")
	}
	// The call is in the camera manager's update, which the camera plan has
	// pinned, displacement and all; it leads to the blend routine.
	bl.call = c.manager + uint32(k.call)
	at, e := p.off(int(bl.call), 5)
	if e != nil || p.b[at] != 0xe8 {
		return bl, fmt.Errorf("the camera manager does not call its blend routine where expected")
	}
	bl.blend = bl.call + 5 + u32(p.b, at+1)
	r.callee("blend", bl.call+1, k.sumBlend)
	// The boss camera's class: the table its maker names, whose update entry
	// is the class's own update routine.
	mk := r.unique("boss camera class", k.sigMake)
	bl.axis = r.address("boss camera class table", mk+uint32(k.offMake), false)
	up := r.unique("boss camera update", k.sigUpdate)
	r.pinned("boss camera update", r.sum(up, k.spanUpdate), k.sumUpdate)
	if r.err != nil {
		return bl, r.err
	}
	slot := bl.axis + uint32(k.slot)
	at, e = p.off(int(slot), 4)
	if e != nil || !r.relocated(slot) || u32(p.b, at) != p.base+up {
		return bl, fmt.Errorf("the boss camera class's table does not lead to its update routine")
	}
	if bl.axis == c.table {
		return bl, fmt.Errorf("the boss camera's class is the game's own camera class")
	}
	return bl, nil
}

// bossPlaces is where the code and what it reads of the patcher's own are.
type bossPlaces struct {
	at, state       uint32 // the two pieces and their state
	capture, number uint32 // the mouse code's capture state and its sensitivity
}

// bossCode fills in the two pieces for where they are, where their data is,
// and the game's addresses.
func bossCode(at bossPlaces, bl bossLayout, c cameraLayout, l nativeLayout) []byte {
	m := codeBuilder{rva: at.at, b: bytes.Clone(bossTemplate)}
	put32(m.b, offBossHere+3, at.at+offBossHere)
	put32(m.b, offBossCapture, at.capture)
	put32(m.b, offBossRoot, c.root)
	put32(m.b, offBossMoved, l.dx)
	put32(m.b, offBossOwn, c.table)
	put32(m.b, offBossAxis, bl.axis)
	put32(m.b, offBossCamera, at.state)
	put32(m.b, offBossRecent, at.state+offStateRecent)
	put32(m.b, offBossNumber, at.number)
	m.rel(offBossBack, bl.site+uint32(len(compileSig(bossDisplaced).b)))

	put32(m.b, offBossHere2+3, at.at+offBossHere2)
	put32(m.b, offBossState, at.state)
	put32(m.b, offBossCapture2, at.capture)
	put32(m.b, offBossAxis2, bl.axis)
	put32(m.b, offBossMoved2, l.dx)
	m.rel(offBossBlend, bl.blend)
	return m.b
}

// bossDetours writes the two redirections into out: a jump over the two
// instructions in the sector routine, and the camera manager's call led to
// the second piece instead of the blend routine.
func bossDetours(p *peImage, out []byte, bl bossLayout, at uint32) error {
	old := compileSig(bossDisplaced)
	off, e := p.off(int(bl.site), len(old.b))
	if e != nil || !old.matches(p.b[off:]) {
		return fmt.Errorf("hook signature mismatch")
	}
	j := bytes.Repeat([]byte{0x90}, len(old.b))
	j[0] = 0xe9
	put32(j, 1, at-(bl.site+5))
	copy(out[off:], j)
	return redirect(p, out, bl.call+1, bl.blend, at+offBossHistory)
}

// bossUndo reads back, from the two pieces themselves and from where the
// camera code's detours are, what bossDetours changed: where the jump is and
// what it displaced, and where the call is and where it led.
func bossUndo(piece []byte, at uint32, cameraSites [9]uint32) (site uint32, displaced []byte, call uint32, blend uint32) {
	displaced = bytes.Clone(compileSig(bossDisplaced).b)
	site = branchTarget(piece, offBossBack, at+offBossBack) - uint32(len(displaced))
	blend = branchTarget(piece, offBossBlend, at+offBossBlend)
	manager := cameraSites[hookScript] - uint32(camera.site[hookScript])
	call = manager + uint32(boss.call)
	return
}
