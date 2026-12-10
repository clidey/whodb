/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package auth

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/source"
	"github.com/clidey/whodb/core/src/types"
)

func TestAuthMiddlewareSessionCookieInjectsCredentials(t *testing.T) {
	newTestStore(t)
	token, csrf, _, err := CreateSession(testCredentials(), time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	req.Header.Set(csrfHeaderName, csrf)
	rr := httptest.NewRecorder()

	var got *source.Credentials
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = GetSourceCredentials(r.Context())
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if got == nil || got.SourceType != "Postgres" || got.Values["Password"] != "s3cr3t" {
		t.Fatalf("expected credentials from session, got %+v", got)
	}
}

func TestAuthMiddlewareDisabledCredentialFormRequiresProfileSession(t *testing.T) {
	newTestStore(t)
	originalDisableCredentialForm := env.DisableCredentialForm
	env.DisableCredentialForm = true
	t.Cleanup(func() { env.DisableCredentialForm = originalDisableCredentialForm })
	originalEngine := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = originalEngine })
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "profile-1", Type: "Postgres", Source: "environment",
		Hostname: "db.internal", Password: "s3cr3t",
	})
	_, profileCredentials, ok := src.FindSourceProfile("profile-1")
	if !ok {
		t.Fatal("configured profile was not found")
	}

	for _, tt := range []struct {
		name       string
		profile    bool
		wantStatus int
	}{
		{name: "old manual session", wantStatus: http.StatusUnauthorized},
		{name: "configured profile session", profile: true, wantStatus: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			credentials := testCredentials()
			if tt.profile {
				credentials = profileCredentials
			}
			token, csrf, _, err := CreateSession(credentials, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/private", nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
			req.Header.Set(csrfHeaderName, csrf)
			rr := httptest.NewRecorder()
			called := false
			AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if GetSourceCredentials(r.Context()) == nil {
					t.Fatal("accepted session has no credentials")
				}
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)
			if rr.Code != tt.wantStatus || called != tt.profile {
				t.Fatalf("unexpected session result: status=%d, called=%v", rr.Code, called)
			}
		})
	}
}

func TestAuthMiddlewareSessionCookieDefersGraphQLCSRF(t *testing.T) {
	newTestStore(t)
	token, _, _, err := CreateSession(testCredentials(), time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewBufferString(`{"operationName":"Other"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	rr := httptest.NewRecorder()

	var csrfFailed bool
	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		csrfFailed, _ = r.Context().Value(csrfFailedKey{}).(bool)
		if GetAuthenticatedSourceCredentials(r.Context()) != nil {
			t.Fatal("a public login cannot inherit credentials when the session CSRF check fails")
		}
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected GraphQL CSRF authorization to be deferred, got %d", rr.Code)
	}
	if !csrfFailed {
		t.Fatal("expected the GraphQL operation authorizer to receive the failed CSRF state")
	}
}

func TestAuthMiddlewareSessionCookieInvalidClearsAndRejects(t *testing.T) {
	newTestStore(t)

	req := httptest.NewRequest(http.MethodPost, "/api/private", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "does-not-exist"})
	req.Header.Set(csrfHeaderName, "whatever")
	rr := httptest.NewRecorder()

	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unknown session, got %d", rr.Code)
	}
	// The invalid session cookie should be cleared.
	foundClear := false
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName && c.MaxAge < 0 {
			foundClear = true
		}
	}
	if !foundClear {
		t.Fatal("expected session cookie to be cleared on invalid session")
	}
}

// TestAuthMiddlewareSessionCookieTransientErrorDoesNotClearCookie guards
// against regressing to the old behavior where any LookupSession error
// (including transient store errors, not just "session gone") cleared the
// session cookie. A transient error should 401 the request but leave the
// cookie in place so a subsequent request with the same still-valid session
// can succeed.
func TestAuthMiddlewareSessionCookieTransientErrorDoesNotClearCookie(t *testing.T) {
	newTestStore(t)
	token, _, _, err := CreateSession(testCredentials(), time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Force the next query against the session store to fail with a generic,
	// non-sentinel error by closing the underlying connection.
	sessionMu.RLock()
	sqlDB, dbErr := sessionDB.DB()
	sessionMu.RUnlock()
	if dbErr != nil {
		t.Fatalf("sessionDB.DB(): %v", dbErr)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("closing session db: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/private", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
	req.Header.Set(csrfHeaderName, "whatever")
	rr := httptest.NewRecorder()

	AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on transient store error, got %d", rr.Code)
	}
	for _, c := range rr.Result().Cookies() {
		if c.Name == sessionCookieName && c.MaxAge < 0 {
			t.Fatal("transient store error must not clear the session cookie")
		}
	}
}
