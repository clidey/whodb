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

package router

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/clidey/whodb/core/graph"
	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/auth"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/plugins/redis"
	_ "github.com/clidey/whodb/core/src/source/adapters"
	_ "github.com/clidey/whodb/core/src/sources/database"
	"github.com/clidey/whodb/core/src/types"
)

// TestRedisCredentialPolicy uses a disposable loopback Redis with the integration
// fixture password. Query a harmless setting for both positive and negative checks.
func TestRedisCredentialPolicy(t *testing.T) {
	port := os.Getenv("WHODB_TEST_REDIS_PORT")
	if port == "" {
		t.Skip("set WHODB_TEST_REDIS_PORT to run the Redis integration test")
	}
	if err := auth.InitSessionStore(t.TempDir(), strings.Repeat("01", 32)); err != nil {
		t.Fatal(err)
	}
	orig := src.MainEngine
	src.MainEngine = &engine.Engine{}
	t.Cleanup(func() { src.MainEngine = orig })
	src.MainEngine.RegistryPlugin(redis.NewRedisPlugin())
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId: "cache", Type: engine.DatabaseType_Redis,
		Hostname: "127.0.0.1", Port: port, Password: "password",
		Source: "environment", IsProfile: true,
	})
	mux := chi.NewRouter()
	setupMiddlewares(mux, nil, nil)
	schema := graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}})
	mux.Post("/api/query", NewGraphQLServer(schema, auth.GraphQLAuthorizationMiddleware).ServeHTTP)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var cookies []*http.Cookie
	request := func(query string, variables map[string]any) string {
		t.Helper()
		body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/query", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
			if cookie.Name == "whodb_csrf" {
				req.Header.Set("X-Csrf-Token", cookie.Value)
			}
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if len(cookies) == 0 {
			cookies = resp.Cookies()
		}
		result, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK || !json.Valid(result) {
			t.Fatalf("invalid GraphQL response, HTTP %d", resp.StatusCode)
		}
		return string(result)
	}
	const query = `query SourceProfiles($cmd:String!){ RunSourceQuery(query:$cmd){ Rows } }`
	const script = `mutation($cmd:String!){
  ExecuteConfirmedSQL(query:$cmd,operationType:"query"){ Type Text Result { Rows } }
 }`
	config := map[string]any{"cmd": "CONFIG GET timeout"}
	const denied = "using Redis CONFIG requires a connection opened with your own credentials"
	if !strings.Contains(request(`mutation { LoginWithSourceProfile(profile:{Id:"cache"}){Status} }`, nil), `"Status":true`) {
		t.Fatal("profile login failed")
	}
	for _, tc := range []struct{ cmd, want string }{
		{"PING", "PONG"},
		{"SET whodb:test:managed-query sample EX 30", "OK"},
		{"GET whodb:test:managed-query", "sample"},
	} {
		if got := request(query, map[string]any{"cmd": tc.cmd}); !strings.Contains(got, `"Rows":[["`+tc.want+`"]]`) {
			t.Fatal("ordinary profile query failed")
		}
	}
	for _, op := range []string{query, script} {
		if result := request(op, config); !strings.Contains(result, denied) || strings.Contains(result, `"Rows":`) {
			t.Fatal("expected credential policy denial without rows")
		}
	}
	cookies = nil
	const login = `mutation($port:String!){
  LoginSource(credentials:{SourceType:"Redis",Values:[
   {Key:"Hostname",Value:"127.0.0.1"}, {Key:"Port",Value:$port}, {Key:"Password",Value:"password"}
  ]}){Status}
 }`
	if !strings.Contains(request(login, map[string]any{"port": port}), `"Status":true`) {
		t.Fatal("direct login failed")
	}
	for _, op := range []string{query, script} {
		result := request(op, config)
		// Redis may return the setting as a pair or a map. Only inspect the rows,
		// since the script response also echoes the input in Text.
		_, rows, ok := strings.Cut(result, `"Rows":`)
		if !ok || !strings.Contains(rows, "timeout") || strings.Contains(result, `"errors"`) {
			t.Fatal("expected configuration rows for a direct login")
		}
	}
}
