package app

import (
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
)

// live is the condition for a link that still counts: it has not ended, the person who made it
// may still make links here, and may still see what it shows.
const live = " l.until>? AND EXISTS(SELECT 1 FROM members m JOIN users u ON u.id=m.user_id AND u.status='active' JOIN workspaces w ON w.id=m.workspace_id AND w.status='active' WHERE m.workspace_id=l.workspace_id AND m.user_id=l.user_id AND m.role<>'viewer') AND (EXISTS(SELECT 1 FROM shots s WHERE s.id=l.shot_id AND (s.user_id=l.user_id OR s.team=1)) OR EXISTS(SELECT 1 FROM guides g WHERE g.id=l.guide_id AND (g.user_id=l.user_id OR g.team=1))) "

var shareDays = []int64{1, 7, 30, 90, 365}

func (s *service) shareRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/shares", "viewer", func(c *ctx) error {
		q := "SELECT l.*,COALESCE(s.title,g.title) AS title,o.name AS maker,(" + live + ") AS works FROM shares l LEFT JOIN shots s ON s.id=l.shot_id LEFT JOIN guides g ON g.id=l.guide_id JOIN users o ON o.id=l.user_id WHERE l.workspace_id=? AND "
		mine, err := db.All(q+"l.user_id=? ORDER BY l.id DESC LIMIT 300", platform.Now(), c.WSID(), c.UID())
		if err != nil {
			return err
		}
		for _, r := range mine {
			r["Link"] = a.Cfg.BaseURL + "/v/" + a.Open(r.S("token"))
		}
		var team []Row
		if c.Can("manager") { // managers can end every link to something of the team
			if team, err = db.All(q+"l.user_id<>? AND (s.team=1 OR g.team=1) ORDER BY l.id DESC LIMIT 300", platform.Now(), c.WSID(), c.UID()); err != nil {
				return err
			}
		}
		return c.Render("shares", Row{"Title": "Links", "Mine": mine, "Team": team})
	})
	what := func(c *ctx) (Row, string, error) {
		if c.R.PathValue("kind") == "guides" {
			r, _, err := s.guide(c.WSID(), c.UID(), c.ID("id"))
			return r, "guide_id", err
		}
		if c.R.PathValue("kind") != "pictures" {
			return nil, "", platform.ErrNotFound
		}
		r, err := s.shot(c.WSID(), c.UID(), c.ID("id"))
		return r, "shot_id", err
	}
	a.Member("GET /app/share/{kind}/{id}", "editor", func(c *ctx) error {
		x, col, err := what(c)
		if err != nil {
			return err
		}
		return c.Render("share_new", Row{"Title": "Make a link", "X": x, "Kind": c.R.PathValue("kind"), "Guide": col == "guide_id", "Days": shareDays})
	})
	a.Member("POST /app/share/{kind}/{id}", "editor", func(c *ctx) error {
		x, col, err := what(c)
		if err != nil {
			return err
		}
		days := num(c.F("days"))
		if !slices.Contains(shareDays, days) {
			return fail("Choose when the link ends.")
		}
		pass := c.R.FormValue("password")
		if pass != "" && len([]rune(pass)) < 8 {
			return fail("The password of a link needs at least 8 characters.")
		}
		if len(pass) > 200 {
			return fail("This password is too long.")
		}
		if pass != "" {
			pass = platform.HashPassword(pass)
		}
		t, now := platform.Token(24), platform.Now()
		if _, err := db.Insert("shares", Row{"workspace_id": c.WSID(), "user_id": c.UID(), col: x.I("id"), "token": a.Seal(t), "hash": platform.Hash(t), "pass": pass, "until": now + days*86400, "created_at": now}); err != nil {
			return err
		}
		c.Audit("share.make", strings.TrimSuffix(c.R.PathValue("kind"), "s")+" "+x.S("id"))
		return c.Go("/app/shares", "The link is ready. Copy it below.")
	})
	a.Member("POST /app/shares/{id}/end", "viewer", func(c *ctx) error {
		n := int64(0)
		if err := s.secure(func(t *sql.Tx) (err error) {
			n, err = changed(t, "DELETE FROM shares WHERE id=? AND workspace_id=? AND (user_id=? OR (? AND (EXISTS(SELECT 1 FROM shots s WHERE s.id=shot_id AND s.team=1) OR EXISTS(SELECT 1 FROM guides g WHERE g.id=guide_id AND g.team=1))))", c.ID("id"), c.WSID(), c.UID(), c.Can("manager"))
			return err
		}); err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		c.Audit("share.end", "Link "+c.R.PathValue("id"))
		return c.Go("/app/shares", "Ended. Nobody can open it any more.")
	})

	// what a visitor with a link sees
	open := func(c *ctx) (Row, bool, error) {
		h := c.W.Header()
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		h.Set("Cache-Control", "no-store")
		if !a.Allow("link:"+c.IP(), 300, time.Minute) {
			return nil, false, fail("Too many requests. Wait a minute.")
		}
		l, err := db.One("SELECT l.* FROM shares l WHERE l.hash=? AND"+live, platform.Hash(c.R.PathValue("token")), platform.Now())
		if err != nil {
			return nil, false, err
		}
		if l == nil {
			return nil, false, platform.ErrNotFound
		}
		if l.S("pass") == "" {
			return l, true, nil
		}
		ck, err := c.R.Cookie("seen_" + l.S("id"))
		return l, err == nil && ck.Value == pass(l), nil
	}
	ask := func(c *ctx, code int, msg string) error {
		c.W.WriteHeader(code)
		return c.Render("shared_lock", Row{"Title": "This link has a password", "Note": msg, "Here": "/v/" + c.R.PathValue("token")})
	}
	a.Public("GET /v/{token}", func(c *ctx) error {
		l, ok, err := open(c)
		if err != nil {
			return err
		}
		if !ok {
			return ask(c, 200, "")
		}
		if _, err := db.Run("UPDATE shares SET opened=opened+1 WHERE id=?", l.I("id")); err != nil {
			return err
		}
		o, err := db.One("SELECT name FROM users WHERE id=?", l.I("user_id"))
		if err != nil {
			return err
		}
		d := Row{"Here": "/v/" + c.R.PathValue("token"), "Until": l["until"], "Maker": o.S("name")}
		if l.I("shot_id") > 0 {
			x, err := s.shot(l.I("workspace_id"), l.I("user_id"), l.I("shot_id"))
			if err != nil {
				return err
			}
			d["Title"], d["X"] = x.S("title"), x
			return c.Render("shared", d)
		}
		_, g, err := s.guide(l.I("workspace_id"), l.I("user_id"), l.I("guide_id"))
		if err != nil {
			return err
		}
		if err := s.hang(&g, l.I("workspace_id"), l.I("user_id")); err != nil {
			return err
		}
		d["Title"], d["G"] = g.Title, g
		return c.Render("shared", d)
	})
	a.Public("POST /v/{token}", func(c *ctx) error {
		l, ok, err := open(c)
		if err != nil {
			return err
		}
		here := "/v/" + c.R.PathValue("token")
		if ok {
			http.Redirect(c.W, c.R, here, http.StatusSeeOther)
			return nil
		}
		if !a.Allow("try:"+l.S("id")+":"+c.IP(), 8, 15*time.Minute) || !a.Allow("try:"+l.S("id"), 100, time.Hour) {
			return ask(c, 429, "Too many attempts. Wait 15 minutes.")
		}
		if p := c.R.PostFormValue("password"); len(p) > 200 || !platform.CheckPassword(l.S("pass"), p) {
			return ask(c, 403, "This password is not right.")
		}
		http.SetCookie(c.W, &http.Cookie{Name: "seen_" + l.S("id"), Value: pass(l), Path: here, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.Cfg.BaseURL, "https://"), Expires: time.Unix(min(l.I("until"), platform.Now()+86400), 0)})
		http.Redirect(c.W, c.R, here, http.StatusSeeOther)
		return nil
	})
	a.Public("GET /v/{token}/picture/{id}", func(c *ctx) error {
		l, ok, err := open(c)
		if err != nil {
			return err
		}
		id := c.ID("id")
		// only pictures of this link, and only while its maker may see them
		if !ok || (l.I("shot_id") != id && db.Int("SELECT COUNT(*) FROM guide_shots WHERE guide_id=? AND shot_id=?", l.I("guide_id"), id) == 0) {
			return platform.ErrNotFound
		}
		if _, err := s.shot(l.I("workspace_id"), l.I("user_id"), id); err != nil {
			return err
		}
		b, err := s.pixels(id, "flat")
		if err != nil {
			return err
		}
		return file(c, b, "")
	})
}

// pass is the proof that a visitor knew the password. It depends on the stored salted hash, which never leaves the server.
func pass(l Row) string {
	return platform.Hash(fmt.Sprintf("%d %s %s", l.I("id"), l.S("hash"), l.S("pass")))
}
