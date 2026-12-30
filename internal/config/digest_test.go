package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConfig_Digest(t *testing.T) {
	build := func(change func(*Config)) string {
		c := newConfig()
		c.Aliases["a"] = AliasConfig{Command: "x", When: &When{File: "f"}}
		c.Functions["f"] = "y"
		c.Env["E"] = EnvVar{Value: "z"}
		change(c)
		return c.Digest()
	}
	base := build(func(*Config) {})
	assert.Equal(t, base, build(func(*Config) {}))
	for name, change := range map[string]func(*Config){
		"alias":     func(c *Config) { c.Aliases["a"] = AliasConfig{Command: "x"} },
		"condition": func(c *Config) { c.Aliases["a"] = AliasConfig{Command: "x", When: &When{File: "g"}} },
		"function":  func(c *Config) { c.Functions["f"] = "other" },
		"variable":  func(c *Config) { c.Env["E"] = EnvVar{Value: "other"} },
		"command":   func(c *Config) { c.Env["E"] = EnvVar{Sh: "z"} },
	} {
		assert.NotEqual(t, base, build(change), name)
	}
}
