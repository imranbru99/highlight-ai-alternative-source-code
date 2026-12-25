package app

import (
	"errors"
	"io"
	"net/http"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

// apiShot is what scripts see of a picture.
func apiShot(r Row) Row {
	out := Row{}
	for _, k := range []string{"id", "title", "note", "w", "h", "bytes", "source", "collection_id", "created_at", "updated_at"} {
		out[k] = r[k]
	}
	out["typed_text"], out["read_text"], out["file"] = r["said"], r["seen"], "/api/v1/pictures/"+r.S("id")+"/file"
	return out
}

// Scripts only reach what the team can see. Pictures they send are visible to the team.
func (s *service) apiRoutes() {
	a, db := s.a, s.a.DB
	one := func(c *ctx) (Row, error) {
		r, err := db.One("SELECT * FROM shots WHERE id=? AND workspace_id=? AND team=1", c.ID("id"), c.WSID())
		if err == nil && r == nil {
			err = platform.ErrNotFound
		}
		return r, err
	}
	a.API("GET /api/v1/pictures", "viewer", func(c *ctx) error {
		rs, err := db.All("SELECT * FROM shots WHERE workspace_id=? AND team=1 AND id<? ORDER BY id DESC LIMIT 100", c.WSID(), before(c))
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			out = append(out, apiShot(r))
		}
		return c.JSON(200, Row{"data": out})
	})
	a.API("GET /api/v1/pictures/{id}", "viewer", func(c *ctx) error {
		r, err := one(c)
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": apiShot(r)})
	})
	a.API("GET /api/v1/pictures/{id}/file", "viewer", func(c *ctx) error {
		r, err := one(c)
		if err != nil {
			return err
		}
		b, err := s.pixels(r.I("id"), "flat")
		if err != nil {
			return err
		}
		return file(c, b, "")
	})
	a.API("POST /api/v1/pictures", "editor", func(c *ctx) error {
		b, err := io.ReadAll(c.R.Body)
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return c.JSON(413, Row{"error": "a picture can have up to 6 MB"})
		}
		if err != nil {
			return fail("The upload did not arrive complete.")
		}
		q := c.R.URL.Query()
		id, err := s.add(c.WSID(), c.UID(), Row{"title": q.Get("title"), "note": q.Get("note"), "said": q.Get("text"), "source": "api", "team": 1, "collection": q.Get("collection")}, b, nil, "")
		if err != nil {
			return err
		}
		c.Audit("picture.add", "Picture by API")
		r, err := db.One("SELECT * FROM shots WHERE id=?", id)
		if err != nil {
			return err
		}
		return c.JSON(201, Row{"data": apiShot(r)})
	})
	a.API("DELETE /api/v1/pictures/{id}", "editor", func(c *ctx) error {
		r, err := one(c)
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() {
			return c.JSON(403, Row{"error": "a key can only delete pictures of the person who created it"})
		}
		if err := s.drop([]int64{r.I("id")}); err != nil {
			return err
		}
		c.Audit("picture.delete", "Picture "+r.S("id")+" by API")
		return c.JSON(200, Row{"deleted": true})
	})
	a.API("GET /api/v1/guides", "viewer", func(c *ctx) error {
		rs, err := db.All("SELECT id,title,n AS version,steps,created_at,updated_at FROM guides WHERE workspace_id=? AND team=1 AND id<? ORDER BY id DESC LIMIT 100", c.WSID(), before(c))
		if err != nil {
			return err
		}
		if rs == nil {
			rs = []Row{}
		}
		return c.JSON(200, Row{"data": rs})
	})
	a.API("GET /api/v1/guides/{id}", "viewer", func(c *ctx) error {
		r, g, err := s.guide(c.WSID(), 0, c.ID("id")) // nobody: only what the team sees
		if err != nil {
			return err
		}
		if err := s.hang(&g, c.WSID(), 0); err != nil {
			return err
		}
		steps := []Row{}
		for _, x := range g.Steps {
			p := any(nil)
			if x.Pic != nil {
				p = x.Shot
			}
			steps = append(steps, Row{"caption": x.Caption, "text": x.Text, "picture": p})
		}
		return c.JSON(200, Row{"data": Row{"id": r["id"], "title": g.Title, "intro": g.Intro, "version": r["n"], "steps": steps, "updated_at": r["updated_at"]}})
	})
}

func before(c *ctx) int64 {
	if n := num(c.F("before")); n > 0 {
		return n
	}
	return 1 << 60
}
