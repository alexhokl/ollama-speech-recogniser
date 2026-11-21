package audio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// Silence is a pause in the input audio, in offsets from the start of the
// input.
type Silence struct {
	Start time.Duration
	End   time.Duration
}

// SilenceOptions controls ffmpeg's silencedetect filter.
type SilenceOptions struct {
	// NoiseDB is the level, in dB, below which audio counts as silence
	// (e.g. -30).
	NoiseDB float64
	// MinDuration is the shortest pause that counts as silence.
	MinDuration time.Duration
}

var (
	silenceStartRE = regexp.MustCompile(`silence_start: (-?[0-9.]+)`)
	silenceEndRE   = regexp.MustCompile(`silence_end: (-?[0-9.]+)`)
)

// DetectSilences runs ffmpeg's silencedetect filter over the input from its
// beginning up to end and returns the pauses found, in order.
func DetectSilences(ctx context.Context, inputPath string, end time.Duration, opts SilenceOptions) ([]Silence, error) {
	if inputPath == "" {
		return nil, errors.New("audio: input path is empty")
	}
	if opts.MinDuration <= 0 {
		return nil, fmt.Errorf("audio: silence duration must be positive, got %s", opts.MinDuration)
	}
	if opts.NoiseDB >= 0 {
		return nil, fmt.Errorf("audio: silence noise level must be negative dB, got %g", opts.NoiseDB)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, fmt.Errorf("audio: ffmpeg not found in PATH: %w", err)
	}

	// No -ss: seeking would shift the reported timestamps. Reading from the
	// beginning keeps them as offsets into the input.
	args := []string{"-hide_banner", "-nostats", "-i", inputPath}
	if end > 0 {
		args = append(args, "-t", formatSeconds(end))
	}
	filter := fmt.Sprintf("silencedetect=noise=%sdB:d=%s",
		strconv.FormatFloat(opts.NoiseDB, 'f', -1, 64), formatSeconds(opts.MinDuration))
	args = append(args, "-vn", "-af", filter, "-f", "null", "-")

	cmd := execCommand(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("audio: ffmpeg silencedetect failed: %w: %s", err, stderr.String())
	}
	return parseSilences(stderr.String(), end), nil
}

// parseSilences extracts silence_start/silence_end pairs from ffmpeg's
// silencedetect log. A silence still open at the end of the log ends at end.
func parseSilences(log string, end time.Duration) []Silence {
	var silences []Silence
	var open *time.Duration
	for _, line := range bytes.Split([]byte(log), []byte("\n")) {
		if m := silenceStartRE.FindSubmatch(line); m != nil {
			if d, ok := parseSeconds(string(m[1])); ok {
				d = max(d, 0)
				open = &d
			}
			continue
		}
		if m := silenceEndRE.FindSubmatch(line); m != nil && open != nil {
			if d, ok := parseSeconds(string(m[1])); ok && d > *open {
				silences = append(silences, Silence{Start: *open, End: d})
			}
			open = nil
		}
	}
	if open != nil && end > *open {
		silences = append(silences, Silence{Start: *open, End: end})
	}
	return silences
}

func parseSeconds(s string) (time.Duration, bool) {
	secs, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}

// cutPoint returns where to end a clip that starts at s, given that it may
// not be longer than chunk. It picks the longest pause whose cut point falls
// in the second half of the clip, so clips stay at least chunk/2 long, and
// cuts in the middle of it (clamped to the clip limit). Ties go to the later
// pause. Without a suitable pause it cuts at the limit.
func cutPoint(s, chunk time.Duration, silences []Silence) time.Duration {
	limit := s + chunk
	floor := s + chunk/2
	cut := limit
	var best time.Duration
	for _, sil := range silences {
		if sil.Start >= limit {
			break
		}
		mid := min(sil.Start+(sil.End-sil.Start)/2, limit)
		if mid <= floor {
			continue
		}
		// Only the part of the pause inside the clip counts.
		length := min(sil.End, limit) - max(sil.Start, s)
		if length >= best {
			best = length
			cut = mid
		}
	}
	return cut
}
