// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

// organizationAdminTools need an organization owner or admin for every call.
// A hosted server can
// leave them out of a listing for someone who manages no organization; the
// server still authorizes each call, so the listing is only a shortcut.
var organizationAdminTools = map[string]bool{
	"whodb_platform_create_service_account_organization":     true,
	"whodb_platform_delete_service_account_organization":     true,
	"whodb_platform_revoke_service_account_key_organization": true,
	"whodb_platform_service_account_key_setup":               true,
	"whodb_platform_create_service_account_key_organization": true,
	"whodb_platform_service_accounts":                        true,
	"whodb_platform_create_sso_organization":                 true,
	"whodb_platform_update_sso_organization":                 true,
	"whodb_platform_delete_sso_organization":                 true,
	"whodb_platform_org_sso":                                 true,
	"whodb_platform_upsert_domain_organization":              true,
	"whodb_platform_delete_domain_organization":              true,
	"whodb_platform_org_domains":                             true,
	"whodb_platform_invite_user_organization":                true,
	"whodb_platform_reinvite_user_organization":              true,
	"whodb_platform_remove_user_organization":                true,
	"whodb_platform_create_team_organization":                true,
	"whodb_platform_rename_organization":                     true,
	"whodb_platform_delete_organization":                     true,
	"whodb_platform_security_audit":                          true,
	"whodb_platform_org_resources":                           true,
	"whodb_platform_user_owned_resources":                    true,
	"whodb_platform_user_resource_access":                    true,
	"whodb_platform_org_backup_status":                       true,
	"whodb_platform_org_backup_scope":                        true,
	"whodb_platform_org_backup_notifications":                true,
	"whodb_platform_org_backup_create":                       true,
	"whodb_platform_org_backup_policy_set":                   true,
}

// PlatformOrganizationAdminTool reports whether every call of a tool needs an
// organization owner or admin.
func PlatformOrganizationAdminTool(name string) bool {
	return organizationAdminTools[name]
}
