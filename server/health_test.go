package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeHealth(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{200, "ok", true}, {503, "ok", false}, {200, "oops", false}, {302, "", false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				t.Errorf("unexpected path %s", r.URL.Path)
			}
			if tc.status == 302 {
				w.Header().Set("Location", "/")
			}
			w.WriteHeader(tc.status)
			w.Write([]byte(tc.body))
		}))
		_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
		err := probeHealth(":" + port)
		srv.Close()
		if (err == nil) != tc.ok {
			t.Errorf("status %d body %q: %v", tc.status, tc.body, err)
		}
	}
}
