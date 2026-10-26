package model

import "fmt"

// Nil fields inherit startup configuration; zero explicitly disables queueing or rate limiting.
type CallProtection struct {
	MaxConcurrent     *int `json:"maxConcurrent,omitempty"`
	MaxQueued         *int `json:"maxQueued,omitempty"`
	QueueTimeoutMs    *int `json:"queueTimeoutMs,omitempty"`
	ConnectTimeoutMs  *int `json:"connectTimeoutMs,omitempty"`
	ExecuteTimeoutMs  *int `json:"executeTimeoutMs,omitempty"`
	TotalTimeoutMs    *int `json:"totalTimeoutMs,omitempty"`
	RequestsPerSecond *int `json:"requestsPerSecond,omitempty"`
}

type CallProtectionPolicy struct {
	MaxConcurrent     int `json:"maxConcurrent" mapstructure:"max-concurrent"`
	MaxQueued         int `json:"maxQueued" mapstructure:"max-queued"`
	QueueTimeoutMs    int `json:"queueTimeoutMs" mapstructure:"queue-timeout-ms"`
	ConnectTimeoutMs  int `json:"connectTimeoutMs" mapstructure:"connect-timeout-ms"`
	ExecuteTimeoutMs  int `json:"executeTimeoutMs" mapstructure:"execute-timeout-ms"`
	TotalTimeoutMs    int `json:"totalTimeoutMs" mapstructure:"total-timeout-ms"`
	RequestsPerSecond int `json:"requestsPerSecond" mapstructure:"requests-per-second"`
}

func DefaultCallProtection() CallProtectionPolicy {
	return CallProtectionPolicy{MaxConcurrent: 10, MaxQueued: 20, QueueTimeoutMs: 2000, ConnectTimeoutMs: 8000, ExecuteTimeoutMs: 30000, TotalTimeoutMs: 30000}
}
func (o CallProtection) Resolve(p CallProtectionPolicy) CallProtectionPolicy {
	for _, f := range []struct {
		v      *int
		target *int
	}{
		{o.MaxConcurrent, &p.MaxConcurrent}, {o.MaxQueued, &p.MaxQueued}, {o.QueueTimeoutMs, &p.QueueTimeoutMs},
		{o.ConnectTimeoutMs, &p.ConnectTimeoutMs}, {o.ExecuteTimeoutMs, &p.ExecuteTimeoutMs}, {o.TotalTimeoutMs, &p.TotalTimeoutMs}, {o.RequestsPerSecond, &p.RequestsPerSecond},
	} {
		if f.v != nil {
			*f.target = *f.v
		}
	}
	return p
}
func (p CallProtectionPolicy) Validate() error {
	for _, f := range []struct {
		name            string
		value, min, max int
	}{
		{"最大并发", p.MaxConcurrent, 1, 10000}, {"排队上限", p.MaxQueued, 0, 10000},
		{"排队超时", p.QueueTimeoutMs, 0, 60000}, {"连接超时", p.ConnectTimeoutMs, 1, 3600000},
		{"执行超时", p.ExecuteTimeoutMs, 1, 3600000}, {"总超时", p.TotalTimeoutMs, 1, 3600000},
		{"每秒请求数", p.RequestsPerSecond, 0, 100000},
	} {
		if f.value < f.min || f.value > f.max {
			return fmt.Errorf("%s须在 %d～%d 之间", f.name, f.min, f.max)
		}
	}
	return nil
}
