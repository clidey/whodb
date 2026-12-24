package mcp

import (
	"encoding/json"
	"testing"
	"time"
)

func TestApprovalClaimSurvivesLostReply(t *testing.T) {
	const tool = "whodb_platform_create"
	a := &PendingPlatformAction{AccountID: "user", ClientID: "client", ApprovalTool: tool, ExpiresAt: time.Now().Add(time.Minute), BrowserApproved: true, SingleUse: true}
	state := &PlatformState{Pending: map[string]*PendingPlatformAction{"token": a}}
	var checkpoint []byte
	state.Checkpoint = func() error {
		var err error
		checkpoint, err = json.Marshal(state)
		return err
	}
	runtime := &PlatformRuntime{UserID: "user", ClientID: "client", State: state, WriteConsent: true, RequireBrowserApproval: true}
	ctx := WithPlatformRuntime(t.Context(), runtime)
	if _, err := claimPendingPlatformAction(tool, "token", ctx); err != nil {
		t.Fatal(err)
	}
	// Recover on another replica with only the pre-dispatch checkpoint.
	recovered := &PlatformState{}
	if err := json.Unmarshal(checkpoint, recovered); err != nil {
		t.Fatal(err)
	}
	runtime.State = recovered
	recovered.Checkpoint = func() error { t.Fatal("retried dispatch"); return nil }
	if _, err := claimPendingPlatformAction(tool, "token", ctx); err == nil {
		t.Fatal("lost reply allowed a second claim")
	}
	if _, err := ExecuteBrowserApproval(ctx, "token", tool); err == nil {
		t.Fatal("duplicate approval accepted")
	}
}

func TestApprovalReceiptBoundToCallerAndLifetime(t *testing.T) {
	const tool = "whodb_platform_create"
	state := &PlatformState{}
	runtime := &PlatformRuntime{UserID: "user", ClientID: "client", WriteConsent: true, State: state}
	ctx := WithPlatformRuntime(t.Context(), runtime)
	recordPlatformReceipt(ctx, "token", &PendingPlatformAction{AccountID: "user", ClientID: "client", ApprovalTool: tool})
	if out, ok := platformReceipt(ctx, "token", tool); !ok || out.Message == "" {
		t.Fatal("missing receipt")
	}
	runtime.ClientID = "other"
	if _, ok := platformReceipt(ctx, "token", tool); ok {
		t.Fatal("receipt leaked across clients")
	}
	runtime.ClientID = "client"
	runtime.UserID = "other"
	if _, ok := platformReceipt(ctx, "token", tool); ok {
		t.Fatal("receipt leaked across users")
	}
	runtime.UserID = "user"
	state.PruneExpired(time.Now().Add(6 * time.Minute))
	if _, ok := platformReceipt(ctx, "token", tool); ok {
		t.Fatal("expired receipt returned")
	}
}
