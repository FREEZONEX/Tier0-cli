package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSafeRedirectPolicy_StripsCredentialsCrossOrigin(t *testing.T) {
	var gotAPIKey, gotAuth, gotCookie string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAPIKey = r.Header.Get("x-api-key")
		gotAuth = r.Header.Get("Authorization")
		gotCookie = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/presigned", http.StatusFound)
	}))
	defer origin.Close()

	c := New(origin.URL, "super-secret-api-key")
	if _, err := c.DoAPI(context.Background(), "/download", http.MethodGet, "", false); err != nil {
		t.Fatalf("DoAPI failed: %v", err)
	}
	if gotAPIKey != "" || gotAuth != "" || gotCookie != "" {
		t.Fatalf("cross-origin redirect leaked headers: x-api-key=%q auth=%q cookie=%q", gotAPIKey, gotAuth, gotCookie)
	}
}

func TestSafeRedirectPolicy_PreservesSameOriginAndStripsDowngrade(t *testing.T) {
	var sameOriginKey string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, srv.URL+"/final", http.StatusFound)
			return
		}
		sameOriginKey = r.Header.Get("x-api-key")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "same-origin-key")
	if _, err := c.DoAPI(context.Background(), "/start", http.MethodGet, "", false); err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	if sameOriginKey != "same-origin-key" {
		t.Fatalf("same-origin redirect dropped x-api-key: got %q", sameOriginKey)
	}

	// Scheme downgrade (https -> http on same host) must strip credentials.
	origURL, _ := url.Parse("https://api.tier0.app/v1/file")
	downURL, _ := url.Parse("http://api.tier0.app/v1/file")
	req := &http.Request{URL: downURL, Header: http.Header{}}
	req.Header.Set("x-api-key", "secret")
	req.Header.Set("Authorization", "Bearer tok")
	if err := SafeRedirectPolicy(req, []*http.Request{{URL: origURL}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Header.Get("x-api-key") != "" || req.Header.Get("Authorization") != "" {
		t.Fatalf("scheme downgrade leaked credentials: %+v", req.Header)
	}
}
