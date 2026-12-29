package completion

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/NikitaCOEUR/dirvana/internal/trace"
)

// Engine orchestrates multiple completion strategies
type Engine struct {
	completers     []namedCompleter
	detectionCache *DetectionCache
}

// namedCompleter carries the name a completer is reported and cached under.
// The names are persisted in the detection cache, so they must not change.
type namedCompleter struct {
	name string
	Completer
}

// NewEngine creates a new completion engine with all strategies
func NewEngine(cacheDir string) *Engine {
	return &Engine{
		completers: []namedCompleter{
			{"Cobra", NewCobraCompleter()},           // kubectl, helm, etc. - most specific
			{"Flag", NewFlagCompleter()},             // dirvana, and other Go CLI tools
			{"Env", NewEnvCompleter()},               // terraform, consul, vault, nomad, etc.
			{"Script", NewScriptCompleter(cacheDir)}, // git, docker, systemctl, etc.
		},
		detectionCache: NewDetectionCache(detectionCachePath(cacheDir)),
	}
}

// completerNamed returns the completer cached under name, if any
func (e *Engine) completerNamed(name string) (Completer, bool) {
	for _, c := range e.completers {
		if c.name == name {
			return c.Completer, true
		}
	}
	return nil, false
}

// completerResult holds the result of a parallel completer attempt
type completerResult struct {
	source      string
	suggestions []Suggestion
}

// Complete tries all completers in parallel and returns the first successful result
func (e *Engine) Complete(tool string, args []string) (*Result, error) {
	ctx := context.Background()
	defer trace.Region(ctx, "Engine.Complete")()

	// Check if we already know which completer works for this tool
	if cachedType := e.detectionCache.Get(tool); cachedType != "" {
		if completer, ok := e.completerNamed(cachedType); ok {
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

	// Only the probes the tool's binary gives a reason to try may run it,
	// and away from the user's files in case it was a false hope
	probeTool, markers := inspectTool(ctx, tool, e.probeMarkers())
	probeCtx := ctx
	if len(markers) > 0 {
		dir, err := os.MkdirTemp("", "dirvana-probe-")
		if err != nil {
			markers = nil
		} else {
			// Every probe is over by the time Complete returns
			defer func() { _ = os.RemoveAll(dir) }()
			probeCtx = withWorkDir(ctx, dir)
		}
	}

	resultChan := make(chan completerResult, len(e.completers))
	var wg sync.WaitGroup

	// Start a goroutine for each completer
	for _, completer := range e.completers {
		supportsCtx, supportsTool := ctx, tool
		if p, ok := completer.Completer.(prober); ok {
			if !markers[p.probeMarker()] {
				continue
			}
			supportsCtx, supportsTool = probeCtx, probeTool
		}

		wg.Add(1)
		go func(c namedCompleter) {
			defer wg.Done()

			// Check if this completer supports the tool
			if !c.Supports(supportsCtx, supportsTool, args) {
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
			resultChan <- completerResult{source: c.name, suggestions: suggestions}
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
				emptySource = result.source
			}
			continue
		}

		source := result.source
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

// probeMarkers lists the markers of the completers that run the tool to
// detect it
func (e *Engine) probeMarkers() []string {
	var markers []string
	for _, c := range e.completers {
		if p, ok := c.Completer.(prober); ok {
			markers = append(markers, p.probeMarker())
		}
	}
	return markers
}

// HasCachedDetection returns true if we have a valid cached detection for this tool
// This can be used to skip expensive checks like LookPath
func (e *Engine) HasCachedDetection(tool string) bool {
	return e.detectionCache.Get(tool) != ""
}

// Filter applies prefix filtering to suggestions. For a word such as
// --output=js, tools suggest the bare values (json): those are matched
// against what follows the = and returned with the flag, as whole words.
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

	flag, value, hasValue := strings.Cut(prefix, "=")
	if len(filtered) > 0 || !hasValue || !strings.HasPrefix(flag, "-") {
		return filtered
	}
	for _, s := range suggestions {
		// A tool that ignored the word answers with its flags
		if strings.HasPrefix(s.Value, value) && !strings.HasPrefix(s.Value, "-") {
			s.Value = flag + "=" + s.Value
			filtered = append(filtered, s)
		}
	}

	return filtered
}
