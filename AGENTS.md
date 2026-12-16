# AGENTS.md

This file provides guidelines and conventions for AI coding agents working with the ollama-speech-recogniser repository.

## Build, Lint, and Test Commands

### Taskfile
This project uses [Taskfile.yml](Taskfile.yml) for defining common commands.

**Build Commands:**
- `task build` - Go build without output
- `task install` - Install the application

**Test Commands:**
- `task test` - Run unit tests
- `task coverage` - Run unit tests with coverage
- `task coverage-html` - Generate test coverage as HTML
- `task open-coverage-html` - Generate coverage HTML and open it
- `task bench` - Run benchmarks on CPU and memory

**Lint and Security:**
- `task lint` - Run golangci-lint (lists every issue, while a plain `golangci-lint run` hides repeated ones)
- `task sec` - Security check with gosec

### Go Commands
- `go build ./...` - Build all packages
- `go test ./...` - Run all tests
- `go test -cover ./...` - Run all tests with coverage
- `go test -bench=. -benchmem ./...` - Run benchmarks with memory profiling
- `gosec ./...` - Security check

### Running a Single Test
```bash
go test -v -run TestFunctionName ./...
```

## External Runtime Dependencies

- **ffmpeg** and **ffprobe**: Required at runtime to measure and normalise audio files. Must be available on `PATH`.
- **Ollama**: An Ollama server must be reachable (controlled via standard Ollama environment variables such as `OLLAMA_HOST`) with an audio-capable model.

## Code Style Guidelines

### Go Conventions
- **Formatting**: Use `gofmt` for code formatting
- **Imports**: Group imports by standard library, external packages, and internal packages
- **Naming**: Use camelCase for variables and functions, PascalCase for types
- **Error Handling**: Return errors explicitly and wrap with `fmt.Errorf` including context
- **Comments**: Use clear, concise comments for packages, exported identifiers, and non-trivial logic

### Error Handling
- Wrap errors with context using `fmt.Errorf("...: %w", err)`
- Handle errors explicitly rather than ignoring them
- Surface ffmpeg stderr content in errors to aid debugging

### Test Files
- Name test files with `_test` suffix: `file_test.go`
- Use table-driven tests for multiple test cases
- Test both happy path and error cases
- When tests mutate package-level hooks (e.g. `execCommand`), do NOT mark them `t.Parallel()` to avoid races

## Project Structure

```
/ollama-speech-recogniser
├── cmd/
│   ├── root.go              # rootCmd + viper config
│   ├── transcribe.go        # transcribe subcommand
│   └── transcribe_test.go
├── internal/
│   └── audio/
│       ├── chunk.go         # ffprobe duration + 30 s clip windows
│       ├── silence.go       # silencedetect pauses + clip cut points
│       ├── ffmpeg.go        # ffmpeg normalisation wrapper
│       └── ffmpeg_test.go
├── main.go
├── Taskfile.yml
├── go.mod
├── go.sum
├── LICENSE
└── README.md
```

### Package Structure
- `cmd/`: Cobra command definitions
- `internal/audio`: ffmpeg-backed audio normalisation
- `main.go`: Entry point

## Notes on Ollama API Usage

This project targets `github.com/ollama/ollama v0.40.17`. `api.Message` has no
audio field; audio is sent as raw WAV bytes in `Message.Images`, which the
server detects by the `RIFF`/`WAVE` header (`llm/media.go:AudioFormat`).
Embedding audio as text (e.g. a base64 data URI in `Content`) does not work:
the model only sees text tokens.

- Audio models cap each clip at 30 s (`AudioClipLimit` in
  `model/renderers`), and the chat endpoint does not split longer audio, so
  `cmd/transcribe.go` splits the input with `audio.Windows` (`internal/audio/chunk.go`),
  cutting at pauses found by `audio.DetectSilences` (`internal/audio/silence.go`,
  ffmpeg `silencedetect`). `cutPoint` picks the longest pause in the second
  half of each clip, not the latest: short pauses occur mid-sentence.
- The model must list the `audio` capability (`ollama show <model>`);
  `checkAudioCapability` checks it before any clip is sent.
- If upstream adds a native audio field to `api.Message`, switch
  `buildChatRequest` to it.

## Security Considerations

- Validate all file path inputs; reject empty paths.
- Clean up temporary files created during normalisation unless `--keep-temp` is passed.
- Run `gosec ./...` regularly to catch issues.
