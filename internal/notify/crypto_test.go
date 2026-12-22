package notify

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSecretBoxRoundTripAndTamperDetection(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	box, err := NewSecretBox(key)
	if err != nil {
		t.Fatal(err)
	}
	first, err := box.Encrypt("write-only-token")
	if err != nil {
		t.Fatal(err)
	}
	second, err := box.Encrypt("write-only-token")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("encryption nonce was reused")
	}
	plaintext, err := box.Decrypt(first)
	if err != nil || plaintext != "write-only-token" {
		t.Fatalf("Decrypt() = %q, %v", plaintext, err)
	}
	if _, err := box.Decrypt(first[:len(first)-4] + "AAAA"); err == nil {
		t.Fatal("expected tamper detection")
	}
}

func TestRedact(t *testing.T) {
	value := "Authorization: Bearer abc.def.ghi token=secret https://user:pass@example.com/path response body: private"
	redacted := Redact(value)
	for _, forbidden := range []string{"abc.def.ghi", "token=secret", "user:pass", "private"} {
		if strings.Contains(redacted, forbidden) {
			t.Fatalf("Redact() left %q in %q", forbidden, redacted)
		}
	}
}

func TestRedactCredentialedURLInsideLongerLog(t *testing.T) {
	value := "receiver failed\nhttps://user:pass@example.com/private/path\nretry scheduled"
	redacted := Redact(value)
	for _, forbidden := range []string{"user", "pass", "example.com", "private/path"} {
		if strings.Contains(redacted, forbidden) {
			t.Fatalf("Redact() left %q in %q", forbidden, redacted)
		}
	}
	for _, expected := range []string{"receiver failed", "[redacted credentialed URL]", "retry scheduled"} {
		if !strings.Contains(redacted, expected) {
			t.Fatalf("Redact() removed context %q from %q", expected, redacted)
		}
	}
}
