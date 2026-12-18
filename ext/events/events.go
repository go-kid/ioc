// Package events provides small typed dispatchers inspired by DSH/Cordis event
// modes: emit, waterfall, bail and serial.
//
// Each dispatcher is a generic struct. Different instantiations are distinct Go
// types, so a dispatcher itself can be an ioc component injected by type, for
// example *events.Waterfall[PromptContext].
package events

import (
	"context"
	"errors"
	"sync"
)

type subscription[H any] struct {
	id uint64
	h  H
}

func addSubscription[H any](mu *sync.RWMutex, subs *[]subscription[H], nextID *uint64, h H, prepend bool) func() {
	mu.Lock()
	*nextID++
	id := *nextID
	entry := subscription[H]{id: id, h: h}
	if prepend {
		*subs = append([]subscription[H]{entry}, *subs...)
	} else {
		*subs = append(*subs, entry)
	}
	mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			for i := range *subs {
				if (*subs)[i].id == id {
					*subs = append((*subs)[:i], (*subs)[i+1:]...)
					break
				}
			}
		})
	}
}

// --------------------------------------------------------------------------- Event

// Handler is an observer for Event.Emit.
type Handler[T any] func(ctx context.Context, value T) error

// Event is the typed observer (emit) mode: all handlers see the same value.
// Emit calls them in registration order and stops on the first error.
type Event[T any] struct {
	mu     sync.RWMutex
	name   string
	nextID uint64
	subs   []subscription[Handler[T]]
}

func New[T any](name string) *Event[T] { return &Event[T]{name: name} }

func (e *Event[T]) Name() string { return e.name }

// On registers an observer and returns an idempotent disposer.
func (e *Event[T]) On(h Handler[T]) func() {
	return addSubscription(&e.mu, &e.subs, &e.nextID, h, false)
}

// Prepend registrations run before ordinary registrations.
func (e *Event[T]) Prepend(h Handler[T]) func() {
	return addSubscription(&e.mu, &e.subs, &e.nextID, h, true)
}

func (e *Event[T]) Len() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.subs)
}

func (e *Event[T]) snapshot() []Handler[T] {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Handler[T], len(e.subs))
	for i := range e.subs {
		out[i] = e.subs[i].h
	}
	return out
}

// Emit calls handlers in order. The first error stops the dispatch.
func (e *Event[T]) Emit(ctx context.Context, value T) error {
	for _, h := range e.snapshot() {
		if err := h(ctx, value); err != nil {
			return err
		}
	}
	return nil
}

// EmitParallel calls all handlers concurrently and joins their errors.
func (e *Event[T]) EmitParallel(ctx context.Context, value T) error {
	hs := e.snapshot()
	errs := make([]error, len(hs))
	var wg sync.WaitGroup
	for i, h := range hs {
		wg.Add(1)
		go func(i int, h Handler[T]) {
			defer wg.Done()
			errs[i] = h(ctx, value)
		}(i, h)
	}
	wg.Wait()
	return errors.Join(errs...)
}

// --------------------------------------------------------------------------- Waterfall

// WaterfallHandler is a middleware: next continues to the downstream handlers.
// Not calling next short-circuits the rest (DSH waterfall semantics).
type WaterfallHandler[T any] func(ctx context.Context, value *T, next func(context.Context) error) error

type Waterfall[T any] struct {
	mu     sync.RWMutex
	name   string
	nextID uint64
	subs   []subscription[WaterfallHandler[T]]
}

func NewWaterfall[T any](name string) *Waterfall[T] {
	return &Waterfall[T]{name: name}
}

func (w *Waterfall[T]) Name() string { return w.name }

func (w *Waterfall[T]) On(h WaterfallHandler[T]) func() {
	return addSubscription(&w.mu, &w.subs, &w.nextID, h, false)
}

func (w *Waterfall[T]) Prepend(h WaterfallHandler[T]) func() {
	return addSubscription(&w.mu, &w.subs, &w.nextID, h, true)
}

func (w *Waterfall[T]) Len() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return len(w.subs)
}

// Run executes the handler chain. The first handler is outermost; a handler
// may short-circuit by not calling next.
func (w *Waterfall[T]) Run(ctx context.Context, value *T) error {
	w.mu.RLock()
	hs := make([]WaterfallHandler[T], len(w.subs))
	for i := range w.subs {
		hs[i] = w.subs[i].h
	}
	w.mu.RUnlock()

	var run func(i int, c context.Context) error
	run = func(i int, c context.Context) error {
		if i >= len(hs) {
			return nil
		}
		return hs[i](c, value, func(nextCtx context.Context) error {
			if nextCtx == nil {
				nextCtx = c
			}
			return run(i+1, nextCtx)
		})
	}
	return run(0, ctx)
}

// --------------------------------------------------------------------------- Bail

// BailHandler may stop the chain by returning stop=true; the value is then the
// result of Run.
type BailHandler[T, R any] func(ctx context.Context, value T) (result R, stop bool, err error)

type Bail[T, R any] struct {
	mu     sync.RWMutex
	name   string
	nextID uint64
	subs   []subscription[BailHandler[T, R]]
}

func NewBail[T, R any](name string) *Bail[T, R] { return &Bail[T, R]{name: name} }

func (b *Bail[T, R]) Name() string { return b.name }

func (b *Bail[T, R]) On(h BailHandler[T, R]) func() {
	return addSubscription(&b.mu, &b.subs, &b.nextID, h, false)
}

func (b *Bail[T, R]) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}

// Run calls handlers in order until one returns stop=true. If none stops, it
// returns the zero R and ok=false.
func (b *Bail[T, R]) Run(ctx context.Context, value T) (R, bool, error) {
	b.mu.RLock()
	hs := make([]BailHandler[T, R], len(b.subs))
	for i := range b.subs {
		hs[i] = b.subs[i].h
	}
	b.mu.RUnlock()

	var zero R
	for _, h := range hs {
		result, stop, err := h(ctx, value)
		if err != nil {
			return zero, false, err
		}
		if stop {
			return result, true, nil
		}
	}
	return zero, false, nil
}

// --------------------------------------------------------------------------- Serial

// SerialHandler observes the same value in order. Run returns the last result.
type SerialHandler[T, R any] func(ctx context.Context, value T) (R, error)

type Serial[T, R any] struct {
	mu     sync.RWMutex
	name   string
	nextID uint64
	subs   []subscription[SerialHandler[T, R]]
}

func NewSerial[T, R any](name string) *Serial[T, R] { return &Serial[T, R]{name: name} }

func (s *Serial[T, R]) Name() string { return s.name }

func (s *Serial[T, R]) On(h SerialHandler[T, R]) func() {
	return addSubscription(&s.mu, &s.subs, &s.nextID, h, false)
}

func (s *Serial[T, R]) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.subs)
}

func (s *Serial[T, R]) Run(ctx context.Context, value T) (R, error) {
	s.mu.RLock()
	hs := make([]SerialHandler[T, R], len(s.subs))
	for i := range s.subs {
		hs[i] = s.subs[i].h
	}
	s.mu.RUnlock()

	var zero R
	var last R
	any := false
	for _, h := range hs {
		r, err := h(ctx, value)
		if err != nil {
			return zero, err
		}
		last = r
		any = true
	}
	if !any {
		return zero, nil
	}
	return last, nil
}
