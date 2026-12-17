# Run from the repository root on a Windows host with an interactive desktop.
param([ValidateSet("release", "debug")] [string]$Profile = "release", [switch]$Installed, [string]$Binary)
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$binary = if ($Binary) {
    (Resolve-Path -LiteralPath $Binary).Path
} elseif ($Installed) {
    (Resolve-Path "$env:LOCALAPPDATA\GRID Worker\grid-desktop.exe").Path
} else {
    (Resolve-Path "apps/desktop/target/$Profile/grid-desktop.exe").Path
}
if (Get-Process -Name grid-desktop -ErrorAction SilentlyContinue) {
    throw "Close GRID Worker before the smoke test."
}
$process = Start-Process -FilePath $binary -PassThru -WindowStyle Hidden
try {
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    $loaded = $false
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, "System usage")
    while ([DateTime]::UtcNow -lt $deadline) {
        Start-Sleep -Milliseconds 500
        $process.Refresh()
        if ($process.HasExited) { throw "GRID exited before rendering." }
        if ($process.MainWindowHandle -eq 0) { continue }
        $window = [Windows.Automation.AutomationElement]::FromHandle($process.MainWindowHandle)
        $wizard = $window.FindFirst([Windows.Automation.TreeScope]::Descendants, [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, "Close setup"))
        if ($wizard) {
            $wizard.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
            Write-Output "First-launch setup opened with no automatic participation."
            continue
        }
        if ($window.FindFirst([Windows.Automation.TreeScope]::Descendants, $condition)) {
            $loaded = $true
            break
        }
    }
    if (!$loaded -or $process.MainWindowTitle -notlike "*Participation off*") {
        throw "Native overview did not load in the inactive state."
    }
    foreach ($view in @(
        @{Tab="Contribution";Heading="Battery settings"},
        @{Tab="Runtimes";Heading="Runtime capabilities"},
        @{Tab="Connection";Heading="Worker enrollment"},
        @{Tab="Activity";Heading="Execution log"},
        @{Tab="Overview";Heading="System usage"}
    )) {
        $name = [Windows.Automation.AutomationElement]::NameProperty
        $scope = [Windows.Automation.TreeScope]::Descendants
        $tab = $window.FindFirst($scope, [Windows.Automation.PropertyCondition]::new($name, $view.Tab))
        if (!$tab) { throw "Missing navigation control $($view.Tab)" }
        $tab.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke()
        $condition = [Windows.Automation.PropertyCondition]::new($name, $view.Heading)
        $deadline = [DateTime]::UtcNow.AddSeconds(8)
        do {
            Start-Sleep -Milliseconds 150
            $heading = $window.FindFirst($scope, $condition)
        } while (!$heading -and [DateTime]::UtcNow -lt $deadline)
        if (!$heading) { throw "Could not open $($view.Tab)." }
    }
    if (Get-CimInstance Win32_Process -Filter "ParentProcessId = $($process.Id) AND Name = 'grid-worker.exe'") {
        throw "Unexpected automatic worker launch."
    }
    Write-Output "All native views loaded without starting the worker."
} finally {
    if (!$process.HasExited) {
        [void]$process.CloseMainWindow()
        if (!$process.WaitForExit(10000)) { throw "Native app did not exit after close." }
    }
}
