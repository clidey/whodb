package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode"
)

// PlatformApprovalItem is one value a pending write will send to the platform.
// The hosted approval page lists them, so the user approves the request that
// will run and not a summary worded by the assistant.
type PlatformApprovalItem struct {
	// Step names the call the value belongs to: a mutation, a workflow step or
	// a bundle action.
	Step  string
	Field string
	Value string
}

// approvalEntry is one named value of a call. Entries are a list, not a map:
// two values that end up with the same label are both shown, so one can never
// replace the other on the approval page.
type approvalEntry struct {
	key   string
	value any
}

// approvalEntries lists a map's values in key order under an optional prefix.
func approvalEntries(prefix string, values map[string]any) []approvalEntry {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]approvalEntry, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, approvalEntry{key: prefix + key, value: values[key]})
	}
	return entries
}

// approvalItems lists what the stored action will execute. The caller holds
// the state lock.
func (s *PlatformState) approvalItems(action *PendingPlatformAction) []PlatformApprovalItem {
	switch {
	case action.Mutation != "":
		var entries []approvalEntry
		for _, entry := range approvalEntries("", action.Variables) {
			if input, ok := entry.value.(map[string]any); ok && entry.key == "input" {
				entries = append(entries, approvalEntries("input.", input)...)
				continue
			}
			entries = append(entries, entry)
		}
		return approvalFields(action.Mutation, action.Mutation, entries, false)
	case action.WorkflowPlanID != "":
		var items []PlatformApprovalItem
		for _, plan := range s.Workflows {
			if plan.ID != action.WorkflowPlanID || plan.AccountID != action.AccountID {
				continue
			}
			for index, step := range plan.Steps {
				if step.Status == "completed" {
					continue
				}
				operation := step.Operation
				if operation == "action" {
					operation = step.Action
				}
				label := fmt.Sprintf("%d. %s %s", index+1, operation, step.Resource)
				var entries []approvalEntry
				if step.TargetID != "" {
					entries = append(entries, approvalEntry{key: "(target)", value: step.TargetID})
				}
				if step.TargetFromStep != "" {
					entries = append(entries, approvalEntry{key: "(target)", value: "result of step " + step.TargetFromStep})
				}
				entries = append(entries, approvalEntries("", step.Payload)...)
				items = append(items, approvalFields(label, step.Resource, entries, false)...)
			}
		}
		return items
	case action.BundlePlan != nil:
		var items []PlatformApprovalItem
		for _, planned := range action.BundlePlan.Actions {
			label := fmt.Sprintf("%s %s %q", planned.Action, planned.Resource, planned.Name)
			var entries []approvalEntry
			if planned.TargetID != "" {
				entries = append(entries, approvalEntry{key: "(target)", value: planned.TargetID})
			}
			entries = append(entries, approvalEntries("", planned.Payload)...)
			items = append(items, approvalFields(label, planned.Resource, entries, false)...)
		}
		return items
	}
	switch action.Operation {
	case "create_source":
		return approvalFields("CreateSource", "source", approvalEntries("", approvalStructValues(action.CreateInput)), true)
	case "test_source":
		return approvalFields("TestSourceConnection", "source", approvalEntries("", approvalStructValues(action.CreateInput)), true)
	case "update_source":
		return approvalFields("UpdateSource", "source", approvalEntries("", approvalStructValues(action.UpdateInput)), true)
	case "delete_source":
		return approvalFields("DeleteSource", "source", []approvalEntry{{key: "id", value: action.SourceID}, {key: "name", value: action.SourceName}}, false)
	}
	return nil
}

func approvalStructValues(input any) map[string]any {
	values := map[string]any{}
	data, err := json.Marshal(input)
	if err == nil {
		_ = json.Unmarshal(data, &values)
	}
	return values
}

// approvalFields renders one call's values in the given order. A call with no
// values still yields one item so the step is visible.
func approvalFields(step, resource string, entries []approvalEntry, skipEmpty bool) []PlatformApprovalItem {
	items := make([]PlatformApprovalItem, 0, len(entries))
	for _, entry := range entries {
		if skipEmpty && approvalValueEmpty(entry.value) {
			continue
		}
		items = append(items, PlatformApprovalItem{Step: visibleApprovalText(step), Field: visibleApprovalText(entry.key), Value: approvalValue(resource, entry.key, entry.value)})
	}
	if len(items) == 0 {
		items = append(items, PlatformApprovalItem{Step: visibleApprovalText(step)})
	}
	return items
}

func approvalValueEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case map[string]any:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	}
	return false
}

func approvalValue(resource, key string, value any) string {
	value = hideApprovalCredentials(resource, key, value)
	if text, ok := value.(string); ok {
		return visibleApprovalText(text)
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return visibleApprovalText(fmt.Sprint(value))
	}
	return visibleApprovalText(strings.TrimSuffix(out.String(), "\n"))
}

// hideURLPassword masks the password of a value that is, as a whole, a URL
// such as postgres://user:password@host. Text that merely contains a URL (code,
// queries, prose) is left as it is, so nothing in it can be masked from view.
func hideURLPassword(text string) string {
	if strings.ContainsAny(text, " \t\r\n") {
		return text
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User == nil {
		return text
	}
	password, ok := parsed.User.Password()
	if !ok || password == "" {
		return text
	}
	parsed.User = url.UserPassword(parsed.User.Username(), fmt.Sprintf("hidden-%d-characters", len([]rune(password))))
	return parsed.String()
}

var approvalKeySeparators = strings.NewReplacer(" ", "", "_", "", "-", "", ".", "")

// hideApprovalCredentials replaces credential values, at any depth, with a
// marker that still shows a value is being sent. Everything else stays
// readable: unlike the assistant-facing preview, this text is shown only to
// the signed-in user who must judge the write.
func hideApprovalCredentials(resource, key string, value any) any {
	if approvalCredentialKey(resource, key) {
		if text, ok := value.(string); ok {
			if text == "" {
				return ""
			}
			return fmt.Sprintf("[hidden, %d characters]", len([]rune(text)))
		}
		if value == nil {
			return nil
		}
		return "[hidden]"
	}
	switch typed := value.(type) {
	case map[string]any:
		hidden := make(map[string]any, len(typed))
		for childKey, child := range typed {
			hidden[childKey] = hideApprovalCredentials(resource, childKey, child)
		}
		return hidden
	case []any:
		hidden := make([]any, len(typed))
		for index, child := range typed {
			hidden[index] = hideApprovalCredentials(resource, "", child)
		}
		return hidden
	case string:
		return hideURLPassword(typed)
	}
	return value
}

func approvalCredentialKey(resource, key string) bool {
	// Names arrive in several spellings ("apiKey", "api_key", "SSL Client Key
	// Content"), so compare without case or separators. A bare "key" is not a
	// marker: record and primary keys are what the user needs to see.
	key = approvalKeySeparators.Replace(strings.ToLower(strings.TrimPrefix(key, "input.")))
	for _, marker := range []string{"password", "passwd", "passphrase", "secret", "token", "credential", "privatekey", "apikey", "accesskey", "clientkey", "keycontent", "signingkey", "encryptionkey", "authorization", "connectionstring", "dsn"} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return key == "value" && strings.Contains(strings.ToLower(resource), "secret")
}

// visibleApprovalText escapes control and invisible formatting characters, so
// text cannot be reordered or hidden on the approval page.
func visibleApprovalText(text string) string {
	var out strings.Builder
	for _, char := range text {
		if char == '\n' || char == '\t' || (!unicode.IsControl(char) && !unicode.Is(unicode.Cf, char)) {
			out.WriteRune(char)
			continue
		}
		fmt.Fprintf(&out, "\\u%04X", char)
	}
	return out.String()
}
