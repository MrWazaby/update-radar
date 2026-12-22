package notify

import (
	"context"
	"net"
	"testing"
)

type fakeResolver struct {
	addresses []net.IPAddr
}

func (f fakeResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return f.addresses, nil
}

func TestDestinationValidator(t *testing.T) {
	tests := []struct {
		name         string
		url          string
		ip           string
		allowPrivate bool
		wantError    bool
	}{
		{"public", "https://example.com/hook", "93.184.216.34", false, false},
		{"loopback", "http://127.0.0.1/hook", "127.0.0.1", false, true},
		{"private", "http://10.0.0.8/hook", "10.0.0.8", false, true},
		{"metadata", "http://169.254.169.254/latest", "169.254.169.254", false, true},
		{"metadata with private allowed", "http://169.254.169.254/latest", "169.254.169.254", true, true},
		{"explicit private", "http://10.0.0.8/hook", "10.0.0.8", true, false},
		{"credentials", "https://user:pass@example.com/hook", "93.184.216.34", false, true},
		{"scheme", "file:///etc/passwd", "93.184.216.34", false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			validator := DestinationValidator{Resolver: fakeResolver{addresses: []net.IPAddr{{IP: net.ParseIP(test.ip)}}}, AllowPrivate: test.allowPrivate}
			_, err := validator.Validate(test.url)
			if (err != nil) != test.wantError {
				t.Fatalf("Validate() error = %v, wantError %v", err, test.wantError)
			}
		})
	}
}
