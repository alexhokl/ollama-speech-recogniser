package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ollama/ollama/api"
)

// requireFFmpeg skips the test when ffmpeg or ffprobe is not on PATH.
func requireFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed", bin)
		}
	}
}

// writeSineWAV writes a mono sine tone of the given length into t.TempDir()
// and returns its path.
func writeSineWAV(t *testing.T, length time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "in.wav")
	// #nosec G204 -- fixed binary, arguments built by the test
	out, err := exec.Command("ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+formatSecs(length),
		"-ac", "1", "-ar", "16000", path).CombinedOutput()
	if err != nil {
		t.Fatalf("cannot create WAV fixture: %v: %s", err, out)
	}
	return path
}

func formatSecs(d time.Duration) string {
	return strings.TrimSuffix(d.String(), "s")
}

// captureOutput redirects os.Stdout and os.Stderr to files in t.TempDir()
// while fn runs and returns what was written to each.
func captureOutput(t *testing.T, fn func()) (stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	outFile, err := os.Create(filepath.Join(dir, "stdout")) // #nosec G304 -- test temp dir
	if err != nil {
		t.Fatalf("cannot create stdout file: %v", err)
	}
	errFile, err := os.Create(filepath.Join(dir, "stderr")) // #nosec G304 -- test temp dir
	if err != nil {
		t.Fatalf("cannot create stderr file: %v", err)
	}
	prevOut, prevErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outFile, errFile
	func() {
		defer func() { os.Stdout, os.Stderr = prevOut, prevErr }()
		fn()
	}()
	_ = outFile.Close()
	_ = errFile.Close()

	o, err := os.ReadFile(outFile.Name())
	if err != nil {
		t.Fatalf("cannot read stdout: %v", err)
	}
	e, err := os.ReadFile(errFile.Name())
	if err != nil {
		t.Fatalf("cannot read stderr: %v", err)
	}
	return string(o), string(e)
}

// fakeOllama is an httptest server standing in for the Ollama API.
type fakeOllama struct {
	capabilities []string
	chatStatus   int
	chunks       []string

	mu       sync.Mutex
	requests []api.ChatRequest
}

func (f *fakeOllama) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": f.capabilities})
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		var req api.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("cannot decode chat request: %v", err)
		}
		f.mu.Lock()
		f.requests = append(f.requests, req)
		f.mu.Unlock()

		if f.chatStatus != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(f.chatStatus)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "model exploded"})
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		enc := json.NewEncoder(w)
		for i, c := range f.chunks {
			_ = enc.Encode(api.ChatResponse{
				Model:   req.Model,
				Message: api.Message{Role: "assistant", Content: c},
				Done:    i == len(f.chunks)-1,
			})
		}
	})
	return mux
}

// startFakeOllama starts the fake server and points the default
// newOllamaClient at it via OLLAMA_HOST.
func startFakeOllama(t *testing.T, f *fakeOllama) {
	t.Helper()
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_HOST", srv.URL)
}

// setTranscribeOpts replaces transcribeOpts for the test and restores it
// afterwards. Normalised clips go to a temp dir under t.TempDir().
func setTranscribeOpts(t *testing.T, opts transcribeOptions) {
	t.Helper()
	prev := transcribeOpts
	t.Cleanup(func() { transcribeOpts = prev })
	t.Setenv("TMPDIR", t.TempDir())
	transcribeOpts = opts
}

func defaultOpts(path string) transcribeOptions {
	return transcribeOptions{
		modelName:    "stub",
		path:         path,
		prompt:       "Transcribe.",
		sampleRate:   16000,
		channels:     1,
		chunk:        30 * time.Second,
		silenceNoise: -30,
		silenceMin:   300 * time.Millisecond,
	}
}

func TestRunTranscribe_Success(t *testing.T) {
	// Not parallel: mutates transcribeOpts, os.Stdout and environment.
	requireFFmpeg(t)
	in := writeSineWAV(t, 2*time.Second)

	cases := []struct {
		name       string
		mutate     func(*transcribeOptions)
		wantClips  int
		wantStdout string
		wantStderr []string
	}{
		{
			name:       "single clip",
			mutate:     func(*transcribeOptions) {},
			wantClips:  1,
			wantStdout: "hello world\n",
		},
		{
			name: "two clips verbose keep temp without silence detection",
			mutate: func(o *transcribeOptions) {
				o.chunk = time.Second
				o.silenceMin = 0
				o.verbose = true
				o.keepTemp = true
				o.language = "ja"
				o.translate = "en"
			},
			wantClips:  2,
			wantStdout: "hello world\nhello world\n",
			wantStderr: []string{"clip 1/2: 0s-1s", "clip 2/2: 1s-2s", "keeping normalised audio at "},
		},
		{
			name: "trimmed",
			mutate: func(o *transcribeOptions) {
				o.start = 500 * time.Millisecond
				o.duration = time.Second
				o.verbose = true
			},
			wantClips:  1,
			wantStdout: "hello world\n",
			wantStderr: []string{"clip 1/1: 500ms-1.5s"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeOllama{capabilities: []string{"completion", "audio"}, chunks: []string{"hello", " world"}}
			startFakeOllama(t, fake)
			opts := defaultOpts(in)
			tc.mutate(&opts)
			setTranscribeOpts(t, opts)

			var err error
			stdout, stderr := captureOutput(t, func() { err = runTranscribe(transcribeCmd, nil) })
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if stdout != tc.wantStdout {
				t.Errorf("stdout: got %q, want %q", stdout, tc.wantStdout)
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr should contain %q, got %q", want, stderr)
				}
			}
			if len(fake.requests) != tc.wantClips {
				t.Fatalf("expected %d chat requests, got %d", tc.wantClips, len(fake.requests))
			}
			for _, req := range fake.requests {
				if req.Model != "stub" {
					t.Errorf("model: got %q", req.Model)
				}
				if len(req.Messages) != 1 || len(req.Messages[0].Images) != 1 {
					t.Fatalf("expected one message with one audio attachment, got %+v", req.Messages)
				}
				wav := req.Messages[0].Images[0]
				if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
					t.Errorf("attachment should be a WAV file, got header %q", wav[:min(12, len(wav))])
				}
				if opts.translate != "" && !strings.Contains(req.Messages[0].Content, "Translate the speech into English") {
					t.Errorf("prompt should ask for translation, got %q", req.Messages[0].Content)
				}
			}
		})
	}
}

func TestRunTranscribe_Errors(t *testing.T) {
	// Not parallel: mutates transcribeOpts, newOllamaClient and environment.
	requireFFmpeg(t)
	in := writeSineWAV(t, 2*time.Second)

	cases := []struct {
		name         string
		mutate       func(*transcribeOptions)
		capabilities []string
		chatStatus   int
		clientErr    error
		wantErr      string
	}{
		{name: "negative start", mutate: func(o *transcribeOptions) { o.start = -time.Second }, wantErr: "start offset must be non-negative"},
		{name: "unknown translate", mutate: func(o *transcribeOptions) { o.translate = "klingon" }, wantErr: "--translate"},
		{name: "missing input", mutate: func(o *transcribeOptions) { o.path = filepath.Join(t.TempDir(), "missing.wav") }, wantErr: "ffprobe"},
		{name: "start beyond end", mutate: func(o *transcribeOptions) { o.start = 10 * time.Second }, wantErr: "beyond the end"},
		{name: "chunk too long", mutate: func(o *transcribeOptions) { o.chunk = time.Minute }, wantErr: "chunk length"},
		{name: "client creation fails", clientErr: errors.New("no host"), wantErr: "cannot create Ollama client"},
		{name: "model without audio", capabilities: []string{"completion"}, wantErr: "does not support audio"},
		{name: "invalid sample rate", mutate: func(o *transcribeOptions) { o.sampleRate = 0 }, wantErr: "clip 1/1 (0s-2s): audio: invalid sample rate"},
		{name: "chat fails", chatStatus: http.StatusInternalServerError, wantErr: "ollama chat failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := tc.capabilities
			if caps == nil {
				caps = []string{"completion", "audio"}
			}
			fake := &fakeOllama{capabilities: caps, chatStatus: tc.chatStatus, chunks: []string{"x"}}
			startFakeOllama(t, fake)
			if tc.clientErr != nil {
				prev := newOllamaClient
				t.Cleanup(func() { newOllamaClient = prev })
				newOllamaClient = func() (ollamaClient, error) { return nil, tc.clientErr }
			}
			opts := defaultOpts(in)
			if tc.mutate != nil {
				tc.mutate(&opts)
			}
			setTranscribeOpts(t, opts)

			var err error
			captureOutput(t, func() { err = runTranscribe(transcribeCmd, nil) })
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestRunTranscribe_UsesCommandContext(t *testing.T) {
	// Not parallel: mutates transcribeOpts and environment.
	requireFFmpeg(t)
	in := writeSineWAV(t, time.Second)
	startFakeOllama(t, &fakeOllama{capabilities: []string{"audio"}, chunks: []string{"x"}})
	setTranscribeOpts(t, defaultOpts(in))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prevCtx := transcribeCmd.Context()
	transcribeCmd.SetContext(ctx)
	t.Cleanup(func() { transcribeCmd.SetContext(prevCtx) })

	var err error
	captureOutput(t, func() { err = runTranscribe(transcribeCmd, nil) })
	if err == nil {
		t.Fatal("expected error from cancelled command context")
	}
}

func TestFmtOffset(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   time.Duration
		want string
	}{
		{0, "0s"},
		{1234 * time.Millisecond, "1.2s"},
		{1250 * time.Millisecond, "1.3s"},
		{90 * time.Second, "1m30s"},
	}
	for _, tc := range cases {
		if got := fmtOffset(tc.in); got != tc.want {
			t.Errorf("fmtOffset(%s): got %q, want %q", tc.in, got, tc.want)
		}
	}
}
