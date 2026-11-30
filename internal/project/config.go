package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// The fixed layout. It is the same in every repository, which is what makes the
// method reusable: an agent or a person who knows one project knows them all.
const (
	Dir          = "accord"
	ConfigFile   = "accord/accord.json"
	LockFile     = "accord/accord.lock"
	DecisionsDir = "accord/decisions"
	DocsDir      = "accord/docs"
	DefaultModel = "accord/current/model.json"
)

// Config is accord/accord.json. People own this file: it names who decides and
// how much an agent may change without asking.
type Config struct {
	Accord      int               `json:"accord"`
	Project     string            `json:"project"`
	Description string            `json:"description,omitempty"`
	Sources     Sources           `json:"sources"`
	Snapshot    SnapshotConfig    `json:"snapshot,omitzero"`
	Deciders    []Decider         `json:"deciders"`
	Policy      map[string]string `json:"policy,omitempty"`
	Links       []model.Link      `json:"links,omitempty"`
	ADRs        string            `json:"adrs,omitempty"` // a pattern for the architecture decision records, such as docs/adr/*.md
	Repository  Repository        `json:"repository,omitzero"`
}

// Sources says where the current system is described.
type Sources struct {
	Model       string   `json:"model,omitempty"`       // the data model snapshot, normally accord/current/model.json
	Statecharts []string `json:"statecharts,omitempty"` // globs of SCXML files
	API         string   `json:"api,omitempty"`         // an OpenAPI or Swagger document in JSON
}

// SnapshotConfig holds the commands that regenerate a source from the code.
type SnapshotConfig struct {
	Model []string `json:"model,omitempty"` // prints the data model as JSON on standard output
}

// Decider is a person who may decide.
type Decider struct {
	Name   string   `json:"name"`
	Role   string   `json:"role,omitempty"`
	Emails []string `json:"emails,omitempty"` // the addresses this person commits with
}

// Repository says where the repository is hosted, for links from the interface.
type Repository struct {
	URL    string `json:"url,omitempty"`    // https://gitlab.com/group/project
	Branch string `json:"branch,omitempty"` // the main branch
}

// The three classes of change. Policy maps each kind of change to one of them.
const (
	ClassAutonomous = "autonomous" // nothing a stakeholder would notice: no record needed
	ClassNotify     = "notify"     // the agent may make it, and logs it as a notice
	ClassDecide     = "decide"     // blocks until the decider has chosen
)

var classRank = map[string]int{ClassAutonomous: 0, ClassNotify: 1, ClassDecide: 2}

// defaultPolicy is deliberately strict: everything needs a decision except
// wording. A project relaxes it in accord.json, where people can see it.
var defaultPolicy = map[string]string{
	"default":                 ClassDecide,
	"*.change.description":    ClassNotify,
	"endpoint.change.summary": ClassNotify,
	"endpoint.change.tags":    ClassNotify,
}

var policyKey = regexp.MustCompile(`^(default|(\*|entity|field|chart|state|transition|endpoint)(\.(add|remove|change(\.[a-z_]+)?))?)$`)

// Class returns the class of a change. facet is "add", "remove" or "change.<attribute>".
func (c *Config) Class(kind ref.Kind, facet string) string {
	keys := []string{string(kind) + "." + facet, "*." + facet}
	if strings.HasPrefix(facet, "change.") {
		keys = append(keys, string(kind)+".change", "*.change")
	}
	keys = append(keys, string(kind), "*", "default")
	for _, table := range []map[string]string{c.Policy, defaultPolicy} {
		for _, k := range keys {
			if v, ok := table[k]; ok {
				return v
			}
		}
	}
	return ClassDecide
}

// OpClass returns the class an op needs: the strictest of its parts.
func (c *Config) OpClass(op Op) string {
	switch op.Kind {
	case Add:
		return c.Class(op.Ref.Kind(), "add")
	case Remove:
		return c.Class(op.Ref.Kind(), "remove")
	}
	class := ClassAutonomous
	for attr := range op.To {
		if cl := c.Class(op.Ref.Kind(), "change."+attr); classRank[cl] > classRank[class] {
			class = cl
		}
	}
	return class
}

// Decider returns the decider with this name.
func (c *Config) Decider(name string) (Decider, bool) {
	for _, d := range c.Deciders {
		if strings.EqualFold(d.Name, strings.TrimSpace(name)) {
			return d, true
		}
	}
	return Decider{}, false
}

// DeciderNames lists the deciders, for messages.
func (c *Config) DeciderNames() string {
	names := make([]string, 0, len(c.Deciders))
	for _, d := range c.Deciders {
		names = append(names, d.Name)
	}
	return strings.Join(names, ", ")
}

// FindRoot walks up from dir to the directory that holds accord/accord.json.
func FindRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ConfigFile)); err == nil {
			return d, nil
		}
		if d == filepath.Dir(d) {
			return "", fmt.Errorf("no %s here or in any directory above %s. Run `accord init` in the root of the repository", ConfigFile, dir)
		}
	}
}

// loadConfig reads and checks accord.json. A config that cannot be parsed is an
// error. Everything else it objects to comes back as findings.
func loadConfig(root string) (*Config, []Finding, error) {
	data, err := os.ReadFile(filepath.Join(root, ConfigFile))
	if err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", ConfigFile, describeJSONError(data, err))
	}
	var fs []Finding
	bad := func(msg, fix string) {
		fs = append(fs, Finding{Rule: RuleConfig, Severity: Error, File: ConfigFile, Message: msg, Fix: fix})
	}
	if c.Accord != 1 {
		bad(fmt.Sprintf(`"accord" is %d, and this version of accord reads format 1`, c.Accord), `Set "accord": 1.`)
	}
	if strings.TrimSpace(c.Project) == "" {
		bad(`"project" is empty`, "Give the project the name stakeholders know it by.")
	}
	if c.Sources.Model == "" && len(c.Sources.Statecharts) == 0 && c.Sources.API == "" {
		bad(`"sources" names nothing`, "Point at least one of sources.model, sources.statecharts and sources.api at the files that describe the system.")
	}
	if len(c.Snapshot.Model) > 0 && c.Sources.Model == "" {
		c.Sources.Model = DefaultModel
	}
	if len(c.Deciders) == 0 {
		bad(`"deciders" is empty`, "Name at least one person who decides. A decision without a decider cannot be raised.")
	}
	seen := map[string]bool{}
	for _, d := range c.Deciders {
		key := strings.ToLower(strings.TrimSpace(d.Name))
		switch {
		case key == "":
			bad("a decider has no name", "Give every decider a name.")
		case seen[key]:
			bad(fmt.Sprintf("the decider %s is listed twice", d.Name), "List each person once.")
		}
		seen[key] = true
	}
	for _, k := range sortedPolicyKeys(c.Policy) {
		v := c.Policy[k]
		if !policyKey.MatchString(k) {
			bad(fmt.Sprintf("policy key %q is not understood", k), "Write a kind and a change, such as field.add, endpoint.remove, field.change.description or *.change.description, or default.")
		}
		if _, ok := classRank[v]; !ok {
			bad(fmt.Sprintf("policy %q is %q", k, v), "The classes are autonomous, notify and decide.")
		}
	}
	for i, l := range c.Links {
		for _, side := range []struct {
			name string
			r    *ref.Ref
		}{{"when", &c.Links[i].When}, {"recheck", &c.Links[i].Recheck}} {
			parsed, err := ref.Parse(string(*side.r))
			if err != nil || !parsed.IsElement() {
				bad(fmt.Sprintf("link %d: %q is not a reference to a part of the system", i+1, *side.r), "Write the "+side.name+" side as kind:path, such as entity:lending.loan or chart:loan.")
				continue
			}
			*side.r = parsed
		}
		if l.When == l.Recheck {
			bad(fmt.Sprintf("link %d points %s at itself", i+1, l.When), "A link names two different elements.")
		}
	}
	return &c, fs, nil
}

func sortedPolicyKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// describeJSONError adds the line number to a JSON syntax or type error.
func describeJSONError(data []byte, err error) error {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	offset := int64(-1)
	switch {
	case errors.As(err, &syn):
		offset = syn.Offset
	case errors.As(err, &typ):
		offset = typ.Offset
	}
	if offset < 0 || offset > int64(len(data)) {
		return err
	}
	line := 1 + bytes.Count(data[:offset], []byte("\n"))
	return fmt.Errorf("line %d: %w", line, err)
}
