package api

import (
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"reqtap/cert"
	"reqtap/config"
)

func TestCACRLHandlerReturnsSignedRevocationList(t *testing.T) {
	cfg := config.Get()
	oldConfig := *cfg
	dataDir := t.TempDir()
	cfg.CADir = dataDir
	cfg.CACertFile = filepath.Join(dataDir, "ca.crt")
	cfg.CAKeyFile = filepath.Join(dataDir, "ca.key")
	cfg.CertificatesFile = filepath.Join(dataDir, "certificates.json")
	t.Cleanup(func() { *cfg = oldConfig })

	ca, err := cert.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	if len(ca.Cert().CRLDistributionPoints) != 1 || ca.Cert().CRLDistributionPoints[0] != config.Get().CRLURL {
		t.Fatalf("CA CRL distribution points = %v, want %q", ca.Cert().CRLDistributionPoints, config.Get().CRLURL)
	}
	leaf, err := ca.CreateCert("crl-test.example")
	if err != nil {
		t.Fatal(err)
	}
	leafCert, err := x509.ParseCertificate(leaf.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := ca.RevokeCertificate(leafCert.SerialNumber.Text(16)); err != nil {
		t.Fatal(err)
	}
	server := &Server{ca: ca}
	request := httptest.NewRequest(http.MethodGet, "/api/ca/crl", nil)
	response := httptest.NewRecorder()

	server.handleCA(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/pkix-crl" {
		t.Fatalf("Content-Type = %q, want application/pkix-crl", got)
	}
	crl, err := x509.ParseRevocationList(response.Body.Bytes())
	if err != nil {
		t.Fatalf("parse CRL response: %v", err)
	}
	if err := crl.CheckSignatureFrom(ca.Cert()); err != nil {
		t.Fatalf("verify CRL signature: %v", err)
	}
	if len(crl.RevokedCertificateEntries) != 1 ||
		crl.RevokedCertificateEntries[0].SerialNumber.Cmp(leafCert.SerialNumber) != 0 {
		t.Fatalf("CRL revocations = %v, want serial %s", crl.RevokedCertificateEntries, leafCert.SerialNumber)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/ca/crl", nil)
	response = httptest.NewRecorder()
	server.handleCA(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}
