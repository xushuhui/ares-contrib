package kafka

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type testConsumer struct {
	polls, commits, allowed int
	commitErr               error
}

func (c *testConsumer) PollRecords(_ context.Context, n int) kgo.Fetches {
	c.polls++
	return kgo.Fetches{{Topics: []kgo.FetchTopic{{Topic: "paid", Partitions: []kgo.FetchPartition{{Records: []*kgo.Record{{Topic: "paid", Offset: int64(c.polls)}}}}}}}}
}

func (c *testConsumer) CommitRecords(ctx context.Context, records ...*kgo.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(records) != 1 || records[0].Offset != 1 {
		return errors.New("incorrect commit offset")
	}
	c.commits++
	return c.commitErr
}
func (c *testConsumer) AllowRebalance() { c.allowed++ }

func TestCommit(t *testing.T) {
	failure := errors.New("failed")
	for _, tc := range []struct {
		name                  string
		handlerErr, commitErr error
		commits, allowed      int
	}{
		{"success", nil, nil, 1, 1}, {"handler failure", failure, nil, 0, 0}, {"commit failure", nil, failure, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := New()
			err := s.Subscribe("paid", func(work context.Context, m *Message) error {
				cancel()
				if work.Err() != nil || m.Offset != 1 {
					t.Fatal("invalid delivery")
				}
				m.Offset = 42 // Handler changes must not affect the committed offset.
				return tc.handlerErr
			})
			if err != nil {
				t.Fatal(err)
			}
			c := &testConsumer{commitErr: tc.commitErr}
			err = s.consume(ctx, c)
			want := tc.handlerErr
			if want == nil {
				want = tc.commitErr
			}
			if !errors.Is(err, want) {
				t.Fatal(err)
			}
			if c.polls != 1 || c.commits != tc.commits || c.allowed != tc.allowed {
				t.Fatalf("%+v", c)
			}
		})
	}
}

func TestRegistration(t *testing.T) {
	s := New()
	h := func(context.Context, *Message) error { return nil }
	if s.Subscribe("", h) == nil || s.Subscribe("paid", nil) == nil || s.Subscribe("paid", h) != nil || s.Subscribe("paid", h) == nil {
		t.Fatal("invalid registration")
	}
	if err := s.Start(t.Context()); err == nil {
		t.Fatal("missing group and brokers")
	}
}

func TestCancellationDuringPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := New(WithBrokers("127.0.0.1:1"), WithGroupID("test"))
	if err := s.Subscribe("paid", func(context.Context, *Message) error { return nil }); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()
	for {
		s.mu.Lock()
		running := s.done != nil
		s.mu.Unlock()
		if running {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("exited before stop: %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	stopCtx, finish := context.WithTimeout(t.Context(), 3*time.Second)
	defer finish()
	if err := s.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
