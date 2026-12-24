package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

//go:embed dist
var assets embed.FS
var slugRE = regexp.MustCompile(`^[\p{L}\p{N}_-][\p{L}\p{N}._-]{0,79}$`)
var languages = map[string]bool{"text": true, "markdown": true, "json": true, "yaml": true, "javascript": true, "typescript": true, "html": true, "css": true, "python": true, "sql": true}

type obj map[string]any
type request struct {
	Op, Slug, ID, Password, Mode, Lang, Text, State, NewSlug string
	Rev, Expires                                             int64
	RemovePassword, Once, Star, WasOwner                     bool
}
type note struct {
	ID, Slug, Mode, Hash, Lang, Text, State string
	Rev, Expires, Updated, Deleted          int64
	Once, Star                              bool
}
type session struct {
	owner  bool
	until  int64
	grants map[string]string
}
type attempts struct {
	until int64
	n     int
}
type app struct {
	quick     bool
	db        *sql.DB
	mu        sync.Mutex
	admin     []byte
	sessions  map[string]*session
	tries     map[string]attempts
	listeners map[string]map[chan struct{}]bool
	checks    chan struct{}
}

func random() string { var b [24]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func unix() int64    { return time.Now().Unix() }
func checkFatal(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func open(dir, password string) *app {
	checkFatal(os.MkdirAll(dir, 0700))
	db, e := sql.Open("sqlite", filepath.Join(dir, "inknote.db"))
	checkFatal(e)
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON; PRAGMA secure_delete=ON;
 CREATE TABLE IF NOT EXISTS notes(
 id TEXT PRIMARY KEY,slug TEXT UNIQUE NOT NULL,mode TEXT NOT NULL,hash TEXT NOT NULL,lang TEXT NOT NULL,
 body TEXT NOT NULL,state TEXT NOT NULL,rev INTEGER NOT NULL,expires INTEGER NOT NULL,updated INTEGER NOT NULL,
 deleted INTEGER NOT NULL,onceonly INTEGER NOT NULL,star INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS history(id TEXT REFERENCES notes(id) ON DELETE CASCADE, rev INTEGER,body TEXT NOT NULL,updated INTEGER,PRIMARY KEY(id,rev));`)
	checkFatal(e)
	var h []byte
	if password != "" {
		h, e = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		checkFatal(e)
	}
	a := &app{db: db, admin: h, sessions: map[string]*session{}, tries: map[string]attempts{}, listeners: map[string]map[chan struct{}]bool{}, checks: make(chan struct{}, 3)}
	a.clean()
	return a
}
func (a *app) clean() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := unix()
	for k, s := range a.sessions {
		if s.until <= now {
			delete(a.sessions, k)
		}
	}
	for k, s := range a.tries {
		if s.until <= now {
			delete(a.tries, k)
		}
	}
	_, e := a.db.Exec("DELETE FROM notes WHERE (expires>0 AND expires<=?) OR (deleted>0 AND deleted<=?)", now, now-7*86400)
	if e != nil {
		log.Print(e)
	}
}
func (a *app) load(slug string) (n note, e error) {
	e = a.db.QueryRow("SELECT * FROM notes WHERE slug=?", slug).Scan(&n.ID, &n.Slug, &n.Mode, &n.Hash, &n.Lang, &n.Text, &n.State, &n.Rev, &n.Expires, &n.Updated, &n.Deleted, &n.Once, &n.Star)
	if !a.quick && n.Lang == "quick:text" {
		n.Lang = "text"
	}
	if e == nil && n.Expires > 0 && n.Expires <= unix() {
		return note{}, sql.ErrNoRows
	}
	return
}
func (a *app) save(n note, prev *note) error {
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if prev != nil && prev.Text != n.Text && prev.Text != "" {
		if _, e = tx.Exec("INSERT INTO history VALUES (?,?,?,?)", prev.ID, prev.Rev, prev.Text, prev.Updated); e != nil {
			return e
		}
		if _, e = tx.Exec("DELETE FROM history WHERE id=? AND rev NOT IN (SELECT rev FROM history WHERE id=? ORDER BY rev DESC LIMIT 30)", n.ID, n.ID); e != nil {
			return e
		}
	}
	_, e = tx.Exec(`INSERT INTO notes VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET slug=excluded.slug,mode=excluded.mode,hash=excluded.hash,lang=excluded.lang,body=excluded.body,state=excluded.state,rev=excluded.rev,expires=excluded.expires,updated=excluded.updated,deleted=excluded.deleted,onceonly=excluded.onceonly,star=excluded.star`, n.ID, n.Slug, n.Mode, n.Hash, n.Lang, n.Text, n.State, n.Rev, n.Expires, n.Updated, n.Deleted, n.Once, n.Star)
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (a *app) notify(id string) {
	for ch := range a.listeners[id] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) { respond(w, status, obj{"error": msg}) }
func problem(w http.ResponseWriter, e error) {
	log.Print(e)
	fail(w, 500, "存储操作未完成，请检查磁盘空间")
}
func (a *app) issue(w http.ResponseWriter, r *http.Request, owner bool) *session {
	key := random()
	if len(a.sessions) > 10000 {
		fail(w, 503, "会话已满")
		return nil
	}
	ns := &session{owner: owner, until: unix() + 7*86400, grants: map[string]string{}}
	a.sessions[key] = ns
	http.SetCookie(w, &http.Cookie{Name: "inknote_sid", Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 7 * 86400, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
	return ns
}
func (a *app) session(r *http.Request) (*session, string) {
	c, e := r.Cookie("inknote_sid")
	if e != nil {
		return nil, ""
	}
	s := a.sessions[c.Value]
	if s == nil || s.until <= unix() {
		return nil, ""
	}
	return s, c.Value
}
func (a *app) login(w http.ResponseWriter, r *http.Request, q request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	select {
	case a.checks <- struct{}{}:
		defer func() { <-a.checks }()
	default:
		fail(w, 429, "验证繁忙，请稍后再试")
		return
	}
	a.mu.Lock()
	key := ip
	t := a.tries[key]
	if t.until <= unix() {
		t = attempts{unix() + 60, 0}
	}
	if t.n >= 12 {
		a.mu.Unlock()
		fail(w, 429, "尝试次数过多，请稍后再试")
		return
	}
	t.n++
	a.tries[key] = t
	hash := a.admin
	var n note
	if q.Op == "unlock" {
		var e error
		n, e = a.load(q.Slug)
		if e != nil || n.Deleted != 0 || n.Mode == "private" || n.Hash == "" {
			a.mu.Unlock()
			fail(w, 404, "便签不可访问")
			return
		}
		hash = []byte(n.Hash)
	}
	a.mu.Unlock()
	if len(q.Password) > 72 || bcrypt.CompareHashAndPassword(hash, []byte(q.Password)) != nil {
		fail(w, 401, "密码不正确")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tries, key)
	s, k := a.session(r)
	if q.Op == "login" {
		delete(a.sessions, k)
		if a.issue(w, r, true) == nil {
			return
		}
	} else {
		if s == nil {
			s = a.issue(w, r, false)
			if s == nil {
				return
			}
		}
		s.grants[n.ID] = n.Hash
	}
	respond(w, 200, true)
}
func (a *app) library(w http.ResponseWriter, dump bool) {
	rows, e := a.db.Query("SELECT id,slug,mode,lang,rev,expires,updated,deleted,star,hash!='',onceonly,body FROM notes WHERE expires=0 OR expires>? ORDER BY star DESC,updated DESC", unix())
	if e != nil {
		problem(w, e)
		return
	}
	defer rows.Close()
	out := []obj{}
	for rows.Next() {
		var n note
		var protected bool
		if e = rows.Scan(&n.ID, &n.Slug, &n.Mode, &n.Lang, &n.Rev, &n.Expires, &n.Updated, &n.Deleted, &n.Star, &protected, &n.Once, &n.Text); e != nil {
			problem(w, e)
			return
		}
		preview := []rune(n.Text)
		if !dump && len(preview) > 95 {
			preview = preview[:95]
		}
		out = append(out, obj{"slug": n.Slug, "id": n.ID, "rev": n.Rev, "mode": n.Mode, "lang": n.Lang, "updated": n.Updated, "expires": n.Expires, "star": n.Star, "protected": protected, "deleted": n.Deleted, "once": n.Once, "text": string(preview)})
	}
	if rows.Err() != nil {
		problem(w, rows.Err())
		return
	}
	respond(w, 200, out)
}
func (a *app) api(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("X-InkNote") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, 403, "请从墨签页面操作")
		return
	}
	var q request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&q) != nil {
		fail(w, 400, "请求无效或过大")
		return
	}
	if q.Op == "login" || q.Op == "unlock" {
		a.login(w, r, q)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, k := a.session(r)
	owner := s != nil && s.owner
	if q.Op == "logout" {
		delete(a.sessions, k)
		http.SetCookie(w, &http.Cookie{Name: "inknote_sid", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
		respond(w, 200, true)
		return
	}
	if q.Op == "list" || q.Op == "export" {
		if !owner {
			fail(w, 403, "需要管理权限")
			return
		}
		a.library(w, q.Op == "export")
		return
	}
	if !valid(q.Slug) {
		fail(w, 400, "地址请使用 1–80 个汉字、字母、数字、点、下划线或短横线，不能以点开头")
		return
	}
	n, e := a.load(q.Slug)
	absent := errors.Is(e, sql.ErrNoRows)
	if !absent && e != nil {
		problem(w, e)
		return
	}
	if !owner && (absent || n.Mode == "private" || n.Deleted > 0) {
		if q.Op == "get" {
			respond(w, 200, obj{"gate": "login", "owner": false})
			return
		}
		fail(w, 403, "请登录管理账号")
		return
	}
	if !owner && n.Hash != "" && (s == nil || subtle.ConstantTimeCompare([]byte(s.grants[n.ID]), []byte(n.Hash)) != 1) {
		if q.Op == "get" {
			respond(w, 200, obj{"gate": "unlock", "owner": false})
			return
		}
		fail(w, 403, "需要便签密码")
		return
	}
	if q.Op == "get" && absent {
		respond(w, 200, obj{"owner": true, "new": true, "mode": "private", "lang": "text", "rev": 0, "slug": q.Slug})
		return
	}
	create := absent && owner && q.Op == "save" && q.Rev == 0 && q.ID == ""
	if absent && !create {
		fail(w, 410, "该便签已删除、过期或更名")
		return
	}
	if !owner && n.Once {
		if q.Op == "get" {
			respond(w, 200, obj{"gate": "once", "id": n.ID, "owner": false})
			return
		}
		if q.Op != "reveal" || q.ID != n.ID {
			fail(w, 403, "请先确认领取")
			return
		}
		result, e := a.db.Exec("DELETE FROM notes WHERE id=?", n.ID)
		if e != nil {
			problem(w, e)
			return
		}
		if count, _ := result.RowsAffected(); count != 1 {
			fail(w, 410, "便签已领取")
			return
		}
		a.notify(n.ID)
		respond(w, 200, obj{"text": n.Text, "lang": n.Lang})
		return
	}
	if q.Op == "get" {
		if n.Deleted > 0 {
			respond(w, 200, obj{"owner": true, "gate": "trash", "rev": n.Rev, "id": n.ID})
			return
		}
		if q.ID == n.ID && q.Rev == n.Rev && q.WasOwner == owner {
			respond(w, 200, obj{"unchanged": true})
			return
		}
		writable := owner || n.Mode == "edit"
		res := obj{"slug": n.Slug, "id": n.ID, "rev": n.Rev, "mode": n.Mode, "owner": owner, "lang": n.Lang, "updated": n.Updated, "expires": n.Expires, "text": n.Text, "protected": n.Hash != "", "once": n.Once, "writable": writable}
		if writable {
			res["state"] = n.State
		}
		if owner {
			res["star"] = n.Star
		}
		respond(w, 200, res)
		return
	}
	if !owner && (q.Op != "save" || n.Mode != "edit") {
		fail(w, 403, "没有修改权限")
		return
	}
	if q.ID != n.ID || q.Rev != n.Rev {
		fail(w, 409, "已有更新，请刷新后再试")
		return
	}
	if q.Op == "history" {
		rows, e := a.db.Query("SELECT rev,body,updated FROM history WHERE id=? ORDER BY rev DESC", n.ID)
		if e != nil {
			problem(w, e)
			return
		}
		defer rows.Close()
		out := []obj{}
		for rows.Next() {
			var v, t int64
			var b string
			if e = rows.Scan(&v, &b, &t); e != nil {
				problem(w, e)
				return
			}
			out = append(out, obj{"rev": v, "text": b, "updated": t})
		}
		respond(w, 200, out)
		return
	}
	if n.Deleted > 0 && q.Op != "restore" && q.Op != "purge" {
		fail(w, 410, "便签在回收站中")
		return
	}
	prev := n
	if create {
		if _, e = a.db.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", q.Slug, unix()); e != nil {
			problem(w, e)
			return
		}
		n = note{ID: random(), Slug: q.Slug, Mode: "private", Lang: "text"}
	}
	switch q.Op {
	case "save":
		if len(q.Text) > 512<<10 || len(q.State) > 3<<20 || q.State == "" {
			fail(w, 413, "便签最多 512 KiB，协作状态最多 3 MiB")
			return
		}
		if _, err := base64.StdEncoding.DecodeString(q.State); err != nil {
			fail(w, 400, "同步数据格式无效")
			return
		}
		if !languages[q.Lang] {
			fail(w, 400, "不支持此格式")
			return
		}
		n.Text = q.Text
		n.State = q.State
		n.Lang = q.Lang
	case "settings":
		if q.Mode != "private" && q.Mode != "edit" && q.Mode != "read" {
			fail(w, 400, "请选择分享方式")
			return
		}
		if q.Expires != 0 && q.Expires <= unix() {
			fail(w, 400, "过期时间需要晚于现在")
			return
		}
		if q.NewSlug != n.Slug {
			if !valid(q.NewSlug) {
				fail(w, 400, "地址无效，请使用字母、数字、汉字、短横线或下划线")
				return
			}
			if _, err := a.load(q.NewSlug); err == nil {
				fail(w, 409, "这个地址已有便签")
				return
			}
			_, e = a.db.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", q.NewSlug, unix())
			if e != nil {
				problem(w, e)
				return
			}
			n.Slug = q.NewSlug
		}
		if q.RemovePassword {
			n.Hash = ""
		}
		if q.Password != "" {
			if len(q.Password) > 72 {
				fail(w, 400, "密码最多 72 字节")
				return
			}
			h, e := bcrypt.GenerateFromPassword([]byte(q.Password), bcrypt.DefaultCost)
			if e != nil {
				problem(w, e)
				return
			}
			n.Hash = string(h)
		}
		n.Mode = q.Mode
		n.Expires = q.Expires
		n.Once = q.Once && q.Mode != "private"
	case "star":
		n.Star = q.Star
	case "trash":
		n.Deleted = unix()
	case "restore":
		n.Deleted = 0
		n.Mode = "private"
		n.Once = false
	case "purge":
		if n.Deleted == 0 {
			fail(w, 400, "请先移入回收站")
			return
		}
		if _, e = a.db.Exec("DELETE FROM notes WHERE id=?", n.ID); e != nil {
			problem(w, e)
			return
		}
		a.notify(n.ID)
		respond(w, 200, true)
		return
	default:
		fail(w, 400, "未知操作")
		return
	}
	n.Updated = unix()
	n.Rev++
	if e = a.save(n, &prev); e != nil {
		problem(w, e)
		return
	}
	a.notify(n.ID)
	respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "updated": n.Updated, "slug": n.Slug, "mode": n.Mode, "once": n.Once, "protected": n.Hash != "", "star": n.Star, "expires": n.Expires})
}
func valid(slug string) bool {
	return slugRE.MatchString(slug) && slug != "api" && slug != "events" && slug != "assets" && slug != "favicon.ico" && slug != "logo.png" && slug != "healthz"
}
func (a *app) events(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || !strings.EqualFold(u.Host, r.Host) {
		http.Error(w, "origin", 403)
		return
	}
	id := r.URL.Query().Get("id")
	if a.quick {
		slug := r.URL.Query().Get("slug")
		if !quickSlug.MatchString(slug) {
			http.Error(w, "slug", 400)
			return
		}
		id = "pad/" + slug
	} else if len(id) != 48 {
		http.Error(w, "id", 400)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch := make(chan struct{}, 1)
	a.mu.Lock()
	if a.listeners[id] == nil {
		a.listeners[id] = map[chan struct{}]bool{}
	}
	a.listeners[id][ch] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.listeners[id], ch)
		if len(a.listeners[id]) == 0 {
			delete(a.listeners, id)
		}
	}()
	ctx := c.CloseRead(r.Context())
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t, cancel := context.WithTimeout(ctx, 5*time.Second)
			e := c.Ping(t)
			cancel()
			if e != nil {
				return
			}
		case <-ch:
			t, cancel := context.WithTimeout(ctx, 5*time.Second)
			e := c.Write(t, websocket.MessageText, []byte("changed"))
			cancel()
			if e != nil {
				return
			}
		}
	}
}
func (a *app) handler() http.Handler {
	ui, _ := fs.Sub(assets, "dist")
	static := http.FileServer(http.FS(ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		h.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'none'")
		if a.quick {
			a.quickPage(w, r, static)
			return
		}
		switch r.URL.Path {
		case "/api":
			a.api(w, r)
		case "/events":
			a.events(w, r)
		case "/healthz":
			fmt.Fprint(w, "ok")
		default:
			if !strings.HasPrefix(r.URL.Path, "/assets/") && r.URL.Path != "/logo.png" {
				r.URL.Path = "/"
			}
			static.ServeHTTP(w, r)
		}
	})
}
func main() {
	preview := flag.Bool("preview", false, "仅本机预览")
	healthcheck := flag.Bool("healthcheck", false, "检查本地服务状态后退出")
	flag.Parse()
	if *healthcheck {
		checkFatal(probeHealth(os.Getenv("INKNOTE_ADDR")))
		return
	}
	dir := os.Getenv("INKNOTE_DATA")
	if dir == "" {
		dir = "./data"
	}
	password := os.Getenv("INKNOTE_ADMIN_PASSWORD")
	addr := os.Getenv("INKNOTE_ADDR")
	if *preview {
		addr = "127.0.0.1:0"
		password = random()
	}
	if addr == "" {
		addr = "127.0.0.1:18736"
	}
	quick := os.Getenv("INKNOTE_QUICK") == "1"
	if quick {
		password = ""
	} else if len(password) < 8 || len(password) > 72 {
		log.Fatal("请设置 8 到 72 字节的 INKNOTE_ADMIN_PASSWORD 管理密码")
	}
	a := open(dir, password)
	if quick {
		checkFatal(a.startQuick())
	}
	l, err := net.Listen("tcp", addr)
	checkFatal(err)
	fmt.Println("墨签已启动", l.Addr())
	if *preview && !quick {
		fmt.Printf("http://%s/#login=%s\n", l.Addr(), password)
	}
	go func() {
		for range time.Tick(30 * time.Second) {
			a.clean()
		}
	}()
	srv := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 6 * time.Second, ReadTimeout: 25 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	checkFatal(srv.Serve(l))
}
