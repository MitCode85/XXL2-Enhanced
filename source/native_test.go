package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The four fixes of v0.1.5-beta, whose output on the known builds is pinned.
// (The timer request, an essential fix since 0.1.14, goes in with any selection.)
var fullBundle = Options{LAA: true, Native: true}

// Every row ticked: the essential features and the 4 GB flag.
var everything = Options{LAA: true, Native: true, Controls: true, Camera: true}

// Every row there was before the camera fix (v0.1.15-beta and earlier), whose
// output on the known builds is pinned too.
var rows15 = Options{LAA: true, Native: true, Controls: true}

// withLAA returns a copy with the Large Address Aware header bit set, to compare
// an output made without the 4 GB flag against one made with it.
func withLAA(b []byte) []byte {
	p, e := parsePE(b)
	if e != nil {
		return b
	}
	c := bytes.Clone(b)
	c[p.charOff] |= 0x20
	return c
}

// The two known builds: where the signatures must lead, and the SHA-256 of the
// executable with the fixes installed. These are expectations for the tests
// below and nothing more; the patcher has no table of builds.
//
// v13 holds the same two outputs as versions 0.1.11 to 0.1.13 wrote them: the
// message pump as shipped, no timer request, and the low frame rate workaround
// in place of the thread entry routine as shipped (earlierForm turns the one
// into the other). before holds them as versions up to 0.1.10 wrote them,
// without the modifier-key correction either: the files of v0.1.5-beta to
// v0.1.10-beta (four fixes) and of v0.1.8-beta to v0.1.10-beta (every row).
// TestModifierCorrectionOnTheGame ties the three generations together.
var knownBuilds = []struct {
	name, installed string    // keyboard, gameplay updates, engine timing, 4 GB flag, mouse look
	everything      string    // the same with the default controls
	v13             [2]string // installed and everything, 0.1.11 to 0.1.13
	before          [2]string // installed and everything, up to 0.1.10
	layout          nativeLayout
}{
	{"GOG", "67cee7eee9f14c2393721937feb992a060e42acd0bf0926abc0887f7d544c93a", "60bdc09f7282e24e9071289df4adbba90734e890a090169ced56a3bde4e6e21f",
		[2]string{"2e92b6cc75a4e932715d5717bab3c32654104c0991bc972958482be7a1ab5cb9", "9ed771c4f0adc27884c9dad05b9e4927cbd9a7e1c5fcbec61d732170fd167bfb"},
		[2]string{"c452d6ea8d5d94dddd7d85ff019d115d34bf4ab0931ea9212bda0dce2ccc1a57", "180bf72fdebc1377c664db0f22f894bc634ae86b07db8a700858b157940153be"},
		nativeLayout{0x4abfd3, 0x7710e0, 0x4ac16a, 0x76ec80, 0xb584fc, 0x1406fe0, 0xa230dc, 0xa239e0, 0xb83dc8, 0xb83dd4}},
	{"Steam", "fa7a0069e156d222914ac30a0a3e2b00b4b8241aa4440ffc374c1636da81acc1", "c3dac725ec3cb5a1d49ea303384a28480432e6f8268fd2a914171ca70ce58f4c",
		[2]string{"50ddb9ba153c72e58194adb1e0d79ebcf86ad99761c755dbc9aa60a093a6aa14", "7f97270074a819431f2f7f4616883788fb93624d20667731c3da10945398893f"},
		[2]string{"68f23176df52547d76bdf2fa0152001e6bbf5f343d6f93c6d61587a2169eec28", "7a99aebc4e6b3b57bf64dde1bf3220ae17c3fcc5bab2b79009486aa51196d0b8"},
		nativeLayout{0x4ac673, 0x771750, 0x4ac80a, 0x76f2f0, 0xb597fc, 0x1408378, 0xa24274, 0xa24b70, 0xb85098, 0xb850a4}},
}

func TestNativeLocalImages(t *testing.T) {
	if os.Getenv("XXL2_TEST_PATCHED") == "" && os.Getenv("XXL2_TEST_STEAM") == "" {
		t.Skip("optional private executable fixtures")
	}
	for i, env := range []string{"XXL2_TEST_PATCHED", "XXL2_TEST_STEAM"} {
		path := os.Getenv(env)
		if path == "" {
			continue
		}
		k := knownBuilds[i]
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		a, e := analyze(b)
		if e != nil {
			t.Fatal(e)
		}
		// The signatures alone lead to the addresses found by hand in each build.
		p, e := parsePE(b)
		if e != nil {
			t.Fatal(e)
		}
		l, e := resolveNative(p)
		if e != nil || l != k.layout {
			t.Fatalf("%s: signatures resolved to %+v (%v)", k.name, l, e)
		}
		if f := nativeStatus(b); f.Status != ready {
			t.Fatal(k.name, f)
		}
		out, names, e := buildReleaseBundle(b, a, fullBundle)
		if e != nil || len(names) == 0 || names[len(names)-1] != nativeName {
			t.Fatal(e, names)
		}
		t.Logf("%s native %s size=%d", k.name, digest(out), len(out))
		if dir := os.Getenv("XXL2_TEST_NATIVE_OUT"); dir != "" {
			if e = os.WriteFile(filepath.Join(dir, []string{"gog.exe", "steam.exe"}[i]), out, 0600); e != nil {
				t.Fatal(e)
			}
		}
		// ... and, in its earlier form, to the same file as the releases that had
		// the addresses built in.
		if digest(earlierForm(t, out, b)) != k.v13[0] {
			t.Fatalf("%s: the output in its earlier form differs from the earlier releases", k.name)
		}
		if digest(out) != k.installed {
			t.Fatalf("%s: output %s is not the pinned one", k.name, digest(out))
		}
		po, e := parsePE(out)
		if e != nil {
			t.Fatal(e)
		}
		if len(po.sections) != 11 {
			t.Fatal("section count")
		}
		at := timerMouse
		if !bytes.Equal(out[po.sections[8].raw+at.numbers:po.sections[8].raw+at.numbers+8], append(b32(math.Float32bits(-0.05)), b32(math.Float32bits(69))...)) {
			t.Fatal("constants")
		}
		for _, x := range []struct{ site, offset uint32 }{{l.mouseSite, uint32(at.gate)}, {l.captureSite, uint32(at.capture)}, {l.zoomSite, uint32(at.zoom)}} {
			off, e := po.off(int(x.site), 5)
			if e != nil || out[off] != 0xe9 || x.site+5+u32(out, off+1) != uint32(po.sections[8].rva)+x.offset {
				t.Fatal("hook")
			}
		}
		// Installed, recognised, nothing left to do.
		aa, e := analyze(out)
		if e != nil || !releaseInstalled(releaseFixes(out, aa)[:rowControls]) {
			t.Fatal(e)
		}
		again, n, e := buildReleaseBundle(out, aa, fullBundle)
		if e != nil || len(n) != 0 || !bytes.Equal(again, out) {
			t.Fatal("idempotence", e)
		}
		// Taking the sections out gives back the image with the fixes that
		// change bytes in place: every edit the analysis lists, nothing added.
		core := bytes.Clone(b)
		for _, f := range a.Fixes {
			for _, ed := range f.Edits {
				copy(core[ed.Off:], ed.Data)
			}
		}
		put32(core, p.opt+64, 0)
		if back, w, e := strip(out); e != nil || !bytes.Equal(back, core) || w != (payload{Timer: true, Mouse: true, M: defaultMouse}) {
			t.Fatal("removal does not give back the image with the fixes in place", e)
		}
		// Without the 4 GB flag it is the same file but for that one bit.
		if b[p.charOff]&0x20 == 0 {
			lean, _, e := buildReleaseBundle(b, a, Options{Native: true})
			if e != nil || lean[p.charOff]&0x20 != 0 || digest(withLAA(lean)) != k.installed || nativeStatus(lean).Status != applied {
				t.Fatal("native controls without the 4 GB flag", e)
			}
		}
		changed := bytes.Clone(out)
		changed[len(changed)-1] ^= 1
		if nativeStatus(changed).Status != unsupported {
			t.Fatal("modified patch accepted")
		}
		thereAndBack(t, b, out)
	}
}
func TestNativeRelocTable(t *testing.T) {
	old := hexbytes("00 10 00 00 0C 00 00 00 07 30 00 00")
	out, e := nativeRelocs(old, 0x1007, []uint32{0x2003, 0x2010})
	if e != nil || !bytes.Equal(out, hexbytes("00 10 00 00 0C 00 00 00 07 00 00 00 00 20 00 00 0C 00 00 00 03 30 10 30")) {
		t.Fatal(e, out)
	}
	if _, e = nativeRelocs(old, 0x1008, nil); e == nil {
		t.Fatal("missing relocation accepted")
	}
}
func TestNativeUnknown(t *testing.T) {
	if nativeStatus([]byte("unknown")).Status != unsupported {
		t.Fatal("unknown accepted")
	}
}

// Static validation of every absolute operand and relative control transfer in
// the mouse stubs, independent of private fixture files or the preferred base:
// in the layout of versions 0.1.5 to 0.1.14, where every piece has a fixed
// place, and in this version's, where the allocator places them. The offsets
// are restated here as plain numbers on purpose.
func TestNativeCodeRebase(t *testing.T) {
	for _, k := range knownBuilds {
		l := k.layout
		const code, state = uint32(0x2092000), uint32(0x2093000)
		for _, base := range []uint32{0x400000, 0xdf0000, 0x70000000} {
			b, r := earlierCode(base, code, l, defaultMouse)
			abs := map[uint32]uint32{3: state, 0x22: l.dx, 0x30: l.dx, 0x38: code + 0x1f0, 0x43: l.fullCircle, 0x59: l.signMask, 0x85: l.menu, 0xa6: state, 0x102: state, 0x10b: l.wheelUp, 0x114: l.wheelDown, 0x11f: code + 0x1f4}
			if len(r) != len(abs) || len(b) != 0x200 || string(b[0x1d0:0x1df]) != "XXL2_NATIVE_015" {
				t.Fatal("fixup count", r)
			}
			for _, v := range r {
				o := v - code
				target, ok := abs[o]
				if !ok || u32(b, int(o)) != base+target {
					t.Fatalf("absolute operand %#x", o)
				}
				delete(abs, o)
			}
			for o, dst := range map[uint32]uint32{12: code + 0x20, 18: code + 0x52, 0x4e: l.mouseSite + 0xb5, 0x5e: l.mouseSite + 11, 0xc3: l.toggle, 0xd6: l.captureSite + 6, 0x132: l.zoomSite + 8} {
				if code+o+4+u32(b, int(o)) != dst {
					t.Fatalf("relative branch %#x", o)
				}
			}
			// This version's layout with the timer code before it: the same
			// stubs at 0xE0, 0x100, 0x150 and 0x1B0, the numbers at 0x1E8, and
			// the capture state in the second four bytes of the data.
			at := mousePlaces{code + 0xe0, code + 0x100, code + 0x150, code + 0x1b0, code + 0x1e8, code + 0x1ec, state + 4, 0}
			stubs, r := mouseCode(base, at, l)
			blob := make([]byte, 0x200)
			for i, where := range []uint32{0xe0, 0x100, 0x150, 0x1b0} {
				copy(blob[where:], stubs[i])
			}
			abs = map[uint32]uint32{0xe3: state + 4, 0x102: l.dx, 0x110: l.dx, 0x118: code + 0x1e8, 0x123: l.fullCircle, 0x139: l.signMask, 0x155: l.menu, 0x176: state + 4, 0x1b2: state + 4, 0x1bb: l.wheelUp, 0x1c4: l.wheelDown, 0x1cf: code + 0x1ec}
			if len(r) != len(abs) {
				t.Fatal("fixup count", r)
			}
			for _, v := range r {
				o := v - code
				target, ok := abs[o]
				if !ok || u32(blob, int(o)) != base+target {
					t.Fatalf("absolute operand %#x", o)
				}
				delete(abs, o)
			}
			for o, dst := range map[uint32]uint32{0xec: code + 0x100, 0xf2: code + 0x132, 0x12e: l.mouseSite + 0xb5, 0x13e: l.mouseSite + 11, 0x193: l.toggle, 0x1a6: l.captureSite + 6, 0x1e2: l.zoomSite + 8} {
				if code+o+4+u32(blob, int(o)) != dst {
					t.Fatalf("relative branch %#x", o)
				}
			}
		}
	}
}
func TestNativeStockAndUpgrade(t *testing.T) {
	gog := knownBuilds[0]
	for _, b := range fixtures(t) {
		a, e := analyze(b)
		if e != nil {
			t.Fatal(e)
		}
		out, n, e := buildReleaseBundle(b, a, fullBundle)
		if e != nil || len(n) != releaseCount(releaseFixes(b, a)[:rowControls]) || digest(out) != gog.installed {
			t.Fatal(e, n)
		}
		a, e = analyze(out)
		if e != nil || !releaseInstalled(releaseFixes(out, a)[:rowControls]) {
			t.Fatal(e)
		}
	}
}

// The reason for finding the hooks by signature: an executable that differs
// somewhere else is still the same game. The published widescreen fix changes
// one constant (16:9, 39 8E E3 3F) in this file. Whether it is applied before or
// after, the mouse controls install, are recognised, and give the same bytes.
func TestNativeWithWidescreenEdit(t *testing.T) {
	gog := knownBuilds[0]
	ultrawide := hexbytes("26 B4 17 40") // 21:9
	for _, b := range fixtures(t) {
		at := bytes.Index(b, hexbytes("39 8E E3 3F"))
		if at < 0 || bytes.Count(b, hexbytes("39 8E E3 3F")) != 1 {
			t.Fatal("expected the 16:9 constant exactly once")
		}
		edit := func(x []byte) []byte {
			c := bytes.Clone(x)
			copy(c[at:], ultrawide)
			return c
		}
		wide := edit(b)
		a, e := analyze(wide)
		if e != nil {
			t.Fatal(e)
		}
		if f := nativeStatus(wide); f.Status != ready {
			t.Fatal("not offered on a widescreen-edited executable:", f)
		}
		out, names, e := buildReleaseBundle(wide, a, fullBundle)
		if e != nil || names[len(names)-1] != nativeName {
			t.Fatal(e, names)
		}
		// The known output with the same four bytes changed, and nothing else.
		if !bytes.Equal(out[at:at+4], ultrawide) {
			t.Fatal("edit not carried through")
		}
		stock, _, e := buildReleaseBundle(b, mustAnalyze(t, b), fullBundle)
		if e != nil || digest(stock) != gog.installed || !bytes.Equal(out, edit(stock)) {
			t.Fatal("installing on the edited file differs from editing the installed file", e)
		}
		if f := nativeStatus(edit(stock)); f.Status != applied {
			t.Fatal("installed patch not recognised after the widescreen edit:", f)
		}
		// A change inside one of the hooked functions is a different matter: the
		// mouse controls are withheld and the other fixes still install.
		p, _ := parsePE(b)
		for _, rva := range []uint32{gog.layout.mouseSite + 0x60, gog.layout.captureSite + 0x100, gog.layout.toggle + 0x228} {
			off, e := p.off(int(rva), 1)
			if e != nil {
				t.Fatal(e)
			}
			other := bytes.Clone(b)
			other[off] ^= 1
			f := nativeStatus(other)
			if f.Status != unsupported || !strings.Contains(f.Detail, "differs from the known builds") {
				t.Fatalf("changed game code at %#x accepted: %+v", rva, f)
			}
			ao := mustAnalyze(t, other)
			res, names, e := buildReleaseBundle(other, ao, fullBundle)
			if e != nil || len(res) != len(other)+0x1200 || len(names) == 0 || names[len(names)-1] == nativeName {
				t.Fatal("core fallback", e, names)
			}
		}
	}
}

// Experiments from an outside review, kept as tests. Private copies of the real
// executables with one thing the stubs rely on changed must not be offered the
// mouse controls; v0.1.7 accepted the first five.
func TestNativeRefusesTamperedGame(t *testing.T) {
	images := fixtures(t)[:1]
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, b)
	}
	for _, stock := range images {
		p, e := parsePE(stock)
		if e != nil {
			t.Fatal(e)
		}
		l, e := resolveNative(p)
		if e != nil {
			t.Fatal(e)
		}
		at := func(rva uint32) int {
			off, e := p.off(int(rva), 4)
			if e != nil {
				t.Fatal(e)
			}
			return off
		}
		// File offset of the relocation entry for one address.
		relocEntry := func(rva uint32) int {
			dir, n := at(u32(stock, p.opt+136)), int(u32(stock, p.opt+140))
			for pos := 0; pos < n; pos += int(u32(stock, dir+pos+4)) {
				if page := u32(stock, dir+pos); rva >= page && rva < page+0x1000 {
					for i := dir + pos + 8; i < dir+pos+int(u32(stock, dir+pos+4)); i += 2 {
						if v := u16(stock, i); v>>12 == 3 && page+uint32(v&0xfff) == rva {
							return i
						}
					}
				}
			}
			t.Fatalf("no relocation at %#x", rva)
			return 0
		}
		call := func(site, target uint32) func([]byte) {
			return func(b []byte) { put32(b, at(site), target-(site+4)) }
		}
		rotate := l.mouseSite + offFarCall1 + 4 + u32(stock, at(l.mouseSite+offFarCall1))
		for label, c := range map[string]struct {
			want   string
			change func([]byte)
		}{
			"360 degrees set to zero":               {"full circle: unexpected value", func(b []byte) { put32(b, at(l.fullCircle), 0) }},
			"sign mask cleared":                     {"sign mask: unexpected value", func(b []byte) { put32(b, at(l.signMask), 0) }},
			"rotation call sent into the headers":   {"other than the known rotation routine", call(l.mouseSite+offFarCall1, 0x100)},
			"rotation call sent to other code":      {"other than the known rotation routine", call(l.mouseSite+offFarCall1, 0x2000)},
			"zoom-input call sent into the headers": {"other than the known zoom-input routine", call(l.mouseSite+offFarCall2, 0x100)},
			"rotation routine altered":              {"other than the known rotation routine", func(b []byte) { b[at(rotate+0x20)] ^= 1 }},
			"address zeroed and its relocation removed": {"camera code differs from the known builds", func(b []byte) {
				put32(b, at(l.mouseSite+0x0e), 0)
				put16(b, relocEntry(l.mouseSite+0x0e), 0)
			}},
		} {
			b := bytes.Clone(stock)
			c.change(b)
			f := nativeStatus(b)
			if f.Status != unsupported || !strings.Contains(f.Detail, c.want) {
				t.Fatalf("%s: %+v", label, f)
			}
			out, names, e := buildReleaseBundle(b, mustAnalyze(t, b), fullBundle)
			if e != nil || len(out) != len(b)+0x1200 || len(names) == 0 || names[len(names)-1] == nativeName {
				t.Fatalf("%s: the other fixes should still install: %v %v", label, e, names)
			}
		}
	}
}

// The case an outside review of v0.1.8 reproduced: .gfids made large enough in
// memory to cover .tls, in the real executables. Such a file does not load, and
// v0.1.8 patched it all the same. Also .tls moved onto .gfids, and the two
// swapped round.
func TestOverlappingSectionsOnTheGame(t *testing.T) {
	images := fixtures(t)[:1]
	if p := os.Getenv("XXL2_TEST_STEAM"); p != "" {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		images = append(images, b)
	}
	for _, stock := range images {
		header := func(b []byte, name string) int {
			h := int(u32(b, 60))
			table := h + 24 + int(u16(b, h+20))
			for i := 0; i < int(u16(b, h+6)); i++ {
				if s := table + 40*i; strings.TrimRight(string(b[s:s+8]), "\x00") == name {
					return s
				}
			}
			t.Fatal("no section ", name)
			return 0
		}
		gfids, tls := header(stock, ".gfids"), header(stock, ".tls")
		if u32(stock, gfids+12)+0x1000 != u32(stock, tls+12) {
			t.Fatal(".tls does not follow .gfids in this build")
		}
		for label, change := range map[string]func(b []byte){
			".gfids covering .tls in memory": func(b []byte) { put32(b, gfids+8, 0x1800) },
			".tls moved onto .gfids":         func(b []byte) { put32(b, tls+12, u32(b, gfids+12)) },
			".gfids and .tls swapped round": func(b []byte) {
				put32(b, gfids+12, u32(stock, tls+12))
				put32(b, tls+12, u32(stock, gfids+12))
			},
		} {
			b := bytes.Clone(stock)
			change(b)
			if _, e := analyze(b); e == nil || !strings.Contains(e.Error(), "section layout") {
				t.Fatalf("%s: accepted (%v)", label, e)
			}
			if nativeStatus(b).Status != unsupported || controlsStatus(b).Status != unsupported || aspectStatus(b).Found {
				t.Fatalf("%s: something is still offered", label)
			}
		}
	}
}
