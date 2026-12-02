package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ok" {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := healthClient(nil)
	if health(client, srv.URL+"/ok") != 0 || health(client, srv.URL+"/missing") != 1 || health(client, "http://127.0.0.1:1/") != 1 {
		t.Error("health")
	}
}
