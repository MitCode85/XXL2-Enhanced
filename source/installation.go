package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// One installation, one way back. The first time the patcher changes a game it
// keeps a copy of the executable exactly as it found it, the baseline, and from
// then on Remove XXL 2 Enhanced puts that copy back, however many times Apply has
// run in between. The baseline is the game as found, not a factory original: a
// fix or mod that was there before stays in it.
//
// Two files in the backup folder carry this:
//
//	baseline-<SHA-256>.exe   the executable as found; written once, never overwritten
//	receipt.json             the installation record: which baseline belongs to
//	                         this game, the executable the patcher last left, and
//	                         what was done about the saved key bindings
//
// Neither is believed on its own. The record counts only when the executable
// on disk is the one it names, and the baseline only when its contents hash to
// its name. Whether a fix is installed is still read from the executable alone;
// the record only says where the way back is.
//
// Versions before 0.1.12 kept a backup and a receipt for every Apply. Those
// files are read, to find the executable from before the first of them, and
// are never changed or deleted.

const (
	recordName   = "receipt.json"
	recordSchema = 1
	stamp        = "20060102T150405.000000000Z"
)

// What the patcher was last doing to an installation.
const (
	statusInstalled = "installed" // Apply finished
	statusApplying  = "applying"  // Apply had written the record; Next is the executable it was writing
	statusRemoving  = "removing"  // removal began: the executable may be back already, the saved key bindings not yet
	statusRemoved   = "removed"   // removal finished
)

// Record is receipt.json.
type Record struct {
	Schema       int
	Version      string          // the patcher version that wrote the record
	Baseline     string          // SHA-256 of the executable as found; empty when no copy of it exists
	BaselineFile string          // that copy, in the same folder
	Current      string          // SHA-256 of the executable as the patcher last left it
	Status       string          // installed, applying, removing or removed
	Next         string          `json:",omitempty"` // the executable being written while Status is applying or removing
	Outside      bool            `json:",omitempty"` // something else changed the executable after the baseline was taken
	Settings     *SettingsRecord `json:",omitempty"` // the saved key bindings: the earlier ones, the ones installed, and whether that step is open
	Fixes        []string        `json:",omitempty"` // what the last Apply installed
	Time         time.Time
}

// tag is the time stamp a transaction's copies of the settings file are named with.
func (r Record) tag() string { return r.Time.Format(stamp) }

func baselineName(hash string) string { return "baseline-" + hash + ".exe" }

func isHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// readRecord returns the installation record in the backup folder, or nil when
// there is none or it is not one this version wrote.
func readRecord(dir string) *Record {
	full := filepath.Join(dir, recordName)
	st, e := os.Lstat(full)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return nil
	}
	b, e := os.ReadFile(full)
	if e != nil {
		return nil
	}
	var r Record
	if json.Unmarshal(b, &r) != nil || r.Schema != recordSchema || !isHash(r.Current) || r.Next != "" && !isHash(r.Next) {
		return nil
	}
	switch r.Status {
	case statusInstalled, statusApplying, statusRemoving, statusRemoved:
	default:
		return nil
	}
	if !(r.Baseline == "" && r.BaselineFile == "") && !(isHash(r.Baseline) && r.BaselineFile == baselineName(r.Baseline)) {
		return nil
	}
	if r.Settings != nil && !r.Settings.valid() {
		r.Settings = nil // not something this patcher wrote: the executable can still be put back
	}
	return &r
}

// writeRecord stores the installation record. A record that exists is swapped
// like the settings file, so a write that fails and removes or damages it is
// undone at once from the record as it was.
func writeRecord(dir string, r Record, replace func(string, string) error) error {
	record, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	name := filepath.Join(dir, recordName)
	old, e := readRegular(name)
	switch {
	case os.IsNotExist(e):
		return putBack(name, record, replace)
	case e != nil:
		return e
	case string(old) == string(record):
		return nil
	}
	_, e = swapFile("installation record", name, old, record, replace)
	return e
}

// keepCopy stores b in the folder under a name made of the prefix and its
// SHA-256. A file of that name that holds b already is used as it is; one that
// holds anything else is left alone and reported, never overwritten.
func keepCopy(dir, prefix string, b []byte) (name string, created bool, e error) {
	hash := digest(b)
	name = prefix + hash + ".exe"
	full := filepath.Join(dir, name)
	have, e := readRegular(full)
	switch {
	case e == nil && digest(have) == hash:
		return name, false, nil
	case e == nil:
		return name, false, fmt.Errorf("%s in the %s folder does not hold what its name says, and the patcher never overwrites it; move it somewhere else and try again", name, backupFolder)
	case !os.IsNotExist(e):
		return name, false, e
	}
	if e = writeNew(full, b); e == nil {
		if e = verify(full, hash); e != nil {
			os.Remove(full)
		}
	}
	return name, e == nil, e
}

// ownMarks lists what in an executable only this patcher writes. The low frame
// rate workaround, the gameplay update fix, the 4 GB flag and the aspect ratio
// are not among them: other people write those same bytes, by hand or with a
// script, so they say nothing about who was here.
func ownMarks(b []byte) []string {
	p, e := parsePE(b)
	if e != nil {
		return nil
	}
	var m []string
	if p.keyboardImport(p.pollSlots()).Status == applied {
		m = append(m, "keyboard import redirect")
	}
	if status, _, _ := p.modifiers(); status == applied {
		m = append(m, "modifier-key correction")
	}
	if _, own := p.request(); own {
		m = append(m, "timer request")
	}
	if _, count, e := addedSections(p); e != nil || count > 0 {
		m = append(m, "added sections")
	}
	if controlsStatus(b).Status == applied {
		m = append(m, "modern default-control tables")
	}
	return m
}

// installState is what the files on disk say about one installation.
type installState struct {
	hash        string          // SHA-256 of the executable
	marks       []string        // what in it only this patcher writes
	rec         *Record         // the installation record, when it names this very executable
	found       bool            // the executable is as found: nothing of XXL 2 Enhanced to remove
	unfinished  bool            // a removal put the executable back and has still to deal with the saved key bindings
	base        string          // SHA-256 of the executable as found, when a verified copy of it exists
	baseAt      string          // where that copy is
	earlier     bool            // the copy is a backup made by a version before 0.1.12, not yet in the folder as a baseline
	outside     bool            // removal would also undo a change this patcher did not make: it asks first
	caution     string          // why, in a sentence
	reason      string          // why there is nothing to go back to, when there is not
	settings    *SettingsRecord // what is recorded about the saved key bindings
	settingsDir string          // the folder the copy of the settings file is in
}

// removable reports whether Remove XXL 2 Enhanced has something to do and the
// means to do it.
func (st installState) removable() bool {
	return st.unfinished || !st.found && st.base != ""
}

// link is one recorded transaction: it turned the executable before into the
// executable after, and kept a copy of the first.
type link struct {
	before, after string
	at            string          // where the copy of before was kept
	settings      *SettingsRecord // what the transaction recorded about the saved key bindings
	dir           string          // the folder its files are in
	when          time.Time
}

// earlierReceipts reads the receipts versions before 0.1.12 left, in the backup
// folder and beside the executable. They are records of something done and are
// taken as that: the backups they name are checked only when one is to be used.
func earlierReceipts(path string) []Receipt {
	var out []Receipt
	prefix := strings.ToLower(filepath.Base(path) + ".xxl2fix-")
	for _, dir := range []string{backupDir(path), filepath.Dir(path)} {
		entries, _ := os.ReadDir(dir) // no such folder: nothing in it
		for _, d := range entries {
			n := d.Name()
			if !strings.HasPrefix(strings.ToLower(n), prefix) || !strings.HasSuffix(n, ".bak.json") {
				continue
			}
			full := filepath.Join(dir, n)
			st, e := os.Lstat(full)
			if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
				continue
			}
			b, e := os.ReadFile(full)
			if e != nil {
				continue
			}
			var r Receipt
			if json.Unmarshal(b, &r) != nil || !isHash(r.Before) || !isHash(r.After) || r.Before == r.After || r.Backup != strings.TrimSuffix(n, ".json") {
				continue
			}
			if r.Settings != nil && !r.Settings.valid() {
				r.Settings = nil
			}
			r.dir = dir
			out = append(out, r)
		}
	}
	return out
}

// origin follows recorded transactions back from the executable with the given
// hash, through every one that led to it. produced reports whether any of them
// wrote this executable. roots are the executables none of them wrote, the
// places the game can have started from, each with where copies of it were
// kept. reach is every transaction on the way.
func origin(hash string, links []link) (produced bool, roots map[string][]string, reach []link) {
	made := map[string]bool{}
	for _, l := range links {
		made[l.after] = true
	}
	seen := map[string]bool{hash: true}
	for queue := []string{hash}; len(queue) > 0; queue = queue[1:] {
		for _, l := range links {
			if l.after != queue[0] {
				continue
			}
			reach = append(reach, l)
			if !seen[l.before] {
				seen[l.before] = true
				queue = append(queue, l.before)
			}
		}
	}
	roots = map[string][]string{}
	for _, l := range reach {
		if !made[l.before] {
			roots[l.before] = append(roots[l.before], l.at)
		}
	}
	return made[hash], roots, reach
}

// asFound picks, among the places the game can have started from, the one that
// is still on disk, is the file its receipt says, and has nothing of the
// XXL 2 Enhanced in it. The oldest file is not taken on trust: a backup that
// carries the fix already was made by a version that kept no record, and is
// not the game as found.
func asFound(roots map[string][]string) (hash, at, reason string) {
	var hashes []string
	for h := range roots {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	type copyOf struct{ hash, at string }
	var clean []copyOf
	patched := 0
	for _, h := range hashes {
		for _, p := range roots[h] {
			b, e := readRegular(p)
			if e != nil || digest(b) != h {
				continue
			}
			if len(ownMarks(b)) > 0 {
				patched++
			} else {
				clean = append(clean, copyOf{h, p})
			}
			break
		}
	}
	switch {
	case len(clean) == 1:
		return clean[0].hash, clean[0].at, ""
	case len(clean) > 1:
		return "", "", "more than one earlier backup could be the game as it was found, and the patcher does not choose between them"
	case patched > 0:
		return "", "", "the oldest backup an earlier version kept already has this patcher's changes in it, so no copy of the game from before them exists"
	}
	return "", "", "the backup an earlier version made of the game as it was found is missing or is no longer that file"
}

// bindingsOf gathers what the transactions on the way recorded about the saved
// key bindings: a step still open on the present executable, and the copy of
// the settings file made by the first transaction that replaced them.
func bindingsOf(hash string, reach []link) (*SettingsRecord, string) {
	var open, first *link
	for i := range reach {
		l := &reach[i]
		if l.settings == nil {
			continue
		}
		if l.after == hash && l.settings.Pending && (open == nil || l.when.After(open.when)) {
			open = l
		}
		if l.settings.Backup != "" && l.settings.kept(l.dir) != nil && (first == nil || l.when.Before(first.when)) {
			first = l
		}
	}
	switch {
	case open != nil && (open.settings.Backup != "" || first == nil):
		s := *open.settings
		return &s, open.dir
	case open != nil:
		s := *open.settings
		s.Backup, s.Before, s.Original = first.settings.Backup, first.settings.Before, first.settings.Original
		return &s, first.dir
	case first != nil:
		s := *first.settings
		s.Pending = false
		return &s, first.dir
	}
	return nil, ""
}

// lonelyBaseline returns the one baseline in the folder, when there is exactly
// one, it is the file its name says, and it has nothing of XXL 2 Enhanced in it.
func lonelyBaseline(dir string) (hash, at string) {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, d := range entries {
		name := d.Name()
		h := strings.TrimSuffix(strings.TrimPrefix(name, "baseline-"), ".exe")
		if name != baselineName(h) || !isHash(h) {
			continue
		}
		n++
		hash, at = h, filepath.Join(dir, name)
	}
	if n != 1 {
		return "", ""
	}
	if b, e := readRegular(at); e != nil || digest(b) != hash || len(ownMarks(b)) > 0 {
		return "", ""
	}
	return hash, at
}

const (
	cautionOutside = "The game executable has been changed by something other than this patcher since XXL 2 Enhanced was installed."
	cautionNoRec   = "The installation record is missing. The one copy of the game as found in the " + backupFolder + " folder is taken to belong to this game."
)

// survey works out where an installation stands from the executable and the
// files kept for it. It writes nothing.
func survey(path string, b []byte) installState {
	st := installState{hash: digest(b), marks: ownMarks(b)}
	dir := backupDir(path)
	rec := readRecord(dir)
	recAt := ""
	if rec != nil && rec.Baseline != "" {
		recAt = filepath.Join(dir, rec.BaselineFile)
	}
	// The record names this very executable: the patcher left it like this.
	if rec != nil && (st.hash == rec.Current || st.hash == rec.Next) {
		st.rec, st.settings, st.settingsDir = rec, rec.Settings, dir
		if st.hash == rec.Baseline {
			st.found, st.unfinished = true, rec.Status == statusRemoving
		}
		if rec.Outside {
			st.outside, st.caution = true, cautionOutside
		}
		switch {
		case rec.Baseline == "":
			st.reason = "no copy of the game from before XXL 2 Enhanced exists for this installation"
		case verify(recAt, rec.Baseline) != nil:
			// The whole name is 77 characters without a break; its beginning finds it.
			st.reason = "the copy of the game as found (" + rec.BaselineFile[:17] + "...) is missing from the " + backupFolder + " folder or is no longer the file that was kept"
		default:
			st.base, st.baseAt = rec.Baseline, recAt
		}
		return st
	}
	// Otherwise: did a recorded transaction write it? Earlier versions' receipts
	// say, and so does the record when an earlier version has run since.
	var links []link
	for _, r := range earlierReceipts(path) {
		links = append(links, link{r.Before, r.After, filepath.Join(r.dir, r.Backup), r.Settings, r.dir, r.Time})
	}
	if recAt != "" {
		for _, after := range []string{rec.Current, rec.Next} {
			if after != "" && after != rec.Baseline {
				links = append(links, link{rec.Baseline, after, recAt, rec.Settings, dir, rec.Time})
			}
		}
	}
	if produced, roots, reach := origin(st.hash, links); produced {
		if st.base, st.baseAt, st.reason = asFound(roots); st.base != "" {
			st.earlier = st.baseAt != recAt
			st.settings, st.settingsDir = bindingsOf(st.hash, reach)
		}
		return st
	}
	// Nothing recorded wrote it. Without anything of the fix in it, it is the
	// game as found: a new installation, or one put back by the store or by hand.
	if len(st.marks) == 0 {
		st.found = true
		if rec != nil && rec.Baseline == st.hash {
			// The very file this installation started from: what was recorded about
			// the saved key bindings still holds if the fix is installed again.
			st.settings, st.settingsDir = rec.Settings, dir
		}
		return st
	}
	// It has the fix in it and is not a file the patcher wrote: something else
	// has changed it since. The way back, if there is one, is asked about first.
	if recAt != "" && verify(recAt, rec.Baseline) == nil {
		st.base, st.baseAt, st.outside, st.caution = rec.Baseline, recAt, true, cautionOutside
		st.settings, st.settingsDir = rec.Settings, dir
		return st
	}
	if rec == nil {
		if st.base, st.baseAt = lonelyBaseline(dir); st.base != "" {
			st.outside, st.caution = true, cautionNoRec
			return st
		}
	}
	st.reason = "no copy of the game from before XXL 2 Enhanced was found"
	return st
}

// adopt brings what an earlier version kept into the backup folder under the
// names this version uses: the executable as found, as a baseline, and the copy
// of the settings file. Nothing is moved or deleted. made collects the files
// it created.
func adopt(dir string, st *installState, made *[]string) error {
	if st.earlier {
		b, e := readRegular(st.baseAt)
		if e != nil || digest(b) != st.base {
			return fmt.Errorf("the earlier backup of the game as it was found is missing or has changed, so nothing was changed")
		}
		name, created, e := keepCopy(dir, "baseline-", b)
		if e != nil {
			return e
		}
		if created {
			*made = append(*made, filepath.Join(dir, name))
		}
		st.baseAt, st.earlier = filepath.Join(dir, name), false
	}
	if s := st.settings; s != nil && s.Backup != "" && st.settingsDir != dir {
		if kept := s.kept(st.settingsDir); kept != nil {
			tag := strings.TrimSuffix(strings.TrimPrefix(s.Backup, settingsFile+".xxl2fix-"), ".bak")
			_, missing := os.Lstat(filepath.Join(dir, settingsFile+".xxl2fix-"+tag+".bak"))
			name, e := backupSettings(dir, tag, kept)
			if e != nil {
				return fmt.Errorf("the earlier copy of the settings file could not be brought into the %s folder (%w), so nothing was changed", backupFolder, e)
			}
			if os.IsNotExist(missing) {
				*made = append(*made, filepath.Join(dir, name))
			}
			copied := *s
			copied.Backup = name
			st.settings = &copied
		}
		st.settingsDir = dir
	}
	return nil
}

// carried is the settings record a transaction leaves: its own when it deals
// with the saved key bindings, with the copy of the earlier settings an earlier
// transaction made kept in it; otherwise what was recorded before.
func carried(own, before *SettingsRecord) *SettingsRecord {
	if own == nil {
		return before
	}
	s := *own
	if s.Backup == "" && before != nil && before.Backup != "" {
		s.Backup, s.Before, s.Original = before.Backup, before.Before, before.Original
		// A removal that stopped half-way may have named the copy to put back if
		// the settings file is found broken; that holds until the file is seen
		// whole again, whichever button is clicked next.
		s.Removing, s.RemovingSum = before.Removing, before.RemovingSum
	}
	return &s
}

// inBackups names a file in the backup folder for a message.
func inBackups(name string) string { return filepath.Join(backupFolder, name) }

// installFix replaces the executable. The first time for an installation it keeps
// the executable as found, the baseline; later it keeps a copy of the
// executable as it is only until the new one has been verified. The record is
// on disk before the executable is touched, so an Apply that gets no further
// leaves a record that says what it was doing. settings is what this
// transaction is going to do about the saved key bindings, or nil.
func installFix(path string, old, new []byte, names []string, settings *SettingsRecord, st installState, replace func(string, string) error) (Record, error) {
	r := Record{Schema: recordSchema, Version: version, Current: digest(old), Next: digest(new), Status: statusApplying, Outside: st.outside, Fixes: names, Time: time.Now().UTC()}
	if r.Current == r.Next {
		return r, fmt.Errorf("no changes")
	}
	if e := verify(path, r.Current); e != nil {
		return r, e
	}
	// The new executable is prepared beside the old one, where it can be swapped in.
	tmp, e := tempVerified(filepath.Dir(path), new)
	if e != nil {
		return r, e
	}
	defer os.Remove(tmp)
	dir := backupDir(path)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return r, fmt.Errorf("the %s folder could not be created in the game directory, so nothing was changed: %w", backupFolder, e)
	}
	recordAt := filepath.Join(dir, recordName)
	before, be := readRegular(recordAt) // the record as it is, to put back if nothing comes of this
	if be != nil && !os.IsNotExist(be) {
		return r, fmt.Errorf("the installation record could not be read, so nothing was changed: %w", be)
	}
	var made []string // what this transaction puts into the folder
	// undo takes away again what was written for a change that did not happen.
	undo := func() {
		for _, f := range made {
			os.Remove(f)
		}
		// The record goes back to what it was. This must not depend on the
		// replacement that may just have failed: if that cannot do it, the record
		// is written afresh.
		if before == nil {
			os.Remove(recordAt)
		} else if putBack(recordAt, before, replace) != nil {
			os.Remove(recordAt)
			writeNew(recordAt, before)
		}
		os.Remove(dir) // goes only if that left it empty
	}
	safe := "" // where a verified copy of the executable as it is now is kept
	switch {
	case st.found:
		name, created, e := keepCopy(dir, "baseline-", old)
		if e != nil {
			undo()
			return r, e
		}
		if created {
			made = append(made, filepath.Join(dir, name))
		}
		r.Baseline, r.BaselineFile, safe = r.Current, name, name
	case st.base != "":
		if e = adopt(dir, &st, &made); e != nil {
			undo()
			return r, e
		}
		r.Baseline, r.BaselineFile = st.base, baselineName(st.base)
	case st.rec != nil:
		// The copy of the game as found cannot be used at the moment. The record
		// goes on naming it: it is looked at afresh every time.
		r.Baseline, r.BaselineFile = st.rec.Baseline, st.rec.BaselineFile
	}
	r.Settings = carried(settings, st.settings)
	if safe == "" {
		name, created, e := keepCopy(dir, "transaction-", old)
		if e != nil {
			undo()
			return r, e
		}
		if created {
			made = append(made, filepath.Join(dir, name))
		}
		safe = name
	}
	if e = writeRecord(dir, r, replace); e != nil {
		undo()
		return r, fmt.Errorf("the installation record could not be written, so nothing was changed: %w", e)
	}
	if e = verify(path, r.Current); e != nil {
		undo()
		return r, fmt.Errorf("the game executable changed before it could be replaced; nothing was changed: %w", e)
	}
	if e = replace(tmp, path); e != nil {
		return r, installFailed(path, old, r, safe, undo, e)
	}
	if e = verify(path, r.Next); e != nil {
		return r, fmt.Errorf("post-replacement verification failed; a verified copy of the executable as it was is kept as %s; do not launch until it has been copied back: %w", inBackups(safe), e)
	}
	r.Current, r.Next, r.Status = r.Next, "", statusInstalled
	if writeRecord(dir, r, replace) == nil && safe != r.BaselineFile {
		// The copy was a safeguard for this change only, and the change is verified.
		os.Remove(filepath.Join(dir, safe))
	}
	// A record that could not be finished still says applying, with Next naming
	// this executable, which reads the same.
	return r, nil
}

// installFailed works out what a failed replacement left behind and puts things
// right where it safely can. A platform replace can fail before touching anything
// (the usual case), after removing the target (ReplaceFileW documents such a mode
// when no backup name is passed), or after the swap has in fact taken place.
func installFailed(path string, old []byte, r Record, safe string, undo func(), cause error) error {
	now, readErr := readRegular(path)
	switch {
	case readErr == nil && digest(now) == r.Current:
		// Untouched. What was just written describes a change that never
		// happened; keeping it would leave a full-size orphan per attempt.
		undo()
		return fmt.Errorf("replacement failed; the game executable is unchanged, and nothing was kept for a change that did not happen: %w", cause)
	case readErr == nil && digest(now) == r.Next:
		return fmt.Errorf("the replacement reported an error, but the patched executable is in place and verified: %w", cause)
	case readErr == nil:
		return fmt.Errorf("replacement failed and the game executable no longer matches; a verified copy of it as it was is kept as %s; do not launch until that has been copied back: %w", inBackups(safe), cause)
	case os.IsNotExist(readErr):
		e := writeNew(path, old)
		if e == nil {
			e = verify(path, r.Current)
		}
		if e == nil {
			return fmt.Errorf("replacement failed and removed the game executable; it was written back as it was and verified (a copy is also kept as %s): %w", inBackups(safe), cause)
		}
		return fmt.Errorf("replacement failed and the game executable is missing; copy %s back to %s before launching: %w", inBackups(safe), filepath.Base(path), cause)
	}
	// Present but unreadable: it cannot be shown to be untouched, so the copy stays.
	return fmt.Errorf("replacement failed and the game executable could not be read afterwards (%v); a verified copy of it as it was is kept as %s; check the file before launching: %w", readErr, inBackups(safe), cause)
}

// enroll writes the installation record for a game as it stands, without
// changing the game: one an earlier version patched, whose files are brought
// into the folder first. A game that has its record already is left as it is.
func enroll(path string, st installState, replace func(string, string) error) (Record, error) {
	if st.rec != nil {
		return *st.rec, nil
	}
	r := Record{Schema: recordSchema, Version: version, Current: st.hash, Status: statusInstalled, Outside: st.outside, Time: time.Now().UTC()}
	dir := backupDir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return r, fmt.Errorf("the %s folder could not be created in the game directory: %w", backupFolder, e)
	}
	var made []string
	if st.base != "" {
		if e := adopt(dir, &st, &made); e != nil {
			return r, e
		}
		r.Baseline, r.BaselineFile = st.base, baselineName(st.base)
	}
	r.Settings = st.settings
	return r, writeRecord(dir, r, replace)
}

// removeFix puts the executable back as it was found. It needs the verified
// baseline; where something other than the patcher has changed the executable
// since, a copy of the executable as it is now is kept first. The record says
// removing from before the executable is touched until the caller has dealt
// with the saved key bindings as well.
func removeFix(path string, st installState, replace func(string, string) error) (Record, error) {
	r := Record{Schema: recordSchema, Version: version, Current: st.hash, Status: statusRemoving, Outside: st.outside, Time: time.Now().UTC()}
	if st.base == "" {
		return r, fmt.Errorf("there is nothing to go back to: %s", st.reason)
	}
	now, e := readRegular(path)
	if e != nil || digest(now) != st.hash {
		return r, fmt.Errorf("the game executable changed while this was being prepared; nothing was changed")
	}
	dir := backupDir(path)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return r, fmt.Errorf("the %s folder could not be created in the game directory, so nothing was changed: %w", backupFolder, e)
	}
	var made []string
	if e = adopt(dir, &st, &made); e != nil {
		return r, e
	}
	base, e := readRegular(st.baseAt)
	if e != nil || digest(base) != st.base {
		return r, fmt.Errorf("the copy of the game as it was found is missing or has changed, so nothing was changed")
	}
	r.Baseline, r.BaselineFile, r.Next, r.Settings = st.base, baselineName(st.base), st.base, st.settings
	if st.hash == st.base {
		return r, nil // the executable is back already; the caller finishes the rest
	}
	if st.outside {
		if _, _, e = keepCopy(dir, "replaced-", now); e != nil {
			return r, fmt.Errorf("a copy of the present executable could not be kept, so nothing was changed: %w", e)
		}
	}
	if e = writeRecord(dir, r, replace); e != nil {
		return r, fmt.Errorf("the installation record could not be written, so nothing was changed: %w", e)
	}
	tmp, e := tempVerified(filepath.Dir(path), base)
	if e != nil {
		return r, e
	}
	defer os.Remove(tmp)
	if e = verify(path, st.hash); e != nil {
		return r, fmt.Errorf("the game executable changed before it could be replaced; nothing was changed: %w", e)
	}
	if e = replace(tmp, path); e != nil {
		return r, removeFailed(path, base, r, e)
	}
	if e = verify(path, st.base); e != nil {
		return r, fmt.Errorf("the executable put back could not be verified; do not launch it: copy %s back to %s by hand (that copy is intact): %w", inBackups(r.BaselineFile), filepath.Base(path), e)
	}
	return r, nil
}

// removeFailed is installFailed for the way back: it looks at what a failed
// replacement left and says what state the game is in and what to do. The
// baseline is never touched, so it is always there to copy back by hand.
func removeFailed(path string, base []byte, r Record, cause error) error {
	name, copyAt := filepath.Base(path), inBackups(r.BaselineFile)
	now, readErr := readRegular(path)
	switch {
	case readErr == nil && digest(now) == r.Current:
		return fmt.Errorf("removal failed; the game executable is unchanged (still the patched one) and %s is intact: %w", copyAt, cause)
	case readErr == nil && digest(now) == r.Baseline:
		return fmt.Errorf("the replacement reported an error, but the executable as it was found is in place and verified: %w", cause)
	case readErr == nil:
		return fmt.Errorf("removal failed and the game executable no longer matches either version; do not launch it: copy %s back to %s by hand (that copy is intact): %w", copyAt, name, cause)
	case os.IsNotExist(readErr):
		// The failed replace removed the executable: the verified baseline is
		// exactly what belongs there.
		if e := writeNew(path, base); e == nil && verify(path, r.Baseline) == nil {
			return fmt.Errorf("the replacement reported an error, but the executable as it was found was written back directly and verified: %w", cause)
		}
		return fmt.Errorf("removal failed and the game executable is missing; copy %s back to %s before launching: %w", copyAt, name, cause)
	}
	return fmt.Errorf("removal failed and the game executable could not be read afterwards (%v); check it before launching, or copy %s back to %s by hand (that copy is intact): %w", readErr, copyAt, name, cause)
}
