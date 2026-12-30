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

// Package platform contains the hosted WhoDB client used by CLI commands.
package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	coreaudit "github.com/clidey/whodb/core/src/audit"
)

const (
	// DefaultHost is the hosted WhoDB platform URL used when no host is provided.
	DefaultHost = "https://app.whodb.com"
	defaultPath = "/api/query"

	workspaceOrgHeader     = "X-Whodb-Org-Id"
	workspaceProjectHeader = "X-Whodb-Project-Id"
)

// Client sends authenticated requests to a hosted WhoDB platform endpoint.
type Client struct {
	host               string
	accessToken        string
	tokenSource        AccessTokenSource
	httpClient         *http.Client
	manifest           *PlatformManifest
	manifestRefresher  ManifestRefresher
	workspaceOrgID     string
	workspaceProjectID string
}

// ManifestRefresher reloads a hosted platform manifest after schema validation drift.
type ManifestRefresher func(context.Context, *Client) (*PlatformManifest, error)

// AuthConfig is the public auth configuration advertised by a WhoDB platform host.
type AuthConfig struct {
	Version  int             `json:"version"`
	Issuer   string          `json:"issuer"`
	ClientID string          `json:"clientId"`
	Flows    AuthConfigFlows `json:"flows"`
}

// AuthConfigFlows lists the OIDC grants supported for the CLI client.
type AuthConfigFlows struct {
	AuthorizationCodePKCE bool `json:"authorizationCodePkce"`
	DeviceAuthorization   bool `json:"deviceAuthorization"`
}

// NormalizeHost canonicalizes hosted WhoDB URLs for config and requests.
func NormalizeHost(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return DefaultHost, nil
	}
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	parsed, err := url.Parse(host)
	if err != nil {
		return "", fmt.Errorf("invalid host %q: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("invalid host %q: scheme must be http or https", raw)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("invalid host %q: missing hostname", raw)
	}
	if parsed.Scheme == "http" && !isLoopbackHostname(parsed.Hostname()) {
		return "", fmt.Errorf("invalid host %q: http is only allowed for localhost or loopback addresses", raw)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isLoopbackHostname(hostname string) bool {
	host := strings.TrimSpace(hostname)
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// FetchAuthConfig returns and strictly validates the v2 OIDC configuration advertised by the WhoDB host.
func FetchAuthConfig(ctx context.Context, host string) (*AuthConfig, error) {
	normalized, err := NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized+"/api/auth-config", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch auth config: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("auth config request failed: %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}

	var cfg AuthConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("decode auth config: %w", err)
	}
	if cfg.Version != 2 {
		return nil, fmt.Errorf("unsupported auth config version %d", cfg.Version)
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, fmt.Errorf("auth config did not include clientId")
	}
	issuer, err := normalizeOIDCURL(cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("invalid issuer in auth config: %w", err)
	}
	cfg.Issuer = issuer
	return &cfg, nil
}

func normalizeOIDCURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid absolute URL %q", raw)
	}
	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !isLoopbackHostname(parsed.Hostname())) {
		return "", fmt.Errorf("URL must use https, except for loopback development")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") == "" {
		return "", fmt.Errorf("URL must include a path and omit query and fragment")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

// NewClient creates a hosted WhoDB platform client.
func NewClient(host, accessToken string) (*Client, error) {
	normalized, err := NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	return &Client{
		host:        normalized,
		accessToken: accessToken,
		httpClient:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// NewAuthenticatedClient creates a hosted platform client backed by an OIDC
// access-token source. The source is consulted for each request and refreshed
// once after an authentication failure.
func NewAuthenticatedClient(host string, source AccessTokenSource) (*Client, error) {
	if source == nil {
		return nil, errors.New("access token source is required")
	}
	normalized, err := NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	return &Client{
		host:        normalized,
		tokenSource: source,
		httpClient:  &http.Client{Timeout: 30 * time.Second},
	}, nil
}

// SetHTTPClient supplies the transport used for platform operations.
func (c *Client) SetHTTPClient(client *http.Client) { c.httpClient = client }

// ExecuteGraphQL sends a caller-owned document through this authenticated client.
func (c *Client) ExecuteGraphQL(ctx context.Context, document string, variables, target any) error {
	return c.graphQL(ctx, document, variables, target)
}

// DoAuthenticated sends a request only to this client's configured host.
// Callers own and must close the response body.
func (c *Client) DoAuthenticated(request *http.Request) (*http.Response, error) {
	if request == nil || request.URL == nil || request.URL.Scheme+"://"+request.URL.Host != c.host || request.URL.User != nil {
		return nil, errors.New("request must target the authenticated host")
	}
	accessToken := c.accessToken
	if c.tokenSource != nil {
		var err error
		accessToken, err = c.tokenSource.Token(request.Context())
		if err != nil {
			return nil, err
		}
	}
	request = request.Clone(request.Context())
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set(coreaudit.ClientHeader, clientName())
	if c.workspaceOrgID != "" {
		request.Header.Set(workspaceOrgHeader, c.workspaceOrgID)
	}
	if c.workspaceProjectID != "" {
		request.Header.Set(workspaceProjectHeader, c.workspaceProjectID)
	}
	httpClient := *c.httpClient
	httpClient.Timeout = 0 // Streaming callers are bounded by their request context.
	previousRedirect := httpClient.CheckRedirect
	httpClient.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme+"://"+next.URL.Host != c.host {
			return errors.New("authenticated request cannot redirect to another host")
		}
		if previousRedirect != nil {
			return previousRedirect(next, via)
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return httpClient.Do(request)
}

// Host returns the canonical hosted WhoDB platform URL.
func (c *Client) Host() string {
	return c.host
}

// SetPlatformManifest attaches a cached hosted platform manifest to the client.
func (c *Client) SetPlatformManifest(manifest *PlatformManifest) {
	c.manifest = manifest
}

// SetWorkspaceContext attaches the selected hosted workspace to future platform requests.
func (c *Client) SetWorkspaceContext(orgID, projectID string) {
	c.workspaceOrgID = strings.TrimSpace(orgID)
	c.workspaceProjectID = strings.TrimSpace(projectID)
}

// SetManifestRefresher sets the callback used for one-shot schema refresh retries.
func (c *Client) SetManifestRefresher(refresher ManifestRefresher) {
	c.manifestRefresher = refresher
}

// RequireOperation returns an error when the cached manifest does not publish an operation.
func (c *Client) RequireOperation(kind, name, feature string) error {
	if c.manifest == nil {
		return nil
	}
	return c.manifest.RequireOperation(kind, name, feature)
}

// PlatformManifest returns the hosted platform contract advertised to the CLI.
func (c *Client) PlatformManifest(ctx context.Context) (*PlatformManifest, error) {
	var resp struct {
		PlatformManifest *PlatformManifest `json:"PlatformManifest"`
	}
	if err := c.graphQLOnce(ctx, operationPlatformManifest, nil, &resp); err != nil {
		return nil, err
	}
	if resp.PlatformManifest == nil {
		return nil, fmt.Errorf("platform returned no manifest")
	}
	c.manifest = resp.PlatformManifest
	return resp.PlatformManifest, nil
}

// PlatformVersion returns the hosted platform version string.
func (c *Client) PlatformVersion(ctx context.Context) (string, error) {
	var resp struct {
		Version string `json:"Version"`
	}
	if err := c.graphQLOnce(ctx, operationPlatformVersion, nil, &resp); err != nil {
		return "", err
	}
	return strings.TrimSpace(resp.Version), nil
}

// Me returns the authenticated platform user.
func (c *Client) Me(ctx context.Context) (*User, error) {
	var resp struct {
		Me *User `json:"Me"`
	}
	query := func() string {
		fields := []string{"id", "email", "displayName"}
		if c.manifest != nil {
			fields = c.manifest.SelectFields("PlatformUser", []string{"id", "email", "displayName", "orgId"})
		}
		if len(fields) == 0 {
			fields = []string{"id", "email", "displayName"}
		}
		return operationMeForFields(fields)
	}
	if err := c.graphQLWithRetry(ctx, query, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Me == nil {
		return nil, fmt.Errorf("platform returned no user")
	}
	return resp.Me, nil
}

// Organizations returns organizations visible to the authenticated user.
func (c *Client) Organizations(ctx context.Context) ([]Organization, error) {
	if err := c.RequireOperation("Query", "MyOrganizations", "organization listing"); err != nil {
		return nil, err
	}
	var resp struct {
		MyOrganizations []Organization `json:"MyOrganizations"`
	}
	err := c.graphQL(ctx, operationOrganizations, nil, &resp)
	return resp.MyOrganizations, err
}

// Projects returns projects visible in one organization.
func (c *Client) Projects(ctx context.Context, orgID string) ([]Project, error) {
	if err := c.RequireOperation("Query", "Projects", "project listing"); err != nil {
		return nil, err
	}
	var resp struct {
		Projects []Project `json:"Projects"`
	}
	variables := map[string]any{"orgId": orgID}
	err := c.graphQL(ctx, operationProjects, variables, &resp)
	return resp.Projects, err
}

// ProjectSources returns sources visible to the user in one project.
func (c *Client) ProjectSources(ctx context.Context, orgID, projectID string) ([]Source, error) {
	if err := c.RequireOperation("Query", "ProjectSources", "source listing"); err != nil {
		return nil, err
	}
	var resp struct {
		ProjectSources []Source `json:"ProjectSources"`
	}
	variables := map[string]any{"orgId": orgID, "projectId": projectID}
	err := c.graphQL(ctx, operationProjectSources, variables, &resp)
	return resp.ProjectSources, err
}

// SourceTypes returns source types available on the hosted platform.
func (c *Client) SourceTypes(ctx context.Context) ([]SourceType, error) {
	if err := c.RequireOperation("Query", "SourceTypes", "source type discovery"); err != nil {
		return nil, err
	}
	var resp struct {
		SourceTypes []SourceType `json:"SourceTypes"`
	}
	err := c.graphQL(ctx, operationSourceTypes, nil, &resp)
	return resp.SourceTypes, err
}

// CreateSource creates a hosted source in one project.
func (c *Client) CreateSource(ctx context.Context, input CreateSourceInput) (*Source, error) {
	if err := c.RequireOperation("Mutation", "CreateSource", "source creation"); err != nil {
		return nil, err
	}
	var resp struct {
		CreateSource *Source `json:"CreateSource"`
	}
	variables := map[string]any{"input": input.graphQLInput()}
	if err := c.graphQL(ctx, operationCreateSource, variables, &resp); err != nil {
		return nil, err
	}
	if resp.CreateSource == nil {
		return nil, fmt.Errorf("platform returned no source")
	}
	return resp.CreateSource, nil
}

// SourceConfig returns one hosted source's connection configuration.
func (c *Client) SourceConfig(ctx context.Context, orgID, projectID, sourceID string) (*SourceConfig, error) {
	if err := c.RequireOperation("Query", "SourceConfig", "source config reads"); err != nil {
		return nil, err
	}
	type sourceConfigResponse struct {
		Hostname string   `json:"hostname"`
		Port     string   `json:"port"`
		Username string   `json:"username"`
		Password string   `json:"password"`
		Database string   `json:"database"`
		Advanced []Record `json:"advanced"`
	}
	var resp struct {
		SourceConfig *sourceConfigResponse `json:"SourceConfig"`
	}
	variables := map[string]any{"orgId": orgID, "projectId": projectID, "sourceId": sourceID}
	if err := c.graphQL(ctx, operationSourceConfig, variables, &resp); err != nil {
		return nil, err
	}
	if resp.SourceConfig == nil {
		return nil, fmt.Errorf("platform returned no source config")
	}
	config := &SourceConfig{
		Hostname: resp.SourceConfig.Hostname,
		Port:     resp.SourceConfig.Port,
		Username: resp.SourceConfig.Username,
		Password: resp.SourceConfig.Password,
		Database: resp.SourceConfig.Database,
		Advanced: map[string]string{},
	}
	for _, record := range resp.SourceConfig.Advanced {
		config.Advanced[record.Key] = record.Value
	}
	return config, nil
}

// UpdateSource updates one hosted source's metadata or connection configuration.
func (c *Client) UpdateSource(ctx context.Context, input UpdateSourceInput) (*Source, error) {
	if err := c.RequireOperation("Mutation", "UpdateSource", "source updates"); err != nil {
		return nil, err
	}
	var resp struct {
		UpdateSource *Source `json:"UpdateSource"`
	}
	variables := map[string]any{"input": input.graphQLInput()}
	if err := c.graphQL(ctx, operationUpdateSource, variables, &resp); err != nil {
		return nil, err
	}
	if resp.UpdateSource == nil {
		return nil, fmt.Errorf("platform returned no source")
	}
	return resp.UpdateSource, nil
}

// TestSourceConnection checks whether a draft source configuration can connect.
func (c *Client) TestSourceConnection(ctx context.Context, input CreateSourceInput) error {
	if err := c.RequireOperation("Mutation", "TestSourceConnection", "source connection tests"); err != nil {
		return err
	}
	var resp struct {
		TestSourceConnection *struct {
			Status bool `json:"Status"`
		} `json:"TestSourceConnection"`
	}
	variables := map[string]any{"credentials": input.sourceLoginInput()}
	if err := c.graphQL(ctx, operationTestSourceConnection, variables, &resp); err != nil {
		return err
	}
	if resp.TestSourceConnection == nil || !resp.TestSourceConnection.Status {
		return fmt.Errorf("platform did not confirm source connection")
	}
	return nil
}

// DeleteSource deletes a hosted source from one project.
func (c *Client) DeleteSource(ctx context.Context, orgID, projectID, sourceID string) error {
	if err := c.RequireOperation("Mutation", "DeleteSource", "source deletion"); err != nil {
		return err
	}
	var resp struct {
		DeleteSource *struct {
			Status bool `json:"Status"`
		} `json:"DeleteSource"`
	}
	variables := map[string]any{"orgId": orgID, "projectId": projectID, "id": sourceID}
	if err := c.graphQL(ctx, operationDeleteSource, variables, &resp); err != nil {
		return err
	}
	if resp.DeleteSource == nil || !resp.DeleteSource.Status {
		return fmt.Errorf("platform did not confirm source deletion")
	}
	return nil
}

// SourceObjects returns browseable objects for one hosted source.
func (c *Client) SourceObjects(ctx context.Context, orgID, projectID, sourceID string, parent *SourceObjectRefInput, kinds []SourceObjectKind, pageSize, pageOffset int) ([]SourceObject, error) {
	if err := c.RequireOperation("Query", "PlatformSourceObjects", "source object browsing"); err != nil {
		return nil, err
	}
	var resp struct {
		PlatformSourceObjects []SourceObject `json:"PlatformSourceObjects"`
	}
	var parentVariable any
	if parent != nil {
		parentVariable = parent.graphQLInput()
	}
	variables := map[string]any{
		"orgId":      orgID,
		"projectId":  projectID,
		"sourceId":   sourceID,
		"parent":     parentVariable,
		"kinds":      kinds,
		"pageSize":   pageSize,
		"pageOffset": pageOffset,
	}
	err := c.graphQL(ctx, operationPlatformSourceObjects, variables, &resp)
	return resp.PlatformSourceObjects, err
}

// SourceColumns returns columns for one hosted source object.
func (c *Client) SourceColumns(ctx context.Context, orgID, projectID, sourceID string, ref SourceObjectRefInput) ([]Column, error) {
	if err := c.RequireOperation("Query", "PlatformSourceColumns", "source column inspection"); err != nil {
		return nil, err
	}
	var resp struct {
		PlatformSourceColumns []Column `json:"PlatformSourceColumns"`
	}
	variables := map[string]any{
		"orgId":     orgID,
		"projectId": projectID,
		"sourceId":  sourceID,
		"ref":       ref.graphQLInput(),
	}
	err := c.graphQL(ctx, operationPlatformSourceColumns, variables, &resp)
	return resp.PlatformSourceColumns, err
}

// SourceRows returns rows for one hosted source object.
func (c *Client) SourceRows(ctx context.Context, orgID, projectID, sourceID string, ref SourceObjectRefInput, pageSize, pageOffset int) (*RowsResult, error) {
	if err := c.RequireOperation("Query", "PlatformSourceRows", "source row previews"); err != nil {
		return nil, err
	}
	var resp struct {
		PlatformSourceRows *RowsResult `json:"PlatformSourceRows"`
	}
	variables := map[string]any{
		"orgId":      orgID,
		"projectId":  projectID,
		"sourceId":   sourceID,
		"ref":        ref.graphQLInput(),
		"pageSize":   pageSize,
		"pageOffset": pageOffset,
	}
	if err := c.graphQL(ctx, operationPlatformSourceRows, variables, &resp); err != nil {
		return nil, err
	}
	if resp.PlatformSourceRows == nil {
		return nil, fmt.Errorf("platform returned no rows")
	}
	return resp.PlatformSourceRows, nil
}

func (c *Client) graphQL(ctx context.Context, query string, variables any, target any) error {
	return c.graphQLWithRetry(ctx, func() string { return c.platformReadDocument("", query) }, variables, target)
}

func (c *Client) graphQLWithRetry(ctx context.Context, query func() string, variables any, target any) error {
	err := c.graphQLOnce(ctx, query(), variables, target)
	if !IsGraphQLValidationError(err) || c.manifestRefresher == nil {
		return err
	}
	if _, refreshErr := c.manifestRefresher(ctx, c); refreshErr != nil {
		return err
	}
	return c.graphQLOnce(ctx, query(), variables, target)
}

func (c *Client) graphQLOnce(ctx context.Context, query string, variables any, target any) error {
	accessToken := c.accessToken
	if c.tokenSource != nil {
		var err error
		accessToken, err = c.tokenSource.Token(ctx)
		if err != nil {
			return err
		}
	}
	err := c.graphQLRequest(ctx, query, variables, target, accessToken)
	if !isUnauthorizedError(err) || c.tokenSource == nil {
		return err
	}
	c.tokenSource.Invalidate()
	accessToken, refreshErr := c.tokenSource.Token(ctx)
	if refreshErr != nil {
		return refreshErr
	}
	return c.graphQLRequest(ctx, query, variables, target, accessToken)
}

// maxGraphQLResponseBytes bounds one platform response body. Responses that carry whole function
// bundles or file previews can approach it; a body over the cap is reported as such instead of
// surfacing as a JSON decode error on a truncated read.
const maxGraphQLResponseBytes = 4 << 20

// maxAppFilesResponseBytes bounds a whole-app file download. A large app's
// files alone can pass the general cap; publishing compares hashes instead and
// downloads contents only from servers that cannot send hashes.
const maxAppFilesResponseBytes = 64 << 20

// maxProjectTransformsResponseBytes bounds a project listing with full transform definitions.
const maxProjectTransformsResponseBytes = 100 << 20

// maxFunctionExecutionResponseBytes bounds a synchronous hosted function result.
const maxFunctionExecutionResponseBytes = 50 << 20

// graphQLResponseLimit returns the response cap for one operation.
func graphQLResponseLimit(operation string) int {
	switch operation {
	case "CLIPlatformAppFiles":
		return maxAppFilesResponseBytes
	case "CLIPlatformProjectTransforms":
		return maxProjectTransformsResponseBytes
	case "CLIPlatformExecuteFunction":
		return maxFunctionExecutionResponseBytes
	default:
		return maxGraphQLResponseBytes
	}
}

// graphQLOperationName extracts the operation name from a query document for error messages.
func graphQLOperationName(query string) string {
	fields := strings.Fields(query)
	for i, field := range fields {
		if (field == "query" || field == "mutation") && i+1 < len(fields) {
			name := fields[i+1]
			if cut := strings.IndexAny(name, "({"); cut > 0 {
				name = name[:cut]
			}
			return name
		}
	}
	return "platform request"
}

func (c *Client) graphQLRequest(ctx context.Context, query string, variables any, target any, accessToken string) error {
	body, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return err
	}
	operation := graphQLOperationName(query)

	// The API bounds ordinary JSON requests at 1 MiB. Its existing GraphQL
	// multipart transport also accepts operations with no files. Select it
	// before sending so a large mutation is still exactly one request.
	contentType := "application/json"
	if len(body) > 1<<20 {
		var encoded bytes.Buffer
		form := multipart.NewWriter(&encoded)
		operations, err := form.CreateFormField("operations")
		if err != nil {
			return err
		}
		if _, err := operations.Write(body); err != nil {
			return err
		}
		if err := form.WriteField("map", "{}"); err != nil {
			return err
		}
		if err := form.Close(); err != nil {
			return err
		}
		body = encoded.Bytes()
		contentType = form.FormDataContentType()
	}

	endpoint := c.host + defaultPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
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

	// The client's fixed timeout is the default for callers that pass no deadline; a context deadline
	// (for example `functions run --timeout`) takes over, so long synchronous operations can wait.
	httpClient := c.httpClient
	if _, hasDeadline := ctx.Deadline(); hasDeadline && httpClient.Timeout > 0 {
		unbounded := *httpClient
		unbounded.Timeout = 0
		httpClient = &unbounded
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	limit := graphQLResponseLimit(operation)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return fmt.Errorf("%s: platform response exceeded %d MiB; fetch fewer items per request", operation, limit>>20)
	}
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// gqlgen answers a query the schema rejects with 422 (or 400); keep
		// it a GraphQL validation error so manifest refresh and older-server
		// fallbacks still apply.
		if (resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusBadRequest) && json.Unmarshal(raw, &envelope) == nil && len(envelope.Errors) > 0 && envelope.Errors[0].Extensions.Code == "GRAPHQL_VALIDATION_FAILED" {
			return GraphQLError{Message: envelope.Errors[0].Message, Code: envelope.Errors[0].Extensions.Code}
		}
		return PlatformHTTPError{StatusCode: resp.StatusCode, Status: resp.Status, Body: strings.TrimSpace(string(raw))}
	}

	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("%s: decode platform response (HTTP %d, %d bytes): %w", operation, resp.StatusCode, len(raw), err)
	}
	if len(envelope.Errors) > 0 {
		first := envelope.Errors[0]
		return GraphQLError{Message: first.Message, Code: first.Extensions.Code}
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return fmt.Errorf("platform returned no data")
	}
	return json.Unmarshal(envelope.Data, target)
}

// PlatformHTTPError describes a non-successful hosted platform response.
type PlatformHTTPError struct {
	StatusCode int
	Status     string
	Body       string
}

func (e PlatformHTTPError) Error() string {
	return fmt.Sprintf("platform request failed: %s: %s", e.Status, e.Body)
}

func isUnauthorizedError(err error) bool {
	var httpErr PlatformHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusUnauthorized
	}
	var graphErr GraphQLError
	if errors.As(err, &graphErr) {
		code := strings.ToUpper(graphErr.Code)
		message := strings.ToLower(graphErr.Message)
		return code == "UNAUTHENTICATED" || code == "UNAUTHORIZED" || strings.Contains(message, "unauthorized") || strings.Contains(message, "authentication")
	}
	return false
}

// GraphQLError is a GraphQL response error from the hosted platform.
type GraphQLError struct {
	Message string
	Code    string
}

func (e GraphQLError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("platform GraphQL error: %s", e.Message)
	}
	return fmt.Sprintf("platform GraphQL error: %s: %s", e.Code, e.Message)
}

// IsGraphQLValidationError reports whether err is a GraphQL validation error.
func IsGraphQLValidationError(err error) bool {
	var graphErr GraphQLError
	return errors.As(err, &graphErr) && graphErr.Code == "GRAPHQL_VALIDATION_FAILED"
}
