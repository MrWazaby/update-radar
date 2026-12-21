package notify

import (
	"regexp"
	"strings"
)

var (
	bearerPattern          = regexp.MustCompile(`(?i)(bearer\s+)[a-z0-9._~+/-]+`)
	tokenPattern           = regexp.MustCompile(`(?i)(token|secret|password|authorization|api[_-]?key)([=: ]+)[^\s,;&]+`)
	credentialedURLPattern = regexp.MustCompile(`(?i)\bhttps?://[^\s/:@]+:[^\s@]+@[^\s]+`)
)

func Redact(value string) string {
	value = bearerPattern.ReplaceAllString(value, `${1}[redacted]`)
	value = tokenPattern.ReplaceAllString(value, `${1}${2}[redacted]`)
	value = credentialedURLPattern.ReplaceAllString(value, `[redacted credentialed URL]`)
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		if strings.Contains(strings.ToLower(line), "response body") {
			lines[index] = "response body: [redacted]"
		}
	}
	return strings.Join(lines, "\n")
}

func SafeError(message string) string {
	const maximum = 500
	message = Redact(strings.TrimSpace(message))
	if len(message) > maximum {
		return message[:maximum] + "…"
	}
	return message
}
