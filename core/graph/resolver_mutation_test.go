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

package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"

	"github.com/clidey/whodb/core/graph/model"
	"github.com/clidey/whodb/core/internal/testutil"
	"github.com/clidey/whodb/core/src"
	"github.com/clidey/whodb/core/src/auth"
	"github.com/clidey/whodb/core/src/engine"
	"github.com/clidey/whodb/core/src/env"
	"github.com/clidey/whodb/core/src/mockdata"
	"github.com/clidey/whodb/core/src/settings"
	"github.com/clidey/whodb/core/src/source"
	"github.com/clidey/whodb/core/src/sourcecatalog"
	"github.com/clidey/whodb/core/src/types"
)

func TestAddRowSuccess(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.StorageUnitExistsFunc = func(*engine.PluginConfig, string, string) (bool, error) { return true, nil }
	addCalled := 0
	mock.AddRowFunc = func(_ *engine.PluginConfig, _, _ string, _ []engine.Record) (bool, error) {
		addCalled++
		return true, nil
	}

	setEngineMock(t, mock)
	ctx := testSourceContext("Postgres", map[string]string{"Database": "app"})

	resp, err := mut.AddSourceRow(ctx, testSourceRef(model.SourceObjectKindTable, "app", "public", "users"), []*model.RecordInput{{Key: "id", Value: "1"}})
	if err != nil {
		t.Fatalf("expected add row to succeed, got %v", err)
	}
	if resp == nil || !resp.Status {
		t.Fatalf("expected status true, got %#v", resp)
	}
	if addCalled != 1 {
		t.Fatalf("expected AddRow to be invoked once, got %d", addCalled)
	}
}

func TestAddRowValidationFailure(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.StorageUnitExistsFunc = func(*engine.PluginConfig, string, string) (bool, error) { return false, nil }
	setEngineMock(t, mock)
	ctx := testSourceContext("Postgres", map[string]string{"Database": "app"})

	if _, err := mut.AddSourceRow(ctx, testSourceRef(model.SourceObjectKindTable, "app", "public", "missing"), nil); err == nil {
		t.Fatalf("expected validation error for missing storage unit")
	}
}

func TestDeleteRowPropagatesPluginError(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.StorageUnitExistsFunc = func(*engine.PluginConfig, string, string) (bool, error) { return true, nil }
	mock.DeleteRowFunc = func(*engine.PluginConfig, string, string, map[string]string) (bool, error) {
		return false, errors.New("delete failed")
	}
	setEngineMock(t, mock)
	ctx := testSourceContext("Postgres", map[string]string{"Database": "app"})

	if _, err := mut.DeleteSourceRow(ctx, testSourceRef(model.SourceObjectKindTable, "app", "public", "users"), nil); err == nil {
		t.Fatalf("expected delete error to propagate")
	}
}

func TestUpdateStorageUnitCallsPlugin(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.StorageUnitExistsFunc = func(*engine.PluginConfig, string, string) (bool, error) { return true, nil }
	updateCalled := 0
	mock.UpdateStorageUnitFunc = func(*engine.PluginConfig, string, string, map[string]string, []string) (bool, error) {
		updateCalled++
		return true, nil
	}
	setEngineMock(t, mock)
	ctx := testSourceContext("Postgres", map[string]string{"Database": "app"})

	resp, err := mut.UpdateSourceObject(ctx, testSourceRef(model.SourceObjectKindTable, "app", "public", "users"), []*model.RecordInput{{Key: "name", Value: "alice"}}, []string{"name"})
	if err != nil {
		t.Fatalf("expected update to succeed, got %v", err)
	}
	if resp == nil || !resp.Status {
		t.Fatalf("expected true status, got %#v", resp)
	}
	if updateCalled != 1 {
		t.Fatalf("expected UpdateStorageUnit to be called once, got %d", updateCalled)
	}
}

func TestMutationsRejectUnsupportedSourceObjectActions(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("QuestDB"))
	setEngineMock(t, mock)
	ctx := testSourceContext("QuestDB", map[string]string{"Database": "app"})
	ref := testSourceRef(model.SourceObjectKindTable, "app", "users")

	if _, err := mut.UpdateSourceObject(ctx, ref, []*model.RecordInput{{Key: "name", Value: "alice"}}, []string{"name"}); err == nil || !strings.Contains(err.Error(), "updating data is not supported") {
		t.Fatalf("expected update action rejection, got %v", err)
	}
	if _, err := mut.DeleteSourceRow(ctx, ref, []*model.RecordInput{{Key: "id", Value: "1"}}); err == nil || !strings.Contains(err.Error(), "deleting data is not supported") {
		t.Fatalf("expected delete action rejection, got %v", err)
	}
	if _, err := mut.ImportSourceObjectFile(ctx, model.ImportFileInput{Ref: &ref}); err == nil || !strings.Contains(err.Error(), "importing data is not supported") {
		t.Fatalf("expected import action rejection, got %v", err)
	}
	if _, err := mut.GenerateMockData(ctx, model.MockDataGenerationInput{
		Ref:               &ref,
		RowCount:          1,
		Method:            "default",
		OverwriteExisting: false,
	}); err == nil || !strings.Contains(err.Error(), "generating mock data is not supported") {
		t.Fatalf("expected mock-data action rejection, got %v", err)
	}
	if _, err := mut.CreateSourceObject(ctx, &ref, "child", nil); err == nil || !strings.Contains(err.Error(), "creating child objects is not supported") {
		t.Fatalf("expected create-child action rejection, got %v", err)
	}
}

func TestQueryMockDataMaxRowCount(t *testing.T) {
	resolver := &Resolver{}
	query := resolver.Query()

	result, err := query.MockDataMaxRowCount(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result != mockdata.GetMockDataGenerationMaxRowCount() {
		t.Fatalf("expected mock data max row count %d, got %d", mockdata.GetMockDataGenerationMaxRowCount(), result)
	}
}

func TestQuerySourceSessionMetadataMapsFields(t *testing.T) {
	resolver := &Resolver{}
	query := resolver.Query()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	setEngineMock(t, mock)
	setSourceSessionMetadata(t, "Postgres", source.TypeSessionMetadata{
		TypeDefinitions: []source.TypeDefinition{{
			ID:               "text",
			Label:            "Text",
			HasLength:        true,
			HasPrecision:     false,
			DefaultLength:    new(255),
			DefaultPrecision: nil,
			Category:         source.TypeCategoryText,
		}},
		Operators: []string{"=", "LIKE"},
		AliasMap:  map[string]string{"varchar": "text"},
	})

	ctx := testSourceContext("Postgres", map[string]string{"Database": "app"})
	result, err := query.SourceSessionMetadata(ctx)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result == nil || result.SourceType != "Postgres" {
		t.Fatalf("expected source session metadata to be returned, got %#v", result)
	}
	if len(result.TypeDefinitions) != 1 || result.TypeDefinitions[0].ID != "text" {
		t.Fatalf("expected type definitions to be mapped, got %#v", result.TypeDefinitions)
	}
	if len(result.AliasMap) != 1 {
		t.Fatalf("expected alias map to be converted, got %#v", result.AliasMap)
	}
	found := false
	for _, rec := range result.AliasMap {
		if rec.Key == "varchar" && rec.Value == "text" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected varchar alias to be present, got %#v", result.AliasMap)
	}
	if len(result.QueryLanguages) == 0 || result.QueryLanguages[0] != "sql" {
		t.Fatalf("expected sql query language metadata to be mapped, got %#v", result.QueryLanguages)
	}
}

func TestQuerySourceSessionReturnsOnlySafeSessionState(t *testing.T) {
	resolver := &Resolver{}
	query := resolver.Query()
	profileID := "profile-1"
	ctx := context.WithValue(context.Background(), auth.AuthKey_Source, &source.Credentials{
		ID:         &profileID,
		SourceType: "Postgres",
		Values: map[string]string{
			"Database": "app",
			"Hostname": "db.internal",
			"Password": "secret",
		},
	})

	result, err := query.SourceSession(ctx)
	if err != nil {
		t.Fatalf("expected source session, got %v", err)
	}
	if result == nil || result.ID == nil || *result.ID != profileID {
		t.Fatalf("expected profile ID, got %#v", result)
	}
	if result.SourceType != "Postgres" || result.Database != "app" {
		t.Fatalf("expected safe session fields, got %#v", result)
	}
}

func TestQuerySourceSessionReturnsNilWithoutSession(t *testing.T) {
	resolver := &Resolver{}
	result, err := resolver.Query().SourceSession(context.Background())
	if err != nil {
		t.Fatalf("expected no error without a session, got %v", err)
	}
	if result != nil {
		t.Fatalf("expected no session, got %#v", result)
	}
}

func TestExportSourceConnection(t *testing.T) {
	if err := auth.InitSessionStore(t.TempDir(), strings.Repeat("01", 32)); err != nil {
		t.Fatal(err)
	}
	id := "connection-1"
	credentials := &source.Credentials{ID: &id, SourceType: "Postgres", Values: map[string]string{
		"Hostname": "db.example.test", "Username": "reader", "Database": "reports", "Port": "5433",
		"Password": "fixture-password", "Search Path": "reporting", "SSL Mode": "verify-full",
		"SSL Private Key": "fixture-private-key\nsecond-line", "Access Token": "fixture-token",
		"Passphrase": "fixture-passphrase", "SSL CA Content": "fixture-certificate",
		"API Key": "fixture-api-key", "Custom Option": "fixture-opaque", "URL Params": "fixture-options",
	}}
	graphQLServer := handler.NewDefaultServer(NewExecutableSchema(Config{Resolvers: &Resolver{}}))
	graphQLServer.AroundOperations(auth.GraphQLAuthorizationMiddleware)
	srv := auth.AuthMiddleware(graphQLServer)

	tests := []struct {
		name           string
		id             string
		includeSecrets bool
		cookie         bool
		csrf           bool
		operationName  string
		denied         bool
		managed        bool
		legacy         bool
	}{
		{name: "details without secrets", id: id, cookie: true, csrf: true, operationName: "ExportSourceConnection"},
		{name: "explicit secrets", id: id, includeSecrets: true, cookie: true, csrf: true, operationName: "ExportSourceConnection"},
		{name: "different connection", id: "other-connection", includeSecrets: true, cookie: true, csrf: true, operationName: "ExportSourceConnection", denied: true},
		{name: "unauthenticated", id: id, includeSecrets: true, operationName: "ExportSourceConnection", denied: true},
		{name: "missing csrf", id: id, includeSecrets: true, cookie: true, operationName: "ExportSourceConnection", denied: true},
		{name: "public operation name bypass", id: id, includeSecrets: true, cookie: true, operationName: "SourceProfiles", denied: true},
		{name: "managed profile without secrets", id: id, cookie: true, csrf: true, operationName: "ExportSourceConnection", managed: true, denied: true},
		{name: "managed profile with secrets", id: id, includeSecrets: true, cookie: true, csrf: true, operationName: "ExportSourceConnection", managed: true, denied: true},
		{name: "legacy session without origin", id: id, includeSecrets: true, cookie: true, csrf: true, operationName: "ExportSourceConnection", legacy: true, denied: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := *credentials
			session.PreconfiguredProfile = tt.managed
			session.UserSupplied = !tt.managed && !tt.legacy
			token, csrf, _, err := auth.CreateSession(&session, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(map[string]any{
				"operationName": tt.operationName,
				"query":         "mutation " + tt.operationName + "($id: String!, $includeSecrets: Boolean!) { ExportSourceConnection(id: $id, includeSecrets: $includeSecrets) { Key Value } }",
				"variables":     map[string]any{"id": tt.id, "includeSecrets": tt.includeSecrets},
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/query", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tt.cookie {
				req.AddCookie(&http.Cookie{Name: "whodb_ce_session", Value: token})
			}
			if tt.csrf {
				req.Header.Set("X-Csrf-Token", csrf)
			}
			w := httptest.NewRecorder()
			srv.ServeHTTP(w, req)
			if tt.denied {
				if (tt.managed || tt.legacy) && !strings.Contains(w.Body.String(), `"code":"FORBIDDEN"`) {
					t.Fatal("expected an export policy denial")
				}
				if w.Code == http.StatusOK && !strings.Contains(w.Body.String(), `"errors"`) {
					t.Fatal("expected export to be rejected")
				}
				if strings.Contains(w.Body.String(), "fixture-") || strings.Contains(w.Body.String(), "db.example.test") {
					t.Fatal("rejected export exposed credentials")
				}
				return
			}
			var result struct {
				Data struct {
					Values []struct {
						Key   string
						Value string
					} `json:"ExportSourceConnection"`
				} `json:"data"`
				Errors []any `json:"errors"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || len(result.Errors) > 0 {
				t.Fatalf("export failed: status %d, errors %v", w.Code, result.Errors)
			}
			got := map[string]string{}
			for _, value := range result.Data.Values {
				got[value.Key] = value.Value
			}
			want := credentials.CloneValues()
			if !tt.includeSecrets {
				for _, key := range []string{"Password", "SSL Private Key", "Access Token", "Passphrase", "SSL CA Content", "API Key", "Custom Option", "URL Params"} {
					want[key] = ""
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("export did not preserve connection details and consent")
			}
			restored, _, _, err := auth.LookupSession(token, time.Hour)
			if err != nil || !reflect.DeepEqual(restored.Values, credentials.Values) {
				t.Fatal("export modified stored credentials")
			}
		})
	}
}

func TestLoginSourcePreservesOriginOfInheritedValues(t *testing.T) {
	for _, userSupplied := range []bool{false, true} {
		current := &source.Credentials{
			SourceType: "Postgres", UserSupplied: userSupplied,
			Values: map[string]string{"Password": "fixture", "Database": "app"},
		}
		requested := sourceCredentialsFromInput(model.SourceLoginInput{
			SourceType: "Postgres", Values: []*model.RecordInput{{Key: "Database", Value: "reports"}},
		})
		if !requested.UserSupplied {
			t.Fatal("expected fresh login input to be user-supplied")
		}
		mergeCurrentSourceValues(current, requested)
		if requested.UserSupplied != userSupplied || requested.Values["Database"] != "reports" || requested.Values["Password"] != "fixture" {
			t.Fatalf("database switch failed to preserve credential origin (user supplied: %t)", userSupplied)
		}
	}
}

func TestGraphQLAuthorizationRejectsOperationNameSpoofBeforeMutation(t *testing.T) {
	original := settings.Get().MetricsEnabled
	t.Cleanup(func() {
		settings.UpdateSettings(settings.MetricsEnabledField(original))
	})
	settings.UpdateSettings(settings.MetricsEnabledField(false))

	graphQLServer := handler.NewDefaultServer(NewExecutableSchema(Config{Resolvers: &Resolver{}}))
	graphQLServer.AroundOperations(auth.GraphQLAuthorizationMiddleware)
	srv := auth.AuthMiddleware(graphQLServer)
	body := `{"operationName":"Version","query":"mutation Version { UpdateSettings(newSettings: { MetricsEnabled: \"true\" }) { Status } }"}`
	req := httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"code":"UNAUTHENTICATED"`) {
		t.Fatalf("expected GraphQL authentication error, got status %d body %s", w.Code, w.Body.String())
	}
	if settings.Get().MetricsEnabled {
		t.Fatal("spoofed operation executed UpdateSettings")
	}
}

func TestLoginWithSourceProfileRejectsAnonymousConnectionRedirection(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	connectionAttempts := 0
	mock.IsAvailableFunc = func(context.Context, *engine.PluginConfig) bool {
		connectionAttempts++
		return false
	}
	setEngineMock(t, mock)
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId:  "production",
		Type:      "Postgres",
		Hostname:  "db.internal",
		Port:      "5432",
		Username:  "reader",
		Password:  "server-owned-secret",
		Database:  "app",
		Source:    "environment",
		IsProfile: true,
		Advanced:  map[string]string{"SSL Mode": "verify-full"},
	})

	graphQLServer := handler.NewDefaultServer(NewExecutableSchema(Config{Resolvers: &Resolver{}}))
	graphQLServer.AroundOperations(auth.GraphQLAuthorizationMiddleware)
	srv := auth.AuthMiddleware(graphQLServer)
	body := `{"operationName":"LoginWithSourceProfile","query":"mutation LoginWithSourceProfile($profile: SourceProfileLoginInput!) { LoginWithSourceProfile(profile: $profile) { Status } }","variables":{"profile":{"Id":"production","Values":[{"Key":"Hostname","Value":"attacker.example"},{"Key":"Port","Value":"443"},{"Key":"SSL Mode","Value":"disabled"}]}}}`
	if strings.Contains(body, "server-owned-secret") {
		t.Fatal("test request must not contain the stored password")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "source profile connection fields cannot be overridden") {
		t.Fatalf("expected profile override to be rejected, got status %d body %s", w.Code, w.Body.String())
	}
	if connectionAttempts != 0 {
		t.Fatalf("expected rejection before any connection attempt, got %d attempts", connectionAttempts)
	}
}

func TestLoginWithSourceProfileAcceptsPasswordForProfileWithoutOne(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	var attempted *engine.Credentials
	mock.IsAvailableFunc = func(_ context.Context, config *engine.PluginConfig) bool {
		attempted = config.Credentials
		return true
	}
	setEngineMock(t, mock)
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId:  "no-password",
		Type:      "Postgres",
		Hostname:  "db.internal",
		Port:      "5432",
		Username:  "reader",
		Database:  "app",
		Source:    "environment",
		IsProfile: true,
	})

	graphQLServer := handler.NewDefaultServer(NewExecutableSchema(Config{Resolvers: &Resolver{}}))
	graphQLServer.AroundOperations(auth.GraphQLAuthorizationMiddleware)
	srv := auth.AuthMiddleware(graphQLServer)
	body := `{"operationName":"LoginWithSourceProfile","query":"mutation LoginWithSourceProfile($profile: SourceProfileLoginInput!) { LoginWithSourceProfile(profile: $profile) { Status } }","variables":{"profile":{"Id":"no-password","Values":[{"Key":"Password","Value":"typed-secret"}]}}}`
	req := httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"Status":true`) {
		t.Fatalf("expected profile login with supplied password to succeed, got status %d body %s", w.Code, w.Body.String())
	}
	if attempted == nil || attempted.Password != "typed-secret" || attempted.Hostname != "db.internal" || attempted.Username != "reader" {
		t.Fatalf("expected connection with the profile target and the supplied password, got %#v", attempted)
	}
}

func TestLoginWithSourceProfileRejectsPasswordWhenProfileStoresOne(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	connectionAttempts := 0
	mock.IsAvailableFunc = func(context.Context, *engine.PluginConfig) bool {
		connectionAttempts++
		return true
	}
	setEngineMock(t, mock)
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId:  "with-password",
		Type:      "Postgres",
		Hostname:  "db.internal",
		Port:      "5432",
		Username:  "reader",
		Password:  "server-owned-secret",
		Database:  "app",
		Source:    "environment",
		IsProfile: true,
	})

	_, err := (&Resolver{}).Mutation().LoginWithSourceProfile(context.Background(), model.SourceProfileLoginInput{
		ID:     "with-password",
		Values: []*model.RecordInput{{Key: "Password", Value: "guess"}},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot be overridden") {
		t.Fatalf("expected password override to be rejected, got %v", err)
	}
	if connectionAttempts != 0 {
		t.Fatalf("expected rejection before any connection attempt, got %d attempts", connectionAttempts)
	}
}

func TestLoginWithSourceProfileReusesSessionPasswordForSameProfile(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	var attempted *engine.Credentials
	mock.IsAvailableFunc = func(_ context.Context, config *engine.PluginConfig) bool {
		attempted = config.Credentials
		return true
	}
	setEngineMock(t, mock)
	src.MainEngine.AddLoginProfile(types.DatabaseCredentials{
		CustomId:  "no-password",
		Type:      "Postgres",
		Hostname:  "db.internal",
		Port:      "5432",
		Username:  "reader",
		Database:  "app",
		Source:    "environment",
		IsProfile: true,
	})

	sameProfile := "no-password"
	otherProfile := "other-profile"
	sessionFor := func(id *string) context.Context {
		return context.WithValue(context.Background(), auth.AuthKey_Source, &source.Credentials{
			ID:         id,
			SourceType: "Postgres",
			Values:     map[string]string{"Hostname": "db.internal", "Username": "reader", "Password": "session-secret", "Database": "app"},
		})
	}
	switchDatabase := model.SourceProfileLoginInput{
		ID:     "no-password",
		Values: []*model.RecordInput{{Key: "Database", Value: "reporting"}},
	}

	if _, err := (&Resolver{}).Mutation().LoginWithSourceProfile(sessionFor(&sameProfile), switchDatabase); err != nil {
		t.Fatalf("expected database switch within the same profile to succeed: %v", err)
	}
	if attempted == nil || attempted.Password != "session-secret" || attempted.Database != "reporting" {
		t.Fatalf("expected the session password to be reused for the same profile, got %#v", attempted)
	}

	attempted = nil
	_, _ = (&Resolver{}).Mutation().LoginWithSourceProfile(sessionFor(&otherProfile), switchDatabase)
	if attempted == nil || attempted.Password != "" {
		t.Fatalf("expected a different profile's session password not to be reused, got %#v", attempted)
	}
}

func TestLoginSourceDoesNotReuseSessionSecretsForConnectionRedirection(t *testing.T) {
	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	var attempted *engine.Credentials
	mock.IsAvailableFunc = func(_ context.Context, config *engine.PluginConfig) bool {
		attempted = config.Credentials
		return false
	}
	setEngineMock(t, mock)
	ctx := testSourceContext("Postgres", map[string]string{
		"Hostname": "db.internal",
		"Username": "reader",
		"Password": "server-owned-secret",
		"Database": "app",
		"Port":     "5432",
		"SSL Mode": "verify-full",
	})

	_, err := (&Resolver{}).Mutation().LoginSource(ctx, model.SourceLoginInput{
		SourceType: "Postgres",
		Values: []*model.RecordInput{
			{Key: "Hostname", Value: "attacker.example"},
			{Key: "Port", Value: "443"},
			{Key: "SSL Mode", Value: "disabled"},
		},
	})

	if err == nil {
		t.Fatal("expected redirected connection without credentials to fail")
	}
	if attempted == nil {
		t.Fatal("expected independent connection attempt")
	}
	if attempted.Password != "" || attempted.Username != "" {
		t.Fatalf("session credentials were reused for redirected connection: %#v", attempted)
	}
	if attempted.Hostname != "attacker.example" {
		t.Fatalf("expected independent request values to be retained, got %#v", attempted)
	}
}

func TestLoginFailsWhenPluginUnavailable(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	mock := testutil.NewPluginMock(engine.DatabaseType("Postgres"))
	mock.IsAvailableFunc = func(context.Context, *engine.PluginConfig) bool { return false }
	setEngineMock(t, mock)

	_, err := mut.LoginSource(context.Background(), model.SourceLoginInput{
		SourceType: "Postgres",
		Values: []*model.RecordInput{
			{Key: "Hostname", Value: "h"},
			{Key: "Username", Value: "u"},
			{Key: "Password", Value: "p"},
			{Key: "Database", Value: "d"},
		},
	})
	if err == nil {
		t.Fatalf("expected login to fail when plugin unavailable")
	}
}

func TestLoginFailsWhenCredentialFormDisabled(t *testing.T) {
	resolver := &Resolver{}
	mut := resolver.Mutation()

	orig := env.DisableCredentialForm
	env.DisableCredentialForm = true
	t.Cleanup(func() { env.DisableCredentialForm = orig })

	_, err := mut.LoginSource(context.Background(), model.SourceLoginInput{
		SourceType: "Postgres",
		Values: []*model.RecordInput{
			{Key: "Hostname", Value: "h"},
			{Key: "Username", Value: "u"},
			{Key: "Password", Value: "p"},
			{Key: "Database", Value: "d"},
		},
	})
	if err == nil {
		t.Fatalf("expected login to fail when credential form disabled")
	}
}

func setEngineMock(t *testing.T, mock *testutil.PluginMock) {
	t.Helper()
	orig := src.MainEngine
	src.MainEngine = &engine.Engine{}
	src.MainEngine.RegistryPlugin(mock.AsPlugin())
	t.Cleanup(func() { src.MainEngine = orig })
}

func setSourceSessionMetadata(t *testing.T, id string, metadata source.TypeSessionMetadata) {
	t.Helper()

	original, ok := sourcecatalog.ResolveSessionMetadata(id)
	sourcecatalog.RegisterSessionMetadata(id, metadata)
	t.Cleanup(func() {
		if ok && original != nil {
			sourcecatalog.RegisterSessionMetadata(id, *original)
		}
	})
}
