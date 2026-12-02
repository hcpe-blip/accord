package model

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/boozt/insights/accord/internal/ref"
)

const nested = `<?xml version="1.0"?>
<scxml xmlns="http://www.w3.org/2005/07/scxml" name="order" version="2.1.0">
  <!-- The order is open. -->
  <state id="open" initial="draft">
    <state id="draft">
      <!-- The customer pressed pay. -->
      <transition event="order.pay" target="paid" cond="total &gt; 0"/>
    </state>
    <state id="paid">
      <onentry><script src="orders.reserve"/><raise event="order.reserved"/></onentry>
      <onexit><assign location="x" expr="1"/></onexit>
    </state>
    <transition event="order.cancel order.expire" target="cancelled"/>
    <transition event="order.note"/>
  </state>
  <parallel id="shipping">
    <state id="packing"/>
    <state id="billing"/>
  </parallel>
  <final id="cancelled"/>
</scxml>`

func TestSCXML(t *testing.T) {
	c, err := ParseSCXML([]byte(nested))
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "order" || c.Version != "2.1.0" || c.Initial != "open" || c.Description != "" {
		t.Errorf("chart: %+v", c)
	}
	described := strings.Replace(nested, "<scxml ", "<!-- The life of an order,\n     from cart to delivery. -->\n<scxml ", 1)
	if d, err := ParseSCXML([]byte(described)); err != nil || d.Description != "The life of an order, from cart to delivery." {
		t.Errorf("a comment right before <scxml> describes the chart: %q, %v", d.Description, err)
	}
	states := map[string]State{}
	for _, s := range c.States {
		states[s.ID] = s
	}
	if s := states["open"]; s.Description != "The order is open." || s.Initial != "draft" || s.Kind != "state" {
		t.Errorf("open: %+v", s)
	}
	if s := states["draft"]; s.Parent != "open" || s.Description != "" {
		t.Errorf("draft: %+v", s)
	}
	if s := states["paid"]; strings.Join(s.Entry, "|") != "orders.reserve|raise order.reserved" || strings.Join(s.Exit, "|") != "assign x" {
		t.Errorf("paid: %+v", s)
	}
	if states["shipping"].Kind != "parallel" || states["shipping"].Initial != "" || states["packing"].Parent != "shipping" || states["cancelled"].Kind != "final" {
		t.Errorf("kinds: %+v", states)
	}
	refs := map[ref.Ref]Transition{}
	for _, tr := range c.Transitions {
		refs[tr.Ref("order")] = tr
	}
	if tr, ok := refs["transition:order/draft/order.pay/paid"]; !ok || tr.Cond != "total > 0" || tr.Description != "The customer pressed pay." {
		t.Errorf("pay: %+v", refs)
	}
	if _, ok := refs["transition:order/open/order.cancel+order.expire/cancelled"]; !ok {
		t.Errorf("a transition on two events: %+v", refs)
	}
	if _, ok := refs["transition:order/open/order.note/-"]; !ok {
		t.Errorf("a transition without a target: %+v", refs)
	}

	bad := map[string]string{
		`<scxml><state/></scxml>`:                                                 "has no id",
		`<scxml><state id="a"/><state id="a"/></scxml>`:                           "defined twice",
		`<scxml><state id="a"><transition event="x" target="b"/></state></scxml>`: "which is not defined",
		`<scxml initial="z"><state id="a"/></scxml>`:                              "initial state z is not defined",
		`<scxml></scxml>`:       "no states",
		`<machine/>`:            "not <scxml>",
		`<scxml><state id="a">`: "not well-formed",
		`<scxml><state id="a"><transition event="x" target="a"/><transition event="x" target="a"/></state></scxml>`: "two transitions",
		`<scxml><state id="a b"/></scxml>`: "must not contain spaces",
	}
	for doc, want := range bad {
		if _, err := ParseSCXML([]byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseSCXML(%s): %v, want an error with %q", doc, err, want)
		}
	}
	if chartNameFromFile("charts/loan-1.2.scxml") != "loan" || chartNameFromFile("generation_job-v2.scxml") != "generation_job" || chartNameFromFile("plain.scxml") != "plain" {
		t.Error("chartNameFromFile is wrong")
	}
	if !NewerVersion("1.10", "1.9") || NewerVersion("1.9", "1.10") || NewerVersion("1.0", "1.0") || !NewerVersion("2", "1.9.9") || !NewerVersion("1.0.1", "1.0") {
		t.Error("NewerVersion is wrong")
	}
}

const swagger2 = `{
  "swagger": "2.0", "info": {"title": "T", "version": "1"},
  "parameters": {"limit": {"name": "limit", "in": "query", "type": "integer", "format": "int32"}},
  "definitions": {
    "Job": {"description": "A job.", "required": ["id"], "properties": {"id": {"type": "integer", "format": "int64"}, "tags": {"type": "array", "items": {"type": "string"}}}}
  },
  "paths": {
    "/jobs": {
      "parameters": [{"$ref": "#/parameters/limit"}],
      "get": {"summary": "List", "tags": ["jobs"], "responses": {"200": {"description": "ok", "schema": {"type": "array", "items": {"$ref": "#/definitions/Job"}}}}},
      "post": {"parameters": [{"name": "body", "in": "body", "schema": {"$ref": "#/definitions/Job"}}], "responses": {"201": {"description": "made"}}, "deprecated": true}
    }
  }
}`

const openapi3 = `{
  "openapi": "3.1.0", "info": {"title": "T", "version": "1"},
  "components": {"schemas": {
    "Node": {"type": "object", "properties": {"name": {"type": ["string", "null"]}, "children": {"type": "array", "items": {"$ref": "#/components/schemas/Node"}}}},
    "Kind": {"enum": ["a", "b"]}
  }},
  "paths": {
    "/nodes/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
        "responses": {"200": {"description": "ok", "content": {"text/plain": {"schema": {"type": "string"}}, "application/json": {"schema": {"$ref": "#/components/schemas/Node"}}}}}
      }
    }
  }
}`

func TestOpenAPI(t *testing.T) {
	api, err := ParseOpenAPI([]byte(swagger2))
	if err != nil {
		t.Fatal(err)
	}
	if api.Info.Spec != "Swagger 2.0" || len(api.Endpoints) != 2 {
		t.Fatalf("%+v", api)
	}
	get, post := api.Endpoints[0], api.Endpoints[1]
	if get.Method != "GET" || len(get.Params) != 1 || get.Params[0].Type != "integer (int32)" || get.Responses[0].Body.Type != "Job[]" || get.Responses[0].Body.Shape == "" {
		t.Errorf("GET: %+v", get)
	}
	if post.Request.Type != "Job" || !post.Deprecated || len(post.Params) != 1 {
		t.Errorf("POST: %+v", post)
	}
	if len(api.Schemas) != 1 || api.Schemas[0].Properties[0].Name != "id" || !api.Schemas[0].Properties[0].Required || api.Schemas[0].Properties[1].Type != "string[]" {
		t.Errorf("schemas: %+v", api.Schemas)
	}

	// A change deep inside a payload changes the endpoint. A changed example does not.
	deeper, _ := ParseOpenAPI([]byte(strings.Replace(swagger2, `"format": "int64"`, `"format": "int32"`, 1)))
	if deeper.Endpoints[0].Responses[0].Body.Shape == get.Responses[0].Body.Shape {
		t.Error("a changed property did not change the shape of the response")
	}
	example, _ := ParseOpenAPI([]byte(strings.Replace(swagger2, `"description": "A job.",`, `"description": "A job.", "example": {"id": 1},`, 1)))
	if example.Endpoints[0].Responses[0].Body.Shape != get.Responses[0].Body.Shape {
		t.Error("an example changed the shape of the response")
	}

	v3, err := ParseOpenAPI([]byte(openapi3))
	if err != nil {
		t.Fatal(err)
	}
	e := v3.Endpoints[0]
	if v3.Info.Spec != "OpenAPI 3.1.0" || e.Path != "/nodes/{id}" || e.Params[0].Type != "string (uuid)" || !e.Params[0].Required || e.Responses[0].Body.Type != "Node" {
		t.Errorf("v3: %+v", e)
	}
	if v3.Schemas[0].Name != "Kind" || v3.Schemas[1].Properties[0].Type != "Node[]" || v3.Schemas[1].Properties[1].Type != "string | null" {
		t.Errorf("v3 schemas: %+v", v3.Schemas)
	}

	for doc, want := range map[string]string{
		"openapi: 3.0.0\npaths: {}": "reads OpenAPI as JSON only",
		`{"paths": {}}`:             "neither",
		`{"swagger": `:              "not valid JSON",
	} {
		if _, err := ParseOpenAPI([]byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseOpenAPI(%q): %v, want an error with %q", doc, err, want)
		}
	}
}

func TestDataModel(t *testing.T) {
	src := `{"entities": [
	  {"name": "b.two", "fields": [{"name": "id", "type": "uuid", "key": true}, {"name": "one_id", "type": "uuid", "references": "a.one.id"}]},
	  {"name": "a.one", "kind": "table", "fields": [{"name": "id", "type": "uuid", "key": true}]}
	], "links": [{"when": "entity:a.one", "recheck": "entity:b.two"}]}`
	dm, err := ParseDataModel([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if dm.Entities[0].Name != "a.one" {
		t.Error("entities are not sorted")
	}
	data, err := dm.Encode()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "model.json")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	back, err := LoadDataModel(path)
	if err != nil || back.Checksum == "" || len(back.Entities) != 2 {
		t.Fatalf("round trip: %v %+v", err, back)
	}
	again, _ := back.Encode()
	if string(again) != string(data) {
		t.Error("encoding is not stable")
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"one_id"`, `"first_id"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDataModel(path); !errors.Is(err, ErrHandEdited) {
		t.Errorf("a hand edit: %v", err)
	}
	for doc, want := range map[string]string{
		`{"entities": [{"name": "a b", "fields": []}]}`:                                                     "without spaces",
		`{"entities": [{"name": "a.t", "fields": []}, {"name": "a.t", "fields": []}]}`:                      "listed twice",
		`{"entities": [{"name": "a.t", "fields": [{"name": "x"}]}]}`:                                        "has no type",
		`{"entities": [{"name": "a.t", "fields": [{"name": "x", "type": "int", "references": "a.u.id"}]}]}`: "not in the model",
		`{"entities": [{"name": "a.t", "fields": [{"name": "x.y", "type": "int"}]}]}`:                       "must not be empty or contain",
		`{"entities": [], "tables": []}`:                                                                    "unknown field",
		`{"entities": [], "links": [{"when": "nope", "recheck": "entity:a.t"}]}`:                            "not a reference",
	} {
		if _, err := ParseDataModel([]byte(doc)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseDataModel(%s): %v, want an error with %q", doc, err, want)
		}
	}
}

func TestFingerprints(t *testing.T) {
	m := Model{Entities: []Entity{{Name: "a.t", Kind: "table", Fields: []Field{{Name: "id", Type: "uuid", Key: true}, {Name: "note", Type: "text", Nullable: true, Description: "A  note,\n rewrapped."}}}}}
	s := m.Elements()
	entity, note := ref.Ref("entity:a.t"), ref.Ref("field:a.t.note")
	if a, _ := s.Attrs(note); a["description"] != "A note, rewrapped." || a["nullable"] != "true" {
		t.Errorf("attributes are not normalized: %v", a)
	}
	if a, _ := s.Attrs("field:a.t.id"); a["nullable"] != "" || a["key"] != "true" {
		t.Errorf("booleans: %v", a)
	}
	own, deep := s.Own(entity), s.Deep(entity)
	changed := s.Clone()
	changed.Put(note, map[string]string{"type": "varchar(40)"})
	if changed.Own(entity) != own {
		t.Error("a field changed the entity's own fingerprint")
	}
	if changed.Deep(entity) == deep {
		t.Error("a field did not change the entity's deep fingerprint")
	}
	if s.Deep(note) == changed.Deep(note) || s.Deep("field:a.t.id") != changed.Deep("field:a.t.id") {
		t.Error("field fingerprints are wrong")
	}
	if s.Deep("entity:a.gone") != Absent || s.Own("entity:a.gone") != Absent {
		t.Error("a missing element is not Absent")
	}
	changed.Delete(entity)
	if changed.Len() != 0 {
		t.Error("deleting an entity left its fields")
	}
	long := map[string]string{"description": strings.Repeat("x", 200), "type": "text"}
	if c := Compact(long); !strings.HasPrefix(c["description"], "#") || len(c["description"]) > 20 || c["type"] != "text" {
		t.Errorf("Compact: %v", c)
	}
	// A state that names itself as its parent must not hang the fingerprint.
	loop := NewSet()
	loop.Put("chart:c", nil)
	loop.Put("state:c/a", map[string]string{"parent": "b"})
	loop.Put("state:c/b", map[string]string{"parent": "a"})
	_ = loop.Deep("chart:c")
}
