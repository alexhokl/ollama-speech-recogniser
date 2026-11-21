package cmd

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/alexhokl/helper/cli"
	"github.com/alexhokl/ollama-speech-recogniser/internal/audio"
	"github.com/alexhokl/ollama-speech-recogniser/internal/lang"
	"github.com/ollama/ollama/api"
	"github.com/ollama/ollama/types/model"
	"github.com/spf13/cobra"
)

// audioFormat is the container sent to Ollama. The server detects audio in
// Message.Images by its RIFF/WAVE magic bytes.
const audioFormat = "wav"

type transcribeOptions struct {
	modelName  string
	path       string
	prompt     string
	language   string
	translate  string
	sampleRate int
	channels   int
	keepTemp   bool
	start      time.Duration
	duration   time.Duration
	chunk      time.Duration
	// silenceNoise and silenceMin configure pause detection; a zero
	// silenceMin disables it and clips are cut every chunk.
	silenceNoise float64
	silenceMin   time.Duration
	verbose      bool
}

var transcribeOpts transcribeOptions

// ollamaClient is the subset of *api.Client used by transcribe.
type ollamaClient interface {
	Show(ctx context.Context, req *api.ShowRequest) (*api.ShowResponse, error)
	Chat(ctx context.Context, req *api.ChatRequest, fn api.ChatResponseFunc) error
}

// newOllamaClient is overridable for testing.
var newOllamaClient = func() (ollamaClient, error) {
	return api.ClientFromEnvironment()
}

// transcribeCmd represents the transcribe command.
var transcribeCmd = &cobra.Command{
	Use:   "transcribe",
	Short: "Transcribe an audio file using an Ollama multimodal model",
	Long: `Transcribe reads the audio file specified with --file, normalises it
via ffmpeg (16 kHz mono WAV by default), splits it into clips of at most 30
seconds, cutting at pauses where possible, and sends each clip to an audio-capable Ollama model. The transcript
is streamed to stdout as the model generates it.`,
	RunE: runTranscribe,
}

func init() {
	rootCmd.AddCommand(transcribeCmd)

	flags := transcribeCmd.Flags()
	flags.StringVarP(&transcribeOpts.modelName, "model", "m", "gemma4:e4b", "Audio-capable Ollama model to use")
	flags.StringVarP(&transcribeOpts.path, "file", "f", "", "Path to audio file")
	flags.StringVarP(&transcribeOpts.prompt, "prompt", "p",
		"Transcribe the following audio verbatim. Output only the transcript.",
		"Prompt sent along with the audio")
	flags.StringVarP(&transcribeOpts.language, "language", "l", "",
		"Source language of the audio (ISO 639-1 code or English name, e.g. ja, japanese). Rejected if unknown; see the 'languages' subcommand")
	flags.StringVar(&transcribeOpts.translate, "translate", "",
		"Translate the transcript into this language (ISO 639-1 code or English name). When unset, transcribe verbatim")
	flags.IntVar(&transcribeOpts.sampleRate, "sample-rate", 16000, "Target sample rate in Hz for normalisation")
	flags.IntVar(&transcribeOpts.channels, "channels", 1, "Target number of audio channels for normalisation")
	flags.BoolVar(&transcribeOpts.keepTemp, "keep-temp", false, "Keep the normalised temporary audio files (for debugging)")
	flags.DurationVar(&transcribeOpts.start, "start", 0, "Start offset into the audio (e.g. 30s, 1m15s). 0 means from the beginning")
	flags.DurationVar(&transcribeOpts.duration, "duration", 0, "Length of audio to transcribe starting from --start (e.g. 30s, 2m). 0 means to the end")
	flags.DurationVar(&transcribeOpts.chunk, "chunk", audio.MaxChunk, "Maximum length of each clip sent to the model (at most 30s)")
	flags.Float64Var(&transcribeOpts.silenceNoise, "silence-noise", -30, "Level in dB below which audio counts as a pause, for choosing where to cut clips")
	flags.DurationVar(&transcribeOpts.silenceMin, "silence-duration", 300*time.Millisecond, "Shortest pause to cut clips at. 0 disables pause detection and cuts every --chunk")
	flags.BoolVarP(&transcribeOpts.verbose, "verbose", "v", false, "Print each clip's time range to stderr")

	if err := transcribeCmd.MarkFlagRequired("file"); err != nil {
		cli.LogUnableToMarkFlagAsRequired("file", err)
	}
}

func runTranscribe(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	start, duration, err := audio.ResolveTrim(transcribeOpts.start, transcribeOpts.duration)
	if err != nil {
		return err
	}

	source, err := lang.Resolve(transcribeOpts.language)
	if err != nil {
		return fmt.Errorf("--language: %w", err)
	}
	target, err := lang.Resolve(transcribeOpts.translate)
	if err != nil {
		return fmt.Errorf("--translate: %w", err)
	}
	if target.Code != "" && source.Code != "" && target.Code == source.Code {
		return fmt.Errorf("--translate (%s) must differ from --language", target.Code)
	}

	total, err := audio.Probe(ctx, transcribeOpts.path)
	if err != nil {
		return err
	}
	end, err := audio.End(start, duration, total)
	if err != nil {
		return err
	}
	var silences []audio.Silence
	if transcribeOpts.silenceMin > 0 {
		silences, err = audio.DetectSilences(ctx, transcribeOpts.path, end, audio.SilenceOptions{
			NoiseDB:     transcribeOpts.silenceNoise,
			MinDuration: transcribeOpts.silenceMin,
		})
		if err != nil {
			return err
		}
	}
	windows, err := audio.Windows(start, duration, total, transcribeOpts.chunk, silences)
	if err != nil {
		return err
	}

	client, err := newOllamaClient()
	if err != nil {
		return fmt.Errorf("cannot create Ollama client: %w", err)
	}
	if err := checkAudioCapability(ctx, client, transcribeOpts.modelName); err != nil {
		return err
	}

	prompt := buildPrompt(transcribeOpts.prompt, source, target)

	for i, w := range windows {
		if i > 0 {
			fmt.Println()
		}
		if transcribeOpts.verbose {
			fmt.Fprintf(os.Stderr, "clip %d/%d: %s-%s\n", i+1, len(windows), fmtOffset(w.Start), fmtOffset(w.Start+w.Duration))
		}
		if err := transcribeWindow(ctx, client, prompt, w); err != nil {
			return fmt.Errorf("clip %d/%d (%s-%s): %w", i+1, len(windows), fmtOffset(w.Start), fmtOffset(w.Start+w.Duration), err)
		}
	}
	fmt.Println()

	return nil
}

// transcribeWindow normalises one window of the input and streams the
// model's transcript of it to stdout.
func transcribeWindow(ctx context.Context, client ollamaClient, prompt string, w audio.Window) error {
	normalisedPath, cleanup, err := audio.Normalise(ctx, transcribeOpts.path, audio.Options{
		SampleRate: transcribeOpts.sampleRate,
		Channels:   transcribeOpts.channels,
		Format:     audioFormat,
		Start:      w.Start,
		Duration:   w.Duration,
	})
	if err != nil {
		return err
	}
	if transcribeOpts.keepTemp {
		fmt.Fprintf(os.Stderr, "keeping normalised audio at %s\n", normalisedPath)
	} else {
		defer cleanup()
	}

	audioData, err := os.ReadFile(normalisedPath) // #nosec G304 -- path created by audio.Normalise
	if err != nil {
		return fmt.Errorf("cannot read normalised audio: %w", err)
	}

	respFunc := func(resp api.ChatResponse) error {
		// In streaming mode, responses are partial so we call fmt.Print (and not
		// Println) to avoid spurious newlines being introduced.
		fmt.Print(resp.Message.Content)
		return nil
	}
	if err := client.Chat(ctx, buildChatRequest(transcribeOpts.modelName, prompt, audioData), respFunc); err != nil {
		return fmt.Errorf("ollama chat failed: %w", err)
	}
	return nil
}

// checkAudioCapability fails early with a clear message when the model
// cannot take audio input.
func checkAudioCapability(ctx context.Context, client ollamaClient, modelName string) error {
	resp, err := client.Show(ctx, &api.ShowRequest{Model: modelName})
	if err != nil {
		return fmt.Errorf("cannot show model %q: %w", modelName, err)
	}
	if !slices.Contains(resp.Capabilities, model.CapabilityAudio) {
		return fmt.Errorf("model %q does not support audio input (capabilities: %v); use an audio-capable model such as gemma4:e4b", modelName, resp.Capabilities)
	}
	return nil
}

// buildChatRequest attaches the audio to the message's Images field. The
// Ollama API (v0.40.17) has no dedicated audio field; the server recognises
// WAV bytes in Images and routes them to the model's audio encoder.
func buildChatRequest(modelName, prompt string, audioData []byte) *api.ChatRequest {
	stream := true
	return &api.ChatRequest{
		Model:  modelName,
		Stream: &stream,
		Think:  &api.ThinkValue{Value: false},
		Messages: []api.Message{
			{
				Role:    "user",
				Content: prompt,
				Images:  []api.ImageData{audioData},
			},
		},
		Options: map[string]any{
			"temperature": 0,
		},
	}
}

// buildPrompt composes the text prompt sent alongside the audio.
func buildPrompt(basePrompt string, source, target lang.Language) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(basePrompt))
	switch {
	case target.Code != "" && source.Code != "":
		fmt.Fprintf(&b, " The audio is in %s. Translate the speech into %s; output only the translation in %s, using its native script.",
			source.Name, target.Name, target.Name)
	case target.Code != "":
		fmt.Fprintf(&b, " Translate the speech into %s; output only the translation in %s, using its native script.",
			target.Name, target.Name)
	case source.Code != "":
		fmt.Fprintf(&b, " The audio is in %s. Transcribe verbatim in %s using the native script; do not translate or romanise.",
			source.Name, source.Name)
	}
	return b.String()
}

// fmtOffset renders an audio offset rounded to tenths of a second.
func fmtOffset(d time.Duration) string {
	return d.Round(100 * time.Millisecond).String()
}
