package cmd

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/clidey/whodb/cli/internal/config"
	"github.com/spf13/cobra"
)

func TestReplacingLoginKeepsNewCredential(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		sameAccount, dropResponse bool
	}{
		{"different account", false, false},
		{"different account with lost response", false, true},
		{"same account with lost response", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) { testReplacePlatformLogin(t, tc.sameAccount, tc.dropResponse) })
	}
}

func testReplacePlatformLogin(t *testing.T, sameAccount, dropResponse bool) {
	t.Helper()
	// Different session IDs permit independent revocation even for the same account.
	oldToken := "header.eyJzaWQiOiJvbGQifQ.fixture"
	newToken := "header.eyJzaWQiOiJuZXcifQ.fixture"
	defer setupTestEnv(t)()
	var revoked atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "http://" + r.Host + "/issuer"
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/auth-config":
			fmt.Fprintf(w, `{"version":2,"issuer":%q,"clientId":"cli"}`, issuer)
		case "/issuer/.well-known/openid-configuration":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"revocation_endpoint":%q}`, issuer, issuer+"/authorize", issuer+"/token", issuer+"/revoke")
		case "/issuer/revoke":
			if r.FormValue("token") != oldToken {
				t.Error("revocation did not use the previous account")
			}
			revoked.Store(true)
			if !dropResponse {
				return
			}
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg, err := config.LoadConfigWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	old := config.PlatformHost{URL: server.URL, AccountID: "old"}
	next := config.PlatformHost{URL: server.URL, AccountID: "new"}
	if sameAccount {
		next.AccountID = old.AccountID
	}
	cfg.SetOnlyPlatformHost(old)
	if err := cfg.SavePlatform(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SavePlatformRefreshToken(server.URL, old.AccountID, oldToken); err != nil {
		t.Fatal(err)
	}
	err = savePlatformLogin(t.Context(), cfg, next, newToken, true)
	if !revoked.Load() {
		t.Fatal("previous credential was never revoked")
	}
	if dropResponse {
		if err == nil || !strings.Contains(err.Error(), "new login saved") {
			t.Fatalf("expected uncertain revocation after saving the new login, got %v", err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	check := func(want config.PlatformHost, token string) {
		t.Helper()
		saved, err := config.LoadConfigWithoutSecrets()
		if err != nil {
			t.Fatal(err)
		}
		h, ok := saved.GetPlatformHost(server.URL)
		if !ok || h.AccountID != want.AccountID || saved.Platform.DefaultHost != server.URL {
			t.Fatal("incorrect saved account or default")
		}
		actual, err := saved.GetPlatformRefreshToken(server.URL, h.AccountID)
		if err != nil || actual != token {
			t.Fatal("saved refresh credential does not match account")
		}
	}
	check(next, newToken)
	if _, err := cfg.GetPlatformRefreshToken(server.URL, old.AccountID); !sameAccount && !config.IsKeyringNotFound(err) {
		t.Fatal("old credential remained after revocation")
	}

	// A failed device sign-in (this provider offers no device endpoint) never
	// touches the working replacement session.
	oldHost, oldYes, oldDevice := platformHost, platformLoginYes, platformNoBrowser
	defer func() { platformHost, platformLoginYes, platformNoBrowser = oldHost, oldYes, oldDevice }()
	platformHost, platformLoginYes, platformNoBrowser = server.URL, true, true
	c := &cobra.Command{}
	c.SetErr(io.Discard)
	if err := loginCmd.RunE(c, nil); err == nil {
		t.Fatal("expected failed device sign-in")
	}
	check(next, newToken)
}

func TestSwitchFromStaleShellPreservesLaterLogin(t *testing.T) {
	defer setupTestEnv(t)()
	a := config.PlatformHost{URL: "https://a.example.test", AccountID: "a"}
	b := config.PlatformHost{URL: "https://b.example.test", AccountID: "b"}
	first, err := config.LoadConfigWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	first.SetOnlyPlatformHost(a)
	if err := first.SavePlatform(); err != nil {
		t.Fatal(err)
	}
	other, err := config.LoadConfigWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if err := savePlatformLogin(t.Context(), other, b, "test-only", true); err != nil {
		t.Fatal(err)
	}
	if err := withSavedHost(t.Context(), first, a.URL, func(latest *config.Config, h *config.PlatformHost) error {
		latest.SetDefaultPlatformHost(h.URL)
		return latest.SavePlatform()
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadConfigWithoutSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.GetPlatformHost(b.URL); !ok || saved.Platform.DefaultHost != a.URL {
		t.Fatal("stale shell overwrote a later login")
	}
	saved.RemovePlatformHost(a.URL)
	if err := saved.SavePlatform(); err != nil {
		t.Fatal(err)
	}
	if err := withSavedHost(t.Context(), first, a.URL, func(*config.Config, *config.PlatformHost) error { t.Fatal("changed a removed account"); return nil }); err == nil {
		t.Fatal("resurrected a removed login")
	}
}

func TestStaleBookmarkSavePreservesHostSwitch(t *testing.T) {
	defer setupTestEnv(t)()
	old, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	a := config.PlatformHost{URL: "https://a.example.test", AccountID: "a"}
	b := config.PlatformHost{URL: "https://b.example.test", AccountID: "b"}
	old.SetOnlyPlatformHost(a)
	old.UpsertPlatformHost(b)
	if err := old.SavePlatform(); err != nil {
		t.Fatal(err)
	}
	bookmarks, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := withSavedHost(t.Context(), old, b.URL, func(latest *config.Config, h *config.PlatformHost) error {
		latest.SetDefaultPlatformHost(h.URL)
		return latest.SavePlatform()
	}); err != nil {
		t.Fatal(err)
	}
	bookmarks.AddSavedQuery("example", "select 1")
	if err := bookmarks.Save(); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Platform.DefaultHost != b.URL || len(saved.GetSavedQueries()) != 1 {
		t.Fatalf("bookmark save left host %q and %d queries", saved.Platform.DefaultHost, len(saved.GetSavedQueries()))
	}
}
