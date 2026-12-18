// Package cron runs scheduled jobs as an Ares server.
package cron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	scheduler "github.com/robfig/cron/v3"
)

type Job func(context.Context) error

type entry struct {
	spec     string
	schedule scheduler.Schedule
	job      Job
}

type Server struct {
	mu      sync.Mutex
	entries []entry
	cancel  context.CancelFunc
	done    chan struct{}
}

func New() *Server { return &Server{} }

// Add accepts five-field schedules and descriptors such as @every 1m.
func (s *Server) Add(spec string, job Job) error {
	if job == nil {
		return errors.New("cron: nil job")
	}
	schedule, err := scheduler.ParseStandard(spec)
	if err != nil {
		return fmt.Errorf("cron: parse %q: %w", spec, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return errors.New("cron: already running")
	}
	s.entries = append(s.entries, entry{spec, schedule, job})
	return nil
}

// Start skips overlapping runs of the same job and logs individual failures.
func (s *Server) Start(parent context.Context) error {
	s.mu.Lock()
	if s.done != nil {
		s.mu.Unlock()
		return errors.New("cron: already running")
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.cancel = cancel
	s.done = make(chan struct{})
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		close(s.done)
		s.done = nil
		s.cancel = nil
		s.mu.Unlock()
	}()

	jobs, finish := context.WithCancel(context.WithoutCancel(parent))
	defer finish()
	c := scheduler.New(scheduler.WithChain(scheduler.SkipIfStillRunning(scheduler.DefaultLogger), scheduler.Recover(scheduler.DefaultLogger)))
	for _, e := range s.entries {
		c.Schedule(e.schedule, scheduler.FuncJob(func() {
			if ctx.Err() != nil {
				return
			}
			if err := e.job(jobs); err != nil {
				slog.Error("cron job failed", "schedule", e.spec, "err", err)
			}
		}))
	}
	c.Start()
	<-ctx.Done()
	drained := c.Stop()
	timer := time.AfterFunc(10*time.Second, finish)
	defer timer.Stop()
	<-drained.Done()
	return jobs.Err()
}

// Stop stops scheduling and waits for in-flight jobs.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	done, cancel := s.done, s.cancel
	s.mu.Unlock()
	if done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
