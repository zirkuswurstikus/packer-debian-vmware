#!/usr/bin/env bash
# deploy.sh - build the static arm64 rmsign binary and install it on a
# developer-mode reMarkable Paper Pro over SSH.
#
#   RM_HOST=10.11.99.1 ./scripts/deploy.sh
#
# RM_HOST defaults to the USB-C address. Use the device's WLAN IP to deploy
# over wifi (run `rm-ssh-over-wlan on` on the device first).
set -euo pipefail

RM_HOST="${RM_HOST:-10.11.99.1}"
RM_USER="${RM_USER:-root}"
VERSION="$(git describe --tags --always 2>/dev/null || echo dev)"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$ROOT/build/rmsign-arm64"

echo ">> building static arm64 binary ($VERSION)"
mkdir -p "$ROOT/build"
( cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
    -o "$BIN" ./cmd/rmsign )

echo ">> copying to $RM_USER@$RM_HOST"
scp "$BIN" "$RM_USER@$RM_HOST:/tmp/rmsign"
scp "$ROOT/scripts/install-on-device.sh" "$RM_USER@$RM_HOST:/tmp/install-on-device.sh"
scp "$ROOT/config.example.json" "$RM_USER@$RM_HOST:/tmp/rmsign-config.example.json"

echo ">> running installer on device"
ssh "$RM_USER@$RM_HOST" 'sh /tmp/install-on-device.sh'

echo ">> done."
echo "   Next: import your certificate and edit the config on the device:"
echo "     scp your-cert.p12 $RM_USER@$RM_HOST:/home/root/.config/rmsign/cert.p12"
echo "     ssh $RM_USER@$RM_HOST vi /home/root/.config/rmsign/config.json"
