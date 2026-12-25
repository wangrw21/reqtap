package cert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"reqtap/config"
)

func newTestCA(t *testing.T) *CA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCRLURL(config.Get().CRLURL); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "ReqTap Test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		SubjectKeyId:          []byte{1, 2, 3, 4},
		CRLDistributionPoints: []string{config.Get().CRLURL},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := createCertificateRegistry(filepath.Join(t.TempDir(), "certificates.json"), root)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return &CA{cert: root, key: key, certPEM: certPEM, registry: registry}
}

func TestIssuedCertificateIsPersistedAndRevocationAppearsInCRL(t *testing.T) {
	ca := newTestCA(t)
	leaf, err := ca.CreateCert("api.github.com")
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(leafCert.CRLDistributionPoints) != 1 || leafCert.CRLDistributionPoints[0] != config.Get().CRLURL {
		t.Fatalf("CRL distribution points = %v, want %q", leafCert.CRLDistributionPoints, config.Get().CRLURL)
	}
	if len(ca.Certificates()) != 1 {
		t.Fatalf("issued registry has %d records, want 1", len(ca.Certificates()))
	}

	before, err := ca.CRL()
	if err != nil {
		t.Fatal(err)
	}
	beforeCRL, err := x509.ParseRevocationList(before)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeCRL.RevokedCertificateEntries) != 0 {
		t.Fatalf("initial CRL unexpectedly contains revoked certificates")
	}
	cached, err := ca.CRL()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, cached) {
		t.Fatal("unchanged CRL was not served from cache")
	}

	serial := leafCert.SerialNumber.Text(16)
	if err := ca.RevokeCertificate(serial); err != nil {
		t.Fatal(err)
	}

	after, err := ca.CRL()
	if err != nil {
		t.Fatal(err)
	}
	revocations, err := x509.ParseRevocationList(after)
	if err != nil {
		t.Fatal(err)
	}
	if err := revocations.CheckSignatureFrom(ca.cert); err != nil {
		t.Fatalf("CRL signature verification failed: %v", err)
	}
	if len(revocations.RevokedCertificateEntries) != 1 {
		t.Fatalf("CRL contains %d revoked certificates, want 1", len(revocations.RevokedCertificateEntries))
	}
	if revocations.RevokedCertificateEntries[0].SerialNumber.Cmp(leafCert.SerialNumber) != 0 {
		t.Fatalf("CRL serial = %s, want %s", revocations.RevokedCertificateEntries[0].SerialNumber, leafCert.SerialNumber)
	}
	if revocations.Number.Cmp(beforeCRL.Number) <= 0 {
		t.Fatalf("CRL number %s did not advance beyond %s", revocations.Number, beforeCRL.Number)
	}

	reloaded, err := loadCertificateRegistry(ca.registry.path, ca.cert)
	if err != nil {
		t.Fatal(err)
	}
	ca.registry = reloaded
	records := ca.Certificates()
	if records[0].RevokedAt == nil {
		t.Fatal("revocation was not persisted")
	}
}

func TestRevokeRejectsUnknownAndAlreadyRevokedSerial(t *testing.T) {
	ca := newTestCA(t)
	if err := ca.RevokeCertificate("1234"); err == nil {
		t.Fatal("expected unknown serial to be rejected")
	}
	leaf, err := ca.CreateCert("example.com")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	serial := parsed.SerialNumber.Text(16)
	if err := ca.RevokeCertificate(serial); err != nil {
		t.Fatal(err)
	}
	if err := ca.RevokeCertificate(serial); err == nil {
		t.Fatal("expected repeated revocation to be rejected")
	}
}

func TestCRLDistributionPointsRejectInvalidURLs(t *testing.T) {
	if err := validateCRLURL(config.DefaultCRLURL); err != nil {
		t.Fatalf("default CRL URL rejected: %v", err)
	}
	for _, value := range []string{
		"file:///missing.crl",
		"https://example.com/crl",
		"http://user:password@example.com/crl",
		"/api/ca/crl",
	} {
		if err := validateCRLURL(value); err == nil {
			t.Errorf("expected invalid CRL URL %q to be rejected", value)
		}
	}

}

func TestLegacyCARequiresAndSupportsRotation(t *testing.T) {
	cfg := config.Get()
	oldConfig := *cfg
	caDir := t.TempDir()
	cfg.CADir = caDir
	cfg.CACertFile = filepath.Join(caDir, "ca.crt")
	cfg.CAKeyFile = filepath.Join(caDir, "ca.key")
	cfg.CertificatesFile = filepath.Join(caDir, "certificates.json")
	t.Cleanup(func() { *cfg = oldConfig })

	oldCA := newTestCA(t)
	oldKey, err := x509.MarshalECPrivateKey(oldCA.key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.CACertFile, oldCA.certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: oldKey})
	if err := os.WriteFile(cfg.CAKeyFile, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := NewCA(); err == nil || !strings.Contains(err.Error(), "cert rotate") {
		t.Fatalf("NewCA error = %v, want rotation instruction", err)
	}
	if err := RunCommand([]string{"rotate"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	newCA, err := NewCA()
	if err != nil {
		t.Fatal(err)
	}
	if caFingerprint(newCA.cert) == caFingerprint(oldCA.cert) {
		t.Fatal("rotation retained the previous CA")
	}
}
