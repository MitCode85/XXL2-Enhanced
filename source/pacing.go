package main

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Engine timing. The game waits in two places for a time counted in
// milliseconds: its frame limiter pads every frame to ten with Sleep, and as
// shipped the thread that hands out work waits for its worker threads one
// millisecond at a time. Both waits end on a tick of the system timer. That
// tick is 15.6 ms unless a process asks Windows for a finer one, and since
// Windows 10 version 2004 only a process that asks is promised it. The game
// does not ask, so each of those waits takes a whole tick: about 28 frames a
// second as shipped, on the maintainer's machine.
//
// The workaround ccollomb published in 2020 stops the worker threads from ever
// running, which does away with the second kind of wait and leaves the first:
// the maintainer measured 68 frames a second with it, where the limiter was
// written for a hundred. It worked, and it is what led to the diagnosis.
//
// This fix makes the game ask, and take the request back when it ends. Two
// short pieces of code go into the section the patcher adds for code
// (inject.go). The first is reached from the runtime's startup code, before
// anything of the game has run: it calls timeBeginPeriod(1), notes in a byte of
// the patcher's data section whether Windows granted the request, and goes on
// where the startup code went. The second is reached when WinMain has returned
// and the runtime is about to call exit, which is the one way the game ends
// when nothing has gone wrong: if that byte says the request is this process's
// own, it calls timeEndPeriod(1), once, and goes on to exit. Neither piece
// holds an address that has to be fixed up when the image is loaded somewhere
// else, neither shows anything, and if the request cannot be made the game
// starts exactly as it did before. Every other way the process can end (the
// game's own fatal-error exits, a crash, being killed) leaves the request to
// Windows, which drops it with the process.
//
// With the request made, the worker threads are wanted again. So the fix has a
// second half: where the workaround is found, by its signature, the three
// bytes it changed are put back. Both halves go in together or not at all; the
// workaround is never taken out of a game that cannot be given the request,
// and nothing installs the workaround any more.
//
// What makes it right to offer is the limiter itself, found by signature, with
// the startup code at the entry point, the way out of the startup routine
// through WinMain and exit, the imports the request goes through, and the
// thread entry routine in one of its two known forms. The measurements behind
// it are the maintainer's; see docs/TECHNICAL-NOTES.md.
//
// v0.1.14-beta, a test build, made the request from 86 bytes in the unused
// bytes after the game's code, with the entry point of the image moved to them
// and nothing to take the request back. That form is recognised and replaced.
const pacingName = "Engine timing fix"

// The limiter, where it pads a frame to ten milliseconds:
//
//	movss  xmm1, [0.010]       ; seconds
//	comiss xmm1, xmm2          ; xmm2 = time since the last frame
//	jbe    long enough
//	mulss  xmm2, [1000.0]
//	movaps xmm0, xmm2
//	call   float to integer
//	mov    ecx, 10
//	sub    ecx, eax
//	push   ecx
//	call   [Sleep]
const sigLimiter = "F3 0F 10 0D ?? ?? ?? ?? 0F 2F CA 76 39 F3 0F 59 15 ?? ?? ?? ?? 0F 28 C2 E8 ?? ?? ?? ?? B9 0A 00 00 00 2B C8 51 FF 15 ?? ?? ?? ??"

const (
	offLimiterFrame = 4          // address of the frame time, a float
	offLimiterScale = 17         // address of the seconds-to-milliseconds factor
	offLimiterSleep = 39         // address of the Sleep import slot
	limiterFrame    = 0x3C23D70B // 0.010 seconds as both builds have it: one step above the nearest float
	limiterScale    = 0x447A0000 // 1000.0
)

// The startup code of the compiler's runtime, as both builds have it at their
// entry point: set up the stack cookie, then go to the common entry routine.
// The two routines it reaches are checked by how they begin.
const (
	sigEntry  = "E8 ?? ?? ?? ?? E9 ?? ?? ?? ??"
	sigCookie = "55 8B EC 83 EC 14 83 65 F4 00 83 65 F8 00 A1 ?? ?? ?? ?? 56 57 BF 4E E6 40 BB"
	sigMain   = "6A 14 68 ?? ?? ?? ?? E8 ?? ?? ?? ?? 6A 01 E8"
)

const offEntryJmp = 6 // the displacement of that jump: what is redirected to the request

// The way out. In the startup routine, once the runtime has set itself up:
//
//	push   eax                 ; how the window is to be shown
//	push   edi                 ; 0
//	push   <the image>         ; relocated
//	call   WinMain
//	mov    esi, eax
//	call   <is this a managed application?>
//	test   al, al
//	jnz    +6
//	push   esi
//	call   exit                ; the call that is redirected to the release
//	test   bl, bl
//	jnz    +5
//	call   _cexit
//
// WinMain in this game is a few instructions that call the game's own main
// routine with the command line, and that routine runs the game's loop until
// the game says it is over, shuts the game down and returns: both are checked,
// so is exit, and so is that the image has this sequence exactly once, at the
// place in the startup routine where both known builds have it.
const (
	sigLeave     = "50 57 68 ?? ?? ?? ?? E8 ?? ?? ?? ?? 8B F0 E8 ?? ?? ?? ?? 84 C0 75 06 56 E8 ?? ?? ?? ?? 84 DB 75 05 E8 ?? ?? ?? ??"
	leaveAt      = 0xEA // where it is in the startup routine
	leaveSize    = 38
	offLeaveBase = 3  // the image base, WinMain's first argument: the one relocated operand
	offLeaveMain = 8  // displacement of the call of WinMain
	offLeaveExit = 25 // displacement of the call of exit

	sigWinMain     = "56 E8 ?? ?? ?? ?? 8B F0 E8 ?? ?? ?? ?? 8B 16 8B 08 E8 ?? ?? ?? ?? 5E C2 10 00"
	offWinMainCall = 18 // displacement of its call of the game's main routine

	// The game's main routine: take the application object, hand it the
	// command line, start it, run its loop until it says it has finished, shut
	// it down, return 0.
	sigGameMain = "53 56 8B 35 ?? ?? ?? ?? 8B DA 57 8B F9 85 F6 74 4C 33 C9 89 7E 0C 85 FF 74 14 8D 56 10 0F 1F 00 8B 04 8B 8D 52 04 41 89 42 FC 3B CF 72 F2 " +
		"8B 06 8B CE FF 50 08 8B 06 8B CE 8B 40 14 FF D0 84 C0 75 14 8B 06 8B CE FF 50 10 8B 06 8B CE 8B 40 14 FF D0 84 C0 74 EC 8B 06 8B CE FF 50 0C 5F 5E 33 C0 5B C3"

	// exit as the runtime has it: everything is cleaned up, then the process ends.
	sigExit = "8B FF 55 8B EC 6A 00 6A 00 FF 75 08 E8 ?? ?? ?? ?? 83 C4 0C 5D C3"
)

// What the request leaves in its byte of the data section. Nothing but the
// two pieces below reads or writes it; someone with a debugger can.
const (
	timerHeld     = 1    // the request was granted and is this process's to take back
	timerReleased = 2    // it has been taken back
	timerNoModule = 0x81 // WINMM.dll was not loaded
	timerNoEntry  = 0x82 // WINMM.dll has no timeBeginPeriod
	timerRefused  = 0x83 // timeBeginPeriod refused
)

// The request, 78 bytes. Every address in it is relative to where the image
// was loaded, which the first three instructions work out.
//
//	00  pushfd
//	01  pushad
//	02  call  07
//	07  pop   ebx                      ; ebx = where this instruction is
//	08  sub   ebx, <rva of 07>         ; ebx = where the image is
//	0E  lea   eax, [ebx + "WINMM.dll"]
//	14  push  eax
//	15  call  [ebx + GetModuleHandleA] ; loaded already: the game imports it
//	1B  mov   dl, 81h
//	1D  test  eax, eax
//	1F  jz    41
//	21  lea   ecx, [ebx + "timeBeginPeriod"]
//	27  push  ecx
//	28  push  eax
//	29  call  [ebx + GetProcAddress]
//	2F  mov   dl, 82h
//	31  test  eax, eax
//	33  jz    41
//	35  push  1
//	37  call  eax                      ; timeBeginPeriod(1)
//	39  mov   dl, 83h
//	3B  test  eax, eax                 ; 0 is "granted"
//	3D  jnz   41
//	3F  mov   dl, 1
//	41  mov   [ebx + state], dl
//	47  popad
//	48  popfd
//	49  jmp   <where the startup code went>
//
// The release, 76 bytes, reached by the call that led to exit:
//
//	00  pushfd
//	01  pushad
//	02  call  07
//	07  pop   ebx
//	08  sub   ebx, <rva of 07>
//	0E  cmp   byte [ebx + state], 1    ; only a request this process holds
//	15  jne   45
//	17  lea   eax, [ebx + "WINMM.dll"]
//	1D  push  eax
//	1E  call  [ebx + GetModuleHandleA]
//	24  test  eax, eax
//	26  jz    45
//	28  lea   ecx, [ebx + "timeEndPeriod"]
//	2E  push  ecx
//	2F  push  eax
//	30  call  [ebx + GetProcAddress]
//	36  test  eax, eax
//	38  jz    45
//	3A  mov   byte [ebx + state], 2    ; before the call: never twice
//	41  push  1
//	43  call  eax                      ; timeEndPeriod(1)
//	45  popad
//	46  popfd
//	47  jmp   exit                     ; its argument and return address are as the caller left them
const (
	requestSize   = 0x4E
	offRequestJmp = 0x49
	releaseSize   = 0x4C
	offReleaseJmp = 0x47

	timerNames   = "WINMM.dll\x00timeBeginPeriod\x00timeEndPeriod\x00"
	offNameBegin = 10 // where the second name starts
	offNameEnd   = 26 // and the third
)

// timerPlaces is everything the two pieces are written from, as addresses
// relative to the image base.
type timerPlaces struct {
	request, release, names, state uint32 // where the pieces are
	getModule, getProc             uint32 // the two import slots
	main, exit                     uint32 // where each piece goes on to
}

func assemble(s *[]byte, code string, v ...uint32) {
	*s = append(*s, hexbytes(code)...)
	for _, x := range v {
		*s = append(*s, b32(x)...)
	}
}

func timerRequest(t timerPlaces) []byte {
	var s []byte
	assemble(&s, "9C 60 E8 00 00 00 00 5B")
	assemble(&s, "81 EB", t.request+7)
	assemble(&s, "8D 83", t.names)
	assemble(&s, "50 FF 93", t.getModule)
	assemble(&s, "B2 81 85 C0 74 20")
	assemble(&s, "8D 8B", t.names+offNameBegin)
	assemble(&s, "51 50 FF 93", t.getProc)
	assemble(&s, "B2 82 85 C0 74 0C 6A 01 FF D0 B2 83 85 C0 75 02 B2 01")
	assemble(&s, "88 93", t.state)
	assemble(&s, "61 9D")
	assemble(&s, "E9", t.main-(t.request+requestSize))
	return s
}

func timerRelease(t timerPlaces) []byte {
	var s []byte
	assemble(&s, "9C 60 E8 00 00 00 00 5B")
	assemble(&s, "81 EB", t.release+7)
	assemble(&s, "80 BB", t.state)
	assemble(&s, "01 75 2E")
	assemble(&s, "8D 83", t.names)
	assemble(&s, "50 FF 93", t.getModule)
	assemble(&s, "85 C0 74 1D")
	assemble(&s, "8D 8B", t.names+offNameEnd)
	assemble(&s, "51 50 FF 93", t.getProc)
	assemble(&s, "85 C0 74 0B")
	assemble(&s, "C6 83", t.state)
	assemble(&s, "02 6A 01 FF D0 61 9D")
	assemble(&s, "E9", t.exit-(t.release+releaseSize))
	return s
}

// The request as v0.1.14-beta wrote it: 86 bytes in the unused bytes after the
// game's code, with the entry point of the image moved to them, and nothing to
// take the request back. This version does not write it. It is recognised so
// that a game that has it gets the request above in its place.
//
//	00  pushfd
//	01  pushad
//	02  call  07
//	07  pop   ebx
//	08  sub   ebx, <rva of 07>
//	0E  lea   eax, [ebx + "WINMM.dll"]
//	14  push  eax
//	15  call  [ebx + GetModuleHandleA]
//	1B  test  eax, eax
//	1D  jz    35
//	1F  lea   ecx, [ebx + "timeBeginPeriod"]
//	25  push  ecx
//	26  push  eax
//	27  call  [ebx + GetProcAddress]
//	2D  test  eax, eax
//	2F  jz    35
//	31  push  1
//	33  call  eax                      ; timeBeginPeriod(1); the result is not looked at
//	35  popad
//	36  popfd
//	37  jmp   <the game's startup code>
//	3C  "WINMM.dll", 0
//	46  "timeBeginPeriod", 0
const (
	pacingSize   = 0x56
	offPacingJmp = 0x37
	pacingAlign  = 16 // that request starts on a multiple of this
)

// pacingStub is that request for an image: at is where it is, getModule and
// getProc are the two import slots, entry is the game's startup code. All four
// are addresses relative to the image base.
func pacingStub(at, getModule, getProc, entry uint32) []byte {
	var s []byte
	add := func(code string, v ...uint32) {
		s = append(s, hexbytes(code)...)
		for _, x := range v {
			s = append(s, b32(x)...)
		}
	}
	add("9C 60 E8 00 00 00 00 5B")
	add("81 EB", at+7)
	add("8D 83", at+0x3C)
	add("50 FF 93", getModule)
	add("85 C0 74 16")
	add("8D 8B", at+0x46)
	add("51 50 FF 93", getProc)
	add("85 C0 74 04 6A 01 FF D0 61 9D")
	add("E9", entry-(at+0x3C))
	s = append(s, "WINMM.dll\x00timeBeginPeriod\x00"...)
	return s
}

// The same request as the maintainer's research build of 14 December 2026 has
// it: 195 bytes, with a message box if the request fails. This patcher does
// not write it. It is recognised so that a game that has it is not given a
// second request, and is not taken for something unknown.
const (
	researchSize   = 0xC3
	offResearchJmp = 0x53
)

func researchStub(at, getModule, getProc, messageBox, entry uint32) []byte {
	var s []byte
	add := func(code string, v ...uint32) {
		s = append(s, hexbytes(code)...)
		for _, x := range v {
			s = append(s, b32(x)...)
		}
	}
	add("9C 60 E8 00 00 00 00 5B")
	add("81 EB", at+7)
	add("8D 83", at+0x58)
	add("50 FF 93", getModule)
	add("85 C0 74 1A")
	add("8D 8B", at+0x62)
	add("51 50 FF 93", getProc)
	add("85 C0 74 08 6A 01 FF D0 85 C0 74 18 6A 10")
	add("8D 83", at+0x72)
	add("50 8D 83", at+0x82)
	add("50 6A 00 FF 93", messageBox)
	add("61 9D")
	add("E9", entry-(at+0x58))
	s = append(s, "WINMM.dll\x00timeBeginPeriod\x00XXL2 timer test\x001 ms timer request failed. Do not use this run for benchmarking.\x00"...)
	return s
}

// startup reports whether the code at an address is the runtime's startup code.
func (p *peImage) startup(rva uint32) bool {
	if !p.matchAt(compileSig(sigEntry), rva) {
		return false
	}
	off, _ := p.off(int(rva), 10) // matched, so mapped
	cookie, main := rva+5+u32(p.b, off+1), rva+10+u32(p.b, off+6)
	return p.matchAt(compileSig(sigCookie), cookie) && p.matchAt(compileSig(sigMain), main)
}

// bitsAt reads the four bytes at a virtual address.
func (p *peImage) bitsAt(va uint32) (uint32, bool) {
	if va < p.base {
		return 0, false
	}
	off, e := p.off(int(va-p.base), 4)
	if e != nil {
		return 0, false
	}
	return u32(p.b, off), true
}

// slot is the address, relative to the image base, of the import slot of one
// function of one library; the function must be imported exactly once.
func slot(ts []thunk, name string) (uint32, bool) {
	var at uint32
	n := 0
	for _, t := range ts {
		if t.name == name {
			at, n = t.iatRVA, n+1
		}
	}
	return at, n == 1
}

// timerImports finds the two import slots a timer request looks WINMM's
// functions up through, and the slot of Sleep, which the frame limiter waits
// through. Its error is a sentence for Details.
func (p *peImage) timerImports() (getModule, getProc, sleep uint32, e error) {
	kernel, e := p.imports("kernel32.dll")
	if e != nil {
		return 0, 0, 0, e
	}
	getModule, ok1 := slot(kernel, "GetModuleHandleA")
	getProc, ok2 := slot(kernel, "GetProcAddress")
	sleep, ok3 := slot(kernel, "Sleep")
	if winmm, e := p.imports("winmm.dll"); !ok1 || !ok2 || !ok3 || e != nil || len(winmm) == 0 {
		return 0, 0, 0, fmt.Errorf("Expected KERNEL32 to import GetModuleHandleA, GetProcAddress and Sleep once each, and WINMM.dll to be imported.")
	}
	return getModule, getProc, sleep, nil
}

// limiter checks what makes the timer request right to offer: the game's frame
// limiter, once, padding a frame to ten milliseconds through that import of
// Sleep. Its error is a sentence for Details.
func (p *peImage) limiter(sleep uint32) error {
	hits := p.find(compileSig(sigLimiter))
	if len(hits) != 1 {
		return fmt.Errorf("Expected the game's frame limiter once; found %d.", len(hits))
	}
	at, _ := p.off(int(hits[0]), len(strings.Fields(sigLimiter))) // matched, so mapped
	frame, okF := p.bitsAt(u32(p.b, at+offLimiterFrame))
	scale, okS := p.bitsAt(u32(p.b, at+offLimiterScale))
	if !okF || !okS || frame != limiterFrame || scale != limiterScale || uint64(u32(p.b, at+offLimiterSleep)) != uint64(p.base)+uint64(sleep) {
		return fmt.Errorf("The frame limiter is not the one this fix is for (ten milliseconds, through the Sleep import).")
	}
	return nil
}

// timerNeeds is both: the imports, and the limiter. It returns the two slots.
func (p *peImage) timerNeeds() (getModule, getProc uint32, e error) {
	getModule, getProc, sleep, e := p.timerImports()
	if e == nil {
		e = p.limiter(sleep)
	}
	return getModule, getProc, e
}

// timerSites is where the timer code is reached from, in an image whose
// startup code is as shipped: the two instructions that are redirected, where
// they lead now, and the import slots the code calls through.
type timerSites struct {
	jump, main         uint32 // the displacement of the startup code's jump, and the startup routine it leads to
	call, exit         uint32 // the displacement of the call of exit after WinMain, and exit
	getModule, getProc uint32
}

// timerSites finds them and checks everything the timer code relies on. The
// error is a clause, for a sentence that says the request cannot be added.
func (p *peImage) timerSites() (timerSites, error) {
	var s timerSites
	var e error
	if s.getModule, s.getProc, e = p.timerNeeds(); e != nil {
		return s, fmt.Errorf("%s", strings.TrimSuffix(lowerFirst(e.Error()), "."))
	}
	entry := u32(p.b, p.opt+16)
	if !p.startup(entry) {
		return s, fmt.Errorf("the entry point does not lead to the game's startup code as shipped")
	}
	eo, _ := p.off(int(entry), 10) // matched, so mapped
	s.jump, s.main = entry+offEntryJmp, entry+10+u32(p.b, eo+offEntryJmp)
	// The way out: once in the image, where the startup routine has it.
	hits := p.find(compileSig(sigLeave))
	if len(hits) != 1 || hits[0] != s.main+leaveAt {
		return s, fmt.Errorf("the way out of the startup routine was found %d times, or not where both known builds have it", len(hits))
	}
	at := hits[0]
	lo, _ := p.off(int(at), leaveSize)
	leads := func(disp int) uint32 { return at + uint32(disp) + 4 + u32(p.b, lo+disp) }
	s.call, s.exit = at+offLeaveExit, leads(offLeaveExit)
	// Of the bytes that are rewritten, and of those around them, Windows fixes
	// up one address only: the image base that is WinMain's first argument.
	relocs, e := p.relocations()
	if e != nil {
		return s, e
	}
	within := func(from, n uint32) []uint32 {
		i := sort.Search(len(relocs), func(i int) bool { return uint64(relocs[i])+3 >= uint64(from) })
		j := sort.Search(len(relocs), func(i int) bool { return relocs[i] >= from+n })
		return relocs[i:j]
	}
	if r := within(at, leaveSize); len(r) != 1 || r[0] != at+offLeaveBase || u32(p.b, lo+offLeaveBase) != p.base || len(within(entry, 10)) != 0 {
		return s, fmt.Errorf("the startup code has relocations where a redirected instruction is")
	}
	// WinMain is the routine that calls the game's main routine and returns
	// what it returns; that routine is the game's loop; and exit is exit.
	winMain := leads(offLeaveMain)
	wo, e := p.off(int(winMain), len(strings.Fields(sigWinMain)))
	if e != nil || !p.matchAt(compileSig(sigWinMain), winMain) {
		return s, fmt.Errorf("WinMain is not the routine of the known builds")
	}
	if gameMain := winMain + offWinMainCall + 4 + u32(p.b, wo+offWinMainCall); !p.matchAt(compileSig(sigGameMain), gameMain) {
		return s, fmt.Errorf("the game's main routine is not the one of the known builds")
	}
	if !p.matchAt(compileSig(sigExit), s.exit) {
		return s, fmt.Errorf("the call after WinMain does not lead to the runtime's exit")
	}
	return s, nil
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// pacing reports on the engine timing fix as a whole: the timer request, and
// the thread entry routine as the game shipped it.
//
//	request             thread entry   the fix is
//	none                as shipped     ready: the request and its release are written
//	none                workaround     ready, an update: they are written and the three bytes put back
//	of v0.1.14-beta     either         ready, an update: that request comes out, the rest as above
//	there               as shipped     installed
//	there               workaround     ready, an update: the three bytes are put back
//
// If the request cannot be made on this executable nothing is offered, and a
// workaround that is there stays. If the thread entry routine is in neither
// known form nothing is offered either. The second result is as for request.
func (p *peImage) pacing() (Fix, bool) {
	f, own := p.request()
	state, at, found := p.threadEntry()
	switch {
	case slices.ContainsFunc(p.sections, func(s section) bool { return s.name == researchSection }):
		// The maintainer's adaptive-worker research build: its hooks on the
		// scheduler are not something this patcher knows how to take out.
		f = Fix{Name: pacingName, Status: unsupported, Detail: "This is the adaptive-worker research build (it has a " + researchSection + " section). Put the game's own executable back before applying XXL 2 Enhanced."}
	case f.Status == unsupported:
		if state == threadsWorkaround {
			f.Detail += " The low frame rate workaround that is in this executable is left as it is."
		}
	case state == threadsUnknown:
		// Whether the game's worker threads run is not known, so the fix cannot
		// be said to be in, or be put in.
		if f.Status == applied {
			found += " A timer request is at the entry point already; nothing is changed."
		} else {
			found += " The timer request is not installed without knowing which form that routine has."
		}
		f = Fix{Name: pacingName, Status: unsupported, Detail: found}
	case state == threadsWorkaround:
		// Replace the workaround: the request, if it is not there yet, and the
		// routine's own first three bytes.
		f.Detail = found + " It is replaced: the routine gets its original three bytes back, so that the game's worker threads run again. " + f.Detail
		f.Status, f.Update, f.Replaces = ready, true, true
		f.Edits = append(f.Edits, Edit{at, perfOld[:3]})
	default:
		f.Detail += " " + found
	}
	return f, own
}

// The section the maintainer's adaptive-worker research build adds.
const researchSection = ".xxlwork"

// The fix as it is named in the list of what an Apply did, when it replaced
// the workaround.
const pacingReplaces = pacingName + " (replaces the low frame rate workaround)"

// request reports on the timer request alone. The second result says that a
// request this patcher wrote is in the image, in this version's form or in
// that of v0.1.14-beta, whether or not anything can be done with it. The form
// the research build has is in the game without this patcher having put it
// there.
func (p *peImage) request() (Fix, bool) {
	f := Fix{Name: pacingName, Status: unsupported}
	getModule, getProc, sleep, e := p.timerImports()
	if e != nil {
		f.Detail = e.Error()
		return f, false
	}
	// Whether the fix is right for this image is one question; whether a
	// request of this patcher's is in it is another, answered first, so that
	// its mark is seen even where nothing more would be offered.
	needs := p.limiter(sleep)
	ad, e := inspect(p.b)
	if e != nil {
		f.Detail = "Code of XXL 2 Enhanced is in this executable but is not what any version writes (" + e.Error() + "), so nothing is added to it."
		if needs != nil {
			f.Detail = needs.Error()
		}
		return f, false
	}
	if ad.w.Timer {
		f.Status = applied
		f.Detail = fmt.Sprintf("The timer request and its release are in %s (0x%X of 0x%X bytes in use): the request is reached from the startup code, the release from the call of exit after WinMain. The request's state is the byte at 0x%X of the running game: 1 while it is held, 2 once it is released, 0x81 to 0x83 if it could not be made.", codeSection, ad.used, codeRoom(ad.w), p.base+ad.state)
		return f, true
	}
	// Without one in the added sections: the entry point, and the section it is in.
	entry := u32(p.b, p.opt+16)
	var code *section
	for i, s := range p.sections {
		if s.exec && s.size > 0 && int(entry) >= s.rva && int(entry)-s.rva < s.size {
			code = &p.sections[i]
		}
	}
	if code == nil {
		f.Detail = "The entry point is not in the game's code."
		return f, false
	}
	// add tries the request on the image, or on a changed copy of it.
	add := func(b []byte, ad added) error {
		w := ad.w
		w.Timer = true
		_, e := addSections(ad.without(b), w)
		return e
	}
	if p.startup(entry) {
		// As shipped. Ready means more than that the signatures match: the
		// request is put in here and taken out again.
		if needs != nil {
			f.Detail = needs.Error()
			return f, false
		}
		if e = add(p.b, ad); e != nil {
			f.Detail = "The timer request cannot be added to this executable: " + e.Error() + "."
			return f, false
		}
		f.Status, f.Sections = ready, true
		f.Detail = "Frame limiter, startup code and the way out of WinMain found by signature; the timer request and its release go into " + codeSection + "."
		return f, false
	}
	// Not the startup code: then an earlier request, in one of its two forms,
	// inside the part of the section that is loaded, going on to the startup code.
	is := func(size, jmp int, stub func(target uint32) []byte) (uint32, bool) {
		off, e := p.off(int(entry), size)
		if e != nil || int(entry)+size-code.rva > code.vsize {
			return 0, false
		}
		target := entry + uint32(jmp) + 5 + u32(p.b, off+jmp+1)
		return target, bytes.Equal(p.b[off:off+size], stub(target)) && p.startup(target)
	}
	if target, ok := is(pacingSize, offPacingJmp, func(target uint32) []byte { return pacingStub(entry, getModule, getProc, target) }); ok {
		// The request of v0.1.14-beta, after the game's code. It comes out:
		// its bytes are zero again, the entry point is the startup code, and
		// the code section ends where it did, which is after the last byte
		// before the request that is not zero (the request began on the next
		// multiple of sixteen).
		if needs != nil {
			f.Detail = "The timer request of v0.1.14-beta is at the entry point. " + needs.Error() + " It is left as it is."
			return f, true
		}
		start := int(entry) - code.rva
		zeros := 0
		for zeros < pacingAlign-1 && zeros < start && p.b[code.raw+start-zeros-1] == 0 {
			zeros++
		}
		if code.vsize != start+pacingSize {
			f.Detail = "The timer request of v0.1.14-beta is at the entry point, but the code section is not the size that version left it, so it is left alone."
			return f, true
		}
		f.Edits = []Edit{
			{p.opt + 16, b32(target)},
			{code.hdr + 8, b32(uint32(start - zeros))},
			{code.raw + start, make([]byte, pacingSize)},
		}
		c := bytes.Clone(p.b)
		for _, ed := range f.Edits {
			copy(c[ed.Off:], ed.Data)
		}
		if ad, e = inspect(c); e == nil {
			e = add(c, ad)
		}
		if e != nil {
			f.Edits = nil
			f.Detail = "The timer request of v0.1.14-beta is at the entry point. It cannot be replaced by this version's: " + e.Error() + ". It is left as it is."
			return f, true
		}
		f.Status, f.Update, f.Sections = ready, true, true
		f.Detail = "The timer request of v0.1.14-beta is at the entry point, after the game's code; it has no release. It is taken out, and the request goes into " + codeSection + " with its release."
		return f, true
	}
	if needs != nil {
		f.Detail = needs.Error()
		return f, false
	}
	if user, e := p.userImports(); e == nil {
		if box, ok := slot(user, "MessageBoxA"); ok {
			if _, ok = is(researchSize, offResearchJmp, func(target uint32) []byte { return researchStub(entry, getModule, getProc, box, target) }); ok {
				f.Status = applied
				f.Detail = "The timer request of the research build of 14 December 2026 is at the entry point (it shows a message if the request fails, and has no release). It is left as it is."
				return f, false
			}
		}
	}
	f.Detail = "The entry point does not lead to the game's startup code as shipped, so it is left alone."
	return f, false
}
