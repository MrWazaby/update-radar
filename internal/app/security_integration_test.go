package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/security"
)

type reviewedImport struct {
	ContentHash  string `json:"content_hash"`
	PreviewToken string `json:"preview_token"`
}

func reviewImport(t *testing.T, environment *testEnvironment, token, filename string, content []byte) reviewedImport {
	t.Helper()
	response := environment.multipartRequest(t, "/api/v1/imports/preview", token, nil, filename, content)
	if response.Status != http.StatusOK {
		t.Fatalf("preview status %d: %s", response.Status, response.Body)
	}
	var preview reviewedImport
	decodeResponse(t, response, &preview)
	if preview.ContentHash == "" || preview.PreviewToken == "" {
		t.Fatalf("incomplete preview: %#v", preview)
	}
	return preview
}

func TestCustomProductIsolation(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "owner@example.com")
	other := environment.registerAndLogin(t, "other@example.com")
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/products", owner.Token, map[string]any{
		"name": "Private product", "vendor": "Owner", "package_names": []string{"private-package"}, "ecosystem": "semver",
	})
	if response.Status != http.StatusCreated {
		t.Fatalf("create custom product status %d: %s", response.Status, response.Body)
	}
	var created struct {
		ID string `json:"id"`
	}
	decodeResponse(t, response, &created)
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/products", other.Token, nil)
	if strings.Contains(string(response.Body), "Private product") || strings.Contains(string(response.Body), created.ID) {
		t.Fatalf("custom product leaked to another user: %s", response.Body)
	}
	for _, request := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPatch, "/api/v1/products/" + created.ID, map[string]any{"name": "Stolen", "ecosystem": "semver"}},
		{http.MethodDelete, "/api/v1/products/" + created.ID, nil},
		{http.MethodPut, "/api/v1/products/" + created.ID + "/subscription", map[string]any{"enabled": true}},
	} {
		response = environment.jsonRequest(t, request.method, request.path, other.Token, request.body)
		if response.Status != http.StatusNotFound {
			t.Fatalf("%s %s status %d, want 404: %s", request.method, request.path, response.Status, response.Body)
		}
	}
}

func TestImportPreviewBindingAndSnapshotReplacementOwnership(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	owner := environment.registerAndLogin(t, "owner@example.com")
	other := environment.registerAndLogin(t, "other@example.com")
	fixture, err := os.ReadFile("../../tests/fixtures/inventory/valid.json")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(fixture)
	response := environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": hex.EncodeToString(hash[:]), "target": "new", "product_ids": "[]",
	}, "valid.json", fixture)
	if response.Status != http.StatusBadRequest {
		t.Fatalf("confirm without preview status %d, want 400: %s", response.Status, response.Body)
	}
	if count, err := environment.server.App.CountRecords("hosts"); err != nil || count != 0 {
		t.Fatalf("confirm without preview wrote hosts: %d, %v", count, err)
	}

	first := reviewImport(t, environment, owner.Token, "valid.json", fixture)
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": first.ContentHash, "preview_token": first.PreviewToken, "target": "new", "product_ids": "[]", "display_name": "owner-host",
	}, "valid.json", fixture)
	if response.Status != http.StatusCreated {
		t.Fatalf("initial import status %d: %s", response.Status, response.Body)
	}
	var imported struct {
		Host struct {
			ID string `json:"id"`
		} `json:"host"`
	}
	decodeResponse(t, response, &imported)

	var report map[string]any
	if err := json.Unmarshal(fixture, &report); err != nil {
		t.Fatal(err)
	}
	report["report_id"] = "replacement-report"
	report["generated_at"] = "2026-01-03T03:04:05Z"
	packages := report["packages"].([]any)
	packages[0].(map[string]any)["version"] = "3.0.14-1"
	replacement, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	ownerReview := reviewImport(t, environment, owner.Token, "replacement.json", replacement)
	otherReview := reviewImport(t, environment, other.Token, "replacement.json", replacement)
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", other.Token, map[string]string{
		"confirmed": "true", "preview_hash": otherReview.ContentHash, "preview_token": otherReview.PreviewToken, "target": "replace", "host_id": imported.Host.ID, "product_ids": "[]",
	}, "replacement.json", replacement)
	if response.Status != http.StatusNotFound {
		t.Fatalf("replace another user's host status %d, want 404: %s", response.Status, response.Body)
	}
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": otherReview.ContentHash, "preview_token": otherReview.PreviewToken, "target": "replace", "host_id": imported.Host.ID, "product_ids": "[]",
	}, "replacement.json", replacement)
	if response.Status != http.StatusBadRequest {
		t.Fatalf("another user's preview token status %d, want 400: %s", response.Status, response.Body)
	}
	response = environment.multipartRequest(t, "/api/v1/imports/confirm", owner.Token, map[string]string{
		"confirmed": "true", "preview_hash": ownerReview.ContentHash, "preview_token": ownerReview.PreviewToken, "target": "replace", "host_id": imported.Host.ID, "product_ids": "[]", "display_name": "owner-host",
	}, "replacement.json", replacement)
	if response.Status != http.StatusOK {
		t.Fatalf("owned replacement status %d: %s", response.Status, response.Body)
	}
	hosts, err := environment.server.App.FindRecordsByFilter("hosts", "user = {:user}", "", 0, 0, dbx.Params{"user": owner.UserID})
	if err != nil || len(hosts) != 1 || hosts[0].Id != imported.Host.ID {
		t.Fatalf("replacement changed host identity: %#v, %v", hosts, err)
	}
	packageRecord, err := environment.server.App.FindFirstRecordByFilter("host_packages", "host = {:host} && package_name = 'openssl'", dbx.Params{"host": imported.Host.ID})
	if err != nil || packageRecord.GetString("installed_version") != "3.0.14-1" {
		t.Fatalf("replacement packages were not updated: %v, %v", packageRecord, err)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/hosts", other.Token, nil)
	if strings.Contains(string(response.Body), imported.Host.ID) || strings.Contains(string(response.Body), "owner-host") {
		t.Fatalf("host snapshot leaked to another user: %s", response.Body)
	}
}

func cookieRequest(t *testing.T, environment *testEnvironment, method, path, token string, csrf bool, body []byte) testResponse {
	t.Helper()
	request, err := http.NewRequest(method, environment.http.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	if csrf {
		request.Header.Set("X-Update-Radar", "1")
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := environment.http.Client().Do(request)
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

func TestRememberedSession(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	auth := environment.registerAndLogin(t, "remember@example.com")

	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/auth/session", auth.Token, map[string]any{"remember": false})
	if response.Status != http.StatusOK {
		t.Fatalf("session status %d: %s", response.Status, response.Body)
	}
	var payload struct {
		Token string `json:"token"`
	}
	decodeResponse(t, response, &payload)
	if payload.Token != "" {
		t.Fatal("ordinary session returned a long-lived token")
	}
	cookies := (&http.Response{Header: response.Header}).Cookies()
	var session *http.Cookie
	for _, cookie := range cookies {
		if cookie.Name == sessionCookie {
			session = cookie
		}
	}
	if session == nil || session.MaxAge != 0 || !session.Expires.IsZero() {
		t.Fatal("ordinary session cookie is persistent or missing")
	}

	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/auth/session", auth.Token, map[string]any{"remember": true})
	if response.Status != http.StatusOK {
		t.Fatalf("remembered session status %d: %s", response.Status, response.Body)
	}
	decodeResponse(t, response, &payload)
	if payload.Token == "" || payload.Token == auth.Token {
		t.Fatal("remembered session did not return a new token")
	}
	cookies = (&http.Response{Header: response.Header}).Cookies()
	session = nil
	for _, cookie := range cookies {
		if cookie.Name == sessionCookie {
			session = cookie
		}
	}
	if session == nil || session.Value != payload.Token || session.MaxAge != int((30*24*time.Hour).Seconds()) {
		t.Fatal("remembered session cookie is missing, has the wrong token, or has the wrong lifetime")
	}
	claims, err := security.ParseUnverifiedJWT(payload.Token)
	if err != nil {
		t.Fatal(err)
	}
	expiration, ok := claims["exp"].(float64)
	if !ok {
		t.Fatalf("remembered token has no expiration: %#v", claims)
	}
	remaining := time.Until(time.Unix(int64(expiration), 0))
	if remaining < 29*24*time.Hour || remaining > 30*24*time.Hour {
		t.Fatalf("remembered token expires in %s, want about 30 days", remaining)
	}
	if claims[core.TokenClaimRefreshable] != false {
		t.Fatalf("remembered token should be static: %#v", claims)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", payload.Token, nil)
	if response.Status != http.StatusOK {
		t.Fatalf("remembered token was not accepted, status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodPost, "/api/v1/auth/logout", payload.Token, map[string]any{})
	if response.Status != http.StatusOK {
		t.Fatalf("remembered logout status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/queue", payload.Token, nil)
	if response.Status != http.StatusUnauthorized {
		t.Fatalf("revoked remembered token status %d, want 401", response.Status)
	}
}

func TestCookieCSRFAndRateLimits(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	auth := environment.registerAndLogin(t, "cookie@example.com")
	response := cookieRequest(t, environment, http.MethodGet, "/api/v1/scripts/update-radar-inventory.sh", auth.Token, false, nil)
	if response.Status != http.StatusOK || !strings.Contains(string(response.Body), "set -euo pipefail") {
		t.Fatalf("cookie script download status %d: %s", response.Status, response.Body)
	}
	response = cookieRequest(t, environment, http.MethodPost, "/api/v1/auth/logout", auth.Token, false, []byte(`{}`))
	if response.Status != http.StatusForbidden {
		t.Fatalf("cookie write without CSRF header status %d, want 403", response.Status)
	}
	response = cookieRequest(t, environment, http.MethodPost, "/api/v1/auth/logout", auth.Token, true, []byte(`{}`))
	if response.Status != http.StatusOK {
		t.Fatalf("cookie write with CSRF header status %d: %s", response.Status, response.Body)
	}
	response = cookieRequest(t, environment, http.MethodGet, "/api/v1/queue", auth.Token, false, nil)
	if response.Status != http.StatusUnauthorized {
		t.Fatalf("revoked cookie status %d, want 401", response.Status)
	}

	limited := newTestEnvironment(t, nil)
	user := limited.registerAndLogin(t, "limited@example.com")
	throttled := false
	for index := 0; index < 12; index++ {
		response = limited.jsonRequest(t, http.MethodPost, "/api/collections/users/auth-with-password", "", map[string]any{"identity": "missing@example.com", "password": "wrong-password-123"})
		throttled = throttled || response.Status == http.StatusTooManyRequests
	}
	if !throttled {
		t.Fatal("sign-in rate limit did not return 429")
	}
	throttled = false
	for index := 0; index < 14; index++ {
		response = limited.multipartRequest(t, "/api/v1/imports/preview", user.Token, nil, "invalid.json", []byte(`{}`))
		throttled = throttled || response.Status == http.StatusTooManyRequests
	}
	if !throttled {
		t.Fatal("import rate limit did not return 429")
	}
	if count, err := limited.server.App.CountRecords("inventory_imports"); err != nil || count != 0 {
		t.Fatalf("invalid rate-limited imports wrote history: %d, %v", count, err)
	}
}

func TestMistralUnavailablePreservesDeterministicState(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	auth := environment.registerAndLogin(t, "analysis@example.com")
	product := core.NewRecord(mustCollection(environment.server.App, "products"))
	product.Set("name", "Analysis Test Product")
	product.Set("slug", "analysis-test-product")
	product.Set("enabled", true)
	product.Set("ecosystem", "semver")
	if err := environment.server.App.Save(product); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureSubscription(environment.server.App, auth.UserID, product.Id); err != nil {
		t.Fatal(err)
	}
	update := core.NewRecord(mustCollection(environment.server.App, "updates"))
	update.Set("product", product.Id)
	update.Set("title", "Deterministic security update")
	update.Set("kind", "security")
	update.Set("severity", "high")
	update.Set("dedupe_key", "mistral-unavailable-test")
	update.Set("first_seen", mustDateTime(time.Now().UTC()))
	update.Set("last_seen", mustDateTime(time.Now().UTC()))
	update.Set("evidence", []any{})
	if err := environment.server.App.Save(update); err != nil {
		t.Fatal(err)
	}
	if err := ensureState(environment.server.App, auth.UserID, update.Id); err != nil {
		t.Fatal(err)
	}
	response := environment.jsonRequest(t, http.MethodPost, "/api/v1/updates/"+update.Id+"/analysis", auth.Token, map[string]any{})
	if response.Status != http.StatusServiceUnavailable || !strings.Contains(string(response.Body), "analysis_unavailable") {
		t.Fatalf("unavailable analysis status %d: %s", response.Status, response.Body)
	}
	response = environment.jsonRequest(t, http.MethodGet, "/api/v1/updates/"+update.Id, auth.Token, nil)
	var detail struct {
		Update struct {
			Severity string `json:"severity"`
			Status   string `json:"status"`
		} `json:"update"`
		Assessment any `json:"assessment"`
	}
	decodeResponse(t, response, &detail)
	if detail.Update.Severity != "high" || detail.Update.Status != "to_check" || detail.Assessment != nil {
		t.Fatalf("unavailable analysis changed deterministic state: %#v", detail)
	}
	if count, err := environment.server.App.CountRecords("ai_assessments"); err != nil || count != 0 {
		t.Fatalf("unavailable analysis stored assessments: %d, %v", count, err)
	}
}

func TestDebianSchemaDriftRetainsLastKnownGood(t *testing.T) {
	var payload atomic.Value
	payload.Store(`{"openssl":{"CVE-2026-0001":{"description":"Known good finding","releases":{"bookworm":{"status":"resolved","urgency":"high","fixed_version":"3.0.16-1","repositories":{"bookworm":"3.0.13-1"}}}}}}`)
	debian := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Last-Modified", "Fri, 02 Jan 2026 03:04:05 GMT")
		fmt.Fprint(writer, payload.Load().(string))
	}))
	defer debian.Close()
	environment := newTestEnvironment(t, func(config *Config) { config.DebianBaseURL = debian.URL })
	product := core.NewRecord(mustCollection(environment.server.App, "products"))
	product.Set("name", "OpenSSL")
	product.Set("slug", "openssl-drift-test")
	product.Set("enabled", true)
	product.Set("ecosystem", "debian")
	product.Set("debian_source_package", "openssl")
	if err := environment.server.App.Save(product); err != nil {
		t.Fatal(err)
	}
	if err := environment.server.ingestDebian(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	environment.server.recordSchedulerResult("debian", nil)
	before, err := environment.server.App.FindFirstRecordByFilter("debian_findings", "finding_id = 'CVE-2026-0001'")
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, err := environment.server.App.FindFirstRecordByFilter("source_states", "source = 'debian' && product_scope = ''")
	if err != nil {
		t.Fatal(err)
	}
	payload.Store(`{"openssl":[]}`)
	if err := environment.server.ingestDebian(context.Background(), ""); err == nil {
		t.Fatal("expected Debian schema drift error")
	} else {
		environment.server.recordSchedulerResult("debian", err)
	}
	after, err := environment.server.App.FindFirstRecordByFilter("debian_findings", "finding_id = 'CVE-2026-0001'")
	if err != nil {
		t.Fatal(err)
	}
	if after.GetString("payload_hash") != before.GetString("payload_hash") || after.GetString("fixed_version") != "3.0.16-1" {
		t.Fatal("schema drift changed last known good finding")
	}
	stateAfter, err := environment.server.App.FindFirstRecordByFilter("source_states", "source = 'debian' && product_scope = ''")
	if err != nil {
		t.Fatal(err)
	}
	if stateAfter.GetString("health") != "failed" || stateAfter.GetDateTime("last_success").Time().Equal(stateBefore.GetDateTime("last_success").Time()) == false {
		t.Fatalf("source failure did not preserve last success: before %v, after %v", stateBefore.GetDateTime("last_success"), stateAfter.GetDateTime("last_success"))
	}
	if count, err := environment.server.App.CountRecords("updates"); err != nil || count != 1 {
		t.Fatalf("schema drift changed update count: %d, %v", count, err)
	}
}
