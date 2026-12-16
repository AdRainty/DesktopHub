param(
    [string]$Directory = (Join-Path $PSScriptRoot '..\out'),
    [string]$Tag,
    [string]$Revision
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath $Directory).Path
$exe = Join-Path $root 'DesktopHub.exe'
$info = (Get-Item -LiteralPath $exe).VersionInfo
$version = $info.ProductVersion
$numeric = '{0}.{1}.{2}.{3}' -f $info.FileMajorPart, $info.FileMinorPart, $info.FileBuildPart, $info.FilePrivatePart
$manifest = [xml](Get-Content -LiteralPath (Join-Path $PSScriptRoot '..\build\windows\app.manifest') -Raw -Encoding UTF8)
if ($version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$' -or $info.FileVersion -ne $version -or
    $numeric -ne "$version.0" -or $manifest.assembly.assemblyIdentity.version -ne $numeric) {
    throw "Inconsistent Windows version resources: $version ($numeric)"
}
if ($Tag -and $Tag -cne "v$version") { throw "Tag $Tag does not match EXE version $version" }

$reader = [IO.BinaryReader]::new([IO.File]::OpenRead($exe))
try {
    $reader.BaseStream.Position = 0x3c
    $reader.BaseStream.Position = $reader.ReadInt32()
    if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne 0x8664) { throw 'Expected an AMD64 PE file' }
} finally { $reader.Dispose() }
if ($Revision) {
    $metadata = go version -m $exe
    if ($LASTEXITCODE -ne 0 -or -not ($metadata -match ('\bvcs\.revision=' + [regex]::Escape($Revision) + '$'))) {
        throw "EXE does not identify source commit $Revision"
    }
}

$name = "DesktopHub-$version-windows-amd64-portable.zip"
$hashes = @{}
$expected = foreach ($file in @('DesktopHub.exe', $name, 'THIRD_PARTY_NOTICES.txt')) {
    $hashes[$file] = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $root $file)).Hash
    "$($hashes[$file].ToLowerInvariant())  $file"
}
if (Compare-Object -CaseSensitive $expected (Get-Content -LiteralPath (Join-Path $root 'SHA256SUMS.txt'))) {
    throw 'SHA256SUMS.txt does not match the release files'
}

Add-Type -AssemblyName System.IO.Compression.FileSystem
$zip = [IO.Compression.ZipFile]::OpenRead((Join-Path $root $name))
try {
    $allowed = @(
        'DesktopHub.exe', 'portable.flag', 'README.md', 'THIRD_PARTY_NOTICES.txt',
        'config/default.json', 'docs/USER_GUIDE.md', 'docs/KNOWN_ISSUES.md',
        'docs/TEST_REPORT.md', 'docs/PLUGINS.md', 'examples/weekday.dhplugin', 'ARCHITECTURE.md', 'BUILD.md'
    )
    if (Compare-Object -CaseSensitive $allowed $zip.Entries.FullName) { throw 'Unexpected portable ZIP contents' }
    $example = $zip.GetEntry('examples/weekday.dhplugin')
    if ($example.Length -gt 1MB) { throw 'Example plugin exceeds the import limit' }
    $plugin = [IO.Compression.ZipArchive]::new($example.Open(), [IO.Compression.ZipArchiveMode]::Read)
    try {
        if (Compare-Object -CaseSensitive @('manifest.json', 'index.html') $plugin.Entries.FullName) {
            throw 'Unexpected files in the example plugin'
        }
        foreach ($part in $plugin.Entries) {
            $stream = $part.Open()
            try {
                $source = Join-Path $PSScriptRoot ("../examples/weekday/" + $part.FullName)
                if ((Get-FileHash -Algorithm SHA256 -InputStream $stream).Hash -ne (Get-FileHash -Algorithm SHA256 -LiteralPath $source).Hash) {
                    throw "Packaged plugin does not match its source: $($part.FullName)"
                }
            } finally { $stream.Dispose() }
        }
    } finally { $plugin.Dispose() }
    foreach ($entry in $zip.Entries) {
        if ($entry.Length -eq 0) { throw "Empty file in portable ZIP: $($entry.FullName)" }
        if (-not $hashes.ContainsKey($entry.FullName)) { continue }
        $stream = $entry.Open()
        try {
            if ((Get-FileHash -Algorithm SHA256 -InputStream $stream).Hash -ne $hashes[$entry.FullName]) {
                throw "Packaged and standalone files differ: $($entry.FullName)"
            }
        } finally { $stream.Dispose() }
    }
} finally { $zip.Dispose() }
Write-Output "Verified $name, Windows AMD64, version resources, ZIP contents and SHA-256."
