package timing

import (
	"strings"
	"testing"
	"time"
)

func TestTimer_Basic(t *testing.T) {
	timer := NewTimer()

	time.Sleep(10 * time.Millisecond)
	timer.Mark("checkpoint1")

	time.Sleep(10 * time.Millisecond)
	timer.Mark("checkpoint2")

	elapsed := timer.Elapsed()
	if elapsed < 20*time.Millisecond {
		t.Errorf("Expected at least 20ms, got %v", elapsed)
	}
}

func TestTimer_MarkReturnsTimeSinceStart(t *testing.T) {
	timer := NewTimer()

	time.Sleep(10 * time.Millisecond)
	first := timer.Mark("checkpoint1")
	time.Sleep(10 * time.Millisecond)
	second := timer.Mark("checkpoint2")

	if first < 10*time.Millisecond {
		t.Errorf("checkpoint1 should be >= 10ms, got %v", first)
	}
	if second < 20*time.Millisecond {
		t.Errorf("checkpoint2 should be >= 20ms, got %v", second)
	}
}

func TestTimer_SummaryKeepsMarkOrder(t *testing.T) {
	timer := NewTimer()
	timer.Mark("b")
	timer.Mark("a")

	summary := timer.Summary()
	if strings.Index(summary, "b:") > strings.Index(summary, "a:") {
		t.Errorf("marks out of order: %s", summary)
	}
	if !strings.HasPrefix(NewTimer().Summary(), "Total: ") || strings.Contains(NewTimer().Summary(), "(") {
		t.Errorf("a timer without marks shows the total alone: %s", NewTimer().Summary())
	}
}

func TestTimer_Summary(t *testing.T) {
	timer := NewTimer()

	time.Sleep(5 * time.Millisecond)
	timer.Mark("step1")

	time.Sleep(5 * time.Millisecond)
	timer.Mark("step2")

	summary := timer.Summary()

	// Check that summary contains expected parts
	if !strings.Contains(summary, "Total:") {
		t.Errorf("Summary should contain 'Total:', got: %s", summary)
	}

	if !strings.Contains(summary, "step1:") {
		t.Errorf("Summary should contain 'step1:', got: %s", summary)
	}

	if !strings.Contains(summary, "step2:") {
		t.Errorf("Summary should contain 'step2:', got: %s", summary)
	}

	if !strings.Contains(summary, "ms") {
		t.Errorf("Summary should contain 'ms', got: %s", summary)
	}
}
