package serverui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedUIHandler_SPARouting(t *testing.T) {
	handler := Handler()

	tests := []struct {
		name           string
		path           string
		expectedStatus int
		contentType    string
	}{
		{
			name:           "Root App Path",
			path:           "/app/",
			expectedStatus: http.StatusOK,
			contentType:    "text/html",
		},
		{
			name:           "Root Index HTML",
			path:           "/app/index.html",
			expectedStatus: http.StatusOK,
			contentType:    "text/html",
		},
		{
			name:           "SPA Report Route Fallback",
			path:           "/app/reports/trial-balance",
			expectedStatus: http.StatusOK,
			contentType:    "text/html",
		},
		{
			name:           "SPA Deep Route Fallback",
			path:           "/app/audit/ai-digest",
			expectedStatus: http.StatusOK,
			contentType:    "text/html",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tt.expectedStatus {
				t.Errorf("expected status %d for path %s, got %d", tt.expectedStatus, tt.path, rec.Code)
			}

			ct := rec.Header().Get("Content-Type")
			if !strings.HasPrefix(ct, tt.contentType) {
				t.Errorf("expected content-type starting with %s, got %s", tt.contentType, ct)
			}
		})
	}
}
