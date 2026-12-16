$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    # -buildvcs=false: the executable must not depend on which git commit it was built from,
    # so that the published checksum can be reproduced from the source alone.
    go build -trimpath -buildvcs=false -ldflags '-H=windowsgui -s -w -buildid=' -o XXL2Enhanced.exe .
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
    Get-FileHash -Algorithm SHA256 .\XXL2Enhanced.exe
} finally { Pop-Location }
