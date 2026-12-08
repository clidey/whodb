//go:build e2e_cli

package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clidey/whodb/cli/e2e/testharness"
)

func TestCLI_PackageDryRun(t *testing.T) {
	defer testharness.SetupCleanEnv(t)()
	preview := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Query string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", 400)
			return
		}
		if strings.HasPrefix(strings.TrimSpace(request.Query), "query") {
			for _, op := range []string{"PreviewCreatePackage", "PreviewInstallPackage", "PreviewSharedPackageInstall"} {
				if strings.Contains(request.Query, op+"(") {
					preview <- op
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{op: map[string]bool{"valid": true}}})
					return
				}
			}
		}
		t.Errorf("unexpected GraphQL document: %s", request.Query)
		http.Error(w, "unexpected operation", 400)
	}))
	defer server.Close()
	t.Setenv("WHODB_PLATFORM_API_KEY", "local-fixture")
	t.Setenv("WHODB_PLATFORM_SESSION_HOST", server.URL)
	t.Setenv("WHODB_PLATFORM_SESSION_ORG", "org-id")
	t.Setenv("WHODB_PLATFORM_SESSION_PROJECT", "project-id")
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(`{"name":"test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args      []string
		operation string
	}{
		{[]string{"create", "--file", path}, "PreviewCreatePackage"},
		{[]string{"install", "package-id"}, "PreviewInstallPackage"},
		{[]string{"install-shared", "fixture-share-token"}, "PreviewSharedPackageInstall"},
	} {
		args := append([]string{"packages"}, tc.args...)
		_, stderr, code := testharness.RunCLI(t, append(args, "--dry-run", "--yes", "--format", "json")...)
		testharness.RequireSuccess(t, stderr, code)
		select {
		case op := <-preview:
			if op != tc.operation {
				t.Fatalf("got %s, want %s", op, tc.operation)
			}
		default:
			t.Fatal("missing preview request")
		}
	}
}

func TestCLI_TransformNameMatchingRunVerb(t *testing.T) {
	defer testharness.SetupCleanEnv(t)()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string
			Variables map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		switch {
		case strings.Contains(request.Query, "ProjectTransforms("):
			_, _ = w.Write([]byte(`{"data":{"ProjectTransforms":[{"id":"transform-id","name":"get"}]}}`))
		case strings.Contains(request.Query, "TransformRuns("):
			if request.Variables["transformId"] != "transform-id" || request.Variables["limit"] != float64(3) {
				t.Errorf("unexpected run arguments: %v", request.Variables)
			}
			_, _ = w.Write([]byte(`{"data":{"TransformRuns":[{"id":"run-id"}]}}`))
		default:
			t.Errorf("unexpected GraphQL document: %s", request.Query)
			http.Error(w, "unexpected operation", 400)
		}
	}))
	defer server.Close()
	t.Setenv("WHODB_PLATFORM_API_KEY", "local-fixture")
	t.Setenv("WHODB_PLATFORM_SESSION_HOST", server.URL)
	t.Setenv("WHODB_PLATFORM_SESSION_ORG", "org-id")
	t.Setenv("WHODB_PLATFORM_SESSION_PROJECT", "project-id")
	out, stderr, code := testharness.RunCLI(t, "transforms", "runs", "list", "get", "--limit", "3", "--format", "json")
	testharness.RequireSuccess(t, stderr, code)
	if !strings.Contains(out, "run-id") {
		t.Fatalf("missing run in output: %s", out)
	}
}

func TestCLI_RetiredManagementCommandsFail(t *testing.T) {
	defer testharness.SetupCleanEnv(t)()
	for _, args := range [][]string{
		{"login", "https://staging.example.test"}, {"use", "https://staging.example.test"},
		{"workspace", "switch"}, {"logout", "https://staging.example.test"}, {"setup", "inspect"},
		{"transforms", "runs", "nightly"}, {"transforms", "runs", "get"}, {"transforms", "get-run", "a", "b"}, {"transforms", "cancel-run", "a"},
		{"edge", "run", "a"}, {"edge", "runs", "a"}, {"projects", "diff"}, {"mcp", "inspect"}, {"resources", "diff"}, {"export-project"},
		{"packages", "preview-create"}, {"packages", "preview-install", "id"}, {"packages", "preview-shared", "id"}, {"packages", "install", "id", "--preview", "--yes"},
		{"secrets", "describe", "id"}, {"ai-providers", "describe", "id"}, {"ontologies", "describe", "id"}, {"folders", "describe", "id"},
		{"mcp", "serve", "--host", "localhost"}, {"mcp", "serve", "--confirm-writes"}, {"mcp", "serve", "--allow-write"}, {"mcp", "serve", "--read-only"},
	} {
		_, stderr, code := testharness.RunCLI(t, args...)
		if code == 0 || (!strings.Contains(stderr, "unknown") && !strings.Contains(stderr, "arg")) {
			t.Errorf("%v: exit %d: %s", args, code, stderr)
		}
	}
}
