package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

//go:embed schema.json
var schemaJSON string

// GetSchemaJSON returns the JSON Schema for Dirvana configuration
func GetSchemaJSON() string {
	return schemaJSON
}

// compiledSchema compiles the embedded schema once
var compiledSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(schemaJSON))
	if err != nil {
		return nil, fmt.Errorf("failed to parse embedded schema: %w", err)
	}

	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("dirvana.schema.json", doc); err != nil {
		return nil, fmt.Errorf("failed to load embedded schema: %w", err)
	}
	return compiler.Compile("dirvana.schema.json")
})

// ValidateWithSchema validates a config file against the JSON Schema
func ValidateWithSchema(path string, content []byte) (*ValidationResult, error) {
	result := &ValidationResult{
		Valid:  true,
		Errors: []ValidationError{},
	}

	// Parse with the same parser Load uses, into a generic map, so the
	// schema sees the document as written, not a round-trip through typed
	// config structs.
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

	// Round-trip through JSON so YAML/TOML values (e.g. int vs float64)
	// take the shapes the validator expects
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to normalize document: %w", err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("failed to normalize document: %w", err)
	}

	if err := schema.Validate(instance); err != nil {
		var verr *jsonschema.ValidationError
		if !errors.As(err, &verr) {
			return nil, fmt.Errorf("schema validation error: %w", err)
		}
		result.Valid = false
		appendValidationErrors(verr, result)
	}

	return result, nil
}

// errorPrinter renders schema validation messages
var errorPrinter = message.NewPrinter(language.English)

// appendValidationErrors flattens the validation error tree into
// ValidationErrors, keeping only the leaf causes (the actual violations)
func appendValidationErrors(verr *jsonschema.ValidationError, result *ValidationResult) {
	if len(verr.Causes) == 0 {
		field := "/" + strings.Join(verr.InstanceLocation, "/")
		result.Errors = append(result.Errors, ValidationError{
			Field:   field,
			Message: fmt.Sprintf("%s: %s", field, verr.ErrorKind.LocalizedString(errorPrinter)),
		})
		return
	}
	for _, cause := range verr.Causes {
		appendValidationErrors(cause, result)
	}
}
