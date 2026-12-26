package handlers

import "testing"

func TestNormalizeRegistrationMode(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "omitted defaults to personal", raw: "", want: "personal"},
		{name: "whitespace defaults to personal", raw: "   ", want: "personal"},
		{name: "personal accepted", raw: "personal", want: "personal"},
		{name: "institutional accepted", raw: "institutional", want: "institutional"},
		{name: "case insensitive", raw: "INSTITUTIONAL", want: "institutional"},
		{name: "unsupported rejected", raw: "business", wantErr: true},
		{name: "malicious rejected", raw: "personal;drop table documents", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeRegistrationMode(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tt.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
}
