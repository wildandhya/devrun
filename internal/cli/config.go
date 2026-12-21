package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/config"
)

func newConfigCmd() *cobra.Command {
	var (
		global bool
		editor string
	)

	openEditor := func(cmd *cobra.Command, args []string) error {
		target, err := resolveConfigTarget(global, true)
		if err != nil {
			return err
		}
		if err := launchEditor(target, editor); err != nil {
			return err
		}

		// Validate the saved configuration right after the editor exits.
		if global {
			if err := config.ValidateGlobal(target); err != nil {
				fmt.Fprintf(os.Stderr, "⚠ Global config saved with validation warning:\n  %v\n", err)
				return nil
			}
			fmt.Printf("✓ Global config valid (%s)\n", target)
			return nil
		}

		if _, err := config.Load(target); err != nil {
			fmt.Fprintf(os.Stderr, "⚠ Config saved with validation error:\n  %v\n", err)
			return nil
		}
		fmt.Printf("✓ Config valid (%s)\n", target)
		return nil
	}

	cmd := &cobra.Command{
		Use:   "config",
		Short: "Edit or inspect project or global devrun.toml",
		Long: `Edit or inspect your project's devrun.toml or the global default (~/.config/devrun/devrun.toml).

Running 'devrun config' without a subcommand opens the config in $VISUAL / $EDITOR.
Pass -g / --global to edit the global devrun.toml used as default by 'devrun init' and 'devrun up'.`,
		RunE: openEditor,
	}

	cmd.PersistentFlags().BoolVarP(&global, "global", "g", false, "Target the global devrun.toml (~/.config/devrun/devrun.toml)")
	cmd.Flags().StringVar(&editor, "editor", "", "Editor command to use (defaults to $VISUAL, $EDITOR, or vi)")

	editCmd := &cobra.Command{
		Use:   "edit",
		Short: "Open project or global devrun.toml in your editor",
		RunE:  openEditor,
	}
	editCmd.Flags().StringVar(&editor, "editor", "", "Editor command to use (defaults to $VISUAL, $EDITOR, or vi)")

	pathCmd := &cobra.Command{
		Use:   "path",
		Short: "Print the path to the project or global devrun.toml",
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveConfigTarget(global, false)
			if err != nil {
				return err
			}
			fmt.Println(target)
			return nil
		},
	}

	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Print the contents of the project or global devrun.toml",
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveConfigTarget(global, false)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(target)
			if err != nil {
				if os.IsNotExist(err) && global {
					return fmt.Errorf("global config does not exist yet (%s); run 'devrun config init' or 'devrun config -g'", target)
				}
				return err
			}
			fmt.Print(string(data))
			return nil
		},
	}

	var forceInit bool
	initGlobalCmd := &cobra.Command{
		Use:   "init",
		Short: "Create the global default devrun.toml (~/.config/devrun/devrun.toml)",
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := config.GlobalConfigPath()
			if err != nil {
				return err
			}
			if _, err := os.Stat(p); err == nil && !forceInit {
				return fmt.Errorf("global config already exists at %s (use --force to overwrite)", p)
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(p, []byte(config.GlobalDefaultTemplate()), 0o644); err != nil {
				return err
			}
			fmt.Printf("✓ Created global config at %s\n", p)
			fmt.Printf("  Edit anytime with: devrun config -g\n")
			return nil
		},
	}
	initGlobalCmd.Flags().BoolVar(&forceInit, "force", false, "Overwrite existing global config")

	cmd.AddCommand(editCmd, pathCmd, showCmd, initGlobalCmd)
	return cmd
}

func resolveConfigTarget(global, autoCreateGlobal bool) (string, error) {
	if global {
		if autoCreateGlobal {
			p, created, err := config.EnsureGlobalConfig()
			if err != nil {
				return "", err
			}
			if created {
				fmt.Printf("Created global config at %s\n", p)
			}
			return p, nil
		}
		return config.GlobalConfigPath()
	}

	abs, err := filepath.Abs(configFile)
	if err != nil {
		return "", err
	}
	if autoCreateGlobal {
		if _, err := os.Stat(abs); os.IsNotExist(err) {
			return "", fmt.Errorf("%s not found (run 'devrun init' first, or use 'devrun config -g' for global config)", configFile)
		}
	}
	return abs, nil
}

func launchEditor(filePath, override string) error {
	ed := strings.TrimSpace(override)
	if ed == "" {
		ed = strings.TrimSpace(os.Getenv("VISUAL"))
	}
	if ed == "" {
		ed = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if ed == "" {
		if _, err := exec.LookPath("vi"); err == nil {
			ed = "vi"
		} else {
			ed = "nano"
		}
	}

	parts := strings.Fields(ed)
	if len(parts) == 0 {
		return fmt.Errorf("no editor configured")
	}
	args := append(parts[1:], filePath)
	c := exec.Command(parts[0], args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("editor %q exited with error: %w", ed, err)
	}
	return nil
}
