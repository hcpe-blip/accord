package site

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// copyExample puts a copy of examples/toolshed in a temporary directory.
func copyExample(t *testing.T) string {
	t.Helper()
	src, err := filepath.Abs("../../examples/toolshed")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func serve(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func TestTheServerServesThePageAndItsData(t *testing.T) {
	ts := serve(t, &Server{Root: copyExample(t)})
	code, page := get(t, ts.URL+"/")
	if code != 200 || !strings.Contains(page, "<title>Toolshed: accord</title>") || !strings.Contains(page, `src="app.js"`) {
		t.Errorf("GET /: %d\n%.300s", code, page)
	}
	for _, path := range []string{"/app.js", "/style.css", "/data.js"} {
		if code, body := get(t, ts.URL+path); code != 200 || len(body) < 100 {
			t.Errorf("GET %s: %d, %d bytes", path, code, len(body))
		}
	}
	code, body := get(t, ts.URL+"/data.json")
	var data Data
	if err := json.Unmarshal([]byte(body), &data); err != nil || code != 200 {
		t.Fatalf("GET /data.json: %d, %v", code, err)
	}
	if data.Mode != "local" || data.CanDecide || data.Project.Name != "Toolshed" || data.Problems != 0 {
		t.Errorf("unexpected data: mode %q, canDecide %v, project %q, problems %d", data.Mode, data.CanDecide, data.Project.Name, data.Problems)
	}
	if code, _ := get(t, ts.URL+"/accord/accord.json"); code != 404 {
		t.Errorf("the server hands out repository files: %d", code)
	}
}

func post(t *testing.T, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	for k, v := range headers {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func TestDecidingThroughThePage(t *testing.T) {
	root := copyExample(t)
	now := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	decision := `{"id":"0005","option":"a","by":"Marcus Lindqvist","note":"Members can ask at the desk."}`
	own := map[string]string{"X-Accord": "1", "Content-Type": "application/json"}

	// A server that an agent started is read-only.
	ro := serve(t, &Server{Root: root, CanDecide: false, Now: now})
	if code, body := post(t, ro.URL+"/api/decide", decision, own); code != http.StatusForbidden || !strings.Contains(body, "read-only") {
		t.Errorf("read-only server: %d %s", code, body)
	}

	ts := serve(t, &Server{Root: root, CanDecide: true, Now: now})
	// Another site's page cannot send the header, and cannot pretend to be this origin.
	if code, _ := post(t, ts.URL+"/api/decide", decision, map[string]string{"Content-Type": "application/json"}); code != http.StatusForbidden {
		t.Errorf("without the header: %d", code)
	}
	if code, _ := post(t, ts.URL+"/api/decide", decision, map[string]string{"X-Accord": "1", "Origin": "https://evil.example"}); code != http.StatusForbidden {
		t.Errorf("from another origin: %d", code)
	}
	if code, _ := post(t, ts.URL+"/api/decide", decision, map[string]string{"X-Accord": "1", "Host": "evil.example"}); code != http.StatusForbidden {
		t.Errorf("under another host name: %d", code)
	}
	// The wrong person, and an option that does not exist.
	if code, body := post(t, ts.URL+"/api/decide", `{"id":"0005","option":"a","by":"Dana Whitfield"}`, own); code != http.StatusUnprocessableEntity || !strings.Contains(body, "is for Marcus Lindqvist to decide") {
		t.Errorf("the wrong person: %d %s", code, body)
	}
	if code, body := post(t, ts.URL+"/api/decide", `{"id":"0005","option":"z","by":"Marcus Lindqvist"}`, own); code != http.StatusUnprocessableEntity || !strings.Contains(body, "has no option") {
		t.Errorf("a missing option: %d %s", code, body)
	}
	file := filepath.Join(root, "accord/decisions/0005-retired-tools-in-the-catalogue.md")
	if before, _ := os.ReadFile(file); !strings.Contains(string(before), "status: open") {
		t.Fatal("a refused request changed the decision")
	}

	code, body := post(t, ts.URL+"/api/decide", decision, own)
	if code != http.StatusOK {
		t.Fatalf("deciding: %d %s", code, body)
	}
	after, _ := os.ReadFile(file)
	for _, want := range []string{"status: decided", "decided: a", "decided_by: Marcus Lindqvist", "decided_on: 2026-12-01", "## Outcome\n\nMembers can ask at the desk."} {
		if !strings.Contains(string(after), want) {
			t.Errorf("the decided file lacks %q:\n%s", want, after)
		}
	}
	// The page's data follows, and the repository still passes its rules.
	_, body = get(t, ts.URL+"/data.json")
	var data Data
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		t.Fatal(err)
	}
	if data.Problems != 0 {
		t.Errorf("after deciding, the rules report %d problems: %+v", data.Problems, data.Findings)
	}
	for _, d := range data.Decisions {
		if d.ID == "0005" && (d.Status != "decided" || d.Phase != "planned" || len(d.Changes) != 1) {
			t.Errorf("decision 0005 after deciding: %+v", d)
		}
	}
	// Deciding twice is refused.
	if code, body := post(t, ts.URL+"/api/decide", decision, own); code != http.StatusUnprocessableEntity || !strings.Contains(body, "already decided") {
		t.Errorf("deciding twice: %d %s", code, body)
	}
}

func TestThePageHearsAboutChanges(t *testing.T) {
	root := copyExample(t)
	ts := serve(t, &Server{Root: root, Poll: 20 * time.Millisecond})
	res, err := http.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	waitFor := func(want string) bool {
		deadline := time.After(3 * time.Second)
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					return false
				}
				if l == want {
					return true
				}
			case <-deadline:
				return false
			}
		}
	}
	if !waitFor(": connected") {
		t.Fatal("the event stream did not open")
	}
	time.Sleep(60 * time.Millisecond)
	page := filepath.Join(root, "accord/docs/late-returns.md")
	data, _ := os.ReadFile(page)
	if err := os.WriteFile(page, append(data, []byte("\nOne more line.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if !waitFor("event: change") {
		t.Error("no change event after a page was edited")
	}
}

func TestABrokenRepositoryStillOpens(t *testing.T) {
	root := copyExample(t)
	if err := os.WriteFile(filepath.Join(root, "accord/accord.json"), []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := serve(t, &Server{Root: root})
	code, body := get(t, ts.URL+"/data.json")
	var data Data
	if err := json.Unmarshal([]byte(body), &data); err != nil || code != 200 {
		t.Fatalf("GET /data.json: %d %v", code, err)
	}
	if data.Problems != 1 || len(data.Findings) != 1 || !strings.Contains(data.Findings[0].Message, "accord/accord.json") {
		t.Errorf("unexpected: %+v", data.Findings)
	}
}

func TestEveryDrawingHasEveryElement(t *testing.T) {
	data, err := Load(copyExample(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range data.Model.Entities {
		if _, ok := data.Model.Layout.Nodes[e.Ref]; !ok {
			t.Errorf("%s has no place in the data model drawing", e.Ref)
		}
	}
	for _, r := range data.Model.Relations {
		if !strings.HasPrefix(r.Path, "M") {
			t.Errorf("relation %s has no path: %q", r.ID, r.Path)
		}
	}
	for _, c := range data.Charts {
		if c.Start == nil || c.StartPath == "" {
			t.Errorf("chart %s has no start marker", c.Name)
		}
		for _, s := range c.States {
			if _, ok := c.Layout.Nodes[s.Ref]; !ok {
				t.Errorf("%s has no place in the drawing of %s", s.Ref, c.Name)
			}
		}
		for _, tr := range c.Transitions {
			if len(tr.Paths) == 0 {
				t.Errorf("%s is not drawn", tr.Ref)
			}
			if tr.Label != "" && tr.LabelAt == nil {
				t.Errorf("%s has a label and no place for it", tr.Ref)
			}
			if strings.HasPrefix(tr.Label, "loan.") {
				t.Errorf("%s: the label %q repeats the chart's name", tr.Ref, tr.Label)
			}
		}
	}
	// Building twice gives the same bytes: a hosted copy only changes when the repository does.
	again, err := Load(copyExample(t))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := data.JSON()
	b, _ := again.JSON()
	if string(a) != string(b) {
		t.Error("two builds of the same repository differ")
	}
}

// A project with nothing but a statechart with states inside states, and a
// proposed column that points at a field that does not exist: the page is still built.
func TestNestedStatesAndLooseEndsAreDrawn(t *testing.T) {
	root := t.TempDir()
	write := func(file, content string) {
		t.Helper()
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("accord/accord.json", `{"accord": 1, "project": "Orders", "sources": {"model": "accord/current/model.json", "statecharts": ["*.scxml"]}, "deciders": [{"name": "Ada Park"}]}`)
	write("accord/current/model.json", `{"accord": 1, "entities": [{"name": "shop.order", "kind": "table", "fields": [{"name": "id", "type": "uuid", "key": true}]}]}`)
	write("order.scxml", `<scxml xmlns="http://www.w3.org/2005/07/scxml" name="order" initial="open">
  <state id="open" initial="draft">
    <state id="draft"><transition event="order.pay" target="paid"/></state>
    <state id="paid"><transition event="order.ship" target="shipping"/></state>
    <transition event="order.cancel" target="cancelled"/>
  </state>
  <parallel id="shipping">
    <state id="packing"><transition event="order.packed" target="done"/></state>
    <state id="billing"/>
  </parallel>
  <final id="done"/>
  <final id="cancelled"/>
</scxml>`)
	write("accord/decisions/0001-who-ordered.md", "---\ntitle: Should an order know its customer?\nclass: decide\nstatus: open\nraised: 2026-11-30\nraised_by: agent\ndecider: Ada Park\nrecommended: a\n---\n\n## Question\n\nShould an order know its customer?\n\n## Options\n\n### a: Yes\n\nAdd the link.\n\n```accord\nadd field:shop.order.customer_id\n  type: uuid\n  references: shop.customer.id\nadd state:order/refunded\n  kind: final\n  parent: open\nadd transition:order/paid/order.refund/refunded\n```\n\n### b: No\n\nLeave it.\n\n## Recommendation\n\nOption a.\n")
	data, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Charts) != 1 {
		t.Fatalf("charts: %d", len(data.Charts))
	}
	c := data.Charts[0]
	compound := map[string]bool{}
	for _, s := range c.States {
		compound[s.ID] = s.Compound
		if _, ok := c.Layout.Nodes[s.Ref]; !ok {
			t.Errorf("%s has no place in the drawing", s.Ref)
		}
	}
	if !compound["open"] || !compound["shipping"] || compound["draft"] || compound["refunded"] {
		t.Errorf("which states are frames: %v", compound)
	}
	open, draft, refunded := c.Layout.Nodes["state:order/open"], c.Layout.Nodes["state:order/draft"], c.Layout.Nodes["state:order/refunded"]
	inside := func(inner, outer Rect) bool {
		return inner.X >= outer.X && inner.Y >= outer.Y && inner.X+inner.W <= outer.X+outer.W && inner.Y+inner.H <= outer.Y+outer.H
	}
	if !inside(draft, open) || !inside(refunded, open) {
		t.Errorf("states are not inside their parent: open %+v, draft %+v, refunded %+v", open, draft, refunded)
	}
	for _, tr := range c.Transitions {
		if len(tr.Paths) == 0 {
			t.Errorf("%s is not drawn", tr.Ref)
		}
	}
	// The proposed column is on the table, and the relation to a field that is not there does not break the drawing.
	var found bool
	for _, f := range data.Model.Entities[0].Fields {
		if f.Name == "customer_id" && f.Ghost {
			found = true
		}
	}
	if !found {
		t.Error("the proposed column is not on the table")
	}
	// The rules say what is wrong with the proposal.
	var said bool
	for _, f := range data.Findings {
		if f.Rule == "impossible-change" && strings.Contains(f.Message, "references shop.customer.id") {
			said = true
		}
	}
	if !said {
		t.Errorf("no finding about the reference to a missing field: %+v", data.Findings)
	}
}

func TestThePageHasTheWork(t *testing.T) {
	data, err := Load(copyExample(t))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]WorkItem{}
	for _, w := range data.Work {
		byID[w.ID] = w
	}
	if len(byID) != 3 || byID["0001"].Status != "done" || byID["0003"].Status != "draft" {
		t.Fatalf("work items: %+v", data.Work)
	}
	ready := byID["0002"]
	if !ready.Blocked || len(ready.Needs) != 1 || !ready.Needs[0].Waiting || ready.Needs[0].Effective != "open" {
		t.Errorf("0002 is ready and waits for the open decision 0004: %+v", ready)
	}
	if !strings.Contains(ready.DoneWhen, `type="checkbox"`) || !strings.Contains(ready.Goal, "<p>") || ready.Summary == "" {
		t.Errorf("0002 is not rendered: goal %q, done when %q", ready.Goal, ready.DoneWhen)
	}
	if byID["0001"].Blocked || byID["0001"].Problem {
		t.Errorf("0001 is done and in good standing: %+v", byID["0001"])
	}
	for _, d := range data.Decisions {
		if d.ID == "0004" && (len(d.Work) != 1 || d.Work[0] != "0002") {
			t.Errorf("decision 0004 does not list the work that needs it: %v", d.Work)
		}
	}
	// The page is drawn from the same text a person wrote: nothing in it runs.
	dir := copyExample(t)
	file := filepath.Join(dir, "accord/work/0003-show-the-late-fee.md")
	src, _ := os.ReadFile(file)
	if err := os.WriteFile(file, []byte(strings.Replace(string(src), "A member sees", "<script>alert(1)</script> A member sees", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range data.Work {
		if strings.Contains(w.Goal, "<script>") {
			t.Errorf("raw HTML in a work item reaches the page: %s", w.Goal)
		}
	}
}
