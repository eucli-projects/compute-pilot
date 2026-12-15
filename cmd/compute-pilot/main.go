package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"compute-pilot/internal/config"
	"compute-pilot/internal/paths"
	"compute-pilot/internal/protocol"
)

const cliVersion = protocol.ServerVersion

type globalOpts struct {
	JSONOut     bool
	ShowVersion bool
	ServerURL   string
	APIKey      string
	DataDir     string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, rest, code := parseGlobal(args, stdout, stderr)
	if code >= 0 {
		return code
	}
	if opts.ShowVersion {
		return emitResult(stdout, opts.JSONOut, map[string]string{"version": cliVersion}, fmt.Sprintf("compute-pilot %s", cliVersion))
	}
	if len(rest) == 0 {
		printRootHelp(stdout)
		return protocol.ExitOK
	}

	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "-h", "--help", "help":
		printRootHelp(stdout)
		return protocol.ExitOK
	case "-V", "--version", "version":
		return emitResult(stdout, opts.JSONOut, map[string]string{"version": cliVersion}, fmt.Sprintf("compute-pilot %s", cliVersion))
	}

	layout, err := paths.Resolve(opts.DataDir)
	if err != nil {
		return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "PATH_ERROR", err.Error())
	}

	if sub == "config" {
		return cmdConfig(subArgs, layout, opts, stdout, stderr)
	}

	cliCfg, err := config.LoadCLIConfig(layout.CLIConfigFile)
	if err != nil {
		return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "CONFIG_ERROR", err.Error())
	}
	if strings.TrimSpace(opts.ServerURL) != "" {
		cliCfg.ServerURL = opts.ServerURL
	}
	if strings.TrimSpace(opts.APIKey) != "" {
		cliCfg.APIKey = opts.APIKey
	}

	client := newAPIClient(cliCfg)
	switch sub {
	case "guide":
		return cmdGuide(client, subArgs, opts, stdout, stderr)
	case "ping":
		return cmdPing(client, opts, stdout, stderr)
	case "plugins":
		return cmdPlugins(client, opts, stdout, stderr)
	case "instances", "status":
		return cmdInstances(client, opts, stdout, stderr)
	case "start":
		return cmdStart(client, subArgs, opts, stdout, stderr)
	case "stop":
		return cmdStop(client, subArgs, opts, stdout, stderr)
	case "action":
		return cmdAction(client, subArgs, stdin, opts, stdout, stderr)
	case "plugin-api", "api":
		return cmdPluginAPI(client, subArgs, stdin, opts, stdout, stderr)
	case "usage":
		return cmdSimpleAction(client, "usage", subArgs, opts, stdout, stderr)
	case "rescue":
		return cmdSimpleAction(client, "rescue", subArgs, opts, stdout, stderr)
	case "drive-scan":
		return cmdSimpleAction(client, "drive-scan", subArgs, opts, stdout, stderr)
	case "gen":
		return cmdGen(client, subArgs, stdin, opts, stdout, stderr)
	case "run-workflow":
		return cmdRunWorkflow(client, subArgs, stdin, opts, stdout, stderr)
	case "build-assets":
		return cmdBuildAssets(client, subArgs, opts, stdout, stderr)
	default:
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "UNKNOWN_COMMAND", fmt.Sprintf("unknown command %q (run 'compute-pilot --help')", sub))
	}
}

func parseGlobal(args []string, stdout, stderr io.Writer) (globalOpts, []string, int) {
	fs := flag.NewFlagSet("compute-pilot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts globalOpts
	fs.BoolVar(&opts.JSONOut, "json", false, "Output structured JSON")
	fs.BoolVar(&opts.ShowVersion, "version", false, "Print CLI version")
	fs.BoolVar(&opts.ShowVersion, "V", false, "Print CLI version")
	fs.StringVar(&opts.ServerURL, "server", "", "Override control daemon URL")
	fs.StringVar(&opts.APIKey, "api-key", "", "Override control daemon API key")
	fs.StringVar(&opts.DataDir, "data-dir", "", "Override portable data directory")
	fs.Usage = func() { printRootHelp(stdout) }

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, nil, protocol.ExitOK
		}
		return opts, nil, protocol.ExitUsage
	}
	return opts, fs.Args(), -1
}

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `compute-pilot - Thin CLI for compute-pilotd microkernel plugin host

Usage:
  compute-pilot [global flags] <command> [args]

Global Flags:
  --json               Output structured JSON
  -V, --version        Print CLI version
  --server <url>       Override control daemon URL
  --api-key <key>      Override control daemon API key
  --data-dir <dir>     Override portable data directory

Commands:
  ping                 Probe compute-pilotd reachability
  plugins              List installed vertical scenario plugins
  instances (status)   Show all active instances across installed plugins
  start                Start an instance on a scenario plugin
  stop                 Stop a running instance (or all instances)
  action               Invoke any plugin action (action <name> [--plugin ...] [--params-json|--params-file])
  plugin-api (api)     Forward a generic HTTP/JSON request to any plugin's private route (/api/plugins/<id>/<path>)
  gen                  Shortcut for plugin action 'generate'
  run-workflow         Shortcut for plugin action 'run-workflow'
  usage                Shortcut for plugin action 'usage'
  rescue               Shortcut for plugin action 'rescue'
  drive-scan           Shortcut for plugin action 'drive-scan'
  build-assets         Shortcut for plugin action 'build-assets'
  config               Manage local CLI connection settings (show | set | reset)
  guide [topic]        Fetch live guide from compute-pilotd & plugins ([list|<topic>] [--plugin <id>])
  version              Print CLI version`)
}

func cmdGuide(c *apiClient, args []string, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("guide", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var pluginID string
	fs.StringVar(&pluginID, "plugin", "", "Filter guide catalog or resolve topic within a specific plugin")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: compute-pilot guide [--plugin <id>] [list | <topic> | <plugin_id>/<topic>]")
	}
	reordered := reorderFlagsFirst(args, map[string]bool{"plugin": true})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return protocol.ExitOK
		}
		return protocol.ExitUsage
	}

	topic := ""
	if fs.NArg() > 0 {
		topic = strings.Trim(strings.TrimSpace(fs.Arg(0)), "/")
	}

	q := url.Values{}
	if pid := strings.TrimSpace(pluginID); pid != "" {
		q.Set("plugin", pid)
	}
	querySuffix := ""
	if encoded := q.Encode(); encoded != "" {
		querySuffix = "?" + encoded
	}

	if topic == "" || strings.EqualFold(topic, "list") {
		var idx protocol.GuideIndexResponse
		code, err := c.doJSON(false, http.MethodGet, "/api/guide"+querySuffix, nil, &idx)
		if err != nil {
			if code == protocol.ExitUnavailable {
				hint := fmt.Sprintf("%s\n提示：指南由常驻服务端 compute-pilotd 与已安装场景插件实时提供。请先启动桌面端或 compute-pilotd，并用 `compute-pilot config set --server <URL> --api-key <KEY>` 配置直连后重试。", err.Error())
				return emitError(stderr, opts.JSONOut, code, "UNAVAILABLE", hint)
			}
			return emitError(stderr, opts.JSONOut, code, "GUIDE_ERROR", err.Error())
		}
		md := strings.TrimSpace(idx.Markdown)
		if md == "" {
			var lines []string
			lines = append(lines, "Available guide topics:")
			for _, t := range idx.Topics {
				lines = append(lines, fmt.Sprintf("  %s  %s", t.ID, t.Title))
			}
			md = strings.Join(lines, "\n")
		}
		return emitResult(stdout, opts.JSONOut, idx, md)
	}

	segs := strings.Split(topic, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	reqPath := "/api/guide/" + strings.Join(segs, "/") + querySuffix

	var art protocol.GuideArticleResponse
	code, err := c.doJSON(false, http.MethodGet, reqPath, nil, &art)
	if err != nil {
		if code == protocol.ExitUnavailable {
			hint := fmt.Sprintf("%s\n提示：指南由常驻服务端 compute-pilotd 与已安装场景插件实时提供。请先启动桌面端或 compute-pilotd 后重试。", err.Error())
			return emitError(stderr, opts.JSONOut, code, "UNAVAILABLE", hint)
		}
		return emitError(stderr, opts.JSONOut, code, "GUIDE_ERROR", err.Error())
	}
	return emitResult(stdout, opts.JSONOut, art, strings.TrimSpace(art.Content))
}

func cmdConfig(args []string, layout paths.Layout, opts globalOpts, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: compute-pilot config <show|set|reset>")
		return protocol.ExitUsage
	}
	switch args[0] {
	case "show":
		cfg, err := config.LoadCLIConfig(layout.CLIConfigFile)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "CONFIG_ERROR", err.Error())
		}
		return emitResult(stdout, opts.JSONOut, map[string]any{
			"config_file": layout.CLIConfigFile,
			"server_url":  cfg.ServerURL,
			"api_key_set": cfg.APIKey != "",
		}, fmt.Sprintf("Config: %s\nServer: %s\nAPI Key Set: %v", layout.CLIConfigFile, cfg.ServerURL, cfg.APIKey != ""))
	case "set":
		fs := flag.NewFlagSet("config set", flag.ContinueOnError)
		fs.SetOutput(stderr)
		srv := fs.String("server", "", "Control daemon URL")
		key := fs.String("api-key", "", "Control daemon API key")
		clearKey := fs.Bool("clear-api-key", false, "Clear saved API key")
		if err := fs.Parse(args[1:]); err != nil {
			return protocol.ExitUsage
		}
		cfg, err := config.LoadCLIConfig(layout.CLIConfigFile)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "CONFIG_ERROR", err.Error())
		}
		if strings.TrimSpace(*srv) != "" {
			cfg.ServerURL = strings.TrimSpace(*srv)
		}
		if *clearKey {
			cfg.APIKey = ""
		} else if *key != "" {
			cfg.APIKey = *key
		}
		if err := config.SaveCLIConfig(layout.CLIConfigFile, cfg); err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "CONFIG_ERROR", err.Error())
		}
		return emitResult(stdout, opts.JSONOut, map[string]any{"saved": true, "server_url": cfg.ServerURL}, fmt.Sprintf("Saved CLI config (server=%s)", cfg.ServerURL))
	case "reset":
		cfg := config.DefaultCLIConfig()
		if err := config.SaveCLIConfig(layout.CLIConfigFile, cfg); err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitRuntime, "CONFIG_ERROR", err.Error())
		}
		return emitResult(stdout, opts.JSONOut, map[string]any{"reset": true, "server_url": cfg.ServerURL}, "CLI config reset to defaults")
	default:
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "USAGE", "use: compute-pilot config <show|set|reset>")
	}
}

type apiClient struct {
	baseURL string
	apiKey  string
	short   *http.Client
	long    *http.Client
}

func newAPIClient(cfg config.CLIConfig) *apiClient {
	return &apiClient{
		baseURL: strings.TrimRight(cfg.ServerURL, "/"),
		apiKey:  cfg.APIKey,
		short:   &http.Client{Timeout: protocol.ShortControlTimeout},
		long:    &http.Client{Timeout: 0},
	}
}

func (c *apiClient) doJSON(useLong bool, method, p string, reqBody any, respOut any) (int, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return protocol.ExitRuntime, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.baseURL+p, bodyReader)
	if err != nil {
		return protocol.ExitRuntime, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set(protocol.HeaderAPIKey, c.apiKey)
	}
	httpCli := c.short
	if useLong {
		httpCli = c.long
	}
	resp, err := httpCli.Do(req)
	if err != nil {
		return protocol.ExitUnavailable, fmt.Errorf("control daemon unreachable at %s (start compute-pilotd explicitly): %w", c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return protocol.ExitRuntime, err
	}
	if resp.StatusCode >= 400 {
		var errResp protocol.ErrorResponse
		if json.Unmarshal(raw, &errResp) == nil && errResp.Message != "" {
			return protocol.ExitRuntime, fmt.Errorf("[%s] %s", errResp.Code, errResp.Message)
		}
		return protocol.ExitRuntime, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if respOut != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, respOut); err != nil {
			return protocol.ExitRuntime, fmt.Errorf("decode response: %w", err)
		}
	}
	return protocol.ExitOK, nil
}

func cmdPing(c *apiClient, opts globalOpts, stdout, stderr io.Writer) int {
	var out map[string]any
	start := time.Now()
	code, err := c.doJSON(false, http.MethodGet, "/api/health", nil, &out)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "UNAVAILABLE", err.Error())
	}
	ms := time.Since(start).Milliseconds()
	out["latency_ms"] = ms
	out["server_url"] = c.baseURL
	return emitResult(stdout, opts.JSONOut, out, fmt.Sprintf("OK (%s, %dms)", c.baseURL, ms))
}

func cmdPlugins(c *apiClient, opts globalOpts, stdout, stderr io.Writer) int {
	var resp protocol.PluginsResponse
	code, err := c.doJSON(false, http.MethodGet, "/api/plugins", nil, &resp)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "PLUGINS_ERROR", err.Error())
	}
	lines := []string{fmt.Sprintf("Installed Plugins (default=%s):", resp.DefaultPlugin)}
	for _, p := range resp.Plugins {
		lines = append(lines, fmt.Sprintf("  - %s (%s v%s) actions=[%s] ui=%v", p.ID, p.Name, p.Version, strings.Join(p.Actions, ","), p.HasUI))
	}
	return emitResult(stdout, opts.JSONOut, resp, strings.Join(lines, "\n"))
}

func cmdInstances(c *apiClient, opts globalOpts, stdout, stderr io.Writer) int {
	var resp protocol.InstancesResponse
	code, err := c.doJSON(false, http.MethodGet, "/api/instances", nil, &resp)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "INSTANCES_ERROR", err.Error())
	}
	if len(resp.Instances) == 0 {
		return emitResult(stdout, opts.JSONOut, resp, "No active instances.")
	}
	lines := []string{fmt.Sprintf("Active Instances (%d):", resp.ActiveCount)}
	for _, inst := range resp.Instances {
		var metrics []string
		for _, m := range inst.Metrics {
			metrics = append(metrics, m.Label+"="+m.Value)
		}
		lines = append(lines, fmt.Sprintf("  [%s/%s] %s | url=%s | %s", inst.PluginID, inst.ID, inst.State, inst.AccessURL, strings.Join(metrics, " ")))
	}
	return emitResult(stdout, opts.JSONOut, resp, strings.Join(lines, "\n"))
}

func cmdStart(c *apiClient, args []string, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var pluginID, instID, profile, version, hardware, gpuAlias, modelsCSV, paramsJSON string
	var port int
	var skipAssets, highMem bool
	fs.StringVar(&pluginID, "plugin", "", "Target scenario plugin ID")
	fs.StringVar(&instID, "instance", "", "Optional explicit instance ID")
	fs.StringVar(&profile, "profile", "", "Profile name")
	fs.StringVar(&version, "version", "", "Bundle version")
	fs.StringVar(&hardware, "hardware", "", "Hardware accelerator (T4, L4, A100, G4, H100, V5E1, V6E1, CPU)")
	fs.StringVar(&gpuAlias, "gpu", "", "Alias for --hardware")
	fs.BoolVar(&highMem, "high-mem", false, "Request high-RAM machine shape where supported")
	fs.IntVar(&port, "port", 0, "Optional explicit local port")
	fs.StringVar(&modelsCSV, "models", "", "Comma-separated model filenames")
	fs.BoolVar(&skipAssets, "skip-assets", false, "Skip pulling remote assets")
	fs.StringVar(&paramsJSON, "params-json", "", "Raw JSON params passed directly to plugin")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	if strings.TrimSpace(hardware) == "" && strings.TrimSpace(gpuAlias) != "" {
		hardware = strings.TrimSpace(gpuAlias)
	}
	var rawParams json.RawMessage
	if strings.TrimSpace(paramsJSON) != "" {
		rawParams = json.RawMessage(paramsJSON)
	} else {
		m := map[string]any{
			"profile":     profile,
			"version":     version,
			"hardware":    hardware,
			"high_mem":    highMem,
			"local_port":  port,
			"skip_assets": skipAssets,
		}
		if strings.TrimSpace(modelsCSV) != "" {
			var list []string
			for _, part := range strings.Split(modelsCSV, ",") {
				if s := strings.TrimSpace(part); s != "" {
					list = append(list, s)
				}
			}
			m["selected_models"] = list
		}
		rawParams, _ = json.Marshal(m)
	}
	var inst protocol.InstanceSummary
	code, err := c.doJSON(true, http.MethodPost, "/api/start", protocol.StartRequest{
		PluginID:   pluginID,
		InstanceID: instID,
		Params:     rawParams,
	}, &inst)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "START_ERROR", err.Error())
	}
	return emitResult(stdout, opts.JSONOut, inst, fmt.Sprintf("Ready: plugin=%s id=%s url=%s", inst.PluginID, inst.ID, inst.AccessURL))
}

func cmdStop(c *apiClient, args []string, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pluginID := fs.String("plugin", "", "Optional plugin ID")
	instID := fs.String("instance", "", "Instance ID to stop (empty or 'all' stops all)")
	reason := fs.String("reason", "manual_cli_stop", "Stop reason")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	var resp protocol.InstancesResponse
	code, err := c.doJSON(true, http.MethodPost, "/api/stop", protocol.StopRequest{
		PluginID:   *pluginID,
		InstanceID: *instID,
		Reason:     *reason,
	}, &resp)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "STOP_ERROR", err.Error())
	}
	return emitResult(stdout, opts.JSONOut, resp, fmt.Sprintf("Stopped (remaining active: %d)", resp.ActiveCount))
}

func cmdSimpleAction(c *apiClient, actionName string, args []string, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(actionName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	pluginID := fs.String("plugin", "", "Plugin ID")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	return invokeAction(c, actionName, protocol.ActionRequest{PluginID: *pluginID}, opts, stdout, stderr)
}

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }
func (m *multiStringFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

// reorderFlagsFirst allows positional args (like <path>) to appear before or after flags.
func reorderFlagsFirst(args []string, valueFlags map[string]bool) []string {
	var flagsOut, posOut []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posOut = append(posOut, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flagsOut = append(flagsOut, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flagsOut = append(flagsOut, args[i])
			}
		} else {
			posOut = append(posOut, a)
		}
	}
	return append(flagsOut, posOut...)
}

func (c *apiClient) doRaw(useLong bool, method, p string, rawBody []byte) (int, []byte, error) {
	var bodyReader io.Reader
	if len(rawBody) > 0 {
		bodyReader = bytes.NewReader(rawBody)
	}
	req, err := http.NewRequest(method, c.baseURL+p, bodyReader)
	if err != nil {
		return protocol.ExitRuntime, nil, err
	}
	if len(rawBody) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set(protocol.HeaderAPIKey, c.apiKey)
	}
	httpCli := c.short
	if useLong {
		httpCli = c.long
	}
	resp, err := httpCli.Do(req)
	if err != nil {
		return protocol.ExitUnavailable, nil, fmt.Errorf("control daemon unreachable at %s (start compute-pilotd explicitly): %w", c.baseURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return protocol.ExitRuntime, nil, err
	}
	if resp.StatusCode >= 400 {
		var errResp protocol.ErrorResponse
		if json.Unmarshal(raw, &errResp) == nil && errResp.Message != "" {
			codeStr := errResp.Code
			if codeStr == "" {
				codeStr = fmt.Sprintf("HTTP_%d", resp.StatusCode)
			}
			return protocol.ExitRuntime, raw, fmt.Errorf("[%s] %s", codeStr, errResp.Message)
		}
		var msgOnly struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &msgOnly) == nil && msgOnly.Message != "" {
			return protocol.ExitRuntime, raw, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msgOnly.Message)
		}
		return protocol.ExitRuntime, raw, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return protocol.ExitOK, raw, nil
}

func resolveTargetPlugin(c *apiClient, explicit string) (string, int, error) {
	if id := strings.TrimSpace(explicit); id != "" {
		return id, protocol.ExitOK, nil
	}
	var resp protocol.PluginsResponse
	code, err := c.doJSON(false, http.MethodGet, "/api/plugins", nil, &resp)
	if err != nil {
		return "", code, err
	}
	if def := strings.TrimSpace(resp.DefaultPlugin); def != "" {
		return def, protocol.ExitOK, nil
	}
	if len(resp.Plugins) == 1 {
		return resp.Plugins[0].ID, protocol.ExitOK, nil
	}
	return "", protocol.ExitUsage, fmt.Errorf("specify --plugin <id> (installed: %d)", len(resp.Plugins))
}

func cmdPluginAPI(c *apiClient, args []string, stdin io.Reader, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("plugin-api", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var pluginID, method, routePath, bodyJSON, bodyFile string
	var queries multiStringFlag
	var longTimeout bool
	fs.StringVar(&pluginID, "plugin", "", "Target plugin ID (defaults to server default_plugin)")
	fs.StringVar(&method, "method", "", "HTTP method (GET, POST, PUT, PATCH, DELETE; defaults to GET, or POST when body is given)")
	fs.StringVar(&method, "X", "", "Alias for --method")
	fs.StringVar(&routePath, "path", "", "Plugin route subpath (e.g. /models, /prefs)")
	fs.StringVar(&bodyJSON, "body-json", "", "Inline JSON request body")
	fs.StringVar(&bodyFile, "body-file", "", "Read JSON request body from file or '-' (stdin)")
	fs.Var(&queries, "query", "Query parameter key=value (repeatable)")
	fs.BoolVar(&longTimeout, "long", false, "Use extended timeout for long-running plugin routes")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: compute-pilot plugin-api [--plugin <id>] [--method GET|POST|PUT|PATCH|DELETE] [--query k=v] [--body-json <json>|--body-file <path|->] <path>")
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"plugin": true, "method": true, "X": true, "path": true, "body-json": true, "body-file": true, "query": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return protocol.ExitOK
		}
		return protocol.ExitUsage
	}
	if strings.TrimSpace(routePath) == "" && fs.NArg() > 0 {
		routePath = strings.TrimSpace(fs.Arg(0))
	}
	if routePath == "" {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "MISSING_PATH", "usage: compute-pilot plugin-api [--plugin <id>] [--method ...] [--body-json|--body-file] <path>")
	}
	if strings.Contains(routePath, "..") {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_PATH", "plugin route path must not contain '..'")
	}

	if bodyFile != "" {
		raw, err := readTextArg(bodyFile, stdin)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "READ_BODY_FAILED", err.Error())
		}
		bodyJSON = raw
	}
	var rawBody []byte
	if strings.TrimSpace(bodyJSON) != "" {
		if !json.Valid([]byte(bodyJSON)) {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_JSON", "request body must be valid JSON")
		}
		rawBody = []byte(strings.TrimSpace(bodyJSON))
	}

	httpMethod := strings.ToUpper(strings.TrimSpace(method))
	if httpMethod == "" {
		if len(rawBody) > 0 {
			httpMethod = http.MethodPost
		} else {
			httpMethod = http.MethodGet
		}
	}
	switch httpMethod {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_METHOD", fmt.Sprintf("unsupported HTTP method %q", httpMethod))
	}

	targetPlugin, pCode, err := resolveTargetPlugin(c, pluginID)
	if err != nil {
		return emitError(stderr, opts.JSONOut, pCode, "PLUGIN_RESOLVE_FAILED", err.Error())
	}

	if !strings.HasPrefix(routePath, "/") {
		routePath = "/" + routePath
	}
	parsedRoute, err := url.Parse(routePath)
	if err != nil || parsedRoute.IsAbs() {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_PATH", "path must be a relative plugin route like /models")
	}
	q := parsedRoute.Query()
	for _, kv := range queries {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_QUERY", fmt.Sprintf("invalid --query %q (expected key=value)", kv))
		}
		q.Add(strings.TrimSpace(k), v)
	}
	fullPath := "/api/plugins/" + url.PathEscape(targetPlugin) + parsedRoute.Path
	if encodedQ := q.Encode(); encodedQ != "" {
		fullPath += "?" + encodedQ
	}

	code, rawResp, err := c.doRaw(longTimeout, httpMethod, fullPath, rawBody)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "PLUGIN_API_ERROR", err.Error())
	}

	trimmed := bytes.TrimSpace(rawResp)
	if len(trimmed) == 0 {
		return emitResult(stdout, opts.JSONOut, map[string]any{"ok": true}, "OK")
	}
	var parsed any
	if json.Unmarshal(trimmed, &parsed) == nil {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(parsed)
		return protocol.ExitOK
	}
	if opts.JSONOut {
		return emitResult(stdout, true, map[string]any{"body": string(trimmed)}, "")
	}
	_, _ = fmt.Fprintln(stdout, string(trimmed))
	return protocol.ExitOK
}

func cmdAction(c *apiClient, args []string, stdin io.Reader, opts globalOpts, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "MISSING_ACTION", "usage: compute-pilot action <name> [--plugin ...] [--params-json|--params-file]")
	}
	actionName := strings.TrimSpace(args[0])
	fs := flag.NewFlagSet("action", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var req protocol.ActionRequest
	var paramsJSON, paramsFile string
	fs.StringVar(&req.PluginID, "plugin", "", "Plugin ID")
	fs.StringVar(&req.InstanceID, "instance", "", "Instance ID")
	fs.StringVar(&paramsJSON, "params-json", "", "Inline JSON params")
	fs.StringVar(&paramsFile, "params-file", "", "Read JSON params from file or '-'")
	if err := fs.Parse(args[1:]); err != nil {
		return protocol.ExitUsage
	}
	if paramsFile != "" {
		raw, err := readTextArg(paramsFile, stdin)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "READ_PARAMS_FAILED", err.Error())
		}
		paramsJSON = raw
	}
	if strings.TrimSpace(paramsJSON) != "" {
		if !json.Valid([]byte(paramsJSON)) {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_JSON", "params must be valid JSON")
		}
		req.Params = json.RawMessage(paramsJSON)
	}
	return invokeAction(c, actionName, req, opts, stdout, stderr)
}

func cmdGen(c *apiClient, args []string, stdin io.Reader, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var req protocol.ActionRequest
	var ckpt, prompt, promptFile, neg, negFile string
	var width, height, steps int
	var cfgScale float64
	var seed int64
	var keepRemote bool
	fs.StringVar(&req.PluginID, "plugin", "", "Plugin ID")
	fs.StringVar(&req.InstanceID, "instance", "", "Instance ID")
	fs.StringVar(&ckpt, "checkpoint", "", "Checkpoint filename")
	fs.StringVar(&prompt, "prompt", "", "Positive prompt text")
	fs.StringVar(&promptFile, "prompt-file", "", "Read positive prompt from file or '-'")
	fs.StringVar(&neg, "neg", "", "Negative prompt text")
	fs.StringVar(&negFile, "neg-file", "", "Read negative prompt from file or '-'")
	fs.IntVar(&width, "width", 0, "Image width")
	fs.IntVar(&height, "height", 0, "Image height")
	fs.IntVar(&steps, "steps", 0, "Sampling steps")
	fs.Float64Var(&cfgScale, "cfg", 0, "CFG scale")
	fs.Int64Var(&seed, "seed", 0, "Random seed")
	fs.BoolVar(&keepRemote, "keep-remote-copy", false, "Keep remote output copy")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	if promptFile != "" {
		t, err := readTextArg(promptFile, stdin)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "READ_PROMPT_FAILED", err.Error())
		}
		prompt = t
	}
	if negFile != "" {
		t, err := readTextArg(negFile, stdin)
		if err != nil {
			return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "READ_NEG_FAILED", err.Error())
		}
		neg = t
	}
	if strings.TrimSpace(prompt) == "" {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "MISSING_PROMPT", "provide --prompt or --prompt-file")
	}
	req.Params, _ = json.Marshal(map[string]any{
		"checkpoint":       ckpt,
		"prompt":           prompt,
		"negative_prompt":  neg,
		"width":            width,
		"height":           height,
		"steps":            steps,
		"cfg":              cfgScale,
		"seed":             seed,
		"keep_remote_copy": keepRemote,
	})
	return invokeAction(c, "generate", req, opts, stdout, stderr)
}

func cmdRunWorkflow(c *apiClient, args []string, stdin io.Reader, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run-workflow", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var req protocol.ActionRequest
	var wfFile string
	var keepRemote bool
	fs.StringVar(&req.PluginID, "plugin", "", "Plugin ID")
	fs.StringVar(&req.InstanceID, "instance", "", "Instance ID")
	fs.StringVar(&wfFile, "workflow-file", "", "Workflow JSON file path or '-'")
	fs.BoolVar(&keepRemote, "keep-remote-copy", false, "Keep remote output copy")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	if strings.TrimSpace(wfFile) == "" {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "MISSING_WORKFLOW", "provide --workflow-file <path|->")
	}
	raw, err := readTextArg(wfFile, stdin)
	if err != nil {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "READ_WORKFLOW_FAILED", err.Error())
	}
	var wf map[string]any
	if err := json.Unmarshal([]byte(raw), &wf); err != nil {
		return emitError(stderr, opts.JSONOut, protocol.ExitUsage, "INVALID_WORKFLOW_JSON", err.Error())
	}
	req.Params, _ = json.Marshal(map[string]any{"workflow": wf, "keep_remote_copy": keepRemote})
	return invokeAction(c, "run-workflow", req, opts, stdout, stderr)
}

func cmdBuildAssets(c *apiClient, args []string, opts globalOpts, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build-assets", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var pluginID, profile, version, hardware, nodesCSV, modelURL, modelFile, modelSub string
	var packEnv, incremental bool
	var keepVersions int
	fs.StringVar(&pluginID, "plugin", "", "Plugin ID")
	fs.StringVar(&profile, "profile", "", "Profile name")
	fs.StringVar(&version, "version", "", "Explicit semver")
	fs.StringVar(&hardware, "hardware", "CPU", "Build hardware")
	fs.BoolVar(&packEnv, "pack-env", true, "Pack and publish bundle")
	fs.BoolVar(&incremental, "incremental", true, "Incremental build")
	fs.StringVar(&nodesCSV, "custom-nodes", "", "Comma-separated custom node git URLs")
	fs.IntVar(&keepVersions, "keep-versions", 0, "Historical versions to keep")
	fs.StringVar(&modelURL, "model-url", "", "Optional direct model download URL")
	fs.StringVar(&modelFile, "model-filename", "", "Destination model filename")
	fs.StringVar(&modelSub, "model-subdir", "checkpoints", "Destination models subdirectory")
	if err := fs.Parse(args); err != nil {
		return protocol.ExitUsage
	}
	var nodes []string
	for _, p := range strings.Split(nodesCSV, ",") {
		if s := strings.TrimSpace(p); s != "" {
			nodes = append(nodes, s)
		}
	}
	rawParams, _ := json.Marshal(map[string]any{
		"profile":        profile,
		"version":        version,
		"hardware":       hardware,
		"pack_env":       packEnv,
		"incremental":    incremental,
		"custom_nodes":   nodes,
		"keep_versions":  keepVersions,
		"model_url":      modelURL,
		"model_filename": modelFile,
		"model_subdir":   modelSub,
	})
	return invokeAction(c, "build-assets", protocol.ActionRequest{PluginID: pluginID, Params: rawParams}, opts, stdout, stderr)
}

func invokeAction(c *apiClient, actionName string, req protocol.ActionRequest, opts globalOpts, stdout, stderr io.Writer) int {
	var resp protocol.ActionResponse
	code, err := c.doJSON(true, http.MethodPost, "/api/action/"+url.PathEscape(actionName), req, &resp)
	if err != nil {
		return emitError(stderr, opts.JSONOut, code, "ACTION_ERROR", err.Error())
	}
	lines := []string{fmt.Sprintf("Completed action %q on %s (%d artifact(s), %dms)", resp.Action, resp.PluginID, len(resp.Artifacts), resp.DurationMs)}
	if len(resp.Data) > 0 {
		lines = append(lines, string(resp.Data))
	}
	for _, a := range resp.Artifacts {
		lines = append(lines, fmt.Sprintf("  - %s (%d bytes)", a.LocalPath, a.SizeBytes))
	}
	return emitResult(stdout, opts.JSONOut, resp, strings.Join(lines, "\n"))
}

func readTextArg(pathOrDash string, stdin io.Reader) (string, error) {
	if pathOrDash == "-" {
		b, err := io.ReadAll(stdin)
		return strings.TrimSpace(string(b)), err
	}
	b, err := os.ReadFile(pathOrDash)
	return strings.TrimSpace(string(b)), err
}

func emitResult(stdout io.Writer, asJSON bool, data any, human string) int {
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(data)
		return protocol.ExitOK
	}
	_, _ = fmt.Fprintln(stdout, human)
	return protocol.ExitOK
}

func emitError(stderr io.Writer, asJSON bool, code int, errCode, msg string) int {
	if asJSON {
		enc := json.NewEncoder(stderr)
		enc.SetIndent("", "  ")
		_ = enc.Encode(protocol.ErrorResponse{Code: errCode, Message: msg})
		return code
	}
	_, _ = fmt.Fprintf(stderr, "Error [%s]: %s\n", errCode, msg)
	return code
}
