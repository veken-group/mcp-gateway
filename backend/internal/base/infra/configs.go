package infra

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ronannnn/infra/components/log"
	"github.com/spf13/viper"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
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

type DbCfg struct {
	Driver          string `mapstructure:"driver"`
	DSN             string `mapstructure:"dsn"`
	ExpectedDB      string `mapstructure:"expected_db"`
	MaxOpenConns    int    `mapstructure:"max_open_conns"`
	MaxIdleConns    int    `mapstructure:"max_idle_conns"`
	Path            string `mapstructure:"path"`
	SkipAutoMigrate bool   `mapstructure:"-"`
}

// Normalize also applies to callers constructing DbCfg without a TOML file.
func (c *DbCfg) Normalize() error {
	c.Driver = strings.ToLower(strings.TrimSpace(c.Driver))
	c.DSN = strings.TrimSpace(c.DSN)
	if c.Driver != "" && c.Driver != "sqlite" && c.Driver != "postgres" {
		return fmt.Errorf("db.driver must be sqlite or postgres")
	}
	if strings.HasPrefix(c.DSN, "postgres://") || strings.HasPrefix(c.DSN, "postgresql://") {
		c.Driver = "postgres"
	}
	if c.Driver == "" {
		c.Driver = "sqlite"
	}
	if c.Driver == "sqlite" {
		if c.DSN != "" {
			if strings.Contains(c.DSN, "://") || (!strings.HasPrefix(c.DSN, "file:") && strings.Contains(c.DSN, "=")) {
				return fmt.Errorf("unsupported SQLite DSN")
			}
			c.Path = c.DSN
		}
		if strings.TrimSpace(c.Path) == "" {
			return fmt.Errorf("db.path must not be empty")
		}
		return nil
	}
	if c.DSN == "" {
		return fmt.Errorf("PostgreSQL requires db.dsn or a database URL")
	}
	c.ExpectedDB = strings.TrimSpace(c.ExpectedDB)
	if c.ExpectedDB == "" {
		c.ExpectedDB = "veken_mcp"
	}
	if c.MaxOpenConns == 0 {
		c.MaxOpenConns = 12
	}
	if c.MaxIdleConns == 0 {
		c.MaxIdleConns = min(4, c.MaxOpenConns)
	}
	if c.MaxOpenConns < 1 || c.MaxIdleConns < 0 || c.MaxIdleConns > c.MaxOpenConns {
		return fmt.Errorf("invalid PostgreSQL connection pool limits")
	}
	return nil
}

func (c *DbCfg) applyEnv() error {
	if v := os.Getenv("GATEWAY_DB"); v != "" {
		c.Path = v
	}
	for _, key := range []string{"VEKEN_MCP_DATABASE_URL", "GATEWAY_DATABASE_URL"} {
		if value, ok := os.LookupEnv(key); ok {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s must not be empty", key)
			}
			c.Driver, c.DSN = "postgres", value
			break
		}
	}
	if v := strings.TrimSpace(os.Getenv("VEKEN_MCP_EXPECTED_DB")); v != "" {
		c.ExpectedDB = v
	}
	if v, ok := os.LookupEnv("VEKEN_MCP_SKIP_AUTOMIGRATE"); ok {
		skip, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("invalid VEKEN_MCP_SKIP_AUTOMIGRATE")
		}
		c.SkipAutoMigrate = skip
	}
	return c.Normalize()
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
	Enterprise        enterprise.Config          `mapstructure:"enterprise"`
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

func readCfg(filename string) (*Cfg, error) {
	config := &Cfg{
		ToolChangeEmail: ToolChangeEmailCfg{Port: 587, Security: "starttls", Timeout: 20 * time.Second},
		MCP:             MCPCfg{DeploymentIP: "0.0.0.0"},
		Enterprise:      enterprise.DefaultConfig(),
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
		// Allow pure env-var startup when VEKEN_MCP_ENTERPRISE_MODE=true and no explicit config path was set.
		if os.Getenv(ConfigEnvKey) == "" && strings.EqualFold(strings.TrimSpace(os.Getenv("VEKEN_MCP_ENTERPRISE_MODE")), "true") && errorsIsNotExist(err) {
			// Proceed with built-in defaults overlaid by environment variables below.
		} else {
			return nil, fmt.Errorf("load config %s: %w", filename, err)
		}
	} else {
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
	}
	if err := config.Db.applyEnv(); err != nil {
		return nil, err
	}
	return config, nil
}

// Migration uses the same database settings without requiring any HTTP,
// encryption or signing credentials. Explicit -migrate always runs the DDL.
func MigrationDBConfig() (*DbCfg, error) {
	config, err := readCfg(configFilepath())
	if err != nil {
		return nil, err
	}
	config.Db.SkipAutoMigrate = false
	return &config.Db, nil
}

func NewCfg(filename string) (*Cfg, error) {
	config, err := readCfg(filename)
	if err != nil {
		return nil, err
	}
	if err := config.Enterprise.ApplyEnv(); err != nil {
		return nil, err
	}
	if config.Enterprise.Enabled {
		if config.Db.Driver == "postgres" {
			if config.Db.ExpectedDB != "veken_mcp" {
				return nil, fmt.Errorf("enterprise mode requires veken_mcp")
			}
			config.Db.SkipAutoMigrate = true
		}
		if err := config.Enterprise.Validate(); err != nil {
			return nil, err
		}
		// Enterprise mode ALWAYS enforces SSRF private network blocking unless explicitly allowlisted.
		config.Security.BlockPrivateNetworks = true
		if len(config.Enterprise.AllowedUpstreamCIDRs) > 0 {
			seen := map[string]bool{}
			merged := make([]string, 0, len(config.Security.AllowedUpstreamCIDRs)+len(config.Enterprise.AllowedUpstreamCIDRs))
			for _, item := range append(config.Security.AllowedUpstreamCIDRs, config.Enterprise.AllowedUpstreamCIDRs...) {
				t := strings.TrimSpace(item)
				if t != "" && !seen[t] {
					seen[t] = true
					merged = append(merged, t)
				}
			}
			config.Security.AllowedUpstreamCIDRs = merged
		}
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
	if value, ok := os.LookupEnv("GATEWAY_STATIC"); ok {
		config.Web.StaticDir = value
	}
	if value, ok := os.LookupEnv("GATEWAY_MASTER_KEY"); ok && strings.TrimSpace(value) != "" {
		config.Security.MasterKey = strings.TrimSpace(value)
	}
	if config.Enterprise.Enabled {
		if err := enterprise.ValidateMasterKey(os.Getenv("GATEWAY_MASTER_KEY")); err != nil {
			return nil, err
		}
	}
	if config.Sys.HttpPort < 1 || config.Sys.HttpPort > 65535 {
		return nil, fmt.Errorf("sys.http-port must be between 1 and 65535")
	}
	config.MCP.DeploymentIP = strings.TrimSpace(config.MCP.DeploymentIP)
	if net.ParseIP(config.MCP.DeploymentIP) == nil {
		return nil, fmt.Errorf("mcp.deployment-ip must be a valid IP address")
	}
	config.Web.MCPBaseURL = "http://" + net.JoinHostPort(config.MCP.DeploymentIP, strconv.Itoa(config.Sys.HttpPort))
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
	if _, err := mcpclient.ParseNetworkPolicy(config.Security.BlockPrivateNetworks, config.Security.AllowedUpstreamCIDRs); err != nil {
		return nil, err
	}
	return config, nil
}

func errorsIsNotExist(err error) bool {
	if err == nil {
		return false
	}
	return os.IsNotExist(err) || strings.Contains(strings.ToLower(err.Error()), "no such file") || strings.Contains(strings.ToLower(err.Error()), "cannot find the file")
}

// Loading happens inside Wire, not during package initialization, so startup
// failures are returned and tests can inject configuration without global state.
func ProvideCfg() (*Cfg, error)                      { return NewCfg(configFilepath()) }
func ProvideSysCfg(c *Cfg) *SysCfg                   { return &c.Sys }
func ProvideLogCfg(c *Cfg) *log.Cfg                  { return &c.Log }
func ProvideDbCfg(c *Cfg) *DbCfg                     { return &c.Db }
func ProvideWebCfg(c *Cfg) *WebCfg                   { return &c.Web }
func ProvideEnterpriseCfg(c *Cfg) *enterprise.Config { return &c.Enterprise }

func ProvideToolSyncCfg(c *Cfg) *ToolSyncCfg { return &c.ToolSync }

func ProvideHealthCheckCfg(c *Cfg) *HealthCheckCfg { return &c.HealthCheck }
