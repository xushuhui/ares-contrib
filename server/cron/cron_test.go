package cron

import (
	"context"
	"testing"
	"time"
)

func TestScheduleAndDrain(t *testing.T) {
	s := New()
	started := make(chan struct{})
	release := make(chan struct{})
	job := func(ctx context.Context) error { close(started); <-release; return ctx.Err() }
	if s.Add("invalid", job) == nil || s.Add("* * * * *", nil) == nil {
		t.Fatal("invalid registration")
	}
	if err := s.Add("@every 1s", job); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Start(t.Context()) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("job did not run")
	}
	if s.Add("* * * * *", job) == nil {
		t.Fatal("registered while running")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if s.Stop(ctx) == nil {
		t.Fatal("did not wait for job")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
