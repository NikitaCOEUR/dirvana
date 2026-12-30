package shell

import "strings"

// Typed is a word of a command line being typed, as the shell hands it to a
// completion function: with its quotes and backslashes, the last one perhaps
// still open.
type Typed struct {
	raw string
	// Text is what the word means
	Text string
	// quote is the quote left open, 0 for none, and inside where it starts in
	// raw, past the quote
	quote  byte
	inside int
}

// ParseTyped reads a word as the given shell does. Expansions are left as
// they are typed.
func ParseTyped(shell, raw string) Typed {
	word := Typed{raw: raw}
	var text strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '\\' && word.escapes(shell, raw[i+1:]):
			i++
			if i < len(raw) {
				text.WriteByte(raw[i])
			}
		case word.quote != 0 && c == word.quote:
			word.quote = 0
		case word.quote == 0 && (c == '"' || c == '\''):
			word.quote, word.inside = c, i+1
		default:
			text.WriteByte(c)
		}
	}
	word.Text = text.String()
	return word
}

// escapes reports whether a backslash with this after it stands for the
// next character
func (w Typed) escapes(shell, next string) bool {
	switch {
	case w.quote == 0 || next == "":
		return true
	case w.quote == '"':
		return strings.IndexByte("\\\"$`\n", next[0]) >= 0
	default:
		return shell == Fish && (next[0] == '\\' || next[0] == '\'')
	}
}

// bashSpecial are the characters a word cannot hold unquoted in bash
const bashSpecial = " \t\n|&;<>()$`\\\"'*?[]#~!{}^"

// Reply returns the text with which the shell completes the word to value,
// which starts with what the word means. Zsh and fish quote by themselves.
// Bash inserts the text as it is, in place of the word or, with an open
// quote, of what follows the quote.
func (w Typed) Reply(shell, value string) string {
	rest, ok := strings.CutPrefix(value, w.Text)
	if shell != Bash || !ok {
		return value
	}
	special := bashSpecial
	switch w.quote {
	case '"':
		special = "\"$`\\"
	case '\'':
		return w.raw[w.inside:] + strings.ReplaceAll(rest, "'", `'\''`)
	}
	var out strings.Builder
	if w.quote == 0 {
		out.WriteString(w.raw)
	} else {
		out.WriteString(w.raw[w.inside:])
	}
	for i := range len(rest) {
		if strings.IndexByte(special, rest[i]) >= 0 {
			out.WriteByte('\\')
		}
		out.WriteByte(rest[i])
	}
	return out.String()
}
