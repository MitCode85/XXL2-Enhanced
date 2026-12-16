package main

import (
	"bytes"
	"errors"
	"slices"
)

// What one click does, apart from the window. guard reports whether the game is
// running; replace swaps a prepared file into place.

// openStep reports whether the saved key bindings have still to be dealt with:
// the record says so, and the executable has the modern default tables. The
// second half is read from the executable because that is what the step goes
// with: a record left by an Apply that never replaced the executable asks for
// nothing.
func openStep(st installState, b []byte) bool {
	return st.settings != nil && st.settings.Pending && controlsStatus(b).Status == applied
}

// settingsStep deals with the saved key bindings for an installation whose
// settings record is pending, and stores the record again. The game must not be
// running: it writes the settings file itself when it exits.
func settingsStep(path string, r *Record, guard func() error, replace func(string, string) error) string {
	if e := guard(); e != nil {
		return "The saved key bindings have not been replaced yet. " + e.Error() + " Then click Apply to finish."
	}
	dir := backupDir(path)
	save := func() error { return writeRecord(dir, *r, replace) }
	note := migrateSettings(path, r.Settings, dir, r.tag(), save, replace)
	if e := save(); e != nil {
		if now := readRecord(dir); now == nil {
			// Two failures in a row: the update, and putting the record back.
			note += " The installation record was lost (" + e.Error() + "). The game as it was found is still kept in the " + backupFolder + " folder."
		} else if !r.Settings.Pending {
			note += " The installation record could not be updated (" + e.Error() + "), so the patcher will offer this step once more; it will find it done."
		}
	}
	return note
}

// applyAll is one click on Apply. A settings step left over from the last Apply
// is tried again first. Then, if anything is to be installed, the executable is
// replaced; and if that installs the default controls, the saved key bindings are
// replaced with the layout for the keyboard in use. It returns the record that
// now describes the installation, and what to tell the user about the settings.
//
// The saved bindings are touched only by the transaction that installs the
// default tables, or by finishing that transaction's settings step later. An
// executable that already has the modern tables and no open step is taken to
// have had its bindings replaced.
func applyAll(path string, old, out []byte, names []string, st installState, french bool, guard func() error, replace func(string, string) error) (Record, string, error) {
	if e := guard(); e != nil {
		return Record{}, "", e
	}
	// Everything below goes by old: which step is open, what is installed. The
	// caller read it before it took the lock on the game folder, so it is read
	// again here, with the lock held. The executable's own replacement compares
	// before it writes; the settings step had no such check, and a game put back
	// by the store in between would have had its saved bindings replaced for
	// controls it no longer has.
	if now, e := readRegular(path); e != nil || !bytes.Equal(now, old) {
		return Record{}, "", errors.New("the game executable changed while this was being prepared; nothing was changed")
	}
	note := ""
	if openStep(st, old) {
		// The step is recorded in the installation record, which a game patched
		// by an earlier version has still to be given.
		r, e := enroll(path, st, replace)
		if e != nil {
			return r, "", e
		}
		note = settingsStep(path, &r, guard, replace)
		st = survey(path, old) // the step has changed what is recorded
	}
	if len(names) == 0 {
		r := Record{}
		if st.rec != nil {
			r = *st.rec
		}
		return r, note, nil
	}
	var settings *SettingsRecord
	installs := slices.Contains(names, controlsName)
	if installs {
		settings = &SettingsRecord{Pending: true, Installed: modernOther}
		if french {
			settings.Installed = modernFrench
		}
	}
	r, e := installFix(path, old, out, names, settings, st, replace)
	if e != nil {
		return r, note, e
	}
	if installs {
		note = settingsStep(path, &r, guard, replace)
	}
	return r, note, nil
}

// removeAll is one click on Remove XXL 2 Enhanced: the executable as it was
// found, and the key bindings from before the fix if the patcher replaced them
// and they have not been changed since. done reports whether removal is
// finished. When it is not, the executable is back and the saved key bindings
// are still to be dealt with; the record says so, and another click finishes it.
func removeAll(path string, st installState, guard func() error, replace func(string, string) error) (note string, done bool, e error) {
	if e = guard(); e != nil {
		return "", false, e
	}
	r, e := removeFix(path, st, replace)
	if e != nil {
		return "", false, e
	}
	dir := backupDir(path)
	if r.Settings != nil && r.Settings.Backup != "" {
		if e = guard(); e != nil {
			return "The saved key bindings were left as they are for now. " + e.Error(), false, nil
		}
		settled := false
		save := func() error { return writeRecord(dir, r, replace) }
		if note, settled = restoreSettings(path, r.Settings, dir, r.tag(), save, replace); !settled {
			return note, false, nil
		}
	}
	r.Status, r.Current, r.Next, r.Settings, r.Outside = statusRemoved, r.Baseline, "", nil, false
	if e = writeRecord(dir, r, replace); e != nil {
		if note != "" {
			note += " "
		}
		return note + "The installation record could not be updated (" + e.Error() + "), so the patcher will offer to finish removal once more; it will find it done.", false, nil
	}
	return note, true, nil
}
