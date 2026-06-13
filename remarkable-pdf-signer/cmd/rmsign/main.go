// Command rmsign signs PDFs on the reMarkable Paper Pro using a pre-imported
// X.509 / PKCS#12 certificate, either from the command line or via an
// on-screen "SIGN" button.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/digitorus/pdfsign/verify"

	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/config"
	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/fbui"
	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/signer"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "sign":
		cmdSign(os.Args[2:])
	case "ui":
		cmdUI(os.Args[2:])
	case "ls":
		cmdLs(os.Args[2:])
	case "verify":
		cmdVerify(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Println("rmsign", version)
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `rmsign %s - sign PDFs with an X.509 certificate on the reMarkable Paper Pro

Usage:
  rmsign sign [-config PATH] [-o OUT] <input.pdf>   Sign one PDF
  rmsign ui   [-config PATH] [flags]                Launch the on-screen SIGN button
  rmsign ls   [-config PATH]                         List signable PDFs
  rmsign verify [-allow-untrusted] <signed.pdf>     Verify a signed PDF
  rmsign version

`, version)
}

func cmdSign(args []string) {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file path")
	out := fs.String("o", "", "output path (default: <name>-signed.pdf)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "sign requires exactly one input PDF")
		os.Exit(2)
	}
	cfg := mustLoad(*cfgPath)
	id, err := signer.LoadIdentity(cfg.PKCS12Path, cfg.PKCS12Password)
	check(err)

	src := fs.Arg(0)
	dst := *out
	if dst == "" {
		dst = cfg.OutputPath(src)
	}
	check(signer.Sign(src, dst, id, cfg))
	fmt.Printf("signed %s -> %s\n", src, dst)
}

func cmdUI(args []string) {
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file path")
	fbDev := fs.String("fb", "/dev/fb0", "framebuffer device")
	touchDev := fs.String("touch", "", "touch input device (default: auto-detect)")
	noXochitl := fs.Bool("keep-xochitl", false, "do not stop/start xochitl")
	swapXY := fs.Bool("swap-xy", false, "swap touch X/Y axes (calibration)")
	invX := fs.Bool("invert-x", false, "invert touch X axis (calibration)")
	invY := fs.Bool("invert-y", false, "invert touch Y axis (calibration)")
	fs.Parse(args)

	cfg := mustLoad(*cfgPath)
	err := fbui.Run(cfg, fbui.Options{
		FBDevice:      *fbDev,
		TouchDevice:   *touchDev,
		ManageXochitl: !*noXochitl,
		Calibration: fbui.Calibration{
			SwapXY:  *swapXY,
			InvertX: *invX,
			InvertY: *invY,
		},
	})
	check(err)
}

func cmdLs(args []string) {
	fs := flag.NewFlagSet("ls", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath, "config file path")
	fs.Parse(args)
	cfg := mustLoad(*cfgPath)
	matches, _ := filepath.Glob(filepath.Join(cfg.InputDir, "*.pdf"))
	if len(matches) == 0 {
		fmt.Printf("no PDFs in %s\n", cfg.InputDir)
		return
	}
	for _, m := range matches {
		fmt.Println(m)
	}
}

func cmdVerify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	allowUntrusted := fs.Bool("allow-untrusted", false, "trust certificates embedded in the PDF (e.g. self-signed test certs)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "verify requires exactly one PDF")
		os.Exit(2)
	}
	f, err := os.Open(fs.Arg(0))
	check(err)
	defer f.Close()

	resp, err := verify.VerifyFileWithOptions(f, &verify.VerifyOptions{
		AllowUntrustedRoots: *allowUntrusted,
		TrustSignatureTime:  true,
	})
	check(err)
	if len(resp.Signers) == 0 {
		fmt.Println("no signatures found")
		os.Exit(1)
	}
	ok := true
	for i, s := range resp.Signers {
		fmt.Printf("signer %d: %s\n  valid_signature=%t trusted_issuer=%t revoked=%t reason=%q\n",
			i+1, s.Name, s.ValidSignature, s.TrustedIssuer, s.RevokedCertificate, s.Reason)
		if !s.ValidSignature {
			ok = false
		}
	}
	if !ok {
		os.Exit(1)
	}
}

func mustLoad(path string) *config.Config {
	cfg, err := config.Load(path)
	check(err)
	return cfg
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
