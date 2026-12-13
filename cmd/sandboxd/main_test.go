package main

import (
	"net/http/httptest"
	"testing"
)

func TestFailClosed(t *testing.T) {
	for _, v := range []struct {
		m, p string
		s    int
	}{{"GET", "/healthz", 200}, {"GET", "/readyz", 503}, {"POST", "/v1/sandboxes", 404}} {
		w := httptest.NewRecorder()
		handler().ServeHTTP(w, httptest.NewRequest(v.m, v.p, nil))
		if w.Code != v.s {
			t.Fatalf("%s: %d", v.p, w.Code)
		}
	}
}
