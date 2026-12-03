package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestValidateRootRejectsUnsafeInput(t *testing.T) {
	cases := []string{"", "relative/path", "/etc", "/nonexistent-mangagate-root"}
	for _, c := range cases {
		if real, ok := validateRoot(c); ok {
			t.Fatalf("validateRoot(%q) accepted as %q", c, real)
		}
	}
}

func TestSafeCoverURL(t *testing.T) {
	bad := []string{
		"http://127.0.0.1/cover.png",
		"http://localhost/cover.png",
		"http://192.168.1.10/cover.png",
		"http://10.0.0.1/cover.png",
		"http://169.254.169.254/latest/meta-data",
		"http://100.64.0.1/cover.png",
		"http://[::1]/cover.png",
		"ftp://example.com/cover.png",
	}
	for _, s := range bad {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		if safeCoverURL(u) {
			t.Fatalf("safeCoverURL(%q) allowed a non-public address", s)
		}
	}
	u, _ := url.Parse("https://8.8.8.8/cover.png")
	if !safeCoverURL(u) {
		t.Fatal("safeCoverURL rejected a public address")
	}
}

func TestValidBcryptHash(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if !validBcryptHash(string(hash)) {
		t.Fatal("valid bcrypt hash rejected")
	}
	for _, bad := range []string{"", "plaintext", "$2a$10$tooshort"} {
		if validBcryptHash(bad) {
			t.Fatalf("validBcryptHash(%q) accepted", bad)
		}
	}
}

func TestWriteFileAtomicPerm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := writeFileAtomic(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("perm = %o, want 600", perm)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "{}" {
		t.Fatalf("content = %q, err = %v", raw, err)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app/mangagate/", nil))
	if got := rr.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := rr.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors") {
		t.Fatalf("CSP missing frame-ancestors: %q", got)
	}
}

func TestStripPrefixOnlyMatchesExactPrefix(t *testing.T) {
	var seen string
	h := stripPrefix(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Path
	}), "/app/mangagate")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app/mangagateevil/x", nil))
	if seen != "/app/mangagateevil/x" {
		t.Fatalf("sibling path was rewritten to %q", seen)
	}
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app/mangagate/catalog", nil))
	if seen != "/catalog" {
		t.Fatalf("prefix path rewritten to %q", seen)
	}
}
