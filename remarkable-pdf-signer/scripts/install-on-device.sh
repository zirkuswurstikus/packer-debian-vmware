#!/bin/sh
# install-on-device.sh - place the rmsign binary and scaffolding on the
# reMarkable. Runs ON the device (invoked by deploy.sh). Idempotent.
#
# NOTE: the reMarkable rootfs is reset on OS updates. Re-run deploy.sh after
# each firmware update to reinstall.
set -e

BIN_DST=/home/root/.local/bin/rmsign
CFG_DIR=/home/root/.config/rmsign
INBOX=/home/root/rmsign-inbox
OUTBOX=/home/root/rmsign-signed

echo ">> installing binary to $BIN_DST"
mkdir -p "$(dirname "$BIN_DST")"
install -m 0755 /tmp/rmsign "$BIN_DST"

echo ">> creating directories"
mkdir -p "$CFG_DIR" "$INBOX" "$OUTBOX"
chmod 700 "$CFG_DIR"

if [ ! -f "$CFG_DIR/config.json" ]; then
    echo ">> writing starter config (edit it and set your password!)"
    cp /tmp/rmsign-config.example.json "$CFG_DIR/config.json"
    chmod 600 "$CFG_DIR/config.json"
else
    echo ">> keeping existing $CFG_DIR/config.json"
fi

echo ">> installing launcher service (systemd, manual start)"
cat > /etc/systemd/system/rmsign-ui.service <<EOF
[Unit]
Description=rmsign on-screen PDF signing UI
Conflicts=xochitl.service

[Service]
Type=simple
ExecStart=$BIN_DST ui
# rmsign stops/starts xochitl itself; restart it if the UI dies unexpectedly.
ExecStopPost=/bin/systemctl start xochitl
EOF
systemctl daemon-reload 2>/dev/null || true

echo
echo ">> installed."
echo "   Import your certificate:"
echo "     scp cert.p12 root@<device>:$CFG_DIR/cert.p12   (then: chmod 600 $CFG_DIR/cert.p12)"
echo "   Drop PDFs to sign into: $INBOX"
echo "   Launch the on-screen SIGN button with:"
echo "     systemctl start rmsign-ui        # takes over the screen until you tap QUIT"
echo "   Or sign from the command line:"
echo "     $BIN_DST sign $INBOX/yourfile.pdf"
