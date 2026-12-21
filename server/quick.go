package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
)

const retention = 7 * 24 * 60 * 60

// The public pad has no owner, login, listings or management operations.
func (a *app) startQuick() error {
	a.quick = true
	_, err := a.db.Exec(`CREATE INDEX IF NOT EXISTS expiry ON notes(expires);
 UPDATE notes SET expires=updated+? WHERE mode='edit' AND hash='' AND deleted=0 AND onceonly=0 AND expires<>updated+?`, retention, retention)
	if err == nil {
		a.clean()
	}
	return err
}

func letters(i, width int) string {
	b := make([]byte, width)
	for j := width - 1; j >= 0; j-- {
		b[j] = byte('a' + i%26)
		i /= 26
	}
	return string(b)
}

// Usually one indexed lookup is enough. On a crowded namespace walk every
// remaining option before considering a longer address. Caller holds a.mu.
func (a *app) available(width int, now int64) (string, error) {
	count := 1
	for i := 0; i < width; i++ {
		count *= 26
	}
	for tries := 0; tries < 12; tries++ {
		r, err := rand.Int(rand.Reader, big.NewInt(int64(count)))
		if err != nil {
			return "", err
		}
		slug := letters(int(r.Int64()), width)
		var exists bool
		err = a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE slug=? AND (expires=0 OR expires>?))", slug, now).Scan(&exists)
		if err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
	}
	// Choose a random unused rank, then skip existing addresses in sorted order.
	const filter = "length(slug)=? AND slug NOT GLOB '*[^a-z]*' AND (expires=0 OR expires>?)"
	var used int
	if err := a.db.QueryRow("SELECT count(*) FROM notes WHERE "+filter, width, now).Scan(&used); err != nil {
		return "", err
	}
	if used >= count {
		return "", nil
	}
	r, err := rand.Int(rand.Reader, big.NewInt(int64(count-used)))
	if err != nil {
		return "", err
	}
	rank := int(r.Int64())
	rows, err := a.db.Query("SELECT slug FROM notes WHERE "+filter+" ORDER BY slug", width, now)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return "", err
		}
		idx := 0
		for i := 0; i < len(slug); i++ {
			idx = idx*26 + int(slug[i]-'a')
		}
		if idx > rank {
			break
		}
		rank++
	}
	return letters(rank, width), rows.Err()
}

func (a *app) allocate() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := unix()
	for width := 4; width <= 5; width++ {
		slug, err := a.available(width, now)
		if err != nil {
			return "", err
		}
		if slug == "" {
			continue
		}
		if _, err = a.db.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", slug, now); err != nil {
			return "", err
		}
		n := note{ID: random(), Slug: slug, Mode: "edit", Lang: "text", Rev: 1, Updated: now, Expires: now + retention}
		return slug, a.save(n, nil)
	}
	return "", errors.New("no available addresses")
}

func (a *app) quickAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("X-InkNote") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, 403, "请从墨签页面操作")
		return
	}
	var q request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&q) != nil || !valid(q.Slug) || (q.Op != "get" && q.Op != "save") {
		fail(w, 400, "无效的请求或地址")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	n, err := a.load(q.Slug)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		problem(w, err)
		return
	}
	if !missing && (n.Deleted != 0 || n.Mode != "edit" || n.Hash != "" || n.Once) {
		fail(w, 404, "此地址不可用")
		return
	}
	if missing {
		if q.ID != "" {
			fail(w, 410, "便签已过期，请复制正文后新建")
			return
		}
		n = note{Slug: q.Slug, Mode: "edit", Lang: "text"}
	}
	// A direct visit also claims its empty address, so a later random
	// visitor cannot be assigned a page that somebody is already typing on.
	if missing && q.Op == "get" {
		now := unix()
		if _, err = a.db.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", q.Slug, now); err != nil {
			problem(w, err)
			return
		}
		n.ID, n.Rev, n.Updated, n.Expires = random(), 1, now, now+retention
		if err = a.save(n, nil); err != nil {
			problem(w, err)
			return
		}
	}
	if q.ID != "" && q.ID != n.ID {
		fail(w, 410, "原便签已过期，请另开新页")
		return
	}
	if q.Op == "get" {
		if q.ID == n.ID && q.Rev == n.Rev && n.ID != "" {
			respond(w, 200, obj{"unchanged": true})
			return
		}
		respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "text": n.Text, "state": n.State, "expires": n.Expires})
		return
	}
	if q.ID != n.ID || q.Rev != n.Rev {
		fail(w, 409, "便签已有更新")
		return
	}
	if len(q.Text) > 512<<10 || len(q.State) > 3<<20 || q.State == "" {
		fail(w, 413, "正文或同步数据过大")
		return
	}
	if _, err = base64.StdEncoding.DecodeString(q.State); err != nil {
		fail(w, 400, "同步数据无效")
		return
	}
	if n.Text != q.Text || missing {
		now := unix()
		if missing {
			if _, err = a.db.Exec("DELETE FROM notes WHERE slug=? AND expires>0 AND expires<=?", q.Slug, now); err != nil {
				problem(w, err)
				return
			}
			n.ID = random()
		}
		n.Text, n.State, n.Updated, n.Expires = q.Text, q.State, now, now+retention
		n.Rev++
		if err = a.save(n, nil); err != nil {
			problem(w, err)
			return
		}
		a.notify("pad/" + q.Slug)
	}
	respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "expires": n.Expires})
}

func (a *app) quickPage(w http.ResponseWriter, r *http.Request, static http.Handler) {
	switch r.URL.Path {
	case "/":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		slug, err := a.allocate()
		if err != nil {
			problem(w, err)
			return
		}
		http.Redirect(w, r, "/"+slug, http.StatusFound)
	case "/api":
		a.quickAPI(w, r)
	case "/events":
		a.events(w, r)
	case "/healthz":
		w.Write([]byte("ok"))
	case "/logo.png":
		static.ServeHTTP(w, r)
	default:
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			static.ServeHTTP(w, r)
			return
		}
		if !valid(strings.TrimPrefix(r.URL.Path, "/")) {
			http.NotFound(w, r)
			return
		}
		r.URL.Path = "/pad.html"
		static.ServeHTTP(w, r)
	}
}
