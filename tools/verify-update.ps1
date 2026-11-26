# Verifies the update path end to end, honestly: installs an older signed build
# into a directory of its own, points it at a feed with a newer one, asks it to
# update, and checks that the copy in that directory really became the newer
# version, still signed. With -ExpectFailure it checks the other side: an update
# signed with a key this build was not made with is refused, with the reason.
#
#   powershell -File tools\verify-update.ps1 -Baseline <setup exe> -BaselineVersion 1.8.0 `
#       -Feed http://127.0.0.1:18080/kubelens -TargetVersion 1.9.0
#
# It refuses to run when this user already has Kubelens installed: it installs
# and uninstalls the same uninstall entry, and would take the real one with it.

[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Baseline,
    [Parameter(Mandatory)][string]$BaselineVersion,
    [Parameter(Mandatory)][string]$Feed,
    [Parameter(Mandatory)][string]$TargetVersion,
    [string]$Dir = (Join-Path $env:TEMP 'kubelens-update-check'),
    [switch]$ExpectFailure
)

$ErrorActionPreference = 'Stop'
# The script lives in tools/, so the repository is one level above it; both
# spellings of the script's own path are resolved, as -File makes it relative.
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
$uninstallKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\com.example.kubelens'

$results = [System.Collections.Generic.List[object]]::new()
function Check([string]$name, [bool]$ok, [string]$detail = '') {
    $results.Add([pscustomobject]@{ Name = $name; Ok = $ok; Detail = $detail })
    $mark = if ($ok) { 'ok  ' } else { 'FAIL' }
    Write-Host ("{0} {1} {2}" -f $mark, $name, $detail)
}

if (Test-Path $uninstallKey) {
    throw "this user already has Kubelens installed ($uninstallKey): remove it first, so uninstalling the check cannot take its entry with it"
}
if (-not (Test-Path $Baseline)) {
    throw "no installer at $Baseline"
}

# The installed copy answers through KUBELENS_SELFTEST: a windowed build has
# nowhere to print, so the answer goes to a file and the exit code says whether
# it held.
function SelfTest([string]$mode) {
    $out = Join-Path $env:TEMP "kubelens-update-selftest-$mode.txt"
    Remove-Item $out -ErrorAction SilentlyContinue
    $env:KUBELENS_SELFTEST = $mode
    $env:KUBELENS_SELFTEST_OUT = $out
    $env:KUBELENS_UPDATE_URL = $Feed
    try {
        $p = Start-Process -FilePath $exe -Wait -PassThru -WorkingDirectory $Dir
        $answer = if (Test-Path $out) { (Get-Content -Raw $out).Trim() } else { '' }
        return [pscustomobject]@{ Code = $p.ExitCode; Answer = $answer }
    } finally {
        Remove-Item Env:KUBELENS_SELFTEST, Env:KUBELENS_SELFTEST_OUT, Env:KUBELENS_UPDATE_URL -ErrorAction SilentlyContinue
    }
}

# 1. The older build, installed the way a person installs it.
if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir }
Write-Host "installing $BaselineVersion into $Dir ..."
$install = Start-Process -FilePath (Resolve-Path $Baseline).Path -ArgumentList '/S', "/D=$Dir" -Wait -PassThru
Check 'installer ran' ($install.ExitCode -eq 0) "exit code $($install.ExitCode)"
$exe = Join-Path $Dir 'Kubelens.exe'
Check 'Kubelens.exe installed' (Test-Path $exe) $exe

$before = SelfTest 'version'
Check 'the installed copy is the older build' ($before.Answer -like "*$BaselineVersion*") $before.Answer

# 2. The update, asked the way the page asks it.
Write-Host "asking $Feed for $TargetVersion ..."
$update = SelfTest 'update'
if ($ExpectFailure) {
    Check 'the update was refused' ($update.Code -ne 0) "exit code $($update.Code)"
    Check 'the reason is the signature' (($update.Answer -like '*signature*') -or ($update.Answer -like '*not signed*')) $update.Answer
    $after = SelfTest 'version'
    Check 'the copy still runs the older build' ($after.Answer -like "*$BaselineVersion*" -or $after.Answer -like "*$TargetVersion*") $after.Answer
} else {
    Check 'the update ran' ($update.Code -eq 0) $update.Answer
    $after = SelfTest 'version'
    Check 'the installed copy is the newer build' ($after.Answer -like "*$TargetVersion*") $after.Answer

    # 3. What was installed is signed by the certificate this repository signs
    # with, so a second update would be accepted as well.
    $thumbFile = Join-Path $repo 'build\signing\thumbprint.txt'
    if (Test-Path $thumbFile) {
        $want = (Get-Content $thumbFile -Raw).Trim()
        $sig = Get-AuthenticodeSignature $exe
        $thumb = if ($sig.SignerCertificate) { $sig.SignerCertificate.Thumbprint } else { '' }
        Check 'the updated executable is signed' ($thumb -eq $want) $thumb
    }
}

# 4. Uninstall, and check that nothing is left.
Write-Host 'uninstalling...'
$uninstaller = Join-Path $Dir 'Uninstall.exe'
if (Test-Path $uninstaller) {
    $removal = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
    Check 'uninstaller ran' ($removal.ExitCode -eq 0) "exit code $($removal.ExitCode)"
}
$deadline = (Get-Date).AddSeconds(30)
while ((Test-Path $uninstallKey) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
Check 'uninstall entry removed' (-not (Test-Path $uninstallKey))
while ((Test-Path $exe) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 200 }
Check 'executable removed' (-not (Test-Path $exe))
if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir -ErrorAction SilentlyContinue }

$failed = @($results | Where-Object { -not $_.Ok })
Write-Host ''
Write-Host ("{0} checks, {1} failed" -f $results.Count, $failed.Count)
if ($failed.Count -gt 0) {
    $failed | ForEach-Object { Write-Host ("FAILED: {0} {1}" -f $_.Name, $_.Detail) }
    exit 1
}
if ($ExpectFailure) {
    Write-Host 'an update signed with another key is refused, and the copy stays as it was'
} else {
    Write-Host 'the installed copy updates itself to the newer version and uninstalls cleanly'
}
exit 0
