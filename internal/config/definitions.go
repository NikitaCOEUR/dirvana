package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Definitions identifies each thing a config file defines, as it is written:
// "aliases/k" to a hash of its definition, templates and all. What the user
// saw when allowing the directory is compared to it, wherever they are in the
// project and whatever the templates give there.
func Definitions(path string) (map[string]string, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	// A file that takes too long to read is refused here too
	raw, err := within(parseTimeout, func() (map[string]any, error) {
		raw, _, _, err := unmarshal(path, data)
		return raw, err
	})
	if err != nil {
		return nil, err
	}

	definitions := make(map[string]string)
	// The keys that are loaded, under the spelling that is: another one beside
	// it would hide a change, and an unknown key can hold anything at all
	for _, key := range []string{"aliases", "functions", "env", "local_only", "ignore_global"} {
		value, ok := raw[spelling(raw, key)]
		if !ok {
			continue
		}
		section, ok := value.(map[string]any)
		if !ok {
			section = map[string]any{"": value}
		}
		for name, definition := range section {
			at := key
			if name != "" {
				at += "/" + name
			}
			sum := sha256.Sum256(spell(definition))
			definitions[at] = hex.EncodeToString(sum[:])
		}
	}
	return definitions, nil
}

// spell writes a value so that two that load differently never read the same.
// JSON does it for most, and what was recorded by earlier versions is in JSON.
// But it writes the date 1979-05-27, which is refused, as the string
// "1979-05-27", which is loaded, 1.0 as 1, and cannot hold .nan.
func spell(value any) []byte {
	if jsonTellsApart(value) {
		if encoded, err := json.Marshal(value); err == nil {
			return encoded
		}
	}
	return []byte(spellTyped(value))
}

func jsonTellsApart(value any) bool {
	switch v := value.(type) {
	case nil, string, bool, int, int64, uint64, json.Number:
		return true
	case []any:
		return !slices.ContainsFunc(v, func(item any) bool { return !jsonTellsApart(item) })
	case map[string]any:
		for _, item := range v {
			if !jsonTellsApart(item) {
				return false
			}
		}
		return true
	}
	return false
}

// spellTyped writes the type of each value along, which is not JSON
func spellTyped(value any) string {
	var out strings.Builder
	switch v := value.(type) {
	case []any:
		out.WriteString("list(")
		for _, item := range v {
			out.WriteString(spellTyped(item) + ",")
		}
		out.WriteString(")")
	case map[string]any:
		out.WriteString("mapping(")
		for _, key := range slices.Sorted(maps.Keys(v)) {
			out.WriteString(strconv.Quote(key) + ":" + spellTyped(v[key]) + ",")
		}
		out.WriteString(")")
	default:
		fmt.Fprintf(&out, "%T(%#v)", v, v)
	}
	return out.String()
}

// shortHash is the length of the hashes older versions recorded, the start of
// the whole ones. They were short enough to make two definitions that share one.
const shortHash = 16

// Changes compares two results of Definitions: "+ aliases/k" is new,
// "~ env/PATH" is defined otherwise, "- functions/f" is gone
func Changes(before, after map[string]string) []string {
	var changes []string
	for name, hash := range after {
		if old, ok := before[name]; !ok {
			changes = append(changes, "+ "+name)
		} else if len(old) < shortHash || !strings.HasPrefix(hash, old) {
			changes = append(changes, "~ "+name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			changes = append(changes, "- "+name)
		}
	}
	slices.SortFunc(changes, func(a, b string) int {
		// By name, whatever the sign
		if a[2:] < b[2:] {
			return -1
		}
		return 1
	})
	return changes
}
