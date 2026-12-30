#Requires -Version 5.1
[CmdletBinding()]
param(
    [string]$Go = 'go',
    [switch]$FullTests,
    [switch]$SkipBuild
)

# Validate the working tree, not an archived commit. No accounts, gateway keys,
# system-wide environment changes or release publishing are required.
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$profileRoot = Join-Path $repo ('build.noindex/check-profile-' + [guid]::NewGuid().ToString('N'))
$environment = @{}
foreach ($key in @('APPDATA', 'LOCALAPPDATA', 'HOME', 'XDG_CONFIG_HOME', 'XDG_CACHE_HOME', 'GOCACHE', 'MYDOUYIN_APP_TEST_PROFILE')) {
    $environment[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
}

function Invoke-GoCheck {
    param([string[]]$GoArgs)
    Write-Host ("go " + ($GoArgs -join ' '))
    & $Go @GoArgs
    if ($LASTEXITCODE -ne 0) {
        throw "Go check failed (exit $LASTEXITCODE): go $($GoArgs -join ' ')"
    }
}

Push-Location $repo
try {
    Invoke-GoCheck -GoArgs @('version')
    # Retain the normal build cache before redirecting Windows application
    # directories. Tests must never use an installed player's real profile.
    $cache = Invoke-GoCheck -GoArgs @('env', 'GOCACHE')
    if (-not $cache) { throw 'Cannot determine the Go build cache.' }
    $env:GOCACHE = [string]$cache
    $config = Join-Path $profileRoot 'config'
    $local = Join-Path $profileRoot 'cache'
    $homeDir = Join-Path $profileRoot 'home'
    New-Item -ItemType Directory -Path $config, $local, $homeDir -Force | Out-Null
    $env:APPDATA = $config
    $env:LOCALAPPDATA = $local
    $env:HOME = $homeDir
    $env:XDG_CONFIG_HOME = $config
    $env:XDG_CACHE_HOME = $local
    $env:MYDOUYIN_APP_TEST_PROFILE = $profileRoot
    if ($FullTests) {
        # Required when shared desktop code changes; includes the focused suite.
        Invoke-GoCheck -GoArgs @('test', '-short', '.', './internal/...', '-count=1')
    } else {
        $tests = '^Test(.*Emby|Rex|RemoteSkip|PluginPlaybackDiagnostic|PluginSkipButton|StagedEnrichment|HubLocal|HubWatchlist|Watchlist|LocalPlaySession|WindowsCore|CompanionExport|BoostRate|TMDBMetadataBridge|PluginDongpianHubSearchResumeSplitCompanionCLIAndEnglishUI|Plugin.*Danmaku)'
        Invoke-GoCheck -GoArgs @('test', '-short', './internal/app', './internal/plugin', './internal/core', '-run', $tests, '-count=1')
        Invoke-GoCheck -GoArgs @('test', '-short', './internal/rex', './internal/rexmeta', './internal/rexcache', '-count=1')
        Invoke-GoCheck -GoArgs @('test', '-short', './internal/media', '-run', '^TestHLSKind', '-count=1')
    }
    Invoke-GoCheck -GoArgs @('vet', './internal/app', './internal/plugin', './internal/core', './internal/rex', './internal/rexmeta', './internal/rexcache', './internal/media')
    if (-not $SkipBuild) {
        $output = Join-Path $repo 'build.noindex/windows/MyDouyin-MyEmby.exe'
        New-Item -ItemType Directory -Path (Split-Path $output -Parent) -Force | Out-Null
        Invoke-GoCheck -GoArgs @('build', '-o', $output, '.')
        Write-Host "Development executable: $output"
    }
    Write-Host 'MyEmby checks passed. Real-server playback and mobile acceptance are separate checks.'
} finally {
    foreach ($key in $environment.Keys) {
        [Environment]::SetEnvironmentVariable($key, $environment[$key], 'Process')
    }
    Pop-Location
    if (Test-Path $profileRoot) {
        # Keep only this synthetic profile for failed-test diagnosis; do not
        # delete a path derived from the user's restored environment.
        Write-Host "Isolated test profile (safe to remove after review): $profileRoot"
    }
}
