package climits

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRefreshCooldown(t *testing.T) {
	noon := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	lastRefresh = noon
	t.Cleanup(func() { lastRefresh = time.Time{} })
	if err := refresh(context.Background(), noon); err == nil || errors.Is(err, errQuiet) {
		t.Fatalf("refresh inside the cooldown: %v", err)
	}
}

func TestRefreshQuietAtNight(t *testing.T) {
	for _, c := range []struct {
		h, m  int
		quiet bool
	}{{23, 49, false}, {23, 50, true}, {0, 0, true}, {2, 54, true}, {4, 59, true}, {5, 0, false}} {
		now := time.Date(2026, 12, 23, c.h, c.m, 0, 0, time.Local)
		lastRefresh = now // the cooldown keeps the test from running claude
		if err := refresh(context.Background(), now); errors.Is(err, errQuiet) != c.quiet {
			t.Errorf("%02d:%02d: %v, want quiet=%v", c.h, c.m, err, c.quiet)
		}
	}
	lastRefresh = time.Time{}
}
