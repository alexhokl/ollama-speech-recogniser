package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunLanguages_ListsSupported(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	languagesCmd.SetOut(&buf)
	t.Cleanup(func() { languagesCmd.SetOut(nil) })

	if err := runLanguages(languagesCmd, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "ja") || !strings.Contains(out, "Japanese") {
		t.Errorf("expected output to include 'ja' and 'Japanese', got:\n%s", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 20 {
		t.Errorf("expected at least 20 lines of output, got %d", len(lines))
	}
}

func TestLanguagesCmd_Registered(t *testing.T) {
	t.Parallel()
	for _, c := range rootCmd.Commands() {
		if c.Name() == "languages" {
			return
		}
	}
	t.Fatalf("languages subcommand not registered on rootCmd")
}
