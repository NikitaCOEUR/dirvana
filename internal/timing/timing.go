// Package timing provides performance measurement utilities for Dirvana.
package timing

import (
	"fmt"
	"strings"
	"time"
)

// Timer tracks execution time of operations
type Timer struct {
	start time.Time
	marks []mark
}

type mark struct {
	label   string
	elapsed time.Duration
}

// NewTimer creates a new timer
func NewTimer() *Timer {
	return &Timer{start: time.Now()}
}

// Mark records a checkpoint with a label
func (t *Timer) Mark(label string) time.Duration {
	elapsed := time.Since(t.start)
	t.marks = append(t.marks, mark{label: label, elapsed: elapsed})
	return elapsed
}

// Elapsed returns total elapsed time since timer creation
func (t *Timer) Elapsed() time.Duration {
	return time.Since(t.start)
}

// Summary returns a formatted summary of all timings, marks in the order
// they were recorded
func (t *Timer) Summary() string {
	summary := "Total: " + milliseconds(t.Elapsed())
	if len(t.marks) == 0 {
		return summary
	}

	parts := make([]string, len(t.marks))
	for i, m := range t.marks {
		parts[i] = m.label + ": " + milliseconds(m.elapsed)
	}
	return summary + " (" + strings.Join(parts, ", ") + ")"
}

func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.3fms", float64(d.Microseconds())/1000.0)
}
