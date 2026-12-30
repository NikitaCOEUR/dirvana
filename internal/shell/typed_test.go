package shell

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTyped(t *testing.T) {
	for _, tt := range []struct{ shell, raw, text, value, reply string }{
		{Bash, `po`, "po", "pods", "pods"},
		{Bash, `my`, "my", "my file", `my\ file`},
		{Bash, `my\ f`, "my f", "my file", `my\ file`},
		{Bash, `"my f`, "my f", `my f"$x`, `my f\"\$x`},
		{Bash, `'my f`, "my f", "my f$x's", `my f$x'\''s`},
		{Bash, `--out="a b`, "--out=a b", "--out=a bc", "a bc"},
		{Bash, `a'b c'd`, "ab cd", "ab cde f", `a'b c'de\ f`},
		{Bash, `"a\b\"`, `a\b"`, `a\b"c`, `a\b\"c`},
		{Bash, `a\`, "a", "ab", `a\b`},
		{Bash, `x`, "x", "other", "other"},
		{Zsh, `"my f`, "my f", "my file", "my file"},
		{Fish, `'it\'s`, "it's", "it's me", "it's me"},
		{Bash, `"a\\b`, `a\b`, `a\bc`, `a\\bc`},
		{Fish, `'a\\b`, `a\b`, `a\bc`, `a\bc`},
		{Zsh, `'a\'`, `a\`, `a\b`, `a\b`},
	} {
		typed := ParseTyped(tt.shell, tt.raw)
		assert.Equal(t, tt.text, typed.Text, tt.raw)
		assert.Equal(t, tt.reply, typed.Reply(tt.shell, tt.value), tt.raw)
	}
}

// What bash makes of a completed word is the value that was suggested
func TestTyped_ReplyInBash(t *testing.T) {
	bash, err := exec.LookPath(Bash)
	if err != nil {
		t.Skip("bash is not installed")
	}
	var odd strings.Builder
	for c := byte(' '); c < 127; c++ {
		odd.WriteByte(c)
	}
	value := "a" + odd.String() + "é"
	for open, closed := range map[string]string{"a": "", `"a`: `"`, "'a": "'"} {
		word := strings.TrimSuffix(open, "a") + ParseTyped(Bash, open).Reply(Bash, value) + closed
		out, err := exec.Command(bash, "-c", "printf %s "+word).CombinedOutput()
		require.NoError(t, err, string(out))
		assert.Equal(t, value, string(out), open)
	}
}

// FuzzTyped reads back quoted words, whole or cut anywhere
func FuzzTyped(f *testing.F) {
	f.Add("a b", 1)
	f.Add(`'"\$`, 3)
	f.Fuzz(func(t *testing.T, value string, cut int) {
		for _, sh := range []string{Bash, Zsh, Fish} {
			quoted := quote(sh, value)
			if got := ParseTyped(sh, quoted).Text; got != value {
				t.Fatalf("%s: %q read from %q", sh, got, quoted)
			}
			if cut >= 0 && cut <= len(quoted) {
				ParseTyped(sh, quoted[:cut]).Reply(sh, value)
			}
		}
	})
}
