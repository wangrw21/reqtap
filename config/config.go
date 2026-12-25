package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	DefaultProxyAddr    = "0.0.0.0:9090"
	DefaultAPIAddr      = "0.0.0.0:9091"
	DefaultCRLURL       = "http://127.0.0.1:9091/api/ca/crl"
	MaxBodySize         = 10 * 1024 * 1024 // 10MB
	DefaultBodyLimitMB  = 5
	MinBodyLimitMB      = 1
	MaxBodyLimitMB      = 256
	MaxTrafficEntries   = 1000
	TrafficPushInterval = 100 // ms
)

type Config struct {
	ProxyAddr        string
	APIAddr          string
	CRLURL           string
	DataDir          string
	RulesFile        string
	CADir            string
	CACertFile       string
	CAKeyFile        string
	CertificatesFile string
	LogDir           string
	LogFile          string
	LogSettingsFile  string
	SettingsFile     string
}

var (
	instance  *Config
	once      sync.Once
	settings  sync.Mutex
	bodyLimit atomic.Int64
)

func init() {
	bodyLimit.Store(DefaultBodyLimitMB)
}

func Get() *Config {
	once.Do(func() {
		baseDir := executableDir()
		dataDir := filepath.Join(baseDir, "data")
		caDir := filepath.Join(dataDir, "ca")
		logDir := filepath.Join(baseDir, "logs")
		crlURL := strings.TrimSpace(os.Getenv("REQTAP_CRL_URL"))
		if crlURL == "" {
			crlURL = DefaultCRLURL
		}
		instance = &Config{
			ProxyAddr:        DefaultProxyAddr,
			APIAddr:          DefaultAPIAddr,
			CRLURL:           crlURL,
			DataDir:          dataDir,
			RulesFile:        filepath.Join(dataDir, "rules.json"),
			CADir:            caDir,
			CACertFile:       filepath.Join(caDir, "ca.crt"),
			CAKeyFile:        filepath.Join(caDir, "ca.key"),
			CertificatesFile: filepath.Join(caDir, "certificates.json"),
			LogDir:           logDir,
			LogFile:          filepath.Join(logDir, "app.log"),
			LogSettingsFile:  filepath.Join(dataDir, "logging.json"),
			SettingsFile:     filepath.Join(dataDir, "settings.json"),
		}
	})
	return instance
}

func BodyLimitMB() int64 {
	return bodyLimit.Load()
}

func BodyLimitBytes() int64 {
	return BodyLimitMB() * 1024 * 1024
}

func LoadBodyLimit() error {
	settings.Lock()
	defer settings.Unlock()
	limitMB, err := readBodyLimit(Get().SettingsFile)
	if err != nil {
		return err
	}
	bodyLimit.Store(limitMB)
	return nil
}

func SetBodyLimitMB(limitMB int64) error {
	if err := validateBodyLimit(limitMB); err != nil {
		return err
	}
	settings.Lock()
	defer settings.Unlock()
	if err := writeBodyLimit(Get().SettingsFile, limitMB); err != nil {
		return err
	}
	bodyLimit.Store(limitMB)
	return nil
}

func readBodyLimit(path string) (int64, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultBodyLimitMB, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read settings: %w", err)
	}

	var settings struct {
		BodyLimitMB int64 `json:"body_limit_mb"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return 0, fmt.Errorf("parse settings: %w", err)
	}
	if err := validateBodyLimit(settings.BodyLimitMB); err != nil {
		return 0, err
	}
	return settings.BodyLimitMB, nil
}

func writeBodyLimit(path string, limitMB int64) error {
	data, err := json.Marshal(struct {
		BodyLimitMB int64 `json:"body_limit_mb"`
	}{BodyLimitMB: limitMB})
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace settings: %w", err)
	}
	return nil
}

func validateBodyLimit(limitMB int64) error {
	if limitMB < MinBodyLimitMB || limitMB > MaxBodyLimitMB {
		return fmt.Errorf("body limit must be between %d and %d MB", MinBodyLimitMB, MaxBodyLimitMB)
	}
	return nil
}

// executableDir 返回可执行文件所在目录；获取失败时回退到当前工作目录。
// 这样无论从哪个目录启动，data/logs 都固定在 exe 旁边，避免换目录后丢失 CA。
func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	return filepath.Dir(exe)
}
