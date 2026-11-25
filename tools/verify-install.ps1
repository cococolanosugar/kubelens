# Verifies the Windows installer end to end, honestly: build the package, install
# it silently into a directory of its own, check what it put there, ask that copy
# the questions only an installed copy can answer, uninstall it, and check that
# nothing is left behind.
#
# It refuses to run when this user already has Kubelens installed: the installer
# writes one uninstall entry per user, and uninstalling the check would take the
# real installation's entry with it.
#
#   powershell -File tools\verify-install.ps1            # build, install, check, remove
#   powershell -File tools\verify-install.ps1 -SkipBuild # check the build that is there
#
# The installed copy answers through KUBELENS_SELFTEST (a windowed build has
# nowhere to print), which runs one check and exits: "ghostty" loads the
# libghostty-vt beside the executable, "exec" runs a program in a container of
# the test fixture (kubelens-test/talker).

[CmdletBinding()]
param(
    [string]$Dir = (Join-Path $env:TEMP 'kubelens-install-check'),
    [switch]$SkipBuild
)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$appId = 'com.example.kubelens'
$uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$appId"
$shortcut = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Kubelens.lnk'

$results = [System.Collections.Generic.List[object]]::new()
function Check([string]$name, [bool]$ok, [string]$detail = '') {
    $results.Add([pscustomobject]@{ Name = $name; Ok = $ok; Detail = $detail })
    $mark = if ($ok) { 'ok  ' } else { 'FAIL' }
    Write-Host ("{0} {1} {2}" -f $mark, $name, $detail)
}

if (Test-Path $uninstallKey) {
    throw "this user already has Kubelens installed ($uninstallKey): remove it first, so uninstalling the check cannot take its entry with it"
}

# 1. Build the package.
if (-not $SkipBuild) {
    Write-Host 'building...'
    Push-Location $repo
    try {
        & mise exec -- go tool mygo build
        if ($LASTEXITCODE -ne 0) { throw "the build failed with exit code $LASTEXITCODE" }
    } finally {
        Pop-Location
    }
}
$setup = Get-ChildItem (Join-Path $repo 'build\windows-amd64') -Filter 'kubelens-setup-*-amd64.exe' |
    Sort-Object LastWriteTime | Select-Object -Last 1
if (-not $setup) { throw 'no installer: build\windows-amd64 has no kubelens-setup-*-amd64.exe' }
Check 'installer exists' $true "$($setup.Name) $([math]::Round($setup.Length/1MB,1)) MB"

# 2. Install it silently into a directory of its own. /D must be last and unquoted.
if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir }
Write-Host "installing into $Dir ..."
$install = Start-Process -FilePath $setup.FullName -ArgumentList '/S', "/D=$Dir" -Wait -PassThru
Check 'installer ran' ($install.ExitCode -eq 0) "exit code $($install.ExitCode)"

$exe = Join-Path $Dir 'Kubelens.exe'
$dll = Join-Path $Dir 'ghostty-vt.dll'
Check 'Kubelens.exe installed' (Test-Path $exe) $exe
Check 'ghostty-vt.dll installed' (Test-Path $dll)
$uninstaller = Join-Path $Dir 'Uninstall.exe'
Check 'Uninstall.exe installed' (Test-Path $uninstaller)
Check 'uninstall entry written' (Test-Path $uninstallKey) $uninstallKey
Check 'start menu shortcut written' (Test-Path $shortcut) $shortcut

# 3. Ask the installed copy what only it can answer. The answer goes to a file:
# a windowed build has no console to print to.
function SelfTest([string]$mode) {
    $out = Join-Path $env:TEMP "kubelens-selftest-$mode.txt"
    Remove-Item $out -ErrorAction SilentlyContinue
    $env:KUBELENS_SELFTEST = $mode
    $env:KUBELENS_SELFTEST_OUT = $out
    try {
        $p = Start-Process -FilePath $exe -Wait -PassThru -WorkingDirectory $Dir
        $answer = if (Test-Path $out) { (Get-Content -Raw $out).Trim() } else { '' }
        return [pscustomobject]@{ Code = $p.ExitCode; Answer = $answer }
    } finally {
        Remove-Item Env:KUBELENS_SELFTEST, Env:KUBELENS_SELFTEST_OUT -ErrorAction SilentlyContinue
    }
}

$ghostty = SelfTest 'ghostty'
Check 'installed copy loads its terminal library' ($ghostty.Code -eq 0 -and $ghostty.Answer -like 'ok*') $ghostty.Answer
$exec = SelfTest 'exec'
Check 'installed copy runs a program in a container' ($exec.Code -eq 0 -and $exec.Answer -like 'ok*') $exec.Answer

# 4. Uninstall, and check that nothing is left. The uninstaller copies itself to
# a temporary directory and returns before it has removed the last file.
Write-Host 'uninstalling...'
$removal = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
Check 'uninstaller ran' ($removal.ExitCode -eq 0) "exit code $($removal.ExitCode)"
$deadline = (Get-Date).AddSeconds(30)
while ((Test-Path $uninstallKey) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
Check 'uninstall entry removed' (-not (Test-Path $uninstallKey))
Check 'start menu shortcut removed' (-not (Test-Path $shortcut))
$deadline = (Get-Date).AddSeconds(30)
while ((Test-Path $exe) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
Check 'executable removed' (-not (Test-Path $exe))
Check 'dll removed' (-not (Test-Path $dll))
if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir }
Check 'install directory gone' (-not (Test-Path $Dir))

# 5. Say what held and what did not.
$failed = @($results | Where-Object { -not $_.Ok })
Write-Host ''
Write-Host ("{0} checks, {1} failed" -f $results.Count, $failed.Count)
if ($failed.Count -gt 0) {
    $failed | ForEach-Object { Write-Host ("FAILED: {0} {1}" -f $_.Name, $_.Detail) }
    exit 1
}
Write-Host 'the installer installs what it says, runs, and uninstalls cleanly'
exit 0
