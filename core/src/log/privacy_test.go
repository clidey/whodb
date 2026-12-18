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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
)

type testDriverError struct{ state string }

func (e testDriverError) Error() string    { return "private-marker" }
func (e testDriverError) SQLState() string { return e.state }

func TestPrivateDiagnostics(t *testing.T) {
	buf := new(bytes.Buffer)
	oldOut, oldFormat, oldLevel := logger.Out, logger.Formatter, logger.GetLevel()
	t.Cleanup(func() { logger.SetOutput(oldOut); logger.SetFormatter(oldFormat); logger.SetLevel(oldLevel) })
	logger.SetOutput(buf)
	logger.SetLevel(logrus.DebugLevel)
	for _, formatter := range []logrus.Formatter{&logrus.JSONFormatter{}, &logrus.TextFormatter{DisableColors: true}} {
		buf.Reset()
		logger.SetFormatter(formatter)
		raw := errors.New("private-marker")
		args := []any{raw}
		Debugf("operation failed: %v", args...)
		if got, _ := args[0].(error); !errors.Is(got, raw) {
			t.Fatal("mutated arguments")
		}
		WithField("org_id", "org-1").Warnf("fetch failed: %v", raw)
		WithError(fmt.Errorf("private-marker: %w", errors.ErrUnsupported)).Error("unsupported operation")
		WithFields(Fields{
			"db.password": "private-marker", "refreshToken": "private-marker", "x-api-key": "private-marker",
			"prompt": "private-marker", "query": "private-marker", "sql": "private-marker", "email": "private-marker",
			"payload": map[string]string{"example": "private-marker"}, "other": []byte("private-marker"),
			"response_body": "private-marker", "connectionString": "private-marker",
			"user": "private-marker@example.invalid", "error": raw, "query_bytes": 17,
		}).Debug("recorded")
		for _, msg := range []string{
			"password=private-marker with spaces", "Authorization: Bearer private-marker",
			"dsn=private-marker", "postgres://private-marker:example@host/db",
			"https://example.invalid/private-marker", "prompt: private-marker",
			"SELECT private-marker FROM customers", "query=private-marker", "secret=private-marker",
			"private-marker@example.invalid", `{"api_key":"private-marker"}`,
		} {
			Debug(msg)
		}
		WithError(testDriverError{"23505"}).Error("insert failed")
		WithError(testDriverError{"private-marker"}).Error("invalid state")
		Infof("upstream: %v", fmt.Errorf("private-marker: %w", context.DeadlineExceeded))
		got := buf.String()
		if strings.Contains(got, "private-marker") {
			t.Fatalf("sensitive output in %T: %s", formatter, got)
		}
		for _, want := range []string{"debug", "operation failed", "org-1", "query_bytes", "17", "SQLSTATE 23505", "deadline_exceeded", "unsupported operation"} {
			if !strings.Contains(got, want) {
				t.Fatalf("lost %q in %T", want, formatter)
			}
		}
	}
}

func TestMonitoringFieldsSurvive(t *testing.T) {
	var out bytes.Buffer
	l := logrus.New()
	l.AddHook(&privacyHook{})
	l.SetFormatter(&logrus.JSONFormatter{})
	l.SetOutput(&out)
	fields := logrus.Fields{"event": "account_deletion_worker", "running": true, "overdue": 4, "attention": 2, "failures": 1}
	l.WithFields(fields).Info("account deletion queue")
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["event"] != "account_deletion_worker" || got["running"] != true || got["overdue"] != float64(4) || got["attention"] != float64(2) || got["failures"] != float64(1) {
		t.Fatal(got)
	}
	out.Reset()
	l.WithFields(logrus.Fields{"event": "memory_pressure", "heap_top": []string{"file.go:21"}, "in_flight": []string{"backup age=10s"}}).Warn("memory pressure")
	if !strings.Contains(out.String(), "memory_pressure") || !strings.Contains(out.String(), "file.go:21") || !strings.Contains(out.String(), "backup age=10s") {
		t.Fatal(out.String())
	}
}

func TestAccessLogPrivacy(t *testing.T) {
	old := accessLogger
	t.Cleanup(func() { accessLogger = old })
	var out bytes.Buffer
	accessLogger = logrus.New()
	accessLogger.AddHook(&privacyHook{})
	accessLogger.SetOutput(&out)
	LogAccess("GET", "/health?key=private-marker", 200, time.Millisecond, "example.invalid", "192.0.2.1:100")
	got := out.String()
	if strings.Contains(got, "private-marker") || strings.Contains(got, "192.0.2.1") || !strings.Contains(got, "/health") || !strings.Contains(got, "200") {
		t.Fatal(got)
	}
}

func TestSafeDiagnosticsKeepTypeAndFrames(t *testing.T) {
	raw := errors.New("private-marker")
	for _, format := range []string{"failed (%T)", "failed for %s (%T)"} {
		args := []any{raw}
		if strings.Contains(format, "%s") {
			args = []any{"operation", raw}
		}
		if got := fmt.Sprintf(format, safeFormatArgs(format, args)...); !strings.Contains(got, "*errors.errorString") {
			t.Fatal(got)
		}
	}
	for _, format := range []string{"%[1]T %[1]v", "%%T %v"} {
		if got := fmt.Sprintf(format, safeFormatArgs(format, []any{raw})...); strings.Contains(got, "private-marker") {
			t.Fatal(got)
		}
	}
	if stack := safeText(Stack()); !strings.Contains(stack, "privacy_test.go:") || strings.Contains(stack, "/Users/") {
		t.Fatal(stack)
	}
}

func TestUnsupportedFailureKeepsDebugLevelAndContext(t *testing.T) {
	var buf bytes.Buffer
	l := logrus.New()
	l.SetOutput(&buf)
	l.SetLevel(logrus.DebugLevel)
	l.SetFormatter(&logrus.JSONFormatter{})
	l.AddHook(&privacyHook{})
	e := ConditionalEntry{Entry: l.WithError(fmt.Errorf("private-marker: %w", errors.ErrUnsupported))}
	e.Errorf("operation %s unavailable", "metadata")
	var event map[string]any
	if err := json.Unmarshal(buf.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event["level"] != "debug" || event["msg"] != "operation metadata unavailable" || event["error"] != "unsupported" {
		t.Fatal(event)
	}
}
