package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Lock is accord/accord.lock: what has been accounted for. It is to the rules
// what a lock file is to a package manager. `accord sync`, `accord decide` and
// `accord confirm` write it, and nothing else does.
//
//   - Elements is the system as the decisions explain it. When the code moves
//     ahead of it, the difference is a change that needs explaining.
//   - Decided holds the hash of every decided decision, taken when it was
//     decided. A decided decision whose file no longer matches was edited.
//   - Landed lists, per decision, the changes that have been carried out.
//   - Confirmed holds, for everything that depends on something else, the
//     fingerprints of what it depended on when someone last confirmed it.
//   - Work holds, per work item, what a person agreed to when they made it
//     ready, and whether a person closed it. Only `accord ready`, `accord work
//     done` and `accord work drop` write it: a sync copies it as it is.
type Lock struct {
	Accord    int                           `json:"accord"`
	Elements  map[ref.Ref]map[string]string `json:"elements"`
	Decided   map[string]string             `json:"decided"`
	Landed    map[string][]string           `json:"landed"`
	Confirmed map[ref.Ref]map[string]string `json:"confirmed"`
	Work      map[string]WorkRecord         `json:"work,omitempty"`
}

func newLock() *Lock {
	return &Lock{
		Accord:    1,
		Elements:  map[ref.Ref]map[string]string{},
		Decided:   map[string]string{},
		Landed:    map[string][]string{},
		Confirmed: map[ref.Ref]map[string]string{},
		Work:      map[string]WorkRecord{},
	}
}

// loadLock reads the lock. A missing file gives an empty lock and exists false.
func loadLock(root string) (lock *Lock, exists bool, err error) {
	data, err := os.ReadFile(filepath.Join(root, LockFile))
	if errors.Is(err, fs.ErrNotExist) {
		return newLock(), false, nil
	}
	if err != nil {
		return nil, false, err
	}
	l, err := parseLock(data)
	if err != nil {
		return nil, true, fmt.Errorf("%s cannot be read (%w). It is written by `accord sync`: restore it from git rather than repairing it by hand", LockFile, err)
	}
	return l, true, nil
}

func parseLock(data []byte) (*Lock, error) {
	l := newLock()
	if err := json.Unmarshal(data, l); err != nil {
		return nil, err
	}
	if l.Elements == nil {
		l.Elements = map[ref.Ref]map[string]string{}
	}
	if l.Decided == nil {
		l.Decided = map[string]string{}
	}
	if l.Landed == nil {
		l.Landed = map[string][]string{}
	}
	if l.Confirmed == nil {
		l.Confirmed = map[ref.Ref]map[string]string{}
	}
	if l.Work == nil {
		l.Work = map[string]WorkRecord{}
	}
	return l, nil
}

// Encode writes the lock with one entry per line, sorted, so that git merges two
// branches that touched different things without a conflict.
func (l *Lock) Encode() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	b.WriteString("  \"accord\": 1,\n")
	b.WriteString("  \"note\": \"Written by accord sync, decide and confirm. Do not edit: run the command instead.\",\n")
	section := func(name string, keys []string, value func(k string) any, last bool) {
		fmt.Fprintf(&b, "  %q: {", name)
		for i, k := range keys {
			if i > 0 {
				b.WriteString(",")
			}
			kj, _ := json.Marshal(k)
			var vb bytes.Buffer
			enc := json.NewEncoder(&vb)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(value(k))
			fmt.Fprintf(&b, "\n    %s: %s", kj, bytes.TrimSpace(vb.Bytes()))
		}
		if len(keys) > 0 {
			b.WriteString("\n  ")
		}
		b.WriteString("}")
		if !last {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	section("elements", refKeys(l.Elements), func(k string) any { return l.Elements[ref.Ref(k)] }, false)
	section("decided", stringKeys(l.Decided), func(k string) any { return l.Decided[k] }, false)
	section("landed", stringKeys(l.Landed), func(k string) any { return l.Landed[k] }, false)
	section("confirmed", refKeys(l.Confirmed), func(k string) any { return l.Confirmed[ref.Ref(k)] }, len(l.Work) == 0)
	if len(l.Work) > 0 { // only in projects that keep work items
		section("work", stringKeys(l.Work), func(k string) any { return l.Work[k] }, true)
	}
	b.WriteString("}\n")
	return b.Bytes()
}

func refKeys[V any](m map[ref.Ref]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	return keys
}

func stringKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Equal reports whether two locks say the same.
func (l *Lock) Equal(o *Lock) bool {
	return reflect.DeepEqual(l.normal(), o.normal())
}

// normal returns the lock without empty entries, which mean the same as no entry.
func (l *Lock) normal() *Lock {
	n := newLock()
	for k, v := range l.Elements {
		if v == nil {
			v = map[string]string{}
		}
		n.Elements[k] = v
	}
	for k, v := range l.Decided {
		n.Decided[k] = v
	}
	for k, v := range l.Landed {
		if len(v) > 0 {
			n.Landed[k] = v
		}
	}
	for k, v := range l.Confirmed {
		if len(v) > 0 {
			n.Confirmed[k] = v
		}
	}
	for k, v := range l.Work {
		if len(v.Needs) == 0 {
			v.Needs = nil
		}
		n.Work[k] = v
	}
	return n
}

func (l *Lock) write(root string) error {
	path := filepath.Join(root, LockFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, l.normal().Encode(), 0o644)
}

func (l *Lock) landed(id string, op Op) bool {
	for _, k := range l.Landed[id] {
		if k == op.Key() {
			return true
		}
	}
	return false
}
