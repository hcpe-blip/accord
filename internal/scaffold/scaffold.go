// Package scaffold sets a repository up for accord and holds what a coding
// agent needs to work in one: the instructions, and the hooks that stop the
// few things an agent must never do.
package scaffold

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/project"
)

//go:embed files/AGENTS.md files/README.md files/postgres.sql
var files embed.FS

func file(name string) []byte {
	data, err := files.ReadFile("files/" + name)
	if err != nil {
		panic(err) // compiled in
	}
	return data
}

// Adapter returns a ready-made snapshot adapter.
func Adapter(name string) ([]byte, error) {
	switch name {
	case "postgres", "postgresql":
		return file("postgres.sql"), nil
	}
	return nil, fmt.Errorf("there is no adapter %q. The one that ships is: postgres. Any command that prints the data model as JSON will do: see docs/method.md", name)
}

// Options are the answers `accord init` needs.
type Options struct {
	Project  string
	Deciders []string // "Name" or "Name, Role"
	Adapter  string   // "" or "postgres"
}

// Init sets up the accord folder and the agent pack in root. Run again in a
// repository that already has accord, it leaves the config, the decisions and
// the pages alone and brings the agent pack up to date. It returns what it did
// and what is left for a person to do.
func Init(root string, o Options) ([]string, error) {
	var report []string
	did := func(format string, a ...any) { report = append(report, fmt.Sprintf(format, a...)) }

	configPath := filepath.Join(root, project.ConfigFile)
	_, err := os.Stat(configPath)
	fresh := errors.Is(err, fs.ErrNotExist)
	if err != nil && !fresh {
		return nil, err
	}
	if fresh {
		cfg, notes, err := newConfig(root, o)
		if err != nil {
			return nil, err
		}
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := write(configPath, append(data, '\n')); err != nil {
			return nil, err
		}
		did("Created %s", project.ConfigFile)
		report = append(report, notes...)
		for _, dir := range []string{project.DecisionsDir, project.DocsDir} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				return nil, err
			}
			keep := filepath.Join(root, dir, ".gitkeep")
			if entries, _ := os.ReadDir(filepath.Join(root, dir)); len(entries) == 0 {
				if err := write(keep, nil); err != nil {
					return nil, err
				}
			}
		}
		if o.Adapter != "" {
			sql, err := Adapter(o.Adapter)
			if err != nil {
				return nil, err
			}
			if err := write(filepath.Join(root, project.Dir, "adapters", "postgres.sql"), sql); err != nil {
				return nil, err
			}
			did("Created %s/adapters/postgres.sql", project.Dir)
		}
	}

	// The agent pack. These files belong to accord and are rewritten on every init.
	for name, target := range map[string]string{"AGENTS.md": "AGENTS.md", "README.md": "README.md"} {
		if err := write(filepath.Join(root, project.Dir, target), file(name)); err != nil {
			return nil, err
		}
	}
	for _, link := range []string{"CLAUDE.md", "GEMINI.md"} {
		path := filepath.Join(root, project.Dir, link)
		_ = os.Remove(path)
		if err := os.Symlink("AGENTS.md", path); err != nil {
			// A file system without links: a copy does the same job.
			if err := write(path, file("AGENTS.md")); err != nil {
				return nil, err
			}
		}
	}
	did("Wrote the agent instructions: %s/AGENTS.md (CLAUDE.md and GEMINI.md link to it)", project.Dir)

	target, err := rootInstructions(root)
	if err != nil {
		return nil, err
	}
	did("Added the accord section to %s", target)

	settings := filepath.Join(root, ".claude", "settings.json")
	if _, err := os.Stat(settings); errors.Is(err, fs.ErrNotExist) {
		if err := write(settings, []byte(claudeSettings)); err != nil {
			return nil, err
		}
		did("Created .claude/settings.json with the accord hooks")
	} else {
		report = append(report,
			"To do, by a person: .claude/settings.json exists, so accord did not touch it. Merge this into it:",
			indent(claudeSnippet, "    "))
	}

	if fresh {
		p, err := project.Load(root)
		if err != nil {
			return nil, err
		}
		blocked := false
		for _, f := range p.Evaluate().Findings {
			if f.Rule == project.RuleSource || f.Rule == project.RuleConfig {
				blocked = true
			}
		}
		if blocked {
			report = append(report, "To do: run `accord snapshot` once the snapshot command works, then `accord sync` to record the baseline, then `accord check`.")
		} else {
			if _, _, _, err := project.Sync(root); err != nil {
				return nil, err
			}
			did("Recorded the system as it is in %s: this is the baseline", project.LockFile)
		}
		report = append(report,
			"To do: add `accord check` to the project's checks and to CI, and `accord snapshot --check` where CI has a database.",
			"To do: have the files under accord/ owned by people in CODEOWNERS: accord.json and decisions/ at least.")
	}
	return report, nil
}

func newConfig(root string, o Options) (*project.Config, []string, error) {
	var notes []string
	if len(o.Deciders) == 0 {
		return nil, nil, errors.New("name at least one person who decides: accord init --decider \"Name, Role\". Decisions are raised for a named person, so there has to be one")
	}
	cfg := &project.Config{Accord: 1, Project: strings.TrimSpace(o.Project)}
	if cfg.Project == "" {
		cfg.Project = filepath.Base(root)
	}
	for _, d := range o.Deciders {
		name, role, _ := strings.Cut(d, ",")
		if strings.TrimSpace(name) == "" {
			return nil, nil, fmt.Errorf("--decider %q has no name", d)
		}
		cfg.Deciders = append(cfg.Deciders, project.Decider{Name: strings.TrimSpace(name), Role: strings.TrimSpace(role)})
	}

	charts := find(root, ".scxml")
	if len(charts) > 0 {
		dir := filepath.ToSlash(filepath.Dir(charts[0]))
		same := true
		for _, c := range charts {
			if filepath.ToSlash(filepath.Dir(c)) != dir {
				same = false
			}
		}
		pattern := "**/*.scxml"
		if same {
			pattern = dir + "/*.scxml"
		}
		cfg.Sources.Statecharts = []string{pattern}
		notes = append(notes, fmt.Sprintf("Found %d statechart file(s): sources.statecharts is %q", len(charts), pattern))
	}
	for _, name := range []string{"openapi.json", "swagger.json"} {
		if found := find(root, name); len(found) > 0 {
			cfg.Sources.API = filepath.ToSlash(found[0])
			notes = append(notes, fmt.Sprintf("Found the API document: sources.api is %q", cfg.Sources.API))
			break
		}
	}
	switch o.Adapter {
	case "":
		notes = append(notes, "To do: the data model has no source yet. Set snapshot.model in accord/accord.json to a command that prints it as JSON. `accord init --adapter postgres` writes a query that does it for PostgreSQL.")
	default:
		cfg.Sources.Model = project.DefaultModel
		cfg.Snapshot.Model = []string{"psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-f", "accord/adapters/postgres.sql"}
		notes = append(notes, "To do: snapshot.model runs psql with the connection your environment gives it. Change the command to how this project reaches its local database, for example through docker compose.")
	}
	if cfg.Sources.Model == "" && len(cfg.Sources.Statecharts) == 0 && cfg.Sources.API == "" {
		// A config has to name a source. The data model is the one every project has.
		cfg.Sources.Model = project.DefaultModel
	}
	return cfg, notes, nil
}

// find lists files under root whose name ends in suffix, as paths from root.
// It skips hidden directories, dependencies and build output.
func find(root, suffix string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "site" || name == "tmp" || name == "dist" || name == "build") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, suffix) {
			if rel, err := filepath.Rel(root, path); err == nil {
				out = append(out, rel)
			}
		}
		return nil
	})
	return out
}

const (
	blockStart = "<!-- accord:start -->"
	blockEnd   = "<!-- accord:end -->"
)

const rootBlock = blockStart + `
## accord

This project uses accord to keep its data model, statecharts, API and decisions
in step with the people it is built for. Read ` + "`accord/AGENTS.md`" + ` before you change
the data model, a statechart or the API, or anything under ` + "`accord/`" + `.

- A change to those needs a decided decision or a notice. ` + "`accord class <change>`" + ` says
  which, before you make it.
- You never decide, and you never build what an open decision proposes.
- Done includes ` + "`accord check`" + ` passing. Report its last line.
` + blockEnd + "\n"

// rootInstructions puts the accord section into the repository's agent
// instructions: AGENTS.md when there is one, CLAUDE.md when that is the file the
// project uses, a new AGENTS.md otherwise. It returns the file it wrote.
func rootInstructions(root string) (string, error) {
	target := "AGENTS.md"
	if _, err := os.Stat(filepath.Join(root, "AGENTS.md")); errors.Is(err, fs.ErrNotExist) {
		if info, err := os.Lstat(filepath.Join(root, "CLAUDE.md")); err == nil && info.Mode().IsRegular() {
			target = "CLAUDE.md"
		}
	}
	path := filepath.Join(root, target)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	text := string(data)
	start, end := strings.Index(text, blockStart), strings.Index(text, blockEnd)
	switch {
	case start >= 0 && end > start:
		text = text[:start] + strings.TrimSuffix(rootBlock, "\n") + text[end+len(blockEnd):]
	case strings.TrimSpace(text) == "":
		text = "# " + target + "\n\n" + rootBlock
	default:
		text = strings.TrimRight(text, "\n") + "\n\n" + rootBlock
	}
	return target, write(path, []byte(text))
}

// hookCommand runs accord's hook when accord is installed, and does nothing
// when it is not: a guard that errors on every tool call for someone without
// the binary would get switched off. The check in CI is the gate either way.
const hookCommand = `if command -v accord >/dev/null 2>&1; then accord hook; fi`

var claudeSnippet = `"env": { "ACCORD_AGENT": "1" },
"hooks": {
  "PreToolUse": [
    { "matcher": "Edit|Write|MultiEdit|Bash", "hooks": [{ "type": "command", "command": ` + jsonString(hookCommand) + ` }] }
  ],
  "Stop": [
    { "hooks": [{ "type": "command", "command": ` + jsonString(hookCommand) + ` }] }
  ]
}`

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var claudeSettings = "{\n" + indent(claudeSnippet, "  ") + "\n}\n"

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, data) {
		return nil
	}
	return os.WriteFile(path, data, 0o644)
}
