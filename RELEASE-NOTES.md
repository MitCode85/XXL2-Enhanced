# v0.1.16-beta — Tester Preview

XXL 2 Enhanced is an unofficial patch for Asterix & Obelix XXL 2 (2018) that addresses low FPS, stuttering, broken keyboard controls and camera bugs, and adds mouse look.

**[Download XXL2-Enhanced-Tester-Preview.zip](https://github.com/MitCode85/XXL2-Enhanced/releases/download/v0.1.16-beta/XXL2-Enhanced-Tester-Preview.zip)** — includes the Windows patcher and installation instructions.

[Source code and build instructions for v0.1.16-beta](https://github.com/MitCode85/XXL2-Enhanced/tree/ba0af9935a8184e98a9c3a902e613fee73aaf3ff/source) · [MIT licence](https://github.com/MitCode85/XXL2-Enhanced/blob/ba0af9935a8184e98a9c3a902e613fee73aaf3ff/LICENSE)

**Already tried the old FPS hex edit?** No need to undo it. XXL 2 Enhanced automatically recognises and replaces the known 2020 workaround with a new engine timing fix that retains multithreading, alongside the gameplay update, camera and input fixes. Removing XXL 2 Enhanced restores the pre-patch game executable, including the old workaround if it was already present.

## Changes

- **Better performance:** higher FPS, less stuttering and smoother movement.
- **Fixed keyboard controls:** corrects input bugs affecting jumping, grabbing and combinations of actions.
- **Modern controls:** WASD (QWERTY) or ZQSD (AZERTY), mouse-look and mouse-wheel zoom, with configurable bindings and sensitivity.
- **Improved camera:** keeps the character visible where possible, handles walls and narrow spaces more smoothly, and restores zoom after obstacles.
- **Easy installation and removal:** checks game compatibility, automatically backs up the game executable and can undo the changes.

Controllers still work. The patcher is standalone, with no telemetry or automatic updater.

## Compatibility

For the Windows editions of the 2018 remaster on Steam and GOG. Earlier camera fixes were gameplay-tested on GOG. Automated checks covered both editions during development, but the full suite was not repeated for this preview. Further gameplay testing is needed, especially on Steam.

This is a testing preview, not a final release. A legitimate copy of the game is required; no proprietary game executables are included.

## Quick install

1. Download `XXL2-Enhanced-Tester-Preview.zip` from **Assets** below.
2. Close the game. Right-click the ZIP and select **Extract All**, then open the extracted folder.
3. Run `XXL2Enhanced.exe`. It should find your game; if not, click **Browse** and select `oXXL2Game.exe` in your game folder.
4. If the essential fixes are available, leave the settings at their defaults for the first test and click **Apply changes**. Then launch the game normally through Steam or GOG. If the patcher reports an unsupported game or incomplete setup, send us its **Details** before continuing.

If you have applied other executable modifications, back them up before testing. If the patcher reports an unsupported game, you can restore clean game files with your store's verify or repair option. [More testing guidance](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md).

**Key bindings:** The first installation replaces existing keyboard bindings with the modern defaults and backs up the previous settings. You can rebind controls afterwards in the game. The patcher does not open save-game files.

To undo the patch, close the game, run the patcher and click **Remove XXL 2 Enhanced**. Keep the `XXL2Fix-Backups` folder intact.

If Windows displays a warning, see [Windows security prompts](#windows-security-prompts).

## Default controls

| Action | Default |
| --- | --- |
| Move | WASD / ZQSD (AZERTY) |
| Look around | Mouse |
| Zoom in/out | Mouse wheel |
| Punch | Left mouse button |
| Kick | Right mouse button |
| Grab | Shift |
| Jump | Space |
| Switch hero | Tab |
| Dogmatix' attack | E |
| Camera left/right | 1 / 2 |

Mouse sensitivity, wheel zoom and horizontal inversion can be changed in the patcher with the game closed.

## Feedback

Steam testers: even a quick confirmation that the patch works on Steam is helpful. Please share your gameplay feedback in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). For detailed bug reports, use [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new).

See the [testing guide](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md) for what to try.

## Security & verification

**v0.1.16-beta (Windows patcher)** — [VirusTotal analysis — 1/69 detections](https://www.virustotal.com/gui/file/f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f)

On 14 December 2026, VirusTotal reported one generic detection out of 69 antivirus engines (Tamiza's `ML:Win64/Generic.T5`). This has been reported as a false positive and is awaiting vendor review. Microsoft Defender reported no detection.

SHA-256 of `XXL2Enhanced.exe`:

```text
f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f
```

### Windows security prompts

The patcher is unsigned, so Windows may display a publisher or reputation warning. See [Windows security prompts and file verification](https://github.com/MitCode85/XXL2-Enhanced#security--verification) for guidance.

## Acknowledgements

- **ccollomb** — the [original 2020 low-FPS workaround](https://steamcommunity.com/app/887060/discussions/0/3344417177391769135/), whose investigation helped inform the new engine timing correction.
- **PCGamingWiki** — [community documentation and aspect-ratio workaround](https://www.pcgamingwiki.com/wiki/Asterix_%26_Obelix_XXL_2).
