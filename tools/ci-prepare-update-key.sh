#!/usr/bin/env bash
# Materialize mygo update signing material for CI from MYGO_UPDATER_PRIVATE_KEY,
# or strip updates.privateKey from mygo.json when neither the secret nor a local
# key file is present (so `mygo build` still succeeds without signed updates).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
mkdir -p build/signing
key="build/signing/mygo-update.key"

if [ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
  # Exact file contents (typically one base64 line). Avoid a trailing newline
  # change if the secret already ends with one: write bytes as given.
  printf '%s' "$MYGO_UPDATER_PRIVATE_KEY" >"$key"
  chmod 600 "$key"
  echo "wrote $key from MYGO_UPDATER_PRIVATE_KEY"
  exit 0
fi

if [ -f "$key" ]; then
  echo "using existing $key"
  exit 0
fi

echo "MYGO_UPDATER_PRIVATE_KEY secret not set; building without signed update archive"
tmp="$(mktemp)"
jq 'if .updates then del(.updates.privateKey) else . end' mygo.json >"$tmp"
mv "$tmp" mygo.json
