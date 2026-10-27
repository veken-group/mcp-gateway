package infra

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

type ToolChangeEmailCfg struct {
	Enabled    bool          `mapstructure:"enabled"`
	Host       string        `mapstructure:"host"`
	Port       int           `mapstructure:"port"`
	Security   string        `mapstructure:"security"`
	Username   string        `mapstructure:"username"`
	Password   string        `mapstructure:"password"`
	From       string        `mapstructure:"from"`
	To         []string      `mapstructure:"to"`
	ConsoleURL string        `mapstructure:"console-url"`
	Timeout    time.Duration `mapstructure:"timeout"`
}

func (c ToolChangeEmailCfg) Validate() error {
	if !c.Enabled {
		return nil
	}
	if strings.TrimSpace(c.Host) == "" || strings.ContainsAny(c.Host, "\r\n") || c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("tool-change-email: invalid SMTP host or port")
	}
	if c.Security != "starttls" && c.Security != "tls" && c.Security != "none" {
		return fmt.Errorf("tool-change-email: security must be starttls, tls or none")
	}
	if (c.Username == "") != (c.Password == "") || (c.Security == "none" && c.Username != "") {
		return fmt.Errorf("tool-change-email: SMTP credentials require both username and password and TLS")
	}
	addresses := append([]string{c.From}, c.To...)
	if len(c.To) == 0 {
		return fmt.Errorf("tool-change-email: at least one recipient is required")
	}
	for _, address := range addresses {
		if strings.ContainsAny(address, "\r\n") {
			return fmt.Errorf("tool-change-email: invalid email address")
		}
		if _, err := mail.ParseAddress(address); err != nil {
			return fmt.Errorf("tool-change-email: invalid email address")
		}
	}
	if c.Timeout < time.Second || c.Timeout > time.Minute {
		return fmt.Errorf("tool-change-email: timeout must be between 1s and 1m")
	}
	if c.ConsoleURL != "" {
		u, err := url.Parse(c.ConsoleURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("tool-change-email: console-url must be an HTTP(S) base URL without credentials, query or fragment")
		}
	}
	return nil
}
