//go:build ignore

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/invopop/jsonschema"
)

// SchemaConfig represents the root configuration for schema generation
type SchemaConfig struct {
	Aliases      map[string]AliasValue `json:"aliases,omitempty" jsonschema:"description=Shell aliases - shortcuts for common commands"`
	Functions    map[string]string     `json:"functions,omitempty" jsonschema:"description=Shell functions - reusable command sequences"`
	Env          map[string]EnvValue   `json:"env,omitempty" jsonschema:"description=Environment variables (static or dynamic via shell commands)"`
	LocalOnly    bool                  `json:"local_only,omitempty" jsonschema:"description=If true only use this directory's config (don't merge with parent configs),default=false"`
	IgnoreGlobal bool                  `json:"ignore_global,omitempty" jsonschema:"description=If true ignore global config (start fresh from this directory),default=false"`
}

// AliasValue represents either a simple string command or a complex alias config
type AliasValue struct {
	Simple  string       `json:"-"`
	Complex *AliasConfig `json:"-"`
}

// AliasConfig represents an advanced alias with completion and conditions
type AliasConfig struct {
	Command    string           `json:"command" jsonschema:"required,minLength=1,description=Command to execute"`
	Completion *CompletionValue `json:"completion,omitempty" jsonschema:"description=Completion configuration (optional)"`
	When       *Condition       `json:"when,omitempty" jsonschema:"description=Conditions that must be met for the alias to execute"`
	Else       string           `json:"else,omitempty" jsonschema:"description=Fallback command to execute if conditions are not met"`
}

// CompletionValue can be string (inherit) or bool (disable)
type CompletionValue struct {
	Inherit string `json:"-"`
	Disable bool   `json:"-"`
}

// Condition represents conditions for alias execution
type Condition struct {
	File    string      `json:"file,omitempty" jsonschema:"minLength=1,description=Path to file that must exist (supports env var expansion like $VAR)"`
	Var     string      `json:"var,omitempty" jsonschema:"minLength=1,description=Environment variable that must be set and non-empty"`
	Dir     string      `json:"dir,omitempty" jsonschema:"minLength=1,description=Path to directory that must exist (supports env var expansion)"`
	Command string      `json:"command,omitempty" jsonschema:"minLength=1,description=Command that must exist in PATH"`
	All     []Condition `json:"all,omitempty" jsonschema:"minItems=1,description=All conditions must be true (AND logic)"`
	Any     []Condition `json:"any,omitempty" jsonschema:"minItems=1,description=At least one condition must be true (OR logic)"`
}

// EnvValue represents either a static string or dynamic shell command
type EnvValue struct {
	Static  string     `json:"-"`
	Dynamic *EnvConfig `json:"-"`
}

// EnvConfig for dynamic environment variables
type EnvConfig struct {
	Sh    string `json:"sh,omitempty" jsonschema:"minLength=1,description=Shell command to execute (output becomes env var value)"`
	Value string `json:"value,omitempty"`
	// Entries of a list such as PATH
	Prepend []string `json:"prepend,omitempty" jsonschema:"minItems=1,description=Entries to put in front of the variable such as PATH; relative ones start from the directory of this file"`
}

// envScalarSchemas describes a static env value: a string, or an unquoted
// number or boolean that Load turns into its string form. A YAML file keeps
// it as written; TOML and JSON decimals (1.20 parses as 1.2) are reported by
// 'dirvana validate', which knows the format.
func envScalarSchemas(description string) []*jsonschema.Schema {
	return []*jsonschema.Schema{
		{Type: "string", Description: description},
		{Type: "number", Description: description},
		{Type: "boolean", Description: description},
	}
}

// JSONSchemaExtend lets value take the same scalars as a plain env value
func (EnvConfig) JSONSchemaExtend(s *jsonschema.Schema) {
	s.Properties.Set("value", &jsonschema.Schema{
		OneOf: envScalarSchemas("Alternative: static value (use the value directly instead)"),
	})
}

func uint64Ptr(v uint64) *uint64 {
	return &v
}

// JSONSchema implements custom schema generation for AliasValue
func (AliasValue) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		OneOf: []*jsonschema.Schema{
			{
				Type:        "string",
				MinLength:   uint64Ptr(1),
				Description: "Simple alias: command to execute (auto-detects completion)",
			},
			{
				Ref: "#/$defs/AliasConfig",
			},
		},
	}
}

// JSONSchema implements custom schema generation for CompletionValue
func (CompletionValue) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		OneOf: []*jsonschema.Schema{
			{
				Type:        "string",
				MinLength:   uint64Ptr(1),
				Description: "Inherit completion from another command (e.g., 'git')",
			},
			{
				Type:        "boolean",
				Description: "Set to false to disable completion",
			},
		},
	}
}

// JSONSchema implements custom schema generation for EnvValue
func (EnvValue) JSONSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		OneOf: append(
			envScalarSchemas("Static environment variable value"),
			&jsonschema.Schema{Ref: "#/$defs/EnvConfig"},
		),
	}
}

func main() {
	r := &jsonschema.Reflector{
		DoNotReference:             false,
		ExpandedStruct:             false,
		AllowAdditionalProperties:  true,
		RequiredFromJSONSchemaTags: true,
	}

	schema := r.Reflect(&SchemaConfig{})

	// Add missing definitions that are referenced via $ref
	// Extract just the type definition from each reflected schema
	aliasConfigSchema := r.ReflectFromType(reflect.TypeOf(AliasConfig{}))
	conditionSchema := r.ReflectFromType(reflect.TypeOf(Condition{}))
	envConfigSchema := r.ReflectFromType(reflect.TypeOf(EnvConfig{}))

	// Get the actual definition from each schema's $defs
	if def, ok := aliasConfigSchema.Definitions["AliasConfig"]; ok {
		schema.Definitions["AliasConfig"] = def
		// Also add nested defs (CompletionValue, Condition)
		for k, v := range aliasConfigSchema.Definitions {
			if k != "AliasConfig" {
				schema.Definitions[k] = v
			}
		}
	}
	if def, ok := conditionSchema.Definitions["Condition"]; ok {
		// An unknown condition would leave a weaker guard than the one meant
		def.AdditionalProperties = jsonschema.FalseSchema
		schema.Definitions["Condition"] = def
	}
	if def, ok := envConfigSchema.Definitions["EnvConfig"]; ok {
		schema.Definitions["EnvConfig"] = def
	}

	// Customize SchemaConfig to use patternProperties for aliases, functions, and env
	if schemaConfig, ok := schema.Definitions["SchemaConfig"]; ok {
		notReserved := &jsonschema.Schema{Not: &jsonschema.Schema{Pattern: config.ReservedPattern}}

		// Convert aliases from additionalProperties to patternProperties
		if aliases, ok := schemaConfig.Properties.Get("aliases"); ok {
			aliases.PatternProperties = map[string]*jsonschema.Schema{
				config.NamePattern: aliases.AdditionalProperties,
			}
			aliases.AdditionalProperties = jsonschema.FalseSchema
			aliases.PropertyNames = notReserved
		}

		// Convert functions from additionalProperties to patternProperties
		if functions, ok := schemaConfig.Properties.Get("functions"); ok {
			functions.PatternProperties = map[string]*jsonschema.Schema{
				config.NamePattern: functions.AdditionalProperties,
			}
			functions.AdditionalProperties = jsonschema.FalseSchema
			functions.PropertyNames = notReserved
		}

		// Convert env from additionalProperties to patternProperties
		if env, ok := schemaConfig.Properties.Get("env"); ok {
			env.PatternProperties = map[string]*jsonschema.Schema{
				config.EnvNamePattern: env.AdditionalProperties,
			}
			env.AdditionalProperties = jsonschema.FalseSchema
			env.PropertyNames = notReserved
		}
	}

	// Use draft-07 for IDE compatibility
	schema.Version = "http://json-schema.org/draft-07/schema#"
	schema.ID = "https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/schema/dirvana.schema.json"
	schema.Title = "Dirvana Configuration"
	schema.Description = "Configuration file for Dirvana - Reach directory nirvana"

	// Generate JSON
	data, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error marshaling schema: %v\n", err)
		os.Exit(1)
	}

	// Write to file
	outputPath := "schema.json"
	if len(os.Args) > 1 {
		outputPath = os.Args[1]
	}

	if err := os.WriteFile(outputPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing schema: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Schema generated: %s\n", outputPath)
}
