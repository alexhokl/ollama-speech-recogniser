package cmd

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// executeRoot runs Execute with args, using a config file in t.TempDir()
// so no user configuration is read, and returns the command output and the
// slog output.
func executeRoot(t *testing.T, args ...string) (out, logs string) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("cannot create config fixture: %v", err)
	}

	var outBuf, logBuf bytes.Buffer
	rootCmd.SetOut(&outBuf)
	rootCmd.SetErr(&outBuf)
	rootCmd.SetArgs(append(args, "--config", cfg))
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	prevCfg := cfgFile
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		slog.SetDefault(prevLogger)
		cfgFile = prevCfg
	})

	Execute()
	return outBuf.String(), logBuf.String()
}

func TestExecute_RunsSubcommand(t *testing.T) {
	// Not parallel: mutates rootCmd, cfgFile and the default logger.
	out, logs := executeRoot(t, "languages")
	if !strings.Contains(out, "Japanese") {
		t.Errorf("expected languages output, got:\n%s", out)
	}
	if logs != "" {
		t.Errorf("expected no error log, got %q", logs)
	}
	if cfgFile == "" {
		t.Error("--config should be bound to cfgFile")
	}
}

func TestExecute_LogsError(t *testing.T) {
	// Not parallel: mutates rootCmd, cfgFile and the default logger.
	_, logs := executeRoot(t, "no-such-command")
	if !strings.Contains(logs, "unhandled error") || !strings.Contains(logs, "no-such-command") {
		t.Errorf("expected unhandled error log, got %q", logs)
	}
}

func TestTranscribeCmd_Registered(t *testing.T) {
	t.Parallel()
	// Parent() rather than rootCmd.Commands(), which sorts in place and races
	// with other parallel tests.
	if transcribeCmd.Parent() != rootCmd {
		t.Fatal("transcribe subcommand not registered on rootCmd")
	}
	if transcribeCmd.Flags().Lookup("file") == nil {
		t.Fatal("transcribe should have a --file flag")
	}
}
