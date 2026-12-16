package main

import (
	"bytes"
	"fmt"
)

// Default controls. The game holds two tables of fourteen key ids: one used
// when the keyboard layout is French, one otherwise. A routine copies the right
// table into the settings when they are first created and when the player
// chooses Restore Defaults. Putting a modern layout into the tables changes what
// those two give. It does not touch a settings file that already exists.

const controlsName = "Modern controls: default key bindings"

// The routine: GetKeyboardLayout(0), three French layout ids, then one copy
// loop per table. The table addresses are the operands at +32h and +52h.
const (
	sigDefaults    = "53 56 57 6A 00 8B F1 FF 15 ?? ?? ?? ?? 0F B7 C0 3D 0C 04 00 00 74 2F 3D 0C 08 00 00 74 28 3D 0C 18 00 00 74 21 8D 56 3C 33 C9 66 0F 1F 44 00 00 8B 81 ?? ?? ?? ?? 8D 52 04 83 C1 04 89 42 FC 83 F9 38 72 EC EB 1E 8D 56 3C 33 C9 0F 1F 44 00 00 8B 81 ?? ?? ?? ?? 8D 52 04 83 C1 04 89 42 FC 83 F9 38 72 EC"
	offOtherTable  = 0x32
	offFrenchTable = 0x52
)

// Fourteen actions, in the game's order: forward, back, left, right, punch,
// kick, grab, jump, switch character, Idefix, zoom in, zoom out, camera left,
// camera right.
type keyTable [14]uint32

func (k keyTable) bytes() []byte {
	out := make([]byte, 0, 4*len(k))
	for _, id := range k {
		out = append(out, b32(id)...)
	}
	return out
}

// Key ids are the game's own, as its key-to-virtual-key routine maps them:
// 01-1A are A-Z, 1C and 1D the digits 1 and 2, 3B-3E up, down, left and right,
// 4B Shift, 4E Space, 4F Tab, 55 and 56 the left and right mouse buttons, 5C and
// 5D wheel up and down.
var (
	// As shipped: arrows; D, S, A; Space; Shift; V; W, Z; Q, E.
	stockOther = keyTable{0x3b, 0x3c, 0x3d, 0x3e, 0x04, 0x13, 0x01, 0x4e, 0x4b, 0x16, 0x17, 0x1a, 0x11, 0x05}
	// As shipped for French layouts: Q to grab, Z and W to zoom, A for camera left.
	stockFrench = keyTable{0x3b, 0x3c, 0x3d, 0x3e, 0x04, 0x13, 0x11, 0x4e, 0x4b, 0x16, 0x1a, 0x17, 0x01, 0x05}
	// W S A D; mouse buttons; Shift; Space; Tab; E; wheel; 1 and 2.
	modernOther = keyTable{0x17, 0x13, 0x01, 0x04, 0x55, 0x56, 0x4b, 0x4e, 0x4f, 0x05, 0x5c, 0x5d, 0x1c, 0x1d}
	// The same with Z Q S D, which is where those keys are on an AZERTY keyboard.
	modernFrench = keyTable{0x1a, 0x13, 0x11, 0x04, 0x55, 0x56, 0x4b, 0x4e, 0x4f, 0x05, 0x5c, 0x5d, 0x1c, 0x1d}
)

// controlsStatus reports the fifth row: available while both tables hold the
// game's own layout, installed when both hold the modern one, and otherwise not
// offered, so that someone else's edit of the tables is left alone.
func controlsStatus(b []byte) Fix {
	f := Fix{Name: controlsName, Status: unsupported, Detail: "Not a readable executable."}
	p, e := parsePE(b)
	if e != nil {
		return f
	}
	hits := p.find(compileSig(sigDefaults))
	if len(hits) != 1 {
		f.Detail = fmt.Sprintf("Expected the default-controls routine once; found %d.", len(hits))
		return f
	}
	relocs, e := p.relocations()
	if e != nil {
		f.Detail = "Not offered for this executable: " + e.Error() + "."
		return f
	}
	r := &resolver{p: p, relocs: relocs}
	other := r.address("default table", hits[0]+offOtherTable, false)
	french := r.address("French default table", hits[0]+offFrenchTable, false)
	if r.err != nil {
		f.Detail = "Not offered for this executable: " + r.err.Error() + "."
		return f
	}
	const size = 4 * len(keyTable{})
	oo, e1 := p.off(int(other), size)
	fo, e2 := p.off(int(french), size)
	if e1 != nil || e2 != nil || overlap(oo, size, fo, size) {
		f.Detail = "Not offered for this executable: the default tables are not two separate pieces of initialised data."
		return f
	}
	holds := func(o, fr keyTable) bool {
		return bytes.Equal(b[oo:oo+size], o.bytes()) && bytes.Equal(b[fo:fo+size], fr.bytes())
	}
	switch {
	case holds(modernOther, modernFrench):
		f.Status = applied
		f.Detail = "Both default tables hold the modern layout."
	case holds(stockOther, stockFrench):
		f.Status = ready
		f.Detail = fmt.Sprintf("The game's own default tables found at file offsets 0x%X and 0x%X.", fo, oo)
		f.Edits = []Edit{{oo, modernOther.bytes()}, {fo, modernFrench.bytes()}}
	default:
		f.Detail = "The default tables hold neither the game's layout nor this patcher's, so they are left alone."
	}
	return f
}
