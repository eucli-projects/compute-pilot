package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"compute-pilot/internal/config"
	"compute-pilot/internal/core"
	"compute-pilot/internal/paths"
	"compute-pilot/internal/plugin"
	"compute-pilot/internal/protocol"
	comfyuicolab "compute-pilot/plugins/comfyui-colab"
)

func buildRegistry() (*plugin.Registry, error) {
	reg := plugin.NewRegistry()
	if err := reg.Register(comfyuicolab.PluginType, comfyuicolab.Factory); err != nil {
		return nil, err
	}
	return reg, nil
}

func main() {
	var (
		dataDir    = flag.String("data-dir", "", "Override portable data directory (default: <exeDir>/data or COMPUTE_PILOT_DATA_DIR)")
		configPath = flag.String("config", "", "Explicit server config file path")
		listenAddr = flag.String("listen", "", "Override listen address (e.g. 127.0.0.1:8189)")
		initConfig = flag.Bool("init-config", false, "Write default server config file and exit")
		showVer    = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("compute-pilotd %s\n", protocol.ServerVersion)
		return
	}

	sessionToken := strings.TrimSpace(os.Getenv("FW_APP_SESSION_TOKEN"))
	fwDataDir := strings.TrimSpace(os.Getenv("FW_APP_DATA_DIR"))
	managedMode := sessionToken != ""

	resolvedDataDir := strings.TrimSpace(*dataDir)
	if resolvedDataDir == "" && fwDataDir != "" {
		resolvedDataDir = fwDataDir
	}

	layout, err := paths.Resolve(resolvedDataDir)
	if err != nil {
		log.Fatalf("[compute-pilotd] resolve paths failed: %v", err)
	}
	cfgFile := layout.ServerConfigFile
	if *configPath != "" {
		cfgFile = *configPath
	}

	if *initConfig {
		if _, err := os.Stat(cfgFile); err == nil {
			fmt.Printf("Config already exists at %s\n", cfgFile)
			return
		}
		if err := config.SaveServerConfig(cfgFile, config.DefaultServerConfig()); err != nil {
			log.Fatalf("[compute-pilotd] write default config failed: %v", err)
		}
		fmt.Printf("Default server config written to %s\n", cfgFile)
		return
	}

	cfg, err := config.LoadServerConfig(cfgFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && managedMode {
			cfg = config.DefaultServerConfig()
			if saveErr := config.SaveServerConfig(cfgFile, cfg); saveErr != nil {
				log.Fatalf("[compute-pilotd] auto-init config failed: %v", saveErr)
			}
			log.Printf("[compute-pilotd] initialized default config at %s", cfgFile)
		} else if errors.Is(err, os.ErrNotExist) {
			log.Fatalf("[compute-pilotd] config not found at %s (run with --init-config to create one)", cfgFile)
		} else {
			log.Fatalf("[compute-pilotd] load config failed: %v", err)
		}
	}
	if *listenAddr != "" {
		cfg.ListenAddr = *listenAddr
	}

	reg, err := buildRegistry()
	if err != nil {
		log.Fatalf("[compute-pilotd] register plugins failed: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	host, err := core.NewHost(ctx, cfg, layout, reg)
	if err != nil {
		log.Fatalf("[compute-pilotd] init microkernel host failed: %v", err)
	}
	srv := core.NewServerWithSession(host, cfg.APIKey, sessionToken)

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil && managedMode {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		log.Fatalf("[compute-pilotd] listen %s failed: %v", cfg.ListenAddr, err)
	}

	httpSrv := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: protocol.ShortControlTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		addr := ln.Addr().(*net.TCPAddr)
		if managedMode {
			ready := map[string]any{
				"type": "ready",
				"ipc": map[string]any{
					"mode":            "direct",
					"transport":       "local-websocket",
					"url":             fmt.Sprintf("ws://127.0.0.1:%d/ws", addr.Port),
					"httpUrl":         fmt.Sprintf("http://127.0.0.1:%d", addr.Port),
					"protocolVersion": 1,
					"serverVersion":   protocol.ServerVersion,
				},
			}
			if raw, mErr := json.Marshal(ready); mErr == nil {
				fmt.Println(string(raw))
			}
			log.Printf("%s listen=%s (v5-managed)", protocol.ServerReadySignalPref, ln.Addr().String())
		} else {
			fmt.Printf("%s listen=%s\n", protocol.ServerReadySignalPref, ln.Addr().String())
		}
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		log.Printf("[compute-pilotd] shutting down...")
	case serveErr := <-errCh:
		log.Fatalf("[compute-pilotd] server error: %v", serveErr)
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	_ = host.Shutdown(shutCtx)
}
