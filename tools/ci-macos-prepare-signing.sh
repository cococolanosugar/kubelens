#!/usr/bin/env bash
# Prepare (or clean up) a temporary keychain so `mygo build` can Developer-ID
# sign and notarize macOS artifacts via macos.signingIdentity / macos.notarize.
#
# Usage:
#   tools/ci-macos-prepare-signing.sh prepare   # before mygo build
#   tools/ci-macos-prepare-signing.sh cleanup   # after build (if: always())
#
# Secrets (all required together; all empty → ad-hoc build, exit 0):
#   APPLE_CERTIFICATE_BASE64, APPLE_CERTIFICATE_PASSWORD,
#   APPLE_API_KEY, APPLE_API_KEY_ID, APPLE_API_ISSUER, APPLE_TEAM_ID
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

state_dir="$root/build/signing"
state_file="$state_dir/macos-ci-keychain.env"
profile_name="kubelens-ci"
need=(APPLE_CERTIFICATE_BASE64 APPLE_CERTIFICATE_PASSWORD APPLE_API_KEY APPLE_API_KEY_ID APPLE_API_ISSUER APPLE_TEAM_ID)

apple_secrets_state() {
  local set_n=0 unset_n=0
  for v in "${need[@]}"; do
    if [ -n "${!v:-}" ]; then
      set_n=$((set_n + 1))
    else
      unset_n=$((unset_n + 1))
    fi
  done
  if [ "$set_n" -eq 0 ]; then
    echo none
  elif [ "$unset_n" -eq 0 ]; then
    echo all
  else
    echo partial
  fi
}

cmd_prepare() {
  case "$(apple_secrets_state)" in
    none)
      echo "Apple signing secrets unset; mygo build will use ad-hoc signing (no notarize)"
      exit 0
      ;;
    partial)
      echo "Apple signing secrets are partially set; set all of: ${need[*]}" >&2
      exit 1
      ;;
  esac

  mkdir -p "$state_dir"
  local keychain="$state_dir/kubelens-ci.keychain-db"
  local keychain_password
  keychain_password="$(openssl rand -base64 24)"
  local cert_path api_key_path
  cert_path="$(mktemp "${TMPDIR:-/tmp}/kubelens-dev-id.XXXXXX.p12")"
  api_key_path="$(mktemp "${TMPDIR:-/tmp}/AuthKey_XXXXXX.p8")"

  printf '%s' "$APPLE_CERTIFICATE_BASE64" | base64 --decode >"$cert_path"
  printf '%s' "$APPLE_API_KEY" >"$api_key_path"

  # Replace any previous CI keychain from a crashed run.
  security delete-keychain "$keychain" 2>/dev/null || true
  security create-keychain -p "$keychain_password" "$keychain"
  security set-keychain-settings -lut 21600 "$keychain"
  security unlock-keychain -p "$keychain_password" "$keychain"
  security import "$cert_path" -P "$APPLE_CERTIFICATE_PASSWORD" -A -t cert -f pkcs12 -k "$keychain"
  security list-keychain -d user -s "$keychain" $(security list-keychain -d user | sed 's/"//g')
  security set-key-partition-list -S apple-tool:,apple: -s -k "$keychain_password" "$keychain"

  local identity
  identity="$(security find-identity -v -p codesigning "$keychain" | awk -F'"' '/Developer ID Application/ {print $2; exit}')"
  if [ -z "$identity" ]; then
    echo "no Developer ID Application identity in imported certificate" >&2
    security delete-keychain "$keychain" 2>/dev/null || true
    rm -f "$cert_path" "$api_key_path"
    exit 1
  fi
  echo "Developer ID identity: $identity (team $APPLE_TEAM_ID)"

  # mygo notarize uses --keychain-profile (see mygo dmg.go submitNotary).
  xcrun notarytool store-credentials "$profile_name" \
    --key "$api_key_path" \
    --key-id "$APPLE_API_KEY_ID" \
    --issuer "$APPLE_API_ISSUER" \
    --keychain "$keychain"

  rm -f "$cert_path" "$api_key_path"

  # Inject signing + notarize into the workspace mygo.json for this job only.
  local tmp
  tmp="$(mktemp)"
  jq \
    --arg id "$identity" \
    --arg profile "$profile_name" \
    --arg keychain "$keychain" \
    '
      .macos = (.macos // {}) |
      .macos.signingIdentity = $id |
      .macos.notarize = {keychainProfile: $profile, keychain: $keychain}
    ' mygo.json >"$tmp"
  mv "$tmp" mygo.json

  cat >"$state_file" <<EOF
KEYCHAIN=$keychain
KEYCHAIN_PASSWORD=$keychain_password
EOF
  echo "prepared macOS signing; mygo build will sign+notarize before packaging .dmg"
}

cmd_cleanup() {
  if [ ! -f "$state_file" ]; then
    echo "no macOS CI keychain state; nothing to clean"
    exit 0
  fi
  # shellcheck disable=SC1090
  source "$state_file"
  if [ -n "${KEYCHAIN:-}" ]; then
    security delete-keychain "$KEYCHAIN" 2>/dev/null || true
    echo "deleted keychain $KEYCHAIN"
  fi
  rm -f "$state_file"
}

case "${1:-}" in
  prepare) cmd_prepare ;;
  cleanup) cmd_cleanup ;;
  *)
    echo "usage: $0 prepare|cleanup" >&2
    exit 2
    ;;
esac
