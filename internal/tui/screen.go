package tui

import (
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/term"
)

// App is a full-screen view driven by keystrokes.
type App interface {
	// Key handles a keystroke by name - "up", "enter", "q", "ctrl+c" - and
	// reports whether the view should keep running.
	Key(key string) bool
	// Resize records a new terminal size.
	Resize(width, height int)
	// View renders the whole screen.
	View() string
}

// Screen control sequences. The alternate screen is what lets the view leave
// the terminal exactly as it found it.
const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
	hideCursor     = "\x1b[?25l"
	showCursor     = "\x1b[?25h"
	clearScreen    = "\x1b[H\x1b[2J"
)

// Run drives an App until it asks to stop, or until input runs out.
//
// The terminal is put in raw mode so keystrokes arrive as they are typed, and
// restored on the way out - including when the app panics, since a terminal
// left raw is unusable.
func Run(app App, in *os.File, out io.Writer) (err error) {
	if width, height, sizeErr := term.GetSize(int(in.Fd())); sizeErr == nil {
		app.Resize(width, height)
	}

	if term.IsTerminal(int(in.Fd())) {
		state, rawErr := term.MakeRaw(int(in.Fd()))
		if rawErr != nil {
			return rawErr
		}
		defer func() {
			if restoreErr := term.Restore(int(in.Fd()), state); err == nil {
				err = restoreErr
			}
		}()
	}

	_, _ = io.WriteString(out, enterAltScreen+hideCursor)
	defer func() { _, _ = io.WriteString(out, showCursor+leaveAltScreen) }()

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)

	keys := readKeys(in)
	draw(app, out)

	for {
		select {
		case key, ok := <-keys:
			if !ok {
				return err
			}
			if !app.Key(key) {
				return err
			}
		case <-resized:
			if width, height, sizeErr := term.GetSize(int(in.Fd())); sizeErr == nil {
				app.Resize(width, height)
			}
		}
		draw(app, out)
	}
}

func draw(app App, out io.Writer) {
	// One write per frame: two would let the terminal paint a half-drawn
	// screen between them
	_, _ = io.WriteString(out, clearScreen+strings.ReplaceAll(app.View(), "\n", "\r\n"))
}

// readKeys decodes keystrokes on its own goroutine and closes the channel when
// input ends, which is how a piped session stops.
func readKeys(in io.Reader) <-chan string {
	keys := make(chan string)

	go func() {
		defer close(keys)

		buf := make([]byte, 64)
		for {
			n, err := in.Read(buf)
			if n > 0 {
				for _, key := range decodeKeys(buf[:n]) {
					keys <- key
				}
			}
			if err != nil {
				return
			}
		}
	}()

	return keys
}

// escapeSequences maps what follows the escape of a CSI or SS3 sequence to a
// key name. A terminal sends these as one burst, so they arrive in the same
// read as the escape that introduces them.
var escapeSequences = map[string]string{
	"[A": "up", "[B": "down", "[C": "right", "[D": "left",
	"[H": "home", "[F": "end",
	// tmux and the Linux console send Home and End as [1~ and [4~, rxvt as
	// [7~ and [8~
	"[1~": "home", "[4~": "end", "[7~": "home", "[8~": "end",
	"[5~": "pgup", "[6~": "pgdown",
	"OA": "up", "OB": "down", "OC": "right", "OD": "left",
	"OH": "home", "OF": "end",
}

// decodeKeys turns a burst of input bytes into key names.
func decodeKeys(input []byte) []string {
	var keys []string

	for i := 0; i < len(input); {
		b := input[i]

		if b == 0x1b {
			if key, size := decodeEscape(input[i:]); size > 0 {
				// A complete sequence for a key the view has no name for is
				// dropped whole: read as Esc, it would close the view
				if key != "" {
					keys = append(keys, key)
				}
				i += size
				continue
			}
			// A lone escape, or one cut short: treat it as Esc so the view
			// can still be left with a single keypress
			keys = append(keys, "esc")
			i++
			continue
		}

		key, size := decodeRune(input[i:])
		keys = append(keys, key)
		i += size
	}

	return keys
}

// decodeEscape delimits the CSI or SS3 sequence at the start of input and
// names it. A size of zero means input does not start with a complete
// sequence; an empty key with a positive size is a sequence with no name here.
func decodeEscape(input []byte) (key string, size int) {
	if len(input) < 3 {
		return "", 0
	}

	switch input[1] {
	case 'O':
		// SS3 is always followed by exactly one byte
		size = 3
	case '[':
		// CSI runs through parameter and intermediate bytes (0x20-0x3F) up
		// to one final byte (0x40-0x7E): Ctrl+Up is [1;5A, F5 is [15~
		for j := 2; j < len(input); j++ {
			if b := input[j]; b >= 0x40 && b <= 0x7e {
				size = j + 1
				break
			} else if b < 0x20 || b > 0x3f {
				return "", 0
			}
		}
		if size == 0 {
			return "", 0
		}
	default:
		return "", 0
	}

	return escapeSequences[string(input[1:size])], size
}

// decodeRune names a single keystroke, resolving control characters to the
// names the rest of the program matches on.
func decodeRune(input []byte) (key string, size int) {
	switch b := input[0]; {
	case b == '\r' || b == '\n':
		return "enter", 1
	case b == '\t':
		return "tab", 1
	case b == 0x7f || b == 0x08:
		return "backspace", 1
	case b == ' ':
		return "space", 1
	case b < 0x20:
		// Control characters are the letter they are typed with: 0x03 is
		// ctrl+c, which is 'c' at 0x63 minus 0x60
		return "ctrl+" + string(rune(b+0x60)), 1
	}

	// Anything else is text, and may be multi-byte. DecodeRune reports how
	// much of the input the rune actually took, which for a byte that is not
	// valid UTF-8 is one - converting the whole buffer instead would swallow
	// whatever was typed after it.
	r, size := utf8.DecodeRune(input)
	return string(r), size
}
