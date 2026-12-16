param([switch]$SkipInstall)
$ErrorActionPreference="Stop"
Set-Location $PSScriptRoot
$env:GOOS="windows"
$env:GOARCH="amd64"
$env:CGO_ENABLED="0"
function Assert-Result { if ($LASTEXITCODE -ne 0) { throw "Build failed ($LASTEXITCODE)" } }
Push-Location frontend
try {
 if (!$SkipInstall) { npm.cmd ci --no-audit --no-fund; Assert-Result }
 npm.cmd run build
 Assert-Result
} finally { Pop-Location }
go test ./...
Assert-Result
go build -tags "desktop,production,wv2runtime.error" -trimpath -ldflags "-s -w -H windowsgui" -o out/DesktopHub.exe .
Assert-Result
