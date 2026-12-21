package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strings"
)

var quickSlug = regexp.MustCompile("^[a-z]{4,5}$")

const retention = 7 * 24 * 60 * 60

// Older quick notes were all stored as text. Treat those as automatic,
// reserving an explicit value for a user's plain-text override.
func quickFormat(stored string) string {
	switch stored {
	case "text":
		return "auto"
	case "quick:text":
		return "text"
	default:
		return stored
	}
}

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
func (a *app) available(width int, now int64, skip string) (string, error) {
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
		if !exists && slug != skip {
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
	query := "SELECT slug FROM notes WHERE " + filter
	args := []any{width, now}
	if len(skip) == width && quickSlug.MatchString(skip) && count-used > 1 {
		var reserved bool
		if err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE slug=? AND (expires=0 OR expires>?))", skip, now).Scan(&reserved); err != nil {
			return "", err
		}
		if !reserved {
			query += " UNION ALL SELECT ?"
			args = append(args, skip)
			used++
		}
	}
	r, err := rand.Int(rand.Reader, big.NewInt(int64(count-used)))
	if err != nil {
		return "", err
	}
	rank := int(r.Int64())
	rows, err := a.db.Query(query+" ORDER BY slug", args...)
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

func (a *app) allocate(skip string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := unix()
	for width := 4; width <= 5; width++ {
		slug, err := a.available(width, now, skip)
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
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&q) != nil || !quickSlug.MatchString(q.Slug) || (q.Op != "get" && q.Op != "save") {
		fail(w, 400, "无效的请求或地址")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	n, err := a.load(q.Slug)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 410, "便签已过期，请另开新页")
		return
	}
	if err != nil {
		problem(w, err)
		return
	}
	if n.Deleted != 0 || n.Mode != "edit" || n.Hash != "" || n.Once {
		fail(w, 404, "此地址不可用")
		return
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
		respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "text": n.Text, "state": n.State, "lang": quickFormat(n.Lang), "expires": n.Expires})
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
	// Legacy clients omit the format. Preserve it across those writes.
	if q.Lang == "" {
		q.Lang = quickFormat(n.Lang)
	}
	if q.Lang != "auto" && !languages[q.Lang] {
		fail(w, 400, "不支持此格式")
		return
	}
	if n.Text != q.Text || quickFormat(n.Lang) != q.Lang {
		switch q.Lang {
		case "auto":
			n.Lang = "text"
		case "text":
			n.Lang = "quick:text"
		default:
			n.Lang = q.Lang
		}
		now := unix()
		n.Text, n.State, n.Updated, n.Expires = q.Text, q.State, now, now+retention
		n.Rev++
		if err = a.save(n, nil); err != nil {
			problem(w, err)
			return
		}
		a.notify("pad/" + q.Slug)
	}
	respond(w, 200, obj{"id": n.ID, "rev": n.Rev, "lang": quickFormat(n.Lang), "expires": n.Expires})
}

func (a *app) quickPage(w http.ResponseWriter, r *http.Request, static http.Handler) {
	path := r.URL.Path
	switch {
	case path == "/api" && r.Method == "POST":
		a.quickAPI(w, r)
	case path == "/events" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket"):
		a.events(w, r)
	case path == "/healthz":
		w.Write([]byte("ok"))
	case path == "/logo.png" || strings.HasPrefix(path, "/assets/"):
		static.ServeHTTP(w, r)
	default:
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		requested := strings.TrimPrefix(path, "/")
		if quickSlug.MatchString(requested) {
			var live bool
			err := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM notes WHERE slug=? AND mode='edit' AND hash='' AND deleted=0 AND onceonly=0 AND expires>?)", requested, unix()).Scan(&live)
			if err != nil {
				problem(w, err)
				return
			}
			if live {
				r.URL.Path = "/pad.html"
				static.ServeHTTP(w, r)
				return
			}
		}
		slug, err := a.allocate(requested)
		if err != nil {
			problem(w, err)
			return
		}
		http.Redirect(w, r, "/"+slug, http.StatusFound)
	}
}
