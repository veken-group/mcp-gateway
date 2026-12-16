package infra

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ronannnn/infra/components/log"
	"github.com/spf13/viper"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

const (
	ApplicationName    = "veken-mcp-gateway"
	ApplicationVersion = "0.1.0"
	ConfigDir          = "configs"
	ConfigEnvKey       = "VEKEN_MCP_GATEWAY_CONFIG"
	ConfigDefaultFile  = "config.default.toml"
)

type SysCfg struct {
	HttpAddr    string `mapstructure:"http-addr"`
	HttpPort    int    `mapstructure:"http-port"`
	PrintRoutes bool   `mapstructure:"print-routes"`
}

// DbCfg describes the gateway's SQLite storage, rather than DSH's PostgreSQL DB.
type DbCfg struct {
	Path string `mapstructure:"path"`
}

type MCPCfg struct {
	DeploymentIP string `mapstructure:"deployment-ip"`
}

type SecurityCfg struct {
	BlockPrivateNetworks bool     `mapstructure:"block-private-networks"`
	AllowedUpstreamCIDRs []string `mapstructure:"allowed-upstream-cidrs"`
	MasterKey            string   `mapstructure:"master-key"`
}

type AuthCfg struct {
	Enabled              bool     `mapstructure:"enabled"`
	AllowAnonymous       bool     `mapstructure:"allow-anonymous"`
	ResourceURL          string   `mapstructure:"resource-url"`
	AuthorizationServers []string `mapstructure:"authorization-servers"`
	Issuer               string   `mapstructure:"issuer"`
	Audience             string   `mapstructure:"audience"`
	JWKSURL              string   `mapstructure:"jwks-url"`
	ScopesSupported      []string `mapstructure:"scopes-supported"`
}

type WebCfg struct {
	MCPBaseURL string `mapstructure:"-"`
	StaticDir  string `mapstructure:"static-dir"`
}

type Cfg struct {
	NotificationEmail *ToolChangeEmailCfg        `mapstructure:"notification-email"`
	ToolChangeEmail   ToolChangeEmailCfg         `mapstructure:"tool-change-email"`
	MCP               MCPCfg                     `mapstructure:"mcp"`
	Security          SecurityCfg                `mapstructure:"security"`
	Auth              AuthCfg                    `mapstructure:"auth"`
	CallProtection    model.CallProtectionPolicy `mapstructure:"call-protection"`
	ToolCallRecords   ToolCallRecordsCfg         `mapstructure:"tool-call-records"`
	ToolCallLog       ToolCallLogCfg             `mapstructure:"tool-call-log"`
	Telemetry         TelemetryCfg               `mapstructure:"telemetry"`
	Sys               SysCfg                     `mapstructure:"sys"`
	Log               log.Cfg                    `mapstructure:"log"`
	Db                DbCfg                      `mapstructure:"db"`
	Web               WebCfg                     `mapstructure:"web"`
	ToolSync          ToolSyncCfg                `mapstructure:"tool-sync"`
	HealthCheck       HealthCheckCfg             `mapstructure:"health-check"`
}

func configFilepath() string {
	if value := os.Getenv(ConfigEnvKey); value != "" {
		return value
	}
	name := filepath.Join(ConfigDir, ConfigDefaultFile)
	if _, err := os.Stat(name); os.IsNotExist(err) {
		// Also support running the built binary from the repository root.
		if alternate := filepath.Join("backend", name); fileExists(alternate) {
			return alternate
		}
	}
	return name
}

func fileExists(name string) bool {
	stat, err := os.Stat(name)
	return err == nil && !stat.IsDir()
}

func NewCfg(filename string) (*Cfg, error) {
	config := &Cfg{
		ToolChangeEmail: ToolChangeEmailCfg{Port: 587, Security: "starttls", Timeout: 20 * time.Second},
		MCP:             MCPCfg{DeploymentIP: "0.0.0.0"},
		CallProtection:  model.DefaultCallProtection(),
		ToolCallRecords: ToolCallRecordsCfg{Enabled: true, RetentionDays: 0, MaxContentBytes: 16384},
		ToolCallLog:     ToolCallLogCfg{StdoutEnabled: true},
		Telemetry:       TelemetryCfg{ServiceName: ApplicationName, TracesEnabled: true, MetricsEnabled: true, HTTPEnabled: true, DatabaseEnabled: true, RuntimeEnabled: true, OperationsEnabled: true, SlowThreshold: time.Second},
		Sys:             SysCfg{HttpAddr: "127.0.0.1", HttpPort: 18080},
		Log:             log.Cfg{Level: "info", LogInConsole: true},
		Db:              DbCfg{Path: ".data/gateway.db"},
		ToolSync:        defaultToolSyncCfg(),
		HealthCheck:     defaultHealthCheckCfg(),
	}
	// Read once at startup. Mutating injected DB/server settings during a file
	// watcher callback would not reconfigure those resources and would race.
	// OTel resource attribute keys contain literal dots (e.g. service.namespace).
	// Preserve them as map keys rather than interpreting them as nested config paths.
	v := viper.NewWithOptions(viper.KeyDelimiter("::"))
	v.SetConfigFile(filename)
	v.SetConfigType("toml")
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("load config %s: %w", filename, err)
	}
	if err := v.UnmarshalExact(config); err != nil {
		return nil, fmt.Errorf("decode config %s: %w", filename, err)
	}
	// The unified section takes precedence; the old section remains supported.
	if v.IsSet("notification-email") {
		smtp := ToolChangeEmailCfg{Port: 587, Security: "starttls", Timeout: 20 * time.Second}
		if err := v.Sub("notification-email").UnmarshalExact(&smtp); err != nil {
			return nil, fmt.Errorf("notification-email: %w", err)
		}
		config.ToolChangeEmail = smtp
		config.NotificationEmail = &smtp
	}
	if value := os.Getenv("GATEWAY_ADDR"); value != "" {
		host, port, err := net.SplitHostPort(value)
		if err != nil {
			return nil, fmt.Errorf("GATEWAY_ADDR: %w", err)
		}
		portNumber, err := strconv.Atoi(port)
		if err != nil {
			return nil, fmt.Errorf("GATEWAY_ADDR port: %w", err)
		}
		config.Sys.HttpAddr, config.Sys.HttpPort = host, portNumber
	}
	if value := os.Getenv("GATEWAY_DB"); value != "" {
		config.Db.Path = value
	}
	if value, ok := os.LookupEnv("GATEWAY_STATIC"); ok {
		config.Web.StaticDir = value
	}
	if value, ok := os.LookupEnv("GATEWAY_MASTER_KEY"); ok && strings.TrimSpace(value) != "" {
		config.Security.MasterKey = strings.TrimSpace(value)
	}
	if config.Sys.HttpPort < 1 || config.Sys.HttpPort > 65535 {
		return nil, fmt.Errorf("sys.http-port must be between 1 and 65535")
	}
	config.MCP.DeploymentIP = strings.TrimSpace(config.MCP.DeploymentIP)
	if net.ParseIP(config.MCP.DeploymentIP) == nil {
		return nil, fmt.Errorf("mcp.deployment-ip must be a valid IP address")
	}
	config.Web.MCPBaseURL = "http://" + net.JoinHostPort(config.MCP.DeploymentIP, strconv.Itoa(config.Sys.HttpPort))
	if strings.TrimSpace(config.Db.Path) == "" {
		return nil, fmt.Errorf("db.path must not be empty")
	}
	if err := config.CallProtection.Validate(); err != nil {
		return nil, fmt.Errorf("call-protection: %w", err)
	}
	if err := config.ToolChangeEmail.Validate(); err != nil {
		return nil, err
	}
	if err := config.validateJobs(); err != nil {
		return nil, err
	}

	if err := config.validateObservation(); err != nil {
		return nil, err
	}
	for _, raw := range config.Security.AllowedUpstreamCIDRs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("security.allowed-upstream-cidrs must not contain empty entries")
		}
		if _, err := netip.ParsePrefix(trimmed); err != nil {
			return nil, fmt.Errorf("security.allowed-upstream-cidrs %q: %w", raw, err)
		}
	}
	return config, nil
}

// Loading happens inside Wire, not during package initialization, so startup
// failures are returned and tests can inject configuration without global state.
func ProvideCfg() (*Cfg, error)     { return NewCfg(configFilepath()) }
func ProvideSysCfg(c *Cfg) *SysCfg { return &c.Sys }
func ProvideLogCfg(c *Cfg) *log.Cfg { return &c.Log }
func ProvideDbCfg(c *Cfg) *DbCfg    { return &c.Db }
func ProvideWebCfg(c *Cfg) *WebCfg  { return &c.Web }

func ProvideToolSyncCfg(c *Cfg) *ToolSyncCfg { return &c.ToolSync }

func ProvideHealthCheckCfg(c *Cfg) *HealthCheckCfg { return &c.HealthCheck }
