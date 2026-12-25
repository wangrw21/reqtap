package proxy

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"

	"reqtap/config"
	"reqtap/store"
)

// isMediaContentType 判断 Content-Type 是否为可在前端直接预览的媒体类型。
func isMediaContentType(ct string) bool {
	ct = contentTypeMIME(ct)
	return strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "video/")
}

func contentTypeMIME(ct string) string {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct
}

// setResponseBody 根据响应体内容与采集状态决定存储方式：
//   - 未完整采集：不保存残缺内容，明确标记并提供提示；
//   - 压缩内容无法解码：按二进制 base64 保存并提示，避免把压缩字节当文本显示；
//   - 媒体类型：base64 存入 RespBodyBase64，供前端预览；
//   - 二进制内容：base64 存入 RespBodyBase64 并标记 RespBodyBinary；
//   - 文本内容：按 Content-Type / BOM / HTML meta 声明的字符集解码为 UTF-8 存入 RespBody。
func setResponseBody(entry *store.TrafficEntry, contentType string, body []byte, complete bool, undecodedEncoding string) {
	entry.RespBody = ""
	entry.RespBodyBase64 = ""
	entry.RespBodyBinary = false
	entry.RespBodyIncomplete = false
	entry.RespBodyNotice = ""

	if !complete {
		entry.RespBodyIncomplete = true
		entry.RespBodyNotice = fmt.Sprintf("响应体超过当前正文上限（%d MB），未完整采集，无法显示完整内容；代理转发不受影响，可在「设置」中调整正文上限。", config.BodyLimitMB())
		return
	}

	if undecodedEncoding != "" {
		storeBinaryBody(entry, body, fmt.Sprintf("响应体压缩编码 %s 无法解码（压缩数据损坏或解压后超过正文上限），已按 base64 保存原始数据，避免按文本显示为乱码。", undecodedEncoding))
		return
	}

	if len(body) == 0 {
		return
	}

	if isMediaContentType(contentType) {
		entry.RespBodyBase64 = base64.StdEncoding.EncodeToString(body)
		return
	}

	if isBinaryContentType(contentType) || (looksBinary(body) && !hasUnicodeCharsetMarker(contentType, body)) {
		storeBinaryBody(entry, body, fmt.Sprintf("响应体为二进制内容（%d 字节，Content-Type: %s），已按 base64 保存，避免按文本显示为乱码，可下载查看。", len(body), displayContentType(contentType)))
		return
	}

	text, ok := decodeText(body, contentType)
	if !ok {
		storeBinaryBody(entry, body, fmt.Sprintf("响应体无法按文本解码（可能为二进制或非 UTF-8 编码，%d 字节），已按 base64 保存，避免按文本显示为乱码。", len(body)))
		return
	}
	entry.RespBody = text
}

func storeBinaryBody(entry *store.TrafficEntry, body []byte, notice string) {
	entry.RespBodyBase64 = base64.StdEncoding.EncodeToString(body)
	entry.RespBodyBinary = true
	entry.RespBodyNotice = notice
}

func displayContentType(ct string) string {
	ct = strings.TrimSpace(ct)
	if ct == "" {
		return "application/octet-stream"
	}
	return ct
}

func isBinaryContentType(ct string) bool {
	m := contentTypeMIME(ct)
	if m == "" {
		return false
	}
	switch m {
	case "application/octet-stream", "application/pdf", "application/zip",
		"application/gzip", "application/x-gzip", "application/x-tar",
		"application/x-7z-compressed", "application/x-rar-compressed",
		"application/x-bzip2", "application/wasm", "application/protobuf",
		"application/x-protobuf", "application/grpc", "application/msword",
		"application/vnd.ms-excel", "application/vnd.ms-powerpoint":
		return true
	}
	return strings.HasPrefix(m, "font/") || strings.HasPrefix(m, "application/vnd.openxmlformats-")
}

func isTextualContentType(ct string) bool {
	m := contentTypeMIME(ct)
	if strings.HasPrefix(m, "text/") {
		return true
	}
	switch m {
	case "application/json", "application/xml", "application/javascript",
		"application/x-javascript", "application/ecmascript",
		"application/x-www-form-urlencoded", "application/xhtml+xml",
		"application/x-ndjson", "application/ld+json", "application/graphql":
		return true
	}
	return strings.HasSuffix(m, "+json") || strings.HasSuffix(m, "+xml")
}

func looksBinary(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	controls := 0
	for _, b := range body {
		if b == 0 {
			return true
		}
		if b < 0x09 || (b > 0x0d && b < 0x20) {
			controls++
		}
	}
	return controls*100 > len(body)*10
}

var charsetParamRe = regexp.MustCompile(`(?i)charset\s*=\s*["']?\s*([a-z0-9_-]+)`)

func hasUnicodeCharsetMarker(contentType string, body []byte) bool {
	if bytes.HasPrefix(body, []byte{0xFF, 0xFE}) || bytes.HasPrefix(body, []byte{0xFE, 0xFF}) {
		return true
	}
	cs := declaredCharset(contentType, nil)
	return strings.HasPrefix(cs, "utf-16") || strings.HasPrefix(cs, "utf-32")
}

func declaredCharset(contentType string, body []byte) string {
	if _, params, err := mime.ParseMediaType(contentType); err == nil {
		if cs := normalizeCharset(params["charset"]); cs != "" {
			return cs
		}
	} else if m := charsetParamRe.FindStringSubmatch(contentType); len(m) > 1 {
		if cs := normalizeCharset(m[1]); cs != "" {
			return cs
		}
	}
	if len(body) > 0 {
		// HTML/XML 中声明的 charset（只看前 4096 字节），避免误扫普通文本/JSON
		ct := contentTypeMIME(contentType)
		head := body
		if len(head) > 4096 {
			head = head[:4096]
		}
		looksMarkup := strings.Contains(ct, "html") || strings.Contains(ct, "xml") ||
			(ct == "" && bytes.HasPrefix(bytes.TrimSpace(head), []byte("<")))
		if looksMarkup {
			if m := charsetParamRe.FindSubmatch(head); len(m) > 1 {
				if cs := normalizeCharset(string(m[1])); cs != "" {
					return cs
				}
			}
		}
	}
	return ""
}

func normalizeCharset(cs string) string {
	cs = strings.ToLower(strings.TrimSpace(strings.Trim(cs, "\"'")))
	cs = strings.ReplaceAll(cs, "_", "-")
	switch cs {
	case "utf8":
		return "utf-8"
	case "utf16":
		return "utf-16"
	case "utf16le":
		return "utf-16le"
	case "utf16be":
		return "utf-16be"
	case "gb2312", "gbk", "x-gbk", "cp936", "ms936", "windows-936":
		return "gb18030"
	case "gb-2312", "gb-18030":
		return "gb18030"
	case "big-5", "cp950":
		return "big5"
	case "shift-jis", "sjis", "x-sjis", "ms-kanji", "windows-31j", "cp932":
		return "shift_jis"
	case "euc-jp", "x-euc-jp":
		return "euc-jp"
	case "euc-kr", "ks-c-5601-1987", "cp949":
		return "euc-kr"
	case "latin1", "latin-1", "iso8859-1", "iso-8859-1":
		return "iso-8859-1"
	case "cp1252":
		return "windows-1252"
	case "cp1251":
		return "windows-1251"
	case "cp1250":
		return "windows-1250"
	case "koi8r":
		return "koi8-r"
	}
	return cs
}

func decoderForCharset(cs string) encoding.Encoding {
	switch cs {
	case "gb18030":
		return simplifiedchinese.GB18030
	case "big5":
		return traditionalchinese.Big5
	case "shift_jis":
		return japanese.ShiftJIS
	case "euc-jp":
		return japanese.EUCJP
	case "iso-2022-jp":
		return japanese.ISO2022JP
	case "euc-kr":
		return korean.EUCKR
	case "windows-1252":
		return charmap.Windows1252
	case "windows-1251":
		return charmap.Windows1251
	case "windows-1250":
		return charmap.Windows1250
	case "windows-1253":
		return charmap.Windows1253
	case "windows-1254":
		return charmap.Windows1254
	case "windows-1255":
		return charmap.Windows1255
	case "windows-1256":
		return charmap.Windows1256
	case "windows-1257":
		return charmap.Windows1257
	case "windows-1258":
		return charmap.Windows1258
	case "iso-8859-1":
		return charmap.ISO8859_1
	case "iso-8859-2":
		return charmap.ISO8859_2
	case "iso-8859-5":
		return charmap.ISO8859_5
	case "iso-8859-7":
		return charmap.ISO8859_7
	case "iso-8859-9":
		return charmap.ISO8859_9
	case "koi8-r":
		return charmap.KOI8R
	case "utf-16le":
		return unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)
	case "utf-16be":
		return unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)
	case "utf-16":
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	}
	return nil
}

func decodeText(body []byte, contentType string) (string, bool) {
	if len(body) == 0 {
		return "", true
	}

	// BOM 优先
	switch {
	case bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}):
		rest := body[3:]
		if !utf8.Valid(rest) {
			return "", false
		}
		return string(rest), true
	case bytes.HasPrefix(body, []byte{0xFF, 0xFE}):
		return decodeWithEncoding(body, unicode.UTF16(unicode.LittleEndian, unicode.UseBOM))
	case bytes.HasPrefix(body, []byte{0xFE, 0xFF}):
		return decodeWithEncoding(body, unicode.UTF16(unicode.BigEndian, unicode.UseBOM))
	}

	cs := declaredCharset(contentType, body)
	if cs != "" && cs != "utf-8" {
		enc := decoderForCharset(cs)
		if enc == nil {
			return "", false
		}
		return decodeWithEncoding(body, enc)
	}

	if utf8.Valid(body) {
		return string(body), true
	}

	// 声明为 UTF-8 但字节非法，或明显是文本却未声明字符集：不猜测二进制，
	// 对文本类型尝试常见的 GB18030 回退，避免中文站点显示乱码。
	if cs == "utf-8" {
		return "", false
	}
	if isTextualContentType(contentType) {
		if text, ok := decodeWithEncoding(body, simplifiedchinese.GB18030); ok {
			return text, true
		}
	}
	return "", false
}

func decodeWithEncoding(body []byte, enc encoding.Encoding) (string, bool) {
	out, _, err := transform.Bytes(enc.NewDecoder(), body)
	if err != nil || !utf8.Valid(out) {
		return "", false
	}
	return strings.TrimPrefix(string(out), "\uFEFF"), true
}
