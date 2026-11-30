package site

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/boozt/insights/accord/internal/project"
)

//go:embed web/index.html web/style.css web/app.js
var web embed.FS

func asset(name string) []byte {
	data, err := web.ReadFile("web/" + name)
	if err != nil {
		panic(err) // the files are compiled in
	}
	return data
}

// Load reads the project at root and builds the page's data from it.
func Load(root string) (*Data, error) {
	p, err := project.Load(root)
	if err != nil {
		return nil, err
	}
	return Build(p, p.Evaluate())
}

// JSON encodes the data. Go escapes <, > and & in JSON strings, so the result
// is also safe inside a <script> element.
func (d *Data) JSON() ([]byte, error) {
	return json.Marshal(d)
}

// Script returns the data as the script the page loads.
func (d *Data) Script() ([]byte, error) {
	j, err := d.JSON()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("window.ACCORD_DATA = ")
	b.Write(j)
	b.WriteString(";\n")
	return b.Bytes(), nil
}

func indexHTML(d *Data) string {
	page := string(asset("index.html"))
	return strings.Replace(page, "<title>accord</title>", "<title>"+html.EscapeString(d.Project.Name)+": accord</title>", 1)
}

// Write writes the interface as a static site into dir and returns the files it
// wrote. The site works from any web server, and also when index.html is opened
// straight from disk. With single true it is one self-contained index.html,
// which can be mailed or attached.
func Write(dir string, d *Data, single bool) ([]string, error) {
	script, err := d.Script()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	page := indexHTML(d)
	if single {
		page = strings.Replace(page, `<link rel="stylesheet" href="style.css">`, "<style>\n"+string(asset("style.css"))+"</style>", 1)
		page = strings.Replace(page, `<script src="data.js"></script>`, "<script>\n"+string(script)+"</script>", 1)
		page = strings.Replace(page, `<script src="app.js"></script>`, "<script>\n"+string(asset("app.js"))+"</script>", 1)
		if strings.Contains(page, `src="app.js"`) || strings.Contains(page, `href="style.css"`) {
			return nil, fmt.Errorf("the page template changed and could not be made self-contained")
		}
		files["index.html"] = []byte(page)
	} else {
		files["index.html"] = []byte(page)
		files["style.css"] = asset("style.css")
		files["app.js"] = asset("app.js")
		files["data.js"] = script
	}
	var written []string
	for _, name := range []string{"index.html", "style.css", "app.js", "data.js"} {
		content, ok := files[name]
		if !ok {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return nil, err
		}
		written = append(written, path)
	}
	return written, nil
}
