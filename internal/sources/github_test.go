package sources

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubPaginationDraftsAndConditionalRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		if request.Header.Get("Authorization") != "Bearer server-token" {
			t.Error("server token missing")
		}
		if request.Header.Get("If-None-Match") == "old-etag" {
			writer.WriteHeader(http.StatusNotModified)
			return
		}
		writer.Header().Set("ETag", "new-etag")
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Query().Get("page") == "1" {
			writer.Header().Set("X-RateLimit-Remaining", "42")
			fmt.Fprint(writer, `[`)
			for index := 0; index < 100; index++ {
				if index > 0 {
					fmt.Fprint(writer, `,`)
				}
				fmt.Fprintf(writer, `{"id":%d,"tag_name":"v1.0.%d","name":"Release","published_at":"2026-01-01T00:00:00Z","prerelease":false,"draft":false}`, index+1, index)
			}
			fmt.Fprint(writer, `]`)
			return
		}
		fmt.Fprint(writer, `[{"id":101,"tag_name":"v2.0.0-rc.1","name":"Candidate","published_at":"2026-01-02T00:00:00Z","prerelease":true,"draft":false},{"id":102,"tag_name":"v3","published_at":"2026-01-02T00:00:00Z","draft":true}]`)
	}))
	defer server.Close()
	client := GitHubClient{BaseURL: server.URL, Token: "server-token", HTTP: &RetryClient{Client: server.Client(), MaxAttempts: 1}}
	result, err := client.FetchReleases(context.Background(), "product", "owner", "repo", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Releases) != 101 || result.ETag != "new-etag" || result.Remaining != 42 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.Releases[100].Normalized != "v2.0.0-rc.1" || !result.Releases[100].Prerelease {
		t.Fatalf("prerelease was not preserved: %#v", result.Releases[100])
	}
	cached, err := client.FetchReleases(context.Background(), "product", "owner", "repo", "old-etag")
	if err != nil {
		t.Fatal(err)
	}
	if !cached.NotModified {
		t.Fatal("expected conditional request to report not modified")
	}
	if requests != 3 {
		t.Fatalf("unexpected request count %d", requests)
	}
}
