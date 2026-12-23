package app

import (
	"testing"
	"time"
)

// "Обновить сейчас" and new settings must not ask Claude for the limits again.
func TestInvalidateKeepsLimits(t *testing.T) {
	now := time.Now()
	a := &App{cfg: &Config{}, picAt: now, calAt: now, limitsAt: now}
	a.Invalidate()
	a.SetConfig(&Config{})
	if !a.picAt.IsZero() || !a.calAt.IsZero() {
		t.Error("the picture and the calendar must refetch")
	}
	if !a.limitsAt.Equal(now) {
		t.Error("the limits must not refetch")
	}
}
