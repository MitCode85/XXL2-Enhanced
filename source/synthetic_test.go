package main

// A small synthetic PE32 image that stands in for the game, so the patch engine
// is exercised without any proprietary file. It carries the same structures the
// patcher looks for: the keyboard polling loop and its USER32 imports, the
// scheduler's thread entry signature, the message pump with its caller, the
// frame limiter with the startup code, the way out of it through WinMain and
// exit, and the imports the timer request needs,
// the product name, a base-relocation table, and the native-control signatures
// with the cross-references between them. Everything around those short
// patterns is filler; nothing in it is game code.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

type mock struct {
	noPoll, dupPoll bool // omit / duplicate the keyboard polling loop
	noPerf          bool // omit the scheduler's thread entry routine
	perfPatched     bool // that routine with the low frame rate workaround in it
	noPump          bool // omit the message pump
	pumpFixed       bool // the message pump with the correction already in it
	noName          bool // omit the product name from .rsrc
	noAspect        bool // omit the aspect-ratio instruction
	noControls      bool // omit the routine that reads the default-controls tables
	bound           bool // USER32 descriptor carries a bind timestamp
	noGetKeyState   bool // USER32 does not import GetKeyState
	slotOther       bool // polling loop reads a different USER32 slot
	laa             bool // Large Address Aware already set
	badEmptySection bool // the empty section is executable and its raw pointer lies beyond the file
	noHeld          bool // omit the routine that tests whether an action is held
	heldFixed       bool // that routine with the modifier-key correction already in it
	noLimiter       bool // omit the frame limiter
	noStartup       bool // the entry point is filler, not the runtime's startup code
	noLeave         bool // the startup routine has no call of WinMain followed by one of exit
	noWinmm         bool // WINMM.dll is not imported
	noGetProc       bool // KERNEL32 does not import GetProcAddress
}

const (
	mBase = 0x400000
	// section RVAs
	mText, mRdata, mData, mEmpty, mRsrc, mPad1, mPad2, mReloc = 0x1000, 0x2000, 0x3000, 0x4000, 0x5000, 0x6000, 0x7000, 0x8000
	mImage                                                    = 0x9000
	// code
	mPoll    = mText + 0x10
	mPoll2   = mText + 0x80
	mPerf    = mText + 0x100
	mAspect  = mText + 0x140  // the instruction that stores the aspect ratio
	mMouse   = mText + 0x180  // camera function, from the mouse hook to its end
	mZoom    = mMouse + 0x197 // zoom hook, in the same function
	mCapture = mText + 0x400  // mouse-position update
	mToggle  = mText + 0x600  // capture routine
	mGame    = mText + 0x830  // the game's main routine, which WinMain calls
	mWheel   = mText + 0x900  // wheel-flag update
	mPumpWin = mText + 0x940  // the end of a routine, nine bytes of padding, and the message pump
	mPump    = mPumpWin + 12  // the pump's entry
	mPumpUse = mText + 0x9c0  // the one call of the pump
	mWinMain = mText + 0x9d0  // WinMain
	mSpare   = mText + 0xa00  // unused: room for tests to plant a second copy
	mRotate  = mText + 0xb00  // the routine the camera function calls to apply a rotation
	mExit    = mText + 0xb40  // the runtime's exit
	mInput   = mText + 0xb80  // and the one it calls to fetch the zoom input
	mLimiter = mText + 0xbc0  // the frame limiter, where it pads a frame
	mDefault = mText + 0xc00  // the routine that copies a default-controls table
	mHeld    = mText + 0xd00  // the routine that tests whether an action is held
	mMain    = mText + 0xd90  // the startup routine, which the entry code goes on to
	mEntry   = mText + 0xe00  // the runtime's startup code, where the image is entered
	mCookie  = mText + 0xe10  // the routine it calls
	mLeave   = mMain + 0xea   // in the startup routine: WinMain is called, then exit
	mCodeEnd = 0xefa          // how much of .text is code; what follows in the file is unused
	mPace    = mText + 0xf00  // where v0.1.14 put its timer request: after the code, on a multiple of sixteen
	// more code, in a second executable section: short stand-ins for the
	// game's camera routines, with what the camera fix displaces in them
	mCamUpdate  = mPad2 + 0x00 // the camera's own update
	mCamPlace   = mPad2 + 0x30 // where the camera is put
	mCamFocus   = mPad2 + 0x60 // what it looks at
	mCamManager = mPad2 + 0x90 // the camera manager's update
	mCamCollide = mPad2 + 0xc0 // the collision routine the second of those calls
	mCamClass   = mPad2 + 0xe0 // the code that names the camera class's table
	// and for the boss camera's release: the camera sector routine, the routine
	// it calls for the stick's reading, the blend routine the manager calls,
	// the code that names the boss camera class's table, and that class's update
	mBossSector  = mPad2 + 0x120
	mBossReading = mPad2 + 0x150
	mBossBlend   = mPad2 + 0x190
	mBossMake    = mPad2 + 0x1d0
	mBossUpdate  = mPad2 + 0x1e0
	// and for the ramp ceiling code: the routine that keeps the camera clear of
	// what is around it, which the manager calls, and the one it calls to look
	// for what is overhead
	mRamp      = mPad2 + 0x200
	mRampProbe = mPad2 + 0x240
	// and for the floor gap code and the floor seam code. The first stands in
	// the clearance routine, further on than the stand-in above reaches: what
	// follows the probe here is the rest of a longer stand-in for the same
	// routine, with the test of what the floor query found, the jump to the
	// fallback, a call of the ray routine, the fallback and the way out that
	// keeps the place. The tests of those two parts take the routine to be
	// that long; every other test takes it to end before the probe, as before.
	// The second needs the routine that takes a step on the floor and the
	// validation it calls twice, which calls the floor query: the same
	// routine as the probe above, as in the game.
	mFloorTail = mRamp + 0x80
	mRay       = mPad2 + 0x2c0
	mCheck     = mPad2 + 0x300
	mStep      = mPad2 + 0x330
	// read-only data
	mILT       = mRdata + 0x60  // USER32 lookup table
	mIAT       = mRdata + 0x80  // USER32 address table: GetAsyncKeyState, GetKeyState, MessageBoxW, then the four the pump calls
	mKILT      = mRdata + 0x140 // KERNEL32 lookup table
	mKIAT      = mRdata + 0x160 // KERNEL32 address table: ExitProcess, GetModuleHandleA, GetProcAddress, Sleep
	mWILT      = mRdata + 0x180 // WINMM lookup table
	mWIAT      = mRdata + 0x190 // WINMM address table: timeGetTime
	mSignMask  = mRdata + 0x200
	mFull      = mRdata + 0x210
	mFrame     = mRdata + 0x240 // the limiter's frame time, 0.010 seconds
	mScale     = mRdata + 0x244 // and its seconds-to-milliseconds factor
	mRampGap   = mRdata + 0x2c0 // what the clearance routine takes off the height of what is overhead: 0.01
	mPointers  = mRdata + 0x300 // two relocated pointers
	mKeys      = mRdata + 0x340 // default controls, fourteen key ids
	mKeysFR    = mRdata + 0x380 // the same for French keyboard layouts
	mCamTable  = mRdata + 0x3c0 // the camera class's table of functions
	mBossTable = mRdata + 0x3e0 // the boss camera class's: its second entry is the update
	// writable data
	mDX        = mData
	mMenu      = mData + 0x10
	mWheelUp   = mData + 0x20
	mWheelDown = mData + 0x2c // key-state records are twelve bytes apart
	mMode      = mData + 0x41 // the pump's mode byte
	mApp       = mData + 0x50 // where the game keeps its application object
	mFileSize  = 0x2400
	mRelocSize = 88 // bytes of relocation table
	mFixups    = 31 // HIGHLOW entries in it
)

var mockSections = []struct {
	name                   string
	vsize, rva, rsize, raw uint32
	flags                  uint32
}{
	{".text", mCodeEnd, mText, 0x1000, 0x400, 0x60000020},
	{".rdata", 0x400, mRdata, 0x400, 0x1400, 0x40000040},
	{".data", 0x200, mData, 0x200, 0x1800, 0xc0000040},
	{".empty", 0x1000, mEmpty, 0, 0, 0xc0000080},
	{".rsrc", 0x200, mRsrc, 0x200, 0x1a00, 0x40000040},
	{".pad1", 0x200, mPad1, 0x200, 0x1c00, 0x40000040},
	{".pad2", 0x400, mPad2, 0x400, 0x1e00, 0x60000020},
	{".reloc", mRelocSize, mReloc, 0x200, 0x2200, 0x42000040},
}

// mockOff maps an RVA of the synthetic image to its file offset.
func mockOff(rva int) int {
	for _, s := range mockSections {
		if s.rsize > 0 && rva >= int(s.rva) && rva < int(s.rva+s.rsize) {
			return rva - int(s.rva) + int(s.raw)
		}
	}
	panic(fmt.Sprintf("unmapped mock RVA %#x", rva))
}

func (m mock) build() []byte {
	le := binary.LittleEndian
	b := make([]byte, mFileSize)
	const h = 0x40
	b[0], b[1] = 'M', 'Z'
	le.PutUint32(b[60:], h)
	le.PutUint32(b[h:], 0x4550)
	le.PutUint16(b[h+4:], 0x14c)
	le.PutUint16(b[h+6:], uint16(len(mockSections)))
	le.PutUint32(b[h+8:], 0x5c0ffee5) // link timestamp
	le.PutUint16(b[h+20:], 224)
	ch := uint16(0x0102)
	if m.laa {
		ch |= 0x20
	}
	le.PutUint16(b[h+22:], ch)
	o := h + 24
	le.PutUint16(b[o:], 0x10b)
	le.PutUint32(b[o+4:], 0x1000)   // SizeOfCode
	le.PutUint32(b[o+8:], 0xc00)    // SizeOfInitializedData
	le.PutUint32(b[o+16:], mEntry)  // entry point
	le.PutUint32(b[o+28:], mBase)   // ImageBase
	le.PutUint32(b[o+32:], 0x1000)  // SectionAlignment
	le.PutUint32(b[o+36:], 0x200)   // FileAlignment
	le.PutUint32(b[o+56:], mImage)  // SizeOfImage
	le.PutUint32(b[o+60:], 0x400)   // SizeOfHeaders
	le.PutUint32(b[o+64:], 0x12345) // CheckSum (stale on purpose)
	le.PutUint16(b[o+68:], 2)       // GUI subsystem
	le.PutUint16(b[o+70:], 0x8140)  // DYNAMIC_BASE | NX_COMPAT | TERMINAL_SERVER_AWARE
	le.PutUint32(b[o+92:], 16)
	le.PutUint32(b[o+104:], mRdata) // import directory
	le.PutUint32(b[o+108:], 80)
	le.PutUint32(b[o+136:], mReloc) // base relocation directory
	le.PutUint32(b[o+140:], mRelocSize)
	for i, s := range mockSections {
		at := o + 224 + i*40
		copy(b[at:at+8], s.name)
		le.PutUint32(b[at+8:], s.vsize)
		le.PutUint32(b[at+12:], s.rva)
		le.PutUint32(b[at+16:], s.rsize)
		le.PutUint32(b[at+20:], s.raw)
		le.PutUint32(b[at+36:], s.flags)
		if s.name == ".empty" && m.badEmptySection {
			// Executable, no raw data, raw pointer far beyond the file.
			le.PutUint32(b[at+20:], 0xfffffff0)
			le.PutUint32(b[at+36:], 0xe0000080)
		}
	}
	put := func(rva int, v uint32) { le.PutUint32(b[mockOff(rva):], v) }
	str := func(rva int, s string) { copy(b[mockOff(rva):], s) }

	// Imports: KERNEL32 (ExitProcess, GetModuleHandleA, GetProcAddress, Sleep),
	// USER32 (GetAsyncKeyState, GetKeyState, MessageBoxW, PeekMessageA,
	// GetMessageA, TranslateMessage, DispatchMessageA) and WINMM (timeGetTime).
	desc := func(i int, oft, ts, name, ft uint32) {
		d := mRdata + i*20
		put(d, oft)
		put(d+4, ts)
		put(d+12, name)
		put(d+16, ft)
	}
	var ts uint32
	if m.bound {
		ts = 0xffffffff
	}
	desc(0, mKILT, 0, mRdata+0xa0, mKIAT)
	desc(1, mILT, ts, mRdata+0xb0, mIAT)
	if !m.noWinmm {
		desc(2, mWILT, 0, mRdata+0x1f0, mWIAT)
	}
	second := uint32(mRdata + 0xf0) // GetKeyState
	if m.noGetKeyState {
		second = mRdata + 0x130 // GetFocus
	}
	kernel := []uint32{mRdata + 0xc0, mRdata + 0x1a0, mRdata + 0x1c0, mRdata + 0x1e0}
	if m.noGetProc {
		kernel = []uint32{mRdata + 0xc0, mRdata + 0x1a0, mRdata + 0x1e0}
	}
	for _, t := range []int{mKILT, mKIAT} {
		for i, name := range kernel {
			put(t+4*i, name)
		}
	}
	for _, t := range []int{mWILT, mWIAT} {
		put(t, mRdata+0x220)
	}
	for _, t := range []int{mILT, mIAT} {
		put(t, mRdata+0xd0)
		put(t+4, second)
		put(t+8, mRdata+0x110)
		for i, name := range []uint32{mRdata + 0x250, mRdata + 0x260, mRdata + 0x270, mRdata + 0x290} {
			put(t+12+4*i, name)
		}
	}
	str(mRdata+0xa0, "KERNEL32.dll\x00")
	str(mRdata+0xb0, "USER32.dll\x00")
	str(mRdata+0xc0+2, "ExitProcess\x00")
	str(mRdata+0xd0+2, "GetAsyncKeyState\x00")
	str(mRdata+0xf0+2, "GetKeyState\x00")
	str(mRdata+0x110+2, "MessageBoxW\x00")
	str(mRdata+0x130+2, "GetFocus\x00")
	str(mRdata+0x1a0+2, "GetModuleHandleA\x00")
	str(mRdata+0x1c0+2, "GetProcAddress\x00")
	str(mRdata+0x1e0+2, "Sleep\x00")
	str(mRdata+0x1f0, "WINMM.dll\x00")
	str(mRdata+0x220+2, "timeGetTime\x00")
	str(mRdata+0x250+2, "PeekMessageA\x00")
	str(mRdata+0x260+2, "GetMessageA\x00")
	str(mRdata+0x270+2, "TranslateMessage\x00")
	str(mRdata+0x290+2, "DispatchMessageA\x00")
	put(mFrame, 0x3c23d70b) // 0.010 as the game has it; the nearest float is one less
	put(mScale, math.Float32bits(1000))
	for lane := 0; lane < 4; lane++ {
		put(mSignMask+4*lane, 0x80000000)
	}
	put(mFull, 0x43b40000) // 360.0
	put(mPointers, mBase+mDX)
	put(mPointers+4, mBase+mMenu)

	// Code: int3 filler, then the structures the patcher recognises. The bytes
	// of the section after the code are left zero, as a linker leaves them.
	text := b[mockOff(mText) : mockOff(mText)+mCodeEnd]
	for i := range text {
		text[i] = 0xcc
	}
	code := func(rva int, x []byte) { copy(b[mockOff(rva):], x) }
	poll := func(rva int) {
		p := make([]byte, 0)
		for _, x := range strings.Fields(pollPattern) {
			if x == "??" {
				p = append(p, 0x11)
			} else {
				p = append(p, hexbytes(x)[0])
			}
		}
		slot := uint32(mBase + mIAT) // GetAsyncKeyState
		if m.slotOther {
			slot = mBase + mIAT + 8 // MessageBoxW
		}
		le.PutUint32(p[2:], slot)
		le.PutUint32(p[39:], mBase+mMenu)
		code(rva, p)
	}
	if !m.noPoll {
		poll(mPoll)
	}
	if m.dupPoll {
		poll(mPoll2)
	}
	if !m.noPerf {
		if m.perfPatched {
			code(mPerf, perfNew)
		} else {
			code(mPerf, perfOld)
		}
	}
	// Default controls: the routine, and the two tables it reads, as shipped.
	if !m.noControls {
		for i, x := range strings.Fields(sigDefaults) {
			v := byte(0x11)
			if x != "??" {
				v = hexbytes(x)[0]
			}
			b[mockOff(mDefault)+i] = v
		}
		put(mDefault+0x32, mBase+mKeys)
		put(mDefault+0x52, mBase+mKeysFR)
	}
	for i, id := range mockKeys {
		put(mKeys+4*i, id)
		put(mKeysFR+4*i, mockKeysFR[i])
	}

	// Aspect ratio: mov dword [edi+1A0h], 16/9 ; mov dword [edi+1A4h], 1.0
	if !m.noAspect {
		code(mAspect, hexbytes("C7 87 A0 01 00 00 39 8E E3 3F C7 87 A4 01 00 00 00 00 80 3F"))
	}

	// Native controls: each signature as the patcher looks for it, with the
	// operands it captures pointing where the game's point. The offsets are
	// restated here as plain numbers on purpose: changing one in native.go fails
	// these tests until it has been checked against the game again.
	sig := func(rva int, pattern string) {
		for i, x := range strings.Fields(pattern) {
			v := byte(0x11)
			if x != "??" {
				v = hexbytes(x)[0]
			}
			b[mockOff(rva)+i] = v
		}
	}
	// Keyboard fix, second part: the routine whose modifier test is corrected.
	if !m.noHeld {
		if m.heldFixed {
			sig(mHeld, heldCorrected())
		} else {
			sig(mHeld, heldRoutine)
		}
	}
	// Frame pacing: the startup code with the two routines it reaches, and the
	// limiter with its two constants and the slot it sleeps through.
	if m.noStartup {
		le.PutUint32(b[o+16:], mText)
	}
	rel := func(at, target int) { put(at, uint32(target-(at+4))) }
	code(mEntry, []byte{0xe8, 0, 0, 0, 0, 0xe9, 0, 0, 0, 0})
	rel(mEntry+1, mCookie)
	rel(mEntry+6, mMain)
	sig(mCookie, sigCookie)
	sig(mMain, sigMain)
	// The way out: in the startup routine WinMain is called and then exit; WinMain
	// calls the game's main routine. The other calls lead to any routine.
	if !m.noLeave {
		sig(mLeave, sigLeave)
		put(mLeave+3, mBase)
		rel(mLeave+8, mWinMain)
		rel(mLeave+15, mRotate)
		rel(mLeave+25, mExit)
		rel(mLeave+34, mInput)
	}
	sig(mWinMain, sigWinMain)
	rel(mWinMain+2, mRotate)
	rel(mWinMain+9, mInput)
	rel(mWinMain+18, mGame)
	sig(mGame, sigGameMain)
	put(mGame+4, mBase+mApp)
	sig(mExit, sigExit)
	rel(mExit+13, mInput)
	if !m.noLimiter {
		sig(mLimiter, sigLimiter)
		put(mLimiter+4, mBase+mFrame)
		put(mLimiter+17, mBase+mScale)
		put(mLimiter+39, mBase+mKIAT+4*uint32(len(kernel)-1)) // Sleep, the last
	}
	// Gameplay updates: the message pump as shipped or corrected, with the two
	// uses of its mode byte, the four import slots and the engine update it
	// calls (any routine will do), and the one place that calls it.
	if !m.noPump {
		code(mPumpWin, mockBytes(sigPump))
		if m.pumpFixed {
			for _, ed := range pumpEdits {
				code(mPumpWin+ed.at, hexbytes(ed.new))
			}
		}
		put(mPump+0x0e, mBase+mMode)
		put(mPump+0x5f, mBase+mMode)
		for i, at := range []int{0x1f, 0x2e, 0x48, 0x52} {
			put(mPump+at, mBase+mIAT+12+4*uint32(i))
		}
		put(mPump+0x67, mInput-(mPump+0x6b))
		code(mPumpUse, hexbytes("E8 00 00 00 00 84 C0 75 04"))
		back := uint32(mPump)
		put(mPumpUse+1, back-(mPumpUse+5))
	}
	sig(mMouse, sigMouse)
	put(mMouse+0x07, mBase+mSignMask)
	put(mMouse+0x0e, mBase+mFull+8) // an address the patcher has no use for, relocated all the same
	put(mMouse+0x23, mBase+mMenu)
	code(mMouse+0x3d, hexbytes("F3 0F 10 2D"))
	put(mMouse+0x41, mBase+mSignMask)
	sig(mMouse+0x9b, sigReentry)
	put(mMouse+0x9f, mBase+mFull)
	// Two calls out of the function, and the first 40h bytes of what they reach.
	call := func(at, target int) {
		b[mockOff(at)] = 0xe8
		put(at+1, uint32(target-(at+5)))
	}
	call(mMouse+0xeb, mRotate)
	call(mMouse+0x10b, mInput)
	for _, routine := range []struct {
		at         int
		start, end string
	}{{mRotate, "55 8B EC 83 EC 10", "C2 08 00"}, {mInput, "55 8B EC 83 EC 0C", "C2 04 00"}} {
		body := bytes.Repeat([]byte{0x90}, 0x40)
		copy(body, hexbytes(routine.start))
		copy(body[0x40-3:], hexbytes(routine.end))
		code(routine.at, body)
	}
	sig(mMouse+0x18d, sigZoom)
	code(mMouse+0x212, hexbytes("C2 04 00"))
	sig(mCapture, sigCapture)
	put(mCapture+0xc2, mBase+mDX)
	code(mCapture+0x170, hexbytes("C2 0C 00"))
	sig(mToggle, sigToggle)
	put(mToggle+0x8f, mBase+mDX)
	code(mToggle+0x1ff, hexbytes("C2 04 00"))
	code(mToggle+0x228, hexbytes("C2 04 00"))
	put(mWheel-0x5e, mBase+mWheelUp)
	sig(mWheel, sigWheel)
	put(mWheel+0x02, mBase+mWheelUp)
	put(mWheel+0x11, mBase+mWheelDown)

	if !m.noName {
		copy(b[mockOff(mRsrc)+0x40:], wide("Asterix & Obelix XXL 2"))
	}

	// The camera routines. What matters in each is how it begins, what the
	// camera fix displaces in it and where that is; the rest is filler.
	for _, routine := range []struct {
		at   int
		body string
	}{
		{mCamUpdate, "55 8B EC 83 EC 38 53 56 57 8B F9 90 90 90 90 90" + "FF B7 88 00 00 00 90 90" + "85 C0 0F B6 DB 90 90 90" + "F3 0F 10 8F A0 00 00 00" + "5F 5E 5B 8B E5 5D C3 CC"},
		{mCamPlace, "55 8B EC 81 EC 8C 01 00 00 8B D1 A1 00 00 00 00" + "E8 00 00 00 00" + "83 F8 03 0F 87 0A 00 00 00" + "90 90 90 90 90 90 90 90 90 90" + "5E 8B E5 5D C2 04 00 CC"},
		{mCamFocus, "55 8B EC 83 EC 68 56 8B F1 90 90 90 90 90 90 90" + "A8 01 75 18 F3 0F 10 86 EC 03 00 00" + "90 90 90 90" + "8B 45 FC F3 0F 10 45 A0" + "90 90 90 90" + "5E 5D C3 CC"},
		{mCamManager, "55 8B EC 83 EC 60 53 8B D9 90 E8 00 00 00 00 90" + "83 BB 24 03 00 00 00 90" + "8B 8B 28 03 00 00 90 90" + "8B 8B 28 03 00 00 90 90" + "E8 00 00 00 00 5B 5D C3"},
		{mCamCollide, "55 8B EC 81 EC B8 00 00 00 33 C0 8B E5 5D C2 14 00 CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC"},
		// The camera sector routine: the game's state, the call for the stick's
		// reading, the two instructions the boss camera's release displaces.
		{mBossSector, "53 8B DC 83 EC 08 83 E4 F8 A1 00 00 00 00 90 90" + "E8 00 00 00 00" + "0F 57 C9 F3 0F 10 00" + "0F 2E C8 90" + "8B E3 5B C2 04 00 CC CC CC CC CC CC CC CC CC CC"},
		{mBossReading, "55 8B EC 8B 45 08 8B 51 28 8B 49 2C 89 10 89 48 04 5D C2 04 00" + strings.Repeat(" CC", 0x40-21)},
		{mBossBlend, "55 8B EC 81 EC 94 00 00 00 53 56 8B F1 32 C0 5E 5B 8B E5 5D C3" + strings.Repeat(" CC", 0x40-21)},
		{mBossMake, "51 6A 4C 8B D0 C7 02 00 00 00 00 8B C2 C3 CC CC"},
		{mBossUpdate, "55 8B EC 51 56 57 8B F9 83 7F 44 00 5F 5E 8B E5 5D C3 CC CC CC CC CC CC CC CC CC CC CC CC CC CC"},
		// The clearance routine: the game's state, the call that looks for what
		// is overhead, the limit with 0.01 taken off, the jump the ramp ceiling
		// code is reached from, the path that keeps the height that came in, and
		// the way out both lead to.
		{mRamp, "55 8B EC 81 EC A0 00 00 00 57 8B F9 56 8B 35 00 00 00 00" + "E8 00 00 00 00" + "F3 0F 10 4D F0 F3 0F 5C 0D 00 00 00 00" + "E9 05 00 00 00" + "F3 0F 10 4D E4" + "8B 45 08 5E F3 0F 11 48 04 5F 8B E5 5D C2 14 00 CC"},
		{mRampProbe, "55 8B EC 8B 55 0C 53 8B 5D 10 33 C0 5B 5D C2 10 00" + strings.Repeat(" CC", 0x40-17)},
		// The rest of the longer clearance routine: was anything found (7
		// bytes), the jump to the fallback at +A0h, the call of the ray, the
		// fallback, and at +B0h the way out that keeps the place.
		{mFloorTail, "83 BF 10 05 00 00 04" + "0F 84 13 00 00 00" + "E8 00 00 00 00" + strings.Repeat(" CC", 14) +
			"8B 87 28 03 00 00 8B 40 0C C3" + strings.Repeat(" CC", 6) + "F3 0F 10 4D E4 F3 0F 10 45 FC C3" + strings.Repeat(" CC", 5)},
		{mRay, "55 8B EC 83 EC 1C 32 C0 89 4D F0 8B 45 0C 8B E5 5D C2 14 00" + strings.Repeat(" CC", 0x40-20)},
		// The validation of a step, which calls the floor query, and the
		// routine that takes a step, which calls the validation twice.
		{mCheck, "55 8B EC 56 8B 75 0C 57 8B F9 6A 01 56" + "E8 00 00 00 00" + "83 BF 78 03 00 00 04 0F 95 C0 5F 5E 5D C2 10 00" + strings.Repeat(" CC", 0x30-34)},
		{mStep, "55 8B EC 51 53 56 8B F1 8D 9E 64 03 00 00 6A 00" + "E8 00 00 00 00" + "84 C0 75 07 6A 01" + "E8 00 00 00 00" + "5E 5B 8B E5 5D C2 0C 00" + strings.Repeat(" CC", 0x30-40)},
	} {
		code(routine.at, hexbytes(strings.ReplaceAll(routine.body, " ", "")))
	}
	put(mCamPlace+0x0c, mBase+mMenu) // the game's state, as the mouse routine reads it
	call(mCamPlace+0x10, mCamCollide)
	sig(mCamClass, gameCamera.sigTable)
	put(mCamClass+gameCamera.offTable, mBase+mCamTable)
	put(mCamTable, mBase+mCamClass) // a table of functions holds addresses of code
	call(mCamManager+0x0a, mBossBlend)
	put(mBossSector+0x0a, mBase+mMenu)
	call(mBossSector+0x10, mBossReading)
	put(mBossMake+0x07, mBase+mBossTable)
	put(mBossTable, mBase+mBossMake)
	put(mBossTable+4, mBase+mBossUpdate)
	call(mCamManager+0x28, mRamp)
	put(mRamp+0x0f, mBase+mMenu)
	call(mRamp+0x13, mRampProbe)
	put(mRamp+0x21, mBase+mRampGap)
	call(mFloorTail+0x0d, mRay)
	call(mCheck+0x0d, mRampProbe)
	call(mStep+0x10, mCheck)
	call(mStep+0x1b, mCheck)
	put(mRampGap, 0x3c23d70a)

	// Base relocations: one block per page, HIGHLOW entries, padded to four bytes.
	r := b[mockOff(mReloc):]
	n := 8 + 2*len(mockTextFixups)
	if n%4 != 0 || n+36 != mRelocSize {
		panic("mock relocation table layout")
	}
	le.PutUint32(r[0:], mText)
	le.PutUint32(r[4:], uint32(n))
	for i, at := range mockTextFixups {
		le.PutUint16(r[8+2*i:], uint16(0x3000|(at-mText)))
	}
	le.PutUint32(r[n:], mRdata)
	le.PutUint32(r[n+4:], 16)
	le.PutUint16(r[n+8:], 0x3000|(mPointers-mRdata))
	le.PutUint16(r[n+10:], 0x3000|(mPointers+4-mRdata))
	le.PutUint16(r[n+12:], 0x3000|(mBossTable+4-mRdata))
	// one entry of padding, of the kind that fixes nothing up
	le.PutUint32(r[n+16:], mPad2)
	le.PutUint32(r[n+20:], uint32(8+2*len(mockPad2Fixups)))
	for i, at := range mockPad2Fixups {
		le.PutUint16(r[n+24+2*i:], uint16(0x3000|(at-mPad2)))
	}
	return b
}

// Addresses in the second code section that carry a relocation, in table order.
var mockPad2Fixups = []int{mCamPlace + 0x0c, mCamClass + gameCamera.offTable, mBossSector + 0x0a, mBossMake + 0x07, mRamp + 0x0f, mRamp + 0x21}

// mockPad2Reloc is the file offset of the table entry for one of those.
func mockPad2Reloc(rva int) int {
	for i, at := range mockPad2Fixups {
		if at == rva {
			return mockOff(mReloc) + mRelocSize - 2*len(mockPad2Fixups) + 2*i
		}
	}
	panic(fmt.Sprintf("no mock relocation at %#x", rva))
}

// The game's default key ids as shipped, restated here on purpose.
var (
	mockKeys   = [14]uint32{0x3b, 0x3c, 0x3d, 0x3e, 0x04, 0x13, 0x01, 0x4e, 0x4b, 0x16, 0x17, 0x1a, 0x11, 0x05}
	mockKeysFR = [14]uint32{0x3b, 0x3c, 0x3d, 0x3e, 0x04, 0x13, 0x11, 0x4e, 0x4b, 0x16, 0x1a, 0x17, 0x01, 0x05}
)

// Addresses in .text that carry a relocation, in table order.
var mockTextFixups = []int{mPoll + 2, mPoll + 39, mMouse + 0x07, mMouse + 0x0e, mMouse + 0x23, mMouse + 0x41, mMouse + 0x9f, mCapture + 0xc2, mToggle + 0x8f, mGame + 4, mWheel - 0x5e, mWheel + 0x02, mWheel + 0x11,
	mPump + 0x0e, mPump + 0x1f, mPump + 0x2e, mPump + 0x48, mPump + 0x52, mPump + 0x5f, mDefault + 0x32, mDefault + 0x52, mLeave + 3}

// mockRelocEntry is the file offset of the table entry for one of those addresses.
func mockRelocEntry(rva int) int {
	for i, at := range mockTextFixups {
		if at == rva {
			return mockOff(mReloc) + 8 + 2*i
		}
	}
	panic(fmt.Sprintf("no mock relocation at %#x", rva))
}

func mustAnalyze(t *testing.T, b []byte) Analysis {
	t.Helper()
	a, e := analyze(b)
	if e != nil {
		t.Fatal(e)
	}
	return a
}
func statuses(a Analysis) [4]string {
	return [4]string{a.Fixes[0].Status, a.Fixes[1].Status, a.Fixes[2].Status, a.Fixes[3].Status}
}
func changedOffsets(a, b []byte) []int {
	var d []int
	for i := range a {
		if a[i] != b[i] {
			d = append(d, i)
		}
	}
	return d
}

func TestSyntheticCoreBundle(t *testing.T) {
	b := mock{}.build()
	a := mustAnalyze(t, b)
	if statuses(a) != [4]string{ready, ready, ready, ready} {
		t.Fatal(a.Fixes)
	}
	out, names, e := buildBundle(b, a)
	if e != nil || len(names) != 4 {
		t.Fatal(e, names)
	}
	// Of the file as it was, exactly these bytes may change: the low byte of
	// each USER32 table entry for GetAsyncKeyState, the eleven bytes of the
	// modifier-key correction, the PE characteristics byte, the fifteen bytes
	// of the message pump's correction, and for the engine timing fix the
	// displacements of the two instructions that are redirected and what the
	// header says about the sections. The entry point, the game's code section
	// and the thread entry routine are none of them: nothing writes the low
	// frame rate workaround any more.
	const o = 0x40 + 24
	allowed := map[int]bool{0x40 + 22: true, mockOff(mILT): true, mockOff(mIAT): true}
	for i := range heldNew {
		allowed[mockOff(mHeld)+heldAt+i] = true
	}
	for _, r := range [][2]int{{mockOff(mPump) - 9, 7}, {mockOff(mPump) + 0x56, 7}, {mockOff(mPump) + 0x65, 1}, {mockOff(mEntry) + 6, 4}, {mockOff(mLeave) + 25, 4},
		{0x40 + 6, 1}, {o + 5, 1}, {o + 9, 1}, {o + 57, 1}, {o + 64, 3}, {o + 224 + 8*40, 80}} {
		for i := 0; i < r[1]; i++ {
			allowed[r[0]+i] = true
		}
	}
	if len(out) != len(b)+0x1200 || u32(out, o+16) != mEntry || !bytes.Equal(out[o+224:o+224+40], b[o+224:o+224+40]) {
		t.Fatal("size, entry point or the game's code section")
	}
	if !bytes.Equal(out[mockOff(mPerf):mockOff(mPerf)+14], perfOld) {
		t.Fatal("the thread entry routine was changed")
	}
	got := changedOffsets(b, out[:len(b)])
	for _, off := range got {
		if !allowed[off] {
			t.Fatalf("unexpected edit at %#x", off)
		}
	}
	// Every byte of the pump's correction and of the modifier-key correction did change.
	for _, off := range []int{mockOff(mPump) - 9, mockOff(mPump) - 3, mockOff(mPump) + 0x56, mockOff(mPump) + 0x5c, mockOff(mPump) + 0x65, mockOff(mHeld) + heldAt, mockOff(mEntry) + 6, mockOff(mLeave) + 25} {
		if !slices.Contains(got, off) {
			t.Fatalf("nothing written at %#x", off)
		}
	}
	// What was added: the code section with its mark, saying it holds the timer
	// code, and the data section, all zeros.
	if string(out[len(b):len(b)+14]) != "XXL2_CODE_002\x00" || out[len(b)+14] != 1 || !bytes.Equal(out[len(b)+0x1000:], make([]byte, 0x200)) {
		t.Fatal("the added sections")
	}
	after := mustAnalyze(t, out)
	if !allInstalled(after) {
		t.Fatal(after.Fixes)
	}
	// Both USER32 slots now name GetKeyState; nothing else in the import list moved.
	p, _ := parsePE(out)
	ts, e := p.userImports()
	if e != nil || len(ts) != 7 || ts[0].name != "GetKeyState" || ts[1].name != "GetKeyState" || ts[2].name != "MessageBoxW" || ts[3].name != "PeekMessageA" || ts[6].name != "DispatchMessageA" {
		t.Fatal(e, ts)
	}
	again, n2, e := buildBundle(out, after)
	if e != nil || len(n2) != 0 || !bytes.Equal(again, out) {
		t.Fatal("not idempotent", e, n2)
	}
}

func TestSyntheticVariants(t *testing.T) {
	for _, c := range []struct {
		label string
		m     mock
		want  [4]string
	}{
		{"low frame rate workaround in it", mock{perfPatched: true}, [4]string{ready, ready, ready, ready}},
		{"message pump corrected already", mock{pumpFixed: true}, [4]string{ready, applied, ready, ready}},
		{"LAA already set", mock{laa: true}, [4]string{ready, ready, ready, applied}},
		{"two polling loops", mock{dupPoll: true}, [4]string{unsupported, ready, ready, ready}},
		{"bound USER32 imports", mock{bound: true}, [4]string{unsupported, unsupported, ready, ready}},
		{"no GetKeyState import", mock{noGetKeyState: true}, [4]string{unsupported, ready, ready, ready}},
		{"loop reads another slot", mock{slotOther: true}, [4]string{unsupported, ready, ready, ready}},
		{"no thread entry routine", mock{noPerf: true}, [4]string{ready, ready, unsupported, ready}},
		{"no frame limiter", mock{noLimiter: true}, [4]string{ready, ready, unsupported, ready}},
		{"no message pump", mock{noPump: true}, [4]string{ready, unsupported, ready, ready}},
		{"no product name, both signatures", mock{noName: true}, [4]string{ready, ready, ready, ready}},
		{"name only: unrecognised build", mock{noPoll: true, noPerf: true, noLimiter: true, noPump: true}, [4]string{unsupported, unsupported, unsupported, unsupported}},
		{"name only, LAA already set", mock{noPoll: true, noPerf: true, noLimiter: true, noPump: true, laa: true}, [4]string{unsupported, unsupported, unsupported, applied}},
		// The message pump is recognition enough for its own correction, which
		// stands on its own signature like the keyboard fix. The engine timing fix
		// needs the thread entry routine as well as the limiter, and the header
		// flag keeps its own rule.
		{"name, pump and limiter only", mock{noPoll: true, noPerf: true}, [4]string{unsupported, ready, unsupported, unsupported}},
	} {
		a, e := analyze(c.m.build())
		if e != nil {
			t.Fatalf("%s: %v", c.label, e)
		}
		if statuses(a) != c.want {
			t.Fatalf("%s: got %v want %v", c.label, statuses(a), c.want)
		}
		for _, f := range a.Fixes {
			if f.Detail == "" {
				t.Fatalf("%s: %s has no explanation", c.label, f.Name)
			}
		}
	}
	// The limiter and the pump are found in the game only; they do not say that
	// this is the game.
	if _, e := analyze(mock{noName: true, noPoll: true, noPerf: true}.build()); e == nil {
		t.Fatal("accepted an image with neither the product name nor the signatures")
	}
	// Without the product name it takes both: the keyboard polling loop and the
	// thread entry routine, in either of its forms.
	for label, m := range map[string]mock{"the loop alone": {noName: true, noPerf: true}, "the thread entry routine alone": {noName: true, noPoll: true}, "two loops": {noName: true, dupPoll: true}} {
		if _, e := analyze(m.build()); e == nil || !strings.Contains(e.Error(), "Cannot establish XXL 2 (2018) identity") {
			t.Fatalf("an image without the product name, with %s: %v", label, e)
		}
	}
	if _, e := analyze(mock{noName: true, perfPatched: true}.build()); e != nil {
		t.Fatal(e)
	}
	// The thread entry routine is code. The same fourteen bytes in data, in
	// either form, are not it and do not make it ambiguous.
	for _, form := range [][]byte{perfOld, perfNew} {
		for _, m := range []mock{{}, {perfPatched: true}} {
			b := m.build()
			copy(b[mockOff(mRdata)+0x2b0:], form)
			copy(b[mockOff(mPad1):], form)
			p, _ := parsePE(b)
			want := threadsOriginal
			if m.perfPatched {
				want = threadsWorkaround
			}
			if state, at, _ := p.threadEntry(); state != want || at != mockOff(mPerf) {
				t.Fatalf("with % X in data: state %d at %#x", form[:3], state, at)
			}
		}
	}
	// Twice in code, in whichever forms, it is not known which is the routine.
	for _, form := range [][]byte{perfOld, perfNew} {
		b := mock{}.build()
		copy(b[mockOff(mSpare):], form)
		p, _ := parsePE(b)
		if state, _, detail := p.threadEntry(); state != threadsUnknown || !strings.Contains(detail, "found 2") {
			t.Fatalf("% X a second time in code: state %d, %s", form[:3], state, detail)
		}
		if f := mustAnalyze(t, b).Fixes[rowPacing]; f.Status != unsupported || len(f.Edits) != 0 {
			t.Fatalf("%+v", f)
		}
	}
	// The workaround makes the engine timing fix an update that replaces it: one
	// edit in place, the routine's three bytes, beside the code that goes into
	// the added sections. Without it there is nothing to change in place.
	if f := mustAnalyze(t, mock{perfPatched: true}.build()).Fixes[rowPacing]; !f.Update || !f.Replaces || !f.Sections || len(f.Edits) != 1 {
		t.Fatalf("%+v", f)
	}
	if f := mustAnalyze(t, mock{}.build()).Fixes[rowPacing]; f.Update || f.Replaces || !f.Sections || len(f.Edits) != 0 {
		t.Fatalf("%+v", f)
	}
}

// A build that only carries the product name must be left completely alone,
// whatever is ticked.
func TestUnrecognisedBuildIsNotModified(t *testing.T) {
	b := mock{noPoll: true, noPerf: true, noLimiter: true, noPump: true, noAspect: true}.build()
	a := mustAnalyze(t, b)
	fs := releaseFixes(b, a)
	for _, o := range []Options{{}, {LAA: true}, {Native: true}, {LAA: true, Native: true}, {LAA: true, Native: true, Aspect: 2.4}} {
		if planCount(fs, o) != 0 || aspectStatus(b).pending(o) {
			t.Fatal("Apply would be enabled for", o)
		}
		out, names, e := buildReleaseBundle(b, a, o)
		if e != nil || len(names) != 0 || !bytes.Equal(out, b) {
			t.Fatal(e, names)
		}
	}
}

// Regression: an executable section with no raw data whose raw pointer lies
// beyond the file used to panic in the signature scan.
func TestEmptySectionWithWildPointer(t *testing.T) {
	a := mustAnalyze(t, mock{badEmptySection: true}.build())
	if statuses(a) != [4]string{ready, ready, ready, ready} {
		t.Fatal(a.Fixes)
	}
}

func TestOptionalSelection(t *testing.T) {
	b := mock{}.build()
	a := mustAnalyze(t, b)
	fs := releaseFixes(b, a)
	// The signatures match, but the code behind them is not the game's.
	if fs[rowNative].Status != unsupported || !strings.Contains(fs[rowNative].Detail, "differs from the known builds") {
		t.Fatal("synthetic image accepted as a native-controls build:", fs[rowNative])
	}
	if defaultOptions != (Options{Native: true, Controls: true, Camera: true}) || essentials(Options{LAA: true, Aspect: 2.4}) != (Options{LAA: true, Native: true, Controls: true, Camera: true, Aspect: 2.4}) {
		t.Fatal("the essential features are always asked for; the 4 GB flag and the aspect ratio are not")
	}
	// As the patcher starts, on a build without the mouse-control code: the three
	// essential fixes only; the header flag is offered, not taken.
	if planCount(fs, defaultOptions) != 3 || displayStatusFor(rowLAA, fs[rowLAA], defaultOptions) != "Not selected" {
		t.Fatal(planCount(fs, defaultOptions), displayStatusFor(rowLAA, fs[rowLAA], defaultOptions))
	}
	if s := summary(fs, aspectStatus(b), mouseStatus(b), installState{found: true}, defaultOptions, false, savedNone); s != "Ready to install: Keyboard input fix, Gameplay update fix, Engine timing fix. A copy of the game as found is kept in XXL2Fix-Backups first. 2 essential fix(es) cannot be verified on this build and will be left out; see Details." {
		t.Fatal(s)
	}
	if word, ticked, free := modernRow(fs, defaultOptions, false); word != "Unsupported" || ticked || free {
		t.Fatal(word, ticked, free)
	}
	out, names, e := buildReleaseBundle(b, a, defaultOptions)
	if e != nil || len(names) != 3 || names[2] != pacingName || out[0x40+22] != b[0x40+22] {
		t.Fatal(e, names)
	}
	a2 := mustAnalyze(t, out)
	if statuses(a2) != [4]string{applied, applied, applied, ready} {
		t.Fatal(a2.Fixes)
	}
	fs2 := releaseFixes(out, a2)
	if s := summary(fs2, aspectStatus(out), mouseStatus(out), installState{base: "x"}, Options{}, false, savedNone); planCount(fs2, Options{}) != 0 || s != "All selected changes are applied. No changes needed. 2 essential fix(es) cannot be verified on this build and will be left out; see Details." {
		t.Fatal(s)
	}
	// Ticking the 4 GB item later adds just that one byte.
	if planCount(fs2, Options{LAA: true}) != 1 || displayStatusFor(rowLAA, fs2[rowLAA], Options{LAA: true}) != "Ready to install" {
		t.Fatal("LAA not offered after the core fixes")
	}
	out2, names, e := buildReleaseBundle(out, a2, Options{LAA: true})
	if e != nil || len(names) != 1 || len(changedOffsets(out, out2)) != 1 {
		t.Fatal(e, names)
	}
	// Same result as ticking it from the start.
	all, _, e := buildReleaseBundle(b, a, Options{LAA: true})
	if e != nil || !bytes.Equal(all, out2) {
		t.Fatal("selection order changes the output", e)
	}
}

func TestDiagnosticsText(t *testing.T) {
	b := mock{dupPoll: true}.build()
	a := mustAnalyze(t, b)
	d := diagnostics(b, releaseFixes(b, a), nil, Options{}, false, nil)
	for _, want := range []string{version, digest(b), fmt.Sprintf("%d bytes", mFileSize), "5C0FFEE5", "Keyboard input fix: Unsupported", "Expected one known polling loop; found 2.", "Not selected", "Build: a build this patcher has not seen", "Modern controls: Unsupported",
		"Minimum picture ratio: Current: 16:9", "value at file offset 0x546."} {
		if !strings.Contains(d, want) {
			t.Fatalf("missing %q in:\n%s", want, d)
		}
	}
	d = diagnostics([]byte("not a PE"), nil, nil, Options{}, false, fmt.Errorf("some reason"))
	if !strings.Contains(d, "Not analysed: some reason") {
		t.Fatal(d)
	}
}

// The section table must describe an image the Windows loader would accept:
// sections one after another in memory, none overlapping, out of order or
// beyond the image. Anything else is not analysed, so nothing is offered for it.
func TestSectionLayout(t *testing.T) {
	const o, table = 0x40 + 24, 0x40 + 24 + 224
	le := binary.LittleEndian
	field := func(b []byte, section, at int) []byte { return b[table+40*section+at:] } // 8 size in memory, 12 address, 16 size in the file
	const text, rdata, data, empty, pad1, pad2, reloc = 0, 1, 2, 3, 5, 6, 7
	for label, change := range map[string]func(b []byte){
		"one section grown over the next in memory": func(b []byte) { le.PutUint32(field(b, rdata, 8), 0x1001) },
		"two sections at one address":               func(b []byte) { le.PutUint32(field(b, data, 12), mRdata) },
		"sections out of order": func(b []byte) {
			le.PutUint32(field(b, pad1, 12), mPad2)
			le.PutUint32(field(b, pad2, 12), mPad1)
		},
		"a gap between sections": func(b []byte) {
			le.PutUint32(field(b, reloc, 12), mReloc+0x1000)
			le.PutUint32(b[o+56:], mImage+0x1000)
		},
		"an address off the section alignment":    func(b []byte) { le.PutUint32(field(b, pad2, 12), mPad2+0x200) },
		"the first section not after the headers": func(b []byte) { le.PutUint32(field(b, text, 12), 0) },
		"the last section past the image size":    func(b []byte) { le.PutUint32(b[o+56:], mImage-0x1000) },
		"a section of no size at all":             func(b []byte) { le.PutUint32(field(b, empty, 8), 0) },
		"the last section of no size at all": func(b []byte) {
			le.PutUint32(field(b, reloc, 8), 0)
			le.PutUint32(field(b, reloc, 16), 0)
		},
		"every section one page further on than the headers allow": func(b []byte) {
			for i := 0; i < len(mockSections); i++ {
				le.PutUint32(field(b, i, 12), le.Uint32(field(b, i, 12))+0x1000)
			}
			le.PutUint32(b[o+56:], mImage+0x1000)
		},
		"more in the file than the section's extent":     func(b []byte) { le.PutUint32(field(b, pad1, 16), 0x1200) },
		"sizes that wrap round in 32 bits":               func(b []byte) { le.PutUint32(field(b, reloc, 8), 0xfffff800) },
		"no section alignment":                           func(b []byte) { le.PutUint32(b[o+32:], 0) },
		"a section alignment that is not a power of two": func(b []byte) { le.PutUint32(b[o+32:], 0x1800) },
	} {
		b := mock{}.build()
		change(b)
		want := "section layout"
		if strings.Contains(label, "alignment") && !strings.Contains(label, "off the") {
			want = "section alignment"
		}
		_, e := analyze(b)
		if e == nil || !strings.Contains(e.Error(), want) {
			t.Fatalf("%s: got %v, want an error about the %s", label, e, want)
		}
		if nativeStatus(b).Status != unsupported || controlsStatus(b).Status != unsupported || aspectStatus(b).Found {
			t.Fatalf("%s: something is still offered", label)
		}
	}
	// What the patcher itself writes passes the same check, mouse controls and
	// their three added sections included.
	asGame(t)
	stock := mock{}.build()
	out, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = analyze(out); e != nil {
		t.Fatal(e)
	}
}

func fuzzSeeds() [][]byte {
	var out [][]byte
	for _, m := range []mock{{}, {perfPatched: true}, {laa: true}, {dupPoll: true}, {noName: true}, {noPoll: true, noPerf: true}, {bound: true}, {badEmptySection: true}, {heldFixed: true}, {noHeld: true}, {noLimiter: true}, {noStartup: true}, {noLeave: true}, {pumpFixed: true}, {noPump: true}, {perfPatched: true, pumpFixed: true}} {
		b := m.build()
		out = append(out, b)
		// The same image with the engine timing fix already in it: the timer code
		// in the added sections.
		if a, e := analyze(b); e == nil && a.Fixes[rowPacing].Status == ready {
			if with, _, e := buildSelected(b, a, [4]bool{false, false, true, false}); e == nil {
				out = append(out, with)
			}
		}
		// The same image with the mouse controls already installed, so that the
		// recognition and removal code sees near-valid input too: in this
		// version's layout, with the timer code beside them, and in the layout
		// of versions 0.1.5 to 0.1.14.
		if nat, e := addNative(b, defaultMouse); e == nil {
			out = append(out, nat)
			if both, e := withTimer(nat); e == nil {
				out = append(out, both)
				// ... and with the camera code beside both: whole; where the
				// image has the floor routines, without the floor seam code,
				// without the floor gap code, and without both, as the second
				// test build called 0.1.17 left it; as the first left it,
				// without the ramp ceiling code; and as version 0.1.16 did,
				// without the boss camera's release either.
				if all, e := withCamera(both); e == nil {
					out = append(out, all)
					if ad, e := inspect(all); e == nil && ad.w.Boss && ad.w.Ramp {
						w := ad.w
						if w.Gap && w.Seam {
							for _, less := range [][2]bool{{true, false}, {false, true}, {false, false}} {
								w.Gap, w.Seam = less[0], less[1]
								if earlier, e := addSections(ad.without(all), w); e == nil {
									out = append(out, earlier)
								}
							}
						}
						w.Ramp = false
						if earlier, e := addSections(ad.without(all), w); e == nil {
							out = append(out, earlier)
						}
						w.Boss = false
						if earlier, e := addSections(ad.without(all), w); e == nil {
							out = append(out, earlier)
						}
					}
				}
			}
		}
		// The camera code alone in the sections.
		if cam, e := addSections(b, payload{Camera: true}); e == nil {
			out = append(out, cam)
		}
		if old, e := addEarlier(b, mouseSettings{0.125, 40, true}); e == nil {
			out = append(out, old)
		}
	}
	// The timer request as v0.1.14-beta wrote it, alone and with that version's
	// mouse code.
	b := mock{}.build()
	copy(b[0x40+24+16:], b32(mPace))
	copy(b[0x40+24+224+8:], b32(mPace+pacingSize-mText))
	copy(b[mockOff(mPace):], pacingStub(mPace, mKIAT+4, mKIAT+8, mEntry))
	out = append(out, b)
	if old, e := addEarlier(b, defaultMouse); e == nil {
		out = append(out, old)
	}
	return out
}

// Run with: go test -run '^$' -fuzz FuzzAnalyze -fuzzminimizetime 100x
// Without -fuzz the seeds below still run as ordinary test cases.
func FuzzAnalyze(f *testing.F) {
	// Let the synthetic seeds count as the game, floor routines included, so
	// that mutations of them reach the installer and the removal code of every
	// part and not only the refusals.
	asGameWithFloor(f)
	for _, b := range fuzzSeeds() {
		f.Add(b, true, true, true, true, float32(43)/18, float32(0.08), float32(120), true)
		f.Add(b, false, true, true, true, float32(0), float32(0), float32(0), false)
		f.Add(b, false, true, true, false, float32(0), float32(0), float32(0), false)
		f.Add(b, false, false, false, true, float32(0), float32(0), float32(0), false)
		f.Add(b, false, false, false, false, float32(0), float32(0.05), float32(69), false)
	}
	f.Fuzz(func(t *testing.T, b []byte, laa, native, controls, cam bool, aspect, sensitivity, zoom float32, invert bool) {
		a, e := analyze(b)
		if e != nil {
			return
		}
		fs := releaseFixes(b, a)
		o := Options{LAA: laa, Native: native, Controls: controls, Camera: cam, Aspect: aspect, Mouse: mouseSettings{sensitivity, zoom, invert}}
		if !o.Mouse.valid() {
			// The window never passes on what is not a setting; the builder refuses it.
			if _, _, e := buildReleaseBundle(b, a, o); o.Mouse != (mouseSettings{}) && e == nil {
				t.Fatal("mouse settings out of range accepted")
			}
			o.Mouse = mouseSettings{}
		}
		asp, mouse := aspectStatus(b), mouseStatus(b)
		_ = summary(fs, asp, mouse, installState{found: len(ownMarks(b)) == 0}, o, false, savedOther)
		_, _, _ = modernRow(fs, o, false)
		_ = diagnostics(b, fs, nil, o, false, nil)
		_ = aspectDisplay(asp) + barsLine(asp, 1920, 1200, 1, savedPicture{Read: true}) + barsLine(asp, 1920, 1200, 2, savedPicture{})
		out, names, e := buildReleaseBundle(b, a, o)
		if e != nil {
			return
		}
		if (len(names) > 0) != canApply(fs, asp, mouse, o, false) {
			t.Fatalf("Apply offered: %v, but it installs %v", canApply(fs, asp, mouse, o, false), names)
		}
		if len(names) == 0 {
			if !bytes.Equal(out, b) {
				t.Fatal("changed without naming a fix")
			}
			return
		}
		// What is installed is what the window said would be.
		plan := planCount(fs, o)
		if asp.pending(o) {
			plan++
		}
		with := installingNative(fs, o.effective(fs)) && o.mouse() != defaultMouse // settings named beside a new installation
		if mouse.pending(o) || with {
			plan++
		}
		if len(names) != plan {
			t.Fatalf("installed %v but the plan said %d", names, plan)
		}
		// Whatever was installed, the input is still there underneath. Take the
		// added sections out of the output and of the input, where there are
		// sections that are recognised; in what is left of the output undo the
		// aspect ratio, the default controls, what the engine timing fix changed
		// in place and the correction of the message pump. What remains may
		// differ from the input only by the other core edits (at most 4 + 4 + 1
		// bytes, and 11 for the modifier-key correction) and, where sections were
		// built, the four checksum bytes that building them clears.
		rest, was, limit := bytes.Clone(out), b, 20
		adIn, eIn := inspect(b)
		adOut, eOut := inspect(out)
		if (eIn != nil) != (eOut != nil) {
			t.Fatalf("the added sections were recognised before (%v) and are not now (%v), or the other way round", eIn, eOut)
		}
		if eIn == nil {
			rest, was = bytes.Clone(adOut.without(out)), adIn.without(b)
			if adOut.layout != 0 && (adIn.layout != adOut.layout || adIn.w.Timer != adOut.w.Timer || adIn.w.Mouse != adOut.w.Mouse || adIn.w.Camera != adOut.w.Camera) {
				limit += 4
			}
			// The camera fix: in the sections afterwards exactly when it was
			// ready and asked for, or was there already.
			if want := adIn.w.Camera || fs[rowCamera].Status == ready && o.Camera; adOut.w.Camera != want {
				t.Fatalf("camera code in the sections: %v, expected %v", adOut.w.Camera, want)
			}
			if adOut.layout == 1 && adIn.layout != 1 || adIn.w.Timer && !adOut.w.Timer || adIn.w.Mouse && !adOut.w.Mouse || adIn.w.Camera && !adOut.w.Camera || adIn.w.Boss && !adOut.w.Boss || adIn.w.Ramp && !adOut.w.Ramp ||
				adIn.w.Gap && !adOut.w.Gap || adIn.w.Seam && !adOut.w.Seam {
				t.Fatalf("the sections lost something, or went back to the earlier layout: %+v, were %+v", adOut.w, adIn.w)
			}
			// The boss camera's release: never without the camera code and the
			// mouse code; and where the camera fix was asked for and both are
			// there, in whenever this executable takes it.
			if adOut.w.Boss && !(adOut.w.Camera && adOut.w.Mouse) {
				t.Fatalf("the boss camera's release without what it needs: %+v", adOut.w)
			}
			if o.Camera && adOut.w.Camera && adOut.w.Mouse && !adOut.w.Boss && bossFits(adOut.without(out)) == nil {
				t.Fatalf("the camera fix was asked for and its fourth part fits but is not there: %+v", adOut.w)
			}
			// The ramp ceiling code: never without the camera code; there
			// whenever the camera fix was asked for and this executable takes it.
			if adOut.w.Ramp && !adOut.w.Camera {
				t.Fatalf("the ramp ceiling code without the camera code: %+v", adOut.w)
			}
			if o.Camera && adOut.w.Camera && !adOut.w.Ramp && rampFits(adOut.without(out)) == nil {
				t.Fatalf("the camera fix was asked for and its fifth part fits but is not there: %+v", adOut.w)
			}
			// The floor gap code and the floor seam code: the same.
			if (adOut.w.Gap || adOut.w.Seam) && !adOut.w.Camera {
				t.Fatalf("floor code without the camera code: %+v", adOut.w)
			}
			if o.Camera && adOut.w.Camera && !adOut.w.Gap && gapFits(adOut.without(out)) == nil {
				t.Fatalf("the camera fix was asked for and its sixth part fits but is not there: %+v", adOut.w)
			}
			if o.Camera && adOut.w.Camera && !adOut.w.Seam && seamFits(adOut.without(out)) == nil {
				t.Fatalf("the camera fix was asked for and the floor seam code fits but is not there: %+v", adOut.w)
			}
		}
		now, e := analyze(out)
		if e != nil {
			t.Fatalf("patched output no longer analyses: %v", e)
		}
		for _, row := range []int{rowPump, rowPacing} {
			// An essential fix: it goes in with whatever else does, and one that
			// was not ready reads afterwards as it did before.
			f := fs[row]
			if f.Status != ready {
				if now.Fixes[row].Status != f.Status {
					t.Fatalf("%s went from %q to %q", f.Name, f.Status, now.Fixes[row].Status)
				}
				continue
			}
			if now.Fixes[row].Status != applied {
				t.Fatalf("%s was ready and is not installed", f.Name)
			}
			for _, ed := range f.Edits {
				copy(rest[ed.Off:], b[ed.Off:ed.Off+len(ed.Data)])
			}
		}
		// The engine timing fix leaves the request in and the workaround out,
		// whichever of the two it had to write; and nothing puts the workaround in.
		if p, e := parsePE(out); e == nil && fs[rowPacing].Status == ready {
			if state, _, _ := p.threadEntry(); state != threadsOriginal {
				t.Fatal("the engine timing fix is installed and the thread entry routine is not as shipped")
			}
			if f, own := p.request(); f.Status != applied || own != slices.Contains(ownMarks(out), "timer request") {
				t.Fatal("the engine timing fix is installed without a timer request")
			}
		}
		if pb, e := parsePE(b); e == nil {
			if state, _, _ := pb.threadEntry(); state == threadsOriginal {
				if po, e := parsePE(out); e == nil {
					if after, _, _ := po.threadEntry(); after == threadsWorkaround {
						t.Fatal("the low frame rate workaround was installed")
					}
				}
			}
		}
		if asp.pending(o) {
			now := aspectStatus(out)
			if !now.Found || math.Float32bits(now.Cur) != math.Float32bits(aspect) || names[len(names)-1] != aspectChange(asp.Cur, aspect) {
				t.Fatalf("aspect ratio not set as planned: %+v %v", now, names)
			}
			binary.LittleEndian.PutUint32(rest[now.Off:], math.Float32bits(asp.Cur))
			names = names[:len(names)-1]
		} else if o.Aspect != 0 && aspectStatus(out).Found != asp.Found {
			t.Fatal("aspect-ratio instruction appeared or vanished")
		}
		if len(names) > 0 && names[len(names)-1] == controlsName {
			if s := controlsStatus(out); s.Status != applied {
				t.Fatalf("default controls installed but then reported as %q: %s", s.Status, s.Detail)
			}
			for _, ed := range fs[rowControls].Edits {
				copy(rest[ed.Off:], b[ed.Off:ed.Off+len(ed.Data)])
			}
			names = names[:len(names)-1]
		}
		// Mouse settings: changed in place on an installed patch, or named beside a
		// new one. Either way the result holds them.
		switch {
		case mouse.pending(o):
			now := mouseStatus(out)
			if !now.Found || now.Cur != o.Mouse || names[len(names)-1] != mouseChange(mouse.Cur, o.Mouse) {
				t.Fatalf("mouse settings not set as planned: %+v %v", now, names)
			}
			names = names[:len(names)-1]
		case with:
			if now := mouseStatus(out); !now.Found || now.Cur != o.Mouse || names[len(names)-1] != mouseInstalled(o.Mouse) {
				t.Fatalf("mouse controls not installed with the settings chosen: %+v %v", now, names)
			}
			names = names[:len(names)-1]
		default:
			if now := mouseStatus(out); now.Found != (mouse.Found || installingNative(fs, o.effective(fs))) || mouse.Found && now.Cur != mouse.Cur {
				t.Fatalf("mouse settings changed without being chosen: %+v, were %+v", now, mouse)
			}
		}
		if len(names) > 0 && names[len(names)-1] == nativeName {
			if s := nativeStatus(out); s.Status != applied || adOut.layout != 2 || !adOut.w.Mouse {
				t.Fatalf("mouse controls installed but then reported as %q: %s", s.Status, s.Detail)
			}
		} else if fs[rowNative].Status == ready && native {
			t.Fatal("mouse controls were ready and ticked but not installed")
		}
		if fs[rowPacing].Status == ready && fs[rowPacing].Sections && (adOut.layout != 2 || !adOut.w.Timer) {
			t.Fatal("the engine timing fix went in and the timer code is not in the sections")
		}
		if len(rest) != len(was) || len(changedOffsets(was, rest)) > limit {
			t.Fatalf("unexpected extent of change: %d bytes", len(changedOffsets(was, rest)))
		}
		again, n2, e := buildReleaseBundle(out, now, o)
		if e != nil || len(n2) != 0 || !bytes.Equal(again, out) {
			t.Fatalf("not idempotent: %v %v", e, n2)
		}
	})
}

func FuzzVDF(f *testing.F) {
	f.Add(`"libraryfolders" { "0" { "path" "C:\\Program Files (x86)\\Steam" "apps" { "887060" "1" } } // c
 "1" { "path" "D:\\SteamLibrary" } }`)
	f.Add(`"AppState" { "appid" "887060" "installdir" "XXL2" }`)
	f.Add(strings.Repeat("a{", 40))
	f.Fuzz(func(t *testing.T, s string) {
		if v, e := parseVDF(s); e == nil {
			_ = getKV(getKV(v, "libraryfolders").children, "path").val
		}
	})
}
