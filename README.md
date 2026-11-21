# ollama-speech-recogniser

CLI tool that transcribes an audio file using a multimodal LLM served by
[Ollama](https://ollama.com). Audio is normalised with `ffmpeg` to 16 kHz
mono WAV (by default), split into clips of at most 30 seconds (cut at pauses in the speech where
possible), and each clip is sent to the Ollama chat API. The transcript is streamed to stdout.

## Prerequisites

- Go 1.26.10+
- `ffmpeg` and `ffprobe` on `PATH`
- A running Ollama server reachable via `OLLAMA_HOST` (defaults to
  `http://127.0.0.1:11434`) with an audio-capable model pulled, e.g.
  `gemma4:e4b` or `gemma4:12b`. Check with `ollama show <model>`: `audio` must
  be listed under Capabilities (`gemma4:26b` does not have it).

## Install

```bash
go install github.com/alexhokl/ollama-speech-recogniser@latest
```

Or from a clone:

```bash
task install
```

## Usage

```bash
ollama-speech-recogniser transcribe -f path/to/audio.m4a > transcript.txt
```

### Flags

| Flag              | Default                                                                       | Description                                         |
| ----------------- | ----------------------------------------------------------------------------- | --------------------------------------------------- |
| `-f, --file`      | _(required)_                                                                  | Input audio file (any format ffmpeg can decode)     |
| `-m, --model`     | `gemma4:e4b`                                                                  | Audio-capable Ollama model to use                   |
| `-p, --prompt`    | `Transcribe the following audio verbatim. Output only the transcript.`        | Prompt sent with the audio                          |
| `-l, --language`  | _(empty)_                                                                     | Source language (ISO 639-1 code or English name; rejected if unknown — see `languages` subcommand) |
| `--translate`     | _(empty)_                                                                     | Target language to translate the speech into (ISO 639-1 code or English name) |
| `--sample-rate`   | `16000`                                                                       | Target sample rate in Hz                            |
| `--channels`      | `1`                                                                           | Target number of channels                           |
| `--start`         | `0s`                                                                          | Start offset into the audio (e.g. `30s`, `1m15s`)   |
| `--duration`      | `0s`                                                                          | Length to transcribe from `--start` (e.g. `30s`)    |
| `--chunk`         | `30s`                                                                         | Maximum length of each clip sent to the model (at most `30s`) |
| `--silence-noise` | `-30`                                                                         | Level in dB below which audio counts as a pause     |
| `--silence-duration` | `300ms`                                                                    | Shortest pause to cut clips at; `0` cuts every `--chunk` |
| `-v, --verbose`   | `false`                                                                       | Print each clip's time range to stderr              |
| `--keep-temp`     | `false`                                                                       | Keep the normalised temp files (debug)              |

### Example

```bash
OLLAMA_HOST=http://localhost:11434 \
  ollama-speech-recogniser transcribe \
    -f interview.mp3 \
    -m gemma4:e4b \
    -l en
```

Transcribe only a portion of the audio (e.g. 1 minute starting 30 seconds in):

```bash
ollama-speech-recogniser transcribe \
  -f interview.mp3 \
  --start 30s \
  --duration 1m
```

Transcribe in a specific source language:

```bash
ollama-speech-recogniser transcribe -f clip.wav --language japanese
```

Translate speech into another language:

```bash
ollama-speech-recogniser transcribe -f clip.wav --language ja --translate en
ollama-speech-recogniser transcribe -f clip.wav --translate en
```

List supported languages:

```bash
ollama-speech-recogniser languages
```

## How it works

1. `ffprobe` measures the input, and the `--start`/`--duration` window is
   split into clips of at most `--chunk` (30 s), the per-clip limit of
   Ollama's audio models. `ffmpeg`'s `silencedetect` filter finds pauses, and
   each clip ends in the middle of the longest pause in the second half of
   its 30 s, so sentences are not cut in two and clips stay at least 15 s
   long. Without such a pause the clip is cut at 30 s.
2. Each clip is transcoded via `ffmpeg` into a temporary WAV
   (`-ac 1 -ar 16000 -f wav`).
3. The WAV bytes are attached to the chat message's `images` field. The
   Ollama API (`v0.40.17`) has no dedicated audio field; the server recognises
   WAV data by its `RIFF`/`WAVE` header and routes it to the model's audio
   encoder. The request disables thinking and sets temperature to 0.
4. Each clip's transcript is streamed to stdout, one line per clip.
5. The temp files are removed unless `--keep-temp` is set.

## Development

```bash
task build
task test
task lint
task sec
```

## License

See [LICENSE](LICENSE).
