package main

import (
	"fmt"
	"slices"
	"strings"
)

// Gameplay updates. The game's message pump is called once for every pass of
// its main loop. In the mode the game runs in it looks for a window message
// with PeekMessage: if there is one it dispatches it and returns, and only if
// there is none does it run the engine update. A key that is held down sends
// repeat messages, so while a direction key is held a good part of the passes
// go to a message and the game is not advanced in them: on screen the picture
// is delivered evenly and the movement in it is not. The maintainer measured it
// on Windows (14 December 2026): with a direction key held, 301 of 886 passes
// had no gameplay update; with the correction, none of 1,379.
//
// The correction is the maintainer's, and is used here exactly: fifteen bytes
// in three places. The routine's seven-byte way out is copied into the padding
// before the routine. Where it stood, after a message has been dispatched, the
// routine now returns only for WM_QUIT and otherwise goes on to the check it
// already has for the no-message case, which runs the engine update in that
// mode. Nothing is added to the file and no address is involved: the three
// jumps are relative.
//
//	entry-9  mov al, bl / pop ebx / mov esp, ebp / pop ebp / ret   (was padding)
//	  ...    the routine as shipped, up to the call of DispatchMessageA
//	+56      test bl, bl          ; bl is 0 after WM_QUIT
//	+58      je   entry-9
//	+5A      jmp  +5D
//	+5C      nop
//	+5D      cmp  byte [mode], 1  ; as shipped
//	+64      jne  entry-9         ; was: jne +56
//	+66      call <engine update> ; as shipped
const pumpName = "Gameplay update fix"

// The pump as shipped, with the end of the routine before it (ret 8) and the
// nine bytes of padding between them. Open are the addresses: the mode byte
// (twice), the four import slots and the engine update.
const sigPump = "C2 08 00 CC CC CC CC CC CC CC CC CC " +
	"55 8B EC 83 EC 1C 8D 45 E4 53 B3 01 38 1D ?? ?? ?? ?? 75 11 " +
	"6A 03 6A 00 6A 00 6A 00 50 FF 15 ?? ?? ?? ?? EB 0D " +
	"6A 00 6A 00 6A 00 50 FF 15 ?? ?? ?? ?? " +
	"85 C0 74 27 33 C0 0F B6 DB 83 7D E8 12 0F 44 D8 " +
	"8D 45 E4 50 FF 15 ?? ?? ?? ?? 8D 45 E4 50 FF 15 ?? ?? ?? ?? " +
	"8A C3 5B 8B E5 5D C3 80 3D ?? ?? ?? ?? 01 75 F0 " +
	"E8 ?? ?? ?? ?? 5B 8B E5 5D C3"

const (
	pumpEntry  = 12   // the routine starts this far into the signature
	pumpLength = 0x70 // and is this long
)

// The three places the correction writes to, counted from the start of the
// signature, with what is there as shipped and what the correction puts there.
var pumpEdits = [3]struct {
	at       int
	old, new string
}{
	{pumpEntry - 9, "CC CC CC CC CC CC CC", "8A C3 5B 8B E5 5D C3"},
	{pumpEntry + 0x56, "8A C3 5B 8B E5 5D C3", "84 DB 74 9D EB 01 90"},
	{pumpEntry + 0x64, "75 F0", "75 91"},
}

// The addresses in the routine, counted from its entry: which import slot each
// call goes through, and the two uses of the mode byte.
var pumpImports = [4]struct {
	at   uint32
	name string
}{{0x1F, "PeekMessageA"}, {0x2E, "GetMessageA"}, {0x48, "TranslateMessage"}, {0x52, "DispatchMessageA"}}

const (
	pumpMode1, pumpMode2 = 0x0E, 0x5F
	pumpCall             = 0x66 // call <engine update>
)

// What follows the one call of the pump: test al, al / jne +4.
const sigPumpCaller = "84 C0 75 04"

// pumpForm is the signature of the pump in one of its two whole forms: as
// shipped, or with all three places corrected. With loose, the three places are
// left open, which finds a pump that is in neither form.
func pumpForm(corrected, loose bool) signature {
	t := strings.Fields(sigPump)
	for _, ed := range pumpEdits {
		with := strings.Fields(ed.old)
		if corrected {
			with = strings.Fields(ed.new)
		}
		for i, x := range with {
			if loose {
				x = "??"
			}
			t[ed.at+i] = x
		}
	}
	return compileSig(strings.Join(t, " "))
}

// pump reports on the correction of the message pump. It is offered for the
// whole routine as shipped, reported as installed for the whole routine as
// corrected, and in every other case nothing is offered and nothing written.
func (p *peImage) pump() Fix {
	f := Fix{Name: pumpName, Status: unsupported}
	shipped, corrected := p.find(pumpForm(false, false)), p.find(pumpForm(true, false))
	if len(shipped)+len(corrected) != 1 {
		f.Detail = fmt.Sprintf("Expected the game's message pump once, as shipped or as corrected; found %d.", len(shipped)+len(corrected))
		if n := len(p.find(pumpForm(false, true))); len(shipped)+len(corrected) == 0 && n > 0 {
			f.Detail = "The game's message pump is neither as shipped nor as this fix leaves it (part of it has been changed), so it is left alone."
		}
		return f
	}
	window := append(shipped, corrected...)[0]
	entry := window + pumpEntry
	at, _ := p.off(int(window), pumpEntry+pumpLength) // matched, so mapped
	word := func(rel uint32) uint32 { return u32(p.b, at+pumpEntry+int(rel)) }

	// The four calls go through the USER32 imports of those names.
	user, e := p.userImports()
	if e != nil {
		f.Detail = e.Error()
		return f
	}
	operands := []uint32{entry + pumpMode1, entry + pumpMode2}
	for _, im := range pumpImports {
		s, ok := slot(user, im.name)
		if !ok || uint64(word(im.at)) != uint64(p.base)+uint64(s) {
			f.Detail = "The message pump does not call " + im.name + " through its USER32 import where expected."
			return f
		}
		operands = append(operands, entry+im.at)
	}
	// Both uses of the mode byte name the same byte, in data that can be written.
	mode, writable := word(pumpMode1), false
	if mode >= p.base {
		flags, ok := p.sectionFlags(mode - p.base)
		writable = ok && flags&0x80000000 != 0
	}
	if mode != word(pumpMode2) || !writable {
		f.Detail = "The message pump's two mode checks do not read one byte of writable data."
		return f
	}
	// The engine update it calls is code, outside the routine.
	update := entry + pumpCall + 5 + word(pumpCall+1)
	if flags, ok := p.sectionFlags(update); !ok || flags&0x20000000 == 0 || update >= window && update < entry+pumpLength {
		f.Detail = "The message pump's call of the engine update does not lead into the game's code."
		return f
	}
	// The loader fixes up exactly the six addresses, and nothing else in or
	// around the routine: none of the bytes written is one the loader changes.
	relocs, other, e := p.relocEntries()
	if e != nil {
		f.Detail = "The relocation table cannot be read (" + e.Error() + "), so the message pump is left alone."
		return f
	}
	within := func(r uint32) bool { return r+4 > window && r < entry+pumpLength }
	var inside []uint32
	for _, r := range relocs {
		if within(r) {
			inside = append(inside, r)
		}
	}
	slices.Sort(operands)
	if !slices.Equal(inside, operands) || slices.ContainsFunc(other, within) {
		f.Detail = "The relocations in the message pump are not exactly its six addresses."
		return f
	}
	// It is called from one place, which tests the result; nothing jumps to it
	// or jumps or calls into the padding the correction uses; and nothing in the image
	// holds the address of the routine or of any place in it or in the padding,
	// through which it could be reached some other way. (An address held
	// anywhere in the image is one the loader fixes up, so the relocation table
	// lists them all.)
	callers, strays := p.callsInto(entry, entry-9)
	if len(callers) != 1 || !p.matchAt(compileSig(sigPumpCaller), callers[0]+5) {
		f.Detail = fmt.Sprintf("Expected one call of the message pump, followed by a test of its result; found %d.", len(callers))
		return f
	}
	if strays > 0 {
		f.Detail = "Something else in the game's code jumps to the message pump, or jumps or calls into the padding before it."
		return f
	}
	for _, r := range relocs {
		o, e := p.off(int(r), 4)
		if e != nil {
			continue // not in the file: nothing is held there
		}
		if v := u32(p.b, o); v >= p.base && v-p.base >= entry-9 && v-p.base < entry+pumpLength {
			f.Detail = "Something else in the game holds an address inside the message pump or the padding before it."
			return f
		}
	}
	if len(corrected) == 1 {
		f.Status = applied
		f.Detail = fmt.Sprintf("The message pump at file offset 0x%X has the correction in all three places.", at+pumpEntry)
		return f
	}
	f.Status = ready
	f.Detail = fmt.Sprintf("Message pump found by signature at file offset 0x%X, called from one place; its imports and relocations are as expected. Fifteen bytes in three places.", at+pumpEntry)
	for _, ed := range pumpEdits {
		f.Edits = append(f.Edits, Edit{at + ed.at, hexbytes(ed.new)})
	}
	return f
}

// callsInto scans the executable sections for direct calls (E8) of one address,
// for direct jumps (E9) to it, and for direct calls or jumps into the nine
// bytes from pad up to that address. It returns where the calls are, and how
// many of the others there are. Bytes that only look like a call or a jump are
// counted too: a false alarm refuses the fix, it does not write anything.
// Short jumps are not looked for: telling one from data takes a disassembler,
// and a short jump into padding the compiler left as INT3 would be a jump into
// a breakpoint.
func (p *peImage) callsInto(entry, pad uint32) (callers []uint32, strays int) {
	for _, s := range p.sections {
		if !s.exec {
			continue
		}
		b := p.b[s.raw : s.raw+s.size]
		for i := 0; i+5 <= len(b); i++ {
			if b[i] != 0xE8 && b[i] != 0xE9 {
				continue
			}
			target := uint32(s.rva+i+5) + u32(b, i+1)
			switch {
			case target == entry && b[i] == 0xE8:
				callers = append(callers, uint32(s.rva+i))
			case target >= pad && target <= entry:
				strays++
			}
		}
	}
	return callers, strays
}
