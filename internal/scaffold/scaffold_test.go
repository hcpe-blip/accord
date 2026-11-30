package scaffold

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/boozt/insights/accord/internal/project"
)

// An agent meets a rule as a word in front of a finding. The instructions it is
// given must say what to do about every one of them, and the method must
// explain every one to people.
func TestEveryRuleIsExplained(t *testing.T) {
	agents := string(file("AGENTS.md"))
	method, err := os.ReadFile("../../docs/method.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range project.Rules {
		if !strings.Contains(agents, "`"+r.Name+"`") {
			t.Errorf("the agent instructions do not say what to do about %q", r.Name)
		}
		if r.Says == "" || !strings.HasSuffix(r.Says, ".") {
			t.Errorf("rule %q needs one sentence that says what it requires", r.Name)
		}
	}
	for _, name := range []string{project.RuleUnaccounted, project.RuleDiffers, project.RuleStale} {
		if !strings.Contains(string(method), "`"+name+"`") && !strings.Contains(string(method), "**"+name+"**") {
			t.Errorf("docs/method.md does not mention %q", name)
		}
	}
	// The instructions name the commands as they are.
	for _, cmd := range []string{"accord status", "accord show", "accord class", "accord raise", "accord confirm", "accord snapshot", "accord sync", "accord check", "accord work next", "accord work start", "accord work review"} {
		if !strings.Contains(agents, cmd) {
			t.Errorf("the agent instructions do not mention `%s`", cmd)
		}
	}
}

func TestTheSettingsSnippetIsJSON(t *testing.T) {
	var settings struct {
		Env   map[string]string
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(claudeSettings), &settings); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, claudeSettings)
	}
	if settings.Env["ACCORD_AGENT"] != "1" || settings.Hooks["PreToolUse"][0].Hooks[0].Command != hookCommand || settings.Hooks["Stop"][0].Hooks[0].Command != hookCommand {
		t.Errorf("unexpected settings:\n%s", claudeSettings)
	}
}

// The hook command passes accord's verdict through, and does nothing where accord is not installed.
func TestTheHookCommand(t *testing.T) {
	run := func(path string) (int, string) {
		cmd := exec.Command("sh", "-c", hookCommand)
		cmd.Env = []string{"PATH=" + path}
		cmd.Stdin = strings.NewReader("{}")
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), string(out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, string(out)
	}
	if code, out := run("/usr/bin:/bin"); code != 0 || out != "" {
		t.Errorf("without accord: exit %d, %q", code, out)
	}
	dir := t.TempDir()
	fake := "#!/bin/sh\necho blocked by accord >&2\nexit 2\n"
	if err := os.WriteFile(filepath.Join(dir, "accord"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out := run(dir + ":/usr/bin:/bin"); code != 2 || !strings.Contains(out, "blocked by accord") {
		t.Errorf("with accord: exit %d, %q", code, out)
	}
}
