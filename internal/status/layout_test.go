package status

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The whole report as it is read, columns included
func TestRender_Layout(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	data := emptyData()
	data.Shell, data.HookInstalled, data.HasAnyConfig = "bash", true, true
	data.HookFile, data.RCFile = "/home/me/.config/dirvana/hook-bash.sh", "/home/me/.bashrc"
	data.LocalConfigs = []FileInfo{
		{Path: "/home/me/p/.dirvana.yml", Authorized: true, Loaded: true},
		{Path: "/home/me/p/a b/.dirvana.yml"},
		{Path: "/home/me/p/sub/.dirvana.yml"},
	}
	data.Aliases = map[string]AliasInfo{"k": {Command: "kubectl"}, "tf": {Command: "task tf"}}
	data.CompletionOverrides = map[string]string{"tf": "terraform"}
	data.EnvStatic = map[string]string{"A": "1", "B": "2"}
	data.CacheTotalEntries, data.CacheValid = 1, true
	data.EnvLists = map[string][]string{"PATH": {"/nonexistent/bin"}}
	data.CompletionRegistry = &CompletionRegistryInfo{Path: "/home/me/registry.yml", Size: 2048, ToolsCount: 3}

	out := Render(data)
	_, body, _ := strings.Cut(out, "╯\n\n")
	assert.Equal(t, `📝  Config  3 files
   ~/p/.dirvana.yml      loaded
   ~/p/a b/.dirvana.yml  not authorized
   ~/p/sub/.dirvana.yml  not authorized
      to load it, run: dirvana allow '/home/me/p/a b'
      to load it, run: dirvana allow ~/p/sub

🔗  Aliases  2 aliases
   k   kubectl
   tf  task tf  ⇥ terraform

🌍  Environment  3 variables
   A     1
   B     2
   PATH  adds in front:
      /nonexistent/bin (missing)

💾  Cache  1 entry, 0 B, this directory up to date
   Entries         1
   Size            0 B
   This directory  up to date, generated 0001-01-01 00:00

🔄  Completion  nothing detected yet
             no command probed yet; detection happens on first completion
   Registry  3 tools available

📁  Paths  cache, auth and completion files
   Cache         /test/cache.json
   Auth          /test/auth.json
   Hook          ~/.config/dirvana/hook-bash.sh
   Shell config  ~/.bashrc
   Registry      ~/registry.yml  2.0 KB`, body)
}

// Where the room is short, the note is what stays whole
func TestRenderRows_Widths(t *testing.T) {
	rows := []Row{
		{Key: "k", Value: "kubectl --context production", Note: "approved"},
		{Key: "terraform", Value: "task"},
		{Value: "when the file marker.txt is there", Detail: true},
	}
	for width, want := range map[int]string{
		0: `
   k          kubectl --context production  approved
   terraform  task
      when the file marker.txt is there`,
		40: `
   k          kubectl --con…  approved
   terraform  task
      when the file marker.txt is there`,
		30: `
   k          kub…  approved
   terraform  task
      when the file marker.tx…`,
		20: `
   k        approved
   terr…  task
      when the file…`,
	} {
		assert.Equal(t, want, "\n"+strings.Join(RenderRows(rows, width), "\n"), "width %d", width)
	}
}

// No line is wider than the terminal: it would take two, and push the top of
// the view out of the screen
func TestTUI_Screen(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 40, 12
	screen := func() string {
		_, body, _ := strings.Cut(m.render(), "╯\n\n")
		return body
	}
	assert.Equal(t, `› ▾ 📝  Config  1 file
     /test/dir/.dirvana.yml  loaded
  ▾ 🔗  Aliases  2 aliases
     k   kubectl

↑↓ move · → unfold · ← fold · a all ·…
`, screen())
	press(m, "G")
	assert.Equal(t, `     tf  terraform
  ▸ 🌍  Environment  1 variable
  ▸ 💾  Cache  0 entries, 0 B, this di…
› ▸ 📁  Paths  cache, auth and complet…

↑↓ move · → unfold · ← fold · a all ·…
`, screen())
	// Again with room for it all, nothing stays scrolled away
	m.height = 40
	assert.Equal(t, `  ▾ 📝  Config  1 file
     /test/dir/.dirvana.yml  loaded
  ▾ 🔗  Aliases  2 aliases
     k   kubectl
     tf  terraform
  ▸ 🌍  Environment  1 variable
  ▸ 💾  Cache  0 entries, 0 B, this di…
› ▸ 📁  Paths  cache, auth and complet…

↑↓ move · → unfold · ← fold · a all ·…
`, screen())

	// The help says there is more only where there is
	m.width = 80
	assert.NotContains(t, screen(), "pgup/pgdn")
	m.height = 12
	assert.Contains(t, screen(), "q quit · pgup/pgdn scroll\n")
}
