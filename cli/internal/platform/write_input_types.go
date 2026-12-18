// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:generate go test -run ^TestNamedWriteInputTypes$ -update-write-inputs

//go:embed write_input_types.json
var writeInputData []byte

// WriteInputTypes describes operation arguments and the input objects and enums they reference.
type WriteInputTypes struct {
	Fields  map[string]map[string]string
	Objects map[string]map[string]string
	Enums   map[string][]string
}

// WriteInputs returns the immutable input types generated from the public platform schema.
var WriteInputs = sync.OnceValue(func() WriteInputTypes {
	var types WriteInputTypes
	if err := json.Unmarshal(writeInputData, &types); err != nil {
		panic(err)
	}
	return types
})
