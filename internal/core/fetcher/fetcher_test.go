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

func TestFetchMalformedURLDoesNotLeakQueryToken(t *testing.T) {
	badURL := "https://airport.example/sub%ZZ?token=SECRET-PARSE-TOKEN"
	_, _, err := fetcher.New(time.Second).FetchSubscription(context.Background(), badURL, "")
	if err == nil {
		t.Fatal("expected parse error")
	}
	if strings.Contains(err.Error(), "SECRET-PARSE-TOKEN") {
		t.Fatalf("malformed URL error leaks upstream token: %v", err)
	}
}

func TestFetchBlocksLinkLocalAndMetadataRedirects(t *testing.T) {
	f := fetcher.New(time.Second)

	if _, _, err := f.FetchSubscription(context.Background(), "http://169.254.169.254/latest/meta-data/", ""); err == nil || !strings.Contains(err.Error(), "link-local") {
		t.Fatalf("direct link-local request must be blocked, got: %v", err)
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer upstream.Close()

	if _, _, err := f.FetchSubscription(context.Background(), upstream.URL, ""); err == nil || !strings.Contains(err.Error(), "link-local") {
		t.Fatalf("redirect to link-local metadata must be blocked, got: %v", err)
	}
}
