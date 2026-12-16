# Build the x64 portable package. With Inno Setup on Windows, build the installer too.
param(
    [string]$Version = '',
    [string]$RepoUrl = 'https://github.com/j1seki/netpilot',
    [string]$EngineTag = '',
    [switch]$RequireInstaller,
    [switch]$PortableOnly
)
$ErrorActionPreference = 'Stop'

function Invoke-NetPilotBuildStep {
    param([string]$Description, [scriptblock]$Command)
    & $Command
    if ($LASTEXITCODE -ne 0) { throw "$Description failed (exit $LASTEXITCODE)" }
}

Push-Location (Split-Path $PSScriptRoot -Parent)
try {
    if ($PortableOnly -and $RequireInstaller) { throw 'Choose either -PortableOnly or -RequireInstaller.' }
    if (-not $Version) {
        $branding = Get-Content -Raw 'internal/branding/branding.go'
        if ($branding -notmatch 'var AppVersion = "([^"]+)"') { throw 'Pass -Version X.Y.Z to select a build version.' }
        $Version = $Matches[1]
    }
    $Version = $Version.TrimStart('v')
    if ($Version -notmatch '^(\d+\.\d+\.\d+)(-[0-9A-Za-z.-]+)?$') { throw "Invalid version '$Version'" }
    $numericVersion = "$($Matches[1]).0"
    if (-not $EngineTag) { $EngineTag = (Get-Content -Raw 'internal/netmerge/VERSION').Trim() }
    New-Item -ItemType Directory -Force dist | Out-Null

    Push-Location frontend
    try {
        Invoke-NetPilotBuildStep 'Install frontend dependencies' { npm ci }
        Invoke-NetPilotBuildStep 'Build frontend' { npm run build }
    } finally { Pop-Location }

    Invoke-NetPilotBuildStep 'Bundle upstream net-merge' { go run scripts/bundle-net-merge.go windows amd64 $EngineTag }
    Copy-Item internal/netmerge/embedded/bin/wintun.dll, internal/netmerge/embedded/bin/wintun-LICENSE.txt, packaging/netpilot.ico -Destination dist -Force

    # Keep the resource generation and bundler native when building a ZIP on Linux.
    $resource = 'cmd/netpilot/netpilot_windows_amd64.syso'
    if (Test-Path $resource) { throw "An existing resource file is in use at $resource" }
    $previousOS, $previousArch, $previousCgo = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
    try {
        Invoke-NetPilotBuildStep 'Generate Windows icon, manifest and version' {
            go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --out cmd/netpilot/netpilot --icon packaging/icons/hicolor/256x256/apps/netpilot.png --manifest gui --product-name NetPilot --file-description 'NetPilot Multi-Network Manager' --original-filename netpilot.exe --product-version $Version --file-version $numericVersion --copyright 'NetPilot Project'
        }
        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        Invoke-NetPilotBuildStep 'Build NetPilot' {
            go build -trimpath -ldflags "-s -w -H=windowsgui -X netpilot/internal/branding.AppVersion=$Version" -o dist/netpilot.exe ./cmd/netpilot
        }
    } finally {
        $env:GOOS = $previousOS
        $env:GOARCH = $previousArch
        $env:CGO_ENABLED = $previousCgo
        if (Test-Path $resource) { Remove-Item -LiteralPath $resource }
    }

    $portable = "dist/netpilot-$Version-windows-amd64-portable.zip"
    Compress-Archive -Path dist/netpilot.exe, dist/wintun.dll, dist/wintun-LICENSE.txt, dist/netpilot.ico, LICENSE, THIRD-PARTY-NOTICES.md, README.md -DestinationPath $portable -Force
    Get-Item $portable
    if ($PortableOnly) { return }

    $iscc = $env:ISCC
    if (-not $iscc) { $iscc = (Get-Command ISCC.exe -ErrorAction SilentlyContinue).Source }
    if (-not $iscc -and $env:OS -eq 'Windows_NT') {
        $iscc = Get-ChildItem 'C:\Program Files (x86)\Inno Setup 6\ISCC.exe', 'C:\Program Files\Inno Setup 6\ISCC.exe' -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty FullName
    }
    if ($iscc) {
        $isccArgs = @("/DVersion=$Version", "/DNumericVersion=$numericVersion", "/Fnetpilot-$Version-installer")
        if ($RepoUrl) { $isccArgs += "/DRepoUrl=$RepoUrl" }
        Invoke-NetPilotBuildStep 'Compile installer' { & $iscc @isccArgs installer/netpilot.iss }
        Get-Item "dist/netpilot-$Version-installer.exe"
    } elseif ($RequireInstaller) {
        throw 'Inno Setup 6 is required for the Windows installer. Set ISCC to the path to ISCC.exe.'
    } else {
        Write-Host 'Inno Setup unavailable. Built the portable ZIP only.'
    }
} finally { Pop-Location }
