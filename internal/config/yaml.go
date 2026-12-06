package config

import (
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// yamlParser is koanf's YAML parser written over goccy/go-yaml, which
// kaptinlin/jsonschema already links in. koanf's own parser brings
// go.yaml.in/yaml/v3: a second YAML implementation in the binary, reading
// the same files.
type yamlParser struct{}

// Unmarshal parses YAML into the map koanf loads
func (yamlParser) Unmarshal(b []byte) (map[string]interface{}, error) {
	var out map[string]interface{}
	if err := yaml.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Marshal renders a koanf map as YAML
func (yamlParser) Marshal(o map[string]interface{}) ([]byte, error) {
	return yaml.Marshal(o)
}

// keepYAMLEnvLiterals gives the unquoted numbers and booleans of env the
// text they have in the file. The YAML parser reads 0755 as 493, 0x10 as 16
// and 1.20 as 1.2, while a variable is meant to hold the characters written.
func (c *Config) keepYAMLEnvLiterals(data []byte) {
	if !c.hasEnvScalars() {
		return
	}
	file, err := parser.ParseBytes(data, 0)
	if err != nil || len(file.Docs) == 0 {
		return
	}
	env := yamlMappingValue(file.Docs[0].Body, "env")
	for _, pair := range yamlMappingPairs(env) {
		name, node := pair.Key.GetToken().Value, pair.Value
		if yamlMappingPairs(node) != nil {
			node = yamlMappingValue(node, "value")
		}
		literal, ok := yamlScalarLiteral(node)
		if !ok {
			continue
		}
		if m, isMap := c.Env[name].(map[string]interface{}); isMap {
			m["value"] = literal
		} else {
			c.Env[name] = literal
		}
	}
}

// hasEnvScalars reports whether an env value, plain or as value:, is not
// already a string - the only case worth reading the file a second time for
func (c *Config) hasEnvScalars() bool {
	for _, value := range c.Env {
		if m, ok := value.(map[string]interface{}); ok {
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
