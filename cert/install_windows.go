//go:build windows

package cert

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

// installCA 在 Windows 上将 CA 证书安装到受信任的根证书颁发机构。
// 策略：
//   1. 先尝试 LocalMachine\Root（全机生效，需管理员）
//   2. 失败则退到 CurrentUser\Root（仅当前用户，Edge/Chrome 可用）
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
		log.Printf("[CertInstall] LocalMachine\\Root 安装成功")
		return "已安装到 LocalMachine\\Root（全机生效）"
	}
	log.Printf("[CertInstall] LocalMachine 安装失败 (可能需要管理员): %s", string(output))

	// 策略 2：用 RunAs 提权重试 LocalMachine\Root
	cmd = exec.Command("certutil", "-addstore", "-f", "Root", tmpFile)
	cmd = exec.Command("powershell", "-Command",
		fmt.Sprintf("Start-Process certutil -ArgumentList '-addstore','-f','Root','%s' -Verb RunAs -Wait -WindowStyle Hidden", tmpFile))
	output, err = cmd.CombinedOutput()
	if err == nil {
		log.Printf("[CertInstall] 通过 UAC 提权安装到 LocalMachine\\Root 成功")
		return "已通过 UAC 提权安装到 LocalMachine\\Root（全机生效）"
	}
	log.Printf("[CertInstall] UAC 提权安装失败: %s", string(output))

	// 策略 3：CurrentUser\Root（不需要管理员）——Edge/Chrome 也可使用
	cmd = exec.Command("certutil", "-user", "-addstore", "-f", "Root", tmpFile)
	output, err = cmd.CombinedOutput()
	if err == nil {
		log.Printf("[CertInstall] CurrentUser\\Root 安装成功")
		return "已安装到 CurrentUser\\Root（当前用户，Edge/Chrome 可用）"
	}
	log.Printf("[CertInstall] CurrentUser 安装失败: %s", string(output))

	// 所有策略都失败，返回手动安装指引
	return fmt.Sprintf(
		"自动安装失败。请手动安装 CA 证书：\n"+
			"  1. 以管理员身份打开 PowerShell\n"+
			"  2. 执行: Import-Certificate -FilePath '%s' -CertStoreLocation Cert:\\LocalMachine\\Root\n"+
			"  错误详情: %s",
		tmpFile, string(output),
	)
}

// alreadyInstalled 检查 CA 证书是否已经在受信任的根证书存储中。
func alreadyInstalled(certPEM []byte) bool {
	// 使用 certutil -verifystore 检查
	// 简单方案：通过 certutil -store Root 搜索 "ReqTap" 字符串
	cmd := exec.Command("certutil", "-store", "Root")
	output, err := cmd.CombinedOutput()
	if err != nil {
		cmd = exec.Command("certutil", "-user", "-store", "Root")
		output, err = cmd.CombinedOutput()
	}
	if err == nil {
		return containsReqTap(string(output))
	}
	return false
}

func containsReqTap(s string) bool {
	return len(s) > 0 && (containsStr(s, "ReqTap") || containsStr(s, "Reqtab"))
}

func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
