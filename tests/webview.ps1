$ErrorActionPreference = "Stop"
Set-Location (Split-Path $PSScriptRoot)
$env:GOARCH="amd64"
$env:CGO_ENABLED="0"
$dir=Join-Path "$PWD\out" ("e2e-"+[guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $dir | Out-Null
$exe=Join-Path $dir "DesktopHub.exe"
go build -trimpath -tags "desktop,production,wv2runtime.error,e2e" -ldflags "-s -w -H windowsgui" -o $exe .
if ($LASTEXITCODE) {throw "e2e build failed"}
Copy-Item -LiteralPath "$PWD\examples\weekday" -Destination "$dir\weekday" -Recurse
[IO.Compression.ZipFile]::CreateFromDirectory("$dir\weekday","$dir\weekday.dhplugin")
$process=Start-Process -FilePath $exe -ArgumentList "--smoke=75s" -WindowStyle Hidden -PassThru
if (!$process.WaitForExit(85000)) { throw "UI timeout" }
$log = Get-Content "$dir\simulation\ui.log" -Encoding UTF8
$log | Select-Object -Last 17
Write-Output $dir
if ($process.ExitCode -ne 0 -or !($log -match '"result":\["pass"\]')) { throw "UI test failed" }
