// Package kafka runs a Kafka consumer group as an Ares server.
package kafka

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type (
	Message = kgo.Record
	Handler func(context.Context, *Message) error
)

type options struct {
	brokers []string
	group   string
}

type Option func(*options)

func WithBrokers(brokers ...string) Option {
	return func(o *options) { o.brokers = slices.Clone(brokers) }
}

func WithGroupID(id string) Option { return func(o *options) { o.group = id } }

type Server struct {
	opts     options
	mu       sync.Mutex
	handlers map[string]Handler
	cancel   context.CancelFunc
	done     chan struct{}
}

func New(opts ...Option) *Server {
	s := &Server{handlers: make(map[string]Handler)}
	for _, opt := range opts {
		opt(&s.opts)
	}
	return s
}

func (s *Server) Subscribe(topic string, handler Handler) error {
	if strings.TrimSpace(topic) == "" || handler == nil {
		return errors.New("kafka: topic and handler required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return errors.New("kafka: already running")
	}
	if _, ok := s.handlers[topic]; ok {
		return fmt.Errorf("kafka: duplicate topic %q", topic)
	}
	s.handlers[topic] = handler
	return nil
}

// Start consumes until cancellation or the first fetch, handler or commit failure.
func (s *Server) Start(parent context.Context) error {
	s.mu.Lock()
	if s.done != nil {
		s.mu.Unlock()
		return errors.New("kafka: already running")
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	if len(s.opts.brokers) == 0 || strings.TrimSpace(s.opts.group) == "" || len(s.handlers) == 0 {
		s.mu.Unlock()
		return errors.New("kafka: brokers, group ID and subscriptions required")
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

	client, err := kgo.NewClient(kgo.SeedBrokers(s.opts.brokers...), kgo.ConsumerGroup(s.opts.group),
		kgo.ConsumeTopics(slices.Collect(maps.Keys(s.handlers))...), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
	if err != nil {
		return fmt.Errorf("kafka: create client: %w", err)
	}
	defer client.CloseAllowingRebalance()
	return s.consume(ctx, client)
}

type consumer interface {
	PollRecords(context.Context, int) kgo.Fetches
	CommitRecords(context.Context, ...*kgo.Record) error
	AllowRebalance()
}

func (s *Server) consume(ctx context.Context, c consumer) error {
	work, finish := context.WithCancel(context.WithoutCancel(ctx))
	defer finish()
	go func() {
		select {
		case <-work.Done():
			return
		case <-ctx.Done():
		}
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-work.Done():
		case <-timer.C:
			finish()
		}
	}()
	for ctx.Err() == nil {
		// SIMPLIFICATION: process one record per commit until throughput requires
		// partition-aware batching with contiguous successful offsets.
		batch := c.PollRecords(ctx, 1)
		if ctx.Err() != nil {
			return nil
		}
		if err := batch.Err(); err != nil {
			return fmt.Errorf("kafka: poll: %w", err)
		}
		for _, record := range batch.Records() {
			handler := s.handlers[record.Topic]
			if handler == nil {
				return fmt.Errorf("kafka: unexpected topic %q", record.Topic)
			}
			// Keep the original topic, partition and offset for the commit.
			message := *record
			if err := handler(work, &message); err != nil {
				return fmt.Errorf("kafka: handle %s[%d] offset %d: %w", record.Topic, record.Partition, record.Offset, err)
			}
			if err := c.CommitRecords(work, record); err != nil {
				return fmt.Errorf("kafka: commit: %w", err)
			}
		}
		c.AllowRebalance()
	}
	return nil
}

// Stop interrupts polling and waits for the current handler and commit.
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
