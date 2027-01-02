package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/MrWazaby/update-radar/internal/sources"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

type testEnvironment struct {
	server *Server
	http   *httptest.Server
}

type testResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

type testAuth struct {
	Token  string
	UserID string
}

func newTestEnvironment(t *testing.T, configure func(*Config)) *testEnvironment {
	t.Helper()
	config := Config{
		DataDir: t.TempDir(), EncryptionKey: base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")),
		DisableScheduler: true, AllowPrivateNotificationTargets: true,
		MistralModel: "test-model",
	}
	if configure != nil {
		configure(&config)
	}
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: config.DataDir})
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><body>Update Radar test SPA</body></html>")}}
	server, err := NewWithApp(app, config, web)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(handler)
	environment := &testEnvironment{server: server, http: httpServer}
	t.Cleanup(func() {
		httpServer.Close()
		server.Close()
	})
	return environment
}

func (e *testEnvironment) request(t *testing.T, method, path, token, contentType string, body []byte) testResponse {
	t.Helper()
	request, err := http.NewRequest(method, e.http.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	request.Header.Set("X-Update-Radar", "1")
	response, err := e.http.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return testResponse{Status: response.StatusCode, Header: response.Header, Body: content}
}

func (e *testEnvironment) jsonRequest(t *testing.T, method, path, token string, body any) testResponse {
	t.Helper()
	content, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return e.request(t, method, path, token, "application/json", content)
}

func (e *testEnvironment) multipartRequest(t *testing.T, path, token string, fields map[string]string, filename string, content []byte) testResponse {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return e.request(t, http.MethodPost, path, token, writer.FormDataContentType(), body.Bytes())
}

func (e *testEnvironment) registerAndLogin(t *testing.T, email string) testAuth {
	t.Helper()
	password := "correct-horse-123"
	response := e.jsonRequest(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{"email": email, "password": password, "passwordConfirm": password, "name": "Test User"})
	if response.Status != http.StatusCreated {
		t.Fatalf("register status %d: %s", response.Status, response.Body)
	}
	response = e.jsonRequest(t, http.MethodPost, "/api/collections/users/auth-with-password", "", map[string]any{"identity": email, "password": password})
	if response.Status != http.StatusOK {
		t.Fatalf("login status %d: %s", response.Status, response.Body)
	}
	var payload struct {
		Token  string `json:"token"`
		Record struct {
			ID string `json:"id"`
		} `json:"record"`
	}
	decodeResponse(t, response, &payload)
	return testAuth{Token: payload.Token, UserID: payload.Record.ID}
}

func decodeResponse(t *testing.T, response testResponse, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body, target); err != nil {
		t.Fatalf("decode response %d: %v: %s", response.Status, err, response.Body)
	}
}

func TestEndToEndWithMockedServices(t *testing.T) {
	var ntfyCalls atomic.Int32
	var gotifyCalls atomic.Int32
	github := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("ETag", "mock-etag")
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `[{"id":123,"tag_name":"3.0.16-1","name":"OpenSSL 3.0.16","body":"Security fixes","html_url":"https://example.com/release","published_at":"2026-01-02T00:00:00Z","prerelease":false,"draft":false}]`)
	}))
	defer github.Close()
	debian := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Last-Modified", "Fri, 02 Jan 2026 03:04:05 GMT")
		fmt.Fprint(writer, `{"openssl":{"CVE-2026-0001":{"description":"Mock OpenSSL vulnerability","releases":{"bookworm":{"status":"resolved","urgency":"high","fixed_version":"3.0.16-1","repositories":{"bookworm":"3.0.13-1","bookworm-security":"3.0.16-1"}}}},"DSA-1234-1":{"description":"Mock DSA","releases":{"bookworm":{"status":"resolved","urgency":"high","fixed_version":"3.0.16-1","repositories":{"bookworm-security":"3.0.16-1"}}}}}}`)
	}))
	defer debian.Close()
	mistral := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		content, _ := io.ReadAll(request.Body)
		if strings.Contains(string(content), "web-01") {
			t.Error("private hostname leaked into Mistral request")
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `{"choices":[{"message":{"content":"{\"urgency\":\"high\",\"confidence\":\"medium\",\"rationale\":\"Mock evidence describes a security fix.\",\"recommended_action\":\"Review the advisory before maintenance.\",\"evidence_refs\":[\"CVE-2026-0001\"]}"}}]}`)
	}))
	defer mistral.Close()
	ntfy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ntfyCalls.Add(1)
		if request.Header.Get("Authorization") != "Bearer ntfy-secret" {
			t.Error("Ntfy token missing")
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer ntfy.Close()
	gotify := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		gotifyCalls.Add(1)
		if request.Header.Get("X-Gotify-Key") != "gotify-secret" {
			t.Error("Gotify token missing")
		}
		writer.WriteHeader(http.StatusOK)
	}))
	defer gotify.Close()

	environment := newTestEnvironment(t, func(config *Config) {
		config.GitHubBaseURL = github.URL
		config.DebianBaseURL = debian.URL
		config.MistralBaseURL = mistral.URL
		config.MistralAPIKey = "mistral-test-key"
	})
	owner := environment.registerAndLogin(t, "owner@example.com")
	other := environment.registerAndLogin(t, "other@example.com")

	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name":                  "OpenSSL",
		"repository_owner":      "openssl",
		"repository_name":       "openssl",
		"package_names":         []string{"openssl", "libssl3", "libssl3t64"},
		"debian_source_package": "openssl",
		"cpe":                   "cpe:2.3:a:openssl:openssl:*:*:*:*:*:*:*:*",
		"ecosystem":             "debian",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var createdProduct struct {
		ID string `json:"id"`
	}
	decodeResponse(t, response, &createdProduct)
	productID := createdProduct.ID
	if productID == "" {
		t.Fatal("created product missing an ID")
	}

	for _, channel := range []struct {
		Type      string
		ServerURL string
		Secret    string
	}{{"ntfy", ntfy.URL, "ntfy-secret"}, {"gotify", gotify.URL, "gotify-secret"}} {
		response = environment.jsonRequest(t, http.MethodPost, "/api/v1/notifications/channels", owner.Token, map[string]any{
			"name": channel.Type, "type": channel.Type, "server_url": channel.ServerURL, "destination": "updates",
			"secret": channel.Secret, "enabled": true, "event_policies": map[string]bool{"release": true, "security": true, "digest": true},
		})
		if response.Status != http.StatusCreated {
			t.Fatalf("create %s channel status %d: %s", channel.Type, response.Status, response.Body)
		}
		if strings.Contains(string(response.Body), channel.Secret) || strings.Contains(string(response.Body), "secret_ciphertext") || strings.Contains(string(response.Body), "secret_ref") {
			t.Fatalf("channel response leaked secret material: %s", response.Body)
		}
	}

	fixture, err := os.ReadFile("../../tests/fixtures/inventory/valid.json")
	if err != nil {
		t.Fatal(err)
	}
	response = environment.multipartRequest(t, "/api/v1/imports/preview", owner.Token, nil, "valid.json", fixture)
	if response.Status != http.StatusOK {
		t.Fatalf("preview status %d: %s", response.Status, response.Body)
	}
	var preview struct {
		ContentHash  string `json:"content_hash"`
		PreviewToken string `json:"preview_token"`
		Duplicate    bool   `json:"duplicate"`
		Matches      []struct {
			ProductID  string `json:"product_id"`
			Confidence string `json:"confidence"`
		} `json:"matches"`
	}
	decodeResponse(t, response, &preview)
	if preview.ContentHash == "" || preview.Duplicate {
		t.Fatalf("unexpected preview: %#v", preview)
	}
	hosts, err := environment.server.App.FindRecordsByFilter("hosts", "", "", 0, 0)
	if err != nil || len(hosts) != 0 {
		t.Fatalf("preview wrote hosts: %d, %v", len(hosts), err)
	}
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": preview.ContentHash, "preview_token": preview.PreviewToken, "target": "new", "product_ids": fmt.Sprintf(`["%s"]`, productID), "display_name": "web-01",
	}, "valid.json", fixture)
	if response.Status != http.StatusCreated {
		t.Fatalf("confirm status %d: %s", response.Status, response.Body)
	}
	var imported struct {
		Host struct {
			ID string `json:"id"`
		} `json:"host"`
	}
	decodeResponse(t, response, &imported)

	response = environment.multipartRequest(t, "/api/v1/imports/preview", owner.Token, nil, "valid.json", fixture)
	decodeResponse(t, response, &preview)
	if !preview.Duplicate {
		t.Fatal("exact reimport was not deduplicated")
	}
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": preview.ContentHash, "preview_token": preview.PreviewToken, "target": "new", "product_ids": "[]",
	}, "valid.json", fixture)
	if response.Status != http.StatusConflict {
		t.Fatalf("duplicate confirm status %d: %s", response.Status, response.Body)
	}

	if err := environment.server.ingestGitHub(context.Background(), productID); err != nil {
		t.Fatal(err)
	}
	if err := environment.server.ingestDebian(context.Background(), productID); err != nil {
		t.Fatal(err)
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	if response.Status != http.StatusOK {
		t.Fatalf("queue status %d: %s", response.Status, response.Body)
	}
	var queue struct {
		Updates []struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Status   string `json:"status"`
			Severity string `json:"severity"`
			Evidence []struct {
				Source string `json:"source"`
			} `json:"evidence"`
			Inventory []struct {
				Affected bool   `json:"affected"`
				Status   string `json:"applicability_status"`
			} `json:"inventory"`
		} `json:"updates"`
	}
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 2 {
		t.Fatalf("expected one release and one merged security update, got %d: %s", len(queue.Updates), response.Body)
	}
	securityID := ""
	for _, update := range queue.Updates {
		if update.Kind == "security" {
			securityID = update.ID
			if update.Severity != "high" || len(update.Evidence) != 2 {
				t.Fatalf("security evidence was not merged: %#v", update)
			}
			if len(update.Inventory) == 0 || !update.Inventory[0].Affected || update.Inventory[0].Status != "affected" {
				t.Fatalf("imported package was not affected: %#v", update.Inventory)
			}
		}
	}
	if securityID == "" {
		t.Fatal("security update missing")
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/updates/"+securityID, owner.Token, nil)
	if response.Status != http.StatusOK {
		t.Fatalf("detail status %d: %s", response.Status, response.Body)
	}
	var detail struct {
		Debian          []any `json:"debian"`
		Vulnerabilities []any `json:"vulnerabilities"`
	}
	decodeResponse(t, response, &detail)
	if len(detail.Debian) != 2 || len(detail.Vulnerabilities) != 1 {
		t.Fatalf("detail evidence missing: %s", response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+securityID+"/state", owner.Token, map[string]any{"status": "in_progress", "note": "Investigating"})
	if response.Status != http.StatusOK {
		t.Fatalf("decision status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+securityID+"/state", owner.Token, map[string]any{"status": "wont_do", "note": ""})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("Won't do without note status %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+securityID+"/analysis", owner.Token, map[string]any{})
	if response.Status != http.StatusCreated {
		t.Fatalf("analysis status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+securityID+"/analysis", owner.Token, map[string]any{})
	if response.Status != http.StatusOK {
		t.Fatalf("cached analysis status %d: %s", response.Status, response.Body)
	}
	var cached struct {
		Cached bool `json:"cached"`
	}
	decodeResponse(t, response, &cached)
	if !cached.Cached {
		t.Fatal("analysis was not cached by input hash")
	}

	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+securityID+"/state", owner.Token, map[string]any{"status": "wont_do", "note": "Accepted after review"})
	if response.Status != http.StatusOK {
		t.Fatalf("Won't do status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+securityID+"/state", owner.Token, map[string]any{"status": "to_check", "note": "Reopened"})
	if response.Status != http.StatusOK {
		t.Fatalf("reverse decision status %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/notifications", owner.Token, nil)
	if response.Status != http.StatusOK || strings.Contains(string(response.Body), "ntfy-secret") || strings.Contains(string(response.Body), "gotify-secret") {
		t.Fatalf("notification list status or redaction failure: %d %s", response.Status, response.Body)
	}
	if ntfyCalls.Load() < 2 || gotifyCalls.Load() < 2 {
		t.Fatalf("mock notifications were not sent: ntfy %d gotify %d", ntfyCalls.Load(), gotifyCalls.Load())
	}
	for _, channelType := range []string{"ntfy", "gotify"} {
		var channels struct {
			Channels []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"channels"`
		}
		decodeResponse(t, response, &channels)
		for _, channel := range channels.Channels {
			if channel.Type != channelType {
				continue
			}
			testResponse := environment.jsonRequest(t, http.MethodPost, "/api/v1/notifications/channels/"+channel.ID+"/test", owner.Token, map[string]any{})
			if testResponse.Status != http.StatusOK || !strings.Contains(string(testResponse.Body), "delivered") {
				t.Fatalf("channel test failed: %d %s", testResponse.Status, testResponse.Body)
			}
		}
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", other.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 0 {
		t.Fatalf("cross-user queue leaked updates: %s", response.Body)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/updates/"+securityID, other.Token, nil)
	if response.Status != http.StatusNotFound {
		t.Fatalf("cross-user detail status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+securityID+"/state", other.Token, map[string]any{"status": "done", "note": "unauthorized"})
	if response.Status != http.StatusNotFound {
		t.Fatalf("cross-user decision status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/hosts", other.Token, nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), `"hosts":[]`) {
		t.Fatalf("cross-user hosts leaked: %d %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/collections/hosts/records", other.Token, nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), `"items":[]`) {
		t.Fatalf("PocketBase owner rule failed: %d %s", response.Status, response.Body)
	}

	beforeImports, err := environment.server.App.FindRecordsByFilter("inventory_imports", "user = {:user}", "", 0, 0, dbx.Params{"user": owner.UserID})
	if err != nil {
		t.Fatal(err)
	}
	malformed, _ := os.ReadFile("../../tests/fixtures/inventory/malformed.json")
	response = environment.multipartRequest(t, "/api/v1/imports/preview", owner.Token, nil, "malformed.json", malformed)
	if response.Status != http.StatusBadRequest {
		t.Fatalf("malformed import status %d: %s", response.Status, response.Body)
	}
	oversized := append(fixture, make([]byte, 2<<20)...)
	response = environment.multipartRequest(t, "/api/v1/imports/preview", owner.Token, nil, "oversized.json", oversized)
	if response.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized import status %d: %s", response.Status, response.Body)
	}
	afterImports, err := environment.server.App.FindRecordsByFilter("inventory_imports", "user = {:user}", "", 0, 0, dbx.Params{"user": owner.UserID})
	if err != nil || len(afterImports) != len(beforeImports) {
		t.Fatalf("invalid imports caused writes: before %d after %d, %v", len(beforeImports), len(afterImports), err)
	}

	response = environment.request(t, http.MethodGet, "/api/v1/scripts/update-radar-inventory.sh", "", "", nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), "set -euo pipefail") {
		t.Fatalf("public script download without auth status %d: %s", response.Status, response.Body)
	}
	response = environment.request(t, http.MethodGet, "/api/v1/scripts/update-radar-inventory.sh", owner.Token, "", nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), "set -euo pipefail") {
		t.Fatalf("script download status %d: %s", response.Status, response.Body)
	}
	response = environment.request(t, http.MethodGet, "/updates/example", "", "", nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), "Update Radar test SPA") {
		t.Fatalf("SPA fallback status %d: %s", response.Status, response.Body)
	}
	if response.Header.Get("Content-Security-Policy") == "" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing: %#v", response.Header)
	}
}

func TestDiscoverProductsSearchesGitHubAndDebian(t *testing.T) {
	var githubFails atomic.Bool
	var debianFails atomic.Bool
	github := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if githubFails.Load() {
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(request.URL.Path, "/releases/latest") {
			fmt.Fprint(writer, `{"tag_name":"2.7.6","published_at":"2026-01-02T00:00:00Z"}`)
			return
		}
		fmt.Fprint(writer, `{"total_count":1,"items":[{"name":"caddy","full_name":"caddyserver/caddy","description":"Web server","homepage":"https://caddyserver.com","html_url":"https://github.com/caddyserver/caddy","owner":{"login":"caddyserver"}}]}`)
	}))
	defer github.Close()
	debian := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if debianFails.Load() {
			writer.WriteHeader(http.StatusInternalServerError)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		if strings.Contains(request.URL.Path, "/search/") {
			fmt.Fprint(writer, `{"query":"caddy","results":{"exact":{"name":"caddy"},"other":[]}}`)
			return
		}
		fmt.Fprint(writer, `{"package":"caddy","versions":[{"version":"2.7.6-1","suites":["bookworm"]},{"version":"2.7.5-1","suites":["bookworm"]}]}`)
	}))
	defer debian.Close()

	environment := newTestEnvironment(t, func(config *Config) {
		config.GitHubBaseURL = github.URL
		config.DebianSearchBaseURL = debian.URL
	})
	environment.server.GitHub.HTTP = &sources.RetryClient{MaxAttempts: 1}
	environment.server.Debian.HTTP = &sources.RetryClient{MaxAttempts: 1}
	auth := environment.registerAndLogin(t, "discover@example.com")

	type discoverPayload struct {
		GitHub struct {
			Results []struct {
				FullName      string `json:"full_name"`
				LatestVersion string `json:"latest_version"`
				ReleaseDate   string `json:"release_date"`
			} `json:"results"`
			Error string `json:"error"`
		} `json:"github"`
		Debian struct {
			Results []struct {
				Name     string `json:"name"`
				Versions []struct {
					Version string   `json:"version"`
					Suites  []string `json:"suites"`
				} `json:"versions"`
			} `json:"results"`
			Error string `json:"error"`
		} `json:"debian"`
		Total int `json:"total"`
	}

	response := environment.request(t, http.MethodGet, "/api/v1/products/discover?q=caddy", auth.Token, "", nil)
	if response.Status != http.StatusOK {
		t.Fatalf("discover status %d: %s", response.Status, response.Body)
	}
	var payload discoverPayload
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.GitHub.Results) != 1 || payload.GitHub.Results[0].FullName != "caddyserver/caddy" || payload.GitHub.Error != "" {
		t.Fatalf("unexpected github results: %s", response.Body)
	}
	if payload.GitHub.Results[0].LatestVersion != "2.7.6" || payload.GitHub.Results[0].ReleaseDate == "" {
		t.Fatalf("expected latest release version and date: %s", response.Body)
	}
	if len(payload.Debian.Results) != 1 || payload.Debian.Results[0].Name != "caddy" || payload.Debian.Error != "" {
		t.Fatalf("unexpected debian results: %s", response.Body)
	}
	if len(payload.Debian.Results[0].Versions) == 0 || payload.Debian.Results[0].Versions[0].Version != "2.7.6-1" {
		t.Fatalf("expected debian versions sorted descending: %s", response.Body)
	}
	if payload.Total != 2 {
		t.Fatalf("unexpected total: %s", response.Body)
	}

	githubFails.Store(true)
	response = environment.request(t, http.MethodGet, "/api/v1/products/discover?q=caddy", auth.Token, "", nil)
	if response.Status != http.StatusOK {
		t.Fatalf("partial discover status %d: %s", response.Status, response.Body)
	}
	payload = discoverPayload{}
	if err := json.Unmarshal(response.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.GitHub.Error == "" || len(payload.Debian.Results) != 1 {
		t.Fatalf("expected partial failure tolerance: %s", response.Body)
	}

	debianFails.Store(true)
	response = environment.request(t, http.MethodGet, "/api/v1/products/discover?q=caddy", auth.Token, "", nil)
	if response.Status != http.StatusBadGateway {
		t.Fatalf("both-down discover status %d, want 502: %s", response.Status, response.Body)
	}

	response = environment.request(t, http.MethodGet, "/api/v1/products/discover?q=", auth.Token, "", nil)
	if response.Status != http.StatusBadRequest {
		t.Fatalf("empty query status %d, want 400", response.Status)
	}
}

func TestCurrentVersionFiltersReleaseUpdates(t *testing.T) {
	github := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprint(writer, `[
			{"id":1,"tag_name":"v1.0.0","name":"1.0.0","published_at":"2026-01-01T00:00:00Z"},
			{"id":2,"tag_name":"v1.1.0","name":"1.1.0","published_at":"2026-01-02T00:00:00Z"},
			{"id":3,"tag_name":"v1.2.0","name":"1.2.0","published_at":"2026-01-03T00:00:00Z"}
		]`)
	}))
	defer github.Close()
	environment := newTestEnvironment(t, func(config *Config) { config.GitHubBaseURL = github.URL })
	owner := environment.registerAndLogin(t, "current@example.com")

	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name": "Headscale", "repository_owner": "headscale", "repository_name": "headscale",
		"ecosystem": "semver", "current_version": "1.1.0",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID           string `json:"id"`
		Subscription struct {
			CurrentVersion string `json:"current_version"`
		} `json:"subscription"`
	}
	decodeResponse(t, response, &created)
	if created.Subscription.CurrentVersion != "1.1.0" {
		t.Fatalf("expected current_version 1.1.0, got %q", created.Subscription.CurrentVersion)
	}

	if err := environment.server.ingestGitHub(context.Background(), created.ID); err != nil {
		t.Fatal(err)
	}

	var queue struct {
		Updates []struct {
			TargetVersion string `json:"target_version"`
			Kind          string `json:"kind"`
		} `json:"updates"`
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 1 || queue.Updates[0].TargetVersion != "v1.2.0" {
		t.Fatalf("expected only the v1.2.0 release above the current version, got %s", response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/products/"+created.ID+"/subscription", owner.Token, map[string]any{"current_version": ""})
	if response.Status != http.StatusOK {
		t.Fatalf("clear current version status %d: %s", response.Status, response.Body)
	}
	queue.Updates = nil
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 3 {
		t.Fatalf("expected all 3 releases after clearing the current version, got %s", response.Body)
	}

	response = environment.jsonRequest(t, http.MethodDelete, "/api/v1/products/"+created.ID+"/subscription", owner.Token, nil)
	if response.Status != http.StatusOK {
		t.Fatalf("unsubscribe status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/products/"+created.ID+"/subscription", owner.Token, map[string]any{"enabled": true})
	if response.Status != http.StatusOK {
		t.Fatalf("re-subscribe status %d: %s", response.Status, response.Body)
	}
	var resubscribed struct {
		Subscription struct {
			CurrentVersion string `json:"current_version"`
		} `json:"subscription"`
	}
	decodeResponse(t, response, &resubscribed)
	if resubscribed.Subscription.CurrentVersion != "v1.2.0" {
		t.Fatalf("expected default current_version v1.2.0, got %q", resubscribed.Subscription.CurrentVersion)
	}
	queue.Updates = nil
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 0 {
		t.Fatalf("expected no releases at the latest current version, got %s", response.Body)
	}
}

func TestBulkUpdateState(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "bulk@example.com")
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{"name": "Bulk Product", "ecosystem": "semver"})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeResponse(t, response, &created)

	createUpdate := func(dedupe, target string) string {
		t.Helper()
		update := core.NewRecord(mustCollection(environment.server.App, "updates"))
		update.Set("product", created.ID)
		update.Set("title", "Release "+target)
		update.Set("kind", "release")
		update.Set("severity", "unknown")
		update.Set("dedupe_key", dedupe)
		update.Set("target_version", target)
		update.Set("first_seen", mustDateTime(time.Now().UTC()))
		update.Set("last_seen", mustDateTime(time.Now().UTC()))
		update.Set("evidence", []any{})
		if err := environment.server.App.Save(update); err != nil {
			t.Fatal(err)
		}
		return update.Id
	}
	firstID := createUpdate("bulk-1", "1.0.0")
	secondID := createUpdate("bulk-2", "2.0.0")

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-state", owner.Token, map[string]any{
		"update_ids": []string{firstID, secondID, firstID}, "status": "in_progress",
	})
	if response.Status != http.StatusOK {
		t.Fatalf("bulk status %d: %s", response.Status, response.Body)
	}
	var bulk struct {
		Updated int `json:"updated"`
		Results []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"results"`
	}
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 2 || len(bulk.Results) != 2 {
		t.Fatalf("expected 2 deduped updates, got %s", response.Body)
	}

	var queue struct {
		Updates []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"updates"`
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 2 {
		t.Fatalf("expected 2 updates in queue, got %s", response.Body)
	}
	for _, update := range queue.Updates {
		if update.Status != "in_progress" {
			t.Fatalf("expected in_progress after bulk decision, got %s", response.Body)
		}
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-state", owner.Token, map[string]any{"update_ids": []string{firstID}, "status": "bogus"})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("invalid status %d, want 400: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-state", owner.Token, map[string]any{"update_ids": []string{}, "status": "done"})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("empty selection status %d, want 400: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-state", owner.Token, map[string]any{"update_ids": []string{"missing"}, "status": "done"})
	if response.Status != http.StatusOK {
		t.Fatalf("unknown id status %d: %s", response.Status, response.Body)
	}
	bulk = struct {
		Updated int `json:"updated"`
		Results []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"results"`
	}{}
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 0 || len(bulk.Results) != 1 || bulk.Results[0].Status != "error" {
		t.Fatalf("expected a per-item error for an unknown id, got %s", response.Body)
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-state", owner.Token, map[string]any{"update_ids": []string{firstID}, "status": "wont_do", "note": ""})
	bulk.Updated = 0
	bulk.Results = nil
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 0 || len(bulk.Results) != 1 || bulk.Results[0].Status != "error" {
		t.Fatalf("expected a per-item error for Won't do without a note, got %s", response.Body)
	}
}

func TestBumpVersionResolvesInferiorUpdates(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "bump@example.com")
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name": "Bump Product", "ecosystem": "semver", "current_version": "1.0.0",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID           string `json:"id"`
		Subscription struct {
			CurrentVersion string `json:"current_version"`
		} `json:"subscription"`
	}
	decodeResponse(t, response, &created)
	if created.Subscription.CurrentVersion != "1.0.0" {
		t.Fatalf("expected current_version 1.0.0, got %q", created.Subscription.CurrentVersion)
	}

	createUpdate := func(dedupe, target string) string {
		t.Helper()
		update := core.NewRecord(mustCollection(environment.server.App, "updates"))
		update.Set("product", created.ID)
		update.Set("title", "Release "+target)
		update.Set("kind", "release")
		update.Set("severity", "unknown")
		update.Set("dedupe_key", dedupe)
		update.Set("target_version", target)
		update.Set("first_seen", mustDateTime(time.Now().UTC()))
		update.Set("last_seen", mustDateTime(time.Now().UTC()))
		update.Set("evidence", []any{})
		if err := environment.server.App.Save(update); err != nil {
			t.Fatal(err)
		}
		return update.Id
	}
	v1 := createUpdate("bump-1", "1.0.0")
	v2 := createUpdate("bump-2", "2.0.0")
	v3 := createUpdate("bump-3", "3.0.0")

	// Bump to 2.0.0: v1 and v2 should be resolved, v3 stays open.
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/products/"+created.ID+"/bump", owner.Token, map[string]any{"version": "2.0.0"})
	if response.Status != http.StatusOK {
		t.Fatalf("bump status %d: %s", response.Status, response.Body)
	}
	var bumped struct {
		Subscription struct {
			CurrentVersion string `json:"current_version"`
		} `json:"subscription"`
	}
	decodeResponse(t, response, &bumped)
	if bumped.Subscription.CurrentVersion != "2.0.0" {
		t.Fatalf("expected current_version 2.0.0, got %+v", bumped.Subscription)
	}

	for _, tc := range []struct {
		id       string
		expected string
	}{{v1, "done"}, {v2, "done"}, {v3, "to_check"}} {
		state, err := environment.server.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": owner.UserID, "update": tc.id})
		if tc.expected == "to_check" {
			if err == nil && state.GetString("status") == "done" {
				t.Fatalf("update %s should not be done", tc.id)
			}
			continue
		}
		if err != nil {
			t.Fatalf("state for %s: %v", tc.id, err)
		}
		if state.GetString("status") != tc.expected {
			t.Fatalf("update %s status = %q, want %q", tc.id, state.GetString("status"), tc.expected)
		}
	}

	// Bumping to an invalid version must fail.
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/products/"+created.ID+"/bump", owner.Token, map[string]any{"version": ""})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("empty version status %d, want 400", response.Status)
	}
}

func TestBulkBump(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "bulkbump@example.com")

	createProduct := func(name string) string {
		t.Helper()
		response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
			"name": name, "ecosystem": "semver", "current_version": "1.0.0",
		})
		if response.Status != http.StatusCreated {
			t.Fatalf("create product status %d: %s", response.Status, response.Body)
		}
		var created struct {
			ID string `json:"id"`
		}
		decodeResponse(t, response, &created)
		return created.ID
	}
	firstProduct := createProduct("Bulk Bump Alpha")
	secondProduct := createProduct("Bulk Bump Beta")

	createUpdate := func(productID, dedupe, target string) string {
		t.Helper()
		update := core.NewRecord(mustCollection(environment.server.App, "updates"))
		update.Set("product", productID)
		update.Set("title", "Release "+target)
		update.Set("kind", "release")
		update.Set("severity", "unknown")
		update.Set("dedupe_key", dedupe)
		update.Set("target_version", target)
		update.Set("first_seen", mustDateTime(time.Now().UTC()))
		update.Set("last_seen", mustDateTime(time.Now().UTC()))
		update.Set("evidence", []any{})
		if err := environment.server.App.Save(update); err != nil {
			t.Fatal(err)
		}
		return update.Id
	}
	alphaV1 := createUpdate(firstProduct, "bb-alpha-1", "1.1.0")
	alphaV2 := createUpdate(firstProduct, "bb-alpha-2", "2.0.0")
	alphaV3 := createUpdate(firstProduct, "bb-alpha-3", "3.0.0")
	betaV1 := createUpdate(secondProduct, "bb-beta-1", "1.5.0")

	// Selecting two updates of the same product bumps to the highest selected
	// target version; selecting an update of another product bumps it too.
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{
		"update_ids": []string{alphaV1, alphaV2, alphaV1, betaV1},
	})
	if response.Status != http.StatusOK {
		t.Fatalf("bulk bump status %d: %s", response.Status, response.Body)
	}
	var bulk struct {
		Updated int `json:"updated"`
		Results []struct {
			ID          string `json:"id"`
			ProductID   string `json:"product_id"`
			ProductName string `json:"product_name"`
			Version     string `json:"version"`
			Status      string `json:"status"`
			Resolved    int    `json:"resolved"`
			Message     string `json:"message"`
		} `json:"results"`
	}
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 2 || len(bulk.Results) != 2 {
		t.Fatalf("expected 2 bumped products, got %s", response.Body)
	}
	if bulk.Results[0].ProductID != firstProduct || bulk.Results[0].Version != "2.0.0" || bulk.Results[0].Status != "ok" || bulk.Results[0].Resolved != 2 {
		t.Fatalf("unexpected alpha result: %s", response.Body)
	}
	if bulk.Results[1].ProductID != secondProduct || bulk.Results[1].Version != "1.5.0" || bulk.Results[1].Status != "ok" || bulk.Results[1].Resolved != 1 {
		t.Fatalf("unexpected beta result: %s", response.Body)
	}

	for _, tc := range []struct {
		id       string
		expected string
	}{{alphaV1, "done"}, {alphaV2, "done"}, {alphaV3, "to_check"}, {betaV1, "done"}} {
		state, err := environment.server.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": owner.UserID, "update": tc.id})
		if tc.expected == "to_check" {
			if err == nil && state.GetString("status") == "done" {
				t.Fatalf("update %s should not be done", tc.id)
			}
			continue
		}
		if err != nil {
			t.Fatalf("state for %s: %v", tc.id, err)
		}
		if state.GetString("status") != tc.expected {
			t.Fatalf("update %s status = %q, want %q", tc.id, state.GetString("status"), tc.expected)
		}
	}

	for productID, expected := range map[string]string{firstProduct: "2.0.0", secondProduct: "1.5.0"} {
		subscription, err := subscriptionFor(environment.server.App, owner.UserID, productID)
		if err != nil {
			t.Fatal(err)
		}
		if subscription.GetString("current_version") != expected {
			t.Fatalf("product %s current_version = %q, want %q", productID, subscription.GetString("current_version"), expected)
		}
	}

	// Unknown IDs are reported per item without failing the whole request.
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{"update_ids": []string{"missing"}})
	if response.Status != http.StatusOK {
		t.Fatalf("unknown id status %d: %s", response.Status, response.Body)
	}
	bulk.Updated = 0
	bulk.Results = nil
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 0 || len(bulk.Results) != 1 || bulk.Results[0].Status != "error" {
		t.Fatalf("expected a per-item error for an unknown id, got %s", response.Body)
	}

	// Empty and oversized selections are rejected.
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{"update_ids": []string{}})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("empty selection status %d, want 400: %s", response.Status, response.Body)
	}
	oversized := make([]string, 101)
	for index := range oversized {
		oversized[index] = fmt.Sprintf("update-%d", index)
	}
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{"update_ids": oversized})
	if response.Status != http.StatusBadRequest {
		t.Fatalf("oversized selection status %d, want 400: %s", response.Status, response.Body)
	}

	// Updates without a target version cannot be bumped.
	noTarget := createUpdate(firstProduct, "bb-alpha-notarget", "")
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{"update_ids": []string{noTarget}})
	if response.Status != http.StatusOK {
		t.Fatalf("no target status %d: %s", response.Status, response.Body)
	}
	bulk.Updated = 0
	bulk.Results = nil
	decodeResponse(t, response, &bulk)
	if bulk.Updated != 0 || len(bulk.Results) != 1 || bulk.Results[0].Status != "error" || bulk.Results[0].Message != "No target version to bump to." {
		t.Fatalf("expected a no-target-version error, got %s", response.Body)
	}

	// Won't do decisions survive a bump.
	response = environment.jsonRequest(t, http.MethodPatch, "/api/v1/updates/"+alphaV3+"/state", owner.Token, map[string]any{"status": "wont_do", "note": "Accepted risk"})
	if response.Status != http.StatusOK {
		t.Fatalf("wont_do status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/bulk-bump", owner.Token, map[string]any{"update_ids": []string{alphaV3}})
	if response.Status != http.StatusOK {
		t.Fatalf("bump over wont_do status %d: %s", response.Status, response.Body)
	}
	state, err := environment.server.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": owner.UserID, "update": alphaV3})
	if err != nil {
		t.Fatal(err)
	}
	if state.GetString("status") != "wont_do" {
		t.Fatalf("expected wont_do to survive bump, got %q", state.GetString("status"))
	}
}

func TestIgnoreTermsFiltersAndCleansFeed(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "ignore@example.com")
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name": "Ignore Product", "ecosystem": "semver",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeResponse(t, response, &created)

	createUpdate := func(dedupe, target, title string) string {
		t.Helper()
		update := core.NewRecord(mustCollection(environment.server.App, "updates"))
		update.Set("product", created.ID)
		update.Set("title", title)
		update.Set("kind", "release")
		update.Set("severity", "unknown")
		update.Set("dedupe_key", dedupe)
		update.Set("target_version", target)
		update.Set("first_seen", mustDateTime(time.Now().UTC()))
		update.Set("last_seen", mustDateTime(time.Now().UTC()))
		update.Set("evidence", []any{})
		if err := environment.server.App.Save(update); err != nil {
			t.Fatal(err)
		}
		if err := ensureState(environment.server.App, owner.UserID, update.Id); err != nil {
			t.Fatal(err)
		}
		return update.Id
	}
	stableID := createUpdate("ignore-1", "1.0.0", "Ignore Product 1.0.0 release")
	devID := createUpdate("ignore-2", "1.1.0-dev", "Ignore Product 1.1.0-dev release")
	rcID := createUpdate("ignore-3", "1.2.0-rc1", "Ignore Product 1.2.0-rc1 release")

	// Before setting ignore terms, all three are visible.
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	var queue struct {
		Updates []struct {
			ID string `json:"id"`
		} `json:"updates"`
	}
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 3 {
		t.Fatalf("expected 3 updates before ignore terms, got %d", len(queue.Updates))
	}

	// Set ignore terms: dev and rc releases should be filtered from the queue.
	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/products/"+created.ID+"/subscription", owner.Token, map[string]any{"ignore_terms": "dev, rc"})
	if response.Status != http.StatusOK {
		t.Fatalf("set ignore terms status %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 1 || queue.Updates[0].ID != stableID {
		t.Fatalf("expected only stable update after ignore terms, got %s", response.Body)
	}

	// The dev and rc states should have been pruned (only to_check states).
	for _, id := range []string{devID, rcID} {
		state, err := environment.server.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": owner.UserID, "update": id})
		if err == nil && state != nil {
			t.Fatalf("expected state for %s to be pruned", id)
		}
	}
	// The stable update state should still exist.
	state, err := environment.server.App.FindFirstRecordByFilter("update_states", "user = {:user} && update = {:update}", dbx.Params{"user": owner.UserID, "update": stableID})
	if err != nil || state == nil {
		t.Fatal("stable update state should still exist")
	}

	// Clearing ignore terms should not resurrect pruned states automatically,
	// but the queue filter should no longer hide matching updates.
	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/products/"+created.ID+"/subscription", owner.Token, map[string]any{"ignore_terms": ""})
	if response.Status != http.StatusOK {
		t.Fatalf("clear ignore terms status %d: %s", response.Status, response.Body)
	}
}

func TestDebianReleaseFiltersQueue(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "debian-release@example.com")
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name": "Debian Product", "ecosystem": "debian", "debian_source_package": "nginx",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeResponse(t, response, &created)

	createDebianUpdate := func(dedupe, target, release string) string {
		t.Helper()
		update := core.NewRecord(mustCollection(environment.server.App, "updates"))
		update.Set("product", created.ID)
		update.Set("title", "Debian Product "+target)
		update.Set("kind", "security")
		update.Set("severity", "high")
		update.Set("dedupe_key", dedupe)
		update.Set("target_version", target)
		update.Set("first_seen", mustDateTime(time.Now().UTC()))
		update.Set("last_seen", mustDateTime(time.Now().UTC()))
		update.Set("evidence", []map[string]any{
			{"kind": "debian", "source": "debian", "source_id": "CVE-2026-0001", "confidence": "high", "release": release, "fixed_version": target},
		})
		if err := environment.server.App.Save(update); err != nil {
			t.Fatal(err)
		}
		if err := ensureState(environment.server.App, owner.UserID, update.Id); err != nil {
			t.Fatal(err)
		}
		return update.Id
	}
	trixieID := createDebianUpdate("deb-1", "1.26.3-3+deb13u1", "trixie")
	forkyID := createDebianUpdate("deb-2", "1.28.3-1", "forky")
	sidID := createDebianUpdate("deb-3", "1.30.0-4", "sid")

	// Without a debian_release set, all three are visible.
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	var queue struct {
		Updates []struct {
			ID string `json:"id"`
		} `json:"updates"`
	}
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 3 {
		t.Fatalf("expected 3 updates without release filter, got %d", len(queue.Updates))
	}

	// Set debian_release to trixie: only the trixie finding should remain.
	response = environment.jsonRequest(t, http.MethodPut, "/api/v1/products/"+created.ID+"/subscription", owner.Token, map[string]any{"debian_release": "trixie"})
	if response.Status != http.StatusOK {
		t.Fatalf("set debian_release status %d: %s", response.Status, response.Body)
	}

	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", owner.Token, nil)
	decodeResponse(t, response, &queue)
	if len(queue.Updates) != 1 || queue.Updates[0].ID != trixieID {
		t.Fatalf("expected only trixie update, got %s", response.Body)
	}

	// forky and sid updates should still exist as records but be filtered from queue.
	for _, id := range []string{forkyID, sidID} {
		record, err := environment.server.App.FindRecordById("updates", id)
		if err != nil || record == nil {
			t.Fatalf("update record %s should still exist", id)
		}
	}
}
