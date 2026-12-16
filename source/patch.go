package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf16"
)

const exeName = "oXXL2Game.exe"
const version = "0.1.16-beta"
const maxFile = 256 << 20
const (
	ready       = "Available"
	applied     = "Already applied"
	unsupported = "Unsupported"
)

type Fix struct {
	Name, Status, Detail string
	Edits                []Edit
	Update               bool // ready, and part of it is installed already: Apply adds the rest
	Sections             bool // ready, and installing it puts code into the sections the patcher adds (inject.go)
	Replaces             bool // ready, and installing it takes the low frame rate workaround out
}
type Edit struct {
	Off  int
	Data []byte
}
type Analysis struct {
	Fixes  [4]Fix // keyboard, gameplay updates, engine timing, 4 GB flag
	Signed bool
}
type section struct {
	rva, raw, size int // size is the size in the file
	vsize, hdr     int // the size in memory, and where the section's header is in the file
	exec           bool
	name           string
}
type peImage struct {
	b                                []byte
	opt, optSize, charOff, headerEnd int
	base                             uint32
	sections                         []section
	dirs                             uint32
	certOff, certSize                int
}

func span(b []byte, o, n int) bool { return o >= 0 && n >= 0 && o <= len(b) && n <= len(b)-o }
func u16(b []byte, o int) uint16   { return binary.LittleEndian.Uint16(b[o : o+2]) }
func u32(b []byte, o int) uint32   { return binary.LittleEndian.Uint32(b[o : o+4]) }
func b32(v uint32) []byte          { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func parsePE(b []byte) (*peImage, error) {
	bad := func(s string) (*peImage, error) { return nil, fmt.Errorf("invalid or unsupported PE: %s", s) }
	if !span(b, 0, 64) || u16(b, 0) != 0x5a4d {
		return bad("MZ header")
	}
	h := int(u32(b, 60))
	if !span(b, h, 24) || u32(b, h) != 0x4550 || u16(b, h+4) != 0x14c {
		return bad("expected x86 executable")
	}
	n, os := int(u16(b, h+6)), int(u16(b, h+20))
	o := h + 24
	c := u16(b, h+22)
	if n < 1 || n > 96 || os < 96 || !span(b, o, os) || u16(b, o) != 0x10b || c&0x2002 != 2 || !span(b, o+os, n*40) {
		return bad("PE32 headers")
	}
	p := &peImage{b: b, opt: o, optSize: os, charOff: h + 22, base: u32(b, o+28), dirs: u32(b, o+92), headerEnd: max(int(u32(b, o+60)), o+os+n*40)}
	if p.headerEnd > len(b) {
		return bad("header size")
	}
	if p.dirs > uint32((os-96)/8) {
		return bad("directory count")
	}
	// The sections must lie in memory the way the PE format requires of an image
	// (addresses ascending, adjacent and on the section alignment): the first one
	// after the headers, each of the others where the one before it ends, rounded
	// up to the section alignment, and none reaching past the image size. That
	// rules out sections that overlap in memory, are out of order or leave a gap.
	// The part of a section that is in the file must also fit in its extent in
	// memory. In an image that fails this, an address does not map to one place in
	// the file, so nothing is offered for it. Sums are made in 64 bits.
	align, image := uint64(u32(b, o+32)), uint64(u32(b, o+56))
	if align == 0 || align&(align-1) != 0 {
		return bad("section alignment")
	}
	up := func(v uint64) uint64 { return (v + align - 1) &^ (align - 1) }
	next := up(uint64(u32(b, o+60)))
	for i := 0; i < n; i++ {
		s := o + os + i*40
		v := section{rva: int(u32(b, s+12)), raw: int(u32(b, s+20)), size: int(u32(b, s+16)), hdr: s, exec: u32(b, s+36)&0x20000000 != 0, name: strings.TrimRight(string(b[s:s+8]), "\x00")}
		extent := uint64(u32(b, s+8)) // the size in memory; the size in the file stands in when it is not given
		if extent == 0 {
			extent = uint64(v.size)
		}
		v.vsize = int(extent)
		if extent == 0 || uint64(v.rva) != next || up(next+extent) > image || uint64(v.size) > up(extent) {
			return bad("section layout (sections overlap, are out of order or do not fill the image as the PE format requires)")
		}
		next = up(next + extent)
		if v.size > 0 && (!span(b, v.raw, v.size) || v.raw < p.headerEnd) {
			return bad("section range")
		}
		if v.size == 0 {
			// No raw data: the pointer field is meaningless and may lie beyond the
			// file, so never let it be used to slice the image.
			v.raw = 0
		}
		for _, old := range p.sections {
			if v.size > 0 && old.size > 0 && (overlap(v.raw, v.size, old.raw, old.size) || overlap(v.rva, v.size, old.rva, old.size)) {
				return bad("overlapping sections")
			}
		}
		p.sections = append(p.sections, v)
	}
	if p.dirs >= 5 {
		p.certOff = int(u32(b, o+128))
		p.certSize = int(u32(b, o+132))
	}
	return p, nil
}
func overlap(a, n, b, m int) bool { return a < b+m && b < a+n }
func (p *peImage) off(r, n int) (int, error) {
	for _, s := range p.sections {
		if r >= s.rva && n >= 0 && r-s.rva <= s.size && n <= s.size-(r-s.rva) {
			return s.raw + r - s.rva, nil
		}
	}
	return 0, fmt.Errorf("unmapped RVA %X", r)
}
func (p *peImage) str(r int) (string, error) {
	for _, s := range p.sections {
		if r >= s.rva && r-s.rva < s.size {
			start := s.raw + r - s.rva
			end := min(s.raw+s.size, start+512)
			i := bytes.IndexByte(p.b[start:end], 0)
			if i >= 0 {
				return string(p.b[start : start+i]), nil
			}
		}
	}
	return "", fmt.Errorf("invalid import string")
}
func wide(s string) []byte {
	v := utf16.Encode([]rune(s))
	b := make([]byte, len(v)*2)
	for i, x := range v {
		binary.LittleEndian.PutUint16(b[2*i:], x)
	}
	return b
}
func (p *peImage) identity() bool {
	for _, s := range p.sections {
		if s.name == ".rsrc" && s.size > 0 {
			d := p.b[s.raw : s.raw+s.size]
			for _, name := range []string{"Astérix & Obélix XXL 2", "Asterix & Obelix XXL 2", "Astérix et Obélix XXL 2"} {
				if bytes.Contains(d, wide(name)) {
					return true
				}
			}
		}
	}
	return false
}
func hexbytes(s string) []byte {
	b, e := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if e != nil {
		panic(e)
	}
	return b
}

// The routine every worker thread of the game's scheduler starts in: as
// shipped (perfOld), and with the low frame rate workaround ccollomb published
// in 2020 (perfNew), which makes its first three bytes a bare return, so that
// no worker ever runs. Versions before 0.1.14 installed the workaround. This
// version only recognises it: the engine timing fix replaces it and puts the
// original three bytes back (pacing.go). Nothing writes perfNew any more.
var perfOld = hexbytes("55 8b ec 56 8b 75 08 8b 06 80 38 00 74 0f")
var perfNew = hexbytes("c2 04 00 56 8b 75 08 8b 06 80 38 00 74 0f")

// What threadEntry finds.
const (
	threadsUnknown    = iota // neither form, or more than one candidate
	threadsOriginal          // as shipped
	threadsWorkaround        // with the low frame rate workaround
)

// The known keyboard polling loop, with relocated addresses and call displacement masked.
// The first absolute operand is checked against the specific import slot as well.
var pollPattern = "8b 1d ?? ?? ?? ?? b8 01 00 00 00 89 45 08 bf ?? ?? ?? ?? 0f 1f 40 00 8b c8 e8 ?? ?? ?? ?? 85 c0 74 ?? 50 ff d3 8b 0d ?? ?? ?? ?? 66 8b d8 c1 eb 0f 80 e3 01"

func (p *peImage) pollSlots() []uint32 {
	parts := strings.Fields(pollPattern)
	pat := make([]byte, len(parts))
	mask := make([]bool, len(parts))
	for i, x := range parts {
		if x != "??" {
			pat[i] = hexbytes(x)[0]
			mask[i] = true
		}
	}
	var hits []uint32
	for _, s := range p.sections {
		if !s.exec {
			continue
		}
		b := p.b[s.raw : s.raw+s.size]
		for at := 0; at+len(pat) <= len(b); {
			k := bytes.Index(b[at:], pat[:2])
			if k < 0 {
				break
			}
			at += k
			if at+len(pat) > len(b) {
				break
			}
			ok := true
			for i, v := range pat {
				if mask[i] && b[at+i] != v {
					ok = false
					break
				}
			}
			if ok {
				hits = append(hits, u32(b, at+2))
			}
			at++
		}
	}
	return hits
}

// threadEntry finds the routine the scheduler's worker threads start in: which
// of its two forms the executable has, and at which file offset. One of the two
// signatures must occur, exactly once, in executable code.
func (p *peImage) threadEntry() (state, off int, detail string) {
	var hits []int
	for _, s := range p.sections {
		if !s.exec {
			continue
		}
		b := p.b[s.raw : s.raw+s.size]
		for j, pat := range [][]byte{perfOld, perfNew} {
			for start := 0; start < len(b); {
				i := bytes.Index(b[start:], pat)
				if i < 0 {
					break
				}
				i += start
				hits = append(hits, s.raw+i)
				state = threadsOriginal + j
				start = i + 1
			}
		}
	}
	if len(hits) != 1 {
		return threadsUnknown, 0, fmt.Sprintf("Expected the scheduler's thread entry routine once, as shipped or with the low frame rate workaround; found %d.", len(hits))
	}
	if state == threadsWorkaround {
		return state, hits[0], fmt.Sprintf("The low frame rate workaround is at file offset 0x%X.", hits[0])
	}
	return state, hits[0], fmt.Sprintf("The scheduler's thread entry routine is as shipped, at file offset 0x%X.", hits[0])
}

type thunk struct {
	name     string
	value    uint32
	ilt, iat int
	iatRVA   uint32
}

func (p *peImage) userImports() ([]thunk, error) { return p.imports("user32.dll") }

// imports lists what the image imports from one library, slot by slot. The
// library must have exactly one descriptor, not bound, whose two tables agree.
func (p *peImage) imports(library string) ([]thunk, error) {
	lib := strings.ToUpper(strings.TrimSuffix(strings.ToLower(library), ".dll"))
	if p.dirs < 2 {
		return nil, fmt.Errorf("missing import directory")
	}
	r, n := int(u32(p.b, p.opt+104)), int(u32(p.b, p.opt+108))
	if r == 0 || n < 20 || n > len(p.b) {
		return nil, fmt.Errorf("invalid import directory")
	}
	var entries []thunk
	found := 0
	terminated := false
	for i := 0; i+20 <= n; i += 20 {
		d, e := p.off(r+i, 20)
		if e != nil {
			return nil, e
		}
		a, t, fw, name, iat := u32(p.b, d), u32(p.b, d+4), u32(p.b, d+8), u32(p.b, d+12), u32(p.b, d+16)
		if a|t|fw|name|iat == 0 {
			terminated = true
			break
		}
		if name == 0 || iat == 0 {
			return nil, fmt.Errorf("malformed import descriptor")
		}
		dll, e := p.str(int(name))
		if e != nil {
			return nil, e
		}
		if !strings.EqualFold(dll, library) {
			continue
		}
		found++
		if found != 1 || a == 0 || a == iat || t != 0 {
			return nil, fmt.Errorf("ambiguous or bound %s import table", lib)
		}
		end := false
		for j := 0; j < 16384; j++ {
			l, e := p.off(int(a)+4*j, 4)
			if e != nil {
				return nil, e
			}
			v, e := p.off(int(iat)+4*j, 4)
			if e != nil {
				return nil, e
			}
			if l == v {
				return nil, fmt.Errorf("overlapping import slots")
			}
			x := u32(p.b, l)
			if x != u32(p.b, v) {
				return nil, fmt.Errorf("import tables differ")
			}
			if x == 0 {
				end = true
				break
			}
			s := "#ordinal"
			if x&0x80000000 == 0 {
				s, e = p.str(int(x) + 2)
				if e != nil {
					return nil, e
				}
			}
			entries = append(entries, thunk{s, x, l, v, iat + uint32(j*4)})
		}
		if !end {
			return nil, fmt.Errorf("unterminated %s thunks", lib)
		}
	}
	if !terminated || found != 1 {
		return nil, fmt.Errorf("missing or ambiguous %s descriptor", lib)
	}
	return entries, nil
}

// Modifier keys, the second part of the keyboard fix. One routine decides
// whether an action is held. It walks the action's three bindings; a binding is
// a key and the modifiers it goes with (none for an ordinary key, its own for
// Shift, Ctrl or Alt), and the routine accepts a binding only if the modifiers
// held at that moment are exactly those. So every ordinary key stops working
// while Shift, Ctrl or Alt is down, and an action on a modifier key lets go when
// a second modifier is pressed.
//
// The correction replaces the comparison with a weaker one: a binding is
// accepted when the modifiers it asks for are held, whatever else is. Skipping
// the comparison altogether would be two bytes instead of eleven, but the game
// has three shortcuts of its own that need Alt or Ctrl+Shift (on P and F), and
// they would then answer to the bare key.
//
// The routine is matched whole, with only its three addresses left open. The
// eleven bytes on the second line are the ones replaced:
//
//	not dl ; and dl,bl ; test dl,7 ; je <test the key> ; jmp <next binding>
//
// dl holds the modifiers held now (the instruction before is left as it is),
// bl the modifiers the binding asks for.
const heldRoutine = "80 79 64 00 74 07 C6 41 64 00 B0 01 C3 A0 ?? ?? ?? ?? 56 57 8D 71 0D 33 FF 8A 0D ?? ?? ?? ?? 53 8A 6E FF 84 ED 74 4B 8A 1E 8A D1 " +
	"8A E3 80 E2 01 80 E4 01 3A E2 75 " +
	"12 8A D3 32 D1 F6 C2 02 75 09 8A D3 32 D1 F6 C2 04 74 19 8A D0 80 E2 01 3A E2 75 20 8A D3 32 D0 F6 C2 02 75 17 32 D8 F6 C3 04 75 10 " +
	"0F B6 D5 8D 14 52 F6 04 95 ?? ?? ?? ?? 04 75 0F 47 83 C6 02 83 FF 03 72 A5 5B 5F 32 C0 5E C3 5B 5F B0 01 5E C3"

const heldAt = 0x2b // where the replaced bytes are in the routine

var heldNew = hexbytes("F6 D2 22 D3 F6 C2 07 74 2E EB 3C")

// heldCorrected is the routine as it reads once corrected.
func heldCorrected() string {
	f := strings.Fields(heldRoutine)
	for i, v := range heldNew {
		f[heldAt+i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(f, " ")
}

// modifiers reports on the second part of the keyboard fix.
func (p *peImage) modifiers() (string, []Edit, string) {
	stock, done := p.find(compileSig(heldRoutine)), p.find(compileSig(heldCorrected()))
	switch {
	case len(stock) == 1 && len(done) == 0:
		off, _ := p.off(int(stock[0])+heldAt, len(heldNew)) // inside the match, so always mapped
		return ready, []Edit{{off, heldNew}}, fmt.Sprintf("Modifier-key test found once; correction at file offset 0x%X.", off)
	case len(stock) == 0 && len(done) == 1:
		return applied, nil, "Modifier-key test corrected."
	}
	return unsupported, nil, fmt.Sprintf("Modifier-key test not recognised (%d matches) and left as it is.", len(stock)+len(done))
}

// keyboard is the first row: the import redirect, and with it the modifier-key
// correction wherever that routine is recognised. A game that has the first
// part and not the second, which is every game patched before 0.1.11, reads as
// ready, and Apply adds the second part.
func (p *peImage) keyboard(slots []uint32) Fix {
	f := p.keyboardImport(slots)
	if f.Status == unsupported {
		return f
	}
	status, edits, detail := p.modifiers()
	f.Detail += " " + detail
	if status == ready {
		f.Update = f.Status == applied
		f.Status = ready
		f.Edits = append(f.Edits, edits...)
	}
	return f
}

func (p *peImage) keyboardImport(slots []uint32) Fix {
	f := Fix{Name: "Keyboard input fix", Status: unsupported}
	if len(slots) != 1 {
		f.Detail = fmt.Sprintf("Expected one known polling loop; found %d.", len(slots))
		return f
	}
	ts, e := p.userImports()
	if e != nil {
		f.Detail = e.Error()
		return f
	}
	var a, k []thunk
	var target *thunk
	for i, t := range ts {
		if uint64(p.base)+uint64(t.iatRVA) == uint64(slots[0]) {
			target = &ts[i]
		}
		switch t.name {
		case "GetAsyncKeyState":
			a = append(a, t)
		case "GetKeyState":
			k = append(k, t)
		}
	}
	if target == nil {
		f.Detail = "Polling loop does not reference a USER32 import slot."
		return f
	}
	if target.name == "GetKeyState" {
		f.Status = applied
		f.Detail = "Known polling loop already calls GetKeyState (original provenance unknown)."
		return f
	}
	if len(a) != 1 || len(k) != 1 || target.name != "GetAsyncKeyState" {
		f.Detail = "Expected unique keyboard imports and a matching polling reference."
		return f
	}
	f.Status = ready
	f.Detail = "Known polling loop and unique USER32 imports verified."
	f.Edits = []Edit{{a[0].ilt, b32(k[0].value)}, {a[0].iat, b32(k[0].value)}}
	return f
}
func analyze(b []byte) (Analysis, error) {
	p, e := parsePE(b)
	if e != nil {
		return Analysis{}, e
	}
	slots := p.pollSlots()
	threads, _, _ := p.threadEntry()
	if !p.identity() && !(len(slots) == 1 && threads != threadsUnknown) {
		return Analysis{}, fmt.Errorf("Cannot establish XXL 2 (2018) identity from product metadata or matching engine signatures.")
	}
	kbd := p.keyboard(slots)
	laa := Fix{Name: "Extended memory support (4 GB)", Status: ready, Detail: "Allows up to 4 GB of virtual address space on 64-bit Windows."}
	c := u16(b, p.charOff)
	switch {
	case c&0x20 != 0:
		laa.Status = applied
		laa.Detail = "Large Address Aware already enabled."
	case kbd.Status == unsupported && threads == threadsUnknown:
		// The product name alone is not enough to edit the header of a build
		// that neither code signature recognises.
		laa.Status = unsupported
		laa.Detail = "Build not recognised by either code signature; header flag left unchanged."
	default:
		laa.Edits = []Edit{{p.charOff, []byte{byte(c | 0x20), byte(c >> 8)}}}
	}
	pace, _ := p.pacing()
	return Analysis{Fixes: [4]Fix{kbd, p.pump(), pace, laa}, Signed: p.certOff != 0 || p.certSize != 0}, nil
}
func buildPatch(b []byte, a Analysis, selected [4]bool) ([]byte, []string, error) {
	out := bytes.Clone(b)
	var names []string
	var edits []Edit
	sections := false
	for i, f := range a.Fixes {
		if !selected[i] || f.Status != ready {
			continue
		}
		for _, ed := range f.Edits {
			if !span(out, ed.Off, len(ed.Data)) {
				return nil, nil, fmt.Errorf("invalid edit")
			}
			for _, prev := range edits {
				if overlap(ed.Off, len(ed.Data), prev.Off, len(prev.Data)) {
					return nil, nil, fmt.Errorf("overlapping edits")
				}
			}
			copy(out[ed.Off:], ed.Data)
			edits = append(edits, ed)
		}
		names = append(names, f.Name)
		sections = sections || f.Sections
	}
	// Last, what goes into the added sections: nothing above changes the
	// size of the file or anything those sections are built from.
	if sections {
		var e error
		if out, e = withTimer(out); e != nil {
			return nil, nil, e
		}
	}
	return out, names, nil
}

// Core-fix helpers. The UI's selection logic (required and optional items) lives in options.go.
func bundleCount(a Analysis) int {
	n := 0
	for _, f := range a.Fixes {
		if f.Status == ready {
			n++
		}
	}
	return n
}
func allInstalled(a Analysis) bool {
	for _, f := range a.Fixes {
		if f.Status != applied {
			return false
		}
	}
	return true
}
func displayStatus(f Fix) string {
	switch f.Status {
	case ready:
		if f.Update {
			return "Update ready"
		}
		return "Ready to install"
	case applied:
		return "Installed"
	default:
		return "Unsupported"
	}
}
func buildBundle(b []byte, a Analysis) ([]byte, []string, error) {
	return buildSelected(b, a, [4]bool{true, true, true, true})
}

// buildSelected applies the selected compatible core fixes and re-analyses the
// result: every fix it installed must now read as installed, and every fix it
// was asked to leave alone must read exactly as it did before.
func buildSelected(b []byte, a Analysis, selected [4]bool) ([]byte, []string, error) {
	out, names, e := buildPatch(b, a, selected)
	if e != nil || len(names) == 0 {
		return out, names, e
	}
	after, e := analyze(out)
	if e != nil {
		return nil, nil, e
	}
	for i, f := range a.Fixes {
		want := f.Status
		if f.Status == ready && selected[i] {
			want = applied
		}
		if want != unsupported && after.Fixes[i].Status != want {
			return nil, nil, fmt.Errorf("cannot verify %s after patching", f.Name)
		}
	}
	return out, names, nil
}
