package lang

import (
	"sort"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		input    string
		wantCode string
		wantName string
		wantErr  bool
	}{
		{"empty", "", "", "", false},
		{"whitespace", "   ", "", "", false},
		{"by code lowercase", "ja", "ja", "Japanese", false},
		{"by code uppercase", "JA", "ja", "Japanese", false},
		{"by name lowercase", "japanese", "ja", "Japanese", false},
		{"by name title case", "Japanese", "ja", "Japanese", false},
		{"by name uppercase", "JAPANESE", "ja", "Japanese", false},
		{"alias jp", "jp", "ja", "Japanese", false},
		{"alias chinese", "chinese", "zh", "Chinese", false},
		{"alias mandarin", "Mandarin", "zh", "Chinese", false},
		{"alias castilian", "castilian", "es", "Spanish", false},
		{"unknown", "klingon", "", "", true},
		{"unknown short", "xx", "", "", true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Resolve(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if !strings.Contains(err.Error(), "unknown language") {
					t.Errorf("error should mention 'unknown language', got %v", err)
				}
				if !strings.Contains(err.Error(), "languages") {
					t.Errorf("error should mention the 'languages' subcommand, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Code != tc.wantCode {
				t.Errorf("code: got %q, want %q", got.Code, tc.wantCode)
			}
			if got.Name != tc.wantName {
				t.Errorf("name: got %q, want %q", got.Name, tc.wantName)
			}
		})
	}
}

func TestSupported(t *testing.T) {
	t.Parallel()
	got := Supported()
	if len(got) != 20 {
		t.Fatalf("expected 20 supported languages, got %d", len(got))
	}
	if !sort.SliceIsSorted(got, func(i, j int) bool { return got[i].Code < got[j].Code }) {
		t.Errorf("Supported() should be sorted by Code")
	}
	seen := make(map[string]struct{}, len(got))
	for _, l := range got {
		if _, dup := seen[l.Code]; dup {
			t.Errorf("duplicate code %q in Supported()", l.Code)
		}
		seen[l.Code] = struct{}{}
		if l.Code == "" || l.Name == "" {
			t.Errorf("empty field in entry %+v", l)
		}
	}
}
