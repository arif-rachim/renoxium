package llm

import (
	"context"
	"sync"
)

// Stub is a scripted Model for tests. Each Complete records the request and
// returns the next reply; after the last one it repeats the last. With Err
// set every call fails.
type Stub struct {
	mu       sync.Mutex
	Replies  []Response
	Requests []Request
	Err      error
	next     int
}

// Complete implements Model.
func (s *Stub) Complete(_ context.Context, r Request) (Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests = append(s.Requests, r)
	if s.Err != nil {
		return Response{}, s.Err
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
