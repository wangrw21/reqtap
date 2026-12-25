package cert

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const certificateRegistryVersion = 1

type CertificateRecord struct {
	Serial    string     `json:"serial"`
	Host      string     `json:"host"`
	IssuedAt  time.Time  `json:"issued_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

type certificateRegistryData struct {
	Version       int                          `json:"version"`
	CAFingerprint string                       `json:"ca_fingerprint"`
	CRLNumber     int64                        `json:"crl_number"`
	Certificates  map[string]CertificateRecord `json:"certificates"`
}

type certificateRegistry struct {
	mu   sync.RWMutex
	path string
	data certificateRegistryData
}

func createCertificateRegistry(path string, ca *x509.Certificate) (*certificateRegistry, error) {
	registry := &certificateRegistry{
		path: path,
		data: certificateRegistryData{
			Version:       certificateRegistryVersion,
			CAFingerprint: caFingerprint(ca),
			CRLNumber:     0,
			Certificates:  make(map[string]CertificateRecord),
		},
	}
	if err := registry.save(registry.data); err != nil {
		return nil, err
	}
	return registry, nil
}

func loadCertificateRegistry(path string, ca *x509.Certificate) (*certificateRegistry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	var state certificateRegistryData
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parse registry: %w", err)
	}
	if state.Version != certificateRegistryVersion {
		return nil, fmt.Errorf("unsupported certificate registry version %d", state.Version)
	}
	if state.CAFingerprint != caFingerprint(ca) {
		return nil, errors.New("registry belongs to a different CA; rotate the CA and reinstall its certificate")
	}
	if state.CRLNumber < 0 || state.Certificates == nil {
		return nil, errors.New("invalid certificate registry")
	}
	for serial, record := range state.Certificates {
		normalized, err := normalizeSerial(serial)
		if err != nil || normalized != serial || record.Serial != serial {
			return nil, fmt.Errorf("invalid certificate registry serial %q", serial)
		}
	}
	return &certificateRegistry{path: path, data: state}, nil
}

func caFingerprint(ca *x509.Certificate) string {
	sum := sha256.Sum256(ca.Raw)
	return hex.EncodeToString(sum[:])
}

func normalizeSerial(value string) (string, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
	serial, ok := new(big.Int).SetString(value, 16)
	if !ok || serial.Sign() <= 0 {
		return "", fmt.Errorf("invalid hexadecimal certificate serial %q", value)
	}
	return strings.ToLower(serial.Text(16)), nil
}

func (r *certificateRegistry) recordIssued(record CertificateRecord) error {
	serial, err := normalizeSerial(record.Serial)
	if err != nil {
		return err
	}
	record.Serial = serial
	record.RevokedAt = nil

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.data.Certificates[serial]; exists {
		return fmt.Errorf("certificate serial %s already exists", serial)
	}
	next := cloneRegistryData(r.data)
	next.Certificates[serial] = record
	if err := r.save(next); err != nil {
		return err
	}
	r.data = next
	return nil
}

func (r *certificateRegistry) revoke(serialValue string, when time.Time) error {
	serial, err := normalizeSerial(serialValue)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record, exists := r.data.Certificates[serial]
	if !exists {
		return fmt.Errorf("certificate serial %s was not issued by this CA", serial)
	}
	if record.RevokedAt != nil {
		return fmt.Errorf("certificate serial %s is already revoked", serial)
	}
	next := cloneRegistryData(r.data)
	revokedAt := when.UTC()
	record.RevokedAt = &revokedAt
	next.Certificates[serial] = record
	if err := r.save(next); err != nil {
		return err
	}
	r.data = next
	return nil
}

func (r *certificateRegistry) list() []CertificateRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	records := make([]CertificateRecord, 0, len(r.data.Certificates))
	for _, record := range r.data.Certificates {
		records = append(records, cloneCertificateRecord(record))
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Serial < records[j].Serial
	})
	return records
}

func (r *certificateRegistry) nextCRLSnapshot() (int64, []x509.RevocationListEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data.CRLNumber == math.MaxInt64 {
		return 0, nil, errors.New("CRL number exhausted")
	}
	next := cloneRegistryData(r.data)
	next.CRLNumber++
	if err := r.save(next); err != nil {
		return 0, nil, err
	}
	r.data = next

	entries := make([]x509.RevocationListEntry, 0)
	for serial, record := range r.data.Certificates {
		if record.RevokedAt == nil {
			continue
		}
		value, ok := new(big.Int).SetString(serial, 16)
		if !ok {
			return 0, nil, fmt.Errorf("invalid revoked serial %q", serial)
		}
		entries = append(entries, x509.RevocationListEntry{
			SerialNumber:   value,
			RevocationTime: record.RevokedAt.UTC(),
			ReasonCode:     0,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].SerialNumber.Cmp(entries[j].SerialNumber) < 0
	})
	return r.data.CRLNumber, entries, nil
}

func (r *certificateRegistry) save(data certificateRegistryData) error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0700); err != nil {
		return fmt.Errorf("create registry directory: %w", err)
	}
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode registry: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(r.path), "certificates-*.tmp")
	if err != nil {
		return fmt.Errorf("create registry temp file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return fmt.Errorf("protect registry temp file: %w", err)
	}
	if _, err := temp.Write(encoded); err != nil {
		temp.Close()
		return fmt.Errorf("write registry: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync registry: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close registry: %w", err)
	}
	if err := os.Rename(tempName, r.path); err != nil {
		return fmt.Errorf("replace registry: %w", err)
	}
	return nil
}

func cloneRegistryData(data certificateRegistryData) certificateRegistryData {
	clone := data
	clone.Certificates = make(map[string]CertificateRecord, len(data.Certificates))
	for serial, record := range data.Certificates {
		clone.Certificates[serial] = cloneCertificateRecord(record)
	}
	return clone
}

func cloneCertificateRecord(record CertificateRecord) CertificateRecord {
	if record.RevokedAt != nil {
		revokedAt := *record.RevokedAt
		record.RevokedAt = &revokedAt
	}
	return record
}
