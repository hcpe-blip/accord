package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/model"
	"gitlab.com/boozt/insights/accord/internal/ref"
)

// Project is everything accord knows about one repository.
type Project struct {
	Root      string
	Config    *Config
	Model     *model.Model
	Current   *model.Set // the elements of Model
	Decisions []*Decision
	ADRs      []*ADR
	Docs      []*Doc
	Work      []*WorkItem
	Lock      *Lock
	HasLock   bool

	loadFindings []Finding
}

// Load reads the project at root. It fails only when there is nothing to work
// with: no config, or a lock that cannot be read. Everything else that is wrong
// becomes a finding, so that one `accord check` reports all of it.
func Load(root string) (*Project, error) {
	cfg, findings, err := loadConfig(root)
	if err != nil {
		return nil, err
	}
	p := &Project{Root: root, Config: cfg, Model: &model.Model{}, loadFindings: findings}
	p.loadModel()
	p.loadCharts()
	p.loadAPI()
	p.Model.Links = append(p.Model.Links, cfg.Links...)
	p.Current = p.Model.Elements()
	p.loadDecisions()
	p.loadADRs()
	p.loadDocs()
	p.loadWork()
	p.Lock, p.HasLock, err = loadLock(root)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Project) report(rule, file string, line int, msg, fix string) {
	p.loadFindings = append(p.loadFindings, Finding{Rule: rule, Severity: Error, File: file, Line: line, Message: msg, Fix: fix})
}

func (p *Project) loadModel() {
	file := p.Config.Sources.Model
	if file == "" {
		return
	}
	hasCommand := len(p.Config.Snapshot.Model) > 0
	dm, err := model.LoadDataModel(filepath.Join(p.Root, file))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fix := "Create it with `accord snapshot`."
		if !hasCommand {
			fix = "Set snapshot.model in accord/accord.json to a command that prints the data model, then run `accord snapshot`."
		}
		p.report(RuleSource, file, 0, "the data model snapshot does not exist", fix)
		return
	case errors.Is(err, model.ErrHandEdited):
		p.report(RuleHandEdited, file, 0, "the data model snapshot was edited by hand: its checksum does not match its content", "Change the database schema, then run `accord snapshot`. To propose a change that is not built yet, write it in a decision.")
	case err != nil:
		p.report(RuleSource, file, 0, err.Error(), "Run `accord snapshot` to write it again.")
		return
	}
	if dm.Checksum == "" && hasCommand {
		p.report(RuleHandEdited, file, 0, "the data model snapshot has no checksum, so it was not written by `accord snapshot`", "Run `accord snapshot`.")
	}
	p.Model.Entities = dm.Entities
	p.Model.Links = append(p.Model.Links, dm.Links...)
}

func (p *Project) loadCharts() {
	byName := map[string]model.Chart{}
	for _, pattern := range p.Config.Sources.Statecharts {
		files, err := glob(p.Root, pattern)
		if err != nil {
			p.report(RuleConfig, ConfigFile, 0, fmt.Sprintf("sources.statecharts: %q is not a valid pattern", pattern), "")
			continue
		}
		if len(files) == 0 {
			p.report(RuleSource, ConfigFile, 0, fmt.Sprintf("sources.statecharts: %q matches no files", pattern), "Point it at the SCXML files, or remove the pattern.")
		}
		for _, file := range files {
			c, err := model.LoadSCXML(filepath.Join(p.Root, file))
			if err != nil {
				p.report(RuleSource, file, 0, err.Error(), "")
				continue
			}
			c.File = file
			// Several versions of one chart may live side by side while old
			// machines finish. The newest is the current one.
			if old, ok := byName[c.Name]; ok && !model.NewerVersion(c.Version, old.Version) && !(c.Version == old.Version && c.File > old.File) {
				continue
			}
			byName[c.Name] = c
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if _, err := ref.Parse("chart:" + n); err != nil {
			p.report(RuleSource, byName[n].File, 0, fmt.Sprintf("the chart name %q cannot be referred to", n), "Give the chart a name without spaces or slashes.")
			continue
		}
		p.Model.Charts = append(p.Model.Charts, byName[n])
	}
}

func (p *Project) loadAPI() {
	file := p.Config.Sources.API
	if file == "" {
		return
	}
	api, err := model.LoadOpenAPI(filepath.Join(p.Root, file))
	if errors.Is(err, fs.ErrNotExist) {
		p.report(RuleSource, file, 0, "the API document does not exist", "Generate it the way the project does, or correct sources.api in accord/accord.json.")
		return
	}
	if err != nil {
		p.report(RuleSource, file, 0, err.Error(), "")
		return
	}
	api.Info.File = file
	p.Model.API = api.Info
	p.Model.Endpoints = api.Endpoints
	p.Model.Schemas = api.Schemas
}

func (p *Project) loadDecisions() {
	entries, err := os.ReadDir(filepath.Join(p.Root, DecisionsDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.report(RuleSource, DecisionsDir, 0, err.Error(), "")
		return
	}
	byID := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || strings.EqualFold(e.Name(), "README.md") {
			continue
		}
		file := DecisionsDir + "/" + e.Name()
		data, err := os.ReadFile(filepath.Join(p.Root, file))
		if err != nil {
			p.report(RuleSource, file, 0, err.Error(), "")
			continue
		}
		d, findings := parseDecision(file, data)
		p.loadFindings = append(p.loadFindings, findings...)
		if d == nil {
			continue
		}
		if other, dup := byID[d.ID]; dup {
			p.report(RuleDuplicateID, file, 0, fmt.Sprintf("%s has the same number as %s", e.Name(), filepath.Base(other)), "Give the newer of the two the next free number. This happens when two branches each raise a decision.")
			continue
		}
		byID[d.ID] = file
		p.Decisions = append(p.Decisions, d)
	}
	sort.Slice(p.Decisions, func(i, j int) bool { return p.Decisions[i].ID < p.Decisions[j].ID })
}

func (p *Project) loadDocs() {
	dir := filepath.Join(p.Root, DocsDir)
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		file := DocsDir + "/" + rel
		data, err := os.ReadFile(path)
		if err != nil {
			p.report(RuleSource, file, 0, err.Error(), "")
			return nil
		}
		d, findings := parseDoc(file, strings.TrimSuffix(rel, ".md"), data)
		p.loadFindings = append(p.loadFindings, findings...)
		if d != nil {
			p.Docs = append(p.Docs, d)
		}
		return nil
	})
	sort.SliceStable(p.Docs, func(i, j int) bool {
		a, b := p.Docs[i], p.Docs[j]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return a.Slug < b.Slug
	})
}

// Decision returns the decision with this number.
func (p *Project) Decision(id string) (*Decision, bool) {
	for _, d := range p.Decisions {
		if d.ID == id {
			return d, true
		}
	}
	return nil, false
}

// Doc returns the page with this slug.
func (p *Project) Doc(slug string) (*Doc, bool) {
	for _, d := range p.Docs {
		if d.Slug == slug {
			return d, true
		}
	}
	return nil, false
}

// glob expands a pattern relative to root and returns paths relative to root,
// with forward slashes, sorted. Besides what filepath.Match understands, "**"
// matches any number of directories.
func glob(root, pattern string) ([]string, error) {
	pattern = filepath.ToSlash(pattern)
	if !strings.Contains(pattern, "**") {
		matches, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(pattern)))
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(matches))
		for _, m := range matches {
			if rel, err := filepath.Rel(root, m); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		sort.Strings(out)
		return out, nil
	}
	re, err := globRegexp(pattern)
	if err != nil {
		return nil, err
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if name := e.Name(); path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if rel = filepath.ToSlash(rel); re.MatchString(rel) {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, nil
}

// globRegexp turns a pattern with "*", "?" and "**" into a regular expression
// that matches paths relative to the root, with forward slashes.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	var expr strings.Builder
	expr.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; {
		case strings.HasPrefix(pattern[i:], "**/"):
			expr.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			expr.WriteString(".*")
			i++
		case c == '*':
			expr.WriteString("[^/]*")
		case c == '?':
			expr.WriteString("[^/]")
		default:
			expr.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	expr.WriteString("$")
	return regexp.Compile(expr.String())
}

// SourceFiles lists the files the current model is read from, as paths from the
// repository root: the data model snapshot, the statecharts and the API document.
func SourceFiles(root string) []string {
	cfg, _, err := loadConfig(root)
	if err != nil {
		return nil
	}
	var out []string
	if cfg.Sources.Model != "" {
		out = append(out, cfg.Sources.Model)
	}
	for _, pattern := range cfg.Sources.Statecharts {
		files, _ := glob(root, pattern)
		out = append(out, files...)
	}
	if cfg.Sources.API != "" {
		out = append(out, cfg.Sources.API)
	}
	return out
}
