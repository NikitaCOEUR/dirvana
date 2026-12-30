package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
)

// These targets get the same answer in two ways, and compare them.

// maker makes a config out of the bytes the fuzzer gives, 0 once they are out
type maker struct{ data []byte }

func (m *maker) next(n int) int {
	if len(m.data) == 0 {
		return 0
	}
	b := m.data[0]
	m.data = m.data[1:]
	return int(b) % n
}

func (m *maker) text() string {
	from := []string{
		"git", "", " ", "a b", "1.20", "0755", "0x10", "true", "null", "~", "yes", "2001-01-01", "é", "\U0001f600",
		"\n", "a\n\nb\n", "\t", "'", `"`, `\`, "#x", " #x", ": ", "- a", "&a", "*a", "!x", "%", "@", "`", "|", ">",
		"{{ .DIRVANA_DIR }}", "{{ upper `a` }}", "{{ .Other }}", "{{", "$PATH", "\u2028", "\u0085", "\ufeff", "\x01", "\x7f", "\r\n", "<<", "/x", "/y",
	}
	text := ""
	for range 1 + m.next(3) {
		text += from[m.next(len(from))]
	}
	return text
}

func (m *maker) scalar() any {
	switch m.next(6) {
	case 0:
		return m.next(2) == 0
	case 1:
		return []int64{0, 1, -1, 8080, 1 << 53, 1<<53 + 1, 1<<63 - 1, -1 << 63}[m.next(8)]
	case 2:
		return []any{m.text()}
	}
	return m.text()
}

func (m *maker) when(depth int) any {
	switch key := []string{"file", "dir", "var", "command", "all", "any", "other"}[m.next(7)]; key {
	case "all", "any":
		items := []any{}
		for range m.next(3) {
			if depth < 3 {
				items = append(items, m.when(depth+1))
			}
		}
		return map[string]any{key: items}
	default:
		return map[string]any{key: m.scalar()}
	}
}

func (m *maker) config() map[string]any {
	names := []string{"a", "b", "g-t", "PATH", "Z9", "0755", "true", "null", "1.0", "a b", "", "é", "a.b", "<<", "DIRVANA_X", "~x"}
	raw := map[string]any{}
	section := func(key string) map[string]any {
		made, _ := raw[key].(map[string]any)
		if made == nil {
			made = map[string]any{}
			raw[key] = made
		}
		return made
	}
	for len(m.data) > 0 {
		kind, name := m.next(10), names[m.next(len(names))]
		switch kind {
		case 0, 1:
			section("aliases")[name] = m.scalar()
		case 2, 3:
			alias := map[string]any{"command": m.scalar()}
			if m.next(2) == 1 {
				alias["completion"] = m.scalar()
			}
			if m.next(2) == 1 {
				alias["when"], alias["else"] = m.when(0), m.scalar()
			}
			section("aliases")[name] = alias
		case 4:
			section("functions")[name] = m.scalar()
		case 5, 6:
			section("env")[name] = m.scalar()
		case 7:
			section("env")[name] = map[string]any{[]string{"value", "sh", "other"}[m.next(3)]: m.scalar()}
		case 8:
			section("env")[name] = map[string]any{"prepend": []any{m.scalar(), m.text()}}
		case 9:
			raw[[]string{"local_only", "ignore_global", "Aliases", "unknown"}[m.next(4)]] = m.scalar()
		}
	}
	return raw
}

func write(t *testing.T, path string, data []byte) string {
	t.Helper()
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path
}

// FuzzFormats writes one config in each format: the same must be loaded, and
// the same must be said of it
func FuzzFormats(f *testing.F) {
	f.Add([]byte("0a0b1c2d3e4f5g6h7i8j9k"))
	f.Add([]byte{5, 0, 1, 5, 6, 1, 1, 6})
	for i := range 40 {
		f.Add([]byte{0, 0, 3, 0, byte(i), 5, 0, 3, 0, byte(i), 4, 1, 3, 0, byte(i)})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		raw := (&maker{data}).config()
		dir := t.TempDir()
		asJSON, err := json.Marshal(raw)
		require.NoError(t, err)
		asTOML, err := toml.Marshal(raw)
		require.NoError(t, err)
		var back map[string]any
		require.NoError(t, toml.Unmarshal(asTOML, &back))

		files := map[string][]byte{"json.json": asJSON, "toml.toml": asTOML}
		// The YAML library does not read back all it writes: what it loses is
		// not for dirvana to answer for
		asYAML, err := yaml.Marshal(raw)
		require.NoError(t, err)
		var readYAML map[string]any
		if yaml.Unmarshal(asYAML, &readYAML) == nil {
			if again, err := json.Marshal(readYAML); err == nil && bytes.Equal(again, asJSON) {
				files["yaml.yml"] = asYAML
			}
		}

		type answer struct {
			Config *Config
			Failed bool
			Result *ValidationResult
		}
		var first *answer
		for _, name := range []string{"json.json", "toml.toml", "yaml.yml"} {
			content, ok := files[name]
			if !ok {
				continue
			}
			path := write(t, filepath.Join(dir, name), content)
			cfg, err := New().Load(path)
			result, validateErr := Validate(path)
			require.NoError(t, validateErr)
			got := &answer{cfg, err != nil, result}
			if first == nil {
				first = got
			} else if !reflect.DeepEqual(first, got) {
				a, _ := json.Marshal(first)
				b, _ := json.Marshal(got)
				t.Fatalf("%s\n%s\n---\n%s\njson: %s\n%s: %s", asJSON, asTOML, asYAML, a, name, b)
			}
		}
	})
}

// FuzzDefinitionsTellEveryChange edits a file anywhere. When what it loads is
// not the same, the definitions must not be either: what they miss, a project
// changes without the user being told.
func FuzzDefinitionsTellEveryChange(f *testing.F) {
	f.Add([]byte("aliases: {g: git, h: {command: \"a else:b\", x: .nan}}\nenv: {A: 1}"), 0, 40, 0, []byte(","))
	f.Add([]byte("[env]\nA = 1.0\nB = 1979-05-27"), 2, 11, 2, []byte(""))
	f.Add([]byte("[env]\nA = 1.0\nB = \"1979-05-27\""), 2, 18, 1, []byte(""))
	f.Add([]byte(`{"env":{"A":9007199254740993},"local_only":true}`), 3, 27, 1, []byte("2"))
	f.Add([]byte("env: {A: \"\xe9\"}\naliases: {a: 'x\xe9'}\nlocal_only: yes"), 0, 10, 1, []byte("\xe8"))
	f.Add([]byte("env: {A: !!binary aGk=}"), 0, 9, 9, []byte(""))
	f.Add([]byte("a: &a {command: x}\naliases: {b: *a, c: {<<: *a, else: y}}\nAliases: {b: c}"), 0, 16, 1, []byte("z"))
	f.Fuzz(func(t *testing.T, data []byte, kind, at, cut int, insert []byte) {
		if at < 0 || at > len(data) || cut < 0 || cut > len(data)-at || kind < 0 {
			return
		}
		path := filepath.Join(t.TempDir(), SupportedConfigNames[kind%len(SupportedConfigNames)])
		edited := slices.Concat(data[:at], insert, data[at+cut:])
		// What a template gives can change with time or chance, never the file
		if bytes.Contains(data, []byte("{{")) || bytes.Contains(edited, []byte("{{")) {
			return
		}
		before, err := New().Load(write(t, path, data))
		if err != nil {
			return
		}
		seen, err := Definitions(path)
		require.NoError(t, err)
		after, err := New().Load(write(t, path, edited))
		if err != nil {
			return
		}
		now, err := Definitions(path)
		require.NoError(t, err)
		if len(Changes(seen, now)) == 0 && !reflect.DeepEqual(before, after) {
			t.Fatalf("not told:\n%q\n%q\n%+v\n%+v", data, edited, before, after)
		}
	})
}

type allowedDirs map[string]bool

func (a allowedDirs) IsAllowed(dir string) (bool, error) { return a[dir], nil }

// FuzzMerge loads four nested directories: at once, and one by one in both
// orders
func FuzzMerge(f *testing.F) {
	f.Add([]byte("0a0b1c2d3e4f5g6h7i8j9k"), []byte("8d8e8f"), []byte("8d8e8f5a5b"), byte(15))
	// A value, then the same entries in front of it twice
	f.Add([]byte{6, 0, 3, 0, 0}, []byte{8, 0, 3, 0, 44, 0, 45}, []byte{8, 0, 3, 0, 44, 0, 45}, byte(7))
	f.Fuzz(func(t *testing.T, a, b, c []byte, allowed byte) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "none"))
		dir, auth := t.TempDir(), allowedDirs{}
		var chain []*Config
		for i, data := range [][]byte{a, b, c} {
			dir = filepath.Join(dir, strconv.Itoa(i))
			require.NoError(t, os.Mkdir(dir, 0o700))
			content, err := json.Marshal((&maker{data}).config())
			require.NoError(t, err)
			cfg, err := New().Load(write(t, filepath.Join(dir, ".dirvana.json"), content))
			if err != nil {
				return
			}
			if auth[dir] = allowed&(1<<i) != 0; auth[dir] {
				if cfg.LocalOnly {
					chain = nil
				}
				chain = append(chain, cfg)
			}
		}
		merged, _, err := New().LoadHierarchyWithAuth(dir, auth)
		require.NoError(t, err)
		if len(chain) == 0 {
			require.Equal(t, newConfig(), merged)
			return
		}
		down, up := chain[0], chain[len(chain)-1]
		for i := 1; i < len(chain); i++ {
			down, up = Merge(down, chain[i]), Merge(chain[len(chain)-1-i], up)
		}
		require.Equal(t, down, merged)
		up.LocalOnly, up.IgnoreGlobal = merged.LocalOnly, merged.IgnoreGlobal
		require.Equal(t, merged.Digest(), up.Digest())
	})
}
