package config

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/kaptinlin/jsonschema"
)

//go:embed schema.json
var schemaJSON string

// GetSchemaJSON returns the JSON Schema for Dirvana configuration
func GetSchemaJSON() string {
	return schemaJSON
}

// compiledSchema compiles the embedded schema once
var compiledSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return jsonschema.NewCompiler().Compile([]byte(schemaJSON))
})

// ValidateWithSchema validates a config file against the JSON Schema
func ValidateWithSchema(path string, content []byte) (*ValidationResult, error) {
	result := &ValidationResult{Valid: true, Errors: []ValidationError{}}

	parser, format, err := parserFor(path)
	if err != nil {
		return nil, err
	}
	data, err := parser.Unmarshal(content)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, ValidationError{
			Field:   "syntax",
			Message: fmt.Sprintf("Invalid %s syntax: %v", format, err),
		})
		return result, nil
	}

	schema, err := compiledSchema()
	if err != nil {
		return nil, fmt.Errorf("schema validation error: %w", err)
	}

	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to normalize document: %w", err)
	}
	var instance any
	if err := json.Unmarshal(raw, &instance); err != nil {
		return nil, fmt.Errorf("failed to normalize document: %w", err)
	}

	if r := schema.Validate(instance); !r.IsValid() {
		result.Valid = false
		appendValidationErrors(r, "", instance, result)
	}
	return result, nil
}

// appendValidationErrors flattens the evaluation tree into ValidationErrors.
// Each level holds its location relative to its parent, and value is the
// part of the document at that level.
//
// A keyword whose failing details are reported below only summarises them
// ("Value does not match the oneOf schema") and is left out. And a branch
// about a property the document does not have is skipped: the library
// evaluates a missing required property as null, which would add a
// "Value is null" next to the "Required property is missing" kept here.
func appendValidationErrors(r *jsonschema.EvaluationResult, at string, value any, result *ValidationResult) {
	at += r.InstanceLocation
	summarised := map[string]bool{}
	for _, d := range r.Details {
		if d.IsValid() {
			continue
		}
		// The keyword summarises this detail even when it is skipped below
		keyword := detailKeyword(d.EvaluationPath)
		summarised[keyword] = true
		if strings.HasSuffix(keyword, "Properties") {
			// patternProperties and additionalProperties report under
			// "properties"
			summarised["properties"] = true
		}
		child, present := childValue(value, d.InstanceLocation)
		if !present {
			continue
		}
		appendValidationErrors(d, at, child, result)
	}

	field := at
	if field == "" {
		field = "/"
	}
	keywords := make([]string, 0, len(r.Errors))
	for k := range r.Errors {
		if !summarised[k] {
			keywords = append(keywords, k)
		}
	}
	sort.Strings(keywords)
	for _, k := range keywords {
		result.Errors = append(result.Errors, ValidationError{
			Field:   field,
			Message: fmt.Sprintf("%s: %s", field, r.Errors[k].Error()),
		})
	}
}

// detailKeyword names the keyword a detail was evaluated under: the first
// segment of its evaluation path ("/oneOf/1" -> "oneOf"), "$ref" for the
// referenced schema, which has no segment of its own
func detailKeyword(evaluationPath string) string {
	segment, _, _ := strings.Cut(strings.TrimPrefix(evaluationPath, "/"), "/")
	if segment == "" {
		return "$ref"
	}
	return segment
}

// childValue follows one location step ("/name", or "" for the same value)
// into value, reporting whether the document has it
func childValue(value any, location string) (any, bool) {
	if location == "" {
		return value, true
	}
	name := strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(location, "/"), "~1", "/"), "~0", "~")
	switch v := value.(type) {
	case map[string]any:
		child, ok := v[name]
		return child, ok
	case []any:
		i, err := strconv.Atoi(name)
		if err != nil || i < 0 || i >= len(v) {
			return nil, false
		}
		return v[i], true
	}
	return nil, false
}
