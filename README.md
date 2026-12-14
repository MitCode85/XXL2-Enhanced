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

## About this project

This is an unofficial fan project, not affiliated with the game's developers or publishers. A legitimate copy of the 2018 remaster is required. No proprietary game executables are distributed here.

This repository is currently for testing releases and feedback. Source code is not included at this stage; contact the maintainer if you would like to inspect it. Please see the licence and notices included with the testing package.
