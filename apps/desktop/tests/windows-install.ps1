# Run only on a Windows test account. No automatic prerequisites or profile removal.
param([Parameter(Mandatory)][ValidatePattern('^[a-fA-F0-9]{64}$')][string]$VerifiedSHA256)
$ErrorActionPreference = "Stop"
$setup = (Resolve-Path 'apps/desktop/target/release/bundle/nsis/GRID Worker_0.2.1_x64-setup.exe').Path
$install = Join-Path $env:LOCALAPPDATA 'GRID Worker'
$entry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\GRID Worker'
$location = 'HKCU:\Software\grid\GRID Worker'
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
if ((Get-FileHash -LiteralPath $setup).Hash -ne $VerifiedSHA256) { throw 'Unexpected installer' }
if (!(Get-ChildItem 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients' | Where-Object { (Get-ItemProperty $_.PSPath).name -eq 'Microsoft Edge WebView2 Runtime' })) { throw 'Preinstall WebView2 first' }
foreach ($path in @($install,$entry,"$env:LOCALAPPDATA\local.grid.worker\profile.json","$env:LOCALAPPDATA\local.grid.worker\bundle")) {
    if (Test-Path -LiteralPath $path) { throw 'Use a test account without an existing installation or enrollment.' }
}
if ((Get-ItemProperty $run).PSObject.Properties['GRID Worker'] -or (Get-Process grid-desktop,grid-worker -ErrorAction SilentlyContinue)) { throw 'Existing worker detected' }
if ((Test-Path $location) -and (Get-ItemProperty $location).'(default)' -ne $install) { throw 'Unexpected prior install location' }
# Tauri patches the desktop executable for NSIS and restores the original afterwards.
$seven = if ($env:SEVENZIP) { $env:SEVENZIP } else { '7z.exe' }
$reference = Join-Path $env:TEMP ("grid-verify-" + [guid]::NewGuid())
& $seven e $setup 'grid-desktop.exe' "-o$reference" | Out-Null
if ($LASTEXITCODE) { throw 'Cannot extract reference executable' }
$desktopHash = (Get-FileHash "$reference\grid-desktop.exe").Hash
Remove-Item -LiteralPath "$reference\grid-desktop.exe"
Remove-Item -LiteralPath $reference
$p = Start-Process -FilePath $setup -ArgumentList '/P','/NS' -WindowStyle Hidden -PassThru
if (!$p.WaitForExit(90000) -or $p.ExitCode -ne 0) { throw 'Installer failed' }
if ((Get-ItemProperty $entry).DisplayVersion -ne '0.2.1' -or (Get-ItemProperty $location).'(default)' -ne $install) { throw 'Check install location and version' }
try {
    if ((Get-FileHash "$install\grid-desktop.exe").Hash -ne $desktopHash) { throw 'Desktop payload mismatch' }
    foreach ($file in 'grid-worker.exe','WebView2Loader.dll','grid-lines') {
        if ((Get-FileHash "$install\$file").Hash -ne (Get-FileHash "apps/desktop/target/release/$file").Hash) { throw "Installed file mismatch $file" }
    }
    Write-Output 'Installed payload verified'
    & "$PSScriptRoot\windows-smoke.ps1" -Installed
    if ((Get-ItemProperty $run).PSObject.Properties['GRID Worker']) { throw 'Unexpected login activation' }
} finally {
    if (Get-Process grid-desktop,grid-worker -ErrorAction SilentlyContinue) { throw 'Close GRID before uninstalling' }
    Start-Sleep -Seconds 5
    $p = Start-Process -FilePath "$install\uninstall.exe" -ArgumentList '/P' -WindowStyle Hidden -PassThru
    if (!$p.WaitForExit(60000) -or $p.ExitCode -ne 0) { throw 'Uninstaller failed' }
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    while (((Test-Path $entry) -or (Test-Path $install)) -and [DateTime]::UtcNow -lt $deadline) { Start-Sleep -Milliseconds 250 }
    if ((Test-Path $entry) -or (Test-Path $install)) { throw 'Check uninstallation' }
    Write-Output 'Removed installation and application listing. Profile retained.'
}
