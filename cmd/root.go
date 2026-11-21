package cmd

import (
	"log/slog"

	"github.com/alexhokl/helper/cli"
	"github.com/spf13/cobra"
)

var cfgFile string

// rootCmd represents the base command when called without any subcommands.
var rootCmd = &cobra.Command{
	Use:          "ollama-speech-recogniser",
	Short:        "Speech-to-text transcription with LLM over Ollama",
	SilenceUsage: true,
}

// Execute runs the root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		slog.Error(
			"unhandled error",
			slog.String("error", err.Error()))
	}
}

func init() {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is $HOME/.ollama-speech-recogniser.yml)")
}

func initConfig() {
	cli.ConfigureViper(cfgFile, "ollama-speech-recogniser", false, "")
}
