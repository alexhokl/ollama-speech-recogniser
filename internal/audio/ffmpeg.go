// Package audio contains helpers for normalising arbitrary audio files
// into a canonical format suitable for speech-to-text models via ffmpeg.
package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// Options controls the parameters passed to ffmpeg when normalising audio.
type Options struct {
	// SampleRate is the target sample rate in Hz (e.g. 16000).
	SampleRate int
	// Channels is the target number of audio channels (1 for mono).
	Channels int
	// Format is the target container/codec, matching ffmpeg's -f flag
	// (e.g. "wav", "flac").
	Format string
	// Start, when > 0, seeks to this offset into the input before
	// transcoding (ffmpeg's -ss before -i).
	Start time.Duration
	// Duration, when > 0, limits the transcoded output to this length
	// (ffmpeg's -t after -i).
	Duration time.Duration
}

// ResolveTrim validates user-supplied start and duration values and returns
// them normalised for use in Options. It centralises trim semantics so the
// CLI layer remains thin.
func ResolveTrim(start, duration time.Duration) (time.Duration, time.Duration, error) {
	if start < 0 {
		return 0, 0, fmt.Errorf("audio: start offset must be non-negative, got %s", start)
	}
	if duration < 0 {
		return 0, 0, fmt.Errorf("audio: duration must be non-negative, got %s", duration)
	}
	return start, duration, nil
}

// formatSeconds renders a duration as fractional seconds with millisecond
// precision, which is what ffmpeg's -ss and -t flags expect.
func formatSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

// execCommand is overridable for testing.
var execCommand = exec.CommandContext

// Normalise transcodes the audio at inputPath using ffmpeg into a temporary
// file matching opts, returning the temp file path and a cleanup function.
// The caller is responsible for invoking cleanup when the file is no longer
// needed.
func Normalise(ctx context.Context, inputPath string, opts Options) (string, func(), error) {
	if inputPath == "" {
		return "", nil, errors.New("audio: input path is empty")
	}
	if opts.SampleRate <= 0 {
		return "", nil, fmt.Errorf("audio: invalid sample rate %d", opts.SampleRate)
	}
	if opts.Channels <= 0 {
		return "", nil, fmt.Errorf("audio: invalid channel count %d", opts.Channels)
	}
	if opts.Format == "" {
		return "", nil, errors.New("audio: output format is empty")
	}
	if opts.Start < 0 {
		return "", nil, fmt.Errorf("audio: start offset must be non-negative, got %s", opts.Start)
	}
	if opts.Duration < 0 {
		return "", nil, fmt.Errorf("audio: duration must be non-negative, got %s", opts.Duration)
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return "", nil, fmt.Errorf("audio: ffmpeg not found in PATH: %w", err)
	}

	if _, err := os.Stat(inputPath); err != nil {
		return "", nil, fmt.Errorf("audio: cannot stat input file: %w", err)
	}

	tmp, err := os.CreateTemp("", "osr-*."+opts.Format)
	if err != nil {
		return "", nil, fmt.Errorf("audio: cannot create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if closeErr := tmp.Close(); closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("audio: cannot close temp file: %w", closeErr)
	}

	args := []string{"-y"}
	if opts.Start > 0 {
		args = append(args, "-ss", formatSeconds(opts.Start))
	}
	args = append(args, "-i", inputPath)
	if opts.Duration > 0 {
		args = append(args, "-t", formatSeconds(opts.Duration))
	}
	args = append(args,
		"-vn",
		"-ac", strconv.Itoa(opts.Channels),
		"-ar", strconv.Itoa(opts.SampleRate),
		"-f", opts.Format,
		tmpPath,
	)

	cmd := execCommand(ctx, "ffmpeg", args...)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("audio: ffmpeg failed: %w: %s", err, stderr.String())
	}

	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	return tmpPath, cleanup, nil
}
