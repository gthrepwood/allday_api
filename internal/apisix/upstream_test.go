package apisix

import "testing"

func TestParseUpstreamNode(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{input: "http://api.example.com:80", want: "api.example.com:80", ok: true},
		{input: "https://[::1]:443", want: "[::1]:443", ok: true},
		{input: "api.example.com:8080", want: "api.example.com:8080", ok: true},
		{input: "ftp://api.example.com:21"},
		{input: "http://api.example.com"},
		{input: "http://api.example.com:8080/path"},
		{input: "http://api.example.com:8080?query=1"},
		{input: "http://user:pass@api.example.com:8080"},
		{input: "http://api.example.com:0"},
		{input: "http://api.example.com:65536"},
		{input: "http://api.example.com:not-a-port"},
		{input: ""},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := parseUpstreamNode(test.input)
			if test.ok {
				if err != nil {
					t.Fatalf("parseUpstreamNode() error = %v", err)
				}
				if got != test.want {
					t.Fatalf("parseUpstreamNode() = %q, want %q", got, test.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("parseUpstreamNode() = %q, want error", got)
			}
		})
	}
}
