package config

import _ "embed"

//go:embed schema.json
var schemaJSON string

// GetSchemaJSON returns the JSON Schema for Dirvana configuration files, which
// editors use. dirvana itself applies the rules of decode.go.
func GetSchemaJSON() string {
	return schemaJSON
}
