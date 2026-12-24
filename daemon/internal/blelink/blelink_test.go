package blelink

import (
	"testing"
	"time"
)

func TestBounded(t *testing.T) {
	if v, err := bounded(time.Minute, func() (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Errorf("finished call: got %d, %v", v, err)
	}
	if _, err := bounded(time.Millisecond, func() (int, error) { select {} }); err == nil {
		t.Error("stuck call: got no error")
	}
}
