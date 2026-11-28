# Optional CI step: materialize a real Windows Authenticode cert from repository
# secrets instead of minting a self-signed one.
#
# Secrets:
#   WINDOWS_CODESIGN_PFX_BASE64  — base64 of the .pfx bytes
#   WINDOWS_CODESIGN_PASSWORD    — PFX password (also written to password.txt)
#
# When either secret is missing, this script is a no-op and build-signed.ps1
# falls back to tools/new-signing-cert.ps1.
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
Set-Location $repo

if (-not $env:WINDOWS_CODESIGN_PFX_BASE64 -or -not $env:WINDOWS_CODESIGN_PASSWORD) {
    Write-Host 'WINDOWS_CODESIGN_PFX_BASE64 / WINDOWS_CODESIGN_PASSWORD not both set; self-signed cert will be used'
    return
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
