# v0.1.16-beta — Tester Preview

Initial independent testing release of XXL 2 Enhanced, an unofficial performance, camera and controls overhaul for Asterix & Obelix XXL 2 (2018).

## Changes

- Engine timing and low-FPS corrections; smoother keyboard movement.
- Modern keyboard and mouse controls as standard.
- Improved camera collision handling, zoom recovery, obstruction protection and near-vertical focus, with native smoothing retained.
- Automatic backups and reversible installation.

## Compatibility

Windows, Steam and GOG editions of the 2018 remaster. The camera fixes have been gameplay-tested on GOG; Steam has undergone static verification and emulation, but independent native gameplay validation is outstanding.

## Installation and feedback

Download and extract the ZIP, close the game, run the included patcher, select your installation and apply the fixes. Launch normally. To uninstall, close the game and use Remove XXL 2 Enhanced.

Please see the [testing guide](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md) and report any issues with your game edition, Windows version, CPU/GPU and reproduction steps.

This is a pre-release for testing, not a final public release. A legitimate copy of the game is required. No game executables are included.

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
