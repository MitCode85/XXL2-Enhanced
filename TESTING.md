# Testing XXL 2 Enhanced

Thanks for trying XXL 2 Enhanced. This guide explains what to check during normal gameplay and how to share feedback, particularly on Steam.

## Before installing

- Use the Steam or GOG Windows edition of the 2018 remaster.
- Already applied the known 2020 FPS hex edit? Leave it in place. The patcher automatically replaces it and restores it again if you remove XXL 2 Enhanced. Please mention it in your feedback.
- For other executable modifications, keep your backups before testing. If the patcher reports an unsupported game, you can restore clean game files using your store's verify or repair option. On Steam, right-click the game in your Library and select **Properties → Installed Files → Verify integrity of game files**. Tell us if you previously used another patch.
- Close the game before applying or removing the patch. Keep the patcher's backup folder.
- The first installation replaces existing keyboard bindings with the modern defaults and backs up the previous settings. You can rebind controls afterwards in the game.
- Follow the [quick installation guide](README.md#quick-install) and see the [default controls](README.md#default-controls).
- If Windows displays a security warning, see [Windows security prompts](README.md#windows-security-prompts) for file verification and instructions. Report any antivirus detections or launch blocks, including the exact warning and your Windows version.

## What to try

You do not need to complete the whole game or run benchmarks.

- Compare FPS and movement smoothness with the original game, if possible in the same location.
- Try WASD or ZQSD (AZERTY) movement, mouse-look, zoom, jumping, grabbing and combat. Check any custom key bindings and controller input you normally use.
- Walk around pillars, walls and narrow spaces while moving the mouse in the opposite direction. Try jumping and attacking near obstacles, and zooming in closely on slopes. Check whether the camera stays focused on the character and returns to your chosen zoom after obstacles.
- New in v0.2.0: walk along walls and around large objects while turning the camera, and up slopes under overhangs. Look for sudden camera jumps, or a camera that stops answering the mouse or stick.
- New in v0.2.0: in a boss fight where the right stick can free the camera from the boss, move the mouse plainly to one side. The camera should come free and turn with the mouse, and go back to the boss by itself when you stop. A small nudge should not free it. Fights that lock the camera for the stick as well are unchanged.
- New in v0.2.0: if you know a spot where a hero stuck or slowed to a crawl on an invisible line in the floor, try it again. Such spots are rare. Real edges, ledges and steps should still stop the heroes exactly as before.
- Check scripted cameras, cutscenes, character switches and level transitions during normal gameplay.
- Check menus, pause, Alt+Tab, save/load and restarting the game.
- If you try removing the patch, let us know whether the game returns to its previous state.
- Report any crashes, unexpected behaviour, installation failures or problems removing the patch.

## Feedback

Even a quick confirmation that the patch works on Steam is helpful. If you encounter a problem, please include as much of the following as you can:

- Game edition (Steam or GOG) and patch version.
- Windows version and, if you know them, your CPU and GPU.
- Previous patches or modifications, if any.
- What happened, where in the game, and how to reproduce it.
- Screenshots or short recordings if helpful.

Steam players: please share your gameplay feedback, including successful tests, in the [Steam community discussion](https://steamcommunity.com/app/887060/discussions/0/573809425300674024/). For detailed bug reports, use [GitHub Issues](https://github.com/MitCode85/XXL2-Enhanced/issues/new). You can also reply to the maintainer directly. Do not upload proprietary game executables, personal information or complete game files to public issues.

Gameplay-tested on both the GOG and Steam editions. The [Windows build and tests](https://github.com/MitCode85/XXL2-Enhanced/actions/workflows/windows.yml) workflow runs automated regression tests without the private game fixtures. Your hands-on gameplay feedback is especially valuable.
