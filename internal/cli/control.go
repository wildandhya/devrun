package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/engine"
	"github.com/wildandhya/devrun/internal/metrics"
	"github.com/wildandhya/devrun/internal/tui"
)

func apiClient() *api.Client {
	return api.NewClient(api.SocketPathForConfig(configFile))
}

func newPsCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "ps",
		Short: "List running processes, status, ports, and resource usage",
		RunE: func(cmd *cobra.Command, args []string) error {
			snaps, err := apiClient().Processes()
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(snaps)
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tGROUP\tSTATUS\tPID\tPORTS\tCPU\tMEM\tUPTIME\tRESTARTS")
			for _, s := range snaps {
				ports := "-"
				if len(s.Ports) > 0 {
					ps := make([]string, len(s.Ports))
					for i, p := range s.Ports {
						ps[i] = fmt.Sprintf(":%d", p)
					}
					ports = strings.Join(ps, ",")
				}
				pid := "-"
				if s.PID > 0 {
					pid = fmt.Sprintf("%d", s.PID)
				}
				uptime := "-"
				if d := s.Uptime(); d > 0 {
					uptime = d.Round(time.Second).String()
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%.1f%%\t%s\t%s\t%d\n",
					s.Name, s.Group, s.Status, pid, ports, s.CPUPercent, metrics.FormatBytes(s.MemBytes), uptime, s.Restarts)
			}
			return w.Flush()
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output process snapshots as JSON")
	return cmd
}

func newLogsCmd() *cobra.Command {
	var (
		follow bool
		tail   int
		level  string
		grep   string
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "logs [process]",
		Short: "Fetch or follow logs from a running devrun instance",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			proc := ""
			if len(args) == 1 {
				proc = args[0]
			}
			client := apiClient()
			entries, err := client.Logs(api.LogsQuery{
				Process: proc,
				Tail:    tail,
				Level:   level,
				Grep:    grep,
			})
			if err != nil {
				return err
			}

			theme := tui.DefaultTheme()
			printEntry := func(e engine.LogEntry) {
				if asJSON {
					b, _ := json.Marshal(e)
					fmt.Println(string(b))
					return
				}
				ts := e.Timestamp.Format("15:04:05")
				pStyle := lipgloss.NewStyle().Foreground(theme.ProcessColor(e.Process)).Bold(true)
				prefix := pStyle.Render(fmt.Sprintf("%-12s", e.Process))
				if e.IsJSON {
					fmt.Printf("%s %s %-5s %s\n", ts, prefix, e.Level.String(), e.Message)
				} else {
					fmt.Printf("%s %s %s\n", ts, prefix, e.Raw)
				}
			}

			for _, e := range entries {
				printEntry(e)
			}

			if !follow {
				return nil
			}

			ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			evCh, err := client.StreamEvents(ctx)
			if err != nil {
				return err
			}

			minLvl := engine.ParseLogLevel(level)
			var re *regexp.Regexp
			if grep != "" {
				re, _ = regexp.Compile("(?i)" + grep)
			}
			grepLower := strings.ToLower(grep)

			for ev := range evCh {
				if ev.Type == engine.EventShutdown {
					return nil
				}
				if ev.Type != engine.EventLog || ev.Log == nil {
					continue
				}
				e := *ev.Log
				if proc != "" && e.Process != proc {
					continue
				}
				if minLvl != engine.LevelUnknown && e.Level < minLvl {
					continue
				}
				if grep != "" {
					if re != nil {
						if !re.MatchString(e.Raw) && !re.MatchString(e.Message) {
							continue
						}
					} else if !strings.Contains(strings.ToLower(e.Raw), grepLower) {
						continue
					}
				}
				printEntry(e)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&follow, "follow", false, "Stream live log output")
	cmd.Flags().IntVarP(&tail, "tail", "n", 100, "Number of recent log lines to show")
	cmd.Flags().StringVar(&level, "level", "", "Minimum log level (debug, info, warn, error)")
	cmd.Flags().StringVar(&grep, "grep", "", "Filter logs matching substring or regex")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output log entries as NDJSON")
	return cmd
}

func newStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start <process>",
		Short: "Start a stopped process in the running devrun instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := apiClient().StartProcess(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ started %s\n", args[0])
			return nil
		},
	}
}

func newStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop <process>",
		Short: "Stop a running process in the running devrun instance",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := apiClient().StopProcess(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ stopped %s\n", args[0])
			return nil
		},
	}
}

func newRestartCmd() *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "restart [process]",
		Short: "Restart one process or all processes",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if all {
				if err := apiClient().RestartAll(); err != nil {
					return err
				}
				fmt.Println("✓ restarting all processes")
				return nil
			}
			if len(args) != 1 {
				return fmt.Errorf("specify a process name or pass --all")
			}
			if err := apiClient().RestartProcess(args[0]); err != nil {
				return err
			}
			fmt.Printf("✓ restarted %s\n", args[0])
			return nil
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Restart all enabled processes")
	return cmd
}

func newDownCmd() *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "down",
		Short: "Gracefully stop the running devrun daemon and all its processes",
		RunE: func(cmd *cobra.Command, args []string) error {
			if all {
				instances := api.ListInstances()
				if len(instances) == 0 {
					fmt.Println("No running devrun instances found.")
					return nil
				}
				for _, inst := range instances {
					if err := api.NewClient(inst.SocketPath).Shutdown(); err != nil {
						fmt.Fprintf(os.Stderr, "⚠ failed to stop %s (pid %d): %v\n", inst.Project, inst.PID, err)
					} else {
						fmt.Printf("✓ stopped %s (pid %d)\n", inst.Project, inst.PID)
					}
				}
				return nil
			}
			if err := apiClient().Shutdown(); err != nil {
				return err
			}
			fmt.Println("✓ devrun shutting down")
			return nil
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Stop all running devrun instances on this machine")
	return cmd
}

func newListCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls", "instances"},
		Short:   "List all currently running devrun instances on this machine",
		RunE: func(cmd *cobra.Command, args []string) error {
			instances := api.ListInstances()
			if asJSON {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(instances)
			}
			if len(instances) == 0 {
				fmt.Println("No running devrun instances found.")
				return nil
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "PROJECT\tPID\tPROCESSES\tUPTIME\tCONFIG")
			for _, inst := range instances {
				uptime := "-"
				if !inst.StartedAt.IsZero() {
					uptime = time.Since(inst.StartedAt).Round(time.Second).String()
				}
				procSummary := fmt.Sprintf("%d ready / %d total", inst.ReadyProcs, inst.TotalProcs)
				if inst.FailedProcs > 0 {
					procSummary += fmt.Sprintf(" (%d fail)", inst.FailedProcs)
				}
				fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n",
					inst.Project, inst.PID, procSummary, uptime, inst.ConfigPath)
			}
			return w.Flush()
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output running instances as JSON")
	return cmd
}

func newTimelineCmd() *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "timeline",
		Short: "Display the startup waterfall timeline for the running project",
		RunE: func(cmd *cobra.Command, args []string) error {
			tl, err := apiClient().Timeline()
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(tl)
			}

			var maxEnd int64 = 1
			for _, e := range tl {
				if end := e.OffsetMs + e.TotalMs; end > maxEnd {
					maxEnd = end
				}
			}

			const barW = 36
			fmt.Printf("Startup Waterfall (total span: %dms)\n", maxEnd)
			for _, e := range tl {
				off := int((e.OffsetMs * barW) / maxEnd)
				wait := int((e.WaitMs * barW) / maxEnd)
				start := int((e.StartupMs * barW) / maxEnd)
				if e.WaitMs > 0 && wait == 0 {
					wait = 1
				}
				if e.StartupMs > 0 && start == 0 {
					start = 1
				}
				if off+wait+start > barW {
					start = max(barW-off-wait, 0)
				}
				rem := max(barW-off-wait-start, 0)
				bar := strings.Repeat("·", off) + strings.Repeat("▓", wait) + strings.Repeat("█", start) + strings.Repeat("·", rem)
				fmt.Printf("  %-14s %-10s |%s| wait:%dms start:%dms\n", e.Name, e.Status, bar, e.WaitMs, e.StartupMs)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output timeline as JSON")
	return cmd
}

func newAttachCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "attach",
		Short: "Attach the interactive TUI to a running devrun daemon",
		RunE: func(cmd *cobra.Command, args []string) error {
			return tui.RunRemote(apiClient())
		},
	}
}
