package configure

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/pkg/errors"
)

var (
	// ErrUnresolvablePlaceholder reports placeholders in configuration values
	// that are neither a configuration path nor an environment variable and
	// have no default.
	ErrUnresolvablePlaceholder = errors.New("unresolvable configuration placeholder")
	// ErrCircularPlaceholder reports configuration values that reference
	// themselves through placeholders.
	ErrCircularPlaceholder = errors.New("circular configuration placeholder reference")
)

// resolvePlaceholders replaces ${...} placeholders in configuration values
// after all loaders are merged.
//
// A placeholder ${name:default} resolves name as a configuration path first,
// then as an environment variable, then falls back to default. Defaults and
// names may contain nested placeholders. A value that is exactly one
// placeholder keeps the type of the referenced value; otherwise the result is
// a string. \${ escapes a literal ${. Placeholders that resolve to nothing
// and have no default fail with an error listing all of them.
func resolvePlaceholders(b Binder) error {
	r := &placeholderResolver{binder: b, resolving: map[string]bool{}}
	root, ok := b.Get("").(map[string]any)
	if !ok {
		return nil
	}
	for key, val := range root {
		if err := r.resolveTree(key, val); err != nil {
			return err
		}
	}
	if len(r.unresolved) != 0 {
		sort.Strings(r.unresolved)
		return errors.Wrapf(ErrUnresolvablePlaceholder, "add the configuration path or environment variable, or give a default as ${name:default}:\n  %s",
			strings.Join(r.unresolved, "\n  "))
	}
	return nil
}

type placeholderResolver struct {
	binder     Binder
	resolving  map[string]bool
	stack      []string
	unresolved []string
}

// resolveTree resolves every leaf under path and writes changed leaves back.
// Slices are written back as a whole.
func (r *placeholderResolver) resolveTree(path string, val any) error {
	if m, ok := val.(map[string]any); ok {
		for k, v := range m {
			if err := r.resolveTree(path+"."+k, v); err != nil {
				return err
			}
		}
		return nil
	}
	if !containsPlaceholder(val) {
		return nil
	}
	resolved, err := r.resolveKey(path)
	if err != nil {
		return err
	}
	r.binder.Set(path, resolved)
	return nil
}

func containsPlaceholder(val any) bool {
	switch v := val.(type) {
	case string:
		return strings.Contains(v, "${")
	case []any:
		for _, e := range v {
			if containsPlaceholder(e) {
				return true
			}
		}
	case map[string]any:
		for _, e := range v {
			if containsPlaceholder(e) {
				return true
			}
		}
	}
	return false
}

// resolveKey returns the fully resolved value stored at a configuration path.
func (r *placeholderResolver) resolveKey(path string) (any, error) {
	key := strings.ToLower(path)
	if r.resolving[key] {
		return nil, errors.Wrapf(ErrCircularPlaceholder, "%s -> %s", strings.Join(r.stack, " -> "), path)
	}
	val := r.binder.Get(path)
	if !containsPlaceholder(val) {
		return val, nil
	}
	r.resolving[key] = true
	r.stack = append(r.stack, path)
	defer func() {
		delete(r.resolving, key)
		r.stack = r.stack[:len(r.stack)-1]
	}()
	resolved, err := r.resolveValue(val, path)
	if err != nil {
		return nil, err
	}
	r.binder.Set(path, resolved)
	return resolved, nil
}

func (r *placeholderResolver) resolveValue(val any, path string) (any, error) {
	switch v := val.(type) {
	case string:
		return r.resolveString(v, path)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			resolved, err := r.resolveValue(e, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			out[i] = resolved
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			resolved, err := r.resolveValue(e, path+"."+k)
			if err != nil {
				return nil, err
			}
			out[k] = resolved
		}
		return out, nil
	}
	return val, nil
}

// resolveString resolves placeholders in s. When s is exactly one
// placeholder the referenced value is returned with its own type.
func (r *placeholderResolver) resolveString(s, path string) (any, error) {
	var sb strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], `\${`) {
			sb.WriteString("${")
			i += 3
			continue
		}
		if !strings.HasPrefix(s[i:], "${") {
			sb.WriteByte(s[i])
			i++
			continue
		}
		end := matchingBrace(s, i+2)
		if end < 0 {
			sb.WriteString(s[i:])
			break
		}
		val, err := r.resolvePlaceholder(s[i:end+1], s[i+2:end], path)
		if err != nil {
			return nil, err
		}
		if i == 0 && end == len(s)-1 {
			return val, nil
		}
		if val != nil {
			sb.WriteString(fmt.Sprint(val))
		}
		i = end + 1
	}
	return sb.String(), nil
}

func (r *placeholderResolver) resolvePlaceholder(raw, content, path string) (any, error) {
	name, def, hasDefault := splitDefault(content)
	resolvedName, err := r.resolveString(name, path)
	if err != nil {
		return nil, err
	}
	name = fmt.Sprint(resolvedName)

	val, err := r.resolveKey(name)
	if err != nil {
		return nil, err
	}
	if !isEmptyValue(val) {
		return val, nil
	}
	if env, ok := os.LookupEnv(name); ok {
		return env, nil
	}
	if hasDefault {
		return r.resolveString(def, path)
	}
	r.unresolved = append(r.unresolved, fmt.Sprintf("%s: %s", path, raw))
	return raw, nil
}

// matchingBrace returns the index of the } closing the placeholder whose
// content starts at start, honoring nested ${...}.
func matchingBrace(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "${"):
			depth++
			i++
		case s[i] == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// splitDefault splits name:default at the first colon outside nested
// placeholders.
func splitDefault(content string) (name, def string, ok bool) {
	depth := 0
	for i := 0; i < len(content); i++ {
		switch {
		case strings.HasPrefix(content[i:], "${"):
			depth++
			i++
		case content[i] == '}':
			depth--
		case content[i] == ':' && depth == 0:
			return content[:i], content[i+1:], true
		}
	}
	return content, "", false
}

func isEmptyValue(val any) bool {
	switch v := val.(type) {
	case nil:
		return true
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}
