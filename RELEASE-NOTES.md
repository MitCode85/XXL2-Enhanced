# v0.1.16-beta — Tester Preview

Initial independent testing release of XXL 2 Enhanced, an unofficial performance, camera and controls overhaul for Asterix & Obelix XXL 2 (2018).

**Already tried the existing FPS hex edit?** XXL 2 Enhanced is a separate fix, not a repackaging of that workaround. It corrects engine timing and gameplay update starvation while retaining the game's multithreading, with additional keyboard, mouse and camera fixes.

## Changes

- Engine timing and low-FPS corrections; smoother keyboard movement.
- Modern keyboard and mouse controls as standard, including WASD and ZQSD (AZERTY) movement.
- Improved camera collision handling, zoom recovery, obstruction protection and near-vertical focus, with native smoothing retained.
- Automatic backups and reversible installation.

## Compatibility

Windows, Steam and GOG editions of the 2018 remaster. The camera fixes have been gameplay-tested on GOG; Steam has undergone static verification and emulation, but independent native gameplay validation is outstanding.

## Installation and feedback

Download and extract the ZIP, close the game, run the included patcher, select your installation and apply the fixes. Launch normally. To uninstall, close the game and use Remove XXL 2 Enhanced.

Steam testers: please share your gameplay feedback, including successful tests, in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). For detailed bug reports, use [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new).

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
