param(
    [Parameter(Mandatory)][int]$TargetPid,
    [Parameter(Mandatory)][ValidateSet('portable','setup')][string]$Mode,
    [Parameter(Mandatory)][string]$Package,
    [Parameter(Mandatory)][string]$AppExe
)
$ErrorActionPreference = 'Stop'
if ((Split-Path -Leaf $PSScriptRoot) -notlike '.netpilot-update-*') {
    throw 'The update helper must run from a private staging directory'
}
$old = Get-Process -Id $TargetPid -ErrorAction SilentlyContinue
if ($old) { $old.WaitForExit() }

# The update directory is private to this invocation. Only the four files
# shipped with the application are eligible for in-place replacement.
$names = 'wintun.dll', 'wintun-LICENSE.txt', 'netpilot.ico', 'netpilot.exe'
$changed = @()
$clean = $false
try {
    if ($Mode -eq 'setup') {
        $options = '/SILENT','/SUPPRESSMSGBOXES','/NORESTART','/CLOSEAPPLICATIONS'
        $proc = Start-Process -FilePath $Package -ArgumentList $options -Verb RunAs -Wait -PassThru
        if ($proc.ExitCode -ne 0) { throw "Setup exited with code $($proc.ExitCode)" }
    } else {
        foreach ($name in $names) {
            $src = Join-Path $PSScriptRoot $name
            $dest = Join-Path (Split-Path -Parent $AppExe) $name
            if ($name -eq 'netpilot.exe') { $dest = $AppExe }
            $backup = $null
            if ([IO.File]::Exists($dest)) {
                $backup = "$src.previous"
                [IO.File]::Move($dest, $backup)
            }
            $entry = [pscustomobject]@{ Target = $dest; Backup = $backup; Replaced = $false }
            $changed += $entry
            [IO.File]::Move($src, $dest)
            $entry.Replaced = $true
        }
    }
    Start-Process -FilePath $AppExe
    $clean = $true
} catch {
    # A declined UAC prompt or a locked file must leave a runnable app.
    [array]::Reverse($changed)
    foreach ($entry in $changed) {
        if ($entry.Replaced) { [IO.File]::Delete($entry.Target) }
        if ($entry.Backup) { [IO.File]::Move($entry.Backup, $entry.Target) }
    }
    $clean = $true
    Start-Process -FilePath $AppExe
    throw
} finally {
    # Preserve backups for recovery if rolling back was itself interrupted.
    if ($clean) {
        foreach ($name in $names) {
            $src = Join-Path $PSScriptRoot $name
            Remove-Item -LiteralPath $src, "$src.previous" -Force -ErrorAction SilentlyContinue
        }
        Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
        $download = Split-Path -Parent $Package
        if ((Split-Path $download -Leaf) -like 'netpilot-update-*') {
            Remove-Item -LiteralPath $Package -Force -ErrorAction SilentlyContinue
            try { [IO.Directory]::Delete($download) } catch {}
        }
        try { [IO.Directory]::Delete($PSScriptRoot) } catch {}
    }
}
