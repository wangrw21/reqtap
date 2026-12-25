package proxy

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"reqtap/config"
	"reqtap/hook"
	"reqtap/store"
)

func TestSetResponseBodyDecodesGBKCharset(t *testing.T) {
	// "中文" 的 GBK 编码
	body := []byte{0xD6, 0xD0, 0xCE, 0xC4}
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "text/plain; charset=gbk", body, true, "")
	if entry.RespBody != "中文" {
		t.Fatalf("RespBody = %q, want 中文", entry.RespBody)
	}
	if entry.RespBodyBase64 != "" || entry.RespBodyBinary {
		t.Fatalf("GBK text should be decoded as text, got base64/binary flags")
	}
}

func TestSetResponseBodyDetectsHTMLMetaCharset(t *testing.T) {
	body := append([]byte("<html><head><meta charset=\"gbk\"></head><body>"), 0xD6, 0xD0, 0xCE, 0xC4)
	body = append(body, []byte("</body></html>")...)
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "text/html", body, true, "")
	if !strings.Contains(entry.RespBody, "中文") {
		t.Fatalf("RespBody = %q, want contains 中文", entry.RespBody)
	}
}

func TestSetResponseBodyStoresBinaryAsBase64(t *testing.T) {
	body := []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0x01, 0x02, 0x03}
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "application/octet-stream", body, true, "")
	if entry.RespBody != "" {
		t.Fatalf("binary body should not be stored as text, got %q", entry.RespBody)
	}
	if entry.RespBodyBase64 == "" || !entry.RespBodyBinary {
		t.Fatalf("binary body should be base64 stored with binary flag")
	}
	if entry.RespBodyNotice == "" {
		t.Fatal("binary body should have explanatory notice")
	}
}

func TestSetResponseBodyIncompleteShowsNotice(t *testing.T) {
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "application/json", []byte("partial"), false, "")
	if !entry.RespBodyIncomplete {
		t.Fatal("incomplete body should be marked")
	}
	if entry.RespBody != "" || entry.RespBodyBase64 != "" {
		t.Fatal("incomplete body should not be displayed as content")
	}
	if entry.RespBodyNotice == "" {
		t.Fatal("incomplete body should have notice")
	}
}

func TestSetResponseBodyUndecodedCompressionIsBinary(t *testing.T) {
	compressed := []byte{0x1f, 0x8b, 0x08, 0x00, 0xff, 0xff}
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "application/json", compressed, true, "br")
	if entry.RespBody != "" || !entry.RespBodyBinary || entry.RespBodyBase64 == "" {
		t.Fatalf("undecoded compressed body should be stored as binary, got %+v", entry)
	}
	if !strings.Contains(entry.RespBodyNotice, "br") {
		t.Fatalf("notice should mention encoding, got %q", entry.RespBodyNotice)
	}
}

func TestDecodeBodyForStorageGzip(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	resp := &http.Response{Header: http.Header{"Content-Encoding": []string{"gzip"}}}
	decoded, failed := decodeBodyForStorage(resp, buf.Bytes())
	if failed != "" {
		t.Fatalf("decode failed = %q", failed)
	}
	if string(decoded) != "hello" {
		t.Fatalf("decoded = %q, want hello", decoded)
	}
	if resp.Header.Get("Content-Encoding") != "" {
		t.Fatal("Content-Encoding should be removed after decoding")
	}
}

func TestDecodeBodyForStorageRejectsUnknownEncoding(t *testing.T) {
	resp := &http.Response{Header: http.Header{"Content-Encoding": []string{"br"}}}
	body := []byte{0x01, 0x02, 0x03}
	decoded, failed := decodeBodyForStorage(resp, body)
	if failed != "br" {
		t.Fatalf("failed = %q, want br", failed)
	}
	if !bytes.Equal(decoded, body) {
		t.Fatalf("original compressed bytes should be returned unchanged")
	}
}

func TestDecodeBodyForStorageRejectsCorruptGzip(t *testing.T) {
	resp := &http.Response{Header: http.Header{"Content-Encoding": []string{"gzip"}}}
	body := []byte("not gzip at all")
	decoded, failed := decodeBodyForStorage(resp, body)
	if failed != "gzip" {
		t.Fatalf("failed = %q, want gzip", failed)
	}
	if !bytes.Equal(decoded, body) {
		t.Fatal("original compressed bytes should be returned unchanged")
	}
}

func TestCaptureResponseCorruptGzipKeepsForwardingAndMarksBinary(t *testing.T) {
	raw := []byte{0x1f, 0x8b, 0x08, 0x00, 0x01, 0x02, 0x03}
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type":     []string{"application/json"},
			"Content-Encoding": []string{"gzip"},
		},
		Body:          io.NopCloser(bytes.NewReader(raw)),
		ContentLength: int64(len(raw)),
	}
	entry := &store.TrafficEntry{}
	proxy := &Proxy{engine: hook.NewEngine()}
	proxy.captureResponse(resp, httptest.NewRequest(http.MethodGet, "http://example.com/test", nil), entry)

	if !entry.RespBodyBinary || entry.RespBody != "" || entry.RespBodyBase64 == "" {
		t.Fatalf("corrupt gzip should be stored as binary, got %+v", entry)
	}
	if !strings.Contains(entry.RespBodyNotice, "gzip") {
		t.Fatalf("notice = %q, want mention gzip", entry.RespBodyNotice)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read forwarded body: %v", err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("forwarded body changed: got %x, want %x", got, raw)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip preserved", resp.Header.Get("Content-Encoding"))
	}
}

func TestCaptureResponseOversizedMarksIncompleteAndForwardsAll(t *testing.T) {
	originalLimit := config.BodyLimitMB()
	if err := config.SetBodyLimitMB(config.MinBodyLimitMB); err != nil {
		t.Fatalf("set test body limit: %v", err)
	}
	t.Cleanup(func() {
		if err := config.SetBodyLimitMB(originalLimit); err != nil {
			t.Errorf("restore body limit: %v", err)
		}
	})

	body := bytes.Repeat([]byte("a"), int(config.BodyLimitBytes()+10))
	resp := &http.Response{
		StatusCode:    http.StatusOK,
		Header:        http.Header{"Content-Type": []string{"text/plain"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	entry := &store.TrafficEntry{}
	proxy := &Proxy{engine: hook.NewEngine()}
	proxy.captureResponse(resp, &http.Request{}, entry)

	if !entry.RespBodyIncomplete || entry.RespBody != "" || entry.RespBodyNotice == "" {
		t.Fatalf("oversized body should be marked incomplete with notice, got %+v", entry)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read forwarded body: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("forwarded body length = %d, want %d", len(got), len(body))
	}
}

func TestSetResponseBodyPlainTextUTF8DisplaysAsText(t *testing.T) {
	body := []byte("你好，ReqTap UTF-8 文本")
	entry := &store.TrafficEntry{}
	setResponseBody(entry, "text/plain; charset=utf-8", body, true, "")
	if entry.RespBody != string(body) {
		t.Fatalf("RespBody = %q, want %q", entry.RespBody, string(body))
	}
	if entry.RespBodyBase64 != "" || entry.RespBodyBinary || entry.RespBodyIncomplete {
		t.Fatalf("utf-8 text should be stored as plain text, got %+v", entry)
	}
}

func TestCaptureResponsePlainTextUTF8GzipDisplaysAsText(t *testing.T) {
	body := []byte("plain text response 中文")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type":     []string{"text/plain; charset=utf-8"},
			"Content-Encoding": []string{"gzip"},
		},
		Body:          io.NopCloser(bytes.NewReader(buf.Bytes())),
		ContentLength: int64(buf.Len()),
	}
	entry := &store.TrafficEntry{}
	proxy := &Proxy{engine: hook.NewEngine()}
	proxy.captureResponse(resp, httptest.NewRequest(http.MethodGet, "http://example.com/text", nil), entry)

	if entry.RespBody != string(body) {
		t.Fatalf("RespBody = %q, want %q, entry=%+v", entry.RespBody, string(body), entry)
	}
	if entry.RespBodyBinary || entry.RespBodyBase64 != "" {
		t.Fatalf("utf-8 gzip text should display as text, got %+v", entry)
	}
}
