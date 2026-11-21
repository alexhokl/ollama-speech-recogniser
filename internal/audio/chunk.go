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

// Windows splits the span [start, start+duration) of an input of length
// total into consecutive windows no longer than chunk. A zero duration means
// "to the end of the input". It returns an error when start is beyond the
// end of the input.
func Windows(start, duration, total, chunk time.Duration) ([]Window, error) {
	if chunk <= 0 || chunk > MaxChunk {
		return nil, fmt.Errorf("audio: chunk length must be in (0, %s], got %s", MaxChunk, chunk)
	}
	if total <= 0 {
		return nil, fmt.Errorf("audio: input has no measurable duration")
	}
	if start >= total {
		return nil, fmt.Errorf("audio: start offset %s is beyond the end of the audio (%s)", start, total)
	}
	end := total
	if duration > 0 && start+duration < total {
		end = start + duration
	}

	var windows []Window
	for s := start; s < end; s += chunk {
		windows = append(windows, Window{Start: s, Duration: min(chunk, end-s)})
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
