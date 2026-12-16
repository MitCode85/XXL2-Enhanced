package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// What versions before 0.1.12 did on Apply and Restore backup, kept here so
// that tests can make exactly the files those versions left behind: a backup of
// the executable and a receipt for every Apply, in the backup folder (0.1.10 and
// 0.1.11) or, moved there by asBefore, beside the executable (up to 0.1.9). The
// bodies are the ones those versions shipped, without their handling of a
// failed replacement.

func (r Receipt) tag() string {
	return strings.TrimSuffix(strings.TrimPrefix(r.Backup, exeName+".xxl2fix-"), ".bak")
}

func earlierApply(path string, old, new []byte, names []string, settings *SettingsRecord, replace func(string, string) error) (Receipt, error) {
	r := Receipt{Version: "0.1.11-beta", Before: digest(old), After: digest(new), Fixes: names, Time: time.Now().UTC(), Settings: settings, dir: backupDir(path)}
	r.Backup = filepath.Base(path) + ".xxl2fix-" + r.Time.Format(stamp) + ".bak"
	backup := filepath.Join(r.dir, r.Backup)
	if r.Before == r.After {
		return r, fmt.Errorf("no changes")
	}
	if e := verify(path, r.Before); e != nil {
		return r, e
	}
	tmp, e := tempVerified(filepath.Dir(path), new)
	if e != nil {
		return r, e
	}
	defer os.Remove(tmp)
	if e = os.MkdirAll(r.dir, 0700); e != nil {
		return r, e
	}
	if e = writeNew(backup, old); e != nil {
		return r, e
	}
	record, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return r, e
	}
	if e = writeNew(backup+".json", record); e != nil {
		return r, e
	}
	if e = replace(tmp, path); e != nil {
		return r, e
	}
	return r, verify(path, r.After)
}

func earlierSave(r Receipt, replace func(string, string) error) error {
	record, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	name := filepath.Join(r.dir, r.Backup+".json")
	old, e := readRegular(name)
	switch {
	case os.IsNotExist(e):
		return putBack(name, record, replace)
	case e != nil:
		return e
	case bytes.Equal(old, record):
		return nil
	}
	_, e = swapFile("receipt", name, old, record, replace)
	return e
}

// earlierFind is the receipt those versions went by: the newest one that
// describes this very executable and whose backup is intact.
func earlierFind(path, hash string) (Receipt, error) {
	type found struct{ dir, name string }
	var all []found
	prefix := strings.ToLower(filepath.Base(path) + ".xxl2fix-")
	for _, dir := range []string{backupDir(path), filepath.Dir(path)} {
		entries, _ := os.ReadDir(dir)
		for _, d := range entries {
			if n := d.Name(); strings.HasPrefix(strings.ToLower(n), prefix) && strings.HasSuffix(n, ".bak.json") {
				all = append(all, found{dir, n})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].name > all[j].name })
	for _, f := range all {
		b, e := os.ReadFile(filepath.Join(f.dir, f.name))
		if e != nil {
			continue
		}
		var r Receipt
		if json.Unmarshal(b, &r) != nil || r.After != hash || r.Before == r.After || r.Backup != strings.TrimSuffix(f.name, ".json") {
			continue
		}
		if verify(filepath.Join(f.dir, r.Backup), r.Before) == nil {
			r.dir = f.dir
			return r, nil
		}
	}
	return Receipt{}, fmt.Errorf("no verified backup matches the current executable")
}

// earlierRestore is one click on Restore backup as it was: one step back.
func earlierRestore(t *testing.T, path string) {
	t.Helper()
	now, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	r, e := earlierFind(path, digest(now))
	if e != nil {
		t.Fatal(e)
	}
	b, e := readRegular(filepath.Join(r.dir, r.Backup))
	if e != nil || digest(b) != r.Before {
		t.Fatal("backup changed: ", e)
	}
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
}

func earlierSettingsStep(path string, r *Receipt, guard func() error, replace func(string, string) error) string {
	if e := guard(); e != nil {
		return "The saved key bindings have not been replaced yet. " + e.Error() + " Then click Apply to finish."
	}
	save := func() error { return earlierSave(*r, replace) }
	note := migrateSettings(path, r.Settings, r.dir, r.tag(), save, replace)
	save()
	return note
}

// earlierApplyAll is one click on Apply as 0.1.11 did it.
func earlierApplyAll(path string, old, out []byte, names []string, cur *Receipt, french bool, guard func() error, replace func(string, string) error) (*Receipt, string, error) {
	if e := guard(); e != nil {
		return cur, "", e
	}
	note := ""
	var record *SettingsRecord
	if cur != nil && cur.Settings != nil && cur.Settings.Pending {
		note = earlierSettingsStep(path, cur, guard, replace)
		if cur.Settings.Pending && len(names) > 0 {
			carried := *cur.Settings
			record = &carried
		}
	}
	if len(names) == 0 {
		return cur, note, nil
	}
	installs := slices.Contains(names, controlsName)
	if installs {
		record = &SettingsRecord{Pending: true, Installed: modernOther}
		if french {
			record.Installed = modernFrench
		}
	}
	r, e := earlierApply(path, old, out, names, record, replace)
	if e != nil {
		return cur, note, e
	}
	if installs {
		note = earlierSettingsStep(path, &r, guard, replace)
	}
	return &r, note, nil
}

// asBefore moves everything in the backup folder to where versions up to 0.1.9
// wrote it, beside the executable, and removes the folder. The file names and
// the receipts are the same in both places.
func asBefore(t *testing.T, exe string) {
	t.Helper()
	dir := backupDir(exe)
	es, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range es {
		if e = os.Rename(filepath.Join(dir, x.Name()), filepath.Join(filepath.Dir(exe), x.Name())); e != nil {
			t.Fatal(e)
		}
	}
	if e = os.Remove(dir); e != nil {
		t.Fatal(e)
	}
}
