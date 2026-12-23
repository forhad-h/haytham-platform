// Package spec embeds the versioned document formats Ibn al-Haytham reads and writes.
package spec

import _ "embed"

// ScenarioV1 is the JSON Schema of scenario format v1 (apiVersion haytham.dev/v1).
//
//go:embed scenario.v1.schema.json
var ScenarioV1 []byte

// AtomicsV1 is the embedded Atomic Red Team-style technique catalogue (Plan 16).
//
//go:embed atomics.v1.json
var AtomicsV1 []byte

// PlaybooksV1 is the embedded attack-playbook catalogue (Plan 17).
//
//go:embed playbooks.v1.json
var PlaybooksV1 []byte
