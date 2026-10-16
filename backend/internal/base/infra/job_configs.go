package infra

import (
	"fmt"
	"time"
)

type ToolSyncCfg struct {
	Enabled     bool          `mapstructure:"enabled"`
	Interval    time.Duration `mapstructure:"interval"`
	MaxAttempts int           `mapstructure:"max-attempts"`
	RetryDelay  time.Duration `mapstructure:"retry-delay"`
}

type HealthCheckCfg struct {
	Enabled                    bool          `mapstructure:"enabled"`
	HealthyInterval            time.Duration `mapstructure:"healthy-interval"`
	RetryInitial               time.Duration `mapstructure:"retry-initial"`
	RetryMax                   time.Duration `mapstructure:"retry-max"`
	RecoveryInterval           time.Duration `mapstructure:"recovery-interval"`
	ConfigurationErrorInterval time.Duration `mapstructure:"configuration-error-interval"`
	Timeout                    time.Duration `mapstructure:"timeout"`
	FailureThreshold           int           `mapstructure:"failure-threshold"`
	RecoveryThreshold          int           `mapstructure:"recovery-threshold"`
	MaxConcurrency             int           `mapstructure:"max-concurrency"`
	StartupSpread              time.Duration `mapstructure:"startup-spread"`
	JitterRatio                float64       `mapstructure:"jitter-ratio"`
	StaleGrace                 time.Duration `mapstructure:"stale-grace"`
	ManualCooldown             time.Duration `mapstructure:"manual-cooldown"`
	EventRetentionDays         int           `mapstructure:"event-retention-days"`
}

func defaultToolSyncCfg() ToolSyncCfg {
	return ToolSyncCfg{Enabled: true, Interval: 6 * time.Hour, MaxAttempts: 3, RetryDelay: time.Minute}
}

func defaultHealthCheckCfg() HealthCheckCfg {
	return HealthCheckCfg{
		Enabled:                    true,
		HealthyInterval:            3 * time.Hour,
		RetryInitial:               15 * time.Second,
		RetryMax:                   5 * time.Minute,
		RecoveryInterval:           15 * time.Second,
		ConfigurationErrorInterval: 5 * time.Minute,
		Timeout:                    8 * time.Second,
		FailureThreshold:           3,
		RecoveryThreshold:          2,
		MaxConcurrency:             4,
		StartupSpread:              30 * time.Second,
		JitterRatio:                0,
		StaleGrace:                 30 * time.Second,
		ManualCooldown:             5 * time.Second,
		EventRetentionDays:         30,
	}
}

func (config *Cfg) validateJobs() error {
	if config.ToolSync.Interval < 5*time.Second || config.ToolSync.Interval > 30*24*time.Hour {
		return fmt.Errorf("tool-sync.interval must be between 5s and 720h; replace daily-at with interval")
	}
	if config.ToolSync.MaxAttempts < 1 || config.ToolSync.MaxAttempts > 5 {
		return fmt.Errorf("tool-sync.max-attempts must be between 1 and 5")
	}
	if config.ToolSync.RetryDelay < time.Second {
		return fmt.Errorf("tool-sync.retry-delay must be at least 1s")
	}

	h := config.HealthCheck
	for name, duration := range map[string]time.Duration{
		"healthy-interval":             h.HealthyInterval,
		"retry-initial":                h.RetryInitial,
		"retry-max":                    h.RetryMax,
		"recovery-interval":            h.RecoveryInterval,
		"configuration-error-interval": h.ConfigurationErrorInterval,
	} {
		if duration < 5*time.Second || duration > 30*24*time.Hour {
			return fmt.Errorf("health-check.%s must be between 5s and 720h", name)
		}
	}
	if h.RetryInitial > h.RetryMax ||
		h.Timeout < time.Second || h.Timeout > 30*time.Second ||
		h.FailureThreshold < 1 || h.FailureThreshold > 10 ||
		h.RecoveryThreshold < 1 || h.RecoveryThreshold > 10 ||
		h.MaxConcurrency < 1 || h.MaxConcurrency > 32 ||
		h.StartupSpread < 0 || h.StartupSpread > time.Hour ||
		h.StaleGrace < 0 || h.StaleGrace > time.Hour ||
		h.ManualCooldown < 0 || h.ManualCooldown > time.Hour ||
		h.JitterRatio < 0 || h.JitterRatio > .5 ||
		h.EventRetentionDays < 1 || h.EventRetentionDays > 365 {
		return fmt.Errorf("invalid health-check timeout, thresholds, concurrency, retry bounds or retention")
	}
	return nil
}
