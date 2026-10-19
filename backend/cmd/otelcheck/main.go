package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/observation"
)

func main() {
	filename := flag.String("config", "", "配置文件路径，省略时沿用网关的配置查找规则")
	timeout := flag.Duration("timeout", 30*time.Second, "三类信号发送的总超时")
	flag.Parse()
	if *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "timeout 必须大于零")
		os.Exit(1)
	}
	var cfg *infra.Cfg
	var err error
	if *filename == "" {
		cfg, err = infra.ProvideCfg()
	} else {
		cfg, err = infra.NewCfg(*filename)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "配置读取或校验失败，请检查 TOML 配置")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	result, err := observation.Check(ctx, cfg.Telemetry)
	if result != nil {
		_ = json.NewEncoder(os.Stdout).Encode(result)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "三类信号已获 OTLP 接收确认；仍需在 Loki/Tempo/Prometheus 查询确认落库。")
}
