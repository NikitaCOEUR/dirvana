package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

// Definitions identifies each thing a config file defines, as it is written:
// "aliases/k" to a hash of its definition, templates and all. What the user
// saw when allowing the directory is compared to it, wherever they are in the
// project and whatever the templates give there.
func Definitions(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// A file that takes too long to read is refused here too
	if _, _, err := parse(path, data); err != nil {
		return nil, err
	}
	raw, _, _, err := unmarshal(path, data)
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
			encoded, err := json.Marshal(definition)
			if err != nil {
				// What JSON cannot hold, such as .nan
				encoded = []byte(fmt.Sprintf("%v", definition))
			}
			sum := sha256.Sum256(encoded)
			definitions[at] = hex.EncodeToString(sum[:8])
		}
	}
	return definitions, nil
}

// Changes compares two results of Definitions: "+ aliases/k" is new,
// "~ env/PATH" is defined otherwise, "- functions/f" is gone
func Changes(before, after map[string]string) []string {
	var changes []string
	for name, hash := range after {
		if old, ok := before[name]; !ok {
			changes = append(changes, "+ "+name)
		} else if old != hash {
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
