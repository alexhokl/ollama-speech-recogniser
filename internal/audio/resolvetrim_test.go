package audio

import (
	"testing"
	"time"
)

func TestResolveTrim(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		start        time.Duration
		duration     time.Duration
		wantStart    time.Duration
		wantDuration time.Duration
		wantErr      bool
	}{
		{"both zero", 0, 0, 0, 0, false},
		{"start only", 30 * time.Second, 0, 30 * time.Second, 0, false},
		{"duration only", 0, time.Minute, 0, time.Minute, false},
		{"start and duration", 30 * time.Second, time.Minute, 30 * time.Second, time.Minute, false},
		{"negative start", -1 * time.Second, 0, 0, 0, true},
		{"negative duration", 0, -1 * time.Second, 0, 0, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotStart, gotDuration, err := ResolveTrim(tc.start, tc.duration)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotStart != tc.wantStart {
				t.Errorf("start: got %s, want %s", gotStart, tc.wantStart)
			}
			if gotDuration != tc.wantDuration {
				t.Errorf("duration: got %s, want %s", gotDuration, tc.wantDuration)
			}
		})
	}
}
