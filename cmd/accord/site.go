package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"gitlab.com/boozt/insights/accord/internal/project"
	"gitlab.com/boozt/insights/accord/internal/site"
)

func cmdBuild(e *env, args []string) error {
	fs := flags(e, "build")
	out := fs.String("out", "site", "the directory to write the site to")
	single := fs.Bool("single", false, "write one self-contained index.html, to mail or attach")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	data, err := site.Load(root)
	if err != nil {
		return err
	}
	dir := *out
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	files, err := site.Write(dir, data, *single)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, files[0])
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = files[0]
	}
	fmt.Fprintf(e.stdout, "Wrote %s for %s. Open %s, or publish the directory.\n", plural(len(files), "file", "files"), data.Project.Name, rel)
	if data.Problems > 0 {
		fmt.Fprintf(e.stdout, "Note: `accord check` reports %s for this copy of the repository. The site shows them under Problems.\n", plural(data.Problems, "problem", "problems"))
	}
	return nil
}

func cmdServe(e *env, args []string) error {
	fs := flags(e, "serve")
	addr := fs.String("addr", "127.0.0.1:7117", "where to listen. Only addresses on this machine are answered")
	open := fs.Bool("open", false, "open the page in the browser")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	root, err := project.FindRoot(e.dir)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		// The usual port is taken, most likely by another project: take a free one.
		host, _, splitErr := net.SplitHostPort(*addr)
		if splitErr != nil {
			return err
		}
		if ln, err = net.Listen("tcp", net.JoinHostPort(host, "0")); err != nil {
			return err
		}
	}
	agent := agentEnv(e.getenv)
	srv := &http.Server{Handler: (&site.Server{Root: root, CanDecide: agent == ""}).Handler(), ReadHeaderTimeout: 5 * time.Second}
	url := "http://" + ln.Addr().String() + "/"
	fmt.Fprintf(e.stdout, "accord: %s\n", url)
	if agent == "" {
		fmt.Fprintln(e.stdout, "Deciders can record a decision on the page. Stop with Ctrl-C.")
	} else {
		fmt.Fprintf(e.stdout, "Read-only: this was started from an agent's session (%s is set), and deciding is for a person.\n", agent)
	}
	if *open {
		openBrowser(url)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func openBrowser(url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	_ = exec.Command(name, url).Start()
}
