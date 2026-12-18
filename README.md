# XXL 2 Enhanced

[![Windows build and tests](https://github.com/MitCode85/XXL2-Enhanced/actions/workflows/windows.yml/badge.svg?branch=main)](https://github.com/MitCode85/XXL2-Enhanced/actions/workflows/windows.yml)

**New FPS Fix, Keyboard & Camera Fixes, Mouse Look**

A community-made patch for **Asterix & Obelix XXL 2 (2018)** on Windows. It tackles low FPS, stuttering, broken keyboard controls and camera problems.

**[Download for Windows — v0.2.0-beta](https://github.com/MitCode85/XXL2-Enhanced/releases/tag/v0.2.0-beta)**

[Steam guide](https://steamcommunity.com/sharedfiles/filedetails/?id=3857848865) · [Testing guide](TESTING.md) · [Steam feedback](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/) · [Report a problem](https://github.com/MitCode85/XXL2-Enhanced/issues/new)

[Source code and build instructions](source/README.md) · [MIT licence](LICENSE)

**Already tried the old FPS hex edit?** No need to undo it. XXL 2 Enhanced automatically recognises and replaces the known 2020 workaround with a new engine timing fix that retains multithreading, alongside the gameplay update, camera and input fixes. Removing XXL 2 Enhanced restores the pre-patch game executable, including the old workaround if it was already present.

## What it changes

- **Better performance:** higher FPS, less stuttering and smoother movement.
- **Smoother movement (new in v0.2.0):** the heroes no longer stick or slow to a crawl on invisible seams in the floor.
- **Fixed keyboard controls:** corrects input bugs affecting jumping, grabbing and combinations of actions.
- **Modern controls:** WASD (QWERTY) or ZQSD (AZERTY), mouse-look and mouse-wheel zoom, with configurable bindings and sensitivity.
- **Improved camera:** keeps the character visible where possible, handles walls and narrow spaces more smoothly, and restores zoom after obstacles. New in v0.2.0: fewer sudden camera jumps along walls, around large objects and on slopes under overhangs, and in boss fights that lock the view onto the boss a deliberate sideways movement of the mouse frees the camera.
- **Easy installation and removal:** checks game compatibility, automatically backs up the game executable and can undo the changes.

Controllers still work. The patcher is standalone, with no telemetry or automatic updater.

## Compatibility

For the Windows editions of the 2018 remaster on Steam and GOG. Gameplay-tested on both the GOG and Steam editions. Automated build and regression tests run on Windows through GitHub Actions. Further gameplay feedback is welcome.

Currently in beta. GitHub Actions tests the patcher without proprietary game files and has reproduced the published executable's SHA-256.

## Quick install

1. Download [XXL2-Enhanced-v0.2.0-beta.zip](https://github.com/MitCode85/XXL2-Enhanced/releases/download/v0.2.0-beta/XXL2-Enhanced-v0.2.0-beta.zip) from the release's **Assets** section.
2. Close the game. Right-click the ZIP and select **Extract All**, then open the extracted folder.
3. Run `XXL2Enhanced.exe`. It should find your game; if not, click **Browse** and select `oXXL2Game.exe` in your game folder.
4. If the essential fixes are available, leave the settings at their defaults for first use and click **Apply changes**. Then launch the game normally through Steam or GOG. If the patcher reports an unsupported game or incomplete setup, send us its **Details** before continuing.

If you have applied other executable modifications, back them up before testing. If the patcher reports an unsupported game, you can restore clean game files with your store's verify or repair option. [More testing guidance](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md).

**Key bindings:** The first installation replaces existing keyboard bindings with the modern defaults and backs up the previous settings. You can rebind controls afterwards in the game. The patcher does not open save-game files.

To undo the patch, close the game, run the patcher and click **Remove XXL 2 Enhanced**. Keep the `XXL2Fix-Backups` folder intact.

**Already installed v0.1.16-beta?** Close the game, run the new patcher and click **Apply changes**. The Camera fix row reads "Update ready"; only the new camera and movement corrections are added, and your key bindings and mouse settings are kept.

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

Steam players: please share your gameplay impressions and successful tests in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). Detailed bug reports are welcome through [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new).

You do not need to complete the game or run benchmarks. The [testing guide](TESTING.md) explains what to try and how to give feedback.

## Security & verification

**v0.2.0-beta (Windows patcher)** — [VirusTotal analysis — 0/68 detections](https://www.virustotal.com/gui/file/20596bf1cf7b916ceee953a8483d5a4cf10a1c22b0719fdaa93aba08bb805255)

Analysed on 18 December 2026: no detections among 68 reporting antivirus engines.

SHA-256 of `XXL2Enhanced.exe`:

```text
20596bf1cf7b916ceee953a8483d5a4cf10a1c22b0719fdaa93aba08bb805255
```

### Windows security prompts

The patcher is unsigned. Windows may display a publisher or reputation warning, which is different from a malware detection.

<details>
<summary>How to verify the download and handle Windows security prompts</summary>

Download the patcher from this repository's Releases page. To check that your extracted executable matches the published build, open PowerShell in its folder and run:

```powershell
Get-FileHash .\XXL2Enhanced.exe -Algorithm SHA256
```

Compare the result with the SHA-256 above. If you have verified the download and trust it:

- **Microsoft Defender SmartScreen:** For the "Windows protected your PC" prompt, select **More info → Run anyway**, if available. [About SmartScreen reputation](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation).
- **Smart App Control (Windows 11):** If the unsigned patcher is blocked, Smart App Control can be disabled under **Windows Security → App & browser control → Smart App Control settings**. There is no individual application exception. Re-enabling it depends on your Windows version. [Microsoft's Smart App Control FAQ](https://support.microsoft.com/en-gb/windows/security/threat-malware-protection/smart-app-control-frequently-asked-questions).
- **Microsoft Defender Antivirus:** Defender did not flag this build in the VirusTotal analysis above, so an exception should not normally be necessary. If you encounter an antivirus detection, please [report it](https://github.com/MitCode85/XXL2-Enhanced/issues/new). If you have verified that the detection is a false positive, you can allow the specific file through **Windows Security → Virus & threat protection → Protection history → Actions → Allow on device**. [Microsoft's Protection History guide](https://support.microsoft.com/en-us/windows/security/windows-security/protection-history-in-the-windows-security-app).

</details>

## Acknowledgements

- **ccollomb** — the [original 2020 low-FPS workaround](https://steamcommunity.com/app/887060/discussions/0/3344417177391769135/), whose investigation helped inform the new engine timing correction.
- **PCGamingWiki** — [community documentation and aspect-ratio workaround](https://www.pcgamingwiki.com/wiki/Asterix_%26_Obelix_XXL_2).
- **Leo** — the project's first Steam tester.

## About this project

This is an unofficial fan project, not affiliated with the game's developers or publishers. A legitimate copy of the 2018 remaster is required. No proprietary game executables are distributed here.

The patcher and its source code are available under the [MIT licence](LICENSE). See the [source and build guide](source/README.md) to inspect or build the patcher yourself.
