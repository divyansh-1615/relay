package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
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

const Version = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	if sub == "version" || sub == "--version" {
		fmt.Println("relay-companion", Version)
		return
	}

	paths, err := config.ResolvePaths()
	fatalIf(err)
	fatalIf(config.EnsureDirs(paths))

	logger, err := logging.New(paths.LogDir, "companion")
	fatalIf(err)
	defer logger.Close()

	km, err := crypto.NewKeyManager(paths.KeyPath)
	fatalIf(err)

	sqlDB, err := db.Open(paths.DBPath, paths.BackupDir)
	fatalIf(err)
	defer sqlDB.Close()

	st := store.New(sqlDB, km)

	switch sub {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		settings, _ := config.LoadSettings(paths)
		port := fs.Int("port", settings.Port, "loopback HTTP port")
		_ = fs.Parse(args)

		token, err := config.LoadOrCreatePairingToken(paths)
		fatalIf(err)

		srv := server.New(st, logger, paths, token, *port, server.ResolveBinaryPath())
		addr := fmt.Sprintf("127.0.0.1:%d", *port)
		logger.Info("server", "listen", "", "listening on "+addr)
		fmt.Fprintf(os.Stderr, "Relay companion listening on http://%s\n", addr)

		httpSrv := &http.Server{
			Addr:              addr,
			Handler:           srv.Handler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		fatalIf(httpSrv.ListenAndServe())

	case "native-host":
		logger.Info("nativehost", "start", "", "native messaging host started")
		fatalIf(nativehost.Serve(os.Stdin, os.Stdout, st, logger))

	case "mcp":
		logger.Info("mcp", "start", "", "mcp stdio server started")
		mcpSrv := mcp.NewServer(st, logger)
		fatalIf(mcpSrv.Serve(os.Stdin, os.Stdout))

	case "install":
		fs := flag.NewFlagSet("install", flag.ExitOnError)
		extID := fs.String("extension-id", "", "Chrome extension ID")
		_ = fs.Parse(args)
		fatalIf(installer.Install(server.ResolveBinaryPath(), *extID, paths))
		conns := installer.CheckConnections(server.ResolveBinaryPath(), paths, st.Ping() == nil)
		printJSON(map[string]any{"installed": true, "connections": conns})

	case "uninstall":
		fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
		delData := fs.Bool("delete-data", false, "permanently delete all Relay data")
		_ = fs.Parse(args)
		fatalIf(installer.Uninstall(paths, *delData))
		printJSON(map[string]any{"uninstalled": true, "deleted_data": *delData})

	case "repair":
		settings, _ := config.LoadSettings(paths)
		fatalIf(installer.Install(server.ResolveBinaryPath(), settings.ExtensionID, paths))
		conns := installer.CheckConnections(server.ResolveBinaryPath(), paths, st.Ping() == nil)
		printJSON(map[string]any{"repaired": true, "connections": conns})

	case "status":
		conns := installer.CheckConnections(server.ResolveBinaryPath(), paths, st.Ping() == nil)
		printJSON(map[string]any{"version": Version, "key_source": km.Source, "connections": conns})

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
			fatalIf(nativehost.Serve(os.Stdin, os.Stdout, st, logger))
			return
		}
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: relay-companion <serve|native-host|mcp|install|uninstall|repair|status|export|delete|version>")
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
