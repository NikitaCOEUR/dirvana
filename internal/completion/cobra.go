package completion

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Cobra shell completion directives (from spf13/cobra)
const (
	ShellCompDirectiveError         = 1  // Error occurred
	ShellCompDirectiveNoSpace       = 2  // Don't add space after completion
	ShellCompDirectiveNoFileComp    = 4  // Don't suggest files
	ShellCompDirectiveFilterFileExt = 8  // Filter files by extension (suggestions are extensions)
	ShellCompDirectiveFilterDirs    = 16 // Only show directories
	ShellCompDirectiveKeepOrder     = 32 // Keep completion order
)

// cobraActiveHelpMarker starts the lines holding a message for the user
// rather than a candidate (cobra's activeHelpMarker)
const cobraActiveHelpMarker = "_activeHelp_"

// CobraCompleter handles completion for Cobra-based CLIs (kubectl, helm, etc.)
type CobraCompleter struct{}

// NewCobraCompleter creates a new Cobra completer
func NewCobraCompleter() *CobraCompleter {
	return &CobraCompleter{}
}

// Supports checks if the tool supports Cobra's __complete API
// We verify by checking for Cobra's directive format in the output
func (c *CobraCompleter) Supports(ctx context.Context, tool string, _ []string) bool {
	// Try calling tool __complete with empty arg (with timeout)
	output, err := execWithTimeout(ctx, tool, "__complete", "")

	// If command failed or returned nothing, doesn't support
	if err != nil || len(output) == 0 {
		return false
	}

	// Check if output contains a Cobra directive (line starting with ":")
	// Cobra always outputs a directive like ":4" or ":0" at the end
	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if len(line) > 1 && line[0] == ':' {
			// Verify it looks like a number after the colon
			if _, err := fmt.Sscanf(line, ":%d", new(int)); err == nil {
				return true
			}
		}
	}

	return false
}

// probeMarker is the hidden command Cobra adds to every program it builds
func (c *CobraCompleter) probeMarker() string { return "__complete" }

// Complete executes the tool's __complete command and parses the output
func (c *CobraCompleter) Complete(ctx context.Context, tool string, args []string) ([]Suggestion, error) {
	got, err := c.answer(ctx, tool, args)
	return got.suggestions, err
}

func (c *CobraCompleter) answer(ctx context.Context, tool string, args []string) (answer, error) {
	// Build the __complete command
	// tool __complete <args...>
	completeArgs := append([]string{"__complete"}, args...)

	output, err := execWithTimeout(ctx, tool, completeArgs...)
	if err != nil {
		return answer{}, err
	}

	suggestions, directive := parseCobraOutput(output)

	// Cobra's own scripts drop everything that comes with an error
	if directive&ShellCompDirectiveError != 0 {
		return answer{}, nil
	}

	// Handle directives that require file/directory completion
	if directive&ShellCompDirectiveFilterFileExt != 0 {
		// Suggestions are file extensions, list files matching those extensions
		return answer{suggestions: c.completeFilesWithExtensions(suggestions, args)}, nil
	}

	if directive&ShellCompDirectiveFilterDirs != 0 {
		// Only show directories
		return answer{suggestions: c.completeDirectories(args), noFiles: true}, nil
	}

	if directive&ShellCompDirectiveKeepOrder == 0 {
		sortSuggestions(suggestions)
	}
	if directive&ShellCompDirectiveNoSpace != 0 {
		for i := range suggestions {
			suggestions[i].NoSpace = true
		}
	}
	return answer{suggestions: suggestions, noFiles: directive&ShellCompDirectiveNoFileComp != 0}, nil
}

// parseCobraOutput parses Cobra completion output format:
// - Lines with format: "value\tdescription"
// - Lines starting with ":" are directives
// - Empty lines are ignored
// Returns suggestions and the directive value
func parseCobraOutput(output []byte) ([]Suggestion, int) {
	var filteredLines []string
	directive := 0
	lines := strings.Split(string(output), "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Parse Cobra directive (format: ":number")
		if strings.HasPrefix(line, ":") {
			if d, err := strconv.Atoi(strings.TrimPrefix(line, ":")); err == nil {
				directive = d
			}
			continue
		}

		// Skip help messages
		if strings.HasPrefix(line, cobraActiveHelpMarker) || strings.Contains(line, "Completion ended") || strings.Contains(line, "ShellCompDirective") {
			continue
		}

		filteredLines = append(filteredLines, line)
	}

	// Use common parser with description support
	filteredOutput := []byte(strings.Join(filteredLines, "\n"))
	return parseCompletionOutput(filteredOutput, true), directive
}

// completeFilesWithExtensions lists files matching the given extensions
// extensions are provided as suggestions (e.g., "json", "yaml", "yml")
func (c *CobraCompleter) completeFilesWithExtensions(extensionSuggestions []Suggestion, args []string) []Suggestion {
	// Extract extensions from suggestions
	extensions := make([]string, 0, len(extensionSuggestions))
	for _, s := range extensionSuggestions {
		ext := s.Value
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		extensions = append(extensions, ext)
	}

	// Directories are always kept, so the user can navigate into them
	return listPathCandidates(args, func(entry os.DirEntry) bool {
		return entry.IsDir() || slices.Contains(extensions, filepath.Ext(entry.Name()))
	})
}

// completeDirectories lists only directories
func (c *CobraCompleter) completeDirectories(args []string) []Suggestion {
	return listPathCandidates(args, os.DirEntry.IsDir)
}

// listPathCandidates lists the entries of the directory the word being
// completed points into, keeping the visible ones that start with what was
// typed of their name and that keep accepts: a hidden one once its dot is
// typed. Directories end with a slash.
func listPathCandidates(args []string, keep func(os.DirEntry) bool) []Suggestion {
	// The directory part stays as typed ("./", "a//"): the shell only takes
	// candidates that extend the word
	dir, prefix := "", ""
	if len(args) > 0 {
		word := args[len(args)-1]
		if strings.HasPrefix(word, "-") {
			// --filename=dir/f: only the value is a path
			_, word, _ = strings.Cut(word, "=")
		}
		dir, prefix = filepath.Split(word)
	}
	searchDir := dir
	if searchDir == "" {
		searchDir = "."
	}
	searchDir = expandHome(searchDir)

	entries, err := os.ReadDir(searchDir)
	if err != nil {
		return []Suggestion{} // Nothing to offer is not an error
	}

	var suggestions []Suggestion
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || (prefix == "" && strings.HasPrefix(name, ".")) {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			// What a link leads to decides, not the link
			if info, err := os.Stat(filepath.Join(searchDir, name)); err == nil {
				entry = linkedEntry{DirEntry: entry, isDir: info.IsDir()}
			}
		}
		if !keep(entry) {
			continue
		}

		fullPath := dir + name
		if entry.IsDir() {
			fullPath += "/"
		}
		suggestions = append(suggestions, Suggestion{Value: fullPath})
	}

	return suggestions
}

// expandHome returns the path ~/ stands for, as typed otherwise
func expandHome(path string) string {
	if below, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, below)
		}
	}
	return path
}

// linkedEntry is a symlink that answers IsDir for its target
type linkedEntry struct {
	os.DirEntry
	isDir bool
}

// IsDir reports whether the link leads to a directory
func (e linkedEntry) IsDir() bool { return e.isDir }
