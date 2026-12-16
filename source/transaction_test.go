package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests drive the transaction code with replacement functions that fail
// in each of the ways a platform replace can: before touching anything, after
// removing the target, after damaging it, and after actually swapping it.

var errReplace = errors.New("simulated replace failure")

func gameDir(t *testing.T, content []byte) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, exeName)
	if e := os.WriteFile(path, content, 0600); e != nil {
		t.Fatal(e)
	}
	return
}

// fileNames lists a game folder together with what is in its backup folder.
// The backup folder itself is not listed: when it is empty it is not there.
func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	es, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	var out []string
	for _, x := range es {
		if x.Name() == backupFolder && x.IsDir() {
			inside, e := os.ReadDir(filepath.Join(dir, backupFolder))
			if e != nil || len(inside) == 0 {
				t.Fatal("the backup folder was left behind empty or unreadable: ", e)
			}
			for _, y := range inside {
				out = append(out, y.Name())
			}
			continue
		}
		out = append(out, x.Name())
	}
	return out
}
func countSuffix(names []string, suffix string) int {
	n := 0
	for _, x := range names {
		if strings.HasSuffix(x, suffix) {
			n++
		}
	}
	return n
}
func countPrefix(names []string, prefix string) int {
	n := 0
	for _, x := range names {
		if strings.HasPrefix(x, prefix) {
			n++
		}
	}
	return n
}

// applyTransaction is one Apply of the executable alone, for the installation
// as the files on disk say it stands.
func applyTransaction(path string, old, new []byte, names []string, replace func(string, string) error) (Record, error) {
	return installFix(path, old, new, names, nil, survey(path, old), replace)
}

// removeTransaction is one click on Remove XXL 2 Enhanced, which must finish.
func removeTransaction(path string, replace func(string, string) error) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	_, done, e := removeAll(path, survey(path, b), func() error { return nil }, replace)
	if e == nil && !done {
		e = errors.New("removal was left unfinished")
	}
	return e
}

// onGame makes a replacement that does as told when the target is the game
// executable and simply works for every other file.
func onGame(f func(src, dst string) error) func(string, string) error {
	return func(src, dst string) error {
		if filepath.Base(dst) == exeName {
			return f(src, dst)
		}
		return os.Rename(src, dst)
	}
}

// thereAndBack puts a game in a folder of its own as found, takes it through
// the given executables one Apply at a time, and then removes the Community
// Fix: however many steps there were, that must give back the game as found.
// A game that has the fix in it already when the patcher first sees it takes
// the changes all the same, and is told plainly that there is nothing to go
// back to.
func thereAndBack(t *testing.T, found []byte, steps ...[]byte) {
	t.Helper()
	dir, p := gameDir(t, found)
	cur := found
	for i, next := range steps {
		if _, e := applyTransaction(p, cur, next, []string{"step"}, os.Rename); e != nil || verify(p, digest(next)) != nil {
			t.Fatalf("step %d: %v", i+1, e)
		}
		cur = next
	}
	names := fileNames(t, dir)
	if len(ownMarks(found)) > 0 {
		st := survey(p, cur)
		if st.removable() || st.reason == "" || removalLine(st) == "" || len(names) != 2 || st.rec == nil || st.rec.Baseline != "" {
			t.Fatalf("a game first seen with the fix in it: %v %+v", names, st)
		}
		return
	}
	if len(names) != 3 || countPrefix(names, "baseline-") != 1 || countSuffix(names, ".tmp") != 0 {
		t.Fatal("kept: ", names)
	}
	if e := removeTransaction(p, os.Rename); e != nil || verify(p, digest(found)) != nil {
		t.Fatal("removal: ", e)
	}
}

// A replace that fails without touching the game leaves the folder exactly as it
// was: original intact, and nothing kept for a change that never happened.
func TestFailedReplaceLeavesGameUntouched(t *testing.T) {
	old := []byte("old")
	dir, p := gameDir(t, old)
	for attempt := 0; attempt < 3; attempt++ {
		_, e := applyTransaction(p, old, []byte("new"), []string{"test"}, func(string, string) error { return errReplace })
		if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "is unchanged") {
			t.Fatal(e)
		}
		if e = verify(p, digest(old)); e != nil {
			t.Fatal(e)
		}
		if left := fileNames(t, dir); len(left) != 1 || left[0] != exeName {
			t.Fatalf("attempt %d left %v", attempt, left)
		}
	}
	if st := survey(p, old); st.removable() || !st.found {
		t.Fatal("removal offered for an unpatched executable")
	}
}

// The same on a game that is patched already: what is taken away again is what
// the failed Apply wrote, and nothing else. The record reads as it did.
func TestFailedLaterReplaceLeavesTheRecordAsItWas(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	dir, p := gameDir(t, old)
	if _, e := applyTransaction(p, old, new, []string{"first"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	before := folder(t, filepath.Join(dir, backupFolder))
	_, e := applyTransaction(p, new, []byte("patched again"), []string{"second"}, onGame(func(string, string) error { return errReplace }))
	if !errors.Is(e, errReplace) || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	after := folder(t, filepath.Join(dir, backupFolder))
	if len(after) != 2 || after[recordName] != before[recordName] || after[baselineName(digest(old))] != string(old) {
		t.Fatal("the folder is not as it was: ", len(after))
	}
	// ... also when the replacement that failed is the only one there is.
	_, e = applyTransaction(p, new, []byte("patched again"), []string{"second"}, func(string, string) error { return errReplace })
	if e == nil || !strings.Contains(e.Error(), "nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	if after = folder(t, filepath.Join(dir, backupFolder)); len(after) != 2 || after[recordName] != before[recordName] {
		t.Fatal("the folder is not as it was after a record that could not be written: ", len(after))
	}
	if st := survey(p, new); !st.removable() || st.base != digest(old) {
		t.Fatal("the way back was lost")
	}
	// ... and when it worked once, for the record, and then no more: the record
	// is put back without it.
	calls := 0
	_, e = applyTransaction(p, new, []byte("patched again"), []string{"second"}, func(src, dst string) error {
		if calls++; calls == 1 {
			return os.Rename(src, dst)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || calls < 3 || verify(p, digest(new)) != nil {
		t.Fatal(e, calls)
	}
	if after = folder(t, filepath.Join(dir, backupFolder)); len(after) != 2 || after[recordName] != before[recordName] {
		t.Fatal("the record of an Apply that did not happen was left behind: ", len(after))
	}
}

// ReplaceFileW documents a failure that removes the replaced file when no backup
// name is passed. The original must be put back, and its copy kept.
func TestReplaceThatRemovesTargetIsRecovered(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	dir, p := gameDir(t, old)
	r, e := applyTransaction(p, old, new, []string{"test"}, func(src, dst string) error {
		if e := os.Remove(dst); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "written back") || !strings.Contains(e.Error(), r.BaselineFile) {
		t.Fatal(e)
	}
	if e = verify(p, digest(old)); e != nil {
		t.Fatal("original not restored: ", e)
	}
	if e = verify(filepath.Join(dir, backupFolder, r.BaselineFile), digest(old)); e != nil {
		t.Fatal("copy not kept: ", e)
	}
	names := fileNames(t, dir)
	if countSuffix(names, ".tmp") != 0 {
		t.Fatal("temporary file left behind: ", names)
	}
	// The folder is usable again: a later attempt succeeds and can be undone.
	if _, e = applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
}

// If the target exists but matches neither the old nor the new image, nothing is
// guessed: the verified copy stays and the error says where it is.
func TestReplaceThatDamagesTargetKeepsBackup(t *testing.T) {
	old := []byte("original bytes")
	dir, p := gameDir(t, old)
	r, e := applyTransaction(p, old, []byte("patched bytes"), []string{"test"}, func(src, dst string) error {
		if e := os.WriteFile(dst, []byte("half written"), 0600); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), filepath.Join(backupFolder, r.BaselineFile)) || !strings.Contains(e.Error(), "do not launch") {
		t.Fatal(e)
	}
	if e = verify(filepath.Join(dir, backupFolder, r.BaselineFile), digest(old)); e != nil {
		t.Fatal(e)
	}
	if b, _ := os.ReadFile(p); string(b) != "half written" {
		t.Fatal("damaged target was overwritten without being asked")
	}
	// The same on a later Apply: the copy named is the one made for that change.
	dir, p = gameDir(t, old)
	mid := []byte("patched bytes")
	if _, e = applyTransaction(p, old, mid, []string{"first"}, os.Rename); e != nil {
		t.Fatal(e)
	}
	_, e = applyTransaction(p, mid, []byte("patched again"), []string{"second"}, onGame(func(src, dst string) error {
		os.WriteFile(dst, []byte("half written"), 0600)
		return errReplace
	}))
	name := "transaction-" + digest(mid) + ".exe"
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), filepath.Join(backupFolder, name)) || verify(filepath.Join(dir, backupFolder, name), digest(mid)) != nil {
		t.Fatal(e)
	}
}

// If the target is present but cannot be read back, it cannot be shown to be
// untouched, so the copy must stay.
func TestReplaceThatLeavesTargetUnreadableKeepsBackup(t *testing.T) {
	old := []byte("original bytes")
	dir, p := gameDir(t, old)
	r, e := applyTransaction(p, old, []byte("patched bytes"), []string{"test"}, func(src, dst string) error {
		// A directory in place of the file stands in for "exists but unreadable".
		if e := os.Remove(dst); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(dst, 0700); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "could not be read") || !strings.Contains(e.Error(), r.BaselineFile) {
		t.Fatal(e)
	}
	if e = verify(filepath.Join(dir, backupFolder, r.BaselineFile), digest(old)); e != nil {
		t.Fatal(e)
	}
}

// A replace that reports an error after the swap has in fact happened must not be
// mistaken for an untouched game: the baseline and the record are still needed.
func TestReplaceErrorAfterSwapKeepsRecord(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	dir, p := gameDir(t, old)
	_, e := applyTransaction(p, old, new, []string{"test"}, func(src, dst string) error {
		if e := os.Rename(src, dst); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "in place and verified") {
		t.Fatal(e)
	}
	if e = verify(p, digest(new)); e != nil {
		t.Fatal(e)
	}
	// The record still says applying, and names this executable as the one being written.
	st := survey(p, new)
	if st.rec == nil || st.rec.Status != statusApplying || st.rec.Next != digest(new) || !st.removable() || st.base != digest(old) {
		t.Fatalf("%+v", st.rec)
	}
	if e = removeTransaction(p, os.Rename); e != nil || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
	if n := countPrefix(fileNames(t, dir), "baseline-"); n != 1 {
		t.Fatal("baseline count ", n)
	}
}

// A replacement that claims success and leaves something else is caught by
// reading the result back.
func TestReplaceThatLiesIsCaught(t *testing.T) {
	old := []byte("original bytes")
	dir, p := gameDir(t, old)
	r, e := applyTransaction(p, old, []byte("patched bytes"), []string{"test"}, func(src, dst string) error { return os.WriteFile(dst, []byte("something else"), 0600) })
	if e == nil || !strings.Contains(e.Error(), "post-replacement verification failed") || !strings.Contains(e.Error(), r.BaselineFile) || !strings.Contains(e.Error(), "do not launch") {
		t.Fatal(e)
	}
	if e = verify(filepath.Join(dir, backupFolder, r.BaselineFile), digest(old)); e != nil {
		t.Fatal(e)
	}
}

// Removal reports a failed replacement as carefully as Apply does: what state the
// game is in, that the baseline is intact, and what to do.
func TestRemoveFailureModes(t *testing.T) {
	old, new := []byte("original bytes"), []byte("patched bytes")
	base := baselineName(digest(old))
	fresh := func() (string, string) {
		t.Helper()
		dir, p := gameDir(t, old)
		if _, e := applyTransaction(p, old, new, []string{"test"}, os.Rename); e != nil {
			t.Fatal(e)
		}
		return dir, p
	}
	intact := func(dir string) {
		t.Helper()
		if e := verify(filepath.Join(dir, backupFolder, base), digest(old)); e != nil {
			t.Fatal("baseline not intact: ", e)
		}
	}
	remove := func(p string, f func(src, dst string) error) error {
		_, e := removeFix(p, survey(p, new), onGame(f))
		return e
	}

	// Fails without touching anything: still patched, still removable, and said so.
	dir, p := fresh()
	e := remove(p, func(string, string) error { return errReplace })
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "unchanged (still the patched one)") || !strings.Contains(e.Error(), base) || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	intact(dir)
	if st := survey(p, new); !st.removable() || st.unfinished {
		t.Fatalf("%+v", st)
	}

	// Fails after removing the target: the baseline is what belongs there.
	e = remove(p, func(src, dst string) error {
		if e := os.Remove(dst); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "written back") {
		t.Fatal(e)
	}
	if e = verify(p, digest(old)); e != nil {
		t.Fatal(e)
	}
	intact(dir)

	// Fails leaving something else in place: the message must name the copy and
	// say not to launch. "permission denied" on its own is no help.
	dir, p = fresh()
	e = remove(p, func(src, dst string) error {
		if e := os.WriteFile(dst, []byte("half-written"), 0600); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "no longer matches either version") || !strings.Contains(e.Error(), "do not launch") || !strings.Contains(e.Error(), "copy "+filepath.Join(backupFolder, base)+" back to "+exeName) {
		t.Fatal(e)
	}
	intact(dir)

	// Reports an error although the swap took place: back as found, and said so.
	dir, p = fresh()
	e = remove(p, func(src, dst string) error {
		if e := os.Rename(src, dst); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "as it was found is in place and verified") || verify(p, digest(old)) != nil {
		t.Fatal(e)
	}
	// The record says removal began; another click finishes it.
	if st := survey(p, old); !st.unfinished || !st.removable() {
		t.Fatalf("%+v", st)
	}
	if e = removeTransaction(p, os.Rename); e != nil || survey(p, old).removable() {
		t.Fatal(e)
	}

	// Leaves the target unreadable (here: replaced by a directory).
	dir, p = fresh()
	e = remove(p, func(src, dst string) error {
		if e := os.Remove(dst); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(dst, 0700); e != nil {
			t.Fatal(e)
		}
		return errReplace
	})
	if !errors.Is(e, errReplace) || !strings.Contains(e.Error(), "could not be read afterwards") || !strings.Contains(e.Error(), base) {
		t.Fatal(e)
	}
	intact(dir)

	// The replacement claims success but the result is not the baseline.
	dir, p = fresh()
	e = remove(p, func(src, dst string) error { return os.WriteFile(dst, []byte("something else"), 0600) })
	if e == nil || !strings.Contains(e.Error(), "could not be verified") || !strings.Contains(e.Error(), "do not launch") || !strings.Contains(e.Error(), base) {
		t.Fatal(e)
	}
	intact(dir)

	// The record cannot be written: nothing is changed.
	dir, p = fresh()
	_, e = removeFix(p, survey(p, new), failing(recordName))
	if e == nil || !strings.Contains(e.Error(), "installation record could not be written, so nothing was changed") || verify(p, digest(new)) != nil {
		t.Fatal(e)
	}
	intact(dir)

	// The executable is no longer the one that was looked at.
	dir, p = fresh()
	st := survey(p, new)
	os.WriteFile(p, []byte("updated"), 0600)
	if _, e = removeFix(p, st, os.Rename); e == nil || !strings.Contains(e.Error(), "nothing was changed") {
		t.Fatal("overwrote unrelated changes: ", e)
	}
	if b, _ := os.ReadFile(p); string(b) != "updated" {
		t.Fatal("overwrote unrelated changes")
	}
	intact(dir)
}

// A read-only executable is the one refusal whose cause the patcher can name.
func TestReadOnlyHint(t *testing.T) {
	p := filepath.Join(t.TempDir(), exeName)
	if e := os.WriteFile(p, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	cause := errors.New("access denied")
	if e := whatNext(p, cause); e != cause {
		t.Fatal("hint added for a writable file: ", e)
	}
	if e := os.Chmod(p, 0400); e != nil {
		t.Fatal(e)
	}
	e := whatNext(p, cause)
	if e == nil || !errors.Is(e, cause) || !strings.Contains(e.Error(), exeName+" is marked read-only") || strings.Contains(e.Error(), filepath.Dir(p)) {
		t.Fatal(e)
	}
	if whatNext(p, nil) != nil {
		t.Fatal("an error made out of nothing")
	}
	if e := whatNext(filepath.Join(t.TempDir(), "missing"), cause); e != cause {
		t.Fatal(e)
	}
	os.Chmod(p, 0600)
}
