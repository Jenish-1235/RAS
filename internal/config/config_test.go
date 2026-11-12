package config

import "testing"

func TestATokenTravelsOnlyOverHTTPSOrToThisMachine(t *testing.T) {
	for address, safe := range map[string]bool{
		"https://ras.example.com":     true,
		"http://127.0.0.1:7300":       true,
		"http://localhost:7300":       true,
		"http://[::1]:7300":           true,
		"http://ras.example.com":      false,
		"http://10.0.0.5:7300":        false,
		"ftp://ras.example.com":       false,
		"ras.example.com":             false,
		"http://127.0.0.1.example.io": false,
	} {
		if err := Secure(address); (err == nil) != safe {
			t.Errorf("Secure(%q) = %v, want safe %v", address, err, safe)
		}
	}
}
