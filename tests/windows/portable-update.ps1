# Exercise the same post-exit helper with a harmless substitute executable.
# Include spaces and metacharacters in the path, and interrupt an update after
# the first two moves to check that the previously installed files survive.
$ErrorActionPreference = 'Stop'
$runner = (Get-Process -Id $PID).Path
$sample = if ($IsWindows) { "$env:SystemRoot\System32\whoami.exe" } else { '/usr/bin/true' }
foreach ($interrupt in $false, $true) {
    $test = [IO.Directory]::CreateTempSubdirectory('NetPilot QA & ').FullName
    try {
        $work = Join-Path $test '.netpilot-update-local'
        $download = Join-Path $test 'netpilot-update-zip'
        New-Item -ItemType Directory -Path $work, $download | Out-Null
        $package = Join-Path $download 'package.zip'
        'test' | Set-Content -LiteralPath $package
        $helper = Join-Path $work 'update.ps1'
        Copy-Item "$PSScriptRoot/../../internal/update/install_windows.ps1" $helper
        $exe = Join-Path $test 'My NetPilot.exe'
        Copy-Item $sample $exe
        Copy-Item $sample "$work/netpilot.exe"
        'user settings' | Set-Content "$test/settings.json"
        $names = 'wintun.dll', 'wintun-LICENSE.txt', 'netpilot.ico'
        foreach ($name in $names) {
            'before' | Set-Content "$test/$name"
            if (!$interrupt -or $name -ne 'netpilot.ico') { 'after' | Set-Content "$work/$name" }
        }
        $old = Start-Process -FilePath $sample -Wait -PassThru
        $output = & $runner -NoProfile -NonInteractive -File $helper $old.Id portable $package $exe 2>&1
        if (($LASTEXITCODE -ne 0) -ne $interrupt) { throw "Unexpected update result $LASTEXITCODE, $output" }
        $want = if ($interrupt) { 'before' } else { 'after' }
        foreach ($name in $names) {
            if ((Get-Content "$test/$name") -ne $want) { throw "$name did not have the expected content" }
        }
        if (!(Test-Path -LiteralPath $exe) -or (Get-Content "$test/settings.json") -ne 'user settings') {
            throw 'Lost the program or unrelated user files'
        }
        if ((Test-Path $work) -or (Test-Path $package)) { throw 'Update files were not cleaned up' }
        Write-Host "PASS  Portable update and cleanup with simulated interruption = $interrupt"
    } finally {
        # Start-Process returns before the relaunched test executable has
        # exited. Windows keeps its image locked until the last handle closes.
        $deadline = [DateTime]::UtcNow.AddSeconds(10)
        while (Test-Path -LiteralPath $test) {
            try {
                Remove-Item -LiteralPath $test -Recurse -Force -ErrorAction Stop
            } catch {
                if ([DateTime]::UtcNow -gt $deadline) { throw }
                Start-Sleep -Milliseconds 150
            }
        }
    }
}
# The last child deliberately reports the simulated failure to its caller.
exit 0
