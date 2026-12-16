package main

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run whole clicks on Apply and Remove XXL 2 Enhanced, as the window
// does them, on the synthetic image with a save folder beside it.

type install struct {
	t         *testing.T
	exe, path string // the executable and its settings file
}

func newInstall(t *testing.T, image, settings []byte) *install {
	t.Helper()
	exe, path := gameWithSettings(t, settings)
	if e := os.WriteFile(exe, image, 0600); e != nil {
		t.Fatal(e)
	}
	return &install{t, exe, path}
}

func idle() error { return nil }
func running() error {
	return errors.New("Close the game and stop debugging it before making changes.")
}

// current is what the window knows after looking at the installation: the image
// and where the installation stands.
func (g *install) current() ([]byte, installState) {
	g.t.Helper()
	b, e := os.ReadFile(g.exe)
	if e != nil {
		g.t.Fatal(e)
	}
	return b, survey(g.exe, b)
}

// record is the installation record on disk, or nil.
func (g *install) record() *Record { return readRecord(backupDir(g.exe)) }

func (g *install) pending() bool {
	b, st := g.current()
	return openStep(st, b)
}

// apply is one click on Apply with the given selection.
func (g *install) apply(o Options, french bool, guard func() error, replace func(string, string) error) ([]string, string) {
	g.t.Helper()
	b, st := g.current()
	out, names, e := buildReleaseBundle(b, mustAnalyze(g.t, b), o)
	if e != nil {
		g.t.Fatal(e)
	}
	if len(names) == 0 && !openStep(st, b) {
		return nil, "" // the button is disabled
	}
	_, note, e := applyAll(g.exe, b, out, names, st, french, guard, replace)
	if e != nil {
		g.t.Fatal(e)
	}
	return names, note
}

// applyEarlier is one click on Apply in version 0.1.11.
func (g *install) applyEarlier(o Options, french bool, guard func() error, replace func(string, string) error) ([]string, string) {
	g.t.Helper()
	b, e := os.ReadFile(g.exe)
	if e != nil {
		g.t.Fatal(e)
	}
	var cur *Receipt
	if r, e := earlierFind(g.exe, digest(b)); e == nil {
		cur = &r
	}
	out, names, e := buildReleaseBundle(b, mustAnalyze(g.t, b), o)
	if e != nil {
		g.t.Fatal(e)
	}
	_, note, e := earlierApplyAll(g.exe, b, out, names, cur, french, guard, replace)
	if e != nil {
		g.t.Fatal(e)
	}
	return names, note
}

// remove is one click on Remove XXL 2 Enhanced that is expected to finish.
func (g *install) remove(guard func() error, replace func(string, string) error) string {
	g.t.Helper()
	note, done := g.removing(guard, replace)
	if !done {
		g.t.Fatal("removal not finished: ", note)
	}
	return note
}

// removing is one click on Remove XXL 2 Enhanced, finished or not.
func (g *install) removing(guard func() error, replace func(string, string) error) (string, bool) {
	g.t.Helper()
	_, st := g.current()
	if !st.removable() {
		g.t.Fatal("nothing to remove: ", st.reason)
	}
	note, done, e := removeAll(g.exe, st, guard, replace)
	if e != nil {
		g.t.Fatal(e)
	}
	return note, done
}

func (g *install) bindings() keyTable {
	g.t.Helper()
	b, e := os.ReadFile(g.path)
	if e != nil {
		g.t.Fatal(e)
	}
	k, _, e := parseSettings(b)
	if e != nil {
		g.t.Fatal(e)
	}
	return k
}

// intact checks what must hold after every step: the profile untouched and
// nothing of the patcher's left in the save folder.
func (g *install) intact() {
	g.t.Helper()
	for n, content := range folder(g.t, filepath.Dir(g.path)) {
		if n == "Profile.ob" && content != "progress" || n != "Profile.ob" && n != settingsFile {
			g.t.Fatal("save folder: ", n)
		}
	}
}

// kept is the contents of the backup folder; nothing at all when there is none.
func (g *install) kept() map[string]string {
	if _, e := os.Stat(backupDir(g.exe)); os.IsNotExist(e) {
		return nil
	}
	return folder(g.t, backupDir(g.exe))
}

// copies counts the settings copies in the backup folder.
func (g *install) copies() int {
	n := 0
	for name := range g.kept() {
		if strings.HasPrefix(name, settingsFile+".xxl2fix-") {
			n++
		}
	}
	return n
}

// failing makes a replacement fail for one file and work for the others.
func failing(name string) func(string, string) error {
	return func(src, dst string) error {
		if filepath.Base(dst) == name {
			return errors.New("file in use")
		}
		return os.Rename(src, dst)
	}
}

func modernTables(b []byte) bool {
	return bytes.Equal(b[mockOff(mKeys):mockOff(mKeys)+56], wantKeys) && bytes.Equal(b[mockOff(mKeysFR):mockOff(mKeysFR)+56], wantKeysFR)
}

// The policy: bindings saved before the default controls are replaced when
// those are installed, whatever they were, and at no other time.
func TestApplyReplacesBindingsOnce(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	for label, was := range map[string]keyTable{"the game's defaults": stockOther, "customised": custom} {
		g := newInstall(t, stock, settingsWith(was, ""))
		names, note := g.apply(everything, false, idle, os.Rename)
		b, _ := g.current()
		r := g.record()
		if len(names) != 7 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || !modernTables(b) || g.pending() || g.copies() != 1 ||
			r == nil || r.Settings == nil || r.Settings.Original != was || r.Settings.Installed != modernOther || r.Settings.Backup != settingsFile+".xxl2fix-"+r.tag()+".bak" {
			t.Fatalf("%s: %v %s", label, names, note)
		}
		g.intact()
		// Nothing is left to do, and nothing happens to the bindings again.
		if names, _ = g.apply(everything, false, idle, os.Rename); names != nil {
			t.Fatal("a second Apply found something to do: ", names)
		}
	}

	// A French keyboard gets the French layout, in the tables and in the settings.
	g := newInstall(t, stock, settingsWith(stockFrench, ""))
	if _, note := g.apply(everything, true, idle, os.Rename); g.bindings() != modernFrench || !strings.Contains(note, "replaced") {
		t.Fatal(note)
	}

	// An installation patched by an earlier version, without the default
	// controls: adding them replaces the bindings.
	four, _, e := buildReleaseBundle(stock, mustAnalyze(t, stock), fullBundle)
	if e != nil {
		t.Fatal(e)
	}
	g = newInstall(t, four, settingsWith(custom, ""))
	if names, note := g.apply(defaultOptions, false, idle, os.Rename); len(names) != 2 || names[0] != cameraName || names[1] != controlsName || g.bindings() != modernOther || !strings.Contains(note, "replaced") {
		t.Fatal(names, note)
	}
	g.intact()

	// The saved bindings already are the layout: nothing is written and no copy made.
	g = newInstall(t, four, settingsWith(modernOther, ""))
	before, _ := os.ReadFile(g.path)
	_, note := g.apply(defaultOptions, false, idle, os.Rename)
	after, _ := os.ReadFile(g.path)
	if r := g.record(); !strings.Contains(note, "already use the new layout") || !bytes.Equal(before, after) || g.copies() != 0 || r.Settings == nil || r.Settings.Pending || r.Settings.Backup != "" {
		t.Fatal(note)
	}

	// No settings yet: none are made, and the game will write its own.
	g = newInstall(t, stock, nil)
	if _, note := g.apply(everything, false, idle, os.Rename); !strings.Contains(note, "No saved settings were found") || g.pending() || len(folder(t, filepath.Dir(g.path))) != 1 {
		t.Fatal(note)
	}
	g.intact()

	// A settings file of another version is left alone, and that is the end of it.
	other := settingsWith(custom, "")
	other[0x2d] = 5
	g = newInstall(t, stock, other)
	if _, note := g.apply(everything, false, idle, os.Rename); !strings.Contains(note, "left alone") || g.pending() || folder(t, filepath.Dir(g.path))[settingsFile] != string(other) || g.copies() != 0 {
		t.Fatal(note)
	}
}

// An executable that already has the modern tables keeps whatever bindings are
// saved, through any other change made to it.
func TestApplyLeavesBindingsAloneOtherwise(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	mine := modernOther
	mine[4], mine[5] = 0x06, 0x07
	// Installed without the 4 GB flag, then customised in the game.
	g := newInstall(t, stock, settingsWith(stockOther, ""))
	g.apply(defaultOptions, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(mine, "changed in the game"), 0600)
	// Later: the 4 GB flag, then an aspect ratio, each on its own. The record goes
	// on saying what the bindings were before the fix, and asks for nothing.
	for _, o := range []Options{{LAA: true, Native: true, Controls: true}, {Aspect: float32(64) / 27}} {
		names, note := g.apply(o, false, idle, os.Rename)
		if r := g.record(); len(names) != 1 || note != "" || g.bindings() != mine || g.copies() != 1 || r.Settings == nil || r.Settings.Pending || r.Settings.Original != stockOther {
			t.Fatal(names, note)
		}
		g.intact()
	}
	// The same with nothing at all in the folder, as after a tidy-up: the tables
	// say the default controls are installed, and that is all that is asked.
	all, _, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{Native: true, Controls: true})
	g = newInstall(t, all, settingsWith(mine, ""))
	if names, note := g.apply(Options{LAA: true}, false, idle, os.Rename); len(names) != 1 || note != "" || g.bindings() != mine || g.copies() != 0 {
		t.Fatal(names, note)
	}
	// Edits made by hand before the patcher ever ran: an aspect ratio of the
	// player's own is kept. The low frame rate workaround is replaced in the
	// game by the engine timing fix, which the list of what was done says, and
	// stays in the copy of the game as found.
	manual := mock{perfPatched: true}.build()
	own := float32(2.37)
	put32(manual, mockOff(mAspect)+6, math.Float32bits(own))
	g = newInstall(t, manual, settingsWith(stockOther, ""))
	names, _ := g.apply(defaultOptions, false, idle, os.Rename)
	b, _ := g.current()
	if !slices.Contains(names, pacingReplaces) || slices.Contains(names, pacingName) || u32(b, mockOff(mAspect)+6) != math.Float32bits(own) || !bytes.Equal(b[mockOff(mPerf):mockOff(mPerf)+14], perfOld) || g.bindings() != modernOther {
		t.Fatal(names)
	}
	if kept := g.kept()[baselineName(digest(manual))]; kept != string(manual) {
		t.Fatal("the copy of the game as found is not the game as found")
	}
	// ... and removing XXL 2 Enhanced gives back that very file, edits and all.
	g.remove(idle, os.Rename)
	if now, _ := g.current(); !bytes.Equal(now, manual) || g.bindings() != stockOther {
		t.Fatal("the game as found, with what was in it before, was not put back")
	}
}

// The executable is patched and the settings step fails: the step stays open,
// the window says so, and Apply finishes it later with nothing else to install.
func TestFailedSettingsStepCanBeRetried(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	g := newInstall(t, stock, settingsWith(custom, ""))
	names, note := g.apply(everything, false, idle, failing(settingsFile))
	b, st := g.current()
	r := g.record()
	if len(names) != 7 || !modernTables(b) || !strings.Contains(note, "could not be changed and are as they were (file in use). Click Apply to try again") ||
		g.bindings() != custom || !g.pending() || r.Settings.Backup == "" {
		t.Fatal(names, note)
	}
	g.intact()
	// What the window shows: everything installed, and the open step.
	fs := releaseFixes(b, mustAnalyze(t, b))
	line := statusLine(summary(fs, aspectStatus(b), mouseStatus(b), st, defaultOptions, true, savedOther), removalLine(st))
	if word, _, _ := modernRow(fs, defaultOptions, true); !releaseInstalled(fs) || planCount(fs, defaultOptions) != 0 || word != "Setup incomplete" ||
		line != "Setup incomplete. Apply to retry updating saved key bindings." || !canApply(fs, aspectStatus(b), mouseStatus(b), defaultOptions, true) {
		t.Fatal(word, line)
	}
	// It fails again: still open, still one copy.
	if _, note = g.apply(defaultOptions, false, idle, failing(settingsFile)); !g.pending() || g.copies() != 1 || !strings.Contains(note, "as they were") {
		t.Fatal(note)
	}
	// Then it works. Nothing but the settings step is done.
	names, note = g.apply(defaultOptions, false, idle, os.Rename)
	after, _ := g.current()
	r2 := g.record()
	if len(names) != 0 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() || g.copies() != 1 || !bytes.Equal(after, b) ||
		r2.Baseline != r.Baseline || r2.Current != digest(b) || r2.Settings.Original != custom {
		t.Fatal(names, note)
	}
	g.intact()
	if names, _ = g.apply(defaultOptions, false, idle, os.Rename); names != nil {
		t.Fatal("offered again after it was done")
	}
	// Remove XXL 2 Enhanced then undoes both halves.
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}
}

// recordFrom makes a replacement that does as told for the installation record
// from its n-th replacement on, and works for everything else. A first
// installation replaces the record three times in one click on Apply: once the
// new executable is verified (1), before the settings file is touched (2), and
// when the settings step is over (3). An attempt to put a broken record back
// counts as well.
func recordFrom(n int, f func(string, string) error) func(string, string) error {
	count := 0
	return func(src, dst string) error {
		if filepath.Base(dst) == recordName {
			if count++; count >= n {
				return f(src, dst)
			}
		}
		return os.Rename(src, dst)
	}
}

// Interruptions at each point between the executable and the settings.
func TestInterruptedSettingsStep(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	out, names, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), everything)

	// Stopped right after the executable was replaced: the record written before
	// the replacement says the settings are outstanding.
	g := newInstall(t, stock, settingsWith(custom, ""))
	if _, e := installFix(g.exe, stock, out, names, pendingRecord(false), survey(g.exe, stock), os.Rename); e != nil {
		t.Fatal(e)
	}
	if !g.pending() || g.bindings() != custom {
		t.Fatal("no open step after an interruption")
	}
	if _, note := g.apply(defaultOptions, false, idle, os.Rename); !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() {
		t.Fatal(note)
	}
	g.intact()

	// Stopped before the executable was replaced, with the record already
	// written: there is no open step, because the executable does not have the
	// tables the step goes with.
	g = newInstall(t, stock, settingsWith(custom, ""))
	os.MkdirAll(backupDir(g.exe), 0700)
	early := Record{Schema: recordSchema, Version: version, Current: digest(stock), Next: digest(out), Status: statusApplying, Baseline: digest(stock), BaselineFile: baselineName(digest(stock)), Settings: pendingRecord(false)}
	if e := writeRecord(backupDir(g.exe), early, os.Rename); e != nil {
		t.Fatal(e)
	}
	if _, st := g.current(); g.pending() || !st.found || st.rec == nil {
		t.Fatal("an open step on an executable that was never replaced")
	}
	if names, note := g.apply(everything, false, idle, os.Rename); len(names) != 7 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther {
		t.Fatal(names, note)
	}

	// The same on a game that has other fixes in it and not the tables: a record
	// that says a step is open is not enough.
	core, _, _ := buildReleaseBundle(stock, mustAnalyze(t, stock), Options{LAA: true})
	g = newInstall(t, core, settingsWith(custom, ""))
	os.MkdirAll(backupDir(g.exe), 0700)
	early = Record{Schema: recordSchema, Version: version, Current: digest(core), Next: digest(out), Status: statusApplying, Settings: pendingRecord(false)}
	if e := writeRecord(backupDir(g.exe), early, os.Rename); e != nil {
		t.Fatal(e)
	}
	if _, st := g.current(); g.pending() || st.found || st.rec == nil || st.settings == nil || !st.settings.Pending {
		t.Fatal("an open step on an executable without the default tables")
	}
	if names, _ := g.apply(Options{Mouse: defaultMouse}, false, idle, os.Rename); names != nil || g.bindings() != custom {
		t.Fatal("the bindings of a game without the default tables were touched: ", names)
	}

	// The game is started between the two halves: the settings are left for
	// later, because the game writes that file when it exits.
	g = newInstall(t, stock, settingsWith(custom, ""))
	calls := 0
	_, note := g.apply(everything, false, func() error {
		if calls++; calls > 1 {
			return running()
		}
		return nil
	}, os.Rename)
	if !strings.Contains(note, "have not been replaced yet. Close the game") || !strings.Contains(note, "Then click Apply to finish") || !g.pending() || g.bindings() != custom || g.copies() != 0 {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); g.bindings() != modernOther || g.pending() {
		t.Fatal(note)
	}

	// The record could not be finished once the executable was verified: it still
	// says applying and names the new executable, which reads the same.
	g = newInstall(t, stock, settingsWith(custom, ""))
	first := true
	_, note = g.apply(everything, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == recordName && first {
			first = false
			return errors.New("disk full")
		}
		return os.Rename(src, dst)
	})
	if r := g.record(); !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() || r == nil || r.Settings.Original != custom {
		t.Fatal(note)
	}

	// The settings were replaced but the record could not be brought up to date:
	// the next Apply finds the job done and only records it.
	g = newInstall(t, stock, settingsWith(custom, ""))
	_, note = g.apply(everything, false, idle, recordFrom(3, func(string, string) error { return errors.New("disk full") }))
	if !strings.Contains(note, "replaced with the new layout") || !strings.Contains(note, "The installation record could not be updated (disk full)") || g.bindings() != modernOther || !g.pending() {
		t.Fatal(note)
	}
	written, _ := os.ReadFile(g.path)
	_, note = g.apply(defaultOptions, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == settingsFile {
			t.Fatal("the settings file was written a second time")
		}
		return os.Rename(src, dst)
	})
	again, _ := os.ReadFile(g.path)
	if r := g.record(); !strings.Contains(note, "already use the new layout") || g.pending() || !bytes.Equal(written, again) || g.copies() != 1 || r.Settings.Original != custom {
		t.Fatal(note)
	}
	if note = g.remove(idle, os.Rename); g.bindings() != custom {
		t.Fatal(note)
	}

	// Saving the record is read back: if the record naming the copy did not
	// reach the disk, the settings file is not touched.
	g = newInstall(t, stock, settingsWith(custom, ""))
	_, note = g.apply(everything, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == recordName {
			return nil // claims success, writes nothing
		}
		return os.Rename(src, dst)
	})
	if !strings.Contains(note, "left alone because the installation record could not be updated") || g.bindings() != custom || !g.pending() {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); g.bindings() != modernOther || g.pending() || g.copies() != 1 {
		t.Fatal(note)
	}

	// The swap broke the settings file and nothing could put it back; then the
	// patcher was closed. The next Apply puts the copy back and finishes.
	g = newInstall(t, stock, settingsWith(custom, ""))
	_, note = g.apply(everything, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == settingsFile {
			return damages(src, dst)
		}
		return os.Rename(src, dst)
	})
	if now, _ := os.ReadFile(g.path); !strings.Contains(note, "by hand, or click Apply to try again") || string(now) != "torn" || !g.pending() {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); !strings.Contains(note, "was put back from its copy") || g.bindings() != modernOther || g.pending() {
		t.Fatal(note)
	}
	g.intact()

	// An open step is carried through the next change to the executable if it
	// fails again there, so it is not lost when the executable changes once more.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(defaultOptions, false, idle, failing(settingsFile))
	names, note = g.apply(Options{LAA: true, Native: true, Controls: true}, false, idle, failing(settingsFile))
	if r := g.record(); len(names) != 1 || !g.pending() || r.Settings.Installed != modernOther || !strings.Contains(note, "as they were") {
		t.Fatal(names, note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); g.bindings() != modernOther || g.pending() || g.copies() != 1 {
		t.Fatal(note)
	}
	// Removal then goes all the way back, bindings included.
	if note = g.remove(idle, os.Rename); g.bindings() != custom || g.pending() {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}
}

// The record is how the patcher knows which baseline belongs to the game and
// whether a settings step is open. An update of it that fails must leave a
// record behind, even when the failed replacement took the old one away.
func TestRecordSurvivesAFailedUpdate(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	// Every update removes the record and fails. The record is put back as it
	// was: the step is still open, nothing was written to the settings, and the
	// way back is still there.
	g := newInstall(t, stock, settingsWith(custom, ""))
	_, note := g.apply(everything, false, idle, recordFrom(1, removes))
	if !strings.Contains(note, "left alone because the installation record could not be updated (swap failed; the installation record was left missing and has been put back as it was)") ||
		strings.Contains(note, "lost") || !g.pending() || g.bindings() != custom {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); g.bindings() != modernOther || g.pending() || g.copies() != 1 {
		t.Fatal(note)
	}
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, recordFrom(1, removes))
	if note = g.remove(idle, os.Rename); note != "" || g.bindings() != custom {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}

	// Only the last update fails that way, after the settings were replaced: the
	// record from just before is back, naming the copy, and the next Apply
	// records what was done. Removal then puts the bindings back.
	g = newInstall(t, stock, settingsWith(custom, ""))
	_, note = g.apply(everything, false, idle, recordFrom(3, removes))
	if r := g.record(); !strings.Contains(note, "replaced with the new layout") || !strings.Contains(note, "The installation record could not be updated (swap failed; the installation record was left missing and has been put back as it was), so the patcher will offer this step once more") ||
		r == nil || !g.pending() || r.Settings.Backup == "" || g.bindings() != modernOther {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); !strings.Contains(note, "already use the new layout") || g.pending() || g.copies() != 1 {
		t.Fatal(note)
	}
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}

	// The update damages the record and putting it back fails too. Nothing can
	// keep the record then; the settings are not touched, and the user is told
	// that the game as found is still kept. The one baseline in the folder is
	// the way back, and removal says what it is going by before it does anything.
	g = newInstall(t, stock, settingsWith(custom, ""))
	_, note = g.apply(everything, false, idle, recordFrom(1, damages))
	_, st := g.current()
	if g.record() != nil || !strings.Contains(note, "left alone because the installation record could not be updated") ||
		!strings.Contains(note, "The installation record was lost (") || !strings.Contains(note, "The game as it was found is still kept in the XXL2Fix-Backups folder.") || g.bindings() != custom {
		t.Fatal(note)
	}
	if !st.removable() || !st.outside || st.caution != cautionNoRec || !strings.Contains(removalQuestion(st, false), "The installation record is missing.") {
		t.Fatalf("%+v", st)
	}
	g.remove(idle, os.Rename)
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}

	// The record went missing and could not be put back at one update, but the
	// disk works again by the next: it is written afresh, complete.
	g = newInstall(t, stock, settingsWith(custom, ""))
	once := 0
	_, note = g.apply(everything, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == recordName {
			switch once++; once {
			case 2: // the update before the settings are touched: takes the record away and leaves something in its place
				os.Remove(dst)
				os.Mkdir(dst, 0700)
				return errors.New("swap failed")
			case 3: // putting it back: fails as well, and now nothing is there
				os.Remove(dst)
				return errors.New("swap failed")
			}
		}
		return os.Rename(src, dst)
	})
	if r := g.record(); r == nil || !g.pending() || r.Settings.Backup == "" || g.bindings() != custom || strings.Contains(note, "lost") {
		t.Fatal(note)
	}
	if _, note = g.apply(defaultOptions, false, idle, os.Rename); g.bindings() != modernOther || g.pending() || g.copies() != 1 {
		t.Fatal(note)
	}
	g.intact()
}

// Remove XXL 2 Enhanced and the saved bindings.
func TestRemovalAndBindings(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02
	// Other settings changed since are kept; only the bindings go back.
	g := newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(modernOther, "volume and so on"), 0600)
	if note := g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || folder(t, filepath.Dir(g.path))[settingsFile] != string(settingsWith(custom, "volume and so on")) {
		t.Fatal(note)
	}
	g.intact()
	// The record says it is over, and keeps nothing about the bindings.
	if r := g.record(); r == nil || r.Status != statusRemoved || r.Current != r.Baseline || r.Settings != nil || r.Next != "" {
		t.Fatalf("%+v", r)
	}

	// Bindings changed after the migration stay; then the default controls are
	// installed again and replace them again, with a copy of their own.
	mine := modernOther
	mine[9] = 0x06
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(mine, ""), 0600)
	if note := g.remove(idle, os.Rename); !strings.Contains(note, "changed since and were left as they are") || g.bindings() != mine {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}
	_, note := g.apply(everything, false, idle, os.Rename)
	if r := g.record(); !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || r.Settings.Original != mine || g.copies() != 2 {
		t.Fatal(note)
	}
	g.intact()

	// The store puts the original executable back (verify, repair, update) after
	// the player has changed the bindings; applying again is a fresh install.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(mine, ""), 0600)
	os.WriteFile(g.exe, stock, 0600)
	if g.pending() {
		t.Fatal("an open step on an executable that is as found")
	}
	_, note = g.apply(everything, false, idle, os.Rename)
	if r := g.record(); !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || r.Settings.Original != mine || g.copies() != 2 {
		t.Fatal(note)
	}
	// The same when the player has not touched the bindings in between: nothing
	// is written, and the record still knows what they were before the fix.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.exe, stock, 0600)
	_, note = g.apply(everything, false, idle, os.Rename)
	if r := g.record(); !strings.Contains(note, "already use the new layout") || r.Settings.Original != custom || r.Settings.Pending || g.copies() != 1 {
		t.Fatal(note)
	}
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}

	// A copy that has been altered is not used, however valid it looks.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	r := g.record()
	forged := custom
	forged[0] = 0x2a
	os.WriteFile(filepath.Join(backupDir(g.exe), r.Settings.Backup), settingsWith(forged, ""), 0600)
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "is missing or is no longer the file that was saved") || g.bindings() != modernOther {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}

	// A record that points its settings copy somewhere else is not followed.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	r = g.record()
	elsewhere := filepath.Join(filepath.Dir(g.path), "Profile.ob")
	r.Settings.Backup, r.Settings.Before = "_Save/Profile.ob", digest([]byte("progress"))
	if e := writeRecord(backupDir(g.exe), *r, os.Rename); e != nil {
		t.Fatal(e)
	}
	if r = g.record(); r == nil || r.Settings != nil {
		t.Fatal("a settings record naming a file in another folder was kept")
	}
	if note = g.remove(idle, os.Rename); note != "" || g.bindings() != modernOther {
		t.Fatal(note)
	}
	if b, _ := os.ReadFile(elsewhere); string(b) != "progress" {
		t.Fatal("the profile was touched")
	}

	// The game is running: nothing is removed. Started between the two halves:
	// the executable is back, the bindings are left for now, removal is not
	// finished and says so; another click finishes it.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	_, st := g.current()
	if _, _, e := removeAll(g.exe, st, running, os.Rename); e == nil || g.bindings() != modernOther {
		t.Fatal("removed while the game was running")
	}
	if now, _ := g.current(); bytes.Equal(now, stock) {
		t.Fatal("removed while the game was running")
	}
	calls := 0
	note, done := g.removing(func() error {
		if calls++; calls > 1 {
			return running()
		}
		return nil
	}, os.Rename)
	now, st := g.current()
	if done || !strings.Contains(note, "left as they are for now. Close the game") || g.bindings() != modernOther || !bytes.Equal(now, stock) || !st.unfinished || !st.removable() {
		t.Fatal(note, done)
	}
	if line := removalLine(st); !strings.Contains(line, "Removal of XXL 2 Enhanced is not finished") || !strings.Contains(removalQuestion(st, false), "Finish removing XXL 2 Enhanced?") {
		t.Fatal(line)
	}
	// Finishing does not touch the executable again.
	if note = g.remove(idle, onGame(func(string, string) error { return errReplace })); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}
	if _, st = g.current(); st.unfinished || st.removable() || removalLine(st) != "" {
		t.Fatal("removal still on offer after it was finished")
	}

	// The settings file cannot be written at the time: the same, and nothing is
	// lost. Applying instead of finishing is allowed too, and keeps what was
	// recorded about the bindings.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	note, done = g.removing(idle, failing(settingsFile))
	if _, st = g.current(); done || !strings.Contains(note, "could not be put back and are as they were (file in use)") || g.bindings() != modernOther || !st.unfinished {
		t.Fatal(note, done)
	}
	_, note = g.apply(everything, false, idle, os.Rename)
	if r = g.record(); !strings.Contains(note, "already use the new layout") || r.Status != statusInstalled || r.Settings.Original != custom || g.pending() {
		t.Fatal(note)
	}
	if note = g.remove(idle, os.Rename); g.bindings() != custom {
		t.Fatal(note)
	}
}

// What the line above the buttons says about removal.
func TestRemovalLine(t *testing.T) {
	unfinished := removalLine(installState{found: true, unfinished: true})
	none := removalLine(installState{reason: "no copy of the game from before XXL 2 Enhanced was found"})
	if unfinished != "Removal of XXL 2 Enhanced is not finished: click Remove XXL 2 Enhanced to put the saved key bindings back." ||
		none != "Remove XXL 2 Enhanced is not available: no copy of the game from before XXL 2 Enhanced was found." ||
		removalLine(installState{found: true}) != "" || removalLine(installState{base: "x"}) != "" || removalLine(installState{found: true, reason: "x"}) != "" {
		t.Fatal(unfinished, none)
	}
}

func folderFile(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

// Three ways an interrupted step could cost the player something, found by an
// independent review of v0.1.13 and reproduced there. Each is a retry: the
// first click got part of the way, something happened in between, and the
// second click went by what the first had recorded instead of by what was
// on disk.
func TestRetriesGoByWhatIsOnDisk(t *testing.T) {
	asGame(t)
	stock := mock{}.build()
	custom := stockOther
	custom[12] = 0x02

	// The bindings were replaced and only the record could not be brought up to
	// date. The player then changes a key in the game. The next Apply finds the
	// step open, and must not replace the bindings a second time or take the
	// file as it is now for the one from before the fix.
	g := newInstall(t, stock, settingsWith(custom, ""))
	_, note := g.apply(everything, false, idle, recordFrom(3, func(string, string) error { return errors.New("disk full") }))
	first := g.record()
	if !g.pending() || g.bindings() != modernOther || first.Settings == nil || !first.Settings.Begun || first.Settings.Original != custom {
		t.Fatal(note)
	}
	later := modernOther
	later[12] = 0x03
	os.WriteFile(g.path, settingsWith(later, "changed after play"), 0600)
	names, note := g.apply(defaultOptions, false, idle, func(src, dst string) error {
		if filepath.Base(dst) == settingsFile {
			t.Fatal("the settings file was written a second time")
		}
		return os.Rename(src, dst)
	})
	r := g.record()
	if len(names) != 0 || g.bindings() != later || g.pending() || g.copies() != 1 || !strings.Contains(note, "have been changed since the patcher first dealt with them and were left as they are") ||
		r.Settings.Original != custom || r.Settings.Backup != first.Settings.Backup || r.Settings.Before != first.Settings.Before || r.Settings.Begun || r.Settings.Pending {
		t.Fatalf("%s %+v", note, r.Settings)
	}
	g.intact()
	// Removal leaves them alone too, and puts the executable back.
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "changed since and were left as they are") || g.bindings() != later {
		t.Fatal(note)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("executable not put back")
	}

	// Removal broke the settings file and could not put it back; the message
	// named a copy. The next click must not take the broken file for settings
	// the player has changed and call removal finished.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(modernOther, "changed resolution and volume"), 0600)
	breaks := func(src, dst string) error {
		if filepath.Base(dst) == settingsFile {
			return damages(src, dst)
		}
		return os.Rename(src, dst)
	}
	note, done := g.removing(idle, breaks)
	r = g.record()
	if now, _ := os.ReadFile(g.path); done || string(now) != "torn" || r.Status != statusRemoving || r.Settings == nil || r.Settings.Removing == "" ||
		!strings.Contains(note, "Copy "+r.Settings.Removing+" in the XXL2Fix-Backups folder to _Save\\Local Settings.ob by hand, or click Remove XXL 2 Enhanced again") {
		t.Fatal(note, done)
	}
	if _, st := g.current(); !st.unfinished || removalLine(st) == "" {
		t.Fatal("a removal that broke the settings file is not on offer again")
	}
	// It fails once more: still not finished, still broken, the copy still named.
	if note, done = g.removing(idle, failing(settingsFile)); done || !strings.Contains(note, "is missing or damaged and could not be put back") || !strings.Contains(note, r.Settings.Removing) {
		t.Fatal(note, done)
	}
	// Then it goes through: the copy goes back, and the bindings with it.
	note, done = g.removing(idle, os.Rename)
	if now, _ := os.ReadFile(g.path); !done || !bytes.Equal(now, settingsWith(custom, "changed resolution and volume")) || !strings.Contains(note, "was put back from its copy. Saved key bindings were put back as they were before.") {
		t.Fatal(note, done)
	}
	if r = g.record(); r.Status != statusRemoved || r.Settings != nil {
		t.Fatalf("%+v", r)
	}
	g.intact()
	// The player clicks Apply instead, with the settings file still broken. If
	// that installs the modern controls again, the copy goes back as part of it:
	// the file of the moment before, with the other settings changed since, not
	// the older one from before the fix.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(modernOther, "changed resolution and volume"), 0600)
	g.removing(idle, breaks)
	_, note = g.apply(everything, false, idle, os.Rename)
	r = g.record()
	if now, _ := os.ReadFile(g.path); !bytes.Equal(now, settingsWith(modernOther, "changed resolution and volume")) || !strings.Contains(note, "was put back from its copy. Saved key bindings already use the new layout.") ||
		r.Status != statusInstalled || r.Settings.Removing != "" || r.Settings.RemovingSum != "" || r.Settings.Original != custom || r.Settings.Pending {
		t.Fatalf("%s %+v", note, r.Settings)
	}
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "put back as they were") || !bytes.Equal(folderFile(t, g.path), settingsWith(custom, "changed resolution and volume")) {
		t.Fatal(note)
	}
	// If it installs nothing that has to do with the settings, the file stays as
	// it is and the record goes on naming the copy, for the removal that comes.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, os.Rename)
	os.WriteFile(g.path, settingsWith(modernOther, "changed resolution and volume"), 0600)
	g.removing(idle, breaks)
	held := g.record().Settings.Removing
	g.apply(Options{}, false, idle, os.Rename)
	if r = g.record(); r.Status != statusInstalled || r.Settings == nil || r.Settings.Removing != held || held == "" || string(folderFile(t, g.path)) != "torn" {
		t.Fatalf("%+v", r.Settings)
	}
	if note = g.remove(idle, os.Rename); !strings.Contains(note, "was put back from its copy. Saved key bindings were put back as they were before.") || !bytes.Equal(folderFile(t, g.path), settingsWith(custom, "changed resolution and volume")) {
		t.Fatal(note)
	}

	// The executable is replaced (by the store, by another tool) after the
	// patcher has read it and before the click reaches the lock. A click that
	// only has the settings step to do must not do it on the strength of the
	// executable it read: the game on disk no longer has the modern controls.
	g = newInstall(t, stock, settingsWith(custom, ""))
	g.apply(everything, false, idle, failing(settingsFile))
	b, st := g.current()
	if !openStep(st, b) || g.bindings() != custom {
		t.Fatal("no open step to begin with")
	}
	before := g.kept()
	os.WriteFile(g.exe, stock, 0600)
	if _, note, e := applyAll(g.exe, b, b, nil, survey(g.exe, b), false, idle, os.Rename); e == nil || !strings.Contains(e.Error(), "the game executable changed while this was being prepared; nothing was changed") || note != "" || g.bindings() != custom {
		t.Fatal(note, e)
	}
	if after := g.kept(); len(after) != len(before) || after[recordName] != before[recordName] {
		t.Fatal("something was written for a click that was refused")
	}
	// The same for a click that has something to install as well.
	out, names, _ := buildReleaseBundle(b, mustAnalyze(t, b), Options{LAA: true, Native: true, Controls: true, Aspect: 2.4})
	if _, _, e := applyAll(g.exe, b, out, names, survey(g.exe, b), false, idle, os.Rename); e == nil || !strings.Contains(e.Error(), "changed while this was being prepared") || g.bindings() != custom {
		t.Fatal(e)
	}
	if now, _ := g.current(); !bytes.Equal(now, stock) {
		t.Fatal("the executable was replaced on stale bytes")
	}
	// ... and when it cannot be read at all.
	os.Remove(g.exe)
	if _, _, e := applyAll(g.exe, b, b, nil, st, false, idle, os.Rename); e == nil {
		t.Fatal("a settings step was done for a game that is not there")
	}
}
