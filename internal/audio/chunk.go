package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// MaxChunk is the longest clip an audio-capable Ollama model accepts in one
// request. gemma4 (and Ollama's generic audio prompter) cap clips at 30 s;
// the chat endpoint does not split longer audio, so callers must.
const MaxChunk = 30 * time.Second

// Window is a span of the input audio, passed to Normalise as Start/Duration.
type Window struct {
	Start    time.Duration
	Duration time.Duration
}

// End validates start against the input length total and returns where
// the span [start, start+duration) ends. A zero duration means "to the end
// of the input"; a span running past the input is clamped to it.
func End(start, duration, total time.Duration) (time.Duration, error) {
	if total <= 0 {
		return 0, fmt.Errorf("audio: input has no measurable duration")
	}
	if start >= total {
		return 0, fmt.Errorf("audio: start offset %s is beyond the end of the audio (%s)", start, total)
	}
	if duration > 0 && start+duration < total {
		return start + duration, nil
	}
	return total, nil
}

// Windows splits the span [start, start+duration) of an input of length
// total into consecutive windows no longer than chunk (see End for the span
// rules). When silences is non-empty, each window ends in a pause where one
// is available (see cutPoint), so speech is not cut mid-sentence; otherwise
// windows are exactly chunk long.
func Windows(start, duration, total, chunk time.Duration, silences []Silence) ([]Window, error) {
	if chunk <= 0 || chunk > MaxChunk {
		return nil, fmt.Errorf("audio: chunk length must be in (0, %s], got %s", MaxChunk, chunk)
	}
	end, err := End(start, duration, total)
	if err != nil {
		return nil, err
	}

	var windows []Window
	for s := start; s < end; {
		next := end
		if end-s > chunk {
			next = cutPoint(s, chunk, silences)
		}
		windows = append(windows, Window{Start: s, Duration: next - s})
		s = next
	}
	return windows, nil
}

// Probe returns the duration of the audio at inputPath using ffprobe, which
// ships with ffmpeg.
func Probe(ctx context.Context, inputPath string) (time.Duration, error) {
	if inputPath == "" {
		return 0, errors.New("audio: input path is empty")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return 0, fmt.Errorf("audio: ffprobe not found in PATH: %w", err)
	}

	cmd := execCommand(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		inputPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("audio: ffprobe failed: %w: %s", err, stderr.String())
	}
	return parseProbeDuration(stdout.String())
}

// parseProbeDuration parses ffprobe's fractional-seconds duration output.
func parseProbeDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	secs, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(secs) || math.IsInf(secs, 0) || secs <= 0 {
		return 0, fmt.Errorf("audio: cannot parse ffprobe duration %q", s)
	}
	return time.Duration(secs * float64(time.Second)), nil
}
