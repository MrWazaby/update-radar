package app

import (
	"testing"
	"time"
)

func TestImportPreviewTokenBindingAndExpiry(t *testing.T) {
	server := &Server{Config: Config{EncryptionKey: "test-encryption-key"}}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	token := server.issueImportPreviewToken("user-a", "hash-a", now)
	if !server.validImportPreviewToken(token, "user-a", "hash-a", now.Add(time.Minute)) {
		t.Fatal("valid preview token was rejected")
	}
	if server.validImportPreviewToken(token, "user-b", "hash-a", now.Add(time.Minute)) {
		t.Fatal("preview token was accepted for another user")
	}
	if server.validImportPreviewToken(token, "user-a", "hash-b", now.Add(time.Minute)) {
		t.Fatal("preview token was accepted for another file")
	}
	if server.validImportPreviewToken(token+"x", "user-a", "hash-a", now.Add(time.Minute)) {
		t.Fatal("tampered preview token was accepted")
	}
	if server.validImportPreviewToken(token, "user-a", "hash-a", now.Add(importPreviewTokenTTL)) {
		t.Fatal("expired preview token was accepted")
	}
}
