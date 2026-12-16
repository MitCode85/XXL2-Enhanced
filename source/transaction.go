package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Receipt is what versions before 0.1.12 wrote for every Apply, beside a backup
// of the executable as it was just before: <backup>.json. This version writes
// none. It reads them to find the executable from before the first of them
// (installation.go) and never changes or deletes one.
type Receipt struct {
	Version  string
	Before   string
	After    string
	Backup   string
	Fixes    []string
	Time     time.Time
	Settings *SettingsRecord `json:",omitempty"` // set by a transaction that installed the default controls

	dir string // where the receipt was found; its files are in the same folder
}

// backupFolder is the folder in the game directory where the patcher keeps its
// files: the executable as found, the installation record, and copies of the
// settings file. Versions before 0.1.10 put a backup and a receipt for each
// Apply beside the executable, and 0.1.10 and 0.1.11 put them here; those are
// still found, and still used, where they are. Nothing of theirs is ever
// deleted. Of its own files the patcher takes away only what it wrote for a
// change that did not happen, and the copy it keeps of the executable while a
// later Apply is under way.
const backupFolder = "XXL2Fix-Backups"

func backupDir(exe string) string { return filepath.Join(filepath.Dir(exe), backupFolder) }

// placed says where one of a transaction's files is, for a message.
func placed(dir, name string) string {
	if filepath.Base(dir) == backupFolder {
		return name + " in the " + backupFolder + " folder"
	}
	return name + " beside the game executable"
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readGame(path string) ([]byte, error) {
	if !strings.EqualFold(filepath.Base(path), exeName) {
		return nil, fmt.Errorf("select %s", exeName)
	}
	return readRegular(path)
}
func readRegular(path string) ([]byte, error) {
	s, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !s.Mode().IsRegular() || s.Size() > maxFile {
		return nil, fmt.Errorf("not a supported regular file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, maxFile+1))
	if e == nil && len(b) > maxFile {
		e = fmt.Errorf("file exceeds size limit")
	}
	return b, e
}
func writeNew(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		os.Remove(path)
	}
	return e
}
func verify(path, hash string) error {
	b, e := readRegular(path)
	if e != nil {
		return e
	}
	if digest(b) != hash {
		return fmt.Errorf("verification failed: %s", path)
	}
	return nil
}
func tempVerified(dir string, b []byte) (string, error) {
	f, e := os.CreateTemp(dir, ".xxl2fix-*.tmp")
	if e != nil {
		return "", e
	}
	p := f.Name()
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e == nil {
		e = verify(p, digest(b))
	}
	if e != nil {
		os.Remove(p)
		return "", e
	}
	return p, nil
}

// failure is the text of a message about something that did not go through.
// The error says what failed and what state things are in; this adds what to
// do next: the advice whatNext has for it, or, when the cause is not one of
// those, the two things that are always safe.
func failure(path string, e error) string {
	if advised := whatNext(path, e); advised != e {
		return advised.Error()
	}
	return e.Error() + "\n\nYou can try again. If it keeps happening, please report it with the text from Details."
}

// Windows error codes whose cause the player can do something about.
const (
	winAccessDenied     = 5
	winSharingViolation = 32
	winHandleDiskFull   = 39
	winDiskFull         = 112
)

// windowsCodes reports that a numeric error code in an error is a Windows one.
var windowsCodes = runtime.GOOS == "windows"

// whatNext adds to an error from the file system what the player can do about
// it, when the cause is plain to see: the file is marked read-only, Windows
// refused access, another program has the file open, or the disk is full. Any
// other error comes back as it is: no advice is better than a guess. The error
// already says what failed and what state things are in; this is the third
// thing a message owes its reader.
func whatNext(path string, e error) error {
	if e == nil {
		return nil
	}
	if s, se := os.Stat(path); se == nil && s.Mode().Perm()&0200 == 0 {
		return fmt.Errorf("%w\n\n%s is marked read-only. Clear Read-only in the file's Properties, then try again.", e, filepath.Base(path))
	}
	var code syscall.Errno
	if !windowsCodes || !errors.As(e, &code) {
		return e
	}
	switch code {
	case winAccessDenied:
		return fmt.Errorf("%w\n\nWindows refused access to the game folder. If the game is installed in a protected folder, close the patcher and run it as administrator; otherwise check that the folder is not read-only. Then try again.", e)
	case winSharingViolation:
		return fmt.Errorf("%w\n\nAnother program has the file open: often a virus scanner, which is done within a minute, or the store's client. Wait a moment or close it, then try again.", e)
	case winHandleDiskFull, winDiskFull:
		return fmt.Errorf("%w\n\nThe disk is full. The patcher needs room for two more copies of the game executable, about 30 MB. Free some space, then try again.", e)
	}
	return e
}
