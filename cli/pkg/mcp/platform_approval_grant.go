package mcp

import (
	"context"
	"errors"
	"time"

	platformapi "github.com/clidey/whodb/cli/internal/platform"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// PlatformAnswerError is an approved write that reached the platform and was
// answered with an error, for example a refused permission. The platform said
// what happened, so the person who approved can be told. A failure of any
// other kind (a timeout, a lost reply) says nothing about the write.
type PlatformAnswerError struct {
	// Code is the platform's error code, such as FORBIDDEN; it may be empty.
	Code string
	// Message is the platform's own text for the account that approved.
	Message string
}

func (e *PlatformAnswerError) Error() string {
	if e.Code == "" {
		return "the platform answered the approved change with an error: " + e.Message
	}
	return "the platform answered the approved change with an error: " + e.Code + ": " + e.Message
}

// platformActionErrorKey carries a place for the error of the approved write
// itself, which the confirmation's output only holds as text.
type platformActionErrorKey struct{}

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
	// One write only: a plan of several steps may have made its earlier ones.
	single := a.Mutation != "" && a.WorkflowPlanID == ""
	var actionErr error
	ctx = context.WithValue(ctx, platformActionErrorKey{}, &actionErr)
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool}}
	_, out, err := HandlePlatformConfirm(ctx, req, ConfirmInput{Token: token})
	if err != nil {
		return ConfirmOutput{}, err
	}
	if out.Error != "" {
		var answered platformapi.GraphQLError
		if single && errors.As(actionErr, &answered) {
			return ConfirmOutput{}, &PlatformAnswerError{Code: answered.Code, Message: answered.Message}
		}
		return ConfirmOutput{}, errors.New(out.Error)
	}
	return out, nil
}
