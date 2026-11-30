// Package calendar reads events from macOS Calendar through the calhelper binary.
package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

type Event struct {
	Title    string    `json:"title"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"allDay"`
	Calendar string    `json:"calendar"`
}

var ErrNoAccess = errors.New("нет доступа к календарю")

// Fetch runs the helper and returns events overlapping [from, to),
// skipping calendars whose title is in exclude.
func Fetch(ctx context.Context, helper string, from, to time.Time, exclude []string) ([]Event, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second) // first run waits for the permission prompt
	defer cancel()
	out, err := exec.CommandContext(ctx, helper, from.Format("2006-01-02"), to.Format("2006-01-02")).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 2 {
			return nil, ErrNoAccess
		}
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("calhelper: %v: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("calhelper: %w", err)
	}
	var evs []Event
	if err := json.Unmarshal(out, &evs); err != nil {
		return nil, fmt.Errorf("calhelper output: %w", err)
	}
	evs = slices.DeleteFunc(evs, func(e Event) bool { return slices.Contains(exclude, e.Calendar) })
	return evs, nil
}
