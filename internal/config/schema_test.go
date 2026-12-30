package config

import (
	"encoding/json"
	"testing"

	"github.com/kaptinlin/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetSchemaJSON(t *testing.T) {
	schema := GetSchemaJSON()
	assert.Contains(t, schema, "draft-07")
	assert.Contains(t, schema, "Dirvana Configuration")
}

// TestSchema_AgreesWithTheDecoder holds the schema editors use to the rules
// dirvana applies: a file one accepts and the other refuses sends the user
// after a mistake that is not there, or hides one.
func TestSchema_AgreesWithTheDecoder(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile([]byte(GetSchemaJSON()))
	require.NoError(t, err)

	tests := []struct {
		name, content string
		valid         bool
		// decoderOnly marks a rule JSON Schema is not given
		decoderOnly bool
	}{
		{name: "empty", content: `{}`, valid: true},
		{name: "everything", valid: true, content: `{
			"aliases": {
				"ll": "ls", "k": {"command": "kubecolor", "completion": "kubectl"},
				"n": {"command": "x", "completion": false, "else": "y", "when": {"all": [{"file": "a"}, {"any": [{"var": "A"}, {"dir": "d"}]}]}}
			},
			"functions": {"f": "echo"},
			"env": {"A": "x", "B": {"sh": "date"}, "C": {"value": "v"}, "D": 1, "E": true, "F": {"value": 3}},
			"local_only": true, "ignore_global": false
		}`},
		{name: "unknown keys are left to the user", content: `{"x-shared": 1, "aliases": {"a": {"command": "x", "note": 1}}}`, valid: true},

		{name: "dotted name", content: `{"aliases": {"k.x": "y", "..": "cd ../.."}}`, valid: true},
		{name: "name starting with a digit", content: `{"aliases": {"7z": "7zz"}, "functions": {"2x": "echo"}}`, valid: true},
		{name: "accented name", content: `{"aliases": {"démarre": "x"}}`, valid: true},
		{name: "name with a space", content: `{"aliases": {"a b": "x"}}`},
		{name: "name with a semicolon", content: `{"functions": {"a;b": "x"}}`},
		{name: "option-like name", content: `{"aliases": {"-n": "x"}}`},
		{name: "empty name", content: `{"aliases": {"": "x"}}`},
		{name: "glob name", content: `{"aliases": {"a^b": "x"}}`},
		{name: "home directory name", content: `{"aliases": {"~root": "x"}}`},
		{name: "bracket name", content: `{"aliases": {"a]b": "x"}}`},
		{name: "backslash name", content: `{"aliases": {"a\\b": "x"}}`},
		{name: "control character name", content: `{"aliases": {"a\u0007b": "x"}}`},
		{name: "variable name with a dash", content: `{"env": {"A-B": "x"}}`},
		{name: "variable name starting with a digit", content: `{"env": {"1A": "x"}}`},

		{name: "aliases as a list", content: `{"aliases": ["x"]}`},
		{name: "alias as a number", content: `{"aliases": {"a": 5}}`},
		{name: "empty alias", content: `{"aliases": {"a": ""}}`},
		{name: "alias without command", content: `{"aliases": {"a": {"comand": "x"}}}`},
		{name: "alias with an empty command", content: `{"aliases": {"a": {"command": ""}}}`},
		{name: "completion as a mapping", content: `{"aliases": {"a": {"command": "x", "completion": {}}}}`},
		{name: "empty completion", content: `{"aliases": {"a": {"command": "x", "completion": ""}}}`},
		{name: "else as a number", content: `{"aliases": {"a": {"command": "x", "else": 1}}}`},
		{name: "when as a string", content: `{"aliases": {"a": {"command": "x", "when": "f"}}}`},
		{name: "misspelled condition", content: `{"aliases": {"a": {"command": "x", "when": {"file": "a", "comand": "b"}}}}`},
		{name: "empty condition", content: `{"aliases": {"a": {"command": "x", "when": {"file": "a", "var": ""}}}}`},
		{name: "condition as a number", content: `{"aliases": {"a": {"command": "x", "when": {"var": 5}}}}`},
		{name: "all without members", content: `{"aliases": {"a": {"command": "x", "when": {"all": []}}}}`},
		{name: "function as a number", content: `{"functions": {"f": 1}}`},
		{name: "variable as a list", content: `{"env": {"A": [1]}}`},
		{name: "variable without a value", content: `{"env": {"A": null}}`},
		{name: "variable of dirvana", content: `{"env": {"DIRVANA_ENABLED": "false"}}`},
		{name: "variable of the generated code", content: `{"env": {"__dirvana_bin": "x"}}`},
		{name: "alias of dirvana", content: `{"aliases": {"__dirvana_hook": "x"}}`},
		{name: "function of dirvana", content: `{"functions": {"__dirvana_complete": "x"}}`},
		{name: "entries to prepend", content: `{"env": {"PATH": {"prepend": ["bin", "/opt/x"]}}}`, valid: true},
		{name: "prepend without entries", content: `{"env": {"PATH": {"prepend": []}}}`},
		{name: "prepend as a string", content: `{"env": {"PATH": {"prepend": "bin"}}}`},
		{name: "number to prepend", content: `{"env": {"PATH": {"prepend": [1]}}}`},
		{name: "empty entry", content: `{"env": {"PATH": {"prepend": [""]}}}`, decoderOnly: true},
		{name: "two entries in one", content: `{"env": {"PATH": {"prepend": ["a:b"]}}}`, decoderOnly: true},
		{name: "home entry", content: `{"env": {"PATH": {"prepend": ["~/bin"]}}}`, decoderOnly: true},
		{name: "prepend and sh", content: `{"env": {"PATH": {"prepend": ["bin"], "sh": "x"}}}`, decoderOnly: true},
		{name: "empty sh", content: `{"env": {"A": {"sh": ""}}}`},
		{name: "sh as a number", content: `{"env": {"A": {"sh": 1}}}`},
		{name: "local_only as a string", content: `{"local_only": "yes"}`},
		{name: "quoted local_only", content: `{"local_only": "true"}`},

		{name: "when without conditions", content: `{"aliases": {"a": {"command": "x", "when": {}}}}`, decoderOnly: true},
		{name: "mixed conditions", content: `{"aliases": {"a": {"command": "x", "when": {"file": "a", "all": [{"var": "A"}]}}}}`, decoderOnly: true},
		{name: "all and any", content: `{"aliases": {"a": {"command": "x", "when": {"any": [{"var": "B"}], "all": [{"var": "A"}]}}}}`, decoderOnly: true},
		{name: "blank command", content: `{"aliases": {"a": " "}}`, decoderOnly: true},
		{name: "function of comments", content: `{"functions": {"f": "# todo\n"}}`, decoderOnly: true},
		{name: "same name twice", content: `{"aliases": {"a": "x"}, "functions": {"a": "x"}}`, decoderOnly: true},
		{name: "decimal", content: `{"env": {"V": 1.2}}`, decoderOnly: true},
		{name: "variable as an empty mapping", content: `{"env": {"A": {}}}`, decoderOnly: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems, _ := parse("c.json", []byte(tt.content))
			assert.Equal(t, tt.valid, len(problems) == 0, "decoder: %v", problems)

			var instance any
			require.NoError(t, json.Unmarshal([]byte(tt.content), &instance))
			assert.Equal(t, tt.valid || tt.decoderOnly, schema.Validate(instance).IsValid(), "schema")
		})
	}
}
