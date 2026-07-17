//go:build !windows

package cert

// installCA 在非 Windows 平台返回手动安装指引。
func installCA(certPEM []byte) string {
	return "请手动将 CA 证书添加到系统受信任根证书存储中"
}
