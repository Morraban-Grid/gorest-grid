package sweeper

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type target struct {
	rounds int
}

func (s *target) Sweep(context.Context) (int, int, error) {
	s.rounds++
	if s.rounds == 1 {
		return 0, 0, errors.New("boom")
	}
	return 1, 0, nil
}

func TestRunSweepsUntilCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		ctx, cancel := context.WithCancel(t.Context())
		s := &target{}
		done := make(chan struct{})
		go func() { defer close(done); Run(ctx, logger, time.Second, s) }()

		time.Sleep(3500 * time.Millisecond) // virtual time
		cancel()
		<-done
		if s.rounds != 3 {
			t.Errorf("rounds = %d, want 3", s.rounds)
		}
		if !strings.Contains(logs.String(), "sweep failed") || !strings.Contains(logs.String(), "holds_expired=1") {
			t.Errorf("logs: %s", logs.String())
		}
	})
}
