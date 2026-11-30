package model

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Set holds elements by reference. Attribute values are stored normalized, and an
// attribute with an empty value is not stored at all.
type Set struct {
	attrs    map[ref.Ref]map[string]string
	children map[ref.Ref][]ref.Ref // built on demand, dropped on every write
}

// NewSet returns an empty set.
func NewSet() *Set {
	return &Set{attrs: map[ref.Ref]map[string]string{}}
}

// Put adds or replaces an element.
func (s *Set) Put(r ref.Ref, attrs map[string]string) {
	clean := make(map[string]string, len(attrs))
	for k, v := range attrs {
		if v = Normalize(k, v); v != "" {
			clean[k] = v
		}
	}
	s.attrs[r] = clean
	s.children = nil
}

// Delete removes an element and everything inside it.
func (s *Set) Delete(r ref.Ref) {
	for _, c := range s.Children(r) {
		s.Delete(c)
	}
	delete(s.attrs, r)
	s.children = nil
}

// Has reports whether the element exists.
func (s *Set) Has(r ref.Ref) bool {
	_, ok := s.attrs[r]
	return ok
}

// Attrs returns the element's attributes. Do not change the map.
func (s *Set) Attrs(r ref.Ref) (map[string]string, bool) {
	a, ok := s.attrs[r]
	return a, ok
}

// Len returns the number of elements.
func (s *Set) Len() int { return len(s.attrs) }

// Refs returns every reference, sorted.
func (s *Set) Refs() []ref.Ref {
	out := make([]ref.Ref, 0, len(s.attrs))
	for r := range s.attrs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Clone returns a deep copy.
func (s *Set) Clone() *Set {
	c := NewSet()
	for r, a := range s.attrs {
		m := make(map[string]string, len(a))
		for k, v := range a {
			m[k] = v
		}
		c.attrs[r] = m
	}
	return c
}

// Children returns the elements directly inside r, sorted: the fields of an
// entity, the states of a chart, the transitions that leave a state and the
// states nested in it.
func (s *Set) Children(r ref.Ref) []ref.Ref {
	if s.children == nil {
		s.children = map[ref.Ref][]ref.Ref{}
		for c, a := range s.attrs {
			if p, ok := c.Parent(); ok {
				s.children[p] = append(s.children[p], c)
			}
			if c.Kind() == ref.State && a["parent"] != "" {
				chart, _, _ := strings.Cut(c.Path(), "/")
				p := ref.StateOf(chart, a["parent"])
				s.children[p] = append(s.children[p], c)
			}
		}
		for p := range s.children {
			list := s.children[p]
			sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
		}
	}
	return s.children[r]
}

// Canonical writes attributes as one string with sorted keys: "key=value; key=value".
func Canonical(attrs map[string]string) string {
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(attrs[k])
	}
	return b.String()
}

// Hash returns the first n hex digits of the SHA-256 of s.
func Hash(s string, n int) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:n]
}

// Absent is the fingerprint of an element that does not exist.
const Absent = "absent"

// Own returns a fingerprint of the element's own attributes, or Absent.
func (s *Set) Own(r ref.Ref) string {
	a, ok := s.attrs[r]
	if !ok {
		return Absent
	}
	return Hash(string(r)+"\n"+Canonical(a), 12)
}

// Deep returns a fingerprint of the element and everything inside it, or Absent.
// It changes when a field of the entity, a state of the chart or a transition out
// of the state changes.
func (s *Set) Deep(r ref.Ref) string {
	return s.deep(r, map[ref.Ref]bool{})
}

func (s *Set) deep(r ref.Ref, seen map[ref.Ref]bool) string {
	a, ok := s.attrs[r]
	if !ok {
		return Absent
	}
	if seen[r] { // a state that names itself as an ancestor
		return "cycle"
	}
	seen[r] = true
	var b strings.Builder
	b.WriteString(string(r))
	b.WriteByte('\n')
	b.WriteString(Canonical(a))
	for _, c := range s.Children(r) {
		b.WriteByte('\n')
		b.WriteString(s.deep(c, seen))
	}
	delete(seen, r)
	return Hash(b.String(), 12)
}

// compactLimit is the longest attribute value the lock stores as is.
const compactLimit = 72

// Compact returns the attributes in the form the lock stores: a long value, such
// as a description, is replaced by a short hash. Two attribute sets are the same
// exactly when their compact forms are the same.
func Compact(attrs map[string]string) map[string]string {
	out := make(map[string]string, len(attrs))
	for k, v := range attrs {
		if len(v) > compactLimit {
			v = "#" + Hash(v, 16)
		}
		out[k] = v
	}
	return out
}
