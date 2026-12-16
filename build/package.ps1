$ErrorActionPreference = "Stop"
$target = Join-Path $PWD "out"
$notices = [System.Text.StringBuilder]::new()
function Add-ThirdPartyNotice([string]$Id, [string]$Folder) {
 $files = Get-ChildItem -LiteralPath $Folder -File | Where-Object { $_.Name -match '^(LICENSE|COPYING|NOTICE)([.-].*)?$' }
 if (!$files) {throw "License missing for $Id"}
 foreach ($text in $files) {
  [void]$notices.AppendLine("---- $Id ($($text.Name)) ----")
  [void]$notices.AppendLine([IO.File]::ReadAllText($text.FullName))
 }
}
$modules = go list -tags "desktop,production,wv2runtime.error" -deps -f '{{if .Module}}{{.Module.Path}}@{{.Module.Version}}|{{.Module.Dir}}{{end}}' .
if($LASTEXITCODE -ne 0){throw "go list failed"}
foreach ($mod in ($modules | Sort-Object -Unique)) {
 if($mod -and !$mod.StartsWith("desktophub@")){
  $pair=$mod.Split('|')
  Add-ThirdPartyNotice $pair[0] $pair[1]
 }
}
Add-ThirdPartyNotice "Go runtime" (go env GOROOT)
foreach ($module in @("react","react-dom","scheduler","lucide-react","tailwindcss")) {
 $dir=Join-Path $PWD "frontend\node_modules\$module"
 $pkg=Get-Content "$dir\package.json" -Raw -Encoding UTF8 | ConvertFrom-Json
 Add-ThirdPartyNotice "$module@$($pkg.version)" $dir
}
[IO.File]::WriteAllText("$target\THIRD_PARTY_NOTICES.txt",$notices.ToString())
[IO.File]::WriteAllText("$target\portable-marker","Desktop Hub portable")
Add-Type -AssemblyName System.IO.Compression.FileSystem
$example = Join-Path $target ([guid]::NewGuid().ToString('N') + ".dhplugin")
$package = [IO.Compression.ZipFile]::Open($example, 'Create')
try {
 foreach ($file in @("manifest.json", "index.html")) {
  [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($package, (Join-Path $PWD "examples/weekday/$file"), $file)
 }
} finally { $package.Dispose() }
Move-Item -LiteralPath $example -Destination "$target\weekday.dhplugin" -Force
$version = (Get-Item -LiteralPath "$target\DesktopHub.exe").VersionInfo.ProductVersion
if ($version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') { throw "Invalid EXE product version: $version" }
$name="DesktopHub-$version-windows-amd64-portable.zip"
$tmp=Join-Path $target ([guid]::NewGuid().ToString('N')+".zip")
$zip=[IO.Compression.ZipFile]::Open($tmp,'Create')
try {
 $files=@{
 "DesktopHub.exe"="out/DesktopHub.exe"
 "portable.flag"="out/portable-marker"
 "README.md"="README.md"
 "THIRD_PARTY_NOTICES.txt"="out/THIRD_PARTY_NOTICES.txt"
 "config/default.json"="config/default.json"
 "docs/USER_GUIDE.md"="docs/USER_GUIDE.md"
 "docs/PLUGINS.md"="docs/PLUGINS.md"
 "examples/weekday.dhplugin"="out/weekday.dhplugin"
 "docs/KNOWN_ISSUES.md"="docs/KNOWN_ISSUES.md"
 "docs/TEST_REPORT.md"="docs/TEST_REPORT.md"
 "ARCHITECTURE.md"="ARCHITECTURE.md"
 "BUILD.md"="BUILD.md"
 }
 foreach($k in ($files.Keys | Sort-Object)){
  [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,(Join-Path $PWD $files[$k]),$k)
 }
} finally { $zip.Dispose() }
Move-Item -LiteralPath $tmp -Destination "$target\$name" -Force
Get-FileHash -Algorithm SHA256 -LiteralPath "$target\DesktopHub.exe","$target\$name","$target\THIRD_PARTY_NOTICES.txt" | ForEach-Object {"$($_.Hash.ToLower())  $(Split-Path -Leaf $_.Path)"} | Set-Content "$target\SHA256SUMS.txt" -Encoding Ascii
Get-Content "$target\SHA256SUMS.txt"
