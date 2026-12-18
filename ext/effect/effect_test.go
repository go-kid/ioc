package effect_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/go-kid/ioc"
	"github.com/go-kid/ioc/app"

	"github.com/go-kid/ioc/ext/effect"
)

func TestScopeLIFOAndDispose(t *testing.T) {
	var s effect.Scope
	var order []string
	s.Add(func() { order = append(order, "a") })
	disposeB := s.Add(func() { order = append(order, "b") })
	s.Add(func() { order = append(order, "c") })
	disposeB()
	disposeB() // idempotent
	if s.Len() != 2 {
		t.Fatalf("len = %d, want 2", s.Len())
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"c", "a"}) {
		t.Fatalf("order = %v, want [c a]", order)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(order, []string{"c", "a"}) {
		t.Fatalf("second Close ran cleanups again: %v", order)
	}
	if !s.Closed() {
		t.Fatal("Closed() = false")
	}
}

func TestAddAfterCloseRunsImmediately(t *testing.T) {
	var s effect.Scope
	_ = s.Close()
	ran := false
	s.Add(func() { ran = true })
	if !ran {
		t.Fatal("cleanup registered after Close did not run")
	}
}

func TestCloseJoinsErrorsAndContinues(t *testing.T) {
	var s effect.Scope
	boom := errors.New("boom")
	var order []string
	s.Add(func() { order = append(order, "first") })
	s.AddE(func() error { order = append(order, "second"); return boom })
	err := s.Close()
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(order, []string{"second", "first"}) {
		t.Fatalf("order = %v", order)
	}
}

func TestCloseWithCancelledContext(t *testing.T) {
	var s effect.Scope
	ran := false
	s.Add(func() { ran = true })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := s.CloseWithContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if ran {
		t.Fatal("cleanup ran with a cancelled context")
	}
}

type iocPlugin struct {
	*effect.Scope
}

func TestScopeEmbeddedInIOCComponentClosesWithApp(t *testing.T) {
	sc := effect.NewScope()
	closed := false
	sc.Add(func() { closed = true })
	a, err := ioc.Run(app.SetComponents(&iocPlugin{Scope: sc}))
	if err != nil {
		t.Fatalf("ioc.Run: %v", err)
	}
	a.Close()
	if !closed {
		t.Fatal("embedded scope was not closed by the ioc lifecycle")
	}
}
