package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// The engine timing fix: the timer request and its release in the added
// sections, and the thread entry routine as the game shipped it.

// earlierForm gives an output as versions 0.1.11 to 0.1.13 wrote it for the
// same selection. The added sections are taken out, which puts the two
// redirected instructions of the startup code back, and if they held the mouse
// code, that code is built again in the layout of those versions. The message
// pump is as shipped (the bytes of b, the image the output was made from). And
// the low frame rate workaround, which those versions installed and this one
// takes out, is in.
func earlierForm(t *testing.T, out, b []byte) []byte {
	t.Helper()
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	pump := p.pump()
	ad, e := inspect(out)
	if pump.Status != ready || e != nil || ad.layout != 2 || !ad.w.Timer {
		t.Fatalf("nothing to take back: %+v, %+v (%v)", pump, ad.w, e)
	}
	c := bytes.Clone(ad.core)
	for _, ed := range pump.Edits {
		if bytes.Equal(c[ed.Off:ed.Off+len(ed.Data)], b[ed.Off:ed.Off+len(ed.Data)]) {
			t.Fatalf("nothing written at %#x", ed.Off)
		}
		copy(c[ed.Off:], b[ed.Off:ed.Off+len(ed.Data)])
	}
	state, at, _ := p.threadEntry()
	if state == threadsUnknown || !bytes.Equal(c[at:at+3], perfOld[:3]) {
		t.Fatalf("the thread entry routine is not as shipped in the output: % X", c[at:at+3])
	}
	copy(c[at:], perfNew[:3])
	if !ad.w.Mouse {
		// Those versions added no sections without the mouse code, and so left
		// the checksum field as it was.
		copy(c[p.opt+64:], b[p.opt+64:p.opt+68])
		return c
	}
	if c, e = addEarlier(c, ad.w.M); e != nil {
		t.Fatal(e)
	}
	return c
}

// withWorkaround returns a copy of an image with the low frame rate workaround
// written into it by hand: the three bytes ccollomb's instructions give.
func withWorkaround(t *testing.T, b []byte) []byte {
	t.Helper()
	p, _ := parsePE(b)
	state, at, _ := p.threadEntry()
	if state != threadsOriginal {
		t.Fatal("no thread entry routine as shipped")
	}
	c := bytes.Clone(b)
	copy(c[at:], perfNew[:3])
	return c
}

// The request for the two known builds, as the GNU assembler produces it from
// the listing in docs/TECHNICAL-NOTES.md (as --32, ld -Ttext=<where it goes>,
// objcopy -O binary). Restated here on purpose: pacingStub must arrive at the
// same bytes without an assembler.
const (
	stubTail  = " 57 49 4E 4D 4D 2E 64 6C 6C 00 74 69 6D 65 42 65 67 69 6E 50 65 72 69 6F 64 00"
	stubGOG   = "9C 60 E8 00 00 00 00 5B 81 EB 87 E2 98 00 8D 83 BC E2 98 00 50 FF 93 90 F2 98 00 85 C0 74 16 8D 8B C6 E2 98 00 51 50 FF 93 38 F2 98 00 85 C0 74 04 6A 01 FF D0 61 9D E9 92 F0 9E FF" + stubTail
	stubSteam = "9C 60 E8 00 00 00 00 5B 81 EB A7 FD 98 00 8D 83 DC FD 98 00 50 FF 93 50 02 99 00 85 C0 74 16 8D 8B E6 FD 98 00 51 50 FF 93 F8 01 99 00 85 C0 74 04 6A 01 FF D0 61 9D E9 64 DA 9E FF" + stubTail
)

// The request of the research build for the GOG executable, as the
// maintainer's report of 14 December 2026 lists it (section 7.4): 88 bytes of
// code and four strings. researchStub must arrive at the same 195 bytes.
const (
	researchCode = "9C 60 E8 00 00 00 00 5B 81 EB 87 E2 98 00 8D 83 D8 E2 98 00 50 FF 93 90 F2 98 00 85 C0 74 1A 8D 8B E2 E2 98 00 51 50 FF 93 38 F2 98 00 85 C0 74 08 6A 01 FF D0 85 C0 74 18 6A 10 8D 83 F2 E2 98 00 50 8D 83 02 E3 98 00 50 6A 00 FF 93 60 F5 98 00 61 9D E9 76 F0 9E FF"
	researchText = "WINMM.dll\x00timeBeginPeriod\x00XXL2 timer test\x001 ms timer request failed. Do not use this run for benchmarking.\x00"
)

// Where everything is in the two builds, found by hand; the tests check that
// the signatures and the import names alone lead there.
var pacedBuilds = []struct {
	name                            string
	limiter                         uint32 // where the limiter's signature starts
	entry, at, getModule, getProc   uint32 // the startup code, where the request goes, the two slots
	entryOff, sizeOff, atOff, spare int    // file offsets of the three edits; unused bytes after the code
	thread                          int    // file offset of the thread entry routine
	stub                            string
}{
	{"GOG", 0x456c05, 0x37d34e, 0x98e280, 0x98f290, 0x98f238, 0x160, 0x238, 0x98d680, 386, 0x64a780, stubGOG},
	{"Steam", 0x457295, 0x37d840, 0x98fda0, 0x990250, 0x9901f8, 0x160, 0x238, 0x98f1a0, 98, 0x64ad70, stubSteam},
}

func TestPacingStubBytes(t *testing.T) {
	for _, k := range pacedBuilds {
		s := pacingStub(k.at, k.getModule, k.getProc, k.entry)
		if len(s) != pacingSize || !bytes.Equal(s, hexbytes(k.stub)) {
			t.Fatalf("%s: % X", k.name, s)
		}
		// The jump is where the recognition expects it, and it leads to the entry.
		if s[offPacingJmp] != 0xe9 || k.at+offPacingJmp+5+u32(s, offPacingJmp+1) != k.entry {
			t.Fatal(k.name, "jump")
		}
	}
	// The research build's request, which this patcher recognises and never writes.
	k := pacedBuilds[0]
	if r := researchStub(k.at, k.getModule, k.getProc, 0x98f560, k.entry); len(r) != researchSize || !bytes.Equal(r, append(hexbytes(researchCode), researchText...)) {
		t.Fatalf("research request: % X", r)
	}
}

// The request and its release for the two known builds, as the GNU assembler
// produces them from the listing in docs/TECHNICAL-NOTES.md (as --32, linked
// at the address of the request, objcopy -O binary). Restated here on purpose:
// timerRequest and timerRelease must arrive at the same bytes without an
// assembler.
var timerBuilds = []struct {
	name                                 string
	code, getModule, getProc, main, exit uint32 // .xxlcode, the two import slots, the startup routine, exit
	jump, call                           uint32 // the displacements that are redirected
	limiter, entry, winMain, gameMain    uint32
	jumpOff, callOff, thread             int // file offsets
	request, release                     string
}{
	{"GOG", 0x2092000, 0x98f290, 0x98f238, 0x37d1c5, 0x39f5d8, 0x37d354, 0x37d2c8, 0x456c05, 0x37d34e, 0x3cbf80, 0x651590, 0x37c754, 0x37c6c8, 0x64a780,
		"9C 60 E8 00 00 00 00 5B 81 EB 17 20 09 02 8D 83 AC 20 09 02 50 FF 93 90 F2 98 00 B2 81 85 C0 74 20 8D 8B B6 20 09 02 51 50 FF 93 38 F2 98 00 B2 82 85 C0 74 0C 6A 01 FF D0 B2 83 85 C0 75 02 B2 01 88 93 00 30 09 02 61 9D E9 67 B1 2E FE",
		"9C 60 E8 00 00 00 00 5B 81 EB 67 20 09 02 80 BB 00 30 09 02 01 75 2E 8D 83 AC 20 09 02 50 FF 93 90 F2 98 00 85 C0 74 1D 8D 8B C6 20 09 02 51 50 FF 93 38 F2 98 00 85 C0 74 0B C6 83 00 30 09 02 02 6A 01 FF D0 61 9D E9 2C D5 30 FE"},
	{"Steam", 0x2093000, 0x990250, 0x9901f8, 0x37d6b7, 0x39fb35, 0x37d846, 0x37d7ba, 0x457295, 0x37d840, 0x3cc480, 0x651b80, 0x37cc46, 0x37cbba, 0x64ad70,
		"9C 60 E8 00 00 00 00 5B 81 EB 17 30 09 02 8D 83 AC 30 09 02 50 FF 93 50 02 99 00 B2 81 85 C0 74 20 8D 8B B6 30 09 02 51 50 FF 93 F8 01 99 00 B2 82 85 C0 74 0C 6A 01 FF D0 B2 83 85 C0 75 02 B2 01 88 93 00 40 09 02 61 9D E9 59 A6 2E FE",
		"9C 60 E8 00 00 00 00 5B 81 EB 67 30 09 02 80 BB 00 40 09 02 01 75 2E 8D 83 AC 30 09 02 50 FF 93 50 02 99 00 85 C0 74 1D 8D 8B C6 30 09 02 51 50 FF 93 F8 01 99 00 85 C0 74 0B C6 83 00 40 09 02 02 6A 01 FF D0 61 9D E9 89 CA 30 FE"},
}

func TestTimerCodeBytes(t *testing.T) {
	for _, k := range timerBuilds {
		tp := timerPlaces{k.code + 0x10, k.code + 0x60, k.code + 0xac, k.code + 0x1000, k.getModule, k.getProc, k.main, k.exit}
		req, rel := timerRequest(tp), timerRelease(tp)
		if len(req) != requestSize || !bytes.Equal(req, hexbytes(k.request)) {
			t.Fatalf("%s request: % X", k.name, req)
		}
		if len(rel) != releaseSize || !bytes.Equal(rel, hexbytes(k.release)) {
			t.Fatalf("%s release: % X", k.name, rel)
		}
		// Each ends in the jump that taking it out again reads.
		if req[offRequestJmp] != 0xe9 || tp.request+requestSize+u32(req, offRequestJmp+1) != k.main || rel[offReleaseJmp] != 0xe9 || tp.release+releaseSize+u32(rel, offReleaseJmp+1) != k.exit {
			t.Fatal(k.name, "jumps")
		}
	}
	// The three names, and where the second and third begin.
	if timerNames != "WINMM.dll\x00timeBeginPeriod\x00timeEndPeriod\x00" || timerNames[offNameBegin:offNameBegin+16] != "timeBeginPeriod\x00" || timerNames[offNameEnd:] != "timeEndPeriod\x00" {
		t.Fatal("names")
	}
	if lowerFirst("") != "" || lowerFirst("The limiter.") != "the limiter." {
		t.Fatal("lowerFirst")
	}
	// What the state byte can hold.
	if timerHeld != 1 || timerReleased != 2 || timerNoModule != 0x81 || timerNoEntry != 0x82 || timerRefused != 0x83 {
		t.Fatal("state values")
	}
}

// paced is the synthetic image with the engine timing fix installed and nothing else.
func paced(t *testing.T, b []byte) []byte {
	t.Helper()
	out, names, e := buildSelected(b, mustAnalyze(t, b), [4]bool{false, false, true, false})
	if e != nil || len(names) != 1 || names[0] != pacingName {
		t.Fatal(e, names)
	}
	return out
}

func TestPacingOnSyntheticImage(t *testing.T) {
	b := mock{}.build()
	f := mustAnalyze(t, b).Fixes[rowPacing]
	if f.Name != "Engine timing fix" || f.Status != ready || f.Update || f.Replaces || !f.Sections || len(f.Edits) != 0 ||
		!strings.Contains(f.Detail, "the timer request and its release go into .xxlcode") || !strings.Contains(f.Detail, "The scheduler's thread entry routine is as shipped") {
		t.Fatalf("%+v", f)
	}
	if m := ownMarks(b); len(m) != 0 {
		t.Fatal(m)
	}
	out := paced(t, b)
	// Two sections more; in the game's own bytes, the two displacements, and
	// in the header what describes the sections.
	jump, call := mockOff(mEntry)+6, mockOff(mLeave)+25
	if len(out) != len(b)+0x1200 || u32(out, 0x40+24+16) != mEntry || u32(out, 0x40+24+224+8) != mCodeEnd {
		t.Fatal("the entry point or the game's code section changed", len(out))
	}
	for _, off := range changedOffsets(b, out[:len(b)]) {
		if !(off >= jump && off < jump+4 || off >= call && off < call+4 || off < 0x400) {
			t.Fatalf("unexpected edit at %#x", off)
		}
	}
	code := mImage + uint32(timerAlone.request)
	if uint32(mEntry+10)+u32(out, jump) != code || uint32(mLeave+29)+u32(out, call) != mImage+uint32(timerAlone.release) {
		t.Fatal("not redirected to the request and the release")
	}
	// Installed: recognised, nothing left to write, and one of the patcher's marks.
	a := mustAnalyze(t, out)
	if f = a.Fixes[rowPacing]; statuses(a) != [4]string{ready, ready, applied, ready} || len(f.Edits) != 0 || f.Sections ||
		!strings.Contains(f.Detail, "The timer request and its release are in .xxlcode (0xD4 of 0x1000 bytes in use)") || !strings.Contains(f.Detail, "the byte at 0x40A000 of the running game") {
		t.Fatalf("%+v", a.Fixes)
	}
	if m := ownMarks(out); !slices.Equal(m, []string{"timer request", "added sections"}) {
		t.Fatal(m)
	}
	again, names, e := buildSelected(out, a, [4]bool{false, false, true, false})
	if e != nil || len(names) != 0 || !bytes.Equal(again, out) {
		t.Fatal("not idempotent", e, names)
	}
	// Left out of a selection, it is left out of the file.
	rest, names, e := buildSelected(b, mustAnalyze(t, b), [4]bool{true, true, false, true})
	if e != nil || len(names) != 3 || len(rest) != len(b) || !bytes.Equal(rest[jump:jump+4], b[jump:jump+4]) || !bytes.Equal(rest[call:call+4], b[call:call+4]) {
		t.Fatal(e, names)
	}
	// With the others it is the same code: the fixes do not depend on each
	// other. Taken out again, the image is the one without it.
	all, _, e := buildBundle(b, mustAnalyze(t, b))
	if e != nil || !allInstalled(mustAnalyze(t, all)) {
		t.Fatal(e)
	}
	back, w, e := strip(all)
	want := bytes.Clone(rest)
	put32(want, 0x40+24+64, 0)
	if e != nil || w != (payload{Timer: true}) || !bytes.Equal(back, want) {
		t.Fatal("the timer code is not the only difference", e)
	}
	if !bytes.Equal(all[len(b):], out[len(b):]) {
		t.Fatal("the sections differ with the other fixes in")
	}
}

// The two halves of the fix: the timer request, and the thread entry routine
// as shipped. Every state of the two that is recognised, with the message pump
// corrected already and not, since the two fixes have nothing to do with each
// other.
func TestTimingStates(t *testing.T) {
	const entryField, sizeField = 0x40 + 24 + 16, 0x40 + 24 + 224 + 8
	thread := mockOff(mPerf)
	for _, pumped := range []bool{false, true} {
		stock := mock{pumpFixed: pumped}.build()
		// The image every recognised state must end as: the request in, the
		// routine as shipped.
		done := paced(t, stock)
		research := func(b []byte) []byte { // the research build's request in place of none
			c := bytes.Clone(b)
			c[mockOff(mRdata+0x110+2)+10] = 'A'
			copy(c[mockOff(mPace):], researchStub(mPace, mKIAT+4, mKIAT+8, mIAT+8, mEntry))
			copy(c[entryField:], b32(mPace))
			copy(c[sizeField:], b32(mPace+researchSize-mText))
			return c
		}
		before := func(b []byte) []byte { // the request as v0.1.14-beta wrote it
			c := bytes.Clone(b)
			copy(c[mockOff(mPace):], pacingStub(mPace, mKIAT+4, mKIAT+8, mEntry))
			copy(c[entryField:], b32(mPace))
			copy(c[sizeField:], b32(mPace+pacingSize-mText))
			return c
		}
		for label, c := range map[string]struct {
			b        []byte
			status   string
			update   bool
			replaces bool
			edits    int
			sections bool
			own      bool // the request in it is this patcher's mark
			same     bool // Apply gives the image called done
		}{
			"as shipped, no request":           {stock, ready, false, false, 0, true, false, true},
			"workaround, no request":           {withWorkaround(t, stock), ready, true, true, 1, true, false, true},
			"as shipped, request":              {done, applied, false, false, 0, false, true, true},
			"workaround, request":              {withWorkaround(t, done), ready, true, true, 1, false, true, true},
			"as shipped, request of v0.1.14":   {before(stock), ready, true, false, 3, true, true, true},
			"workaround, request of v0.1.14":   {withWorkaround(t, before(stock)), ready, true, true, 4, true, true, true},
			"as shipped, the research request": {research(stock), applied, false, false, 0, false, false, false},
			"workaround, the research request": {withWorkaround(t, research(stock)), ready, true, true, 1, false, false, false},
		} {
			a := mustAnalyze(t, c.b)
			f := a.Fixes[rowPacing]
			if f.Status != c.status || f.Update != c.update || f.Replaces != c.replaces || len(f.Edits) != c.edits || f.Sections != c.sections || f.Detail == "" {
				t.Fatalf("%s (pump corrected: %v): %+v", label, pumped, f)
			}
			if want := map[bool]string{false: ready, true: applied}[pumped]; a.Fixes[rowPump].Status != want {
				t.Fatalf("%s: the message pump reads %s", label, a.Fixes[rowPump].Status)
			}
			if c.replaces != hadWorkaround(releaseFixes(c.b, a)) || c.replaces != strings.Contains(f.Detail, "It is replaced") {
				t.Fatalf("%s: %s", label, f.Detail)
			}
			// This patcher's request is its mark whatever stands beside it: a game
			// that has it and the workaround is not a game as found.
			if marks := ownMarks(c.b); slices.Contains(marks, "timer request") != c.own {
				t.Fatalf("%s: marks %v", label, marks)
			}
			// The edit that takes the workaround out is the last, and is the three
			// bytes the routine shipped with.
			if c.replaces {
				if ed := f.Edits[len(f.Edits)-1]; ed.Off != thread || !bytes.Equal(ed.Data, hexbytes("55 8B EC")) {
					t.Fatalf("%s: %#x % X", label, ed.Off, ed.Data)
				}
			}
			out, names, e := buildSelected(c.b, a, [4]bool{false, false, true, false})
			if e != nil || (len(names) == 1) != (c.status == ready) {
				t.Fatalf("%s: %v %v", label, e, names)
			}
			after := mustAnalyze(t, out)
			if after.Fixes[rowPacing].Status != applied || after.Fixes[rowPacing].Update || after.Fixes[rowPump].Status != a.Fixes[rowPump].Status {
				t.Fatalf("%s: afterwards %+v", label, after.Fixes[rowPacing])
			}
			// The routine is as shipped, the workaround's signature is nowhere, and
			// the pump is as it was.
			if !bytes.Equal(out[thread:thread+14], perfOld) || bytes.Contains(out, perfNew) || !bytes.Equal(out[mockOff(mPumpWin):mockOff(mPumpWin)+124], c.b[mockOff(mPumpWin):mockOff(mPumpWin)+124]) {
				t.Fatalf("%s: thread entry % X", label, out[thread:thread+3])
			}
			if c.same != bytes.Equal(out, done) {
				t.Fatalf("%s: converges on the same image: %v", label, !c.same)
			}
			if !c.same && (!bytes.Equal(out[mockOff(mPace):mockOff(mPace)+researchSize], c.b[mockOff(mPace):mockOff(mPace)+researchSize]) || len(ownMarks(out)) != 0 || len(out) != len(c.b)) {
				t.Fatalf("%s: the research request was changed, or counted as this patcher's", label)
			}
			// Whichever request it is, a second Apply has nothing left to do.
			if again, names, e := buildSelected(out, after, [4]bool{false, false, true, false}); e != nil || len(names) != 0 || !bytes.Equal(again, out) {
				t.Fatalf("%s: not idempotent", label)
			}
		}
		// Where nothing is offered: the request cannot be made (then a workaround
		// that is there stays, and is said to), or the routine is not known.
		for label, c := range map[string]struct {
			b      []byte
			reason string
		}{
			"no limiter, workaround": {withWorkaround(t, mock{pumpFixed: pumped, noLimiter: true}.build()), "The low frame rate workaround that is in this executable is left as it is."},
			"no limiter, as shipped": {mock{pumpFixed: pumped, noLimiter: true}.build(), "frame limiter once; found 0."},
			"no way out, workaround": {withWorkaround(t, mock{pumpFixed: pumped, noLeave: true}.build()), "The low frame rate workaround that is in this executable is left as it is."},
			"no thread entry":        {mock{pumpFixed: pumped, noPerf: true}.build(), "found 0. The timer request is not installed without knowing which form that routine has."},
			"thread entry twice": {func() []byte {
				b := bytes.Clone(stock)
				copy(b[mockOff(mSpare):], perfNew)
				return b
			}(), "found 2."},
			"request, thread entry gone": {func() []byte {
				b := bytes.Clone(done)
				b[thread+5] ^= 1
				return b
			}(), "A timer request is at the entry point already; nothing is changed."},
			"the adaptive research build": {func() []byte {
				b := bytes.Clone(stock)
				copy(b[0x40+24+224+5*40:], ".xxlwork") // the section called .pad1
				return b
			}(), "adaptive-worker research build"},
		} {
			a := mustAnalyze(t, c.b)
			f := a.Fixes[rowPacing]
			if f.Status != unsupported || f.Update || f.Replaces || f.Sections || len(f.Edits) != 0 || !strings.Contains(f.Detail, c.reason) {
				t.Fatalf("%s: %+v", label, f)
			}
			out, _, e := buildBundle(c.b, a)
			if e != nil || len(out) != len(c.b) || !bytes.Equal(out[thread:thread+14], c.b[thread:thread+14]) || !bytes.Equal(out[mockOff(mEntry):mockOff(mEntry)+10], c.b[mockOff(mEntry):mockOff(mEntry)+10]) {
				t.Fatalf("%s: something of the fix was written: %v", label, e)
			}
		}
	}
	// Nothing of this patcher writes the workaround: after every Apply of every
	// selection on the image as shipped, the routine is as it was.
	stock := mock{}.build()
	for _, sel := range [][4]bool{{true, false, false, false}, {false, true, false, false}, {false, false, false, true}, {true, true, true, true}} {
		out, _, e := buildSelected(stock, mustAnalyze(t, stock), sel)
		if e != nil || bytes.Contains(out, perfNew) {
			t.Fatal("the workaround was installed by", sel, e)
		}
	}
}

// Where the fix must not be offered, and what it says then.
func TestPacingRefusals(t *testing.T) {
	const o = 0x40 + 24
	put := func(b []byte, rva int, v uint32) { copy(b[mockOff(rva):], b32(v)) }
	rel := func(b []byte, at, target int) { copy(b[mockOff(at):], b32(uint32(target-(at+4)))) }
	cannot := "The timer request cannot be added to this executable: "
	for label, c := range map[string]struct {
		m      mock
		change func(b []byte)
		reason string
	}{
		"no limiter":                    {mock{noLimiter: true}, nil, "frame limiter once; found 0"},
		"limiter twice":                 {mock{}, func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mLimiter):mockOff(mLimiter)+43]) }, "frame limiter once; found 2"},
		"pads to sixteen milliseconds":  {mock{}, func(b []byte) { b[mockOff(mLimiter)+30] = 0x10 }, "frame limiter once; found 0"},
		"another comparison":            {mock{}, func(b []byte) { b[mockOff(mLimiter)+10] = 0xc1 }, "frame limiter once; found 0"},
		"another frame time":            {mock{}, func(b []byte) { put(b, mFrame, math.Float32bits(0.016)) }, "not the one this fix is for"},
		"another scale":                 {mock{}, func(b []byte) { put(b, mScale, math.Float32bits(100)) }, "not the one this fix is for"},
		"frame time outside the image":  {mock{}, func(b []byte) { put(b, mLimiter+4, mBase+mImage) }, "not the one this fix is for"},
		"frame time below the image":    {mock{}, func(b []byte) { put(b, mLimiter+4, mFrame) }, "not the one this fix is for"},
		"scale outside the image":       {mock{}, func(b []byte) { put(b, mLimiter+17, mBase-4) }, "not the one this fix is for"},
		"sleeps through another slot":   {mock{}, func(b []byte) { put(b, mLimiter+39, mBase+mKIAT+8) }, "not the one this fix is for"},
		"sleeps through no slot":        {mock{}, func(b []byte) { put(b, mLimiter+39, mKIAT+12) }, "not the one this fix is for"},
		"WINMM not imported":            {mock{noWinmm: true}, nil, "WINMM.dll to be imported"},
		"no GetProcAddress":             {mock{noGetProc: true}, nil, "Expected KERNEL32 to import GetModuleHandleA, GetProcAddress and Sleep once each"},
		"GetModuleHandleA twice":        {mock{}, func(b []byte) { put(b, mKILT, mRdata+0x1a0); put(b, mKIAT, mRdata+0x1a0) }, "once each"},
		"no Sleep":                      {mock{}, func(b []byte) { b[mockOff(mRdata+0x1e0+2)] = 'X' }, "once each"},
		"KERNEL32 bound":                {mock{}, func(b []byte) { put(b, mRdata+4, 0xffffffff) }, "ambiguous or bound KERNEL32 import table"},
		"entry is not the startup code": {mock{noStartup: true}, nil, "does not lead to the game's startup code as shipped"},
		"entry outside the code":        {mock{}, func(b []byte) { copy(b[o+16:], b32(mRdata+0x300)) }, "The entry point is not in the game's code."},
		"entry beyond the image":        {mock{}, func(b []byte) { copy(b[o+16:], b32(mImage+0x100)) }, "The entry point is not in the game's code."},
		"another routine is called":     {mock{}, func(b []byte) { b[mockOff(mCookie)+3] ^= 1 }, "does not lead to the game's startup code as shipped"},
		"another routine is gone to":    {mock{}, func(b []byte) { b[mockOff(mMain)+14] ^= 1 }, "does not lead to the game's startup code as shipped"},
		"the call leads elsewhere":      {mock{}, func(b []byte) { rel(b, mEntry+1, mMain) }, "does not lead to the game's startup code as shipped"},
		"the jump leads elsewhere":      {mock{}, func(b []byte) { rel(b, mEntry+6, mCookie) }, "does not lead to the game's startup code as shipped"},
		"no jump":                       {mock{}, func(b []byte) { b[mockOff(mEntry)+5] = 0xe8 }, "does not lead to the game's startup code as shipped"},
		// The way out, WinMain, the game's main routine and exit.
		"no way out":                  {mock{noLeave: true}, nil, cannot + "the way out of the startup routine was found 0 times"},
		"the way out twice":           {mock{}, func(b []byte) { copy(b[mockOff(mSpare):], b[mockOff(mLeave):mockOff(mLeave)+38]) }, cannot + "the way out of the startup routine was found 2 times"},
		"the way out twice, later":    {mock{}, func(b []byte) { copy(b[mockOff(mLeave)+0x30:], b[mockOff(mLeave):mockOff(mLeave)+38]) }, cannot + "the way out of the startup routine was found 2 times"},
		"the way out somewhere else":  {mock{noLeave: true}, func(b []byte) { copy(b[mockOff(mSpare):], mock{}.build()[mockOff(mLeave):mockOff(mLeave)+38]) }, cannot + "the way out of the startup routine was found 1 times, or not where both known builds have it"},
		"exit's result is looked at":  {mock{}, func(b []byte) { b[mockOff(mLeave)+29] = 0x85 }, cannot + "the way out of the startup routine was found 0 times"},
		"something else is pushed":    {mock{}, func(b []byte) { put(b, mLeave+3, mBase+0x1000) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"the image is not relocated":  {mock{}, func(b []byte) { copy(b[mockRelocEntry(mLeave+3):], []byte{0, 0}) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"the call of exit relocated":  {mock{}, func(b []byte) { copy(b[mockRelocEntry(mLeave+3):], b32(uint32(0x3000 | (mLeave + 26 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"a second relocation in it":   {mock{}, func(b []byte) { copy(b[mockRelocEntry(mGame+4):], b32(uint32(0x3000 | (mLeave + 26 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"one begins in its last byte": {mock{}, func(b []byte) { copy(b[mockRelocEntry(mGame+4):], b32(uint32(0x3000 | (mLeave + 37 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"one ends in its first byte":  {mock{}, func(b []byte) { copy(b[mockRelocEntry(mGame+4):], b32(uint32(0x3000 | (mLeave - 3 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"a relocation ends in it":     {mock{}, func(b []byte) { copy(b[mockRelocEntry(mLeave+3):], b32(uint32(0x3000 | (mLeave + 22 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"the startup jump relocated":  {mock{}, func(b []byte) { copy(b[mockRelocEntry(mGame+4):], b32(uint32(0x3000 | (mEntry + 6 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"a relocation ends in entry":  {mock{}, func(b []byte) { copy(b[mockRelocEntry(mGame+4):], b32(uint32(0x3000 | (mEntry - 3 - mText)))[:2]) }, cannot + "the startup code has relocations where a redirected instruction is"},
		"WinMain returns otherwise":   {mock{}, func(b []byte) { b[mockOff(mWinMain)+24] = 0x0c }, cannot + "WinMain is not the routine of the known builds"},
		"WinMain is something else":   {mock{}, func(b []byte) { rel(b, mLeave+8, mRotate) }, cannot + "WinMain is not the routine of the known builds"},
		"WinMain is outside the file": {mock{}, func(b []byte) { rel(b, mLeave+8, mEmpty+0x10) }, cannot + "WinMain is not the routine of the known builds"},
		"the game's loop differs":     {mock{}, func(b []byte) { b[mockOff(mGame)+0x52] = 0x75 }, cannot + "the game's main routine is not the one of the known builds"},
		"main returns something else": {mock{}, func(b []byte) { b[mockOff(mGame)+0x60] = 0xc8 }, cannot + "the game's main routine is not the one of the known builds"},
		"WinMain calls another":       {mock{}, func(b []byte) { rel(b, mWinMain+18, mInput) }, cannot + "the game's main routine is not the one of the known builds"},
		"exit without cleanup":        {mock{}, func(b []byte) { b[mockOff(mExit)+6] = 1 }, cannot + "the call after WinMain does not lead to the runtime's exit"},
		"not exit":                    {mock{}, func(b []byte) { rel(b, mLeave+25, mRotate) }, cannot + "the call after WinMain does not lead to the runtime's exit"},
		// Where the sections would go.
		"no room in the header":   {mock{}, func(b []byte) { b[o+224+8*40+5] = 1 }, cannot + "no section header space"},
		"room for two headers":    {mock{}, func(b []byte) { b[o+224+10*40+39] = 1 }, cannot + "no section header space"},
		"image larger than it is": {mock{}, func(b []byte) { copy(b[o+56:], b32(mImage+0x1000)) }, cannot + "unexpected image size or relocation directory"},
		"another image base":      {mock{}, func(b []byte) { copy(b[o+28:], b32(0x500000)) }, ""},
		"no relocation table":     {mock{}, func(b []byte) { copy(b[o+140:], b32(0)) }, cannot + "invalid relocation directory"},
	} {
		b := c.m.build()
		if c.change != nil {
			c.change(b)
		}
		a, e := analyze(b)
		if e != nil {
			t.Fatal(label, e)
		}
		f := a.Fixes[rowPacing]
		if f.Status != unsupported || len(f.Edits) != 0 || f.Sections || !strings.Contains(f.Detail, c.reason) {
			t.Fatalf("%s: %+v", label, f)
		}
		// What is wrong with the game itself is said as that, and only a
		// refusal of the trial is reported as "cannot be added".
		if c.reason != "" && strings.HasPrefix(f.Detail, cannot) != strings.HasPrefix(c.reason, cannot) {
			t.Fatalf("%s: %s", label, f.Detail)
		}
		// The other fixes go in all the same, and nothing of this one with them.
		out, names, e := buildBundle(b, a)
		if e != nil || len(out) != len(b) || slices.Contains(names, pacingName) || !bytes.Equal(out[mockOff(mEntry):mockOff(mEntry)+10], b[mockOff(mEntry):mockOff(mEntry)+10]) ||
			!bytes.Equal(out[mockOff(mMain):mockOff(mMain)+0x110], b[mockOff(mMain):mockOff(mMain)+0x110]) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		if m := ownMarks(out); slices.Contains(m, "timer request") || slices.Contains(m, "added sections") {
			t.Fatalf("%s: marks %v", label, m)
		}
	}
	// Data after the file's last section, which is where the sections would go.
	b := append(mock{}.build(), 0)
	if f := mustAnalyze(t, b).Fixes[rowPacing]; f.Status != unsupported || !strings.Contains(f.Detail, cannot+"unexpected overlay.") {
		t.Fatalf("%+v", f)
	}
}

// The request of the maintainer's research build: recognised as present, not
// as this patcher's, and left as it is.
func TestPacingResearchRequest(t *testing.T) {
	const entryField, sizeField = 0x40 + 24 + 16, 0x40 + 24 + 224 + 8
	b := mock{}.build()
	b[mockOff(mRdata+0x110+2)+10] = 'A' // the third USER32 import becomes MessageBoxA
	at := mockOff(mPace)
	stub := researchStub(mPace, mKIAT+4, mKIAT+8, mIAT+8, mEntry)
	if len(stub) != researchSize || stub[offResearchJmp] != 0xe9 || uint32(mPace+offResearchJmp+5)+u32(stub, offResearchJmp+1) != mEntry {
		t.Fatal(len(stub))
	}
	copy(b[at:], stub)
	copy(b[entryField:], b32(mPace))
	copy(b[sizeField:], b32(mPace+researchSize-mText))
	a := mustAnalyze(t, b)
	f := a.Fixes[rowPacing]
	if f.Status != applied || len(f.Edits) != 0 || !strings.Contains(f.Detail, "research build") || !strings.Contains(f.Detail, "left as it is") {
		t.Fatalf("%+v", f)
	}
	if m := ownMarks(b); len(m) != 0 {
		t.Fatal("the research request counted as this patcher's:", m)
	}
	// Apply writes the other fixes around it.
	out, names, e := buildBundle(b, a)
	if e != nil || len(names) != 3 || !bytes.Equal(out[at:at+0x100], b[at:at+0x100]) || u32(out, entryField) != mPace {
		t.Fatal(e, names)
	}
	if fs := releaseFixes(out, mustAnalyze(t, out)); rowText(fs, releaseFixes(b, a), rowPacing, Options{}) != "Already present" {
		t.Fatal(rowText(fs, releaseFixes(b, a), rowPacing, Options{}))
	}
	// Not that request: one byte of its message different, or no MessageBoxA.
	c := bytes.Clone(b)
	c[at+researchSize-3] ^= 1
	if f := mustAnalyze(t, c).Fixes[rowPacing]; f.Status != unsupported {
		t.Fatalf("%+v", f)
	}
	c = bytes.Clone(b)
	c[mockOff(mRdata+0x110+2)+10] = 'W'
	if f := mustAnalyze(t, c).Fixes[rowPacing]; f.Status != unsupported {
		t.Fatalf("%+v", f)
	}
	// That request in a game whose frame limiter is not the one the fix is
	// for: the row says what is wrong with the game, not that all is well.
	c = bytes.Clone(b)
	c[mockOff(mLimiter)+30] = 0x10
	if f := mustAnalyze(t, c).Fixes[rowPacing]; f.Status != unsupported || f.Detail != "Expected the game's frame limiter once; found 0." {
		t.Fatalf("%+v", f)
	}
}

// On the real builds: the signatures and the import names lead to the places
// found by hand, the two pieces are the assembler's, and of the game's own
// bytes only the two displacements and the workaround's three change.
func TestPacingOnTheGame(t *testing.T) {
	type image struct {
		k int
		b []byte
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{0, b})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{1, b})
	}
	for _, im := range images {
		k := timerBuilds[im.k]
		p, _ := parsePE(im.b)
		if hits := p.find(compileSig(sigLimiter)); len(hits) != 1 || hits[0] != k.limiter {
			t.Fatalf("%s: limiter at %#x", k.name, hits)
		}
		if !p.startup(k.entry) || u32(im.b, p.opt+16) != k.entry {
			t.Fatal(k.name, "startup code")
		}
		// The way out: the startup routine, WinMain, the game's main routine and
		// exit are where they were found by hand, and the two instructions that
		// are redirected are at the file offsets found by hand.
		s, e := p.timerSites()
		if e != nil || s != (timerSites{k.jump, k.main, k.call, k.exit, k.getModule, k.getProc}) {
			t.Fatalf("%s: %+v %v", k.name, s, e)
		}
		if !p.matchAt(compileSig(sigWinMain), k.winMain) || !p.matchAt(compileSig(sigGameMain), k.gameMain) || !p.matchAt(compileSig(sigExit), k.exit) || !p.matchAt(compileSig(sigLeave), k.main+0xea) {
			t.Fatal(k.name, "WinMain, the game's main routine, exit or the way out")
		}
		if off, _ := p.off(int(k.jump), 4); off != k.jumpOff || im.b[off-1] != 0xe9 {
			t.Fatalf("%s: startup jump at %#x", k.name, off)
		}
		if off, _ := p.off(int(k.call), 4); off != k.callOff || im.b[off-1] != 0xe8 || im.b[off-2] != 0x56 {
			t.Fatalf("%s: call of exit at %#x", k.name, off)
		}
		// exit is called from five places and WinMain from two, in both builds:
		// the others are the game's fatal-error exits and a copy of the call of
		// WinMain that nothing leads to. Only the one after WinMain is touched.
		calls := func(target uint32) (n int) {
			text := p.sections[0]
			for i := 0; i+5 <= text.size; i++ {
				if im.b[text.raw+i] == 0xe8 && uint32(text.rva+i+5)+u32(im.b, text.raw+i+1) == target {
					n++
				}
			}
			return n
		}
		if calls(k.exit) != 5 || calls(k.winMain) != 2 {
			t.Fatalf("%s: exit called from %d places, WinMain from %d", k.name, calls(k.exit), calls(k.winMain))
		}
		a := mustAnalyze(t, im.b)
		f := a.Fixes[rowPacing]
		// The thread entry routine is where the table says, in one of its two
		// forms; with the workaround in it the fix is an update with one edit,
		// the three bytes the routine shipped with.
		state, at, _ := p.threadEntry()
		if at != k.thread || state == threadsUnknown {
			t.Fatalf("%s: thread entry routine at %#x, state %d", k.name, at, state)
		}
		var want []Edit
		found := fmt.Sprintf(" The scheduler's thread entry routine is as shipped, at file offset 0x%X.", k.thread)
		if state == threadsWorkaround {
			want = []Edit{{k.thread, []byte{0x55, 0x8b, 0xec}}}
			found = fmt.Sprintf("The low frame rate workaround is at file offset 0x%X. It is replaced: ", k.thread)
		}
		if f.Status != ready || !f.Sections || f.Update != (state == threadsWorkaround) || f.Replaces != f.Update || len(f.Edits) != len(want) || hadWorkaround(a.Fixes[:]) != f.Update {
			t.Fatalf("%s: %+v", k.name, f)
		}
		for i, ed := range f.Edits {
			if ed.Off != want[i].Off || !bytes.Equal(ed.Data, want[i].Data) {
				t.Fatalf("%s: edit %d at %#x", k.name, i, ed.Off)
			}
		}
		if !strings.Contains(f.Detail, "the timer request and its release go into .xxlcode") || !strings.Contains(f.Detail, found) {
			t.Fatalf("%s: %s", k.name, f.Detail)
		}
		out, names, e := buildSelected(im.b, a, [4]bool{false, false, true, false})
		if e != nil || len(names) != 1 || len(out) != len(im.b)+0x1200 {
			t.Fatal(k.name, e, names)
		}
		// Of the game's own bytes, every one that differs is one of the two
		// displacements, in the headers, or one of the first three of the
		// thread entry routine.
		for _, off := range changedOffsets(im.b, out[:len(im.b)]) {
			if !(off >= k.jumpOff && off < k.jumpOff+4 || off >= k.callOff && off < k.callOff+4 || off < 0x400 ||
				state == threadsWorkaround && off >= k.thread && off < k.thread+3) {
				t.Fatalf("%s: unexpected edit at %#x", k.name, off)
			}
		}
		// The sections: two, where the image ended; the pieces are the
		// assembler's, at the places the layout gives; the rest of the code is
		// int3 and the data is zero. The startup code leads to the request and
		// the call after WinMain to the release.
		im2 := checkLoaderRules(t, out)
		code, data := im2.sections[8], im2.sections[9]
		if len(im2.sections) != 10 || code.name != ".xxlcode" || code.rva != k.code || code.rsize != 0x1000 || code.vsize != 0x1000 || int(code.raw) != len(im.b) ||
			data.name != ".xxldata" || data.rva != k.code+0x1000 || data.rsize != 0x200 || data.vsize != 0x1000 || im2.relocRVA != uint32(p.sections[7].rva) {
			t.Fatalf("%s: %+v", k.name, im2.sections[8:])
		}
		blob := bytes.Repeat([]byte{0xcc}, 0x1000)
		copy(blob, "XXL2_CODE_002\x00\x01\x00")
		copy(blob[0x10:], hexbytes(k.request))
		copy(blob[0x60:], hexbytes(k.release))
		copy(blob[0xac:], "WINMM.dll\x00timeBeginPeriod\x00timeEndPeriod\x00")
		if !bytes.Equal(out[code.raw:code.raw+0x1000], blob) || !bytes.Equal(out[data.raw:], make([]byte, 0x200)) {
			t.Fatal(k.name, "the sections are not the mark, the assembler's two pieces and the names")
		}
		if k.jump+4+u32(out, k.jumpOff) != k.code+0x10 || k.call+4+u32(out, k.callOff) != k.code+0x60 {
			t.Fatal(k.name, "not redirected to the request and the release")
		}
		// The entry point of the image and the game's code section are as they were.
		if u32(out, p.opt+16) != k.entry || !bytes.Equal(out[p.sections[0].hdr:p.sections[0].hdr+40], im.b[p.sections[0].hdr:p.sections[0].hdr+40]) {
			t.Fatal(k.name, "entry point or code section header changed")
		}
		// The routine is as shipped afterwards, whichever form it had.
		if !bytes.Equal(out[k.thread:k.thread+len(perfOld)], perfOld) || bytes.Contains(out, perfNew) {
			t.Fatalf("%s: thread entry routine afterwards: % X", k.name, out[k.thread:k.thread+3])
		}
		after := mustAnalyze(t, out)
		if after.Fixes[rowPacing].Status != applied || after.Fixes[rowPacing].Update || after.Fixes[0].Status != a.Fixes[0].Status || after.Fixes[1].Status != a.Fixes[1].Status || after.Fixes[rowLAA].Status != a.Fixes[rowLAA].Status {
			t.Fatalf("%s: %v", k.name, statuses(after))
		}
		if !strings.Contains(after.Fixes[rowPacing].Detail, fmt.Sprintf("the byte at 0x%X of the running game", 0x400000+k.code+0x1000)) {
			t.Fatal(k.name, after.Fixes[rowPacing].Detail)
		}
		if m := ownMarks(out); !slices.Equal(m, []string{"timer request", "added sections"}) {
			t.Fatal(k.name, m)
		}
		// The mouse controls and the other rows read the same with it in.
		before, with := releaseFixes(im.b, a), releaseFixes(out, after)
		for row := range before {
			if row != rowPacing && (before[row].Status != with[row].Status || before[row].Detail != with[row].Detail) {
				t.Fatalf("%s: %s reads differently with the timer request in", k.name, before[row].Name)
			}
		}
		// Taken out again: the file as it was, but for the three bytes and the checksum field.
		back, w, e := strip(out)
		orig := bytes.Clone(im.b)
		copy(orig[k.thread:], perfOld[:3])
		put32(orig, p.opt+64, 0)
		if e != nil || w != (payload{Timer: true}) || !bytes.Equal(back, orig) {
			t.Fatal(k.name, "taking the timer code out does not give the file back", e)
		}
	}
}

// The research build of 14 December 2026, made here from the GOG executable as
// the maintainer's report describes it: the hash is the one the report gives.
func TestPacingResearchBuild(t *testing.T) {
	stock := fixtures(t)[1]
	if digest(stock) != "aaec444d4c0aa988229ba009d875c3d811422b9003a21b68c234d9ec1712d46b" {
		t.Skip("the second fixture is not the GOG executable as shipped")
	}
	k := pacedBuilds[0]
	b := bytes.Clone(stock)
	copy(b[k.entryOff:], b32(k.at))
	copy(b[k.sizeOff:], b32(0x98d343))
	copy(b[k.atOff:], researchStub(k.at, k.getModule, k.getProc, 0x98f560, k.entry))
	if digest(b) != "d5332a7af82425c2d331c41297fe9954e786d90834c3e816c2fbd54dc7e03da2" {
		t.Fatal(digest(b))
	}
	a := mustAnalyze(t, b)
	if f := a.Fixes[rowPacing]; statuses(a) != [4]string{ready, ready, applied, ready} || !strings.Contains(f.Detail, "research build") || f.Sections {
		t.Fatalf("%v", a.Fixes)
	}
	if m := ownMarks(b); len(m) != 0 {
		t.Fatal(m)
	}
	// What v0.1.14-beta wrote to it with every row: the other fixes in place,
	// the mouse code in the layout of that version, the default controls. It
	// is, byte for byte, the executable the maintainer ran on Windows with the
	// pump corrected and the worker threads as shipped.
	fs := releaseFixes(b, a)
	ran := bytes.Clone(b)
	for _, row := range []int{0, rowPump, rowLAA, rowControls} {
		if fs[row].Status != ready {
			t.Fatal(fs[row])
		}
		for _, ed := range fs[row].Edits {
			copy(ran[ed.Off:], ed.Data)
		}
	}
	ran, e := addEarlier(ran, defaultMouse)
	if e != nil || digest(ran) != ranOnWindows {
		t.Fatal(e, digest(ran))
	}
	// Opened with this version there is nothing to do: every row is installed
	// or already present, in the forms that file has them, and Apply writes
	// nothing. Its timer request has no release, and is left as it is.
	ar := mustAnalyze(t, ran)
	fr := releaseFixes(ran, ar)
	if !releaseInstalled(fr[:rowCamera]) || !strings.Contains(fr[rowPacing].Detail, "left as it is") || !strings.Contains(fr[rowNative].Detail, "in the layout of versions 0.1.5 to 0.1.14") {
		t.Fatalf("%v", fr)
	}
	if same, names, e := buildReleaseBundle(ran, ar, rows15); e != nil || len(names) != 0 || !bytes.Equal(same, ran) {
		t.Fatal("something was written to the executable that was run", e, names)
	}
	// The camera fix is new to it, and is offered.
	if f := fr[rowCamera]; f.Status != ready || !f.Sections {
		t.Fatalf("%+v", f)
	}
	// The two builds of the maintainer's own test of the message pump correction
	// on Windows, by their hashes in the handover: v0.1.13 with every row on
	// this research build ("Before Normal"), and that file with the pump's
	// fifteen bytes ("After Normal"). The executable above is the second but
	// for the three bytes of the low frame rate workaround, and the first
	// without the pump's correction as well.
	tested := withWorkaround(t, ran)
	if digest(tested) != pumpTestedAfter {
		t.Fatal(digest(tested))
	}
	p, _ := parsePE(stock)
	previous := bytes.Clone(tested)
	for _, ed := range p.pump().Edits {
		copy(previous[ed.Off:], stock[ed.Off:ed.Off+len(ed.Data)])
	}
	if digest(previous) != pumpTestedBefore || len(changedOffsets(previous, tested)) != 15 {
		t.Fatal(digest(previous))
	}
	// Opened with this version, both come to the executable that was run: the
	// first gets the pump's correction, and in both the workaround is replaced.
	// Nothing is added, so the sections stay in the layout they have.
	for i, c := range [][]byte{previous, tested} {
		ac := mustAnalyze(t, c)
		fs := releaseFixes(c, ac)
		f := fs[rowPacing]
		if f.Status != ready || !f.Update || !f.Replaces || f.Sections || len(f.Edits) != 1 || f.Edits[0].Off != timerBuilds[0].thread || !bytes.Equal(f.Edits[0].Data, perfOld[:3]) || !hadWorkaround(fs) {
			t.Fatalf("%d: %+v", i, f)
		}
		if want := []string{ready, applied}[i]; fs[rowPump].Status != want || fs[0].Status != applied || fs[rowLAA].Status != applied || fs[rowNative].Status != applied || fs[rowControls].Status != applied {
			t.Fatalf("%d: %v", i, fs)
		}
		upd, names, e := buildReleaseBundle(c, ac, rows15)
		if e != nil || !bytes.Equal(upd, ran) || len(names) != 2-i || names[len(names)-1] != pacingReplaces {
			t.Fatal(i, e, names)
		}
	}
	// On the research build itself this version installs rows15 else in
	// its own layout: the mouse code alone in .xxlcode, and the request that
	// is there left as it is.
	out, _, e := buildReleaseBundle(b, a, rows15)
	if e != nil || !bytes.Equal(out[k.atOff:k.atOff+researchSize], b[k.atOff:k.atOff+researchSize]) {
		t.Fatal("the research request was changed", e)
	}
	if ad, e := inspect(out); e != nil || ad.layout != 2 || ad.w != (payload{Mouse: true, M: defaultMouse}) {
		t.Fatalf("%+v %v", ad.w, e)
	}
	// Its mouse code put into the earlier layout is the executable that was run.
	core, _, _ := strip(out)
	if again, e := addEarlier(core, defaultMouse); e != nil || digest(again) != ranOnWindows {
		t.Fatal("this version's output on the research build, in the earlier layout, is not the executable that was run", e)
	}
}

// The maintainer's test executables, by SHA-256: all three are the research
// build of the timer request with every row of XXL 2 Enhanced. See
// TestPacingResearchBuild.
const (
	pumpTestedBefore = "966baccf8f191176136e0c5da42317d22079fe9994e1764fb12fc244c6948cee" // "Before Normal": as v0.1.13 left it, the workaround in
	pumpTestedAfter  = "068a6443d92d8a1bf15f3575ba391c52e15376b1ae118f84737230f23aad839f" // "After Normal": that with the pump corrected
	ranOnWindows     = "71842c0737c12932edfbb3717345253ae619c10423c72d2fe99e17c7f579ba9c" // that with the worker threads as shipped; run on Windows, 14 December 2026
)
