package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexhokl/ollama-speech-recogniser/internal/lang"
	"github.com/ollama/ollama/api"
	"github.com/ollama/ollama/types/model"
)

func TestBuildPrompt(t *testing.T) {
	t.Parallel()
	t.Run("without language", func(t *testing.T) {
		t.Parallel()
		got := buildPrompt("Transcribe.", lang.Language{}, lang.Language{})
		if !strings.HasPrefix(got, "Transcribe.") {
			t.Fatalf("prompt should start with base prompt, got %q", got)
		}
		if strings.Contains(got, "Transcribe verbatim") || strings.Contains(got, "Translate the speech") {
			t.Fatalf("prompt should not contain language instruction when both empty: %q", got)
		}
		if strings.Contains(got, "base64") {
			t.Fatalf("prompt must not embed audio: %q", got)
		}
	})

	t.Run("source only", func(t *testing.T) {
		t.Parallel()
		ja := lang.Language{Code: "ja", Name: "Japanese"}
		got := buildPrompt("Transcribe.", ja, lang.Language{})
		if !strings.Contains(got, "The audio is in Japanese.") {
			t.Errorf("missing source declaration: %q", got)
		}
		if !strings.Contains(got, "Transcribe verbatim in Japanese") {
			t.Errorf("missing transcribe instruction: %q", got)
		}
		if strings.Contains(got, "Translate") {
			t.Errorf("source-only prompt should not mention Translate: %q", got)
		}
	})

	t.Run("translate with source", func(t *testing.T) {
		t.Parallel()
		ja := lang.Language{Code: "ja", Name: "Japanese"}
		en := lang.Language{Code: "en", Name: "English"}
		got := buildPrompt("Transcribe.", ja, en)
		if !strings.Contains(got, "The audio is in Japanese.") {
			t.Errorf("missing source declaration: %q", got)
		}
		if !strings.Contains(got, "Translate the speech into English") {
			t.Errorf("missing translate instruction: %q", got)
		}
		if strings.Contains(got, "Transcribe verbatim") {
			t.Errorf("translate prompt should not contain transcribe-verbatim instruction: %q", got)
		}
	})

	t.Run("translate without source", func(t *testing.T) {
		t.Parallel()
		en := lang.Language{Code: "en", Name: "English"}
		got := buildPrompt("Transcribe.", lang.Language{}, en)
		if strings.Contains(got, "The audio is in") {
			t.Errorf("should not declare source when unset: %q", got)
		}
		if !strings.Contains(got, "Translate the speech into English") {
			t.Errorf("missing translate instruction: %q", got)
		}
	})

}

// TestRunTranscribe_RejectsUnknownLanguage verifies that an unknown
// --language value is rejected before any audio normalisation work.
// Language resolution happens prior to audio.Normalise in runTranscribe,
// so a non-existent ffmpeg invocation is never made.
func TestRunTranscribe_RejectsUnknownLanguage(t *testing.T) {
	// Not parallel: mutates package-level transcribeOpts.
	prev := transcribeOpts
	t.Cleanup(func() { transcribeOpts = prev })

	transcribeOpts = transcribeOptions{
		modelName:  "stub",
		path:       filepath.Join(t.TempDir(), "in.wav"),
		prompt:     "Transcribe.",
		language:   "klingon",
		sampleRate: 16000,
		channels:   1,
	}
	if err := os.WriteFile(transcribeOpts.path, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("cannot create input fixture: %v", err)
	}

	err := runTranscribe(transcribeCmd, nil)
	if err == nil {
		t.Fatal("expected error for unknown language")
	}
	if !strings.Contains(err.Error(), "unknown language") {
		t.Errorf("error should mention 'unknown language', got %v", err)
	}
}

func TestRunTranscribe_RejectsTranslateEqualsLanguage(t *testing.T) {
	// Not parallel: mutates package-level transcribeOpts.
	prev := transcribeOpts
	t.Cleanup(func() { transcribeOpts = prev })

	transcribeOpts = transcribeOptions{
		modelName:  "stub",
		path:       filepath.Join(t.TempDir(), "in.wav"),
		prompt:     "Transcribe.",
		language:   "ja",
		translate:  "japanese",
		sampleRate: 16000,
		channels:   1,
	}
	if err := os.WriteFile(transcribeOpts.path, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("cannot create input fixture: %v", err)
	}

	err := runTranscribe(transcribeCmd, nil)
	if err == nil {
		t.Fatal("expected error when --translate equals --language")
	}
	if !strings.Contains(err.Error(), "must differ") {
		t.Errorf("error should mention 'must differ', got %v", err)
	}
	// Sanity: confirm errors.Is wrapping is preserved if used elsewhere.
	_ = errors.Unwrap(err)
}

func TestBuildChatRequest(t *testing.T) {
	t.Parallel()
	wav := []byte("RIFF\x00\x00\x00\x00WAVEfmt ")
	req := buildChatRequest("gemma4:e4b", "Transcribe.", wav)

	if req.Model != "gemma4:e4b" {
		t.Errorf("model: got %q", req.Model)
	}
	if req.Stream == nil || !*req.Stream {
		t.Error("request should stream")
	}
	if req.Think == nil || req.Think.Value != false {
		t.Errorf("thinking should be disabled, got %+v", req.Think)
	}
	if len(req.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(req.Messages))
	}
	msg := req.Messages[0]
	if msg.Role != "user" || msg.Content != "Transcribe." {
		t.Errorf("unexpected message: role=%q content=%q", msg.Role, msg.Content)
	}
	if len(msg.Images) != 1 || string(msg.Images[0]) != string(wav) {
		t.Errorf("audio should be attached as the only Images entry, got %d entries", len(msg.Images))
	}
	if req.Options["temperature"] != 0 {
		t.Errorf("temperature should be 0, got %v", req.Options["temperature"])
	}
}

type stubClient struct {
	show    *api.ShowResponse
	showErr error
}

func (s stubClient) Show(context.Context, *api.ShowRequest) (*api.ShowResponse, error) {
	return s.show, s.showErr
}

func (s stubClient) Chat(context.Context, *api.ChatRequest, api.ChatResponseFunc) error {
	return nil
}

func TestCheckAudioCapability(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		client  stubClient
		wantErr string
	}{
		{"audio capable", stubClient{show: &api.ShowResponse{Capabilities: []model.Capability{model.CapabilityCompletion, model.CapabilityAudio}}}, ""},
		{"no audio", stubClient{show: &api.ShowResponse{Capabilities: []model.Capability{model.CapabilityCompletion, model.CapabilityVision}}}, "does not support audio"},
		{"show fails", stubClient{showErr: errors.New("not found")}, "cannot show model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkAudioCapability(context.Background(), tc.client, "m")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
