// Package tui draws terminal output: styled text, aligned columns and a
// foldable full-screen view.
//
// It exists instead of a styling and TUI framework because dirvana runs on
// every cd and behind every alias, and the frameworks it replaces cost 27ms of
// package init on each of those - building 2.2MB of Unicode lookup tables in
// go-runewidth that a `dirvana export` never touches. What was actually used
// of them fits here: SGR colours, display width, a rounded box, and a key
// loop.
package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"golang.org/x/term"
)

// ansiAware measures text as a terminal would, skipping escape sequences
// rather than counting them as characters.
var ansiAware = displaywidth.Options{ControlSequences: true}

// Style is a set of SGR attributes to wrap text in. The zero value renders
// text unchanged.
type Style struct {
	codes []string
}

// NewStyle returns a style that changes nothing yet.
func NewStyle() Style { return Style{} }

// Bold returns the style with bold added.
func (s Style) Bold() Style {
	return s.with("1")
}

// Foreground returns the style painted in one of the 256 terminal colours.
func (s Style) Foreground(color int) Style {
	return s.with("38;5;" + strconv.Itoa(color))
}

func (s Style) with(code string) Style {
	// Copy: a style handed out must not change under its holder
	codes := make([]string, len(s.codes), len(s.codes)+1)
	copy(codes, s.codes)
	return Style{codes: append(codes, code)}
}

// Render wraps text in the style's escape sequences, or returns it untouched
// when colour is off or the style is empty.
func (s Style) Render(text string) string {
	if len(s.codes) == 0 || text == "" || !ColorEnabled() {
		return text
	}
	return "\x1b[" + strings.Join(s.codes, ";") + "m" + text + "\x1b[0m"
}

// colorEnabled is resolved once: it depends on the environment and on where
// output goes, neither of which changes while a command runs.
var colorEnabled = resolveColor()

// ColorEnabled reports whether escape sequences should be emitted at all.
func ColorEnabled() bool { return colorEnabled }

func resolveColor() bool { return ColorEnabledFor(os.Stdout) }

// ColorEnabledFor follows the conventions every terminal program is expected
// to, for output going to f: NO_COLOR wins over everything, a dumb terminal
// gets nothing, and output that is not a terminal gets plain text so that a
// pipe or a redirection stays parseable.
func ColorEnabledFor(f *os.File) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

// Escape makes the control characters of s visible (\n, \x1b...). Text that
// comes from a config file goes through it before reaching the terminal, where
// an escape sequence could erase or rewrite what the user is being shown - the
// command they are asked to approve, for one. Characters that are invisible or
// reorder what is displayed are treated alike.
func Escape(s string) string {
	hidden := func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) ||
			// Spaces that are not the one shells read as such, and letters
			// without a drawing
			(r != ' ' && unicode.Is(unicode.Zs, r)) || strings.ContainsRune("\u115f\u1160\u2800\u3164\uffa0", r)
	}
	s = shortenBlanks(s)
	if !strings.ContainsFunc(s, hidden) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if hidden(r) {
			b.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// maxBlanks is the longest run of spaces shown as it is
const maxBlanks = 60

// shortenBlanks counts long runs of spaces instead of showing them: with
// enough of them, what comes before or after is out of the screen
func shortenBlanks(s string) string {
	if !strings.Contains(s, strings.Repeat(" ", maxBlanks+1)) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		run := len(s) - len(strings.TrimLeft(s, " "))
		if run > maxBlanks {
			fmt.Fprintf(&b, " [%d spaces] ", run)
		} else {
			b.WriteString(s[:run])
		}
		s = s[run:]
		end := strings.IndexByte(s, ' ')
		if end < 0 {
			end = len(s)
		}
		b.WriteString(s[:end])
		s = s[end:]
	}
	return b.String()
}

// EscapeLines is Escape for a message of several lines
func EscapeLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = Escape(line)
	}
	return strings.Join(lines, "\n")
}

// Width returns how many terminal cells a string occupies, escape sequences
// excluded.
func Width(s string) int {
	return ansiAware.String(s)
}

// Height returns how many lines a string occupies.
func Height(s string) int {
	return strings.Count(s, "\n") + 1
}

// Truncate shortens text to width cells, escape sequences excluded, appending
// tail when it had to cut. It never splits an escape sequence.
func Truncate(s string, width int, tail string) string {
	if width <= 0 {
		return ""
	}
	return ansiAware.TruncateString(s, width, tail)
}

// Pad extends text with spaces to width cells. Text already that wide is
// returned unchanged.
func Pad(s string, width int) string {
	if gap := width - Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}
