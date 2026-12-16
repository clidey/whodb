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

package log

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

const hidden = "[redacted]"

// Never format the underlying error text. Driver and provider errors can echo
// entire requests. Preserve a stable category or the concrete error type.
func errorLabel(err error) string {
	v := reflect.ValueOf(err)
	if !v.IsValid() || (v.Kind() == reflect.Pointer && v.IsNil()) {
		return "nil"
	}
	var timeout net.Error
	var state interface{ SQLState() string }
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, errors.ErrUnsupported):
		return "unsupported"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.As(err, &state):
		if code := state.SQLState(); sqlState.MatchString(code) {
			return "SQLSTATE " + code
		}
	}
	return fmt.Sprintf("%T", err)
}

// Stack returns source locations without argument values or absolute paths.
func Stack() string {
	var pcs [48]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	var out strings.Builder
	for {
		frame, more := frames.Next()
		fmt.Fprintf(&out, "%s %s:%d\n", frame.Function, filepath.Base(frame.File), frame.Line)
		if !more {
			return out.String()
		}
	}
}

func safeArgs(args []any) []any { return safeFormatArgs("", args) }

// Preserve caller-owned slices. A plain %T in a simple positional format
// already prints only the type. Never exempt indexed or reused arguments.
func safeFormatArgs(format string, args []any) []any {
	plainTypes := strings.Contains(format, "%T") && !strings.ContainsAny(format, "[*") &&
		!strings.Contains(format, "%%") && strings.Count(format, "%") == len(args)
	var out []any
	for i, arg := range args {
		if plainTypes {
			format = format[strings.IndexByte(format, '%')+1:]
			if strings.HasPrefix(format, "T") {
				continue
			}
		}
		var replacement string
		switch v := arg.(type) {
		case error:
			replacement = errorLabel(v)
		case time.Time, time.Duration:
			continue
		default:
			switch reflect.ValueOf(arg).Kind() {
			case reflect.Array, reflect.Slice, reflect.Map, reflect.Struct, reflect.Pointer:
				replacement = hidden
			default:
				continue
			}
		}
		if out == nil {
			out = append([]any(nil), args...)
		}
		out[i] = replacement
	}
	if out != nil {
		return out
	}
	return args
}

var (
	sqlState = regexp.MustCompile("^[0-9A-Z]{5}$")
	// Last line of defence for already formatted strings. Omit the entire
	// suffix because secrets and statements may contain whitespace or quotes.
	sensitiveText = regexp.MustCompile(`(?is)\b(?:[\w.-]*(?:password|passwd|secret|token|api[_-]?key|authorization|cookie|dsn|prompt|query|statement|body|email|connection[_-]?string)|pwd|raw[_-]?sql)["']?\s*[:=]|\bsql\s*=|^sql:|\bbearer\s+|[a-z][a-z0-9+.-]*://|\b(?:select\s+.+?\s+from|insert\s+into|delete\s+from|update\s+\S+\s+set)\b`)
	fieldSuffix   = regexp.MustCompile(`(?:password|passwd|secret|token|apikey|credential[s]?|authorization|cookie|dsn|connectionstring|prompt|query|statement|sql|body|email|headers?|payload|params|arguments|address|url|uri)$`)
	keyCleaner    = strings.NewReplacer("_", "", "-", "", ".", "", " ", "")
)

func safeText(s string) string {
	if strings.Contains(s, "@") {
		return hidden
	}
	if match := sensitiveText.FindStringIndex(s); match != nil {
		return s[:match[0]] + hidden
	}
	return s
}

func safeField(key string, value any) any {
	normalized := keyCleaner.Replace(strings.ToLower(key))
	switch normalized {
	case "host", "hostname", "database", "connid", "key", "pwd", "data", "args", "row", "rows", "values", "value", "result", "results", "checkclause", "clause", "cachekey", "remoteaddr", "username", "request", "response", "messages", "content", "input", "output", "raw", "details", "variables", "bindvars", "parameters", "requestbody", "chat", "completion":
		return hidden
	}
	if fieldSuffix.MatchString(normalized) {
		return hidden
	}
	if err, ok := value.(error); ok {
		return errorLabel(err)
	}
	if normalized == "error" || normalized == "err" || normalized == "errormessage" {
		return hidden
	}
	switch v := value.(type) {
	case string:
		if normalized == "path" {
			v, _, _ = strings.Cut(v, "?")
		}
		return safeText(v)
	case []string:
		// Only the diagnostic summaries have a known string-array schema.
		if key == "in_flight" || key == "heap_top" {
			out := make([]string, len(v))
			for i, line := range v {
				out[i] = safeText(line)
			}
			return out
		}
	case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, time.Time, time.Duration:
		return v
	}
	// Opaque objects can have custom String or JSON methods.
	return hidden
}

type privacyHook struct{}

func (*privacyHook) Levels() []logrus.Level { return logrus.AllLevels }
func (*privacyHook) Fire(entry *logrus.Entry) error {
	entry.Message = safeText(entry.Message)
	for key, value := range entry.Data {
		entry.Data[key] = safeField(key, value)
	}
	return nil
}
