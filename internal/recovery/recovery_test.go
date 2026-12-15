package recovery

import (
	"context"
	"errors"
	"testing"
)

type faultStore struct {
	calls  int
	failAt int
}

func (*faultStore) ObserveRecovery(context.Context) error { return errors.New("injected outage") }
func (s *faultStore) ReapOne(context.Context) (bool, error) {
	s.calls++
	if s.calls == s.failAt {
		return false, errors.New("lost database connection")
	}
	return true, nil
}

func TestRecoverySweepResumesAfterOutage(t *testing.T) {
	s := &faultStore{failAt: 3}
	if n := sweep(t.Context(), s); n != 2 {
		t.Fatal(n)
	}
	if n := sweep(t.Context(), s); n != 64 {
		t.Fatal(n)
	}
	ctx, cancel := context.WithCancel(t.Context())
	wakes := 0
	Run(ctx, s, func() { wakes++; cancel() })
	if wakes != 1 || s.calls != 131 {
		t.Fatal(wakes, s.calls)
	}
}
