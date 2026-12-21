package engine

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"time"

	"github.com/wildandhya/devrun/internal/config"
)

// WaitReady runs the configured readiness probe until it succeeds, exhausts retries, or ctx is canceled.
func WaitReady(
	ctx context.Context,
	probe *config.ProbeConfig,
	dir string,
	env []string,
	shell []string,
	logCh <-chan LogEntry,
) error {
	if probe == nil {
		return nil
	}

	if probe.InitialDelay.Duration > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(probe.InitialDelay.Duration):
		}
	}

	if probe.LogRegex != "" {
		return waitLogRegex(ctx, probe, logCh)
	}

	retries := probe.Retries
	if retries <= 0 {
		retries = 30
	}
	interval := probe.Interval.Duration
	if interval <= 0 {
		interval = time.Second
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if err := CheckProbeOnce(ctx, probe, dir, env, shell); err == nil {
			return nil
		} else {
			lastErr = err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
	return fmt.Errorf("readiness probe failed after %d attempts: %w", retries, lastErr)
}

func waitLogRegex(ctx context.Context, probe *config.ProbeConfig, logCh <-chan LogEntry) error {
	re, err := regexp.Compile(probe.LogRegex)
	if err != nil {
		return err
	}

	timeout := probe.Timeout.Duration
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	// When using log_regex with retries > 1 and default 3s timeout, compute generous overall wait.
	if probe.Timeout.Duration == 3*time.Second && probe.Retries > 1 {
		timeout = time.Duration(probe.Retries) * probe.Interval.Duration
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("log_regex probe %q timed out after %s", probe.LogRegex, timeout)
		case entry, ok := <-logCh:
			if !ok {
				return fmt.Errorf("process log stream closed before matching %q", probe.LogRegex)
			}
			if re.MatchString(entry.Raw) {
				return nil
			}
		}
	}
}

// CheckProbeOnce executes a single HTTP, TCP, or Exec probe check.
func CheckProbeOnce(ctx context.Context, probe *config.ProbeConfig, dir string, env []string, shell []string) error {
	timeout := probe.Timeout.Duration
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch {
	case probe.HTTP != "":
		req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, probe.HTTP, nil)
		if err != nil {
			return err
		}
		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			return nil
		}
		return fmt.Errorf("HTTP %s returned status %d", probe.HTTP, resp.StatusCode)

	case probe.TCP != "":
		dialer := net.Dialer{Timeout: timeout}
		conn, err := dialer.DialContext(checkCtx, "tcp", probe.TCP)
		if err != nil {
			return err
		}
		conn.Close()
		return nil

	case probe.Exec != "":
		if len(shell) == 0 {
			shell = []string{"sh", "-c"}
		}
		args := append(append([]string{}, shell[1:]...), probe.Exec)
		cmd := exec.CommandContext(checkCtx, shell[0], args...)
		cmd.Dir = dir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("exec probe failed: %w (%s)", err, string(out))
		}
		return nil

	default:
		return nil
	}
}
