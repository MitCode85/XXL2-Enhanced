//go:build windows

package main

// Windows-only tests. The portable suite swaps files with a plain rename; these
// run the code the patcher really uses on Windows: ReplaceFileW, the folder lock
// and the running-game check. They use the synthetic image, never a game file.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func windowsGame(t *testing.T) (dir, path string, stock []byte) {
	t.Helper()
	stock = mock{}.build()
	dir = t.TempDir()
	path = filepath.Join(dir, exeName)
	if e := os.WriteFile(path, stock, 0600); e != nil {
		t.Fatal(e)
	}
	return
}

// leftovers lists what the patcher itself left in the folder: copies it keeps
// (of the executable, and of the settings file), the installation record, and
// its own temporary files. Anything else (some ReplaceFileW implementations
// leave a scratch file of their own after a failure) is logged, not judged.
func leftovers(t *testing.T, dir string) (bak, json, temp []string) {
	t.Helper()
	es, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	inside, _ := os.ReadDir(filepath.Join(dir, backupFolder)) // copies and the record are in here
	for _, x := range append(es, inside...) {
		switch n := x.Name(); {
		case n == exeName, n == backupFolder && x.IsDir():
		case n == recordName:
			json = append(json, n)
		case strings.HasSuffix(n, ".bak"), strings.HasSuffix(n, ".exe"):
			bak = append(bak, n)
		case strings.HasPrefix(n, ".xxl2fix-") || strings.HasSuffix(n, ".xxl2fix.lock"):
			temp = append(temp, n)
		default:
			t.Log("file not created by the patcher: ", n)
		}
	}
	return
}

func TestWindowsApplyAndRemove(t *testing.T) {
	asGame(t) // all four fixes, so the swapped-in file is the larger, extended image
	dir, p, stock := windowsGame(t)
	a, e := analyze(stock)
	if e != nil {
		t.Fatal(e)
	}
	out, names, e := buildReleaseBundle(stock, a, fullBundle)
	if e != nil || len(names) != 5 || len(out) <= len(stock) {
		t.Fatal(e, names)
	}
	r, e := applyTransaction(p, stock, out, names, replaceWindows)
	if e != nil {
		t.Fatal(e)
	}
	got, e := readGame(p)
	if e != nil || !bytes.Equal(got, out) {
		t.Fatal("patched image not in place", e)
	}
	bak, js, temp := leftovers(t, dir)
	if len(bak) != 1 || len(js) != 1 || len(temp) != 0 || bak[0] != r.BaselineFile {
		t.Fatal(bak, js, temp)
	}
	// A later change: the record is replaced through ReplaceFileW as well, and
	// the copy kept while the change is under way is gone afterwards.
	wide, names, e := buildReleaseBundle(out, mustAnalyze(t, out), Options{Aspect: 2.4})
	if e != nil || len(names) != 1 {
		t.Fatal(e, names)
	}
	if r, e = applyTransaction(p, out, wide, names, replaceWindows); e != nil || r.Status != statusInstalled || verify(p, digest(wide)) != nil {
		t.Fatal(e, r.Status)
	}
	if bak, js, temp = leftovers(t, dir); len(bak) != 1 || len(js) != 1 || len(temp) != 0 || bak[0] != r.BaselineFile {
		t.Fatal(bak, js, temp)
	}
	if e = removeTransaction(p, replaceWindows); e != nil {
		t.Fatal(e)
	}
	if e = verify(p, digest(stock)); e != nil {
		t.Fatal(e)
	}
	if bak, js, temp = leftovers(t, dir); len(bak) != 1 || len(js) != 1 || len(temp) != 0 {
		t.Fatal("after removal: ", bak, js, temp)
	}
}

// Another program holding the executable open without delete sharing makes
// ReplaceFileW fail. The game must be unchanged and nothing left behind.
func TestWindowsReplaceBlockedByOpenHandle(t *testing.T) {
	dir, p, stock := windowsGame(t)
	name, e := syscall.UTF16PtrFromString(p)
	if e != nil {
		t.Fatal(e)
	}
	h, e := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		t.Fatal(e)
	}
	a, _ := analyze(stock)
	out, names, _ := buildReleaseBundle(stock, a, Options{})
	_, e = applyTransaction(p, stock, out, names, replaceWindows)
	syscall.CloseHandle(h)
	if e == nil {
		t.Fatal("replacement succeeded although the target was held open without delete sharing")
	}
	t.Log("expected failure: ", e)
	if e = verify(p, digest(stock)); e != nil {
		t.Fatal("game changed by a failed replacement: ", e)
	}
	if bak, js, temp := leftovers(t, dir); len(bak)+len(js)+len(temp) != 0 {
		t.Fatal("left behind: ", bak, js, temp)
	}
	// With the handle closed the same transaction goes through.
	if _, e = applyTransaction(p, stock, out, names, replaceWindows); e != nil {
		t.Fatal(e)
	}
}

// A scanner or indexer that has the file open for a moment must not fail the
// whole Apply: the swap is retried for a short while.
func TestWindowsReplaceWaitsOutABriefLock(t *testing.T) {
	dir, p, stock := windowsGame(t)
	name, e := syscall.UTF16PtrFromString(p)
	if e != nil {
		t.Fatal(e)
	}
	h, e := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		t.Fatal(e)
	}
	// What one attempt reports while the file is held, on this system.
	probe := filepath.Join(dir, ".xxl2fix-probe")
	if e = os.WriteFile(probe, stock, 0600); e != nil {
		t.Fatal(e)
	}
	src, _ := syscall.UTF16PtrFromString(probe)
	r, _, once := replaceFile.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(src)), 0, 0, 0, 0)
	os.Remove(probe)
	if r != 0 {
		syscall.CloseHandle(h)
		t.Skip("this system replaces a file that is held open; nothing to wait out")
	}
	t.Log("one attempt while the file is held: ", once)
	if once != syscall.Errno(5) && once != syscall.Errno(32) {
		syscall.CloseHandle(h)
		t.Skipf("held file reported as %v here, which is not one of the two errors that are retried", once)
	}
	released := make(chan time.Time, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		syscall.CloseHandle(h)
		released <- time.Now()
	}()
	a, _ := analyze(stock)
	out, names, _ := buildReleaseBundle(stock, a, Options{})
	if _, e = applyTransaction(p, stock, out, names, replaceWindows); e != nil {
		t.Fatal("a lock released after 200 ms still failed the swap: ", e)
	}
	if time.Now().Before(<-released) {
		t.Fatal("swap reported success before the file was released")
	}
	if e = verify(p, digest(out)); e != nil {
		t.Fatal(e)
	}
}

func TestWindowsReplaceMissingSource(t *testing.T) {
	dir, p, stock := windowsGame(t)
	if e := replaceWindows(filepath.Join(dir, "does-not-exist.tmp"), p); e == nil {
		t.Fatal("replaced from a missing file")
	}
	if e := verify(p, digest(stock)); e != nil {
		t.Fatal(e)
	}
}

func TestWindowsFolderLock(t *testing.T) {
	_, p, _ := windowsGame(t)
	unlock, e := lockGame(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e2 := lockGame(p); e2 == nil {
		t.Fatal("second lock acquired while the first is held")
	}
	unlock()
	if _, e = os.Stat(p + ".xxl2fix.lock"); !os.IsNotExist(e) {
		t.Fatal("lock file not removed on release: ", e)
	}
	unlock, e = lockGame(p)
	if e != nil {
		t.Fatal(e)
	}
	unlock()
}

// A game executable marked read-only cannot be replaced. It must be left as it
// is, with nothing left behind, and the error must say what to do.
func TestWindowsReadOnlyGame(t *testing.T) {
	dir, p, stock := windowsGame(t)
	if e := os.Chmod(p, 0400); e != nil {
		t.Fatal(e)
	}
	a, _ := analyze(stock)
	out, names, _ := buildReleaseBundle(stock, a, Options{})
	_, e := applyTransaction(p, stock, out, names, replaceWindows)
	if e == nil {
		os.Chmod(p, 0600)
		t.Skip("this system replaces a read-only file; nothing to report")
	}
	hint := whatNext(p, e)
	t.Log("reported as: ", hint)
	if !strings.Contains(hint.Error(), "is marked read-only") || !strings.Contains(hint.Error(), "the game executable is unchanged") {
		t.Fatal(hint)
	}
	if e = verify(p, digest(stock)); e != nil {
		t.Fatal("game changed by a refused replacement: ", e)
	}
	if bak, js, temp := leftovers(t, dir); len(bak)+len(js)+len(temp) != 0 {
		t.Fatal("left behind: ", bak, js, temp)
	}
	if e = os.Chmod(p, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = applyTransaction(p, stock, out, names, replaceWindows); e != nil {
		t.Fatal(e)
	}
}

// One Apply and one Remove XXL 2 Enhanced with everything going through
// ReplaceFileW: the executable, the record that is written again when the
// settings step is done, and the settings file in the save folder. Nothing of the patcher's may
// be left in the save folder, and the profile there must not change.
func TestWindowsApplyWithSavedBindings(t *testing.T) {
	asGame(t)
	custom := stockOther
	custom[7] = 0x0a
	g := newInstall(t, mock{}.build(), settingsWith(custom, ""))
	names, note := g.apply(everything, false, guardGame, replaceWindows)
	if r := g.record(); len(names) != 7 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() || g.copies() != 1 || r == nil || r.Settings.Original != custom || r.Status != statusInstalled {
		t.Fatal(names, note)
	}
	g.intact()
	if _, _, temp := leftovers(t, filepath.Dir(g.exe)); len(temp) != 0 {
		t.Fatal("temporary files left: ", temp)
	}
	if note = g.remove(guardGame, replaceWindows); !strings.Contains(note, "put back as they were") || g.bindings() != custom {
		t.Fatal(note)
	}
	g.intact()
	if now, _ := g.current(); !bytes.Equal(now, mock{}.build()) {
		t.Fatal("executable not put back")
	}
	if r := g.record(); r == nil || r.Status != statusRemoved {
		t.Fatal("the record does not say removal is finished")
	}
}

// Another program holding the settings file open (a sync client, say) makes the
// swap fail. The executable is patched, the settings are as they were and the
// step stays open; once the file is released, Apply finishes it.
func TestWindowsSettingsHeldOpen(t *testing.T) {
	asGame(t)
	old := settingsWith(stockOther, "")
	g := newInstall(t, mock{}.build(), old)
	name, e := syscall.UTF16PtrFromString(g.path)
	if e != nil {
		t.Fatal(e)
	}
	h, e := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		t.Fatal(e)
	}
	names, note := g.apply(everything, false, guardGame, replaceWindows)
	syscall.CloseHandle(h)
	t.Log("while the file is held: ", note)
	save := folder(t, filepath.Dir(g.path))
	if len(names) != 7 || !strings.Contains(note, "are as they were") || !strings.Contains(note, "Click Apply to try again") || save[settingsFile] != string(old) || save["Profile.ob"] != "progress" || !g.pending() {
		t.Fatal(names, note)
	}
	for n := range save {
		if strings.HasPrefix(n, ".xxl2fix-") {
			t.Fatal("temporary file left in the save folder: ", n)
		}
		if n != settingsFile && n != "Profile.ob" {
			t.Log("file not created by the patcher: ", n)
		}
	}
	names, note = g.apply(defaultOptions, false, guardGame, replaceWindows)
	if len(names) != 0 || !strings.Contains(note, "replaced with the new layout") || g.bindings() != modernOther || g.pending() || g.copies() != 1 {
		t.Fatal(names, note)
	}
}

// The layout test the game makes must be callable; which answer it gives depends
// on the machine.
func TestWindowsKeyboardLayout(t *testing.T) {
	t.Logf("French keyboard layout: %v (movement keys offered: %s)", frenchKeyboard(), movementKeys(frenchKeyboard()))
}

// The structure handed to EnumDisplaySettingsW must have the layout Windows
// expects, and the call must report a display size.
func TestWindowsDisplayMode(t *testing.T) {
	var dm devMode
	if unsafe.Sizeof(dm) != 220 || unsafe.Offsetof(dm.fields) != 72 || unsafe.Offsetof(dm.bitsPerPel) != 168 || unsafe.Offsetof(dm.pelsWidth) != 172 || unsafe.Offsetof(dm.pelsHeight) != 176 {
		t.Fatal("DEVMODEW layout: size ", unsafe.Sizeof(dm), ", width at ", unsafe.Offsetof(dm.pelsWidth))
	}
	w, h := screenSize()
	r, ok := displayRatio(w, h)
	t.Logf("display reported as %d x %d; ratio offered: %v (%v)", w, h, r, ok)
	if w <= 0 || h <= 0 {
		t.Fatal("no display size")
	}
}

func TestWindowsGuardWhenGameNotRunning(t *testing.T) {
	if e := guardGame(); e != nil {
		t.Fatal("no game process is expected on a test machine: ", e)
	}
}

// The structures handed to Windows to ask for its user-interface font, the
// font itself, and the measuring every position in the window is worked out from.
func TestWindowsSystemFont(t *testing.T) {
	var m nonClientMetrics
	if unsafe.Sizeof(logFont{}) != 92 || unsafe.Sizeof(m) != 504 || unsafe.Offsetof(m.messageFont) != 408 || unsafe.Offsetof(m.paddedBorderWidth) != 500 {
		t.Fatal("NONCLIENTMETRICSW layout: size ", unsafe.Sizeof(m), ", message font at ", unsafe.Offsetof(m.messageFont))
	}
	saved := uiFont
	defer func() { uiFont = saved }()
	if uiFont = systemFont(); uiFont == 0 {
		t.Fatal("no font")
	}
	w, h := textSize("Apply changes", 0)
	twice, same := textSize("Apply changes Apply changes", 0)
	across, wrapped := textSize(strings.Repeat("word ", 60), 200)
	t.Logf("one line is %d high; \"Apply changes\" is %d wide; 60 words at 200 wide need %d", h, w, wrapped)
	if w <= 0 || h <= 0 || twice <= w || same != h || across > 200 || wrapped < 3*h {
		t.Fatal("text is not measured")
	}
	if displayCount() < 1 {
		t.Fatal("no display counted")
	}
}
