package audio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalise_InvalidArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		path string
		opts Options
	}{
		{"empty path", "", Options{SampleRate: 16000, Channels: 1, Format: "wav"}},
		{"zero sample rate", "in.wav", Options{SampleRate: 0, Channels: 1, Format: "wav"}},
		{"zero channels", "in.wav", Options{SampleRate: 16000, Channels: 0, Format: "wav"}},
		{"empty format", "in.wav", Options{SampleRate: 16000, Channels: 1, Format: ""}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := Normalise(context.Background(), tc.path, tc.opts); err == nil {
				t.Fatalf("expected error, got nil")
			}
		})
	}
}

func TestNormalise_MissingInputFile(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "does-not-exist.wav")
	_, _, err := Normalise(context.Background(), missing, Options{SampleRate: 16000, Channels: 1, Format: "wav"})
	if err == nil {
		t.Fatal("expected error for missing input file")
	}
	if !strings.Contains(err.Error(), "cannot stat") && !strings.Contains(err.Error(), "ffmpeg not found") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNormalise_Success(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; skipping integration-style success test")
	}

	prev := execCommand
	t.Cleanup(func() { execCommand = prev })
	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		// Replace the ffmpeg call with a stub that writes a byte to the last
		// argument (the output path) and exits successfully.
		outputPath := args[len(args)-1]
		script := "printf 'x' > " + outputPath
		return exec.CommandContext(ctx, "sh", "-c", script)
	}

	in := filepath.Join(t.TempDir(), "in.wav")
	if err := os.WriteFile(in, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("cannot create input fixture: %v", err)
	}

	path, cleanup, err := Normalise(context.Background(), in, Options{SampleRate: 16000, Channels: 1, Format: "wav"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(cleanup)

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read output: %v", err)
	}
	if string(b) != "x" {
		t.Fatalf("unexpected output contents: %q", string(b))
	}
}

func TestNormalise_FfmpegFailure(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; skipping failure test")
	}

	prev := execCommand
	t.Cleanup(func() { execCommand = prev })
	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo boom 1>&2; exit 3")
	}

	in := filepath.Join(t.TempDir(), "in.wav")
	if err := os.WriteFile(in, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("cannot create input fixture: %v", err)
	}

	_, _, err := Normalise(context.Background(), in, Options{SampleRate: 16000, Channels: 1, Format: "wav"})
	if err == nil {
		t.Fatal("expected ffmpeg failure error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected stderr in error, got %v", err)
	}
}

func TestNormalise_TrimArgs(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; skipping argv test")
	}

	cases := []struct {
		name          string
		start         time.Duration
		duration      time.Duration
		wantSS        string // expected value after -ss; empty means -ss must be absent
		wantT         string // expected value after -t; empty means -t must be absent
		ssBeforeInput bool
		tAfterInput   bool
	}{
		{name: "no trim"},
		{name: "start only", start: 30 * time.Second, wantSS: "30.000", ssBeforeInput: true},
		{name: "duration only", duration: 15 * time.Second, wantT: "15.000", tAfterInput: true},
		{
			name:          "start and duration",
			start:         time.Minute,
			duration:      30 * time.Second,
			wantSS:        "60.000",
			wantT:         "30.000",
			ssBeforeInput: true,
			tAfterInput:   true,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			prev := execCommand
			t.Cleanup(func() { execCommand = prev })

			var capturedArgs []string
			execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
				capturedArgs = append([]string(nil), args...)
				outputPath := args[len(args)-1]
				return exec.CommandContext(ctx, "sh", "-c", "printf 'x' > "+outputPath)
			}

			in := filepath.Join(t.TempDir(), "in.wav")
			if err := os.WriteFile(in, []byte("dummy"), 0o600); err != nil {
				t.Fatalf("cannot create input fixture: %v", err)
			}

			_, cleanup, err := Normalise(context.Background(), in, Options{
				SampleRate: 16000,
				Channels:   1,
				Format:     "wav",
				Start:      tc.start,
				Duration:   tc.duration,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			t.Cleanup(cleanup)

			ssIdx := indexOf(capturedArgs, "-ss")
			inputIdx := indexOf(capturedArgs, "-i")
			tIdx := indexOf(capturedArgs, "-t")

			if tc.wantSS == "" {
				if ssIdx != -1 {
					t.Errorf("expected no -ss flag, got args %v", capturedArgs)
				}
			} else {
				if ssIdx == -1 || ssIdx+1 >= len(capturedArgs) {
					t.Fatalf("expected -ss flag, got args %v", capturedArgs)
				}
				if got := capturedArgs[ssIdx+1]; got != tc.wantSS {
					t.Errorf("-ss value: got %s, want %s", got, tc.wantSS)
				}
				if tc.ssBeforeInput && ssIdx >= inputIdx {
					t.Errorf("-ss must precede -i, got args %v", capturedArgs)
				}
			}

			if tc.wantT == "" {
				if tIdx != -1 {
					t.Errorf("expected no -t flag, got args %v", capturedArgs)
				}
			} else {
				if tIdx == -1 || tIdx+1 >= len(capturedArgs) {
					t.Fatalf("expected -t flag, got args %v", capturedArgs)
				}
				if got := capturedArgs[tIdx+1]; got != tc.wantT {
					t.Errorf("-t value: got %s, want %s", got, tc.wantT)
				}
				if tc.tAfterInput && tIdx <= inputIdx {
					t.Errorf("-t must follow -i, got args %v", capturedArgs)
				}
			}
		})
	}
}

func TestNormalise_NegativeTrim(t *testing.T) {
	t.Parallel()
	in := filepath.Join(t.TempDir(), "in.wav")
	if err := os.WriteFile(in, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("cannot create input fixture: %v", err)
	}

	cases := []struct {
		name string
		opts Options
	}{
		{"negative start", Options{SampleRate: 16000, Channels: 1, Format: "wav", Start: -1 * time.Second}},
		{"negative duration", Options{SampleRate: 16000, Channels: 1, Format: "wav", Duration: -1 * time.Second}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := Normalise(context.Background(), in, tc.opts); err == nil {
				t.Fatal("expected error for negative trim value")
			}
		})
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}
