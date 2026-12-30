package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Go ends the process when it is refused memory: nothing would be unloaded
func TestParse_RefusesWhatFillsTheMemory(t *testing.T) {
	big := `{{ $x := repeat 1000000 "a" }}`
	for name, template := range map[string]string{
		"doubling": `{{ $x := "aaaaaaaa" }}{{ range until 60 }}{{ $x = printf "%s%s" $x $x }}{{ end }}`,
		"quote":    `{{ $x := repeat 1000000 "a" }}{{ quote $x $x }}`,
		"replace":  big + `{{ replace "a" $x $x }}`,
		"join":     big + `{{ join $x (until 10000) }}`,
		"indent":   `{{ $x := repeat 1000000 "\n" }}{{ indent 10000 $x }}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := parse("/x/.dirvana.yml", []byte("aliases: {x: '"+template+"'}\n"))
			require.ErrorContains(t, err, "refused")
		})
	}

	cfg, problems, err := parse("/x/.dirvana.yml", []byte(`aliases: {x: '{{ list "a" "b" | join "," | replace "a" "c" | indent 1 }}'}`))
	require.NoError(t, err)
	assert.Empty(t, problems)
	assert.Equal(t, " c,b", cfg.Aliases["x"].Command)
}

// The time is for all the configs of a directory, not for each
func TestLoader_SharesTheTime(t *testing.T) {
	loader := New()
	start := time.Now()
	for _, name := range []string{"a", "b", "c"} {
		path := filepath.Join(t.TempDir(), name+".yml")
		content := `env: {A: "{{ range until 9999 }}{{ range until 9999 }}{{ end }}{{ end }}"}`
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		_, err := loader.Load(path)
		require.ErrorIs(t, err, errTooSlow)
	}
	assert.Less(t, time.Since(start), 2*parseTimeout)
}

// Hashes of 64 bits let one prepare two definitions that share theirs, and
// swap them without a notice
func TestChanges_ComparesWholeHashes(t *testing.T) {
	const start = "0123456789abcdef"
	assert.Empty(t, Changes(map[string]string{"env/A": start}, map[string]string{"env/A": start + "00"}), "recorded by an older version")
	assert.Equal(t, []string{"~ env/A"}, Changes(map[string]string{"env/A": start + "11"}, map[string]string{"env/A": start + "00"}))
	assert.Equal(t, []string{"~ env/A"}, Changes(map[string]string{"env/A": ""}, map[string]string{"env/A": start + "00"}))
}
