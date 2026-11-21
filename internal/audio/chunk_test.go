package audio

import (
	"context"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

func TestWindows(t *testing.T) {
	t.Parallel()
	s := time.Second
	cases := []struct {
		name                   string
		start, duration, total time.Duration
		chunk                  time.Duration
		want                   []Window
		wantErr                bool
	}{
		{"shorter than chunk", 0, 0, 20 * s, 30 * s, []Window{{0, 20 * s}}, false},
		{"exact multiple", 0, 0, 60 * s, 30 * s, []Window{{0, 30 * s}, {30 * s, 30 * s}}, false},
		{"remainder", 0, 0, 70 * s, 30 * s, []Window{{0, 30 * s}, {30 * s, 30 * s}, {60 * s, 10 * s}}, false},
		{"start and duration", 30 * s, 60 * s, 300 * s, 30 * s, []Window{{30 * s, 30 * s}, {60 * s, 30 * s}}, false},
		{"duration past end clamps", 50 * s, 60 * s, 70 * s, 30 * s, []Window{{50 * s, 20 * s}}, false},
		{"smaller chunk", 0, 0, 25 * s, 10 * s, []Window{{0, 10 * s}, {10 * s, 10 * s}, {20 * s, 5 * s}}, false},
		{"start beyond end", 80 * s, 0, 70 * s, 30 * s, nil, true},
		{"chunk too long", 0, 0, 70 * s, 31 * s, nil, true},
		{"zero chunk", 0, 0, 70 * s, 0, nil, true},
		{"zero total", 0, 0, 0, 30 * s, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Windows(tc.start, tc.duration, tc.total, tc.chunk, nil)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseProbeDuration(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"12.500000\n", 12500 * time.Millisecond, false},
		{"60", time.Minute, false},
		{"N/A\n", 0, true},
		{"", 0, true},
		{"0", 0, true},
		{"-1", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got, err := parseProbeDuration(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %s", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProbe(t *testing.T) {
	// Not parallel: mutates execCommand.
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	prev := execCommand
	t.Cleanup(func() { execCommand = prev })

	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo 42.25")
	}
	got, err := Probe(context.Background(), "in.wav")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := 42250 * time.Millisecond; got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo boom >&2; exit 1")
	}
	if _, err := Probe(context.Background(), "in.wav"); err == nil {
		t.Fatal("expected error when ffprobe fails")
	}

	if _, err := Probe(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty path")
	}
}
