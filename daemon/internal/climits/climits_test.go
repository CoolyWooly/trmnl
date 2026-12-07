package climits

import (
	"context"
	"testing"
	"time"
)

func TestRefreshCooldown(t *testing.T) {
	lastRefresh = time.Now()
	t.Cleanup(func() { lastRefresh = time.Time{} })
	if err := refresh(context.Background()); err == nil {
		t.Fatal("refresh ran claude again inside the cooldown")
	}
}
