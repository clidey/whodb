package mcp

import (
	"strings"
	"testing"
)

// The text instruction carries the link to the write's own card and leaves
// opening it to the user's request.
func TestBrowserApprovalWarningOffersThePage(t *testing.T) {
	ctx := WithPlatformRuntime(t.Context(), &PlatformRuntime{Host: "https://app.example", RequireBrowserApproval: true})
	warning := platformConfirmationWarning(ctx, "secret-token", nil)
	link := "https://app.example/mcp-approvals?approval=" + PlatformApprovalID("secret-token")
	for _, want := range []string{link, "offer to open it in their browser; open it only if they ask", "never approve", "Approval runs the change immediately", "Verify the result with a read"} {
		if !strings.Contains(warning, want) {
			t.Errorf("warning lacks %q: %s", want, warning)
		}
	}
	for _, unwanted := range []string{"without asking", "xdg-open", "open '<url>'"} {
		if strings.Contains(warning, unwanted) {
			t.Errorf("warning still directs the assistant to open the page: %q", unwanted)
		}
	}
	if strings.Contains(warning, "secret-token") {
		t.Error("warning puts the confirmation token in the link")
	}
	if local := platformConfirmationWarning(t.Context(), "secret-token", nil); strings.Contains(local, "mcp-approvals") {
		t.Errorf("local warning names the approvals page: %s", local)
	}
}
