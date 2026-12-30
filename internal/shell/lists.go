package shell

import (
	"maps"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// A list variable such as PATH is never dirvana's as a whole: dirvana puts
// entries in front, remembers them, and later removes those same entries from
// whatever the variable has become.

// WithLists sets the entries the session is given
func (s State) WithLists(lists map[string][]string) State {
	s.Lists = lists
	return s
}

// TakeBackLists removes from the variables of this process the entries the
// session was given. Returned are the code doing the same in the session, and
// what puts the variables back here.
func (s State) TakeBackLists(shell string) (code string, undo func()) {
	before := make(map[string]*string)
	var out strings.Builder
	for _, name := range sortedKeys(s.Lists) {
		current := lookupEnv(name)
		if current == nil {
			continue
		}
		value := withoutEntries(*current, s.Lists[name])
		if value == *current {
			continue
		}
		before[name] = current
		if value == "" {
			setEnv(name, nil)
			out.WriteString(unsetLine(shell, name) + "\n")
		} else {
			setEnv(name, &value)
			out.WriteString(exportLine(shell, name, value) + "\n")
		}
	}
	return out.String(), func() {
		for name, value := range before {
			setEnv(name, value)
		}
	}
}

// GenerateLists generates the code putting entries in front of variables,
// from what the session has without dirvana: the value of this process, once
// TakeBackLists went by, or the one a variable had before dirvana replaced it.
func GenerateLists(prev State, lists map[string][]string, shell string) string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(lists)) {
		current, replaced := prev.Env[name]
		if !replaced {
			current = lookupEnv(name)
		}
		list := ""
		if current != nil {
			list = *current
		}
		out.WriteString(exportLine(shell, name, config.JoinList(lists[name], list)) + "\n")
	}
	return out.String()
}

// withoutEntries removes the first occurrence of each entry from a list. A
// second one is the user's own.
func withoutEntries(list string, entries []string) string {
	parts := strings.Split(list, config.ListSeparator)
	for _, entry := range entries {
		if i := slices.Index(parts, entry); i >= 0 {
			parts = slices.Delete(parts, i, i+1)
		}
	}
	return strings.Join(parts, config.ListSeparator)
}
