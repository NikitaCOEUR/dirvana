package tui

import (
	"strings"
	"testing"
	"unicode"
)

// FuzzEscape shows any text without letting it drive the terminal
func FuzzEscape(f *testing.F) {
	for _, seed := range []string{"\x1b[2J", "a\r\nb", "\u202egnp", "\xff\x9b", "é\u200b"} {
		f.Add(seed, 5)
	}
	f.Fuzz(func(t *testing.T, s string, width int) {
		escaped := Escape(s)
		if i := strings.IndexFunc(escaped, func(r rune) bool {
			return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r))
		}); i >= 0 {
			t.Fatalf("%q still in %q", escaped[i:], escaped)
		}
		if width %= 200; width > 1 {
			if cut := Truncate(escaped, width, "…"); Width(cut) > width && !strings.Contains(escaped, "\n") {
				t.Fatalf("%q is wider than %d", cut, width)
			}
		}
		decodeKeys([]byte(s))
	})
}
