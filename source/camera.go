package main

import (
	"bytes"
	"fmt"
	"strings"
)

// The camera fix.
//
// Three corrections to the game's own third-person camera, written and
// play-tested outside this patcher (the GOG release candidate of 14 December
// 2026) and carried here as that build has them:
//
//   - The distance comes back. A wall pushes the camera in towards the
//     character, and the game then leaves it there. The fix remembers the
//     distance the player chose and lets the camera return to it, three units
//     a second, when there is room again.
//   - The camera slides along walls. When the place the camera wants is
//     blocked, the game's own collision test is asked again for a place at the
//     wanted distance from where the character is now, and for one three
//     quarters as far; a place that is free is taken. While that is going on,
//     a turn of the mouse that works against the slide is left out.
//   - The focus correction keeps to its case. The game corrects what the
//     camera looks at when the view is near-vertical, and then lets the
//     correction run on. The fix ends it when the view is no longer
//     near-vertical, and while it runs lets it take a new direction only if
//     that is no worse than the one held.
//
// Each correction does something only for the camera the game's camera manager
// owns, of the class the game's own camera is, and not while a script has the
// camera; otherwise the game runs as shipped.
//
// The code is one piece of 0xD21 bytes. It works out where the image is by
// itself (a call and a pop), so it holds no address Windows has to fix up, and
// what it needs of the game it reaches through nine detours, each of which
// replays the instructions it displaced. Its state is 0x48 bytes of data, at
// 0xA8 in a block of 0xF0: the first 0xA8 held counters in the build this came
// from and are unused.

const cameraName = "Camera fix"

const (
	cameraSize      = 0xd21 // bytes of code
	cameraStateSize = 0xf0  // bytes of data
	offCameraYaw    = 0x9ce // where the mouse-look stub goes instead of straight back into the game
)

// cameraTemplate is the code with every field that depends on where it sits,
// or on the game's addresses, left zero; cameraFields says what goes in each.
var cameraTemplate = hexbytes("" +
	// 0x000: the owner check: is this the manager's camera, of the class the game's camera is, and free of a script
	"B8 FF 7F FF FF EB 05 B8 00 00 00 00 31 C9 31 FF 83 BB 24 03 00 00 00 74 03 83 CF 02 85 83 20 03 " +
	"00 00 74 03 83 CF 08 8B 93 28 03 00 00 85 D2 75 03 83 CF 10 E8 00 00 00 00 58 2D 00 00 00 00 8B " +
	"80 00 00 00 00 85 C0 75 05 83 CF 20 EB 08 39 58 64 74 03 83 CF 40 85 D2 74 55 E8 00 00 00 00 58 " +
	"2D 00 00 00 00 05 00 00 00 00 39 02 74 08 81 CF 80 00 00 00 EB 39 8B 42 0C 25 FF FF FE FF 3D 60 " +
	"31 00 00 74 06 81 CF 00 01 00 00 83 BA BC 00 00 00 00 74 06 81 CF 00 02 00 00 83 BA 88 00 00 00 " +
	"00 75 06 81 CF 00 04 00 00 85 FF 75 02 89 D1 C3 CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC " +
	// 0x0cb: where the state is
	"E8 00 00 00 00 58 2D 00 00 00 00 05 00 00 00 00 C3 CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC CC " +
	"CC CC CC CC CC CC CC CC " +
	// 0x1d3: and the part of it that is used
	"E8 F3 FE FF FF 05 A8 00 00 00 C3 " +
	// 0x1de: hook 7, manager update: forget everything when a script owns the camera or there is none
	"9C 60 83 BB 24 03 00 00 00 75 09 83 BB 28 03 00 00 00 75 12 E8 DC FF FF FF C7 00 00 00 00 00 C7 " +
	"40 1C 00 00 00 00 61 9D 83 BB 24 03 00 00 00 E9 00 00 00 00 " +
	// 0x212: hook 8, before the camera's own update: remember the distance the player wants
	"9C 60 E8 EE FD FF FF E8 B5 FF FF FF C7 40 1C 00 00 00 00 C7 40 44 00 00 00 00 85 C9 0F 84 A4 00 " +
	"00 00 8B 91 9C 00 00 00 81 FA 00 00 80 7F 0F 83 92 00 00 00 8B 79 5C 85 FF 0F 84 87 00 00 00 81 " +
	"FF 00 00 80 7F 73 7F 39 FA 77 7B 8B 71 54 39 FE 77 74 39 08 75 32 39 58 08 75 2D 39 78 10 75 28 " +
	"39 70 40 75 23 8B BB 30 03 00 00 39 78 04 75 18 8B B9 88 00 00 00 39 78 0C 75 0D 39 50 18 75 08 " +
	"8B 78 14 3B 78 10 76 29 89 08 8B BB 30 03 00 00 89 78 04 89 58 08 8B B9 88 00 00 00 89 78 0C 8B " +
	"79 5C 89 78 10 89 50 14 89 50 18 89 70 40 90 90 90 89 50 20 8B 78 14 89 78 24 C7 40 1C 01 00 00 " +
	"00 90 90 90 EB 06 C7 00 00 00 00 00 61 9D 8B 8B 28 03 00 00 E9 00 00 00 00 " +
	// 0x2eb: hook 1, camera update: give the camera that distance back
	"9C 60 E8 E1 FE FF FF 83 78 1C 01 75 14 39 38 75 10 8B 50 14 89 97 9C 00 00 00 C7 40 1C 02 00 00 " +
	"00 61 9D FF B7 88 00 00 00 E9 00 00 00 00 " +
	// 0x319: hook 2: what the input routine says it did
	"9C 60 89 C2 E8 B1 FE FF FF 83 78 1C 02 75 07 39 38 75 03 89 50 44 61 9D 85 C0 0F B6 DB E9 00 00 " +
	"00 00 " +
	// 0x33b: hook 3: let the distance recover, three units a second, unless the player is zooming in
	"9C 60 83 EC 30 0F 11 04 24 0F 11 4C 24 10 0F 11 54 24 20 E8 80 FE FF FF 83 78 1C 02 0F 85 CB 00 " +
	"00 00 39 38 0F 85 C3 00 00 00 8B 97 9C 00 00 00 81 FA 00 00 80 7F 0F 83 8E 00 00 00 3B 50 10 76 " +
	"03 8B 50 10 89 50 14 8B 48 20 39 CA 0F 86 88 00 00 00 66 0F 6E C1 66 0F 6E 48 24 F3 0F 5C C8 B9 " +
	"0A D7 23 3C 66 0F 6E D1 0F 2F CA 76 6D 8B 48 20 F7 40 44 02 00 00 00 74 05 3B 50 24 72 47 8B 4D " +
	"EC 85 C9 74 40 81 F9 00 00 80 7F 73 38 81 F9 CD CC CC 3D 76 05 B9 CD CC CC 3D 66 0F 6E C9 B9 00 " +
	"00 40 40 66 0F 6E D1 F3 0F 59 CA F3 0F 58 C1 66 0F 6E CA F3 0F 5D C1 66 0F 7E C2 3B 50 20 76 1A " +
	"90 90 90 EB 15 8B 50 20 EB 10 8B 50 20 C7 00 00 00 00 00 C7 40 1C 00 00 00 00 89 97 9C 00 00 00 " +
	"90 90 90 3B 50 20 74 05 80 4C 24 40 01 0F 10 04 24 0F 10 4C 24 10 0F 10 54 24 20 83 C4 30 61 9D " +
	"F3 0F 10 8F A0 00 00 00 E9 00 00 00 00 " +
	// 0x448: hook 9, after the camera's update: note where the distance ended
	"9C 60 E8 84 FD FF FF 83 78 1C 02 75 24 8B 8B 28 03 00 00 39 08 75 1A 8B 91 9C 00 00 00 3B 50 10 " +
	"77 0F 89 50 18 90 90 90 C7 40 1C 00 00 00 00 EB 0D C7 00 00 00 00 00 C7 40 1C 00 00 00 00 61 9D " +
	"8B 8B 28 03 00 00 E9 00 00 00 00 " +
	// 0x493: hook 5, focus: leave the focus alone while it is steep
	"9C 60 89 F3 E8 64 FB FF FF 85 C9 74 2F F7 86 20 03 00 00 00 80 00 00 74 23 8B 96 EC 03 00 00 81 " +
	"E2 FF FF FF 7F 81 FA 2D B2 5D 3F 77 0F 90 90 90 90 90 90 90 90 61 9D E9 00 00 00 00 61 9D A8 01 " +
	"0F 85 00 00 00 00 F3 0F 10 86 EC 03 00 00 E9 00 00 00 00 " +
	// 0x4e6: hook 4, placement: when the camera's place is blocked, try one that follows the target
	"9C 60 89 C2 90 90 90 90 90 83 FA 02 0F 82 B6 02 00 00 83 FA 03 0F 87 AD 02 00 00 90 90 90 E8 CA " +
	"FC FF FF 83 78 1C 02 0F 85 A0 02 00 00 8B 55 F8 39 10 0F 85 95 02 00 00 39 70 08 0F 85 8C 02 00 " +
	"00 E8 A9 02 00 00 74 17 89 F3 E8 D2 FA FF FF 3B 4D F8 0F 85 7F 02 00 00 89 CA E8 8E FC FF FF 8B " +
	"4A 1C 81 E1 00 00 80 7F 81 F9 00 00 80 7F 0F 84 6B 02 00 00 8B 4A 20 81 E1 00 00 80 7F 81 F9 00 " +
	"00 80 7F 0F 84 56 02 00 00 8B 4A 24 81 E1 00 00 80 7F 81 F9 00 00 80 7F 0F 84 41 02 00 00 8B 4D " +
	"AC 81 E1 00 00 80 7F 81 F9 00 00 80 7F 0F 84 2C 02 00 00 8B 4D B0 81 E1 00 00 80 7F 81 F9 00 00 " +
	"80 7F 0F 84 17 02 00 00 8B 4D B4 81 E1 00 00 80 7F 81 F9 00 00 80 7F 0F 84 02 02 00 00 90 90 90 " +
	"E8 0A 02 00 00 0F 95 C1 0F B6 C9 90 90 90 90 90 89 E3 81 EC 10 02 00 00 83 E4 F0 0F AE 04 24 81 " +
	"EC B0 01 00 00 89 8C 24 9C 01 00 00 C7 84 24 A0 01 00 00 00 00 00 00 8B 48 40 89 8C 24 A4 01 00 " +
	"00 8B 48 14 89 8C 24 A8 01 00 00 FC 8D B5 74 FE FF FF 89 E7 B9 63 00 00 00 F3 A5 8B 73 04 8B 55 " +
	"F8 83 BC 24 9C 01 00 00 00 75 20 8B 42 1C 89 84 24 90 01 00 00 8B 42 20 89 84 24 94 01 00 00 8B " +
	"42 24 89 84 24 98 01 00 00 EB 2C 8D BC 24 90 01 00 00 8B 8C 24 A0 01 00 00 8B 84 24 A8 01 00 00 " +
	"FF B4 24 A4 01 00 00 E8 99 01 00 00 83 C4 04 85 C0 0F 84 0B 01 00 00 89 E6 8D BD 74 FE FF FF B9 " +
	"63 00 00 00 FC F3 A5 8B 73 04 8B 55 F8 F3 0F 10 84 24 90 01 00 00 F3 0F 5C 45 AC F3 0F 11 45 B8 " +
	"F3 0F 10 84 24 94 01 00 00 F3 0F 5C 45 B0 F3 0F 11 45 BC F3 0F 10 84 24 98 01 00 00 F3 0F 5C 45 " +
	"B4 F3 0F 11 45 C0 0F B6 42 13 8D 04 40 F3 0F 10 94 C6 34 02 00 00 F3 0F 10 9C C6 3C 02 00 00 6A " +
	"00 8D 8D 4C FF FF FF 51 8D 8D E4 FE FF FF 51 8D 8D 0C FF FF FF 51 8D 4D AC 51 8B 4D D0 E8 00 00 " +
	"00 00 85 C0 74 2A 83 BC 24 9C 01 00 00 00 74 72 83 BC 24 A0 01 00 00 00 75 68 C7 84 24 A0 01 00 " +
	"00 01 00 00 00 8B 73 04 8B 55 F8 E9 1B FF FF FF 89 E6 8D BD 74 FE FF FF B9 63 00 00 00 FC F3 A5 " +
	"8B 3B 8B 84 24 90 01 00 00 89 07 8B 84 24 94 01 00 00 89 47 04 8B 84 24 98 01 00 00 89 47 08 C7 " +
	"43 1C 00 00 00 00 EB 32 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 " +
	"90 90 90 90 90 90 90 90 90 90 89 E6 8D BD 74 FE FF FF B9 63 00 00 00 FC F3 A5 81 C4 B0 01 00 00 " +
	"0F AE 0C 24 89 DC EB 17 90 90 90 EB 12 90 90 90 90 90 90 90 90 EB 08 90 90 90 90 90 90 90 90 61 " +
	"9D 83 F8 03 0F 87 00 00 00 00 E9 00 00 00 00 " +
	// 0x7d5: has the target moved
	"F7 40 44 01 00 00 00 74 29 8B 8A AC 00 00 00 3B 8E 38 03 00 00 75 1B 8B 8A B0 00 00 00 3B 8E 3C " +
	"03 00 00 75 0D 8B 8A B4 00 00 00 3B 8E 40 03 00 00 C3 83 C9 01 C3 " +
	// 0x80b: a place at the wanted distance from where the target is now
	"53 55 89 E5 83 EC 10 89 04 24 89 4C 24 04 31 C9 8B 84 0A AC 00 00 00 25 00 00 80 7F 3D 00 00 80 " +
	"7F 0F 84 95 01 00 00 8B 84 0E 38 03 00 00 25 00 00 80 7F 3D 00 00 80 7F 0F 84 7E 01 00 00 8B 44 " +
	"0A 1C 25 00 00 80 7F 3D 00 00 80 7F 0F 84 6A 01 00 00 83 C1 04 83 F9 0C 72 B6 F3 0F 10 86 38 03 " +
	"00 00 F3 0F 5C 82 AC 00 00 00 F3 0F 10 8E 3C 03 00 00 F3 0F 5C 8A B0 00 00 00 F3 0F 10 96 40 03 " +
	"00 00 F3 0F 5C 92 B4 00 00 00 F3 0F 59 C0 F3 0F 59 C9 F3 0F 59 D2 F3 0F 58 C1 F3 0F 58 C2 F3 0F " +
	"10 4A 5C F3 0F 59 C9 0F 2F C8 0F 82 0C 01 00 00 F3 0F 10 42 1C F3 0F 5C 82 AC 00 00 00 F3 0F 10 " +
	"4A 24 F3 0F 5C 8A B4 00 00 00 F3 0F 10 52 20 F3 0F 5C 92 B0 00 00 00 0F 28 D8 F3 0F 59 DB 0F 28 " +
	"E1 F3 0F 59 E4 F3 0F 58 DC F3 0F 51 DB 66 0F 7E D8 3D 6F 12 83 3A 0F 82 C0 00 00 00 3D 00 00 80 " +
	"7F 0F 83 B5 00 00 00 8B 04 24 3D 00 00 80 7F 0F 83 A7 00 00 00 66 0F 6E E0 F3 0F 5D 62 5C F3 0F " +
	"5D E3 66 0F 7E E0 3D 6F 12 83 3A 0F 82 8B 00 00 00 83 7C 24 04 00 74 2E 0F 28 EC B8 00 00 40 3F " +
	"66 0F 6E F0 F3 0F 59 EE 8B 45 0C 3D 00 00 80 7F 73 6A 66 0F 6E F0 F3 0F 5D F4 F3 0F 5F EE 0F 2F " +
	"EC 73 59 0F 28 E5 F3 0F 5E E3 F3 0F 59 C4 F3 0F 59 CC F3 0F 59 D4 F3 0F 58 86 38 03 00 00 F3 0F " +
	"58 96 3C 03 00 00 F3 0F 58 8E 40 03 00 00 F3 0F 11 07 F3 0F 11 57 04 F3 0F 11 4F 08 31 C9 8B 04 " +
	"0F 25 00 00 80 7F 3D 00 00 80 7F 74 0F 83 C1 04 83 F9 0C 72 E9 B8 01 00 00 00 EB 02 31 C0 89 EC " +
	"5D 5B C3 " +
	// 0x9ce: the mouse: turning that works against the slide is left out
	"9C 60 83 EC 40 0F 11 04 24 0F 11 4C 24 10 0F 11 54 24 20 0F 11 64 24 30 E8 E8 F7 FF FF 83 78 1C " +
	"02 0F 85 8A 00 00 00 39 30 0F 85 82 00 00 00 8B 50 08 85 D2 74 7B 39 B2 28 03 00 00 75 73 83 BA " +
	"24 03 00 00 00 75 6A 90 90 90 90 90 90 90 90 F6 82 FC 05 00 00 02 74 59 8B 8A 38 03 00 00 3B 8E " +
	"AC 00 00 00 75 0E 8B 8A 40 03 00 00 3B 8E B4 00 00 00 74 3D 90 90 90 66 0F 7E D8 E8 4E 00 00 00 " +
	"85 C0 74 25 90 90 90 90 90 90 90 90 0F 10 04 24 0F 10 4C 24 10 0F 10 54 24 20 0F 10 64 24 30 83 " +
	"C4 40 61 9D E9 00 00 00 00 90 90 90 90 90 90 90 90 0F 10 04 24 0F 10 4C 24 10 0F 10 54 24 20 0F " +
	"10 64 24 30 83 C4 40 61 9D E9 00 00 00 00 " +
	// 0xa9c: does the turn work against the slide
	"53 89 C3 25 FF FF FF 7F 74 7A 3D 00 00 80 7F 73 73 8B 8E 88 00 00 00 85 C9 74 69 F3 0F 10 41 30 " +
	"F3 0F 5C 82 38 03 00 00 F3 0F 10 49 38 F3 0F 5C 8A 40 03 00 00 F3 0F 10 92 00 06 00 00 F3 0F 5C " +
	"92 38 03 00 00 F3 0F 10 A2 04 06 00 00 F3 0F 5C A2 40 03 00 00 F3 0F 59 CA F3 0F 59 C4 F3 0F 5C " +
	"C8 66 0F 7E C8 89 C1 81 E1 FF FF FF 7F 81 F9 17 B7 D1 38 76 0F 81 F9 00 00 80 7F 73 07 31 D8 C1 " +
	"E8 1F 5B C3 31 C0 5B C3 " +
	// 0xb24: hook 6, focus: take a new focus direction only if it is no worse than the one held
	"9C 60 81 EC 84 00 00 00 0F AE 9C 24 80 00 00 00 0F 11 04 24 0F 11 4C 24 10 0F 11 54 24 20 0F 11 " +
	"5C 24 30 0F 11 64 24 40 0F 11 6C 24 50 0F 11 74 24 60 0F 11 7C 24 70 89 F3 E8 9E F4 FF FF 85 C9 " +
	"74 38 8D 41 28 8D 96 AC 03 00 00 8D 8E E8 03 00 00 8D 7D B8 E8 72 00 00 00 85 C0 74 1D 90 90 90 " +
	"90 90 90 90 90 90 90 90 90 90 90 90 90 90 E8 1B 00 00 00 61 9D E9 00 00 00 00 E8 0F 00 00 00 61 " +
	"9D 8B 45 FC F3 0F 10 45 A0 E9 00 00 00 00 " +
	// 0xbb2: put the registers back
	"0F 10 44 24 04 0F 10 4C 24 14 0F 10 54 24 24 0F 10 5C 24 34 0F 10 64 24 44 0F 10 6C 24 54 0F 10 " +
	"74 24 64 0F 10 7C 24 74 0F AE 94 24 84 00 00 00 8B 04 24 81 C4 84 00 00 00 89 04 24 C3 " +
	// 0xbef: compare two directions with the one to the camera
	"0F 10 00 66 0F 73 F8 04 66 0F 73 D8 04 0F 10 0A 66 0F 73 F9 04 66 0F 73 D9 04 0F 5C C1 0F 10 09 " +
	"66 0F 73 F9 04 66 0F 73 D9 04 0F 10 17 66 0F 73 FA 04 66 0F 73 DA 04 0F 57 FF 0F 28 D8 0F 59 D8 " +
	"0F 28 E3 0F C6 E4 55 F3 0F 58 DC 0F 28 E0 0F 59 E0 0F C6 E4 AA F3 0F 58 DC 0F 2E DF 0F 86 C7 00 " +
	"00 00 F3 0F 51 DB 0F C6 DB 00 0F 5E C3 0F 28 D9 0F 59 D9 0F 28 E3 0F C6 E4 55 F3 0F 58 DC 0F 28 " +
	"E1 0F 59 E1 0F C6 E4 AA F3 0F 58 DC 0F 2E DF 0F 86 94 00 00 00 F3 0F 51 DB 0F C6 DB 00 0F 5E CB " +
	"0F 28 E8 0F 59 E9 0F 28 E5 0F C6 E4 55 F3 0F 58 EC 0F 28 E0 0F 59 E1 0F C6 E4 AA F3 0F 58 EC 0F " +
	"2E ED 7A 65 0F 28 DA 0F 59 DA 0F 28 E3 0F C6 E4 55 F3 0F 58 DC 0F 28 E2 0F 59 E2 0F C6 E4 AA F3 " +
	"0F 58 DC 0F 2E DF 76 44 F3 0F 51 DB 0F C6 DB 00 0F 5E D3 0F 28 F0 0F 59 F2 0F 28 E6 0F C6 E4 55 " +
	"F3 0F 58 F4 0F 28 E0 0F 59 E2 0F C6 E4 AA F3 0F 58 F4 0F 2E F6 7A 15 B8 17 B7 D1 38 66 0F 6E D8 " +
	"F3 0F 58 F3 0F 2E EE 77 03 31 C0 C3 B8 01 00 00 00 C3")

// Where the fields of the template are.
const (
	offCamRoot    = 0x41  // the game's state, from which the owner check walks to the camera manager
	offCamTable   = 0x66  // the table of functions an object of the game's camera class begins with
	offCamState   = 0xd7  // the block of data
	offCamSkip1   = 0x4cb // steep focus: on to where the focus routine leaves its work out
	offCamJne     = 0x4d5 // steep focus: the conditional jump it displaced
	offCamCollide = 0x704 // placement: the game's collision routine, asked again
	offCamJa      = 0x7cc // placement: the conditional jump it displaced
	offCamReject  = 0xa73 // the mouse: on to where the game goes when the mouse has not moved
	offCamAccept  = 0xa98 // the mouse: on to where the turn is applied
	offCamSkip2   = 0xb9a // focus direction: as offCamSkip1
)

// The three places where the code works out where the image is: a call of the
// next instruction, a pop, and the pop's own address subtracted. Each entry is
// where the pop is; the address follows it by two bytes.
var cameraHere = [3]int{0x39, 0x5f, 0xd0}

// The four routines of the game the detours are in.
const (
	fnUpdate  = iota // the camera's own update: the distance
	fnPlace          // where the camera is put: collisions
	fnFocus          // what it looks at
	fnManager        // the camera manager's update, which calls the others
)

// cameraHook is one place the code is reached from. The detour is a jump over
// the instructions named here, which the code replays before it jumps back to
// what follows them.
type cameraHook struct {
	name      string
	fn        int    // the routine it is in
	entry     int    // where its code begins in the piece
	back      int    // in the piece: the displacement of the jump back into the game
	displaced string // the instructions displaced; ?? where a branch has its displacement
}

var cameraHooks = [9]cameraHook{
	{"distance given back", fnUpdate, 0x2eb, 0x315, "FF B7 88 00 00 00"},          // push [edi+88h]
	{"what the input did", fnUpdate, 0x319, 0x337, "85 C0 0F B6 DB"},              // test eax, eax; movzx ebx, bl
	{"distance recovering", fnUpdate, 0x33b, 0x444, "F3 0F 10 8F A0 00 00 00"},    // movss xmm1, [edi+0A0h]
	{"blocked place", fnPlace, 0x4e6, 0x7d1, "83 F8 03 0F 87 ?? ?? ?? ??"},        // cmp eax, 3; ja
	{"steep focus", fnFocus, 0x493, 0x4e2, "A8 01 75 ?? F3 0F 10 86 EC 03 00 00"}, // test al, 1; jne; movss xmm0, [esi+3ECh]
	{"focus direction", fnFocus, 0xb24, 0xbae, "8B 45 FC F3 0F 10 45 A0"},         // mov eax, [ebp-4]; movss xmm0, [ebp-60h]
	{"script or no camera", fnManager, 0x1de, 0x20e, "83 BB 24 03 00 00 00"},      // cmp dword [ebx+324h], 0
	{"before the camera's update", fnManager, 0x212, 0x2e7, "8B 8B 28 03 00 00"},  // mov ecx, [ebx+328h]
	{"after the camera's update", fnManager, 0x448, 0x48f, "8B 8B 28 03 00 00"},   // mov ecx, [ebx+328h]
}

// Which hooks displace a conditional jump, and where its displacement is in
// the displaced bytes.
const (
	hookPlace, offPlaceJa  = 3, 5 // a 32-bit displacement, nine bytes in all
	hookSteep, offSteepJne = 4, 3 // an 8-bit one, at the end of four bytes
)

// hookScript is the first of the three hooks in the camera manager's update;
// from where it is, the routine's beginning is known (see bossUndo).
const hookScript = 6

// cameraPlan is what the code relies on in the game, beyond what its detours
// displace: how each of the four routines begins, how long it is, and the
// SHA-256 of all of it with relocated operands zeroed and their positions
// appended (see nativeRecipe), the displacements of calls that leave the block
// of camera code zeroed as well, since those differ between the two builds;
// where in each routine the detours go; and the same for the collision routine
// and for the code that names the camera class's table. The GOG and Steam
// builds give the same values throughout.
type cameraPlan struct {
	sig  [4]string // the first bytes of each routine
	span [4]int
	far  [4][]int
	sum  [4]string
	site [9]int // each detour, within its routine
	skip int    // in the focus routine: where it goes on when a guard holds
	root int    // in the placement routine: the address of the game's state, which it reads as the owner check does

	spanCollide int
	farCollide  []int
	sumCollide  string

	sigTable string // the camera class's destructor, which names the table
	offTable int    // where in that
}

var gameCamera = cameraPlan{
	sig: [4]string{
		"55 8B EC 6A FF 68 ?? ?? ?? ?? 64 A1 00 00 00 00 50 64 89 25 00 00 00 00 83 EC 38 A1 ?? ?? ?? ?? 53 56 57 8B 70 64 8B F9",
		"55 8B EC 81 EC 8C 01 00 00 8B D1 8B 0D ?? ?? ?? ?? 56 89 55 F8 8B 42 0C 8B 71 64 C1 E8 0D A8 01 0F 84 4E 0E 00 00 0F B6",
		"55 8B EC 83 EC 68 56 8B F1 F3 0F 11 4D FC 8B 86 20 03 00 00 C1 E8 04 A8 01 0F 85 EF 02 00 00 8B 8E 28 03 00 00 8B 01 8B",
		"55 8B EC 83 EC 60 53 8B D9 F3 0F 11 4D FC 56 8B 83 20 03 00 00 C1 E8 0E A8 01 75 07 83 A3 20 03 00 00 FB 8B 83 20 03 00",
	},
	span: [4]int{0x466, 0x10b2, 0x31d, 0x7c8},
	far: [4][]int{
		nil,
		{0x1a3, 0x35d, 0x388, 0x4a3, 0x5ac, 0x62e, 0x6dc, 0x853, 0x90c, 0x962, 0x9ea, 0xa5c, 0xafb, 0xb53, 0xc8b, 0xd5c, 0xdf3, 0xfc8, 0x1057},
		{0xd3, 0x123, 0x146, 0x1ad, 0x1ef, 0x1f6, 0x225},
		{0xb3, 0x17f, 0x18d, 0x69a, 0x6a4, 0x6ee, 0x75d, 0x790},
	},
	sum:  [4]string{"dafe86dec5b03af9ff1a50d18ea5c7b3671c09ec4d3291edb8bc75cc964a585d", "049069123626129ba68be971c8bbd86dcf0b4ced61c66ada095cbef9637c6051", "1c598eced5bfc503cb32e34c092aa900b98c67c1f8dd759d71bf93e515bbd39f", "c30ae2befc8c6bc51b7d196d412e240be15c18511e13955db867dc21b6a46487"},
	site: [9]int{0x9f, 0xb1, 0x137, 0xc8f, 0xa9, 0x229, 0xbd, 0x367, 0x37d},
	skip: 0x2cc,
	root: 0xd,

	spanCollide: 0x146b,
	farCollide:  []int{0x1ee, 0x446, 0x590, 0x838, 0x917, 0x933, 0x9b8, 0xce8, 0xdd9, 0xea2, 0xf49, 0xf82, 0x107f, 0x115a, 0x1206, 0x1287, 0x1374},
	sumCollide:  "2a53fed14764374d6ec5c7f032423aab4cb31708026c704a4a63d39f08951da9",

	sigTable: "55 8B EC 6A FF 68 ?? ?? ?? ?? 64 A1 00 00 00 00 50 64 89 25 00 00 00 00 51 56 8B F1 89 75 F0 C7 06 ?? ?? ?? ?? C7 45 FC 00 00 00 00 8D 46 54 68 ?? ?? ?? ?? 6A 04 6A 08 50 E8",
	offTable: 0x21,
}

// camera is what resolveCamera checks against; tests point it at a synthetic image.
var camera = gameCamera

// cameraLayout is where the code's detours and the things it reaches are, in
// one image, relative to the image base.
type cameraLayout struct {
	site    [9]uint32 // the detours, in the order of cameraHooks
	ja, jne uint32    // where the two displaced conditional jumps lead
	skip    uint32    // where the focus routine goes on when a guard holds
	collide uint32    // the collision routine
	table   uint32    // the camera class's table of functions
	root    uint32    // the game's state, which holds the camera manager
	manager uint32    // the camera manager's update, the last of the four routines
}

// resolveCamera finds all of that in an image that does not carry the camera
// code yet. Any missing, repeated or inconsistent match is an error.
func resolveCamera(p *peImage) (cameraLayout, error) {
	var c cameraLayout
	relocs, e := p.relocations()
	if e != nil {
		return c, e
	}
	r := &resolver{p: p, relocs: relocs}
	k := camera
	names := [4]string{"camera update", "camera placement", "camera focus", "camera manager"}
	var fn [4]uint32
	for i := range fn {
		fn[i] = r.unique(names[i], k.sig[i])
		r.pinned(names[i], r.sum(fn[i], k.span[i], k.far[i]...), k.sum[i])
	}
	if r.err != nil {
		return c, r.err
	}
	// What each detour displaces is what will be put back when the code is
	// taken out: it has to be there now.
	for i, h := range cameraHooks {
		c.site[i] = fn[h.fn] + uint32(k.site[i])
		if !p.matchAt(compileSig(h.displaced), c.site[i]) {
			return c, fmt.Errorf("camera code at the %s hook does not match", h.name)
		}
	}
	c.skip = fn[fnFocus] + uint32(k.skip)
	c.manager = fn[fnManager]
	// The owner check finds the camera manager as the placement routine does:
	// through the game's state, whose address that routine names.
	c.root = r.address("game state in camera placement", fn[fnPlace]+uint32(k.root), true)
	// The two conditional jumps lead where the game's own instructions say.
	at, _ := p.off(int(c.site[hookPlace]), 9) // matched, so mapped
	c.ja = c.site[hookPlace] + 9 + u32(p.b, at+offPlaceJa)
	at, _ = p.off(int(c.site[hookSteep]), 4)
	c.jne = uint32(int64(c.site[hookSteep]) + 4 + int64(int8(p.b[at+offSteepJne])))
	// The collision routine is the one the placement routine has just called:
	// the call ends where that detour begins.
	at, e = p.off(int(c.site[hookPlace])-5, 5)
	if e != nil || p.b[at] != 0xe8 {
		return c, fmt.Errorf("camera placement does not call the collision routine before the hook")
	}
	c.collide = c.site[hookPlace] + u32(p.b, at+1)
	r.pinned("collision", r.sum(c.collide, k.spanCollide, k.farCollide...), k.sumCollide)
	d := r.unique("camera class", k.sigTable)
	c.table = r.address("camera class table", d+uint32(k.offTable), false)
	return c, r.err
}

// cameraCode fills in the piece for where it is (at), where its data is, and
// the game's addresses. Nothing in it is an absolute address, so there is
// nothing for Windows to fix up.
func cameraCode(at, state uint32, c cameraLayout, l nativeLayout) []byte {
	m := codeBuilder{rva: at, b: bytes.Clone(cameraTemplate)}
	for _, pop := range cameraHere {
		put32(m.b, pop+2, at+uint32(pop))
	}
	put32(m.b, offCamRoot, c.root)
	put32(m.b, offCamTable, c.table)
	put32(m.b, offCamState, state)
	for i, h := range cameraHooks {
		m.rel(h.back, c.site[i]+uint32(len(compileSig(h.displaced).b)))
	}
	m.rel(offCamSkip1, c.skip)
	m.rel(offCamSkip2, c.skip)
	m.rel(offCamJne, c.jne)
	m.rel(offCamJa, c.ja)
	m.rel(offCamCollide, c.collide)
	m.rel(offCamReject, l.mouseSite+offMouseStill)
	m.rel(offCamAccept, l.mouseSite+offReentry)
	return m.b
}

// cameraDetours writes the nine jumps into out: each over exactly the
// instructions the code replays, the rest of them filled with NOPs.
func cameraDetours(p *peImage, out []byte, c cameraLayout, at uint32) error {
	for i, h := range cameraHooks {
		old := compileSig(h.displaced)
		off, e := p.off(int(c.site[i]), len(old.b))
		if e != nil || !old.matches(p.b[off:]) {
			return fmt.Errorf("hook signature mismatch")
		}
		j := bytes.Repeat([]byte{0x90}, len(old.b))
		j[0] = 0xe9
		put32(j, 1, at+uint32(h.entry)-(c.site[i]+5))
		copy(out[off:], j)
	}
	return nil
}

// cameraDisplaced reads back, from the piece itself, where its nine detours
// are and what they displaced: each hook's code ends by jumping to what
// follows the displaced instructions, and the two conditional jumps among
// them are replayed with the same targets.
func cameraDisplaced(piece []byte, at uint32) (sites [9]uint32, old [9][]byte, e error) {
	target := func(off int) uint32 { return branchTarget(piece, off, at+uint32(off)) }
	for i, h := range cameraHooks {
		b := bytes.Clone(compileSig(h.displaced).b)
		sites[i] = target(h.back) - uint32(len(b))
		switch i {
		case hookPlace:
			put32(b, offPlaceJa, target(offCamJa)-(sites[i]+9))
		case hookSteep:
			d := int64(target(offCamJne)) - int64(sites[i]+4)
			if d < -128 || d > 127 {
				return sites, old, fmt.Errorf("the added code points outside the image")
			}
			b[offSteepJne] = byte(d)
		}
		old[i] = b
	}
	return sites, old, nil
}

// How the parts that an executable may lack are named where the row says what
// is there, what is added and what is left out. The last is not about the
// camera: it is the heroes' movement over seams in the floor, which is
// installed and taken out with the camera fix and goes by its row.
const (
	bossPart = "the boss camera's release for the mouse"
	rampPart = "the ramp ceiling correction"
	gapPart  = "the floor gap correction"
	seamPart = "the floor seam correction"
)

// cameraParts reports, for an image that carries none of the added sections,
// why each of those parts cannot go into it; nil for one that can.
func cameraParts(core []byte) (noBoss, noRamp, noGap, noSeam error) {
	p, e := parsePE(core)
	if e != nil {
		return e, e, e, e
	}
	c, e := resolveCamera(p)
	if e != nil {
		return e, e, e, e
	}
	_, noBoss = resolveBoss(p, c)
	_, noRamp = resolveRamp(p, c)
	_, noGap = resolveGap(p, c)
	_, noSeam = resolveSeam(p)
	return noBoss, noRamp, noGap, noSeam
}

// listed joins the names of parts as a sentence lists them.
func listed(parts []string) string {
	if len(parts) < 3 {
		return strings.Join(parts, " and ")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// cameraHolds says what of the camera fix the sections hold. These texts are
// kept to the length the one for version 0.1.16 had: Details is a message
// box, and it is as tall as some screens already.
func cameraHolds(ad added) string {
	state := cameraStateSize
	if ad.w.Boss {
		state += bossStateSize
	}
	what, places := "The camera code is in %s (0x%X of 0x%X bytes in use) and is reached from nine places in the game's camera routines; its state is 0x%X bytes of %s.", ""
	switch {
	case ad.w.Boss && ad.w.Ramp:
		what, places = "The camera code with its boss and ramp parts is in %s (0x%X of 0x%X bytes in use), reached from %s places; its state is 0x%X bytes of %s.", "twelve"
	case ad.w.Boss:
		what, places = "The camera code and boss camera release are in %s (0x%X of 0x%X bytes in use), reached from %s places; their state is 0x%X bytes of %s.", "eleven"
	case ad.w.Ramp:
		what, places = "The camera code and ramp ceiling correction are in %s (0x%X of 0x%X bytes in use), reached from %s places; its state is 0x%X bytes of %s.", "ten"
	}
	// With the floor gap code or the floor seam code in, the sentence is put
	// together, in fewer words so that it is no longer than the others. The
	// floor seam code is not a part of the camera code and is named beside it.
	if ad.w.Gap || ad.w.Seam {
		var parts []string
		n := 9
		if ad.w.Boss {
			parts, n = append(parts, "boss"), n+2
		}
		if ad.w.Ramp {
			parts, n = append(parts, "ramp"), n+1
		}
		if ad.w.Gap {
			parts, n = append(parts, "gap"), n+1
		}
		items := []string{"The camera code"}
		switch len(parts) {
		case 1:
			items = append(items, "its "+parts[0]+" part")
		case 2:
			items = append(items, "its "+parts[0]+" and "+parts[1]+" parts")
		case 3:
			items = append(items, "its three parts")
		}
		if ad.w.Seam {
			items, n = append(items, "the floor seam code"), n+1
		}
		return fmt.Sprintf("%s are in %s (0x%X of 0x%X bytes in use), reached from %d places; state: 0x%X bytes of %s.",
			listed(items), codeSection, ad.used, codeRoom(ad.w), n, state, dataSection)
	}
	if places == "" {
		return fmt.Sprintf(what, codeSection, ad.used, codeRoom(ad.w), state, dataSection)
	}
	return fmt.Sprintf(what, codeSection, ad.used, codeRoom(ad.w), places, state, dataSection)
}

// cameraStatus reports the row for the camera fix. Like the row for the mouse
// code it depends only on the image: ready means that the code was put in
// here and taken out again, not only that the signatures match.
//
// The fix has two parts that an executable may lack the places for, each on
// its own. Installed without one that this executable takes, the row reads as
// an update, and Apply adds what is missing in one go; installed without one
// that it does not take, the row reads installed and Details says which part
// is not there and why. It never reads as whole when it is not.
func cameraStatus(b []byte) Fix {
	f := Fix{Name: cameraName, Status: unsupported, Detail: "Not a readable executable."}
	if _, e := parsePE(b); e != nil {
		return f
	}
	ad, e := inspect(b)
	if e != nil {
		f.Detail = "Code of XXL 2 Enhanced is in this executable but is not what any version writes (" + e.Error() + "), so nothing is added to it."
		return f
	}
	core := ad.without(b)
	noBoss, noRamp, noGap, noSeam := cameraParts(core)
	if ad.w.Camera {
		f.Status = applied
		f.Detail = cameraHolds(ad)
		// What Apply would write, and whether this executable takes it.
		w := ad.w.whole(noBoss, noRamp, noGap, noSeam)
		var adds []string
		if w.Boss && !ad.w.Boss {
			adds = append(adds, bossPart)
		}
		if w.Ramp && !ad.w.Ramp {
			adds = append(adds, rampPart)
		}
		if w.Gap && !ad.w.Gap {
			adds = append(adds, gapPart)
		}
		if w.Seam && !ad.w.Seam {
			adds = append(adds, seamPart)
		}
		if len(adds) > 0 {
			if _, e = addSections(core, w); e != nil {
				f.Detail += " " + sentence(listed(adds)) + " cannot be added to this executable (" + e.Error() + "); the rest of the camera fix stays as it is."
				return f
			}
			f.Status, f.Sections, f.Update = ready, true, true
			f.Detail = "The camera fix of an earlier build is installed. This version adds " + listed(adds) + "; what that needs in the game was found by signature and is the code of the known builds."
		}
		// What stays out, and why.
		if !w.Boss {
			if !w.Mouse {
				f.Detail += " " + sentence(bossPart) + " goes in with the mouse code."
			} else {
				f.Detail += " " + sentence(bossPart) + " cannot be added to this executable (" + noBoss.Error() + "); the rest of the camera fix stays as it is."
			}
		}
		if !w.Ramp {
			f.Detail += " " + sentence(rampPart) + " cannot be added to this executable (" + noRamp.Error() + "); the rest of the camera fix stays as it is."
		}
		if !w.Gap {
			f.Detail += " " + sentence(gapPart) + " cannot be added to this executable (" + noGap.Error() + "); the rest of the camera fix stays as it is."
		}
		if !w.Seam {
			f.Detail += " " + sentence(seamPart) + " cannot be added to this executable (" + noSeam.Error() + "); the rest of the camera fix stays as it is."
		}
		return f
	}
	w := ad.w
	w.Camera = true
	if _, e = addSections(core, w); e != nil {
		f.Detail = "The camera fix cannot be added to this executable: " + e.Error() + "."
		return f
	}
	f.Status, f.Sections = ready, true
	f.Detail = "The game's camera routines, its collision routine and both camera classes found by signature, each the code of the known builds; the camera code goes into " + codeSection + "."
	if noBoss != nil {
		f.Detail = "The game's four camera routines, its collision routine and the camera class found by signature, each the code of the known builds; the camera code goes into " + codeSection + ". " + sentence(bossPart) + " cannot be added to this executable (" + noBoss.Error() + ") and is left out."
	}
	if noRamp != nil {
		f.Detail += " " + sentence(rampPart) + " cannot be added to this executable (" + noRamp.Error() + ") and is left out."
	}
	if noGap != nil {
		f.Detail += " " + sentence(gapPart) + " cannot be added to this executable (" + noGap.Error() + ") and is left out."
	}
	if noSeam != nil {
		f.Detail += " " + sentence(seamPart) + " cannot be added to this executable (" + noSeam.Error() + ") and is left out."
	}
	return f
}

// sentence is a phrase with its first letter made a capital.
func sentence(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
