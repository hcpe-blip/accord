package project

import (
	"fmt"
	"strconv"
	"strings"
)

// frontMatter is the block between the two "---" lines at the top of a decision
// or a page. accord reads a small, strict part of YAML: `key: value` and lists of
// plain values. That is all these files need, any YAML tool reads it the same
// way, and a file that strays from it gets an error with a line number instead of
// a surprising parse.
type frontMatter struct {
	scalars map[string]string
	lists   map[string][]string
	lines   map[string]int
	order   []string
}

type lineError struct {
	line int
	msg  string
}

func (e lineError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.msg) }

// splitFrontMatter separates the front matter from the body. bodyLine is the
// 1-based line number of the first body line.
func splitFrontMatter(src string) (fm []string, body string, bodyLine int, err error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, "", 0, lineError{1, "the file must start with a front matter block: a line with only ---"}
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return lines[1:i], strings.Join(lines[i+1:], "\n"), i + 2, nil
		}
	}
	return nil, "", 0, lineError{1, "the front matter block is not closed: add a line with only --- after it"}
}

// parseFrontMatter reads the lines between the "---" markers. The first of them is line 2.
func parseFrontMatter(lines []string) (*frontMatter, error) {
	fm := &frontMatter{scalars: map[string]string{}, lists: map[string][]string{}, lines: map[string]int{}}
	current := "" // the key whose list items may follow
	for i, raw := range lines {
		n := i + 2
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if current == "" {
				return nil, lineError{n, "a list item must follow a `key:` line"}
			}
			v, err := scalar(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			if err != nil {
				return nil, lineError{n, err.Error()}
			}
			if _, isScalar := fm.scalars[current]; isScalar {
				delete(fm.scalars, current)
				fm.lists[current] = nil
			}
			fm.lists[current] = append(fm.lists[current], v)
			continue
		}
		if line != trimmed {
			return nil, lineError{n, "nested values are not supported here: use `key: value` or a list of `- value` lines"}
		}
		key, rest, ok := strings.Cut(line, ":")
		if !ok || !isKey(key) {
			return nil, lineError{n, fmt.Sprintf("expected `key: value`, found %q", line)}
		}
		if rest != "" && rest[0] != ' ' {
			return nil, lineError{n, fmt.Sprintf("put a space after the colon in %q", line)}
		}
		if _, dup := fm.lines[key]; dup {
			return nil, lineError{n, fmt.Sprintf("%s is set twice", key)}
		}
		fm.lines[key] = n
		fm.order = append(fm.order, key)
		rest = strings.TrimSpace(rest)
		current = ""
		switch {
		case rest == "":
			fm.scalars[key] = ""
			current = key
		case strings.HasPrefix(rest, "["):
			items, err := flowList(rest)
			if err != nil {
				return nil, lineError{n, err.Error()}
			}
			fm.lists[key] = items
		case rest == "|" || rest == ">" || strings.HasPrefix(rest, "|") || strings.HasPrefix(rest, ">") || strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "&") || strings.HasPrefix(rest, "*"):
			return nil, lineError{n, "only plain values and lists are supported in the front matter: put longer text in the body"}
		default:
			v, err := scalar(rest)
			if err != nil {
				return nil, lineError{n, err.Error()}
			}
			fm.scalars[key] = v
		}
	}
	return fm, nil
}

func isKey(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && c != '_' {
			return false
		}
	}
	return true
}

// scalar reads one value: plain text, "double quoted" or 'single quoted'.
func scalar(s string) (string, error) {
	switch {
	case strings.HasPrefix(s, `"`):
		end := closingQuote(s)
		if end < 0 {
			return "", fmt.Errorf("the quoted value %s is not closed", s)
		}
		v, err := strconv.Unquote(s[:end+1])
		if err != nil {
			return "", fmt.Errorf("the quoted value %s is not valid", s)
		}
		if tail := strings.TrimSpace(s[end+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
			return "", fmt.Errorf("unexpected text after the quoted value: %q", tail)
		}
		return v, nil
	case strings.HasPrefix(s, "'"):
		rest := s[1:]
		var b strings.Builder
		for i := 0; i < len(rest); i++ {
			if rest[i] == '\'' {
				if i+1 < len(rest) && rest[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				if tail := strings.TrimSpace(rest[i+1:]); tail != "" && !strings.HasPrefix(tail, "#") {
					return "", fmt.Errorf("unexpected text after the quoted value: %q", tail)
				}
				return b.String(), nil
			}
			b.WriteByte(rest[i])
		}
		return "", fmt.Errorf("the quoted value %s is not closed", s)
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s, nil
}

func closingQuote(s string) int {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// flowList reads `[a, b, "c d"]`.
func flowList(s string) ([]string, error) {
	if i := strings.Index(s, " #"); i >= 0 && strings.HasSuffix(strings.TrimSpace(s[:i]), "]") {
		s = strings.TrimSpace(s[:i])
	}
	if !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("the list %s is not closed on its line", s)
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return []string{}, nil
	}
	var items []string
	var cur strings.Builder
	quote := byte(0)
	flush := func() error {
		v, err := scalar(strings.TrimSpace(cur.String()))
		if err != nil {
			return err
		}
		if v == "" {
			return fmt.Errorf("the list %s has an empty item", s)
		}
		items = append(items, v)
		cur.Reset()
		return nil
	}
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case quote != 0:
			cur.WriteByte(c)
			if c == '\\' && quote == '"' && i+1 < len(inner) {
				i++
				cur.WriteByte(inner[i])
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
			cur.WriteByte(c)
		case c == ',':
			if err := flush(); err != nil {
				return nil, err
			}
		case c == '[' || c == '{':
			return nil, fmt.Errorf("nested lists are not supported")
		default:
			cur.WriteByte(c)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return items, nil
}

// reader hands out front matter values and records what was asked for, so that
// an unknown key is an error instead of a silent typo.
type reader struct {
	fm    *frontMatter
	known map[string]bool
	errs  []lineError
}

func newReader(fm *frontMatter) *reader { return &reader{fm: fm, known: map[string]bool{}} }

func (r *reader) text(key string) string {
	r.known[key] = true
	if _, isList := r.fm.lists[key]; isList {
		r.errs = append(r.errs, lineError{r.fm.lines[key], key + " takes one value, not a list"})
		return ""
	}
	return r.fm.scalars[key]
}

func (r *reader) list(key string) []string {
	r.known[key] = true
	if v, isScalar := r.fm.scalars[key]; isScalar && v != "" {
		r.errs = append(r.errs, lineError{r.fm.lines[key], fmt.Sprintf("%s is a list: write `%s: [%s]` or put each item on its own `- ` line", key, key, v)})
		return nil
	}
	return r.fm.lists[key]
}

func (r *reader) line(key string) int { return r.fm.lines[key] }

// done reports keys nobody asked for.
func (r *reader) done(allowed string) []lineError {
	for _, k := range r.fm.order {
		if !r.known[k] {
			r.errs = append(r.errs, lineError{r.fm.lines[k], fmt.Sprintf("unknown key %q. The keys are: %s", k, allowed)})
		}
	}
	return r.errs
}
