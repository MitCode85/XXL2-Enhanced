package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func timeAt(day int) time.Time { return time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC) }

// Where an installation stands, and the one way back. The game as found is
// kept once; every later Apply leaves it alone; Remove XXL 2 Enhanced puts it
// back. None of it is taken on trust.

// The folder after a first Apply, after later ones, and after removal.
func TestBaselineFolder(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	dir, p := gameDir(t, old)
	r, e := applyTransaction(p, old, new, []string{"test"}, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	// The game as found and the record are in the folder, and nothing but the
	// executable is beside it.
	in := folder(t, filepath.Join(dir, backupFolder))
	if len(in) != 2 || in[baselineName(digest(old))] != string(old) || in[recordName] == "" || len(folder(t, dir)) != 1 {
		t.Fatal(in)
	}
	if r.Schema != recordSchema || r.Version != version || r.Baseline != digest(old) || r.BaselineFile != baselineName(digest(old)) || r.Current != digest(new) || r.Next != "" || r.Status != statusInstalled || r.Outside || len(r.Fixes) != 1 {
		t.Fatalf("%+v", r)
	}
	if on := readRecord(filepath.Join(dir, backupFolder)); on == nil || on.Current != r.Current || on.Baseline != r.Baseline || on.Status != statusInstalled {
		t.Fatalf("the record on disk: %+v", on)
	}
	if placed(filepath.Join(dir, backupFolder), "x") != "x in the XXL2Fix-Backups folder" || placed(dir, "x") != "x beside the game executable" {
		t.Fatal(placed(dir, "x"))
	}
	// A later Apply keeps nothing more: the copy it makes of the executable is
	// gone once the new one is verified, and the baseline is not touched.
	newer := []byte("patched again")
	if r, e = applyTransaction(p, new, newer, []string{"more"}, os.Rename); e != nil || r.Baseline != digest(old) || r.Current != digest(newer) {
		t.Fatal(e, r)
	}
	if in = folder(t, filepath.Join(dir, backupFolder)); len(in) != 2 || in[baselineName(digest(old))] != string(old) {
		t.Fatal("after a later Apply: ", len(in))
	}
	// Removal uses them and deletes nothing.
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
	in = folder(t, filepath.Join(dir, backupFolder))
	if on := readRecord(filepath.Join(dir, backupFolder)); len(in) != 2 || in[baselineName(digest(old))] != string(old) || on == nil || on.Status != statusRemoved || on.Current != on.Baseline {
		t.Fatal("removal took something from the backup folder, or did not record itself")
	}
	// An Apply that fails without touching the game takes away what it wrote
	// itself. The baseline was there before it, and stays.
	if _, e = applyTransaction(p, old, new, []string{"test"}, onGame(func(string, string) error { return errReplace })); !errors.Is(e, errReplace) {
		t.Fatal(e)
	}
	if in = folder(t, filepath.Join(dir, backupFolder)); len(in) != 2 || in[baselineName(digest(old))] != string(old) {
		t.Fatal("a failed Apply took the baseline of an earlier installation with it")
	}
	// Installing again uses the copy that is there.
	if r, e = applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil || r.Baseline != digest(old) || len(folder(t, filepath.Join(dir, backupFolder))) != 2 {
		t.Fatal(e)
	}

	// Something else has the folder's name: nothing is changed, and nothing of
	// the attempt is left.
	dir, p = gameDir(t, old)
	os.WriteFile(filepath.Join(dir, backupFolder), []byte("a file"), 0600)
	_, e = applyTransaction(p, old, new, []string{"test"}, os.Rename)
	if e == nil || !strings.Contains(e.Error(), "the XXL2Fix-Backups folder could not be created in the game directory, so nothing was changed") || verify(p, digest(old)) != nil || len(fileNames(t, dir)) != 2 {
		t.Fatal(e, fileNames(t, dir))
	}
}

// The baseline is written once and never again. A file that has its name and
// not its contents is not used, not overwritten, and stops the Apply.
func TestTheBaselineIsNeverOverwritten(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	dir, p := gameDir(t, old)
	name := filepath.Join(dir, backupFolder, baselineName(digest(old)))
	os.MkdirAll(filepath.Dir(name), 0700)
	os.WriteFile(name, []byte("something else"), 0600)
	_, e := applyTransaction(p, old, new, []string{"test"}, os.Rename)
	if e == nil || !strings.Contains(e.Error(), "never overwrites it") || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
	if in := folder(t, filepath.Dir(name)); len(in) != 1 || in[baselineName(digest(old))] != "something else" {
		t.Fatal("the folder was changed: ", in)
	}
	// One that is what its name says is used as it is.
	os.WriteFile(name, old, 0600)
	before, _ := os.Stat(name)
	if _, e = applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	if after, _ := os.Stat(name); !after.ModTime().Equal(before.ModTime()) || countPrefix(fileNames(t, dir), "baseline-") != 1 {
		t.Fatal("the baseline was written again")
	}
	// Patched, with the baseline then altered or removed: the record is not
	// believed on its own. Nothing is offered, the reason is given, and Apply
	// goes on working and goes on naming the baseline, which may come back.
	for label, spoil := range map[string]func(string){
		"altered": func(name string) { os.WriteFile(name, []byte("original bytez"), 0600) },
		"removed": func(name string) { os.Remove(name) },
	} {
		dir, p = gameDir(t, old)
		if _, e = applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
			t.Fatal(e)
		}
		name = filepath.Join(dir, backupFolder, baselineName(digest(old)))
		spoil(name)
		st := survey(p, new)
		if st.removable() || st.base != "" || !strings.Contains(st.reason, "is missing from the XXL2Fix-Backups folder or is no longer the file that was kept") || !strings.Contains(removalLine(st), "Remove XXL 2 Enhanced is not available") {
			t.Fatalf("%s: %+v", label, st)
		}
		if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "there is nothing to go back to") || verify(p, digest(new)) != nil {
			t.Fatal(label, e)
		}
		newer := []byte("patched again")
		r, e := applyTransaction(p, new, newer, []string{"more"}, os.Rename)
		if e != nil || r.Baseline != digest(old) || verify(p, digest(newer)) != nil {
			t.Fatal(label, e)
		}
		// The copy made for that change goes, as always, once the new executable
		// is verified.
		if n := countPrefix(fileNames(t, dir), "transaction-"); n != 0 {
			t.Fatal(label, "transaction copies left: ", n)
		}
		// The baseline comes back (from the recycle bin, say): so does the way back.
		os.WriteFile(name, old, 0600)
		if st = survey(p, newer); !st.removable() || st.base != digest(old) {
			t.Fatalf("%s: the returned baseline was not taken up: %+v", label, st)
		}
	}
}

// Whether this is a first Apply is read from the executable, never from a
// record being there. A game put back by the store, or reinstalled, with the
// record of the old installation still in the folder, gets its copy checked or
// made like any other.
func TestReinstalledGameWithAnOldRecord(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	g := newInstall(t, stock, nil)
	g.apply(everything, false, idle, os.Rename)
	patched, _ := g.current()
	base := filepath.Join(backupDir(g.exe), baselineName(digest(stock)))

	// The same executable as before comes back: as found, nothing to remove, and
	// the next Apply uses the copy that is there.
	os.WriteFile(g.exe, stock, 0600)
	if _, st := g.current(); !st.found || st.removable() || st.rec != nil || len(st.marks) != 0 {
		t.Fatalf("%+v", st)
	}
	g.apply(everything, false, idle, os.Rename)
	if now, _ := g.current(); !bytes.Equal(now, patched) || len(g.kept()) != 2 {
		t.Fatal("applying again after the store put the game back")
	}
	// It comes back and the copy has gone: the copy is made again, not skipped.
	os.WriteFile(g.exe, stock, 0600)
	os.Remove(base)
	g.apply(everything, false, idle, os.Rename)
	if verify(base, digest(stock)) != nil {
		t.Fatal("the baseline was skipped because a record was there")
	}
	// A different executable comes back (an update, or another edition): it is
	// kept as a baseline of its own, the old one stays, and the record names the new one.
	other := mock{laa: true}.build()
	os.WriteFile(g.exe, other, 0600)
	// What was recorded about the key bindings went with the other game.
	if r := g.record(); r != nil {
		r.Settings = &SettingsRecord{Installed: modernOther, Original: stockOther}
		if e := writeRecord(backupDir(g.exe), *r, os.Rename); e != nil {
			t.Fatal(e)
		}
	}
	if _, st := g.current(); !st.found || st.settings != nil {
		t.Fatalf("the bindings record of another executable was taken over: %+v", st.settings)
	}
	g.apply(everything, false, idle, os.Rename)
	in := g.kept()
	if r := g.record(); len(in) != 3 || in[baselineName(digest(other))] != string(other) || in[baselineName(digest(stock))] != string(stock) || r.Baseline != digest(other) {
		t.Fatal(len(in))
	}
	g.remove(idle, os.Rename)
	if now, _ := g.current(); !bytes.Equal(now, other) {
		t.Fatal("removal did not give back the game as it was found the second time")
	}
}

// A record is believed only for the executable it names, and only if it is one
// this version wrote.
func TestRecordIsNotTakenOnTrust(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	// A record that already says what is to be written is not written again.
	same := Record{Schema: recordSchema, Version: version, Current: digest(new), Status: statusInstalled, Time: timeAt(1)}
	if e := writeRecord(t.TempDir(), same, func(string, string) error { return errReplace }); e != nil {
		t.Fatal("a new record needs no replacement: ", e)
	}
	again := t.TempDir()
	if e := writeRecord(again, same, os.Rename); e != nil {
		t.Fatal(e)
	}
	touched := false
	if e := writeRecord(again, same, func(string, string) error { touched = true; return errReplace }); e != nil || touched {
		t.Fatal("an unchanged record was written again: ", e)
	}
	dir, p := gameDir(t, old)
	if _, e := applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	folderAt := filepath.Join(dir, backupFolder)
	good := *readRecord(folderAt)
	write := func(change func(m map[string]any)) {
		t.Helper()
		b, _ := json.Marshal(good)
		var m map[string]any
		json.Unmarshal(b, &m)
		change(m)
		b, _ = json.Marshal(m)
		if e := os.WriteFile(filepath.Join(folderAt, recordName), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	for label, change := range map[string]func(m map[string]any){
		"another schema":                    func(m map[string]any) { m["Schema"] = 2 },
		"no schema":                         func(m map[string]any) { delete(m, "Schema") },
		"a status this version never wrote": func(m map[string]any) { m["Status"] = "done" },
		"a hash that is not one":            func(m map[string]any) { m["Current"] = "abc" },
		"upper-case hash":                   func(m map[string]any) { m["Current"] = strings.ToUpper(good.Current) },
		"a baseline file named otherwise":   func(m map[string]any) { m["BaselineFile"] = "oXXL2Game.exe" },
		"a baseline file in another folder": func(m map[string]any) { m["BaselineFile"] = "../" + good.BaselineFile },
		"a baseline hash without its file":  func(m map[string]any) { m["BaselineFile"] = "" },
		"a next that is not a hash":         func(m map[string]any) { m["Next"] = "soon" },
	} {
		write(change)
		if readRecord(folderAt) != nil {
			t.Fatal(label, ": accepted")
		}
	}
	os.WriteFile(filepath.Join(folderAt, recordName), []byte("{not json"), 0600)
	if readRecord(folderAt) != nil {
		t.Fatal("garbage accepted")
	}
	os.WriteFile(filepath.Join(folderAt, recordName), bytes.Repeat([]byte(" "), 70000), 0600)
	if readRecord(folderAt) != nil {
		t.Fatal("an oversized record was read")
	}
	// A valid record about another executable says nothing about this one.
	write(func(m map[string]any) { m["Current"] = digest([]byte("some other file")) })
	if st := survey(p, new); st.rec != nil {
		t.Fatal("a record naming another executable was taken for this one")
	}
	// A record whose settings part is not something the patcher wrote keeps its
	// executable part.
	write(func(m map[string]any) {
		m["Settings"] = map[string]any{"Backup": "_Save/Profile.ob", "Before": good.Current}
	})
	if r := readRecord(folderAt); r == nil || r.Settings != nil {
		t.Fatal("settings part not dropped")
	}
	if isHash("") || isHash(strings.Repeat("g", 64)) || isHash(strings.Repeat("a", 63)) || !isHash(strings.Repeat("0a", 32)) {
		t.Fatal("isHash")
	}
}

// What only this patcher writes, and what other people write too.
func TestOwnMarks(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	a := mustAnalyze(t, stock)
	if m := ownMarks(stock); len(m) != 0 {
		t.Fatal("marks in the stock image: ", m)
	}
	// The performance fix, the 4 GB flag and an aspect ratio are what anybody
	// applies by hand: none of them is a mark.
	byHand := mock{perfPatched: true, laa: true}.build()
	put32(byHand, mockOff(mAspect)+6, 0x40180000)
	if m := ownMarks(byHand); len(m) != 0 {
		t.Fatal("hand edits taken for the patcher's: ", m)
	}
	ours, _, e := buildReleaseBundle(stock, a, Options{LAA: true, Aspect: 2.4})
	if e != nil {
		t.Fatal(e)
	}
	if m := ownMarks(ours); !slices.Equal(m, []string{"keyboard import redirect", "modifier-key correction", "timer request", "added sections"}) {
		t.Fatal(m)
	}
	all, _, e := buildReleaseBundle(stock, a, everything)
	if e != nil {
		t.Fatal(e)
	}
	if m := ownMarks(all); len(m) != 5 || m[3] != "added sections" || m[4] != "modern default-control tables" {
		t.Fatal(m)
	}
	// The sections in the layout of versions 0.1.5 to 0.1.14, with nothing else
	// of the patcher's in the file, are a mark too; so is the timer request of
	// v0.1.14 by itself, which has no section.
	asGame(t)
	if old, e := addEarlier(stock, defaultMouse); e != nil || !slices.Equal(ownMarks(old), []string{"added sections"}) {
		t.Fatal(e)
	}
	before := bytes.Clone(stock)
	copy(before[0x40+24+16:], b32(mPace))
	copy(before[0x40+24+224+8:], b32(mPace+pacingSize-mText))
	copy(before[mockOff(mPace):], pacingStub(mPace, mKIAT+4, mKIAT+8, mEntry))
	if m := ownMarks(before); !slices.Equal(m, []string{"timer request"}) {
		t.Fatal(m)
	}
	// ... also where it cannot be replaced by this version's.
	if m := ownMarks(append(before, 0)); !slices.Equal(m, []string{"timer request"}) {
		t.Fatal(m)
	}
	// Each on its own is enough.
	if m := ownMarks(mock{heldFixed: true}.build()); len(m) != 1 || m[0] != "modifier-key correction" {
		t.Fatal(m)
	}
	if m := ownMarks(earlier(t, earlierForm(t, ours, stock))); len(m) != 1 || m[0] != "keyboard import redirect" {
		t.Fatal(m)
	}
	if m := ownMarks(paced(t, stock)); !slices.Equal(m, []string{"timer request", "added sections"}) {
		t.Fatal(m)
	}
	if ownMarks([]byte("not an executable")) != nil || ownMarks(nil) != nil {
		t.Fatal("marks in something that is no executable")
	}
}

// A game that has the fix in it and nothing to say where it came from: Apply
// works as ever, from the executable alone, and nothing is offered to go back to.
func TestPatchedGameWithNothingKept(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	four, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), fullBundle)
	if e != nil {
		t.Fatal(e)
	}
	g := newInstall(t, four, nil)
	_, st := g.current()
	if st.found || st.removable() || st.reason != "no copy of the game from before XXL 2 Enhanced was found" || st.rec != nil || len(st.marks) != 4 {
		t.Fatalf("%+v", st)
	}
	if line := removalLine(st); line != "Remove XXL 2 Enhanced is not available: no copy of the game from before XXL 2 Enhanced was found." {
		t.Fatal(line)
	}
	// It is not taken as a baseline: the fix is in it.
	names, _ := g.apply(everything, false, idle, os.Rename)
	r := g.record()
	if len(names) != 2 || names[0] != cameraName || r == nil || r.Baseline != "" || r.BaselineFile != "" || r.Status != statusInstalled || countPrefix(fileNames(t, filepath.Dir(g.exe)), "baseline-") != 0 {
		t.Fatalf("%v %+v", names, r)
	}
	if wayBack(st, *r, false) != "There is no copy of this game from before XXL 2 Enhanced, so Remove XXL 2 Enhanced is not available." {
		t.Fatal(wayBack(st, *r, false))
	}
	// Afterwards the record names the executable, and still has nothing to offer.
	_, st = g.current()
	if st.rec == nil || st.removable() || st.reason != "no copy of the game from before XXL 2 Enhanced exists for this installation" {
		t.Fatalf("%+v", st)
	}
	if _, _, e = removeAll(g.exe, st, idle, os.Rename); e == nil || !strings.Contains(e.Error(), "there is nothing to go back to") {
		t.Fatal(e)
	}
}

// Something other than the patcher changes the executable after the fix was
// installed. Removal would undo that as well, so it says so first and keeps a
// copy; Apply goes on working, and the record remembers.
func TestChangedBySomethingElse(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	edit := func(b []byte) []byte {
		out := bytes.Clone(b)
		put32(out, aspectStatus(b).Off, 0x40180000) // the published hex edit, done by hand
		return out
	}
	g := newInstall(t, stock, nil)
	g.apply(everything, false, idle, os.Rename)
	patched, _ := g.current()
	edited := edit(patched)
	os.WriteFile(g.exe, edited, 0600)
	_, st := g.current()
	if st.found || !st.removable() || !st.outside || st.caution != cautionOutside || st.rec != nil || st.base != digest(stock) || st.earlier {
		t.Fatalf("%+v", st)
	}
	q := removalQuestion(st, false)
	if !strings.HasPrefix(q, cautionOutside) || !strings.Contains(q, "undoes that change as well") || !strings.Contains(q, "A copy of the executable as it is now will be kept in the XXL2Fix-Backups folder.") || !strings.HasSuffix(q, "Remove XXL 2 Enhanced?") {
		t.Fatal(q)
	}
	if d := describeInstallation(st); !strings.Contains(d, "not a file this patcher wrote") || !strings.Contains(d, "Remove XXL 2 Enhanced asks before undoing that as well.") || !strings.Contains(d, baselineName(digest(stock))+", verified") {
		t.Fatal(d)
	}
	// Removing it: the executable as it was is kept, and the game is as found.
	g.remove(idle, os.Rename)
	in := g.kept()
	if now, _ := g.current(); !bytes.Equal(now, stock) || in["replaced-"+digest(edited)+".exe"] != string(edited) || len(in) != 3 {
		t.Fatal("removal after an outside change: ", len(in))
	}
	if r := g.record(); r.Status != statusRemoved || r.Outside {
		t.Fatalf("%+v", r)
	}

	// The same outside change, and the baseline is no longer the file that was
	// kept: there is nothing to go back to.
	g = newInstall(t, stock, nil)
	g.apply(everything, false, idle, os.Rename)
	patched, _ = g.current()
	os.WriteFile(g.exe, edit(patched), 0600)
	os.WriteFile(filepath.Join(backupDir(g.exe), baselineName(digest(stock))), mock{laa: true}.build(), 0600)
	if _, st = g.current(); st.removable() || st.reason != "no copy of the game from before XXL 2 Enhanced was found" {
		t.Fatalf("an altered baseline was offered after an outside change: %+v", st)
	}
	// Nor is another baseline that happens to be alone in the folder: the record
	// names the one that belongs to this game, and that one is gone.
	stray := mock{laa: true}.build()
	os.Remove(filepath.Join(backupDir(g.exe), baselineName(digest(stock))))
	os.WriteFile(filepath.Join(backupDir(g.exe), baselineName(digest(stray))), stray, 0600)
	if h, _ := lonelyBaseline(backupDir(g.exe)); h != digest(stray) {
		t.Fatal("the test has no stray baseline in it")
	}
	if _, st = g.current(); st.removable() || st.base != "" || st.reason != "no copy of the game from before XXL 2 Enhanced was found" {
		t.Fatalf("a baseline the record does not name was offered: %+v", st)
	}

	// A settings step is still open when something else changes the executable.
	// Apply finishes the step, and the record it writes for that says that the
	// executable is not one the patcher left.
	g = newInstall(t, stock, settingsWith(keyTable{1, 2, 3}, ""))
	if _, note := g.apply(everything, false, idle, failing(settingsFile)); !strings.Contains(note, "as they were") || !g.pending() {
		t.Fatal(note)
	}
	patched, _ = g.current()
	os.WriteFile(g.exe, edit(patched), 0600)
	if _, st = g.current(); !st.outside || st.rec != nil || !g.pending() {
		t.Fatalf("%+v", st)
	}
	if names, note := g.apply(defaultOptions, false, idle, os.Rename); names != nil || !strings.Contains(note, "replaced with the new layout") || g.pending() {
		t.Fatal(names, note)
	}
	if r := g.record(); r == nil || !r.Outside || r.Current != digest(edit(patched)) || r.Baseline != digest(stock) {
		t.Fatalf("%+v", r)
	}
	if _, st = g.current(); st.rec == nil || !st.outside || !strings.HasPrefix(removalQuestion(st, false), cautionOutside) {
		t.Fatalf("the outside change was forgotten when the record was written: %+v", st)
	}

	// Applying instead: nothing of the outside change is lost, and from then on
	// the record says that removal would undo more than the patcher did.
	g = newInstall(t, stock, nil)
	g.apply(everything, false, idle, os.Rename)
	patched, _ = g.current()
	os.WriteFile(g.exe, edit(patched), 0600)
	custom := mouseSettings{0.08, 120, true}
	if names, _ := g.apply(Options{Mouse: custom}, false, idle, os.Rename); len(names) != 1 {
		t.Fatal(names)
	}
	now, st := g.current()
	if u32(now, aspectStatus(now).Off) != 0x40180000 || mouseStatus(now).Cur != custom {
		t.Fatal("Apply did not keep the outside change")
	}
	if r := g.record(); st.rec == nil || !r.Outside || !st.outside || st.caution != cautionOutside || !st.removable() || r.Baseline != digest(stock) {
		t.Fatalf("%+v", st)
	}
	if !strings.HasPrefix(removalQuestion(st, false), cautionOutside) {
		t.Fatal(removalQuestion(st, false))
	}
	g.remove(idle, os.Rename)
	if end, _ := g.current(); !bytes.Equal(end, stock) || g.kept()["replaced-"+digest(now)+".exe"] != string(now) {
		t.Fatal("removal after applying on top of an outside change")
	}
	// A game put back like that is an ordinary new installation again.
	if _, st = g.current(); !st.found || st.outside || removalQuestion(installState{base: "x"}, false) == removalQuestion(installState{base: "x", outside: true, caution: cautionOutside}, false) {
		t.Fatalf("%+v", st)
	}
	if !strings.HasPrefix(removalQuestion(installState{base: "x"}, false), "This will restore the game executable to its state before XXL 2 Enhanced was installed. Pre-existing modifications will be retained. Saved key bindings will be restored where safe. Saved games and backup files will not be deleted.") {
		t.Fatal(removalQuestion(installState{base: "x"}, false))
	}

	// No record, and more than one baseline in the folder: none is chosen.
	g = newInstall(t, stock, nil)
	g.apply(everything, false, idle, os.Rename)
	os.Remove(filepath.Join(backupDir(g.exe), recordName))
	if _, st = g.current(); !st.removable() || st.caution != cautionNoRec {
		t.Fatalf("one baseline and no record: %+v", st)
	}
	other := mock{laa: true}.build()
	os.WriteFile(filepath.Join(backupDir(g.exe), baselineName(digest(other))), other, 0600)
	if _, st = g.current(); st.removable() || st.reason != "no copy of the game from before XXL 2 Enhanced was found" {
		t.Fatalf("two baselines and no record: %+v", st)
	}
	// One that is not what its name says, or has the fix in it, is no baseline.
	os.Remove(filepath.Join(backupDir(g.exe), baselineName(digest(other))))
	os.WriteFile(filepath.Join(backupDir(g.exe), baselineName(digest(stock))), other, 0600)
	if _, st = g.current(); st.removable() {
		t.Fatal("a baseline with other contents was offered")
	}
	os.Remove(filepath.Join(backupDir(g.exe), baselineName(digest(stock))))
	os.WriteFile(filepath.Join(backupDir(g.exe), baselineName(digest(patched))), patched, 0600)
	if _, st = g.current(); st.removable() {
		t.Fatal("a patched executable was offered as the game as found")
	}
}

// A game patched by an earlier version, which kept a backup and a receipt for
// every Apply: in the backup folder (0.1.10, 0.1.11) or beside the executable
// (before). Their receipts lead back to the game as found, however the game got
// to where it is, and removal goes there in one step. Nothing of theirs is
// changed or deleted.
func TestEarlierInstallations(t *testing.T) {
	a, b, c := []byte("original bytes"), []byte("patched bytes"), []byte("patched again")
	step := func(p string, from, to []byte) Receipt {
		t.Helper()
		r, e := earlierApply(p, from, to, []string{"earlier"}, nil, os.Rename)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	for _, beside := range []bool{false, true} {
		dir, p := gameDir(t, a)
		first := step(p, a, b)
		step(p, b, c)
		if beside {
			asBefore(t, p)
		}
		before := fileNames(t, dir)
		st := survey(p, c)
		at := filepath.Join(dir, backupFolder, first.Backup)
		if beside {
			at = filepath.Join(dir, first.Backup)
		}
		if st.found || !st.removable() || st.base != digest(a) || st.baseAt != at || !st.earlier || st.outside || st.rec != nil || st.reason != "" {
			t.Fatalf("beside=%v: %+v", beside, st)
		}
		if d := describeInstallation(st); !strings.Contains(d, "patched by an earlier version") || !strings.Contains(d, "an earlier version's backup, verified") || strings.Contains(d, dir) {
			t.Fatal(d)
		}
		// Looking writes nothing.
		if after := fileNames(t, dir); len(after) != len(before) {
			t.Fatal("looking at the installation changed the folder")
		}
		if e := removeTransaction(p, os.Rename); e != nil || verify(p, digest(a)) != nil {
			t.Fatal(e)
		}
		// The game as found now has its place in the folder, beside the record,
		// and every file of the earlier version is still where it was.
		after := fileNames(t, dir)
		in := folder(t, filepath.Join(dir, backupFolder))
		if len(after) != len(before)+2 || in[baselineName(digest(a))] != string(a) || in[recordName] == "" || countSuffix(after, ".bak") != 2 || countSuffix(after, ".bak.json") != 2 {
			t.Fatalf("beside=%v: %v", beside, after)
		}
		if st = survey(p, a); !st.found || st.removable() {
			t.Fatalf("%+v", st)
		}
	}

	// Install, change a setting, set it back: three Applies of an earlier version
	// that end on the executable of the first. Restore backup went round in
	// circles there. The game as found is still the one no Apply produced.
	dir, p := gameDir(t, a)
	step(p, a, b)
	step(p, b, c)
	step(p, c, b)
	if st := survey(p, b); st.base != digest(a) || !st.removable() {
		t.Fatalf("%+v", st)
	}
	// ... and from the other executable in the circle, after one Restore backup
	// of that version.
	earlierRestore(t, p)
	if now, _ := os.ReadFile(p); !bytes.Equal(now, c) {
		t.Fatal("the earlier Restore backup did not go where it used to")
	}
	if st := survey(p, c); st.base != digest(a) || !st.removable() {
		t.Fatalf("%+v", st)
	}
	if e := removeTransaction(p, os.Rename); e != nil || verify(p, digest(a)) != nil {
		t.Fatal(e)
	}
	if n := countSuffix(fileNames(t, dir), ".bak"); n != 3 {
		t.Fatal("earlier backups left: ", n)
	}

	// This version's first Apply on such a game: the earlier backup of the game
	// as found is copied into the folder as the baseline, and the record names it.
	dir, p = gameDir(t, a)
	step(p, a, b)
	asBefore(t, p)
	// It fails without touching the game: what it brought into the folder goes again.
	if _, e := applyTransaction(p, b, c, []string{"update"}, onGame(func(string, string) error { return errReplace })); !errors.Is(e, errReplace) {
		t.Fatal(e)
	}
	if names := fileNames(t, dir); len(names) != 3 {
		t.Fatal("a failed first Apply of this version left: ", names)
	}
	r, e := applyTransaction(p, b, c, []string{"update"}, os.Rename)
	if e != nil || r.Baseline != digest(a) || r.Current != digest(c) || verify(filepath.Join(dir, backupFolder, r.BaselineFile), digest(a)) != nil {
		t.Fatal(e, r)
	}
	if names := fileNames(t, dir); len(names) != 5 || countSuffix(names, ".bak") != 1 {
		t.Fatal(names)
	}
	if st := survey(p, c); st.rec == nil || st.earlier || st.base != digest(a) {
		t.Fatalf("%+v", st)
	}
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(a)) != nil {
		t.Fatal(e)
	}

	// An earlier version is run again after this one: its receipt leads back to
	// the executable this version left, and the record from there to the game as
	// found. That is this patcher's own doing, and asks no question.
	dir, p = gameDir(t, a)
	if _, e = applyTransaction(p, a, b, []string{"this version"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	step(p, b, c)
	st := survey(p, c)
	if st.base != digest(a) || st.earlier || st.outside || !st.removable() || st.rec != nil || st.baseAt != filepath.Join(dir, backupFolder, baselineName(digest(a))) {
		t.Fatalf("%+v", st)
	}
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(a)) != nil {
		t.Fatal(e)
	}

	// The backup of the game as found has gone, or is no longer that file.
	for label, spoil := range map[string]func(string){
		"removed": func(f string) { os.Remove(f) },
		"altered": func(f string) { os.WriteFile(f, []byte("original bytez"), 0600) },
	} {
		dir, p = gameDir(t, a)
		first := step(p, a, b)
		step(p, b, c)
		spoil(filepath.Join(dir, backupFolder, first.Backup))
		if st = survey(p, c); st.removable() || st.reason != "the backup an earlier version made of the game as it was found is missing or is no longer that file" {
			t.Fatalf("%s: %+v", label, st)
		}
		// Apply still works, and takes nothing for the game as found.
		if r, e = applyTransaction(p, c, []byte("and again"), []string{"update"}, os.Rename); e != nil || r.Baseline != "" {
			t.Fatal(label, e, r)
		}
	}

	// Two different files that each led to this executable: none is chosen.
	dir, p = gameDir(t, a)
	step(p, a, c)
	os.WriteFile(p, []byte("another start"), 0600)
	step(p, []byte("another start"), c)
	if st = survey(p, c); st.removable() || !strings.Contains(st.reason, "more than one earlier backup could be the game as it was found") {
		t.Fatalf("%+v", st)
	}

	// Receipts that are not receipts are passed over.
	dir, p = gameDir(t, a)
	first := step(p, a, b)
	for name, content := range map[string]string{
		exeName + ".xxl2fix-0.bak.json":     "{not json",
		exeName + ".xxl2fix-1.bak.json":     `{"Before":"abc","After":"` + digest(b) + `","Backup":"` + exeName + `.xxl2fix-1.bak"}`,
		exeName + ".xxl2fix-2.bak.json":     `{"Before":"` + digest(c) + `","After":"` + digest(b) + `","Backup":"../elsewhere.bak"}`,
		exeName + ".xxl2fix-3.bak.json":     `{"Before":"` + digest(b) + `","After":"` + digest(b) + `","Backup":"` + exeName + `.xxl2fix-3.bak"}`,
		"something-else.xxl2fix-4.bak.json": `{"Before":"` + digest(c) + `","After":"` + digest(b) + `","Backup":"something-else.xxl2fix-4.bak"}`,
		exeName + ".xxl2fix-5.bak.json":     `{"Before":"` + digest(c) + `","After":"` + digest(b) + `","Backup":"` + exeName + `.xxl2fix-9.bak"}`,
	} {
		os.WriteFile(filepath.Join(dir, backupFolder, name), []byte(content), 0600)
	}
	if rs := earlierReceipts(p); len(rs) != 1 || rs[0].Backup != first.Backup {
		t.Fatal("receipts read: ", len(rs))
	}
	if st = survey(p, b); st.base != digest(a) {
		t.Fatalf("%+v", st)
	}
}

// The oldest backup is not taken for the game as found because it is the
// oldest: one that has the fix in it already was made by a version that kept
// no record of what came before.
func TestEarlierBackupThatIsAlreadyPatched(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	core, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{LAA: true})
	if e != nil {
		t.Fatal(e)
	}
	g := newInstall(t, core, nil)
	g.applyEarlier(everything, false, idle, os.Rename)
	b, st := g.current()
	if st.removable() || st.reason != "the oldest backup an earlier version kept already has this patcher's changes in it, so no copy of the game from before them exists" {
		t.Fatalf("%+v", st)
	}
	if line := removalLine(st); !strings.Contains(line, "Remove XXL 2 Enhanced is not available: the oldest backup") {
		t.Fatal(line)
	}
	// Apply works all the same, and does not take that backup for a baseline.
	if names, _ := g.apply(Options{Mouse: mouseSettings{0.08, 120, true}}, false, idle, os.Rename); len(names) != 1 {
		t.Fatal(names)
	}
	if r := g.record(); r == nil || r.Baseline != "" || countPrefix(fileNames(t, filepath.Dir(g.exe)), "baseline-") != 0 {
		t.Fatalf("%+v", r)
	}
	_ = b
}

// Whole installations made by an earlier version, with saved key bindings.
func TestEarlierInstallationWithBindings(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	for _, beside := range []bool{false, true} {
		// Installed by 0.1.11, which replaced the bindings and kept a copy of the
		// settings file; then the mouse settings changed, in a transaction whose
		// receipt says nothing about the bindings.
		g := newInstall(t, stock, settingsWith(custom, ""))
		g.applyEarlier(everything, false, idle, os.Rename)
		g.applyEarlier(Options{Mouse: mouseSettings{0.08, 120, true}}, false, idle, os.Rename)
		if beside {
			asBefore(t, g.exe)
		}
		_, st := g.current()
		if !st.removable() || !st.earlier || st.base != digest(stock) || st.settings == nil || st.settings.Pending || st.settings.Original != custom || st.settings.Installed != modernOther || g.pending() {
			t.Fatalf("beside=%v: %+v", beside, st)
		}
		by := len(folder(t, filepath.Dir(g.exe)))
		if note := g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
			t.Fatal(beside, note)
		}
		if now, _ := g.current(); !bytes.Equal(now, stock) {
			t.Fatal("executable not put back")
		}
		g.intact()
		// Nothing beside the executable was moved or removed, and the folder has
		// the baseline, the record and the copy of the settings file.
		in := g.kept()
		if len(folder(t, filepath.Dir(g.exe))) != by || in[baselineName(digest(stock))] != string(stock) || in[recordName] == "" || g.copies() != 1 {
			t.Fatalf("beside=%v: %d files in the folder", beside, len(in))
		}
	}

	// As 0.1.9 left it when the settings file could not be written: its files
	// beside the executable, the step open. Apply finishes the step, and the
	// installation is on this version's books from then on.
	g := newInstall(t, stock, settingsWith(custom, ""))
	if _, note := g.applyEarlier(everything, false, idle, failing(settingsFile)); !strings.Contains(note, "as they were") {
		t.Fatal(note)
	}
	asBefore(t, g.exe)
	if !g.pending() {
		t.Fatal("the open step of an earlier version was not found")
	}
	names, note := g.apply(defaultOptions, false, idle, os.Rename)
	r := g.record()
	if len(names) != 0 || !strings.Contains(note, "replaced with the new layout") || !strings.Contains(note, ".bak in the XXL2Fix-Backups folder.") || g.bindings() != modernOther || g.pending() ||
		r == nil || r.Baseline != digest(stock) || r.Status != statusInstalled || r.Settings == nil || r.Settings.Original != custom {
		t.Fatal(names, note)
	}
	// The copy of the settings file is in the folder now, and still beside the
	// executable where the earlier version put it.
	if g.kept()[r.Settings.Backup] != string(settingsWith(custom, "")) || len(folder(t, filepath.Dir(g.exe))) != 4 {
		t.Fatal("the settings copy was not brought into the folder, or something beside the executable was moved")
	}

	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}
	// Applying again is a transaction of this version: everything in the folder.
	g.apply(everything, false, idle, os.Rename)
	if len(folder(t, filepath.Dir(g.exe))) != 4 || g.bindings() != modernOther || g.copies() != 2 {
		t.Fatal(len(g.kept()))
	}
	g.intact()

	// The same with something to install in the same click. The step is finished
	// first, and the Apply that follows knows that it is.
	faster := Options{Mouse: mouseSettings{0.08, 120, true}}
	open := func() *install {
		g := newInstall(t, stock, settingsWith(custom, ""))
		g.applyEarlier(everything, false, idle, failing(settingsFile))
		asBefore(t, g.exe)
		if !g.pending() {
			t.Fatal("the open step of an earlier version was not found")
		}
		return g
	}
	g = open()
	names, note = g.apply(faster, false, idle, os.Rename)
	if r = g.record(); len(names) != 1 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() || r.Settings == nil || r.Settings.Pending || r.Settings.Original != custom {
		t.Fatalf("%v %q %+v", names, note, r.Settings)
	}
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}
	// The step is finished and the executable then cannot be replaced: the
	// error comes with what was done about the bindings.
	g = open()
	b, st := g.current()
	out, names, e := buildReleaseBundle(b, mustAnalyze(t, b), faster)
	if e != nil {
		t.Fatal(e)
	}
	_, note, e = applyAll(g.exe, b, out, names, st, false, idle, onGame(func(string, string) error { return errReplace }))
	if !errors.Is(e, errReplace) || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() {
		t.Fatal(e, note)
	}
	if now, _ := g.current(); !bytes.Equal(now, b) {
		t.Fatal("the executable was replaced")
	}

	// An Apply that does not happen leaves nothing behind: what was brought
	// into the folder for it is taken out again, and the folder with it.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.applyEarlier(everything, false, idle, os.Rename)
	asBefore(t, g.exe)
	b, st = g.current()
	out, names, _ = buildReleaseBundle(b, mustAnalyze(t, b), faster)
	if _, _, e = applyAll(g.exe, b, out, names, st, false, idle, onGame(func(string, string) error { return errReplace })); !errors.Is(e, errReplace) {
		t.Fatal(e)
	}
	if in := g.kept(); in != nil {
		t.Fatalf("an Apply that did not happen left %d file(s) in the folder", len(in))
	}
	// The same when the name its copy of the settings file would get is taken
	// by something else: the copy goes in under the next name, and that is the
	// file that goes again. What was in the way stays. (An independent review of
	// v0.1.16 found that the copy under the next name was left behind.)
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.applyEarlier(everything, false, idle, os.Rename)
	asBefore(t, g.exe)
	b, st = g.current()
	os.MkdirAll(backupDir(g.exe), 0700)
	os.WriteFile(filepath.Join(backupDir(g.exe), st.settings.Backup), []byte("in the way"), 0600)
	out, names, _ = buildReleaseBundle(b, mustAnalyze(t, b), faster)
	if _, _, e = applyAll(g.exe, b, out, names, st, false, idle, onGame(func(string, string) error { return errReplace })); !errors.Is(e, errReplace) {
		t.Fatal(e)
	}
	if in := g.kept(); len(in) != 1 || in[st.settings.Backup] != "in the way" {
		t.Fatalf("an Apply that did not happen left %d file(s) in the folder beside the one that was there", len(in)-1)
	}
	// A copy that was in the folder already, with the very bytes: it is used
	// as it is, and an Apply that does not happen leaves it where it was.
	os.Remove(filepath.Join(backupDir(g.exe), st.settings.Backup))
	os.WriteFile(filepath.Join(backupDir(g.exe), st.settings.Backup), settingsWith(custom, ""), 0600)
	if _, _, e = applyAll(g.exe, b, out, names, st, false, idle, onGame(func(string, string) error { return errReplace })); !errors.Is(e, errReplace) {
		t.Fatal(e)
	}
	if in := g.kept(); len(in) != 1 || in[st.settings.Backup] != string(settingsWith(custom, "")) {
		t.Fatalf("an Apply that did not happen took away a copy it had not made, or left another: %d file(s)", len(in))
	}
	os.WriteFile(filepath.Join(backupDir(g.exe), st.settings.Backup), []byte("in the way"), 0600)
	// And when the Apply does happen, the copy is there under that next name,
	// and the record names it.
	if _, _, e = applyAll(g.exe, b, out, names, st, false, idle, os.Rename); e != nil {
		t.Fatal(e)
	}
	if in, r := g.kept(), g.record(); r == nil || r.Settings == nil || !strings.HasSuffix(r.Settings.Backup, "-2.bak") || in[r.Settings.Backup] != string(settingsWith(custom, "")) || in[st.settings.Backup] != "in the way" {
		t.Fatalf("the copy of the settings file is not in the folder under the next name: %+v", g.record().Settings)
	}

	// The earlier copy of the settings file cannot be brought into the folder
	// (every name it could get is taken by something else). Then nothing is
	// removed: going on would put the executable back and leave the bindings
	// without saying so.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.applyEarlier(everything, false, idle, os.Rename)
	asBefore(t, g.exe)
	b, st = g.current()
	if st.settings == nil || st.settings.Backup == "" {
		t.Fatalf("%+v", st.settings)
	}
	os.MkdirAll(backupDir(g.exe), 0700)
	tag := strings.TrimSuffix(strings.TrimPrefix(st.settings.Backup, settingsFile+".xxl2fix-"), ".bak")
	os.WriteFile(filepath.Join(backupDir(g.exe), st.settings.Backup), []byte("in the way"), 0600)
	for n := 2; n <= 9; n++ {
		os.WriteFile(filepath.Join(backupDir(g.exe), fmt.Sprintf("%s.xxl2fix-%s-%d.bak", settingsFile, tag, n)), []byte("in the way"), 0600)
	}
	if _, _, e = removeAll(g.exe, st, idle, os.Rename); e == nil || !strings.Contains(e.Error(), "could not be brought into the XXL2Fix-Backups folder (the names for it are taken), so nothing was changed") {
		t.Fatal(e)
	}
	if now, _ := g.current(); !bytes.Equal(now, b) || g.bindings() != modernOther {
		t.Fatal("removal went on without the copy of the settings file")
	}
	out, names, _ = buildReleaseBundle(b, mustAnalyze(t, b), faster)
	if _, _, e = applyAll(g.exe, b, out, names, st, false, idle, os.Rename); e == nil || !strings.Contains(e.Error(), "so nothing was changed") {
		t.Fatal(e)
	}
	if now, _ := g.current(); !bytes.Equal(now, b) || g.record() != nil {
		t.Fatal("Apply went on without the copy of the settings file")
	}

	// An earlier receipt whose settings part points somewhere else is used for
	// the executable and not for the settings.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.applyEarlier(everything, false, idle, os.Rename)
	for name, content := range g.kept() {
		if strings.HasSuffix(name, ".bak.json") {
			var m map[string]any
			json.Unmarshal([]byte(content), &m)
			m["Settings"].(map[string]any)["Backup"] = "_Save/Profile.ob"
			b, _ := json.Marshal(m)
			os.WriteFile(filepath.Join(backupDir(g.exe), name), b, 0600)
		}
	}
	if _, st := g.current(); !st.removable() || st.settings != nil {
		t.Fatalf("%+v", st.settings)
	}
	if note = g.remove(idle, os.Rename); note != "" || g.bindings() != modernOther {
		t.Fatal(note)
	}
	g.intact()
	// One that says a step is open and names keys the game does not have: no
	// step is open, and nothing is written to the settings file.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.applyEarlier(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(custom, ""), 0600)
	for name, content := range g.kept() {
		if strings.HasSuffix(name, ".bak.json") {
			var m map[string]any
			json.Unmarshal([]byte(content), &m)
			s := m["Settings"].(map[string]any)
			s["Pending"], s["Backup"], s["Before"] = true, "", ""
			s["Installed"].([]any)[0] = float64(maxSettingsID + 1)
			b, _ := json.Marshal(m)
			os.WriteFile(filepath.Join(backupDir(g.exe), name), b, 0600)
		}
	}
	if _, st := g.current(); !st.removable() || st.settings != nil || g.pending() {
		t.Fatalf("a settings record no version wrote was taken up: %+v", st.settings)
	}
	if names, _ := g.apply(defaultOptions, false, idle, os.Rename); names != nil || g.bindings() != custom {
		t.Fatal("the settings file was written from a record no version wrote")
	}

	// A receipt from v0.1.8, which recorded nothing about the settings: the
	// executable goes back and the bindings are left as they are.
	g = newInstall(t, stock, settingsWith(custom, ""))
	out, names, _ = buildReleaseBundle(stock, mustAnalyze(t, stock), everything)
	old, e := earlierApply(g.exe, stock, out, names, nil, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(backupDir(g.exe), settingsFile+".xxl2fix-"+old.tag()+".bak"), settingsWith(custom, ""), 0600)
	os.WriteFile(g.path, settingsWith(modernOther, ""), 0600)
	if note = g.remove(idle, os.Rename); note != "" || g.bindings() != modernOther {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}
}

// "Already present" is said of a fix that is in the executable and was in the
// game as found. It needs the copy of the game as found; without one, a fix
// that is in the executable is "Installed", which says nothing about who put it there.
func TestAlreadyPresent(t *testing.T) {
	asGame(t)
	// Made by other hands before the patcher ran: the correction of the message
	// pump (the maintainer's experimental script writes the same bytes) and the
	// 4 GB flag.
	manual := mock{pumpFixed: true, laa: true}.build()
	g := newInstall(t, manual, nil)
	rows := func() ([]Fix, []Fix, installState) {
		b, st := g.current()
		fs := releaseFixes(b, mustAnalyze(t, b))
		return fs, rowsAsFound(st, fs), st
	}
	text := func(fs, was []Fix) string {
		var out []string
		for i := range fs {
			out = append(out, rowText(fs, was, i, defaultOptions))
		}
		return strings.Join(out, "; ")
	}
	// As found: what is there was there before the patcher. It is not taken for
	// the patcher's own work either.
	fs, was, st := rows()
	if got := text(fs, was); got != "Ready to install; Already present; Ready to install; Already present; Ready to install; Ready to install; Ready to install" || !st.found || len(ownMarks(manual)) != 0 {
		t.Fatal(got)
	}
	g.apply(everything, false, idle, os.Rename)
	fs, was, st = rows()
	if got := text(fs, was); got != "Installed; Already present; Installed; Already present; Installed; Installed; Installed" || st.found {
		t.Fatal(got)
	}
	if d := diagnostics(manual, fs, was, defaultOptions, false, nil); !strings.Contains(d, pumpName+": Already present") || !strings.Contains(d, "Keyboard input fix: Installed") || !strings.Contains(d, pacingName+": Installed") {
		t.Fatal(d)
	}
	// Something that was in the game as found and is not in the executable now
	// (taken out by hand since) is to be installed like anything else.
	gone := slices.Clone(fs)
	gone[rowLAA].Status = ready
	if got := rowText(gone, was, rowLAA, defaultOptions); got == "Already present" {
		t.Fatal("a fix that is not in the executable reads: ", got)
	}
	// The copy of the game as found is not there to be read: nothing is claimed.
	os.Remove(st.baseAt)
	delete(baseRows, st.base)
	fs, was, _ = rows()
	if got := text(fs, was); was != nil || got != "Installed; Installed; Installed; Installed; Installed; Installed; Installed" {
		t.Fatal(got)
	}
	// What the patcher does not own it does not remove.
	os.WriteFile(st.baseAt, manual, 0600)
	g.remove(idle, os.Rename)
	if now, _ := g.current(); !bytes.Equal(now, manual) {
		t.Fatal("removal took out what was there before")
	}
	fs, was, _ = rows()
	if got := text(fs, was); got != "Ready to install; Already present; Ready to install; Already present; Ready to install; Ready to install; Ready to install" {
		t.Fatal(got)
	}
}

// The low frame rate workaround in a game as found, made by hand or by an
// earlier tool. The engine timing fix replaces it in the game, and says so
// before and after; the copy of the game as found keeps it, so that removal
// gives the game back with it, and that is said as well.
func TestWorkaroundAsFound(t *testing.T) {
	asGame(t)
	manual := mock{perfPatched: true}.build()
	g := newInstall(t, manual, nil)
	b, st := g.current()
	fs := releaseFixes(b, mustAnalyze(t, b))
	was := rowsAsFound(st, fs)
	if rowText(fs, was, rowPacing, defaultOptions) != "Update ready" || !hadWorkaround(fs) || !hadWorkaround(was) || len(ownMarks(manual)) != 0 {
		t.Fatal(rowText(fs, was, rowPacing, defaultOptions))
	}
	if s := summary(fs, aspectStatus(b), mouseStatus(b), st, Options{}, false, savedNone); s != "Ready to install: Keyboard input fix, "+pumpName+". Ready to update: "+pacingName+". "+workaroundPlan+" A copy of the game as found is kept in XXL2Fix-Backups first." {
		t.Fatal(s)
	}
	names, _ := g.apply(Options{}, false, idle, os.Rename)
	if len(names) != 3 || names[2] != pacingReplaces {
		t.Fatal(names)
	}
	// In the game: the request is in, the routine is as shipped, and nothing of
	// the workaround's signature is left. In the folder: the game as found.
	now, after := g.current()
	p, _ := parsePE(now)
	if state, _, _ := p.threadEntry(); state != threadsOriginal || bytes.Contains(now, perfNew) || !bytes.Equal(now[mockOff(mPerf):mockOff(mPerf)+14], perfOld) {
		t.Fatal("the workaround is still in the game")
	}
	fs = releaseFixes(now, mustAnalyze(t, now))
	was = rowsAsFound(after, fs)
	if rowText(fs, was, rowPacing, Options{}) != "Installed" || hadWorkaround(fs) || !hadWorkaround(was) || g.kept()[baselineName(digest(manual))] != string(manual) {
		t.Fatal(rowText(fs, was, rowPacing, Options{}))
	}
	// What is said about the way back, after Apply and before removal.
	r := g.record()
	if w := wayBack(st, *r, hadWorkaround(was)); !strings.HasSuffix(w, "Remove XXL 2 Enhanced puts it back. "+workaroundBack) {
		t.Fatal(w)
	}
	if w := wayBack(after, *r, true); w != "Remove XXL 2 Enhanced puts the game back as it was found. "+workaroundBack {
		t.Fatal(w)
	}
	if q := removalQuestion(after, true); !strings.Contains(q, "Pre-existing modifications will be retained.") || !strings.Contains(q, workaroundBack) || strings.Contains(removalQuestion(after, false), "workaround") {
		t.Fatal(q)
	}
	if q := removalQuestion(installState{unfinished: true}, true); strings.Contains(q, "workaround") {
		t.Fatal("said again while only the bindings are outstanding: ", q)
	}
	// A second Apply has nothing to do, and does not put the workaround back.
	if names, _ := g.apply(Options{}, false, idle, os.Rename); len(names) != 0 {
		t.Fatal(names)
	}
	// Removal: the game as found, workaround and all.
	g.remove(idle, os.Rename)
	if back, _ := g.current(); !bytes.Equal(back, manual) {
		t.Fatal("the game as found was not put back")
	}
	// A game that an earlier version of XXL 2 Enhanced gave the workaround,
	// over a game found without it: the copy as found has none, and removal
	// says nothing about one.
	stock := mock{}.build()
	g = newInstall(t, stock, nil)
	g.apply(Options{}, false, idle, os.Rename)
	b, st = g.current()
	earlier := withWorkaround(t, b) // as 0.1.13 would have left it, but for the request
	os.WriteFile(g.exe, earlier, 0600)
	b, st = g.current()
	fs = releaseFixes(b, mustAnalyze(t, b))
	if was = rowsAsFound(st, fs); !hadWorkaround(fs) || hadWorkaround(was) || rowText(fs, was, rowPacing, Options{}) != "Update ready" {
		t.Fatal("an installation with the workaround over a clean game as found: ", rowText(fs, was, rowPacing, Options{}))
	}
}

// The Details text about the way back, and what the message after Apply says.
func TestDescribeInstallation(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	g := newInstall(t, stock, nil)
	_, st := g.current()
	if d := describeInstallation(st); d != "Installation: the executable is as it was found. Nothing of XXL 2 Enhanced is in it." {
		t.Fatal(d)
	}
	g.apply(everything, false, idle, os.Rename)
	_, after := g.current()
	r := g.record()
	if w := wayBack(st, *r, false); w != "The game as it was found is kept in the XXL2Fix-Backups folder (the file whose name begins baseline-"+digest(stock)[:8]+"). Remove XXL 2 Enhanced puts it back." {
		t.Fatal(w)
	}
	if w := wayBack(after, *r, false); w != "Remove XXL 2 Enhanced puts the game back as it was found." {
		t.Fatal(w)
	}
	d := describeInstallation(after)
	if !strings.Contains(d, "left like this by this patcher (record written by "+version+", installed)") || !strings.Contains(d, "Only this patcher writes: keyboard import redirect, modifier-key correction, timer request, added sections, modern default-control tables.") ||
		!strings.Contains(d, "Game as found: "+baselineName(digest(stock))+", verified.") || strings.Contains(d, filepath.Dir(g.exe)) {
		t.Fatal(d)
	}
	os.Remove(after.baseAt)
	_, gone := g.current()
	if d = describeInstallation(gone); !strings.Contains(d, "Game as found: not available: the copy of the game as found ("+baselineName(digest(stock))[:17]+"...) is missing from the XXL2Fix-Backups folder") {
		t.Fatal(d)
	}
	if d = describeInstallation(installState{found: true, unfinished: true}); !strings.Contains(d, "removal has still to put the saved key bindings back") {
		t.Fatal(d)
	}
}

// Between looking at an installation and writing to it, anything may change:
// the executable, the baseline, the record. Each is looked at again at the last
// moment, and a change means nothing is done.
func TestNothingIsDoneWhenTheGroundHasMoved(t *testing.T) {
	old, new, newer := []byte("original bytes"), []byte("patched bytes"), []byte("patched again")
	patched := func() (string, string) {
		t.Helper()
		dir, p := gameDir(t, old)
		if _, e := applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
			t.Fatal(e)
		}
		return dir, p
	}
	// whileRecording makes a replacement that does something else first when the
	// record is being replaced: the moment between the record and the executable.
	whileRecording := func(f func()) func(string, string) error {
		return func(src, dst string) error {
			if filepath.Base(dst) == recordName {
				f()
			}
			return os.Rename(src, dst)
		}
	}

	// Apply: nothing to change.
	dir, p := patched()
	if _, e := applyTransaction(p, new, new, nil, os.Rename); e == nil || e.Error() != "no changes" {
		t.Fatal(e)
	}
	// Apply: the executable is not the one that was analysed.
	st := survey(p, new)
	os.WriteFile(p, []byte("updated by the store"), 0600)
	if _, e := installFix(p, new, newer, []string{"more"}, nil, st, os.Rename); e == nil || len(folder(t, filepath.Join(dir, backupFolder))) != 2 {
		t.Fatal("an executable that had changed was replaced: ", e)
	}
	if b, _ := os.ReadFile(p); string(b) != "updated by the store" {
		t.Fatal("an executable that had changed was replaced")
	}
	// Apply: it changes after the record was written. The record goes back to
	// what it was and the copy made for the change is taken away again.
	dir, p = patched()
	before := folder(t, filepath.Join(dir, backupFolder))
	_, e := applyTransaction(p, new, newer, []string{"more"}, whileRecording(func() { os.WriteFile(p, []byte("updated by the store"), 0600) }))
	after := folder(t, filepath.Join(dir, backupFolder))
	if e == nil || !strings.Contains(e.Error(), "changed before it could be replaced; nothing was changed") || len(after) != 2 || after[recordName] != before[recordName] {
		t.Fatal(e, len(after))
	}
	if b, _ := os.ReadFile(p); string(b) != "updated by the store" {
		t.Fatal("an executable that changed at the last moment was replaced")
	}
	// Apply: something has the name the copy for this change would get, and is
	// not that copy. It is not overwritten, and nothing is changed.
	dir, p = patched()
	inTheWay := filepath.Join(dir, backupFolder, "transaction-"+digest(new)+".exe")
	os.WriteFile(inTheWay, []byte("something else"), 0600)
	if _, e = applyTransaction(p, new, newer, []string{"more"}, os.Rename); e == nil || !strings.Contains(e.Error(), "never overwrites it") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(inTheWay); string(b) != "something else" {
		t.Fatal("a file in the way was overwritten")
	}
	// ... while one that is that copy, left by an attempt that went wrong, is used.
	os.WriteFile(inTheWay, new, 0600)
	if _, e = applyTransaction(p, new, newer, []string{"more"}, os.Rename); e != nil || verify(p, digest(newer)) != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(inTheWay); !os.IsNotExist(e) {
		t.Fatal("the copy for a change that went through was kept")
	}
	// Apply: the record cannot be read (here: a folder has its name).
	dir, p = patched()
	os.Remove(filepath.Join(dir, backupFolder, recordName))
	os.Mkdir(filepath.Join(dir, backupFolder, recordName), 0700)
	if _, e = installFix(p, new, newer, []string{"more"}, nil, survey(p, new), os.Rename); e == nil || !strings.Contains(e.Error(), "installation record could not be read, so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}

	// Removal: the baseline changes after the window looked.
	dir, p = patched()
	st = survey(p, new)
	os.WriteFile(st.baseAt, []byte("original bytez"), 0600)
	if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "the copy of the game as it was found is missing or has changed, so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	// Removal: the executable is no longer the one that was looked at. Nothing
	// is written at all.
	dir, p = patched()
	st = survey(p, new)
	before = folder(t, filepath.Join(dir, backupFolder))
	os.WriteFile(p, []byte("updated by the store"), 0600)
	if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "changed while this was being prepared; nothing was changed") {
		t.Fatal(e)
	}
	if after = folder(t, filepath.Join(dir, backupFolder)); len(after) != 2 || after[recordName] != before[recordName] {
		t.Fatal("a removal that did not begin wrote to the folder")
	}
	// Removal: the executable changes after the record was written.
	dir, p = patched()
	_, e = removeFix(p, survey(p, new), whileRecording(func() { os.WriteFile(p, []byte("updated by the store"), 0600) }))
	if e == nil || !strings.Contains(e.Error(), "changed before it could be replaced; nothing was changed") {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(p); string(b) != "updated by the store" {
		t.Fatal("an executable that changed at the last moment was replaced")
	}
	// Removal after an outside change: the copy of the present executable cannot
	// be kept, so nothing is removed.
	dir, p = patched()
	st = survey(p, new)
	st.outside, st.caution = true, cautionOutside
	os.WriteFile(filepath.Join(dir, backupFolder, "replaced-"+digest(new)+".exe"), []byte("something else"), 0600)
	if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "a copy of the present executable could not be kept, so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	// An earlier version's backup changes between looking and writing.
	dir, p = gameDir(t, old)
	r, e := earlierApply(p, old, new, []string{"earlier"}, nil, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	st = survey(p, new)
	os.WriteFile(filepath.Join(dir, backupFolder, r.Backup), []byte("original bytez"), 0600)
	if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "the earlier backup of the game as it was found is missing or has changed, so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	if _, e = installFix(p, new, newer, []string{"more"}, nil, st, os.Rename); e == nil || !strings.Contains(e.Error(), "so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
}

// Whole clicks that have nothing to do, are not allowed to do it, or cannot
// finish their book-keeping.
func TestClicksThatDoNotGoThrough(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	g := newInstall(t, stock, settingsWith(custom, ""))
	b, st := g.current()
	out, names, _ := buildReleaseBundle(b, mustAnalyze(t, b), everything)
	// The game is running: nothing is applied.
	if _, _, e := applyAll(g.exe, b, out, names, st, false, running, os.Rename); e == nil || g.kept() != nil {
		t.Fatal("applied while the game was running")
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("applied while the game was running")
	}
	// Nothing to install and no step open: nothing happens.
	if r, note, e := applyAll(g.exe, b, b, nil, st, false, idle, os.Rename); e != nil || note != "" || r.Schema != 0 || g.kept() != nil {
		t.Fatal(note, e)
	}
	g.apply(everything, false, idle, os.Rename)
	b, st = g.current()
	if r, note, e := applyAll(g.exe, b, b, nil, st, false, idle, os.Rename); e != nil || note != "" || r.Current != digest(b) {
		t.Fatal(note, e)
	}
	// Removal replaces the record three times: when it begins (1), before the
	// settings file is touched (2), and when it is over (3). If the second
	// fails, the executable is back and the settings file has not been touched:
	// the record must name the copy to fall back on before anything is swapped.
	note, done := g.removing(idle, recordFrom(2, func(string, string) error { return errors.New("disk full") }))
	if now, _ := g.current(); done || !bytes.Equal(now, stock) || g.bindings() != modernOther ||
		!strings.Contains(note, "have not been put back yet because the installation record could not be updated (disk full)") {
		t.Fatal(note, done)
	}
	if _, st = g.current(); !st.unfinished || st.settings == nil || st.settings.Removing != "" {
		t.Fatal("removal that stopped before the settings is not on offer again")
	}
	// Installed again from there, to go through the rest.
	g.apply(everything, false, idle, os.Rename)
	if g.bindings() != modernOther || g.pending() || g.record().Settings.Original != custom {
		t.Fatal("installing again after a removal that stopped")
	}
	// Removal goes through, but the record cannot be brought up to date at the
	// end: the executable and the bindings are back, it is said that the record
	// is not, and the next click finds the rest done.
	note, done = g.removing(idle, recordFrom(3, func(string, string) error { return errors.New("disk full") }))
	if now, _ := g.current(); done || !bytes.Equal(now, stock) || g.bindings() != custom || !strings.Contains(note, "put back as they were") || !strings.Contains(note, "The installation record could not be updated (disk full), so the patcher will offer to finish removal once more") {
		t.Fatal(note, done)
	}
	if _, st = g.current(); !st.unfinished {
		t.Fatal("removal whose record was not finished is not on offer again")
	}
	if note = g.remove(idle, os.Rename); note != "" || g.record().Status != statusRemoved {
		t.Fatal(note)
	}
}

// What earlier transactions recorded about the saved key bindings, gathered
// for the record this version keeps.
func TestBindingsOfEarlierTransactions(t *testing.T) {
	dir := t.TempDir()
	custom := stockOther
	custom[12] = 0x02
	old := settingsWith(custom, "")
	name, created, e := backupSettings(dir, "20260101T000000.000000000Z", old)
	if e != nil || !created {
		t.Fatal(e, created)
	}
	// Asked again for the same bytes it uses the copy that is there, and says
	// that it made nothing; for other bytes it takes the next name, and says
	// that it made that.
	if again, made, e := backupSettings(dir, "20260101T000000.000000000Z", old); e != nil || made || again != name {
		t.Fatal(again, made, e)
	}
	if next, made, e := backupSettings(dir, "20260101T000000.000000000Z", settingsWith(custom, "something else")); e != nil || !made || next == name || !strings.HasSuffix(next, "-2.bak") {
		t.Fatal(next, made, e)
	}
	os.Remove(filepath.Join(dir, settingsFile+".xxl2fix-20260101T000000.000000000Z-2.bak"))
	done := &SettingsRecord{Installed: modernOther, Backup: name, Before: digest(old), Original: custom}
	open := &SettingsRecord{Pending: true, Installed: modernOther}
	first := link{"a", "b", "", done, dir, timeAt(1)}
	later := link{"b", "c", "", nil, dir, timeAt(2)}
	// The transaction that replaced the bindings, found from a later executable.
	if s, at := bindingsOf("c", []link{later, first}); s == nil || s.Pending || s.Original != custom || s.Backup != name || at != dir {
		t.Fatalf("%+v", s)
	}
	// A step open on this executable, with nothing copied yet, takes the copy an
	// earlier transaction made.
	pending := link{"b", "c", "", open, "elsewhere", timeAt(3)}
	if s, at := bindingsOf("c", []link{pending, first}); s == nil || !s.Pending || s.Original != custom || s.Backup != name || at != dir {
		t.Fatalf("%+v", s)
	}
	// One that has a copy of its own keeps it.
	own := *done
	own.Pending = true
	if s, at := bindingsOf("c", []link{{"b", "c", "", &own, dir, timeAt(3)}}); s == nil || !s.Pending || s.Backup != name || at != dir {
		t.Fatalf("%+v", s)
	}
	// The copy made by a transaction whose step was still open when the next
	// one came: found, and the step is not this executable's.
	if s, _ := bindingsOf("c", []link{{"a", "b", "", &own, dir, timeAt(1)}, later}); s == nil || s.Pending || s.Original != custom {
		t.Fatalf("%+v", s)
	}
	// A step open on another executable is not this one's.
	if s, _ := bindingsOf("c", []link{{"a", "b", "", open, dir, timeAt(1)}, later}); s != nil {
		t.Fatalf("%+v", s)
	}
	// A copy that is no longer the file that was kept counts for nothing.
	os.WriteFile(filepath.Join(dir, name), []byte("something else"), 0600)
	if s, _ := bindingsOf("c", []link{later, first}); s != nil {
		t.Fatalf("%+v", s)
	}
	// Of two transactions that replaced bindings, the first is the one that saw
	// them as they were before the fix.
	os.WriteFile(filepath.Join(dir, name), old, 0600)
	second, _, _ := backupSettings(dir, "20260102T000000.000000000Z", settingsWith(stockFrench, ""))
	again := &SettingsRecord{Installed: modernOther, Backup: second, Before: digest(settingsWith(stockFrench, "")), Original: stockFrench}
	if s, _ := bindingsOf("c", []link{{"b", "c", "", again, dir, timeAt(5)}, first}); s == nil || s.Original != custom {
		t.Fatalf("%+v", s)
	}
}

// Whatever is in the folder under the names the patcher reads, looking at an
// installation must not panic and must write nothing; a way back that is
// offered is a file in the folder whose contents have been checked; and a
// settings record that comes out of it is one the patcher could have written.
func FuzzRecord(f *testing.F) {
	exe, base := []byte("patched bytes"), []byte("original bytes")
	good, _ := json.Marshal(Record{Schema: recordSchema, Version: version, Baseline: digest(base), BaselineFile: baselineName(digest(base)), Current: digest(exe), Status: statusInstalled, Time: timeAt(1)})
	earlier := `{"Before":"` + digest(base) + `","After":"` + digest(exe) + `","Backup":"` + exeName + `.xxl2fix-1.bak"}`
	f.Add(good, []byte(earlier))
	f.Add([]byte("{"), []byte("[]"))
	f.Add([]byte(`{"Schema":1,"Current":"`+digest(exe)+`","Status":"removing","Baseline":"`+digest(base)+`","BaselineFile":"..\\x"}`), []byte(`{"Before":"x","After":"y","Backup":"../../x"}`))
	f.Add([]byte(`{"Schema":1,"Current":"`+digest(exe)+`","Status":"installed","Settings":{"Pending":true,"Installed":[99999],"Backup":"../Profile.ob","Before":"x"}}`),
		[]byte(earlier[:len(earlier)-1]+`,"Settings":{"Pending":true,"Backup":"`+settingsFile+`.xxl2fix-1.bak","Before":"`+digest(base)+`"}}`))
	f.Fuzz(func(t *testing.T, record, receipt []byte) {
		dir, p := gameDir(t, exe)
		keep := filepath.Join(dir, backupFolder)
		os.MkdirAll(keep, 0700)
		for name, content := range map[string][]byte{
			recordName:                      record,
			exeName + ".xxl2fix-1.bak.json": receipt,
			exeName + ".xxl2fix-1.bak":      base,
			baselineName(digest(base)):      base,
			settingsFile + ".xxl2fix-1.bak": base,
		} {
			if e := os.WriteFile(filepath.Join(keep, name), content, 0600); e != nil {
				t.Fatal(e)
			}
		}
		before, names := folder(t, keep), fileNames(t, dir)
		st := survey(p, exe)
		if !maps.Equal(before, folder(t, keep)) || !slices.Equal(names, fileNames(t, dir)) {
			t.Fatal("looking at the installation wrote something")
		}
		if st.base != "" && (st.base != digest(base) || filepath.Dir(st.baseAt) != keep || verify(st.baseAt, st.base) != nil) {
			t.Fatalf("a way back that is not the checked copy in the folder: %s at %s", st.base, st.baseAt)
		}
		if st.removable() && st.base == "" && !st.unfinished {
			t.Fatalf("removal offered with nothing to go back to: %+v", st)
		}
		if st.settings != nil && (!st.settings.valid() || st.settingsDir != keep) {
			t.Fatalf("a settings record the patcher could not have written: %+v in %s", st.settings, st.settingsDir)
		}
	})
}
