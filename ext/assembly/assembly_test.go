package assembly_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/go-kid/ioc/ext/assembly"
)

func bp(b bool) *bool { return &b }

func TestProfileResolvePatchLayers(t *testing.T) {
	base := &assembly.Bundle{Name: "base", Lines: []assembly.Line{
		{ID: "runtime", Module: "adk", Config: map[string]any{"model": "old", "nested": map[string]any{"a": 1, "b": 2}}},
		{ID: "channel.http", Module: "http"},
		{ID: "obs.log", Module: "log", Enabled: bp(false)},
	}}
	p := &assembly.Profile{Name: "local", Bundles: []*assembly.Bundle{base}, Patch: []assembly.Op{
		{Op: "disable", ID: "channel.http"},
		{Op: "enable", ID: "obs.log"},
		{Op: "update", ID: "runtime", Config: map[string]any{"model": "new", "nested": map[string]any{"b": 20}}, Module: "adk2"},
		{Op: "insert", After: "runtime", Line: &assembly.Line{ID: "trace", Module: "otel"}},
	}}
	rows, err := p.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	byID := map[string]assembly.Line{}
	for _, l := range rows {
		ids = append(ids, l.ID)
		byID[l.ID] = l
	}
	if !reflect.DeepEqual(ids, []string{"runtime", "trace", "channel.http", "obs.log"}) {
		t.Fatalf("ids = %v", ids)
	}
	if byID["channel.http"].IsEnabled() {
		t.Fatal("channel.http should be disabled")
	}
	if !byID["obs.log"].IsEnabled() {
		t.Fatal("obs.log should be enabled")
	}
	if byID["runtime"].Config["model"] != "new" || byID["runtime"].Module != "adk2" {
		t.Fatalf("runtime = %+v", byID["runtime"])
	}
	nested, _ := byID["runtime"].Config["nested"].(map[string]any)
	if nested["a"] != 1 || nested["b"] != 20 {
		t.Fatalf("nested merge = %v", nested)
	}
	if base.Lines[0].Config["model"] != "old" {
		t.Fatal("Resolve mutated the source bundle")
	}
}

func TestResolveErrors(t *testing.T) {
	cases := []struct {
		name string
		p    *assembly.Profile
	}{
		{"duplicate id", &assembly.Profile{Bundles: []*assembly.Bundle{
			{Lines: []assembly.Line{{ID: "a", Module: "m"}, {ID: "a", Module: "m"}}},
		}}},
		{"unknown anchor", &assembly.Profile{Bundles: []*assembly.Bundle{
			{Lines: []assembly.Line{{ID: "a", Module: "m"}}},
		}, Patch: []assembly.Op{{Op: "insert", After: "nope", Line: &assembly.Line{ID: "b", Module: "m"}}}}},
		{"unknown id update", &assembly.Profile{Patch: []assembly.Op{{Op: "update", ID: "nope"}}}},
		{"unknown op", &assembly.Profile{Patch: []assembly.Op{{Op: "bogus", ID: "a"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.p.Resolve(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestParsePatchYAML(t *testing.T) {
	src := []byte("patch:\n  - op: disable\n    id: channel.http\n  - op: insert\n    after: runtime\n    line:\n      id: trace\n      module: trace/otel\n      config:\n        endpoint: http://localhost:4318\n")
	ops, err := assembly.ParsePatch(src)
	if err != nil {
		t.Fatal(err)
	}
	rows := []assembly.Line{{ID: "runtime", Module: "adk"}, {ID: "channel.http", Module: "http"}}
	out, err := assembly.Apply(rows, ops)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[1].ID != "trace" || out[1].Module != "trace/otel" {
		t.Fatalf("out = %+v", out)
	}
	if out[1].Config["endpoint"] != "http://localhost:4318" {
		t.Fatalf("config = %v", out[1].Config)
	}
	if out[2].IsEnabled() {
		t.Fatal("channel.http not disabled")
	}
}

func TestBuildUsesEnabledLinesOnly(t *testing.T) {
	rows := []assembly.Line{
		{ID: "a", Module: "m1", Config: map[string]any{"x": 1}},
		{ID: "b", Module: "m2", Enabled: bp(false)},
		{ID: "c", Module: "m1", Config: map[string]any{"x": 2}},
	}
	factories := map[string]assembly.Factory{
		"m1": func(_ context.Context, l assembly.Line) (any, error) {
			return l.ID + ":" + l.Module, nil
		},
	}
	out, err := assembly.Build(context.Background(), rows, factories)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, []any{"a:m1", "c:m1"}) {
		t.Fatalf("out = %v", out)
	}
	if _, err := assembly.Build(context.Background(), []assembly.Line{{ID: "x", Module: "missing"}}, factories); err == nil {
		t.Fatal("expected missing factory error")
	}
	bad := map[string]assembly.Factory{"m": func(context.Context, assembly.Line) (any, error) {
		return nil, errors.New("forgot")
	}}
	if _, err := assembly.Build(context.Background(), []assembly.Line{{ID: "x", Module: "m"}}, bad); err == nil {
		t.Fatal("expected factory error")
	}
}
