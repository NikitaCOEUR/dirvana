package version

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFromModule(t *testing.T) {
	for module, want := range map[string]string{
		"v0.13.0":                               "0.13.0",
		"v0.12.1-0.20261230162733-8c33dbf148b6": "0.12.1-0.20261230162733-8c33dbf148b6",
		"(devel)":                               unset,
		"":                                      unset,
	} {
		assert.Equal(t, want, fromModule(module), module)
	}
}
