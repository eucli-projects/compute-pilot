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
)

const serverShutdownTimeout = 20 * time.Second

func buildRegistry() (*plugin.Registry, error) {
	// Pure domain-blind microkernel: concrete scenario plugins are distributed and loaded
	// independently as out-of-process packages under <dataDir>/installed-plugins/.
	return plugin.NewRegistry(), nil
}

func runInitConfig(cfgFile string) {
	if _, err := os.Stat(cfgFile); err == nil {
		fmt.Printf("Config already exists at %s\n", cfgFile)
		return
	}
	defCfg := config.DefaultServerConfig()
	defCfg.APIKey = config.GenerateAPIKey()
	if err := config.SaveServerConfig(cfgFile, defCfg); err != nil {
		log.Fatalf("[compute-pilotd] write default config failed: %v", err)
	}
	fmt.Printf("Default server config written to %s\n", cfgFile)
}

func runRotateAPIKey(cfgFile string) {
	cfg, err := config.LoadServerConfig(cfgFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg = config.DefaultServerConfig()
		} else {
			log.Fatalf("[compute-pilotd] load config failed: %v", err)
		}
	}
	cfg.APIKey = config.GenerateAPIKey()
	if err := config.SaveServerConfig(cfgFile, cfg); err != nil {
		log.Fatalf("[compute-pilotd] save rotated api key failed: %v", err)
	}
	fmt.Printf("Rotated API key saved to %s\nServer: http://%s\nAPI Key: %s\n", cfgFile, cfg.ListenAddr, cfg.APIKey)
}

func loadOrInitRuntimeConfig(cfgFile string, managedMode bool, listenOverride string) config.ServerConfig {
	cfg, err := config.LoadServerConfig(cfgFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && managedMode {
			cfg = config.DefaultServerConfig()
			cfg.APIKey = config.GenerateAPIKey()
			if saveErr := config.SaveServerConfig(cfgFile, cfg); saveErr != nil {
				log.Fatalf("[compute-pilotd] auto-init config failed: %v", saveErr)
			}
			log.Printf("[compute-pilotd] initialized default config with long-lived API key at %s", cfgFile)
		} else if errors.Is(err, os.ErrNotExist) {
			log.Fatalf("[compute-pilotd] config not found at %s (run with --init-config to create one)", cfgFile)
		} else {
			log.Fatalf("[compute-pilotd] load config failed: %v", err)
		}
	}
	if generated, gErr := config.EnsureAPIKey(cfgFile, &cfg); gErr != nil {
		log.Printf("[compute-pilotd] warning: persist auto-generated api key failed: %v", gErr)
	} else if generated {
		log.Printf("[compute-pilotd] generated persistent server API key in %s", cfgFile)
	}
	if listenOverride != "" {
		cfg.ListenAddr = listenOverride
	}
	return cfg
}

func announceServerReady(ln net.Listener, managedMode bool) {
	addr := ln.Addr().(*net.TCPAddr)
	if !managedMode {
		fmt.Printf("%s listen=%s\n", protocol.ServerReadySignalPref, ln.Addr().String())
		return
	}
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
}

func main() {
	var (
		dataDir      = flag.String("data-dir", "", "Override portable data directory (default: <exeDir>/data or COMPUTE_PILOT_DATA_DIR)")
		configPath   = flag.String("config", "", "Explicit server config file path")
		listenAddr   = flag.String("listen", "", "Override listen address (e.g. 127.0.0.1:8189)")
		initConfig   = flag.Bool("init-config", false, "Write default server config file and exit")
		rotateAPIKey = flag.Bool("rotate-api-key", false, "Generate and persist a new long-lived server API key and exit")
		showVer      = flag.Bool("version", false, "Print version and exit")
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
		runInitConfig(cfgFile)
		return
	}
	if *rotateAPIKey {
		runRotateAPIKey(cfgFile)
		return
	}

	cfg := loadOrInitRuntimeConfig(cfgFile, managedMode, *listenAddr)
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
	srv.ConfigureAccess(cfg.ListenAddr, cfgFile, func(newKey string) error {
		latest, loadErr := config.LoadServerConfig(cfgFile)
		if loadErr != nil {
			if !errors.Is(loadErr, os.ErrNotExist) {
				return loadErr
			}
			latest = cfg
		}
		latest.APIKey = newKey
		if err := config.SaveServerConfig(cfgFile, latest); err != nil {
			return err
		}
		cfg.APIKey = newKey
		return nil
	})

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil && managedMode {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		log.Fatalf("[compute-pilotd] listen %s failed: %v", cfg.ListenAddr, err)
	}
	boundAddr := ln.Addr().(*net.TCPAddr)
	srv.SetBoundURL(fmt.Sprintf("http://127.0.0.1:%d", boundAddr.Port))

	httpSrv := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: protocol.ShortControlTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		announceServerReady(ln, managedMode)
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

	shutCtx, cancel := context.WithTimeout(context.Background(), serverShutdownTimeout)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	_ = host.Shutdown(shutCtx)
}
