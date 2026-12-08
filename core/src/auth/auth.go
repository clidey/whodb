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
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/log"
	"github.com/clidey/whodb/core/src/source"
	"github.com/clidey/whodb/core/src/sourcecatalog"
)

type AuthKey string

type authenticatedSourceKey struct{}
type csrfFailedKey struct{}
type authenticationUnavailableKey struct{}

const (
	AuthKey_Token  AuthKey = "Token"
	AuthKey_Source AuthKey = "SourceCredentials"
)

const maxRequestBodySize = 1024 * 1024      // Limit request body size to 1MB
const maxUploadBodySize = 250 * 1024 * 1024 // Limit multipart upload body size to 250MB

var multipartUploadSlots = make(chan struct{}, 4)

// GetSourceCredentials returns the source-first credentials from the current request context.
func GetSourceCredentials(ctx context.Context) *source.Credentials {
	credentials := ctx.Value(AuthKey_Source)
	if credentials == nil {
		return nil
	}
	return credentials.(*source.Credentials)
}

// GetAuthenticatedSourceCredentials returns credentials only after the request
// passed authentication and CSRF checks, excluding public-operation session hints.
func GetAuthenticatedSourceCredentials(ctx context.Context) *source.Credentials {
	authenticated, _ := ctx.Value(authenticatedSourceKey{}).(bool)
	csrfFailed, _ := ctx.Value(csrfFailedKey{}).(bool)
	if !authenticated || csrfFailed {
		return nil
	}
	return GetSourceCredentials(ctx)
}

func isPublicRoute(r *http.Request) bool {
	// Paths not under /api/ are always public — SPA routes, auth proxy endpoints, static assets.
	return !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api"
}

func isGraphQLRequest(r *http.Request) bool {
	return r.URL.Path == "/api/query"
}

func AuthMiddleware(next http.Handler) http.Handler {
	var onceHeader sync.Once
	var onceSession sync.Once
	var onceKeyring sync.Once
	var onceInline sync.Once
	var onceProfile sync.Once
	const maxAuthHeaderLen = 16 * 1024
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicRoute(r) {
			next.ServeHTTP(w, r)
			return
		}

		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			// Multipart uploads (file uploads) use a higher body limit.
			r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodySize)
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
		}

		if authBypassFn != nil && authBypassFn(r) {
			next.ServeHTTP(w, r)
			return
		}
		requestNext := next
		if isGraphQLRequest(r) && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			requestNext = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if failed, _ := r.Context().Value(csrfFailedKey{}).(bool); failed {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
				if GetAuthenticatedSourceCredentials(r.Context()) == nil {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
				select {
				case multipartUploadSlots <- struct{}{}:
					defer func() { <-multipartUploadSlots }()
				case <-r.Context().Done():
					return
				default:
					http.Error(w, "Too many uploads", http.StatusTooManyRequests)
					return
				}
				next.ServeHTTP(w, r)
			})
		}

		var token string
		// Prefer Authorization header if present to support desktop/webview environments
		if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
			token = strings.TrimPrefix(authHeader, "Bearer ")
			if len(token) > maxAuthHeaderLen {
				http.Error(w, "Bad Request", http.StatusBadRequest)
				return
			}
			onceHeader.Do(func() { log.Info("Auth: using Authorization header") })
		}

		// When no Authorization header is present, prefer the opaque session
		// cookie (browser clients). It maps to server-side encrypted credentials
		// and returns early — it never flows through the base64 credential path.
		if token == "" {
			if sessionToken, ok := sessionTokenFromRequest(r); ok {
				onceSession.Do(func() { log.Info("Auth: using session cookie") })
				if serveWithSessionCookie(w, r, requestNext, sessionToken, isGraphQLRequest(r)) {
					return
				}
				if isGraphQLRequest(r) {
					requestNext.ServeHTTP(w, r)
					return
				}
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		}

		if token == "" && isGraphQLRequest(r) {
			requestNext.ServeHTTP(w, r)
			return
		}
		if token == "" {
			log.Debug("[Auth] No token found (no cookie or header), returning 401")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		decodedValue, err := base64.StdEncoding.DecodeString(token)
		if err != nil {
			log.Debugf("[Auth] Failed to decode base64 token: %v (token len=%d)", err, len(token))
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		credentials := &source.Credentials{}
		err = json.Unmarshal(decodedValue, credentials)
		if err != nil {
			log.Debugf("[Auth] Failed to unmarshal credentials JSON: %v", err)
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}

		// Profile trust comes only from server-side resolution, never the token.
		credentials.IsProfile = false
		credentials.PreconfiguredProfile = false
		inline := true
		isSavedProfileReference := credentials.ID != nil && credentials.SourceType == ""
		if env.DisableCredentialForm && !isSavedProfileReference {
			serveWithoutSourceCredentials(w, r, requestNext)
			return
		}

		if isSavedProfileReference {
			// Client sent a saved-profile reference. Resolve the stored credentials and
			// apply any field overrides carried in the request payload.
			matched := false
			_, storedProfile, ok := src.FindSourceProfile(*credentials.ID)
			if ok && (!env.DisableCredentialForm || storedProfile.PreconfiguredProfile) {
				storedProfile.ID = credentials.ID
				storedProfile.Values, err = MergeSourceProfileValues(storedProfile.SourceType, storedProfile.Values, credentials.Values)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				credentials = storedProfile
				matched = true
				inline = false
				onceProfile.Do(func() { log.Info("Auth: credentials resolved via saved profile") })
			}
			if !matched {
				if env.DisableCredentialForm {
					serveWithoutSourceCredentials(w, r, requestNext)
					return
				}
				if stored, err := LoadCredentials(*credentials.ID); err == nil && stored != nil {
					stored.ID = credentials.ID
					stored.Values, err = MergeSourceProfileValues(stored.SourceType, stored.Values, credentials.Values)
					if err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					credentials = stored
					inline = false
					onceKeyring.Do(func() { log.Info("Auth: credentials resolved via OS keyring") })
				} else {
					// ID-only request but no stored credentials found
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
			}
		} else if credentials.ID != nil {
			// Client sent full credentials with ID - validate or store for future use
			// This is the initial login case for desktop apps
			onceInline.Do(func() { log.Info("Auth: credentials supplied inline with ID") })
		}

		// Derive origin after resolving references, ignoring any client-supplied marker.
		credentials.UserSupplied = inline
		if inline {
			onceInline.Do(func() { log.Info("Auth: credentials supplied inline") })
		}

		if _, ok := sourcecatalog.Find(credentials.SourceType); !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		ctx := r.Context()
		ctx = context.WithValue(ctx, AuthKey_Source, credentials)
		ctx = context.WithValue(ctx, authenticatedSourceKey{}, true)
		requestNext.ServeHTTP(w, r.WithContext(ctx))
	})
}

func serveWithoutSourceCredentials(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if isGraphQLRequest(r) {
		next.ServeHTTP(w, r)
		return
	}
	http.Error(w, "Unauthorized", http.StatusUnauthorized)
}

// serveWithSessionCookie resolves an opaque session token and injects its
// credentials into the request context. GraphQL CSRF enforcement is deferred
// until gqlgen has selected the operation; other HTTP requests are rejected
// immediately when their CSRF token is invalid.
func serveWithSessionCookie(w http.ResponseWriter, r *http.Request, next http.Handler, sessionToken string, deferGraphQLCSRF bool) bool {
	ttl := sessionTTL()
	credentials, csrfHash, needsRefresh, err := LookupSession(sessionToken, ttl)
	if err != nil {
		// Only clear the cookies when the session is genuinely gone (expired,
		// never existed, or undecryptable). Any other error (e.g. a transient
		// SQLite busy/IO error from the session store) leaves the cookie intact
		// so a subsequent request with the same still-valid session can succeed.
		if errors.Is(err, errSessionNotFound) || errors.Is(err, errSessionInvalid) {
			clearSessionCookies(w)
		}
		if deferGraphQLCSRF && !errors.Is(err, errSessionNotFound) && !errors.Is(err, errSessionInvalid) {
			ctx := context.WithValue(r.Context(), authenticationUnavailableKey{}, true)
			next.ServeHTTP(w, r.WithContext(ctx))
			return true
		}
		return false
	}
	if env.DisableCredentialForm && (credentials == nil || !credentials.PreconfiguredProfile) {
		return false
	}

	csrfFailed := false
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if !validateCSRF(r, csrfHash) {
			if !deferGraphQLCSRF {
				log.Debug("[Auth] CSRF token missing or invalid for session request")
				http.Error(w, "Forbidden", http.StatusForbidden)
				return true
			}
			csrfFailed = true
		}
	}

	if needsRefresh {
		if expiresAt, rerr := RefreshSession(sessionToken, ttl); rerr == nil {
			setSessionCookie(w, r, sessionToken, expiresAt)
		}
	}

	ctx := context.WithValue(r.Context(), AuthKey_Source, credentials)
	ctx = context.WithValue(ctx, authenticatedSourceKey{}, true)
	ctx = context.WithValue(ctx, csrfFailedKey{}, csrfFailed)
	next.ServeHTTP(w, r.WithContext(ctx))
	return true
}

// authBypassFn, if set, is called before CE credential authentication.
// When it returns true the CE credential check is skipped entirely.
// Extensions use this to provide alternative authentication mechanisms.
var authBypassFn func(*http.Request) bool

// RegisterAuthBypass registers a bypass function for CE credential authentication.
// It must be called before the HTTP server starts. When the function returns true,
// the request passes through without requiring CE database credentials.
func RegisterAuthBypass(fn func(*http.Request) bool) {
	authBypassFn = fn
}

// MergeSourceProfileValues applies the database selection supported by a
// stored profile while keeping every connection target and secret server-owned.
// A password may be supplied only for a profile that stores none, so the client
// can complete a profile whose secret was deliberately left out of its definition.
func MergeSourceProfileValues(sourceType string, base map[string]string, overrides map[string]string) (map[string]string, error) {
	for key := range overrides {
		switch key {
		case "Database":
			if !sourceSupportsDatabaseSwitching(sourceType) {
				return nil, errors.New("source profile connection fields cannot be overridden")
			}
		case "Password":
			if base["Password"] != "" {
				return nil, errors.New("source profile connection fields cannot be overridden")
			}
		default:
			return nil, errors.New("source profile connection fields cannot be overridden")
		}
	}
	merged := map[string]string{}
	maps.Copy(merged, base)
	maps.Copy(merged, overrides)
	return merged, nil
}

func sourceSupportsDatabaseSwitching(sourceType string) bool {
	spec, ok := sourcecatalog.Find(sourceType)
	return ok && slices.Contains(spec.Contract.BrowsePath, source.ObjectKindDatabase)
}
