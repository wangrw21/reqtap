package proxy

import (
	"encoding/base64"
	"strings"

	"reqtap/store"
)

// isMediaContentType 判断 Content-Type 是否为可在前端直接预览的媒体类型。
func isMediaContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "video/")
}

// setResponseBody 根据响应 Content-Type 决定 body 的存储方式：
//   - 媒体类型：base64 编码存入 RespBodyBase64，RespBody 留空；
//   - 文本类型：保持原样存入 RespBody。
func setResponseBody(entry *store.TrafficEntry, contentType string, body []byte) {
	if isMediaContentType(contentType) {
		entry.RespBody = ""
		entry.RespBodyBase64 = base64.StdEncoding.EncodeToString(body)
		return
	}
	entry.RespBody = string(body)
}
