# v0.2.0-beta — Beta Release

XXL 2 Enhanced is an unofficial patch for Asterix & Obelix XXL 2 (2018) that addresses low FPS, stuttering, broken keyboard controls and camera bugs, and adds mouse look.

**[Download for Windows](https://github.com/MitCode85/XXL2-Enhanced/releases/download/v0.2.0-beta/XXL2-Enhanced-v0.2.0-beta.zip)** — includes the Windows patcher and installation instructions.

[Source code and build instructions for v0.2.0-beta](https://github.com/MitCode85/XXL2-Enhanced/tree/v0.2.0-beta/source) · [MIT licence](https://github.com/MitCode85/XXL2-Enhanced/blob/v0.2.0-beta/LICENSE)

**Already tried the old FPS hex edit?** No need to undo it. XXL 2 Enhanced automatically recognises and replaces the known 2020 workaround with a new engine timing fix that retains multithreading, alongside the gameplay update, camera and input fixes. Removing XXL 2 Enhanced restores the pre-patch game executable, including the old workaround if it was already present.

## New in v0.2.0-beta

- **Smoother movement:** the heroes no longer stick or slow to a crawl on invisible seams in the floor.
- **Fewer camera jumps:** where the level has no floor under the camera and the view is clear, the camera keeps its place instead of jumping and going rigid; most noticeable along walls and around large objects.
- **Boss-fight camera:** in boss fights that lock the view onto the boss, a deliberate sideways movement of the mouse frees the camera, as the right stick always did. A small nudge does not.
- **Slopes under overhangs:** the view no longer hitches upwards as the ceiling rises.
- **Updating from v0.1.16-beta:** close the game, run the new patcher and click **Apply changes**. Only the new corrections are added; key bindings and mouse settings are kept.

## Changes

- **Better performance:** higher FPS, less stuttering and smoother movement.
- **Smoother movement (new in v0.2.0):** the heroes no longer stick or slow to a crawl on invisible seams in the floor.
- **Fixed keyboard controls:** corrects input bugs affecting jumping, grabbing and combinations of actions.
- **Modern controls:** WASD (QWERTY) or ZQSD (AZERTY), mouse-look and mouse-wheel zoom, with configurable bindings and sensitivity.
- **Improved camera:** keeps the character visible where possible, handles walls and narrow spaces more smoothly, and restores zoom after obstacles. New in v0.2.0: fewer sudden camera jumps along walls, around large objects and on slopes under overhangs, and in boss fights that lock the view onto the boss a deliberate sideways movement of the mouse frees the camera.
- **Easy installation and removal:** checks game compatibility, automatically backs up the game executable and can undo the changes.

Controllers still work. The patcher is standalone, with no telemetry or automatic updater.

## Compatibility

For the Windows editions of the 2018 remaster on Steam and GOG. Gameplay-tested on both the GOG and Steam editions. Automated build and regression tests run on Windows through GitHub Actions. Further gameplay feedback is welcome.

Currently in beta. A legitimate copy of the game is required; no proprietary game executables are included.

## Quick install

1. Download `XXL2-Enhanced-v0.2.0-beta.zip` from **Assets** below.
2. Close the game. Right-click the ZIP and select **Extract All**, then open the extracted folder.
3. Run `XXL2Enhanced.exe`. It should find your game; if not, click **Browse** and select `oXXL2Game.exe` in your game folder.
4. If the essential fixes are available, leave the settings at their defaults for first use and click **Apply changes**. Then launch the game normally through Steam or GOG. If the patcher reports an unsupported game or incomplete setup, send us its **Details** before continuing.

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

Steam players: even a quick confirmation that the patch works on Steam is helpful. Please share your gameplay feedback in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). For detailed bug reports, use [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new).

See the [Steam guide](https://steamcommunity.com/sharedfiles/filedetails/?id=3857848865) for installation and controls, and the [testing guide](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md) for what to try during gameplay.

## Security & verification

**v0.2.0-beta (Windows patcher)** — [VirusTotal analysis — 0/68 detections](https://www.virustotal.com/gui/file/20596bf1cf7b916ceee953a8483d5a4cf10a1c22b0719fdaa93aba08bb805255)

Analysed on 18 December 2026: no detections among 68 reporting antivirus engines.

SHA-256 of `XXL2Enhanced.exe`:

```text
20596bf1cf7b916ceee953a8483d5a4cf10a1c22b0719fdaa93aba08bb805255
```

### Windows security prompts

The patcher is unsigned, so Windows may display a publisher or reputation warning. See [Windows security prompts and file verification](https://github.com/MitCode85/XXL2-Enhanced#security--verification) for guidance.

## Acknowledgements

- **ccollomb** — the [original 2020 low-FPS workaround](https://steamcommunity.com/app/887060/discussions/0/3344417177391769135/), whose investigation helped inform the new engine timing correction.
- **PCGamingWiki** — [community documentation and aspect-ratio workaround](https://www.pcgamingwiki.com/wiki/Asterix_%26_Obelix_XXL_2).
- **Leo** — the project's first Steam tester.
