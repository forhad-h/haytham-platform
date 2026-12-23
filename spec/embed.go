// Package spec embeds the versioned document formats Ibn al-Haytham reads and writes.
package spec

import _ "embed"

// ScenarioV1 is the JSON Schema of scenario format v1 (apiVersion haytham.dev/v1).
//
//go:embed scenario.v1.schema.json
var ScenarioV1 []byte
