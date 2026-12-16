param([switch]$Race, [switch]$Clipboard)
$ErrorActionPreference = "Stop"
Push-Location (Split-Path $PSScriptRoot)
$keys = @("GOARCH","CGO_ENABLED","CC","HUB_SCREEN_TEST","HUB_MEDIA_TEST","HUB_CLIPBOARD_TEST")
$before = @{}
foreach ($key in $keys) { $before[$key]=[Environment]::GetEnvironmentVariable($key,"Process") }
try {
  $env:GOARCH="amd64"
  $env:CGO_ENABLED="0"
  $dir=Join-Path "$PWD\out" ("capture-"+[guid]::NewGuid().ToString("N"))
  New-Item -ItemType Directory -Path $dir | Out-Null
  $env:HUB_SCREEN_TEST=$dir
  $env:HUB_MEDIA_TEST=$dir
  # Some interactive logons already have an unnamed window station. Never
  # fall back to writing to a pre-existing or interactive clipboard.
  $env:HUB_CLIPBOARD_TEST=if ($Clipboard) { "1" } else { "0" }
  $testArgs=@("test","-count=1","-timeout","60s","-v")
  if ($Race) {
    $env:CGO_ENABLED="1"
    $env:CC="x86_64-w64-mingw32-gcc"
    $testArgs+="-race"
  }
  # Synthetic images and a dedicated test window. Clipboard writes are
  # isolated in a separate process on a fresh non-interactive window station.
  go @testArgs -run '^(TestCapture.*|TestRecordingInterrupted|TestMP4Synthetic|TestControlPlacement|TestHotkey)$' ./internal/platform/windows
  if ($LASTEXITCODE -ne 0) { throw "Capture tests failed" }
  $movies=Get-ChildItem -LiteralPath $dir -File -Filter "*.mp4"
  if ($movies.Count -ne 2) { throw "Expected two finalized MP4 files" }
  if (Get-Command ffprobe.exe -ErrorAction SilentlyContinue) {
    foreach ($file in $movies) {
      $report=ffprobe.exe -v error -count_frames -show_entries stream=codec_name,width,height,duration,nb_read_frames -of json $file.FullName
      if ($LASTEXITCODE) {throw "Cannot decode $($file.Name)"}
      $streams=($report | ConvertFrom-Json).streams
      $v=$streams[0]
      if ($streams.Count -ne 1 -or $v.codec_name -ne "h264" -or $v.width -ne 594 -or $v.height -ne 376 -or [int]$v.nb_read_frames -lt 3) {throw "Unexpected H.264 track"}
      if ($file.BaseName -notmatch '\d{8}_\d{6}' -and ([int]$v.nb_read_frames -ne 48 -or [math]::Abs([double]$v.duration-2) -gt 0.05)) {throw "Synthetic sequence mismatch"}
      $v
    }
  } else { Write-Output "Optional ffprobe verification skipped" }
  Write-Output $dir
} finally {
  foreach ($key in $keys) { [Environment]::SetEnvironmentVariable($key,$before[$key],"Process") }
  Pop-Location
}
