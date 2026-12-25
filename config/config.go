package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	DefaultProxyAddr    = "0.0.0.0:9090"
	DefaultAPIAddr      = "0.0.0.0:9091"
	DefaultCRLURL       = "http://127.0.0.1:9091/api/ca/crl"
	MaxBodySize         = 10 * 1024 * 1024 // 10MB
	HookBodyLimit       = 5 * 1024 * 1024  // 5MB, larger bodies skip hook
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
}

var (
	instance *Config
	once     sync.Once
)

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
		}
	})
	return instance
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
