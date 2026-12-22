package mcp

import (
	"strings"
	"testing"
)

// A hosted server cannot open the user's browser, so the text instruction
// carries the link to the write's own card and tells the assistant to open it.
func TestBrowserApprovalWarningTellsTheAssistantToOpenThePage(t *testing.T) {
	ctx := WithPlatformRuntime(t.Context(), &PlatformRuntime{Host: "https://app.example", RequireBrowserApproval: true})
	warning := platformConfirmationWarning(ctx, "secret-token", nil)
	link := "https://app.example/mcp-approvals?approval=" + PlatformApprovalID("secret-token")
	for _, want := range []string{link, "open that page in their default browser now", "never approve", "Approval runs the change immediately", "Verify the result with a read"} {
		if !strings.Contains(warning, want) {
			t.Errorf("warning lacks %q: %s", want, warning)
		}
	}
	if strings.Contains(warning, "secret-token") {
		t.Error("warning puts the confirmation token in the link")
	}
	if local := platformConfirmationWarning(t.Context(), "secret-token", nil); strings.Contains(local, "mcp-approvals") {
		t.Errorf("local warning names the approvals page: %s", local)
	}
}
