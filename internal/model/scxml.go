package model

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// LoadSCXML reads one statechart from an SCXML file.
func LoadSCXML(path string) (Chart, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Chart{}, err
	}
	c, err := ParseSCXML(data)
	if err != nil {
		return Chart{}, err
	}
	if c.Name == "" {
		c.Name = chartNameFromFile(path)
	}
	return c, nil
}

var versionSuffix = regexp.MustCompile(`[-_.]v?\d+(\.\d+)*$`)

// chartNameFromFile turns "loan-1.2.scxml" into "loan".
func chartNameFromFile(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return versionSuffix.ReplaceAllString(base, "")
}

// xmlNode is an element of the document with the comment that came right before it.
// accord uses that comment as the description of a state or a transition, so the
// words the developers wrote next to the chart are the words a stakeholder reads.
type xmlNode struct {
	name     string
	attrs    map[string]string
	comment  string
	children []*xmlNode
}

func parseXML(data []byte) (*xmlNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*xmlNode
	var root *xmlNode
	pending := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.Comment:
			pending = strings.Join(strings.Fields(string(t)), " ")
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				pending = ""
			}
		case xml.StartElement:
			n := &xmlNode{name: t.Name.Local, attrs: map[string]string{}, comment: pending}
			pending = ""
			for _, a := range t.Attr {
				n.attrs[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("more than one root element")
				}
				root = n
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			pending = ""
		}
	}
	if root == nil {
		return nil, fmt.Errorf("the document is empty")
	}
	return root, nil
}

var stateKinds = map[string]string{"state": "state", "parallel": "parallel", "final": "final", "history": "history"}

// ParseSCXML reads one statechart. Name is empty when the document has none.
func ParseSCXML(data []byte) (Chart, error) {
	root, err := parseXML(data)
	if err != nil {
		return Chart{}, fmt.Errorf("not well-formed XML: %w", err)
	}
	if root.name != "scxml" {
		return Chart{}, fmt.Errorf("the root element is <%s>, not <scxml>", root.name)
	}
	// A comment right before <scxml> describes the chart, as one before a state describes the state.
	c := Chart{Name: root.attrs["name"], Version: root.attrs["version"], Initial: firstWord(root.attrs["initial"]), Description: root.comment}
	seen := map[string]bool{}
	var walk func(n *xmlNode, parent string) error
	walk = func(n *xmlNode, parent string) error {
		id := n.attrs["id"]
		if id == "" {
			return fmt.Errorf("a <%s> has no id: every state needs one, so that it can be referred to", n.name)
		}
		if strings.ContainsAny(id, " \t/") {
			return fmt.Errorf("state id %q must not contain spaces or slashes", id)
		}
		if seen[id] {
			return fmt.Errorf("state %s is defined twice", id)
		}
		seen[id] = true
		st := State{ID: id, Kind: stateKinds[n.name], Parent: parent, Description: n.comment, Initial: firstWord(n.attrs["initial"])}
		var nested []*xmlNode
		for _, ch := range n.children {
			switch ch.name {
			case "state", "parallel", "final", "history":
				nested = append(nested, ch)
			case "initial":
				for _, t := range ch.children {
					if t.name == "transition" {
						st.Initial = firstWord(t.attrs["target"])
					}
				}
			case "transition":
				c.Transitions = append(c.Transitions, Transition{
					From:        id,
					Event:       strings.Join(strings.Fields(ch.attrs["event"]), " "),
					To:          strings.Join(strings.Fields(ch.attrs["target"]), " "),
					Cond:        ch.attrs["cond"],
					Description: ch.comment,
				})
			case "onentry":
				st.Entry = append(st.Entry, actions(ch)...)
			case "onexit":
				st.Exit = append(st.Exit, actions(ch)...)
			}
		}
		if st.Kind == "state" && st.Initial == "" && len(nested) > 0 && n.name != "parallel" {
			for _, ch := range nested {
				if ch.name != "history" {
					st.Initial = ch.attrs["id"]
					break
				}
			}
		}
		c.States = append(c.States, st)
		for _, ch := range nested {
			if err := walk(ch, id); err != nil {
				return err
			}
		}
		return nil
	}
	for _, n := range root.children {
		if _, ok := stateKinds[n.name]; ok {
			if err := walk(n, ""); err != nil {
				return Chart{}, err
			}
		}
	}
	if len(c.States) == 0 {
		return Chart{}, fmt.Errorf("the chart has no states")
	}
	if c.Initial == "" {
		c.Initial = c.States[0].ID
	}
	if !seen[c.Initial] {
		return Chart{}, fmt.Errorf("the initial state %s is not defined", c.Initial)
	}
	dup := map[string]bool{}
	for _, t := range c.Transitions {
		for _, target := range strings.Fields(t.To) {
			if !seen[target] {
				return Chart{}, fmt.Errorf("a transition from %s goes to %s, which is not defined", t.From, target)
			}
		}
		key := t.From + "\x00" + t.Event + "\x00" + t.To
		if dup[key] {
			return Chart{}, fmt.Errorf("state %s has two transitions on %q to %q: accord tells transitions apart by state, event and target", t.From, t.Event, t.To)
		}
		dup[key] = true
	}
	for _, st := range c.States {
		if st.Initial != "" && !seen[st.Initial] {
			return Chart{}, fmt.Errorf("state %s starts in %s, which is not defined", st.ID, st.Initial)
		}
	}
	return c, nil
}

// actions describes the content of an <onentry> or <onexit> in a few words each.
func actions(n *xmlNode) []string {
	var out []string
	for _, ch := range n.children {
		switch {
		case ch.name == "script" && ch.attrs["src"] != "":
			out = append(out, ch.attrs["src"])
		case (ch.name == "raise" || ch.name == "send") && ch.attrs["event"] != "":
			out = append(out, ch.name+" "+ch.attrs["event"])
		case ch.name == "assign" && ch.attrs["location"] != "":
			out = append(out, "assign "+ch.attrs["location"])
		default:
			out = append(out, ch.name)
		}
	}
	return out
}

func firstWord(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// NewerVersion reports whether version a is newer than b. Versions are compared
// number by number ("1.10" is newer than "1.9"). Anything else compares as text.
func NewerVersion(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y string
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				return xn > yn
			}
		case x != y:
			return x > y
		}
	}
	return false
}
