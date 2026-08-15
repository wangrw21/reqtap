//go:build windows

package cert

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"reqtap/logx"
)

// installCA 在 Windows 上将 CA 证书安装到受信任的根证书颁发机构。
// 策略：
//  1. 先尝试 LocalMachine\Root（全机生效，需管理员）
//  2. 失败则退到 CurrentUser\Root（仅当前用户，Edge/Chrome 可用）
//
// 返回人类可读的安装结果。
func installCA(certPEM []byte) string {
	// 先将 PEM 写入临时文件，certutil 从文件读取比从管道更可靠
	tmpDir := os.TempDir()
	tmpFile := filepath.Join(tmpDir, "reqtap-ca-temp.crt")
	if err := os.WriteFile(tmpFile, certPEM, 0644); err != nil {
		return fmt.Sprintf("写入临时证书失败: %v", err)
	}
	defer os.Remove(tmpFile)

	// 检查是否已经安装
	if alreadyInstalled(certPEM) {
		return "CA 证书已在受信任根中，无需重复安装"
	}

	// 策略 1：certutil 直接写 LocalMachine\Root
	cmd := exec.Command("certutil", "-addstore", "-f", "Root", tmpFile)
	output, err := cmd.CombinedOutput()
	if err == nil {
		logx.Infof("CertInstall", "LocalMachine\\Root 安装成功")
		return "已安装到 LocalMachine\\Root（全机生效）"
	}
	logx.Warnf("CertInstall", "LocalMachine 安装失败 (可能需要管理员): %s", string(output))

	// 策略 2：用 RunAs 提权重试 LocalMachine\Root
	cmd = exec.Command("certutil", "-addstore", "-f", "Root", tmpFile)
	cmd = exec.Command("powershell", "-Command",
		fmt.Sprintf("Start-Process certutil -ArgumentList '-addstore','-f','Root','%s' -Verb RunAs -Wait -WindowStyle Hidden", tmpFile))
	output, err = cmd.CombinedOutput()
	if err == nil {
		logx.Infof("CertInstall", "通过 UAC 提权安装到 LocalMachine\\Root 成功")
		return "已通过 UAC 提权安装到 LocalMachine\\Root（全机生效）"
	}
	logx.Warnf("CertInstall", "UAC 提权安装失败: %s", string(output))

	// 策略 3：CurrentUser\Root（不需要管理员）——Edge/Chrome 也可使用
	cmd = exec.Command("certutil", "-user", "-addstore", "-f", "Root", tmpFile)
	output, err = cmd.CombinedOutput()
	if err == nil {
		logx.Infof("CertInstall", "CurrentUser\\Root 安装成功")
		return "已安装到 CurrentUser\\Root（当前用户，Edge/Chrome 可用）"
	}
	logx.Warnf("CertInstall", "CurrentUser 安装失败: %s", string(output))

	// 所有策略都失败，返回手动安装指引
	return fmt.Sprintf(
		"自动安装失败。请手动安装 CA 证书：\n"+
			"  1. 以管理员身份打开 PowerShell\n"+
			"  2. 执行: Import-Certificate -FilePath '%s' -CertStoreLocation Cert:\\LocalMachine\\Root\n"+
			"  错误详情: %s",
		tmpFile, string(output),
	)
}

// alreadyInstalled 检查当前 CA 证书是否已经安装在受信任根中。
// 通过 SHA1 指纹比对，避免同名旧 CA 导致误判为“已安装”。
func alreadyInstalled(certPEM []byte) bool {
	hash := certThumbprint(certPEM)
	if hash == "" {
		return false
	}

	// 同时检查 LocalMachine 和 CurrentUser 两个 Root 存储。
	for _, args := range [][]string{
		{"-store", "Root"},
		{"-user", "-store", "Root"},
	} {
		cmd := exec.Command("certutil", args...)
		if output, err := cmd.CombinedOutput(); err == nil {
			if containsHash(string(output), hash) {
				return true
			}
		}
	}
	return false
}

// certThumbprint 计算证书的 SHA1 指纹（与 certutil 显示格式一致，无空格大写十六进制）。
func certThumbprint(certPEM []byte) string {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return ""
	}
	sum := sha1.Sum(block.Bytes)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// containsHash 忽略空格和大小写，检查 certutil 输出中是否包含指定指纹。
func containsHash(output, hash string) bool {
	normalized := strings.ToUpper(strings.ReplaceAll(output, " ", ""))
	return strings.Contains(normalized, hash)
}
