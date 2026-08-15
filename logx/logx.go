package logx

import (
	"fmt"
	"log"
	"os"
	"strings"
)

// Level 日志级别。
type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

var (
	std          = log.New(os.Stdout, "", log.Ltime|log.Lmicroseconds)
	currentLevel = LevelInfo
)

func init() {
	switch strings.ToLower(os.Getenv("REQTAP_LOG_LEVEL")) {
	case "debug":
		currentLevel = LevelDebug
	case "info":
		currentLevel = LevelInfo
	case "warn":
		currentLevel = LevelWarn
	case "error":
		currentLevel = LevelError
	default:
		currentLevel = LevelInfo
	}
}

// SetLevel 设置全局日志级别，低于该级别的日志不会输出。
func SetLevel(l Level) {
	currentLevel = l
}

// Debugf 输出调试日志（默认不显示）。
func Debugf(tag, format string, args ...interface{}) {
	logAt(LevelDebug, tag, format, args...)
}

// Infof 输出普通信息日志。
func Infof(tag, format string, args ...interface{}) {
	logAt(LevelInfo, tag, format, args...)
}

// Warnf 输出警告日志。
func Warnf(tag, format string, args ...interface{}) {
	logAt(LevelWarn, tag, format, args...)
}

// Errorf 输出错误日志。
func Errorf(tag, format string, args ...interface{}) {
	logAt(LevelError, tag, format, args...)
}

// Fatalf 输出致命错误日志并退出进程。
func Fatalf(tag, format string, args ...interface{}) {
	logAt(LevelFatal, tag, format, args...)
	os.Exit(1)
}

func logAt(l Level, tag, format string, args ...interface{}) {
	if l < currentLevel {
		return
	}
	prefix := fmt.Sprintf("[%s] [%s] ", levelName(l), tag)
	std.Printf(prefix+format, args...)
}

func levelName(l Level) string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	case LevelFatal:
		return "FATAL"
	default:
		return "INFO"
	}
}
