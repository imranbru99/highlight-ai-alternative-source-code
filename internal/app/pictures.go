package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

// mayShot and mayGuide are the conditions for reading: your own, or shown to the team.
// The arguments are the workspace and the person.
const (
	mayShot  = "s.workspace_id=? AND (s.user_id=? OR s.team=1)"
	mayGuide = "g.workspace_id=? AND (g.user_id=? OR g.team=1)"
)

const versionTaken = platform.UserError("This picture was changed in the meantime. Open the editor again, so that you see the current one.")

// mark is something drawn on a picture. It points at things and never hides them.
type mark struct {
	K  string `json:"k"` // box, arrow, number, text
	X  int    `json:"x"`
	Y  int    `json:"y"`
	X2 int    `json:"x2"`
	Y2 int    `json:"y2"`
	C  int    `json:"c"`
	N  int    `json:"n,omitempty"`
	T  string `json:"t,omitempty"`
}

func readMarks(s string) (string, []mark, error) {
	if s == "" {
		return "[]", nil, nil
	}
	const odd = platform.UserError("The marks on this picture could not be read.")
	var ms []mark
	if len(s) > 100_000 || json.Unmarshal([]byte(s), &ms) != nil || len(ms) > 200 {
		return "", nil, odd
	}
	in := func(n int) bool { return n >= -maxEdge && n <= 2*maxEdge }
	for i, m := range ms {
		if !slices.Contains([]string{"box", "arrow", "number", "text"}, m.K) || !in(m.X) || !in(m.Y) || !in(m.X2) || !in(m.Y2) || m.C < 0 || m.C > 3 || m.N < 0 || m.N > 999 {
			return "", nil, odd
		}
		ms[i].T = clean(m.T, 200)
	}
	if len(ms) == 0 {
		return "[]", nil, nil
	}
	b, err := json.Marshal(ms)
	return string(b), ms, err
}

// develop works on pictures while it holds a place in the darkroom.
func develop(fn func() error) error {
	darkroom <- struct{}{}
	defer func() { <-darkroom }()
	return fn()
}

// prints are the files that are stored for one picture.
type prints struct {
	base, flat, thumb []byte
	w, h              int
}

func (p prints) size() int64 { return int64(len(p.base) + len(p.flat) + len(p.thumb)) }

// printsOf reads the uploaded files and writes them anew. Without a new base, the stored one
// stays as it is and gives the size.
func printsOf(base, flat, stored []byte) (prints, error) {
	var out prints
	err := develop(func() error {
		var top *image.RGBA
		if len(base) > 0 {
			p, photo, err := readPicture(base)
			if err != nil {
				return err
			}
			if out.base, err = write(p, photo); err != nil {
				return err
			}
			top, out.w, out.h = p, p.Bounds().Dx(), p.Bounds().Dy()
		} else {
			cfg, _, err := image.DecodeConfig(bytes.NewReader(stored))
			if err != nil {
				return err
			}
			out.w, out.h = cfg.Width, cfg.Height
			if len(flat) == 0 {
				if top, _, err = readPicture(stored); err != nil {
					return err
				}
			}
		}
		if len(flat) > 0 {
			p, photo, err := readPicture(flat)
			if err != nil {
				return err
			}
			if p.Bounds().Dx() != out.w || p.Bounds().Dy() != out.h {
				return fail("The marked picture has another size than the picture.")
			}
			if out.flat, err = write(p, photo); err != nil {
				return err
			}
			top = p
		}
		var err error
		out.thumb, err = thumb(top)
		return err
	})
	return out, err
}

func null(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// room checks inside a transaction that a workspace has space for n more bytes.
func room(t *sql.Tx, ws, lim, n int64) error {
	if lim < 0 || n <= 0 {
		return nil
	}
	var used int64
	if err := t.QueryRow("SELECT COALESCE(SUM(bytes),0) FROM shots WHERE workspace_id=?", ws).Scan(&used); err != nil {
		return err
	}
	if used+n > lim<<20 {
		return fail("Your plan includes %d MB for pictures and that is used up. Delete some or upgrade.", lim)
	}
	return nil
}

func (s *service) space(ws int64) (int64, error) {
	w, err := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return 0, err
	}
	if lim, ok := s.a.PlanOf(w).Limits["space"]; ok {
		return lim, nil
	}
	return -1, nil
}

// add stores a new picture.
func (s *service) add(ws, uid int64, r Row, base, flat []byte, marks string) (int64, error) {
	js, ms, err := readMarks(marks)
	if err != nil {
		return 0, err
	}
	if len(base) == 0 {
		return 0, badPicture
	}
	if (len(flat) == 0) != (len(ms) == 0) {
		return 0, fail("The marks and the picture do not belong together.")
	}
	if err := s.a.CheckQuota(ws, "pictures"); err != nil {
		return 0, err
	}
	p, err := printsOf(base, flat, nil)
	if err != nil {
		return 0, err
	}
	lim, err := s.space(ws)
	if err != nil {
		return 0, err
	}
	if err := s.a.Spend(ws, "pictures", 1); err != nil {
		return 0, err
	}
	id, err := func() (int64, error) {
		t, err := s.a.DB.Begin()
		if err != nil {
			return 0, err
		}
		defer func() { _ = t.Rollback() }()
		if err := room(t, ws, lim, p.size()); err != nil {
			return 0, err
		}
		title, now := clean(r.S("title"), 160), platform.Now()
		if title == "" {
			title = "Picture of " + time.Now().UTC().Format("2 January, 15:04")
		}
		x, err := t.Exec("INSERT INTO shots(workspace_id,user_id,title,note,said,source,w,h,bytes,marks,team,collection_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,(SELECT COALESCE(MAX(id),0) FROM collections WHERE id=? AND workspace_id=?),?,?)",
			ws, uid, title, platform.Trunc(5000, r.S("note")), platform.Trunc(20000, r.S("said")), r.S("source"), p.w, p.h, p.size(), js, r.B("team"), r.I("collection"), ws, now, now)
		if err != nil {
			return 0, err
		}
		id, err := x.LastInsertId()
		if err != nil {
			return 0, err
		}
		if _, err = t.Exec("INSERT INTO pixels(shot_id,base,flat,thumb) VALUES(?,?,?,?)", id, p.base, null(p.flat), p.thumb); err != nil {
			return 0, err
		}
		return id, t.Commit()
	}()
	if err != nil {
		s.a.Meter(ws, "pictures", -1)
	}
	return id, err
}

// repaint replaces the pixels of a picture. A new base means that something was covered or cut
// away, so everything that was made from the earlier pixels goes too.
func (s *service) repaint(ws, uid int64, manager bool, id, version int64, base, flat []byte, marks string) error {
	js, ms, err := readMarks(marks)
	if err != nil {
		return err
	}
	if (len(flat) == 0) != (len(ms) == 0) {
		return fail("The marks and the picture do not belong together.")
	}
	old, err := s.change(ws, uid, manager, id)
	if err != nil {
		return err
	}
	if old.I("version") != version {
		return versionTaken
	}
	stored := []byte{}
	if len(base) == 0 {
		if stored, err = s.pixels(id, "base"); err != nil {
			return err
		}
	}
	p, err := printsOf(base, flat, stored)
	if err != nil {
		return err
	}
	lim, err := s.space(ws)
	if err != nil {
		return err
	}
	size := p.size() + int64(len(stored))
	return s.secure(func(t *sql.Tx) error {
		if err := room(t, ws, lim, size-old.I("bytes")); err != nil {
			return err
		}
		n, err := changed(t, "UPDATE shots SET w=?,h=?,bytes=?,marks=?,version=version+1,updated_at=? WHERE id=? AND version=?", p.w, p.h, size, js, platform.Now(), id, version)
		if err != nil {
			return err
		}
		if n == 0 {
			return versionTaken
		}
		if len(base) == 0 {
			_, err = t.Exec("UPDATE pixels SET flat=?,thumb=? WHERE shot_id=?", null(p.flat), p.thumb, id)
			return err
		}
		if _, err = t.Exec("UPDATE pixels SET base=?,flat=?,thumb=? WHERE shot_id=?", p.base, null(p.flat), p.thumb, id); err != nil {
			return err
		}
		if _, err = t.Exec("DELETE FROM asks WHERE shot_id=?", id); err != nil {
			return err
		}
		_, err = t.Exec("UPDATE shots SET seen='' WHERE id=?", id)
		return err
	})
}

// shots lists pictures that a person may see. who is "", "mine", "team" or a collection number.
func (s *service) shots(c *ctx, who string, page, size int64) ([]Row, int64, error) {
	where, args := mayShot, []any{c.WSID(), c.UID()}
	switch n, _ := strconv.ParseInt(who, 10, 64); {
	case who == "mine":
		where += " AND s.user_id=?"
		args = append(args, c.UID())
	case who == "team":
		where += " AND s.team=1"
	case n > 0:
		where += " AND s.collection_id=?"
		args = append(args, n)
	}
	total := s.a.DB.Int("SELECT COUNT(*) FROM shots s WHERE "+where, args...)
	rs, err := s.a.DB.All("SELECT s.*,u.name AS writer FROM shots s JOIN users u ON u.id=s.user_id WHERE "+where+" ORDER BY s.created_at DESC,s.id DESC LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	return rs, total, err
}

// shot loads a picture that a person may see.
func (s *service) shot(ws, uid, id int64) (Row, error) {
	r, err := s.a.DB.One("SELECT s.*,u.name AS writer FROM shots s JOIN users u ON u.id=s.user_id WHERE s.id=? AND "+mayShot, id, ws, uid)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// change loads a picture that a person may change: their own, or as a manager one of the team.
func (s *service) change(ws, uid int64, manager bool, id int64) (Row, error) {
	r, err := s.shot(ws, uid, id)
	if err != nil {
		return nil, err
	}
	if r.I("user_id") != uid && !manager {
		return nil, platform.ErrForbidden
	}
	return r, nil
}

func (s *service) pictureOf(c *ctx) (Row, error) {
	return s.change(c.WSID(), c.UID(), c.Can("manager"), c.ID("id"))
}

// file sends one stored file. Browsers may not keep it.
func file(c *ctx, b []byte, name string) error {
	h := c.W.Header()
	h.Set("Content-Type", http.DetectContentType(b))
	h.Set("Content-Length", strconv.Itoa(len(b)))
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if name != "" {
		h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	_, _ = c.W.Write(b)
	return nil
}

func ending(b []byte) string {
	if http.DetectContentType(b) == "image/jpeg" {
		return ".jpg"
	}
	return ".png"
}

// pixels loads one of the stored files: base, flat or thumb.
func (s *service) pixels(id int64, which string) ([]byte, error) {
	q := map[string]string{"base": "base", "flat": "COALESCE(flat,base)", "thumb": "thumb"}[which]
	var b []byte
	err := s.a.DB.QueryRow("SELECT "+q+" FROM pixels WHERE shot_id=?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		err = platform.ErrNotFound
	}
	return b, err
}

// answered runs a handler for a script of the page and turns errors into JSON.
func answered(h func(*ctx) (Row, error)) platform.Handler {
	return func(c *ctx) error {
		r, err := h(c)
		var ue platform.UserError
		switch {
		case err == nil:
			return c.JSON(200, r)
		case errors.As(err, &ue):
			return c.JSON(422, Row{"error": ue.Error()})
		case errors.Is(err, platform.ErrNotFound):
			return c.JSON(404, Row{"error": "This picture is no longer here."})
		case errors.Is(err, platform.ErrForbidden):
			return c.JSON(403, Row{"error": "Only the person who took this picture, or a manager, can change it."})
		}
		slog.Error("request failed", "path", c.R.URL.Path, "err", err)
		return c.JSON(500, Row{"error": "Something went wrong. Please try again."})
	}
}

// part reads one file of an upload form.
func part(c *ctx, name string) ([]byte, error) {
	f, _, err := c.R.FormFile(name)
	if errors.Is(err, http.ErrMissingFile) {
		return nil, nil
	}
	if err != nil {
		return nil, fail("The upload did not arrive complete. Please try again.")
	}
	defer f.Close()
	return io.ReadAll(f)
}

func parts(c *ctx) (base, flat []byte, err error) {
	if e := c.R.ParseMultipartForm(8 << 20); e != nil {
		var big *http.MaxBytesError
		if errors.As(e, &big) {
			return nil, nil, fail("This picture is larger than 6 MB. Cut away what you do not need.")
		}
		return nil, nil, fail("The upload did not arrive complete. Please try again.")
	}
	if base, err = part(c, "base"); err != nil {
		return nil, nil, err
	}
	flat, err = part(c, "flat")
	return base, flat, err
}

var sources = []string{"window", "paste", "drop", "file"}

func num(s string) int64 { return Row{"n": s}.I("n") }

func (s *service) pictureRoutes() {
	a, db := s.a, s.a.DB
	names := func(c *ctx) ([]Row, error) {
		return db.All("SELECT id,name FROM collections WHERE workspace_id=? ORDER BY name", c.WSID())
	}
	a.Member("GET /app/take", "editor", func(c *ctx) error {
		cs, err := names(c)
		if err != nil {
			return err
		}
		return c.Render("desk", Row{"Title": "Take a picture", "Collections": cs, "Collection": num(c.F("collection")), "Marks": "[]"})
	})
	a.Member("GET /app/pictures", "viewer", func(c *ctx) error {
		page, who := max(1, num(c.F("page"))), c.F("show")
		rs, total, err := s.shots(c, who, page, 24)
		if err != nil {
			return err
		}
		return c.Render("pictures", Row{"Title": "Pictures", "Shots": rs, "Total": total, "Show": who, "Page": page, "Next": page + 1, "Prev": page - 1, "More": total > page*24})
	})
	// what the picture chooser of guides and reports shows
	a.Member("GET /app/pictures/recent", "editor", func(c *ctx) error {
		page := max(1, num(c.F("page")))
		rs, total, err := s.shots(c, "", page, 24)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			out = append(out, Row{"id": r["id"], "title": r["title"], "team": r.B("team")})
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return c.JSON(200, Row{"pictures": out, "more": total > page*24})
	})
	a.Member("POST /app/pictures", "editor", answered(func(c *ctx) (Row, error) {
		base, flat, err := parts(c)
		if err != nil {
			return nil, err
		}
		src := c.F("source")
		if !slices.Contains(sources, src) {
			src = "file"
		}
		id, err := s.add(c.WSID(), c.UID(), Row{"title": c.F("title"), "note": c.F("note"), "said": c.F("said"), "source": src, "team": c.F("team") == "1", "collection": c.F("collection")}, base, flat, c.F("marks"))
		if err != nil {
			return nil, err
		}
		c.Audit("picture.add", "Picture "+strconv.FormatInt(id, 10))
		return Row{"id": id, "to": fmt.Sprintf("/app/pictures/%d", id)}, nil
	}))
	a.Member("GET /app/pictures/{id}", "viewer", func(c *ctx) error {
		x, err := s.shot(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		id := x.I("id")
		as, err := db.All("SELECT id,kind,question,answer,dest,state,x,y,w,h,created_at FROM asks WHERE shot_id=? AND user_id=? AND state<>'ready' ORDER BY id DESC LIMIT 30", id, c.UID())
		if err != nil {
			return err
		}
		waiting := false
		for _, r := range as {
			waiting = waiting || r.S("state") == "waiting"
			r["Part"] = r.I("w") != x.I("w") || r.I("h") != x.I("h")
		}
		gs, err := db.All("SELECT g.id,g.title FROM guides g JOIN guide_shots t ON t.guide_id=g.id WHERE t.shot_id=? AND "+mayGuide+" ORDER BY g.id", id, c.WSID(), c.UID())
		if err != nil {
			return err
		}
		rs, err := db.All("SELECT id,title,status FROM reports WHERE picture=? AND workspace_id=? ORDER BY id", id, c.WSID())
		if err != nil {
			return err
		}
		cs, err := names(c)
		if err != nil {
			return err
		}
		ends, err := s.ends(x)
		if err != nil {
			return err
		}
		own := x.I("user_id") == c.UID()
		return c.Render("picture", Row{"Title": x.S("title"), "X": x, "Asks": as, "Waiting": waiting, "Guides": gs, "Reports": rs, "Collections": cs, "Own": own, "May": own || c.Can("manager"), "Model": dest(s.model(c.WSID())), "Ends": ends})
	})
	a.Member("GET /app/pictures/{id}/edit", "editor", func(c *ctx) error {
		x, err := s.pictureOf(c)
		if err != nil {
			return err
		}
		return c.Render("desk", Row{"Title": "Edit " + x.S("title"), "X": x, "Marks": x.S("marks")})
	})
	a.Member("POST /app/pictures/{id}/pixels", "editor", answered(func(c *ctx) (Row, error) {
		base, flat, err := parts(c)
		if err != nil {
			return nil, err
		}
		if err := s.repaint(c.WSID(), c.UID(), c.Can("manager"), c.ID("id"), num(c.F("version")), base, flat, c.F("marks")); err != nil {
			return nil, err
		}
		c.Audit("picture.edit", "Picture "+c.R.PathValue("id"))
		return Row{"to": "/app/pictures/" + c.R.PathValue("id")}, nil
	}))
	a.Member("POST /app/pictures/{id}", "editor", func(c *ctx) error {
		x, err := s.pictureOf(c)
		if err != nil {
			return err
		}
		title := clean(c.F("title"), 160)
		if title == "" {
			return fail("Give the picture a title.")
		}
		err = s.secure(func(t *sql.Tx) error {
			_, err := t.Exec("UPDATE shots SET title=?,note=?,said=?,seen=?,collection_id=(SELECT COALESCE(MAX(id),0) FROM collections WHERE id=? AND workspace_id=?),updated_at=? WHERE id=?", title, platform.Trunc(5000, c.F("note")), platform.Trunc(20000, c.F("said")), platform.Trunc(20000, c.F("seen")), num(c.F("collection")), c.WSID(), platform.Now(), x.I("id"))
			return err
		})
		if err != nil {
			return err
		}
		return c.Go("/app/pictures/"+x.S("id"), "Saved.")
	})
	a.Member("POST /app/pictures/{id}/do/{what}", "editor", func(c *ctx) error {
		x, err := s.pictureOf(c)
		if err != nil {
			return err
		}
		q, msg := "", ""
		switch c.R.PathValue("what") {
		case "team":
			q, msg = "team=1", "The team can see this picture now."
		case "private":
			if x.I("user_id") != c.UID() {
				return fail("Only the person who took the picture can take it back. You can delete it.")
			}
			q, msg = "team=0", "Only you can see this picture now. Others see an empty place in team guides and reports."
		case "keep":
			q, msg = "keep=1", "Kept until somebody deletes it."
		case "unkeep":
			q, msg = "keep=0", "The workspace rule counts for this picture again."
		default:
			return platform.ErrNotFound
		}
		if _, err := db.Run("UPDATE shots SET "+q+" WHERE id=?", x.I("id")); err != nil {
			return err
		}
		c.Audit("picture."+c.R.PathValue("what"), "Picture "+x.S("id"))
		return c.Go("/app/pictures/"+x.S("id"), msg)
	})
	a.Member("POST /app/pictures/{id}/delete", "viewer", func(c *ctx) error {
		x, err := s.pictureOf(c)
		if err != nil {
			return err
		}
		if err := s.drop([]int64{x.I("id")}); err != nil {
			return err
		}
		c.Audit("picture.delete", "Picture "+x.S("id"))
		return c.Go("/app/pictures", "Deleted, with its questions, links and search words.")
	})
	stored := func(which string, named bool) platform.Handler {
		return func(c *ctx) error {
			x, err := s.shot(c.WSID(), c.UID(), c.ID("id"))
			if err != nil {
				return err
			}
			b, err := s.pixels(x.I("id"), which)
			if err != nil {
				return err
			}
			if named {
				return file(c, b, "picture-"+x.S("id")+ending(b))
			}
			return file(c, b, "")
		}
	}
	a.Member("GET /app/pictures/{id}/full", "viewer", stored("flat", false))
	a.Member("GET /app/pictures/{id}/thumb", "viewer", stored("thumb", false))
	a.Member("GET /app/pictures/{id}/file", "viewer", stored("flat", true))
	// the picture without marks, for people who may edit it
	a.Member("GET /app/pictures/{id}/base", "editor", func(c *ctx) error {
		x, err := s.pictureOf(c)
		if err != nil {
			return err
		}
		b, err := s.pixels(x.I("id"), "base")
		if err != nil {
			return err
		}
		return file(c, b, "")
	})
}

// drop deletes pictures and overwrites what they held.
func (s *service) drop(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.secure(func(t *sql.Tx) error { return dropIn(t, ids) })
}

func dropIn(t *sql.Tx, ids []int64) error {
	for part := range slices.Chunk(ids, 500) {
		args := []any{}
		for _, id := range part {
			args = append(args, id)
		}
		if _, err := t.Exec("DELETE FROM shots WHERE id IN("+strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")+")", args...); err != nil {
			return err
		}
	}
	return nil
}
