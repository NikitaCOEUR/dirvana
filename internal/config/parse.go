package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/pelletier/go-toml/v2"
)

// syntaxError is a file its format's parser cannot read
type syntaxError struct {
	format string
	err    error
}

func (e *syntaxError) Error() string { return fmt.Sprintf("Invalid %s syntax: %v", e.format, e.err) }
func (e *syntaxError) Unwrap() error { return e.err }

// parse reads the content of a config file into a Config, along with the
// problems found in it. Those come even with an error, when there are any.
func parse(path string, data []byte) (*Config, []ValidationError, error) {
	var raw map[string]any
	var err error
	var format string

	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".yml", ".yaml":
		format, err = "YAML", yaml.Unmarshal(data, &raw)
	case ".toml":
		format, err = "TOML", toml.Unmarshal(data, &raw)
	case ".json":
		format, err = "JSON", json.Unmarshal(data, &raw)
	default:
		return nil, nil, fmt.Errorf("unsupported config format: %s", ext)
	}
	if err != nil {
		return nil, nil, &syntaxError{format: format, err: err}
	}
	if format == "YAML" {
		keepEnvLiterals(data, raw)
	}

	d := &decoder{vars: templateVars(filepath.Dir(path)), jsonNumbers: format == "JSON"}
	cfg, err := d.decode(raw)
	return cfg, d.problems, err
}

// keepEnvLiterals gives the unquoted numbers and booleans of env the text
// they have in the file. The YAML parser reads 0755 as 493, 0x10 as 16 and
// 1.20 as 1.2, while a variable is meant to hold the characters written.
func keepEnvLiterals(data []byte, raw map[string]any) {
	key := spelling(raw, "env")
	env, _ := raw[key].(map[string]any)
	if !hasScalars(env) {
		return
	}
	file, err := parser.ParseBytes(data, 0)
	if err != nil || len(file.Docs) == 0 {
		return
	}
	for _, pair := range yamlMappingPairs(yamlMappingValue(file.Docs[0].Body, key)) {
		name, node := pair.Key.GetToken().Value, pair.Value
		if yamlMappingPairs(node) != nil {
			node = yamlMappingValue(node, "value")
		}
		literal, ok := yamlScalarLiteral(node)
		if !ok {
			continue
		}
		if m, isMap := env[name].(map[string]any); isMap {
			m["value"] = literal
		} else {
			env[name] = literal
		}
	}
}

// hasScalars reports whether an env value, plain or as value:, is not
// already a string - the only case worth reading the file a second time for
func hasScalars(env map[string]any) bool {
	for _, value := range env {
		if m, ok := value.(map[string]any); ok {
			value = m["value"]
		}
		switch value.(type) {
		case string, nil:
		default:
			return true
		}
	}
	return false
}

// yamlMappingPairs returns the key/value pairs of a mapping node, nil for
// any other node. A mapping of one pair may come as the pair itself.
func yamlMappingPairs(node ast.Node) []*ast.MappingValueNode {
	switch n := node.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	}
	return nil
}

// yamlMappingValue returns the value node of key in a mapping node
func yamlMappingValue(node ast.Node, key string) ast.Node {
	for _, pair := range yamlMappingPairs(node) {
		if pair.Key.GetToken().Value == key {
			return pair.Value
		}
	}
	return nil
}

// yamlScalarLiteral returns the text of an unquoted number or boolean
func yamlScalarLiteral(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.IntegerNode:
		return n.Token.Value, true
	case *ast.FloatNode:
		return n.Token.Value, true
	case *ast.BoolNode:
		return n.Token.Value, true
	}
	return "", false
}
