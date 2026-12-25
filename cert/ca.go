package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"reqtap/config"
)

type CA struct {
	cert      *x509.Certificate
	key       *ecdsa.PrivateKey
	certPEM   []byte
	registry  *certificateRegistry
	crlMu     sync.Mutex
	crlDER    []byte
	crlExpiry time.Time
}

func NewCA() (*CA, error) {
	cfg := config.Get()

	if err := os.MkdirAll(cfg.CADir, 0755); err != nil {
		return nil, fmt.Errorf("create ca dir: %w", err)
	}

	certExists := fileExists(cfg.CACertFile)
	keyExists := fileExists(cfg.CAKeyFile)
	if certExists != keyExists {
		return nil, errors.New("incomplete CA files; run `ReqTap.exe cert rotate` to replace the CA")
	}
	if certExists {
		ca, err := loadCA()
		if err != nil {
			return nil, err
		}
		if !hasCRLDistributionPoint(ca.cert, cfg.CRLURL) || !fileExists(cfg.CertificatesFile) {
			return nil, errors.New("existing CA or certificate registry does not match the configured CRL; run `ReqTap.exe cert rotate`, then run verify.ps1 to replace the trusted CA")
		}
		ca.registry, err = loadCertificateRegistry(cfg.CertificatesFile, ca.cert)
		if err != nil {
			return nil, fmt.Errorf("load certificate registry: %w", err)
		}
		return ca, nil
	}

	return generateCA()
}

// RotateCA replaces the current CA and starts a new certificate/revocation registry.
func RotateCA() (*CA, error) {
	if err := os.MkdirAll(config.Get().CADir, 0700); err != nil {
		return nil, fmt.Errorf("create CA directory: %w", err)
	}
	return generateCA()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func generateCA() (*CA, error) {
	cfg := config.Get()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}

	// 计算 SubjectKeyId (RFC 5280)，Windows 11 需要此扩展来建立证书链信任
	pubKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("marshal public key: %w", err)
	}
	ski := sha1.Sum(pubKeyDER)

	// 随机序列号，避免 Windows 11 对固定序列号的安全警告
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	if err := validateCRLURL(cfg.CRLURL); err != nil {
		return nil, fmt.Errorf("validate CA CRL URL: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"ReqTap CA"},
			CommonName:   "ReqTap Root CA",
			Country:      []string{"CN"},
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		SubjectKeyId:          ski[:],
		CRLDistributionPoints: []string{cfg.CRLURL},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create certificate: %w", err)
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("parse certificate: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(cfg.CACertFile, certPEM, 0644); err != nil {
		return nil, fmt.Errorf("write cert file: %w", err)
	}
	if err := os.WriteFile(cfg.CAKeyFile, keyPEM, 0600); err != nil {
		return nil, fmt.Errorf("write key file: %w", err)
	}

	registry, err := createCertificateRegistry(cfg.CertificatesFile, cert)
	if err != nil {
		return nil, fmt.Errorf("create certificate registry: %w", err)
	}

	return &CA{
		cert:     cert,
		key:      key,
		certPEM:  certPEM,
		registry: registry,
	}, nil
}

func loadCA() (*CA, error) {
	cfg := config.Get()

	certPEM, err := os.ReadFile(cfg.CACertFile)
	if err != nil {
		return nil, fmt.Errorf("read cert file: %w", err)
	}
	keyPEM, err := os.ReadFile(cfg.CAKeyFile)
	if err != nil {
		return nil, fmt.Errorf("read key file: %w", err)
	}

	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil {
		return nil, errors.New("decode cert pem")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse cert: %w", err)
	}

	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, errors.New("decode key pem")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse key: %w", err)
	}

	return &CA{
		cert:    cert,
		key:     key,
		certPEM: certPEM,
	}, nil
}

func (ca *CA) Cert() *x509.Certificate {
	return ca.cert
}

func (ca *CA) Key() *ecdsa.PrivateKey {
	return ca.key
}

func (ca *CA) CertPEM() []byte {
	return ca.certPEM
}

func (ca *CA) CertPath() string {
	return config.Get().CACertFile
}

// CertDir 返回 CA 证书所在目录
func (ca *CA) CertDir() string {
	return filepath.Dir(ca.CertPath())
}

// InstallToSystem 尝试将 CA 证书安装到系统受信根。
// 返回安装详情（供日志/UI 展示）。
func (ca *CA) InstallToSystem() string {
	return installCA(ca.certPEM)
}

func extractHost(host string) string {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	return h
}

// CreateCert 为指定域名/IP 签发证书
func (ca *CA) CreateCert(commonName string) (*tls.Certificate, error) {
	commonName = extractHost(commonName)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}

	// 计算叶子证书的 SubjectKeyId
	pubKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("marshal public key: %w", err)
	}
	ski := sha1.Sum(pubKeyDER)

	// 随机序列号
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}

	crlURL := config.Get().CRLURL
	if err := validateCRLURL(crlURL); err != nil {
		return nil, fmt.Errorf("validate certificate CRL URL: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"ReqTap"},
			CommonName:   commonName,
		},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		SubjectKeyId:          ski[:],
		AuthorityKeyId:        ca.cert.SubjectKeyId,
		CRLDistributionPoints: []string{crlURL},
	}

	// 根据目标是否为 IP 地址来设置 SAN
	if ip := net.ParseIP(commonName); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{commonName}
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		return nil, fmt.Errorf("create cert: %w", err)
	}
	if ca.registry == nil {
		return nil, errors.New("certificate registry is not initialized")
	}
	issuedAt := time.Now().UTC()
	if err := ca.registry.recordIssued(CertificateRecord{
		Serial:    serial.Text(16),
		Host:      commonName,
		IssuedAt:  issuedAt,
		ExpiresAt: template.NotAfter,
	}); err != nil {
		return nil, fmt.Errorf("record issued certificate: %w", err)
	}

	// 包含完整证书链：叶子证书 + CA 证书
	// Windows 11 需要完整链来验证，单独叶子证书可能导致 "unknown certificate" 错误
	return &tls.Certificate{
		Certificate: [][]byte{certDER, ca.cert.Raw},
		PrivateKey:  key,
	}, nil
}

// CRL creates a signed CRL containing all persistently recorded revocations.
func (ca *CA) CRL() ([]byte, error) {
	ca.crlMu.Lock()
	defer ca.crlMu.Unlock()

	if ca.registry == nil {
		return nil, errors.New("certificate registry is not initialized")
	}
	now := time.Now().UTC()
	if len(ca.crlDER) != 0 && now.Before(ca.crlExpiry.Add(-time.Minute)) {
		return append([]byte(nil), ca.crlDER...), nil
	}
	number, entries, err := ca.registry.nextCRLSnapshot()
	if err != nil {
		return nil, err
	}
	ca.crlExpiry = now.Add(5 * time.Minute)
	template := &x509.RevocationList{
		Number:                    big.NewInt(number),
		ThisUpdate:                now.Add(-time.Minute),
		NextUpdate:                ca.crlExpiry,
		RevokedCertificateEntries: entries,
	}
	ca.crlDER, err = x509.CreateRevocationList(rand.Reader, template, ca.cert, ca.key)
	if err != nil {
		ca.crlDER = nil
		return nil, err
	}
	return append([]byte(nil), ca.crlDER...), nil
}

func (ca *CA) Certificates() []CertificateRecord {
	if ca.registry == nil {
		return nil
	}
	return ca.registry.list()
}

func (ca *CA) RevokeCertificate(serial string) error {
	if ca.registry == nil {
		return errors.New("certificate registry is not initialized")
	}
	ca.crlMu.Lock()
	defer ca.crlMu.Unlock()
	if err := ca.registry.revoke(serial, time.Now()); err != nil {
		return err
	}
	ca.crlDER = nil
	return nil
}

func hasCRLDistributionPoint(cert *x509.Certificate, expected string) bool {
	for _, point := range cert.CRLDistributionPoints {
		if point == expected {
			return true
		}
	}
	return false
}

func validateCRLURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil ||
		parsed.Path != "/api/ca/crl" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("CRL URL must be an absolute HTTP URL ending in /api/ca/crl without credentials, query, or fragment: %q", value)
	}
	if parsed.Hostname() == "0.0.0.0" || parsed.Hostname() == "::" {
		return errors.New("CRL URL host must be reachable by clients, not a wildcard bind address")
	}
	return nil
}
