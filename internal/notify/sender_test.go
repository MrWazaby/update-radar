package notify

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendNtfyAndGotify(t *testing.T) {
	for _, channelType := range []string{"ntfy", "gotify"} {
		t.Run(channelType, func(t *testing.T) {
			var authorization, gotifyKey, body string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				authorization = request.Header.Get("Authorization")
				gotifyKey = request.Header.Get("X-Gotify-Key")
				content, _ := io.ReadAll(request.Body)
				body = string(content)
				writer.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			box, _ := NewSecretBox(base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
			ciphertext, _ := box.Encrypt("secret-token")
			sender := Sender{Box: box, Validator: DestinationValidator{AllowPrivate: true}, Client: server.Client()}
			delivery := sender.Send(context.Background(), Channel{ID: "channel", Type: channelType, ServerURL: server.URL, Destination: "updates", Enabled: true, SecretCiphertext: ciphertext}, Event{Type: "test", Title: "Test", Message: "Delivery check"})
			if delivery.Status != "delivered" || delivery.ResponseCode != 200 {
				t.Fatalf("unexpected delivery: %#v", delivery)
			}
			if channelType == "ntfy" && authorization != "Bearer secret-token" {
				t.Fatalf("unexpected Ntfy authorization %q", authorization)
			}
			if channelType == "gotify" && gotifyKey != "secret-token" {
				t.Fatalf("unexpected Gotify key %q", gotifyKey)
			}
			if body == "" {
				t.Fatal("empty notification body")
			}
		})
	}
}

func TestSendFailureDoesNotIncludeResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte("secret response body"))
	}))
	defer server.Close()
	box, _ := NewSecretBox(base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ciphertext, _ := box.Encrypt("secret-token")
	sender := Sender{Box: box, Validator: DestinationValidator{AllowPrivate: true}, Client: server.Client()}
	delivery := sender.Send(context.Background(), Channel{Type: "ntfy", ServerURL: server.URL, Destination: "updates", Enabled: true, SecretCiphertext: ciphertext}, Event{Title: "Test", Message: "Check"})
	if delivery.Status != "failed" || delivery.ResponseCode != 500 {
		t.Fatalf("unexpected delivery: %#v", delivery)
	}
	if containsText(delivery.Error, "secret response body") {
		t.Fatalf("response body leaked: %q", delivery.Error)
	}
}

func containsText(value, substring string) bool {
	for index := 0; index+len(substring) <= len(value); index++ {
		if value[index:index+len(substring)] == substring {
			return true
		}
	}
	return false
}
