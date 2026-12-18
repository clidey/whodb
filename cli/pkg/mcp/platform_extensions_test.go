/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 */

package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/clidey/whodb/cli/internal/config"
)

// targetedPlatformSessionLoader selects exactly the workspace the call names,
// as the hosted loader does: an organization without a project stays that way.
func targetedPlatformSessionLoader(client platformClient) func(context.Context) (*platformToolSession, error) {
	return func(ctx context.Context) (*platformToolSession, error) {
		session := &platformToolSession{Host: config.PlatformHost{URL: "https://app.whodb.com", AccountID: "account-1"}, Client: client}
		if request := platformRequestFromContext(ctx); request != nil && request.Target != nil {
			session.Host.DefaultOrgID = request.Target.Org
			session.Host.DefaultProjectID = request.Target.Project
		}
		recordPlatformScope(ctx, session)
		return session, nil
	}
}

func TestOrganizationExtensionWriteConfirmsWithoutProject(t *testing.T) {
	setupTestEnv(t)
	clearPendingPlatformActions(t)
	previous := platformExtensions
	t.Cleanup(func() { platformExtensions = previous })
	platformExtensions = append(append([]PlatformExtensionOperation(nil), previous...), PlatformExtensionOperation{
		Name:        "whodb_platform_org_test_write",
		Description: "Change an organization setting",
		Operation:   "OrganizationTestWrite",
		Document:    "mutation OrganizationTestWrite($orgId: ID!) { OrganizationTestWrite(orgId: $orgId) }",
		Write:       true,
		Variables: func(orgID string, _ PlatformExtensionInput) (map[string]any, error) {
			return map[string]any{"orgId": orgID}, nil
		},
	})
	fake := &fakePlatformClient{}
	withPlatformSessionLoader(t, targetedPlatformSessionLoader(fake))
	client := scopeTestClient(t)
	organization := map[string]any{"org": "org-1"}

	preview := func() string {
		t.Helper()
		out := scopeCall(t, client, "whodb_platform_org_test_write", map[string]any{"workspace": organization})
		token, _ := out["confirmation_token"].(string)
		if out["error"] != nil || token == "" || fake.mutationName != "" {
			t.Fatalf("preview: %#v, mutation %q", out, fake.mutationName)
		}
		return token
	}

	// Another organization is refused, whether or not it names a project.
	token := preview()
	for _, workspace := range []map[string]any{{"org": "org-2"}, {"org": "org-2", "project": "proj-1"}} {
		out := scopeCall(t, client, "whodb_platform_confirm", map[string]any{"token": token, "workspace": workspace})
		if !strings.Contains(fmt.Sprint(out["error"]), "does not match") || fake.mutationName != "" {
			t.Fatalf("confirmation for %v accepted: %#v, mutation %q", workspace, out, fake.mutationName)
		}
	}

	for name, args := range map[string]map[string]any{
		"recorded target":          {},
		"organization":             {"workspace": organization},
		"organization and project": {"workspace": map[string]any{"org": "org-1", "project": "proj-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			fake.mutationName, fake.mutationVariables = "", nil
			args["token"] = preview()
			out := scopeCall(t, client, "whodb_platform_confirm", args)
			if out["error"] != nil {
				t.Fatalf("confirm: %#v", out)
			}
			if fake.mutationName != "OrganizationTestWrite" || fake.mutationVariables["orgId"] != "org-1" {
				t.Fatalf("mutation = %q %#v", fake.mutationName, fake.mutationVariables)
			}
			scope := out["scope"].(map[string]any)
			if scope["org_id"] != "org-1" || scope["project_id"] != nil {
				t.Fatalf("confirmation scope: %#v", out)
			}
		})
	}
}

func TestProjectWriteConfirmationRefusesAnotherWorkspace(t *testing.T) {
	setupTestEnv(t)
	clearPendingPlatformActions(t)
	fake := &fakePlatformClient{}
	withPlatformSessionLoader(t, targetedPlatformSessionLoader(fake))
	client := scopeTestClient(t)
	token, _ := storePendingPlatformAction(&PendingPlatformAction{AccountID: "account-1", Operation: "delete_source", Host: "https://app.whodb.com", OrgID: "org-1", ProjectID: "proj-1", SourceID: "src-1"})

	for _, workspace := range []map[string]any{
		{"org": "org-1", "project": "proj-2"},
		{"org": "org-2", "project": "proj-1"},
		{"org": "org-1"},
	} {
		out := scopeCall(t, client, "whodb_platform_confirm", map[string]any{"token": token, "workspace": workspace})
		if !strings.Contains(fmt.Sprint(out["error"]), "does not match") || fake.deletedSourceID != "" {
			t.Fatalf("confirmation for %v accepted: %#v, deleted %q", workspace, out, fake.deletedSourceID)
		}
	}
	out := scopeCall(t, client, "whodb_platform_confirm", map[string]any{"token": token, "workspace": map[string]any{"org": "org-1", "project": "proj-1"}})
	if out["error"] != nil || fake.deletedSourceID != "src-1" {
		t.Fatalf("confirm: %#v, deleted %q", out, fake.deletedSourceID)
	}
}
