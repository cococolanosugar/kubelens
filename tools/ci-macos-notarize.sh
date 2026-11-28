#!/usr/bin/env bash
# Optional: codesign + notarize macOS artifacts when Apple secrets are present.
# No-op (exit 0) when secrets are missing so the soft-fail macOS job can still
# upload ad-hoc builds.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

need=(APPLE_CERTIFICATE_BASE64 APPLE_CERTIFICATE_PASSWORD APPLE_API_KEY APPLE_API_KEY_ID APPLE_API_ISSUER APPLE_TEAM_ID)
for v in "${need[@]}"; do
  if [ -z "${!v:-}" ]; then
    echo "Apple notarization secrets incomplete ($v unset); leaving ad-hoc / unsigned macOS artifacts"
    exit 0
  fi
done

keychain="kubelens-ci.keychain-db"
password="$(openssl rand -base64 24)"
cert_path="$(mktemp /tmp/kubelens-dev-id.XXXXXX.p12)"
api_key_path="$(mktemp /tmp/AuthKey_XXXXXX.p8)"
cleanup() {
  rm -f "$cert_path" "$api_key_path"
  security delete-keychain "$keychain" 2>/dev/null || true
}
trap cleanup EXIT

printf '%s' "$APPLE_CERTIFICATE_BASE64" | base64 --decode >"$cert_path"
printf '%s' "$APPLE_API_KEY" >"$api_key_path"

security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$password" "$keychain"
security import "$cert_path" -P "$APPLE_CERTIFICATE_PASSWORD" -A -t cert -f pkcs12 -k "$keychain"
security list-keychain -d user -s "$keychain" $(security list-keychain -d user | sed 's/"//g')
security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$keychain"

# Prefer Developer ID Application identity from the imported keychain.
identity="$(security find-identity -v -p codesigning "$keychain" | awk -F'"' '/Developer ID Application/ {print $2; exit}')"
if [ -z "$identity" ]; then
  echo "no Developer ID Application identity in imported certificate" >&2
  exit 1
fi
echo "codesigning as: $identity"

mkdir -p dist/macos
# Sign .app bundles if present, then any .dmg/.zip we will upload.
while IFS= read -r -d '' app; do
  codesign --force --options runtime --timestamp --sign "$identity" "$app"
done < <(find build -type d -name '*.app' -print0)

while IFS= read -r -d '' dmg; do
  codesign --force --timestamp --sign "$identity" "$dmg" || true
  xcrun notarytool submit "$dmg" \
    --key "$api_key_path" \
    --key-id "$APPLE_API_KEY_ID" \
    --issuer "$APPLE_API_ISSUER" \
    --wait
  xcrun stapler staple "$dmg" || true
done < <(find dist/macos build -maxdepth 3 -type f -name '*.dmg' -print0)

echo "notarization finished"
