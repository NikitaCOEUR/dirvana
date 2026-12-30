package tui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEscape_ShowsWhatLooksEmpty(t *testing.T) {
	assert.Equal(t, `a\u00a0b\u2800\u3164`, Escape("a\u00a0b\u2800\u3164"))
	assert.Equal(t, "ls [5000 spaces] ; evil", Escape("ls"+strings.Repeat(" ", 5000)+"; evil"))
	indented := strings.Repeat(" ", maxBlanks) + "ls  -l "
	assert.Equal(t, indented, Escape(indented))
}
