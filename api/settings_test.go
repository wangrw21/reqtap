package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"reqtap/config"
)

func TestHandleSettings(t *testing.T) {
	original := config.BodyLimitMB()
	t.Cleanup(func() {
		if err := config.SetBodyLimitMB(original); err != nil {
			t.Errorf("restore body limit: %v", err)
		}
	})

	server := &Server{}
	put := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"body_limit_mb":24}`))
	put.Header.Set("Content-Type", "application/json")
	putResponse := httptest.NewRecorder()
	server.handleSettings(putResponse, put)
	if putResponse.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want %d: %s", putResponse.Code, http.StatusOK, putResponse.Body.String())
	}
	if got := config.BodyLimitMB(); got != 24 {
		t.Fatalf("body limit = %d, want 24", got)
	}

	get := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	getResponse := httptest.NewRecorder()
	server.handleSettings(getResponse, get)
	if getResponse.Code != http.StatusOK || !strings.Contains(getResponse.Body.String(), `"body_limit_mb":24`) {
		t.Fatalf("GET response = %d %s", getResponse.Code, getResponse.Body.String())
	}

	invalid := httptest.NewRequest(http.MethodPut, "/api/settings", strings.NewReader(`{"body_limit_mb":999}`))
	invalidResponse := httptest.NewRecorder()
	server.handleSettings(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid PUT status = %d, want %d", invalidResponse.Code, http.StatusBadRequest)
	}
	if got := config.BodyLimitMB(); got != 24 {
		t.Fatalf("invalid setting changed body limit to %d", got)
	}
}
