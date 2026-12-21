package cli

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/wildandhya/devrun/internal/api"
	"github.com/wildandhya/devrun/internal/config"
	"github.com/wildandhya/devrun/internal/engine"
	"github.com/wildandhya/devrun/internal/tui"
	"github.com/wildandhya/devrun/internal/web"
)

func newUpCmd() *cobra.Command {
	var (
		noTUI       bool
		detach      bool
		isDaemon    bool
		enableWeb   bool
		webPort     int
	)

	cmd := &cobra.Command{
		Use:   "up",
		Short: "Start all configured processes",
		RunE: func(cmd *cobra.Command, args []string) error {
			allowFallback := !cmd.Flags().Changed("file")
			cfg, _, err := config.LoadWithFallback(configFile, allowFallback)
			if err != nil {
				return err
			}

			sockPath := api.SocketPathForConfig(configFile)

			if detach && !isDaemon {
				return spawnDaemon(cfg, configFile, sockPath, enableWeb, webPort)
			}

			mgr, err := engine.NewManager(cfg)
			if err != nil {
				return err
			}

			shutdownCh := make(chan struct{}, 1)
			srv := api.NewServer(mgr, sockPath, Version, func() {
				select {
				case shutdownCh <- struct{}{}:
				default:
				}
			})
			if err := srv.Start(); err != nil {
				return err
			}
			defer srv.Close()

			var webSrv *web.Server
			if enableWeb {
				addr := fmt.Sprintf("127.0.0.1:%d", webPort)
				webSrv = web.NewServer(mgr, addr, Version)
				if err := webSrv.Start(); err != nil {
					return err
				}
				defer webSrv.Close()
			}

			mgr.StartAll()

			if noTUI || isDaemon {
				if webSrv != nil && !isDaemon {
					fmt.Printf("devrun: web dashboard at http://%s\n", webSrv.Addr())
				}
				return runHeadless(mgr, shutdownCh, isDaemon)
			}

			go func() {
				<-shutdownCh
				mgr.StopAll()
			}()

			err = tui.Run(mgr)
			mgr.StopAll()
			return err
		},
	}

	cmd.Flags().BoolVar(&noTUI, "no-tui", false, "Run without interactive TUI and stream prefixed logs to stdout")
	cmd.Flags().BoolVarP(&detach, "detach", "d", false, "Run in the background as a daemon")
	cmd.Flags().BoolVar(&enableWeb, "web", false, "Start the built-in Web Dashboard")
	cmd.Flags().IntVar(&webPort, "web-port", 7777, "Port for the built-in Web Dashboard")
	cmd.Flags().BoolVar(&isDaemon, "_daemon", false, "internal daemon flag")
	_ = cmd.Flags().MarkHidden("_daemon")
	return cmd
}

func spawnDaemon(cfg *config.Config, cfgFlagPath, sockPath string, enableWeb bool, webPort int) error {
	// Reject early if already running.
	client := api.NewClient(sockPath)
	if info, err := client.Info(); err == nil {
		return fmt.Errorf("devrun is already running for %q (pid %d)", info.Project, info.PID)
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolving executable: %w", err)
	}

	logPath := filepath.Join(os.TempDir(), fmt.Sprintf("devrun-%s.log", filepath.Base(sockPath)))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("opening daemon log file: %w", err)
	}

	args := []string{"up", "--_daemon"}
	if cfgFlagPath != "" && cfgFlagPath != config.DefaultConfigFile {
		args = append(args, "-f", cfg.ConfigPath)
	}
	if enableWeb {
		args = append(args, "--web", "--web-port", strconv.Itoa(webPort))
	}

	child := exec.Command(exe, args...)
	child.Stdout = logFile
	child.Stderr = logFile
	child.Stdin = nil
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := child.Start(); err != nil {
		logFile.Close()
		return fmt.Errorf("starting daemon: %w", err)
	}
	logFile.Close()

	// Wait until the Control API socket responds.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := client.Info(); err == nil {
			fmt.Printf("✓ devrun daemon started for %q (pid %d)\n", info.Project, info.PID)
			fmt.Printf("  Socket: %s\n", sockPath)
			if enableWeb {
				fmt.Printf("  Web UI: http://127.0.0.1:%d\n", webPort)
			}
			fmt.Printf("  Next:   devrun ps  |  devrun attach  |  devrun logs --follow  |  devrun down\n")
			return nil
		}
		time.Sleep(80 * time.Millisecond)
	}
	return fmt.Errorf("daemon started (pid %d) but did not respond in time; see %s", child.Process.Pid, logPath)
}

func runHeadless(mgr *engine.Manager, shutdownCh <-chan struct{}, quiet bool) error {
	evCh := mgr.Subscribe()
	defer mgr.Unsubscribe(evCh)

	theme := tui.DefaultTheme()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	if !quiet {
		fmt.Printf("devrun: starting project %q (%d processes)\n", mgr.Config().Project.Name, len(mgr.Config().Processes))
	}

	for {
		select {
		case <-shutdownCh:
			mgr.StopAll()
			return nil
		case sig := <-sigCh:
			if !quiet {
				fmt.Printf("\ndevrun: received %s, shutting down...\n", sig)
			}
			mgr.StopAll()
			return nil
		case ev := <-evCh:
			if quiet {
				if ev.Type == engine.EventShutdown {
					return nil
				}
				continue
			}
			switch ev.Type {
			case engine.EventLog:
				if ev.Log != nil {
					pStyle := lipgloss.NewStyle().Foreground(theme.ProcessColor(ev.Log.Process)).Bold(true)
					prefix := pStyle.Render(fmt.Sprintf("%-12s", ev.Log.Process))
					ts := ev.Log.Timestamp.Format("15:04:05")
					if ev.Log.IsJSON {
						fmt.Printf("%s %s %s %s\n", ts, prefix, ev.Log.Level.String(), ev.Log.Message)
					} else {
						fmt.Printf("%s %s %s\n", ts, prefix, ev.Log.Raw)
					}
				}
			case engine.EventStatus:
				if ev.Snapshot != nil {
					fmt.Printf("%s [devrun] %-12s -> %s\n", time.Now().Format("15:04:05"), ev.Process, ev.Snapshot.Status)
				}
			case engine.EventShutdown:
				return nil
			}
		}
	}
}
