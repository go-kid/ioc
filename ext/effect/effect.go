// Package effect provides a small Cordis-style reversible-scope helper.
//
// A plugin embeds or holds a Scope, registers cleanups with Add and gets an
// idempotent disposer back. Because *Scope implements ioc's CloserComponent and
// CloserComponentWithContext, embedding it in an ioc component makes Close run
// automatically when the ioc application closes.
package effect

import (
	"context"
	"errors"
	"sync"
)

// Cleanup is a reversible resource cleanup.
type Cleanup func() error

type entry struct {
	id uint64
	fn Cleanup
}

// Scope owns reversibly registered cleanups. The zero value is ready to use.
type Scope struct {
	mu      sync.Mutex
	nextID  uint64
	closed  bool
	entries []entry
}

func NewScope() *Scope { return &Scope{} }

// Add registers a cleanup. The returned disposer removes it before Close and is
// safe to call more than once. If the scope is already closed the cleanup runs
// immediately, so an effect cannot leak.
func (s *Scope) Add(fn func()) func() {
	if fn == nil {
		return func() {}
	}
	return s.AddE(func() error {
		fn()
		return nil
	})
}

// AddE is Add with an error-returning cleanup.
func (s *Scope) AddE(fn Cleanup) func() {
	if fn == nil {
		return func() {}
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = fn()
		return func() {}
	}
	s.nextID++
	id := s.nextID
	s.entries = append(s.entries, entry{id: id, fn: fn})
	s.mu.Unlock()

	disposed := false
	return func() {
		s.mu.Lock()
		if disposed || s.closed {
			s.mu.Unlock()
			return
		}
		disposed = true
		for i, e := range s.entries {
			if e.id == id {
				s.entries = append(s.entries[:i], s.entries[i+1:]...)
				break
			}
		}
		s.mu.Unlock()
	}
}

// Close runs all remaining cleanups in reverse registration order. It is
// idempotent and keeps going if a cleanup returns an error; errors are joined.
func (s *Scope) Close() error { return s.CloseWithContext(context.Background()) }

// CloseWithContext is the ioc CloserComponentWithContext variant. It stops
// before the next cleanup when ctx is done.
func (s *Scope) CloseWithContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	entries := s.entries
	s.entries = nil
	s.mu.Unlock()

	var errs []error
	for i := len(entries) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if entries[i].fn != nil {
			if err := entries[i].fn(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Closed reports whether Close has been called.
func (s *Scope) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// Len reports the number of registered cleanups that have not been disposed.
func (s *Scope) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}
