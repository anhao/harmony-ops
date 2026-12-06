# Copyright 2026 anhao <im@alone88.cn>
# SPDX-License-Identifier: Apache-2.0

[CmdletBinding()]
param(
    [string]$Version = $env:HARMONY_OPS_VERSION,
    [ValidateSet("auto", "atomgit", "github")]
    [string]$Source = $(if ($env:HARMONY_OPS_SOURCE) { $env:HARMONY_OPS_SOURCE } else { "auto" }),
    [string]$InstallDir = $(if ($env:HARMONY_OPS_INSTALL_DIR) { $env:HARMONY_OPS_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "harmony-ops\bin" }),
    [string]$SkillAgent = $env:HARMONY_OPS_SKILL_AGENT,
    [switch]$NoSkill
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$GitHubRepo = "anhao/harmony-ops"
$AtomGitRepo = "qq_15502821/harmony-ops"

function Get-Arch {
    $arch = $env:PROCESSOR_ARCHITECTURE
    if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
    switch ($arch.ToUpperInvariant()) {
        "ARM64" { return "arm64" }
        "AMD64" { return "amd64" }
        default { throw "Unsupported Windows architecture: $arch" }
    }
}

function Get-ApiUrl([string]$Src, [string]$Ver) {
    if ($Src -eq "atomgit") {
        if ($Ver) { return "https://api.atomgit.com/api/v5/repos/$AtomGitRepo/releases/tags/$Ver" }
        return "https://api.atomgit.com/api/v5/repos/$AtomGitRepo/releases/latest?type=latest"
    }
    if ($Ver) { return "https://api.github.com/repos/$GitHubRepo/releases/tags/$Ver" }
    return "https://api.github.com/repos/$GitHubRepo/releases/latest"
}

$Arch = Get-Arch
$Sources = if ($Source -eq "auto") { @("atomgit", "github") } else { @($Source) }
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("harmony-ops-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

try {
    $SelectedSource = $null
    $Tag = $null
    $ArchiveName = $null
    $ArchiveFile = $null
    $SumsFile = $null
    $Headers = @{ "User-Agent" = "harmony-ops-installer" }

    foreach ($src in $Sources) {
        try {
            Write-Host "Checking $src release metadata..."
            $apiUrl = Get-ApiUrl -Src $src -Ver $Version
            $meta = Invoke-RestMethod -Uri $apiUrl -Headers $Headers -TimeoutSec 15
            if ($meta.draft -or $meta.prerelease) { continue }
            $tagCandidate = [string]$meta.tag_name
            if ($tagCandidate -notmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') { continue }

            $name = "harmony-ops-$tagCandidate-windows-$Arch.zip"
            $archiveAsset = $meta.assets | Where-Object { $_.name -eq $name } | Select-Object -First 1
            $sumsAsset = $meta.assets | Where-Object { $_.name -eq "SHA256SUMS" } | Select-Object -First 1
            if (-not $archiveAsset -or -not $sumsAsset) { continue }

            $sumsDest = Join-Path $TempDir "SHA256SUMS"
            $archiveDest = Join-Path $TempDir $name
            Write-Host "Downloading $name from $src..."
            Invoke-WebRequest -Uri $sumsAsset.browser_download_url -Headers $Headers -OutFile $sumsDest -TimeoutSec 30 -UseBasicParsing
            Invoke-WebRequest -Uri $archiveAsset.browser_download_url -Headers $Headers -OutFile $archiveDest -TimeoutSec 180 -UseBasicParsing

            $SelectedSource = $src
            $Tag = $tagCandidate
            $ArchiveName = $name
            $ArchiveFile = $archiveDest
            $SumsFile = $sumsDest
            break
        } catch {
            continue
        }
    }

    if (-not $SelectedSource) {
        throw "Failed to download harmony-ops release from: $($Sources -join ', ')"
    }

    $expectedLine = Get-Content -Path $SumsFile | Where-Object {
        $parts = ($_ -split '\s+') | Where-Object { $_ -ne "" }
        $parts.Count -eq 2 -and $parts[1] -eq $ArchiveName
    } | Select-Object -First 1
    if (-not $expectedLine) {
        throw "Missing SHA256SUMS entry for $ArchiveName"
    }
    $expectedHash = (($expectedLine -split '\s+') | Where-Object { $_ -ne "" })[0].ToLowerInvariant()
    $actualHash = (Get-FileHash -Path $ArchiveFile -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expectedHash -ne $actualHash) {
        throw "SHA-256 mismatch for $ArchiveName"
    }

    $ExtractDir = Join-Path $TempDir "extract"
    Expand-Archive -Path $ArchiveFile -DestinationPath $ExtractDir -Force
    $SourceBin = Join-Path $ExtractDir "harmony-ops.exe"
    if (-not (Test-Path $SourceBin)) {
        throw "Archive did not contain harmony-ops.exe"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $TargetBin = Join-Path $InstallDir "harmony-ops.exe"
    $OldBin = "$TargetBin.old"
    if (Test-Path $OldBin) { Remove-Item $OldBin -Force -ErrorAction SilentlyContinue }
    if (Test-Path $TargetBin) { Move-Item -Path $TargetBin -Destination $OldBin -Force }
    Copy-Item -Path $SourceBin -Destination $TargetBin -Force
    if (Test-Path $OldBin) { Remove-Item $OldBin -Force -ErrorAction SilentlyContinue }

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $normalizedInstall = $InstallDir.TrimEnd('\')
    $entries = @()
    if ($userPath) { $entries = $userPath -split ';' | Where-Object { $_ -ne "" } }
    $hasEntry = $false
    foreach ($entry in $entries) {
        if ($entry.TrimEnd('\').Equals($normalizedInstall, [System.StringComparison]::OrdinalIgnoreCase)) {
            $hasEntry = $true
            break
        }
    }
    if (-not $hasEntry) {
        $newPath = if ($userPath) { "$userPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        $env:Path = "$env:Path;$InstallDir"
        Write-Host "Added $InstallDir to your user PATH."
    }

    Write-Host "Installed harmony-ops $Tag ($SelectedSource) to $TargetBin"

    if (-not $NoSkill) {
        if ($SkillAgent) {
            & $TargetBin skill install --agent $SkillAgent
        } else {
            & $TargetBin skill install
        }
    }
} finally {
    if (Test-Path $TempDir) {
        Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
