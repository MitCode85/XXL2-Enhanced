package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// The second part of the keyboard fix: the modifier-key correction.

// earlier puts back the eleven bytes the correction replaces, giving the file
// as versions before 0.1.11 wrote it. The corrected routine must be there once.
func earlier(t *testing.T, b []byte) []byte {
	t.Helper()
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	hits := p.find(compileSig(heldCorrected()))
	if len(hits) != 1 {
		t.Fatalf("corrected routine found %d times", len(hits))
	}
	off, _ := p.off(int(hits[0])+heldAt, len(heldNew))
	c := bytes.Clone(b)
	copy(c[off:], hexbytes("8A E3 80 E2 01 80 E4 01 3A E2 75"))
	return c
}

// The bytes themselves. They were checked by running the routine in a CPU
// emulator against a model (see the technical notes); here they are pinned,
// together with where the two jumps in them lead.
func TestModifierCorrectionBytes(t *testing.T) {
	stock := strings.Fields(heldRoutine)
	fixed := strings.Fields(heldCorrected())
	if len(stock) != 0x87 || len(fixed) != 0x87 || len(heldNew) != 11 {
		t.Fatal(len(stock), len(fixed), len(heldNew))
	}
	at := func(f []string, off, n int) string { return strings.Join(f[off:off+n], " ") }
	// not dl ; and dl,bl ; test dl,7 ; je ; jmp
	if at(fixed, heldAt, 11) != "F6 D2 22 D3 F6 C2 07 74 2E EB 3C" || at(stock, heldAt, 11) != "8A E3 80 E2 01 80 E4 01 3A E2 75" {
		t.Fatal(at(fixed, heldAt, 11))
	}
	// The instruction before them, which loads the modifiers held into dl, and the
	// one before that, which loads the binding's into bl, are not touched.
	if at(fixed, heldAt-4, 4) != "8A 1E 8A D1" {
		t.Fatal(at(fixed, heldAt-4, 4))
	}
	// je: to the test of the key itself (movzx edx,ch ...).
	je := heldAt + 7
	if target := je + 2 + int(heldNew[8]); target != 0x62 || at(fixed, target, 3) != "0F B6 D5" {
		t.Fatalf("je leads to %#x", target)
	}
	// jmp: to the step to the next binding (inc edi ; add esi,2 ...).
	jmp := heldAt + 9
	if target := jmp + 2 + int(heldNew[10]); target != 0x72 || at(fixed, target, 4) != "47 83 C6 02" {
		t.Fatalf("jmp leads to %#x", target)
	}
	// Everything outside the eleven bytes is the routine as shipped, and no
	// address operand is among them.
	for i := range stock {
		inside := i >= heldAt && i < heldAt+11
		if !inside && stock[i] != fixed[i] || inside && (stock[i] == "??" || stock[i] == fixed[i]) {
			t.Fatalf("byte %#x", i)
		}
	}
	// The two forms can never both match the same bytes.
	if compileSig(heldRoutine).matches(mockBytes(heldCorrected())) || compileSig(heldCorrected()).matches(mockBytes(heldRoutine)) {
		t.Fatal("stock and corrected routine are not told apart")
	}
}

// mockBytes is a signature with its open bytes filled in, as the synthetic image has it.
func mockBytes(pattern string) []byte {
	var b []byte
	for _, x := range strings.Fields(pattern) {
		if x == "??" {
			b = append(b, 0x11)
		} else {
			b = append(b, hexbytes(x)[0])
		}
	}
	return b
}

// The keyboard row with both parts, in every combination.
func TestKeyboardRowWithModifierCorrection(t *testing.T) {
	routine := mockOff(mHeld)
	redirect := func(b []byte) []byte { // the first part alone, as versions before 0.1.11 installed it
		c := bytes.Clone(b)
		a := mustAnalyze(t, mock{noHeld: true}.build())
		for _, ed := range a.Fixes[0].Edits {
			copy(c[ed.Off:], ed.Data)
		}
		return c
	}
	// Nothing installed: one row, three edits, and it is a plain installation.
	stock := mock{}.build()
	f := mustAnalyze(t, stock).Fixes[0]
	if f.Status != ready || f.Update || len(f.Edits) != 3 || f.Edits[2].Off != routine+heldAt || !bytes.Equal(f.Edits[2].Data, heldNew) ||
		displayStatus(f) != "Ready to install" || !strings.Contains(f.Detail, "Modifier-key test found once") {
		t.Fatalf("%+v", f)
	}
	out, names, e := buildBundle(stock, mustAnalyze(t, stock))
	if e != nil || names[0] != "Keyboard input fix" || !bytes.Equal(out[routine:routine+0x87], mockBytes(heldCorrected())) {
		t.Fatal(e, names)
	}
	if f = mustAnalyze(t, out).Fixes[0]; f.Status != applied || f.Update || len(f.Edits) != 0 || !strings.Contains(f.Detail, "Modifier-key test corrected") {
		t.Fatalf("%+v", f)
	}

	// The first part installed by an earlier version: the row offers the rest,
	// and says it is an update.
	old := redirect(stock)
	a := mustAnalyze(t, old)
	f = a.Fixes[0]
	if f.Status != ready || !f.Update || len(f.Edits) != 1 || f.Edits[0].Off != routine+heldAt || displayStatus(f) != "Update ready" {
		t.Fatalf("%+v", f)
	}
	fs := releaseFixes(old, a)
	if planCount(fs, Options{}) != 3 || rowText(fs, nil, 0, Options{}) != "Update ready" { // keyboard and, on this image, the other two essential fixes
		t.Fatal(planCount(fs, Options{}), rowText(fs, nil, 0, Options{}))
	}
	upd, names, e := buildSelected(old, a, [4]bool{true, false, false, false})
	if e != nil || len(names) != 1 || names[0] != "Keyboard input fix" || len(changedOffsets(old, upd)) != 11 {
		t.Fatal(e, names)
	}
	// It ends as the same image as installing both parts at once.
	both, _, e := buildSelected(stock, mustAnalyze(t, stock), [4]bool{true, false, false, false})
	if e != nil || !bytes.Equal(upd, both) {
		t.Fatal("updating differs from installing", e)
	}

	// The correction is there but the redirect is not: only the redirect is offered.
	f = mustAnalyze(t, mock{heldFixed: true}.build()).Fixes[0]
	if f.Status != ready || f.Update || len(f.Edits) != 2 {
		t.Fatalf("%+v", f)
	}

	// The routine is not the known one: the row is what it was before 0.1.11,
	// and nothing is written into what was found.
	for label, change := range map[string]func(b []byte){
		"absent":                     func(b []byte) { copy(b[routine:], bytes.Repeat([]byte{0xcc}, 0x87)) },
		"present twice":              func(b []byte) { copy(b[mockOff(mSpare):], b[routine:routine+0x87]) },
		"once stock, once corrected": func(b []byte) { copy(b[mockOff(mSpare):], mockBytes(heldCorrected())) },
		"comparison skipped by hand": func(b []byte) { copy(b[routine+0x29:], hexbytes("EB 37")) },
		"one byte of it different":   func(b []byte) { b[routine+0x70] ^= 1 },
		"one of the new bytes wrong": func(b []byte) { copy(b[routine:], mockBytes(heldCorrected())); b[routine+heldAt+8] ^= 1 },
	} {
		b := mock{}.build()
		change(b)
		f := mustAnalyze(t, b).Fixes[0]
		if f.Status != ready || f.Update || len(f.Edits) != 2 || !strings.Contains(f.Detail, "Modifier-key test not recognised") {
			t.Fatalf("%s: %+v", label, f)
		}
		out, _, e := buildSelected(b, mustAnalyze(t, b), [4]bool{true, false, false, false})
		if e != nil || !bytes.Equal(out[mockOff(mText):mockOff(mText)+0x1000], b[mockOff(mText):mockOff(mText)+0x1000]) {
			t.Fatalf("%s: code changed although the routine was not recognised (%v)", label, e)
		}
		if f = mustAnalyze(t, out).Fixes[0]; f.Status != applied || !strings.Contains(f.Detail, "not recognised") {
			t.Fatalf("%s after the redirect: %+v", label, f)
		}
	}

	// The redirect cannot be verified: the row is not offered at all, and the
	// correction is not installed on its own.
	for _, m := range []mock{{noPoll: true}, {dupPoll: true}, {bound: true}, {slotOther: true}, {noGetKeyState: true}} {
		b := m.build()
		a := mustAnalyze(t, b)
		if f := a.Fixes[0]; f.Status != unsupported || len(f.Edits) != 0 || strings.Contains(f.Detail, "Modifier") {
			t.Fatalf("%+v: %+v", m, f)
		}
		out, _, e := buildBundle(b, a)
		if e != nil || !bytes.Equal(out[routine:routine+0x87], b[routine:routine+0x87]) {
			t.Fatalf("%+v: correction installed without the redirect (%v)", m, e)
		}
	}
}

// On the real builds: the routine is where it was found by hand, the new output
// is the earlier one with eleven bytes changed, and a game patched by an
// earlier version is offered exactly those eleven bytes.
func TestModifierCorrectionOnTheGame(t *testing.T) {
	type image struct {
		name       string
		b          []byte
		rva        uint32
		off        int
		k          int // index into knownBuilds
		perfInFile bool
	}
	var images []image
	for _, b := range fixtures(t) {
		images = append(images, image{"GOG", b, 0x76e100, 0x76d52b, 0, false})
	}
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, image{"Steam", b, 0x76e770, 0x76db9b, 1, true})
	}
	for _, im := range images {
		k := knownBuilds[im.k]
		p, _ := parsePE(im.b)
		if hits := p.find(compileSig(heldRoutine)); len(hits) != 1 || hits[0] != im.rva || len(p.find(compileSig(heldCorrected()))) != 0 {
			t.Fatalf("%s: routine at %#x", im.name, hits)
		}
		a := mustAnalyze(t, im.b)
		if f := a.Fixes[0]; f.Status != ready || f.Update || len(f.Edits) != 3 || f.Edits[2].Off != im.off {
			t.Fatalf("%s: %+v", im.name, f)
		}
		for i, o := range []Options{fullBundle, rows15} {
			pinned, before := []string{k.installed, k.everything}[i], k.before[i]
			out, _, e := buildReleaseBundle(im.b, a, o)
			if e != nil || digest(out) != pinned {
				t.Fatalf("%s: %v %s", im.name, e, digest(out))
			}
			// In its earlier form (the pump as shipped, no timer request, the low frame
			// rate workaround in) it is the file versions 0.1.11 to 0.1.13 wrote, and
			// without the eleven bytes as well, the file every version from 0.1.5
			// (0.1.8 with the default controls) to 0.1.10 wrote.
			plain := earlierForm(t, out, im.b)
			old := earlier(t, plain)
			diff := changedOffsets(old, plain)
			if digest(plain) != k.v13[i] || digest(old) != before || len(diff) != 11 || diff[0] != im.off || diff[10] != im.off+10 {
				t.Fatalf("%s: differs from the earlier output in %v", im.name, diff)
			}
			// That file, opened with this version: the keyboard row is an update, the
			// gameplay update fix is to be installed, the engine timing fix is an update
			// that replaces the workaround, the rest reads as installed, and Apply writes
			// those three and nothing else.
			ao := mustAnalyze(t, old)
			fs := releaseFixes(old, ao)
			if f := fs[0]; f.Status != ready || !f.Update || len(f.Edits) != 1 || rowText(fs, nil, 0, o) != "Update ready" || planCount(fs, o) != 3 {
				t.Fatalf("%s: earlier installation reads as %+v", im.name, f)
			}
			upgrade := func(fs []Fix, from string) {
				t.Helper()
				if f := fs[rowPump]; f.Status != ready || f.Update || len(f.Edits) != 3 || rowText(fs, nil, rowPump, o) != "Ready to install" {
					t.Fatalf("%s: installation of %s reads as %+v", im.name, from, f)
				}
				if f := fs[rowPacing]; f.Status != ready || !f.Update || !f.Sections || len(f.Edits) != 1 || rowText(fs, nil, rowPacing, o) != "Update ready" || !hadWorkaround(fs) {
					t.Fatalf("%s: installation of %s reads as %+v", im.name, from, f)
				}
				for row := rowLAA; row < rowCamera; row++ {
					if fs[row].Status != applied && !(row == rowControls && i == 0) {
						t.Fatalf("%s: %s reads as %s on an installation of %s", im.name, fs[row].Name, fs[row].Status, from)
					}
				}
			}
			upgrade(fs, "0.1.10")
			if s := mouseStatus(old); !s.Found || s.Cur != defaultMouse {
				t.Fatalf("%s: mouse settings of an earlier installation: %+v", im.name, s)
			}
			keep := o
			keep.Controls = i == 1
			upd, names, e := buildReleaseBundle(old, ao, Options{LAA: true, Native: true, Controls: keep.Controls})
			if e != nil || len(names) != 3 || names[0] != "Keyboard input fix" || names[1] != pumpName || names[2] != pacingReplaces || !bytes.Equal(upd, out) {
				t.Fatalf("%s: update gives %v %v", im.name, e, names)
			}
			// The file of 0.1.11 to 0.1.13, opened with this version: the keyboard fix
			// reads as installed, the other two as above, and Apply writes those two
			// and nothing else.
			ap := mustAnalyze(t, plain)
			fp := releaseFixes(plain, ap)
			if f := fp[0]; f.Status != applied || f.Update {
				t.Fatalf("%s: installation of 0.1.13 reads as %+v", im.name, f)
			}
			upgrade(fp, "0.1.13")
			upd, names, e = buildReleaseBundle(plain, ap, Options{LAA: true, Native: true, Controls: keep.Controls})
			if e != nil || len(names) != 2 || names[0] != pumpName || names[1] != pacingReplaces || !bytes.Equal(upd, out) || planCount(fp, keep) != 2 {
				t.Fatalf("%s: upgrading the installation of 0.1.13 gives %v %v", im.name, e, names)
			}
			again, names, e := buildReleaseBundle(upd, mustAnalyze(t, upd), o)
			if e != nil || len(names) != 0 || !bytes.Equal(again, upd) {
				t.Fatal(im.name, "not idempotent", e, names)
			}
		}
		t.Logf("%s: routine at RVA %#x, correction at file offset %#x", im.name, im.rva, im.off)
	}
}
