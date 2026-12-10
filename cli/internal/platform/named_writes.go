// Copyright 2026 Clidey, Inc.
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"maps"
	"slices"
	"strings"
	"sync"
)

// NamedWrite connects a fixed MCP operation to the shared write implementation.
type NamedWrite struct {
	Key, Name, Kind, Description string
	Spec                         GenericWriteSpec
	Shape                        PayloadShape
	Existing                     bool
}

// NamedWrites returns the immutable, ordered catalog of remote-capable writes.
var NamedWrites = sync.OnceValue(func() []NamedWrite {
	existing := map[string]string{
		"create:dataset":                 "create_dataset",
		"action:promote_to_dataset:file": "promote_file_to_dataset",
		"action:add_record:ontology":     "add_ontology_record",
		"action:add_records:ontology":    "add_ontology_records",
		"action:update_record:ontology":  "update_ontology_record",
		"action:delete_record:ontology":  "delete_ontology_record",
		"create:ontology_fast_lookup":    "create_ontology_fast_lookup",
		"delete:ontology_fast_lookup":    "delete_ontology_fast_lookup",
	}
	var writes []NamedWrite
	for _, key := range slices.Sorted(maps.Keys(GenericWriteSpecs)) {
		spec := GenericWriteSpecs[key]
		if spec.Mode == GenericWriteModeFileUpload || spec.Mutation == "CreateOAuthSecret" {
			continue
		}
		name, found := existing[key]
		if !found {
			name = spec.Action + "_" + spec.Resource
		}
		shape := PayloadShapes[key]
		desc := shape.Description
		if desc == "" {
			desc = "Perform the " + strings.ReplaceAll(spec.Action, "_", " ") + " operation on the selected " + strings.ReplaceAll(spec.Resource, "_", " ") + "."
		}
		kind, _, _ := strings.Cut(key, ":")
		writes = append(writes, NamedWrite{Key: key, Name: "whodb_platform_" + name, Kind: kind, Description: desc, Spec: spec, Shape: shape, Existing: found})
	}
	return writes
})
