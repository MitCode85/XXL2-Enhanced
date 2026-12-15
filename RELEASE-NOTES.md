# v0.1.16-beta — Tester Preview

XXL 2 Enhanced is an unofficial performance, camera and controls overhaul for Asterix & Obelix XXL 2 (2018).

**Download the Windows tester ZIP under Assets on the [release page](https://github.com/MitCode85/XXL2-Enhanced/releases/tag/v0.1.16-beta).** Do not download the automatically generated Source code archives.

**Already tried the old FPS hex edit?** No need to undo it. XXL 2 Enhanced automatically recognises and replaces the known 2020 workaround with a new engine timing fix that retains multithreading, alongside the gameplay update, camera and input fixes. Removing XXL 2 Enhanced restores the game as it was found, including the old workaround if it was already present.

## Changes

- **Better performance:** higher FPS, less stuttering and smoother movement.
- **Fixed keyboard controls:** corrects input bugs affecting jumping, grabbing and combinations of actions.
- **Modern controls:** WASD (QWERTY) or ZQSD (AZERTY), mouse-look and mouse-wheel zoom, with configurable bindings and sensitivity.
- **Improved camera:** keeps the character visible where possible, handles walls and narrow spaces more smoothly, and restores zoom after obstacles.
- **Easy installation and removal:** checks game compatibility, automatically backs up the game executable and can undo the changes.

Controllers still work. The core fixes and modern controls are standard. The patcher has no telemetry or automatic updater and does not require a separate background program.

## Compatibility

For the Windows editions of the 2018 remaster on Steam and GOG. The earlier camera fixes have been gameplay-tested on GOG, and the integrated patcher has undergone automated checks and emulation for both editions. Native Steam gameplay testing is still needed.

This is a testing preview, not a final release. A legitimate copy of the game is required; no proprietary game executables are included.

## Quick install

1. Download the Windows tester ZIP from [the release page](https://github.com/MitCode85/XXL2-Enhanced/releases/tag/v0.1.16-beta), under **Assets** (not either of GitHub's automatically generated **Source code** archives).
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

Steam testers: please share your gameplay feedback, including successful tests, in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). For detailed bug reports, use [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new).

See the [testing guide](https://github.com/MitCode85/XXL2-Enhanced/blob/main/TESTING.md) for what to try.

## Security & verification

**v0.1.16-beta (Windows patcher)** — [VirusTotal analysis — 1/69 detections](https://www.virustotal.com/gui/file/f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f)

On 14 December 2026, 68 of 69 antivirus engines reported no detection, including Microsoft Defender. The sole detection, Tamiza's `ML:Win64/Generic.T5`, is a suspected false positive. Game patchers can trigger heuristic detections because they modify executables. The detection has been reported to VirusTotal support for referral to Tamiza and is awaiting review.

No malicious behavioural signatures or network communications were reported during sandbox analysis. The full report is linked above for independent review.

SHA-256 of `XXL2Enhanced.exe`:

```text
f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f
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

## Credits

- **MitCode85** — project and engineering of the input, engine and camera fixes.
- **ccollomb** — the [original 2020 low-FPS workaround](https://steamcommunity.com/app/887060/discussions/0/3344417177391769135/), whose investigation helped inform the new engine timing correction.
- **PCGamingWiki** — [community documentation and aspect-ratio workaround](https://www.pcgamingwiki.com/wiki/Asterix_%26_Obelix_XXL_2).
