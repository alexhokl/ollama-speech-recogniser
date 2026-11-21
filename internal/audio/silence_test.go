package audio

import (
	"context"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func secs(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }

func TestParseSilences(t *testing.T) {
	t.Parallel()
	log := `Input #0, wav, from 'in.wav':
[Parsed_silencedetect_0 @ 0x1] silence_start: -0.002
[Parsed_silencedetect_0 @ 0x1] silence_end: 1.5 | silence_duration: 1.502
size=N/A time=00:00:10.00 bitrate=N/A speed= 500x
[Parsed_silencedetect_0 @ 0x1] silence_start: 4.25
[Parsed_silencedetect_0 @ 0x1] silence_end: 5 | silence_duration: 0.75
[Parsed_silencedetect_0 @ 0x1] silence_end: 6 | silence_duration: 1
[Parsed_silencedetect_0 @ 0x1] silence_start: 9.5
`
	got := parseSilences(log, 10*time.Second)
	want := []Silence{
		{Start: 0, End: secs(1.5)},
		{Start: secs(4.25), End: secs(5)},
		{Start: secs(9.5), End: 10 * time.Second}, // still open at end
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if got := parseSilences("no silences here", 10*time.Second); got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestCutPoint(t *testing.T) {
	t.Parallel()
	s := time.Second
	cases := []struct {
		name     string
		start    time.Duration
		silences []Silence
		want     time.Duration
	}{
		{"no silences cuts at limit", 0, nil, 30 * s},
		{"longest pause wins over later short one", 0, []Silence{
			{secs(19.4), secs(21.9)}, // 2.5 s
			{secs(29.6), secs(30.0)}, // 0.4 s, mid-sentence
		}, secs(20.65)},
		{"pause in first half ignored", 0, []Silence{{secs(5), secs(10)}}, 30 * s},
		{"tie goes to later pause", 0, []Silence{{secs(16), secs(17)}, {secs(24), secs(25)}}, secs(24.5)},
		{"pause straddling limit clamps to limit", 0, []Silence{{secs(29), secs(33)}}, 30 * s},
		{"offsets relative to clip start", 60 * s, []Silence{
			{secs(20), secs(25)}, // before clip
			{secs(80), secs(82)},
			{secs(95), secs(99)}, // after limit
		}, 81 * s},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := cutPoint(tc.start, MaxChunk, tc.silences); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestWindows_WithSilences(t *testing.T) {
	t.Parallel()
	silences := []Silence{{secs(20), secs(22)}, {secs(45), secs(46)}}
	got, err := Windows(0, 0, 70*time.Second, MaxChunk, silences)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []Window{
		{Start: 0, Duration: 21 * time.Second},
		{Start: 21 * time.Second, Duration: secs(24.5)},
		{Start: secs(45.5), Duration: secs(24.5)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDetectSilences(t *testing.T) {
	// Not parallel: mutates execCommand.
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	prev := execCommand
	t.Cleanup(func() { execCommand = prev })

	var gotArgs []string
	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		gotArgs = args
		return exec.CommandContext(ctx, "sh", "-c",
			"echo 'silence_start: 2' >&2; echo 'silence_end: 3 | silence_duration: 1' >&2")
	}
	got, err := DetectSilences(context.Background(), "in.wav", 60*time.Second,
		SilenceOptions{NoiseDB: -30, MinDuration: 300 * time.Millisecond})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []Silence{{2 * time.Second, 3 * time.Second}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"-t 60.000", "silencedetect=noise=-30dB:d=0.300", "-f null -"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "-ss") {
		t.Errorf("args must not seek, got %q", joined)
	}

	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", "echo boom >&2; exit 1")
	}
	if _, err := DetectSilences(context.Background(), "in.wav", 0,
		SilenceOptions{NoiseDB: -30, MinDuration: time.Second}); err == nil {
		t.Fatal("expected error when ffmpeg fails")
	}
}

func TestDetectSilences_InvalidArgs(t *testing.T) {
	t.Parallel()
	ok := SilenceOptions{NoiseDB: -30, MinDuration: time.Second}
	cases := []struct {
		name string
		path string
		opts SilenceOptions
	}{
		{"empty path", "", ok},
		{"zero duration", "in.wav", SilenceOptions{NoiseDB: -30}},
		{"non-negative noise", "in.wav", SilenceOptions{NoiseDB: 0, MinDuration: time.Second}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := DetectSilences(context.Background(), tc.path, 0, tc.opts); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
