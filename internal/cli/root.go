package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/config"
)

const Version = "0.3.0"

var configFile string

// Execute runs the root CLI command.
func Execute() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:           "devrun",
		Short:         "Modern local process orchestrator with a rich TUI and smart DX",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.PersistentFlags().StringVarP(&configFile, "file", "f", config.DefaultConfigFile, "Path to devrun.toml configuration file")

	cmd.AddCommand(
		newUpCmd(),
		newDownCmd(),
		newListCmd(),
		newAttachCmd(),
		newPsCmd(),
		newLogsCmd(),
		newStartCmd(),
		newStopCmd(),
		newRestartCmd(),
		newTimelineCmd(),
		newMCPCmd(),
		newConfigCmd(),
		newInitCmd(),
		newValidateCmd(),
	)

	return cmd
}
