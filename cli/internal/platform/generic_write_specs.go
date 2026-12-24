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

// GenericWriteMode describes how generic hosted platform write variables are shaped.
type GenericWriteMode string

const (
	// GenericWriteModeInput wraps payload fields in an input variable.
	GenericWriteModeInput GenericWriteMode = "input"
	// GenericWriteModeProjectID passes projectId and id as top-level variables.
	GenericWriteModeProjectID GenericWriteMode = "project_id"
	// GenericWriteModeID passes id as the only top-level identity variable.
	GenericWriteModeID GenericWriteMode = "id"
	// GenericWriteModeProjectIDName passes projectId, id, and name as top-level variables.
	GenericWriteModeProjectIDName GenericWriteMode = "project_id_name"
	// GenericWriteModeDirect passes the payload as direct GraphQL variables.
	GenericWriteModeDirect GenericWriteMode = "direct"
	// GenericWriteModeFileUpload uses the hosted multipart file upload path.
	GenericWriteModeFileUpload GenericWriteMode = "file_upload"
)

// GenericWriteSpec describes one hosted platform resource write supported by CLI and MCP.
type GenericWriteSpec struct {
	Resource        string
	Action          string
	Mutation        string
	Mode            GenericWriteMode
	NeedsID         bool
	IdentityField   string
	InjectProjectID bool
	// InjectOrgID fills orgId from the selected organization when the payload
	// does not provide one.
	InjectOrgID bool
}

// PayloadShape describes the payload_json object expected for one generic write.
type PayloadShape struct {
	Key         string
	Resource    string
	Action      string
	Description string
	Fields      []PayloadField
	Examples    []string
}

// PayloadField describes one payload_json field for a generic write.
type PayloadField struct {
	Name        string
	Type        string
	Required    bool
	Secret      bool
	Description string
}

// GenericWriteSpecs maps operation/resource tokens to hosted platform mutations.
var GenericWriteSpecs = map[string]GenericWriteSpec{
	"action:authorize:oauth_secret":               {Resource: "oauth_secret", Action: "authorize", Mutation: "AuthorizeOAuthSecret", Mode: GenericWriteModeDirect, NeedsID: true, InjectProjectID: true},
	"create:oauth_secret":                         {Resource: "oauth_secret", Action: "create", Mutation: "CreateOAuthSecret", Mode: GenericWriteModeInput, InjectProjectID: true},
	"create:secret":                               {Resource: "secret", Action: "create", Mutation: "CreateSecret", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:secret":                               {Resource: "secret", Action: "update", Mutation: "UpdateSecret", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:secret":                               {Resource: "secret", Action: "delete", Mutation: "DeleteSecret", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:ai_provider":                          {Resource: "ai_provider", Action: "create", Mutation: "CreateAIProvider", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:ai_provider":                          {Resource: "ai_provider", Action: "update", Mutation: "UpdateAIProvider", Mode: GenericWriteModeInput, NeedsID: true},
	"delete:ai_provider":                          {Resource: "ai_provider", Action: "delete", Mutation: "DeleteAIProvider", Mode: GenericWriteModeID, NeedsID: true},
	"create:ontology":                             {Resource: "ontology", Action: "create", Mutation: "CreateOntology", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:ontology":                             {Resource: "ontology", Action: "update", Mutation: "UpdateOntology", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:ontology":                             {Resource: "ontology", Action: "delete", Mutation: "DeleteOntology", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:ontology_fast_lookup":                 {Resource: "ontology_fast_lookup", Action: "create", Mutation: "CreateOntologyFastLookup", Mode: GenericWriteModeInput, InjectProjectID: true},
	"delete:ontology_fast_lookup":                 {Resource: "ontology_fast_lookup", Action: "delete", Mutation: "RemoveOntologyFastLookup", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:add_record:ontology":                  {Resource: "ontology", Action: "add_record", Mutation: "OntologyAddRow", Mode: GenericWriteModeDirect, NeedsID: true, InjectProjectID: true},
	"action:update_record:ontology":               {Resource: "ontology", Action: "update_record", Mutation: "OntologyUpdateRow", Mode: GenericWriteModeDirect, NeedsID: true, InjectProjectID: true},
	"action:delete_record:ontology":               {Resource: "ontology", Action: "delete_record", Mutation: "OntologyDeleteRow", Mode: GenericWriteModeDirect, NeedsID: true, InjectProjectID: true},
	"action:apply_behaviors:ontology":             {Resource: "ontology", Action: "apply_behaviors", Mutation: "ApplyOntologyBehaviors", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:save_behavior:ontology":               {Resource: "ontology", Action: "save_behavior", Mutation: "SaveBehavior", Mode: GenericWriteModeInput, NeedsID: true, IdentityField: "ontologyId", InjectProjectID: true},
	"action:execute_behavior:ontology":            {Resource: "ontology", Action: "execute_behavior", Mutation: "ExecuteOntologyAction", Mode: GenericWriteModeInput, NeedsID: true, IdentityField: "ontologyId", InjectProjectID: true},
	"create:dataset":                              {Resource: "dataset", Action: "create", Mutation: "CreateDataset", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:dataset":                              {Resource: "dataset", Action: "update", Mutation: "UpdateDataset", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:dataset":                              {Resource: "dataset", Action: "delete", Mutation: "DeleteDataset", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:transform":                            {Resource: "transform", Action: "create", Mutation: "SaveTransform", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:transform":                            {Resource: "transform", Action: "update", Mutation: "SaveTransform", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:transform":                            {Resource: "transform", Action: "delete", Mutation: "DeleteTransform", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:folder":                               {Resource: "folder", Action: "create", Mutation: "CreateProjectFolder", Mode: GenericWriteModeInput, InjectProjectID: true},
	"delete:folder":                               {Resource: "folder", Action: "delete", Mutation: "DeleteProjectFolder", Mode: GenericWriteModeProjectID, NeedsID: true},
	"delete:file":                                 {Resource: "file", Action: "delete", Mutation: "DeleteProjectFile", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:function":                             {Resource: "function", Action: "create", Mutation: "CreateFunction", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:function":                             {Resource: "function", Action: "update", Mutation: "UpdateFunction", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:function":                             {Resource: "function", Action: "delete", Mutation: "DeleteFunction", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:source_object":                        {Resource: "source_object", Action: "create", Mutation: "CreatePlatformSourceObject", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"update:source_object":                        {Resource: "source_object", Action: "update", Mutation: "UpdatePlatformSourceObject", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"delete:source_object":                        {Resource: "source_object", Action: "delete", Mutation: "DeletePlatformSourceObject", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:run:transform":                        {Resource: "transform", Action: "run", Mutation: "RunTransform", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:upload:file":                          {Resource: "file", Action: "upload", Mutation: "UploadProjectFile", Mode: GenericWriteModeFileUpload, InjectProjectID: true},
	"action:rename:file":                          {Resource: "file", Action: "rename", Mutation: "RenameProjectFile", Mode: GenericWriteModeProjectIDName, NeedsID: true},
	"action:rename:folder":                        {Resource: "folder", Action: "rename", Mutation: "RenameProjectFolder", Mode: GenericWriteModeProjectIDName, NeedsID: true},
	"action:move:file":                            {Resource: "file", Action: "move", Mutation: "MoveProjectFile", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"action:move:folder":                          {Resource: "folder", Action: "move", Mutation: "MoveProjectFolder", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"action:promote_to_dataset:file":              {Resource: "file", Action: "promote_to_dataset", Mutation: "PromoteFileToDataset", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"action:deploy:function":                      {Resource: "function", Action: "deploy", Mutation: "DeployFunction", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:redeploy:function":                    {Resource: "function", Action: "redeploy", Mutation: "RedeployFunction", Mode: GenericWriteModeProjectID, NeedsID: true},
	"create:app":                                  {Resource: "app", Action: "create", Mutation: "CreateApp", Mode: GenericWriteModeInput, InjectProjectID: true},
	"update:app":                                  {Resource: "app", Action: "update", Mutation: "UpdateApp", Mode: GenericWriteModeInput, NeedsID: true, InjectProjectID: true},
	"delete:app":                                  {Resource: "app", Action: "delete", Mutation: "DeleteApp", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore:app":                          {Resource: "app", Action: "restore", Mutation: "RestoreApp", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:app":                            {Resource: "app", Action: "purge", Mutation: "PurgeApp", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:generate:app":                         {Resource: "app", Action: "generate", Mutation: "GenerateApp", Mode: GenericWriteModeInput, InjectProjectID: true},
	"action:clone:app":                            {Resource: "app", Action: "clone", Mutation: "CloneApp", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:upsert_file:app":                      {Resource: "app", Action: "upsert_file", Mutation: "UpsertAppFile", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:delete_file:app":                      {Resource: "app", Action: "delete_file", Mutation: "DeleteAppFile", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:restore_version_to_draft:app":         {Resource: "app", Action: "restore_version_to_draft", Mutation: "RestoreAppVersionToDraft", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:restore:source":                       {Resource: "source", Action: "restore", Mutation: "RestoreSource", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:source":                         {Resource: "source", Action: "purge", Mutation: "PurgeSource", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore:ontology":                     {Resource: "ontology", Action: "restore", Mutation: "RestoreOntology", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:ontology":                       {Resource: "ontology", Action: "purge", Mutation: "PurgeOntology", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore:dataset":                      {Resource: "dataset", Action: "restore", Mutation: "RestoreDataset", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:dataset":                        {Resource: "dataset", Action: "purge", Mutation: "PurgeDataset", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore:transform":                    {Resource: "transform", Action: "restore", Mutation: "RestoreTransform", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:transform":                      {Resource: "transform", Action: "purge", Mutation: "PurgeTransform", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore:function":                     {Resource: "function", Action: "restore", Mutation: "RestoreFunction", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:purge:function":                       {Resource: "function", Action: "purge", Mutation: "PurgeFunction", Mode: GenericWriteModeProjectID, NeedsID: true},
	"action:restore_version_to_draft:ontology":    {Resource: "ontology", Action: "restore_version_to_draft", Mutation: "RestoreOntologyVersionToDraft", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:restore_version_to_draft:dataset":     {Resource: "dataset", Action: "restore_version_to_draft", Mutation: "RestoreDatasetVersionToDraft", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:restore_version_to_draft:transform":   {Resource: "transform", Action: "restore_version_to_draft", Mutation: "RestoreTransformVersionToDraft", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"create:package":                              {Resource: "package", Action: "create", Mutation: "CreatePackage", Mode: GenericWriteModeInput},
	"action:install:package":                      {Resource: "package", Action: "install", Mutation: "InstallPackage", Mode: GenericWriteModeInput},
	"action:install_shared:package":               {Resource: "package", Action: "install_shared", Mutation: "InstallSharedPackage", Mode: GenericWriteModeInput},
	"action:update_installation:package":          {Resource: "package", Action: "update_installation", Mutation: "UpdatePackageInstallation", Mode: GenericWriteModeInput},
	"action:uninstall:package":                    {Resource: "package", Action: "uninstall", Mutation: "UninstallPackage", Mode: GenericWriteModeInput},
	"action:import:package":                       {Resource: "package", Action: "import", Mutation: "ImportPackage", Mode: GenericWriteModeInput},
	"action:import_shared:package":                {Resource: "package", Action: "import_shared", Mutation: "ImportSharedPackage", Mode: GenericWriteModeInput},
	"action:create_share:package":                 {Resource: "package", Action: "create_share", Mutation: "CreatePackageShare", Mode: GenericWriteModeInput},
	"action:rename:organization":                  {Resource: "organization", Action: "rename", Mutation: "RenameOrganization", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:delete:organization":                  {Resource: "organization", Action: "delete", Mutation: "DeleteOrganization", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:upsert_domain:organization":           {Resource: "organization", Action: "upsert_domain", Mutation: "UpsertOrganizationDomain", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:delete_domain:organization":           {Resource: "organization", Action: "delete_domain", Mutation: "DeleteOrganizationDomain", Mode: GenericWriteModeID, NeedsID: true},
	"action:create_sso:organization":              {Resource: "organization", Action: "create_sso", Mutation: "CreateOrganizationSSOProvider", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:update_sso:organization":              {Resource: "organization", Action: "update_sso", Mutation: "UpdateOrganizationSSOProvider", Mode: GenericWriteModeDirect, NeedsID: true},
	"action:delete_sso:organization":              {Resource: "organization", Action: "delete_sso", Mutation: "DeleteOrganizationSSOProvider", Mode: GenericWriteModeID, NeedsID: true},
	"action:invite_user:organization":             {Resource: "organization", Action: "invite_user", Mutation: "InviteUser", Mode: GenericWriteModeInput, InjectOrgID: true},
	"action:reinvite_user:organization":           {Resource: "organization", Action: "reinvite_user", Mutation: "ReinviteUser", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:remove_user:organization":             {Resource: "organization", Action: "remove_user", Mutation: "RemoveUser", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:grant_access:organization":            {Resource: "organization", Action: "grant_access", Mutation: "GrantAccess", Mode: GenericWriteModeInput},
	"action:revoke_access:organization":           {Resource: "organization", Action: "revoke_access", Mutation: "RevokeAccess", Mode: GenericWriteModeInput},
	"action:share_by_email:resource":              {Resource: "resource", Action: "share_by_email", Mutation: "ShareByEmail", Mode: GenericWriteModeDirect},
	"action:transfer_ownership_by_email:resource": {Resource: "resource", Action: "transfer_ownership_by_email", Mutation: "TransferOwnershipByEmail", Mode: GenericWriteModeDirect},
	"action:transfer_ownership:resource":          {Resource: "resource", Action: "transfer_ownership", Mutation: "TransferOwnership", Mode: GenericWriteModeDirect},
	"action:claim_orphan:resource":                {Resource: "resource", Action: "claim_orphan", Mutation: "ClaimOrphan", Mode: GenericWriteModeDirect},
	"action:create_team:organization":             {Resource: "organization", Action: "create_team", Mutation: "CreateTeam", Mode: GenericWriteModeDirect, InjectOrgID: true},
	"action:delete_team:organization":             {Resource: "organization", Action: "delete_team", Mutation: "DeleteTeam", Mode: GenericWriteModeID, NeedsID: true},
	"action:add_team_member:organization":         {Resource: "organization", Action: "add_team_member", Mutation: "AddTeamMember", Mode: GenericWriteModeDirect},
	"action:remove_team_member:organization":      {Resource: "organization", Action: "remove_team_member", Mutation: "RemoveTeamMember", Mode: GenericWriteModeDirect},
	"action:sync_app_permissions:organization":    {Resource: "organization", Action: "sync_app_permissions", Mutation: "SyncAllAppPermissions", Mode: GenericWriteModeDirect},
	"action:promote:object":                       {Resource: "object", Action: "promote", Mutation: "PromoteObject", Mode: GenericWriteModeInput, InjectProjectID: true},
	"action:rollback:object":                      {Resource: "object", Action: "rollback", Mutation: "RollbackObject", Mode: GenericWriteModeInput, InjectProjectID: true},
	"action:test:function":                        {Resource: "function", Action: "test", Mutation: "TestFunction", Mode: GenericWriteModeInput, InjectProjectID: true},
	"action:preview:function":                     {Resource: "function", Action: "preview", Mutation: "PreviewFunction", Mode: GenericWriteModeInput, InjectProjectID: true},
	"action:execute:function":                     {Resource: "function", Action: "execute", Mutation: "ExecuteFunction", Mode: GenericWriteModeDirect, InjectProjectID: true},
	"action:start_run:function":                   {Resource: "function", Action: "start_run", Mutation: "StartFunctionRun", Mode: GenericWriteModeDirect, InjectProjectID: true},
}

// PayloadShapes describes payload_json shapes for common hosted platform writes.
var PayloadShapes = map[string]PayloadShape{
	"action:apply_behaviors:ontology": {Key: "action:apply_behaviors:ontology", Resource: "ontology", Action: "apply_behaviors", Description: "Apply a behavior manifest to ontologies in the selected project.", Fields: []PayloadField{{Name: "manifest", Type: "JSON", Required: true, Description: "Ontology behavior manifest to apply."}}},
	"action:authorize:oauth_secret": {
		Key: "action:authorize:oauth_secret", Resource: "oauth_secret", Action: "authorize",
		Description: "Start consent for an existing OAuth secret. After confirmation, open the one-time authorization_url in a browser signed in as the same WhoDB user.",
	},
	"create:oauth_secret": {
		Key: "create:oauth_secret", Resource: "oauth_secret", Action: "create",
		Description: "Create a managed OAuth Secret using WHODB_OAUTH_CLIENT_SECRET from the local process environment. Complete consent in the hosted Secrets page.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Required: true, Description: "Secret name"},
			{Name: "description", Type: "string", Description: "Optional Secret description"},
			{Name: "provider", Type: "string", Required: true, Description: "Provider ID from the hosted OAuth provider catalog"},
			{Name: "clientId", Type: "string", Required: true, Description: "Provider application client ID"},
			{Name: "scopes", Type: "array", Required: true, Description: "Approved provider scope strings"},
		},
		Examples: []string{`{"name":"SOCIAL_LINKEDIN_ACCESS_TOKEN","provider":"linkedin","clientId":"YOUR_CLIENT_ID","scopes":["w_organization_social"]}`},
	},
	"create:secret": {
		Key: "create:secret", Resource: "secret", Action: "create", Description: "Create secret metadata and value. projectId is injected from the selected workspace.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Required: true, Description: "Secret name"},
			{Name: "description", Type: "string", Description: "Optional secret description"},
			{Name: "value", Type: "string", Required: true, Secret: true, Description: "Secret value"},
		},
		Examples: []string{`{"name":"OPENAI_API_KEY","description":"OpenAI key","value":"sk-..."}`},
	},
	"update:secret": {
		Key: "update:secret", Resource: "secret", Action: "update", Description: "Update secret metadata or rotate its value. id and projectId are injected.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Description: "New secret name"},
			{Name: "description", Type: "string", Description: "New secret description"},
			{Name: "value", Type: "string", Secret: true, Description: "New secret value"},
		},
		Examples: []string{`{"description":"rotated July 2026","value":"new-secret"}`},
	},
	"create:ai_provider": {
		Key: "create:ai_provider", Resource: "ai_provider", Action: "create", Description: "Create an AI provider. projectId is injected from the selected workspace.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Required: true, Description: "Provider display name"},
			{Name: "providerType", Type: "string", Required: true, Description: "Provider type such as openai or anthropic"},
			{Name: "endpoint", Type: "string", Required: true, Description: "Provider API base URL"},
			{Name: "apiKey", Type: "string", Required: true, Secret: true, Description: "Provider API key"},
			{Name: "models", Type: "[string]", Description: "Optional allow-list of model names"},
		},
		Examples: []string{`{"name":"OpenAI","providerType":"openai","endpoint":"https://api.openai.com/v1","apiKey":"sk-...","models":["gpt-4.1"]}`},
	},
	"update:ai_provider": {
		Key: "update:ai_provider", Resource: "ai_provider", Action: "update", Description: "Update an AI provider. id is injected.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Description: "New provider display name"},
			{Name: "endpoint", Type: "string", Description: "New provider API base URL"},
			{Name: "apiKey", Type: "string", Secret: true, Description: "New provider API key"},
			{Name: "models", Type: "[string]", Description: "Replacement allow-list of model names"},
		},
		Examples: []string{`{"models":["gpt-4.1","gpt-4.1-mini"]}`},
	},
	"create:dataset": {
		Key: "create:dataset", Resource: "dataset", Action: "create", Description: "Create a dataset. projectId is injected from the selected workspace.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Required: true, Description: "Dataset name"},
			{Name: "description", Type: "string", Required: true, Description: "Dataset description"},
			{Name: "sourceId", Type: "string", Description: "Optional source id for source-backed datasets"},
			{Name: "sourceObjectRef", Type: "SourceObjectRefInput", Description: "Optional source object reference"},
			{Name: "columns", Type: "[ColumnDefInput]", Description: "Manual schema columns"},
			{Name: "schemaMode", Type: "string", Description: "Schema mode such as manual"},
		},
		Examples: []string{`{"name":"Customers","description":"","schemaMode":"manual","columns":[{"name":"id","type":"text","isNullable":false,"isPrimary":true}]}`},
	},
	"update:dataset": {
		Key: "update:dataset", Resource: "dataset", Action: "update", Description: "Update a dataset. id and projectId are injected.",
		Fields: []PayloadField{
			{Name: "name", Type: "string", Description: "New dataset name"},
			{Name: "description", Type: "string", Description: "New dataset description"},
			{Name: "columns", Type: "[ColumnDefInput]", Description: "Replacement manual schema columns"},
			{Name: "schemaMode", Type: "string", Description: "New schema mode"},
		},
		Examples: []string{`{"description":"Customer import","schemaMode":"manual"}`},
	},
	"create:ontology": {
		Key: "create:ontology", Resource: "ontology", Action: "create", Description: "Create an ontology entity definition with properties and labels. projectId is injected from the selected workspace. Property defaults match the platform: normal visibility, false searchable/sortable/edit-only flags; primary-key and link foreign-key properties are searchable and sortable. Operational ontologies store a property whose column is \"id\" as a UUID; give it another columnName (for example \"source_id\") to keep non-UUID keys.",
		Fields: []PayloadField{
			{Name: "apiName", Type: "string", Required: true, Description: "Stable ontology API name"},
			{Name: "displayName", Type: "string", Required: true, Description: "Ontology display name"},
			{Name: "pluralDisplayName", Type: "string", Required: true, Description: "Plural display name"},
			{Name: "description", Type: "string", Required: true, Description: "Ontology description"},
			{Name: "primaryKey", Type: "string", Required: true, Description: "Primary property API name"},
			{Name: "sourceId", Type: "string", Description: "Backing source id for source-backed ontologies"},
			{Name: "embeddingEnabled", Type: "boolean", Description: "Enable embeddings for this ontology"},
			{Name: "embeddingProperties", Type: "[String!]", Description: "Properties included in embeddings"},
			{Name: "tableName", Type: "string", Required: true, Description: "Backing table name"},
			{Name: "schemaName", Type: "string", Description: "Source schema name; only used with sourceId, defaults to empty"},
			{Name: "storageMode", Type: "OntologyStorageMode", Required: true, Description: "Immutable storage mode: operational or analytical"},
			{Name: "icon", Type: "string", Required: true, Description: "Ontology icon"},
			{Name: "color", Type: "string", Required: true, Description: "Ontology color"},
			{Name: "properties", Type: "[OntologyPropertyInput!]", Required: true, Description: "Properties; visibility is prominent, normal, or hidden"},
			{Name: "links", Type: "[OntologyLinkInput!]", Required: true, Description: "Ontology links. For a cross-project target, first create an ontology_reference; set targetKind=reference, targetReferenceId to its returned id, and targetOntologyApiName to the OWNER ontology apiName (not the local reference alias). Follow the link after saving to verify it."},
		},
		Examples: []string{`{"apiName":"customer","displayName":"Customer","pluralDisplayName":"Customers","description":"","primaryKey":"id","tableName":"customers","storageMode":"operational","icon":"table","color":"#3366ff","properties":[{"apiName":"id","displayName":"ID","description":"","columnName":"id","dataType":"String","isRequired":true,"visibility":"normal","isSearchable":true,"isSortable":true,"isEditOnly":false}],"links":[]}`},
	},
	"update:ontology": {
		Key: "update:ontology", Resource: "ontology", Action: "update", Description: "Replace an ontology entity definition, including labels, properties and links. id and projectId are injected. Every field below except sourceId and schemaName is sent as a whole, so read the ontology first and send it back with your changes. apiName and storageMode cannot change.",
		Fields: []PayloadField{
			{Name: "displayName", Type: "string", Required: true, Description: "Ontology display name"},
			{Name: "pluralDisplayName", Type: "string", Required: true, Description: "Plural display name"},
			{Name: "description", Type: "string", Required: true, Description: "Ontology description"},
			{Name: "primaryKey", Type: "string", Required: true, Description: "Primary property API name"},
			{Name: "sourceId", Type: "string", Description: "Backing source id for source-backed ontologies"},
			{Name: "tableName", Type: "string", Required: true, Description: "Backing table name"},
			{Name: "schemaName", Type: "string", Description: "Source schema name; only used with sourceId, defaults to empty"},
			{Name: "status", Type: "OntologyStatus", Required: true, Description: "Ontology status"},
			{Name: "embeddingEnabled", Type: "boolean", Required: true, Description: "Whether rows are embedded for similarity search"},
			{Name: "embeddingProperties", Type: "[string]", Required: true, Description: "Properties included in the embedding text"},
			{Name: "icon", Type: "string", Required: true, Description: "Ontology icon"},
			{Name: "color", Type: "string", Required: true, Description: "Ontology color"},
			{Name: "properties", Type: "[OntologyPropertyInput!]", Required: true, Description: "Full replacement property list"},
			{Name: "links", Type: "[OntologyLinkInput!]", Required: true, Description: "Full replacement link list. Cross-project links require targetKind=reference, targetReferenceId=<ontology reference id>, and targetOntologyApiName=<owner ontology apiName>, never the local alias. Preserve existing links when updating and verify with ontology_follow_link."},
		},
		Examples: []string{`{"displayName":"Customer","pluralDisplayName":"Customers","description":"","primaryKey":"id","tableName":"customers","status":"active","embeddingEnabled":false,"embeddingProperties":[],"icon":"table","color":"#3366ff","properties":[{"apiName":"id","displayName":"ID","description":"","columnName":"id","dataType":"String","isRequired":true,"visibility":"normal","isSearchable":true,"isSortable":true,"isEditOnly":false}],"links":[]}`},
	},
	"create:ontology_fast_lookup": {
		Key: "create:ontology_fast_lookup", Resource: "ontology_fast_lookup", Action: "create", Description: "Create an ontology fast lookup. projectId is injected from the selected workspace.",
		Fields: []PayloadField{
			{Name: "entityId", Type: "string", Required: true, Description: "Ontology id"},
			{Name: "fields", Type: "[string]", Required: true, Description: "Ontology properties to include"},
			{Name: "reason", Type: "string", Description: "Optional reason"},
		},
		Examples: []string{`{"entityId":"ontology_123","fields":["id","email"],"reason":"common lookup"}`},
	},
	"action:add_record:ontology": {
		Key: "action:add_record:ontology", Resource: "ontology", Action: "add_record", Description: "Add an ontology row. id becomes entityId and projectId is injected.",
		Fields: []PayloadField{
			{Name: "values", Type: "[RecordInput]", Required: true, Description: "Record values as key/value entries"},
		},
		Examples: []string{`{"values":[{"Key":"id","Value":"1"},{"Key":"name","Value":"Ada"}]}`},
	},
	"action:update_record:ontology": {
		Key: "action:update_record:ontology", Resource: "ontology", Action: "update_record", Description: "Update an ontology row. id becomes entityId and projectId is injected.",
		Fields: []PayloadField{
			{Name: "values", Type: "[RecordInput]", Required: true, Description: "Matcher and replacement values as key/value entries"},
			{Name: "updatedColumns", Type: "[string]", Required: true, Description: "Ontology properties to update"},
		},
		Examples: []string{`{"values":[{"Key":"id","Value":"1"},{"Key":"name","Value":"Grace"}],"updatedColumns":["name"]}`},
	},
	"action:delete_record:ontology": {
		Key: "action:delete_record:ontology", Resource: "ontology", Action: "delete_record", Description: "Delete an ontology row. id becomes entityId and projectId is injected.",
		Fields: []PayloadField{
			{Name: "values", Type: "[RecordInput]", Required: true, Description: "Matcher values, usually primary key values"},
		},
		Examples: []string{`{"values":[{"Key":"id","Value":"1"}]}`},
	},
	"action:save_behavior:ontology": {
		Key: "action:save_behavior:ontology", Resource: "ontology", Action: "save_behavior", Description: "Save and activate an ontology behavior. Validation, tests, versioning, and activation happen internally; ontologyId and projectId are injected.",
		Fields: []PayloadField{
			{Name: "document", Type: "JSON", Required: true, Description: "Canonical behavior document"},
			{Name: "expectedRevision", Type: "integer", Required: true, Description: "Current revision used for optimistic concurrency"},
		},
		Examples: []string{`{"document":{"api_name":"order","ontology_id":"ontology_123","actions":{}},"expectedRevision":0}`},
	},
	"action:execute_behavior:ontology": {
		Key: "action:execute_behavior:ontology", Resource: "ontology", Action: "execute_behavior", Description: "Execute an active ontology behavior action. ontologyId and projectId are injected.",
		Fields: []PayloadField{
			{Name: "recordKey", Type: "string", Description: "Primary record key; omit for create actions"},
			{Name: "action", Type: "string", Required: true, Description: "Behavior action API name"},
			{Name: "values", Type: "JSON", Required: true, Description: "Action input values"},
			{Name: "expectedVersion", Type: "integer", Description: "Expected record version for optimistic concurrency"},
			{Name: "idempotencyKey", Type: "string", Description: "Idempotency key for idempotent actions"},
		},
		Examples: []string{`{"recordKey":"order-1","action":"approve","values":{},"expectedVersion":1}`},
	},
	"action:run:transform": {
		Key: "action:run:transform", Resource: "transform", Action: "run", Description: "Run an existing transform. id and projectId are injected.",
	},
	"action:upload:file": {
		Key: "action:upload:file", Resource: "file", Action: "upload", Description: "Upload a local file. projectId is injected.",
		Fields: []PayloadField{
			{Name: "file_path", Type: "string", Required: true, Description: "Local file path"},
			{Name: "folderId", Type: "string", Description: "Destination folder id"},
		},
		Examples: []string{`{"file_path":"./customers.csv","folderId":"folder_123"}`},
	},
	"action:rename:file": {
		Key: "action:rename:file", Resource: "file", Action: "rename", Description: "Rename a file. id and projectId are injected.",
		Fields:   []PayloadField{{Name: "name", Type: "string", Required: true, Description: "New file name"}},
		Examples: []string{`{"name":"customers-2026.csv"}`},
	},
	"action:move:file": {
		Key: "action:move:file", Resource: "file", Action: "move", Description: "Move a file. id and projectId are injected.",
		Fields:   []PayloadField{{Name: "newFolderId", Type: "string|null", Description: "Destination folder id; null or empty means project root"}},
		Examples: []string{`{"newFolderId":"folder_123"}`},
	},
	"action:promote_to_dataset:file": {
		Key: "action:promote_to_dataset:file", Resource: "file", Action: "promote_to_dataset", Description: "Promote a tabular file to a dataset. id becomes fileId and projectId is injected.",
		Fields: []PayloadField{
			{Name: "datasetName", Type: "string", Required: true, Description: "Dataset name"},
			{Name: "description", Type: "string", Description: "Dataset description"},
			{Name: "sheetIndex", Type: "int", Description: "Optional tabular sheet index"},
			{Name: "columnMap", Type: "[FileColumnMapInput]", Required: true, Description: "Column mappings, usually from file inspection"},
		},
		Examples: []string{`{"datasetName":"Customers","columnMap":[{"sourceColumn":"id","datasetColumn":"id","dataType":"text","isNullable":false,"isPrimary":true}]}`},
	},
	"action:deploy:function": {
		Key: "action:deploy:function", Resource: "function", Action: "deploy", Description: "Deploy an existing function. id and projectId are injected.",
	},
	"action:redeploy:function": {
		Key: "action:redeploy:function", Resource: "function", Action: "redeploy", Description: "Redeploy an existing function. id and projectId are injected.",
	},
	"action:start_run:function": {
		Key: "action:start_run:function", Resource: "function", Action: "start_run", Description: "Start a persisted function run and return its run record immediately; poll it with whodb_platform_function_wait. Use instead of execute for work that may outlast one request. projectId is injected.",
		Fields: []PayloadField{
			{Name: "functionId", Type: "string", Required: true, Description: "Function id"},
			{Name: "input", Type: "string", Required: true, Description: "JSON input encoded as a string"},
			{Name: "useActiveVersion", Type: "bool", Description: "Run the promoted production version instead of the draft"},
		},
		Examples: []string{`{"functionId":"fn_123","input":"{\"count\":100}"}`},
	},
	"action:invite_user:organization": {
		Key: "action:invite_user:organization", Resource: "organization", Action: "invite_user", Description: "Invite a user to one organization. Resource grants must be provided explicitly and are not inferred from organization membership.",
		Fields: []PayloadField{
			{Name: "orgId", Type: "string", Description: "Organization id; defaults to the selected organization"},
			{Name: "email", Type: "string", Required: true, Description: "Email address to invite"},
			{Name: "firstName", Type: "string", Description: "Optional first name"},
			{Name: "lastName", Type: "string", Description: "Optional last name"},
			{Name: "relation", Type: "string", Required: true, Description: "Organization relation, normally member"},
			{Name: "grants", Type: "array", Description: "Optional explicit resource grants"},
		},
		Examples: []string{`{"orgId":"org_123","email":"user@example.com","relation":"member"}`},
	},
	"action:grant_access:organization": {
		Key: "action:grant_access:organization", Resource: "organization", Action: "grant_access", Description: "Grant a subject an explicit role on one resource.",
		Fields: []PayloadField{
			{Name: "resourceType", Type: "string", Required: true, Description: "Resource type"},
			{Name: "resourceId", Type: "string", Required: true, Description: "Resource id"},
			{Name: "subject", Type: "string", Required: true, Description: "Authorization subject"},
			{Name: "relation", Type: "string", Required: true, Description: "Role to grant. For ontology_type, viewer reads rows, data_editor (Editor (Data)) edits rows, and editor edits the definition where allowed. Direct ontology row edits require data_editor."},
		},
	},
	"action:revoke_access:organization": {
		Key: "action:revoke_access:organization", Resource: "organization", Action: "revoke_access", Description: "Revoke a subject's explicit role on one resource.",
		Fields: []PayloadField{
			{Name: "resourceType", Type: "string", Required: true, Description: "Resource type"},
			{Name: "resourceId", Type: "string", Required: true, Description: "Resource id"},
			{Name: "subject", Type: "string", Required: true, Description: "Authorization subject"},
			{Name: "relation", Type: "string", Required: true, Description: "Role to revoke"},
		},
	},
	"action:share_by_email:resource": {
		Key: "action:share_by_email:resource", Resource: "resource", Action: "share_by_email", Description: "Share one resource and any explicitly listed dependent resources by email.",
		Fields: []PayloadField{
			{Name: "emails", Type: "array", Required: true, Description: "Recipient email addresses"},
			{Name: "role", Type: "string", Required: true, Description: "Role on the primary resource"},
			{Name: "resourceType", Type: "string", Required: true, Description: "Primary resource type"},
			{Name: "resourceId", Type: "string", Required: true, Description: "Primary resource id"},
			{Name: "expiresIn", Type: "string", Description: "Optional Go duration"},
			{Name: "dependents", Type: "array", Description: "Explicit dependent resource grants"},
		},
		Examples: []string{`{"emails":["user@example.com"],"role":"viewer","resourceType":"project","resourceId":"project_123","dependents":[{"resourceType":"transform","resourceId":"transform_123","role":"viewer"}]}`},
	},
}
