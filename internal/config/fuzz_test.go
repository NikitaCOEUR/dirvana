package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// FuzzLoad gives any file to everything that reads a config, as does a cd
// into a directory someone else wrote
func FuzzLoad(f *testing.F) {
	for _, seed := range []string{
		"aliases: {g: git, t: {command: task, completion: go, when: {any: [{file: a}, {var: B}]}, else: make}}\nlocal_only: true",
		"functions: {f: 'echo $1'}\nenv: {A: b, B: {sh: pwd}, C: {value: '{{ .DIRVANA_DIR | base }}'}, PATH: {prepend: [bin, /x]}, N: 8080}",
		"a: &a [x]\nb: &b [*a, *a]\naliases: {c: *b}\nenv:\n  <<: {A: 1}\n  P: &p 80\n  Q: *p",
		`{"aliases":{"a":"b"},"env":{"A":{"sh":"x"}},"ignore_global":true}`,
		"local_only = true\n[aliases]\na = 'b'\n[env.PATH]\nprepend = ['bin']",
		"env: {DIRVANA_X: a, 'A;b': c, D: '{{ range until 9 }}x{{ end }}'}", "\x00", "[]", "- a", "null", "aliases:\nAliases: {a: b}",
	} {
		for i := range SupportedConfigNames {
			f.Add([]byte(seed), byte(i))
		}
	}
	f.Fuzz(func(t *testing.T, data []byte, kind byte) {
		path := filepath.Join(t.TempDir(), SupportedConfigNames[int(kind)%len(SupportedConfigNames)])
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		result, err := Validate(path)
		if err != nil {
			t.Fatalf("validate could not answer: %v", err)
		}
		cfg, err := New().Load(path)
		if result.Valid && err != nil {
			t.Fatalf("valid, yet not loaded: %v", err)
		}
		if _, defErr := Definitions(path); err == nil && defErr != nil {
			t.Fatalf("loaded, yet nothing can tell what it defines: %v", defErr)
		}
		if spent := time.Since(start); spent > 10*time.Second {
			t.Fatalf("took %s", spent)
		}
		if err != nil {
			return
		}

		again, err := New().Load(path)
		if err != nil || again.Digest() != cfg.Digest() {
			t.Fatalf("loaded twice, with two results: %v", err)
		}
		cfg.GetEnvVars()
		cfg.Lists()
		cfg.ShPrefixes()
		cfg.SelfReferencingEnv()
		Merge(cfg, again)
		// The names go unquoted into the code every shell evaluates
		for name := range cfg.Env {
			if strings.Trim(name, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_") != "" || strings.HasPrefix(name, "DIRVANA_") {
				t.Fatalf("variable %q", name)
			}
		}
		for _, name := range append(keys(cfg.Aliases), keys(cfg.Functions)...) {
			if name == "" || strings.ContainsAny(name, " \t\r\n\x00;&|<>()$`\\\"'*?[]{}#~=/") {
				t.Fatalf("command %q", name)
			}
		}
	})
}

func keys[V any](m map[string]V) []string {
	var names []string
	for name := range m {
		names = append(names, name)
	}
	return names
}
