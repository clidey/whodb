package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Approval methods a hosted user can choose for MCP writes.
const (
	// PlatformApprovalBrowser approves on the hosted approvals page, in the
	// user's own browser session. It is always available.
	PlatformApprovalBrowser = "browser"
	// PlatformApprovalDialog approves in the client's own dialog (MCP form
	// elicitation). The assistant cannot answer it, but the server cannot tell
	// whether a person did: a client can answer it automatically. It is the
	// default for a user who has chosen no method.
	PlatformApprovalDialog = "dialog"
)

// PlatformApprovals configures how a hosted embedding asks for write approval
// from clients that support MCP elicitation. Nil keeps the text instruction.
type PlatformApprovals struct {
	// Mode is the user's chosen method, PlatformApprovalBrowser or
	// PlatformApprovalDialog. A write keeps the method it was prepared under.
	Mode string
	// PageURL is the hosted approvals page the client is asked to open.
	PageURL string
	// OrgRequiresBrowser reports whether an organization requires browser
	// approval for every write in it. It is asked again just before a write
	// runs, so a policy set after a dialog approval still applies.
	OrgRequiresBrowser func(orgID string) bool
}

// approvalStatePrefix marks the request state the server hands out with an
// approval request, so a retry is recognised as an answer to it.
const approvalStatePrefix = "whodb-approval:"

// PlatformApprovalID is the public identifier of a pending write: safe to put
// in a URL, unlike its confirmation token.
func PlatformApprovalID(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:8])
}

// dialogMutations are the only writes a client's dialog may approve: content
// edits inside a project that change no access, run no code with outside
// effects, hold no credentials and delete nothing. Every other write, including
// any added later, is approved in the browser.
var dialogMutations = map[string]bool{
	"CreateApp": true, "UpdateApp": true, "UpsertAppFile": true, "GenerateApp": true, "CancelAppGeneration": true,
	"RestoreApp": true, "RestoreAppVersionToDraft": true,
	"CreateDataset": true, "UpdateDataset": true, "RestoreDataset": true, "RestoreDatasetVersionToDraft": true,
	"MoveProjectFile": true, "RenameProjectFile": true, "RestoreProjectFile": true, "UploadProjectFile": true, "PromoteFileToDataset": true,
	"CreateProjectFolder": true, "MoveProjectFolder": true, "RenameProjectFolder": true, "RestoreProjectFolder": true,
	"CreateFunction": true, "UpdateFunction": true, "RestoreFunction": true, "TestFunction": true, "PreviewFunction": true, "GenerateFunctionTestInput": true,
	"CreateOntology": true, "UpdateOntology": true, "RestoreOntology": true, "RestoreOntologyVersionToDraft": true, "ReembedOntology": true,
	"OntologyAddRow": true, "OntologyAddRows": true, "OntologyUpdateRow": true, "SaveBehavior": true,
	"CreateOntologyFastLookup": true, "CreateOntologyReference": true,
	"SaveTransform": true, "RestoreTransform": true, "RestoreTransformVersionToDraft": true,
	"CreatePlatformSourceObject": true, "UpdatePlatformSourceObject": true,
	"CreateProject": true, "RenameProject": true,
}

// PlatformActionRequiresBrowser reports whether a pending write may only be
// approved in the browser, whatever the user's or organization's setting. A
// write is dialog-eligible only when it is on the list above and names no
// organization other than its own workspace's. Workflows and bundles run
// several writes, so they always use the browser.
func PlatformActionRequiresBrowser(action *PendingPlatformAction) bool {
	if action == nil || action.WorkflowPlanID != "" || action.BundlePlan != nil || !dialogMutations[action.Mutation] {
		return true
	}
	return namesAnotherOrganization(action.Variables, action.OrgID)
}

// namesAnotherOrganization reports whether a payload carries an organization
// ID other than own, at any depth. The organization policy is checked against
// the workspace organization, so such a write cannot be approved by dialog.
func namesAnotherOrganization(value any, own string) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			normalized := strings.ToLower(approvalKeySeparators.Replace(key))
			if id, ok := child.(string); ok && id != "" && id != own && (normalized == "orgid" || normalized == "organizationid" || normalized == "targetorgid" || normalized == "targetorganizationid") {
				return true
			}
			if namesAnotherOrganization(child, own) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if namesAnotherOrganization(child, own) {
				return true
			}
		}
	}
	return false
}

func platformApprovalsFromContext(ctx context.Context) *PlatformApprovals {
	if runtime := platformRuntimeFromContext(ctx); runtime != nil && runtime.RequireBrowserApproval {
		return runtime.Approvals
	}
	return nil
}

// platformDialogAllowed reports whether the action may be approved, or run on
// an approval given, in the client's dialog right now.
func platformDialogAllowed(ctx context.Context, action *PendingPlatformAction) bool {
	approvals := platformApprovalsFromContext(ctx)
	if approvals == nil || action.ApprovalMode != PlatformApprovalDialog || PlatformActionRequiresBrowser(action) {
		return false
	}
	return approvals.OrgRequiresBrowser == nil || !approvals.OrgRequiresBrowser(action.OrgID)
}

// clientElicitation reports which elicitation modes the calling client accepts
// inside a tool result. Results carrying input requests need protocol
// 2026-07-28 or later: an older client cannot be asked mid-call by a
// stateless server.
func clientElicitation(req *mcp.CallToolRequest) (form, link bool) {
	if req == nil || req.Session == nil {
		return false, false
	}
	params := req.Session.InitializeParams()
	if params == nil || params.ProtocolVersion < "2026-07-28" {
		return false, false
	}
	caps := req.ClientCapabilities()
	if caps == nil || caps.Elicitation == nil {
		return false, false
	}
	if caps.Elicitation.Form == nil && caps.Elicitation.URL == nil {
		return true, false
	}
	return caps.Elicitation.Form != nil, caps.Elicitation.URL != nil
}

// pendingOwnedAction returns the caller's own unexpired, unclaimed action.
func pendingOwnedAction(ctx context.Context, token string) *PendingPlatformAction {
	state := platformStateFor(ctx)
	runtime := platformRuntimeFromContext(ctx)
	state.mu.RLock()
	defer state.mu.RUnlock()
	action := state.Pending[token]
	if action == nil || action.InFlight || runtime == nil || action.AccountID != runtime.UserID || !pendingActionOwnedByClient(action, ctx) {
		return nil
	}
	return action
}

// platformApprovalRequest turns a freshly prepared write into a request the
// client shows the user: its own dialog when the dialog is allowed, or a link
// to the approvals page. It returns nil when the client supports neither, and
// the caller keeps the text instruction.
func platformApprovalRequest(ctx context.Context, req *mcp.CallToolRequest, token string) *mcp.CallToolResult {
	approvals := platformApprovalsFromContext(ctx)
	if approvals == nil || token == "" {
		return nil
	}
	form, link := clientElicitation(req)
	action := pendingOwnedAction(ctx, token)
	if action == nil {
		return nil
	}
	if action.ApprovalTool != "" && action.ApprovalTool != req.Params.Name {
		return nil
	}
	if form && platformDialogAllowed(ctx, action) {
		state := platformStateFor(ctx)
		state.mu.Lock()
		action.DialogOffered = true
		state.mu.Unlock()
		return &mcp.CallToolResult{
			InputRequests: mcp.InputRequestMap{"approve": &mcp.ElicitParams{
				Mode:    "form",
				Message: platformDialogMessage(state, action),
				RequestedSchema: map[string]any{
					"type":       "object",
					"properties": map[string]any{"approve": map[string]any{"type": "boolean", "title": "Approve this write", "default": false}},
					"required":   []string{"approve"},
				},
			}},
			RequestState: approvalStatePrefix + token,
		}
	}
	if link && approvals.PageURL != "" {
		return platformLinkRequest(approvals, action, token)
	}
	return nil
}

func platformLinkRequest(approvals *PlatformApprovals, action *PendingPlatformAction, token string) *mcp.CallToolResult {
	id := PlatformApprovalID(token)
	target := approvals.PageURL + "?approval=" + url.QueryEscape(id)
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{"open": &mcp.ElicitParams{
			Mode:          "url",
			URL:           target,
			ElicitationID: id,
			Message:       "Review and approve this WhoDB write in your browser: " + visibleApprovalText(action.Summary),
		}},
		RequestState: approvalStatePrefix + token,
	}
}

// platformContinueRequest asks the user to come back once they have approved
// in the browser. The answer approves nothing: the browser approval is checked.
func platformContinueRequest(token string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{"continue": &mcp.ElicitParams{
			Mode:    "form",
			Message: "Approve the write on the WhoDB approvals page, then continue here. Continuing does not approve it.",
			RequestedSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"approved": map[string]any{"type": "boolean", "title": "I approved it in the browser", "default": false}},
			},
		}},
		RequestState: approvalStatePrefix + token,
	}
}

// maxDialogMessage keeps the dialog readable; the browser page shows everything.
const maxDialogMessage = 4000

func platformDialogMessage(state *PlatformState, action *PendingPlatformAction) string {
	var b strings.Builder
	b.WriteString(visibleApprovalText(action.Summary))
	if action.ProjectName != "" {
		b.WriteString("\nProject: " + visibleApprovalText(action.ProjectName))
	}
	b.WriteString("\n\nThis write will send:")
	state.mu.RLock()
	items := state.approvalItems(action)
	state.mu.RUnlock()
	for _, item := range items {
		line := "\n- " + item.Step
		if item.Field != "" {
			line += " · " + item.Field + ": " + item.Value
		}
		if b.Len()+len(line) > maxDialogMessage {
			b.WriteString("\n- … more values; open the WhoDB approvals page to see them all.")
			break
		}
		b.WriteString(line)
	}
	b.WriteString("\n\nApproving runs it at once.")
	return b.String()
}

// platformApprovalAnswer handles the client's retry after an approval request.
// handled is false when the call carries no answer of ours.
func platformApprovalAnswer(ctx context.Context, req *mcp.CallToolRequest) (handled bool, result *mcp.CallToolResult, output any, err error) {
	if platformApprovalsFromContext(ctx) == nil || req == nil || req.Params == nil || !strings.HasPrefix(req.Params.RequestState, approvalStatePrefix) {
		return false, nil, nil, nil
	}
	token := strings.TrimPrefix(req.Params.RequestState, approvalStatePrefix)
	action := pendingOwnedAction(ctx, token)
	if action == nil {
		return true, nil, ConfirmOutput{Error: "this write is no longer pending: it expired, was rejected or withdrawn, or already ran"}, nil
	}
	if ((action.ApprovalTool != "" || platformPolicyFromContext(ctx).namedOnly) && req.Params.Name != action.ApprovalTool) || !matchesNamedWrite(req.Params.Name, action) {
		return true, nil, ConfirmOutput{Error: "confirmation token belongs to another operation"}, nil
	}
	confirm := func() (bool, *mcp.CallToolResult, any, error) {
		// The retried call's workspace argument is the write's own, already
		// recorded in the action; it is not a second target to compare with
		// (a delete records the project, while its call names only the org).
		confirmCtx, _ := platformRequestContext(ctx, req.Session, nil)
		res, out, err := HandlePlatformConfirm(confirmCtx, req, ConfirmInput{Token: token})
		return true, res, out, err
	}
	if action.BrowserApproved && action.ApprovedVia == PlatformApprovalBrowser {
		return confirm()
	}
	if answer, ok := req.Params.InputResponses["approve"].(*mcp.ElicitResult); ok {
		state := platformStateFor(ctx)
		switch {
		case answer.Action == "accept" && answer.Content["approve"] == true:
			// The answer counts only for a dialog the server offered for this
			// write, while the dialog is still allowed for it.
			state.mu.Lock()
			allowed := action.DialogOffered && !action.BrowserApproved && platformDialogAllowed(ctx, action)
			if allowed {
				action.BrowserApproved = true
				action.ApprovedVia = PlatformApprovalDialog
			}
			state.mu.Unlock()
			if !allowed {
				return true, nil, ConfirmOutput{Error: "this write must be approved on the WhoDB approvals page"}, nil
			}
			return confirm()
		case answer.Action == "cancel":
			return true, nil, platformPendingNotice(ctx, token, action), nil
		default:
			state.DecidePendingApproval(action.AccountID, token, false)
			return true, nil, ConfirmOutput{Message: "The user rejected this write. Nothing was changed."}, nil
		}
	}
	// After the page opens, the user is asked once to continue. A second
	// answer without a browser approval ends the call: the write stays pending
	// and the assistant can confirm it later.
	if answer, ok := req.Params.InputResponses["open"].(*mcp.ElicitResult); ok && answer.Action == "accept" {
		return true, platformContinueRequest(token), nil, nil
	}
	return true, nil, platformPendingNotice(ctx, token, action), nil
}

// platformPendingNotice tells the assistant the write is still waiting, so it
// can confirm after the user approves on the page.
func platformPendingNotice(ctx context.Context, token string, action *PendingPlatformAction) ConfirmOutput {
	if platformPolicyFromContext(ctx).namedOnly {
		return ConfirmOutput{Message: fmt.Sprintf("After the user approves %q in WhoDB, call %s with confirmation_token %s.", action.Summary, action.ApprovalTool, token)}
	}
	return ConfirmOutput{Message: fmt.Sprintf("The write %q is still waiting for approval on the WhoDB approvals page. After the user approves it there, call whodb_platform_confirm with token %s.", action.Summary, token)}
}

// platformApprovalOutput places an approval answer under the "approval" field
// every platform tool's output schema declares. Clients require structured
// output that matches the schema of the tool they called.
func platformApprovalOutput(answer any) (*mcp.CallToolResult, map[string]any) {
	output := map[string]any{"approval": answer}
	if confirm, ok := answer.(ConfirmOutput); ok {
		if confirm.RequestID != "" {
			output["request_id"] = confirm.RequestID
		}
	}
	// toolErrorMiddleware marks a failed approval (approval.error) as an error.
	return nil, output
}

// confirmationToken returns the token of a write the handler just prepared.
func confirmationToken(output map[string]any) string {
	if output["confirmation_required"] != true {
		return ""
	}
	token, _ := output["confirmation_token"].(string)
	return token
}
