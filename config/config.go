package config

import (
	"os"
	"path/filepath"
	"sync"
)

const (
	DefaultProxyAddr = "127.0.0.1:9090"
	DefaultAPIAddr   = "127.0.0.1:9091"
	MaxBodySize      = 10 * 1024 * 1024  // 10MB
	HookBodyLimit    = 5 * 1024 * 1024   // 5MB, larger bodies skip hook
	MaxTrafficEntries = 1000
	TrafficPushInterval = 100 // ms
)

type Config struct {
	ProxyAddr        string
	APIAddr          string
	DataDir          string
	RulesFile        string
	CADir            string
	CACertFile       string
	CAKeyFile        string
}

var (
	instance *Config
	once     sync.Once
)

func Get() *Config {
	once.Do(func() {
		wd, _ := os.Getwd()
		dataDir := filepath.Join(wd, "data")
		caDir := filepath.Join(dataDir, "ca")
		instance = &Config{
			ProxyAddr:  DefaultProxyAddr,
			APIAddr:    DefaultAPIAddr,
			DataDir:    dataDir,
			RulesFile:  filepath.Join(dataDir, "rules.json"),
			CADir:      caDir,
			CACertFile: filepath.Join(caDir, "ca.crt"),
			CAKeyFile:  filepath.Join(caDir, "ca.key"),
		}
	})
	return instance
}
