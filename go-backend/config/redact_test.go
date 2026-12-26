package config

import "testing"

func TestRedactURL(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "userinfo redacted", in: "postgres://user:pass@host:5432/db?sslmode=require", want: "***@***host:5432/db?***REDACTED***"},
		{name: "alchemy key redacted", in: "https://eth-sepolia.g.alchemy.com/v2/abc123SECRET", want: "https://eth-sepolia.g.alchemy.com/v2/***REDACTED***"},
		{name: "infura key redacted", in: "https://sepolia.infura.io/v3/mykey", want: "https://sepolia.infura.io/v3/***REDACTED***"},
		{name: "plain host unchanged", in: "https://ethereum-sepolia-rpc.publicnode.com", want: "https://ethereum-sepolia-rpc.publicnode.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redactURL(tt.in)
			if got != tt.want {
				t.Fatalf("redactURL(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
