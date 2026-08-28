package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agent-handoff/internal/model"
	"agent-handoff/internal/session"
)

type Thread struct {
	ID          string `json:"id"`
	SessionID   string `json:"sessionId,omitempty"`
	Name        string `json:"name,omitempty"`
	Path        string `json:"path,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
	HistoryMode string `json:"historyMode,omitempty"`
}

type Turn struct {
	ID string `json:"id"`
}

type Client struct {
	CodexPath string
	Harness   model.AgentHarness
}

type appServer struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	reader *bufio.Reader
}

var _ session.Discoverer = Client{}

func NewClient() (Client, error) {
	path, err := ResolvePath()
	if err != nil {
		return Client{}, err
	}
	return Client{CodexPath: path, Harness: model.AgentHarnessCodexDesktop}, nil
}

func (c Client) Discover(ctx context.Context, cwd string, limit int) ([]session.Session, error) {
	threads, err := c.ListThreads(ctx, cwd, limit)
	if err != nil {
		return nil, err
	}

	sessions := make([]session.Session, 0, len(threads))
	for _, thread := range threads {
		sessions = append(sessions, session.Session{
			ID:          thread.ID,
			Name:        thread.Name,
			Harness:     model.AgentHarnessCodexDesktop,
			SessionPath: thread.Path,
			CWD:         thread.CWD,
			UpdatedAt:   unixSeconds(thread.UpdatedAt),
		})
	}
	return sessions, nil
}

// FindThreadByName selects a uniquely named Codex thread. Names are matched
// exactly because fuzzy matching could export the wrong conversation.
func FindThreadByName(threads []Thread, name string) (Thread, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Thread{}, errors.New("Codex session name is empty")
	}
	var matches []Thread
	for _, thread := range threads {
		if thread.Name == name {
			matches = append(matches, thread)
		}
	}
	switch len(matches) {
	case 0:
		return Thread{}, fmt.Errorf("Codex session name %q was not found", name)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			ids = append(ids, match.ID)
		}
		return Thread{}, fmt.Errorf("Codex session name %q is ambiguous; matching thread IDs: %s", name, strings.Join(ids, ", "))
	}
}

func unixSeconds(milliseconds int64) time.Time {
	if milliseconds == 0 {
		return time.Time{}
	}
	return time.UnixMilli(milliseconds).UTC()
}

func (c Client) ListThreads(ctx context.Context, cwd string, limit int) ([]Thread, error) {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("get working directory: %w", err)
		}
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, fmt.Errorf("resolve working directory: %w", err)
	}
	if limit <= 0 {
		limit = 20
	}

	server, err := c.startServer(ctx)
	if err != nil {
		return nil, err
	}
	defer server.Close()

	var result threadListResult
	if err := rpcCallResult(ctx, server.stdin, server.reader, 2, "thread/list", map[string]any{
		"limit":    limit,
		"cwd":      cwd,
		"archived": false,
	}, &result); err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	return result.Data, nil
}

// FindThread selects a listed Codex thread by either its thread ID or its
// underlying session ID. The list call remains separate so callers can apply
// their own cwd and limit policy before selecting a session to export.
func FindThread(threads []Thread, id string) (Thread, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Thread{}, errors.New("Codex session id is empty")
	}
	for _, thread := range threads {
		if thread.ID == id || thread.SessionID == id {
			return thread, nil
		}
	}
	return Thread{}, fmt.Errorf("Codex session %q was not found", id)
}

// StartAndInject creates a new thread and appends all captured items to it.
// This is intentionally a complete replay for the first MVP.
func (c Client) StartAndInject(ctx context.Context, cwd string, items []json.RawMessage) (Thread, error) {
	thread, server, err := c.startThreadAndInject(ctx, cwd, items)
	if err != nil {
		return Thread{}, err
	}
	defer server.Close()
	return thread, nil
}

// StartAndInjectAndTurn restores items and creates one real, user-visible turn.
// The turn is used to make the restored context available to the agent and to
// give clients such as Desktop a normal turn record to display.
func (c Client) StartAndInjectAndTurn(ctx context.Context, cwd string, items []json.RawMessage, prompt string) (Thread, error) {
	thread, server, err := c.startThreadAndInject(ctx, cwd, items)
	if err != nil {
		return Thread{}, err
	}
	defer server.Close()

	if err := startTurnAndWait(ctx, server.stdin, server.reader, 4, thread.ID, prompt); err != nil {
		return Thread{}, fmt.Errorf("start restore turn: %w", err)
	}
	return thread, nil
}

func (c Client) startThreadAndInject(ctx context.Context, cwd string, items []json.RawMessage) (Thread, *appServer, error) {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return Thread{}, nil, fmt.Errorf("get working directory: %w", err)
		}
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return Thread{}, nil, fmt.Errorf("resolve working directory: %w", err)
	}
	if len(items) == 0 {
		return Thread{}, nil, errors.New("items are empty")
	}

	server, err := c.startServer(ctx)
	if err != nil {
		return Thread{}, nil, err
	}

	var startResult threadStartResult
	if err := rpcCallResult(ctx, server.stdin, server.reader, 2, "thread/start", map[string]any{
		"cwd": cwd,
	}, &startResult); err != nil {
		server.Close()
		return Thread{}, nil, fmt.Errorf("start thread: %w", err)
	}
	if startResult.Thread.ID == "" {
		server.Close()
		return Thread{}, nil, errors.New("start thread returned an empty thread id")
	}

	if err := rpcCall(ctx, server.stdin, server.reader, 3, "thread/inject_items", map[string]any{
		"threadId": startResult.Thread.ID,
		"items":    items,
	}); err != nil {
		server.Close()
		return Thread{}, nil, fmt.Errorf("inject items: %w", err)
	}
	return startResult.Thread, server, nil
}

func (c Client) startServer(ctx context.Context) (*appServer, error) {
	if c.CodexPath == "" {
		return nil, errors.New("codex executable path is empty")
	}

	cmd := exec.CommandContext(ctx, c.CodexPath, "app-server", "--stdio")
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open app-server stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("open app-server stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start app-server: %w", err)
	}

	server := &appServer{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		reader: bufio.NewReader(stdout),
	}
	if err := rpcCall(ctx, server.stdin, server.reader, 1, "initialize", map[string]any{
		"clientInfo": map[string]string{
			"name":    "agent_handoff",
			"title":   "Agent Handoff",
			"version": "0.1.0",
		},
	}); err != nil {
		server.Close()
		return nil, fmt.Errorf("initialize app-server: %w", err)
	}
	if err := writeRPC(server.stdin, rpcNotification{Method: "initialized", Params: map[string]any{}}); err != nil {
		server.Close()
		return nil, fmt.Errorf("send initialized notification: %w", err)
	}
	return server, nil
}

func (s *appServer) Close() {
	_ = s.stdin.Close()
	_ = s.stdout.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
}

type rpcRequest struct {
	Method string `json:"method"`
	ID     int    `json:"id,omitempty"`
	Params any    `json:"params,omitempty"`
}

type rpcNotification struct {
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type rpcResponse struct {
	ID     *int            `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type threadListResult struct {
	Data []Thread `json:"data"`
}

type threadStartResult struct {
	Thread Thread `json:"thread"`
}

type turnStartResult struct {
	Turn Turn `json:"turn"`
}

type rpcMessage struct {
	ID     *int            `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Params json.RawMessage `json:"params"`
	Error  *rpcError       `json:"error,omitempty"`
}

func startTurnAndWait(ctx context.Context, stdin io.Writer, reader *bufio.Reader, id int, threadID, prompt string) error {
	if strings.TrimSpace(threadID) == "" {
		return errors.New("thread id is empty")
	}
	if strings.TrimSpace(prompt) == "" {
		return errors.New("turn prompt is empty")
	}
	if err := writeRPC(stdin, rpcRequest{
		Method: "turn/start",
		ID:     id,
		Params: map[string]any{
			"threadId": threadID,
			"input": []map[string]string{{
				"type": "text",
				"text": prompt,
			}},
		},
	}); err != nil {
		return err
	}

	turnStarted := false
	turnCompleted := false
	for {
		line, err := readLine(ctx, reader)
		if err != nil {
			return err
		}
		var message rpcMessage
		if err := json.Unmarshal(line, &message); err != nil {
			continue
		}

		if message.ID != nil && *message.ID == id {
			if message.Error != nil {
				return fmt.Errorf("RPC %d: %s", message.Error.Code, message.Error.Message)
			}
			var result turnStartResult
			if err := json.Unmarshal(message.Result, &result); err != nil {
				return fmt.Errorf("decode turn/start response: %w", err)
			}
			if result.Turn.ID == "" {
				return errors.New("turn/start returned an empty turn id")
			}
			turnStarted = true
			if turnCompleted {
				return nil
			}
			continue
		}

		if message.Method == "turn/completed" {
			turnCompleted = true
			if turnStarted {
				return nil
			}
		}
	}
}

func rpcCall(ctx context.Context, stdin io.Writer, reader *bufio.Reader, id int, method string, params any) error {
	var ignored json.RawMessage
	return rpcCallResult(ctx, stdin, reader, id, method, params, &ignored)
}

func rpcCallResult(ctx context.Context, stdin io.Writer, reader *bufio.Reader, id int, method string, params any, result any) error {
	if err := writeRPC(stdin, rpcRequest{Method: method, ID: id, Params: params}); err != nil {
		return err
	}
	for {
		line, err := readLine(ctx, reader)
		if err != nil {
			return err
		}
		var response rpcResponse
		if err := json.Unmarshal(line, &response); err != nil {
			continue
		}
		if response.ID == nil || *response.ID != id {
			continue
		}
		if response.Error != nil {
			return fmt.Errorf("RPC %d: %s", response.Error.Code, response.Error.Message)
		}
		if result == nil || len(response.Result) == 0 {
			return nil
		}
		if err := json.Unmarshal(response.Result, result); err != nil {
			return fmt.Errorf("decode %s response: %w", method, err)
		}
		return nil
	}
}

func writeRPC(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

func readLine(ctx context.Context, reader *bufio.Reader) ([]byte, error) {
	lineCh := make(chan struct {
		line []byte
		err  error
	}, 1)
	go func() {
		line, err := reader.ReadBytes('\n')
		lineCh <- struct {
			line []byte
			err  error
		}{line: line, err: err}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-lineCh:
		if len(result.line) == 0 && result.err == io.EOF {
			return nil, io.EOF
		}
		return []byte(strings.TrimSpace(string(result.line))), result.err
	}
}

func ParseID(value string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(value))
}
