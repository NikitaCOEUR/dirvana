package shell

import (
	"reflect"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// FuzzParseState reads any session state: the variable is the user's to break
func FuzzParseState(f *testing.F) {
	origin := "x"
	f.Add(NextState(State{}, []string{"a"}, []string{"f"}, nil).WithLists(map[string][]string{"PATH": {"/a"}}).Value())
	f.Add(State{Env: map[string]*string{"A": &origin, "B": nil}}.Value())
	f.Add("")
	f.Add("{}")
	f.Fuzz(func(t *testing.T, value string) {
		state, err := ParseState(value)
		if err != nil || !state.Recorded() {
			return
		}
		again, err := ParseState(state.Value())
		if err != nil || !reflect.DeepEqual(again, state) {
			t.Fatalf("%#v came back as %#v (%v)", state, again, err)
		}
	})
}

// FuzzLists takes back from a list exactly what was put in front of it
func FuzzLists(f *testing.F) {
	f.Add("/a:/b", "/usr/bin:/a")
	f.Add("/a", "")
	f.Add("/a:/a", ":/b::")
	f.Fuzz(func(t *testing.T, joined, list string) {
		entries := strings.Split(joined, config.ListSeparator)
		if joined == "" {
			return
		}
		full := config.JoinList(entries, list)
		for _, entry := range entries {
			if entry == "" {
				return // refused in a config
			}
		}
		if got := withoutEntries(full, entries); got != list {
			t.Fatalf("%q in front of %q left %q", entries, list, got)
		}
	})
}
