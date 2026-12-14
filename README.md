# XXL 2 Enhanced

**Unofficial Performance, Camera & Controls Overhaul**

A community-made patch for **Asterix & Obelix XXL 2 (2018)** on Windows. It addresses low FPS, stuttering, awkward keyboard controls and the original game's camera problems.

## What it changes

- **Performance:** corrects engine timing and gameplay update starvation, while retaining the original engine's multithreading.
- **Modern controls:** WASD movement, mouse-look and mouse-wheel zoom, with configurable bindings and mouse settings.
- **Camera:** improved collision handling, zoom recovery, character visibility and near-vertical focus. Retains native camera smoothing.
- **Installation:** executable compatibility checks, automatic backups and reversible patching.

Modern controls and core fixes are standard. Native gamepad support is retained.

## Testing release

[View releases](https://github.com/MitCode85/XXL2-Enhanced/releases) · [Testing guide](TESTING.md) · [Report a problem](https://github.com/MitCode85/XXL2-Enhanced/issues/new)

The first testing release is v0.1.16-beta. The camera corrections have been tested in native GOG gameplay. The integrated Steam implementation has undergone static verification and emulation; independent native Steam gameplay testing is still required.

### Installation

1. Download the tester ZIP from Releases and extract it.
2. Close the game, then run the included Windows patcher.
3. Select your existing Steam or GOG installation and apply the fixes.
4. Launch the game normally.

To remove the patch, close the game and use **Remove XXL 2 Enhanced** in the patcher. Keep its backup folder intact.

## Security & verification

**v0.1.16-beta (Windows patcher)** — [VirusTotal analysis — 1/69 detections](https://www.virustotal.com/gui/file/f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f)

At the time of analysis (14 December 2026), 68 of 69 antivirus engines reported no detection. The sole detection was Tamiza's `ML:Win64/Generic.T5`, a generic machine-learning classification and suspected false positive.

Heuristic false positives can occur with game patching and modding utilities because modifying executable files is also a technique associated with malware.

No malicious behavioural signatures or network communications were reported during sandbox analysis.

The suspected false positive has been reported to VirusTotal support for referral to Tamiza and is awaiting review.

The full report is provided for transparency and independent review.

SHA-256 of `XXL2Enhanced.exe`:

```text
f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f
```

## About this project

This is an unofficial fan project, not affiliated with the game's developers or publishers. A legitimate copy of the 2018 remaster is required. No proprietary game executables are distributed here.

This repository is currently for testing releases and feedback. Source code is not included at this stage; contact the maintainer if you would like to inspect it. Please see the licence and notices included with the testing package.
