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

package graph

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clidey/whodb/core/src/source"
)

// failingNDJSONExporter writes one line and then fails, the shape of an export
// that breaks after the first row.
type failingNDJSONExporter struct{}

func (failingNDJSONExporter) ExportRowsNDJSON(_ context.Context, _ source.ObjectRef, writer func(string) error, _ []map[string]any) error {
	if err := writer(`{"id":1}`); err != nil {
		return err
	}
	return errors.New("cannot encode NaN")
}

func TestNDJSONExportThatBreaksPartwayAbortsTheConnection(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/export", nil)
	req = req.WithContext(context.WithValue(req.Context(), http.ServerContextKey, &http.Server{}))
	recorder := httptest.NewRecorder()

	defer func() {
		recovered := recover()
		if recovered != http.ErrAbortHandler {
			t.Fatalf("a partial export ended with %v, want the connection aborted", recovered)
		}
	}()

	handleNDJSONExport(req, recorder, failingNDJSONExporter{}, source.ObjectRef{}, "orders", nil)
	t.Fatal("a partial export finished normally, so the client gets a complete-looking file")
}

func TestNDJSONExportThatFailsBeforeAnyRowReturnsAnError(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/export", nil)
	recorder := httptest.NewRecorder()

	exporter := ndjsonErrorExporter{err: errors.New("cannot connect")}
	handleNDJSONExport(req, recorder, exporter, source.ObjectRef{}, "orders", nil)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

type ndjsonErrorExporter struct{ err error }

func (e ndjsonErrorExporter) ExportRowsNDJSON(context.Context, source.ObjectRef, func(string) error, []map[string]any) error {
	return e.err
}
