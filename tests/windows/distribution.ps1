# Only for a fresh, disposable GitHub-hosted Windows runner. Install into a
# private directory, compare the files with the portable ZIP, and launch both.
param([string]$Version = '')
$ErrorActionPreference = 'Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or !$IsWindows) {
    throw 'Use a disposable GitHub-hosted Windows runner for this installer check.'
}
$key = 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\{9C1E8F2A-5B3D-4E7A-9C41-2D6B8E0F7B24}_is1'
if (Test-Path $key) { throw 'The runner already has NetPilot installed.' }
if (!$Version) {
    $source = Get-Content -Raw 'internal/branding/branding.go'
    if ($source -notmatch 'var AppVersion = "([^"]+)"') { throw 'Missing version' }
    $Version = $Matches[1]
}
$Version = $Version.TrimStart('v')
$zip = Get-Item -LiteralPath "dist/netpilot-$Version-windows-amd64-portable.zip"
$setup = Get-Item -LiteralPath "dist/netpilot-$Version-installer.exe"
Expand-Archive -LiteralPath $zip.FullName -DestinationPath dist/portable
$engine = (Get-Content -Raw internal/netmerge/VERSION).Trim()
$want = "net-merge $engine (NetPilot $Version single-binary engine)"
$target = Join-Path $env:RUNNER_TEMP 'Installed NetPilot'
if (Test-Path -LiteralPath $target) { throw 'The test installation directory already exists.' }
$arguments = '/SP-', '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/NOICONS', ('/DIR="' + $target + '"')
$result = Start-Process -FilePath $setup.FullName -ArgumentList $arguments -Wait -PassThru
if ($result.ExitCode -ne 0) { throw "Installer failed with code $($result.ExitCode)" }
if ((Get-ItemPropertyValue $key 'InstallLocation').TrimEnd('\') -ne $target) { throw 'Incorrect registered installation directory' }
foreach ($file in 'netpilot.exe', 'wintun.dll', 'wintun-LICENSE.txt', 'netpilot.ico', 'LICENSE', 'README.md', 'THIRD-PARTY-NOTICES.md') {
    $expected = Get-FileHash -LiteralPath "dist/portable/$file"
    $installed = Get-FileHash -LiteralPath "$target/$file"
    if ($expected.Hash -ne $installed.Hash) { throw "Installer mismatch in $file" }
}
foreach ($folder in 'dist/portable', $target) {
    $exe = Join-Path $folder 'netpilot.exe'
    $result = Start-Process -FilePath $exe -ArgumentList 'version' -Wait -PassThru -RedirectStandardOutput dist/engine-version.txt
    $found = (Get-Content -Raw dist/engine-version.txt).Trim()
    if ($result.ExitCode -ne 0 -or $found -ne $want) { throw "Incorrect version in $folder, found $found" }
    Write-Host $found
    & "$PSScriptRoot/startup.ps1" $exe
}
Write-Host 'PASS  Installer and portable package match and both desktops launched'
