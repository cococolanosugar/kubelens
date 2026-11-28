# Optional CI step: materialize a real Windows Authenticode cert from repository
# secrets instead of minting a self-signed one.
#
# Secrets:
#   WINDOWS_CODESIGN_PFX_BASE64  — base64 of the .pfx bytes
#   WINDOWS_CODESIGN_PASSWORD    — PFX password (also written to password.txt)
#
# When both secrets are missing, this script is a no-op and build-signed.ps1
# falls back to tools/new-signing-cert.ps1. If only one is set, fail loudly so
# CI does not silently ship a self-signed installer.
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
Set-Location $repo

$hasPfx = [bool]$env:WINDOWS_CODESIGN_PFX_BASE64
$hasPassword = [bool]$env:WINDOWS_CODESIGN_PASSWORD
if (-not $hasPfx -and -not $hasPassword) {
    Write-Host 'WINDOWS_CODESIGN_PFX_BASE64 / WINDOWS_CODESIGN_PASSWORD not set; self-signed cert will be used'
    return
}
if ($hasPfx -xor $hasPassword) {
    throw 'set both WINDOWS_CODESIGN_PFX_BASE64 and WINDOWS_CODESIGN_PASSWORD, or neither (partial config refuses to fall back to self-signed)'
}

$signing = Join-Path $repo 'build\signing'
New-Item -ItemType Directory -Force -Path $signing | Out-Null
$pfx = Join-Path $signing 'kubelens-codesign.pfx'
$cer = Join-Path $signing 'kubelens-codesign.cer'
$pwFile = Join-Path $signing 'password.txt'
$thumbFile = Join-Path $signing 'thumbprint.txt'

$bytes = [Convert]::FromBase64String($env:WINDOWS_CODESIGN_PFX_BASE64)
[System.IO.File]::WriteAllBytes($pfx, $bytes)
Set-Content -Path $pwFile -Value $env:WINDOWS_CODESIGN_PASSWORD -NoNewline -Encoding ascii

$secure = ConvertTo-SecureString -String $env:WINDOWS_CODESIGN_PASSWORD -AsPlainText -Force
$cert = Get-PfxData -FilePath $pfx -Password $secure
$leaf = $cert.EndEntityCertificates | Select-Object -First 1
if (-not $leaf) { throw 'PFX has no end-entity certificate' }
Set-Content -Path $thumbFile -Value $leaf.Thumbprint -NoNewline -Encoding ascii
Export-Certificate -Cert $leaf -FilePath $cer | Out-Null
Write-Host "wrote publisher PFX to $pfx (thumbprint $($leaf.Thumbprint))"
