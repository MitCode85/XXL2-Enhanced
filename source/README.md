# XXL 2 Enhanced — source and build instructions

This folder contains the complete Go implementation and test source used to build the v0.1.16-beta tester preview. The production code and tests are unchanged from the development source archive. The utility uses Go's standard library only; it runs offline on Windows, and no game executables or assets are included.

## Build

Install [Go 1.23.2](https://go.dev/dl/) to use the same compiler version as the distributed preview. In PowerShell, from this folder:

```powershell
.\build.ps1
```

This produces `XXL2Enhanced.exe` and prints its SHA-256. The equivalent build on another platform is:

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOAMD64=v1 go build -trimpath -buildvcs=false -ldflags '-H=windowsgui -s -w -buildid=' -o XXL2Enhanced.exe .
```

Published preview executable SHA-256:

```text
f2bfd81c9b0874a373d7223a411313163b5927089af450e15168183791c2688f
```

The published Windows executable was built with Go 1.23.2 on Linux (amd64), targeting Windows (amd64), with CGO disabled. Different toolchain versions may produce different binaries. This source-publication snapshot has not been newly rebuilt or retested.

## Tests

From this folder, run:

```sh
go test ./...
go vet ./...
```

Most tests use synthetic data generated in Go; native Windows tests also run on Windows. Tests requiring a private game fixture skip when their corresponding environment variables are unset. The original fixture set is not distributed. Use a legitimate local game installation for any optional fixture work and do not share game executables or saved games.

Earlier camera fixes were gameplay-tested on GOG; automated checks covered both editions during development. The full suite was not repeated for the distributed preview, and hands-on Steam testing is still needed.

## Credits and licence

- ccollomb: [original 2020 FPS workaround](https://steamcommunity.com/app/887060/discussions/0/3344417177391769135/), which helped inform the replacement engine timing correction.
- [PCGamingWiki](https://www.pcgamingwiki.com/wiki/Asterix_%26_Obelix_XXL_2): community documentation and aspect-ratio workaround.
- [Prior keyboard issue reports and Japanese-layout workaround](https://steamcommunity.com/app/887060/discussions/0/4038104984916729311/).
- Microsoft: documentation for [GetKeyState](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getkeystate), [GetAsyncKeyState](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getasynckeystate) and [timeBeginPeriod](https://learn.microsoft.com/en-us/windows/win32/api/timeapi/nf-timeapi-timebeginperiod).

Project source and executable are offered under the [MIT licence](../LICENSE). Go runtime and standard-library licence notices are in [THIRD-PARTY-NOTICES.txt](../THIRD-PARTY-NOTICES.txt). Game names and assets belong to their respective owners. This project is unofficial.
