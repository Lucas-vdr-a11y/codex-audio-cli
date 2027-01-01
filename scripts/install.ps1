# codex-audio installer for Windows (PowerShell 5.1 or 7+).
#
# Downloads the latest GitHub release archive for this machine, verifies its
# sha256 against the release checksums.txt, installs codex-audio.exe and adds
# the install directory to the user PATH.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File .\scripts\install.ps1
#   irm https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.ps1 | iex
#
# Parameters:
#   -Version <tag>  install this release tag, e.g. v0.1.0 (default: latest release)
#   -Dir <path>     install directory (default: %LOCALAPPDATA%\Programs\codex-audio)
#   -Repo <owner/repo>  repository to download from
#
# Environment:
#   GITHUB_TOKEN  optional token, only needed while the repository is private

[CmdletBinding()]
param(
    [string]$Version = $env:CODEX_AUDIO_VERSION,
    [string]$Dir = $env:CODEX_AUDIO_INSTALL_DIR,
    [string]$Repo = $(if ($env:CODEX_AUDIO_REPO) { $env:CODEX_AUDIO_REPO } else { 'Lucas-vdr-a11y/codex-audio-cli' })
)

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Binary = 'codex-audio'

if (-not $Dir) {
    if ($env:LOCALAPPDATA) {
        $Dir = Join-Path $env:LOCALAPPDATA 'Programs\codex-audio'
    }
    else {
        $Dir = Join-Path $HOME '.local/bin'
    }
}

function Get-Arch {
    try {
        $arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
    }
    catch {
        $arch = $env:PROCESSOR_ARCHITECTURE
    }
    switch ($arch) {
        'X64' { return 'amd64' }
        'Amd64' { return 'amd64' }
        'AMD64' { return 'amd64' }
        'Arm64' { return 'arm64' }
        'ARM64' { return 'arm64' }
        default { throw "unsupported architecture '$arch'; supported: x64/amd64, arm64" }
    }
}

$arch = Get-Arch
$headers = @{ 'User-Agent' = 'codex-audio-install'; 'Accept' = 'application/vnd.github+json' }
if ($env:GITHUB_TOKEN) {
    $headers['Authorization'] = "Bearer $($env:GITHUB_TOKEN)"
}

$releaseUri = if ($Version) { "https://api.github.com/repos/$Repo/releases/tags/$Version" } else { "https://api.github.com/repos/$Repo/releases/latest" }
if (-not $Version) {
    Write-Host "resolving the latest codex-audio release from $Repo"
}
try {
    $release = Invoke-RestMethod -Uri $releaseUri -Headers $headers
}
catch {
    if ($Version) {
        throw "could not read release $Version of $Repo; check the tag name, or set GITHUB_TOKEN while the repository is private: $($_.Exception.Message)"
    }
    throw "no published release found for $Repo; while the repository is private set GITHUB_TOKEN, or pass -Version <tag>: $($_.Exception.Message)"
}
if (-not $release.tag_name) {
    throw "no published release found for $Repo; releases are created from a v* tag"
}
$Version = $release.tag_name

# Asset download URLs point at the API asset endpoint, which works for both
# public and private repositories (the plain github.com download URL does not
# accept a bearer token for private repositories).
$assetUrl = @{}
foreach ($a in $release.assets) { $assetUrl[$a.name] = $a.url }

$archive = "${Binary}_windows_${arch}.zip"
if (-not $assetUrl.ContainsKey($archive)) {
    $names = ($release.assets | ForEach-Object { $_.name }) -join ' '
    throw "release $Version has no asset named $archive (assets: $names)"
}
if (-not $assetUrl.ContainsKey('checksums.txt')) {
    throw "release $Version has no checksums.txt asset"
}

$binHeaders = @{ 'User-Agent' = 'codex-audio-install'; 'Accept' = 'application/octet-stream' }
if ($env:GITHUB_TOKEN) {
    $binHeaders['Authorization'] = "Bearer $($env:GITHUB_TOKEN)"
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("codex-audio-install-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp -Force | Out-Null

try {
    Write-Host "downloading $Binary $Version (windows/$arch)"
    try {
        Invoke-WebRequest -Uri $assetUrl[$archive] -OutFile (Join-Path $tmp $archive) -Headers $binHeaders -UseBasicParsing
        Invoke-WebRequest -Uri $assetUrl['checksums.txt'] -OutFile (Join-Path $tmp 'checksums.txt') -Headers $binHeaders -UseBasicParsing
    }
    catch {
        throw "could not download $archive from release ${Version}; while the repository is private set GITHUB_TOKEN: $($_.Exception.Message)"
    }

    $expected = $null
    foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
        $parts = $line -split '\s+', 2
        if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $archive) {
            $expected = $parts[0].ToLower()
            break
        }
    }
    if (-not $expected) {
        throw "checksums.txt for $Version has no entry for $archive"
    }

    $actual = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $tmp $archive)).Hash.ToLower()
    if ($actual -ne $expected) {
        throw "checksum mismatch for ${archive}: expected $expected, got $actual"
    }
    Write-Host "sha256 ok ($actual)"

    $extracted = Join-Path $tmp 'extracted'
    Expand-Archive -Path (Join-Path $tmp $archive) -DestinationPath $extracted -Force
    $exeName = "${Binary}.exe"
    $exePath = Join-Path $extracted $exeName
    if (-not (Test-Path $exePath)) {
        throw "$archive does not contain $exeName"
    }

    New-Item -ItemType Directory -Path $Dir -Force | Out-Null
    $target = Join-Path $Dir $exeName
    if (Test-Path $target) {
        Remove-Item -Path $target -Force
    }
    Copy-Item -Path $exePath -Destination $target -Force

    if ($env:OS -eq 'Windows_NT') {
        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        if (-not $userPath) { $userPath = '' }
        $entries = $userPath -split ';' | Where-Object { $_ }
        if ($entries -notcontains $Dir) {
            $newPath = if ($userPath) { "$userPath;$Dir" } else { $Dir }
            [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
            Write-Host "added $Dir to your user PATH; open a new terminal to use it"
        }
        if (($env:Path -split ';') -notcontains $Dir) {
            $env:Path = if ($env:Path) { "$env:Path;$Dir" } else { $Dir }
        }
    }

    $installed = $null
    try { $installed = & $target --version } catch { $installed = $null }
    if ($installed) {
        Write-Host "installed $installed -> $target"
    }
    else {
        Write-Host "installed $Version -> $target"
    }
}
finally {
    Remove-Item -Path $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
