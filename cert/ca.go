package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"reqtap/config"
)

type CA struct {
	cert    *x509.Certificate
	key     *ecdsa.PrivateKey
	certPEM []byte
}

func NewCA() (*CA, error) {
	cfg := config.Get()

	if err := os.MkdirAll(cfg.CADir, 0755); err != nil {
		return nil, fmt.Errorf("create ca dir: %w", err)
	}

	if fileExists(cfg.CACertFile) && fileExists(cfg.CAKeyFile) {
		return loadCA()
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

	// CRL Distribution Points：提供一个无效的本地路径，
	// 让 Windows 的吊销检查快速失败而非挂起阻塞。
	// 这对通过 certutil 导入受信根的 CA 不强制 CRL，但可避免安全软件的额外延迟。
	crlDP, _ := marshalCRLDistributionPoints([]string{"file:///ReqTap-local-ca.crl"})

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
		ExtraExtensions:       crlDP,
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

	return &CA{
		cert:    cert,
		key:     key,
		certPEM: certPEM,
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

	// CRL Distribution Points：避免 Windows 11 吊销检查阻塞
	crlDP, _ := marshalCRLDistributionPoints([]string{"file:///ReqTap-local-ca.crl"})

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"ReqTap"},
			CommonName:   commonName,
		},
		NotBefore:       time.Now().Add(-24 * time.Hour),
		NotAfter:        time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:        x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		SubjectKeyId:    ski[:],
		AuthorityKeyId:  ca.cert.SubjectKeyId,
		ExtraExtensions: crlDP,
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

	// 包含完整证书链：叶子证书 + CA 证书
	// Windows 11 需要完整链来验证，单独叶子证书可能导致 "unknown certificate" 错误
	return &tls.Certificate{
		Certificate: [][]byte{certDER, ca.cert.Raw},
		PrivateKey:  key,
	}, nil
}

// marshalCRLDistributionPoints 构造 CRL Distribution Points 扩展。
// 提供一个无效的本地路径，让 Windows 的吊销检查快速失败而非挂起。
func marshalCRLDistributionPoints(urls []string) ([]pkix.Extension, error) {
	// CRLDistributionPoints ::= SEQUENCE OF DistributionPoint
	type distributionPointName struct {
		FullName []asn1.RawValue `asn1:"optional,tag:0"`
	}
	type distributionPoint struct {
		DistributionPoint distributionPointName `asn1:"optional,tag:0"`
	}

	var dps []distributionPoint
	for _, u := range urls {
		uri, _ := asn1.Marshal(asn1.RawValue{Tag: 6, Bytes: []byte(u)}) // tag 6 = uniformResourceIdentifier
		dps = append(dps, distributionPoint{
			DistributionPoint: distributionPointName{
				FullName: []asn1.RawValue{
					{FullBytes: uri},
				},
			},
		})
	}

	val, err := asn1.Marshal(dps)
	if err != nil {
		return nil, fmt.Errorf("marshal crl dp: %w", err)
	}

	return []pkix.Extension{
		{
			Id:       asn1.ObjectIdentifier{2, 5, 29, 31}, // id-ce-cRLDistributionPoints
			Critical: false,
			Value:    val,
		},
	}, nil
}
