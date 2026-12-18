package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Saved controls. The game keeps its settings, the fourteen key bindings among
// them, in _Save\Local Settings.ob beside the executable. Changing the default
// tables in the executable (controls.go) only affects settings created later and
// the in-game Restore Defaults, so when the modern defaults are first installed
// the bindings already saved are replaced as well: they were made for a game
// whose keyboard input did not work properly. Nothing else in the file is
// changed, and no other file in that folder is opened.
//
// Whether that has been done is read from the executable: one whose default
// tables are the modern ones is taken to have had it done. The one exception is
// kept in the installation record, which says Pending for as long as the saved
// bindings have not been dealt with, so that an Apply that patched the
// executable and then failed on the settings file can be finished later. The
// record also keeps what the bindings were before, for Remove XXL 2 Enhanced.

const settingsFolder, settingsFile = "_Save", "Local Settings.ob"

// The one layout that is understood is settings version 1.6, which is what both
// known builds write. The file is the output of the game's serialiser:
//
//	stream version 12 and a zero word
//	the class table: oCX2LocalSettings 1.6, oISerializable 1.0
//	an empty object list
//	the settings object:
//	    class index 0
//	    a byte, two 32-bit numbers, a text field (its length, then its bytes),
//	    a byte and three floats
//	    the number of bindings, 14, and the fourteen key ids
//	    19 more bytes of settings
//
// Each part sits between the markers AABB1111 and AABB2222. Everything up to and
// including the marker that opens the settings object is the same in every such
// file and is compared whole, so a file of any other version, or of another
// class, is not recognised. The text field is the only part whose size can vary.
// There is no checksum.
const (
	settingsFixed   = 220     // the size of the file when the text field is empty
	maxSettings     = 1 << 16 // far more than such a file needs
	offSettingsText = 0x78    // where the length of the text field is
	settingsTail    = 19 + 4  // after the key ids: the remaining settings and the closing marker
	maxSettingsID   = 0xff    // key ids are small numbers
)

var (
	settingsPrefix = bytes.Join([][]byte{
		hexbytes("0C000000 00000000 1111BBAA 02000000 11000000"), []byte("oCX2LocalSettings"),
		hexbytes("4D48C00F 01000000 06000000 6CA11D00 0E000000"), []byte("oISerializable"),
		hexbytes("6CA11D00 01000000 00000000 FFFFFFFF 2222BBAA 1111BBAA 00000000 2222BBAA 1111BBAA"),
	}, nil)
	settingsEnd = hexbytes("2222BBAA")
)

// parseSettings returns the bindings in a settings file of the known layout and
// the offset at which they are stored.
func parseSettings(b []byte) (k keyTable, off int, e error) {
	unknown := fmt.Errorf("the settings file is not the version this patcher knows")
	if len(b) < settingsFixed || len(b) > maxSettings || !bytes.HasPrefix(b, settingsPrefix) || !bytes.HasSuffix(b, settingsEnd) {
		return k, 0, unknown
	}
	// The text field accounts for every byte beyond the fixed part of the file.
	if u32(b, len(settingsPrefix)) != 0 || uint64(u32(b, offSettingsText)) != uint64(len(b)-settingsFixed) {
		return k, 0, unknown
	}
	off = len(b) - settingsTail - 4*len(k)
	if u32(b, off-4) != uint32(len(k)) {
		return k, 0, unknown
	}
	for i := range k {
		if k[i] = u32(b, off+4*i); k[i] > maxSettingsID {
			return k, 0, fmt.Errorf("the settings file holds a key binding this patcher does not recognise")
		}
	}
	return k, off, nil
}

// withBindings returns a copy of a parsed settings file with other bindings.
func withBindings(b []byte, off int, k keyTable) []byte {
	out := bytes.Clone(b)
	copy(out[off:], k.bytes())
	return out
}

func settingsPath(exe string) string {
	return filepath.Join(filepath.Dir(exe), settingsFolder, settingsFile)
}

// SettingsRecord is the part of the installation record about the saved key
// bindings. A transaction that installs the default controls starts with Pending
// set and the layout it is going to install; the rest is filled in as the
// settings file is dealt with. Backup is empty when there was nothing to
// replace. Later transactions carry the record along unchanged, so that removal
// can put the earlier bindings back.
type SettingsRecord struct {
	Pending   bool     // the saved bindings have still to be dealt with
	Installed keyTable // the bindings this transaction installs
	Backup    string   // the copy of the settings file made first, kept in the backup folder
	Before    string   // SHA-256 of that copy
	Original  keyTable // the bindings it holds

	// Begun is set when the record is saved just before the bindings are swapped
	// in, and cleared when the step is over. While it is set, Pending does not
	// mean that the swap has still to be made: the save after the swap may be
	// what failed.
	Begun bool `json:",omitempty"`

	// The copy to put back if a swap of the bindings breaks the settings file,
	// and its SHA-256, where that is not the copy named above. Set by a removal
	// before it touches the settings file, and gone with the record's settings
	// part when the removal is finished; and by an Apply that replaces the
	// bindings in a file the game has saved since the first copy was made,
	// until the file is seen whole again.
	Removing    string `json:",omitempty"`
	RemovingSum string `json:",omitempty"`
}

// valid reports whether a record read from disk can be acted on: key ids in
// range, and a copy named the way the patcher names them, in the same folder.
func (s *SettingsRecord) valid() bool {
	for _, k := range []keyTable{s.Installed, s.Original} {
		for _, id := range k {
			if id > maxSettingsID {
				return false
			}
		}
	}
	named := func(name, sum string) bool {
		return filepath.Base(name) == name && !strings.ContainsAny(name, `/\`) && len(sum) == 64 &&
			strings.HasPrefix(name, settingsFile+".xxl2fix-") && strings.HasSuffix(name, ".bak")
	}
	if s.Removing == "" && s.RemovingSum != "" || s.Removing != "" && !named(s.Removing, s.RemovingSum) {
		return false
	}
	if s.Backup == "" {
		return s.Before == "" && s.Removing == ""
	}
	return named(s.Backup, s.Before)
}

// kept returns the copy the record names, if it is still byte for byte the file
// that was saved.
func (s *SettingsRecord) kept(dir string) []byte {
	if s.Backup == "" {
		return nil
	}
	b, e := readRegular(filepath.Join(dir, s.Backup))
	if e != nil || digest(b) != s.Before {
		return nil
	}
	return b
}

// held returns the copy named before the settings file was last touched, if
// there is one and it is still byte for byte the file that was saved.
func (s *SettingsRecord) held(dir string) []byte {
	if s.Removing == "" {
		return nil
	}
	b, e := readRegular(filepath.Join(dir, s.Removing))
	if e != nil || digest(b) != s.RemovingSum {
		return nil
	}
	return b
}

// backupSettings makes a copy of the settings file in the given folder and
// returns its name, and whether it made the file. A copy with the same bytes
// left by an earlier attempt is used as it is; a file of that name with other
// contents is kept and another name is chosen. A copy that cannot be verified
// is taken away again.
func backupSettings(dir, tag string, old []byte) (name string, created bool, e error) {
	name = settingsFile + ".xxl2fix-" + tag + ".bak"
	for n := 2; ; n++ {
		full := filepath.Join(dir, name)
		have, e := readRegular(full)
		switch {
		case e == nil && bytes.Equal(have, old):
			return name, false, nil
		case os.IsNotExist(e):
			if e = writeNew(full, old); e != nil {
				return name, false, e
			}
			if e = verify(full, digest(old)); e != nil {
				os.Remove(full)
				return name, false, e
			}
			return name, true, nil
		case n > 9:
			return "", false, fmt.Errorf("the names for it are taken")
		}
		name = fmt.Sprintf("%s.xxl2fix-%s-%d.bak", settingsFile, tag, n)
	}
}

// putBack makes the settings file hold the given bytes again, whether it is
// missing or holds something else.
func putBack(path string, content []byte, replace func(string, string) error) error {
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		if e = writeNew(path, content); e != nil {
			return e
		}
		return verify(path, digest(content))
	}
	tmp, e := tempVerified(filepath.Dir(path), content)
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	if e = replace(tmp, path); e != nil {
		return e
	}
	return verify(path, digest(content))
}

// What a swap of bindings left.
const (
	swapDone      = iota // the file holds the new bindings
	swapUnchanged        // the file is as it was
	swapUndone           // the swap failed and broke the file; it was put back
	swapBroken           // the swap failed and broke the file, and putting it back failed too
)

// swapFile replaces the contents of a file through a verified temporary file
// and reports what the file holds afterwards. old is the file as it was read; if
// it has changed since, nothing is written. A swap that fails and leaves the file
// missing or holding anything but the old or the new bytes is undone at once from
// old: the only thing that wrote in between was the failed swap. what names the
// file in error texts.
func swapFile(what, path string, old, b []byte, replace func(string, string) error) (int, error) {
	tmp, e := tempVerified(filepath.Dir(path), b)
	if e != nil {
		return swapUnchanged, e
	}
	defer os.Remove(tmp)
	if verify(path, digest(old)) != nil {
		return swapUnchanged, fmt.Errorf("the %s changed while it was being updated", what)
	}
	if e = replace(tmp, path); e == nil {
		e = verify(path, digest(b))
	}
	now, re := readRegular(path)
	switch {
	case re == nil && bytes.Equal(now, b):
		return swapDone, nil
	case re == nil && bytes.Equal(now, old):
		return swapUnchanged, e
	}
	left := "damaged"
	if os.IsNotExist(re) {
		left = "missing"
	}
	if pe := putBack(path, old, replace); pe != nil {
		return swapBroken, fmt.Errorf("%v; the %s was left %s, and putting it back failed as well: %v", e, what, left, pe)
	}
	return swapUndone, fmt.Errorf("%v; the %s was left %s and has been put back as it was", e, what, left)
}

// swapBindings replaces the fourteen key ids in the settings file and nothing else.
func swapBindings(path string, old []byte, off int, k keyTable, replace func(string, string) error) (int, error) {
	return swapFile("settings file", path, old, withBindings(old, off, k), replace)
}

const (
	settingsRetry  = " Click Apply to try again, or choose Restore Defaults in the game's keyboard options, which gives the same layout."
	settingsByHand = " to " + settingsFolder + `\` + settingsFile + " by hand, or click Apply to try again."
	settingsBack   = " to " + settingsFolder + `\` + settingsFile + " by hand, or click Remove XXL 2 Enhanced again, which puts it back: it holds the settings as they were just before."
)

// migrateSettings deals with the saved key bindings for a transaction that
// installed the default controls, and can be called again for the same
// transaction for as long as its record says Pending. It goes by what is on disk
// now and by what the record says an earlier attempt got to:
//
//   - no settings file: nothing to do, the game writes one with the new defaults;
//   - a settings file of another version: left alone;
//   - bindings that are already the layout to install: nothing is written;
//   - otherwise a verified copy is made in the backup folder, the record is
//     saved, and the fourteen ids are swapped in.
//
// A settings file that is missing or unusable although the record names a copy
// that still matches its checksum was left that way by an earlier attempt; the
// copy is put back first. save stores the record. It is called before the
// settings file is touched, so that an interruption leaves a record naming the
// copy. dir is the backup folder, and tag the transaction's time stamp. The
// result is a sentence for the user.
func migrateSettings(exe string, s *SettingsRecord, dir, tag string, save func() error, replace func(string, string) error) string {
	path, note := settingsPath(exe), ""
	done := func() { *s = SettingsRecord{Installed: s.Installed} }
	old, e := readRegular(path)
	kept := s.kept(dir)
	// The copy to put back if the file is found broken: the one an earlier
	// attempt at this step made, or, ahead of it, the file of the moment before
	// a removal that stopped half-way, which is the later of the two.
	repair, from := kept, s.Backup
	if held := s.held(dir); held != nil {
		repair, from = held, s.Removing
	}
	if _, _, pe := parseSettings(old); repair != nil && (os.IsNotExist(e) || e == nil && pe != nil) {
		if e = putBack(path, repair, replace); e != nil {
			return "The settings file is missing or damaged and could not be put back (" + e.Error() + "). Copy " + placed(dir, from) + settingsByHand
		}
		old, note = repair, "The settings file, which an earlier attempt had left missing or damaged, was put back from its copy. "
	}
	if os.IsNotExist(e) {
		done()
		return "No saved settings were found in the game folder. A game without settings starts with the new controls; if yours does not, choose Restore Defaults in its keyboard options."
	}
	if e != nil {
		return "Saved settings could not be read (" + e.Error() + "), so the key bindings are as they were." + settingsRetry
	}
	was, off, e := parseSettings(old)
	if e != nil {
		done()
		return "Saved settings were left alone: " + e.Error() + ". Choose Restore Defaults in the game's keyboard options to get the new layout."
	}
	s.Removing, s.RemovingSum = "", "" // the file is whole: nothing of a removal's is owed any more
	if was == s.Installed {
		// Nothing to write. If an earlier attempt wrote them and did not get as far
		// as recording it, the copy it made is still the way back.
		if k, _, ke := parseSettings(kept); ke == nil && k != s.Installed {
			s.Original, s.Pending, s.Begun = k, false, false
			return note + "Saved key bindings already use the new layout. The settings file from before is kept as " + placed(dir, s.Backup) + "."
		}
		done()
		return note + "Saved key bindings already use the new layout."
	}
	name := s.Backup // the copy an earlier attempt made, if it is of this very file
	// since: an earlier attempt at this step got as far as the swap, and the
	// settings file is no longer the file it made its copy of.
	since := s.Begun && kept != nil && !bytes.Equal(kept, old)
	switch first, _, fe := parseSettings(kept); {
	case since && (fe != nil || was != first):
		// The bindings are neither the ones from before nor the ones to
		// install: they were set since. Whether the earlier attempt replaced
		// the bindings cannot be read from the record, which is saved before
		// the swap (the save after it may be the very thing that failed). So
		// they are not replaced a second time, and the record goes on naming
		// the first copy.
		s.Pending, s.Begun = false, false
		return note + "Saved key bindings have been changed since the patcher first dealt with them and were left as they are. For the new layout, choose Restore Defaults in the game's keyboard options. The settings file from before is kept as " + placed(dir, s.Backup) + "."
	case since:
		// The game has saved the file since, with the bindings from before
		// still in it: the swap was not made, or was undone. It is made now.
		// The record goes on naming the first copy, which holds the same
		// bindings; the file as it is now is copied as well, in case the swap
		// goes wrong, and the record names that copy as the one to put back
		// before the file is touched. Without that, the next click after a swap
		// that broke the file would put the first copy back, and whatever else
		// the game had saved since would be gone from the settings.
		if name, _, e = backupSettings(dir, tag, old); e != nil {
			return note + "Saved key bindings were left alone because a copy of the settings file could not be made (" + e.Error() + ")." + settingsRetry
		}
		s.Removing, s.RemovingSum = name, digest(old)
		if e = save(); e != nil {
			s.Removing, s.RemovingSum = "", ""
			return note + "Saved key bindings were left alone because the installation record could not be updated (" + e.Error() + ")." + settingsRetry
		}
	default:
		if kept == nil || !bytes.Equal(kept, old) {
			if name, _, e = backupSettings(dir, tag, old); e != nil {
				return note + "Saved key bindings were left alone because a copy of the settings file could not be made (" + e.Error() + ")." + settingsRetry
			}
		}
		begun := s.Begun
		s.Backup, s.Before, s.Original, s.Begun = name, digest(old), was, true
		if e = save(); e != nil {
			s.Begun = begun
			return note + "Saved key bindings were left alone because the installation record could not be updated (" + e.Error() + ")." + settingsRetry
		}
	}
	state, e := swapBindings(path, old, off, s.Installed, replace)
	if state != swapBroken {
		s.Removing, s.RemovingSum = "", "" // the file is whole, whichever of the two it holds
	}
	switch state {
	case swapUnchanged:
		return note + "Saved key bindings could not be changed and are as they were (" + e.Error() + ")." + settingsRetry
	case swapUndone:
		return note + "Replacing the saved key bindings failed (" + e.Error() + "). Nothing is lost." + settingsRetry
	case swapBroken:
		return note + "Replacing the saved key bindings failed (" + e.Error() + "). Copy " + placed(dir, name) + settingsByHand
	}
	s.Pending, s.Begun = false, false
	return note + "Saved key bindings were replaced with the new layout. The previous settings file is kept as " + placed(dir, name) + "."
}

// restoreSettings puts the earlier key bindings back when XXL 2 Enhanced is
// removed. Only the fourteen ids are written, into the file as it is now, so
// every other setting changed since is kept. It happens only if the copy the
// record names is still byte for byte the file that was saved, and the bindings
// now are exactly the ones the patcher installed: bindings changed since then
// are the player's and stay.
//
// If other settings have changed since the copy was made, the copy is no longer
// everything a failed swap could destroy. The settings file as it is now is
// then copied to the backup folder first, under the next free name, and that
// copy is kept.
//
// The results are a sentence for the user, or nothing when there is nothing to
// say, and whether the matter is settled: the bindings are back, or are being
// left as they are for good. When it is not, trying again later may help, and
// removal is not finished.
func restoreSettings(exe string, s *SettingsRecord, dir, tag string, save func() error, replace func(string, string) error) (string, bool) {
	if s == nil || s.Backup == "" {
		return "", true
	}
	path, note := settingsPath(exe), ""
	now, e := readRegular(path)
	// A settings file that is missing or unusable although the record names the
	// copy an earlier attempt at this kept: that attempt left it so. The copy is
	// put back first, and the rest goes on from there.
	if held := s.held(dir); held != nil {
		if _, _, pe := parseSettings(now); os.IsNotExist(e) || e == nil && pe != nil {
			if pe := putBack(path, held, replace); pe != nil {
				return "The settings file is missing or damaged and could not be put back (" + pe.Error() + "). Copy " + placed(dir, s.Removing) + settingsBack, false
			}
			now, e, note = held, nil, "The settings file, which an earlier attempt had left missing or damaged, was put back from its copy. "
		}
	}
	if os.IsNotExist(e) {
		return "There is no saved settings file any more, so no key bindings were put back; the game makes a new one with its own defaults.", true
	}
	if e != nil {
		return "Saved key bindings have not been put back yet: the settings file could not be read (" + e.Error() + ").", false
	}
	cur, off, e := parseSettings(now)
	switch {
	case e == nil && cur == s.Original:
		return strings.TrimSpace(note), true // they are the earlier ones already
	case e != nil:
		return "The saved settings are not in a form this patcher knows (" + e.Error() + "), so the key bindings were left as they are.", true
	case cur != s.Installed:
		return note + "Saved key bindings have been changed since and were left as they are.", true
	}
	kept := s.kept(dir)
	if k, _, e := parseSettings(kept); e != nil || k != s.Original {
		return note + "Saved key bindings were not put back: " + placed(dir, s.Backup) + " is missing or is no longer the file that was saved.", true
	}
	// by names the file to copy back by hand if the swap goes wrong: the earlier
	// settings file when that is all there is to restore, otherwise a copy of the
	// settings as they are now, made first.
	by, sum, extra := s.Backup, s.Before, ""
	if !bytes.Equal(withBindings(now, off, s.Original), kept) {
		name, _, e := backupSettings(dir, tag, now)
		if e != nil {
			return note + "Saved key bindings have not been put back yet because a copy of the present settings could not be made first (" + e.Error() + ").", false
		}
		by, sum, extra = name, digest(now), " The settings as they were just before are kept as "+placed(dir, name)+"."
	}
	// The record names that copy before the settings file is touched, so that a
	// swap that breaks the file can be made good by the next click.
	if s.Removing != by || s.RemovingSum != sum {
		was := [2]string{s.Removing, s.RemovingSum}
		s.Removing, s.RemovingSum = by, sum
		if e := save(); e != nil {
			s.Removing, s.RemovingSum = was[0], was[1]
			return note + "Saved key bindings have not been put back yet because the installation record could not be updated (" + e.Error() + ").", false
		}
	}
	switch state, e := swapBindings(path, now, off, s.Original, replace); state {
	case swapUnchanged:
		return note + "Saved key bindings could not be put back and are as they were (" + e.Error() + ").", false
	case swapUndone:
		return note + "Putting the saved key bindings back failed (" + e.Error() + "). Nothing is lost.", false
	case swapBroken:
		return note + "Putting the saved key bindings back failed (" + e.Error() + "). Copy " + placed(dir, by) + settingsBack, false
	}
	return note + "Saved key bindings were put back as they were before." + extra, true
}

// savedPicture is what the saved settings say about the picture the game
// draws, as far as it bears on the line about the display. Read from both
// executables (docs/TECHNICAL-NOTES.md, "What decides the size of the picture"):
// the settings object begins with a byte that is non-zero for a window, then a
// width and a height that are both zero while none has been chosen. Full screen
// with no size, or with the size the display already has, is a frameless window
// over the whole display at its current resolution. With any other size the
// game changes the display mode to it, and a window is whatever size it is. So
// the resolution of the display is the size of the picture in the first case
// only.
type savedPicture struct {
	Read   bool   // settings of the known layout were read
	Window bool   // set to run in a window
	W, H   uint32 // the size chosen in the game; both zero for none
}

const (
	offSettingsWindow = offSettingsText - 9 // the byte
	offSettingsSize   = offSettingsText - 8 // the two numbers
)

// pictureIn reads it from the contents of a settings file.
func pictureIn(b []byte) savedPicture {
	if _, _, e := parseSettings(b); e != nil {
		return savedPicture{}
	}
	return savedPicture{Read: true, Window: b[offSettingsWindow] != 0, W: u32(b, offSettingsSize), H: u32(b, offSettingsSize+4)}
}

// pictureSaved reads it from the settings beside an executable. It only reads.
// No file, or one that is not understood, says nothing.
func pictureSaved(exe string) savedPicture {
	b, e := readRegular(settingsPath(exe))
	if e != nil {
		return savedPicture{}
	}
	return pictureIn(b)
}

// atDisplay reports that the settings say the game draws full screen at the
// resolution of a display whose current mode is w by h: no size is saved, or
// the size saved is the one the display has.
func (p savedPicture) atDisplay(w, h int) bool {
	unset := p.W == 0 && p.H == 0
	same := p.W != 0 && p.H != 0 && int64(p.W) == int64(w) && int64(p.H) == int64(h)
	return p.Read && !p.Window && (unset || same)
}

// describe is the sentence about it in the Details text, or nothing.
func (p savedPicture) describe() string {
	if !p.Read {
		return ""
	}
	size := ""
	if p.W != 0 || p.H != 0 {
		size = fmt.Sprintf("%d x %d", p.W, p.H)
	}
	switch {
	case p.Window && size != "":
		return " The game is set to run in a window of " + size + "."
	case p.Window:
		return " The game is set to run in a window."
	case size != "":
		return " The game is set to full screen at " + size + "."
	}
	return " The game is set to full screen at the display's own resolution."
}

// savedBindings looks at the saved settings the way an Apply that installs
// the given layout would: nothing there, nothing it can read, the layout
// already, or bindings it would replace. It only reads.
func savedBindings(exe string, layout keyTable) int {
	b, e := readRegular(settingsPath(exe))
	if os.IsNotExist(e) {
		return savedNone
	}
	if e != nil {
		return savedUnknown
	}
	switch k, _, e := parseSettings(b); {
	case e != nil:
		return savedUnknown
	case k == layout:
		return savedSame
	}
	return savedOther
}

// describeSettings is the line about the saved settings in the Details text. It
// says which kind of bindings are saved and what the game is set to draw its
// picture in, and names no path.
func describeSettings(exe string) string {
	b, e := readRegular(settingsPath(exe))
	if os.IsNotExist(e) {
		return "Saved settings: none yet."
	}
	if e != nil {
		return "Saved settings: could not be read."
	}
	k, _, e := parseSettings(b)
	picture := pictureIn(b).describe()
	switch {
	case e != nil:
		return fmt.Sprintf("Saved settings: %d bytes, not the version this patcher knows.", len(b))
	case k == modernOther || k == modernFrench:
		return "Saved settings: the key bindings are the new layout." + picture
	case k == stockOther || k == stockFrench:
		return "Saved settings: the key bindings are the game's original defaults." + picture
	}
	return "Saved settings: the key bindings have been customised." + picture
}

// movementKeys names the movement keys of the modern layout.
func movementKeys(french bool) string {
	if french {
		return "Z Q S D"
	}
	return "W A S D"
}
