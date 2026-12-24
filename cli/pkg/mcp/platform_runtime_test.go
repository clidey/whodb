package mcp

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func runtimeTestClient(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "runtime-test", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestHostedCatalogSharesUnchangedCLIContracts(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		cli := runtimeTestClient(t, NewServer(&ServerOptions{PlatformEnabled: true, ReadOnly: readOnly, ConfirmWrites: true, MaxRows: 100, DisabledTools: []string{"whodb_platform_app_screenshot", "whodb_platform_session_use", "whodb_platform_session_clear"}}))
		embedded := runtimeTestClient(t, NewPlatformServer(readOnly, "runtime-test"))
		embeddedSession := embedded
		catalog := func(client *mcp.ClientSession) map[string]string {
			out := map[string]string{}
			for tool, err := range client.Tools(t.Context(), nil) {
				if err != nil {
					t.Fatal(err)
				}
				if !strings.HasPrefix(tool.Name, "whodb_platform_") {
					continue
				}
				// Hosted read-only guidance omits instructions for unavailable writes.
				if readOnly && slices.Contains(strings.Fields("source_types transform_wait ontology_action_preview file_inspect ontology_embedding_jobs ontology_similar bundle_import_plan"), strings.TrimPrefix(tool.Name, "whodb_platform_")) {
					tool.Description = ""
				}
				data, err := json.Marshal(tool)
				if err != nil {
					t.Fatal(err)
				}
				// Only the workspace selector differs: hosted servers serve
				// their own host and explain the selector in their instructions.
				var listed map[string]any
				if err := json.Unmarshal(data, &listed); err != nil {
					t.Fatal(err)
				}
				workspace := listed["inputSchema"].(map[string]any)["properties"].(map[string]any)["workspace"].(map[string]any)
				_, hasHost := workspace["properties"].(map[string]any)["host"]
				if hasHost == (client == embeddedSession) {
					t.Errorf("%s: workspace host listed=%v on the wrong server", tool.Name, hasHost)
				}
				delete(listed["inputSchema"].(map[string]any)["properties"].(map[string]any), "workspace")
				if data, err = json.Marshal(listed); err != nil {
					t.Fatal(err)
				}
				out[tool.Name] = string(data)
			}
			return out
		}
		a, b := catalog(cli), catalog(embedded)
		for _, name := range strings.Fields("hosts workspace_resolve gap_analysis next_actions app_component app_sdk app_page_files app_version_view transform_run edge_run active_version ontology_fast_lookup_suggestions shared_by_me shared_with_me create update delete restore action") {
			key := "whodb_platform_" + name
			if _, ok := b[key]; ok {
				t.Errorf("retired hosted tool %s", key)
			}
			delete(a, key)
		}
		// Hosted selectors share handlers with the corresponding stdio tools.
		for _, name := range strings.Fields("app_views status setup_status workspace_summary app_components app_sdks app_files app_view transform_runs edge_runs object_versions ontology_fast_lookups source_test") {
			key := "whodb_platform_" + name
			if a[key] == "" || b[key] == "" {
				t.Errorf("missing shared operation %s", name)
			}
			delete(a, key)
			delete(b, key)
		}
		if b["whodb_platform_resource_shares"] == "" {
			t.Fatal("missing consolidated shares")
		}
		delete(b, "whodb_platform_resource_shares")
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("unrelated catalog drift: CLI=%d embedded=%d readOnly=%v", len(a), len(b), readOnly)
		}
		t.Logf("readOnly=%v: %d identical contracts", readOnly, len(a))
	}
}

func TestHostedToolAnnotationBooleans(t *testing.T) {
	client := runtimeTestClient(t, NewPlatformServer(false, "annotation-test"))
	for tool, err := range client.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(tool.Annotations)
		if err != nil {
			t.Fatal(err)
		}
		var hints map[string]any
		if err := json.Unmarshal(data, &hints); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"readOnlyHint", "destructiveHint", "openWorldHint"} {
			if _, ok := hints[key].(bool); !ok {
				t.Errorf("%s is missing boolean %s: %s", tool.Name, key, data)
			}
		}
	}
	if !PlatformToolRequiresWrite("whodb_platform_workflow_plan") {
		t.Error("persisting a workflow plan must require write access")
	}
}

func TestEmbeddedStateIsolationAndPersistence(t *testing.T) {
	a, b := NewPlatformState(), NewPlatformState()
	ctxA := WithPlatformRuntime(context.Background(), &PlatformRuntime{State: a})
	ctxB := WithPlatformRuntime(context.Background(), &PlatformRuntime{State: b})
	token, _ := storePendingPlatformAction(&PendingPlatformAction{AccountID: "alice", IdempotencyKey: "same-key"}, ctxA)
	if _, err := getPendingPlatformAction(token, ctxB); err == nil {
		t.Fatal("cross-user confirmation")
	}
	if _, ok := pendingPlatformIdempotencyToken("same-key", ctxB); ok {
		t.Fatal("cross-user idempotency")
	}
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	restored := NewPlatformState()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatal(err)
	}
	ctxA = WithPlatformRuntime(context.Background(), &PlatformRuntime{State: restored})
	checkpointed := false
	restored.Checkpoint = func() error { checkpointed = true; return nil }
	if _, err := getPendingPlatformAction(token, ctxA); err != nil {
		t.Fatal(err)
	}
	if !checkpointed {
		t.Fatal("execution claim was not persisted")
	}
	data, err = json.Marshal(restored)
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewPlatformState()
	if err := json.Unmarshal(data, restarted); err != nil {
		t.Fatal(err)
	}
	if _, err := getPendingPlatformAction(token, WithPlatformRuntime(context.Background(), &PlatformRuntime{State: restarted})); err == nil {
		t.Fatal("in-flight action replayed after restart")
	}
	consumePendingPlatformAction(token, ctxA)
	if !platformIdempotencyCompleted("same-key", ctxA) || platformIdempotencyCompleted("same-key", ctxB) {
		t.Fatal("completion isolation")
	}
}

func TestHostedApprovalOwnershipAndExpiry(t *testing.T) {
	if PlatformToolRequiresWrite("whodb_platform_orgs") || !PlatformToolRequiresWrite("whodb_platform_project_create") || !PlatformToolRequiresWrite("whodb_platform_pending") || !PlatformToolRequiresWrite("unrecognized_tool") {
		t.Fatal("hosted write scope classification failed")
	}
	now := time.Now()
	state := NewPlatformState()
	state.Pending["active"] = &PendingPlatformAction{AccountID: "alice", ExpiresAt: now.Add(time.Minute)}
	state.Pending["expired"] = &PendingPlatformAction{AccountID: "alice", ExpiresAt: now.Add(-time.Minute)}
	state.IdempotencyPending["expired-key"] = "expired"
	state.IdempotencyDone["old-key"] = now.Add(-31 * 24 * time.Hour)
	state.Workflows = []platformWorkflowPlan{{ID: "old", UpdatedAt: now.Add(-31 * 24 * time.Hour)}}
	if state.DecidePendingApproval("bob", "active", true) || state.DecidePendingApproval("alice", "expired", true) {
		t.Fatal("cross-account or expired approval accepted")
	}
	if !state.DecidePendingApproval("alice", "active", true) || !state.Pending["active"].BrowserApproved {
		t.Fatal("owner approval not recorded")
	}
	state.PruneExpired(now)
	if state.Pending["expired"] != nil || state.IdempotencyPending["expired-key"] != "" || !state.IdempotencyDone["old-key"].IsZero() || len(state.Workflows) != 0 {
		t.Fatal("expired sensitive action retained")
	}
	if state.NextCleanupAt().IsZero() {
		t.Fatal("active action has no cleanup deadline")
	}
	if !state.DecidePendingApproval("alice", "active", false) || state.Pending["active"] != nil || !state.NextCleanupAt().IsZero() {
		t.Fatal("rejected action retained")
	}
}

func TestHostedCheckpointCanCalculateExpiryDuringClaim(t *testing.T) {
	state := NewPlatformState()
	state.Pending["token"] = &PendingPlatformAction{AccountID: "alice", ExpiresAt: time.Now().Add(time.Minute)}
	state.Checkpoint = func() error {
		if state.NextCleanupAt().IsZero() {
			t.Fatal("checkpoint lost cleanup deadline")
		}
		return nil
	}
	ctx := WithPlatformRuntime(context.Background(), &PlatformRuntime{State: state})
	if _, err := getPendingPlatformAction("token", ctx); err != nil {
		t.Fatal(err)
	}
}

func TestEmbeddedRuntimeIgnoresLocalDefaults(t *testing.T) {
	t.Setenv("WHODB_PLATFORM_HOST", "https://elsewhere.example")
	ctx := WithPlatformRuntime(t.Context(), &PlatformRuntime{Host: "https://own.example", State: NewPlatformState()})
	scope, explicit, err := platformRequestScope(ctx)
	if err != nil || !explicit || scope.Host != "https://own.example" || scope.Org != "" || scope.Project != "" {
		t.Fatal(scope, explicit, err)
	}
	ctx = context.WithValue(ctx, platformRequestKey{}, &platformRequest{Target: &PlatformWorkspaceTarget{Host: "https://elsewhere.example"}})
	if _, _, err := platformRequestScope(ctx); err == nil {
		t.Fatal("allowed remote host override")
	}
}
