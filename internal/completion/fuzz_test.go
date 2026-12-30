package completion

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzOutputs reads whatever a tool, or a damaged cache, answers
func FuzzOutputs(f *testing.F) {
	for _, seed := range []string{"get\tShow\n:4\n", ":36\n", ":99999999999999999999", "a:b\nc\\:d:e", `{"tools":{"a":{}}}`, "tools:\n  a: {bash: {url: x}}", "\x1b[0m\t\n\n"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(_ *testing.T, data []byte) {
		parseCobraOutput(data)
		parseFlagOutput(data)
		parseScriptOutput(data)
		parseCompletionOutput(data, true)
	})
}

// FuzzCaches reads damaged files where the caches should be
func FuzzCaches(f *testing.F) {
	f.Add([]byte(`{"/bin/ls":{"type":"cobra"}}`))
	f.Add([]byte("version: v1\ntools: {git: {bash: {url: https://x/y, sha256: ab}}}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		cache := NewDetectionCache(path)
		cache.Get("ls")
		cache.Set("ls", "cobra")
		_, _, _ = readRegistryFile(path)
	})
}
