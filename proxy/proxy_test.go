package proxy

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"testing"

	"reqtap/config"
	"reqtap/hook"
	"reqtap/store"
)

func TestCaptureBodyPreservesOversizedRemainder(t *testing.T) {
	const limit = 4
	body := []byte("complete download")

	captured, complete, replay, err := captureBody(bytes.NewReader(body), limit)
	if err != nil {
		t.Fatalf("captureBody() error = %v", err)
	}
	if complete {
		t.Fatal("captureBody() complete = true, want false")
	}
	if string(captured) != string(body[:limit]) {
		t.Fatalf("captured = %q, want %q", captured, body[:limit])
	}
	got, err := io.ReadAll(replay)
	if err != nil {
		t.Fatalf("read replay body: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("replayed body = %q, want %q", got, body)
	}
}

func TestCaptureResponseDoesNotTruncateLargeBody(t *testing.T) {
	originalLimit := config.BodyLimitMB()
	if err := config.SetBodyLimitMB(config.MinBodyLimitMB); err != nil {
		t.Fatalf("set test body limit: %v", err)
	}
	t.Cleanup(func() {
		if err := config.SetBodyLimitMB(originalLimit); err != nil {
			t.Errorf("restore body limit: %v", err)
		}
	})

	body := bytes.Repeat([]byte("x"), int(config.BodyLimitBytes()+1))
	resp := &http.Response{
		StatusCode:    http.StatusOK,
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	proxy := &Proxy{engine: hook.NewEngine()}
	proxy.captureResponse(resp, &http.Request{}, &store.TrafficEntry{})

	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read forwarded response: %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("forwarded response length = %d, want %d", len(got), len(body))
	}
	if resp.ContentLength != int64(len(body)) {
		t.Fatalf("content length = %d, want %d", resp.ContentLength, len(body))
	}
}

func TestWriteResponseToTLSStreamsUnknownLengthBody(t *testing.T) {
	server, client := net.Pipe()
	body := bytes.Repeat([]byte("download"), 1024)
	writeErr := make(chan error, 1)
	go func() {
		writeErr <- writeResponseToTLS(server, &http.Response{
			StatusCode:    http.StatusOK,
			Header:        make(http.Header),
			Body:          io.NopCloser(bytes.NewReader(body)),
			ContentLength: -1,
		})
		server.Close()
	}()

	resp, err := http.ReadResponse(bufio.NewReader(client), &http.Request{Method: http.MethodGet})
	if err != nil {
		client.Close()
		t.Fatalf("read response: %v", err)
	}
	got, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	client.Close()
	if readErr != nil {
		t.Fatalf("read response body: %v", readErr)
	}
	if err := <-writeErr; err != nil {
		t.Fatalf("writeResponseToTLS() error = %v", err)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("response body length = %d, want %d", len(got), len(body))
	}
}
