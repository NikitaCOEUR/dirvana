package shell

import (
	"os"
	"os/exec"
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

// FuzzStateRoundTrip records any state, whatever bytes the user's variables
// hold, short or long enough to be compressed
func FuzzStateRoundTrip(f *testing.F) {
	f.Add("a", "PATH", "/usr/bin", "/x", 1)
	f.Add("é", "A", "caf\xe9", "\xff", 1)
	f.Add("a", "A", "\ufffd\x00\u2028<", "", 3000)
	f.Fuzz(func(t *testing.T, name, variable, origin, entry string, times int) {
		if times < 0 || times*len(origin) > 1<<20 {
			return
		}
		origin = strings.Repeat(origin, times)
		state := State{
			Aliases:   []string{name},
			Functions: []string{entry, name},
			Env:       map[string]*string{variable: &origin, variable + "2": nil},
			Lists:     map[string][]string{variable: {entry, name}},
			recorded:  true,
		}
		value := state.Value()
		if strings.Trim(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_~") != "" {
			t.Fatalf("not a plain word: %q", value)
		}
		again, err := ParseState(value)
		if err != nil || !reflect.DeepEqual(again, state) {
			t.Fatalf("%#v came back as %#v (%v)", state, again, err)
		}
	})
}

// FuzzQuote has the real shells read back what is quoted for them, as a word
// and as the value of an exported variable
func FuzzQuote(f *testing.F) {
	every := ""
	for c := 1; c < 256; c++ {
		every += string([]byte{byte(c)})
	}
	for _, seed := range []string{every, "", `\`, `a\`, `\'`, "'", "''", "\n", "a\n", "-n", "é\xe9", "=ls", "~", "!!", "\\\n", "\r\n", "$(id)"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if strings.Contains(value, "\x00") || len(value) > 10_000 {
			return // no variable can hold the one, nor any command line the other
		}
		for sh, args := range map[string][]string{Bash: {"--norc", "--noprofile"}, Zsh: {"-f"}, Fish: {"--no-config"}} {
			path, err := exec.LookPath(sh)
			if err != nil {
				continue
			}
			code := "command printf '%s\\0' " + quote(sh, value) + "\n" + exportLine(sh, "V", value) + "\ncommand env -0"
			cmd := exec.Command(path, append(args, "-c", code)...)
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s: %v from %q", sh, err, code)
			}
			word, env, _ := strings.Cut(string(out), "\x00")
			if word != value {
				t.Fatalf("%s read %q from %q", sh, word, code)
			}
			if !strings.Contains("\x00"+env, "\x00V="+value+"\x00") {
				t.Fatalf("%s exported another value from %q: %q", sh, code, env)
			}
		}
	})
}
