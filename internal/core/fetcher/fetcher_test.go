package fetcher_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arisvia/cyrene-subrefine/internal/core/fetcher"
)

// The airport's account token rides the query string; a transport failure must
// not echo it back into logs or the console.
func TestFetchErrorDoesNotLeakQueryToken(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	url := upstream.URL + "/sub?token=SECRET-TOKEN"
	upstream.Close() // connection refused from here on

	_, _, err := fetcher.New(time.Second).FetchSubscription(context.Background(), url, "")
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaks the upstream token: %v", err)
	}
}

// A body over the cap must fail loudly rather than parse as a truncated list.
func TestFetchRejectsOversizedBody(t *testing.T) {
	line := "trojan://tp@2.2.2.2:443#Node\n"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat(line, 1<<10)
		for sent := 0; sent <= 10<<20; sent += len(chunk) {
			w.Write([]byte(chunk))
		}
	}))
	defer upstream.Close()

	_, _, err := fetcher.New(5*time.Second).FetchSubscription(context.Background(), upstream.URL, "")
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v, want an oversize rejection", err)
	}
}

// The default upstream UA identifies cyrene-subrefine; a custom UA must
// still override it completely.
func TestFetchUserAgentDefaultAndOverride(t *testing.T) {
	var gotUA string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Write([]byte("trojan://tp@2.2.2.2:443#Node\n"))
	}))
	defer upstream.Close()

	f := fetcher.New(5 * time.Second)
	if _, _, err := f.FetchSubscription(context.Background(), upstream.URL, ""); err != nil {
		t.Fatal(err)
	}
	if gotUA != "v2rayN/6.23 cyrene-subrefine/1.0" {
		t.Fatalf("default User-Agent = %q, want v2rayN/6.23 cyrene-subrefine/1.0", gotUA)
	}

	if _, _, err := f.FetchSubscription(context.Background(), upstream.URL, "clash.meta/1.19"); err != nil {
		t.Fatal(err)
	}
	if gotUA != "clash.meta/1.19" {
		t.Fatalf("custom User-Agent = %q, want clash.meta/1.19", gotUA)
	}
}
