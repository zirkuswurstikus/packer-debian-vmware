// Package signer applies a cryptographic (PKCS#7 / PAdES) signature to a PDF,
// optionally with a visible on-page stamp, using a pre-imported PKCS#12 bundle.
package signer

import (
	"crypto"
	"crypto/x509"
	"fmt"
	"os"
	"time"

	"github.com/digitorus/pdf"
	"github.com/digitorus/pdfsign/sign"
	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/config"
)

// Identity is the certificate, private key and chain unlocked from a .p12.
type Identity struct {
	Signer crypto.Signer
	Cert   *x509.Certificate
	Chain  [][]*x509.Certificate
}

// LoadIdentity decodes the PKCS#12 bundle at path using password.
func LoadIdentity(path, password string) (*Identity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading pkcs12 %s: %w", path, err)
	}
	priv, cert, caCerts, err := pkcs12.DecodeChain(data, password)
	if err != nil {
		return nil, fmt.Errorf("decoding pkcs12 (wrong password or unsupported format?): %w", err)
	}
	signer, ok := priv.(crypto.Signer)
	if !ok {
		return nil, fmt.Errorf("private key in bundle does not implement crypto.Signer")
	}
	return &Identity{
		Signer: signer,
		Cert:   cert,
		Chain:  buildChain(cert, caCerts),
	}, nil
}

// buildChain produces the certificate chain to embed. It tries to verify the
// leaf against the supplied CA certs; if that fails (e.g. a self-signed test
// cert) it falls back to embedding the leaf plus whatever CAs were provided.
func buildChain(cert *x509.Certificate, caCerts []*x509.Certificate) [][]*x509.Certificate {
	roots := x509.NewCertPool()
	intermediates := x509.NewCertPool()
	for _, c := range caCerts {
		if isSelfSigned(c) {
			roots.AddCert(c)
		} else {
			intermediates.AddCert(c)
		}
	}
	if chains, err := cert.Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err == nil && len(chains) > 0 {
		return chains
	}
	fallback := append([]*x509.Certificate{cert}, caCerts...)
	return [][]*x509.Certificate{fallback}
}

func isSelfSigned(c *x509.Certificate) bool {
	return c.CheckSignatureFrom(c) == nil
}

// Sign reads src, applies the signature described by cfg and writes the result
// to dst. dst must not be the same path as src.
func Sign(src, dst string, id *Identity, cfg *config.Config) error {
	page, err := resolvePage(src, cfg.Signature.Page)
	if err != nil {
		return err
	}

	appearance := sign.Appearance{
		Visible:     cfg.Signature.Visible,
		Page:        uint32(page),
		LowerLeftX:  cfg.Signature.Rect[0],
		LowerLeftY:  cfg.Signature.Rect[1],
		UpperRightX: cfg.Signature.Rect[2],
		UpperRightY: cfg.Signature.Rect[3],
	}
	if cfg.Signature.Visible && cfg.Signature.ImagePath != "" {
		img, err := os.ReadFile(cfg.Signature.ImagePath)
		if err != nil {
			return fmt.Errorf("reading stamp image: %w", err)
		}
		appearance.Image = img
	}

	signData := sign.SignData{
		Signature: sign.SignDataSignature{
			Info: sign.SignDataSignatureInfo{
				Name:        cfg.Signature.Name,
				Location:    cfg.Signature.Location,
				Reason:      cfg.Signature.Reason,
				ContactInfo: cfg.Signature.Contact,
				Date:        time.Now().Local(),
			},
			CertType:   sign.ApprovalSignature,
			DocMDPPerm: sign.DoNotAllowAnyChangesPerms,
		},
		Signer:            id.Signer,
		Certificate:       id.Cert,
		CertificateChains: id.Chain,
		DigestAlgorithm:   crypto.SHA256,
		Appearance:        appearance,
	}
	if cfg.TSAURL != "" {
		signData.TSA = sign.TSA{URL: cfg.TSAURL}
	}

	if err := sign.SignFile(src, dst, signData); err != nil {
		return fmt.Errorf("signing %s: %w", src, err)
	}
	return nil
}

// resolvePage maps the configured 1-based page (0 = last) to a concrete
// 1-based page number, clamped to the document's page count.
func resolvePage(src string, configured int) (int, error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", src, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	r, err := pdf.NewReader(f, info.Size())
	if err != nil {
		return 0, fmt.Errorf("reading pdf %s: %w", src, err)
	}
	n := r.NumPage()
	if n < 1 {
		n = 1
	}
	switch {
	case configured <= 0:
		return n, nil // last page
	case configured > n:
		return n, nil
	default:
		return configured, nil
	}
}
