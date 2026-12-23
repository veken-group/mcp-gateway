package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
)

func run() error {
	startTime := time.Now()
	server, cleanup, err := InitHttpServer()
	if err != nil {
		return err
	}
	defer cleanup()
	return server.Run(startTime)
}

func runHealthcheck() int {
	var addr string
	path := "/healthz"
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("VEKEN_MCP_ENTERPRISE_MODE")), "true") {
		addr = strings.TrimSpace(os.Getenv("GATEWAY_ADDR"))
		if addr == "" {
			addr = "127.0.0.1:18080"
		}
		path = "/api/health"
	} else {
		cfg := enterprise.DefaultConfig()
		if err := cfg.ApplyEnv(); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck: %v\n", err)
			return 1
		}
		addr = cfg.DataAddr
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		fmt.Fprintf(os.Stderr, "healthcheck: invalid address %q\n", addr)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "healthcheck status=%d\n", resp.StatusCode)
		return 1
	}
	return 0
}

func migrate() error {
	cfg, err := infra.MigrationDBConfig()
	if err != nil {
		return err
	}
	_, closeDB, err := db.ProvideService(cfg)
	if err != nil {
		return err
	}
	closeDB()
	return nil
}

func main() {
	migrateOnly := flag.Bool("migrate", false, "migrate database schema and exit")
	healthcheck := flag.Bool("healthcheck", false, "probe local gateway health endpoint and exit")
	flag.Parse()
	if *migrateOnly {
		if *healthcheck {
			log.Fatal("-migrate and -healthcheck are mutually exclusive")
		}
		if err := migrate(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *healthcheck {
		os.Exit(runHealthcheck())
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
