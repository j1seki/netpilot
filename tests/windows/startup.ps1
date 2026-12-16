# Run with PowerShell 7 on a disposable Windows test host. Launch the extracted
# portable desktop with a new profile, no automatic updates and no forwarding.
param([Parameter(Mandatory)][string]$Executable)
$ErrorActionPreference = 'Stop'
$exe = Get-Item -LiteralPath $Executable
$profileDir = [IO.Directory]::CreateTempSubdirectory('netpilot-startup-').FullName
$app = $null
try {
    $start = [Diagnostics.ProcessStartInfo]::new($exe.FullName, '-mode dry-run')
    $start.UseShellExecute = $false
    $start.WorkingDirectory = $profileDir
    $start.Environment['NETPILOT_CONFIG_DIR'] = "$profileDir\settings"
    $start.Environment['LOCALAPPDATA'] = "$profileDir\local"
    $start.Environment['APPDATA'] = "$profileDir\roaming"
    $start.Environment['WEBVIEW2_USER_DATA_FOLDER'] = "$profileDir\webview"
    New-Item -ItemType Directory "$profileDir\settings", "$profileDir\local\net-merge", "$profileDir\roaming" | Out-Null
    '{"autoCheck":false,"channel":"stable"}' | Set-Content "$profileDir\settings\update.json"
    '{"closeAction":"close"}' | Set-Content "$profileDir\local\net-merge\netpilot-netmerge-config.json"

    $app = [Diagnostics.Process]::Start($start)
    $limit = [DateTime]::UtcNow.AddSeconds(45)
    do {
        Start-Sleep -Milliseconds 500
        $app.Refresh()
        if ($app.HasExited) { throw "Desktop exited at startup with code $($app.ExitCode)" }
        if ($app.MainWindowHandle -ne 0 -and $app.MainWindowTitle -like 'NetPilot*') {
            $webview = Get-CimInstance Win32_Process -Filter "ParentProcessId=$($app.Id) AND Name='msedgewebview2.exe'"
            if ($webview) { break }
        }
        if ([DateTime]::UtcNow -gt $limit) { throw "Waiting for the NetPilot window and WebView2 timed out" }
    } while ($true)
    # Wait through two tray updates, then request a normal user close.
    Start-Sleep -Seconds 5
    $app.Refresh()
    if ($app.HasExited -or !$app.Responding -or !$app.CloseMainWindow() -or !$app.WaitForExit(15000)) {
        throw 'NetPilot did not stay responsive and close normally'
    }
    if ($app.ExitCode -ne 0) { throw "Desktop exited with code $($app.ExitCode)" }
    Write-Host 'PASS  Portable NetPilot opened a window, launched WebView2 and closed cleanly'
} finally {
    if ($app) {
        if (!$app.HasExited) { $app.Kill($true); $app.WaitForExit() }
        $app.Dispose()
    }
    # WebView2 may take another moment to release its profile lock.
    for ($i = 0; $i -lt 10 -and (Test-Path -LiteralPath $profileDir); $i++) {
        Remove-Item -LiteralPath $profileDir -Recurse -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $profileDir) { Start-Sleep -Milliseconds 300 }
    }
}
