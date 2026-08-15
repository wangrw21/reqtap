package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// LogConfig 日志白名单与开关配置。
type LogConfig struct {
	Enabled  bool     `json:"enabled"`
	Patterns []string `json:"patterns"`
}

// AccessLogger 将匹配白名单的请求记录写入日志文件。
// 白名单使用 SQL LIKE 风格：% 匹配任意字符序列，无 % 则为精确匹配。
// Patterns 为空时记录所有请求。
type AccessLogger struct {
	mu           sync.Mutex
	cfg          LogConfig
	settingsPath string
	logPath      string
	file         *os.File
}

func NewAccessLogger(settingsPath, logPath string) *AccessLogger {
	l := &AccessLogger{
		settingsPath: settingsPath,
		logPath:      logPath,
		cfg: LogConfig{
			Enabled:  false,
			Patterns: nil,
		},
	}
	l.load()
	return l
}

// GetConfig 返回配置副本。
func (l *AccessLogger) GetConfig() LogConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return cloneLogConfig(l.cfg)
}

// SetConfig 更新并持久化日志配置。
func (l *AccessLogger) SetConfig(cfg LogConfig) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	cfg.Patterns = normalizePatterns(cfg.Patterns)
	l.cfg = cfg
	return l.saveLocked()
}

func (l *AccessLogger) SetEnabled(enabled bool) error {
	cfg := l.GetConfig()
	cfg.Enabled = enabled
	return l.SetConfig(cfg)
}

func (l *AccessLogger) SetPatterns(patterns []string) error {
	cfg := l.GetConfig()
	cfg.Patterns = normalizePatterns(patterns)
	return l.SetConfig(cfg)
}

func (l *AccessLogger) Enabled() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.Enabled
}

func (l *AccessLogger) Patterns() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return clonePatterns(l.cfg.Patterns)
}

func (l *AccessLogger) LogFile() string {
	return l.logPath
}

// Log 在开启日志且 URL 命中白名单时，将一条请求记录追加写入日志文件。
func (l *AccessLogger) Log(entry *TrafficEntry) error {
	if entry == nil {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.cfg.Enabled {
		return nil
	}
	if !matchesWhitelist(l.cfg.Patterns, entry.URL) {
		return nil
	}

	f, err := l.openFileLocked()
	if err != nil {
		return err
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal entry: %w", err)
	}
	data = append(data, '\n')

	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write log: %w", err)
	}
	return nil
}

func (l *AccessLogger) openFileLocked() (*os.File, error) {
	if l.file != nil {
		return l.file, nil
	}
	if err := os.MkdirAll(filepath.Dir(l.logPath), 0755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}
	f, err := os.OpenFile(l.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	l.file = f
	return f, nil
}

// load 从磁盘加载配置；文件不存在时使用默认配置。
func (l *AccessLogger) load() {
	data, err := os.ReadFile(l.settingsPath)
	if err != nil {
		return
	}
	var cfg LogConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return
	}
	cfg.Patterns = normalizePatterns(cfg.Patterns)
	l.cfg = cfg
}

// saveLocked 将当前配置写入磁盘（调用方需持有锁）。
func (l *AccessLogger) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(l.settingsPath), 0755); err != nil {
		return fmt.Errorf("create settings dir: %w", err)
	}
	data, err := json.MarshalIndent(l.cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal log config: %w", err)
	}
	tmp := l.settingsPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return fmt.Errorf("write temp settings: %w", err)
	}
	if err := os.Rename(tmp, l.settingsPath); err != nil {
		return fmt.Errorf("rename settings: %w", err)
	}
	return nil
}

func normalizePatterns(patterns []string) []string {
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func clonePatterns(patterns []string) []string {
	if patterns == nil {
		return []string{}
	}
	return append([]string(nil), patterns...)
}

func cloneLogConfig(cfg LogConfig) LogConfig {
	cfg.Patterns = clonePatterns(cfg.Patterns)
	return cfg
}

// matchesWhitelist 判断 URL 是否命中白名单。
// 白名单为空时命中所有（记录所有请求）。
func matchesWhitelist(patterns []string, url string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if likeMatch(p, url) {
			return true
		}
	}
	return false
}

// likeMatch 实现 SQL LIKE 风格的模糊匹配：% 匹配任意字符序列。
func likeMatch(pattern, s string) bool {
	var b strings.Builder
	b.WriteString("^")
	parts := strings.Split(pattern, "%")
	for i, part := range parts {
		if i > 0 {
			b.WriteString(".*")
		}
		if part != "" {
			b.WriteString(regexp.QuoteMeta(part))
		}
	}
	b.WriteString("$")

	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(s)
}
