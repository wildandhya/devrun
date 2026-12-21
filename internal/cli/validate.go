package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/engine"
)

func newValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Validate devrun.toml and display the resolved execution order",
		RunE: func(cmd *cobra.Command, args []string) error {
			allowFallback := !cmd.Flags().Changed("file")
			cfg, isGlobal, err := config.LoadWithFallback(configFile, allowFallback)
			if err != nil {
				return err
			}
			dag, err := engine.BuildDAG(cfg)
			if err != nil {
				return err
			}

			label := configFile
			if isGlobal {
				label = cfg.ConfigPath + " (global fallback)"
			}
			fmt.Printf("✓ %s is valid (%d processes)\n", label, len(cfg.Processes))
			fmt.Printf("  Project: %s\n", cfg.Project.Name)
			fmt.Printf("  Startup order: %s\n", strings.Join(dag.Order, " -> "))

			for _, name := range dag.Order {
				proc := cfg.Processes[name]
				var deps []string
				for d, cond := range proc.DependsOn {
					deps = append(deps, fmt.Sprintf("%s(%s)", d, cond))
				}
				sort.Strings(deps)
				depStr := "none"
				if len(deps) > 0 {
					depStr = strings.Join(deps, ", ")
				}
				autoStr := ""
				if !cfg.ShouldAutoStart(proc) {
					autoStr = ", auto_start=false"
				}
				fmt.Printf("  - %-14s [group=%s, restart=%s%s, depends_on=%s]\n", name, proc.Group, proc.Restart, autoStr, depStr)
			}
			return nil
		},
	}
}
