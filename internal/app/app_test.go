package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/highlight-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/highlight-ai-alternative-source-code/web"
)

func start(t *testing.T) (*service, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	cfg, err := platform.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir, cfg.AllowPrivateNet = dir, true
	a, err := platform.New(cfg, Brand, web.FS)
	if err != nil {
		t.Fatal(err)
	}
	bg, stop := context.WithCancel(context.Background())
	t.Cleanup(func() { stop(); _ = a.DB.Close() })
	if err := Setup(bg, a); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Row{{"name": "Ann", "email": "ann@example.test", "pass": "x", "status": "active", "created_at": 1}, {"name": "Ben", "email": "ben@example.test", "pass": "x", "status": "active", "created_at": 1}} {
		if _, err := a.DB.Insert("users", r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DB.Insert("workspaces", Row{"id": 1, "name": "W", "plan": "free", "created_at": 1}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{1, 2} {
		if err := a.AddMember(1, u, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	return &service{a: a, bg: bg, desk: make(chan struct{}, 4)}, dir
}

// scene is a white picture with a pattern in the middle that compresses badly, so that its bytes can be searched for.
func scene(w, h int, secret bool) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	x := uint32(7)
	for i := 0; i < len(m.Pix); i += 4 {
		p := i / 4
		c := color.RGBA{255, 255, 255, 255}
		if secret && p%w > w/4 && p%w < w/2 && p/w > h/4 && p/w < h/2 {
			x = x*1664525 + 1013904223
			c = color.RGBA{uint8(x >> 24), uint8(x >> 16), uint8(x >> 8), 255}
		}
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return m
}

func pngOf(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func covered(m *image.RGBA) *image.RGBA {
	o := image.NewRGBA(m.Rect)
	copy(o.Pix, m.Pix)
	for y := m.Rect.Dy() / 4; y <= m.Rect.Dy()/2; y++ {
		for x := m.Rect.Dx() / 4; x <= m.Rect.Dx()/2; x++ {
			o.SetRGBA(x, y, color.RGBA{23, 24, 26, 255})
		}
	}
	return o
}

func files(t *testing.T, dir string) []byte {
	t.Helper()
	all := []byte{}
	for _, n := range []string{"app.db", "app.db-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	return all
}

func chunk(kind string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, kind...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

func TestPicturesAreCheckedBeforeDecoding(t *testing.T) {
	good := pngOf(t, scene(40, 30, true))
	head := func(w, h uint32) []byte {
		d := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
		return append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", append(d, 8, 2, 0, 0, 0))...)
	}
	for name, b := range map[string][]byte{
		"empty": {}, "text": []byte("hello"), "svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "svg with a prolog": []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`),
		"html behind a gif header": []byte("GIF89a<script>alert(1)</script>"), "only a png signature": []byte("\x89PNG\r\n\x1a\n"), "cut off": good[:len(good)-30], "half": good[:len(good)/2],
		"wide": head(60000, 10), "tall": head(10, 60000), "many points": head(11000, 11000), "largest header": head(1<<31-1, 1<<31-1), "webp": []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
	} {
		if _, _, err := readPicture(b); err == nil {
			t.Errorf("%s was accepted", name)
		} else if _, ok := err.(platform.UserError); !ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p, photo, err := readPicture(good); err != nil || photo || p.Bounds().Dx() != 40 {
		t.Error("a good picture was refused", err)
	}
}

func TestMetadataIsGone(t *testing.T) {
	m := pngOf(t, scene(40, 30, false))
	with := slices.Concat(m[:33], chunk("tEXt", []byte("Author\x00zebrafinch")), m[33:], []byte("zebrafinch after the end"))
	var j bytes.Buffer
	if err := jpeg.Encode(&j, scene(40, 30, true), nil); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"), "zebrafinch"...)
	app1 := append([]byte{0xff, 0xe1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	turned := slices.Concat(j.Bytes()[:2], app1, j.Bytes()[2:])
	for i, b := range [][]byte{with, turned} {
		p, err := printsOf(b, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(p.base, []byte("zebrafinch")) || bytes.Contains(p.thumb, []byte("zebrafinch")) || bytes.Contains(p.base, []byte("Exif")) {
			t.Error("metadata stayed", i)
		}
		if i == 1 && (p.w != 30 || p.h != 40) {
			t.Error("the photo was not turned upright", p.w, p.h)
		}
	}
}

func TestCoveringReplacesEverything(t *testing.T) {
	s, dir := start(t)
	open := scene(400, 300, true)
	first := pngOf(t, open)
	id, err := s.add(1, 1, Row{"title": "Order", "source": "file"}, first, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.pixels(id, "base")
	if err != nil {
		t.Fatal(err)
	}
	thumbs, _ := s.pixels(id, "thumb")
	if _, err := s.a.DB.Exec("INSERT INTO asks(workspace_id,user_id,shot_id,question,answer,state,x,y,w,h,sent,created_at) VALUES(1,1,?,'q','zebrafinchanswer','done',0,0,9,9,?,1); UPDATE shots SET seen='zebrafinchread' WHERE id=?", id, old, id); err != nil {
		t.Fatal(err)
	}
	if rs, _ := s.find(1, 1, "zebrafinchread", ""); len(rs) != 1 {
		t.Fatal("read text is not found")
	}
	part := old[len(old)/2 : len(old)/2+64] // a piece of the open picture, as it lies in the file
	if !bytes.Contains(files(t, dir), part) {
		t.Fatal("the check cannot see stored pictures")
	}
	hid := covered(open)
	if err := s.repaint(1, 1, false, id, 9, pngOf(t, hid), nil, ""); !errors.Is(err, versionTaken) {
		t.Error("an outdated version was accepted", err)
	}
	if err := s.repaint(1, 2, false, id, 1, pngOf(t, hid), nil, ""); !errors.Is(err, platform.ErrNotFound) {
		t.Error("a stranger changed a private picture", err)
	}
	if err := s.repaint(1, 1, false, id, 1, pngOf(t, hid), nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"base", "flat", "thumb"} {
		b, err := s.pixels(id, which)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := readPicture(b)
		if err != nil {
			t.Fatal(err)
		}
		for y := 80; y < 145; y++ {
			for x := 105; x < 195; x++ {
				if c := p.RGBAAt(x, y); c.R > 60 || c.G > 60 || c.B > 60 {
					t.Fatalf("%s shows something at %d,%d: %v", which, x, y, c)
				}
			}
		}
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM asks"); n != 0 {
		t.Error("old questions stayed")
	}
	if rs, _ := s.find(1, 1, "zebrafinchread", ""); len(rs) != 0 {
		t.Error("the read text is still found")
	}
	all := files(t, dir)
	for name, b := range map[string][]byte{"picture": part, "preview": thumbs[len(thumbs)/2 : len(thumbs)/2+48], "answer": []byte("zebrafinchanswer"), "text": []byte("zebrafinchread")} {
		if bytes.Contains(all, b) {
			t.Errorf("the old %s is still in the database file", name)
		}
	}
}

func TestMarksOnly(t *testing.T) {
	s, _ := start(t)
	m := scene(200, 100, false)
	base := pngOf(t, m)
	const box = `[{"k":"box","x":5,"y":5,"x2":50,"y2":50,"c":0}]`
	if _, err := s.add(1, 1, Row{"title": "a"}, base, nil, box); err == nil {
		t.Error("marks without a marked picture")
	}
	if _, err := s.add(1, 1, Row{"title": "a"}, base, pngOf(t, scene(201, 100, false)), box); err == nil {
		t.Error("another size was accepted")
	}
	id, err := s.add(1, 1, Row{"title": "a"}, base, pngOf(t, m), box)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repaint(1, 1, false, id, 1, nil, nil, "[]"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.shot(1, 1, id)
	if r.S("marks") != "[]" || r.I("version") != 2 || r.I("bytes") != s.a.DB.Int("SELECT length(base)+COALESCE(length(flat),0)+length(thumb) FROM pixels WHERE shot_id=?", id) {
		t.Error("marks were not removed", r)
	}
	for _, js := range []string{"{", `[{"k":"cover","x":1}]`, `[{"k":"box","x":99999999}]`, `[{"k":"box","c":9}]`, `[{"k":"box","x":1.5}]`, "[" + strings.Repeat(`{"k":"box"},`, 200) + `{"k":"box"}]`} {
		if _, _, err := readMarks(js); err == nil {
			t.Error("accepted", js[:min(40, len(js))])
		}
	}
}

func TestGuideVersions(t *testing.T) {
	s, _ := start(t)
	pic, err := s.add(1, 1, Row{"title": "mine"}, pngOf(t, scene(50, 40, false)), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	g := guide{Title: "T", Steps: []step{{Shot: pic, Caption: "One", No: 1}, {Caption: "Two", No: 2}}}
	if _, err := s.saveGuide(1, 1, 0, 0, g, true, false); !errors.Is(err, errClosed) {
		t.Error("a private picture went into a team guide", err)
	}
	if _, err := s.saveGuide(1, 2, 0, 0, g, false, true); err == nil {
		t.Error("somebody else's private picture was used")
	}
	id, err := s.saveGuide(1, 1, 0, 0, g, true, true)
	if err != nil {
		t.Fatal(err)
	}
	// ten people save the same version at once: one wins
	wins := make(chan error, 10)
	for i := range 10 {
		go func() {
			x := g
			x.Intro = strings.Repeat("x", i+1)
			_, err := s.saveGuide(1, int64(1+i%2), id, 1, x, false, false)
			wins <- err
		}()
	}
	ok, clash := 0, 0
	for range 10 {
		switch err := <-wins; {
		case err == nil:
			ok++
		case errors.Is(err, errClash):
			clash++
		default:
			t.Error(err)
		}
	}
	if ok != 1 || clash != 9 {
		t.Error("simultaneous saves", ok, clash)
	}
	if _, err := s.a.DB.Run("UPDATE shots SET team=0 WHERE id=?", pic); err != nil {
		t.Fatal(err)
	}
	_, now, err := s.guide(1, 2, id)
	if err != nil {
		t.Fatal(err)
	}
	now.Steps[1].Text = "more"
	if _, err := s.saveGuide(1, 2, id, 2, now, false, false); err != nil {
		t.Error("a picture that was taken back stops others from editing", err)
	}
	if err := s.hang(&now, 1, 2); err != nil || now.Steps[0].Pic != nil {
		t.Error("the private picture is visible in the guide", err)
	}
	a := guide{Title: "A", Steps: []step{{Caption: "1"}, {Caption: "2"}, {Caption: "3"}}}
	b := guide{Title: "A", Steps: []step{{Caption: "2"}, {Caption: "1"}, {Caption: "3"}}}
	c := guide{Title: "B", Intro: "i", Steps: []step{{Caption: "1"}, {Caption: "x"}, {Caption: "3"}, {Caption: "4"}}}
	if got := strings.Join(changes(a, b), ","); got != "Order changed" {
		t.Error(got)
	}
	if got := strings.Join(changes(a, c), ","); got != "Title changed from “A”,Introduction changed,1 step changed,1 step added" {
		t.Error(got)
	}
}

func TestSearch(t *testing.T) {
	s, _ := start(t)
	add := func(uid int64, r Row) int64 {
		id, err := s.add(1, uid, r, pngOf(t, scene(20, 20, false)), nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	add(1, Row{"title": "İİİİİ İstanbul <b>Ⱥ", "note": strings.Repeat("Ⱥ", 200) + " harbour"})
	add(1, Row{"title": "東京の地図です", "said": strings.Repeat("İ", 90) + "駅" + strings.Repeat("Ⱥ", 90)})
	add(2, Row{"title": "Secret harbour", "team": 0})
	add(2, Row{"title": "Open harbour", "team": 1})
	for q, n := range map[string]int{"harbour": 2, "harb": 2, "istanbul": 1, "地図": 1, "駅": 1, "": 0, `" OR *`: 0, "NEAR(": 0, "harbour -open": 1, "%": 0, "東%": 0} {
		rs, err := s.find(1, 1, q, "")
		if err != nil {
			t.Errorf("%q: %v", q, err)
		}
		if len(rs) != n {
			t.Errorf("%q found %d instead of %d", q, len(rs), n)
		}
		for _, r := range rs {
			if h := fmt.Sprint(r["Head"]); strings.Contains(h, "<b>") {
				t.Error("not escaped", h)
			}
		}
	}
}

func TestSweep(t *testing.T) {
	s, _ := start(t)
	old := platform.Now() - 40*day
	ids := map[string]int64{}
	for _, n := range []string{"plain", "kept", "guide", "report", "linked", "young", "ended link"} {
		id, err := s.add(1, 1, Row{"title": n}, pngOf(t, scene(20, 20, false)), nil, "")
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = id
	}
	if _, err := s.saveGuide(1, 1, 0, 0, guide{Title: "g", Steps: []step{{Shot: ids["guide"], No: 1}}}, false, false); err != nil {
		t.Fatal(err)
	}
	now := platform.Now()
	for _, q := range []struct {
		q string
		a []any
	}{
		{"UPDATE shots SET updated_at=? WHERE id<>?", []any{old, ids["young"]}}, {"UPDATE shots SET keep=1 WHERE id=?", []any{ids["kept"]}},
		{"INSERT INTO reports(workspace_id,title,picture,created_at) VALUES(1,'r',?,1)", []any{ids["report"]}},
		{"INSERT INTO shares(workspace_id,user_id,shot_id,token,hash,until,created_at) VALUES(1,1,?,'','a',?,1)", []any{ids["linked"], now + 5*day}},
		{"INSERT INTO shares(workspace_id,user_id,shot_id,token,hash,until,created_at) VALUES(1,1,?,'','b',?,1)", []any{ids["ended link"], now - 5}},
		{"INSERT INTO rules(workspace_id,days,since) VALUES(1,30,?)", []any{now}},
	} {
		if _, err := s.a.DB.Run(q.q, q.a...); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int64 { return s.a.DB.Int("SELECT COUNT(*) FROM shots") }
	if err := s.sweep(time.Now()); err != nil || count() != 7 {
		t.Error("deleted in the first 24 hours", err, count())
	}
	if err := s.sweep(time.Now().Add(25 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if count() != 5 || s.a.DB.Int("SELECT COUNT(*) FROM shots WHERE id IN(?,?)", ids["plain"], ids["ended link"]) != 0 {
		t.Error("wrong pictures were deleted", count())
	}
	// a person leaves: private things go after 30 days, and stay when the person returns
	if _, err := s.a.DB.Run("DELETE FROM members WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.a.DB.Run("DELETE FROM rules"); err != nil {
		t.Fatal(err)
	}
	if err := s.sweep(time.Now()); err != nil || count() != 5 {
		t.Error("gone too early", err)
	}
	if err := s.a.AddMember(1, 1, "editor"); err != nil {
		t.Fatal(err)
	}
	if err := s.sweep(time.Now().Add(31 * 24 * time.Hour)); err != nil || count() != 5 {
		t.Error("things of a person who returned were deleted", err)
	}
	if _, err := s.a.DB.Run("DELETE FROM members WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	_ = s.sweep(time.Now())
	if err := s.sweep(time.Now().Add(31 * 24 * time.Hour)); err != nil || count() != 0 || s.a.DB.Int("SELECT COUNT(*) FROM guides") != 0 {
		t.Error("private things of a person who left are still here", err, count())
	}
}

func TestSpaceLimit(t *testing.T) {
	s, _ := start(t)
	tx, err := s.a.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("INSERT INTO shots(workspace_id,user_id,title,w,h,bytes,created_at,updated_at) VALUES(1,1,'big',1,1,?,1,1)", 500<<20-10); err != nil {
		t.Fatal(err)
	}
	if room(tx, 1, 500, 10) != nil || room(tx, 1, 500, 11) == nil || room(tx, 1, -1, 1<<40) != nil {
		t.Error("the space of a plan is not counted right")
	}
}

func TestMarkdownIsPlainText(t *testing.T) {
	g := guide{Title: "A *b* [c](javascript:x) <i>", Intro: "- no list\n1. no number\n\n# no title", Steps: []step{{No: 1, Shot: 4, Caption: "![x](y)", Text: "a_b_c"}, {No: 2, Shot: 5}}}
	md := g.markdown(func(x step) string { return map[int64]string{4: "pictures/step-01.png"}[x.Shot] })
	for _, want := range []string{`# A \*b\* \[c\](javascript:x) \<i\>`, "\\- no list", "1\\. no number", "\\# no title", `## 1. \!\[x\](y)`, `a\_b\_c`, "(pictures/step-01.png)", "not available"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
	for title, want := range map[string]string{"../../etc/İ": "etc-i", "東京": "guide", "A \"b\"\r\nX: y": "a-b-x-y"} {
		if got := filename(title, "guide"); got != want {
			t.Error(title, got)
		}
	}
}

func TestLook(t *testing.T) {
	s, _ := start(t)
	id, err := s.add(1, 1, Row{"title": "a"}, pngOf(t, scene(20, 20, false)), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	code, answer, asked := 200, `{"choices":[{"message":{"content":"fine"}}]}`, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.WriteHeader(code)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	m := agent.Model{Base: srv.URL, Name: "eye", AllowPrivate: true}
	ask := func(state string) Row {
		q, err := s.a.DB.Insert("asks", Row{"workspace_id": 1, "user_id": 1, "shot_id": id, "question": "q", "state": state, "x": 0, "y": 0, "w": 9, "h": 9, "sent": []byte("x"), "created_at": 1})
		if err != nil {
			t.Fatal(err)
		}
		s.a.Meter(1, "asks", 1)
		s.look(m, Row{"id": q, "question": "q"}, pngOf(t, scene(9, 9, false)), 1, 1)
		r, _ := s.a.DB.One("SELECT * FROM asks WHERE id=?", q)
		return r
	}
	if r := ask("waiting"); r.S("state") != "done" || r.S("answer") != "fine" || s.a.Used(1, "asks") != 1 {
		t.Error("answer", r)
	}
	code, answer = 400, `{"error":{"message":"secret-host 10.0.0.9 has no eyes"}}`
	if r := ask("waiting"); r.S("state") != "failed" || strings.Contains(r.S("answer"), "secret-host") || !strings.Contains(r.S("answer"), "accepts pictures") || s.a.Used(1, "asks") != 1 {
		t.Error("failure", r)
	}
	n := asked
	if ask("done"); asked != n || s.a.Used(1, "asks") != 1 {
		t.Error("something was sent after the question was gone")
	}
	m.AllowPrivate = false
	if r := ask("waiting"); r.S("state") != "failed" || asked != n || strings.Contains(r.S("answer"), "127.0.0.1") {
		t.Error("a private address was reached", r)
	}
}

func TestSeed(t *testing.T) {
	s, _ := start(t)
	if err := s.a.SeedDemo(Seed); err != nil {
		t.Fatal(err)
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM shots"); n != 7 {
		t.Error("demo pictures", n)
	}
	id := s.a.DB.Int("SELECT id FROM guides")
	ws, ed := s.a.DB.Int("SELECT workspace_id FROM guides"), s.a.DB.Int("SELECT user_id FROM guides")
	_, g, err := s.guide(ws, ed, id)
	if err != nil || len(g.Steps) != 4 {
		t.Fatal(err, g)
	}
	if err := s.hang(&g, ws, ed); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	if err := s.bind(z, "", g); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil || len(r.File) != 5 {
		t.Error("export", err)
	}
}
