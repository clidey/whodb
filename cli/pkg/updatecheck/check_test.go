package updatecheck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/clidey/whodb/cli/pkg/identity"
)

func TestUpgradeNoticeAppearsOncePerCacheInterval(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"tag_name":"v0.142.0"}`)
	}))
	defer server.Close()
	t.Setenv("WHODB_DISABLE_UPDATE_CHECK", "")
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	old := identity.Current()
	t.Cleanup(func() { identity.SetCurrent(old) })
	cfg := old
	cfg.UpdateCheckAPIURL = server.URL
	identity.SetCurrent(cfg)
	if result := Check("0.139.0"); result == nil || !result.UpdateAvailable {
		t.Fatal("missing upgrade notice after release check")
	}
	if result := Check("0.139.0"); result != nil || calls.Load() != 1 {
		t.Fatal("cached upgrade was announced or fetched again")
	}
}
