package repo

import (
	"context"
	"fmt"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func analysisScope(db *gorm.DB, q model.AnalysisQuery, column string) *gorm.DB {
	db = db.Where(column+" >= ? AND "+column+" < ?", q.From, q.To)
	if len(q.ServerIds) > 0 {
		db = db.Where("server_id IN ?", q.ServerIds)
	}
	return db
}
func callScope(db *gorm.DB, q model.AnalysisQuery) *gorm.DB {
	scope := q
	if q.VirtualMCPId > 0 {
		scope.ServerIds = nil
	}
	db = analysisScope(db.Model(&model.ToolCallRecord{}), scope, "started_at")
	if q.VirtualMCPId > 0 {
		db = db.Where("virtual_mcp_id = ?", q.VirtualMCPId)
	}
	if q.ToolName != "" {
		db = db.Where("gateway_tool_name = ?", q.ToolName)
	}
	return db
}
func ratio(n, d int64) *float64 {
	if d == 0 {
		return nil
	}
	v := float64(n) * 100 / float64(d)
	return &v
}
func pointTimes(q model.AnalysisQuery) [][2]time.Time {
	result := [][2]time.Time{}
	for at := q.From; at.Before(q.To); at = at.Add(time.Duration(q.BucketSeconds) * time.Second) {
		result = append(result, [2]time.Time{at, minTime(at.Add(time.Duration(q.BucketSeconds)*time.Second), q.To)})
	}
	return result
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
func (r *Gateway) Analysis(ctx context.Context, q model.AnalysisQuery, now time.Time) (*model.AnalysisResult, error) {
	if q.BucketSeconds <= 0 || q.BucketSeconds > int64((1<<63-1)/time.Second) {
		return nil, fmt.Errorf("invalid analysis bucket size")
	}
	result := &model.AnalysisResult{GeneratedAt: now, Query: q}
	// One read snapshot gives summary, trend and comparison consistent denominators.
	err := readSnapshot(r.DB.WithContext(ctx), func(tx *gorm.DB) error {
		if e := analysisCoverage(tx, q, &result.Coverage); e != nil {
			return e
		}
		current, e := r.analysisPeriod(tx, q, now)
		if e != nil {
			return e
		}
		result.Current = *current
		if q.Compare {
			previous := q
			previous.To = q.From
			previous.From = q.From.Add(-q.To.Sub(q.From))
			result.Previous, e = r.analysisPeriod(tx, previous, now)
			if e != nil {
				return e
			}
		}
		return nil
	})
	return result, err
}
func analysisCoverage(tx *gorm.DB, q model.AnalysisQuery, c *model.AnalysisCoverage) error {
	// Read typed datetime columns rather than SQLite MIN(datetime)'s untyped text.
	for _, spec := range []struct {
		table, column, where string
		target               **time.Time
	}{
		{"mcp_tool_call_records", "started_at", "1=1", &c.CallsSince},
		{"mcp_server_health_events", "occurred_at", "1=1", &c.HealthSince},
		{"mcp_server_health_events", "occurred_at", "check_outcome IN ('success','failure')", &c.ProbeSamplesSince},
		{"mcp_tool_sync_records", "started_at", "1=1", &c.SyncSince},
	} {
		var rows []struct{ At time.Time }
		db := tx.Table(spec.table).Select(spec.column + " AS at").Where(spec.where)
		if len(q.ServerIds) > 0 && !(spec.table == "mcp_tool_call_records" && q.VirtualMCPId > 0) {
			db = db.Where("server_id IN ?", q.ServerIds)
		}
		if spec.table == "mcp_tool_call_records" && q.VirtualMCPId > 0 {
			db = db.Where("virtual_mcp_id = ?", q.VirtualMCPId)
		}
		if spec.table == "mcp_tool_call_records" && q.ToolName != "" {
			db = db.Where("gateway_tool_name = ?", q.ToolName)
		}
		if e := db.Order(spec.column).Limit(1).Scan(&rows).Error; e != nil {
			return e
		}
		if len(rows) > 0 {
			at := rows[0].At
			*spec.target = &at
		}
	}
	return nil
}
func (r *Gateway) analysisPeriod(tx *gorm.DB, q model.AnalysisQuery, now time.Time) (*model.AnalysisPeriod, error) {
	p := &model.AnalysisPeriod{From: q.From, To: q.To, Trend: []model.CallPoint{}, Servers: []model.CallGroup{}, Tools: []model.CallGroup{}, Errors: []model.ErrorGroup{}, Latency: []model.LatencyBand{}}
	all, e := aggregateCalls(tx, q, "all")
	if e != nil {
		return nil, e
	}
	if len(all) > 0 {
		p.Calls = all[0].CallStats
	}
	groups, e := aggregateCalls(tx, q, "bucket")
	if e != nil {
		return nil, e
	}
	byBucket := map[string]model.CallStats{}
	for _, g := range groups {
		byBucket[g.Key] = g.CallStats
	}
	for i, t := range pointTimes(q) {
		p.Trend = append(p.Trend, model.CallPoint{At: t[0], Until: t[1], CallStats: byBucket[bucketKey(i)]})
	}
	p.Servers, e = aggregateCalls(tx, q, "server")
	if e != nil {
		return nil, e
	}
	p.Tools, e = aggregateCalls(tx, q, "tool")
	if e != nil {
		return nil, e
	}
	p.Hourly = []model.NamedCount{}
	if e = callScope(tx, q).Select(dialect(tx).hourSQL() + " AS name, COUNT(*) AS count").Group("name").Order("name").Scan(&p.Hourly).Error; e != nil {
		return nil, e
	}
	p.Errors, e = analysisErrors(tx, q)
	if e != nil {
		return nil, e
	}
	p.ErrorTrend, e = analysisErrorTrend(tx, q)
	if e != nil {
		return nil, e
	}
	p.Latency, e = analysisLatency(tx, q)
	if e != nil {
		return nil, e
	}
	p.Health, e = r.analysisHealth(tx, q, now)
	if e != nil {
		return nil, e
	}
	p.Sync, e = analysisSync(tx, q)
	return p, e
}
func (r *Gateway) AnalysisOptions(ctx context.Context) (*model.AnalysisOptions, error) {
	options := &model.AnalysisOptions{Servers: []model.AnalysisServerOption{}, Tools: []model.AnalysisToolOption{}}
	err := readSnapshot(r.DB.WithContext(ctx), func(tx *gorm.DB) error {
		e := tx.Raw(`SELECT ids.id, COALESCE(s.name, MAX(ids.name)) AS name, (s.id IS NULL OR s.deleted_at IS NOT NULL) AS deleted
 FROM (SELECT id,name FROM mcp_servers UNION SELECT server_id AS id,MAX(server_name) AS name FROM mcp_tool_call_records WHERE server_id>0 GROUP BY server_id UNION SELECT server_id AS id,MAX(server_name) AS name FROM mcp_server_health_events GROUP BY server_id UNION SELECT server_id AS id,MAX(server_name) AS name FROM mcp_tool_sync_records GROUP BY server_id) AS ids
 LEFT JOIN mcp_servers s ON s.id=ids.id GROUP BY ids.id,s.id,s.name,s.deleted_at ORDER BY ids.id`).Scan(&options.Servers).Error
		if e != nil {
			return e
		}
		return tx.Raw(`SELECT server_id,name FROM (SELECT server_id,gateway_name AS name FROM mcp_tools WHERE deleted_at IS NULL UNION SELECT server_id,gateway_tool_name AS name FROM mcp_tool_call_records WHERE server_id>0 AND gateway_tool_name<>'') AS tools ORDER BY server_id,name`).Scan(&options.Tools).Error
	})
	return options, err
}
