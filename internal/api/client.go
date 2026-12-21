package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wildandhya/devrun/internal/engine"
)

// Client communicates with a running devrun Control API over its Unix domain socket.
type Client struct {
	socketPath string
	httpClient *http.Client
	streamHTTP *http.Client
}

// NewClient constructs a Control API client for socketPath.
func NewClient(socketPath string) *Client {
	dialFn := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socketPath)
	}
	tr := &http.Transport{DialContext: dialFn}
	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{Transport: tr, Timeout: 10 * time.Second},
		streamHTTP: &http.Client{Transport: tr},
	}
}

func (c *Client) getJSON(path string, out any) error {
	resp, err := c.httpClient.Get("http://devrun" + path)
	if err != nil {
		return fmt.Errorf("cannot connect to devrun daemon (%s): %w", c.socketPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) post(path string) error {
	resp, err := c.httpClient.Post("http://devrun"+path, "application/json", nil)
	if err != nil {
		return fmt.Errorf("cannot connect to devrun daemon (%s): %w", c.socketPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("api error (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *Client) Info() (*InfoResponse, error) {
	var info InfoResponse
	if err := c.getJSON("/v1/info", &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *Client) Processes() ([]engine.ProcessSnapshot, error) {
	var snaps []engine.ProcessSnapshot
	if err := c.getJSON("/v1/processes", &snaps); err != nil {
		return nil, err
	}
	return snaps, nil
}

func (c *Client) Timeline() ([]engine.TimelineEntry, error) {
	var tl []engine.TimelineEntry
	if err := c.getJSON("/v1/timeline", &tl); err != nil {
		return nil, err
	}
	return tl, nil
}

func (c *Client) Logs(q LogsQuery) ([]engine.LogEntry, error) {
	vals := url.Values{}
	if q.Process != "" {
		vals.Set("process", q.Process)
	}
	if q.Tail > 0 {
		vals.Set("tail", strconv.Itoa(q.Tail))
	}
	if q.Level != "" {
		vals.Set("level", q.Level)
	}
	if q.Grep != "" {
		vals.Set("grep", q.Grep)
	}
	path := "/v1/logs"
	if enc := vals.Encode(); enc != "" {
		path += "?" + enc
	}
	var entries []engine.LogEntry
	if err := c.getJSON(path, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (c *Client) StartProcess(name string) error {
	return c.post("/v1/processes/" + url.PathEscape(name) + "/start")
}

func (c *Client) StopProcess(name string) error {
	return c.post("/v1/processes/" + url.PathEscape(name) + "/stop")
}

func (c *Client) RestartProcess(name string) error {
	return c.post("/v1/processes/" + url.PathEscape(name) + "/restart")
}

func (c *Client) ClearLogs(name string) error {
	if name == "" {
		return c.post("/v1/clear-all")
	}
	return c.post("/v1/processes/" + url.PathEscape(name) + "/clear")
}

func (c *Client) RestartAll() error {
	return c.post("/v1/restart-all")
}

func (c *Client) Shutdown() error {
	return c.post("/v1/shutdown")
}

// StreamEvents subscribes to the daemon's SSE event stream until ctx is canceled.
func (c *Client) StreamEvents(ctx context.Context) (<-chan engine.Event, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://devrun/v1/events", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.streamHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to devrun daemon (%s): %w", c.socketPath, err)
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("event stream error: status %d", resp.StatusCode)
	}

	ch := make(chan engine.Event, 256)
	go func() {
		defer resp.Body.Close()
		defer close(ch)

		scanner := bufio.NewScanner(resp.Body)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev engine.Event
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				continue
			}
			select {
			case ch <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}
