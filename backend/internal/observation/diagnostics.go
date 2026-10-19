package observation

import (
	"sync/atomic"

	"github.com/go-logr/logr"
)

// OTel 1.47 exposes batch-queue loss through its public diagnostic logger.
// Keep this mapping beside the pinned SDK integration, outside call execution.
type diagnostics struct {
	report       func(string)
	dropped      func(string, int64)
	traceDropped atomic.Uint64
}

func (d *diagnostics) Init(logr.RuntimeInfo)          {}
func (d *diagnostics) Enabled(int) bool               { return true }
func (d *diagnostics) WithName(string) logr.LogSink   { return d }
func (d *diagnostics) WithValues(...any) logr.LogSink { return d }
func (d *diagnostics) Error(error, string, ...any)    { d.report("otel_internal") }
func (d *diagnostics) Info(_ int, _ string, values ...any) {
	for i := 0; i+1 < len(values); i += 2 {
		key, ok := values[i].(string)
		if !ok {
			continue
		}
		var count uint64
		switch v := values[i+1].(type) {
		case uint64:
			count = v
		case uint32:
			count = uint64(v)
		case int:
			if v > 0 {
				count = uint64(v)
			}
		case int64:
			if v > 0 {
				count = uint64(v)
			}
		}
		if key == "dropped" && count > 0 {
			d.dropped("logs", int64(count))
		}
		if key == "total_dropped" {
			old := d.traceDropped.Swap(count)
			if count > old {
				d.dropped("traces", int64(count-old))
			}
		}
	}
}
