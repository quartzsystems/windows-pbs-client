package scheduler

import (
	"testing"
	"time"
)

func TestValidateCron(t *testing.T) {
	good := []string{"0 2 * * *", "*/15 * * * *", "0 3 * * 0", "30 1 1 * *"}
	for _, e := range good {
		if err := ValidateCron(e); err != nil {
			t.Errorf("expected %q valid, got %v", e, err)
		}
	}
	bad := []string{"", "not a cron", "60 2 * * *", "0 2 * *"}
	for _, e := range bad {
		if err := ValidateCron(e); err == nil {
			t.Errorf("expected %q invalid", e)
		}
	}
}

func TestNextAfter(t *testing.T) {
	// Daily at 02:00. From 2026-01-01 00:00 the next fire is that same day 02:00.
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	next, err := NextAfter("0 2 * * *", from)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}

	// From 03:00 the same rule fires the following day.
	from2 := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	next2, _ := NextAfter("0 2 * * *", from2)
	want2 := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	if !next2.Equal(want2) {
		t.Fatalf("next2 = %v, want %v", next2, want2)
	}
}
