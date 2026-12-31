package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUserEnviron(t *testing.T) {
	path, less := "/usr/bin", "less"
	state := State{Env: map[string]*string{"PATH": &path, "PAGER": &less, "NODE_OPTIONS": nil, "PLAIN": nil}}
	t.Setenv(StateVar, state.Value())
	t.Setenv("PATH", "/project/bin:/usr/bin")
	t.Setenv("PAGER", "./x")
	t.Setenv("NODE_OPTIONS", "--require ./x.js")
	t.Setenv("PLAIN", "project")

	got := UserEnviron()
	assert.Contains(t, got, "PATH=/usr/bin")
	assert.Contains(t, got, "PAGER=less")
	assert.Contains(t, got, "PLAIN=project")
	for _, entry := range got {
		assert.NotContains(t, entry, "NODE_OPTIONS=")
		assert.NotEqual(t, "PATH=/project/bin:/usr/bin", entry)
		assert.NotEqual(t, "PAGER=./x", entry)
	}
}
