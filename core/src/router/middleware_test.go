package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/clidey/whodb/core/src/analytics"
	coreaudit "github.com/clidey/whodb/core/src/audit"
	"github.com/clidey/whodb/core/src/env"
)

func TestContextMiddlewareAddsMetadata(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://api.local/data", nil)
	req.Host = "api.local:8080"
	req.Header.Set("User-Agent", "tester")
	req.Header.Set("X-Whodb-Analytics-Id", "user-123")
	req.Header.Set("X-Request-ID", "req-1")
	req.Header.Set("Traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	req.Header.Set(coreaudit.ClientHeader, "whodb-cli-mcp/1.2.3")

	rr := httptest.NewRecorder()
	var captured analytics.Metadata
	var request coreaudit.Request

	handler := contextMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = analytics.MetadataFromContext(r.Context())
		request = coreaudit.RequestFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected middleware to allow request, got status %d", rr.Code)
	}

	if captured.Domain != "api.local" {
		t.Fatalf("expected domain to be derived from host, got %s", captured.Domain)
	}
	if captured.DistinctID != "user-123" {
		t.Fatalf("expected distinct id to be captured from header, got %s", captured.DistinctID)
	}
	if captured.RequestID != "req-1" {
		t.Fatalf("expected request id to be captured from header, got %s", captured.RequestID)
	}
	if request.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("expected trace id to be captured from traceparent, got %s", request.TraceID)
	}
	if request.SpanID != "00f067aa0ba902b7" {
		t.Fatalf("expected span id to be captured from traceparent, got %s", request.SpanID)
	}
	if request.Client != "whodb-cli-mcp/1.2.3" {
		t.Fatalf("expected client label to be captured from %s, got %q", coreaudit.ClientHeader, request.Client)
	}
}

func TestContextMiddlewareUsesForwardedClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://api.local/data", nil)
	req.RemoteAddr = "10.0.0.2:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.2")

	rr := httptest.NewRecorder()
	var request coreaudit.Request

	handler := contextMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request = coreaudit.RequestFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	handler.ServeHTTP(rr, req)

	if request.RemoteIP != "203.0.113.10" {
		t.Fatalf("expected forwarded client ip, got %q", request.RemoteIP)
	}
}

func TestCORSOriginPolicy(t *testing.T) {
	previous := env.AllowedOrigins
	t.Cleanup(func() { env.AllowedOrigins = previous })
	for _, tc := range []struct {
		name            string
		origins         []string
		origin          string
		wantOrigin      string
		wantCredentials string
	}{
		{"unset", nil, "https://evil.example", "", ""},
		{"wildcard", []string{"https://*"}, "https://evil.example", "https://evil.example", ""},
		{"literal wildcard", []string{"*"}, "https://evil.example", "*", ""},
		{"explicit rejected", []string{"https://app.example"}, "https://evil.example", "", ""},
		{"explicit accepted", []string{"https://app.example"}, "https://app.example", "https://app.example", "true"},
		{"same origin without CORS", nil, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env.AllowedOrigins = tc.origins
			mux := chi.NewRouter()
			setupMiddlewares(mux, nil, []string{"/cors-test"})
			mux.Get("/cors-test", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			for _, method := range []string{http.MethodOptions, http.MethodGet} {
				t.Run(method, func(t *testing.T) {
					req := httptest.NewRequest(method, "http://localhost/cors-test", nil)
					if tc.origin != "" {
						req.Header.Set("Origin", tc.origin)
					}
					if method == http.MethodOptions {
						req.Header.Set("Access-Control-Request-Method", http.MethodGet)
						req.Header.Set("Access-Control-Request-Headers", "content-type,authorization")
					}
					rr := httptest.NewRecorder()
					mux.ServeHTTP(rr, req)
					if got := rr.Header().Get("Access-Control-Allow-Origin"); got != tc.wantOrigin {
						t.Errorf("allow origin = %q, want %q", got, tc.wantOrigin)
					}
					if got := rr.Header().Get("Access-Control-Allow-Credentials"); got != tc.wantCredentials {
						t.Errorf("allow credentials = %q, want %q", got, tc.wantCredentials)
					}
					if method == http.MethodGet && rr.Code != http.StatusNoContent {
						t.Errorf("GET status = %d, want %d", rr.Code, http.StatusNoContent)
					}
				})
			}
		})
	}
}

func TestSecurityHeadersMiddlewareSetsBrowserPolicies(t *testing.T) {
	rr := httptest.NewRecorder()
	handler := securityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://app.local/", nil))

	if got := rr.Header().Get("Cross-Origin-Opener-Policy"); got != "same-origin-allow-popups" {
		t.Fatalf("Cross-Origin-Opener-Policy = %q", got)
	}
	policy := rr.Header().Get("Permissions-Policy")
	for _, directive := range []string{"camera=(self)", "bluetooth=(self)", "web-share=(self)", "microphone=()", "geolocation=()", "payment=()"} {
		if !strings.Contains(policy, directive) {
			t.Fatalf("Permissions-Policy %q is missing %q", policy, directive)
		}
	}
	if rr.Header().Get("Cross-Origin-Embedder-Policy") != "" {
		t.Fatal("Cross-Origin-Embedder-Policy must not be set; require-corp would block https images")
	}
}

func TestAccessRouteOmitsRequestValues(t *testing.T) {
	router := chi.NewRouter()
	var got string
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			got = accessRoute(r)
		})
	})
	router.Get("/files/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	for path, want := range map[string]string{"/files/private-marker?token=private-marker": "/files/{id}", "/unknown/private-marker": "unmatched"} {
		got = ""
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if got != want {
			t.Fatalf("route = %q, want %q", got, want)
		}
	}
}
