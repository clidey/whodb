/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	coreaudit "github.com/clidey/whodb/core/src/audit"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const statusResponseFields = `
  Status
`

const aiProviderFields = `
  id
  projectId
  name
  providerType
  endpoint
  createdBy
  createdAt
  updatedAt
`

const projectFields = `
  id
  orgId
  name
  slug
  description
`

const ontologyFastLookupFields = `
  id
  entityId
  displayName
  fields
  status
  reason
  createdAt
  updatedAt
`

const transformRunFields = `
  id
  transformId
  status
  errorMessage
  triggeredBy
  startedAt
  completedAt
`

const appFields = `
  id
  projectId
  name
  description
  thumbnailUrl
  useCases
  html
  conversation
  ontologyIds
  readOnlyOntologyIds
  functionIds
  createdBy
  createdAt
  updatedAt
`

const appFileFields = `
  path
  content
  updatedAt
`

const packageFields = `
  id
  name
  version
  channel
  description
  installable
  importable
  visibility
  createdBy
  createdAt
  items { objectId objectType name version role visibility importable }
  requirements { key kind label description required metadata }
`

// PlatformMutationResult contains the raw JSON payload returned by one hosted platform mutation.
type PlatformMutationResult struct {
	Operation string
	Data      json.RawMessage
}

type platformMutationSpec struct {
	Operation string
	Query     string
}

var platformMutationSpecs = map[string]platformMutationSpec{
	"ApplyOntologyBehaviors": {Operation: "ApplyOntologyBehaviors", Query: `mutation CLIApplyOntologyBehaviors($projectId: ID!, $manifest: JSON!) {
  ApplyOntologyBehaviors(projectId:$projectId, manifest:$manifest)
 }`},
	"CreateProject": mutationSpecWithInput("CreateProject", "CreateProjectInput", projectFields),
	"RenameProject": mutationSpecWithDirect("RenameProject", "$id: ID!, $name: String!, $slug: String", "id: $id, name: $name, slug: $slug", projectFields),
	"DeleteProject": mutationSpecWithDirect("DeleteProject", "$id: ID!, $orgId: ID, $confirmDeletion: Boolean", "id: $id, orgId: $orgId, confirmDeletion: $confirmDeletion", statusResponseFields),
	"AuthorizeOAuthSecret": {Operation: "AuthorizeOAuthSecret", Query: `mutation CLIAuthorizeOAuthSecret($projectId: ID!, $id: ID!) {
  AuthorizeOAuthSecret(projectId: $projectId, id: $id)
}`},
	"CreateOAuthSecret":        mutationSpecWithInput("CreateOAuthSecret", "CreateOAuthSecretInput", projectSecretFields),
	"CreateSecret":             mutationSpecWithInput("CreateSecret", "CreateSecretInput", projectSecretFields),
	"UpdateSecret":             mutationSpecWithInput("UpdateSecret", "UpdateSecretInput", projectSecretFields),
	"DeleteSecret":             mutationSpecWithProjectID("DeleteSecret", statusResponseFields),
	"CreateAIProvider":         mutationSpecWithInput("CreateAIProvider", "CreateAIProviderInput", aiProviderFields),
	"UpdateAIProvider":         mutationSpecWithInput("UpdateAIProvider", "UpdateAIProviderInput", aiProviderFields),
	"DeleteAIProvider":         mutationSpecWithID("DeleteAIProvider", statusResponseFields),
	"CreateOntology":           mutationSpecWithInput("CreateOntology", "CreateOntologyInput", ontologyFields),
	"UpdateOntology":           mutationSpecWithInput("UpdateOntology", "UpdateOntologyEntityInput", ontologyFields),
	"DeleteOntology":           mutationSpecWithProjectIDConfirmDeletion("DeleteOntology", statusResponseFields),
	"CreateOntologyFastLookup": mutationSpecWithInput("CreateOntologyFastLookup", "CreateOntologyFastLookupInput", ontologyFastLookupFields),
	"RemoveOntologyFastLookup": mutationSpecWithProjectID("RemoveOntologyFastLookup", statusResponseFields),
	"OntologyAddRow":           mutationSpecWithDirect("OntologyAddRow", "$projectId: ID!, $entityId: ID!, $values: [RecordInput!]!", "projectId: $projectId, entityId: $entityId, values: $values", statusResponseFields),
	"OntologyUpdateRow":        mutationSpecWithDirect("OntologyUpdateRow", "$projectId: ID!, $entityId: ID!, $values: [RecordInput!]!, $updatedColumns: [String!]!", "projectId: $projectId, entityId: $entityId, values: $values, updatedColumns: $updatedColumns", statusResponseFields),
	"OntologyDeleteRow":        mutationSpecWithDirect("OntologyDeleteRow", "$projectId: ID!, $entityId: ID!, $values: [RecordInput!]!", "projectId: $projectId, entityId: $entityId, values: $values", statusResponseFields),
	"SaveBehavior":             mutationSpecWithInput("SaveBehavior", "SaveBehaviorInput", ontologyBehaviorFields),
	"ExecuteOntologyAction":    mutationSpecWithInput("ExecuteOntologyAction", "ExecuteOntologyActionInput", executeOntologyActionResultFields),
	"CreateDataset":            mutationSpecWithInput("CreateDataset", "CreateDatasetInput", datasetFields),
	"UpdateDataset":            mutationSpecWithInput("UpdateDataset", "UpdateDatasetInput", datasetFields),
	"DeleteDataset":            mutationSpecWithProjectID("DeleteDataset", statusResponseFields),
	"SaveTransform":            mutationSpecWithInput("SaveTransform", "SaveTransformInput", transformFields),
	"DeleteTransform":          mutationSpecWithProjectID("DeleteTransform", statusResponseFields),
	"RunTransform":             mutationSpecWithProjectID("RunTransform", transformRunFields),
	"CreateProjectFolder":      mutationSpecWithInput("CreateProjectFolder", "CreateFolderInput", projectFolderFields),
	"RenameProjectFile":        mutationSpecWithProjectIDAndName("RenameProjectFile", projectFileFields),
	"RenameProjectFolder":      mutationSpecWithProjectIDAndName("RenameProjectFolder", projectFolderFields),
	"MoveProjectFile":          mutationSpecWithInput("MoveProjectFile", "MoveFileInput", projectFileFields),
	"MoveProjectFolder":        mutationSpecWithInput("MoveProjectFolder", "MoveFolderInput", projectFolderFields),
	"DeleteProjectFile":        mutationSpecWithProjectID("DeleteProjectFile", statusResponseFields),
	"DeleteProjectFolder":      mutationSpecWithProjectIDConfirmDeletion("DeleteProjectFolder", statusResponseFields),
	"PromoteFileToDataset":     mutationSpecWithInput("PromoteFileToDataset", "PromoteFileInput", datasetFields),
	"CreateFunction":           mutationSpecWithInput("CreateFunction", "CreateFunctionInput", functionWriteFields),
	"UpdateFunction":           mutationSpecWithInput("UpdateFunction", "UpdateFunctionInput", functionWriteFields),
	"DeleteFunction":           mutationSpecWithProjectID("DeleteFunction", statusResponseFields),
	"DeployFunction":           mutationSpecWithProjectID("DeployFunction", statusResponseFields),
	"RedeployFunction":         mutationSpecWithProjectID("RedeployFunction", statusResponseFields),
	"TestFunction":             mutationSpecWithInput("TestFunction", "TestFunctionInput", functionTestResultFields),
	"PreviewFunction":          mutationSpecWithInput("PreviewFunction", "PreviewFunctionInput", functionTestResultFields),
	"PromoteObject":            mutationSpecWithInput("PromoteObject", "PromoteObjectInput", objectVersionFields),
	"RollbackObject":           mutationSpecWithInput("RollbackObject", "RollbackObjectInput", activeProdVersionFields),
	"RestoreFunctionVersionToDraft": mutationSpecWithDirect(
		"RestoreFunctionVersionToDraft",
		"$projectId: ID!, $functionId: ID!, $version: Int!",
		"projectId: $projectId, functionId: $functionId, version: $version",
		functionWriteFields,
	),
	"CreatePlatformSourceObject":             mutationSpecWithDirect("CreatePlatformSourceObject", "$projectId: ID!, $sourceId: ID!, $parent: SourceObjectRefInput, $name: String!, $fields: [RecordInput!]!", "projectId: $projectId, sourceId: $sourceId, parent: $parent, name: $name, fields: $fields", statusResponseFields),
	"UpdatePlatformSourceObject":             mutationSpecWithDirect("UpdatePlatformSourceObject", "$projectId: ID!, $sourceId: ID!, $ref: SourceObjectRefInput!, $values: [RecordInput!]!, $updatedColumns: [String!]!", "projectId: $projectId, sourceId: $sourceId, ref: $ref, values: $values, updatedColumns: $updatedColumns", statusResponseFields),
	"DeletePlatformSourceObject":             mutationSpecWithDirect("DeletePlatformSourceObject", "$projectId: ID!, $sourceId: ID!, $ref: SourceObjectRefInput!, $values: [RecordInput!]!", "projectId: $projectId, sourceId: $sourceId, ref: $ref, values: $values", statusResponseFields),
	"CreateApp":                              mutationSpecWithInput("CreateApp", "CreateAppInput", appFields),
	"UpdateApp":                              mutationSpecWithInput("UpdateApp", "UpdateAppInput", appFields),
	"DeleteApp":                              mutationSpecWithProjectID("DeleteApp", statusResponseFields),
	"RestoreApp":                             mutationSpecWithProjectID("RestoreApp", statusResponseFields),
	"PurgeApp":                               mutationSpecWithProjectID("PurgeApp", statusResponseFields),
	"GenerateApp":                            mutationSpecWithInput("GenerateApp", "GenerateAppInput", "html\n  message"),
	"CloneApp":                               mutationSpecWithDirect("CloneApp", "$projectId: ID!, $appId: ID!, $targetProjectId: ID!, $targetOrgId: ID, $name: String!, $overwrite: Boolean, $files: [AppFileInput!], $dryRun: Boolean", "projectId: $projectId, appId: $appId, targetProjectId: $targetProjectId, targetOrgId: $targetOrgId, name: $name, overwrite: $overwrite, files: $files, dryRun: $dryRun", "app {\n"+appFields+"\n  }\n  action\n  name\n  targetAppId\n  fileCount\n  ontologyIds\n  readOnlyOntologyIds\n  functionIds\n  warnings\n  backupVersion\n  dryRun"),
	"UpsertAppFile":                          mutationSpecWithDirect("UpsertAppFile", "$projectId: ID!, $appId: ID!, $path: String!, $content: String!", "projectId: $projectId, appId: $appId, path: $path, content: $content", appFileFields),
	"DeleteAppFile":                          mutationSpecWithDirect("DeleteAppFile", "$projectId: ID!, $appId: ID!, $path: String!", "projectId: $projectId, appId: $appId, path: $path", statusResponseFields),
	"RestoreAppVersionToDraft":               mutationSpecWithDirect("RestoreAppVersionToDraft", "$projectId: ID!, $appId: ID!, $version: Int!", "projectId: $projectId, appId: $appId, version: $version", "app {\n"+appFields+"\n  }\n  pages\n  files {\n    path\n  }"),
	"RestoreSource":                          mutationSpecWithProjectID("RestoreSource", statusResponseFields),
	"PurgeSource":                            mutationSpecWithProjectID("PurgeSource", statusResponseFields),
	"RestoreOntology":                        mutationSpecWithProjectID("RestoreOntology", statusResponseFields),
	"PurgeOntology":                          mutationSpecWithProjectID("PurgeOntology", statusResponseFields),
	"RestoreDataset":                         mutationSpecWithProjectID("RestoreDataset", statusResponseFields),
	"PurgeDataset":                           mutationSpecWithProjectID("PurgeDataset", statusResponseFields),
	"RestoreTransform":                       mutationSpecWithProjectID("RestoreTransform", statusResponseFields),
	"PurgeTransform":                         mutationSpecWithProjectID("PurgeTransform", statusResponseFields),
	"RestoreFunction":                        mutationSpecWithProjectID("RestoreFunction", statusResponseFields),
	"PurgeFunction":                          mutationSpecWithProjectID("PurgeFunction", statusResponseFields),
	"RestoreOntologyVersionToDraft":          mutationSpecWithDirect("RestoreOntologyVersionToDraft", "$projectId: ID!, $ontologyId: ID!, $version: Int!", "projectId: $projectId, ontologyId: $ontologyId, version: $version", ontologyFields),
	"RestoreDatasetVersionToDraft":           mutationSpecWithDirect("RestoreDatasetVersionToDraft", "$projectId: ID!, $datasetId: ID!, $version: Int!", "projectId: $projectId, datasetId: $datasetId, version: $version", datasetFields),
	"RestoreTransformVersionToDraft":         mutationSpecWithDirect("RestoreTransformVersionToDraft", "$projectId: ID!, $transformId: ID!, $version: Int!", "projectId: $projectId, transformId: $transformId, version: $version", transformFields),
	"CreatePackage":                          mutationSpecWithInput("CreatePackage", "CreatePackageInput", packageFields),
	"DeletePackage":                          mutationSpecWithDirect("DeletePackage", "$packageId: ID!", "packageId: $packageId", statusResponseFields),
	"InstallPackage":                         mutationSpecWithInput("InstallPackage", "InstallPackageInput", "installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion packageChannel status installedBy installedAt updatedAt } items { sourceObjectId sourceObjectType sourceVersion sourceVisibility sourceImportable targetObjectId targetObjectType }"),
	"InstallPackageDeployment":               mutationSpecWithInput("InstallPackageDeployment", "InstallPackageDeploymentInput", "results { projectId sourceProjectId projectName projectCreated installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion status } error } successCount failureCount"),
	"InstallSharedPackage":                   mutationSpecWithInput("InstallSharedPackage", "SharedPackageOperationInput", "installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion packageChannel status installedBy installedAt updatedAt } items { sourceObjectId sourceObjectType sourceVersion sourceVisibility sourceImportable targetObjectId targetObjectType }"),
	"UpdatePackageInstallation":              mutationSpecWithInput("UpdatePackageInstallation", "UpdatePackageInstallationInput", "installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion packageChannel status installedBy installedAt updatedAt } items { sourceObjectId sourceObjectType sourceVersion sourceVisibility sourceImportable targetObjectId targetObjectType }"),
	"UpsertPackageInstallationCustomization": mutationSpecWithInput("UpsertPackageInstallationCustomization", "UpsertPackageInstallationCustomizationInput", "id installationId sourceObjectId sourceObjectType targetObjectId path mode content updatedBy createdAt updatedAt"),
	"DeletePackageInstallationCustomization": mutationSpecWithInput("DeletePackageInstallationCustomization", "DeletePackageInstallationCustomizationInput", statusResponseFields),
	"UninstallPackage":                       mutationSpecWithInput("UninstallPackage", "UninstallPackageInput", statusResponseFields),
	"ImportPackage":                          mutationSpecWithInput("ImportPackage", "ImportPackageInput", "installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion packageChannel status installedBy installedAt updatedAt } items { sourceObjectId sourceObjectType sourceVersion sourceVisibility sourceImportable targetObjectId targetObjectType }"),
	"ImportSharedPackage":                    mutationSpecWithInput("ImportSharedPackage", "SharedPackageOperationInput", "installation { id sourceOrgId sourceProjectId sourceScopeProjectId targetProjectId packageId packageName packageVersion packageChannel status installedBy installedAt updatedAt } items { sourceObjectId sourceObjectType sourceVersion sourceVisibility sourceImportable targetObjectId targetObjectType }"),
	"SetPackageAccess":                       mutationSpecWithInput("SetPackageAccess", "SetPackageAccessInput", statusResponseFields),
	"CreatePackageShare":                     mutationSpecWithInput("CreatePackageShare", "CreatePackageShareInput", "id packageId sourceOrgId sourceProjectId url createdBy createdAt revokedAt"),
	"RevokePackageShare":                     mutationSpecWithDirect("RevokePackageShare", "$shareId: ID!", "shareId: $shareId", statusResponseFields),
	"RenameOrganization":                     mutationSpecWithDirect("RenameOrganization", "$orgId: ID!, $name: String!, $slug: String", "orgId: $orgId, name: $name, slug: $slug", "id name slug createdAt"),
	"DeleteOrganization":                     mutationSpecWithDirect("DeleteOrganization", "$orgId: ID!, $confirmDeletion: Boolean", "orgId: $orgId, confirmDeletion: $confirmDeletion", statusResponseFields),
	"UpsertOrganizationDomain":               mutationSpecWithDirect("UpsertOrganizationDomain", "$orgId: ID!, $domain: String!, $isPrimary: Boolean", "orgId: $orgId, domain: $domain, isPrimary: $isPrimary", "id orgId domain isPrimary verifiedAt createdAt"),
	"DeleteOrganizationDomain":               mutationSpecWithID("DeleteOrganizationDomain", statusResponseFields),
	"CreateOrganizationSSOProvider":          mutationSpecWithDirect("CreateOrganizationSSOProvider", "$orgId: ID!, $providerType: String!, $displayName: String!, $providerAlias: String!, $enabled: Boolean, $isDefault: Boolean", "orgId: $orgId, providerType: $providerType, displayName: $displayName, providerAlias: $providerAlias, enabled: $enabled, isDefault: $isDefault", "id orgId providerType displayName providerAlias enabled isDefault createdAt updatedAt"),
	"UpdateOrganizationSSOProvider":          mutationSpecWithDirect("UpdateOrganizationSSOProvider", "$id: ID!, $providerType: String, $displayName: String, $providerAlias: String, $enabled: Boolean, $isDefault: Boolean", "id: $id, providerType: $providerType, displayName: $displayName, providerAlias: $providerAlias, enabled: $enabled, isDefault: $isDefault", "id orgId providerType displayName providerAlias enabled isDefault createdAt updatedAt"),
	"DeleteOrganizationSSOProvider":          mutationSpecWithID("DeleteOrganizationSSOProvider", statusResponseFields),
	"InviteUser":                             mutationSpecWithInput("InviteUser", "InviteUserInput", statusResponseFields),
	"ReinviteUser":                           mutationSpecWithDirect("ReinviteUser", "$userId: ID!, $orgId: ID!", "userId: $userId, orgId: $orgId", statusResponseFields),
	"RemoveUser":                             mutationSpecWithDirect("RemoveUser", "$userId: ID!, $orgId: ID!, $force: Boolean", "userId: $userId, orgId: $orgId, force: $force", statusResponseFields),
	"GrantAccess":                            mutationSpecWithInput("GrantAccess", "UpdateAccessInput", statusResponseFields),
	"RevokeAccess":                           mutationSpecWithInput("RevokeAccess", "UpdateAccessInput", statusResponseFields),
	"ShareByEmail":                           mutationSpecWithDirect("ShareByEmail", "$emails: [String!]!, $role: String!, $resourceType: String!, $resourceId: ID!, $expiresIn: String, $dependents: [ShareDependentInput!]", "emails: $emails, role: $role, resourceType: $resourceType, resourceId: $resourceId, expiresIn: $expiresIn, dependents: $dependents", "succeeded failed"),
	"TransferOwnershipByEmail":               mutationSpecWithDirect("TransferOwnershipByEmail", "$email: String!, $resourceType: String!, $resourceId: ID!", "email: $email, resourceType: $resourceType, resourceId: $resourceId", statusResponseFields),
	"TransferOwnership":                      mutationSpecWithDirect("TransferOwnership", "$resourceType: String!, $resourceId: ID!, $newOwnerId: ID!", "resourceType: $resourceType, resourceId: $resourceId, newOwnerId: $newOwnerId", statusResponseFields),
	"ClaimOrphan":                            mutationSpecWithDirect("ClaimOrphan", "$resourceType: String!, $resourceId: ID!", "resourceType: $resourceType, resourceId: $resourceId", statusResponseFields),
	"CreateTeam":                             mutationSpecWithDirect("CreateTeam", "$orgId: ID!, $name: String!", "orgId: $orgId, name: $name", "id orgId name createdAt"),
	"DeleteTeam":                             mutationSpecWithDirect("DeleteTeam", "$id: ID!", "teamId: $id", statusResponseFields),
	"AddTeamMember":                          mutationSpecWithDirect("AddTeamMember", "$teamId: ID!, $userId: ID!", "teamId: $teamId, userId: $userId", statusResponseFields),
	"RemoveTeamMember":                       mutationSpecWithDirect("RemoveTeamMember", "$teamId: ID!, $userId: ID!", "teamId: $teamId, userId: $userId", statusResponseFields),
	"SyncAllAppPermissions":                  mutationSpecWithDirect("SyncAllAppPermissions", "", "", statusResponseFields),
	"ExecuteFunction":                        mutationSpecWithDirect("ExecuteFunction", "$projectId: ID!, $functionId: ID!, $input: String!, $inputFileIds: [ID!]", "projectId: $projectId, functionId: $functionId, input: $input, inputFileIds: $inputFileIds", functionTestResultFields),
	"StartFunctionRun":                       mutationSpecWithDirect("StartFunctionRun", "$projectId: ID!, $functionId: ID!, $input: String!, $useActiveVersion: Boolean", "projectId: $projectId, functionId: $functionId, input: $input, useActiveVersion: $useActiveVersion", functionRunFields),
}

// RegisterPlatformMutation adds a static document supplied by an embedding edition.
// Registration must finish before the client starts serving requests.
func RegisterPlatformMutation(operation, document string) {
	if operation == "" || document == "" {
		panic("platform mutation registration requires an operation and document")
	}
	if _, exists := platformMutationSpecs[operation]; exists {
		panic("platform mutation already registered: " + operation)
	}
	platformMutationSpecs[operation] = platformMutationSpec{Operation: operation, Query: document}
}

// permissionMutationsOmittedByLegacyManifests lists mutations implemented by
// older hosted schemas but accidentally absent from their platform manifest.
// Keep this compatibility list narrow; the server remains the authorization
// boundary and all other mutations must be advertised before use.
var permissionMutationsOmittedByLegacyManifests = map[string]struct{}{
	"GrantAccess":  {},
	"InviteUser":   {},
	"RevokeAccess": {},
	"ShareByEmail": {},
}

// ValidatePlatformMutationCapability verifies that a hosted manifest supports a
// mutation, including the narrow permission-mutation compatibility contract for
// older hosts that implemented those mutations without advertising them.
func ValidatePlatformMutationCapability(manifest *PlatformManifest, operation string) error {
	if manifest == nil || len(manifest.Operations) == 0 {
		return nil
	}
	if err := manifest.RequireOperation("Mutation", operation, "platform write "+operation); err != nil {
		if _, compatible := permissionMutationsOmittedByLegacyManifests[operation]; !compatible {
			return err
		}
	}
	return nil
}

const projectSecretFields = `
  id
  projectId
  name
  description
  createdBy
  updatedBy
  createdAt
  updatedAt
  lastUsedAt
  usedBy {
    consumerType
    consumerId
    consumerName
    bindingName
    mode
  }
`

const functionWriteFields = `
  id
  projectId
  name
  description
  language
  entryPoint
  timeoutSeconds
  memory
  cpu
  createdBy
  createdAt
  updatedAt
  providerIds
  ontologyIds
  readOnlyOntologyIds
  providerConfigs {
    providerId
    model
  }
  secretBindings {
    name
    secretId
    target
  }
  defaultMaxTokens
  defaultTemperature
  isDeployed
  scheduleCron
  scheduleInput
  scheduleVersion
  scheduleLastRunAt
`

const functionTestResultFields = `
  output
  logs
  durationMs
  success
  error
`

const ontologyBehaviorFields = `
  id
  ontologyId
  document
  revision
  createdAt
  updatedAt
`

const executeOntologyActionResultFields = `
  executionId
  allowed
  denialCode
  recordChanges
  recordVersion
  emittedEventIds
  validationErrors
`

func mutationSpecWithInput(operation, inputType, fields string) platformMutationSpec {
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s($input: %s!) {
  %s(input: $input) {
%s
  }
}
`, operation, inputType, operation, fields),
	}
}

func mutationSpecWithProjectID(operation, fields string) platformMutationSpec {
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s($projectId: ID!, $id: ID!) {
  %s(projectId: $projectId, id: $id) {
%s
  }
}
`, operation, operation, fields),
	}
}

func mutationSpecWithProjectIDConfirmDeletion(operation, fields string) platformMutationSpec {
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s($projectId: ID!, $id: ID!, $confirmDeletion: Boolean) {
  %s(projectId: $projectId, id: $id, confirmDeletion: $confirmDeletion) {
%s
  }
}
`, operation, operation, fields),
	}
}

func mutationSpecWithID(operation, fields string) platformMutationSpec {
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s($id: ID!) {
  %s(id: $id) {
%s
  }
}
`, operation, operation, fields),
	}
}

func mutationSpecWithProjectIDAndName(operation, fields string) platformMutationSpec {
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s($projectId: ID!, $id: ID!, $name: String!) {
  %s(projectId: $projectId, id: $id, name: $name) {
%s
  }
}
`, operation, operation, fields),
	}
}

func mutationSpecWithDirect(operation, variables, args, fields string) platformMutationSpec {
	variableDeclaration := ""
	variableArguments := ""
	if strings.TrimSpace(variables) != "" {
		variableDeclaration = "(" + variables + ")"
	}
	if strings.TrimSpace(args) != "" {
		variableArguments = "(" + args + ")"
	}
	return platformMutationSpec{
		Operation: operation,
		Query: fmt.Sprintf(`
mutation CLIPlatform%s%s {
  %s%s {
%s
  }
}
`, operation, variableDeclaration, operation, variableArguments, fields),
	}
}

// PlatformMutation executes one whitelisted hosted platform mutation.
func (c *Client) PlatformMutation(ctx context.Context, operation string, variables map[string]any) (*PlatformMutationResult, error) {
	spec, ok := platformMutationSpecs[operation]
	if !ok {
		return nil, fmt.Errorf("unsupported platform mutation %q", operation)
	}
	if err := ValidatePlatformMutationCapability(c.manifest, operation); err != nil {
		return nil, err
	}
	if operation == "CreateEdgeSchedule" {
		spec, variables = edgeScheduleRequest(spec, variables)
	}
	if operation == "CreateOAuthSecret" {
		var err error
		variables, err = oauthSecretCreateVariables(variables)
		if err != nil {
			return nil, err
		}
	}
	var resp map[string]json.RawMessage
	if err := c.graphQL(ctx, spec.Query, variables, &resp); err != nil {
		return nil, err
	}
	raw, ok := resp[operation]
	if !ok {
		return nil, fmt.Errorf("platform returned no %s result", operation)
	}
	if operation == "AuthorizeOAuthSecret" {
		if _, err := OAuthAuthorizationLink(c.host, raw); err != nil {
			return nil, err
		}
	}
	return &PlatformMutationResult{Operation: operation, Data: raw}, nil
}

// PromoteObject snapshots a draft object and makes the new version active.
func (c *Client) PromoteObject(ctx context.Context, projectID, objectID, objectType, message string) (*ObjectVersion, error) {
	variables := map[string]any{
		"input": map[string]any{
			"projectId":  projectID,
			"objectId":   objectID,
			"objectType": objectType,
			"message":    optionalString(message),
		},
	}
	result, err := c.PlatformMutation(ctx, "PromoteObject", variables)
	if err != nil {
		return nil, err
	}
	var version ObjectVersion
	if err := json.Unmarshal(result.Data, &version); err != nil {
		return nil, fmt.Errorf("decode PromoteObject result: %w", err)
	}
	return &version, nil
}

// SetActiveObjectVersion makes an existing promoted object version active.
func (c *Client) SetActiveObjectVersion(ctx context.Context, projectID, objectID, objectType string, version int) (*ActiveProdVersion, error) {
	variables := map[string]any{
		"input": map[string]any{
			"projectId":  projectID,
			"objectId":   objectID,
			"objectType": objectType,
			"version":    version,
		},
	}
	result, err := c.PlatformMutation(ctx, "RollbackObject", variables)
	if err != nil {
		return nil, err
	}
	var active ActiveProdVersion
	if err := json.Unmarshal(result.Data, &active); err != nil {
		return nil, fmt.Errorf("decode RollbackObject result: %w", err)
	}
	return &active, nil
}

// RestoreFunctionVersionToDraft copies a promoted function version back into the draft function.
func (c *Client) RestoreFunctionVersionToDraft(ctx context.Context, projectID, functionID string, version int) (*Function, error) {
	variables := map[string]any{"projectId": projectID, "functionId": functionID, "version": version}
	result, err := c.PlatformMutation(ctx, "RestoreFunctionVersionToDraft", variables)
	if err != nil {
		return nil, err
	}
	var fn Function
	if err := json.Unmarshal(result.Data, &fn); err != nil {
		return nil, fmt.Errorf("decode RestoreFunctionVersionToDraft result: %w", err)
	}
	return &fn, nil
}

// TestFunction runs a saved function draft with optional local file overrides.
func (c *Client) TestFunction(ctx context.Context, projectID, functionID, input string, files []FunctionFile, inputFileIDs []string) (*FunctionExecutionResult, error) {
	payload := map[string]any{
		"projectId":    projectID,
		"functionId":   functionID,
		"input":        input,
		"inputFileIds": inputFileIDs,
	}
	if len(files) > 0 {
		payload["files"] = functionFileInputPayload(files)
	}
	result, err := c.PlatformMutation(ctx, "TestFunction", map[string]any{"input": payload})
	if err != nil {
		return nil, err
	}
	var execution FunctionExecutionResult
	if err := json.Unmarshal(result.Data, &execution); err != nil {
		return nil, fmt.Errorf("decode TestFunction result: %w", err)
	}
	return &execution, nil
}

// PreviewFunction runs an unsaved function definition without persisting it.
func (c *Client) PreviewFunction(ctx context.Context, projectID, language, entryPoint, input string, files []FunctionFile, dependencies []string) (*FunctionExecutionResult, error) {
	payload := map[string]any{
		"projectId":    projectID,
		"language":     language,
		"entryPoint":   entryPoint,
		"input":        input,
		"files":        functionFileInputPayload(files),
		"dependencies": dependencies,
	}
	result, err := c.PlatformMutation(ctx, "PreviewFunction", map[string]any{"input": payload})
	if err != nil {
		return nil, err
	}
	var execution FunctionExecutionResult
	if err := json.Unmarshal(result.Data, &execution); err != nil {
		return nil, fmt.Errorf("decode PreviewFunction result: %w", err)
	}
	return &execution, nil
}

func functionFileInputPayload(files []FunctionFile) []map[string]string {
	payload := make([]map[string]string, len(files))
	for i, file := range files {
		payload[i] = map[string]string{"path": file.Path, "content": file.Content}
	}
	return payload
}

// UploadProjectFile uploads one local file to hosted project storage.
func (c *Client) UploadProjectFile(ctx context.Context, projectID string, folderID *string, filePath string) (*ProjectFile, error) {
	if err := c.RequireOperation("Mutation", "UploadProjectFile", "file upload"); err != nil {
		return nil, err
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	operations, err := json.Marshal(map[string]any{
		"query": `
mutation CLIPlatformUploadProjectFile($projectId: ID!, $folderId: ID, $file: Upload!) {
  UploadProjectFile(projectId: $projectId, folderId: $folderId, file: $file) {
` + projectFileFields + `
  }
}
`,
		"variables": map[string]any{"projectId": projectID, "folderId": folderID, "file": nil},
	})
	if err != nil {
		return nil, err
	}
	if err := writer.WriteField("operations", string(operations)); err != nil {
		return nil, err
	}
	if err := writer.WriteField("map", `{"0":["variables.file"]}`); err != nil {
		return nil, err
	}
	part, err := writer.CreateFormFile("0", filepath.Base(filePath))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	contentType := writer.FormDataContentType()
	accessToken := c.accessToken
	if c.tokenSource != nil {
		accessToken, err = c.tokenSource.Token(ctx)
		if err != nil {
			return nil, err
		}
	}
	var raw []byte
	var status string
	var statusCode int
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.host+defaultPath, bytes.NewReader(body.Bytes()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Accept", "application/json")
		req.Header.Set(coreaudit.ClientHeader, clientName())
		if accessToken != "" {
			req.Header.Set("Authorization", "Bearer "+accessToken)
		}
		if c.workspaceOrgID != "" {
			req.Header.Set(workspaceOrgHeader, c.workspaceOrgID)
		}
		if c.workspaceProjectID != "" {
			req.Header.Set(workspaceProjectHeader, c.workspaceProjectID)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		status = resp.Status
		statusCode = resp.StatusCode
		raw, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if statusCode != http.StatusUnauthorized || c.tokenSource == nil || attempt == 1 {
			break
		}
		c.tokenSource.Invalidate()
		accessToken, err = c.tokenSource.Token(ctx)
		if err != nil {
			return nil, err
		}
	}
	if statusCode < 200 || statusCode >= 300 {
		return nil, fmt.Errorf("platform request failed: %s: %s", status, strings.TrimSpace(string(raw)))
	}
	var envelope struct {
		Data struct {
			UploadProjectFile *ProjectFile `json:"UploadProjectFile"`
		} `json:"data"`
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Errors) > 0 {
		first := envelope.Errors[0]
		return nil, GraphQLError{Message: first.Message, Code: first.Extensions.Code}
	}
	if envelope.Data.UploadProjectFile == nil {
		return nil, fmt.Errorf("platform returned no uploaded file")
	}
	return envelope.Data.UploadProjectFile, nil
}

// oauthSecretCreateVariables injects the client secret only at request time.
// The CLI arguments, MCP confirmation and workflow state carry no credential.
func oauthSecretCreateVariables(variables map[string]any) (map[string]any, error) {
	input, ok := variables["input"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("OAuth Secret input is required")
	}
	for key := range input {
		switch key {
		case "projectId", "name", "description", "provider", "clientId", "scopes":
		default:
			return nil, fmt.Errorf("unsupported OAuth Secret input field")
		}
	}
	secret := os.Getenv("WHODB_OAUTH_CLIENT_SECRET")
	if secret == "" {
		return nil, fmt.Errorf("set WHODB_OAUTH_CLIENT_SECRET in the CLI or MCP server environment")
	}
	requestInput := maps.Clone(input)
	requestInput["clientSecret"] = secret
	return map[string]any{"input": requestInput}, nil
}
