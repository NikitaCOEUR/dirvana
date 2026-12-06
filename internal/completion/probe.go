package completion

import (
	"bytes"
	"context"
	"errors"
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

// aquaProxy is the binary aqua links every tool it manages to. It picks the
// real binary from the aqua configuration of the current directory, so the
// link says nothing about the tool.
const aquaProxy = "aqua-proxy"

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
	if filepath.Base(binary) != aquaProxy {
		return path, binary, nil
	}

	// Run in the current directory, whose aqua.yaml picks the version
	out, err := execWithTimeout(ctx, "aqua", "which", filepath.Base(tool))
	if err != nil {
		return "", "", err
	}
	if binary, err = filepath.EvalSymlinks(strings.TrimSpace(string(out))); err != nil {
		return "", "", err
	}
	// The probes run the real binary: run through the proxy from their
	// empty directory, aqua would look the tool up without the project's
	// aqua.yaml, and fail for a tool only that file declares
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

// isNativeBinary reports whether data starts like a compiled executable
func isNativeBinary(data []byte) bool {
	for _, magic := range nativeMagics {
		if bytes.HasPrefix(data, magic) {
			return true
		}
	}
	return false
}
