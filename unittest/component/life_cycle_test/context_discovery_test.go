package life_cycle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/go-kid/ioc"
	"github.com/go-kid/ioc/app"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type ctxOnlyRunner struct {
	called bool
	ctx    context.Context
}

func (r *ctxOnlyRunner) RunWithContext(ctx context.Context) error {
	r.called = true
	r.ctx = ctx
	return nil
}

type ctxOnlyCloser struct {
	called bool
	ctx    context.Context
}

func (c *ctxOnlyCloser) CloseWithContext(ctx context.Context) error {
	c.called = true
	c.ctx = ctx
	return nil
}

type dualRunner struct {
	baseCalls int
	ctxCalls  int
}

func (r *dualRunner) Run() error                           { r.baseCalls++; return nil }
func (r *dualRunner) RunWithContext(context.Context) error { r.ctxCalls++; return nil }

type dualCloser struct {
	baseCalls int
	ctxCalls  int
}

func (c *dualCloser) Close() error                           { c.baseCalls++; return nil }
func (c *dualCloser) CloseWithContext(context.Context) error { c.ctxCalls++; return nil }

func TestContextOnlyRunnerAndCloserAreDiscovered(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "ctx-value")
	runner := &ctxOnlyRunner{}
	closer := &ctxOnlyCloser{}
	a, err := ioc.RunWithContext(ctx, app.SetComponents(runner, closer))
	require.NoError(t, err)
	assert.True(t, runner.called, "context-only runner must be discovered")
	require.NotNil(t, runner.ctx)
	assert.Equal(t, "ctx-value", runner.ctx.Value(key{}))

	a.CloseWithContext(ctx)
	assert.True(t, closer.called, "context-only closer must be discovered")
	require.NotNil(t, closer.ctx)
	assert.Equal(t, "ctx-value", closer.ctx.Value(key{}))
}

func TestDualLifecycleUsesContextFormOnce(t *testing.T) {
	runner := &dualRunner{}
	closer := &dualCloser{}
	a, err := ioc.Run(app.SetComponents(runner, closer))
	require.NoError(t, err)
	assert.Equal(t, 1, runner.ctxCalls)
	assert.Equal(t, 0, runner.baseCalls)

	a.Close()
	assert.Equal(t, 1, closer.ctxCalls)
	assert.Equal(t, 0, closer.baseCalls)
}

type orderedCloser struct {
	name  string
	order int
	log   *[]string
}

func (c *orderedCloser) Order() int     { return c.order }
func (c *orderedCloser) Naming() string { return c.name }
func (c *orderedCloser) Close() error {
	*c.log = append(*c.log, c.name)
	return nil
}

type failingCloser struct {
	name string
	log  *[]string
}

func (c *failingCloser) Naming() string { return c.name }
func (c *failingCloser) Close() error {
	*c.log = append(*c.log, c.name)
	return errors.New("close failed")
}

func TestClosersCloseInReverseOrderAndContinueOnError(t *testing.T) {
	var log []string
	c1 := &orderedCloser{name: "one", order: 1, log: &log}
	c2 := &orderedCloser{name: "two", order: 2, log: &log}
	c3 := &orderedCloser{name: "three", order: 3, log: &log}
	boom := &failingCloser{name: "boom", log: &log}

	a, err := ioc.Run(app.SetComponents(c1, c2, c3, boom))
	require.NoError(t, err)
	a.Close()

	// boom has no Ordered, so it is unordered; SortOrderedComponents puts it last
	// and reversing puts it first. Then the ordered closers go high -> low.
	want := []string{"boom", "three", "two", "one"}
	assert.Equal(t, want, log)
}
