package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtures(t *testing.T) [][]byte {
	t.Helper()
	p := os.Getenv("XXL2_TEST_ZIP")
	if p == "" {
		t.Skip("set XXL2_TEST_ZIP to a local test archive (game not distributed)")
	}
	z, e := zip.OpenReader(p)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	var out [][]byte
	for _, f := range z.File {
		if f.Name == exeName || f.Name == exeName+".Backup" || f.Name == exeName+".backup_20261212_085500" {
			r, e := f.Open()
			if e != nil {
				t.Fatal(e)
			}
			b, e := io.ReadAll(r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			out = append(out, b)
		}
	}
	if len(out) != 3 {
		t.Fatal("expected three local fixtures")
	}
	return out
}

// The GOG executable with the core fixes: as this version writes it (keyboard
// input, gameplay updates, engine timing, 4 GB flag); as versions 0.1.11 to
// 0.1.13 wrote it (keyboard input, the low frame rate workaround, 4 GB flag);
// and as versions up to 0.1.10 wrote it (that file but for the eleven bytes of
// the modifier-key correction).
const (
	coreGOGNow    = "9107fd7e8556c7c282a705285176a5a88cedf0f677a5f90135dcfc396eadc564"
	coreGOG       = "913c79b8ff7b8df3868922789faedc5f151f8a6cfeda6d6b6264a56f7a9da0eb"
	coreGOGBefore = "5276174a077d440030a7cae1649b4f46e0fdfda3c6e53d7bb5185ea36df862d5"
)

func TestActualGame(t *testing.T) {
	for i, b := range fixtures(t) {
		a, e := analyze(b)
		if e != nil {
			t.Fatal(i, e)
		}
		t.Log(i, statuses(a))
		if statuses(a) != [4]string{ready, ready, ready, ready} {
			t.Fatal(a.Fixes)
		}
		out, n, e := buildPatch(b, a, [4]bool{true, true, false, false})
		if e != nil || len(n) != 2 {
			t.Fatal(e, n)
		}
		c, e := analyze(out)
		if e != nil || statuses(c) != [4]string{applied, applied, ready, ready} {
			t.Fatal(e, c.Fixes)
		}
		// All four core fixes. The three fixtures (the executable as shipped, and
		// two copies with the low frame rate workaround in them) give one and the
		// same file. With the pump as shipped again, the timer request taken back
		// and the workaround written in, it is the file versions 0.1.11 to 0.1.13
		// wrote; and without the modifier-key correction, the file every version
		// before those wrote.
		all, _, e := buildPatch(b, a, [4]bool{true, true, true, true})
		if e != nil || digest(all) != coreGOGNow {
			t.Fatal(e, digest(all))
		}
		if before := earlierForm(t, all, b); digest(before) != coreGOG || digest(earlier(t, before)) != coreGOGBefore {
			t.Fatal(digest(before))
		}
		d, e := analyze(all)
		if e != nil {
			t.Fatal(e)
		}
		for _, f := range d.Fixes {
			if f.Status != applied {
				t.Fatal(f)
			}
		}
		again, n, e := buildPatch(all, d, [4]bool{true, true, true, true})
		if e != nil || len(n) != 0 || !bytes.Equal(again, all) {
			t.Fatal("not idempotent")
		}
		t.Log("keyboard + gameplay updates SHA256", digest(out), "all", digest(all))
	}
}
func TestUnsupportedKeyboardIndependent(t *testing.T) {
	b := bytes.Clone(fixtures(t)[1])
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	ts, e := p.userImports()
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range ts {
		if x.name == "GetAsyncKeyState" {
			off, _ := p.off(int(x.value)+2, 1)
			b[off] = 'X'
		}
	}
	a, e := analyze(b)
	if e != nil || a.Fixes[0].Status != unsupported || a.Fixes[1].Status != ready {
		t.Fatal(e, a.Fixes)
	}
	out, n, e := buildPatch(b, a, [4]bool{true, true, false, false})
	if e != nil || len(n) != 1 || len(out) != len(b) {
		t.Fatal(e, n)
	}
}
func TestSignedFixture(t *testing.T) {
	b := bytes.Clone(fixtures(t)[1])
	p, _ := parsePE(b)
	o := len(b)
	b = append(b, make([]byte, 16)...)
	binary.LittleEndian.PutUint32(b[o:], 16)
	binary.LittleEndian.PutUint16(b[o+4:], 0x200)
	binary.LittleEndian.PutUint16(b[o+6:], 2)
	copy(b[o+8:], []byte("12345678"))
	binary.LittleEndian.PutUint32(b[p.opt+128:], uint32(o))
	binary.LittleEndian.PutUint32(b[p.opt+132:], 16)
	a, e := analyze(b)
	if e != nil || !a.Signed {
		t.Fatal(e)
	}
	keep, _, e := buildPatch(b, a, [4]bool{true, false, false, false})
	if e != nil || !bytes.Equal(b[o:], keep[o:]) {
		t.Fatal(e)
	}
	if !bytes.Equal(b[p.opt+128:p.opt+136], keep[p.opt+128:p.opt+136]) {
		t.Fatal("certificate directory modified")
	}
	c, e := analyze(keep)
	if e != nil || !c.Signed || c.Fixes[0].Status != applied {
		t.Fatal(e, c)
	}
}
func TestBadPE(t *testing.T) {
	for _, b := range [][]byte{nil, make([]byte, 64), []byte("MZ"), make([]byte, 4096)} {
		if _, e := analyze(b); e == nil {
			t.Fatal("accepted bad file")
		}
	}
}
func TestTransaction(t *testing.T) {
	p := filepath.Join(t.TempDir(), exeName)
	old, new := []byte("original"), []byte("patched")
	if e := os.WriteFile(p, old, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := applyTransaction(p, old, new, []string{"test"}, os.Rename)
	if e != nil || r.Status != statusInstalled || r.Baseline != digest(old) || r.Current != digest(new) || r.Next != "" {
		t.Fatal(e, r)
	}
	st := survey(p, new)
	if !st.removable() || st.base != digest(old) || st.rec == nil {
		t.Fatalf("%+v", st)
	}
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
	if survey(p, old).removable() {
		t.Fatal("removal offered on the game as found")
	}
	// Something else replaces the executable after the window has looked at it.
	if _, e = applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	st = survey(p, new)
	if e = os.WriteFile(p, []byte("updated"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = removeFix(p, st, os.Rename); e == nil {
		t.Fatal("overwrote unrelated changes")
	}
}

// Failed-replacement behaviour is covered in transaction_test.go.
func TestVDF(t *testing.T) {
	s := `"libraryfolders" { "0" { "path" "C:\\Program Files (x86)\\Steam" "apps" { "887060" "1" } } // comment
 "1" { "path" "D:\\SteamLibrary" } }`
	a, e := parseVDF(s)
	if e != nil {
		t.Fatal(e)
	}
	v := getKV(a, "libraryfolders").children
	if len(v) != 2 || getKV(v[1].children, "path").val != `D:\SteamLibrary` {
		t.Fatal(v)
	}
	if _, e = parseVDF(`"a" { "b" "c"`); e == nil {
		t.Fatal("accepted invalid VDF")
	}
	// Bytes of a UTF-8 letter are not separators: "à" ends in 0xA0 and "Å" in 0x85,
	// which are white space only as Latin-1 characters.
	if tok, e := tokenizeVDF("path D:\\Jeux\\voilà\\Åland\tnext\vlast\r\nend"); e != nil || len(tok) != 5 || tok[1].text != `D:\Jeux\voilà\Åland` || tok[3].text != "last" {
		t.Fatalf("%q %v", tok, e)
	}
	// A brace inside quotes is text, as a key or as a value, not structure.
	q, e := parseVDF(`"a" { "{" "}" "path" "{" "}" "x" } "after" "1"`)
	if e != nil || len(q) != 2 || q[1].key != "after" || len(q[0].children) != 3 {
		t.Fatal(q, e)
	}
	if c := q[0].children; c[0].key != "{" || c[0].val != "}" || c[1].key != "path" || c[1].val != "{" || c[2].key != "}" || c[2].val != "x" {
		t.Fatal(c)
	}
	for _, bad := range []string{`"a" { { "b" "c" } }`, `"a" }`, `{ "a" "b" }`, `{ "a"`, `"a" { "b" } `} {
		if _, e = parseVDF(bad); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func TestSteamDiscovery(t *testing.T) {
	r := t.TempDir()
	lib := t.TempDir()
	os.MkdirAll(filepath.Join(r, "steamapps"), 0700)
	os.MkdirAll(filepath.Join(lib, "steamapps"), 0700)
	os.WriteFile(filepath.Join(r, "steamapps", "libraryfolders.vdf"), []byte(`"libraryfolders" { "1" { "path" "`+lib+`" } }`), 0600)
	os.WriteFile(filepath.Join(lib, "steamapps", "appmanifest_887060.acf"), []byte(`"AppState" { "appid" "887060" "installdir" "XXL2" }`), 0600)
	a := steamCandidates(r)
	if len(a) != 1 || a[0] != filepath.Join(lib, "steamapps", "common", "XXL2", exeName) {
		t.Fatal(a)
	}
}

func TestActualTransactionChain(t *testing.T) {
	b := fixtures(t)[1]
	a, e := analyze(b)
	if e != nil {
		t.Fatal(e)
	}
	normal, _, e := buildPatch(b, a, [4]bool{true, true, true, false})
	if e != nil {
		t.Fatal(e)
	}
	a, e = analyze(normal)
	if e != nil {
		t.Fatal(e)
	}
	ext, _, e := buildPatch(normal, a, [4]bool{false, false, false, true})
	if e != nil {
		t.Fatal(e)
	}
	// Two Applies, and removal back to the fixture in one go.
	thereAndBack(t, b, normal, ext)
}

func TestBundleStates(t *testing.T) {
	for _, st := range []string{ready, applied, unsupported} {
		a := Analysis{Fixes: [4]Fix{{Status: st}, {Status: st}, {Status: st}, {Status: st}}}
		want := 0
		if st == ready {
			want = 4
		}
		if bundleCount(a) != want || allInstalled(a) != (st == applied) {
			t.Fatal(st)
		}
	}
}
func TestOneClickBundle(t *testing.T) {
	for _, b := range fixtures(t) {
		a, e := analyze(b)
		if e != nil {
			t.Fatal(e)
		}
		out, n, e := buildBundle(b, a)
		if e != nil || len(n) != bundleCount(a) {
			t.Fatal(e, n)
		}
		if plain := earlierForm(t, out, b); digest(out) != coreGOGNow || digest(plain) != coreGOG || digest(earlier(t, plain)) != coreGOGBefore {
			t.Fatal(digest(out))
		}
		a, e = analyze(out)
		if e != nil || !allInstalled(a) {
			t.Fatal(e, a)
		}
		again, n, e := buildBundle(out, a)
		if e != nil || len(n) != 0 || !bytes.Equal(again, out) {
			t.Fatal(e, n)
		}
	}
}
func TestPartialBundle(t *testing.T) {
	b := bytes.Clone(fixtures(t)[1])
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	ts, e := p.userImports()
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range ts {
		if x.name == "GetAsyncKeyState" {
			off, _ := p.off(int(x.value)+2, 1)
			b[off] = 'X'
		}
	}
	a, e := analyze(b)
	if e != nil || a.Fixes[0].Status != unsupported {
		t.Fatal(e, a)
	}
	out, n, e := buildBundle(b, a)
	if e != nil || len(n) != 3 {
		t.Fatal(e, n)
	}
	after, e := analyze(out)
	if e != nil || statuses(after) != [4]string{unsupported, applied, applied, applied} {
		t.Fatal(e, after)
	}
}
func TestExistingKeyboardRedirectWithOtherAsyncImport(t *testing.T) {
	b := bytes.Clone(fixtures(t)[0])
	a, e := analyze(b)
	if e != nil {
		t.Fatal(e)
	}
	p, e := parsePE(b)
	if e != nil {
		t.Fatal(e)
	}
	ts, e := p.userImports()
	if e != nil {
		t.Fatal(e)
	}
	var async, key thunk
	for _, v := range ts {
		if v.name == "GetAsyncKeyState" {
			async = v
		}
		if v.name == "GetKeyState" {
			key = v
		}
	}
	// Simulate a narrower pre-existing code redirection leaving both imports intact.
	pat := hexbytes("8b 1d")
	found := 0
	for _, sec := range p.sections {
		if !sec.exec {
			continue
		}
		for at := sec.raw; at+6 <= sec.raw+sec.size; at++ {
			if bytes.Equal(b[at:at+2], pat) && u32(b, at+2) == p.base+async.iatRVA {
				// Only change the known polling signature (immediate mov eax,1).
				if at+11 <= len(b) && bytes.Equal(b[at+6:at+11], hexbytes("b8 01 00 00 00")) {
					copy(b[at+2:at+6], b32(p.base+key.iatRVA))
					found++
				}
			}
		}
	}
	if found != 1 {
		t.Fatal(found)
	}
	// The redirect is recognised as done. What the row still offers is the second
	// part of the fix, the modifier-key correction, and nothing for the imports.
	c, e := analyze(b)
	if e != nil || c.Fixes[0].Status != ready || !c.Fixes[0].Update || len(c.Fixes[0].Edits) != 1 || !bytes.Equal(c.Fixes[0].Edits[0].Data, heldNew) ||
		!strings.Contains(c.Fixes[0].Detail, "already calls GetKeyState") {
		t.Fatal(e, c.Fixes)
	}
	_ = a
}

func TestUserUploadedPair(t *testing.T) {
	before := os.Getenv("XXL2_TEST_BACKUP")
	after := os.Getenv("XXL2_TEST_PATCHED")
	if before == "" || after == "" {
		t.Skip("optional local game fixtures")
	}
	b, e := os.ReadFile(before)
	if e != nil {
		t.Fatal(e)
	}
	expected, e := os.ReadFile(after)
	if e != nil {
		t.Fatal(e)
	}
	a, e := analyze(b)
	if e != nil || statuses(a) != [4]string{ready, ready, ready, ready} || !a.Fixes[rowPacing].Update {
		t.Fatal(e, a)
	}
	// The pair is from the Windows test of v0.1.4: a game with the low frame
	// rate workaround in it, and that game with the keyboard redirect and the
	// 4 GB flag added. What this version makes of the first is, in its earlier
	// form (pump as shipped, no timer request, workaround in), the second plus
	// the modifier-key correction; and it turns the second into the same file.
	out, n, e := buildBundle(b, a)
	plain := earlierForm(t, out, b)
	if e != nil || len(n) != 4 || !bytes.Equal(earlier(t, plain), expected) || len(changedOffsets(expected, plain)) != 11 {
		t.Fatal(e, n)
	}
	a, e = analyze(expected)
	if e != nil || bundleCount(a) != 3 || !a.Fixes[0].Update || !a.Fixes[rowPacing].Update || statuses(a) != [4]string{ready, ready, ready, applied} {
		t.Fatal(e, a)
	}
	upd, n, e := buildBundle(expected, a)
	if e != nil || len(n) != 3 || !bytes.Equal(upd, out) {
		t.Fatal(e, n)
	}
	if a, e = analyze(upd); e != nil || !allInstalled(a) {
		t.Fatal(e, a)
	}
	t.Log("exact uploaded backup -> current executable match, in the earlier form, but for the modifier-key correction", digest(out))
}

// Optional local fixture: the performance-patched Steam build, never distributed here.
func TestSteamPerformancePatchedFixture(t *testing.T) {
	p := os.Getenv("XXL2_TEST_STEAM")
	if p == "" {
		t.Skip("optional local Steam fixture")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if digest(b) != "5576ade1d2e26c9b4c412eb980266e18dd96c364e73ebd630b96ad7970de45f3" {
		t.Fatal("unexpected fixture hash")
	}
	a, e := analyze(b)
	if e != nil || statuses(a) != [4]string{ready, ready, ready, ready} || !a.Fixes[rowPacing].Update {
		t.Fatal(e, a)
	}
	out, n, e := buildBundle(b, a)
	if e != nil || len(n) != 4 || len(out) != len(b)+0x1200 {
		t.Fatal(e, n)
	}
	// As this version writes it; in its earlier form (pump as shipped, no timer
	// request, the workaround in), the file versions 0.1.11 to 0.1.13 wrote; and
	// without the modifier-key correction either, the file versions before those
	// wrote.
	plain := earlierForm(t, out, b)
	if digest(out) != "f986b0ff51e80de59b79d05530d504f84285efa23cb553b5425f2cc516470205" || digest(plain) != "efe72570f5fc5bfb43668a8963ed652d0cfbdac0e8d8c75380ac11c82cf068ca" ||
		digest(earlier(t, plain)) != "dc7cbdaa844ded26c6ca46eb2c25e71302368989c4c69c2a0b43924736d485a1" {
		t.Fatal(digest(out))
	}
	// Every byte of the fixture that differs, restated as plain numbers: the 4 GB
	// flag, the two table entries, the modifier-key correction, the fifteen bytes
	// of the message pump's correction, the three bytes the thread entry routine
	// shipped with, in place of the workaround this fixture came with, and for
	// the timer the displacements of the startup code's jump and of the call of
	// exit, with what the header says about the two sections: their number, the
	// sizes of code, of data and of the image, and their two entries in the table.
	expected := map[int]byte{0x14e: 0x22, 0x98f7c0: 0x74, 0x98f7c1: 0xa4, 0xb1911c: 0x74, 0xb1911d: 0xa4,
		0x13e: 0x0a, 0x155: 0xfe, 0x159: 0xfa, 0x189: 0x50,
		0x64ad70: 0x55, 0x64ad71: 0x8b, 0x64ad72: 0xec, 0x501895: 0x91}
	for i, v := range heldNew {
		expected[0x76db9b+i] = v
	}
	for at, x := range map[int]string{
		0x37cc46: "C6 57 D1 01", // jmp to the request at 0x2093010, from 0x37d84a
		0x37cbba: "A2 58 D1 01", // call of the release at 0x2093060, from 0x37d7be
		0x370:    "2E 78 78 6C 63 6F 64 65 00 10 00 00 00 30 09 02 00 10 00 00 00 1C C0 00 00 00 00 00 00 00 00 00 00 00 00 00 20 00 00 60",
		0x398:    "2E 78 78 6C 64 61 74 61 00 10 00 00 00 40 09 02 00 02 00 00 00 2C C0 00 00 00 00 00 00 00 00 00 00 00 00 00 40 00 00 C0",
	} {
		for i, v := range hexbytes(x) {
			if v != 0 {
				expected[at+i] = v
			}
		}
	}
	if len(out) != 0xc02e00 || !bytes.Equal(out[0xc02c00:], make([]byte, 0x200)) || string(out[0xc01c00:0xc01c0e]) != "XXL2_CODE_002\x00" || out[0xc01c0e] != 1 {
		t.Fatal("the two sections at the end of the file")
	}
	for i, v := range hexbytes("8A C3 5B 8B E5 5D C3") {
		expected[0x501827+i] = v
	}
	for i, v := range hexbytes("84 DB 74 9D EB 01 90") {
		expected[0x501886+i] = v
	}
	count := 0
	for i, v := range b {
		if out[i] != v {
			w, ok := expected[i]
			if !ok || w != out[i] {
				t.Fatalf("unexpected edit at %#x", i)
			}
			count++
		}
	}
	if count != len(expected) {
		t.Fatal(count)
	}
	after, e := analyze(out)
	if e != nil || !allInstalled(after) {
		t.Fatal(e, after)
	}
	again, n2, e := buildBundle(out, after)
	if e != nil || len(n2) != 0 || !bytes.Equal(again, out) {
		t.Fatal(e, n2)
	}
	dst := filepath.Join(t.TempDir(), exeName)
	if e = os.WriteFile(dst, b, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := applyTransaction(dst, b, out, n, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	if e = verify(filepath.Join(backupDir(dst), r.BaselineFile), digest(b)); e != nil {
		t.Fatal(e)
	}
	if e = verify(dst, digest(out)); e != nil {
		t.Fatal(e)
	}
	if e = removeTransaction(dst, os.Rename); e != nil {
		t.Fatal(e)
	}
	if e = verify(dst, digest(b)); e != nil {
		t.Fatal(e)
	}
	t.Log("Steam fixture: sixteen exact edits; installed detection, idempotence, backup and restore verified", digest(out))
}
