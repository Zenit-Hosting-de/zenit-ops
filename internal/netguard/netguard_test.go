package netguard

import (
	"net/url"
	"testing"
)

func TestPrimitives(t *testing.T) {
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	RegisterSelfListenAddr("")
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	hosts := []struct {
		host               string
		norm               string
		metadata, loopback bool
	}{
		{"LOCALHOST.", "localhost", false, true},
		{"app.localhost", "app.localhost", false, true},
		{"[::1]", "::1", false, true},
		{"127.0.0.2", "127.0.0.2", false, true},
		{"0.0.0.0", "0.0.0.0", false, true},
		{"::ffff:127.0.0.1", "::ffff:127.0.0.1", false, true},
		{"169.254.169.254", "169.254.169.254", true, false},
		{"169.254.1.1", "169.254.1.1", true, false},
		{"[fe80::1]", "fe80::1", true, false},
		{"fd00:ec2::254", "fd00:ec2::254", true, false},
		{"100.100.100.200", "100.100.100.200", true, false},
		{"::ffff:169.254.169.254", "::ffff:169.254.169.254", true, false},
		{"Metadata.Google.Internal.", "metadata.google.internal", true, false},
		{"instance-data", "instance-data", true, false},
		{"example.com", "example.com", false, false},
		{"10.0.0.1", "10.0.0.1", false, false},
	}
	for _, tc := range hosts {
		if got := NormalizeHost(tc.host); got != tc.norm {
			t.Errorf("NormalizeHost(%q) = %q, want %q", tc.host, got, tc.norm)
		}
		if got := IsBlockedMetadataHost(tc.host); got != tc.metadata {
			t.Errorf("IsBlockedMetadataHost(%q) = %v, want %v", tc.host, got, tc.metadata)
		}
		if got := IsLoopbackOrUnspecified(tc.host); got != tc.loopback {
			t.Errorf("IsLoopbackOrUnspecified(%q) = %v, want %v", tc.host, got, tc.loopback)
		}
	}

	ports := map[string]string{"http://a": "80", "https://a": "443", "HTTPS://a:8443": "8443"}
	for raw, want := range ports {
		u, _ := url.Parse(raw)
		if got := EffectivePort(u); got != want {
			t.Errorf("EffectivePort(%q) = %q, want %q", raw, got, want)
		}
	}

	specs := map[string][2]string{
		":3333":                  {"", "3333"},
		"3333":                   {"", "3333"},
		"127.0.0.1:4310":         {"127.0.0.1", "4310"},
		"[::1]:4310":             {"::1", "4310"},
		"https://Host.example/x": {"host.example", "443"},
		"host":                   {"host", ""},
	}
	for spec, want := range specs {
		if h, p := ParseHostPortSpec(spec); h != want[0] || p != want[1] {
			t.Errorf("ParseHostPortSpec(%q) = %q,%q, want %q,%q", spec, h, p, want[0], want[1])
		}
	}

	if !IsSelfPort("3333") || IsSelfPort("4310") {
		t.Fatal("fallback self port must be 3333 only when nothing is registered")
	}
	// Go's dialer connects "127.0.0.1:03333" to port 3333.
	if !IsSelfHostPort("127.0.0.1", "03333") || !IsSelfPort("0004310", "http://127.0.0.1:4310") || !IsSelfHostPort("10.0.0.9", "07000", "10.0.0.9:7000") {
		t.Fatal("leading-zero ports must match the self port")
	}
	if !IsSelfPort("4310", "127.0.0.1:4310") || IsSelfPort("3333", "127.0.0.1:4310") {
		t.Fatal("extra spec must replace the 3333 fallback")
	}
	RegisterSelfListenAddr("192.168.1.5:4310")
	if !IsSelfHostPort("localhost", "4310") || !IsSelfHostPort("192.168.1.5", "4310") || IsSelfHostPort("192.168.1.6", "4310") {
		t.Fatal("registered listen address not matched correctly")
	}
	if !IsSelfHostPort("10.0.0.9", "7000", "10.0.0.9:7000") {
		t.Fatal("extra host:port must match exactly")
	}
}
