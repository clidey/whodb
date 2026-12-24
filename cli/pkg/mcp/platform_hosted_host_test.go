package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Hosted schemas leave out workspace.host. A client that listed the catalog
// earlier may still send its own host; any other host is refused.
func TestHostedServerAcceptsOnlyItsOwnHost(t *testing.T) {
	server := NewNamedPlatformServer("host-test")
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(WithPlatformRuntime(ctx, &PlatformRuntime{Host: "https://app.example"}), method, req)
		}
	})
	client := runtimeTestClient(t, server)
	call := func(host string) string {
		workspace := map[string]any{"org": "acme"}
		if host != "" {
			workspace["host"] = host
		}
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: "whodb_platform_projects", Arguments: map[string]any{"workspace": workspace}})
		if err != nil {
			return err.Error()
		}
		data, _ := json.Marshal(result.Content)
		return string(data)
	}
	for _, host := range []string{"", "https://app.example"} {
		// The runtime has no transport, so the call fails after validation.
		if got := call(host); strings.Contains(got, "validating") || strings.Contains(got, "only serves") || !strings.Contains(got, "authenticated platform runtime is required") {
			t.Errorf("host %q: %s", host, got)
		}
	}
	if got := call("https://other.example"); !strings.Contains(got, "this server only serves https://app.example") {
		t.Errorf("other host: %s", got)
	}
}
