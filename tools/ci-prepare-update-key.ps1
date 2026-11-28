# Materialize mygo update signing material for CI from MYGO_UPDATER_PRIVATE_KEY,
# or strip updates.privateKey from mygo.json when neither the secret nor a local
# key file is present (so `mygo build` still succeeds without signed updates).
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
if (-not $here) { $here = Split-Path -Parent (Resolve-Path -LiteralPath $PSCommandPath).Path }
$repo = Split-Path -Parent $here
Set-Location $repo

$signing = Join-Path $repo 'build\signing'
New-Item -ItemType Directory -Force -Path $signing | Out-Null
$key = Join-Path $signing 'mygo-update.key'

if ($env:MYGO_UPDATER_PRIVATE_KEY) {
    # Exact secret contents as UTF-8 without BOM (matches typical text key files).
    $utf8 = New-Object System.Text.UTF8Encoding $false
    [System.IO.File]::WriteAllText($key, $env:MYGO_UPDATER_PRIVATE_KEY, $utf8)
    Write-Host "wrote $key from MYGO_UPDATER_PRIVATE_KEY"
    return
}

if (Test-Path $key) {
    Write-Host "using existing $key"
    return
}

Write-Host 'MYGO_UPDATER_PRIVATE_KEY secret not set; building without signed update archive'
$cfg = Get-Content (Join-Path $repo 'mygo.json') -Raw | ConvertFrom-Json
if ($cfg.updates -and $cfg.updates.PSObject.Properties['privateKey']) {
    $cfg.updates.PSObject.Properties.Remove('privateKey')
    $cfg | ConvertTo-Json -Depth 10 | Set-Content (Join-Path $repo 'mygo.json') -Encoding UTF8
}
