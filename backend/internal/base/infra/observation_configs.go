package infra

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type ToolCallRecordsCfg struct {
	Enabled          bool `mapstructure:"enabled"`
	RetentionDays    int  `mapstructure:"retention-days"`
	CaptureArguments bool `mapstructure:"capture-arguments"`
	CaptureResults   bool `mapstructure:"capture-results"`
	MaxContentBytes  int  `mapstructure:"max-content-bytes"` // Arguments only; results are stored in full.
}
type ToolCallLogCfg struct {
	StdoutEnabled bool `mapstructure:"stdout-enabled"`
}

// OTLPExporterCfg overrides the shared exporter for one signal.
// HTTP signal endpoints include /v1/traces, /v1/logs or /v1/metrics.
type OTLPExporterCfg struct {
	Endpoint string            `mapstructure:"endpoint"`
	Protocol string            `mapstructure:"protocol"`
	Headers  map[string]string `mapstructure:"headers"`
}
type TelemetryCfg struct {
	HTTPEnabled        bool              `mapstructure:"http-enabled"`
	DatabaseEnabled    bool              `mapstructure:"database-enabled"`
	RuntimeEnabled     bool              `mapstructure:"runtime-enabled"`
	OperationsEnabled  bool              `mapstructure:"operations-enabled"`
	SlowThreshold      time.Duration     `mapstructure:"slow-threshold"`
	Endpoint           string            `mapstructure:"endpoint"`
	Protocol           string            `mapstructure:"protocol"`
	Headers            map[string]string `mapstructure:"headers"`
	ResourceAttributes map[string]string `mapstructure:"resource-attributes"`
	Sampler            string            `mapstructure:"sampler"`
	SamplerArg         *float64          `mapstructure:"sampler-arg"`
	Traces             OTLPExporterCfg   `mapstructure:"traces"`
	Metrics            OTLPExporterCfg   `mapstructure:"metrics"`
	Logs               OTLPExporterCfg   `mapstructure:"logs"`
	Enabled            bool              `mapstructure:"enabled"`
	ServiceName        string            `mapstructure:"service-name"`
	TracesEnabled      bool              `mapstructure:"traces-enabled"`
	LogsEnabled        bool              `mapstructure:"logs-enabled"`
	MetricsEnabled     bool              `mapstructure:"metrics-enabled"`
}

func (c *Cfg) validateObservation() error {
	if c.Telemetry.SlowThreshold <= 0 {
		return fmt.Errorf("telemetry.slow-threshold must be positive")
	}
	if c.ToolCallRecords.RetentionDays < 0 || c.ToolCallRecords.RetentionDays > 365 || c.ToolCallRecords.MaxContentBytes < 256 || c.ToolCallRecords.MaxContentBytes > 1048576 {
		return fmt.Errorf("tool-call-records legacy retention-days must be 0..365 (ignored; histories are permanent) and max-content-bytes 256..1048576")
	}
	if c.Telemetry.ServiceName == "" {
		return fmt.Errorf("telemetry.service-name must not be empty")
	}
	for name, exporter := range map[string]OTLPExporterCfg{
		"telemetry":         {Endpoint: c.Telemetry.Endpoint, Protocol: c.Telemetry.Protocol, Headers: c.Telemetry.Headers},
		"telemetry.traces":  c.Telemetry.Traces,
		"telemetry.metrics": c.Telemetry.Metrics,
		"telemetry.logs":    c.Telemetry.Logs,
	} {
		if exporter.Protocol != "" && exporter.Protocol != "http/protobuf" && exporter.Protocol != "grpc" {
			return fmt.Errorf("%s.protocol must be http/protobuf or grpc", name)
		}
		if exporter.Endpoint != "" {
			u, err := url.Parse(exporter.Endpoint)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("%s.endpoint must be an http(s) URL without credentials, query or fragment", name)
			}
		}
		for key, value := range exporter.Headers {
			if strings.TrimSpace(key) == "" || strings.ContainsAny(key+value, "\r\n") {
				return fmt.Errorf("%s.headers contains an invalid header", name)
			}
		}
	}
	for key := range c.Telemetry.ResourceAttributes {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("telemetry.resource-attributes keys must not be empty")
		}
	}
	return nil
}
