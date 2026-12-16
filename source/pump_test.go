package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"strings"
	"testing"
)

// The gameplay update fix: the correction of the message pump.

// The pump with what stands before it, as the maintainer's handover of
// 14 December 2026 gives it for the two builds (124 bytes from twelve before
// the entry), and the one call of it. Restated here on purpose.
var pumpBuilds = []struct {
	name                 string
	window               string
	entry, mode          uint32 // RVA of the entry; address of the mode byte
	slots                [4]uint32
	update               uint32 // RVA of the engine update
	caller               uint32 // RVA of the call
	callerBytes          string
	offsets              [3]int // file offsets of the three edits
	pumpOnly, pumpOnlyOf string // SHA-256 of the fixture with nothing but the correction, and of the fixture
}{
	{"GOG", `c2 08 00 cc cc cc cc cc cc cc cc cc
		55 8b ec 83 ec 1c 8d 45 e4 53 b3 01 38 1d e9 90 f5 00 75 11
		6a 03 6a 00 6a 00 6a 00 50 ff 15 3c f6 d8 00 eb 0d
		6a 00 6a 00 6a 00 50 ff 15 5c f5 d8 00
		85 c0 74 27 33 c0 0f b6 db 83 7d e8 12 0f 44 d8
		8d 45 e4 50 ff 15 38 f6 d8 00 8d 45 e4 50 ff 15 34 f6 d8 00
		8a c3 5b 8b e5 5d c3 80 3d e9 90 f5 00 01 75 f0
		e8 45 f1 f5 ff 5b 8b e5 5d c3`,
		0x501e80, 0xf590e9, [4]uint32{0xd8f63c, 0xd8f55c, 0xd8f638, 0xd8f634}, 0x461030, 0x50aa8b, "E8 F0 73 FF FF 84 C0 75 04",
		[3]int{0x501277, 0x5012d6, 0x5012e4},
		"28fb3fcfd1646ffc329adce3118bf1ed3ba0b7e293f94cfd0e31f7de5d6d1f26", "aaec444d4c0aa988229ba009d875c3d811422b9003a21b68c234d9ec1712d46b"},
	{"Steam", `c2 08 00 cc cc cc cc cc cc cc cc cc
		55 8b ec 83 ec 1c 8d 45 e4 53 b3 01 38 1d e9 a3 f5 00 75 11
		6a 03 6a 00 6a 00 6a 00 50 ff 15 1c 06 d9 00 eb 0d
		6a 00 6a 00 6a 00 50 ff 15 7c 05 d9 00
		85 c0 74 27 33 c0 0f b6 db 83 7d e8 12 0f 44 d8
		8d 45 e4 50 ff 15 18 06 d9 00 8d 45 e4 50 ff 15 14 06 d9 00
		8a c3 5b 8b e5 5d c3 80 3d e9 a3 f5 00 01 75 f0
		e8 25 f2 f5 ff 5b 8b e5 5d c3`,
		0x502430, 0xf5a3e9, [4]uint32{0xd9061c, 0xd9057c, 0xd90618, 0xd90614}, 0x4616c0, 0x50b00b, "E8 20 74 FF FF 84 C0 75 04",
		[3]int{0x501827, 0x501886, 0x501894},
		"c721d2713f656e0491bf5bbc05263eff0d4c8f34e8d693eaabae49b22ff1231b", "5576ade1d2e26c9b4c412eb980266e18dd96c364e73ebd630b96ad7970de45f3"},
}

func fromHex(s string) []byte { return hexbytes(strings.Join(strings.Fields(s), "")) }

// The signature and the three edits against the published bytes of both
// builds, with no executable involved: the window is recognised as shipped and
// not as corrected, the addresses are where the checks read them, and the
// corrected window is fifteen bytes away and does what the handover says.
func TestPumpPublishedWindows(t *testing.T) {
	for _, k := range pumpBuilds {
		w := fromHex(k.window)
		if len(w) != pumpEntry+pumpLength || !pumpForm(false, false).matches(w) || pumpForm(true, false).matches(w) || !pumpForm(false, true).matches(w) {
			t.Fatal(k.name, "window as shipped")
		}
		f := w[pumpEntry:]
		if u32(f, pumpMode1) != k.mode || u32(f, pumpMode2) != k.mode {
			t.Fatal(k.name, "mode byte")
		}
		for i, im := range pumpImports {
			if u32(f, int(im.at)) != k.slots[i] {
				t.Fatal(k.name, im.name)
			}
		}
		if k.entry+pumpCall+5+u32(f, pumpCall+1) != k.update {
			t.Fatal(k.name, "engine update")
		}
		// The one call: its target is the entry, and its result is tested.
		c := fromHex(k.callerBytes)
		if c[0] != 0xe8 || k.caller+5+u32(c, 1) != k.entry || !compileSig(sigPumpCaller).matches(c[5:]) {
			t.Fatal(k.name, "caller")
		}
		// Corrected: the three places, fifteen bytes, and where the jumps lead.
		fixed := bytes.Clone(w)
		for _, ed := range pumpEdits {
			if !bytes.Equal(fixed[ed.at:ed.at+len(hexbytes(ed.old))], hexbytes(ed.old)) {
				t.Fatalf("%s: not as shipped at %d", k.name, ed.at)
			}
			copy(fixed[ed.at:], hexbytes(ed.new))
		}
		if n := len(changedOffsets(w, fixed)); n != 15 || !pumpForm(true, false).matches(fixed) || pumpForm(false, false).matches(fixed) {
			t.Fatal(k.name, n)
		}
		g := fixed[pumpEntry:]
		short := func(at int) int { return at + 2 + int(int8(g[at+1])) } // where a two-byte jump at this offset leads
		if !bytes.Equal(fixed[pumpEntry-9:pumpEntry-2], hexbytes("8A C3 5B 8B E5 5D C3")) || !bytes.Equal(fixed[pumpEntry-2:pumpEntry], hexbytes("CC CC")) {
			t.Fatal(k.name, "the way out, moved")
		}
		if !bytes.Equal(g[0x56:0x58], hexbytes("84 DB")) || g[0x58] != 0x74 || short(0x58) != -9 || g[0x5a] != 0xeb || short(0x5a) != 0x5d || g[0x5c] != 0x90 || g[0x64] != 0x75 || short(0x64) != -9 {
			t.Fatal(k.name, "jumps")
		}
		// As shipped the branch at +64 led back to the way out at +56.
		if int(int8(f[0x65]))+0x66 != 0x56 {
			t.Fatal(k.name, "branch as shipped")
		}
		// Nothing else moved: the mode check, the call and its target, the end.
		if !bytes.Equal(g[0x5d:0x64], f[0x5d:0x64]) || !bytes.Equal(g[0x66:], f[0x66:]) || !bytes.Equal(g[:0x56], f[:0x56]) {
			t.Fatal(k.name, "more than the three places differs")
		}
	}
	// Every state between the two is neither: one or two of the three places.
	w := fromHex(pumpBuilds[0].window)
	for mask := 1; mask < 7; mask++ {
		part := bytes.Clone(w)
		for i, ed := range pumpEdits {
			if mask&(1<<i) != 0 {
				copy(part[ed.at:], hexbytes(ed.new))
			}
		}
		if pumpForm(false, false).matches(part) || pumpForm(true, false).matches(part) || !pumpForm(false, true).matches(part) {
			t.Fatalf("a pump with places %03b corrected is taken for a whole form", mask)
		}
	}
}

// pumped is an image with the correction and nothing else.
func pumped(t *testing.T, b []byte) []byte {
	t.Helper()
	out, names, e := buildSelected(b, mustAnalyze(t, b), [4]bool{false, true, false, false})
	if e != nil || len(names) != 1 || names[0] != pumpName {
		t.Fatal(e, names)
	}
	return out
}

// pumpFlow reads the corrected routine's flow off its bytes, without the table
// of edits: where its three branches lead, what the way out is, and that
// everything else in the routine, the engine update's call with it, is as it
// was. entry is the file offset of the routine.
func pumpFlow(t *testing.T, label string, was, now []byte, entry int) {
	t.Helper()
	short := func(b []byte, at int) int { return at + 2 + int(int8(b[at+1])) }
	switch {
	case now[entry+0x56] != 0x84 || now[entry+0x57] != 0xdb: // test bl, bl
		t.Fatalf("%s: no test for WM_QUIT after the dispatch", label)
	case now[entry+0x58] != 0x74 || short(now, entry+0x58) != entry-9:
		t.Fatalf("%s: WM_QUIT does not lead to the way out", label)
	case now[entry+0x5a] != 0xeb || short(now, entry+0x5a) != entry+0x5d || now[entry+0x5c] != 0x90:
		t.Fatalf("%s: another message does not lead to the mode check", label)
	case now[entry+0x64] != 0x75 || short(now, entry+0x64) != entry-9:
		t.Fatalf("%s: another mode does not lead to the way out", label)
	case was[entry+0x64] != 0x75 || short(was, entry+0x64) != entry+0x56:
		t.Fatalf("%s: as shipped, another mode did not lead to the old way out", label)
	case !bytes.Equal(now[entry-9:entry], hexbytes("8A C3 5B 8B E5 5D C3 CC CC")): // mov al, bl / pop ebx / mov esp, ebp / pop ebp / ret
		t.Fatalf("%s: the way out is % X", label, now[entry-9:entry])
	case !bytes.Equal(now[entry-9:entry-2], was[entry+0x56:entry+0x5d]):
		t.Fatalf("%s: the way out is not the one the routine had", label)
	case !bytes.Equal(now[entry:entry+0x56], was[entry:entry+0x56]) || !bytes.Equal(now[entry+0x5d:entry+0x64], was[entry+0x5d:entry+0x64]) ||
		!bytes.Equal(now[entry+0x66:entry+0x70], was[entry+0x66:entry+0x70]) || !bytes.Equal(now[entry-12:entry-9], was[entry-12:entry-9]):
		t.Fatalf("%s: something else in the routine changed", label)
	case now[entry+0x66] != 0xe8:
		t.Fatalf("%s: no call of the engine update", label)
	}
}

// The relocation table as the pump's check reads it: 32-bit fixups, entries of
// any other kind apart, and padding entries nowhere.
func TestRelocationKinds(t *testing.T) {
	le := binary.LittleEndian
	b := mock{}.build()
	p, _ := parsePE(b)
	fixups, other, e := p.relocEntries()
	if e != nil || len(fixups) != mFixups || len(other) != 0 || !slices.IsSorted(fixups) {
		t.Fatal(e, len(fixups), other)
	}
	// One entry made a fixup of another kind (type 1, the high half of an
	// address), one made padding (type 0).
	at := mockRelocEntry(mPoll + 39)
	le.PutUint16(b[at:], uint16(0x1000|(mPoll+39-mText)))
	le.PutUint16(b[mockRelocEntry(mPoll+2):], 0)
	p, _ = parsePE(b)
	fixups, other, e = p.relocEntries()
	if e != nil || len(fixups) != mFixups-2 || len(other) != 1 || other[0] != mPoll+39 || slices.Contains(fixups, uint32(mPoll+39)) || slices.Contains(fixups, uint32(mPoll+2)) {
		t.Fatal(e, len(fixups), other)
	}
	if list, e := p.relocations(); e != nil || !slices.Equal(list, fixups) {
		t.Fatal("relocations and relocEntries disagree about the fixups")
	}
}

func TestPumpOnSyntheticImage(t *testing.T) {
	b := mock{}.build()
	a := mustAnalyze(t, b)
	f := a.Fixes[rowPump]
	if f.Name != "Gameplay update fix" || f.Status != ready || f.Update || len(f.Edits) != 3 || !strings.Contains(f.Detail, "file offset 0xD4C") || !strings.Contains(f.Detail, "Fifteen bytes in three places.") {
		t.Fatalf("%+v", f)
	}
	entry := mockOff(mPump)
	for i, want := range []Edit{
		{entry - 9, hexbytes("8A C3 5B 8B E5 5D C3")},
		{entry + 0x56, hexbytes("84 DB 74 9D EB 01 90")},
		{entry + 0x64, hexbytes("75 91")},
	} {
		if f.Edits[i].Off != want.Off || !bytes.Equal(f.Edits[i].Data, want.Data) {
			t.Fatalf("edit %d: %#x % X", i, f.Edits[i].Off, f.Edits[i].Data)
		}
	}
	out := pumped(t, b)
	// Fifteen bytes, all in the three places; the same length; headers, section
	// table and relocation table as they were.
	diff := changedOffsets(b, out)
	if len(diff) != 15 || len(out) != len(b) || !bytes.Equal(out[:0x400], b[:0x400]) || !bytes.Equal(out[mockOff(mReloc):], b[mockOff(mReloc):]) {
		t.Fatal(len(diff))
	}
	for _, off := range diff {
		if !(off >= entry-9 && off < entry-2 || off >= entry+0x56 && off < entry+0x5d || off == entry+0x65) {
			t.Fatalf("unexpected edit at %#x", off)
		}
	}
	pumpFlow(t, "synthetic image", b, out, entry)
	after := mustAnalyze(t, out)
	if f = after.Fixes[rowPump]; statuses(after) != [4]string{ready, applied, ready, ready} || len(f.Edits) != 0 || !strings.Contains(f.Detail, "has the correction in all three places") {
		t.Fatalf("%+v", after.Fixes)
	}
	// It says nothing about who wrote it: the same bytes come from the
	// maintainer's experimental script.
	if m := ownMarks(out); len(m) != 0 {
		t.Fatal(m)
	}
	again, names, e := buildSelected(out, after, [4]bool{false, true, false, false})
	if e != nil || len(names) != 0 || !bytes.Equal(again, out) {
		t.Fatal("not idempotent", e, names)
	}
	// With everything else installed around it, before or after, it is the same
	// fifteen bytes and reads the same.
	asGame(t)
	for _, o := range []Options{{}, everything, {LAA: true, Native: true, Controls: true, Aspect: 2.4, Mouse: mouseSettings{0.08, 120, true}}} {
		full, _, e := buildReleaseBundle(b, a, o)
		if e != nil || mustAnalyze(t, full).Fixes[rowPump].Status != applied {
			t.Fatal(e)
		}
		later, names, e := buildReleaseBundle(out, after, o)
		if e != nil || slices.Contains(names, pumpName) || !bytes.Equal(later, full) {
			t.Fatal("the correction first, the rest later differs", e, names)
		}
		window := mockOff(mPumpWin)
		if !bytes.Equal(full[window:window+124], out[window:window+124]) {
			t.Fatal("the pump differs with other fixes installed")
		}
	}
}

// Where the correction must not be offered, and that nothing is written then.
func TestPumpRefusals(t *testing.T) {
	const o = 0x40 + 24
	le := binary.LittleEndian
	window, entry := mockOff(mPumpWin), mockOff(mPump)
	put := func(b []byte, rva int, v uint32) { copy(b[mockOff(rva):], b32(v)) }
	call := func(b []byte, at int, op byte, target uint32) { // a direct call or jump at an RVA
		b[mockOff(at)] = op
		put(b, at+1, target-uint32(at+5))
	}
	cases := map[string]struct {
		m      mock
		change func(b []byte)
		reason string
	}{
		"no pump":                           {mock{noPump: true}, nil, "as shipped or as corrected; found 0."},
		"the routine before ends otherwise": {mock{}, func(b []byte) { b[window+1] = 4 }, "found 0."},
		"padding that is not padding":       {mock{}, func(b []byte) { b[window+5] = 0x90 }, "part of it has been changed"},
		"padding in use, last byte":         {mock{}, func(b []byte) { b[window+11] = 0x90 }, "found 0."},
		"mode check compares with 2":        {mock{}, func(b []byte) { b[entry+0x63] = 2 }, "found 0."},
		"peek that leaves the message":      {mock{}, func(b []byte) { b[entry+0x15] = 2 }, "found 0."},
		"another message is quit":           {mock{}, func(b []byte) { b[entry+0x3e] = 0x10 }, "found 0."},
		"twice":                             {mock{}, func(b []byte) { copy(b[mockOff(mText)+0x6a0:], b[window:window+124]) }, "found 2."},
		"once shipped, once corrected":      {mock{pumpFixed: true}, func(b []byte) { copy(b[mockOff(mText)+0x6a0:], mockBytes(sigPump)) }, "found 2."},
		"no call of it":                     {mock{}, func(b []byte) { b[mockOff(mPumpUse)] = 0x90 }, "Expected one call of the message pump, followed by a test of its result; found 0."},
		"two calls of it":                   {mock{}, func(b []byte) { call(b, mSpare, 0xe8, mPump) }, "found 2."},
		"result not tested by the caller":   {mock{}, func(b []byte) { b[mockOff(mPumpUse)+8] = 5 }, "followed by a test of its result; found 1."},
		"a jump into the padding":           {mock{}, func(b []byte) { call(b, mSpare, 0xe9, mPump-9) }, "jumps or calls into the padding"},
		"a call into the padding":           {mock{}, func(b []byte) { call(b, mSpare, 0xe8, mPump-1) }, "jumps or calls into the padding"},
		"a jump to the routine":             {mock{}, func(b []byte) { call(b, mSpare, 0xe9, mPump) }, "jumps to the message pump"},
		"engine update outside the code":    {mock{}, func(b []byte) { put(b, mPump+0x67, mData-(mPump+0x6b)) }, "does not lead into the game's code"},
		"engine update outside the image":   {mock{}, func(b []byte) { put(b, mPump+0x67, 0x7000000) }, "does not lead into the game's code"},
		"engine update is the pump itself":  {mock{}, func(b []byte) { put(b, mPump+0x67, 0xffffff95) }, "does not lead into the game's code"},
		"PeekMessageA not through its slot": {mock{}, func(b []byte) { put(b, mPump+0x1f, mBase+mIAT+16) }, "does not call PeekMessageA through its USER32 import"},
		"GetMessageA not through its slot":  {mock{}, func(b []byte) { put(b, mPump+0x2e, mBase+mIAT+12) }, "does not call GetMessageA"},
		"dispatch through another slot":     {mock{}, func(b []byte) { put(b, mPump+0x52, mBase+mIAT) }, "does not call DispatchMessageA"},
		"TranslateMessage not imported":     {mock{}, func(b []byte) { b[mockOff(mRdata+0x270+2)] = 'X' }, "does not call TranslateMessage"},
		"USER32 imports bound":              {mock{bound: true}, nil, "ambiguous or bound USER32 import table"},
		"two mode bytes":                    {mock{}, func(b []byte) { put(b, mPump+0x5f, mBase+mMode+1) }, "do not read one byte of writable data"},
		"mode byte in read-only data":       {mock{}, func(b []byte) { put(b, mPump+0x0e, mBase+mFull); put(b, mPump+0x5f, mBase+mFull) }, "do not read one byte of writable data"},
		"mode byte in the code":             {mock{}, func(b []byte) { put(b, mPump+0x0e, mBase+mSpare); put(b, mPump+0x5f, mBase+mSpare) }, "do not read one byte of writable data"},
		"mode byte below the image":         {mock{}, func(b []byte) { put(b, mPump+0x0e, mMode); put(b, mPump+0x5f, mMode) }, "do not read one byte of writable data"},
		"mode byte outside the image":       {mock{}, func(b []byte) { put(b, mPump+0x0e, mBase+mImage+4); put(b, mPump+0x5f, mBase+mImage+4) }, "do not read one byte of writable data"},
		"an address not relocated":          {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPump+0x2e):], 0) }, "are not exactly its six addresses"},
		"a relocation in a place written":   {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPump+0x58-mText))) }, "are not exactly its six addresses"},
		"a relocation in the padding":       {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPump-6-mText))) }, "are not exactly its six addresses"},
		"a relocation reaching into it":     {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPumpWin-3-mText))) }, "are not exactly its six addresses"},
		"a relocation in its last bytes":    {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPump+0x6c-mText))) }, "are not exactly its six addresses"},
		"a relocation on its last byte":     {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPump+0x6f-mText))) }, "are not exactly its six addresses"},
		"a relocation of another kind":      {mock{}, func(b []byte) { le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x1000|(mPump+0x10-mText))) }, "are not exactly its six addresses"},
		"relocation table cut short":        {mock{}, func(b []byte) { le.PutUint32(b[o+140:], mRelocSize-8) }, "relocation table cannot be read"},
		"its address held somewhere":        {mock{}, func(b []byte) { put(b, mPoll+39, mBase+mPump) }, "holds an address inside the message pump"},
		"the padding's address held":        {mock{}, func(b []byte) { put(b, mPoll+39, mBase+mPump-9) }, "holds an address inside the message pump"},
		"an address in the routine held":    {mock{}, func(b []byte) { put(b, mPoll+39, mBase+mPump+pumpLength-1) }, "holds an address inside the message pump"},
		"no relocation table":               {mock{}, func(b []byte) { le.PutUint32(b[o+140:], 0) }, "relocation table cannot be read"},
	}
	// One or two of the three places corrected: every combination.
	for mask := 1; mask < 7; mask++ {
		mask := mask
		cases["places "+strings.Repeat("I", mask)+" corrected"] = struct {
			m      mock
			change func(b []byte)
			reason string
		}{mock{}, func(b []byte) {
			for i, ed := range pumpEdits {
				if mask&(1<<i) != 0 {
					copy(b[window+ed.at:], hexbytes(ed.new))
				}
			}
		}, "neither as shipped nor as this fix leaves it"}
	}
	for label, c := range cases {
		b := c.m.build()
		if c.change != nil {
			c.change(b)
		}
		a := mustAnalyze(t, b)
		f := a.Fixes[rowPump]
		if f.Status != unsupported || len(f.Edits) != 0 || !strings.Contains(f.Detail, c.reason) {
			t.Fatalf("%s: %+v", label, f)
		}
		// Nothing of it is written, whatever else goes in, and it is not
		// reported as installed afterwards.
		out, names, e := buildBundle(b, a)
		if e != nil || slices.Contains(names, pumpName) || (!c.m.noPump && !bytes.Equal(out[window:window+124], b[window:window+124])) {
			t.Fatalf("%s: %v %v", label, e, names)
		}
		if len(names) > 0 && mustAnalyze(t, out).Fixes[rowPump].Status != unsupported {
			t.Fatalf("%s: reads as %s afterwards", label, mustAnalyze(t, out).Fixes[rowPump].Status)
		}
	}
	// The same routine in data is not the routine: a copy of it in a section
	// that is not code changes nothing.
	b := mock{}.build()
	copy(b[mockOff(mRdata)+0x2b0:], b[window:window+0x50])
	copy(b[mockOff(mPad1):], b[window:window+124])
	if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != ready {
		t.Fatalf("a copy in data counted: %+v", f)
	}
	// Addresses held just outside it are no concern of the pump's: the end of
	// the routine before it, and the first byte after it.
	for _, v := range []uint32{mBase + mPump - 10, mBase + mPump + pumpLength, mPump} {
		b = mock{}.build()
		put(b, mPoll+39, v)
		if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != ready {
			t.Fatalf("%#x held somewhere: %+v", v, f)
		}
	}
	// Relocations just outside it are no concern of its either: one that ends
	// where the window begins, and one that begins where the routine ends.
	for _, at := range []int{mPumpWin - 4, mPump + pumpLength} {
		b = mock{}.build()
		le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(at-mText)))
		if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != ready {
			t.Fatalf("a relocation at %#x: %+v", at, f)
		}
	}
	// A fixup the file has no four bytes for (here, one that runs over the end
	// of the code section) holds no address to look at, and is none of the
	// pump's business.
	b = mock{}.build()
	le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|0xffe))
	if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != ready {
		t.Fatalf("a fixup over the end of the section: %+v", f)
	}
	// The engine update may be anywhere in the code, its first byte included:
	// the target is worked out to the byte.
	b = mock{}.build()
	first := uint32(mText)
	put(b, mPump+0x67, first-uint32(mPump+0x6b))
	if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != ready {
		t.Fatalf("engine update at the start of the code: %+v", f)
	}
	// A section whose bytes lie beyond the file does not get in the way.
	if f := mustAnalyze(t, mock{badEmptySection: true}.build()).Fixes[rowPump]; f.Status != ready {
		t.Fatalf("%+v", f)
	}
	// The correction already in, and then something about it is wrong: it is
	// not called installed.
	for label, change := range map[string]func(b []byte){
		"the way out altered":        func(b []byte) { b[entry-5] ^= 1 },
		"quit no longer returns":     func(b []byte) { b[entry+0x59] = 0x9e },
		"branch leads elsewhere":     func(b []byte) { b[entry+0x65] = 0x90 },
		"its caller gone":            func(b []byte) { b[mockOff(mPumpUse)] = 0x90 },
		"a jump into the way out":    func(b []byte) { call(b, mSpare, 0xe9, mPump-9) },
		"the way out's address held": func(b []byte) { put(b, mPoll+39, mBase+mPump-9) },
		"a relocation in what was written": func(b []byte) {
			le.PutUint16(b[mockRelocEntry(mPoll+39):], uint16(0x3000|(mPump-8-mText)))
		},
	} {
		b := mock{pumpFixed: true}.build()
		if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != applied {
			t.Fatalf("%+v", f)
		}
		change(b)
		if f := mustAnalyze(t, b).Fixes[rowPump]; f.Status != unsupported || len(f.Edits) != 0 {
			t.Fatalf("%s: %+v", label, f)
		}
	}
}

// The correction is part of every Apply, whatever is ticked; a plan that would
// write over it is refused; and a pump this patcher does not know gets nothing.
func TestPumpInEveryApply(t *testing.T) {
	asGame(t)
	b := mock{}.build()
	a := mustAnalyze(t, b)
	for _, o := range []Options{{}, {LAA: true}, {Native: true}, {Controls: true}, defaultOptions, everything, {Aspect: 2.4}} {
		out, names, e := buildReleaseBundle(b, a, o)
		if e != nil || !slices.Contains(names, pumpName) || mustAnalyze(t, out).Fixes[rowPump].Status != applied {
			t.Fatalf("%+v: %v %v", o, e, names)
		}
		if optional(rowPump) || optional(rowPacing) || !o.selected(rowPump) || !o.selected(rowPacing) {
			t.Fatal("an essential fix is treated as a choice")
		}
	}
	// Two fixes that want the same bytes: nothing is built.
	clash := a
	clash.Fixes[rowLAA] = Fix{Name: "another patch", Status: ready, Edits: []Edit{{mockOff(mPump) - 4, []byte{0x90, 0x90}}}}
	if _, _, e := buildPatch(b, clash, [4]bool{true, true, true, true}); e == nil || !strings.Contains(e.Error(), "overlapping edits") {
		t.Fatal("a plan with two fixes in the padding was accepted:", e)
	}
	// The last look before writing: a result without the correction, or with
	// part of it, is refused (TestVerifyBundle has the cases with the mouse
	// controls in the image).
	before := releaseFixes(b, a)
	good, _, e := buildReleaseBundle(b, a, Options{})
	if e != nil || verifyBundle(b, before, mouseStatus(b), good, Options{}) != nil {
		t.Fatal(e)
	}
	for i, ed := range pumpEdits {
		bad := bytes.Clone(good)
		copy(bad[mockOff(mPumpWin)+ed.at:], hexbytes(ed.old))
		if e := verifyBundle(b, before, mouseStatus(b), bad, Options{}); e == nil || !strings.Contains(e.Error(), "cannot verify "+pumpName) {
			t.Fatalf("a result with place %d as shipped was accepted: %v", i, e)
		}
	}
}

// On the real builds: the signature leads to the routine the handover names,
// the file offsets are the handover's, and each fixture with nothing but the
// correction has the hash the handover gives for it.
func TestPumpOnTheGame(t *testing.T) {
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
		k := pumpBuilds[im.k]
		p, _ := parsePE(im.b)
		hits := p.find(pumpForm(false, false))
		if len(hits) != 1 || hits[0] != k.entry-pumpEntry || len(p.find(pumpForm(true, false))) != 0 {
			t.Fatalf("%s: pump at %#x", k.name, hits)
		}
		at, _ := p.off(int(hits[0]), 124)
		if !bytes.Equal(im.b[at:at+124], fromHex(k.window)) {
			t.Fatal(k.name, "the window is not the published one")
		}
		if callers, strays := p.callsInto(k.entry, k.entry-9); len(callers) != 1 || callers[0] != k.caller || strays != 0 {
			t.Fatalf("%s: called from %#x, %d strays", k.name, callers, strays)
		}
		a := mustAnalyze(t, im.b)
		f := a.Fixes[rowPump]
		if f.Status != ready || len(f.Edits) != 3 || f.Edits[0].Off != k.offsets[0] || f.Edits[1].Off != k.offsets[1] || f.Edits[2].Off != k.offsets[2] {
			t.Fatalf("%s: %+v", k.name, f)
		}
		out := pumped(t, im.b)
		diff := changedOffsets(im.b, out)
		if len(diff) != 15 || len(out) != len(im.b) || diff[0] != k.offsets[0] || diff[14] != k.offsets[2]+1 {
			t.Fatalf("%s: %d bytes differ", k.name, len(diff))
		}
		pumpFlow(t, k.name, im.b, out, k.offsets[0]+9)
		if digest(im.b) == k.pumpOnlyOf && digest(out) != k.pumpOnly {
			t.Fatalf("%s: with the correction alone %s, the handover has %s", k.name, digest(out), k.pumpOnly)
		}
		after := mustAnalyze(t, out)
		if after.Fixes[rowPump].Status != applied || len(ownMarks(out)) != 0 {
			t.Fatal(k.name, statuses(after))
		}
		// Every other row reads as it did, word for word.
		before, with := releaseFixes(im.b, a), releaseFixes(out, after)
		for row := range before {
			if row != rowPump && (before[row].Status != with[row].Status || before[row].Detail != with[row].Detail) {
				t.Fatalf("%s: %s reads differently with the correction in", k.name, before[row].Name)
			}
		}
		// With everything installed it is there, and it is the same bytes.
		full, _, e := buildReleaseBundle(im.b, a, everything)
		if e != nil || mustAnalyze(t, full).Fixes[rowPump].Status != applied || !bytes.Equal(full[at:at+124], out[at:at+124]) {
			t.Fatal(k.name, e)
		}
	}
}
