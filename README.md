# XXL 2 Enhanced

**Unofficial Performance, Camera & Controls Overhaul**

A community-made patch for **Asterix & Obelix XXL 2 (2018)** on Windows. It addresses low FPS, stuttering, broken keyboard controls and the original game's camera problems.

**Already tried the existing FPS hex edit?** XXL 2 Enhanced is a separate fix, not a repackaging of that workaround. It corrects engine timing and gameplay update starvation while retaining the game's multithreading, with additional keyboard, mouse and camera fixes.

## What it changes

- **Performance:** corrects engine timing and gameplay update starvation, while retaining the original engine's multithreading.
- **Modern controls:** WASD / ZQSD (AZERTY) movement, mouse-look and mouse-wheel zoom, with configurable bindings and mouse settings.
- **Camera:** improved collision handling, zoom recovery, character visibility and near-vertical focus. Retains native camera smoothing.
- **Installation:** executable compatibility checks, automatic backups and reversible patching.

Modern controls and core fixes are standard. Native gamepad support is retained.

## Testing release

[View releases](https://github.com/MitCode85/XXL2-Enhanced/releases) · [Testing guide](TESTING.md) · [Steam feedback](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/) · [Report a problem](https://github.com/MitCode85/XXL2-Enhanced/issues/new)

The first testing release is v0.1.16-beta. The camera corrections have been tested in native GOG gameplay. The integrated Steam implementation has undergone static verification and emulation; independent native Steam gameplay testing is still required.

Steam testers are encouraged to share gameplay feedback and results in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). Detailed bug reports are welcome through GitHub Issues.

### Installation

1. Download the tester ZIP from Releases and extract it.
2. Close the game, then run the included Windows patcher.
3. Select your existing Steam or GOG installation and apply the fixes.
4. Launch the game normally.

If Windows displays a warning, see [Windows security prompts](#windows-security-prompts) below.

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

### Windows security prompts

The preview patcher is not digitally signed, so Windows may display a reputation or publisher warning. This is distinct from an antivirus detection.

Download the patcher from this repository's Releases page. To check that your extracted executable matches the published build, open PowerShell in its folder and run:

```powershell
Get-FileHash .\XXL2Enhanced.exe -Algorithm SHA256
```

Compare the result with the SHA-256 above. If you have verified the download and trust it:

- **Microsoft Defender SmartScreen:** For the "Windows protected your PC" prompt, select **More info → Run anyway**, if available. [About SmartScreen reputation](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/smartscreen-reputation).
- **Smart App Control (Windows 11):** If the unsigned patcher is blocked, Smart App Control can be disabled under **Windows Security → App & browser control → Smart App Control settings**. There is no individual application exception. Re-enabling it depends on your Windows version. [Microsoft's Smart App Control FAQ](https://support.microsoft.com/en-gb/windows/security/threat-malware-protection/smart-app-control-frequently-asked-questions).
- **Microsoft Defender Antivirus:** Defender did not flag this build in the VirusTotal analysis above, so an exception should not normally be necessary. If you encounter an antivirus detection, please [report it](https://github.com/MitCode85/XXL2-Enhanced/issues/new). If you have verified that the detection is a false positive, you can allow the specific file through **Windows Security → Virus & threat protection → Protection history → Actions → Allow on device**. [Microsoft's Protection History guide](https://support.microsoft.com/en-us/windows/security/windows-security/protection-history-in-the-windows-security-app).

## About this project

This is an unofficial fan project, not affiliated with the game's developers or publishers. A legitimate copy of the 2018 remaster is required. No proprietary game executables are distributed here.

This repository is currently for testing releases and feedback. Source code is not included at this stage; contact the maintainer if you would like to inspect it. Please see the licence and notices included with the testing package.
