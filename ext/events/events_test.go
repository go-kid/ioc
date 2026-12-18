package events_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/go-kid/ioc"
	"github.com/go-kid/ioc/app"

	"github.com/go-kid/ioc/ext/events"
)

func TestEventOrderPrependAndDispose(t *testing.T) {
	ev := events.New[int]("numbers")
	var got []string
	d1 := ev.On(func(_ context.Context, v int) error { got = append(got, "a"); return nil })
	ev.On(func(_ context.Context, v int) error { got = append(got, "b"); return nil })
	ev.Prepend(func(_ context.Context, v int) error { got = append(got, "z"); return nil })
	if err := ev.Emit(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"z", "a", "b"}) {
		t.Fatalf("order = %v", got)
	}
	d1()
	d1()
	got = nil
	_ = ev.Emit(context.Background(), 2)
	if !reflect.DeepEqual(got, []string{"z", "b"}) {
		t.Fatalf("after dispose = %v", got)
	}
}

func TestEventStopsOnErrorAndParallelJoins(t *testing.T) {
	ev := events.New[string]("errors")
	boom := errors.New("boom")
	ev.On(func(_ context.Context, _ string) error { return boom })
	ranAfter := false
	ev.On(func(_ context.Context, _ string) error { ranAfter = true; return nil })
	if err := ev.Emit(context.Background(), "x"); !errors.Is(err, boom) || ranAfter {
		t.Fatalf("emit err=%v ranAfter=%v", err, ranAfter)
	}
	ev2 := events.New[string]("parallel")
	ev2.On(func(_ context.Context, _ string) error { return boom })
	ev2.On(func(_ context.Context, _ string) error { return nil })
	if err := ev2.EmitParallel(context.Background(), "x"); !errors.Is(err, boom) {
		t.Fatalf("parallel err = %v", err)
	}
}

func TestWaterfallOrderAndShortCircuit(t *testing.T) {
	wf := events.NewWaterfall[[]string]("prompt")
	var log []string
	wf.On(func(ctx context.Context, v *[]string, next func(context.Context) error) error {
		log = append(log, "a-before")
		*v = append(*v, "a")
		err := next(ctx)
		log = append(log, "a-after")
		return err
	})
	wf.On(func(ctx context.Context, v *[]string, next func(context.Context) error) error {
		log = append(log, "b-before")
		*v = append(*v, "b")
		err := next(ctx)
		log = append(log, "b-after")
		return err
	})
	value := []string{}
	if err := wf.Run(context.Background(), &value); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(log, []string{"a-before", "b-before", "b-after", "a-after"}) {
		t.Fatalf("waterfall order = %v", log)
	}
	if !reflect.DeepEqual(value, []string{"a", "b"}) {
		t.Fatalf("value = %v", value)
	}
}

func TestWaterfallPrependAndShortCircuit(t *testing.T) {
	wf := events.NewWaterfall[int]("w")
	ran := false
	wf.On(func(_ context.Context, _ *int, _ func(context.Context) error) error {
		ran = true
		return nil
	})
	wf.Prepend(func(_ context.Context, v *int, _ func(context.Context) error) error {
		*v = 42
		return nil
	})
	x := 0
	if err := wf.Run(context.Background(), &x); err != nil {
		t.Fatal(err)
	}
	if x != 42 || ran {
		t.Fatalf("x=%d ran=%v", x, ran)
	}
}

func TestBailStopsAtFirstHitAndSerialReturnsLast(t *testing.T) {
	bail := events.NewBail[int, string]("router")
	calls := 0
	bail.On(func(_ context.Context, v int) (string, bool, error) {
		calls++
		if v > 10 {
			return "big", true, nil
		}
		return "", false, nil
	})
	bail.On(func(_ context.Context, v int) (string, bool, error) {
		calls++
		return "also", true, nil
	})
	r, ok, err := bail.Run(context.Background(), 20)
	if err != nil || !ok || r != "big" || calls != 1 {
		t.Fatalf("bail result=%q ok=%v err=%v calls=%d", r, ok, err, calls)
	}
	calls = 0
	r, ok, err = bail.Run(context.Background(), 1)
	if err != nil || !ok || r != "also" || calls != 2 {
		t.Fatalf("bail2 result=%q ok=%v err=%v calls=%d", r, ok, err, calls)
	}

	serial := events.NewSerial[int, int]("serial")
	serial.On(func(_ context.Context, v int) (int, error) { return v + 1, nil })
	serial.On(func(_ context.Context, v int) (int, error) { return v * 2, nil })
	out, err := serial.Run(context.Background(), 3)
	if err != nil || out != 6 { // each handler sees the original 3; last result wins
		t.Fatalf("serial out=%d err=%v", out, err)
	}
}

type PromptCtx struct{ Text string }

type promptEnricher struct {
	Prompt *events.Waterfall[PromptCtx] `wire:""`
}

func (p *promptEnricher) AfterPropertiesSet(_ context.Context) error {
	p.Prompt.On(func(ctx context.Context, v *PromptCtx, next func(context.Context) error) error {
		v.Text += "!"
		return next(ctx)
	})
	return nil
}

func TestTypedEventIsAnIOCComponent(t *testing.T) {
	wf := events.NewWaterfall[PromptCtx]("prompt")
	h := &promptEnricher{}
	a, err := ioc.Run(app.SetComponents(wf, h))
	if err != nil {
		t.Fatalf("ioc.Run: %v", err)
	}
	defer a.Close()
	if h.Prompt != wf {
		t.Fatal("typed event was not injected by type")
	}
	v := &PromptCtx{Text: "hi"}
	if err := wf.Run(context.Background(), v); err != nil || v.Text != "hi!" {
		t.Fatalf("text=%q err=%v", v.Text, err)
	}
}
