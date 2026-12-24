package services

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// goldenDiffs lists what in want is missing or different in got. A key that only got has is a new
// additive field and is skipped; a key that want has and got lacks, or a changed value, is a diff.
func goldenDiffs(got, want any, path string) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want an object", path, goldenKind(got))}
		}
		var out []string
		for _, k := range sortedKeys(w) {
			child := joinPath(path, k)
			gv, present := g[k]
			if !present {
				out = append(out, fmt.Sprintf("%s: missing, want %s", child, goldenShort(w[k])))
				continue
			}
			out = append(out, goldenDiffs(gv, w[k], child)...)
		}
		return out
	case []any:
		g, ok := got.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want an array", path, goldenKind(got))}
		}
		if len(g) != len(w) {
			return []string{fmt.Sprintf("%s: got %d items, want %d", path, len(g), len(w))}
		}
		var out []string
		for i := range w {
			out = append(out, goldenDiffs(g[i], w[i], fmt.Sprintf("%s[%d]", path, i))...)
		}
		return out
	default:
		if reflect.DeepEqual(got, want) {
			return nil
		}
		return []string{fmt.Sprintf("%s: got %s, want %s", path, goldenShort(got), goldenShort(want))}
	}
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func goldenKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	default:
		return goldenShort(v)
	}
}

func goldenShort(v any) string {
	if v == nil {
		return "null"
	}
	s := fmt.Sprintf("%v", v)
	if _, ok := v.(string); ok {
		s = fmt.Sprintf("%q", v)
	}
	if len(s) > 60 {
		s = strings.TrimSpace(s[:60]) + "..."
	}
	return s
}

func TestGoldenDiffs(t *testing.T) {
	obj := func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	cases := []struct {
		name      string
		got, want any
		diffs     int
		contains  string
	}{
		{name: "identical", got: obj("a", 1.0, "b", "x"), want: obj("a", 1.0, "b", "x")},
		{name: "extra key in got is ignored", got: obj("a", 1.0, "new", true), want: obj("a", 1.0)},
		{name: "extra key in a nested object is ignored", got: obj("a", obj("x", 1.0, "new", 2.0)), want: obj("a", obj("x", 1.0))},
		{name: "extra key inside an array item is ignored", got: []any{obj("x", 1.0, "new", 2.0)}, want: []any{obj("x", 1.0)}},
		{name: "missing key fails", got: obj("a", 1.0), want: obj("a", 1.0, "b", 2.0), diffs: 1, contains: "b: missing"},
		{name: "changed number fails", got: obj("a", 2.0), want: obj("a", 1.0), diffs: 1, contains: "a: got 2, want 1"},
		{name: "changed string fails", got: obj("s", "Eating Out"), want: obj("s", "Groceries"), diffs: 1, contains: `s: got "Eating Out"`},
		{name: "null against a value fails", got: obj("a", nil), want: obj("a", 1.0), diffs: 1, contains: "a: got null"},
		{name: "value against null fails", got: obj("a", 1.0), want: obj("a", nil), diffs: 1, contains: "a: got 1, want null"},
		{name: "changed bool fails", got: obj("ok", false), want: obj("ok", true), diffs: 1, contains: "ok: got false"},
		{name: "changed nested value names its path", got: obj("a", obj("b", obj("c", "x"))), want: obj("a", obj("b", obj("c", "y"))), diffs: 1, contains: "a.b.c:"},
		{name: "array of a different length fails", got: []any{1.0}, want: []any{1.0, 2.0}, diffs: 1, contains: "got 1 items, want 2"},
		{name: "changed array item fails", got: []any{1.0, 3.0}, want: []any{1.0, 2.0}, diffs: 1, contains: "[1]: got 3"},
		{name: "object against scalar fails", got: 1.0, want: obj("a", 1.0), diffs: 1, contains: "want an object"},
		{name: "array against object fails", got: obj("a", 1.0), want: []any{1.0}, diffs: 1, contains: "want an array"},
		{name: "a missing key inside an array item fails", got: []any{obj("x", 1.0)}, want: []any{obj("x", 1.0, "y", 2.0)}, diffs: 1, contains: "[0].y: missing"},
		{name: "empty want accepts any got", got: obj("a", 1.0), want: obj()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := goldenDiffs(c.got, c.want, "")
			if len(got) != c.diffs {
				t.Fatalf("diffs = %d (%q), want %d", len(got), got, c.diffs)
			}
			if c.contains != "" && (len(got) == 0 || !strings.Contains(got[0], c.contains)) {
				t.Fatalf("diff %q does not contain %q", got, c.contains)
			}
		})
	}
}
