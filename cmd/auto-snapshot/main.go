// Command auto-snapshot is an L3 Sidecar plugin for Reims-Go.
//
// It creates automatic snapshots when a VM stops, and exposes manual commands
// to snapshot a VM on demand, list its snapshots, and inspect the retention
// policy. The sidecar talks to the Reims-Go host over Content-Length framed
// JSON-RPC 2.0 on stdin/stdout and depends only on the Go standard library.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pluginID  = "community.tool.auto-snapshot"
	pluginAPI = "1.3.0"
)

// ---------------------------------------------------------------------------
// JSON-RPC wire types
// ---------------------------------------------------------------------------

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type initInfo struct {
	PluginID  string            `json:"pluginId"`
	PluginAPI string            `json:"pluginApi"`
	DataDir   string            `json:"dataDir"`
	Locale    string            `json:"locale"`
	Features  []string          `json:"features,omitempty"`
	L10n      map[string]string `json:"l10nBundle,omitempty"`
}

type commandReq struct {
	Command string `json:"command"`
	Args    struct {
		VM string `json:"vm"`
	} `json:"args"`
}

type vmEvent struct {
	VMName   string `json:"vm_name"`
	DriverID string `json:"driver_id"`
	PID      int    `json:"pid"`
}

type snapshot struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	StateBytes int64  `json:"vm_state_bytes"`
}

type snapshotList struct {
	Snapshots []snapshot `json:"snapshots"`
}

// ---------------------------------------------------------------------------
// Configuration (persisted under the plugin data directory)
// ---------------------------------------------------------------------------

type config struct {
	KeepCount      int    `json:"keepCount"`
	Prefix         string `json:"prefix"`
	AfterStop      bool   `json:"afterStop"`
	NotifyOnSuccess bool  `json:"notifyOnSuccess"`
}

func defaultConfig() *config {
	return &config{
		KeepCount:       5,
		Prefix:          "auto",
		AfterStop:       true,
		NotifyOnSuccess: true,
	}
}

func (s *server) loadConfig() *config {
	cfg := defaultConfig()
	if s.dataDir == "" {
		return cfg
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, "config.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, cfg)
	if cfg.KeepCount < 1 {
		cfg.KeepCount = 5
	}
	if strings.TrimSpace(cfg.Prefix) == "" {
		cfg.Prefix = "auto"
	}
	return cfg
}

// ---------------------------------------------------------------------------
// Sidecar server
// ---------------------------------------------------------------------------

type server struct {
	in      *bufio.Reader
	out     io.Writer
	writeMu sync.Mutex

	mu      sync.Mutex
	dataDir string
	locale  string
	cfg     *config
	nextID  uint64
	pending map[string]chan message
}

func newServer(in io.Reader, out io.Writer) *server {
	return &server{
		in:      bufio.NewReaderSize(in, 64*1024),
		out:     out,
		pending: make(map[string]chan message),
		locale:  "en-US",
		cfg:     defaultConfig(),
	}
}

// Call issues a reverse Host API call to Reims-Go and waits for the reply.
func (s *server) Call(ctx context.Context, method string, params any, out any) error {
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}

	s.mu.Lock()
	s.nextID++
	id := strconv.FormatUint(s.nextID, 10)
	ch := make(chan message, 1)
	s.pending[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()

	if err := s.write(message{
		JSONRPC: "2.0",
		ID:      json.RawMessage(id),
		Method:  method,
		Params:  raw,
	}); err != nil {
		return err
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if out != nil && len(resp.Result) > 0 && string(resp.Result) != "null" {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *server) write(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	frame := fmt.Appendf(nil, "Content-Length: %d\r\n\r\n", len(b))
	frame = append(frame, b...)
	n, err := s.out.Write(frame)
	if err == nil && n != len(frame) {
		return io.ErrShortWrite
	}
	return err
}

func (s *server) respond(id json.RawMessage, result any, re *rpcError) error {
	if len(id) == 0 {
		return nil
	}
	m := message{JSONRPC: "2.0", ID: id, Error: re}
	if re == nil {
		raw, err := json.Marshal(result)
		if err != nil {
			m.Error = &rpcError{Code: -32603, Message: err.Error()}
		} else {
			m.Result = raw
		}
	}
	return s.write(m)
}

func (s *server) Serve(ctx context.Context) error {
	for {
		frame, err := readFrame(s.in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var env message
		if err := json.Unmarshal(frame, &env); err != nil {
			continue
		}

		// Reply to a pending reverse Host API call.
		if env.Method == "" {
			key := strings.TrimSpace(string(env.ID))
			if key != "" {
				s.mu.Lock()
				ch := s.pending[key]
				delete(s.pending, key)
				s.mu.Unlock()
				if ch != nil {
					ch <- env
				}
			}
			continue
		}

		switch env.Method {
		case "plugin/initialize":
			s.handleInitialize(env.Params)
			_ = s.respond(env.ID, map[string]any{
				"pluginApi":    pluginAPI,
				"capabilities": map[string]any{},
			}, nil)

		case "plugin/localeChanged":
			var info initInfo
			_ = json.Unmarshal(env.Params, &info)
			if info.Locale != "" {
				s.mu.Lock()
				s.locale = info.Locale
				s.mu.Unlock()
			}

		case "plugin/shutdown":
			_ = s.respond(env.ID, map[string]any{"ok": true}, nil)
			return nil

		case "command/invoke":
			go s.handleCommand(ctx, env.ID, env.Params)

		default:
			if strings.HasPrefix(env.Method, "hook/") {
				go s.handleHook(ctx, env.Method, env.Params)
				// Observation hooks are fire-and-forget; still answer if the
				// host sent a request id.
				_ = s.respond(env.ID, nil, nil)
			} else {
				_ = s.respond(env.ID, nil, &rpcError{
					Code:    -32601,
					Message: "method not found: " + env.Method,
				})
			}
		}
	}
}

func (s *server) handleInitialize(raw json.RawMessage) {
	var info initInfo
	_ = json.Unmarshal(raw, &info)
	s.mu.Lock()
	s.dataDir = info.DataDir
	if info.Locale != "" {
		s.locale = info.Locale
	}
	s.mu.Unlock()
	s.cfg = s.loadConfig()
}

// ---------------------------------------------------------------------------
// Business logic
// ---------------------------------------------------------------------------

func (s *server) isZh() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.HasPrefix(strings.ToLower(s.locale), "zh")
}

func (s *server) t(zh, en string) string {
	if s.isZh() {
		return zh
	}
	return en
}

func (s *server) notify(ctx context.Context, title, body string) {
	_ = s.Call(ctx, "host/notify", map[string]any{"title": title, "body": body}, nil)
}

func (s *server) snapshotName() string {
	s.mu.Lock()
	prefix := s.cfg.Prefix
	s.mu.Unlock()
	stamp := time.Now().Format("20060102-150405")
	return fmt.Sprintf("%s-%s", prefix, stamp)
}

// createSnapshot creates one snapshot for vm and returns its name.
func (s *server) createSnapshot(ctx context.Context, vm string) (string, error) {
	name := s.snapshotName()
	var res struct {
		OK   bool   `json:"ok"`
		Name string `json:"name"`
	}
	err := s.Call(ctx, "host/vm.snapshot.create", map[string]any{"vm": vm, "name": name}, &res)
	if err != nil {
		return "", err
	}
	return name, nil
}

// listSnapshots returns the snapshots recorded for vm.
func (s *server) listSnapshots(ctx context.Context, vm string) ([]snapshot, error) {
	var list snapshotList
	err := s.Call(ctx, "host/vm.snapshot.list", map[string]any{"vm": vm}, &list)
	if err != nil {
		return nil, err
	}
	return list.Snapshots, nil
}

// autoCount counts snapshots whose name uses this plugin's prefix.
func autoCount(snaps []snapshot, prefix string) int {
	n := 0
	for _, sn := range snaps {
		if strings.HasPrefix(sn.Name, prefix+"-") {
			n++
		}
	}
	return n
}

// checkRetention lists how many automatic snapshots exist and warns when the
// count exceeds the configured retention. The Host API has no snapshot-delete
// method, so old snapshots are cleaned up manually in the Reims-Go UI.
func (s *server) checkRetention(ctx context.Context, vm string) {
	s.mu.Lock()
	keep := s.cfg.KeepCount
	prefix := s.cfg.Prefix
	notify := s.cfg.NotifyOnSuccess
	s.mu.Unlock()

	snaps, err := s.listSnapshots(ctx, vm)
	if err != nil {
		return
	}
	n := autoCount(snaps, prefix)
	if n > keep {
		body := fmt.Sprintf(
			s.t("已有 %d 份自动快照，超过保留上限 %d；当前接口暂不支持自动删除，请在 Reims-Go 界面手动清理旧快照。",
				"You have %d automatic snapshots, above the retention limit of %d. The API cannot delete snapshots yet; remove old ones manually in Reims-Go."),
			n, keep)
		if notify {
			s.notify(ctx, s.t("快照保留提醒", "Snapshot retention notice"), body)
		}
	}
}

func (s *server) handleCommand(ctx context.Context, id json.RawMessage, raw json.RawMessage) {
	var req commandReq
	if err := json.Unmarshal(raw, &req); err != nil {
		_ = s.respond(id, nil, &rpcError{Code: -32602, Message: err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	switch req.Command {
	case "snapshot-now":
		if strings.TrimSpace(req.Args.VM) == "" {
			_ = s.respond(id, nil, &rpcError{Code: -32602, Message: "missing vm"})
			return
		}
		name, err := s.createSnapshot(ctx, req.Args.VM)
		if err != nil {
			s.notify(ctx, s.t("快照创建失败", "Snapshot failed"), err.Error())
			_ = s.respond(id, nil, &rpcError{Code: -32000, Message: err.Error()})
			return
		}
		s.checkRetention(ctx, req.Args.VM)
		s.notify(ctx, s.t("快照已创建", "Snapshot created"),
			fmt.Sprintf(s.t("已为虚拟机「%s」创建快照 %s。", "Snapshot %s created for VM %s."), name, req.Args.VM))
		_ = s.respond(id, map[string]any{"ok": true, "name": name}, nil)

	case "list":
		if strings.TrimSpace(req.Args.VM) == "" {
			_ = s.respond(id, nil, &rpcError{Code: -32602, Message: "missing vm"})
			return
		}
		snaps, err := s.listSnapshots(ctx, req.Args.VM)
		if err != nil {
			_ = s.respond(id, nil, &rpcError{Code: -32000, Message: err.Error()})
			return
		}
		_ = s.respond(id, map[string]any{"snapshots": snaps}, nil)

	case "status":
		s.mu.Lock()
		cfg := *s.cfg
		s.mu.Unlock()
		_ = s.respond(id, map[string]any{
			"pluginId":   pluginID,
			"keepCount":  cfg.KeepCount,
			"prefix":     cfg.Prefix,
			"afterStop":  cfg.AfterStop,
			"notify":     cfg.NotifyOnSuccess,
		}, nil)

	default:
		_ = s.respond(id, nil, &rpcError{
			Code:    -32601,
			Message: "unknown command: " + req.Command,
		})
	}
}

func (s *server) handleHook(ctx context.Context, method string, raw json.RawMessage) {
	// Only the afterStop lifecycle event triggers an automatic snapshot.
	if method != "hook/vm.afterStop" {
		return
	}
	var ev vmEvent
	if err := json.Unmarshal(raw, &ev); err != nil || strings.TrimSpace(ev.VMName) == "" {
		return
	}

	s.mu.Lock()
	afterStop := s.cfg.AfterStop
	notify := s.cfg.NotifyOnSuccess
	s.mu.Unlock()
	if !afterStop {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	name, err := s.createSnapshot(ctx, ev.VMName)
	if err != nil {
		if notify {
			s.notify(ctx, s.t("自动快照失败", "Automatic snapshot failed"),
				fmt.Sprintf(s.t("虚拟机「%s」关机后自动快照失败：%s", "Automatic snapshot after stopping %s failed: %s"), ev.VMName, err.Error()))
		}
		return
	}
	s.checkRetention(ctx, ev.VMName)
	if notify {
		s.notify(ctx, s.t("自动快照已创建", "Automatic snapshot created"),
			fmt.Sprintf(s.t("虚拟机「%s」关机后已创建快照 %s。", "Snapshot %s created after stopping VM %s."), ev.VMName, name))
	}
}

// ---------------------------------------------------------------------------
// Frame reader
// ---------------------------------------------------------------------------

func readFrame(in *bufio.Reader) ([]byte, error) {
	size := -1
	for lines := 0; lines < 64; lines++ {
		line, err := in.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && (lines > 0 || len(line) > 0) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		header := strings.TrimRight(strings.TrimSpace(line), "\r")
		if header == "" {
			if size < 0 {
				return nil, errors.New("missing Content-Length header")
			}
			body := make([]byte, size)
			if _, err := io.ReadFull(in, body); err != nil {
				return nil, err
			}
			return body, nil
		}
		name, value, ok := strings.Cut(header, ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n <= 0 || size != -1 {
				return nil, errors.New("invalid Content-Length header")
			}
			size = n
		}
	}
	return nil, errors.New("too many JSON-RPC headers")
}

func main() {
	srv := newServer(os.Stdin, os.Stdout)
	if err := srv.Serve(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "auto-snapshot sidecar exited:", err)
		os.Exit(1)
	}
}
