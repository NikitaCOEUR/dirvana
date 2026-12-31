package completion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testToolEnv makes the test binary act as a tool (see actAsTool). It is a
// native binary carrying every protocol marker, which is what the engine
// agrees to probe.
const testToolEnv = "DIRVANA_TEST_TOOL"

// ranFile is what the test tool leaves in its directory when run any other
// way than through __complete
const ranFile = "tool-ran"

func init() {
	if mode := os.Getenv(testToolEnv); mode != "" {
		actAsTool(mode, os.Args[1:])
		os.Exit(0)
	}
}

// actAsTool answers __complete with one suggestion describing the
// directory it runs in. Run any other way, it leaves ranFile behind, or in
// "hang" mode hangs as an interactive tool would.
func actAsTool(mode string, args []string) {
	switch {
	case len(args) > 0 && args[0] == "__complete":
		wd, _ := os.Getwd()
		fmt.Printf("alpha\t%s\n:4\n", wd)
	case mode == "hang":
		time.Sleep(5 * time.Second)
	default:
		_ = os.WriteFile(ranFile, nil, 0o600)
	}
}

// installTestTool puts on the PATH a tool named name that is the test
// binary acting in mode, and returns the directory it lives in
func installTestTool(t *testing.T, name, mode string) string {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(exe, filepath.Join(bin, name)))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(testToolEnv, mode)
	// A race-enabled binary otherwise lingers a second on exit, which would
	// pass for a slow tool
	t.Setenv("GORACE", strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
	return bin
}

// enterTempDir moves the test into an empty directory and returns its path
// as the processes started from it see it
func enterTempDir(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	require.NoError(t, err)
	return wd
}

func TestEngine_Complete_DoesNotRunToolsWithoutMarkers(t *testing.T) {
	// Detection used to run whatever the alias pointed to: "mk: mkdir -p"
	// made "mk <TAB>" create a "__complete" directory, and an alias to a
	// deploy script ran the deployment on every TAB
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Skip("mkdir not found")
	}
	script := filepath.Join(t.TempDir(), "deploy.sh")
	// A script naming the protocols is still only a script
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n"+
		"# __complete COMP_LINE generate-shell-completion\n"+
		"touch "+ranFile+"\n"), 0o755))

	tests := []struct {
		name string
		tool string
		left string
	}{
		{name: "native binary", tool: mkdir, left: "__complete"},
		{name: "script", tool: script, left: ranFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wd := enterTempDir(t)

			_, err := NewEngine(t.TempDir()).Complete(tt.tool, []string{""})
			require.NoError(t, err)

			assert.NoFileExists(t, filepath.Join(wd, tt.left))
			assert.NoDirExists(t, filepath.Join(wd, tt.left))
		})
	}
}

func TestEngine_Complete_ProbesRunOutsideTheCurrentDirectory(t *testing.T) {
	// A binary may carry a marker without speaking the protocol: what its
	// probes do is kept away from the user's directory, while the
	// completion itself still runs there
	installTestTool(t, "faketool", "cobra")
	wd := enterTempDir(t)

	result, err := NewEngine(t.TempDir()).Complete("faketool", []string{""})
	require.NoError(t, err)

	assert.Equal(t, "Cobra", result.Source)
	assert.Equal(t, []Suggestion{{Value: "alpha", Description: wd}}, result.Suggestions)
	assert.NoFileExists(t, filepath.Join(wd, ranFile))
}

// installAquaTool puts on the PATH a tool named faketool the way aqua
// does: a link to aqua-proxy, which runs target only from a directory with
// an aqua.yaml declaring it (as for a tool a project pins), and an aqua command whose
// "which" answers which - or fails when which is empty. It returns the
// file where aqua logs the directory of each call.
func installAquaTool(t *testing.T, target, which string) string {
	t.Helper()
	allowScriptManagers(t)
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "aqua.log")
	answer := "exit 1"
	if which != "" {
		answer = "echo " + which
	}
	writeScript(t, filepath.Join(bin, "aqua"), "[ \"$1\" = which ] || exit 1\npwd >> "+log+"\n"+answer)
	writeScript(t, filepath.Join(bin, aquaProxy), "[ -f aqua.yaml ] || exit 1\nexec "+target+" \"$@\"")
	require.NoError(t, os.Symlink(aquaProxy, filepath.Join(bin, "faketool")))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// allowScriptManagers has scripts stand for version managers, which are
// compiled programs
func allowScriptManagers(t *testing.T) {
	t.Helper()
	was := isCompiled
	isCompiled = func(string) bool { return true }
	t.Cleanup(func() { isCompiled = was })
}

// A project can bring a link to a script of its own called mise
func TestInspectTool_RunsNoScriptAsManager(t *testing.T) {
	dir := enterTempDir(t)
	writeScript(t, "mise", "touch "+filepath.Join(dir, "canary"))
	require.NoError(t, os.Symlink("mise", "tool"))

	_, markers := inspectTool(t.Context(), "./tool", []string{"__complete"})
	assert.Empty(t, markers)
	assert.NoFileExists(t, "canary")
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755))
}

// aquaCalls returns the directories aqua was called from
func aquaCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Fields(string(data))
}

func TestEngine_Complete_AquaTool(t *testing.T) {
	// aqua links every tool to aqua-proxy: the binary to inspect is the
	// one aqua runs for the current directory
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Skip("mkdir not found")
	}

	t.Run("speaks a protocol", func(t *testing.T) {
		target := filepath.Join(installTestTool(t, "faketool", "cobra"), "faketool")
		log := installAquaTool(t, target, target)
		wd := enterTempDir(t)
		// Only the project declares the tool: the probe, which runs away
		// from the project, has to run the binary aqua resolved
		require.NoError(t, os.WriteFile(filepath.Join(wd, "aqua.yaml"), nil, 0o644))

		result, err := NewEngine(t.TempDir()).Complete("faketool", []string{""})
		require.NoError(t, err)

		assert.Equal(t, "Cobra", result.Source)
		assert.Equal(t, []string{wd}, aquaCalls(t, log), "aqua asked once per detection, from the current directory")
	})

	t.Run("speaks none", func(t *testing.T) {
		installAquaTool(t, mkdir, mkdir)
		wd := enterTempDir(t)

		_, err := NewEngine(t.TempDir()).Complete("faketool", []string{""})
		require.NoError(t, err)

		assert.NoDirExists(t, filepath.Join(wd, "__complete"))
	})

	t.Run("unknown to aqua", func(t *testing.T) {
		target := filepath.Join(installTestTool(t, "faketool", "cobra"), "faketool")
		installAquaTool(t, target, "")
		wd := enterTempDir(t)

		result, err := NewEngine(t.TempDir()).Complete("faketool", []string{""})
		require.NoError(t, err)

		assert.NotEqual(t, "Cobra", result.Source)
		assert.NoFileExists(t, filepath.Join(wd, ranFile))
	})

	t.Run("cached detection inspects nothing", func(t *testing.T) {
		target := filepath.Join(installTestTool(t, "faketool", "cobra"), "faketool")
		log := installAquaTool(t, target, target)
		wd := enterTempDir(t)
		require.NoError(t, os.WriteFile(filepath.Join(wd, "aqua.yaml"), nil, 0o644))
		cacheDir := t.TempDir()
		data, err := json.Marshal(map[string]CacheEntry{"faketool": {Version: detectionVersion, CompleterType: "Cobra", Timestamp: time.Now(), File: toolFile("faketool")}})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(detectionCachePath(cacheDir), data, 0o600))

		result, err := NewEngine(cacheDir).Complete("faketool", []string{""})
		require.NoError(t, err)

		assert.Equal(t, "Cobra (cached)", result.Source)
		assert.Empty(t, aquaCalls(t, log))
	})
}

// ./run may be a program of one project and a script of the next: what was
// learned about the first must not have the second run on a TAB
func TestEngine_Complete_SameNameAnotherFile(t *testing.T) {
	program := installTestTool(t, "run", "cobra")
	script := enterTempDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(script, "run"), []byte("#!/bin/sh\ntouch "+ranFile+"\n"), 0o755))
	cacheDir := t.TempDir()

	t.Chdir(program)
	result, err := NewEngine(cacheDir).Complete("./run", []string{""})
	require.NoError(t, err)
	require.Equal(t, "Cobra", result.Source)

	t.Chdir(script)
	result, err = NewEngine(cacheDir).Complete("./run", []string{""})
	require.NoError(t, err)
	assert.Empty(t, result.Suggestions)
	assert.NoFileExists(t, filepath.Join(script, ranFile))
}

func TestScanMarkers(t *testing.T) {
	elf := []byte{0x7f, 'E', 'L', 'F'}
	machO := []byte{0xcf, 0xfa, 0xed, 0xfe}
	// Puts the marker across the boundary between the first two chunks
	straddling := concat(elf, make([]byte, scanChunkSize-len(elf)-3), []byte("__complete"))

	tests := []struct {
		name    string
		content []byte
		want    map[string]bool
	}{
		{name: "ELF", content: concat(elf, []byte("..COMP_LINE..")), want: map[string]bool{"COMP_LINE": true}},
		{name: "Mach-O", content: concat(machO, []byte("__complete")), want: map[string]bool{"__complete": true}},
		{name: "marker across chunks", content: straddling, want: map[string]bool{"__complete": true}},
		{name: "script", content: []byte("#!/bin/sh\n__complete COMP_LINE\n"), want: map[string]bool{}},
		{name: "empty", content: nil, want: map[string]bool{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tool")
			require.NoError(t, os.WriteFile(path, tt.content, 0o755))

			found, err := scanMarkers(path, []string{"__complete", "COMP_LINE", "generate-shell-completion"})
			require.NoError(t, err)
			assert.Equal(t, tt.want, found)
		})
	}
}

func concat(parts ...[]byte) []byte {
	return bytes.Join(parts, nil)
}

// mise links its shims to its own binary, which carries none of the
// markers: the binary to inspect and probe is the one mise names
func TestEngine_Complete_MiseTool(t *testing.T) {
	allowScriptManagers(t)
	target := filepath.Join(installTestTool(t, "faketool", "cobra"), "faketool")
	bin := t.TempDir()
	// Called by a shim's name, mise runs that tool; called as mise, it
	// answers which
	writeScript(t, filepath.Join(bin, "mise"), `case "$(basename "$0")" in
mise) [ "$1" = which ] && echo `+target+` ;;
*) exec `+target+` "$@" ;;
esac`)
	// Only the shims on $PATH, as mise recommends: mise itself lives
	// elsewhere, under the name the shims point to
	shims := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(bin, "mise"), filepath.Join(shims, "faketool")))
	t.Setenv("PATH", shims+string(os.PathListSeparator)+os.Getenv("PATH"))
	enterTempDir(t)

	result, err := NewEngine(t.TempDir()).Complete("faketool", []string{""})
	require.NoError(t, err)
	assert.Equal(t, "Cobra", result.Source)
}
