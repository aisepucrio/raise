package jobkit

import (
	"context"
	"errors"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/riverqueue/river"
)

func TestMapErrorExactSnooze(t *testing.T) {
	err := MapError(&RateLimitedError{
		Platform: "stackoverflow",
		ResetAt:  time.Now().Add(2 * time.Second),
		Exact:    true,
	})
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("expected JobSnoozeError, got %T %v", err, err)
	}
	if snooze.Duration > 2500*time.Millisecond || snooze.Duration < time.Second {
		t.Errorf("exact snooze duration = %v, want ~2s without random jitter", snooze.Duration)
	}
}

func TestJobMetricsRecording(t *testing.T) {
	m := &jobMetrics{}
	ctx := context.WithValue(context.Background(), metricsKey{}, m)
	RecordAPICall(ctx, 150*time.Millisecond, 4200, true)
	RecordAPICall(ctx, 50*time.Millisecond, 4199, true)
	RecordBatchSplit(ctx)
	if m.apiCalls != 2 || m.apiDuration != 200*time.Millisecond || m.quotaRemaining != 4199 || m.splits != 1 {
		t.Errorf("unexpected metrics: %+v", m)
	}
}

func TestSplitWindows(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(70 * time.Hour)

	got := SplitWindows(start, end, 24*time.Hour)
	if len(got) != 3 {
		t.Fatalf("got %d windows, want 3", len(got))
	}
	if !got[0].Start.Equal(start) || !got[2].End.Equal(end) {
		t.Fatalf("windows don't cover range: %+v", got)
	}
	for i := 1; i < len(got); i++ {
		if !got[i].Start.Equal(got[i-1].End) {
			t.Fatalf("gap between windows %d and %d", i-1, i)
		}
	}
	if SplitWindows(end, start, time.Hour) != nil {
		t.Fatal("expected nil for empty range")
	}
}

func TestTruncateError(t *testing.T) {
	if got := truncateError(errors.New("short"), 10); got != "short" {
		t.Errorf("short message: got %q", got)
	}
	// "é" is two bytes: a cut at byte 4 would split it, so it moves back.
	got := truncateError(errors.New("abcéfgh"), 4)
	if got != "abc …" || !utf8.ValidString(got) {
		t.Errorf("long message: got %q, want %q", got, "abc …")
	}
}
