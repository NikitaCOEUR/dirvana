package completion

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/NikitaCOEUR/dirvana/internal/trace"
)

// Engine orchestrates multiple completion strategies
type Engine struct {
	completers      []Completer
	detectionCache  *DetectionCache
	completerByName map[string]Completer
}

// NewEngine creates a new completion engine with all strategies
func NewEngine(cacheDir string) *Engine {
	flag := NewFlagCompleter()
	cobra := NewCobraCompleter()
	env := NewEnvCompleter()
	script := NewScriptCompleter(cacheDir)

	// Load detection cache
	detectionCache := NewDetectionCache(filepath.Join(cacheDir, "completion-detection.json"))

	return &Engine{
		completers: []Completer{
			cobra,  // Try Cobra first (kubectl, helm, etc.) - most specific
			flag,   // Then flag-based (dirvana, and other Go CLI tools)
			env,    // Then env-based (terraform, consul, vault, nomad, etc.)
			script, // Finally script-based (git, docker, systemctl, etc.)
		},
		detectionCache: detectionCache,
		completerByName: map[string]Completer{
			"Flag":   flag,
			"Cobra":  cobra,
			"Env":    env,
			"Script": script,
		},
	}
}

// completerResult holds the result of a parallel completer attempt
type completerResult struct {
	completer   Completer
	suggestions []Suggestion
}

// Complete tries all completers in parallel and returns the first successful result
func (e *Engine) Complete(tool string, args []string) (*Result, error) {
	ctx := context.Background()
	defer trace.Region(ctx, "Engine.Complete")()

	// Check if we already know which completer works for this tool
	if cachedType := e.detectionCache.Get(tool); cachedType != "" {
		if completer, ok := e.completerByName[cachedType]; ok {
			var suggestions []Suggestion
			var err error
			trace.WithRegion(ctx, "completer.Complete(cached:"+cachedType+")", func() {
				suggestions, err = completer.Complete(ctx, tool, args)
			})
			if err == nil {
				// An answer confirms the detection: keep it from expiring
				// while the tool is in use
				if len(suggestions) > 0 {
					e.detectionCache.Set(tool, cachedType)
					_ = e.detectionCache.Save()
				}
				// Return immediately, even with empty suggestions
				return &Result{
					Suggestions: suggestions,
					Source:      cachedType + " (cached)",
				}, nil
			}
		}
	}

	// Launch all completers in parallel. Cancelling kills the tool runs of
	// the probes that lost the race once one of them has answered.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	resultChan := make(chan completerResult, len(e.completers))
	var wg sync.WaitGroup

	// Start a goroutine for each completer
	for _, completer := range e.completers {
		wg.Add(1)
		go func(c Completer) {
			defer wg.Done()

			// Check if this completer supports the tool
			if !c.Supports(ctx, tool, args) {
				return
			}

			// Try to complete
			suggestions, err := c.Complete(ctx, tool, args)
			if err != nil {
				return
			}

			// The buffer holds one result per completer, so this never
			// blocks; racing it against the deadline in a select dropped
			// late answers at random
			resultChan <- completerResult{completer: c, suggestions: suggestions}
		}(completer)
	}

	// Close channel when all goroutines are done
	go func() {
		wg.Wait()
		close(resultChan)
	}()

	// Wait for the first completer that actually produced suggestions.
	// An empty result must not shadow a slower but richer completer
	// (e.g. a stub bash-completion script racing ahead of kubectl's own
	// __complete protocol), so empty results only win when every
	// completer came back empty — and they are never cached, since they
	// prove nothing about which protocol the tool speaks.
	var emptySource string
	for result := range resultChan {
		if len(result.suggestions) == 0 {
			if emptySource == "" {
				emptySource = getCompleterType(result.completer)
			}
			continue
		}

		source := getCompleterType(result.completer)
		e.detectionCache.Set(tool, source)
		_ = e.detectionCache.Save()

		cancel()

		// Wait for all goroutines to finish cleanup
		// This ensures subprocesses are terminated and files are closed
		// before we return, preventing test cleanup issues
		wg.Wait()

		return &Result{
			Suggestions: result.suggestions,
			Source:      source,
		}, nil
	}

	if emptySource != "" {
		return &Result{
			Suggestions: []Suggestion{},
			Source:      emptySource,
		}, nil
	}

	// No completer supported this tool
	return &Result{
		Suggestions: []Suggestion{},
		Source:      "none",
	}, nil
}

// HasCachedDetection returns true if we have a valid cached detection for this tool
// This can be used to skip expensive checks like LookPath
func (e *Engine) HasCachedDetection(tool string) bool {
	return e.detectionCache.Get(tool) != ""
}

// Filter applies prefix filtering to suggestions
func (e *Engine) Filter(suggestions []Suggestion, prefix string) []Suggestion {
	if prefix == "" {
		return suggestions
	}

	var filtered []Suggestion
	for _, s := range suggestions {
		if strings.HasPrefix(s.Value, prefix) {
			filtered = append(filtered, s)
		}
	}

	return filtered
}

func getCompleterType(completer Completer) string {
	source := fmt.Sprintf("%T", completer)
	source = strings.TrimPrefix(source, "*completion.")
	source = strings.TrimSuffix(source, "Completer")
	return source
}
