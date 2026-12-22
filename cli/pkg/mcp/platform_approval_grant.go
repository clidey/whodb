package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A receipt proves completion to the originating account and client. Never
// replay a mutation response, which may contain credentials or private data.
type approvalReceipt struct {
	Account, Client, Tool string
	ExpiresAt             time.Time
}

func recordPlatformReceipt(ctx context.Context, token string, action *PendingPlatformAction) {
	state := platformStateFor(ctx)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.Receipts == nil {
		state.Receipts = make(map[string]approvalReceipt)
	}
	state.Receipts[token] = approvalReceipt{Account: action.AccountID, Client: action.ClientID, Tool: action.ApprovalTool, ExpiresAt: time.Now().Add(5 * time.Minute)}
}

func platformReceipt(ctx context.Context, token, name string) (ConfirmOutput, bool) {
	runtime := platformRuntimeFromContext(ctx)
	if runtime == nil || runtime.State == nil || !runtime.WriteConsent {
		return ConfirmOutput{}, false
	}
	state := runtime.State
	state.mu.RLock()
	defer state.mu.RUnlock()
	r, ok := state.Receipts[token]
	if !ok || r.Account != runtime.UserID || r.Client != runtime.ClientID || !time.Now().Before(r.ExpiresAt) {
		return ConfirmOutput{}, false
	}
	if name != r.Tool && (name != "whodb_platform_confirm" || platformPolicyFromContext(ctx).namedOnly) {
		return ConfirmOutput{Error: "confirmation token belongs to another operation"}, true
	}
	return ConfirmOutput{Message: "Already executed after approval. Verify the result with a read. No change was repeated."}, true
}

// ExecuteBrowserApproval consumes one server-stored proposal under the
// embedding's serialized state lock. Only a trusted browser decision may call
// this function. No operation arguments are accepted from the browser.
func ExecuteBrowserApproval(ctx context.Context, token, tool string) (ConfirmOutput, error) {
	r := platformRuntimeFromContext(ctx)
	if r == nil || r.State == nil || !r.RequireBrowserApproval || !r.WriteConsent || r.ClientID == "" || tool == "" || r.UserID == "" || r.State.Checkpoint == nil {
		return ConfirmOutput{}, errors.New("authenticated durable approval required")
	}
	state := r.State
	state.mu.Lock()
	a := state.Pending[token]
	if a == nil || a.AccountID != r.UserID || a.ClientID != r.ClientID || a.Host != r.Host || a.ApprovalTool != tool || !matchesNamedWrite(tool, a) || a.InFlight || a.BrowserApproved || !time.Now().Before(a.ExpiresAt) {
		state.mu.Unlock()
		return ConfirmOutput{}, errors.New("pending approval not found or expired")
	}
	a.SingleUse = true
	a.BrowserApproved = true
	a.ApprovedVia = PlatformApprovalBrowser
	state.mu.Unlock()
	// Do not leave an executable approval if the durable claim failed.
	defer func() {
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.Pending[token] == a && !a.InFlight {
			a.BrowserApproved = false
			a.ApprovedVia = ""
			a.SingleUse = false
		}
	}()
	ctx = context.WithValue(ctx, platformPolicyKey{}, platformPolicyRequest{tool: tool, write: true})
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool}}
	_, out, err := HandlePlatformConfirm(ctx, req, ConfirmInput{Token: token})
	if err != nil {
		return ConfirmOutput{}, err
	}
	if out.Error != "" {
		return ConfirmOutput{}, errors.New(out.Error)
	}
	return out, nil
}
