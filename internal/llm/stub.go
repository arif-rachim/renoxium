package llm

import (
	"context"
	"sync"
	"time"
)

// Stub is a scripted Model for tests. Each Complete records the request and
// returns the next reply; after the last one it repeats the last. With Err
// set every call fails. Errs gives an error per call (a nil entry, or a call
// past the end, uses the next reply). Delay makes each call take that long;
// Block makes each call wait until it is closed. Both stop when the context
// ends.
type Stub struct {
	mu       sync.Mutex
	Replies  []Response
	Requests []Request
	Err      error
	Errs     []error
	Delay    time.Duration
	Block    chan struct{}
	next     int
	calls    int
}

// Complete implements Model.
func (s *Stub) Complete(ctx context.Context, r Request) (Response, error) {
	s.mu.Lock()
	s.Requests = append(s.Requests, r)
	call := s.calls
	s.calls++
	delay, block := s.Delay, s.Block
	s.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return Response{}, s.Err
	}
	if call < len(s.Errs) && s.Errs[call] != nil {
		return Response{}, s.Errs[call]
	}
	if len(s.Replies) == 0 {
		return Response{StopReason: "end_turn"}, nil
	}
	i := s.next
	if i >= len(s.Replies) {
		i = len(s.Replies) - 1
	}
	s.next++
	return s.Replies[i], nil
}

// Name implements Model.
func (s *Stub) Name() string { return "stub" }

// Calls returns a copy of the requests received so far.
func (s *Stub) Calls() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.Requests...)
}
