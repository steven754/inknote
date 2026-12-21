package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func quickApp(t *testing.T) *app {
	t.Helper()
	a := open(t.TempDir(), "")
	t.Cleanup(func() { a.db.Close() })
	if e := a.startQuick(); e != nil {
		t.Fatal(e)
	}
	return a
}
func quickRequest(t *testing.T, a *app, q request, code int) obj {
	t.Helper()
	b, _ := json.Marshal(q)
	r := httptest.NewRequest("POST", "/api", bytes.NewReader(b))
	r.Header.Set("X-InkNote", "1")
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if w.Code != code || len(w.Result().Cookies()) > 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	data := obj{}
	json.Unmarshal(w.Body.Bytes(), &data)
	return data
}
func TestQuickHome(t *testing.T) {
	a := quickApp(t)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		path := w.Header().Get("Location")
		if w.Code != 302 || !regexp.MustCompile("^/[a-z]{4}$").MatchString(path) || seen[path] || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path)
		}
		seen[path] = true
		w = httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "<textarea") || strings.Contains(w.Body.String(), "password") {
			t.Fatal(w.Code)
		}
	}
	for _, op := range []string{"login", "settings", "list", "export", "trash", "history"} {
		quickRequest(t, a, request{Op: op, Slug: "abcd"}, 400)
	}
}
func TestQuickEdit(t *testing.T) {
	a := quickApp(t)
	slug, err := a.allocate("")
	if err != nil {
		t.Fatal(err)
	}
	blank := quickRequest(t, a, request{Op: "get", Slug: slug}, 200)
	q := request{Op: "save", Slug: slug, Text: "A", State: "AAA=", ID: blank["id"].(string), Rev: 1}
	quickRequest(t, a, q, 200)
	quickRequest(t, a, q, 409)
	q.Rev = 2
	until := unix() + 331
	if _, e := a.db.Exec("UPDATE notes SET expires=?", until); e != nil {
		t.Fatal(e)
	}
	get := request{Op: "get", Slug: q.Slug}
	if d := quickRequest(t, a, get, 200); d["text"] != "A" || int64(d["expires"].(float64)) != until {
		t.Fatal(d)
	}
	if d := quickRequest(t, a, q, 200); int64(d["expires"].(float64)) != until {
		t.Fatal(d)
	}
	q.Text = "B"
	now := unix()
	if d := quickRequest(t, a, q, 200); int64(d["expires"].(float64)) < now+604800 || int64(d["expires"].(float64)) > unix()+604800 {
		t.Fatal(d)
	}
	if d := quickRequest(t, a, get, 200); d["text"] != "B" {
		t.Fatal(d)
	}
	if _, e := a.db.Exec("UPDATE notes SET expires=?", unix()-1); e != nil {
		t.Fatal(e)
	}
	quickRequest(t, a, q, 410)
	a.clean()
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM notes").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	quickRequest(t, a, get, 410)
	quickRequest(t, a, q, 410)
}
func TestFullFourLetterSpace(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	a := quickApp(t)
	_, err := a.db.Exec(`WITH RECURSIVE alphabet(c) AS (SELECT 'a' UNION ALL SELECT char(unicode(c)+1) FROM alphabet WHERE c<'z'),
 words(word) AS (SELECT a.c||b.c||c.c||d.c FROM alphabet a,alphabet b,alphabet c,alphabet d)
 INSERT INTO notes SELECT word,word,'edit','','text','','',1,?,0,0,0,0 FROM words WHERE word<>'zzzz'`, unix()+retention)
	if err != nil {
		t.Fatal(err)
	}
	if s, e := a.allocate(""); e != nil || s != "zzzz" {
		t.Fatal(s, e)
	}
	if s, e := a.allocate(""); e != nil || !regexp.MustCompile("^[a-z]{5}$").MatchString(s) {
		t.Fatal(s, e)
	}
	if _, e := a.db.Exec("UPDATE notes SET expires=1 WHERE slug='abcd'"); e != nil {
		t.Fatal(e)
	}
	if s, e := a.allocate(""); e != nil || s != "abcd" {
		t.Fatal(s, e)
	}
}

func TestQuickMigration(t *testing.T) {
	owner, _ := clients(t)
	q := newNote(owner)
	q.Op = "settings"
	q.Mode = "edit"
	q.NewSlug = "home"
	owner.want(q, 200)
	owner.want(request{Op: "save", Slug: "test", Lang: "text", State: "AAA=", Text: "private"}, 200)
	if err := owner.a.startQuick(); err != nil {
		t.Fatal(err)
	}
	d := quickRequest(t, owner.a, request{Op: "get", Slug: "home"}, 200)
	if d["text"] != q.Text || int64(d["expires"].(float64)) < unix()+retention-5 {
		t.Fatal(d)
	}
	quickRequest(t, owner.a, request{Op: "get", Slug: "test"}, 404)
}

func TestRedirectUnknown(t *testing.T) {
	a := quickApp(t)
	for _, path := range []string{"/1234", "/dh3l", "/!2dd", "/AbCd", "/1", "/foo/bar", "/admin", "/aaaa", "/aaaaa", "/abc", "/中文", "/api"} {
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		next := w.Header().Get("Location")
		if w.Code != 302 || next == path || !regexp.MustCompile("^/[a-z]{4}$").MatchString(next) {
			t.Fatalf("%s -> %d %s", path, w.Code, next)
		}
		if d := quickRequest(t, a, request{Op: "get", Slug: next[1:]}, 200); d["text"] != "" {
			t.Fatal(d)
		}
	}
	quickRequest(t, a, request{Op: "get", Slug: "1234"}, 400)
	if _, e := a.db.Exec("UPDATE notes SET expires=1"); e != nil {
		t.Fatal(e)
	}
	quickRequest(t, a, request{Op: "save", Slug: "aaaa", Text: "x", State: "AAA="}, 410)
}

func TestQuickLanguage(t *testing.T) {
	a := quickApp(t)
	slug, err := a.allocate("")
	if err != nil {
		t.Fatal(err)
	}
	read := request{Op: "get", Slug: slug}
	d := quickRequest(t, a, read, 200)
	if d["lang"] != "auto" {
		t.Fatal(d)
	}
	q := request{Op: "save", Slug: slug, ID: d["id"].(string), Lang: "json", State: "AAA=", Rev: 1}
	for _, lang := range []string{"json", "yaml", "python", "javascript", "typescript", "sql", "html", "css", "markdown", "text", "auto"} {
		q.Lang = lang
		quickRequest(t, a, q, 200)
		q.Rev++
		if got := quickRequest(t, a, read, 200); got["lang"] != lang || int64(got["rev"].(float64)) != q.Rev {
			t.Fatal(got)
		}
	}
	q.Lang = "unknown"
	quickRequest(t, a, q, 400)
	q.Lang = "yaml"
	quickRequest(t, a, q, 200)
	q.Lang = ""
	quickRequest(t, a, q, 409)
	q.Rev++
	q.Text = "foo: bar"
	quickRequest(t, a, q, 200)
	if got := quickRequest(t, a, read, 200); got["lang"] != "yaml" || got["text"] != q.Text {
		t.Fatal(got)
	}
}
