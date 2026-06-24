package main

import "testing"

func TestParseFileMode(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		want      int32
		expectErr bool
	}{
		{name: "default", in: "0400", want: 0400},
		{name: "group_read", in: "0440", want: 0440},
		{name: "max", in: "0777", want: 0777},
		{name: "invalid_chars", in: "08", expectErr: true},
		{name: "out_of_range", in: "01000", expectErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseFileMode(tt.in)
			if tt.expectErr {
				if err == nil {
					t.Fatalf("expected error for %q", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tt.in, err)
			}
			if got != tt.want {
				t.Fatalf("parseFileMode(%q) = %o, want %o", tt.in, got, tt.want)
			}
		})
	}
}
