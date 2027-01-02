package app

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestLogErrorMirrorsToStandardLogger(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	var buffer bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buffer)
	defer log.SetOutput(previous)

	environment.server.logError("ai analysis failed", "update", "abc123", "provider", "mistral", "error", "Mistral returned HTTP 401")

	output := buffer.String()
	for _, expected := range []string{"ai analysis failed", "update=abc123", "provider=mistral", "error=Mistral returned HTTP 401"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("expected %q in the standard logger output, got %q", expected, output)
		}
	}
}

func TestLogErrorIgnoresOddKeysAndValues(t *testing.T) {
	environment := newTestEnvironment(t, nil)
	var buffer bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buffer)
	defer log.SetOutput(previous)

	environment.server.logError("request failed", "path", "/api/v1/queue", "dangling")

	output := buffer.String()
	if !strings.Contains(output, "request failed") || !strings.Contains(output, "path=/api/v1/queue") {
		t.Fatalf("expected the message and pair in the output, got %q", output)
	}
	if strings.Contains(output, "dangling") {
		t.Fatalf("expected the dangling key to be skipped, got %q", output)
	}
}
