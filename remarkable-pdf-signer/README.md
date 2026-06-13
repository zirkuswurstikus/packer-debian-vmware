# rmsign — X.509 PDF signing for the reMarkable Paper Pro

Sign PDFs on a **reMarkable Paper Pro** with a pre-imported **X.509 / PKCS#12
certificate**, either from an **on-screen SIGN button** or the command line.
The signature is a real cryptographic **PKCS#7 / PAdES** signature (verifiable
in Adobe Acrobat and any compliant reader) plus an optional **visible stamp**.

`rmsign` is a single static `arm64` Go binary with **no runtime dependencies**,
which suits the locked-down device.

---

## How it works

| Part | What it does |
|------|--------------|
| **Signer core** | Loads your `.p12` (cert + private key + chain), embeds a PKCS#7 signature with SHA-256 and an optional visible appearance, using [`digitorus/pdfsign`](https://github.com/digitorus/pdfsign). |
| **On-screen UI** (`rmsign ui`) | Stops `xochitl`, draws a PDF list + big **SIGN** button to the EPDC framebuffer, reads **touch** via evdev, signs the selected file, restarts `xochitl`. |
| **CLI** (`rmsign sign` / `verify` / `ls`) | Scriptable signing and verification, also handy while calibrating. |

### Platform reality (read this first)

The Paper Pro ("ferrari", i.MX8-class, kernel `linux-imx-rm` 6.1.x) is newer and
more locked down than the rM1/rM2:

* **Developer mode → root SSH** is required and sufficient — that's what makes a
  device-side tool possible at all.
  ([reMarkable docs](https://support.remarkable.com/s/article/Developer-mode))
* There is **no plugin API for `xochitl`** and **no compositor**, so a button
  cannot float *over* the reMarkable note-taking UI. The achievable "dedicated
  button" is a **full-screen app**: it takes over the screen, shows the SIGN
  button, signs, and returns you to `xochitl`. (This is how community launchers
  work; Toltec/rmkit do **not** support the Paper Pro yet.)
* The color e-ink **display stack is only partially documented**. Screen
  geometry is read at runtime from sysfs, but the **EPDC refresh ioctl** and the
  **touch coordinate mapping** may need per-firmware **calibration** — see
  [Calibration](#calibration). The CLI signer works regardless.

> ⚠️ Developer mode and the rootfs reset on OS updates. Re-run `deploy.sh` after
> each firmware update.

---

## Quick start

### 1. Enable developer mode & SSH

On the device: **Settings → General → Software → Advanced → Developer Mode**.
Note the `root` password shown. Test: `ssh root@10.11.99.1` (USB-C).

### 2. Build & deploy

```sh
RM_HOST=10.11.99.1 make deploy     # builds static arm64, scp, installs
```

This installs `rmsign` to `/home/root/.local/bin/`, creates the inbox/outbox and
config dir, and adds a `rmsign-ui.service`.

### 3. Import your certificate

Create a PKCS#12 bundle (cert + private key + any chain) and copy it over:

```sh
# example: build a .p12 from PEM files
openssl pkcs12 -export -inkey key.pem -in cert.pem -certfile chain.pem \
    -out cert.p12 -name "my signing cert"

scp cert.p12 root@10.11.99.1:/home/root/.config/rmsign/cert.p12
ssh root@10.11.99.1 chmod 600 /home/root/.config/rmsign/cert.p12
```

### 4. Configure

Edit `/home/root/.config/rmsign/config.json` (see [`config.example.json`](config.example.json))
and set at least `pkcs12_password`, `signature.name`, and `signature.reason`.

### 5. Sign

* **On-screen button:** `ssh root@10.11.99.1 systemctl start rmsign-ui`
  → tap a PDF, tap **SIGN**, tap **QUIT**. Drop PDFs to sign into
  `/home/root/rmsign-inbox`; signed copies land in `/home/root/rmsign-signed`.
* **CLI:** `ssh root@10.11.99.1 /home/root/.local/bin/rmsign sign /home/root/rmsign-inbox/doc.pdf`

---

## Configuration

```jsonc
{
  "pkcs12_path": "/home/root/.config/rmsign/cert.p12",
  "pkcs12_password": "CHANGE-ME",   // stored so signing is one tap
  "input_dir": "/home/root/rmsign-inbox",   // PDFs shown in the UI
  "output_dir": "/home/root/rmsign-signed", // empty = alongside source
  "tsa_url": "",                    // optional RFC-3161 timestamp authority
  "signature": {
    "name": "Your Name",
    "reason": "Approved",
    "location": "",
    "contact": "",
    "visible": true,
    "page": 0,                      // 1-based; 0 = last page
    "rect": [360, 40, 560, 110],    // stamp box in PDF points (llx,lly,urx,ury)
    "image_path": ""                // optional PNG/JPEG inside the stamp
  }
}
```

The config and `.p12` contain your private key material — keep them `0600`,
root-only (the installer does this).

---

## Commands

```
rmsign sign   [-config PATH] [-o OUT] <input.pdf>   Sign one PDF
rmsign ui     [-config PATH] [calibration flags]    On-screen SIGN button
rmsign ls     [-config PATH]                         List signable PDFs
rmsign verify [-allow-untrusted] <signed.pdf>        Verify a signed PDF
rmsign version
```

`ui` calibration flags: `-fb`, `-touch`, `-swap-xy`, `-invert-x`, `-invert-y`,
`-keep-xochitl`.

---

## Calibration

If the on-screen UI draws in the wrong place, doesn't refresh, or touch is
mirrored/rotated, collect device facts and tune:

```sh
scp scripts/probe-device.sh root@10.11.99.1:/tmp/
ssh root@10.11.99.1 'sh /tmp/probe-device.sh' > probe-output.txt
```

The probe reports the framebuffer geometry/pixel format, DRM nodes, and input
device names/axes. Use it to:

* confirm `/dev/fb0` geometry and bit depth (handled automatically);
* fix touch orientation with `-swap-xy` / `-invert-x` / `-invert-y`;
* lock the EPDC refresh ioctl in `internal/fbui/framebuffer.go` if the
  best-effort candidates don't match your firmware.

All tunable constants are centralized and marked `CALIBRATE` in
`internal/fbui/`.

---

## Development

```sh
make build    # host binary (for local sign/verify testing)
make arm64    # static arm64 device binary -> build/rmsign-arm64
make test     # unit tests: in-memory cert + PDF, sign, verify round-trip
make vet
```

---

## Limitations & notes

* **Annotated reMarkable notebooks** are stored in reMarkable's own format, not
  as PDFs. `rmsign` signs **PDF files** (e.g. PDFs you push to the inbox). Signing
  an *annotated* notebook would require a separate PDF-export step first
  (`rmc`/`rmrl`), which is out of scope.
* A signature with `DoNotAllowAnyChanges` permission certifies the document as of
  signing; further edits invalidate it (by design).
* Self-signed certs verify as `valid_signature=true` but `trusted_issuer=false`.
  Use a CA-issued cert for third-party trust.
* This is **not** affiliated with or endorsed by reMarkable AS.
```
