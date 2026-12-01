package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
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

// approvalItems lists what the stored action will execute. The caller holds
// the state lock.
func (s *PlatformState) approvalItems(action *PendingPlatformAction) []PlatformApprovalItem {
	switch {
	case action.Mutation != "":
		// Fields inside input keep their prefix, so one can never stand in for a
		// top-level variable of the same name.
		values := map[string]any{}
		for key, value := range action.Variables {
			if input, ok := value.(map[string]any); ok && key == "input" {
				for inputKey, inputValue := range input {
					values["input."+inputKey] = inputValue
				}
				continue
			}
			values[key] = value
		}
		return approvalFields(action.Mutation, action.Mutation, values, false)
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
				values := map[string]any{}
				maps.Copy(values, step.Payload)
				// Parenthesised so it cannot collide with a payload field.
				if step.TargetID != "" {
					values["(target)"] = step.TargetID
				}
				if step.TargetFromStep != "" {
					values["(target)"] = "result of step " + step.TargetFromStep
				}
				items = append(items, approvalFields(label, step.Resource, values, false)...)
			}
		}
		return items
	case action.BundlePlan != nil:
		var items []PlatformApprovalItem
		for _, planned := range action.BundlePlan.Actions {
			label := fmt.Sprintf("%s %s %q", planned.Action, planned.Resource, planned.Name)
			values := map[string]any{}
			maps.Copy(values, planned.Payload)
			if planned.TargetID != "" {
				values["(target)"] = planned.TargetID
			}
			items = append(items, approvalFields(label, planned.Resource, values, false)...)
		}
		return items
	}
	switch action.Operation {
	case "create_source":
		return approvalFields("CreateSource", "source", approvalStructValues(action.CreateInput), true)
	case "update_source":
		return approvalFields("UpdateSource", "source", approvalStructValues(action.UpdateInput), true)
	case "delete_source":
		return approvalFields("DeleteSource", "source", map[string]any{"id": action.SourceID, "name": action.SourceName}, false)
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

// approvalFields renders one call's values in key order. A call with no values
// still yields one item so the step is visible.
func approvalFields(step, resource string, values map[string]any, skipEmpty bool) []PlatformApprovalItem {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]PlatformApprovalItem, 0, len(keys))
	for _, key := range keys {
		value := values[key]
		if skipEmpty && approvalValueEmpty(value) {
			continue
		}
		items = append(items, PlatformApprovalItem{Step: visibleApprovalText(step), Field: visibleApprovalText(key), Value: approvalValue(resource, key, value)})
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
		return visibleApprovalText(approvalURLPassword.ReplaceAllString(text, "$1[hidden]@"))
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return visibleApprovalText(fmt.Sprint(value))
	}
	return visibleApprovalText(approvalURLPassword.ReplaceAllString(strings.TrimSuffix(out.String(), "\n"), "$1[hidden]@"))
}

// approvalURLPassword matches the password of a URL such as
// postgres://user:password@host, whatever field carries it.
var approvalURLPassword = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^\s/:@"]*:)[^\s/@"]+@`)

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
