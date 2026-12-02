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
package mongodb

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/clidey/whodb/core/src/engine"
)

func TestFormatBSONValueUnwrapsByTypeOnly(t *testing.T) {
	objectID, err := bson.ObjectIDFromHex("65a0f0f0f0f0f0f0f0f0f0f0")
	if err != nil {
		t.Fatalf("failed to build ObjectID: %v", err)
	}
	when := bson.NewDateTimeFromTime(time.Date(2024, 1, 5, 13, 14, 15, 123000000, time.UTC))

	cases := []struct {
		name  string
		value any
		want  string
		kind  engine.CellKind
	}{
		{"string", "=1+1", "=1+1", engine.CellText},
		{"negative number", int32(-5), "-5", engine.CellNumber},
		{"double", 2.5, "2.5", engine.CellFloat},
		{"object id", objectID, "65a0f0f0f0f0f0f0f0f0f0f0", engine.CellOther},
		{"date", when, "2024-01-05T13:14:15.123Z", engine.CellOther},
		// A stored sub-document shaped like an ObjectID stays JSON, so its
		// text can never reach a cell bare.
		{"lookalike document", bson.D{{Key: "$oid", Value: "=cmd()"}}, `{"$oid":"=cmd()"}`, engine.CellOther},
		{"null", nil, "", engine.CellOther},
	}
	for _, tc := range cases {
		got, kind := formatBSONValue(tc.value)
		if got != tc.want || kind != tc.kind {
			t.Errorf("%s: formatBSONValue = %q kind %v, want %q kind %v", tc.name, got, kind, tc.want, tc.kind)
		}
	}
}
