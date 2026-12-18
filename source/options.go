package main

import (
	"fmt"
	"strings"
)

// Options holds what an Apply is asked for. The three fixes made in place
// (keyboard input, gameplay updates, engine timing) are installed whenever
// they fit and have no switch here. The camera fix and the modern controls are
// essential too, and the window always asks for them (see essentials); the
// switches remain so that each can be built, and tested, on its own.
type Options struct {
	LAA      bool          // Extended memory support (4 GB)
	Native   bool          // mouse look, cursor capture and wheel zoom
	Controls bool          // the modern default key bindings
	Camera   bool          // the camera fix
	Aspect   float32       // aspect ratio to set; zero leaves it as it is
	Mouse    mouseSettings // mouse settings to set; zero leaves them as they are
}

// mouse is the settings a new installation of the native controls gets: the
// ones chosen, or the defaults.
func (o Options) mouse() mouseSettings {
	if o.Mouse.valid() {
		return o.Mouse
	}
	return defaultMouse
}

// What a freshly started patcher has selected: the essential features, which
// the window gives no way to leave out. The 4 GB flag has no demonstrated need
// in this game, and the minimum picture ratio is experimental, so both are
// opt-in.
var defaultOptions = essentials(Options{})

// essentials is a selection with the essential features in it. Camera
// corrections and modern controls are part of what this project is, not
// options: whatever else is chosen, the window asks for them.
func essentials(o Options) Options {
	o.Native, o.Controls, o.Camera = true, true, true
	return o
}

// The rows, in the order they are kept: keyboard, gameplay updates, engine
// timing, 4 GB, native controls, default controls, camera. (The window shows
// the camera fix with the other essential fixes; it is last here because it
// came last, and the numbers of the others are in records and tests.)
const (
	rowPump     = 1
	rowPacing   = 2
	rowLAA      = 3
	rowNative   = 4
	rowControls = 5
	rowCamera   = 6
)

// optional reports whether a row is the user's to choose. Only the 4 GB flag
// is: everything else is essential and goes in whenever it fits.
func optional(row int) bool { return row == rowLAA }
func (o Options) selected(row int) bool {
	switch row {
	case rowLAA:
		return o.LAA
	case rowNative:
		return o.Native
	case rowControls:
		return o.Controls
	case rowCamera:
		return o.Camera
	}
	return true
}

// effective is the selection with what cannot apply taken out. The modern
// default controls put punch and kick on the mouse buttons and zoom on the
// wheel, so they go in only with the native mouse controls: already installed,
// or being installed by the same Apply.
func (o Options) effective(fs []Fix) Options {
	if len(fs) > rowNative {
		if n := fs[rowNative].Status; n != applied && !(n == ready && o.Native) {
			o.Controls = false
		}
	}
	return o
}

// controlsBlocked reports that the default-controls box cannot be ticked,
// because the mouse controls are neither installed nor selected.
func controlsBlocked(fs []Fix, o Options) bool {
	return !Options{Native: o.Native, Controls: true}.effective(fs).Controls
}

// rowText is what the window shows beside row i for the selection o. was is
// the same rows read from the game as it was found, or nil when there is no
// copy of that: a fix that is in the executable and was in it then reads
// "Already present", which also says that removing XXL 2 Enhanced leaves it
// where it is. "Installed" says only that a fix is in the executable and
// verified, not who put it there.
func rowText(fs, was []Fix, i int, o Options) string {
	if i == rowControls && fs[i].Status == ready && controlsBlocked(fs, o) {
		return "Needs mouse look"
	}
	if fs[i].Status == applied && i < len(was) && was[i].Status == applied {
		return "Already present"
	}
	return displayStatusFor(i, fs[i], o.effective(fs))
}

// baseRows remembers the rows read from a baseline, by its SHA-256: a baseline
// never changes, and reading one means analysing a whole executable.
var baseRows = map[string][]Fix{}

// rowsAsFound reads the fix rows from the game as it was found: from the
// executable itself while it is still that, otherwise from the verified copy.
func rowsAsFound(st installState, fs []Fix) []Fix {
	switch {
	case st.found:
		return fs
	case st.base == "":
		return nil
	}
	if r, ok := baseRows[st.base]; ok {
		return r
	}
	b, e := readRegular(st.baseAt)
	if e != nil || digest(b) != st.base {
		return nil
	}
	a, e := analyze(b)
	if e != nil {
		return nil
	}
	baseRows[st.base] = releaseFixes(b, a)
	return baseRows[st.base]
}

// removalLine is what the line under the rows says about Remove XXL 2 Enhanced
// when there is something to say: a removal left unfinished, or why there is
// nothing to go back to.
func removalLine(st installState) string {
	switch {
	case st.unfinished:
		return "Removal of XXL 2 Enhanced is not finished: click Remove XXL 2 Enhanced to put the saved key bindings back."
	case !st.found && st.base == "" && st.reason != "":
		return "Remove XXL 2 Enhanced is not available: " + st.reason + "."
	}
	return ""
}

// wayBack is what the message after an Apply says about going back. st is the
// installation as Apply found it, and r the record it left.
//
// workaround says that the game as found has the low frame rate workaround in
// it: the engine timing fix replaces that in the game, the copy of the game as
// found keeps it, and so removal brings it back. That is said, not left to be
// found out.
func wayBack(st installState, r Record, workaround bool) string {
	also := ""
	if workaround {
		also = " " + workaroundBack
	}
	switch {
	case r.Baseline == "":
		return "There is no copy of this game from before XXL 2 Enhanced, so Remove XXL 2 Enhanced is not available."
	case st.found:
		// The whole name is 77 characters without a break, which makes for a very
		// wide message; its beginning is enough to find it by.
		return "The game as it was found is kept in the " + backupFolder + " folder (the file whose name begins " + r.BaselineFile[:17] + "). Remove XXL 2 Enhanced puts it back." + also
	}
	return "Remove XXL 2 Enhanced puts the game back as it was found." + also
}

// What is said about the low frame rate workaround where the engine timing fix
// replaces it: in the summary before Apply, and about the way back.
const (
	workaroundPlan = "The low frame rate workaround in this game will be replaced."
	workaroundBack = "The game as found has the low frame rate workaround in it; removing XXL 2 Enhanced brings that back too."
)

// hadWorkaround reports that the engine timing fix, in these rows, is about to
// replace the low frame rate workaround. Given the rows of the game as found,
// it says that the game was found with the workaround in it.
func hadWorkaround(fs []Fix) bool {
	return len(fs) > rowPacing && fs[rowPacing].Status == ready && fs[rowPacing].Replaces
}

// removalQuestion is what Remove XXL 2 Enhanced asks before doing anything.
func removalQuestion(st installState, workaround bool) string {
	if st.unfinished {
		return "The game executable is back as it was found already. The saved key bindings have still to be put back where that is safe.\n\nFinish removing XXL 2 Enhanced?"
	}
	q := "This will restore the game executable to its state before XXL 2 Enhanced was installed. Pre-existing modifications will be retained. Saved key bindings will be restored where safe. Saved games and backup files will not be deleted."
	if workaround {
		q += " " + workaroundBack
	}
	if st.outside {
		q = st.caution + " Removing XXL 2 Enhanced undoes that change as well: the executable goes back to exactly what it was before XXL 2 Enhanced was installed. A copy of the executable as it is now will be kept in the " + backupFolder + " folder.\n\n" + q
	}
	return q + "\n\nRemove XXL 2 Enhanced?"
}

// stillAsked reports whether the answer given to the question about removal,
// which was put for the installation as it stood then, holds for it as it
// stands now: it can still be removed, it is the same executable going back to
// the same game as found, and the question would be the same one.
func stillAsked(then, now installState, workaround bool) bool {
	return now.removable() && now.hash == then.hash && now.base == then.base && removalQuestion(now, workaround) == removalQuestion(then, workaround)
}

// describeInstallation is the part of the Details text about the way back. It
// names files in the backup folder and no path.
func describeInstallation(st installState) string {
	var s strings.Builder
	switch {
	case st.found && st.unfinished:
		s.WriteString("Installation: the executable is as it was found; removal has still to put the saved key bindings back.")
	case st.found:
		s.WriteString("Installation: the executable is as it was found. Nothing of XXL 2 Enhanced is in it.")
	case st.rec != nil:
		fmt.Fprintf(&s, "Installation: left like this by this patcher (record written by %s, %s).", st.rec.Version, st.rec.Status)
	case st.earlier:
		s.WriteString("Installation: patched by an earlier version; its backups lead back to the game as found.")
	default:
		s.WriteString("Installation: XXL 2 Enhanced is in the executable, which is not a file this patcher wrote.")
	}
	if len(st.marks) > 0 {
		s.WriteString("\n   Only this patcher writes: " + strings.Join(st.marks, ", ") + ".")
	}
	switch {
	case st.found:
	case st.base != "" && st.earlier:
		fmt.Fprintf(&s, "\n   Game as found: an earlier version's backup, verified (SHA-256 %s).", st.base)
	case st.base != "":
		fmt.Fprintf(&s, "\n   Game as found: %s, verified.", baselineName(st.base))
	default:
		s.WriteString("\n   Game as found: not available: " + st.reason + ".")
	}
	if st.outside {
		s.WriteString("\n   " + st.caution + " Remove XXL 2 Enhanced asks before undoing that as well.")
	}
	return s.String()
}

// choices remembers what was selected for each installation, so that looking
// at another one and coming back does not lose it.
type choices map[string]Options

func (c choices) of(path string) Options {
	if o, ok := c[strings.ToLower(path)]; ok {
		return o
	}
	return defaultOptions
}
func (c choices) keep(path string, o Options) {
	if path != "" {
		c[strings.ToLower(path)] = o
	}
}
func (c choices) forget(path string) { delete(c, strings.ToLower(path)) }

// The two known builds by the time they were linked. This is for a label in
// the window and for nothing else: every fix is found by signature, whatever
// the build.
const (
	linkedGOG   = 0x5BFFED4B
	linkedSteam = 0x5BFD654C
)

// edition names the build of an executable that could be analysed.
func edition(b []byte) string {
	p, e := parsePE(b)
	if e != nil {
		return ""
	}
	switch u32(b, p.opt-24+8) {
	case linkedGOG:
		return "GOG edition"
	case linkedSteam:
		return "Steam edition"
	}
	return "a build this patcher has not seen; each fix is checked on its own"
}

// planCount is the number of fixes Apply would install for this selection.
func planCount(fs []Fix, o Options) int {
	o = o.effective(fs)
	n := 0
	for i, f := range fs {
		if f.Status == ready && o.selected(i) {
			n++
		}
	}
	return n
}
func displayStatusFor(row int, f Fix, o Options) string {
	if f.Status == ready && !o.selected(row) {
		return "Not selected"
	}
	return displayStatus(f)
}

// canApply reports whether Apply has anything to do for this selection: a fix
// to install, an aspect ratio or mouse settings to write, or a settings step left
// over from the last Apply. Each is read from the executable, so mouse settings
// that differ from the installed ones make it true when everything is installed.
func canApply(fs []Fix, asp aspectState, mouse mouseState, o Options, pending bool) bool {
	return planCount(fs, o) > 0 || asp.pending(o) || mouse.pending(o) || pending
}

// modernName is the one name the window uses for the modern controls. In the
// executable they are two things, mouse look with wheel zoom (rowNative) and
// the default key bindings (rowControls), and in the saved settings a third:
// the bindings replaced once. They stay separate everywhere but on screen.
const modernName = "Modern controls"

// modernSays is what the window says the modern controls are. The movement
// keys are the ones Apply would install for the keyboard in use.
func modernSays(french bool) string {
	return strings.ReplaceAll(movementKeys(french), " ", "") + ", mouse look, wheel zoom and modern key bindings."
}

// cameraSays is the same for the camera fix.
const cameraSays = "Fixes camera distance, wall collisions and focus jumps."

// modernRow is the row for the modern controls: the status word and, for a
// selection that leaves them out, whether a box for them would be ticked and
// whether it could be changed. The window has had no such box since the modern
// controls became an essential feature (v0.1.16): it always asks for them, and
// shows the word.
// pending reports that the default bindings are in the executable and the saved
// key bindings have still to be dealt with.
func modernRow(fs []Fix, o Options, pending bool) (text string, ticked, enabled bool) {
	look, keys := fs[rowNative], fs[rowControls]
	switch {
	case look.Status == applied && keys.Status == applied:
		if pending {
			return "Setup incomplete", true, false
		}
		return "Installed", true, false
	case look.Status == applied && keys.Status == ready:
		// An installation from before the default bindings existed, or one made
		// without them: Apply adds what is missing, unless the box is unticked.
		if o.Controls {
			return "Update ready", true, true
		}
		return "Partly installed", false, true
	case look.Status == ready && keys.Status == applied:
		if o.Native {
			return "Update ready", true, true
		}
		return "Partly installed", false, true
	case look.Status == applied || keys.Status == applied:
		return "Partly installed", true, false // the other part cannot be installed on this build
	case look.Status == ready:
		if !o.Native {
			return "Not selected", false, true
		}
		if look.Update {
			return "Update ready", true, true
		}
		return "Ready to install", true, true
	}
	return "Unsupported", false, false
}

// modernHint is the second line under the box: what installing does to the
// key bindings, said only while it would still happen. pending is the open
// settings step: the bindings are in the executable and the saved ones have
// still to be replaced.
func modernHint(fs []Fix, pending bool) string {
	switch fs[rowControls].Status {
	case applied:
		if pending {
			return "The saved key bindings have still to be replaced with the modern layout."
		}
		return "Key bindings can be customised in-game; the patcher does not replace them again."
	case ready:
		return "Replaces existing key bindings, which can be customised in-game."
	}
	return "The modern key bindings cannot be verified on this build and are left out."
}

// pendingNote says that the last Apply patched the executable but did not get
// the saved key bindings replaced.
const pendingNote = "Setup incomplete. Apply to retry updating saved key bindings."

// What the saved settings file holds, as far as an Apply that installs the
// default bindings is concerned.
const (
	savedNone    = iota // no settings file: the game writes one with its defaults
	savedUnknown        // not settings this patcher can read: left alone
	savedSame           // bindings that are already the layout to install
	savedOther          // bindings that Apply would replace
)

// summary is the text above the buttons: what Apply would do for the selection
// o, or that there is nothing for it to do. It names what is installed and what
// is updated, says that saved key bindings will be replaced only when they
// will be, and does not call an unticked option a missing fix. saved is what
// savedBindings found.
func summary(fs []Fix, asp aspectState, mouse mouseState, st installState, o Options, pending bool, saved int) string {
	o = o.effective(fs)
	var install, update []string
	list := func(name string, f Fix) {
		if f.Update {
			update = append(update, name)
		} else {
			install = append(install, name)
		}
	}
	installed, skipped := 0, 0
	// In the order the window has them: the fixes made in place, the camera
	// fix, the 4 GB flag where it is chosen, then the modern controls.
	rows := []int{0, rowPump, rowPacing, rowLAA}
	if len(fs) > rowCamera {
		rows = []int{0, rowPump, rowPacing, rowCamera, rowLAA}
	}
	for _, i := range rows {
		f := fs[i]
		switch {
		case f.Status == ready && o.selected(i):
			list(f.Name, f)
		case f.Status == applied:
			installed++
		case f.Status == unsupported && !optional(i):
			skipped++
		}
	}
	look, keys := fs[rowNative], fs[rowControls]
	if look.Status == unsupported || keys.Status == unsupported {
		skipped++ // the modern controls are essential too, and one feature
	}
	addLook, addKeys := look.Status == ready && o.Native, keys.Status == ready && o.Controls
	if addLook || addKeys {
		// Completing what is partly there is an update, like a newer form of a fix.
		list(modernName, Fix{Update: look.Status == applied || keys.Status == applied || look.Update || keys.Update})
	}
	if look.Status == applied || keys.Status == applied {
		installed++
	}
	var out []string
	if pending {
		out = append(out, pendingNote)
	}
	if len(install) > 0 {
		out = append(out, "Ready to install: "+strings.Join(install, ", ")+".")
	}
	if len(update) > 0 {
		out = append(out, "Ready to update: "+strings.Join(update, ", ")+".")
	}
	if hadWorkaround(fs) {
		out = append(out, workaroundPlan)
	}
	for _, sentence := range []string{mousePlan(mouse, fs, o), aspectPlan(asp, o)} {
		if sentence != "" {
			out = append(out, sentence)
		}
	}
	if addKeys {
		switch saved {
		case savedOther:
			out = append(out, "Saved key bindings will be replaced with the modern layout; a copy of the settings file is kept.")
		case savedUnknown:
			out = append(out, "The saved settings are not in a form this patcher knows and will be left as they are.")
		}
	}
	if len(out) == 0 {
		if installed == 0 { // then an essential fix does not fit, or it would be listed above
			return "Nothing can be applied to this executable: its code is not what the fixes expect. See Details."
		}
		out = append(out, "All selected changes are applied. No changes needed.")
	} else if st.found && (len(install)+len(update) > 0 || asp.pending(o)) {
		out = append(out, "A copy of the game as found is kept in "+backupFolder+" first.")
	}
	if skipped > 0 {
		out = append(out, fmt.Sprintf("%d essential fix(es) cannot be verified on this build and will be left out; see Details.", skipped))
	}
	return strings.Join(out, " ")
}

// statusLine is everything above the buttons: the summary, or what is wrong
// with what was typed, and what removalLine has to say.
func statusLine(text, removal string) string {
	return strings.TrimSpace(text + " " + removal)
}

// aspectPlan is the sentence the summary is given for a pending change of the
// minimum picture ratio.
func aspectPlan(s aspectState, o Options) string {
	if !s.pending(o) {
		return ""
	}
	return aspectName + " will be set to " + ratioText(o.Aspect) + "."
}

// The public name of the project and the line that goes under it. What is
// kept on disk does not carry the name: the backup folder, the record in it,
// the names of kept settings files and the sections added to the game are
// what they were when the project was called XXL2 Community Fix, so that
// installations and backups made then still work.
const (
	productName     = "XXL 2 Enhanced"
	productSubtitle = "Unofficial Performance, Camera & Controls Overhaul"
)

// aboutText is what the About button shows.
func aboutText() string {
	return productName + " " + version + "\n" +
		productSubtitle + "\n" +
		"Unofficial beta for Asterix & Obelix XXL 2 (2018 remaster). Formerly XXL2 Community Fix.\n" +
		"Project, keyboard input fix, gameplay update fix, engine timing fix, camera fix and modern controls: MitCode85.\n" +
		"Low frame rate workaround, which the engine timing fix replaces and which led to it: ccollomb (Steam, 2020).\n\n" +
		"Essential fixes are applied whenever they fit the executable. The camera fix and the modern controls (mouse look, wheel zoom and the key bindings that go with them) are among them. The 4 GB flag and the minimum picture ratio are optional.\n" +
		"Installing the modern controls replaces key bindings saved earlier, once; the old settings file is kept in " + backupFolder + ". Bindings can be changed in the game afterwards, and a controller works as it did.\n" +
		"Mouse settings are kept in the game executable itself: change them here and click Apply changes.\n" +
		aspectName + " (experimental): the edit documented on PCGamingWiki. The value is the narrowest picture the game draws, so it matters on screens narrower than the value; it is not an ultrawide fix.\n" +
		"Every fix is located by code signature, not by file hash. No network access.\n" +
		"The first Apply keeps the game executable as it was found in " + backupFolder + " in the game directory; Remove XXL 2 Enhanced puts that back. Saved games are never touched, and nothing kept is ever deleted."
}

// diagnostics is the text behind the Details button: enough to tell builds
// apart and to see why a fix was skipped, without paths or other personal data.
// Each note is added as a line of its own at the end.
//
// pending reports an open settings step, which the row for the modern controls
// shows. The two parts of the modern controls are listed under that row, each
// as the executable has it.
func diagnostics(b []byte, fs, was []Fix, o Options, pending bool, problem error, notes ...string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "%s %s\n", productName, version)
	fmt.Fprintf(&s, "Executable: %d bytes\nSHA-256: %s\n", len(b), digest(b))
	if p, e := parsePE(b); e == nil {
		fmt.Fprintf(&s, "Link timestamp: %08X, sections: %d\nBuild: %s\n", u32(b, p.opt-24+8), len(p.sections), edition(b))
	}
	if problem != nil {
		fmt.Fprintf(&s, "\nNot analysed: %v\n", problem)
	}
	// In the order of the window: the camera fix is with the essential fixes,
	// though it is kept last among the rows.
	for _, i := range []int{0, rowPump, rowPacing, rowCamera, rowLAA, rowNative, rowControls} {
		if i >= len(fs) {
			continue
		}
		f := fs[i]
		if i == rowNative && len(fs) > rowControls {
			word, _, _ := modernRow(fs, o, pending)
			fmt.Fprintf(&s, "\n%s: %s\n", modernName, word)
		}
		fmt.Fprintf(&s, "\n%s: %s\n   %s\n", f.Name, rowText(fs, was, i, o), f.Detail)
	}
	if problem == nil {
		mouse := mouseStatus(b)
		fmt.Fprintf(&s, "\n%s: %s\n   %s\n", mouseName, mouseDisplay(mouse, fs, o), mouse.Detail)
		asp := aspectStatus(b)
		fmt.Fprintf(&s, "\n%s: %s\n   %s", aspectName, aspectDisplay(asp), asp.Detail)
		if screenW > 0 {
			fmt.Fprintf(&s, " Display: %d x %d.", screenW, screenH)
		}
		s.WriteString("\n")
	}
	for _, n := range notes {
		fmt.Fprintf(&s, "\n%s\n", n)
	}
	s.WriteString("\nPress Ctrl+C to copy diagnostics.")
	return s.String()
}
