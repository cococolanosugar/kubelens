# Builds the Windows app the way it is handed to people: signed, with the update
# feed and the update signing key, then checks that what came out really is
# signed by the certificate this repository signs with.
#
#   powershell -File tools\build-signed.ps1                 # build, install, verify
#   powershell -File tools\build-signed.ps1 -SkipInstaller  # app and archive only
#
# Two environment variables matter, and both come from this script so a build is
# one command:
#
#   MYGO_WINDOWS_CERTIFICATE_PASSWORD  the .pfx password (build\signing\password.txt)
#   PATH                                the App Certification Kit's signtool
#
# The update key is read from updates.privateKey in mygo.json, which points at
# build\signing\mygo-update.key: apps only accept updates signed with its pair,
# so a build made without it is a build nobody can update to.

[CmdletBinding()]
param(
    [switch]$SkipInstaller,
    [switch]$SkipVerify
)

$ErrorActionPreference = 'Stop'
# The script lives in tools/, so the repository is one level above it; both
# spellings of the script's own path are resolved, as -File makes it relative.
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
$out = Join-Path $repo 'build\windows-amd64'
$authority = 'C:\Program Files (x86)\Windows Kits\10\App Certification Kit'

Push-Location $repo
try {
    & (Join-Path $PSScriptRoot 'new-signing-cert.ps1') | Out-Host

    $passwordFile = Join-Path $repo 'build\signing\password.txt'
    if (-not (Test-Path $passwordFile)) {
        throw "no password at ${passwordFile}: run tools\new-signing-cert.ps1 first"
    }
    $env:MYGO_WINDOWS_CERTIFICATE_PASSWORD = (Get-Content $passwordFile -Raw).Trim()

    # mygo finds signtool.exe on PATH. The Windows SDK installs it under
    # Windows Kits\10\bin, which this machine does not have; the App
    # Certification Kit ships the same tool, and signing needs nothing else.
    if (Test-Path (Join-Path $authority 'signtool.exe')) {
        $env:PATH = "$authority;$env:PATH"
    } else {
        Write-Warning "no signtool.exe at ${authority}: the build will fail unless signtool is on PATH"
    }

    $buildArgs = @('exec', '--', 'go', 'tool', 'mygo', 'build')
    if ($SkipInstaller) { $buildArgs += '-skip-installer' }
    Write-Host ("building: mise " + ($buildArgs -join ' '))
    & mise $buildArgs
    if ($LASTEXITCODE -ne 0) {
        throw "mygo build failed with exit code $LASTEXITCODE"
    }

    if ($SkipVerify) { return }

    $thumbFile = Join-Path $repo 'build\signing\thumbprint.txt'
    if (-not (Test-Path $thumbFile)) { throw "no ${thumbFile}: run tools\new-signing-cert.ps1" }
    $want = (Get-Content $thumbFile -Raw).Trim()
    $signed = Get-ChildItem $out -File | Where-Object {
        $_.Extension -eq '.exe' -and $_.Name -notlike 'Uninstall*'
    }
    if (-not $signed) { throw "no signed artifacts in $out" }

    $bad = 0
    foreach ($file in $signed) {
        $sig = Get-AuthenticodeSignature $file.FullName
        $thumb = if ($sig.SignerCertificate) { $sig.SignerCertificate.Thumbprint } else { '' }
        $ok = $thumb -eq $want
        $mark = if ($ok) { 'ok  ' } else { 'FAIL' }
        $trust = if ($sig.Status -eq 'Valid') { 'Valid' } else { "$($sig.Status) (self-signed certificate: import its .cer to trust it)" }
        Write-Host ("{0} {1}  {2}  {3}" -f $mark, $file.Name, $trust, $thumb)
        if (-not $ok) { $bad++ }
    }
    if ($bad -gt 0) {
        throw "$bad artifact(s) not signed with $want"
    }
    Write-Host "all artifacts signed with $want"
} finally {
    Pop-Location
}
