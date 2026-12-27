package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/relay/companion/internal/config"
	"github.com/relay/companion/internal/crypto"
	"github.com/relay/companion/internal/db"
	"github.com/relay/companion/internal/installer"
	"github.com/relay/companion/internal/logging"
	"github.com/relay/companion/internal/mcp"
	"github.com/relay/companion/internal/nativehost"
	"github.com/relay/companion/internal/server"
	"github.com/relay/companion/internal/store"
)

const Version = "2.0.0"

func main() {
	if len(os.Args) < 2 {
		// Default to headless daemon when invoked as relayd with no args
		if strings.HasSuffix(os.Args[0], "relayd") {
			runSubcommand("daemon", nil)
			return
		}
		usage()
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]
	runSubcommand(sub, args)
}

func runSubcommand(sub string, args []string) {
	if sub == "version" || sub == "--version" {
		fmt.Println("relayd", Version)
		return
	}

	paths, err := config.ResolvePaths()
	fatalIf(err)
	fatalIf(config.EnsureDirs(paths))

	logger, err := logging.New(paths.LogDir, "relayd")
	fatalIf(err)
	defer logger.Close()

	km, err := crypto.NewKeyManager(paths.KeyPath)
	fatalIf(err)

	sqlDB, err := db.Open(paths.DBPath, paths.BackupDir)
	fatalIf(err)
	defer sqlDB.Close()

	st := store.New(sqlDB, km)
	binPath := resolveBinaryPath()

	switch sub {
	case "daemon", "serve":
		// Headless background runtime (no loopback web UI in production).
		runDaemon(paths, sqlDB, st, logger)

	case "dashboard":
		// Optional on-demand local viewer (auto-refreshes every 2s).
		fs := flag.NewFlagSet("dashboard", flag.ExitOnError)
		settings, _ := config.LoadSettings(paths)
		port := fs.Int("port", settings.Port, "loopback HTTP port")
		_ = fs.Parse(args)
		if *port <= 0 {
			*port = config.DefaultPort
		}
		token, err := config.LoadOrCreatePairingToken(paths)
		fatalIf(err)
		srv := server.New(st, logger, paths, token, *port, binPath)
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		fmt.Fprintf(os.Stderr, "Relay live dashboard (auto-updating): http://%s\n", addr)
		httpSrv := &http.Server{
			Addr:              addr,
			Handler:           srv.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		fatalIf(httpSrv.ListenAndServe())

	case "native-host":
		logger.Info("nativehost", "start", "", "native messaging host started")
		fatalIf(nativehost.ServeWithPaths(os.Stdin, os.Stdout, st, logger, paths))

	case "mcp":
		logger.Info("mcp", "start", "", "mcp stdio server started")
		mcpSrv := mcp.NewServer(st, logger)
		fatalIf(mcpSrv.Serve(os.Stdin, os.Stdout))

	case "mcp-http":
		fs := flag.NewFlagSet("mcp-http", flag.ExitOnError)
		port := fs.Int("port", 47832, "loopback HTTP MCP port")
		auth := fs.Bool("auth", false, "require Bearer pairing token")
		_ = fs.Parse(args)
		token := ""
		if *auth {
			t, err := config.LoadOrCreatePairingToken(paths)
			fatalIf(err)
			token = t
		}
		mcpSrv := mcp.NewServer(st, logger)
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		logger.Info("mcp-http", "listen", "", "listening on "+addr)
		fmt.Fprintf(os.Stderr, "Relay HTTP MCP connector listening on http://%s/mcp\n", addr)
		httpSrv := &http.Server{
			Addr:              addr,
			Handler:           mcpSrv.Handler(token),
			ReadHeaderTimeout: 10 * time.Second,
		}
		fatalIf(httpSrv.ListenAndServe())

	case "install":
		fs := flag.NewFlagSet("install", flag.ExitOnError)
		extID := fs.String("extension-id", "", "Chrome extension ID")
		_ = fs.Parse(args)
		fatalIf(installer.Install(binPath, *extID, paths))
		conns := installer.CheckConnections(binPath, paths, st.Ping() == nil)
		printJSON(map[string]any{"installed": true, "connections": conns})

	case "uninstall":
		fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
		delData := fs.Bool("delete-data", false, "permanently delete all Relay data")
		_ = fs.Parse(args)
		fatalIf(installer.Uninstall(paths, *delData))
		printJSON(map[string]any{"uninstalled": true, "deleted_data": *delData})

	case "repair":
		settings, _ := config.LoadSettings(paths)
		fatalIf(installer.Install(binPath, settings.ExtensionID, paths))
		conns := installer.CheckConnections(binPath, paths, st.Ping() == nil)
		printJSON(map[string]any{"repaired": true, "connections": conns})

	case "status":
		settings, _ := config.LoadSettings(paths)
		conns := installer.CheckConnections(binPath, paths, st.Ping() == nil)
		handoffs, _ := st.ListHandoffs()
		printJSON(map[string]any{
			"version":        Version,
			"key_source":     km.Source,
			"paused":         settings.Paused,
			"retention_days": settings.RetentionDays,
			"daemon_running": isDaemonRunning(paths.PidPath),
			"handoff_count":  len(handoffs),
			"connections":    conns,
		})

	case "pause":
		settings, _ := config.LoadSettings(paths)
		settings.Paused = true
		fatalIf(config.SaveSettings(paths, settings))
		printJSON(map[string]any{"paused": true})

	case "resume":
		settings, _ := config.LoadSettings(paths)
		settings.Paused = false
		fatalIf(config.SaveSettings(paths, settings))
		printJSON(map[string]any{"paused": false})

	case "retention":
		fs := flag.NewFlagSet("retention", flag.ExitOnError)
		days := fs.Int("days", 0, "retention days")
		prune := fs.Bool("prune", false, "prune records older than retention_days now")
		_ = fs.Parse(args)
		settings, _ := config.LoadSettings(paths)
		if *days > 0 {
			settings.RetentionDays = *days
			fatalIf(config.SaveSettings(paths, settings))
		}
		var pruned int64
		if *prune {
			pruned, err = st.PruneOldData(settings.RetentionDays)
			fatalIf(err)
		}
		printJSON(map[string]any{"retention_days": settings.RetentionDays, "pruned": pruned})

	case "privacy":
		fs := flag.NewFlagSet("privacy", flag.ExitOnError)
		add := fs.String("exclude", "", "add title/URL substring to privacy exclusion list")
		clear := fs.Bool("clear", false, "clear privacy exclusion patterns")
		_ = fs.Parse(args)
		settings, _ := config.LoadSettings(paths)
		if *clear {
			settings.PrivacyExcludePatterns = nil
		}
		if strings.TrimSpace(*add) != "" {
			settings.PrivacyExcludePatterns = append(settings.PrivacyExcludePatterns, strings.TrimSpace(*add))
		}
		fatalIf(config.SaveSettings(paths, settings))
		printJSON(map[string]any{"privacy_exclude_patterns": settings.PrivacyExcludePatterns})

	case "bind":
		fs := flag.NewFlagSet("bind", flag.ExitOnError)
		ws := fs.String("workspace", "", "workspace path")
		hid := fs.String("handoff", "", "handoff id")
		repo := fs.String("repo", "", "optional repository fingerprint")
		_ = fs.Parse(args)
		b, err := st.BindWorkspace(*ws, *repo, *hid, "manual", 1.0)
		fatalIf(err)
		printJSON(b)

	case "diagnostics":
		entries, _ := logger.TailRedacted(50)
		conns := installer.CheckConnections(binPath, paths, st.Ping() == nil)
		printJSON(map[string]any{
			"version":        Version,
			"daemon_running": isDaemonRunning(paths.PidPath),
			"connections":    conns,
			"recent_logs":    entries,
		})

	case "export":
		fs := flag.NewFlagSet("export", flag.ExitOnError)
		id := fs.String("id", "all", "handoff id or 'all'")
		_ = fs.Parse(args)
		if *id == "all" {
			data, err := st.ExportAll()
			fatalIf(err)
			printJSON(data)
		} else {
			data, err := st.ExportHandoff(*id)
			fatalIf(err)
			printJSON(data)
		}

	case "delete":
		fs := flag.NewFlagSet("delete", flag.ExitOnError)
		id := fs.String("id", "", "handoff id")
		all := fs.Bool("all", false, "delete all Relay data")
		_ = fs.Parse(args)
		if *all {
			fatalIf(st.DeleteAll())
			printJSON(map[string]any{"deleted_all": true})
		} else if *id != "" {
			fatalIf(st.DeleteHandoff(*id))
			printJSON(map[string]any{"deleted": *id})
		} else {
			fmt.Fprintln(os.Stderr, "specify --id or --all")
			os.Exit(2)
		}

	default:
		// Chrome may invoke native messaging host with chrome-extension://... as argv[1]
		if len(sub) > 18 && sub[:19] == "chrome-extension://" {
			logger.Info("nativehost", "start_chrome", "", "native messaging host started by Chrome")
			fatalIf(nativehost.ServeWithPaths(os.Stdin, os.Stdout, st, logger, paths))
			return
		}
		usage()
		os.Exit(2)
	}
}

func runDaemon(paths config.Paths, sqlDB *sql.DB, st *store.Store, logger *logging.Logger) {
	_ = os.WriteFile(paths.PidPath, []byte(strconv.Itoa(os.Getpid())), 0o600)
	defer os.Remove(paths.PidPath)

	logger.Info("relayd", "start", "", "headless daemon started (no loopback web UI)")

	maintain := func() {
		settings, err := config.LoadSettings(paths)
		if err == nil && settings.RetentionDays > 0 {
			if pruned, pErr := st.PruneOldData(settings.RetentionDays); pErr == nil && pruned > 0 {
				logger.Info("relayd", "prune", "", fmt.Sprintf("pruned %d expired handoffs", pruned))
			}
		}
		_, _ = sqlDB.Exec("PRAGMA wal_checkpoint(PASSIVE);")
	}

	maintain()

	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-ticker.C:
			maintain()
		case sig := <-sigCh:
			logger.Info("relayd", "stop", "", "received signal "+sig.String())
			_, _ = sqlDB.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
			return
		}
	}
}

func isDaemonRunning(pidPath string) bool {
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

func resolveBinaryPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "relayd"
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err == nil {
		return resolved
	}
	return exe
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: relayd <daemon|native-host|mcp|mcp-http|dashboard|install|uninstall|repair|status|pause|resume|retention|privacy|bind|diagnostics|export|delete|version>")
}

func fatalIf(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
