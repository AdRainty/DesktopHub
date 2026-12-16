param([switch]$SkipInstall,[switch]$NoPackage)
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
New-Item -ItemType Directory -Force -Path out | Out-Null
$rc=Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\rc.exe" -ErrorAction SilentlyContinue | Sort-Object FullName -Descending | Select-Object -First 1
if($rc){
 & $rc.FullName /nologo /I build/windows /fo out/app.res build/windows/app.rc
 Assert-Result
 windres --target=pe-x86-64 -J res -i out/app.res -O coff -o desktop_windows_amd64.syso
 Assert-Result
} else {
 windres --target=pe-x86-64 -I build/windows -i build/windows/app.rc -O coff -o desktop_windows_amd64.syso
 Assert-Result
}
go test ./...
Assert-Result
go build -tags "desktop,production,wv2runtime.error" -trimpath -ldflags "-s -w -H windowsgui" -o out/DesktopHub.exe .
Assert-Result
if (!$NoPackage) { & "$PSScriptRoot\build\package.ps1" }
