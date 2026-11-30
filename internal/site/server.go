package site

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gitlab.com/boozt/insights/accord/internal/project"
)

// Server serves the interface for one repository on this machine. Every request
// reads the repository again, so the page is never older than the files.
type Server struct {
	Root string
	// CanDecide turns on the one write the page can make: recording a
	// decider's choice. The caller sets it only when a person started the server.
	CanDecide bool
	Now       func() time.Time
	Poll      time.Duration // how often to look for changes. 0 means 700ms
}

// Handler returns the server's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, indexHTML(s.data()))
	})
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(asset("style.css"))
	})
	mux.HandleFunc("GET /app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(asset("app.js"))
	})
	mux.HandleFunc("GET /data.js", func(w http.ResponseWriter, r *http.Request) {
		script, err := s.data().Script()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	mux.HandleFunc("GET /data.json", func(w http.ResponseWriter, r *http.Request) {
		j, err := s.data().JSON()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(j)
	})
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("POST /api/decide", s.decide)
	return local(mux)
}

// local refuses requests that did not come from a page this server served. The
// server listens on this machine only, but a web page elsewhere could still try
// to reach it through the browser, so the Host has to be a local name and a
// write has to carry a header that another site's page cannot send.
func local(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		ip := net.ParseIP(strings.Trim(host, "[]"))
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "accord serve answers on this machine only", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Accord") != "1" {
				http.Error(w, "missing X-Accord header", http.StatusForbidden)
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// data builds the page's data. When the repository cannot be read at all, the
// page still opens and says why.
func (s *Server) data() *Data {
	d, err := Load(s.Root)
	if err != nil {
		d = &Data{
			Accord:    1,
			Project:   ProjectInfo{Name: filepath.Base(s.Root)},
			Charts:    []Chart{},
			Decisions: []Decision{},
			Docs:      []Doc{},
			Elements:  map[string]*Element{},
			Model:     DataModel{Entities: []Entity{}, Relations: []Relation{}, Layout: Layout{Nodes: map[string]Rect{}}},
			API:       API{Endpoints: []Endpoint{}, Schemas: []Schema{}},
			Findings:  []project.Finding{{Rule: project.RuleConfig, Severity: project.Error, Message: err.Error(), Fix: "Put this right first: nothing else can be read until it is."}},
			Problems:  1,
		}
	}
	d.Mode = "local"
	d.CanDecide = s.CanDecide
	return d
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(v)
	}
	if !s.CanDecide {
		reply(http.StatusForbidden, map[string]string{"error": "This copy of the interface is read-only. Deciding is for a person who starts `accord serve` themselves."})
		return
	}
	var in struct{ ID, Option, By, Note string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		reply(http.StatusBadRequest, map[string]string{"error": "The request could not be read."})
		return
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	input := project.DecideInput{ID: in.ID, Option: in.Option, By: in.By, Note: in.Note, On: now()}
	if strings.HasPrefix(in.ID, "adr:") {
		file, err := project.DecideADR(s.Root, input)
		if err != nil {
			reply(http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
		reply(http.StatusOK, map[string]string{"file": file})
		return
	}
	d, err := project.Decide(s.Root, input)
	if err != nil {
		reply(http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	reply(http.StatusOK, map[string]string{"file": d.File})
}

// events tells the page when the repository changed, as server-sent events.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is not supported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	poll := s.Poll
	if poll == 0 {
		poll = 700 * time.Millisecond
	}
	last := s.fingerprint()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	beat := 0
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if now := s.fingerprint(); now != last {
				last = now
				fmt.Fprint(w, "event: change\ndata: 1\n\n")
				flusher.Flush()
			} else if beat++; beat%20 == 0 {
				fmt.Fprint(w, ": still here\n\n")
				flusher.Flush()
			}
		}
	}
}

// fingerprint changes when any file the interface is built from changes: the
// accord folder and the sources the config names.
func (s *Server) fingerprint() string {
	var entries []string
	stat := func(path string) {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(s.Root, path)
			entries = append(entries, fmt.Sprintf("%s %d %d", rel, info.Size(), info.ModTime().UnixNano()))
		}
	}
	_ = filepath.WalkDir(filepath.Join(s.Root, project.Dir), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			stat(path)
		}
		return nil
	})
	for _, file := range append(project.SourceFiles(s.Root), project.ADRFiles(s.Root)...) {
		stat(filepath.Join(s.Root, file))
	}
	sort.Strings(entries)
	sum := sha256.Sum256([]byte(strings.Join(entries, "\n")))
	return hex.EncodeToString(sum[:8])
}
