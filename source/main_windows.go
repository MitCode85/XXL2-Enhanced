//go:build windows

package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var user = syscall.NewLazyDLL("user32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var dlg = syscall.NewLazyDLL("comdlg32.dll")
var create = user.NewProc("CreateWindowExW")
var send = user.NewProc("SendMessageW")
var setText = user.NewProc("SetWindowTextW")
var enable = user.NewProc("EnableWindow")
var def = user.NewProc("DefWindowProcW")
var message = user.NewProc("MessageBoxW")
var font = gdi.NewProc("GetStockObject")
var replaceFile = kernel.NewProc("ReplaceFileW")
var hwnd, combo, status, applyBtn, restoreBtn, detailsBtn uintptr
var busy bool
var uiFont uintptr      // the system's message font, which every control uses
var lineH int           // the height of a line of text in it
var editionText uintptr // which build was found, beside "Game location:"
var details [4]uintptr  // status words: keyboard fix, gameplay update fix, engine timing fix, 4 GB flag
var cameraWord uintptr  // and the camera fix
var laaBox uintptr      // tick box of the 4 GB flag

// The modern controls, an essential feature like the fixes: what they are (the
// line names the movement keys for the keyboard in use), the status word, and
// the line about saved key bindings above the mouse settings.
var modernLine, modernStatus, modernNote uintptr

// french is the keyboard that line was last written for. Apply installs the
// layout for the same keyboard, so that what is shown and what is done cannot
// differ.
var french bool

var want = defaultOptions
var kept = choices{} // what was selected for installations other than the one shown

// Minimum picture ratio: a drop-down whose entries map to aspectChoices (zero
// for "Keep current"), the current value beside it, and a line that states,
// when it is so, that this display is narrower than that value.
var aspectBox, aspectDetail, barsText uintptr
var aspectChoices []float32
var aspectSel int
var monitors int // how many displays the desktop spans

// Mouse settings line, under the native-controls row: two fields, a tick box
// and Reset. The fields show what the executable holds until the player types
// something else; mouseProblem says what is wrong with what was typed.
var sensEdit, zoomEdit, invertBox uintptr
var mouseLine []uintptr // every control on the line, to enable and disable together
var mouseProblem string
var mouseQuiet bool // the fields are being filled in by the program, not typed into

// What the last look at the selected executable found. Reading and analysing it
// is the slow part (some 13 MB read, hashed and trial-patched, and the backup
// checked), so that is done when the file may have changed: on selecting,
// rescanning, applying, restoring and coming back from another program. Ticking
// a box or choosing an aspect ratio only redraws from this.
var loaded struct {
	ok      bool         // analysed; the three fields below are valid
	fs      []Fix        // the fix rows
	asp     aspectState  // the aspect-ratio row
	mouse   mouseState   // the mouse settings of the installed native controls
	inst    installState // where the installation stands: the way back, and what is recorded about the key bindings
	was     []Fix        // the fix rows read from the game as it was found, when there is a copy of that
	edition string       // which build it is, for a label
	saved   [2]int       // what the saved settings hold, seen from the two layouts Apply can install (other, French)
	picture savedPicture // what the saved settings say about the picture the game draws
	b       []byte       // the file, kept for Details
	problem error        // why not ok
}

// settingsPending reports that the last Apply patched the executable but has
// still to deal with the saved key bindings.
func settingsPending() bool {
	return loaded.ok && openStep(loaded.inst, loaded.b)
}

var candidates []string
var selectedPath string
var analyzedHash string

const (
	idCombo    = 100
	idBrowse   = 101
	idScan     = 102
	idApply    = 103
	idRestore  = 104
	idFolder   = 105
	idAbout    = 106
	idLAA      = 107
	idDetails  = 109
	idAspect   = 110
	idSens     = 112
	idZoom     = 113
	idInvert   = 114
	idMouseDef = 115
)

const (
	bsAutoCheckbox = 0x3  // BS_AUTOCHECKBOX
	bmGetCheck     = 0xF0 // BM_GETCHECK
	bmSetCheck     = 0xF1 // BM_SETCHECK
	bnClicked      = 0    // BN_CLICKED
)

func check(h uintptr, v bool) {
	var n uintptr
	if v {
		n = 1
	}
	send.Call(h, bmSetCheck, n, 0)
}
func txt(h uintptr, s string) {
	if h != sensEdit && h != zoomEdit && getTextN(h, 1024) == s {
		return // unchanged: no repaint
	}
	p, _ := syscall.UTF16PtrFromString(s)
	setText.Call(h, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}
func getText(h uintptr) string { return getTextN(h, 64) }
func getTextN(h uintptr, n int) string {
	buf := make([]uint16, n)
	user.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}
func msg(s string, flags uintptr) uintptr {
	a, _ := syscall.UTF16PtrFromString(s)
	b, _ := syscall.UTF16PtrFromString("XXL 2 Enhanced")
	r, _, _ := message.Call(hwnd, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), flags)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	return r
}

// on enables or disables a control, and leaves one that is already as wanted
// alone.
func on(h uintptr, v bool) {
	var n uintptr
	if v {
		n = 1
	}
	if is, _, _ := user.NewProc("IsWindowEnabled").Call(h); (is != 0) != v {
		enable.Call(h, n)
	}
}

// control creates a child window. A STATIC shows its text as it is, ampersands
// included; a LABEL is a static whose ampersand marks the key that, with Alt,
// goes to the control created after it, as in a button's own text.
func control(class, text string, style uintptr, x, y, w, h, id int) uintptr {
	if class == "STATIC" {
		style |= 0x80 // SS_NOPREFIX
	} else if class == "LABEL" {
		class = "STATIC"
	}
	c, _ := syscall.UTF16PtrFromString(class)
	t, _ := syscall.UTF16PtrFromString(text)
	r, _, e := create.Call(0, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)), 0x50000000|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), hwnd, uintptr(id), 0, 0)
	runtime.KeepAlive(c)
	runtime.KeepAlive(t)
	if r == 0 {
		panic(e)
	}
	send.Call(r, 0x30, uiFont, 1) // WM_SETFONT
	return r
}

// logFont and nonClientMetrics are LOGFONTW and NONCLIENTMETRICSW.
type logFont struct {
	height, width, escapement, orientation, weight                                              int32
	italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitchAndFamily byte
	faceName                                                                                    [32]uint16
}
type nonClientMetrics struct {
	size                                                                uint32
	borderWidth, scrollWidth, scrollHeight, captionWidth, captionHeight int32
	captionFont                                                         logFont
	smCaptionWidth, smCaptionHeight                                     int32
	smCaptionFont                                                       logFont
	menuWidth, menuHeight                                               int32
	menuFont, statusFont, messageFont                                   logFont
	paddedBorderWidth                                                   int32
}

// systemFont is the font Windows uses for message boxes, which is the system's
// user-interface font (Segoe UI on current versions); failing that, the stock one.
func systemFont() uintptr {
	var m nonClientMetrics
	m.size = uint32(unsafe.Sizeof(m))
	if r, _, _ := user.NewProc("SystemParametersInfoW").Call(0x29, uintptr(m.size), uintptr(unsafe.Pointer(&m)), 0); r != 0 { // SPI_GETNONCLIENTMETRICS
		if f, _, _ := gdi.NewProc("CreateFontIndirectW").Call(uintptr(unsafe.Pointer(&m.messageFont))); f != 0 {
			return f
		}
	}
	f, _, _ := font.Call(17) // DEFAULT_GUI_FONT
	return f
}

type rect struct{ left, top, right, bottom int32 }

// textSize measures text in the window's font: the width of the widest line and
// the height, wrapped at the given width, or on one line when the width is zero.
// The layout is built from these, so that no font clips a label.
func textSize(text string, width int) (int, int) {
	dc, _, _ := user.NewProc("GetDC").Call(hwnd)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, uiFont)
	t, _ := syscall.UTF16FromString(text)
	r := rect{right: int32(width)}
	flags := uintptr(0x400 | 0x800 | 0x20) // DT_CALCRECT, DT_NOPREFIX, DT_SINGLELINE
	if width > 0 {
		flags = 0x400 | 0x800 | 0x10 // ... DT_WORDBREAK
	}
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(&t[0])), uintptr(len(t)-1), uintptr(unsafe.Pointer(&r)), flags)
	gdi.NewProc("SelectObject").Call(dc, old)
	user.NewProc("ReleaseDC").Call(hwnd, dc)
	runtime.KeepAlive(t)
	return int(r.right), int(r.bottom)
}
func regOpen(root syscall.Handle, key string, view uint32) (syscall.Handle, error) {
	var h syscall.Handle
	p, e := syscall.UTF16PtrFromString(key)
	if e != nil {
		return 0, e
	}
	e = syscall.RegOpenKeyEx(root, p, 0, 0x20019|view, &h)
	return h, e
}
func regVal(h syscall.Handle, name string) string {
	p, e := syscall.UTF16PtrFromString(name)
	if e != nil {
		return ""
	}
	var n, t uint32
	if syscall.RegQueryValueEx(h, p, nil, &t, nil, &n) != nil || n < 2 || n > 65536 || (t != 1 && t != 2) {
		return ""
	}
	b := make([]uint16, (n+1)/2)
	if syscall.RegQueryValueEx(h, p, nil, &t, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
		return ""
	}
	s := syscall.UTF16ToString(b)
	if t == 2 {
		z, _ := syscall.UTF16PtrFromString(s)
		buf := make([]uint16, 32768)
		r, _, _ := kernel.NewProc("ExpandEnvironmentStringsW").Call(uintptr(unsafe.Pointer(z)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if r > 0 && r <= uintptr(len(buf)) {
			s = syscall.UTF16ToString(buf)
		}
	}
	return s
}
func registrySteam() []string {
	var out []string
	for _, root := range []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE} {
		for _, view := range []uint32{0, 0x100, 0x200} {
			h, e := regOpen(root, `Software\Valve\Steam`, view)
			if e != nil {
				continue
			}
			for _, key := range []string{"SteamPath", "InstallPath"} {
				if p := regVal(h, key); p != "" {
					out = append(out, p)
				}
			}
			syscall.RegCloseKey(h)
		}
	}
	return out
}
func registryGOG() []string {
	var out []string
	for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
		for _, view := range []uint32{0, 0x100, 0x200} {
			h, e := regOpen(root, `Software\GOG.com\Games`, view)
			if e != nil {
				continue
			}
			for i := uint32(0); i < 20000; i++ {
				buf := make([]uint16, 256)
				n := uint32(len(buf))
				if syscall.RegEnumKeyEx(h, i, &buf[0], &n, nil, nil, nil, nil) != nil {
					break
				}
				k, e := regOpen(h, syscall.UTF16ToString(buf), 0)
				if e != nil {
					continue
				}
				for _, key := range []string{"path", "PATH", "install_path"} {
					if p := regVal(k, key); p != "" {
						out = append(out, filepath.Join(p, exeName))
					}
				}
				if p := regVal(k, "exe"); strings.EqualFold(filepath.Base(p), exeName) {
					if !filepath.IsAbs(p) {
						p = filepath.Join(regVal(k, "path"), p)
					}
					out = append(out, p)
				}
				syscall.RegCloseKey(k)
			}
			syscall.RegCloseKey(h)
		}
	}
	return out
}
func addCandidate(path string) int {
	if path == "" {
		return -1
	}
	if st, e := os.Stat(path); e == nil && st.IsDir() {
		path = filepath.Join(path, exeName)
	}
	if !strings.EqualFold(filepath.Base(path), exeName) {
		return -1
	}
	p, e := filepath.Abs(path)
	if e != nil {
		return -1
	}
	s, e := os.Stat(p)
	if e != nil || !s.Mode().IsRegular() {
		return -1
	}
	for i, c := range candidates {
		if strings.EqualFold(c, p) {
			return i
		}
	}
	candidates = append(candidates, p)
	z, _ := syscall.UTF16PtrFromString(p)
	send.Call(combo, 0x143, 0, uintptr(unsafe.Pointer(z)))
	runtime.KeepAlive(z)
	return len(candidates) - 1
}
func choose(i int) {
	if i < 0 || i >= len(candidates) {
		return
	}
	send.Call(combo, 0x14e, uintptr(i), 0)
	changed := candidates[i] != selectedPath
	if changed {
		// What was selected stays with its installation, and comes back with it.
		kept.keep(selectedPath, want)
		want = kept.of(candidates[i])
	}
	selectedPath = candidates[i]
	refresh(changed)
}

// frenchKeyboard makes the choice the game makes between its two default
// tables: the language of the current keyboard layout is one of three French ones.
func frenchKeyboard() bool {
	h, _, _ := user.NewProc("GetKeyboardLayout").Call(0)
	switch uint16(h) {
	case 0x040c, 0x080c, 0x180c:
		return true
	}
	return false
}

// devMode is DEVMODEW as used for display settings.
type devMode struct {
	deviceName                                                                                     [32]uint16
	specVersion, driverVersion, size, driverExtra                                                  uint16
	fields                                                                                         uint32
	position                                                                                       [2]int32
	orientation, fixedOutput                                                                       uint32
	color, duplex, yResolution, ttOption, collate                                                  int16
	formName                                                                                       [32]uint16
	logPixels                                                                                      uint16
	bitsPerPel, pelsWidth, pelsHeight, displayFlags, displayFrequency                              uint32
	icmMethod, icmIntent, mediaType, ditherType, reserved1, reserved2, panningWidth, panningHeight uint32
}

// screenSize is the current mode of the primary display in real pixels. Whether
// that is the size of the game's picture depends on the game's own settings
// (savedPicture).
func screenSize() (int, int) {
	var dm devMode
	dm.size = uint16(unsafe.Sizeof(dm))
	r, _, _ := user.NewProc("EnumDisplaySettingsW").Call(0, 0xFFFFFFFF, uintptr(unsafe.Pointer(&dm))) // ENUM_CURRENT_SETTINGS
	if r != 0 && dm.pelsWidth > 0 && dm.pelsHeight > 0 {
		return int(dm.pelsWidth), int(dm.pelsHeight)
	}
	w, _, _ := user.NewProc("GetSystemMetrics").Call(0)
	h, _, _ := user.NewProc("GetSystemMetrics").Call(1)
	return int(w), int(h)
}

// displayCount is the number of monitors the desktop spans.
func displayCount() int {
	n, _, _ := user.NewProc("GetSystemMetrics").Call(80) // SM_CMONITORS
	return int(n)
}

// listRatios fills the drop-down: "Keep current" first, then this display's
// own ratio if it has a usable shape, then the standard ones. It is filled
// again when the display changes.
func listRatios() {
	send.Call(aspectBox, 0x14b, 0, 0) // CB_RESETCONTENT
	aspectChoices, aspectSel = nil, 0
	add := func(label string, v float32) {
		z, _ := syscall.UTF16PtrFromString(label)
		send.Call(aspectBox, 0x143, 0, uintptr(unsafe.Pointer(z)))
		runtime.KeepAlive(z)
		aspectChoices = append(aspectChoices, v)
	}
	add("Keep current", 0)
	screenW, screenH = screenSize()
	monitors = displayCount()
	if r, ok := displayRatio(screenW, screenH); ok {
		add(fmt.Sprintf("This display (%d x %d)", screenW, screenH), r)
	}
	for _, p := range aspectPresets {
		label := p.label
		if math.Float32bits(p.value()) == gameAspectBits {
			label += " (game default)"
		}
		add(label, p.value())
	}
}
func scan() {
	prev := selectedPath
	send.Call(combo, 0x14b, 0, 0)
	candidates = nil
	selectedPath = ""
	if p, e := os.Executable(); e == nil {
		addCandidate(filepath.Join(filepath.Dir(p), exeName))
	}
	if p, e := os.Getwd(); e == nil {
		addCandidate(filepath.Join(p, exeName))
	}
	for _, p := range os.Args[1:] {
		addCandidate(p)
	}
	roots := registrySteam()
	gogRoots := []string{`C:\GOG Games`}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		// An unset variable must not turn into a path relative to the current folder.
		if p := os.Getenv(env); p != "" {
			roots = append(roots, filepath.Join(p, "Steam"))
			gogRoots = append(gogRoots, filepath.Join(p, "GOG Galaxy", "Games"))
		}
	}
	for _, root := range roots {
		for _, p := range steamCandidates(root) {
			addCandidate(p)
		}
	}
	for _, p := range registryGOG() {
		addCandidate(p)
	}
	for _, root := range gogRoots {
		for _, name := range []string{"Asterix & Obelix XXL 2", "Asterix and Obelix XXL 2", "Asterix & Obelix XXL2"} {
			addCandidate(filepath.Join(root, name, exeName))
		}
	}
	if i := addCandidate(prev); i >= 0 {
		selectedPath = candidates[i] // still the same installation: keep what was selected for it
		choose(i)
	} else if len(candidates) > 0 {
		choose(0)
	} else {
		refresh(true)
	}
}

// refresh looks at the selected installation again and redraws. fresh says
// that what is in the mouse fields belongs to something that is over (another
// installation, an Apply that went through); otherwise text the player is in
// the middle of typing is left as it is.
func refresh(fresh bool) {
	french = frenchKeyboard()
	load()
	showMouse(fresh)
	render()
}

// showMouse fills in the mouse settings: the player's choice if one has been
// made, otherwise what the executable holds. A field that already reads as the
// right value is left alone, caret and all. While the fields hold something
// that is not a setting, the player is typing or has yet to correct it, and
// nothing is filled in over that unless force says to.
func showMouse(force bool) {
	if !force && mouseProblem != "" {
		return
	}
	m := mouseShown(loaded.mouse, want)
	mouseQuiet = true
	if v, ok := parseNumber(getText(sensEdit)); !ok || v != m.Sensitivity {
		txt(sensEdit, number(m.Sensitivity))
	}
	if v, ok := parseNumber(getText(zoomEdit)); !ok || v != m.Zoom {
		txt(zoomEdit, number(m.Zoom))
	}
	check(invertBox, m.Invert)
	mouseQuiet = false
	mouseProblem = ""
}

// readMouse takes the mouse settings from the fields after the player has
// changed one of them.
func readMouse() {
	r, _, _ := send.Call(invertBox, bmGetCheck, 0, 0)
	m, problem := mouseFromText(getText(sensEdit), getText(zoomEdit), r == 1)
	if mouseProblem = problem; problem == "" {
		want.Mouse = m
	}
}

// load reads and analyses the selected executable.
func load() {
	loaded.ok, loaded.fs, loaded.asp, loaded.mouse, loaded.inst, loaded.was, loaded.b, loaded.problem = false, nil, aspectState{}, mouseState{}, installState{}, nil, nil, nil
	loaded.edition, loaded.saved, loaded.picture = "", [2]int{}, savedPicture{}
	analyzedHash = ""
	if selectedPath == "" {
		return
	}
	b, e := readGame(selectedPath)
	if e != nil {
		loaded.problem = e
		return
	}
	loaded.b = b
	a, e := analyze(b)
	if e != nil {
		loaded.problem = e
		return
	}
	analyzedHash = digest(b)
	loaded.fs = releaseFixes(b, a)
	loaded.asp = aspectStatus(b)
	loaded.mouse = mouseStatus(b)
	loaded.inst = survey(selectedPath, b)
	loaded.was = rowsAsFound(loaded.inst, loaded.fs)
	loaded.edition = edition(b)
	loaded.saved = [2]int{savedBindings(selectedPath, modernOther), savedBindings(selectedPath, modernFrench)}
	loaded.picture = pictureSaved(selectedPath)
	loaded.ok = true
}

// render shows what load found, for the current selection. Every control is
// given its state once: disabling the control that has the keyboard focus, even
// for a moment, takes the focus away from it, and the player may be typing in it.
func render() {
	on(detailsBtn, loaded.b != nil)
	txt(modernLine, modernSays(french))
	if !loaded.ok {
		on(applyBtn, false)
		on(restoreBtn, false)
		txt(editionText, "")
		for i := range details {
			txt(details[i], "Not checked")
		}
		txt(cameraWord, "Not checked")
		txt(modernStatus, "Not checked")
		txt(modernNote, "")
		check(laaBox, false)
		on(laaBox, false)
		send.Call(aspectBox, 0x14e, 0, 0)
		on(aspectBox, false)
		txt(aspectDetail, "Not checked")
		txt(barsText, "")
		for _, h := range mouseLine {
			on(h, false)
		}
		switch {
		case selectedPath == "":
			txt(status, "Game not found. Browse for "+exeName+" or drag it onto this window.")
		case loaded.problem != nil:
			txt(status, loaded.problem.Error()+" Select the game's "+exeName+" with Browse.")
		}
		return
	}
	fs, asp, mouse := loaded.fs, loaded.asp, loaded.mouse
	txt(editionText, "Detected: "+loaded.edition)
	for i := range details {
		txt(details[i], rowText(fs, loaded.was, i, want))
	}
	txt(cameraWord, rowText(fs, loaded.was, rowCamera, want))
	// A box is a choice to install: what is installed stays ticked and locked,
	// what is compatible follows the selection, anything else cannot be chosen.
	// The 4 GB flag is the one thing that has a box.
	check(laaBox, fs[rowLAA].Status == applied || fs[rowLAA].Status == ready && want.LAA)
	on(laaBox, fs[rowLAA].Status == ready)
	pending := settingsPending()
	word, _, _ := modernRow(fs, want, pending)
	txt(modernStatus, word)
	txt(modernNote, modernHint(fs, pending))
	// The drop-down follows the selection; an entry the user picked stays put even
	// when "This display" stands for the same ratio. A ratio that is no longer in
	// the list (the display has changed) is no longer selected.
	if math.Float32bits(aspectChoices[aspectSel]) != math.Float32bits(want.Aspect) {
		aspectSel = 0
		for i, v := range aspectChoices {
			if i > 0 && math.Float32bits(v) == math.Float32bits(want.Aspect) {
				aspectSel = i
				break
			}
		}
		want.Aspect = aspectChoices[aspectSel]
	}
	send.Call(aspectBox, 0x14e, uintptr(aspectSel), 0)
	on(aspectBox, asp.Found)
	txt(aspectDetail, aspectDisplay(asp))
	txt(barsText, barsLine(asp, screenW, screenH, monitors, loaded.picture))
	// The mouse settings mean something once mouse look is installed or ticked.
	// While a field holds something that is not a setting, the summary says what
	// is wrong with it and Apply waits.
	editable := mouseEditable(mouse, fs, want)
	for _, h := range mouseLine {
		on(h, editable)
	}
	removal := removalLine(loaded.inst)
	on(restoreBtn, loaded.inst.removable())
	if editable && mouseProblem != "" {
		txt(status, statusLine(mouseProblem, removal))
		on(applyBtn, false)
		return
	}
	saved := loaded.saved[0]
	if french {
		saved = loaded.saved[1]
	}
	txt(status, statusLine(summary(fs, asp, mouse, loaded.inst, want, pending, saved), removal))
	on(applyBtn, canApply(fs, asp, mouse, want, pending))
}

type openFileName struct {
	size                      uint32
	owner, instance           uintptr
	filter, customFilter      *uint16
	maxCust, filterIndex      uint32
	file                      *uint16
	maxFile                   uint32
	fileTitle                 *uint16
	maxFileTitle              uint32
	initialDir, title         *uint16
	flags                     uint32
	fileOffset, fileExtension uint16
	defExt                    *uint16
	custom, hook              uintptr
	template                  *uint16
	reserved                  uintptr
	reservedSize, flagsEx     uint32
}

func browse() {
	buf := make([]uint16, 32768)
	f := append(wideU("XXL 2 executable"), wideU(exeName)...)
	f = append(f, 0)
	title, _ := syscall.UTF16PtrFromString("Select oXXL2Game.exe")
	o := openFileName{owner: hwnd, filter: &f[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)), title: title, flags: 0x00001000 | 0x00000800 | 0x00080000 | 0x00000008}
	o.size = uint32(unsafe.Sizeof(o))
	// The dialog makes the folder that was browsed to the current directory of
	// the process, and the flag that asks it not to is documented as having no
	// effect for this function. That keeps the folder in use for as long as the
	// patcher is open, and Rescan looks in the current directory. So it is put
	// back afterwards.
	wd, we := os.Getwd()
	r, _, _ := dlg.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&o)))
	if we == nil {
		os.Chdir(wd)
	}
	if r != 0 {
		selectManual(syscall.UTF16ToString(buf))
	}
	runtime.KeepAlive(o)
	runtime.KeepAlive(buf)
	runtime.KeepAlive(f)
}
func wideU(s string) []uint16 { v, _ := syscall.UTF16FromString(s); return v }
func selectManual(p string) {
	if i := addCandidate(p); i >= 0 {
		choose(i)
	} else {
		msg("Select the existing game executable named "+exeName+".", 0x30)
	}
}

// replaceWindows swaps the verified temporary file into place. A virus scanner
// or indexer that opens either file at that moment makes ReplaceFileW fail with
// a sharing violation (32) or access denied (5) before it has changed anything;
// both usually clear within a moment, so only those two errors are retried, for
// under a second in total.
func replaceWindows(src, dst string) error {
	a, e := syscall.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	b, e := syscall.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	for wait := 50 * time.Millisecond; ; wait *= 2 {
		r, _, e := replaceFile.Call(uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(a)), 0, 0, 0, 0)
		runtime.KeepAlive(a)
		runtime.KeepAlive(b)
		if r != 0 {
			return nil
		}
		if e != syscall.Errno(5) && e != syscall.Errno(32) || wait > 400*time.Millisecond {
			return e
		}
		time.Sleep(wait)
	}
}
func guardGame() error {
	h, e := syscall.CreateToolhelp32Snapshot(2, 0)
	if e != nil {
		return e
	}
	defer syscall.CloseHandle(h)
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	e = syscall.Process32First(h, &p)
	for e == nil {
		if strings.EqualFold(syscall.UTF16ToString(p.ExeFile[:]), exeName) {
			return fmt.Errorf("Close the game and stop debugging it before making changes.")
		}
		e = syscall.Process32Next(h, &p)
	}
	if e != syscall.Errno(18) {
		return e
	}
	return nil
}
func lockGame(path string) (func(), error) {
	p, e := syscall.UTF16PtrFromString(path + ".xxl2fix.lock")
	if e != nil {
		return nil, e
	}
	h, e := syscall.CreateFile(p, 0x40000000|0x10000, 0, nil, 2, 0x04000000|0x80, 0)
	if e != nil {
		return nil, fmt.Errorf("The game folder is in use by another copy of the patcher, or cannot be written to: %w", e)
	}
	return func() { syscall.CloseHandle(h) }, nil
}
func doApply() {
	if analyzedHash == "" {
		return
	}
	if mouseEditable(loaded.mouse, loaded.fs, want) {
		if readMouse(); mouseProblem != "" {
			msg(mouseProblem, 0x30)
			return
		}
	}
	if now := frenchKeyboard(); now != french {
		// The box says which keys would be installed. If the keyboard has changed
		// since it was drawn, it is drawn again and nothing is done on the old word.
		french = now
		render()
		msg("The keyboard layout has changed. The modern controls would now be installed with "+movementKeys(french)+" for movement.\n\nNothing has been changed. Check the selection and click Apply changes again.", 0x30)
		return
	}
	if e := guardGame(); e != nil {
		msg(e.Error()+"\n\nNothing has been changed.", 0x30)
		return
	}
	b, e := readGame(selectedPath)
	if e != nil || digest(b) != analyzedHash {
		msg("The game executable has changed since the patcher looked at it, so nothing has been changed. It is being looked at again now: check the rows, then click Apply changes.", 0x30)
		refresh(false)
		return
	}
	a, e := analyze(b)
	if e != nil {
		msg(e.Error()+"\n\nNothing has been changed.", 0x10)
		return
	}
	out, names, e := buildReleaseBundle(b, a, want)
	if e != nil {
		msg("The changes could not be prepared: "+e.Error()+".\n\nNothing has been changed. Please report this with the text from Details.", 0x10)
		return
	}
	if len(names) == 0 && !settingsPending() {
		return
	}
	unlock, e := lockGame(selectedPath)
	if e != nil {
		msg("Nothing has been changed. "+failure(selectedPath, e), 0x10)
		return
	}
	defer unlock()
	if e = guardGame(); e != nil {
		msg(e.Error()+"\n\nNothing has been changed.", 0x30)
		return
	}
	st := survey(selectedPath, b) // where the installation stands now, not when the window last looked
	r, note, e := applyAll(selectedPath, b, out, names, st, french, guardGame, guardedReplace)
	switch {
	case e != nil:
		// The error says what failed and in what state the game is; what was done
		// about the key bindings before it, if anything, comes first.
		text := failure(selectedPath, e)
		if note != "" {
			text = note + "\n\n" + text
		}
		msg(text, 0x10)
		refresh(false) // the selection stays for another try
		return
	case len(names) == 0:
		// Only the saved key bindings were outstanding. If the record changed
		// behind the window and nothing was any more, there is nothing to say,
		// and no empty box to say it in.
		if note != "" {
			msg(note, 0x40)
		}
	default:
		text := "Applied and verified:\n" + strings.Join(names, "\n") + "\n\n" + wayBack(st, r, hadWorkaround(loaded.was)) + "\n\nLaunch the game normally through Steam, GOG or its shortcut."
		switch {
		case slices.Contains(names, controlsName):
			text += " The game's default controls are now " + movementKeys(french) + ", the mouse buttons and the wheel."
		case slices.Contains(names, nativeName):
			text += " Mouse look was installed without the modern key bindings: bind wheel up and down to camera zoom in the game's settings."
		}
		if note != "" {
			text += "\n\n" + note
		}
		msg(text, 0x40)
		// What was typed or chosen is now what is installed. The boxes stay as they
		// were set: something left unticked was left out on purpose, and is not
		// offered again as if it had been forgotten.
		want.Mouse, want.Aspect = mouseSettings{}, 0
	}
	refresh(true)
}

// guardedReplace swaps a prepared file into place unless the game has been
// started in the meantime.
func guardedReplace(src, dst string) error {
	if e := guardGame(); e != nil {
		return e
	}
	return replaceWindows(src, dst)
}
func doRemove() {
	if analyzedHash == "" {
		return
	}
	b, e := readGame(selectedPath)
	if e != nil || digest(b) != analyzedHash {
		msg("The game executable has changed since the patcher looked at it, so nothing has been changed. It is being looked at again now: check the rows, then try again.", 0x30)
		refresh(false)
		return
	}
	st := survey(selectedPath, b)
	if !st.removable() {
		if line := removalLine(st); line != "" {
			msg(line, 0x30)
		}
		refresh(false)
		return
	}
	if msg(removalQuestion(st, hadWorkaround(loaded.was)), 0x34|0x100) != 6 { // warning, Yes and No, No as the default button
		return
	}
	unlock, e := lockGame(selectedPath)
	if e != nil {
		msg("Nothing has been changed. "+failure(selectedPath, e), 0x10)
		return
	}
	defer unlock()
	// The question was about the installation as it stood before it was asked.
	// With the folder locked it is looked at once more, as Apply does: removal
	// goes by what is there now, and only if the answer still fits it.
	now, e := readGame(selectedPath)
	if e != nil || digest(now) != analyzedHash {
		msg("The game executable has changed since the patcher looked at it, so nothing has been changed. It is being looked at again now: check the rows, then try again.", 0x30)
		refresh(false)
		return
	}
	then := st
	if st = survey(selectedPath, now); !stillAsked(then, st, hadWorkaround(loaded.was)) {
		msg("What is kept for this installation has changed since the question was asked, so nothing has been changed. It is being looked at again now: check the rows, then try again.", 0x30)
		refresh(false)
		return
	}
	note, done, e := removeAll(selectedPath, st, guardGame, guardedReplace)
	switch {
	case e != nil:
		msg(failure(selectedPath, e), 0x10)
		refresh(false)
		return
	case done:
		text := "XXL 2 Enhanced has been removed. The game executable is as it was found, and verified."
		if note != "" {
			text += "\n\n" + note
		}
		msg(text, 0x40)
		want = defaultOptions // back to the starting selection, whatever was ticked before
		kept.forget(selectedPath)
	default:
		// Said as it is: the executable is back, and something is still to do.
		msg("The game executable is back as it was found, and verified. Removal is not finished yet.\n\n"+note+"\n\nClick Remove XXL 2 Enhanced again to finish.", 0x30)
	}
	refresh(true)
}
func openFolder() {
	if selectedPath == "" {
		return
	}
	p, _ := syscall.UTF16PtrFromString(filepath.Dir(selectedPath))
	op, _ := syscall.UTF16PtrFromString("open")
	r, _, _ := shell.NewProc("ShellExecuteW").Call(hwnd, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(p)), 0, 0, 1)
	if r <= 32 {
		msg("Could not open the game directory.", 0x30)
	}
}

// buildUI lays the window out from the top down, measuring every text in the
// system font, so that the same code fits whatever font and size that is. It
// returns the size the client area needs. Controls are created in the order
// the Tab key should reach them.
func buildUI() (int, int) {
	uiFont = systemFont()
	_, lineH = textSize("Ag", 0)
	french = frenchKeyboard()
	const (
		width  = 720        // client width
		margin = 12         // window edge to group edge
		left   = 24         // where text inside a group begins
		right  = width - 24 // where it ends
		word   = 500        // where the status words begin
		indent = left + 18  // text that belongs to the box above it
		tick   = 0x10000 | bsAutoCheckbox
		edit   = 0x00800000 | 0x10000 | 0x80 // WS_BORDER, WS_TABSTOP, ES_AUTOHSCROLL
	)
	L := lineH
	box, field, button := L+6, L+8, L+12 // heights: a tick box, an input field, a button
	wide := func(text string) int { w, _ := textSize(text, 0); return w + 2 }
	// text creates a label as high as its words need at that width.
	text := func(s string, x, y, w int) (uintptr, int) {
		_, h := textSize(s, w)
		return control("STATIC", s, 0, x, y, w, h, 0), h
	}
	// room is the height the tallest of some texts needs: space kept for a label
	// whose words change.
	room := func(w int, texts ...string) int {
		most := L
		for _, s := range texts {
			if _, h := textSize(s, w); h > most {
				most = h
			}
		}
		return most
	}
	// group starts a titled frame at y and returns what closes it at its lower edge.
	group := func(title string, y int) func(bottom int) {
		g := control("BUTTON", title, 0x7, margin, y, width-2*margin, 10, 0) // BS_GROUPBOX
		return func(bottom int) {
			user.NewProc("MoveWindow").Call(g, margin, uintptr(y), width-2*margin, uintptr(bottom-y), 1)
		}
	}

	y := 8
	w := wide("Game location:")
	control("LABEL", "&Game location:", 0, margin, y, w, L, 0)
	editionText = control("STATIC", "", 0, margin+w+12, y, width-2*margin-w-12, L, 0)
	y += L + 4
	browse, rescan := wide("Browse...")+28, wide("Rescan")+28
	combo = control("COMBOBOX", "", 0x00200000|0x10000|3, margin, y+1, width-2*margin-browse-rescan-16, 250, idCombo)
	control("BUTTON", "Bro&wse...", 0x10000, width-margin-rescan-8-browse, y, browse, button, idBrowse)
	control("BUTTON", "Re&scan", 0x10000, width-margin-rescan, y, rescan, button, idScan)
	y += button + 6

	// Essential fixes: no boxes, they go in whenever they fit. Name, what it
	// does, and the status word, on one line where the font allows. The camera
	// fix and the modern controls are among them.
	end := group("Essential fixes (applied automatically)", y)
	y += L + 6
	essential := []struct{ name, hint string }{
		{"Keyboard input fix", "Fixes unresponsive actions and modifier-key interference."},
		{pumpName, "Fixes uneven movement while a key is held."},
		{pacingName, "Fixes the low frame rate; replaces the earlier workaround."},
		{cameraName, cameraSays},
		{modernName, modernSays(french)},
	}
	x := left
	for _, f := range essential {
		x = max(x, left+wide(f.name)+14)
	}
	for i, f := range essential {
		control("STATIC", f.name, 0, left, y, x-left-4, L, 0)
		h := room(word-x-8, f.hint)
		if f.name == modernName {
			h = room(word-x-8, modernSays(false), modernSays(true)) // either keyboard
		}
		hint := control("STATIC", f.hint, 0, x, y, word-x-8, h, 0)
		state := control("STATIC", "", 0, word, y, right-word, L, 0)
		switch f.name {
		case cameraName:
			cameraWord = state
		case modernName:
			modernLine, modernStatus = hint, state
		default:
			details[i] = state
		}
		y += h + 6
	}
	end(y + 2)
	y += 8

	// Control settings: what happens to saved key bindings, and the mouse settings.
	end = group("Control settings", y)
	y += L + 6
	h := room(right-left, modernHint([]Fix{rowControls: {Status: ready}}, false), modernHint([]Fix{rowControls: {Status: applied}}, false), modernHint([]Fix{rowControls: {Status: applied}}, true), modernHint([]Fix{rowControls: {Status: unsupported}}, false))
	modernNote = control("STATIC", "", 0, left, y, right-left, h, 0)
	y += h + 6
	// The defaults shown are the ones the patcher installs: the same constants.
	x = left
	w = wide("Mouse look sensitivity:")
	sensLabel := control("LABEL", "Mouse &look sensitivity:", 0, x, y+4, w, L, 0)
	sensEdit = control("EDIT", "", edit, x+w+6, y, 60, field, idSens)
	x += w + 6 + 60 + 6
	usual := "(default " + number(defaultMouse.Sensitivity) + ")"
	sensUsual := control("STATIC", usual, 0, x, y+4, wide(usual), L, 0)
	x += wide(usual) + 22
	w = wide("Wheel zoom multiplier:")
	zoomLabel := control("LABEL", "Wheel &zoom multiplier:", 0, x, y+4, w, L, 0)
	zoomEdit = control("EDIT", "", edit, x+w+6, y, 56, field, idZoom)
	x += w + 6 + 56 + 6
	usual = "(default " + number(defaultMouse.Zoom) + ")"
	zoomUsual := control("STATIC", usual, 0, x, y+4, wide(usual), L, 0)
	send.Call(sensEdit, 0xC5, 12, 0) // EM_SETLIMITTEXT
	send.Call(zoomEdit, 0xC5, 12, 0)
	y += field + 4
	invertBox = control("BUTTON", "&Invert horizontal mouse look", tick, left, y+2, wide("Invert horizontal mouse look")+24, box, idInvert)
	w = wide("Reset mouse settings") + 28
	reset := control("BUTTON", "Rese&t mouse settings", 0x10000, right-w, y, w, button, idMouseDef)
	y += button + 4
	mouseHint, h := text("Higher values turn the camera further per mouse movement and zoom further per wheel step.", left, y, right-left)
	y += h + 6
	mouseLine = []uintptr{sensLabel, sensEdit, sensUsual, zoomLabel, zoomEdit, zoomUsual, invertBox, reset, mouseHint}
	end(y)
	y += 6

	// Additional enhancements: both left alone unless chosen.
	end = group("Additional enhancements", y)
	y += L + 6
	laaBox = control("BUTTON", "&Extended memory support (4 GB)", tick, left, y-2, word-left-8, box, idLAA)
	details[rowLAA] = control("STATIC", "", 0, word, y, right-word, L, 0)
	y += box
	_, h = text("Allows the game to use a larger memory address space. No effect on frame rate or stability is claimed.", indent, y, right-indent)
	y += h + 6
	label := aspectName + " (experimental)"
	w = wide(label)
	control("LABEL", strings.Replace(label, "picture", "&picture", 1), 0, left, y+4, w, L, 0)
	aspectBox = control("COMBOBOX", "", 0x00200000|0x10000|3, left+w+10, y, word-left-w-22, 300, idAspect)
	aspectDetail = control("STATIC", "", 0, word, y+4, right-word, L, 0)
	listRatios()
	y += field + 4
	_, h = text("Controls the minimum picture aspect ratio. Values wider than your display may introduce black bars and camera framing issues. This is not a comprehensive ultrawide fix.", indent, y, right-indent)
	y += h + 4
	// Room for the longest thing the line about this display can say.
	widest := aspectState{Found: true, Cur: aspectPresets[len(aspectPresets)-3].value()}
	h = room(right-indent, barsLine(widest, 2560, 1080, 1, savedPicture{Read: true}), barsLine(widest, 2560, 1080, 1, savedPicture{}), barsLine(widest, 2560, 1080, 2, savedPicture{}))
	barsText = control("STATIC", "", 0, indent, y, right-indent, h, 0)
	y += h + 6
	end(y)
	y += 6

	// What Apply would do, and the buttons. Apply first and largest; the three
	// that change nothing are set apart at the right. Room is kept for about the
	// most the summary has to say at once: a first installation with every
	// setting changed.
	most := summary([]Fix{{Name: "Keyboard input fix", Status: ready}, {Name: pumpName, Status: ready}, {Name: pacingName, Status: ready, Update: true}, {Name: "Extended memory support (4 GB)", Status: ready}, {Status: ready}, {Status: ready}, {Name: cameraName, Status: ready}},
		aspectState{Found: true, Cur: 16.0 / 9}, mouseState{}, installState{found: true},
		Options{LAA: true, Native: true, Controls: true, Camera: true, Aspect: aspectPresets[len(aspectPresets)-2].value(), Mouse: mouseSettings{0.125, 125, true}}, false, savedOther)
	h = max(3*L, room(width-2*margin, most))
	status = control("STATIC", "", 0, margin, y, width-2*margin, h, 0)
	y += h + 6
	w = wide("Apply changes") + 44
	applyBtn = control("BUTTON", "&Apply changes", 0x10000|1, margin, y, w, button+4, idApply)
	x = margin + w + 8
	w = wide("Remove XXL 2 Enhanced") + 28
	restoreBtn = control("BUTTON", "&Remove XXL 2 Enhanced", 0x10000, x, y, w, button+4, idRestore)
	folder, more, about := wide("Open game folder")+28, wide("Details")+28, wide("About")+28
	x = width - margin - about - 8 - more - 8 - folder
	control("BUTTON", "&Open game folder", 0x10000, x, y, folder, button+4, idFolder)
	detailsBtn = control("BUTTON", "&Details", 0x10000, x+folder+8, y, more, button+4, idDetails)
	control("BUTTON", "A&bout", 0x10000, x+folder+8+more+8, y, about, button+4, idAbout)
	y += button + 4 + 10
	shell.NewProc("DragAcceptFiles").Call(hwnd, 1)
	return width, y
}

// fit gives the window the size its contents need, and moves it up if it would
// otherwise reach below the usable part of the screen.
func fit(clientW, clientH int) {
	r := rect{right: int32(clientW), bottom: int32(clientH)}
	user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&r)), windowStyle, 0, 0)
	w, h := r.right-r.left, r.bottom-r.top
	var at, work rect
	user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&at)))
	user.NewProc("SystemParametersInfoW").Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0) // SPI_GETWORKAREA
	x, y := at.left, at.top
	if work.bottom > work.top && y+h > work.bottom {
		y = max(work.top, work.bottom-h)
	}
	if work.right > work.left && x+w > work.right {
		x = max(work.left, work.right-w)
	}
	user.NewProc("MoveWindow").Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

const windowStyle = 0x00CA0000 // WS_CAPTION, WS_SYSMENU, WS_MINIMIZEBOX

func windowProc(h, m, w, l uintptr) uintptr {
	switch m {
	case 0x111:
		if busy {
			return 0
		}
		busy = true
		defer func() { busy = false }()
		id := int(w & 0xffff)
		switch id {
		case idCombo:
			if w>>16 == 1 {
				r, _, _ := send.Call(combo, 0x147, 0, 0)
				choose(int(r))
			}
		case idBrowse:
			browse()
		case idScan:
			scan()
		case idApply:
			doApply()
		case idRestore:
			doRemove()
		case idFolder:
			openFolder()
		case idLAA:
			if w>>16 == bnClicked {
				// The auto tick box has already flipped itself; record the choice.
				r, _, _ := send.Call(l, bmGetCheck, 0, 0)
				want.LAA = r == 1
				render()
			}
		case idSens, idZoom:
			if w>>16 == 0x300 && !mouseQuiet { // EN_CHANGE: the player typed
				readMouse()
				render()
			}
		case idInvert:
			if w>>16 == bnClicked {
				readMouse()
				render()
			}
		case idMouseDef:
			// Only the fields change: like everything else, it is written by Apply.
			want.Mouse = defaultMouse
			showMouse(true)
			render()
		case idAspect:
			if w>>16 == 1 { // CBN_SELCHANGE
				r, _, _ := send.Call(aspectBox, 0x147, 0, 0)
				if i := int(r); i >= 0 && i < len(aspectChoices) {
					aspectSel, want.Aspect = i, aspectChoices[i]
					render()
				}
			}
		case idDetails:
			if loaded.b != nil {
				notes := []string{describeInstallation(loaded.inst), describeSettings(selectedPath)}
				if settingsPending() {
					notes = append(notes, pendingNote)
				}
				msg(diagnostics(loaded.b, loaded.fs, loaded.was, want, settingsPending(), loaded.problem, notes...), 0x40)
			}
		case idAbout:
			msg(aboutText(), 0x40)
		}
		return 0
	case 0x28: // WM_NEXTDLGCTL: what a label's Alt key comes to; a dialog box would act on it by itself
		next := w
		if l&0xffff == 0 {
			focus, _, _ := user.NewProc("GetFocus").Call()
			next, _, _ = user.NewProc("GetNextDlgTabItem").Call(hwnd, focus, w)
		}
		if next != 0 {
			if code, _, _ := send.Call(next, 0x87, 0, 0); code&0x8 != 0 { // WM_GETDLGCODE: DLGC_HASSETSEL, an input field
				send.Call(next, 0xB1, 0, ^uintptr(0)) // EM_SETSEL: all of it, as when tabbing in
			}
			user.NewProc("SetFocus").Call(next)
		}
		return 0
	case 0x1C: // WM_ACTIVATEAPP: look again after returning from another application
		if w != 0 && !busy && applyBtn != 0 && selectedPath != "" {
			busy = true
			refresh(false)
			busy = false
		}
	case 0x51: // WM_INPUTLANGCHANGE: the box names the movement keys for the keyboard in use
		if !busy && applyBtn != 0 {
			french = frenchKeyboard()
			render()
		}
	case 0x7E: // WM_DISPLAYCHANGE: the list and the line about this display follow it
		if !busy && applyBtn != 0 {
			listRatios()
			render()
		}
	case 0x233:
		if busy {
			shell.NewProc("DragFinish").Call(w)
			return 0
		}
		busy = true
		defer func() { busy = false }()
		buf := make([]uint16, 32768)
		shell.NewProc("DragQueryFileW").Call(w, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		shell.NewProc("DragFinish").Call(w)
		selectManual(syscall.UTF16ToString(buf))
		return 0
	case 2:
		user.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := def.Call(h, m, w, l)
	return r
}

type wndClass struct {
	style                              uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
}
type winMsg struct {
	hwnd           uintptr
	msg            uint32
	wparam, lparam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

func main() {
	runtime.LockOSThread()
	defer func() {
		if e := recover(); e != nil {
			msg(fmt.Sprint(e), 0x10)
		}
	}()
	inst, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cls, _ := syscall.UTF16PtrFromString("XXL2FixWindow")
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
	wc := wndClass{proc: syscall.NewCallback(windowProc), instance: inst, cursor: cursor, icon: icon, background: 16, name: cls}
	r, _, e := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 {
		panic(e)
	}
	title, _ := syscall.UTF16PtrFromString("XXL 2 Enhanced " + version + " \u2014 Asterix & Obelix XXL 2 (2018 remaster)")
	hwnd, _, e = create.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), windowStyle, 0x80000000, 0x80000000, 740, 640, 0, 0, inst, 0)
	if hwnd == 0 {
		panic(e)
	}
	fit(buildUI())
	scan()
	user.NewProc("ShowWindow").Call(hwnd, 5)
	user.NewProc("UpdateWindow").Call(hwnd)
	var m winMsg
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if k, _, _ := user.NewProc("IsDialogMessageW").Call(hwnd, uintptr(unsafe.Pointer(&m))); k != 0 {
			continue
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
}
