package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/config"
)

func newInitCmd() *cobra.Command {
	var (
		force    bool
		noGlobal bool
	)

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Generate a devrun.toml in the current directory (defaults from global config if present)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(configFile); err == nil && !force {
				return fmt.Errorf("%s already exists (use --force to overwrite)", configFile)
			}

			cwd, err := os.Getwd()
			if err != nil {
				cwd = "my-project"
			}
			content, source, err := config.InitContent(filepath.Base(cwd), !noGlobal)
			if err != nil {
				return err
			}
			if err := os.WriteFile(configFile, []byte(content), 0o644); err != nil {
				return fmt.Errorf("writing %s: %w", configFile, err)
			}
			fmt.Printf("✓ Created %s (from %s)\n", configFile, source)
			fmt.Printf("  Edit: devrun config   |   Start: devrun up\n")
			return nil
		},
	}

	cmd.Flags().BoolVar(&force, "force", false, "Overwrite existing config file")
	cmd.Flags().BoolVar(&noGlobal, "no-global", false, "Ignore global devrun.toml and use the built-in template")
	return cmd
}
