// Package model is the neutral description of a system: its data model, its
// statecharts and its API. Each project produces these from its own code (a
// database, SCXML files, an OpenAPI document). From here on accord only sees
// elements: things with a typed reference and a few attributes that a stakeholder
// would recognise.
package model

import (
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Model is the system as it is in the code right now.
type Model struct {
	Entities  []Entity
	Charts    []Chart
	Endpoints []Endpoint
	Schemas   []Schema // payload shapes of the API, for display
	API       APIInfo
	Links     []Link // dependencies the snapshot found, such as a view that reads a table
}

// Entity is a table or a view.
type Entity struct {
	Name        string  `json:"name"` // schema.table
	Kind        string  `json:"kind,omitempty"`
	Description string  `json:"description,omitempty"`
	Fields      []Field `json:"fields"`
}

// Field is a column.
type Field struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Nullable    bool   `json:"nullable,omitempty"`
	Key         bool   `json:"key,omitempty"`        // part of the primary key
	Default     string `json:"default,omitempty"`    // the default, as the database prints it
	References  string `json:"references,omitempty"` // entity.field this column points at
	Description string `json:"description,omitempty"`
}

// Link says that one element has to be looked at again when another changes.
type Link struct {
	When    ref.Ref `json:"when"`
	Recheck ref.Ref `json:"recheck"`
	Why     string  `json:"why,omitempty"`
}

// Chart is a statechart.
type Chart struct {
	Name        string
	Version     string
	Initial     string
	Description string
	File        string // where it was read from, relative to the repository
	States      []State
	Transitions []Transition
}

// State is a state of a chart. Kind is state, final, parallel or history.
type State struct {
	ID          string
	Kind        string
	Parent      string
	Initial     string
	Description string
	Entry       []string
	Exit        []string
}

// Transition is a move from one state on an event. To is empty when it has no target.
type Transition struct {
	From        string
	Event       string
	To          string
	Cond        string
	Description string
}

// Ref returns the transition's reference inside its chart.
func (t Transition) Ref(chart string) ref.Ref {
	return ref.TransitionOf(chart, t.From, t.Event, t.To)
}

// APIInfo is the header of the API document.
type APIInfo struct {
	Title       string
	Version     string
	Description string
	Spec        string // "Swagger 2.0", "OpenAPI 3.1.0"
	File        string
}

// Endpoint is one operation of the API.
type Endpoint struct {
	Method      string
	Path        string
	Summary     string
	Description string
	Tags        []string
	Deprecated  bool
	Params      []Param
	Request     Body
	Responses   []Response
}

// Param is a parameter of an operation.
type Param struct {
	Name        string `json:"name"`
	In          string `json:"in"` // path, query, header, cookie
	Type        string `json:"type,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// Body describes a request or response payload. Shape is a short hash of the
// fully resolved schema, so a change deep inside a payload still changes the endpoint.
type Body struct {
	Type  string `json:"type,omitempty"` // "Loan", "Loan[]", "string", "" when there is none
	Shape string `json:"-"`
}

func (b Body) attr() string {
	if b.Type == "" && b.Shape == "" {
		return ""
	}
	return b.Type + "#" + b.Shape
}

// Response is one documented response of an operation.
type Response struct {
	Code        string `json:"code"`
	Description string `json:"description,omitempty"`
	Body        Body   `json:"body,omitzero"`
}

// Schema is a named payload shape.
type Schema struct {
	Name        string
	Description string
	Properties  []Property
}

// Property is one property of a schema.
type Property struct {
	Name        string `json:"name"`
	Type        string `json:"type,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// Attributes lists, per kind, the attributes an element can have. These are the
// only names a change may set, and the only things a fingerprint covers.
var Attributes = map[ref.Kind][]string{
	ref.Entity:     {"kind", "description"},
	ref.Field:      {"type", "nullable", "key", "default", "references", "description"},
	ref.Chart:      {"initial", "description"},
	ref.State:      {"kind", "parent", "initial", "entry", "exit", "description"},
	ref.Transition: {"cond", "description"},
	ref.Endpoint:   {"summary", "description", "deprecated", "tags", "params", "request", "responses"},
}

var boolAttrs = map[string]bool{"nullable": true, "key": true, "deprecated": true}

// HasAttribute reports whether elements of this kind have the named attribute.
func HasAttribute(kind ref.Kind, name string) bool {
	for _, a := range Attributes[kind] {
		if a == name {
			return true
		}
	}
	return false
}

// Normalize returns the canonical form of an attribute value. Runs of whitespace
// become one space, so rewrapping a description is not a change. A boolean is
// "true" or absent: "false", "no" and "" all mean absent.
func Normalize(name, value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if boolAttrs[name] {
		switch strings.ToLower(value) {
		case "true", "yes":
			return "true"
		default:
			return ""
		}
	}
	return value
}

// Elements flattens the model into its elements.
func (m *Model) Elements() *Set {
	s := NewSet()
	for _, e := range m.Entities {
		s.Put(ref.EntityOf(e.Name), map[string]string{"kind": e.Kind, "description": e.Description})
		for _, f := range e.Fields {
			s.Put(ref.FieldOf(e.Name, f.Name), map[string]string{
				"type":        f.Type,
				"nullable":    boolean(f.Nullable),
				"key":         boolean(f.Key),
				"default":     f.Default,
				"references":  f.References,
				"description": f.Description,
			})
		}
	}
	for _, c := range m.Charts {
		s.Put(ref.ChartOf(c.Name), map[string]string{"initial": c.Initial, "description": c.Description})
		for _, st := range c.States {
			s.Put(ref.StateOf(c.Name, st.ID), map[string]string{
				"kind":        st.Kind,
				"parent":      st.Parent,
				"initial":     st.Initial,
				"entry":       strings.Join(st.Entry, ", "),
				"exit":        strings.Join(st.Exit, ", "),
				"description": st.Description,
			})
		}
		for _, t := range c.Transitions {
			s.Put(t.Ref(c.Name), map[string]string{"cond": t.Cond, "description": t.Description})
		}
	}
	for _, e := range m.Endpoints {
		s.Put(ref.EndpointOf(e.Method, e.Path), e.attrs())
	}
	return s
}

func (e Endpoint) attrs() map[string]string {
	params := make([]string, 0, len(e.Params))
	for _, p := range e.Params {
		s := p.In + " " + p.Name + " " + p.Type
		if p.Required {
			s += " required"
		}
		params = append(params, s)
	}
	sort.Strings(params)
	responses := make([]string, 0, len(e.Responses))
	for _, r := range e.Responses {
		s := r.Code
		if b := r.Body.attr(); b != "" {
			s += " " + b
		}
		responses = append(responses, s)
	}
	sort.Strings(responses)
	tags := append([]string(nil), e.Tags...)
	sort.Strings(tags)
	return map[string]string{
		"summary":     e.Summary,
		"description": e.Description,
		"deprecated":  boolean(e.Deprecated),
		"tags":        strings.Join(tags, ", "),
		"params":      strings.Join(params, "; "),
		"request":     e.Request.attr(),
		"responses":   strings.Join(responses, "; "),
	}
}

func boolean(b bool) string {
	if b {
		return "true"
	}
	return ""
}
