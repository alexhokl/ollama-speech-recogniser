package cmd

import (
	"fmt"

	"github.com/alexhokl/ollama-speech-recogniser/internal/lang"
	"github.com/spf13/cobra"
)

// languagesCmd lists languages supported by the transcribe command.
var languagesCmd = &cobra.Command{
	Use:   "languages",
	Short: "List languages supported by the transcribe command",
	RunE:  runLanguages,
}

func init() {
	rootCmd.AddCommand(languagesCmd)
}

func runLanguages(cmd *cobra.Command, _ []string) error {
	w := cmd.OutOrStdout()
	for _, l := range lang.Supported() {
		if _, err := fmt.Fprintf(w, "%-4s %s\n", l.Code, l.Name); err != nil {
			return err
		}
	}
	return nil
}
