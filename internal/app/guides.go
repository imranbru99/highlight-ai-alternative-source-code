package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

// step is one part of a guide. A step without a picture is allowed.
type step struct {
	Shot    int64  `json:"shot"`
	Caption string `json:"caption"`
	Text    string `json:"text"`
	Pic     Row    `json:"-"` // filled for display; empty when the picture is gone or not visible
	No      int    `json:"-"`
}

// guide is what one version stores.
type guide struct {
	Title string `json:"title"`
	Intro string `json:"intro"`
	Steps []step `json:"steps"`
}

const maxSteps = 60

func readGuide(js string) guide {
	var g guide
	_ = json.Unmarshal([]byte(js), &g)
	for i := range g.Steps {
		g.Steps[i].No = i + 1
	}
	return g
}

// words is the text that search looks through.
func (g guide) words() string {
	out := []string{g.Intro}
	for _, x := range g.Steps {
		out = append(out, x.Caption, x.Text)
	}
	return strings.Join(out, "\n")
}

// changes says in words what differs between two versions.
func changes(old, now guide) []string {
	out := []string{}
	if old.Title != now.Title {
		out = append(out, "Title changed from “"+old.Title+"”")
	}
	if old.Intro != now.Intro {
		out = append(out, "Introduction changed")
	}
	key := func(x step) string { return fmt.Sprintf("%d\x00%s\x00%s", x.Shot, x.Caption, x.Text) }
	left, same := map[string]int{}, 0
	for _, x := range old.Steps {
		left[key(x)]++
	}
	for _, x := range now.Steps {
		if left[key(x)] > 0 {
			left[key(x)]--
			same++
		}
	}
	gone, fresh := len(old.Steps)-same, len(now.Steps)-same
	edited := min(gone, fresh)
	for _, p := range []struct {
		n    int
		word string
	}{{edited, "changed"}, {fresh - edited, "added"}, {gone - edited, "removed"}} {
		if p.n > 0 {
			out = append(out, plural(int64(p.n), "step", "steps")+" "+p.word)
		}
	}
	if gone == 0 && fresh == 0 {
		for i := range now.Steps {
			if key(now.Steps[i]) != key(old.Steps[i]) {
				out = append(out, "Order changed")
				break
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "Nothing changed")
	}
	return out
}

// guideForm reads the form. The three lists of the steps always have the same length.
func guideForm(c *ctx) (guide, error) {
	g := guide{Title: clean(c.F("title"), 160), Intro: platform.Trunc(5000, c.F("intro"))}
	f := c.R.PostForm
	if c.R.MultipartForm != nil {
		f = c.R.MultipartForm.Value
	}
	shots, caps, texts := f["shot"], f["caption"], f["text"]
	if len(shots) != len(caps) || len(shots) != len(texts) {
		return g, fail("The steps did not arrive complete. Please try again.")
	}
	if len(shots) > maxSteps {
		return g, fail("A guide has room for %d steps.", maxSteps)
	}
	for i := range shots {
		x := step{Shot: max(0, num(shots[i])), Caption: clean(caps[i], 200), Text: platform.Trunc(5000, strings.TrimSpace(strings.ReplaceAll(texts[i], "\r", "")))}
		if x.Shot > 0 || x.Caption != "" || x.Text != "" {
			x.No = len(g.Steps) + 1
			g.Steps = append(g.Steps, x)
		}
	}
	g.Intro = strings.ReplaceAll(g.Intro, "\r", "")
	if g.Title == "" {
		return g, fail("Give the guide a title.")
	}
	if len(g.Steps) == 0 {
		return g, fail("A guide needs at least one step.")
	}
	return g, nil
}

func (s *service) guide(ws, uid, id int64) (Row, guide, error) {
	r, err := s.a.DB.One("SELECT g.*,u.name AS writer,v.data,v.user_id AS last_by,w.name AS editor FROM guides g JOIN users u ON u.id=g.user_id JOIN guide_versions v ON v.guide_id=g.id AND v.n=g.n LEFT JOIN users w ON w.id=v.user_id WHERE g.id=? AND "+mayGuide, id, ws, uid)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	if err != nil {
		return nil, guide{}, err
	}
	return r, readGuide(r.S("data")), nil
}

// hang adds the pictures that a person may see to the steps.
func (s *service) hang(g *guide, ws, uid int64) error {
	for i, x := range g.Steps {
		if x.Shot == 0 {
			continue
		}
		p, err := s.a.DB.One("SELECT s.id,s.title,s.w,s.h,s.team FROM shots s WHERE s.id=? AND "+mayShot, x.Shot, ws, uid)
		if err != nil {
			return err
		}
		g.Steps[i].Pic = p
	}
	return nil
}

// errClash means that somebody else saved a newer version first.
var errClash = errors.New("a newer version exists")

// errClosed means that a team guide would hold pictures that only the writer can see.
var errClosed = errors.New("private pictures in a team guide")

// saveGuide stores a new guide (id 0) or the next version of one. base is the version the writer started from.
func (s *service) saveGuide(ws, uid, id, base int64, g guide, team, show bool) (int64, error) {
	js, err := json.Marshal(g)
	if err != nil {
		return 0, err
	}
	t, err := s.a.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = t.Rollback() }()
	before := map[int64]bool{} // pictures that are in the guide already stay, also when somebody took them back
	now := platform.Now()
	if id > 0 {
		var n int64
		var tm bool
		var data string
		err := t.QueryRow("SELECT g.n,g.team,v.data FROM guides g JOIN guide_versions v ON v.guide_id=g.id AND v.n=g.n WHERE g.id=? AND "+mayGuide, id, ws, uid).Scan(&n, &tm, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, platform.ErrNotFound
		}
		if err != nil {
			return 0, err
		}
		if n != base {
			return 0, errClash
		}
		if data == string(js) {
			return id, nil
		}
		team = tm
		for _, x := range readGuide(data).Steps {
			before[x.Shot] = true
		}
	}
	for _, x := range g.Steps {
		if x.Shot == 0 {
			continue
		}
		var own, open bool
		err := t.QueryRow("SELECT s.user_id=?,s.team FROM shots s WHERE s.id=? AND "+mayShot, uid, x.Shot, ws, uid).Scan(&own, &open)
		if errors.Is(err, sql.ErrNoRows) {
			if before[x.Shot] {
				continue
			}
			return 0, fail("One of the pictures is no longer here. Choose another one for step %d.", x.No)
		}
		if err != nil {
			return 0, err
		}
		if team && !open {
			if !show {
				return 0, errClosed
			}
			if _, err := t.Exec("UPDATE shots SET team=1 WHERE id=? AND user_id=?", x.Shot, uid); err != nil {
				return 0, err
			}
		}
	}
	if id == 0 {
		r, err := t.Exec("INSERT INTO guides(workspace_id,user_id,title,body,team,n,steps,created_at,updated_at) VALUES(?,?,?,?,?,1,?,?,?)", ws, uid, g.Title, g.words(), team, len(g.Steps), now, now)
		if err != nil {
			return 0, err
		}
		if id, err = r.LastInsertId(); err != nil {
			return 0, err
		}
	} else if _, err := t.Exec("UPDATE guides SET title=?,body=?,steps=?,n=n+1,updated_at=? WHERE id=?", g.Title, g.words(), len(g.Steps), now, id); err != nil {
		return 0, err
	}
	if _, err := t.Exec("INSERT INTO guide_versions(guide_id,n,user_id,data,created_at) SELECT id,n,?,?,? FROM guides WHERE id=?", uid, string(js), now, id); err != nil {
		return 0, err
	}
	if _, err := t.Exec("DELETE FROM guide_shots WHERE guide_id=?", id); err != nil {
		return 0, err
	}
	for _, x := range g.Steps {
		if _, err := t.Exec("INSERT OR IGNORE INTO guide_shots(guide_id,shot_id) SELECT ?,id FROM shots WHERE id=? AND workspace_id=?", id, x.Shot, ws); err != nil {
			return 0, err
		}
	}
	return id, t.Commit()
}

func (s *service) guideRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/guides", "viewer", func(c *ctx) error {
		gs, err := db.All("SELECT g.*,u.name AS writer,(SELECT MIN(t.shot_id) FROM guide_shots t JOIN shots s ON s.id=t.shot_id WHERE t.guide_id=g.id AND "+mayShot+") AS cover FROM guides g JOIN users u ON u.id=g.user_id WHERE "+mayGuide+" ORDER BY g.updated_at DESC,g.id DESC LIMIT 300", c.WSID(), c.UID(), c.WSID(), c.UID())
		if err != nil {
			return err
		}
		return c.Render("guides", Row{"Title": "Guides", "Guides": gs})
	})
	form := func(c *ctx, id, base int64, g guide, team, others bool, note string) error {
		if err := s.hang(&g, c.WSID(), c.UID()); err != nil {
			return err
		}
		title := "New guide"
		if id > 0 {
			title = "Edit " + g.Title
		}
		return c.Render("guide_edit", Row{"Title": title, "ID": id, "Base": base, "G": g, "Team": team, "Note": note, "Closed": others, "Max": maxSteps})
	}
	a.Member("GET /app/new-guide", "editor", func(c *ctx) error {
		g := guide{}
		for _, v := range strings.Split(c.F("pictures"), ",") {
			if p, err := s.shot(c.WSID(), c.UID(), num(v)); err == nil && len(g.Steps) < maxSteps {
				g.Steps = append(g.Steps, step{Shot: p.I("id"), Caption: p.S("title"), Text: p.S("note"), No: len(g.Steps) + 1})
			}
		}
		if len(g.Steps) == 0 {
			g.Steps = []step{{No: 1}}
		}
		return form(c, 0, 0, g, false, false, "")
	})
	save := func(c *ctx, id int64) error {
		g, err := guideForm(c)
		base, team := num(c.F("base")), c.F("team") == "1"
		var ue platform.UserError
		if errors.As(err, &ue) {
			c.W.WriteHeader(422)
			return form(c, id, base, g, team, false, ue.Error())
		}
		n, err := s.saveGuide(c.WSID(), c.UID(), id, base, g, team, c.F("show") == "1")
		switch {
		case errors.Is(err, errClash):
			r, _, e := s.guide(c.WSID(), c.UID(), id)
			if e != nil {
				return e
			}
			c.W.WriteHeader(409)
			return form(c, id, r.I("n"), g, team, false, fmt.Sprintf("%s saved version %d while you were writing. Your text is still here and not saved yet. Open version %d in another tab and compare. If you save now, yours becomes version %d.", r.S("editor"), r.I("n"), r.I("n"), r.I("n")+1))
		case errors.Is(err, errClosed):
			c.W.WriteHeader(422)
			return form(c, id, base, g, team, true, "Some of these pictures are private. Tick the box below to show them to the team, or choose others.")
		case errors.As(err, &ue):
			c.W.WriteHeader(422)
			return form(c, id, base, g, team, false, ue.Error())
		case err != nil:
			return err
		}
		c.Audit("guide.save", "Guide "+strconv.FormatInt(n, 10))
		return c.Go(fmt.Sprintf("/app/guides/%d", n), "Saved.")
	}
	a.Member("POST /app/guides", "editor", func(c *ctx) error { return save(c, 0) })
	a.Member("POST /app/guides/{id}", "editor", func(c *ctx) error {
		if _, _, err := s.guide(c.WSID(), c.UID(), c.ID("id")); err != nil {
			return err
		}
		return save(c, c.ID("id"))
	})
	a.Member("GET /app/guides/{id}/edit", "editor", func(c *ctx) error {
		r, g, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		return form(c, r.I("id"), r.I("n"), g, r.B("team"), false, "")
	})
	show := func(c *ctx, n int64) error {
		r, g, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		vs, err := db.All("SELECT v.n,v.data,v.created_at,u.name FROM guide_versions v LEFT JOIN users u ON u.id=v.user_id WHERE v.guide_id=? ORDER BY v.n DESC", r.I("id"))
		if err != nil {
			return err
		}
		found := n == 0
		for i, v := range vs {
			x := readGuide(v.S("data"))
			if v.I("n") == n {
				g, found = x, true
			}
			if i+1 < len(vs) {
				v["What"] = strings.Join(changes(readGuide(vs[i+1].S("data")), x), ", ")
			} else {
				v["What"] = "First version"
			}
		}
		if !found {
			return platform.ErrNotFound
		}
		if err := s.hang(&g, c.WSID(), c.UID()); err != nil {
			return err
		}
		own := r.I("user_id") == c.UID()
		closed := 0
		for _, x := range g.Steps {
			if x.Pic != nil && !x.Pic.B("team") {
				closed++
			}
		}
		return c.Render("guide", Row{"Title": g.Title, "X": r, "G": g, "Versions": vs, "Old": n > 0 && n != r.I("n"), "N": n, "Own": own, "May": own || c.Can("manager"), "Closed": closed})
	}
	a.Member("GET /app/guides/{id}", "viewer", func(c *ctx) error { return show(c, 0) })
	a.Member("GET /app/guides/{id}/versions/{n}", "viewer", func(c *ctx) error { return show(c, max(1, c.ID("n"))) })
	a.Member("POST /app/guides/{id}/versions/{n}/restore", "editor", func(c *ctx) error {
		r, _, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		v, err := db.One("SELECT data FROM guide_versions WHERE guide_id=? AND n=?", r.I("id"), c.ID("n"))
		if err != nil {
			return err
		}
		if v == nil {
			return platform.ErrNotFound
		}
		g := readGuide(v.S("data"))
		for i, x := range g.Steps { // deleted pictures leave their text behind
			if _, err := s.shot(c.WSID(), c.UID(), x.Shot); errors.Is(err, platform.ErrNotFound) {
				g.Steps[i].Shot = 0
			}
		}
		_, err = s.saveGuide(c.WSID(), c.UID(), r.I("id"), r.I("n"), g, false, false)
		if errors.Is(err, errClash) {
			return fail("Somebody saved a new version just now. Look at it first.")
		}
		if errors.Is(err, errClosed) {
			return fail("Version %d has pictures that are private now. Show them to the team first.", c.ID("n"))
		}
		if err != nil {
			return err
		}
		c.Audit("guide.restore", "Guide "+r.S("id"))
		return c.Go("/app/guides/"+r.S("id"), "Version "+c.R.PathValue("n")+" is the newest one again. The others are still here.")
	})
	a.Member("POST /app/guides/{id}/do/{what}", "editor", func(c *ctx) error {
		r, _, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() {
			return platform.ErrForbidden
		}
		here := "/app/guides/" + r.S("id")
		switch c.R.PathValue("what") {
		case "private":
			if _, err := db.Run("UPDATE guides SET team=0 WHERE id=?", r.I("id")); err != nil {
				return err
			}
			c.Audit("guide.private", "Guide "+r.S("id"))
			return c.Go(here, "Only you can see this guide now. Its pictures stay as they are.")
		case "team":
			t, err := db.Begin()
			if err != nil {
				return err
			}
			defer func() { _ = t.Rollback() }()
			if _, err := t.Exec("UPDATE guides SET team=1 WHERE id=?", r.I("id")); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE shots SET team=1 WHERE user_id=? AND id IN(SELECT shot_id FROM guide_shots WHERE guide_id=?)", c.UID(), r.I("id")); err != nil {
				return err
			}
			if err := t.Commit(); err != nil {
				return err
			}
			c.Audit("guide.team", "Guide "+r.S("id"))
			return c.Go(here, "The team can see this guide and its pictures now.")
		}
		return platform.ErrNotFound
	})
	a.Member("POST /app/guides/{id}/delete", "viewer", func(c *ctx) error {
		r, _, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.ErrForbidden
		}
		if err := s.secure(func(t *sql.Tx) error {
			_, err := t.Exec("DELETE FROM guides WHERE id=?", r.I("id"))
			return err
		}); err != nil {
			return err
		}
		c.Audit("guide.delete", "Guide "+r.S("id"))
		return c.Go("/app/guides", "Deleted with all versions and links. The pictures stay.")
	})
}
