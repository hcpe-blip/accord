package model

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// API is what accord reads from an OpenAPI or Swagger document.
type API struct {
	Info      APIInfo
	Endpoints []Endpoint
	Schemas   []Schema
}

// LoadOpenAPI reads a Swagger 2.0 or OpenAPI 3 document in JSON.
func LoadOpenAPI(path string) (API, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return API{}, err
	}
	return ParseOpenAPI(data)
}

var httpMethods = []string{"get", "post", "put", "patch", "delete", "head", "options", "trace"}

// ParseOpenAPI reads a Swagger 2.0 or OpenAPI 3 document in JSON.
func ParseOpenAPI(data []byte) (API, error) {
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		if t := strings.TrimSpace(string(data)); !strings.HasPrefix(t, "{") {
			return API{}, fmt.Errorf("the API document is not JSON. accord reads OpenAPI as JSON only: convert a YAML document in the snapshot step")
		}
		return API{}, fmt.Errorf("the API document is not valid JSON: %w", err)
	}
	d := &oaDoc{root: doc}
	var api API
	switch {
	case str(doc["swagger"]) != "":
		api.Info.Spec = "Swagger " + str(doc["swagger"])
	case str(doc["openapi"]) != "":
		api.Info.Spec = "OpenAPI " + str(doc["openapi"])
		d.v3 = true
	default:
		return API{}, fmt.Errorf("the document has neither a \"swagger\" nor an \"openapi\" field, so it is not an API description")
	}
	info := obj(doc["info"])
	api.Info.Title = str(info["title"])
	api.Info.Version = str(info["version"])
	api.Info.Description = str(info["description"])

	paths := obj(doc["paths"])
	for _, path := range sortedKeys(paths) {
		if !strings.HasPrefix(path, "/") {
			continue
		}
		item := obj(d.resolve(paths[path]))
		shared := arr(item["parameters"])
		for _, method := range httpMethods {
			op := obj(item[method])
			if op == nil {
				continue
			}
			e := Endpoint{
				Method:      strings.ToUpper(method),
				Path:        path,
				Summary:     str(op["summary"]),
				Description: str(op["description"]),
				Deprecated:  op["deprecated"] == true,
			}
			for _, t := range arr(op["tags"]) {
				e.Tags = append(e.Tags, str(t))
			}
			params := map[string]Param{}
			var order []string
			for _, raw := range append(append([]any(nil), shared...), arr(op["parameters"])...) {
				p := obj(d.resolve(raw))
				if p == nil {
					continue
				}
				if str(p["in"]) == "body" { // Swagger 2.0 puts the request body among the parameters
					e.Request = d.body(p["schema"])
					continue
				}
				if str(p["in"]) == "formData" {
					e.Request = Body{Type: "form", Shape: "form"}
				}
				typ := str(p["type"])
				if s := obj(p["schema"]); s != nil {
					typ = d.typeOf(s)
				} else if f := str(p["format"]); f != "" && typ != "" {
					typ += " (" + f + ")"
				}
				key := str(p["in"]) + " " + str(p["name"])
				if _, dup := params[key]; !dup {
					order = append(order, key)
				}
				params[key] = Param{Name: str(p["name"]), In: str(p["in"]), Type: typ, Required: p["required"] == true, Description: str(p["description"])}
			}
			for _, k := range order {
				e.Params = append(e.Params, params[k])
			}
			if rb := obj(d.resolve(op["requestBody"])); rb != nil {
				e.Request = d.content(rb["content"])
			}
			responses := obj(op["responses"])
			for _, code := range sortedKeys(responses) {
				r := obj(d.resolve(responses[code]))
				resp := Response{Code: code, Description: str(r["description"])}
				if d.v3 {
					resp.Body = d.content(r["content"])
				} else if r["schema"] != nil {
					resp.Body = d.body(r["schema"])
				}
				e.Responses = append(e.Responses, resp)
			}
			api.Endpoints = append(api.Endpoints, e)
		}
	}

	schemas := obj(doc["definitions"])
	if d.v3 {
		schemas = obj(obj(doc["components"])["schemas"])
	}
	for _, name := range sortedKeys(schemas) {
		s := obj(schemas[name])
		sc := Schema{Name: name, Description: str(s["description"])}
		required := map[string]bool{}
		for _, r := range arr(s["required"]) {
			required[str(r)] = true
		}
		props := obj(s["properties"])
		for _, pn := range sortedKeys(props) {
			p := obj(props[pn])
			sc.Properties = append(sc.Properties, Property{Name: pn, Type: d.typeOf(p), Required: required[pn], Description: str(p["description"])})
		}
		api.Schemas = append(api.Schemas, sc)
	}
	return api, nil
}

type oaDoc struct {
	root map[string]any
	v3   bool
}

// resolve follows a {"$ref": "#/a/b"} to the thing it names. Anything else comes back as is.
func (d *oaDoc) resolve(v any) any {
	for i := 0; i < 16; i++ {
		o := obj(v)
		p := str(o["$ref"])
		if p == "" {
			return v
		}
		v = d.pointer(p)
	}
	return nil
}

func (d *oaDoc) pointer(p string) any {
	if !strings.HasPrefix(p, "#/") {
		return nil // a reference to another file
	}
	var cur any = d.root
	for _, part := range strings.Split(p[2:], "/") {
		part = strings.NewReplacer("~1", "/", "~0", "~").Replace(part)
		o := obj(cur)
		if o == nil {
			return nil
		}
		cur = o[part]
	}
	return cur
}

// content picks the schema of an OpenAPI 3 content map, JSON first.
func (d *oaDoc) content(v any) Body {
	c := obj(v)
	if len(c) == 0 {
		return Body{}
	}
	keys := sortedKeys(c)
	pick := keys[0]
	for _, k := range keys {
		if strings.Contains(k, "json") {
			pick = k
			break
		}
	}
	schema := obj(c[pick])["schema"]
	if schema == nil {
		return Body{Type: pick, Shape: Hash(pick, 8)}
	}
	return d.body(schema)
}

func (d *oaDoc) body(schema any) Body {
	s := obj(schema)
	if s == nil {
		return Body{}
	}
	expanded, _ := json.Marshal(d.expand(schema, nil))
	return Body{Type: d.typeOf(s), Shape: Hash(string(expanded), 8)}
}

// expand inlines every reference so that two schemas hash the same exactly when
// they describe the same payload. Examples do not count, and a schema that
// contains itself keeps the reference at the point where it repeats.
func (d *oaDoc) expand(v any, stack []string) any {
	switch t := v.(type) {
	case map[string]any:
		if p := str(t["$ref"]); p != "" {
			for _, s := range stack {
				if s == p {
					return map[string]any{"$ref": p}
				}
			}
			return d.expand(d.pointer(p), append(stack, p))
		}
		out := make(map[string]any, len(t))
		for k, val := range t {
			if k == "example" || k == "examples" {
				continue
			}
			out[k] = d.expand(val, stack)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = d.expand(val, stack)
		}
		return out
	}
	return v
}

// typeOf names a schema in a few characters: "Loan", "Loan[]", "string (uuid)".
func (d *oaDoc) typeOf(s map[string]any) string {
	if p := str(s["$ref"]); p != "" {
		return p[strings.LastIndex(p, "/")+1:]
	}
	for _, key := range []string{"oneOf", "anyOf", "allOf"} {
		if list := arr(s[key]); len(list) > 0 {
			var names []string
			for _, item := range list {
				if o := obj(item); o != nil {
					names = append(names, d.typeOf(o))
				}
			}
			sep := " | "
			if key == "allOf" {
				sep = " & "
			}
			return strings.Join(names, sep)
		}
	}
	typ := str(s["type"])
	if list := arr(s["type"]); len(list) > 0 { // OpenAPI 3.1 allows ["string", "null"]
		var names []string
		for _, item := range list {
			names = append(names, str(item))
		}
		typ = strings.Join(names, " | ")
	}
	switch {
	case typ == "array":
		if items := obj(s["items"]); items != nil {
			return d.typeOf(items) + "[]"
		}
		return "array"
	case len(arr(s["enum"])) > 0:
		var vals []string
		for _, e := range arr(s["enum"]) {
			vals = append(vals, fmt.Sprint(e))
		}
		return "enum: " + strings.Join(vals, ", ")
	case typ == "" && s["properties"] != nil:
		return "object"
	}
	if f := str(s["format"]); f != "" && typ != "" {
		return typ + " (" + f + ")"
	}
	return typ
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
