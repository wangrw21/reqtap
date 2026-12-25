package api

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"reqtap/store"
)

func TestTrafficResponseBodyReturnsExactBinaryBytes(t *testing.T) {
	// 模拟 PE/exe 头及任意二进制字节（含 NUL、0xFF 等）
	raw := []byte{0x4D, 0x5A, 0x90, 0x00, 0x03, 0x00, 0x00, 0x00, 0xFF, 0x7F, 0x80, 0x0A}
	entry := &store.TrafficEntry{
		ID:             "traf_bin",
		URL:            "https://example.com/downloads/setup.exe",
		RespHeaders:    map[string]string{"Content-Type": "application/vnd.microsoft.portable-executable"},
		RespBodyBase64: base64.StdEncoding.EncodeToString(raw),
		RespBodyBinary: true,
	}
	trafficStore := store.NewTrafficStore(10)
	trafficStore.Add(entry)
	server := &Server{trafficStore: trafficStore}

	request := httptest.NewRequest(http.MethodGet, "/api/traffic/traf_bin/response-body?download=1", nil)
	response := httptest.NewRecorder()
	server.handleTrafficDetail(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if !bytes.Equal(response.Body.Bytes(), raw) {
		t.Fatalf("body = %x, want exact original bytes %x", response.Body.Bytes(), raw)
	}
	if got := response.Header().Get("Content-Type"); got != "application/vnd.microsoft.portable-executable" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header().Get("Content-Disposition"); got != `attachment; filename="setup.exe"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if got := response.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty", got)
	}
}

func TestTrafficResponseBodyIncompleteReturnsNotFound(t *testing.T) {
	entry := &store.TrafficEntry{
		ID:                 "traf_inc",
		URL:                "https://example.com/huge.bin",
		RespBodyIncomplete: true,
		RespBodyNotice:     "too large",
	}
	trafficStore := store.NewTrafficStore(10)
	trafficStore.Add(entry)
	server := &Server{trafficStore: trafficStore}

	request := httptest.NewRequest(http.MethodGet, "/api/traffic/traf_inc/response-body", nil)
	response := httptest.NewRecorder()
	server.handleTrafficDetail(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
}
