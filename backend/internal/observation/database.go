package observation

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

type queryObservation struct {
	ctx              context.Context
	span             trace.Span
	started          time.Time
	operation, table string
}

const queryKey = "veken:db:observation"

func databaseTable(name string) string {
	switch name {
	case "mcp_servers", "mcp_tools", "mcp_tool_sync_records", "mcp_server_health_states", "mcp_server_health_events", "mcp_tool_call_records":
		return name
	default:
		return "other"
	}
}

func databaseSystem(db *gorm.DB) string {
	name := db.Dialector.Name()
	if name == "postgres" {
		return "postgresql"
	}
	return name
}

func (r *Recorder) observeDatabase() error {
	if !r.cfg.Telemetry.DatabaseEnabled {
		return nil
	}
	system := databaseSystem(r.db)
	before := func(operation string) func(*gorm.DB) {
		return func(db *gorm.DB) {
			parent := db.Statement.Context
			table := databaseTable(db.Statement.Table)
			ctx, span := r.telemetry.tracer.Start(parent, operation+" "+table, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.String("db.system.name", system), attribute.String("db.operation.name", operation), attribute.String("db.collection.name", table)))
			db.InstanceSet(queryKey, &queryObservation{ctx: parent, span: span, started: time.Now(), operation: operation, table: table})
			db.Statement.Context = ctx
		}
	}
	after := func(db *gorm.DB) {
		value, ok := db.InstanceGet(queryKey)
		if !ok {
			return
		}
		q := value.(*queryObservation)
		// Restore the original context so a reused session doesn't parent later queries
		// to a span that has already ended.
		ctx := db.Statement.Context
		db.Statement.Context = q.ctx
		elapsed := time.Since(q.started)
		status := "success"
		failed := db.Error != nil && !errors.Is(db.Error, gorm.ErrRecordNotFound)
		if failed {
			status = "error"
			q.span.SetStatus(codes.Error, "Database operation failed")
			q.span.SetAttributes(attribute.String("error.type", "database"))
		}
		if errors.Is(db.Error, gorm.ErrRecordNotFound) {
			status = "not_found"
		}
		attrs := []attribute.KeyValue{attribute.String("db.system.name", system), attribute.String("db.operation.name", q.operation), attribute.String("db.collection.name", q.table), attribute.String("status", status)}
		r.telemetry.dbDuration.Record(context.WithoutCancel(ctx), elapsed.Seconds(), metric.WithAttributes(attrs...))
		q.span.SetAttributes(attribute.Int64("db.response.returned_rows", max(0, db.RowsAffected)))
		if failed || r.slow(elapsed) {
			r.Event(ctx, "db.operation.completed", failed || r.slow(elapsed), append(attrs, attribute.Int64("duration_ms", elapsed.Milliseconds()), attribute.Bool("slow", r.slow(elapsed)))...)
		}
		q.span.End()
	}
	// Register before the full callback chain to include preload/scan time.
	callbacks := []struct {
		operation     string
		before, after func(string, func(*gorm.DB)) error
	}{
		{"INSERT", r.db.Callback().Create().Before("*").Register, r.db.Callback().Create().After("*").Register},
		{"SELECT", r.db.Callback().Query().Before("*").Register, r.db.Callback().Query().After("*").Register},
		{"UPDATE", r.db.Callback().Update().Before("*").Register, r.db.Callback().Update().After("*").Register},
		{"DELETE", r.db.Callback().Delete().Before("*").Register, r.db.Callback().Delete().After("*").Register},
		{"EXEC", r.db.Callback().Raw().Before("*").Register, r.db.Callback().Raw().After("*").Register},
		{"ROW", r.db.Callback().Row().Before("*").Register, r.db.Callback().Row().After("*").Register},
	}
	for _, c := range callbacks {
		if err := c.before("veken:observe:before", before(c.operation)); err != nil {
			return err
		}
		if err := c.after("veken:observe:after", after); err != nil {
			return err
		}
	}
	return nil
}
