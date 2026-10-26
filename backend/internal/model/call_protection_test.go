package model

import "testing"

func ptr(v int) *int { return &v }
func TestProtectionInheritanceAndZero(t *testing.T) {
	defaults := DefaultCallProtection()
	defaults.MaxConcurrent = 7
	p := (CallProtection{MaxQueued: ptr(0), RequestsPerSecond: ptr(0), ExecuteTimeoutMs: ptr(90000)}).Resolve(defaults)
	if p.MaxConcurrent != 7 || p.MaxQueued != 0 || p.ExecuteTimeoutMs != 90000 || p.TotalTimeoutMs != defaults.TotalTimeoutMs {
		t.Fatalf("%+v", p)
	}
	for _, o := range []CallProtection{{MaxConcurrent: ptr(0)}, {MaxQueued: ptr(-1)}, {TotalTimeoutMs: ptr(0)}, {RequestsPerSecond: ptr(-1)}} {
		if o.Resolve(defaults).Validate() == nil {
			t.Fatalf("invalid accepted: %+v", o)
		}
	}
}
