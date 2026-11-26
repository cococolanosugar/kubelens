# Creates the self-signed code signing certificate the Windows builds are signed
# with, unless it is there already: every release must be signed with the same
# certificate, or Windows treats each one as a different publisher, and an update
# that changes publisher is a scare rather than an upgrade.
#
# The files go to build\signing (build\ is not in the repository):
#
#   kubelens-codesign.pfx   the certificate and its private key, which
#                           MYGO_WINDOWS_CERTIFICATE_PASSWORD unlocks
#   kubelens-codesign.cer   the certificate alone: what a colleague imports
#                           into Trusted Root Certification Authorities to stop
#                           Windows calling the publisher unknown
#   password.txt            the password of the .pfx, for this machine's builds
#
# This certificate is for building and for the handful of people who install
# Kubelens on purpose. It is not a substitute for a purchased certificate: it
# carries no reputation, so SmartScreen may still warn until a version has been
# seen for a while, and anyone else's Windows must import the .cer first.
#
#   powershell -File tools\new-signing-cert.ps1             # create, or report
#   powershell -File tools\new-signing-cert.ps1 -Force      # replace it

[CmdletBinding()]
param(
    [string]$OutDir = '',
    [string]$Subject = 'CN=Kubelens Dev, O=Kubelens',
    [int]$Years = 3,
    [switch]$Force
)

$ErrorActionPreference = 'Stop'

# $PSScriptRoot is empty inside a param default when the script runs as -File,
# so the repository is found once the body runs.
# The script lives in tools/, so the repository is one level above it; both
# spellings of the script's own path are resolved, as -File makes it relative.
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
if (-not $OutDir) {
    $OutDir = Join-Path $repo 'build\signing'
}

$pfx = Join-Path $OutDir 'kubelens-codesign.pfx'
$cer = Join-Path $OutDir 'kubelens-codesign.cer'
$pwFile = Join-Path $OutDir 'password.txt'

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$thumbFile = Join-Path $OutDir 'thumbprint.txt'

if ((Test-Path $pfx) -and -not $Force) {
    # The thumbprint is read from the file written when the certificate was
    # made: opening the .pfx would ask for its password, and a build has no one
    # to answer.
    Write-Host "signing certificate: $pfx"
    if (Test-Path $thumbFile) {
        Write-Host "thumbprint: $(Get-Content $thumbFile -Raw)"
    } else {
        Write-Host "thumbprint: unknown (no thumbprint.txt); -Force makes a new certificate"
    }
    Write-Host "left as it is; -Force replaces it (and every later release is then a different publisher)"
    return
}

if ((Test-Path $pfx) -and $Force) {
    Get-ChildItem 'Cert:\CurrentUser\My' |
        Where-Object { $_.Subject -eq $Subject -and $_.HasPrivateKey } |
        Remove-Item -Force -ErrorAction SilentlyContinue
    Remove-Item $pfx, $cer, $pwFile -Force -ErrorAction SilentlyContinue
}

# A password nobody has to choose, written where this machine's builds read it.
# A certificate bought from an authority ships its own password, which belongs in
# a secret store rather than beside the certificate.
$alphabet = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'
$password = -join (1..28 | ForEach-Object { $alphabet[(Get-Random -Maximum $alphabet.Length)] })
$secure = ConvertTo-SecureString -String $password -AsPlainText -Force

$cert = New-SelfSignedCertificate `
    -Type CodeSigningCert `
    -Subject $Subject `
    -FriendlyName 'Kubelens code signing (self-signed)' `
    -KeyUsage DigitalSignature `
    -KeyExportPolicy Exportable `
    -KeySpec Signature `
    -KeyLength 3072 `
    -NotAfter (Get-Date).AddYears($Years) `
    -CertStoreLocation 'Cert:\CurrentUser\My'

Export-PfxCertificate -Cert $cert -FilePath $pfx -Password $secure | Out-Null
Export-Certificate -Cert $cert -FilePath $cer | Out-Null
Set-Content -Path $pwFile -Value $password -NoNewline
Set-Content -Path $thumbFile -Value $cert.Thumbprint -NoNewline

Write-Host "created:    $pfx"
Write-Host "public:     $cer"
Write-Host "password:   $pwFile"
Write-Host "thumbprint: $($cert.Thumbprint)"
Write-Host "subject:    $($cert.Subject)"
Write-Host "expires:    $($cert.NotAfter.ToString('yyyy-MM-dd'))"
