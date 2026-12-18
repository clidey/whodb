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
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2"
)

func TestEdgeScheduleSendsOfflineOnlyWhenAsked(t *testing.T) {
	plain := platformMutationSpecs["CreateEdgeSchedule"]
	for _, variables := range []map[string]any{
		{"intervalSeconds": 60},
		{"intervalSeconds": 60, "offline": false},
	} {
		spec, sent := edgeScheduleRequest(plain, variables)
		if strings.Contains(spec.Query, "offline") {
			t.Fatalf("a schedule without the option names it: %s", spec.Query)
		}
		if _, ok := sent["offline"]; ok || sent["intervalSeconds"] != 60 {
			t.Fatalf("wrong variables: %#v", sent)
		}
	}
	spec, sent := edgeScheduleRequest(plain, map[string]any{"intervalSeconds": 60, "offline": true})
	if !strings.Contains(spec.Query, "offline: $offline") || sent["offline"] != true {
		t.Fatalf("the option was not sent: %s %#v", spec.Query, sent)
	}
}

func TestEdgeScheduleDocumentsMatchPlatformSchema(t *testing.T) {
	schema := loadPlatformSchema(t)
	for _, spec := range []platformMutationSpec{platformMutationSpecs["CreateEdgeSchedule"], edgeOfflineScheduleMutation} {
		if _, err := gqlparser.LoadQuery(schema, spec.Query); err != nil {
			t.Fatalf("schedule mutation no longer matches the platform schema: %v", err)
		}
	}
}
