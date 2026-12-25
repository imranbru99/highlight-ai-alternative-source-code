package app

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

var (
	special = regexp.MustCompile("[\\\\`*_\\[\\]<>#|~&!]")
	bullet  = regexp.MustCompile(`(?m)^(\s*)([-+=]|\d+[.)])`)
	notName = regexp.MustCompile(`[^a-z0-9]+`)
)

// plain writes typed text so that Markdown readers show it as it was typed.
func plain(s string) string {
	s = special.ReplaceAllString(s, `\$0`)
	return bullet.ReplaceAllStringFunc(s, func(m string) string { return m[:len(m)-1] + `\` + m[len(m)-1:] })
}

// filename makes a safe name for a download.
func filename(title, other string) string {
	n := strings.Trim(notName.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(n) > 60 {
		n = strings.Trim(n[:60], "-")
	}
	if n == "" {
		return other
	}
	return n
}

// markdown writes a guide. name returns the file of a step's picture, or nothing.
func (g guide) markdown(name func(step) string) string {
	var sb strings.Builder
	para := func(s string) {
		if s != "" {
			sb.WriteString("\n" + strings.ReplaceAll(strings.ReplaceAll(plain(s), "\n\n", "\x00"), "\n", "\\\n") + "\n")
		}
	}
	fmt.Fprintf(&sb, "# %s\n", plain(g.Title))
	para(g.Intro)
	for _, x := range g.Steps {
		c := x.Caption
		if c == "" {
			c = "Step"
		}
		fmt.Fprintf(&sb, "\n## %d. %s\n", x.No, plain(c))
		para(x.Text)
		if f := name(x); f != "" {
			fmt.Fprintf(&sb, "\n![%s](%s)\n", plain(c), f)
		} else if x.Shot > 0 {
			sb.WriteString("\n*The picture of this step is not available.*\n")
		}
	}
	return strings.ReplaceAll(sb.String(), "\x00", "\n\n")
}

var sheet = template.Must(template.New("top").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}}</title><style>body{font:17px/1.55 "Nimbus Sans","Helvetica Neue",Arial,sans-serif;color:#17181a;max-width:860px;margin:0 auto;padding:48px 24px}h1{font-size:2.1rem;line-height:1.15}h2{font-size:1.2rem;margin:2.4em 0 .5em}p{white-space:pre-line;overflow-wrap:anywhere}img{max-width:100%;height:auto;border:1px solid #c9cacd}.no{color:#62656b}@media print{section{break-inside:avoid}}</style></head><body><h1>{{.Title}}</h1>{{with .Intro}}<p>{{.}}</p>{{end}}
{{define "step"}}<section><h2>{{.X.No}}. {{with .X.Caption}}{{.}}{{else}}Step{{end}}</h2>{{with .X.Text}}<p>{{.}}</p>{{end}}{{if .Data}}<img src="{{.Data}}" alt="{{with .X.Caption}}{{.}}{{else}}Step {{.X.No}}{{end}}">{{else if .X.Shot}}<p class="no">The picture of this step is not available.</p>{{end}}</section>
{{end}}`))

// download starts a file for the person. After this, errors can only end the transfer.
func download(c *ctx, kind, name string) {
	h := c.W.Header()
	h.Set("Content-Type", kind)
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Cache-Control", "private, no-store")
}

// cut ends a download that failed halfway, so that the browser does not take it for complete.
func cut(what string, err error) {
	if err != nil {
		slog.Error(what, "err", err)
		panic(http.ErrAbortHandler)
	}
}

// bind writes a guide with its pictures into a zip. dir is empty or ends with a slash.
func (s *service) bind(z *zip.Writer, dir string, g guide) error {
	files := map[int64]string{}
	for _, x := range g.Steps {
		if x.Pic == nil || files[x.Shot] != "" {
			continue
		}
		b, err := s.pixels(x.Shot, "flat")
		if errors.Is(err, platform.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		files[x.Shot] = fmt.Sprintf("pictures/step-%02d%s", x.No, ending(b))
		w, err := z.CreateHeader(&zip.FileHeader{Name: dir + files[x.Shot], Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: dir + "guide.md", Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, g.markdown(func(x step) string { return files[x.Shot] }))
	return err
}

func (s *service) exportRoutes() {
	a, db := s.a, s.a.DB
	load := func(c *ctx) (guide, error) {
		_, g, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err == nil {
			err = s.hang(&g, c.WSID(), c.UID())
		}
		return g, err
	}
	a.Member("GET /app/guides/{id}/markdown.zip", "viewer", func(c *ctx) error {
		g, err := load(c)
		if err != nil {
			return err
		}
		download(c, "application/zip", filename(g.Title, "guide")+".zip")
		z := zip.NewWriter(c.W)
		cut("guide export", s.bind(z, "", g))
		cut("guide export", z.Close())
		return nil
	})
	a.Member("GET /app/guides/{id}/page.html", "viewer", func(c *ctx) error {
		g, err := load(c)
		if err != nil {
			return err
		}
		download(c, "text/html; charset=utf-8", filename(g.Title, "guide")+".html")
		cut("guide export", sheet.Execute(c.W, g))
		for _, x := range g.Steps {
			d := Row{"X": x}
			if x.Pic != nil {
				b, err := s.pixels(x.Shot, "flat")
				if err != nil && !errors.Is(err, platform.ErrNotFound) {
					cut("guide export", err)
				}
				if len(b) > 0 {
					d["Data"] = template.URL("data:" + http.DetectContentType(b) + ";base64," + base64.StdEncoding.EncodeToString(b))
				}
			}
			cut("guide export", sheet.ExecuteTemplate(c.W, "step", d))
		}
		_, err = io.WriteString(c.W, "</body></html>\n")
		cut("guide export", err)
		return nil
	})
	// everything of one person in this workspace
	a.Member("GET /app/mine.zip", "viewer", func(c *ctx) error {
		ps, err := db.All("SELECT id,title,note,said,seen,source,w,h,marks,team,keep,created_at,updated_at FROM shots WHERE workspace_id=? AND user_id=? ORDER BY id", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		qs, err := db.All("SELECT shot_id AS picture,question,answer,dest AS sent_to,state,created_at FROM asks WHERE workspace_id=? AND user_id=? ORDER BY id", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		gs, err := db.All("SELECT id FROM guides WHERE workspace_id=? AND user_id=? ORDER BY id", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		if !s.a.Allow(fmt.Sprintf("mine:%d", c.UID()), 6, time.Hour) {
			return fail("You can do this six times an hour. Please wait.")
		}
		download(c, "application/zip", "cropmark-mine.zip")
		z := zip.NewWriter(c.W)
		for _, p := range ps {
			b, err := s.pixels(p.I("id"), "flat")
			if errors.Is(err, platform.ErrNotFound) {
				continue
			}
			cut("export", err)
			w, err := z.CreateHeader(&zip.FileHeader{Name: "pictures/" + p.S("id") + ending(b), Modified: time.Unix(p.I("created_at"), 0)})
			cut("export", err)
			_, err = w.Write(b)
			cut("export", err)
			p["marks"] = json.RawMessage(p.S("marks"))
		}
		for _, r := range gs {
			_, g, err := s.guide(c.WSID(), c.UID(), r.I("id"))
			if errors.Is(err, platform.ErrNotFound) {
				continue
			}
			cut("export", err)
			cut("export", s.hang(&g, c.WSID(), c.UID()))
			cut("export", s.bind(z, "guides/"+r.S("id")+"-"+filename(g.Title, "guide")+"/", g))
		}
		w, err := z.Create("cropmark.json")
		cut("export", err)
		e := json.NewEncoder(w)
		e.SetIndent("", "  ")
		cut("export", e.Encode(Row{"pictures": ps, "questions": qs}))
		cut("export", z.Close())
		return nil
	})
}
