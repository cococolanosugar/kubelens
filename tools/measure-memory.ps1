# Measures the window's working set the same way every time: the same build, the
# same starting settings (a copy of the person's config, so the window opens on
# the context it last showed and connects), a visible window, a sample taken at
# the same moment, and three runs.
#
# The working set follows the GPU back buffer and therefore the display: the same
# code measures differently at another resolution or scale. So the environment is
# printed with the numbers, and two measurements are only comparable when it is
# the same.
#
# The Go heap is the part the code owns, and it has a budget of its own (DESIGN
# §10): measure it with
#
#	KUBELENS_CLUSTER=1 KUBELENS_MEMORY=1 mise exec -- go test ./internal/app -run TestMemoryBreakdown -v
#
#   powershell -File tools\measure-memory.ps1
#   powershell -File tools\measure-memory.ps1 -Runs 5 -Seconds 20

[CmdletBinding()]
param(
    [int]$Runs = 3,
    [int]$Seconds = 15,
    [string]$Exe = ''
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
if (-not $Exe) { $Exe = Join-Path $repo 'build\windows-amd64\Kubelens.exe' }
if (-not (Test-Path $Exe)) {
    throw "no built app at $Exe`: run mise exec -- go tool mygo build"
}

Add-Type -AssemblyName System.Windows.Forms
$screen = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$logPixels = (Get-ItemProperty 'HKCU:\Control Panel\Desktop' -Name LogPixels -ErrorAction SilentlyContinue).LogPixels
$gpu = (Get-CimInstance Win32_VideoController | Select-Object -First 1).Name
Write-Host ("display {0}x{1}, LogPixels {2}, GPU {3}" -f $screen.Width, $screen.Height, $logPixels, $gpu)

# The person's settings, copied: the window opens on the context it last showed,
# which a fresh config would not, and the original is never written.
$source = Join-Path $env:APPDATA 'Kubelens\config.json'
$sets = @()
foreach ($run in 1..$Runs) {
    $dir = Join-Path $env:TEMP ("kubelens-memory-" + [guid]::NewGuid().ToString('N').Substring(0, 8))
    New-Item -ItemType Directory -Path $dir | Out-Null
    $config = Join-Path $dir 'config.json'
    if (Test-Path $source) {
        Copy-Item $source $config
    } else {
        '{"version":1,"onboarded":true}' | Set-Content -Path $config
    }
    $env:KUBELENS_CONFIG = $config
    Remove-Item Env:KUBELENS_SELFTEST -ErrorAction SilentlyContinue
    $process = Start-Process $Exe -PassThru
    Start-Sleep -Seconds $Seconds
    $process.Refresh()
    if ($process.HasExited) {
        Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
        throw ("run {0}: the window exited early, code {1}" -f $run, $process.ExitCode)
    }
    $set = $process.WorkingSet64
    $private = $process.PrivateMemorySize64
    Stop-Process -Id $process.Id -Force
    $process.WaitForExit()
    Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
    $sets += $set
    Write-Host ("run {0}: working set {1:N1} MB, private {2:N1} MB, at {3}s" -f $run, ($set / 1MB), ($private / 1MB), $Seconds)
}
Remove-Item Env:KUBELENS_CONFIG -ErrorAction SilentlyContinue
$sorted = @($sets | Sort-Object)
$median = $sorted[[int][math]::Floor($sorted.Count / 2)]
Write-Host ("working set: min {0:N1} MB, median {1:N1} MB, max {2:N1} MB over {3} runs" -f ($sorted[0] / 1MB), ($median / 1MB), ($sorted[-1] / 1MB), $Runs)
