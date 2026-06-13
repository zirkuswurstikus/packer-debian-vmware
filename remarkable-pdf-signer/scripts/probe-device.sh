#!/bin/sh
# probe-device.sh - gather reMarkable Paper Pro display/input facts so the
# framebuffer and touch backends in rmsign can be calibrated to this device.
#
# Run ON the device (developer mode, root SSH):
#   scp scripts/probe-device.sh root@10.11.99.1:/tmp/
#   ssh root@10.11.99.1 'sh /tmp/probe-device.sh' > probe-output.txt
#
# Then share probe-output.txt so the constants in internal/fbui can be locked
# down for your firmware.

echo "===== rmsign device probe ====="
echo "date: $(date -u 2>/dev/null)"

echo
echo "----- OS / firmware -----"
cat /etc/os-release 2>/dev/null
cat /usr/share/remarkable/update.conf 2>/dev/null
echo "uname: $(uname -a)"
echo "model: $(cat /sys/devices/soc0/machine 2>/dev/null)"

echo
echo "----- framebuffer devices -----"
ls -l /dev/fb* 2>/dev/null || echo "no /dev/fb*"
for fb in /sys/class/graphics/fb*; do
    [ -e "$fb" ] || continue
    n=$(basename "$fb")
    echo "[$n]"
    echo "  name:           $(cat $fb/name 2>/dev/null)"
    echo "  virtual_size:   $(cat $fb/virtual_size 2>/dev/null)"
    echo "  bits_per_pixel: $(cat $fb/bits_per_pixel 2>/dev/null)"
    echo "  stride:         $(cat $fb/stride 2>/dev/null)"
done

echo
echo "----- DRM / KMS (newer color stack may use this) -----"
ls -l /dev/dri/ 2>/dev/null || echo "no /dev/dri"
for c in /sys/class/drm/card*/device/driver; do
    [ -e "$c" ] && echo "$c -> $(readlink -f $c 2>/dev/null)"
done

echo
echo "----- input devices -----"
for ev in /dev/input/event*; do
    [ -e "$ev" ] || continue
    node=$(basename "$ev")
    name=$(cat /sys/class/input/$node/device/name 2>/dev/null)
    echo "$ev: $name"
done
echo
echo "[/proc/bus/input/devices]"
cat /proc/bus/input/devices 2>/dev/null

echo
echo "----- evtest (if present; lists ABS axis ranges) -----"
if command -v evtest >/dev/null 2>&1; then
    echo "evtest available - run 'evtest /dev/input/eventX' interactively to see axis min/max"
else
    echo "evtest not installed"
fi

echo
echo "----- display-related processes / services -----"
ps aux 2>/dev/null | grep -iE 'xochitl|epdc|display' | grep -v grep

echo
echo "===== end probe ====="
