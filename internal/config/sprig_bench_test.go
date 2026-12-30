package config

import (
	"testing"
)

func BenchmarkExpandTemplate_SingleCall(b *testing.B) {
	vars := templateVars("/tmp/test")
	for b.Loop() {
		_, _ = expandTemplate("hello {{.DIRVANA_DIR}}", vars)
	}
}

// BenchmarkDecode_Realistic decodes a config shaped like a real one:
// mostly plain commands, a couple of templates.
func BenchmarkDecode_Realistic(b *testing.B) {
	templates := []string{
		"git", "git status", "kubectl", "kubecolor",
		"helm", "packer", "task", "terraform",
		"echo hello {{.DIRVANA_DIR}}", "{{.USER_WORKING_DIR}}/bin",
	}
	aliases := map[string]any{}
	for i, t := range templates {
		aliases[string(rune('a'+i))] = t
	}
	for b.Loop() {
		d := &decoder{vars: templateVars("/tmp/test")}
		if _, err := d.decode(map[string]any{"aliases": aliases}); err != nil {
			b.Fatal(err)
		}
	}
}
