// Package assembly is a tiny DSH-inspired bundle/profile/patch model for
// eino-ioc: layered plugin lines resolved before handing components to ioc.
package assembly

import (
	"context"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// Line is one plugin row in the assembled tree.
type Line struct {
	ID      string         "yaml:\"id\" json:\"id\""
	Module  string         "yaml:\"module\" json:\"module\""
	Enabled *bool          "yaml:\"enabled,omitempty\" json:\"enabled,omitempty\""
	Config  map[string]any "yaml:\"config,omitempty\" json:\"config,omitempty\""
}

// IsEnabled treats an omitted enabled field as true.
func (l Line) IsEnabled() bool { return l.Enabled == nil || *l.Enabled }

func boolPtr(b bool) *bool { return &b }

func cloneLine(l Line) Line {
	c := l
	if l.Enabled != nil {
		c.Enabled = boolPtr(*l.Enabled)
	}
	if l.Config != nil {
		c.Config = cloneMap(l.Config)
	}
	return c
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if nm, ok := v.(map[string]any); ok {
			out[k] = cloneMap(nm)
		} else {
			out[k] = v
		}
	}
	return out
}

// Bundle is a named set of plugin lines, the distribution unit of a Go plugin
// group. A bundle is equivalent to the lines a DSH bundle patch inserts.
type Bundle struct {
	Name  string "yaml:\"name\" json:\"name\""
	Lines []Line "yaml:\"lines\" json:\"lines\""
}

// Profile composes bundles in order and then applies its patch operations.
type Profile struct {
	Name    string    "yaml:\"name\" json:\"name\""
	Bundles []*Bundle "yaml:\"-\" json:\"-\""
	Patch   []Op      "yaml:\"patch\" json:\"patch\""
}

// Op is one patch operation: insert, update, replace, remove, enable or disable.
type Op struct {
	Op      string         "yaml:\"op\" json:\"op\""
	ID      string         "yaml:\"id,omitempty\" json:\"id,omitempty\""
	After   string         "yaml:\"after,omitempty\" json:\"after,omitempty\""
	Before  string         "yaml:\"before,omitempty\" json:\"before,omitempty\""
	Line    *Line          "yaml:\"line,omitempty\" json:\"line,omitempty\""
	Module  string         "yaml:\"module,omitempty\" json:\"module,omitempty\""
	Enabled *bool          "yaml:\"enabled,omitempty\" json:\"enabled,omitempty\""
	Config  map[string]any "yaml:\"config,omitempty\" json:\"config,omitempty\""
}

// PatchDoc is the YAML document shape of a patch file.
type PatchDoc struct {
	Patch []Op "yaml:\"patch\" json:\"patch\""
}

// ParseBundle parses a YAML bundle document.
func ParseBundle(data []byte) (*Bundle, error) {
	var b Bundle
	if err := yaml.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// ParsePatch parses a YAML patch document (patch: [ {op: ..., id: ...} ]).
func ParsePatch(data []byte) ([]Op, error) {
	var d PatchDoc
	if err := yaml.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	return d.Patch, nil
}

func indexOf(rows []Line, id string) int {
	for i := range rows {
		if rows[i].ID == id {
			return i
		}
	}
	return -1
}

func mergeConfig(dst, src map[string]any) map[string]any {
	out := cloneMap(dst)
	if out == nil {
		out = map[string]any{}
	}
	for k, v := range src {
		if vm, ok := v.(map[string]any); ok {
			if dm, ok2 := out[k].(map[string]any); ok2 {
				out[k] = mergeConfig(dm, vm)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// Apply applies patch operations to a copy of rows.
func Apply(rows []Line, ops []Op) ([]Line, error) {
	out := make([]Line, len(rows))
	for i := range rows {
		out[i] = cloneLine(rows[i])
	}
	for i, op := range ops {
		switch op.Op {
		case "insert":
			line := Line{ID: op.ID, Module: op.Module, Enabled: op.Enabled, Config: cloneMap(op.Config)}
			if op.Line != nil {
				line = cloneLine(*op.Line)
				if line.ID == "" {
					line.ID = op.ID
				}
				if line.Module == "" {
					line.Module = op.Module
				}
			}
			if line.ID == "" || line.Module == "" {
				return nil, fmt.Errorf("assembly: op %d insert: id and module are required", i)
			}
			if indexOf(out, line.ID) >= 0 {
				return nil, fmt.Errorf("assembly: op %d insert: duplicate id %q", i, line.ID)
			}
			if op.After != "" && op.Before != "" {
				return nil, fmt.Errorf("assembly: op %d: after and before are mutually exclusive", i)
			}
			pos := len(out)
			if op.After != "" {
				j := indexOf(out, op.After)
				if j < 0 {
					return nil, fmt.Errorf("assembly: op %d: after %q not found", i, op.After)
				}
				pos = j + 1
			}
			if op.Before != "" {
				j := indexOf(out, op.Before)
				if j < 0 {
					return nil, fmt.Errorf("assembly: op %d: before %q not found", i, op.Before)
				}
				pos = j
			}
			out = append(out, Line{})
			copy(out[pos+1:], out[pos:])
			out[pos] = line
		case "update":
			id := op.ID
			if id == "" && op.Line != nil {
				id = op.Line.ID
			}
			j := indexOf(out, id)
			if j < 0 {
				return nil, fmt.Errorf("assembly: op %d update: id %q not found", i, id)
			}
			if op.Module != "" {
				out[j].Module = op.Module
			}
			if op.Enabled != nil {
				out[j].Enabled = boolPtr(*op.Enabled)
			}
			if op.Config != nil {
				out[j].Config = mergeConfig(out[j].Config, op.Config)
			}
			if op.Line != nil {
				if op.Line.Module != "" {
					out[j].Module = op.Line.Module
				}
				if op.Line.Enabled != nil {
					out[j].Enabled = boolPtr(*op.Line.Enabled)
				}
				if op.Line.Config != nil {
					out[j].Config = mergeConfig(out[j].Config, op.Line.Config)
				}
			}
		case "replace":
			if op.Line == nil || op.Line.ID == "" || op.Line.Module == "" {
				return nil, fmt.Errorf("assembly: op %d replace: line with id and module is required", i)
			}
			j := indexOf(out, op.Line.ID)
			if j < 0 {
				return nil, fmt.Errorf("assembly: op %d replace: id %q not found", i, op.Line.ID)
			}
			out[j] = cloneLine(*op.Line)
		case "remove":
			j := indexOf(out, op.ID)
			if j < 0 {
				return nil, fmt.Errorf("assembly: op %d remove: id %q not found", i, op.ID)
			}
			out = append(out[:j], out[j+1:]...)
		case "enable", "disable":
			j := indexOf(out, op.ID)
			if j < 0 {
				return nil, fmt.Errorf("assembly: op %d %s: id %q not found", i, op.Op, op.ID)
			}
			out[j].Enabled = boolPtr(op.Op == "enable")
		default:
			return nil, fmt.Errorf("assembly: op %d: unknown op %q", i, op.Op)
		}
	}
	return out, nil
}

// Resolve composes the profile's bundles in order and applies its patches.
func (p *Profile) Resolve() ([]Line, error) {
	if p == nil {
		return nil, errors.New("assembly: nil profile")
	}
	var rows []Line
	seen := map[string]bool{}
	for _, b := range p.Bundles {
		if b == nil {
			continue
		}
		for _, l := range b.Lines {
			if l.ID == "" {
				return nil, fmt.Errorf("assembly: bundle %q has a line without id", b.Name)
			}
			if seen[l.ID] {
				return nil, fmt.Errorf("assembly: duplicate line id %q (bundle %q)", l.ID, b.Name)
			}
			seen[l.ID] = true
			rows = append(rows, cloneLine(l))
		}
	}
	return Apply(rows, p.Patch)
}

// Factory builds the ioc component for an enabled line.
type Factory func(ctx context.Context, line Line) (any, error)

// Build calls the factory for every enabled line. Disabled lines are skipped; a
// missing factory or a nil component is an error. The returned values are ready
// for app.SetComponents.
func Build(ctx context.Context, lines []Line, factories map[string]Factory) ([]any, error) {
	var out []any
	for _, l := range lines {
		if !l.IsEnabled() {
			continue
		}
		f, ok := factories[l.Module]
		if !ok {
			return nil, fmt.Errorf("assembly: line %q: no factory for module %q", l.ID, l.Module)
		}
		c, err := f(ctx, l)
		if err != nil {
			return nil, fmt.Errorf("assembly: line %q: %w", l.ID, err)
		}
		if c == nil {
			return nil, fmt.Errorf("assembly: line %q: factory returned nil", l.ID)
		}
		out = append(out, c)
	}
	return out, nil
}
