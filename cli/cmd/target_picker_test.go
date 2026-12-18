package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clidey/whodb/cli/internal/config"
	"github.com/clidey/whodb/cli/internal/platform"
	"github.com/spf13/cobra"
)

func TestShellTargetReadsAndExplicitLogout(t *testing.T) {
	defer setupTestEnv(t)()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "http://" + r.Host + "/oidc"
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/auth-config":
			fmt.Fprintf(w, `{"version":2,"issuer":%q,"clientId":"cli"}`, issuer)
		case "/oidc/.well-known/openid-configuration":
			fmt.Fprintf(w, `{"issuer":%q,"token_endpoint":%q,"authorization_endpoint":%q}`, issuer, issuer+"/token", issuer+"/authorize")
		case "/oidc/token":
			fmt.Fprint(w, `{"access_token":"test-access","expires_in":3600}`)
		case "/api/query":
			var req struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			switch {
			case strings.Contains(req.Query, "PlatformManifest"):
				fmt.Fprint(w, `{"data":{"PlatformManifest":{"platformVersion":"test","operations":[{"kind":"Query","name":"MyOrganizations"},{"kind":"Query","name":"Projects"},{"kind":"Query","name":"Me"},{"kind":"Query","name":"TransformRun"}]}}}`)
			case strings.Contains(req.Query, "MyOrganizations"):
				fmt.Fprint(w, `{"data":{"MyOrganizations":[{"id":"org","name":"Org"}]}}`)
			case strings.Contains(req.Query, "Projects"):
				fmt.Fprint(w, `{"data":{"Projects":[{"id":"a","orgId":"org","name":"Project A"},{"id":"b","orgId":"org","name":"Project B"}]}}`)
			case strings.Contains(req.Query, "TransformRun"):
				fmt.Fprint(w, `{"data":{"TransformRun":{"id":"run-id","transformId":"transform-id","status":"completed"}}}`)
			case strings.Contains(req.Query, "Me"):
				fmt.Fprint(w, `{"data":{"Me":{"id":"tester","email":"tester@example.test"}}}`)
			default:
				t.Errorf("unexpected query %s", req.Query)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	active := config.PlatformHost{URL: server.URL, AccountID: "tester", DefaultOrgID: "org", DefaultOrgName: "Org", DefaultProjectID: "a", DefaultProjectName: "Project A"}
	other := config.PlatformHost{URL: platform.DefaultHost, AccountID: "other"}
	cfg.SetOnlyPlatformHost(active)
	cfg.UpsertPlatformHost(other)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	for _, host := range []config.PlatformHost{active, other} {
		if err := cfg.SavePlatformRefreshToken(host.URL, host.AccountID, "test-refresh"); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WHODB_PLATFORM_SESSION_ORG", "org")
	t.Setenv("WHODB_PLATFORM_SESSION_PROJECT", "b")
	oldHost, oldFormat, oldLocal := platformHost, platformFormat, platformLogoutLocal
	defer func() { platformHost, platformFormat, platformLogoutLocal = oldHost, oldFormat, oldLocal }()
	platformHost, platformFormat, platformLogoutLocal = "", "json", true
	command := &cobra.Command{}
	command.SetContext(t.Context())
	var out bytes.Buffer
	command.SetOut(&out)
	command.SetErr(io.Discard)
	command.SetIn(strings.NewReader(""))
	for _, inspect := range []*cobra.Command{whoamiCmd, statusCmd} {
		out.Reset()
		if err := inspect.RunE(command, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "Project B") {
			t.Fatalf("%s did not use shell selection: %s", inspect.Name(), out.String())
		}
		saved, err := config.LoadConfigWithoutSecrets()
		if err != nil {
			t.Fatal(err)
		}
		h, ok := saved.GetPlatformHost(active.URL)
		if !ok || h.DefaultProjectID != "a" || saved.Platform.DefaultHost != active.URL {
			t.Fatalf("%s changed the saved target", inspect.Name())
		}
	}
	// Wait inspects the known run rather than submitting another transform.
	oldOrg, oldProject := platformResourceOrg, platformResourceProject
	t.Cleanup(func() { platformResourceOrg, platformResourceProject = oldOrg, oldProject })
	platformResourceOrg, platformResourceProject = "", ""
	wait := newTransformRunWaitCommand()
	if err := wait.Flags().Set("timeout", "100ms"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := wait.RunE(command, []string{"transform-id", "run-id"}); err != nil || !strings.Contains(out.String(), "completed") {
		t.Fatal("inspect existing transform run", err)
	}
	// SDK callers keep the saved scope unless they request shell overrides.
	previousFormat := printTokenFormat
	t.Cleanup(func() { printTokenFormat = previousFormat })
	printTokenFormat = "json"
	command.Flags().Bool("effective-scope", false, "")
	for _, tc := range []struct{ flag, project string }{{"false", "a"}, {"true", "b"}} {
		if err := command.Flags().Set("effective-scope", tc.flag); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := printTokenCmd.RunE(command, nil); err != nil {
			t.Fatal(err)
		}
		var sdk printTokenOutput
		if err := json.Unmarshal(out.Bytes(), &sdk); err != nil || sdk.ProjectID != tc.project || sdk.Host != active.URL || sdk.AccessToken == "" {
			t.Fatal("unexpected SDK credential scope", err)
		}
	}
	if err := logoutCmd.RunE(command, nil); err == nil || !strings.Contains(err.Error(), "--host") {
		t.Fatalf("unattended logout: %v", err)
	}
	platformHost = other.URL
	if err := logoutCmd.Args(command, []string{active.URL}); err == nil {
		t.Fatal("accepted conflicting host arguments")
	}
	platformHost = active.URL
	if err := logoutCmd.RunE(command, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadConfigWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePlatformHost(saved, ""); err == nil {
		t.Fatal("implicitly selected remaining host")
	}
	if _, ok := saved.GetPlatformHost(other.URL); !ok {
		t.Fatal("removed other login")
	}
	platformHost = other.URL
	if err := useCmd.RunE(command, nil); err != nil {
		t.Fatal(err)
	}
	saved, err = config.LoadConfigWithoutSecrets()
	if err != nil || saved.Platform.DefaultHost != other.URL {
		t.Fatal("explicit switch did not persist", err)
	}
	t.Setenv(platform.APIKeyEnv, "test-key")
	if err := useCmd.RunE(command, nil); err == nil {
		t.Fatal("service account changed personal selection")
	}
}

func TestMultipleDatabaseTargetsRequireANameInScripts(t *testing.T) {
	c := &cobra.Command{}
	c.SetIn(strings.NewReader(""))
	connections := []config.Connection{{Name: "first"}, {Name: "second"}}
	if _, err := selectConnection(c, connections); err == nil || !strings.Contains(err.Error(), "--connection NAME") {
		t.Fatal(err)
	}
	got, err := selectConnection(c, connections[1:])
	if err != nil || got.Name != "second" {
		t.Fatal(got, err)
	}
}

func TestManagementRoutesAndDiscovery(t *testing.T) {
	configureRuntime()
	for _, path := range []string{"projects export", "projects clone", "projects import", "edge runs get", "edge runs list", "transforms runs list", "transforms runs get", "transforms runs cancel", "transforms runs wait", "mcp setup", "auth print-token", "agent schema"} {
		c := commandAt(rootCmd, path)
		if c == nil || !c.Runnable() {
			t.Errorf("no handler for %s", path)
		}
	}
	index := installedCommandIndex(rootCmd)
	for _, path := range []string{"agent schema", "resources", "edge runs get", "login", "mcp serve"} {
		found := false
		for _, v := range index {
			if v["path"] == path {
				if v["runnable"] != (path != "resources") {
					t.Errorf("%s has wrong runnable status: %v", path, v["runnable"])
				}
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s missing from installed index", path)
		}
	}
}

func commandAt(root *cobra.Command, path string) *cobra.Command {
	for _, name := range strings.Fields(path) {
		var found *cobra.Command
		for _, child := range root.Commands() {
			if child.Name() == name {
				found = child
				break
			}
		}
		if found == nil {
			return nil
		}
		root = found
	}
	return root
}
