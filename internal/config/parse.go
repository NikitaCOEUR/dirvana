package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

// parseTimeout bounds what a config file can hold a cd for: a few lines of
// YAML aliases or of template loops are enough to take minutes. Real files
// take milliseconds.
const parseTimeout = 2 * time.Second

// maxMemory bounds what reading a config file can take. Doubling a string, or
// YAML aliases of aliases, fills any memory well before parseTimeout.
const maxMemory = 400 << 20

var errTooBig = fmt.Errorf("refused: reading it takes more than %d MB of memory", maxMemory>>20)

// memoryUsed returns what the values and the stacks of this process take
func memoryUsed() uint64 {
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/stacks:bytes"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64() + samples[1].Value.Uint64()
}

var errTooSlow = fmt.Errorf("refused: reading it takes more than %s", parseTimeout)

// parse reads the content of a config file into a Config, along with the
// problems found in it. Those come even with an error, when there are any.
func parse(path string, data []byte) (*Config, []ValidationError, error) {
	return parseWithin(parseTimeout, path, data)
}

func parseWithin(limit time.Duration, path string, data []byte) (*Config, []ValidationError, error) {
	type result struct {
		cfg      *Config
		problems []ValidationError
	}
	r, err := within(limit, func() (result, error) {
		cfg, problems, err := parseContent(path, data)
		return result{cfg, problems}, err
	})
	return r.cfg, r.problems, err
}

// within returns what read does, or an error if it takes too long or too much
// memory
func within[T any](limit time.Duration, read func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := read()
		done <- result{value, err}
	}()

	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	memory := time.NewTicker(5 * time.Millisecond)
	defer memory.Stop()
	var none T
	before := memoryUsed()
	for {
		// Nothing can stop the parser, but this process ends soon
		select {
		case r := <-done:
			return r.value, r.err
		case <-timeout.C:
			return none, errTooSlow
		case <-memory.C:
			if memoryUsed() > before+maxMemory {
				return none, errTooBig
			}
		}
	}
}

func parseContent(path string, data []byte) (*Config, []ValidationError, error) {
	raw, format, moreDocuments, err := unmarshal(path, data)
	if err != nil {
		return nil, nil, err
	}
	d := &decoder{vars: templateVars(filepath.Dir(path)), jsonNumbers: format == "JSON"}
	if moreDocuments {
		d.problem("root", "only the first YAML document is read: what follows the second --- is ignored")
	}
	cfg, err := d.decode(raw)
	return cfg, d.problems, err
}

// unmarshal reads a config file in the format its name tells
func unmarshal(path string, data []byte) (raw map[string]any, format string, moreDocuments bool, err error) {
	// The mark some Windows editors start a file with is not part of the
	// first key
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	// Bytes of another encoding would not survive the cache and the session
	// state, which are JSON, and two of them would read as the same change
	if !utf8.Valid(data) {
		return nil, "", false, &syntaxError{format: "config", err: errors.New("the file is not in UTF-8")}
	}
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".yml", ".yaml":
		format = "YAML"
		raw, moreDocuments, err = unmarshalYAML(data)
	case ".toml":
		format, err = "TOML", toml.Unmarshal(data, &raw)
	case ".json":
		format = "JSON"
		raw, err = unmarshalJSON(data)
	default:
		return nil, "", false, fmt.Errorf("unsupported config format: %s", ext)
	}
	if err != nil {
		return nil, "", false, &syntaxError{format: format, err: err}
	}
	return raw, format, moreDocuments, nil
}

// unmarshalJSON keeps the integers as written: as float64, the only number of
// JSON by default, 9007199254740993 becomes 9007199254740992
func unmarshalJSON(data []byte) (raw map[string]any, err error) {
	// Refuses what follows the first value, which a decoder leaves unread
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	raw = nil
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return nil, err
	}
	for key, value := range raw {
		raw[key] = plainNumbers(value)
	}
	return raw, nil
}

// plainNumbers gives the numbers of a JSON value the types of the other
// formats, but for the integers too long for them
func plainNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if !strings.ContainsAny(v.String(), ".eE") {
			return v
		}
		f, _ := v.Float64() // json.Unmarshal read it already
		return f
	case []any:
		for i := range v {
			v[i] = plainNumbers(v[i])
		}
	case map[string]any:
		for key := range v {
			v[key] = plainNumbers(v[key])
		}
	}
	return value
}

// unmarshalYAML reads the first document of a YAML file that holds anything,
// and tells whether there are others
func unmarshalYAML(data []byte) (raw map[string]any, more bool, err error) {
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return nil, false, err
	}
	docs := slices.DeleteFunc(file.Docs, func(doc *ast.DocumentNode) bool {
		return doc.Body == nil || doc.Body.Type() == ast.DirectiveType || doc.Body.Type() == ast.CommentType
	})
	if len(docs) == 0 {
		return nil, false, nil
	}
	if err := yaml.NodeToValue(docs[0].Body, &raw); err != nil {
		return nil, false, err
	}
	keepEnvLiterals(docs[0].Body, raw)
	return raw, len(docs) > 1, nil
}

// keepEnvLiterals gives the unquoted numbers and booleans of env the text
// they have in the file. The YAML parser reads 0755 as 493, 0x10 as 16 and
// 1.20 as 1.2, while a variable is meant to hold the characters written.
func keepEnvLiterals(body ast.Node, raw map[string]any) {
	key := spelling(raw, "env")
	env, _ := raw[key].(map[string]any)
	if !hasScalars(env) {
		return
	}
	doc := yamlDoc{aliased: map[*ast.AliasNode]ast.Node{}, anchors: map[string]ast.Node{}}
	ast.Walk(doc, body)

	for name, node := range doc.mapping(doc.mapping(body)[key]) {
		if nested := doc.mapping(node); nested != nil {
			node = nested["value"]
		}
		literal, ok := yamlScalarLiteral(doc.resolve(node))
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
// already a string - the only case worth looking at the text for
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

// yamlDoc follows the anchors of a YAML document
type yamlDoc struct {
	aliased map[*ast.AliasNode]ast.Node // what each alias stands for
	anchors map[string]ast.Node         // the anchors met so far
}

// Visit notes the anchors and aliases, in the order of the file: an alias
// stands for the last anchor of that name before it
func (d yamlDoc) Visit(node ast.Node) ast.Visitor {
	switch n := node.(type) {
	case *ast.AnchorNode:
		d.anchors[n.Name.GetToken().Value] = n.Value
	case *ast.AliasNode:
		d.aliased[n] = d.anchors[n.Value.GetToken().Value]
	}
	return d
}

// resolve returns the node that an anchor names or an alias stands for
func (d yamlDoc) resolve(node ast.Node) ast.Node {
	for {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value
		case *ast.AliasNode:
			node = d.aliased[n]
		default:
			return node
		}
	}
}

// mapping returns the value of each key of a mapping node, those merged in
// with << included, nil for any other node
func (d yamlDoc) mapping(node ast.Node) map[string]ast.Node {
	var pairs []*ast.MappingValueNode
	switch n := d.resolve(node).(type) {
	case *ast.MappingNode:
		pairs = n.Values
	case *ast.MappingValueNode: // a mapping of one pair may come as the pair itself
		pairs = []*ast.MappingValueNode{n}
	default:
		return nil
	}

	values := make(map[string]ast.Node, len(pairs))
	for _, pair := range pairs {
		if _, merge := pair.Key.(*ast.MergeKeyNode); merge {
			merged := []ast.Node{pair.Value}
			if list, ok := d.resolve(pair.Value).(*ast.SequenceNode); ok {
				merged = list.Values // the parser lets the last one win
			}
			for _, m := range merged {
				maps.Copy(values, d.mapping(m))
			}
		}
	}
	// The mapping's own keys win over merged ones
	for _, pair := range pairs {
		if _, merge := pair.Key.(*ast.MergeKeyNode); !merge {
			values[pair.Key.GetToken().Value] = pair.Value
		}
	}
	return values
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
