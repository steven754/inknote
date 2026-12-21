package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type client struct {
	t      *testing.T
	a      *app
	cookie *http.Cookie
}

func (c *client) call(q request) (int, obj) {
	b, _ := json.Marshal(q)
	r := httptest.NewRequest("POST", "/api", bytes.NewReader(b))
	r.Header.Set("X-InkNote", "1")
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.a.api(w, r)
	if cookies := w.Result().Cookies(); len(cookies) > 0 {
		c.cookie = cookies[0]
	}
	var res obj
	json.Unmarshal(w.Body.Bytes(), &res)
	return w.Code, res
}
func (c *client) want(q request, status int) obj {
	c.t.Helper()
	code, v := c.call(q)
	if code != status {
		c.t.Fatalf("%s got %d, want %d: %v", q.Op, code, status, v)
	}
	return v
}
func clients(t *testing.T) (*client, *client) {
	a := open(t.TempDir(), "test-only-owner")
	t.Cleanup(func() { a.db.Close() })
	owner, g := &client{t, a, nil}, &client{t, a, nil}
	owner.want(request{Op: "login", Password: "test-only-owner"}, 200)
	return owner, g
}
func newNote(c *client) request {
	q := request{Op: "save", Slug: "123", Lang: "text", Text: "中文正文", State: "AQEBAP=="}
	d := c.want(q, 200)
	q.ID = d["id"].(string)
	q.Rev = 1
	return q
}
func TestPermissions(t *testing.T) {
	o, g := clients(t)
	q := newNote(o)
	read := request{Op: "get", Slug: q.Slug}
	if d := g.want(read, 200); d["gate"] != "login" || d["text"] != nil {
		t.Fatal("private exposed")
	}
	g.want(q, 403)
	g.want(request{Op: "export"}, 403)
	share := request{Op: "settings", ID: q.ID, Slug: "123", NewSlug: "123", Mode: "read", Password: "1", Rev: 1}
	o.want(share, 200)
	share.Rev++
	if d := g.want(read, 200); d["gate"] != "unlock" || d["text"] != nil {
		t.Fatal(d)
	}
	g.want(request{Op: "unlock", Slug: "123", Password: "bad"}, 401)
	g.want(request{Op: "unlock", Slug: "123", Password: "1"}, 200)
	if d := g.want(read, 200); d["text"] != q.Text || d["state"] != nil || d["writable"] != false {
		t.Fatal(d)
	}
	q.Rev = 2
	g.want(q, 403)
	g.want(share, 403)
	share.Password = "new"
	share.Mode = "edit"
	o.want(share, 200)
	share.Rev++
	if d := g.want(read, 200); d["gate"] != "unlock" {
		t.Fatal(d)
	}
	share.Password = ""
	share.RemovePassword = true
	o.want(share, 200)
	q.Rev = 4
	q.Text = "访客编辑"
	g.want(q, 200)
	o.want(q, 409)
	q.Rev++
	q.Op = "trash"
	g.want(q, 403)
	o.want(q, 200)
	q.Op = "restore"
	q.Rev++
	o.want(q, 200)
	if d := g.want(read, 200); d["gate"] != "login" {
		t.Fatal(d)
	}
	q.Rev++
	q.Op = "purge"
	o.want(q, 400)
}
func TestOnce(t *testing.T) {
	o, g := clients(t)
	q := newNote(o)
	q.Op = "settings"
	q.Once = true
	q.NewSlug = q.Slug
	q.Mode = "edit"
	o.want(q, 200)
	q.Op = "get"
	if d := g.want(q, 200); d["gate"] != "once" || d["text"] != nil {
		t.Fatal(d)
	}
	q.Op = "reveal"
	var wg sync.WaitGroup
	ok := make(chan int, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, d := g.call(q)
			if d["text"] == q.Text {
				ok <- 1
			}
		}()
	}
	wg.Wait()
	if len(ok) != 1 {
		t.Fatalf("successful pickups %d", len(ok))
	}
}
func TestHistoryAndCleanup(t *testing.T) {
	o, _ := clients(t)
	q := newNote(o)
	for i := 1; i <= 33; i++ {
		q.Text = strings.Repeat("字", i)
		o.want(q, 200)
		q.Rev++
	}
	count := func(table string) int {
		var i int
		if err := o.a.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&i); err != nil {
			t.Fatal(err)
		}
		return i
	}
	if count("history") != 30 {
		t.Fatal("history limit")
	}
	_, err := o.a.db.Exec("UPDATE notes SET expires=?", unix()-1)
	if err != nil {
		t.Fatal(err)
	}
	q.Op = "get"
	if d := o.want(q, 200); d["new"] != true {
		t.Fatal(d)
	}
	o.a.clean()
	if count("history") != 0 || count("notes") != 0 {
		t.Fatal("expired data")
	}
}
func TestInvalid(t *testing.T) {
	o, _ := clients(t)
	for _, bad := range []string{"..", "a/b", "api", "assets", "foo?bar", "<test>", ""} {
		o.want(request{Op: "get", Slug: bad}, 400)
	}
	r := httptest.NewRequest("POST", "/api", nil)
	w := httptest.NewRecorder()
	o.a.handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	o.want(request{Op: "save", Slug: "test", Lang: "text", State: "AAAA", Text: strings.Repeat("a", 512*1024+1)}, 413)
}
