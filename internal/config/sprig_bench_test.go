package config

import (
	"testing"
)

func BenchmarkExpandTemplate_SingleCall(b *testing.B) {
	vars := (&Config{ConfigDir: "/tmp/test"}).templateVars()
	for b.Loop() {
		expandTemplate("hello {{.DIRVANA_DIR}}", vars)
	}
}

// BenchmarkExpandVars_Realistic expands a config shaped like a real one:
// mostly plain commands, a couple of templates.
func BenchmarkExpandVars_Realistic(b *testing.B) {
	templates := []string{
		"git", "git status", "kubectl", "kubecolor",
		"helm", "packer", "task", "terraform",
		"echo hello {{.DIRVANA_DIR}}", "{{.USER_WORKING_DIR}}/bin",
	}
	for b.Loop() {
		cfg := &Config{ConfigDir: "/tmp/test", Aliases: map[string]interface{}{}}
		for i, t := range templates {
			cfg.Aliases[string(rune('a'+i))] = t
		}
		cfg.ExpandVars()
	}
}
