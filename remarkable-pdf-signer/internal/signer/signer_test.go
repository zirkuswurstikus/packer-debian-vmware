package signer

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitorus/pdfsign/verify"
	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"github.com/zirkuswurstikus/remarkable-pdf-signer/internal/config"
)

const testPassword = "testpass"

// writeTestP12 creates a self-signed cert + key and encodes it as a modern .p12.
func writeTestP12(t *testing.T, path string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Christian Test", Organization: []string{"osilayer8"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := pkcs12.Modern.Encode(key, cert, nil, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pfx, 0600); err != nil {
		t.Fatal(err)
	}
}

// writeTestPDF writes a minimal one-page PDF with a correct xref table.
func writeTestPDF(t *testing.T, path string) {
	t.Helper()
	objs := [][]byte{
		[]byte("<< /Type /Catalog /Pages 2 0 R >>"),
		[]byte("<< /Type /Pages /Kids [3 0 R] /Count 1 >>"),
		[]byte("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>"),
	}
	stream := []byte("BT /F1 24 Tf 72 760 Td (Test document) Tj ET")
	objs = append(objs, []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)))
	objs = append(objs, []byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))

	var buf []byte
	buf = append(buf, []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")...)
	offsets := make([]int, len(objs))
	for i, body := range objs {
		offsets[i] = len(buf)
		buf = append(buf, []byte(fmt.Sprintf("%d 0 obj\n", i+1))...)
		buf = append(buf, body...)
		buf = append(buf, []byte("\nendobj\n")...)
	}
	xref := len(buf)
	n := len(objs) + 1
	buf = append(buf, []byte(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", n))...)
	for _, off := range offsets {
		buf = append(buf, []byte(fmt.Sprintf("%010d 00000 n \n", off))...)
	}
	buf = append(buf, []byte(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", n, xref))...)
	if err := os.WriteFile(path, buf, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestSignAndVerify(t *testing.T) {
	dir := t.TempDir()
	p12 := filepath.Join(dir, "cert.p12")
	src := filepath.Join(dir, "sample.pdf")
	dst := filepath.Join(dir, "sample-signed.pdf")
	writeTestP12(t, p12)
	writeTestPDF(t, src)

	cfg := &config.Config{
		PKCS12Path:     p12,
		PKCS12Password: testPassword,
		InputDir:       dir,
		Signature: config.Signature{
			Name:    "Christian Test",
			Reason:  "Approved on reMarkable",
			Visible: true,
			Page:    1,
			Rect:    [4]float64{360, 40, 560, 110},
		},
	}

	id, err := LoadIdentity(p12, testPassword)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	if err := Sign(src, dst, id, cfg); err != nil {
		t.Fatalf("Sign: %v", err)
	}

	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	resp, err := verify.VerifyFileWithOptions(f, &verify.VerifyOptions{
		AllowUntrustedRoots: true,
		TrustSignatureTime:  true,
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(resp.Signers) != 1 {
		t.Fatalf("expected 1 signer, got %d", len(resp.Signers))
	}
	s := resp.Signers[0]
	if !s.ValidSignature {
		t.Errorf("signature not valid: %+v", s)
	}
	if s.Name != "Christian Test" {
		t.Errorf("unexpected signer name %q", s.Name)
	}
}

func TestLoadIdentityWrongPassword(t *testing.T) {
	dir := t.TempDir()
	p12 := filepath.Join(dir, "cert.p12")
	writeTestP12(t, p12)
	if _, err := LoadIdentity(p12, "wrong"); err == nil {
		t.Fatal("expected error with wrong password")
	}
}
