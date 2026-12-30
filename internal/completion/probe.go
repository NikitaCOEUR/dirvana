package completion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Detecting a protocol means running the tool, and an alias can point to
// any command: "mk: mkdir -p" made "mk <TAB>" create a "__complete"
// directory, and an alias to make or to a deploy script ran it on every
// TAB. A tool that speaks one of these protocols is a compiled program that
// carries the protocol's keyword, so its file is read first and only the
// probes whose keyword it holds are run. Wrapper scripts are left out:
// their configuration names the real tool with "completion:".

// prober is implemented by the completers whose detection runs the tool
type prober interface {
	// probeMarker is a string the binary of any tool speaking the
	// completer's protocol contains
	probeMarker() string
}

// aquaProxy is the binary aqua links every tool it manages to
const aquaProxy = "aqua-proxy"

// versionManagers maps the binary a version manager links every tool it
// manages to, to the command naming the real binary of a tool - "" for that
// binary itself, which then need not be on $PATH (mise recommends putting
// only its shims there). The manager picks the version from the
// configuration of the current directory, so the link says nothing about
// the tool.
var versionManagers = map[string]string{
	aquaProxy: "aqua", // ~/.local/share/aquaproj-aqua/bin/<tool> -> aqua-proxy
	"mise":    "",     // ~/.local/share/mise/shims/<tool> -> mise
}

// scanChunkSize is how much of a binary is searched at a time: tools weigh
// up to a hundred megabytes, and reading one whole into memory on a TAB
// is not an option
const scanChunkSize = 1 << 20

// nativeMagics are the first bytes of the executable formats a compiled
// tool comes in: ELF, then Mach-O 32 and 64-bit in both byte orders, and
// the universal (fat) Mach-O
var nativeMagics = [][]byte{
	{0x7f, 'E', 'L', 'F'},
	{0xfe, 0xed, 0xfa, 0xce},
	{0xce, 0xfa, 0xed, 0xfe},
	{0xfe, 0xed, 0xfa, 0xcf},
	{0xcf, 0xfa, 0xed, 0xfe},
	{0xca, 0xfe, 0xba, 0xbe},
}

// inspectTool returns the absolute path the probes run tool by, and which of markers
// the binary behind it contains. None are found when the tool cannot be
// resolved to a native binary.
func inspectTool(ctx context.Context, tool string, markers []string) (string, map[string]bool) {
	path, binary, err := resolveTool(ctx, tool)
	if err != nil {
		return "", nil
	}
	found, err := scanMarkers(binary, markers)
	if err != nil {
		return "", nil
	}
	return path, found
}

// resolveTool returns the absolute path tool runs by and the file that
// actually executes behind it
func resolveTool(ctx context.Context, tool string) (path, binary string, err error) {
	if path, err = exec.LookPath(tool); err != nil {
		return "", "", err
	}
	// The probes run in another directory, where a relative path would
	// name something else
	if path, err = filepath.Abs(path); err != nil {
		return "", "", err
	}
	if binary, err = filepath.EvalSymlinks(path); err != nil {
		return "", "", err
	}
	name := filepath.Base(tool)
	manager, managed := versionManagers[filepath.Base(binary)]
	if !managed || name == filepath.Base(binary) {
		return path, binary, nil
	}

	if manager == "" {
		manager = binary
	}
	// A project can bring a link to a script it calls mise
	if manager, err = exec.LookPath(manager); err != nil {
		return "", "", err
	}
	if !isCompiled(manager) {
		return "", "", fmt.Errorf("%s is not a compiled program", manager)
	}
	// Run in the current directory, whose configuration picks the version
	out, err := execWithTimeout(ctx, manager, "which", name)
	if err != nil {
		return "", "", err
	}
	if binary, err = filepath.EvalSymlinks(strings.TrimSpace(string(out))); err != nil {
		return "", "", err
	}
	// The probes run the real binary: run through the link from their
	// empty directory, the manager would look the tool up without the
	// project's configuration, and fail for a tool only that declares
	return binary, binary, nil
}

// scanMarkers reports which of markers the native binary at path contains.
// Anything else - a script, a text file - contains none.
func scanMarkers(path string, markers []string) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	// Consecutive chunks share the longest marker's length minus one, so
	// that a marker cut by a chunk boundary is still found whole
	overlap := 0
	for _, m := range markers {
		overlap = max(overlap, len(m)-1)
	}

	found := make(map[string]bool, len(markers))
	buf := make([]byte, scanChunkSize+overlap)
	kept := 0
	for first := true; ; first = false {
		n, err := io.ReadFull(f, buf[kept:kept+scanChunkSize])
		end := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !end {
			return nil, err
		}
		window := buf[:kept+n]
		if first && !isNativeBinary(window) {
			return found, nil
		}

		for _, m := range markers {
			if !found[m] && bytes.Contains(window, []byte(m)) {
				found[m] = true
			}
		}
		if end || len(found) == len(markers) {
			return found, nil
		}

		kept = min(overlap, len(window))
		copy(buf, window[len(window)-kept:])
	}
}

// isCompiled is isNativeFile, for tests to have scripts as managers
var isCompiled = isNativeFile

// isNativeFile reports whether the file at path is a compiled executable
func isNativeFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 4)
	_, err = io.ReadFull(f, head)
	return err == nil && isNativeBinary(head)
}

// isNativeBinary reports whether data starts like a compiled executable
func isNativeBinary(data []byte) bool {
	for _, magic := range nativeMagics {
		if bytes.HasPrefix(data, magic) {
			return true
		}
	}
	return false
}
