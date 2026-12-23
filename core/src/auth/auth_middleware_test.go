package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/common/ssl"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/source"
	"github.com/clidey/whodb/core/src/types"
)

func testSourceCredentials(sourceType, hostname, username, password, database string) source.Credentials {
	values := map[string]string{}
	if hostname != "" {
		values["Hostname"] = hostname
	}
	if username != "" {
		values["Username"] = username
	}
	if password != "" {
		values["Password"] = password
	}
	if database != "" {
		values["Database"] = database
	}
	return source.Credentials{
		SourceType: sourceType,
		Values:     values,
	}
}

func TestAuthMiddlewareChecksMultipartBeforeReadingBody(t *testing.T) {
	body := bytes.NewBufferString("multipart body must remain unread")
	initialLength := body.Len()
	req := httptest.NewRequest(http.MethodPost, "/api/query", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
	called := false
	w := httptest.NewRecorder()
	AuthMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	})).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || called || body.Len() != initialLength {
		t.Fatalf("anonymous multipart request reached parser or read body: status=%d called=%v remaining=%d", w.Code, called, body.Len())
	}

	credentials := testSourceCredentials("Postgres", "db.local", "alice", "pw", "app")
	payload, _ := json.Marshal(credentials)
	req = httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString("multipart body"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
	req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(payload))
	called = false
	w = httptest.NewRecorder()
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(w, req)
	if w.Code != http.StatusNoContent || !called {
		t.Fatalf("credentialed multipart request was blocked: status=%d called=%v", w.Code, called)
	}
}

func TestAuthMiddlewarePrefersAuthorizationHeader(t *testing.T) {
	creds := testSourceCredentials("Postgres", "db.local", "alice", "pw", "app")
	payload, _ := json.Marshal(&creds)
	token := base64.StdEncoding.EncodeToString(payload)

	body := `{"operationName":"Other"}`
	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()

	var got *source.Credentials
	handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetSourceCredentials(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected request to pass, got status %d", rr.Code)
	}
	if got == nil || got.Values["Username"] != "alice" || got.Values["Database"] != "app" {
		t.Fatalf("expected credentials from Authorization header, got %+v", got)
	}
}

func TestAuthMiddlewareRejectsOversizeHeader(t *testing.T) {
	huge := bytes.Repeat([]byte("a"), 20000)
	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(huge))
	rr := httptest.NewRecorder()

	handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for oversized auth header, got %d", rr.Code)
	}
}

func TestAuthMiddlewareAllowsPublicRouteInDev(t *testing.T) {
	origDev := env.IsDevelopment
	env.IsDevelopment = true
	t.Cleanup(func() { env.IsDevelopment = origDev })

	req := httptest.NewRequest(http.MethodPost, "/graphql", bytes.NewBufferString(`{"query":"IntrospectionQuery"}`))
	rr := httptest.NewRecorder()

	handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected public route to bypass auth, got %d", rr.Code)
	}
}

func TestAuthMiddlewareIgnoresLegacyTokenCookie(t *testing.T) {
	creds := testSourceCredentials("Postgres", "db.local", "alice", "pw", "app")
	payload, _ := json.Marshal(&creds)
	token := base64.StdEncoding.EncodeToString(payload)

	t.Run("graphql request ignores legacy cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
		req.AddCookie(&http.Cookie{Name: string(AuthKey_Token), Value: token})
		rr := httptest.NewRecorder()

		var got *source.Credentials
		authenticated := false
		handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = GetSourceCredentials(r.Context())
			if _, ok := r.Context().Value(authenticatedSourceKey{}).(bool); ok {
				authenticated = true
			}
			w.WriteHeader(http.StatusOK)
		}))
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected graphql passthrough, got status %d", rr.Code)
		}
		if got != nil || authenticated {
			t.Fatalf("legacy token cookie must no longer authenticate requests, got credentials=%v authenticated=%v", got, authenticated)
		}
	})

	t.Run("non-graphql request rejects legacy cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/private", nil)
		req.AddCookie(&http.Cookie{Name: string(AuthKey_Token), Value: token})
		rr := httptest.NewRecorder()

		handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for legacy-cookie-only request, got %d", rr.Code)
		}
	})
}

func TestAuthMiddlewareRejectsInvalidTokenEncodings(t *testing.T) {
	t.Run("bad base64", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
		req.Header.Set("Authorization", "Bearer not-base64")
		rr := httptest.NewRecorder()

		AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rr.Code)
		}
	})

	t.Run("bad json", func(t *testing.T) {
		token := base64.StdEncoding.EncodeToString([]byte("{not-json"))
		req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()

		AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rr.Code)
		}
	})
}

func TestAuthMiddlewareResolvesIDOnlyCredentialsFromProfiles(t *testing.T) {
	originalDisableCredentialForm := env.DisableCredentialForm
	env.DisableCredentialForm = true
	t.Cleanup(func() { env.DisableCredentialForm = originalDisableCredentialForm })

	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = origEngine })

	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "profile-1",
		Type:     "Postgres",
		Source:   "environment",
		Hostname: "db.local",
		Username: "alice",
		Password: "pw",
		Database: "app",
		Port:     "5432",
		Advanced: map[string]string{},
	})

	id := "profile-1"
	creds := source.Credentials{
		ID: &id, UserSupplied: true,
		Values: map[string]string{"Database": "override"},
	}
	payload, _ := json.Marshal(&creds)
	token := base64.StdEncoding.EncodeToString(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()

	var got *source.Credentials
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetSourceCredentials(r.Context())
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if got == nil || !got.PreconfiguredProfile || got.SourceType != "Postgres" || got.Values["Username"] != "alice" || got.Values["Database"] != "override" {
		t.Fatalf("expected resolved credentials with overridden database, got %+v", got)
	}
	if got.UserSupplied {
		t.Fatal("a profile reference cannot assert ownership of the resolved values")
	}
}

func TestAuthMiddlewareIDOnlyTokenCarriesPasswordForProfileWithoutOne(t *testing.T) {
	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = origEngine })

	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "no-password",
		Type:     "Postgres",
		Source:   "environment",
		Hostname: "db.local",
		Username: "alice",
		Database: "app",
		Port:     "5432",
	})
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "with-password",
		Type:     "Postgres",
		Source:   "environment",
		Hostname: "db.local",
		Username: "alice",
		Password: "pw",
		Database: "app",
		Port:     "5432",
	})

	serve := func(id string) (int, *source.Credentials) {
		creds := source.Credentials{ID: &id, Values: map[string]string{"Password": "typed"}}
		payload, _ := json.Marshal(&creds)
		token := base64.StdEncoding.EncodeToString(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()

		var got *source.Credentials
		AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = GetSourceCredentials(r.Context())
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)
		return rr.Code, got
	}

	code, got := serve("no-password")
	if code != http.StatusOK || got == nil || got.Values["Password"] != "typed" || got.Values["Hostname"] != "db.local" {
		t.Fatalf("expected the token password to complete the profile, got status %d credentials %+v", code, got)
	}

	code, _ = serve("with-password")
	if code != http.StatusBadRequest {
		t.Fatalf("expected a password override of a stored secret to be rejected, got %d", code)
	}
}

func TestAuthMiddlewareDisabledCredentialFormRejectsInlineTokens(t *testing.T) {
	originalDisableCredentialForm := env.DisableCredentialForm
	env.DisableCredentialForm = true
	t.Cleanup(func() { env.DisableCredentialForm = originalDisableCredentialForm })

	credentials := testSourceCredentials("Postgres", "attacker.example", "reader", "secret", "app")
	credentials.PreconfiguredProfile = true // A client-provided profile marker has no authority.
	payload, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	token := base64.StdEncoding.EncodeToString(payload)

	for _, tt := range []struct {
		name   string
		cookie bool
	}{
		{name: "bearer"},
		{name: "legacy cookie", cookie: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/private", nil)
			if tt.cookie {
				req.AddCookie(&http.Cookie{Name: string(AuthKey_Token), Value: token})
			} else {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			called := false
			rr := httptest.NewRecorder()
			AuthMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			})).ServeHTTP(rr, req)
			if rr.Code != http.StatusUnauthorized || called {
				t.Fatalf("inline token was accepted: status=%d, called=%v", rr.Code, called)
			}
		})
	}

	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"query":"query { Health { Server } }"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if GetSourceCredentials(r.Context()) != nil {
			t.Fatal("inline token must not become GraphQL credentials")
		}
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("public GraphQL request should remain available, got %d", rr.Code)
	}
}

func TestAuthMiddlewareDisabledCredentialFormRejectsUnconfiguredReferences(t *testing.T) {
	originalDisableCredentialForm := env.DisableCredentialForm
	env.DisableCredentialForm = true
	t.Cleanup(func() { env.DisableCredentialForm = originalDisableCredentialForm })
	keyring.MockInit()
	t.Setenv("WHODB_DESKTOP", "true")

	originalEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = originalEngine })
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "unclassified", Type: "Postgres", Hostname: "db.internal",
	})
	if err := SaveCredentials("keyring", &source.Credentials{
		SourceType: "Postgres", Values: map[string]string{"Hostname": "old-client.example"},
	}); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"unclassified", "keyring"} {
		t.Run(id, func(t *testing.T) {
			payload, err := json.Marshal(source.Credentials{ID: &id})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/private", nil)
			req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(payload))
			rr := httptest.NewRecorder()
			called := false
			AuthMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			})).ServeHTTP(rr, req)
			if rr.Code != http.StatusUnauthorized || called {
				t.Fatalf("unconfigured reference was accepted: status=%d called=%v", rr.Code, called)
			}
		})
	}
}

func TestAuthMiddlewareRejectsProfileConnectionOverride(t *testing.T) {
	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = origEngine })

	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId:  "profile-with-secret",
		Type:      "Postgres",
		Hostname:  "db.local",
		IsProfile: true,
		Advanced:  map[string]string{ssl.KeySSLMode: "verify-full"},
	})

	id := "profile-with-secret"
	creds := source.Credentials{
		ID:     &id,
		Values: map[string]string{"Hostname": "attacker.example", ssl.KeySSLMode: "disabled"},
	}
	payload, err := json.Marshal(&creds)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(payload))
	rr := httptest.NewRecorder()
	called := false

	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest || called {
		t.Fatalf("expected profile connection override to be rejected, got status=%d called=%v", rr.Code, called)
	}
}

func TestAuthMiddlewareResolvesIDOnlyCredentialsFromKeyring(t *testing.T) {
	keyring.MockInit()
	t.Setenv("WHODB_DESKTOP", "true")

	origEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = origEngine })

	id := "keyring-1"
	stored := &source.Credentials{
		SourceType: "Postgres", UserSupplied: true,
		Values: map[string]string{
			"Hostname": "db.local",
			"Username": "alice",
			"Password": "pw",
			"Database": "app",
		},
	}
	if err := SaveCredentials(id, stored); err != nil {
		t.Fatalf("failed to seed keyring: %v", err)
	}

	requested := source.Credentials{
		ID:     &id,
		Values: map[string]string{"Database": "override"},
	}
	payload, _ := json.Marshal(&requested)
	token := base64.StdEncoding.EncodeToString(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()

	var got *source.Credentials
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetSourceCredentials(r.Context())
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if got == nil || got.SourceType != "Postgres" || got.Values["Username"] != "alice" || got.Values["Database"] != "override" {
		t.Fatalf("expected resolved credentials with overridden database, got %+v", got)
	}
	if got.UserSupplied {
		t.Fatal("a keyring reference cannot export stored values")
	}
}

func TestAuthMiddlewareRejectsOversizeBody(t *testing.T) {
	body := bytes.Repeat([]byte("a"), maxRequestBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	var readErr error
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = io.ReadAll(r.Body)
	})).ServeHTTP(rr, req)
	var maxBytesErr *http.MaxBytesError
	if !errors.As(readErr, &maxBytesErr) {
		t.Fatalf("expected MaxBytesError, got %v", readErr)
	}
}
