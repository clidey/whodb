package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clidey/whodb/cli/internal/config"
	platformapi "github.com/clidey/whodb/cli/internal/platform"
)

// PlatformState holds one principal's confirmations and workflow plans. Embedders
// must persist it encrypted and serialize access across their replicas.
type PlatformState struct {
	// Checkpoint persists an execution claim before a confirmed mutation begins.
	Checkpoint         func() error `json:"-"`
	Pending            map[string]*PendingPlatformAction
	Receipts           map[string]approvalReceipt `json:",omitempty"`
	IdempotencyPending map[string]string
	IdempotencyDone    map[string]time.Time
	IdempotencyResults map[string]platformIdempotencyResult
	Workflows          []platformWorkflowPlan
	mu                 sync.RWMutex
}

// PendingApproval describes a hosted write awaiting approval in WhoDB.
type PendingApproval struct {
	Token   string
	Preview *PlatformActionPreview
	// Items are the values the stored action will execute.
	Items []PlatformApprovalItem
	// Approved is true once the user approved the action and the client has
	// not run it yet; the user can still withdraw it.
	Approved  bool
	ExpiresAt time.Time
}

// PendingApprovals returns the given account's unexpired actions that have not
// started running, approved or not.
func (s *PlatformState) PendingApprovals(accountID string) []PendingApproval {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	var result []PendingApproval
	for token, action := range s.Pending {
		if action.AccountID == accountID && now.Before(action.ExpiresAt) && !action.InFlight {
			result = append(result, PendingApproval{Token: token, Preview: action.Preview(), Items: s.approvalItems(action), Approved: action.BrowserApproved, ExpiresAt: action.ExpiresAt})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ExpiresAt.Before(result[j].ExpiresAt) })
	return result
}

// DecidePendingApproval records browser approval or discards a pending action.
func (s *PlatformState) DecidePendingApproval(accountID, token string, approve bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	action := s.Pending[token]
	if action == nil || action.AccountID != accountID || !time.Now().Before(action.ExpiresAt) || action.InFlight {
		return false
	}
	if approve {
		action.BrowserApproved = true
		action.ApprovedVia = PlatformApprovalBrowser
	} else {
		delete(s.Pending, token)
		if action.IdempotencyKey != "" {
			delete(s.IdempotencyPending, action.IdempotencyKey)
		}
	}
	return true
}

// PruneExpired removes sensitive actions and old workflow state after their lifetime.
func (s *PlatformState) PruneExpired(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, action := range s.Pending {
		if !now.Before(action.ExpiresAt) && (!action.InFlight || !now.Before(action.ExpiresAt.Add(30*24*time.Hour))) {
			delete(s.Pending, token)
		}
	}
	for token, receipt := range s.Receipts {
		if !now.Before(receipt.ExpiresAt) {
			delete(s.Receipts, token)
		}
	}
	for key, token := range s.IdempotencyPending {
		if s.Pending[token] == nil {
			delete(s.IdempotencyPending, key)
		}
	}
	for key, completed := range s.IdempotencyDone {
		if !now.Before(completed.Add(30 * 24 * time.Hour)) {
			delete(s.IdempotencyDone, key)
			delete(s.IdempotencyResults, key)
		}
	}
	pruneWorkflowPayloads(s.Workflows, now)
	plans := s.Workflows[:0]
	for _, plan := range s.Workflows {
		if now.Before(plan.UpdatedAt.Add(30 * 24 * time.Hour)) {
			plans = append(plans, plan)
		}
	}
	s.Workflows = plans
}

// NextCleanupAt returns when persisted state next needs pruning, or zero if empty.
// The caller must serialize state access; checkpoints can run while mu is held.
func (s *PlatformState) NextCleanupAt() time.Time {
	var next time.Time
	add := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	for _, action := range s.Pending {
		if action.InFlight {
			add(action.ExpiresAt.Add(30 * 24 * time.Hour))
		} else {
			add(action.ExpiresAt)
		}
	}
	for _, receipt := range s.Receipts {
		add(receipt.ExpiresAt)
	}
	for _, completed := range s.IdempotencyDone {
		add(completed.Add(30 * 24 * time.Hour))
	}
	for _, plan := range s.Workflows {
		if plan.StagedUntil != nil && plan.Status != "expired" && plan.Status != "completed" {
			add(*plan.StagedUntil)
		}
		add(plan.UpdatedAt.Add(30 * 24 * time.Hour))
	}
	return next
}

var defaultPlatformState = NewPlatformState()

// NewPlatformState creates isolated platform execution state.
func NewPlatformState() *PlatformState {
	return &PlatformState{Pending: map[string]*PendingPlatformAction{}, IdempotencyPending: map[string]string{}, IdempotencyDone: map[string]time.Time{}}
}

// PlatformRuntime supplies an embedding's identity, transport and principal-owned
// state. It never reads local login configuration or follows a different host.
type PlatformRuntime struct {
	Host                   string
	UserID                 string
	Email                  string
	Transport              http.RoundTripper
	State                  *PlatformState
	RequireBrowserApproval bool
	// WriteConsent reports that the caller's grant allows writes. Tools that
	// are reads for one input and writes for another check it themselves.
	WriteConsent bool
	// ClientID identifies the connected client, so one client cannot see or
	// confirm what another prepared for the same user.
	ClientID string
	// Approvals asks elicitation-capable clients for approval directly.
	Approvals *PlatformApprovals
}

type platformRuntimeKey struct{}
type generatedPlatformUploadKey struct{}

// WithPlatformRuntime attaches the authenticated runtime for one request.
func WithPlatformRuntime(ctx context.Context, runtime *PlatformRuntime) context.Context {
	return context.WithValue(ctx, platformRuntimeKey{}, runtime)
}

func platformRuntimeFromContext(ctx context.Context) *PlatformRuntime {
	runtime, _ := ctx.Value(platformRuntimeKey{}).(*PlatformRuntime)
	return runtime
}

func hasPlatformRuntime(contexts ...context.Context) bool {
	return len(contexts) > 0 && platformRuntimeFromContext(contexts[0]) != nil
}

func platformStateFor(contexts ...context.Context) *PlatformState {
	if hasPlatformRuntime(contexts...) {
		return platformRuntimeFromContext(contexts[0]).State
	}
	return defaultPlatformState
}

// NewPlatformServer registers the shared platform tools, prompts and resources
// with the embedding application's version and without local database,
// configuration or browser-capture tools.
func NewPlatformServer(readOnly bool, applicationVersion string) *mcp.Server {
	return newPlatformServer(readOnly, applicationVersion, false)
}

// NewReadOnlyNamedPlatformServer exposes the plugin's individually named reads.
func NewReadOnlyNamedPlatformServer(applicationVersion string) *mcp.Server {
	return newPlatformServer(true, applicationVersion, true)
}

// NewNamedPlatformServer exposes individual operations with same-tool approval
// for clients that do not support generic dispatch or saved workflows.
func NewNamedPlatformServer(applicationVersion string) *mcp.Server {
	return newPlatformServer(false, applicationVersion, true)
}

func newPlatformServer(readOnly bool, applicationVersion string, namedOnly bool) *mcp.Server {
	instructions := "This hosted connection uses the authenticated account on this host. Supply workspace {org, project} on each workspace call; it applies to that call only, and org and project each take an ID, slug or name. Discover the catalog with tools/list and whodb://platform/schema. Read grants and writes depend on your authorization. Approval runs the exact preview. Verify with a read instead of calling a write tool again. Check pagination and completeness before drawing conclusions."
	if namedOnly {
		instructions = "Use tools/list to find individual WhoDB operations. Pass workspace {org, project} on each workspace call; it applies to that call only, and org and project each take an ID, slug or name. Check pagination before drawing conclusions. Review each change separately. WhoDB approval runs the change. Verify with a read. Never repeat a write to finish it. Verify the result before starting dependent changes."
	}
	if readOnly {
		instructions = "Use tools/list for available reads. Pass workspace {org, project} on each workspace call; it applies to that call only, and org and project each take an ID, slug or name. Check pagination and completeness. This connection has read access only."
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "whodb", Version: applicationVersion}, &mcp.ServerOptions{Instructions: instructions})
	options := &SecurityOptions{hosted: true, namedOnly: namedOnly, ReadOnly: readOnly, ConfirmWrites: true, SecurityLevel: SecurityLevelStandard, MaxRows: 100, QueryTimeout: 30 * time.Second,
		ToolEnablement: &ToolEnablement{DisabledTools: []string{"whodb_platform_app_screenshot", "whodb_platform_session_use", "whodb_platform_session_clear"}}}
	server.AddReceivingMiddleware(toolErrorMiddleware, hostedHostMiddleware)
	hostedPlatformServers.Store(server, true)
	registerPlatformSurface(server, options)
	return server
}

// PlatformToolRequiresWrite reports whether a platform tool needs write scope.
// Unknown names fail closed so newly added tools cannot bypass hosted scope checks.
func PlatformToolRequiresWrite(name string) bool {
	return !platformReadTools()[name]
}

var platformReadTools = sync.OnceValue(func() map[string]bool {
	reads := map[string]bool{}
	for _, tool := range platformToolDefinitions() {
		reads[tool.Name] = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	}
	reads["whodb_platform_resource_shares"] = true
	for _, setup := range standardSetupNames {
		reads[setup] = true
	}
	delete(reads, "whodb_platform_pending")
	return reads
})

// PlatformToolCallRequiresWrite accounts for saved-source probes and approval
// responses. Missing or malformed arguments never authorize a draft probe.
func PlatformToolCallRequiresWrite(name string, arguments json.RawMessage, requestState string) bool {
	if requestState != "" {
		return true
	}
	if name != "whodb_platform_source_test" {
		return PlatformToolRequiresWrite(name)
	}
	var input struct {
		Source string `json:"source"`
	}
	return json.Unmarshal(arguments, &input) != nil || strings.TrimSpace(input.Source) == ""
}

// PlatformToolRequiresState reports whether a tool reads or changes durable MCP
// execution state. Independent reads can run while another call holds that state.
func PlatformToolRequiresState(name string) bool {
	switch name {
	case "whodb_platform_workflow_plan", "whodb_platform_workflow_get", "whodb_platform_workflow_list":
		return true
	case "whodb_platform_source_test":
		// A draft test is held for approval, like a write.
		return true
	default:
		return PlatformToolRequiresWrite(name)
	}
}

// PlatformResourceRequiresState keeps known metadata resources independent of
// execution locks. Unknown resources fail closed as the surface evolves.
func PlatformResourceRequiresState(uri string) bool {
	switch uri {
	case "whodb://platform/schema", "whodb://platform/workspace", "whodb://platform/tool-guide", "whodb://platform/concepts", "whodb://platform/app-workflow":
		return false
	}
	_, _, known := parsePlatformResourceTemplateURI(uri)
	return !known
}

func (runtime *PlatformRuntime) loadSession(ctx context.Context) (*platformToolSession, error) {
	if runtime.UserID == "" || runtime.Transport == nil || runtime.State == nil {
		return nil, fmt.Errorf("authenticated platform runtime is required")
	}
	scope, _, err := platformRequestScope(ctx)
	if err != nil {
		return nil, err
	}
	client, err := platformapi.NewClient(runtime.Host, "")
	if err != nil {
		return nil, err
	}
	client.SetHTTPClient(&http.Client{Transport: runtime.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
	if err := platformLookups.configureManifest(ctx, runtime.Host, client); err != nil {
		return nil, err
	}
	session := &platformToolSession{Host: config.PlatformHost{URL: runtime.Host, AccountID: runtime.UserID, Email: runtime.Email}, Client: &embeddedPlatformClient{Client: client, runtime: runtime}}
	if scope.Org != "" {
		org, err := resolvePlatformToolOrg(ctx, session, scope.Org)
		if err != nil {
			return nil, err
		}
		session.Host.DefaultOrgID, session.Host.DefaultOrgName = org.ID, org.Name
		client.SetWorkspaceContext(org.ID, "")
		if scope.Project != "" {
			if _, err := applyPlatformToolSessionScope(ctx, session, scope); err != nil {
				return nil, err
			}
		}
	}
	recordPlatformScope(ctx, session)
	return session, nil
}

type embeddedPlatformClient struct {
	*platformapi.Client
	runtime *PlatformRuntime
}

// Me returns the identity verified by the embedding, without a local login.
func (c *embeddedPlatformClient) Me(context.Context) (*platformapi.User, error) {
	return &platformapi.User{ID: c.runtime.UserID, Email: c.runtime.Email}, nil
}

// UploadProjectFile accepts only temporary files created from inline bundle content.
func (c *embeddedPlatformClient) UploadProjectFile(ctx context.Context, project string, folder *string, path string) (*platformapi.ProjectFile, error) {
	if approved, _ := ctx.Value(generatedPlatformUploadKey{}).(string); approved == "" || approved != path {
		return nil, fmt.Errorf("local file paths are unavailable over remote MCP; upload through the application or import inline bundle content")
	}
	return c.Client.UploadProjectFile(ctx, project, folder, path)
}

func localPlatformConfig(ctx context.Context) (*config.Config, error) {
	if platformRuntimeFromContext(ctx) != nil {
		return nil, nil
	}
	return config.LoadConfigWithoutSecrets()
}

func embeddedPlatformSetupStatus(ctx context.Context, requestID string) PlatformSetupStatusOutput {
	runtime := platformRuntimeFromContext(ctx)
	output := PlatformSetupStatusOutput{Host: runtime.Host, Authenticated: true, AccountID: runtime.UserID, Email: runtime.Email, Status: "needs_workspace", RequestID: requestID}
	session, err := runtime.loadSession(ctx)
	if err != nil {
		output.Error = err.Error()
		return output
	}
	output.OrgID, output.OrgName = session.Host.DefaultOrgID, session.Host.DefaultOrgName
	output.ProjectID, output.ProjectName = session.Host.DefaultProjectID, session.Host.DefaultProjectName
	output.WorkspaceSelected = hasPlatformWorkspace(session)
	if output.WorkspaceSelected {
		output.Status = "ready"
	} else {
		output.NextSteps = []string{"List organizations and projects, then pass workspace {org, project}."}
	}
	return output
}

func registerPlatformSurface(server *mcp.Server, options *SecurityOptions) {
	server.AddReceivingMiddleware(platformPolicyMiddleware(options))
	registerPlatformTools(server, options)
	// The plugin exposes only individual tools.
	if options.namedOnly {
		return
	}
	registerPlatformPrompts(server)
	registerPlatformResources(server, options)
}
