package mcp

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Planning alone must not grow a principal's stored plans without bound.
func TestWorkflowPlansAreCapped(t *testing.T) {
	now := time.Now()
	plans := make([]platformWorkflowPlan, 0, maxPlatformWorkflowPlans+3)
	for i := range maxPlatformWorkflowPlans + 2 {
		plans = append(plans, platformWorkflowPlan{ID: fmt.Sprintf("plan-%d", i), Status: "planned", UpdatedAt: now.Add(time.Duration(i) * time.Minute)})
	}
	// The oldest plan of all is running and must survive.
	plans = append(plans, platformWorkflowPlan{ID: "running", Status: "running", UpdatedAt: now.Add(-time.Hour)})

	capped := capPlatformWorkflowPlans(plans)
	if len(capped) != maxPlatformWorkflowPlans {
		t.Fatalf("kept %d plans, want %d", len(capped), maxPlatformWorkflowPlans)
	}
	kept := map[string]bool{}
	for _, plan := range capped {
		kept[plan.ID] = true
	}
	if !kept["running"] {
		t.Fatal("a running plan was dropped")
	}
	for _, dropped := range []string{"plan-0", "plan-1", "plan-2"} {
		if kept[dropped] {
			t.Fatalf("%s is among the oldest and should have been dropped", dropped)
		}
	}
	if !kept[fmt.Sprintf("plan-%d", maxPlatformWorkflowPlans+1)] {
		t.Fatal("the newest plan was dropped")
	}
}

// An embedded server answers every request on a fresh session, so a stored
// session default would never be read and never be freed.
func TestEmbeddedRuntimeStoresNoSessionDefault(t *testing.T) {
	before := len(platformSessionScopes.m)
	ctx := WithPlatformRuntime(t.Context(), &PlatformRuntime{Host: "https://own.example", UserID: "alice", State: NewPlatformState()})
	_, output, err := handlePlatformSessionUse(ctx, nil, PlatformSessionScopeInput{})
	if err != nil {
		t.Fatal(err)
	}
	if output.Status != "error" || !strings.Contains(output.Error, "keeps no session default") {
		t.Fatalf("unexpected output: %+v", output)
	}
	if len(platformSessionScopes.m) != before {
		t.Fatal("a session default was stored")
	}
}
