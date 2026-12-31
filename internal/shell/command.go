package shell

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

// assignment is a word setting a variable for the command that follows
var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// transparent are the commands that run the one they are given: what follows
// completes as if they were not there
var transparent = []string{"command", "env", "exec", "nocorrect", "noglob", "nohup", "sudo", "time"}

// ParseCommand reads which command the arguments of an alias go to, for its
// completion: the last one of a list or a pipeline, as they come at the end.
// It returns its words, without the variables set for it, returned as
// NAME=value. Simple variables are replaced by their values. There are no
// words for what cannot be told without running something.
func ParseCommand(line string) (env, words []string) {
	words, ok := lastCommand(line)
	if !ok {
		return nil, nil
	}
	for len(words) > 0 {
		switch {
		case assignment.MatchString(words[0]):
			env = append(env, words[0])
		case slices.Contains(transparent, words[0]) && len(words) > 1 && !strings.HasPrefix(words[1], "-"):
		default:
			return env, words
		}
		words = words[1:]
	}
	return nil, nil
}

// splitter reads a command line, keeping the words of its last command
type splitter struct {
	line    string
	words   []string
	word    strings.Builder
	started bool // there is a word, empty between quotes for instance
	quote   byte
}

// lastCommand splits a command line into words, keeping those of the last
// command. It fails on what it does not read: a substitution, a subshell.
func lastCommand(line string) (words []string, ok bool) {
	s := splitter{line: line}
	for i := 0; i < len(line); {
		length := s.quoted(i)
		if length == 0 && s.quote == 0 {
			length = s.plain(i)
		}
		if length == 0 {
			return nil, false
		}
		i += length
	}
	s.end()
	return s.words, s.quote == 0
}

func (s *splitter) add(text string) {
	s.word.WriteString(text)
	s.started = true
}

func (s *splitter) end() {
	if s.started {
		s.words = append(s.words, s.word.String())
	}
	s.word.Reset()
	s.started = false
}

// quoted reads what means the same between quotes and outside of them, and
// anything else between them. It returns how much it read, 0 when it cannot.
func (s *splitter) quoted(i int) int {
	c, rest := s.line[i], s.line[i+1:]
	switch {
	case s.quote != 0 && c == s.quote:
		s.quote = 0
	case s.quote == '\'':
		s.add(s.line[i : i+1])
	case s.quote == 0 && (c == '"' || c == '\''):
		s.quote = c
		s.started = true
	case c == '`':
		return 0
	case c == '$':
		if strings.HasPrefix(rest, "(") {
			return 0
		}
		name, length := variableAt(rest)
		if length == 0 {
			s.add("$")
		} else {
			s.add(os.Getenv(name))
		}
		return 1 + length
	case c == '\\':
		if rest == "" {
			return 0
		}
		if s.quote != 0 && strings.IndexByte("\\\"$`", rest[0]) < 0 {
			s.add(`\`)
		}
		if rest[0] != '\n' {
			s.add(rest[:1])
		}
		return 2
	case s.quote != 0:
		s.add(s.line[i : i+1])
	default:
		return 0
	}
	return 1
}

// plain reads what is outside of quotes, in the same way
func (s *splitter) plain(i int) int {
	c, rest := s.line[i], s.line[i+1:]
	switch {
	case c == '`', c == '$', c == '\\':
		return 0 // refused already
	case c == ' ' || c == '\t':
		s.end()
	case strings.IndexByte(";|&\n", c) >= 0:
		s.end()
		if strings.TrimLeft(rest, " \t\n;|&") != "" {
			s.words = nil
		}
	case strings.IndexByte("()<>", c) >= 0, !s.started && strings.IndexByte("{}#", c) >= 0:
		return 0
	case c == '~' && (!s.started || assignment.FindString(s.word.String()) == s.word.String()) && (rest == "" || strings.IndexByte("/ ", rest[0]) >= 0):
		s.add(os.Getenv("HOME"))
	default:
		s.add(s.line[i : i+1])
	}
	return 1
}

// variableAt reads the name of the variable text starts with, after the
// dollar, and how long it is there. No length means that it is not one.
func variableAt(text string) (name string, length int) {
	if inside, ok := strings.CutPrefix(text, "{"); ok {
		name, _, closed := strings.Cut(inside, "}")
		if !closed || !assignment.MatchString(name+"=") {
			return "", 0
		}
		return name, len(name) + 2
	}
	for length < len(text) && assignment.MatchString(text[:length+1]+"=") {
		length++
	}
	return text[:length], length
}

// nativeCommand returns the command whose native completion an alias can
// borrow, with the arguments the alias gives it ("git checkout"), or "" when a
// word is not plain text for bash, zsh and fish alike: a subshell, a quoted
// path with a space, a variable. "" leaves completion to dirvana alone.
func nativeCommand(cmd string) string {
	words := strings.Fields(cmd)
	for i, word := range words {
		if name := strings.TrimLeft(word, "-"); name != "" && !isCommandName(name) || i == 0 && word[0] == '-' {
			return ""
		}
	}
	return strings.Join(words, " ")
}
