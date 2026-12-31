package completion

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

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

// preferredGrace is how long an answer waits for that of a completer listed
// before its own. Only the first completion of a tool pays it.
const preferredGrace = 500 * time.Millisecond

// NewEngine creates a new completion engine with all strategies, the
// preferred ones first: a tool that answers for itself describes what it
// suggests, which the scripts of docker and others do not
func NewEngine(cacheDir string) *Engine {
	return &Engine{
		completers: []namedCompleter{
			{"Cobra", NewCobraCompleter()},           // kubectl, helm, etc. - most specific
			{"Flag", NewFlagCompleter()},             // dirvana, and other Go CLI tools
			{"FlagV2", newFlagV2Completer()},         // the same, built with older versions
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

// completerResult holds what the completer at index has to say, if it
// supports the tool
type completerResult struct {
	index    int
	answered bool
	answer   answer
}

// Complete asks the completer known for the tool, or else tries all of them
// together and returns the answer of the first one, in their order, that has
// suggestions
func (e *Engine) Complete(tool string, args []string) (*Result, error) {
	ctx := context.Background()
	defer trace.Region(ctx, "Engine.Complete")()

	// Check if we already know which completer works for this tool
	if cachedType := e.detectionCache.Get(tool); cachedType != "" {
		if completer, ok := e.completerNamed(cachedType); ok {
			var got answer
			var err error
			trace.WithRegion(ctx, "completer.Complete(cached:"+cachedType+")", func() {
				got, err = ask(ctx, completer, tool, args)
			})
			if err == nil {
				// An answer confirms the detection: keep it from expiring
				// while the tool is in use
				if len(got.suggestions) > 0 {
					e.detectionCache.Set(tool, cachedType)
					_ = e.detectionCache.Save()
				}
				// Return immediately, even with empty suggestions
				return got.result(cachedType + " (cached)"), nil
			}
		}
	}

	// Launch all completers in parallel. Cancelling kills the tool runs of
	// the probes still going once there is an answer.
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

	// The buffer holds one result per completer, so sending never blocks
	results := make(chan completerResult, len(e.completers))
	var wg sync.WaitGroup
	// Tool runs are over, and their files closed, before Complete returns
	defer wg.Wait()
	defer cancel()

	for i, completer := range e.completers {
		supportsCtx, supportsTool := ctx, tool
		if p, ok := completer.Completer.(prober); ok {
			if !markers[p.probeMarker()] {
				results <- completerResult{index: i}
				continue
			}
			supportsCtx, supportsTool = probeCtx, probeTool
		}

		wg.Add(1)
		go func(i int, c namedCompleter) {
			defer wg.Done()
			result := completerResult{index: i}
			if c.Supports(supportsCtx, supportsTool, args) {
				got, err := ask(ctx, c.Completer, tool, args)
				result.answered, result.answer = err == nil, got
			}
			results <- result
		}(i, completer)
	}

	best, empty := e.collect(results)
	switch {
	case best != nil:
		source := e.completers[best.index].name
		e.detectionCache.Set(tool, source)
		_ = e.detectionCache.Save()
		return best.answer.result(source), nil
	case empty != nil:
		return empty.answer.result(e.completers[empty.index].name), nil
	default:
		// No completer supported this tool
		return answer{}.result("none"), nil
	}
}

// collect returns the result to use among those of all the completers: the
// first in their order that has suggestions, without waiting much for those
// before it once there is one. An empty result must not shadow a slower but
// richer completer (a stub bash-completion script ahead of the tool's own
// protocol), so it only wins when every completer came back empty. It is
// never cached, since it proves nothing about which protocol the tool speaks.
func (e *Engine) collect(results <-chan completerResult) (best, empty *completerResult) {
	pending := make([]bool, len(e.completers))
	for i := range pending {
		pending[i] = true
	}
	var grace <-chan time.Time
	for range e.completers {
		if best != nil && !slices.Contains(pending[:best.index], true) {
			break
		}
		select {
		case result := <-results:
			pending[result.index] = false
			switch {
			case !result.answered:
			case len(result.answer.suggestions) == 0:
				if empty == nil || result.index < empty.index {
					empty = &result
				}
			case best == nil || result.index < best.index:
				best = &result
				if grace == nil {
					grace = time.After(preferredGrace)
				}
			}
		case <-grace:
			return best, empty
		}
	}
	return best, empty
}

// result is the answer as Complete returns it
func (a answer) result(source string) *Result {
	if a.suggestions == nil {
		a.suggestions = []Suggestion{}
	}
	return &Result{Suggestions: a.suggestions, NoFiles: a.noFiles, Source: source}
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

// HasCachedDetection reports whether the completer of this tool is known,
// which also says that the tool exists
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
