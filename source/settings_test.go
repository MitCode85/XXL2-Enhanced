package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// settingsWith builds a settings file of the known layout around the given
// bindings and text field, part by part as the game's serialiser writes it. The
// settings other than the bindings are made up.
func settingsWith(k keyTable, text string) []byte {
	b := bytes.Clone(settingsPrefix)
	b = append(b, b32(0)...)                         // class index
	b = append(b, 0x01)                              // a byte
	b = append(b, b32(1920)...)                      // two numbers
	b = append(b, b32(1080)...)                      //
	b = append(b, b32(uint32(len(text)))...)         // the text field
	b = append(b, text...)                           //
	b = append(b, 0x01)                              // a byte
	b = append(b, bytes.Repeat([]byte{0x3f}, 12)...) // three floats
	b = append(b, b32(14)...)                        // the bindings
	b = append(b, k.bytes()...)                      //
	b = append(b, bytes.Repeat([]byte{0x01}, 19)...) // the remaining settings
	return append(b, settingsEnd...)
}

// settingsPicture is such a file with other settings for the picture: in a
// window or full screen, and the size chosen in the game.
func settingsPicture(window bool, w, h uint32) []byte {
	b := settingsWith(modernOther, "")
	b[offSettingsWindow] = 0
	if window {
		b[offSettingsWindow] = 1
	}
	copy(b[offSettingsSize:], append(b32(w), b32(h)...))
	return b
}

const testTag = "20261213T000000.000000000Z"
const testSettingsBackup = settingsFile + ".xxl2fix-" + testTag + ".bak"

// pendingRecord is the settings record a transaction that installs the default
// controls starts with.
func pendingRecord(french bool) *SettingsRecord {
	s := &SettingsRecord{Pending: true, Installed: modernOther}
	if french {
		s.Installed = modernFrench
	}
	return s
}

// migrate runs the settings step on a record and returns its message together
// with every state of the record that was saved on the way.
func migrate(exe string, s *SettingsRecord, replace func(string, string) error) (string, []SettingsRecord) {
	var saved []SettingsRecord
	msg := migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { saved = append(saved, *s); return nil }, replace)
	return msg, saved
}

// Replacement functions that fail the way a platform replace can.
var (
	refuse  = func(string, string) error { return errors.New("swap refused") }
	removes = func(src, dst string) error { os.Remove(dst); return errors.New("swap failed") }
	damages = func(src, dst string) error { os.WriteFile(dst, []byte("torn"), 0600); return errors.New("swap failed") }
)

// gameWithSettings lays out a game folder: the executable's place, and _Save
// with a settings file and a profile that must never be touched.
func gameWithSettings(t *testing.T, settings []byte) (exe, path string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, exeName)
	path = settingsPath(exe)
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	for name, content := range map[string][]byte{path: settings, filepath.Join(filepath.Dir(path), "Profile.ob"): []byte("progress")} {
		if content != nil {
			if e := os.WriteFile(name, content, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	return
}

// folder reads every file in a directory.
func folder(t *testing.T, dir string) map[string]string {
	t.Helper()
	es, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, x := range es {
		if !x.IsDir() {
			b, _ := os.ReadFile(filepath.Join(dir, x.Name()))
			out[x.Name()] = string(b)
		}
	}
	return out
}

func TestParseSettings(t *testing.T) {
	good := settingsWith(stockOther, "")
	if len(good) != settingsFixed || len(settingsPrefix) != 0x6b || u32(good, offSettingsText) != 0 {
		t.Fatal(len(good), len(settingsPrefix))
	}
	if k, off, e := parseSettings(good); e != nil || k != stockOther || off != 0x8d {
		t.Fatal(k, off, e)
	}
	// A text field moves the bindings along and nothing else.
	if k, off, e := parseSettings(settingsWith(modernFrench, "some text")); e != nil || k != modernFrench || off != 0x8d+9 {
		t.Fatal(k, off, e)
	}
	long := strings.Repeat("x", maxSettings-settingsFixed)
	if _, off, e := parseSettings(settingsWith(stockOther, long)); e != nil || off != 0x8d+len(long) {
		t.Fatal(off, e)
	}
	for label, change := range map[string]func([]byte) []byte{
		"one byte longer":                 func(b []byte) []byte { return append(b, 0) },
		"one byte shorter":                func(b []byte) []byte { return b[:len(b)-1] },
		"too large":                       func([]byte) []byte { return settingsWith(stockOther, long+"x") },
		"settings version 1.5":            func(b []byte) []byte { b[0x2d] = 5; return b },
		"settings version 1.7":            func(b []byte) []byte { b[0x2d] = 7; return b },
		"another class":                   func(b []byte) []byte { b[0x14] = 'x'; return b },
		"another stream version":          func(b []byte) []byte { b[0] = 0x0b; return b },
		"another class index":             func(b []byte) []byte { b[0x6b] = 1; return b },
		"text shorter than the file says": func(b []byte) []byte { b[offSettingsText] = 1; return b },
		"text longer than its length":     func(b []byte) []byte { x := settingsWith(stockOther, "ab"); x[offSettingsText] = 1; return x },
		"thirteen bindings":               func(b []byte) []byte { b[0x89] = 13; return b },
		"no closing marker":               func(b []byte) []byte { b[len(b)-1] = 0; return b },
		"binding is not a key id":         func(b []byte) []byte { b[0x8d+4*3+1] = 1; return b },
		"last binding is not a key id":    func(b []byte) []byte { b[0x8d+4*13+3] = 1; return b },
		"empty":                           func([]byte) []byte { return nil },
		"nothing between the fixed start and the closing marker": func(b []byte) []byte {
			// With no spare capacity, so that reading past the end cannot go unnoticed.
			x := append(append(b[:len(settingsPrefix)], 0, 0, 0, 0), settingsEnd...)
			return x[:len(x):len(x)]
		},
		"only the fixed start": func(b []byte) []byte { return b[:len(settingsPrefix)] },
	} {
		if _, off, e := parseSettings(change(bytes.Clone(good))); e == nil || off != 0 {
			t.Fatal("accepted:", label)
		}
	}
	// The largest key id is accepted.
	edge := bytes.Clone(good)
	edge[0x8d] = 0xff
	if k, _, e := parseSettings(edge); e != nil || k[0] != 0xff {
		t.Fatal(k, e)
	}
	// Other bindings go in at the offset and nowhere else.
	out := withBindings(good, 0x8d, modernOther)
	if k, _, e := parseSettings(out); e != nil || k != modernOther || len(out) != len(good) || !bytes.Equal(out[:0x8d], good[:0x8d]) || !bytes.Equal(out[0x8d+56:], good[0x8d+56:]) {
		t.Fatal(k, e)
	}
	if !bytes.Equal(good, settingsWith(stockOther, "")) {
		t.Fatal("withBindings changed its input")
	}
}

func TestMigrateSettings(t *testing.T) {
	custom := stockOther
	custom[7] = 0x0a // someone's own choice of jump key: replaced all the same
	// Bindings saved before the fix are replaced, customised or not. The rest of
	// the file and the save folder stay exactly as they were, the old file is kept
	// beside the executable, and the record says what was there and what went in.
	for _, c := range []struct {
		was    keyTable
		text   string
		french bool
		want   keyTable
	}{{stockOther, "", false, modernOther}, {custom, "", false, modernOther}, {stockFrench, "", true, modernFrench}, {modernOther, "", true, modernFrench}, {custom, "a text field", false, modernOther}} {
		old := settingsWith(c.was, c.text)
		exe, path := gameWithSettings(t, old)
		s := pendingRecord(c.french)
		var saves []SettingsRecord
		swaps := 0
		msg := migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { saves = append(saves, *s); return nil }, func(src, dst string) error {
			// By the time the settings file is touched, the copy is on disk and a record naming it has been saved.
			swaps++
			if len(saves) != 1 || !saves[0].Pending || saves[0].Backup != testSettingsBackup || verify(filepath.Join(filepath.Dir(exe), testSettingsBackup), saves[0].Before) != nil {
				t.Fatal("settings file swapped before the copy was made and recorded")
			}
			return os.Rename(src, dst)
		})
		save, by := folder(t, filepath.Dir(path)), folder(t, filepath.Dir(exe))
		if !strings.Contains(msg, "replaced with the new layout") || !strings.Contains(msg, testSettingsBackup+" beside the game executable") || swaps != 1 ||
			len(save) != 2 || save[settingsFile] != string(settingsWith(c.want, c.text)) || save["Profile.ob"] != "progress" ||
			len(by) != 1 || by[testSettingsBackup] != string(old) {
			t.Fatalf("%v: %s (%d files in the save folder, %d beside the executable)", c.was, msg, len(save), len(by))
		}
		if *s != (SettingsRecord{Installed: c.want, Backup: testSettingsBackup, Before: digest(old), Original: c.was}) || !s.valid() {
			t.Fatalf("record: %+v", *s)
		}
		_, off, _ := parseSettings(old)
		for _, at := range changedOffsets(old, []byte(save[settingsFile])) {
			if at < off || at >= off+56 {
				t.Fatalf("byte outside the bindings changed at %#x", at)
			}
		}
	}
}

// Nothing to do, or nothing safe to do: both folders are left as found, the
// record is closed, and nothing is offered again.
func TestMigrateSettingsNothingToWrite(t *testing.T) {
	other := settingsWith(stockOther, "")
	other[0x2d] = 5
	never := func(string, string) error { t.Fatal("something was written"); return nil }
	for label, c := range map[string]struct {
		settings []byte
		french   bool
		want     string
	}{
		"already the new layout":        {settingsWith(modernOther, ""), false, "Saved key bindings already use the new layout."},
		"already the new French layout": {settingsWith(modernFrench, ""), true, "Saved key bindings already use the new layout."},
		"no settings yet":               {nil, false, "No saved settings were found"},
		"another version":               {other, false, "left alone: the settings file is not the version this patcher knows. Choose Restore Defaults"},
		"not a settings file":           {[]byte("something else"), false, "left alone"},
	} {
		exe, path := gameWithSettings(t, c.settings)
		before := folder(t, filepath.Dir(path))
		s := pendingRecord(c.french)
		msg, saves := migrate(exe, s, never)
		after := folder(t, filepath.Dir(path))
		if !strings.Contains(msg, c.want) || s.Pending || s.Backup != "" || s.Before != "" || s.Original != (keyTable{}) || len(saves) != 0 || !s.valid() ||
			len(after) != len(before) || after[settingsFile] != before[settingsFile] || after["Profile.ob"] != "progress" || len(folder(t, filepath.Dir(exe))) != 0 {
			t.Fatalf("%s: %s %+v", label, msg, *s)
		}
	}
	// No _Save folder at all (a game never started).
	s := pendingRecord(false)
	if msg, _ := migrate(filepath.Join(t.TempDir(), exeName), s, never); !strings.Contains(msg, "No saved settings were found") || s.Pending {
		t.Fatal(msg)
	}
	// Something unreadable where the settings file should be: that may pass, so
	// the step stays open.
	exe, path := gameWithSettings(t, nil)
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	s = pendingRecord(false)
	if msg, _ := migrate(exe, s, never); !strings.Contains(msg, "could not be read") || !strings.Contains(msg, "Click Apply to try again") || !s.Pending {
		t.Fatal(msg)
	}
}

// Each way the write can fail leaves the settings usable and the step open, and
// the next attempt finishes it.
func TestMigrateSettingsFailures(t *testing.T) {
	custom := stockOther
	custom[7] = 0x0a
	old, want := settingsWith(custom, ""), settingsWith(modernOther, "")
	done := SettingsRecord{Installed: modernOther, Backup: testSettingsBackup, Before: digest(old), Original: custom}
	state := func(exe, path string) (settings string, copies int) {
		save := folder(t, filepath.Dir(path))
		if save["Profile.ob"] != "progress" {
			t.Fatal("the profile was touched")
		}
		for n := range save {
			if n != settingsFile && n != "Profile.ob" {
				t.Fatal("left in the save folder: ", n)
			}
		}
		return save[settingsFile], len(folder(t, filepath.Dir(exe)))
	}

	// The swap is refused: settings as they were. The copy stays for the next
	// attempt, which uses it again instead of making another.
	exe, path := gameWithSettings(t, old)
	s := pendingRecord(false)
	msg, _ := migrate(exe, s, refuse)
	if now, copies := state(exe, path); !strings.Contains(msg, "could not be changed and are as they were (swap refused). Click Apply to try again") || now != string(old) || copies != 1 || !s.Pending || s.Backup != testSettingsBackup {
		t.Fatal(msg)
	}
	msg, _ = migrate(exe, s, os.Rename)
	if now, copies := state(exe, path); !strings.Contains(msg, "replaced with the new layout") || now != string(want) || copies != 1 || *s != done {
		t.Fatal(msg, *s)
	}

	// The swap fails and takes the settings file with it, or leaves it torn: it
	// is put back at once, and the next attempt goes through.
	for left, breaks := range map[string]func(string, string) error{"missing": removes, "damaged": damages} {
		exe, path = gameWithSettings(t, old)
		s = pendingRecord(false)
		calls := 0
		msg, _ = migrate(exe, s, func(src, dst string) error {
			if calls++; calls == 1 {
				return breaks(src, dst)
			}
			return os.Rename(src, dst)
		})
		if now, _ := state(exe, path); !strings.Contains(msg, "failed (swap failed; the settings file was left "+left+" and has been put back as it was). Nothing is lost. Click Apply to try again") || now != string(old) || !s.Pending {
			t.Fatalf("%s: %s", left, msg)
		}
		msg, _ = migrate(exe, s, os.Rename)
		if now, copies := state(exe, path); !strings.Contains(msg, "replaced with the new layout") || now != string(want) || copies != 1 || *s != done {
			t.Fatalf("%s, second attempt: %s", left, msg)
		}
	}

	// Windows cannot swap a file into a place where there is none. A settings
	// file the failed swap removed is therefore written back directly.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	calls := 0
	msg, _ = migrate(exe, s, func(src, dst string) error {
		if calls++; calls == 1 {
			return removes(src, dst)
		}
		if _, e := os.Lstat(dst); e != nil {
			return e
		}
		return os.Rename(src, dst)
	})
	if now, _ := state(exe, path); !strings.Contains(msg, "was left missing and has been put back as it was). Nothing is lost") || now != string(old) || calls != 1 {
		t.Fatal(msg, calls)
	}
	// Putting the file back is read back too: a swap that claims to have done it
	// and has not is not believed.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	calls = 0
	msg, _ = migrate(exe, s, func(src, dst string) error {
		if calls++; calls == 1 {
			return damages(src, dst)
		}
		return nil
	})
	if now, _ := state(exe, path); !strings.Contains(msg, "putting it back failed as well: verification failed") || !strings.Contains(msg, "by hand") || now != "torn" || !s.Pending {
		t.Fatal(msg)
	}

	// The swap leaves the file torn and putting it back fails as well: the message
	// names the copy and where it goes. The next attempt puts the copy back
	// first, whether the torn file is still there or has gone, and then finishes.
	for _, gone := range []bool{false, true} {
		exe, path = gameWithSettings(t, old)
		s = pendingRecord(false)
		msg, _ = migrate(exe, s, damages)
		if now, copies := state(exe, path); !strings.Contains(msg, "the settings file was left damaged, and putting it back failed as well: swap failed). Copy "+testSettingsBackup+" beside the game executable to _Save\\Local Settings.ob by hand, or click Apply to try again.") ||
			now != "torn" || copies != 1 || !s.Pending || s.Backup != testSettingsBackup || s.Before != digest(old) {
			t.Fatal(msg)
		}
		if gone {
			os.Remove(path)
		}
		msg, _ = migrate(exe, s, os.Rename)
		if now, copies := state(exe, path); !strings.Contains(msg, "was put back from its copy. Saved key bindings were replaced with the new layout") || now != string(want) || copies != 1 || *s != done {
			t.Fatal(msg)
		}
	}
	// And if putting the copy back fails then too, that is all it says.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, damages)
	msg, _ = migrate(exe, s, refuse)
	if now, _ := state(exe, path); !strings.Contains(msg, "missing or damaged and could not be put back (swap refused). Copy "+testSettingsBackup) || now != "torn" || !s.Pending {
		t.Fatal(msg)
	}

	// A copy cannot be made: nothing is changed.
	exe, path = gameWithSettings(t, old)
	for _, name := range append([]string{testSettingsBackup}, "-2", "-3", "-4", "-5", "-6", "-7", "-8", "-9") {
		if name[0] == '-' {
			name = settingsFile + ".xxl2fix-" + testTag + name + ".bak"
		}
		if e := os.WriteFile(filepath.Join(filepath.Dir(exe), name), []byte("in the way"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s = pendingRecord(false)
	msg, saves := migrate(exe, s, func(string, string) error { t.Fatal("swapped without a copy"); return nil })
	if now, _ := state(exe, path); !strings.Contains(msg, "left alone because a copy of the settings file could not be made") || now != string(old) || !s.Pending || s.Backup != "" || len(saves) != 0 {
		t.Fatal(msg)
	}
	// The usual name is taken by something else: that file is kept and the copy
	// gets the next name.
	exe, path = gameWithSettings(t, old)
	os.WriteFile(filepath.Join(filepath.Dir(exe), testSettingsBackup), []byte("in the way"), 0600)
	s = pendingRecord(false)
	second := settingsFile + ".xxl2fix-" + testTag + "-2.bak"
	msg, _ = migrate(exe, s, os.Rename)
	if by := folder(t, filepath.Dir(exe)); !strings.Contains(msg, "kept as "+second) || s.Backup != second || !s.valid() || by[testSettingsBackup] != "in the way" || by[second] != string(old) || len(by) != 2 {
		t.Fatal(msg)
	}
	// And the next when that is taken as well.
	exe, path = gameWithSettings(t, old)
	os.WriteFile(filepath.Join(filepath.Dir(exe), testSettingsBackup), []byte("in the way"), 0600)
	os.WriteFile(filepath.Join(filepath.Dir(exe), second), []byte("in the way too"), 0600)
	s = pendingRecord(false)
	if msg, _ = migrate(exe, s, os.Rename); s.Backup != settingsFile+".xxl2fix-"+testTag+"-3.bak" || s.Pending || len(folder(t, filepath.Dir(exe))) != 3 {
		t.Fatal(msg, s.Backup)
	}
	// The usual name already holds these very bytes (an attempt that got no
	// further than the copy): it is used as it is.
	exe, path = gameWithSettings(t, old)
	os.WriteFile(filepath.Join(filepath.Dir(exe), testSettingsBackup), old, 0600)
	s = pendingRecord(false)
	if msg, _ = migrate(exe, s, os.Rename); *s != done || len(folder(t, filepath.Dir(exe))) != 1 {
		t.Fatal(msg, *s)
	}
	// The record cannot be saved: the settings file is not touched.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	msg = migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { return errors.New("disk full") }, func(string, string) error { t.Fatal("swapped without a saved record"); return nil })
	if now, _ := state(exe, path); !strings.Contains(msg, "left alone because the installation record could not be updated (disk full)") || now != string(old) || !s.Pending {
		t.Fatal(msg)
	}
	// The swap was not begun, and the record must not say that it was, in case
	// a later save of it goes through: bindings changed before the next try are
	// then still bindings from before the first, and are replaced by it.
	if s.Begun {
		t.Fatal("a swap that was never reached is marked as begun")
	}
	other := custom
	other[0] = 0x2a
	os.WriteFile(path, settingsWith(other, ""), 0600)
	if msg, _ = migrate(exe, s, os.Rename); s.Pending || s.Begun || s.Original != other || !strings.Contains(msg, "replaced with the new layout") {
		t.Fatal(msg, *s)
	}
	// The settings file changes between being read and being swapped: whatever
	// wrote it wins, and nothing is put "back" over it.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	changed := settingsWith(custom, "changed meanwhile")
	msg = migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { return os.WriteFile(path, changed, 0600) }, func(string, string) error { t.Fatal("swapped over a file that had changed"); return nil })
	if now, _ := state(exe, path); !strings.Contains(msg, "are as they were (the settings file changed while it was being updated)") || now != string(changed) || !s.Pending {
		t.Fatal(msg)
	}
	// The swap reports success without doing its job: caught by reading back.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	msg, _ = migrate(exe, s, func(string, string) error { return nil })
	if now, _ := state(exe, path); !strings.Contains(msg, "are as they were (verification failed") || now != string(old) || !s.Pending {
		t.Fatal(msg)
	}
	// The swap reports an error although it did its job: the result counts.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	msg, _ = migrate(exe, s, func(src, dst string) error { os.Rename(src, dst); return errors.New("late error") })
	if now, _ := state(exe, path); !strings.Contains(msg, "replaced with the new layout") || now != string(want) || *s != done {
		t.Fatal(msg)
	}
}

// An attempt that stopped part of the way is finished from what is on disk and
// what the record says, without redoing what is done.
func TestMigrateSettingsPicksUpWhereItStopped(t *testing.T) {
	custom := stockOther
	custom[7] = 0x0a
	old := settingsWith(custom, "")
	never := func(string, string) error { t.Fatal("the settings file was written again"); return nil }
	done := SettingsRecord{Installed: modernOther, Backup: testSettingsBackup, Before: digest(old), Original: custom}
	// The swap went through but the record was never saved as done. What is on
	// disk is the record as it was saved just before the swap.
	exe, path := gameWithSettings(t, old)
	s := pendingRecord(false)
	var onDisk SettingsRecord
	migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { onDisk = *s; return nil }, os.Rename)
	if !onDisk.Pending || onDisk.Backup != testSettingsBackup || onDisk.Original != custom {
		t.Fatalf("%+v", onDisk)
	}
	msg, _ := migrate(exe, &onDisk, never)
	if !strings.Contains(msg, "already use the new layout. The settings file from before is kept as "+testSettingsBackup) || onDisk != done ||
		folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "")) || len(folder(t, filepath.Dir(exe))) != 1 {
		t.Fatal(msg, onDisk)
	}
	// A refused swap, after which the player used Restore Defaults in the game
	// (and changed something else): nothing to write, and the copy is the way back.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	inGame := settingsWith(modernOther, "")
	inGame[0x70] = 0x55
	os.WriteFile(path, inGame, 0600)
	if msg, _ = migrate(exe, s, never); *s != done || folder(t, filepath.Dir(path))[settingsFile] != string(inGame) {
		t.Fatal(msg, *s)
	}
	// The same, but the copy has been altered since: it is not vouched for, and
	// the record keeps no way back.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	os.WriteFile(path, inGame, 0600)
	os.WriteFile(filepath.Join(filepath.Dir(exe), testSettingsBackup), settingsWith(stockFrench, ""), 0600)
	if msg, _ = migrate(exe, s, never); *s != (SettingsRecord{Installed: modernOther}) || !strings.HasSuffix(msg, "already use the new layout.") {
		t.Fatal(msg, *s)
	}
	// A refused swap, after which the game saved other settings with the old
	// bindings still in them: the swap is made now. The file as it is now is
	// copied too, under the next name, and named in the message; the record goes
	// on naming the first copy, which is the file from before the fix.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	if _, saved := migrate(exe, s, refuse); len(saved) != 1 || !saved[0].Begun || !saved[0].Pending || !s.Begun {
		t.Fatalf("%+v", saved)
	}
	later := settingsWith(custom, "saved by the game")
	os.WriteFile(path, later, 0600)
	second := settingsFile + ".xxl2fix-" + testTag + "-2.bak"
	msg, saved := migrate(exe, s, os.Rename)
	by := folder(t, filepath.Dir(exe))
	// The record is saved once before the swap, naming the second copy as the
	// one to put back should the swap break the file; with the swap made, that
	// is over, and the record is as after any first installation.
	if *s != done || len(saved) != 1 || saved[0].Removing != second || saved[0].RemovingSum != digest(later) || saved[0].Backup != testSettingsBackup || !saved[0].valid() ||
		by[second] != string(later) || by[testSettingsBackup] != string(old) || len(by) != 2 ||
		folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "saved by the game")) || !strings.Contains(msg, "replaced with the new layout. The previous settings file is kept as "+second) {
		t.Fatal(msg, *s)
	}
	// The same, and the swap fails and breaks the file: the copy to put back by
	// hand is the one of the file as it was a moment ago.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	os.WriteFile(path, later, 0600)
	if msg, _ = migrate(exe, s, damages); !s.Pending || !s.Begun || s.Backup != testSettingsBackup || !strings.Contains(msg, "Copy "+second+" beside the game executable to _Save\\Local Settings.ob by hand") {
		t.Fatal(msg, *s)
	}
	// The message offers a second way: click Apply again. That click has to put
	// back the same file, the one of a moment ago, and not the first copy, or
	// what the game saved in between is gone from the settings. (Found by an
	// independent review of v0.1.16: the record named only the first copy.)
	if s.Removing != second || s.RemovingSum != digest(later) || !s.valid() {
		t.Fatalf("the record does not name the copy to put back: %+v", *s)
	}
	broken := *s
	msg, _ = migrate(exe, s, os.Rename)
	if *s != done || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "saved by the game")) ||
		!strings.Contains(msg, "was put back from its copy") || !strings.Contains(msg, "replaced with the new layout. The previous settings file is kept as "+second) {
		t.Fatalf("the next Apply after a swap that broke the file: %s %+v", msg, *s)
	}
	// Or Remove is clicked instead: the same file goes back, with the bindings
	// from before in it, and there is nothing more to do about them.
	os.WriteFile(path, []byte("damaged"), 0600)
	if msg, settled := restore(exe, &broken, os.Rename); !settled || folder(t, filepath.Dir(path))[settingsFile] != string(later) || !strings.Contains(msg, "was put back from its copy") {
		t.Fatalf("removal after a swap that broke the file: %s", msg)
	}
	// A swap that is refused, or fails and is undone, leaves the file whole:
	// nothing is owed, and the record does not go on naming the second copy.
	for label, failing := range map[string]func(string, string) error{"refused": refuse, "removed and put back": removes} {
		exe, path = gameWithSettings(t, old)
		s = pendingRecord(false)
		migrate(exe, s, refuse)
		os.WriteFile(path, later, 0600)
		if msg, _ = migrate(exe, s, failing); !s.Pending || s.Removing != "" || s.RemovingSum != "" || folder(t, filepath.Dir(path))[settingsFile] != string(later) {
			t.Fatalf("%s: %s %+v", label, msg, *s)
		}
	}
	// The record cannot be saved before the swap: nothing is touched, and the
	// record does not claim a copy to put back.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	os.WriteFile(path, later, 0600)
	if msg = migrateSettings(exe, s, filepath.Dir(exe), testTag, func() error { return errReplace }, never); !s.Pending || s.Removing != "" ||
		!strings.Contains(msg, "left alone because the installation record could not be updated") || folder(t, filepath.Dir(path))[settingsFile] != string(later) {
		t.Fatal(msg, *s)
	}
	// ... and no copy of it can be made: nothing is touched.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	os.WriteFile(path, later, 0600)
	for _, name := range []string{"-2", "-3", "-4", "-5", "-6", "-7", "-8", "-9"} {
		os.WriteFile(filepath.Join(filepath.Dir(exe), settingsFile+".xxl2fix-"+testTag+name+".bak"), []byte("in the way"), 0600)
	}
	if msg, _ = migrate(exe, s, never); !s.Pending || !strings.Contains(msg, "left alone because a copy of the settings file could not be made") || folder(t, filepath.Dir(path))[settingsFile] != string(later) {
		t.Fatal(msg, *s)
	}
	// An earlier attempt got as far as the swap, and the bindings are now
	// neither the ones from before nor the ones to install. They were set since,
	// perhaps on top of the new layout: the record cannot say whether the swap
	// was made, because it is saved before it. They are not replaced a second
	// time, whatever else in the file has changed, and the record goes on naming
	// the copy from before the fix. (Found by an independent review of v0.1.13,
	// which replaced them and made the later file the "original".)
	mine := modernOther
	mine[12] = 0x03
	for label, now := range map[string][]byte{
		"the new layout with one key changed":  settingsWith(mine, "changed after play"),
		"another layout altogether":            settingsWith(stockFrench, "saved by the game"),
		"the other modern layout":              settingsWith(modernFrench, ""),
		"the old ones with one key changed":    settingsWith(func() keyTable { k := custom; k[0] = 0x2a; return k }(), ""),
		"the game's own defaults, by the game": settingsWith(stockOther, ""),
	} {
		exe, path = gameWithSettings(t, old)
		s = pendingRecord(false)
		migrate(exe, s, refuse)
		os.WriteFile(path, now, 0600)
		msg, saved = migrate(exe, s, never)
		if *s != done || len(saved) != 0 || folder(t, filepath.Dir(path))[settingsFile] != string(now) || len(folder(t, filepath.Dir(exe))) != 1 ||
			!strings.Contains(msg, "have been changed since the patcher first dealt with them and were left as they are. For the new layout, choose Restore Defaults") || !strings.Contains(msg, "is kept as "+testSettingsBackup) {
			t.Fatalf("%s: %s %+v", label, msg, *s)
		}
		// Removal then leaves them alone as well, or finds the old ones there.
		if msg, settled := restore(exe, s, never); !settled || msg != "Saved key bindings have been changed since and were left as they are." && !(msg == "" && label == "the game's own defaults, by the game" && custom == stockOther) {
			t.Fatalf("%s: %s", label, msg)
		}
	}
	// Without an attempt of this step behind it, a record that names a copy is
	// one carried over from an installation before this one (the store put the
	// game back, the fix is installed again): that is a first installation, and
	// replaces what is there, with a copy of its own.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, os.Rename)
	os.WriteFile(path, settingsWith(mine, ""), 0600)
	again := pendingRecord(false)
	again.Backup, again.Before, again.Original = s.Backup, s.Before, s.Original
	msg, _ = migrate(exe, again, os.Rename)
	if *again != (SettingsRecord{Installed: modernOther, Backup: second, Before: digest(settingsWith(mine, "")), Original: mine}) || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "")) ||
		!strings.Contains(msg, "replaced with the new layout") {
		t.Fatal(msg, *again)
	}
}

// restore is restoreSettings beside the executable, with a record that saves.
func restore(exe string, s *SettingsRecord, replace func(string, string) error) (string, bool) {
	return restoreSettings(exe, s, filepath.Dir(exe), testTag, func() error { return nil }, replace)
}

func TestRestoreSettings(t *testing.T) {
	custom := stockOther
	custom[9] = 0x02
	old := settingsWith(custom, "")
	// migrated lays out a game whose bindings a transaction has replaced.
	migrated := func(was []byte, french bool) (exe, path string, s *SettingsRecord) {
		exe, path = gameWithSettings(t, was)
		s = pendingRecord(french)
		if msg, _ := migrate(exe, s, os.Rename); s.Pending || s.Backup == "" {
			t.Fatal(msg)
		}
		return
	}
	never := func(string, string) error { t.Fatal("the settings file was written"); return nil }

	// Untouched since: the earlier bindings come back, and settings changed in the
	// meantime (a byte before the bindings, and the text field, which moves them)
	// are kept.
	exe, path, s := migrated(old, false)
	later := settingsWith(modernOther, "new text")
	later[0x70] = 0x77
	os.WriteFile(path, later, 0600)
	if msg, settled := restore(exe, s, os.Rename); !settled || !strings.HasPrefix(msg, "Saved key bindings were put back as they were before.") {
		t.Fatal(msg)
	}
	want := settingsWith(custom, "new text")
	want[0x70] = 0x77
	if save := folder(t, filepath.Dir(path)); save[settingsFile] != string(want) || save["Profile.ob"] != "progress" || len(save) != 2 {
		t.Fatal("restored file differs")
	}
	// Asked again, there is nothing to do and nothing to say.
	if msg, settled := restore(exe, s, never); msg != "" || !settled {
		t.Fatal(msg)
	}
	// The French layout goes back the same way.
	exe, path, s = migrated(settingsWith(stockFrench, ""), true)
	if msg, settled := restore(exe, s, os.Rename); !settled || !strings.Contains(msg, "put back as they were") || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(stockFrench, "")) {
		t.Fatal(msg)
	}
	// Bindings changed by the player after the migration are the player's.
	mine := modernOther
	mine[4] = 0x06
	for label, now := range map[string][]byte{
		"one binding changed":     settingsWith(mine, ""),
		"the other modern layout": settingsWith(modernFrench, ""),
		"the game's own defaults": settingsWith(stockOther, ""),
	} {
		exe, path, s = migrated(old, false)
		os.WriteFile(path, now, 0600)
		if msg, settled := restore(exe, s, never); !settled || msg != "Saved key bindings have been changed since and were left as they are." || folder(t, filepath.Dir(path))[settingsFile] != string(now) {
			t.Fatalf("%s: %s", label, msg)
		}
	}
	// A file that is no longer a settings file this patcher knows, with no
	// attempt of its own behind it that could have left it so: another version
	// of the game may have written it. It is left alone, and said to be that.
	exe, path, s = migrated(old, false)
	os.WriteFile(path, []byte("something else"), 0600)
	if msg, settled := restore(exe, s, never); !settled || !strings.HasPrefix(msg, "The saved settings are not in a form this patcher knows (") || !strings.HasSuffix(msg, "so the key bindings were left as they are.") ||
		folder(t, filepath.Dir(path))[settingsFile] != "something else" {
		t.Fatal(msg)
	}
	// The settings file has gone: there is nothing to put bindings into, and that
	// is the end of it.
	exe, path, s = migrated(old, false)
	os.Remove(path)
	if msg, settled := restore(exe, s, never); !settled || !strings.Contains(msg, "There is no saved settings file any more") {
		t.Fatal(msg)
	}
	// It is there and cannot be read: nothing is done, and it is worth another try.
	os.Mkdir(path, 0700)
	if msg, settled := restore(exe, s, never); settled || !strings.Contains(msg, "have not been put back yet: the settings file could not be read") {
		t.Fatal(msg)
	}
	// The copy has been altered, replaced by another valid settings file, or
	// removed: it is not used, and the bindings stay.
	for label, tamper := range map[string]func(string){
		"one binding altered in the copy": func(copy string) {
			forged := custom
			forged[0] = 0x2a
			os.WriteFile(copy, settingsWith(forged, ""), 0600)
		},
		"another setting altered in the copy": func(copy string) {
			b := settingsWith(custom, "")
			b[0x70] ^= 1
			os.WriteFile(copy, b, 0600)
		},
		"the copy is not a settings file": func(copy string) { os.WriteFile(copy, []byte("something else"), 0600) },
		"the copy has been removed":       func(copy string) { os.Remove(copy) },
	} {
		exe, path, s = migrated(old, false)
		tamper(filepath.Join(filepath.Dir(exe), s.Backup))
		msg, settled := restore(exe, s, never)
		if !settled || !strings.Contains(msg, "not put back: "+testSettingsBackup+" beside the game executable is missing or is no longer the file that was saved") || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "")) {
			t.Fatalf("%s: %s", label, msg)
		}
	}
	// A record that disagrees with its own copy about the earlier bindings.
	exe, path, s = migrated(old, false)
	s.Original[0] = 0x2a
	if msg, settled := restore(exe, s, never); !settled || !strings.Contains(msg, "no longer the file that was saved") {
		t.Fatal(msg)
	}
	// The swap fails on the way back: unchanged, or put back to what it was just
	// before, and the copy is named either way.
	exe, path, s = migrated(old, false)
	if msg, settled := restore(exe, s, refuse); settled || !strings.Contains(msg, "could not be put back and are as they were (swap refused).") || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "")) {
		t.Fatal(msg)
	}
	calls := 0
	msg, settled := restore(exe, s, func(src, dst string) error {
		if calls++; calls == 1 {
			return removes(src, dst)
		}
		return os.Rename(src, dst)
	})
	if settled || !strings.Contains(msg, "the settings file was left missing and has been put back as it was). Nothing is lost.") || folder(t, filepath.Dir(path))[settingsFile] != string(settingsWith(modernOther, "")) {
		t.Fatal(msg)
	}
	if msg, settled := restore(exe, s, damages); settled || !strings.Contains(msg, "was left damaged, and putting it back failed as well: swap failed). Copy "+testSettingsBackup+" beside the game executable to _Save\\Local Settings.ob by hand, or click Remove XXL 2 Enhanced again, which puts it back: it holds the settings as they were just before.") {
		t.Fatal(msg)
	}
	// The next click does that: the copy from before the fix is the whole of
	// what there is to put back here, and with it the bindings are back.
	if msg, settled := restore(exe, s, os.Rename); !settled || msg != "The settings file, which an earlier attempt had left missing or damaged, was put back from its copy." ||
		s.Removing != testSettingsBackup || folder(t, filepath.Dir(path))[settingsFile] != string(old) {
		t.Fatal(msg)
	}
	// A transaction that replaced nothing has nothing to put back.
	exe, path = gameWithSettings(t, settingsWith(modernOther, ""))
	for _, s := range []*SettingsRecord{nil, {Installed: modernOther}, pendingRecord(false)} {
		if msg, settled := restore(exe, s, never); msg != "" || !settled || len(folder(t, filepath.Dir(path))) != 2 {
			t.Fatal(msg)
		}
	}
	// A step that failed and left its copy: on Restore the bindings are the
	// earlier ones already.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, refuse)
	if msg, settled := restore(exe, s, never); msg != "" || !settled {
		t.Fatal(msg)
	}
	if movementKeys(false) != "W A S D" || movementKeys(true) != "Z Q S D" {
		t.Fatal("movement keys")
	}
}

// Putting bindings back must not be able to lose settings changed since the
// transaction. Where the settings file differs from the original copy in more
// than the bindings, it is copied first, and that copy is what a failed swap
// that cannot be undone points to.
func TestRestoreKeepsACopyOfChangedSettings(t *testing.T) {
	custom := stockOther
	custom[9] = 0x02
	old := settingsWith(custom, "")
	second := settingsFile + ".xxl2fix-" + testTag + "-2.bak"
	never := func(string, string) error { t.Fatal("the settings file was written"); return nil }
	setup := func() (exe, path string, s *SettingsRecord, later []byte) {
		exe, path = gameWithSettings(t, old)
		s = pendingRecord(false)
		migrate(exe, s, os.Rename)
		// Since then the player has changed other settings in the game.
		later = settingsWith(modernOther, "resolution and volume")
		later[0x70] = 0x77
		os.WriteFile(path, later, 0600)
		return
	}
	// The swap destroys the settings file and nothing can put it back: the
	// settings of a moment ago are beside the executable, and the message says so.
	exe, path, s, later := setup()
	msg, settled := restore(exe, s, damages)
	by := folder(t, filepath.Dir(exe))
	if settled || !strings.Contains(msg, "Copy "+second+" beside the game executable to _Save\\Local Settings.ob by hand, or click Remove XXL 2 Enhanced again, which puts it back: it holds the settings as they were just before.") ||
		by[second] != string(later) || by[testSettingsBackup] != string(old) || len(by) != 2 || folder(t, filepath.Dir(path))[settingsFile] != "torn" {
		t.Fatal(msg)
	}
	// The record named that copy before the file was touched, so the next click
	// can do what the message offers: put the copy back, and then the bindings.
	// (An independent review of v0.1.13 found that the next click took the
	// broken file for settings the player had changed, and called removal done.)
	if s.Removing != second || s.RemovingSum != digest(later) || !s.valid() {
		t.Fatalf("%+v", *s)
	}
	want := settingsWith(custom, "resolution and volume")
	want[0x70] = 0x77
	msg, settled = restore(exe, s, os.Rename)
	if !settled || !strings.HasPrefix(msg, "The settings file, which an earlier attempt had left missing or damaged, was put back from its copy. Saved key bindings were put back as they were before.") ||
		folder(t, filepath.Dir(path))[settingsFile] != string(want) || len(folder(t, filepath.Dir(exe))) != 2 {
		t.Fatal(msg)
	}
	// The same with the file left missing, and with a second attempt that cannot
	// write either: the file stays as it is and the copy is named again.
	for label, left := range map[string]func(string){
		"damaged": func(p string) { os.WriteFile(p, []byte("torn"), 0600) },
		"missing": func(p string) { os.Remove(p) },
	} {
		exe, path, s, later = setup()
		restore(exe, s, damages)
		left(path)
		if msg, settled = restore(exe, s, refuse); settled || !strings.Contains(msg, "is missing or damaged and could not be put back (") || !strings.Contains(msg, "Copy "+second+" beside the game executable to _Save\\Local Settings.ob by hand, or click Remove XXL 2 Enhanced again") {
			if label == "damaged" { // a file that is missing is written afresh, which does not go through the replacement
				t.Fatalf("%s: %s", label, msg)
			}
		}
		left(path)
		if msg, settled = restore(exe, s, os.Rename); !settled || folder(t, filepath.Dir(path))[settingsFile] != string(want) {
			t.Fatalf("%s: %s", label, msg)
		}
	}
	// The player clicks Apply instead, the modern controls are installed again,
	// and the settings step finds the file broken: the copy the removal named
	// goes back, not the older one from before the fix, and the bindings in it
	// are the layout already. If it cannot be put back, that copy is the one
	// the message names.
	exe, path, s, later = setup()
	restore(exe, s, damages)
	again := pendingRecord(false)
	again.Backup, again.Before, again.Original, again.Removing, again.RemovingSum = s.Backup, s.Before, s.Original, s.Removing, s.RemovingSum
	if msg, _ = migrate(exe, again, refuse); !again.Pending || again.Removing != second || !strings.Contains(msg, "is missing or damaged and could not be put back (swap refused). Copy "+second+" beside the game executable to _Save\\Local Settings.ob by hand, or click Apply to try again.") ||
		folder(t, filepath.Dir(path))[settingsFile] != "torn" {
		t.Fatal(msg, *again)
	}
	if msg, _ = migrate(exe, again, os.Rename); again.Pending || again.Removing != "" || again.RemovingSum != "" || again.Original != custom || again.Backup != testSettingsBackup ||
		folder(t, filepath.Dir(path))[settingsFile] != string(later) || !strings.Contains(msg, "was put back from its copy. Saved key bindings already use the new layout.") {
		t.Fatal(msg, *again)
	}
	// A copy that is no longer the file that was kept is not put back: the
	// broken file is then nothing the patcher can vouch for a remedy to.
	exe, path, s, later = setup()
	restore(exe, s, damages)
	os.WriteFile(filepath.Join(filepath.Dir(exe), second), []byte("not the copy"), 0600)
	if msg, settled = restore(exe, s, never); !settled || !strings.HasPrefix(msg, "The saved settings are not in a form this patcher knows") || folder(t, filepath.Dir(path))[settingsFile] != "torn" {
		t.Fatal(msg)
	}
	// The record cannot be saved before the swap: the settings file is not touched.
	exe, path, s, later = setup()
	msg, settled = restoreSettings(exe, s, filepath.Dir(exe), testTag, func() error { return errors.New("disk full") }, never)
	if settled || s.Removing != "" || s.RemovingSum != "" || !strings.Contains(msg, "have not been put back yet because the installation record could not be updated (disk full)") || folder(t, filepath.Dir(path))[settingsFile] != string(later) {
		t.Fatal(msg, *s)
	}
	// It goes through: the copy is kept all the same, and named.
	exe, path, s, later = setup()
	msg, settled = restore(exe, s, os.Rename)
	by = folder(t, filepath.Dir(exe))
	if !settled || msg != "Saved key bindings were put back as they were before. The settings as they were just before are kept as "+second+" beside the game executable." ||
		by[second] != string(later) || len(by) != 2 || folder(t, filepath.Dir(path))[settingsFile] != string(want) {
		t.Fatal(msg)
	}
	// The copy cannot be made: nothing is touched.
	exe, path, s, later = setup()
	for _, name := range []string{"-2", "-3", "-4", "-5", "-6", "-7", "-8", "-9"} {
		os.WriteFile(filepath.Join(filepath.Dir(exe), settingsFile+".xxl2fix-"+testTag+name+".bak"), []byte("in the way"), 0600)
	}
	msg, settled = restore(exe, s, func(string, string) error { t.Fatal("swapped without a copy"); return nil })
	if settled || !strings.Contains(msg, "have not been put back yet because a copy of the present settings could not be made first") || folder(t, filepath.Dir(path))[settingsFile] != string(later) {
		t.Fatal(msg)
	}
	// Nothing but the bindings has changed since: the original copy already is
	// everything there is to restore, and no second one is made.
	exe, path = gameWithSettings(t, old)
	s = pendingRecord(false)
	migrate(exe, s, os.Rename)
	if msg, settled = restore(exe, s, os.Rename); !settled || msg != "Saved key bindings were put back as they were before." || len(folder(t, filepath.Dir(exe))) != 1 {
		t.Fatal(msg)
	}
}

// What a receipt may say about the settings and still be acted on.
func TestSettingsRecordValid(t *testing.T) {
	good := SettingsRecord{Installed: modernOther, Backup: testSettingsBackup, Before: digest(nil), Original: stockOther}
	if !good.valid() || !(&SettingsRecord{Pending: true, Installed: modernFrench}).valid() {
		t.Fatal("a record the patcher writes was refused")
	}
	for label, change := range map[string]func(*SettingsRecord){
		"a copy in another folder":                             func(s *SettingsRecord) { s.Backup = "..\\" + testSettingsBackup },
		"a copy in a folder below":                             func(s *SettingsRecord) { s.Backup = "sub/" + testSettingsBackup },
		"a copy with another name":                             func(s *SettingsRecord) { s.Backup = "Profile.ob" },
		"the settings file as its copy":                        func(s *SettingsRecord) { s.Backup = settingsFile },
		"a copy that is not a backup":                          func(s *SettingsRecord) { s.Backup = settingsFile + ".xxl2fix-x.tmp" },
		"a copy named like one but reaching out of the folder": func(s *SettingsRecord) { s.Backup = settingsFile + ".xxl2fix-a/../../other.bak" },
		"the same with backslashes":                            func(s *SettingsRecord) { s.Backup = settingsFile + ".xxl2fix-a\\..\\other.bak" },
		"the executable's backup as the copy":                  func(s *SettingsRecord) { s.Backup = exeName + ".xxl2fix-" + testTag + ".bak" },
		"no checksum":                                          func(s *SettingsRecord) { s.Before = "" },
		"a checksum without a copy":                            func(s *SettingsRecord) { s.Backup = "" },
		"a key id out of range":                                func(s *SettingsRecord) { s.Original[3] = 0x100 },
		"an installed id out of range":                         func(s *SettingsRecord) { s.Installed[13] = 0x1000 },
		"a removal's copy in another folder":                   func(s *SettingsRecord) { s.Removing, s.RemovingSum = "..\\"+testSettingsBackup, digest(nil) },
		"a removal's copy reaching out of the folder": func(s *SettingsRecord) {
			s.Removing, s.RemovingSum = settingsFile+".xxl2fix-a/../../other.bak", digest(nil)
		},
		"a removal's copy that is not a backup": func(s *SettingsRecord) { s.Removing, s.RemovingSum = "Profile.ob", digest(nil) },
		"a removal's copy without a checksum":   func(s *SettingsRecord) { s.Removing = testSettingsBackup },
		"a removal's checksum without a copy":   func(s *SettingsRecord) { s.RemovingSum = digest(nil) },
		"a removal's copy where nothing was replaced": func(s *SettingsRecord) {
			s.Backup, s.Before, s.Removing, s.RemovingSum = "", "", testSettingsBackup, digest(nil)
		},
	} {
		s := good
		change(&s)
		if s.valid() {
			t.Fatal("accepted: ", label)
		}
	}
	// What a removal that stopped half-way, and a step that got as far as the
	// swap, leave in the record.
	half := good
	half.Removing, half.RemovingSum = settingsFile+".xxl2fix-"+testTag+"-2.bak", digest([]byte("x"))
	begun := SettingsRecord{Pending: true, Begun: true, Installed: modernOther, Backup: testSettingsBackup, Before: digest(nil), Original: stockOther}
	if !half.valid() || !begun.valid() {
		t.Fatal("a record the patcher writes was refused")
	}
	// A copy that is named and is not the file that was kept is not used.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, half.Removing), []byte("x"), 0600)
	if string(half.held(dir)) != "x" || good.held(dir) != nil {
		t.Fatal("held")
	}
	os.WriteFile(filepath.Join(dir, half.Removing), []byte("y"), 0600)
	if half.held(dir) != nil {
		t.Fatal("a copy that has changed was used")
	}
	os.Remove(filepath.Join(dir, half.Removing))
	if half.held(dir) != nil {
		t.Fatal("a copy that is gone was used")
	}
}

func TestDescribeSettings(t *testing.T) {
	custom := modernOther
	custom[13] = 0x1e
	unknown := settingsWith(stockOther, "")
	unknown[0x2d] = 7
	for want, settings := range map[string][]byte{
		"Saved settings: none yet.": nil,
		"Saved settings: the key bindings are the new layout. The game is set to run in a window of 1920 x 1080.":               settingsWith(modernOther, ""),
		"Saved settings: the key bindings are the game's original defaults. The game is set to run in a window of 1920 x 1080.": settingsWith(stockFrench, "text"),
		"Saved settings: the key bindings have been customised. The game is set to run in a window of 1920 x 1080.":             settingsWith(custom, ""),
		"Saved settings: 220 bytes, not the version this patcher knows.":                                                        unknown,
		// What the game is set to draw its picture in.
		"Saved settings: the key bindings are the new layout. The game is set to full screen at the display's own resolution.": settingsPicture(false, 0, 0),
		"Saved settings: the key bindings are the new layout. The game is set to full screen at 1280 x 1024.":                  settingsPicture(false, 1280, 1024),
		"Saved settings: the key bindings are the new layout. The game is set to run in a window.":                             settingsPicture(true, 0, 0),
		"Saved settings: the key bindings are the new layout. The game is set to run in a window of 1600 x 900.":               settingsPicture(true, 1600, 900),
		"Saved settings: the key bindings are the new layout. The game is set to full screen at 0 x 1080.":                     settingsPicture(false, 0, 1080),
		"Saved settings: the key bindings are the new layout. The game is set to full screen at 1920 x 0.":                     settingsPicture(false, 1920, 0),
	} {
		exe, _ := gameWithSettings(t, settings)
		if got := describeSettings(exe); got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	for _, k := range []keyTable{modernFrench, stockOther} {
		exe, _ := gameWithSettings(t, settingsWith(k, ""))
		if got := describeSettings(exe); strings.Contains(got, "customised") || strings.Contains(got, "version") {
			t.Fatal(got)
		}
	}
	exe, path := gameWithSettings(t, nil)
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	if got := describeSettings(exe); got != "Saved settings: could not be read." {
		t.Fatal(got)
	}
	// The line goes into the Details text as it is, above the closing line.
	b := mock{}.build()
	d := diagnostics(b, releaseFixes(b, mustAnalyze(t, b)), nil, Options{}, false, nil, "Saved settings: none yet.")
	if !strings.HasSuffix(d, "\nSaved settings: none yet.\n\nPress Ctrl+C to copy diagnostics.") || strings.Contains(d, exe) {
		t.Fatal(d)
	}
}

// The maintainer's own settings file, when supplied: it is of the layout this
// code accepts, and its bindings are the modern layout, which was taken from it.
func TestRealSettingsFile(t *testing.T) {
	p := os.Getenv("XXL2_TEST_SETTINGS")
	if p == "" {
		t.Skip("set XXL2_TEST_SETTINGS to a real Local Settings.ob (not distributed)")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	k, off, e := parseSettings(b)
	if e != nil || k != modernOther || off != 0x8d || len(b) != settingsFixed || !bytes.Equal(b[off:off+56], wantKeys) {
		t.Fatal(k, off, e)
	}
	// Changing the bindings and changing them back gives the same file.
	if !bytes.Equal(withBindings(withBindings(b, off, stockFrench), off, k), b) {
		t.Fatal("round trip")
	}
	// It is set to full screen with no size chosen, as the game sets it itself:
	// the picture is the display at its own resolution.
	if p := pictureIn(b); p != (savedPicture{Read: true}) || !p.atDisplay(2560, 1440) {
		t.Fatalf("%+v", p)
	}
}

func TestSavedPicture(t *testing.T) {
	// The three settings are read from where the serialiser puts them: a byte
	// and two numbers, just before the text field.
	if offSettingsWindow != len(settingsPrefix)+4 || offSettingsSize != offSettingsWindow+1 || offSettingsSize+8 != offSettingsText {
		t.Fatal(offSettingsWindow, offSettingsSize)
	}
	for label, c := range map[string]struct {
		b    []byte
		want savedPicture
	}{
		"full screen, no size":   {settingsPicture(false, 0, 0), savedPicture{Read: true}},
		"full screen, a size":    {settingsPicture(false, 1280, 1024), savedPicture{Read: true, W: 1280, H: 1024}},
		"a window":               {settingsPicture(true, 0, 0), savedPicture{Read: true, Window: true}},
		"a window of a size":     {settingsPicture(true, 1600, 900), savedPicture{Read: true, Window: true, W: 1600, H: 900}},
		"the helper's own":       {settingsWith(stockOther, "name"), savedPicture{Read: true, Window: true, W: 1920, H: 1080}},
		"any non-zero byte":      {func() []byte { b := settingsPicture(false, 0, 0); b[offSettingsWindow] = 0x80; return b }(), savedPicture{Read: true, Window: true}},
		"width only":             {settingsPicture(false, 1920, 0), savedPicture{Read: true, W: 1920}},
		"height only":            {settingsPicture(false, 0, 1080), savedPicture{Read: true, H: 1080}},
		"numbers too big to be":  {settingsPicture(false, 0xFFFFFFFF, 0x80000000), savedPicture{Read: true, W: 0xFFFFFFFF, H: 0x80000000}},
		"another version":        {func() []byte { b := settingsPicture(false, 0, 0); b[0x2d] = 7; return b }(), savedPicture{}},
		"cut short":              {settingsPicture(false, 0, 0)[:150], savedPicture{}},
		"not settings":           {[]byte("something else"), savedPicture{}},
		"nothing":                {nil, savedPicture{}},
		"bindings not plausible": {func() []byte { b := settingsPicture(false, 0, 0); b[len(b)-settingsTail-1] = 1; return b }(), savedPicture{}},
	} {
		if got := pictureIn(c.b); got != c.want {
			t.Errorf("%s: %+v, want %+v", label, got, c.want)
		}
	}

	// Full screen at the resolution of the display: said by the settings when
	// they hold no size, or the size the display has now. Nothing else counts.
	for label, c := range map[string]struct {
		p    savedPicture
		w, h int
		want bool
	}{
		"no size":                      {savedPicture{Read: true}, 1920, 1200, true},
		"the size the display has":     {savedPicture{Read: true, W: 1920, H: 1200}, 1920, 1200, true},
		"another size":                 {savedPicture{Read: true, W: 1920, H: 1080}, 1920, 1200, false},
		"same width only":              {savedPicture{Read: true, W: 1920, H: 1080}, 1920, 1200, false},
		"same height only":             {savedPicture{Read: true, W: 1600, H: 1200}, 1920, 1200, false},
		"width and height changed":     {savedPicture{Read: true, W: 1200, H: 1920}, 1920, 1200, false},
		"width only saved":             {savedPicture{Read: true, W: 1920}, 1920, 1200, false},
		"height only saved":            {savedPicture{Read: true, H: 1200}, 1920, 1200, false},
		"a window":                     {savedPicture{Read: true, Window: true}, 1920, 1200, false},
		"a window as big":              {savedPicture{Read: true, Window: true, W: 1920, H: 1200}, 1920, 1200, false},
		"nothing read":                 {savedPicture{}, 1920, 1200, false},
		"nothing read, sizes agree":    {savedPicture{W: 1920, H: 1200}, 1920, 1200, false},
		"no size, display unknown":     {savedPicture{Read: true}, 0, 0, true}, // true of any display; the line needs a size anyway
		"a size, display unknown":      {savedPicture{Read: true, W: 1920, H: 1200}, 0, 0, false},
		"a size, display negative":     {savedPicture{Read: true, W: 0xFFFFFFFF, H: 0xFFFFFFFF}, -1, -1, false},
		"half a size, half a display":  {savedPicture{Read: true, H: 1200}, 0, 1200, false},
		"the other half":               {savedPicture{Read: true, W: 1920}, 1920, 0, false},
		"a size beyond 32 bits signed": {savedPicture{Read: true, W: 0x80000000, H: 1200}, 1920, 1200, false},
	} {
		if got := c.p.atDisplay(c.w, c.h); got != c.want {
			t.Errorf("%s: %v", label, got)
		}
	}

	// From the folder of a game: nothing there, nothing readable, something else.
	for label, c := range map[string]struct {
		settings []byte
		want     savedPicture
	}{
		"no settings file":    {nil, savedPicture{}},
		"full screen":         {settingsPicture(false, 0, 0), savedPicture{Read: true}},
		"a window":            {settingsPicture(true, 1280, 720), savedPicture{Read: true, Window: true, W: 1280, H: 720}},
		"not a settings file": {[]byte("something else"), savedPicture{}},
	} {
		exe, path := gameWithSettings(t, c.settings)
		if got := pictureSaved(exe); got != c.want {
			t.Errorf("%s: %+v", label, got)
		}
		if b, _ := os.ReadFile(path); string(b) != string(c.settings) {
			t.Errorf("%s: the settings file was written", label)
		}
	}
	exe, path := gameWithSettings(t, nil)
	if e := os.Mkdir(path, 0700); e != nil {
		t.Fatal(e)
	}
	if got := pictureSaved(exe); got != (savedPicture{}) {
		t.Fatal(got)
	}
	// Nothing read: nothing said in Details.
	if (savedPicture{}).describe() != "" || (savedPicture{Window: true, W: 5, H: 5}).describe() != "" {
		t.Fatal("a sentence about settings that were not read")
	}
}

// Whatever the bytes, parsing must not panic, and a file that parses must come
// out of a change of bindings the same size, parsing to the new bindings at the
// same place, with every other byte as it was.
func FuzzSettings(f *testing.F) {
	f.Add(settingsWith(stockOther, ""))
	f.Add(settingsWith(modernFrench, "text"))
	f.Add(settingsWith(stockOther, "")[:100])
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		k, off, e := parseSettings(b)
		p := pictureIn(b)
		if e != nil {
			if p != (savedPicture{}) || p.describe() != "" {
				t.Fatalf("a picture from settings that do not parse: %+v", p)
			}
			return
		}
		if !p.Read || p.Window != (b[len(settingsPrefix)+4] != 0) || p.W != u32(b, len(settingsPrefix)+5) || p.H != u32(b, len(settingsPrefix)+9) || p.describe() == "" {
			t.Fatalf("picture %+v", p)
		}
		if off < len(settingsPrefix) || off+56+settingsTail != len(b) || u32(b, off-4) != 14 || !bytes.Equal(b[off:off+56], k.bytes()) {
			t.Fatalf("accepted with bindings at %#x in %d bytes", off, len(b))
		}
		for _, want := range []keyTable{modernOther, modernFrench, stockOther} {
			out := withBindings(b, off, want)
			got, at, e := parseSettings(out)
			if e != nil || got != want || at != off || len(out) != len(b) || !bytes.Equal(out[:off], b[:off]) || !bytes.Equal(out[off+56:], b[off+56:]) {
				t.Fatalf("after a change of bindings: %v at %#x: %v", got, at, e)
			}
		}
	})
}
