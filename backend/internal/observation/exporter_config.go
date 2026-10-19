package observation

import (
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
)

func signalConfig(cfg infra.TelemetryCfg, signal string) infra.OTLPExporterCfg {
	switch signal {
	case "TRACES":
		return cfg.Traces
	case "METRICS":
		return cfg.Metrics
	case "LOGS":
		return cfg.Logs
	default:
		return infra.OTLPExporterCfg{}
	}
}

// SDK options override environment variables, without mutating process-wide state.
func exporterOptions[T any](cfg infra.TelemetryCfg, signal, protocol string, withURL func(string) T, withHeaders func(map[string]string) T) []T {
	specific := signalConfig(cfg, signal)
	endpoint := specific.Endpoint
	if endpoint == "" && cfg.Endpoint != "" {
		endpoint = cfg.Endpoint
		if protocol == "http/protobuf" {
			endpoint = strings.TrimRight(endpoint, "/") + "/v1/" + strings.ToLower(signal)
		}
	}
	var options []T
	if endpoint != "" {
		options = append(options, withURL(endpoint))
	}
	if cfg.Headers != nil || specific.Headers != nil {
		headers := make(map[string]string, len(cfg.Headers)+len(specific.Headers))
		for key, value := range cfg.Headers {
			headers[strings.ToLower(key)] = value
		}
		for key, value := range specific.Headers {
			headers[strings.ToLower(key)] = value
		}
		options = append(options, withHeaders(headers))
	}
	return options
}
