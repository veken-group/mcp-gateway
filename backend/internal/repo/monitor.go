package repo

import (
	"context"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (r *Gateway) RecoverCircuitEvents(ctx context.Context) error {
	// A process boundary ends observation, not an upstream outage.
	return r.DB.WithContext(ctx).Exec(`INSERT INTO mcp_circuit_events(server_id,server_name,run_id,kind,occurred_at)
 SELECT e.server_id,e.server_name,?,'reset',? FROM mcp_circuit_events e
 WHERE e.id=(SELECT MAX(x.id) FROM mcp_circuit_events x WHERE x.server_id=e.server_id) AND e.kind NOT IN ('recovered','reset')`, r.HealthRunId, time.Now().UTC()).Error
}

// All streams keep their own durable raw records. UNION is a read-only projection.
// Time normalization makes ordering consistent for old and new SQLite timestamps.
const runtimeEventsSQL = `WITH circuit AS (
 SELECT e.*,LEAD(occurred_at) OVER(PARTITION BY server_id ORDER BY occurred_at,id) AS next_at,
 (SELECT MIN(x.occurred_at) FROM mcp_circuit_events x WHERE x.server_id=e.server_id AND x.run_id=e.run_id AND x.kind='opened' AND x.id<=e.id AND x.id>COALESCE((SELECT MAX(y.id) FROM mcp_circuit_events y WHERE y.server_id=e.server_id AND y.kind IN ('recovered','reset') AND y.id<e.id),0)) AS episode_start
 FROM mcp_circuit_events e
), sync AS (
 SELECT e.*,LAG(status) OVER(PARTITION BY server_id ORDER BY started_at,id) AS previous_status,
 (SELECT MIN(x.started_at) FROM mcp_tool_sync_records x WHERE x.server_id=e.server_id AND x.status IN ('failed','error') AND x.id<e.id AND x.id>COALESCE((SELECT MAX(y.id) FROM mcp_tool_sync_records y WHERE y.server_id=e.server_id AND y.status='success' AND y.id<e.id),0)) AS failure_start
 FROM mcp_tool_sync_records e
), health AS (
 SELECT e.*,LEAD(occurred_at) OVER(PARTITION BY server_id ORDER BY occurred_at,id) AS next_at FROM mcp_server_health_events e
), events AS (
 SELECT 'call:'||id AS key,'call' AS kind,server_id,server_name,strftime('%Y-%m-%dT%H:%M:%fZ',started_at) AS at_text,'' AS end_text,status,error_type,error_summary AS summary,call_id,id AS record_id,duration_ms,'' AS started_text,
 json_object('工具',gateway_tool_name,'阶段',phase,'结果已确定',outcome_known,'排队耗时（ms）',queue_duration_ms,'连接耗时（ms）',connect_duration_ms,'执行耗时（ms）',execute_duration_ms) AS details
 FROM mcp_tool_call_records WHERE status NOT IN ('success','running')
 UNION ALL
 SELECT 'circuit:'||e.id,'circuit',e.server_id,COALESCE(NULLIF(e.server_name,''),s.name,'已删除 Server'),strftime('%Y-%m-%dT%H:%M:%fZ',e.occurred_at),COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',e.next_at),''),e.kind,'circuit_'||e.kind,
 CASE e.kind WHEN 'opened' THEN '连续连接失败或执行超时，暂停调用' WHEN 'recovered' THEN '试调用成功，确认恢复' WHEN 'probing' THEN '正在试调用' WHEN 'waiting' THEN '试调用未证明恢复，等待下一次试调用' ELSE '进程重启，先前状态观察结束，未确认恢复' END,e.call_id,COALESCE((SELECT id FROM mcp_tool_call_records WHERE call_id=e.call_id),0),
 CASE WHEN e.kind='recovered' THEN MAX(0,CAST((julianday(e.occurred_at)-julianday(e.episode_start))*86400000 AS INTEGER)) ELSE 0 END,
 COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',e.episode_start),''),'{}'
 FROM circuit e LEFT JOIN mcp_servers s ON s.id=e.server_id
 UNION ALL
 SELECT 'health:'||id,'health',server_id,server_name,strftime('%Y-%m-%dT%H:%M:%fZ',occurred_at),COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',next_at),''),CASE WHEN event_type='recovered' THEN 'recovered' ELSE to_status END,error_category,
 CASE WHEN event_type='recovered' THEN '健康检查确认恢复' WHEN error_message<>'' THEN error_message ELSE event_type END,'',id,CASE WHEN event_type='recovered' AND recovery_started_at IS NOT NULL THEN MAX(0,CAST((julianday(occurred_at)-julianday(recovery_started_at))*86400000 AS INTEGER)) ELSE COALESCE(outage_duration_ms,duration_ms) END,COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',COALESCE(recovery_started_at,unhealthy_since)),''),
 json_object('事件',event_type,'探测结果',check_outcome,'触发来源',source,'之前状态',from_status,'当前状态',to_status,'检查耗时（ms）',duration_ms) FROM health
 UNION ALL
 SELECT 'sync:'||id,'sync',server_id,server_name,strftime('%Y-%m-%dT%H:%M:%fZ',COALESCE(finished_at,started_at)),COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',finished_at),''),
 CASE WHEN status='success' AND previous_status IN ('failed','error') THEN 'recovered' ELSE status END,'',error_message,'',id,
 CASE WHEN status='success' AND previous_status IN ('failed','error') THEN MAX(0,CAST((julianday(finished_at)-julianday(failure_start))*86400000 AS INTEGER)) ELSE duration_ms END,
 COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ',failure_start),''),
 json_object('触发来源',"trigger",'尝试次数',attempt,'同步前工具数',tools_before,'同步后工具数',tools_after,'新增',added,'更新',updated,'删除',removed,'同步耗时（ms）',duration_ms) FROM sync
) `

type eventRow struct {
	model.RuntimeEvent
	AtText      string
	EndText     string
	StartedText string
}

func eventRows(rows []eventRow) []model.RuntimeEvent {
	out := make([]model.RuntimeEvent, 0, len(rows))
	for _, row := range rows {
		e := row.RuntimeEvent
		e.OccurredAt, _ = time.Parse(time.RFC3339Nano, row.AtText)
		if row.StartedText != "" {
			at, err := time.Parse(time.RFC3339Nano, row.StartedText)
			if err == nil {
				e.StartedAt = &at
			}
		}
		if row.EndText != "" {
			at, err := time.Parse(time.RFC3339Nano, row.EndText)
			if err == nil {
				e.EndedAt = &at
			}
		}
		out = append(out, e)
	}
	return out
}
func eventScope(tx *gorm.DB, q model.EventQuery, window bool) *gorm.DB {
	db := tx.Table("events")
	if q.VirtualMCPId > 0 {
		db = db.Where("(kind='call' AND record_id IN (SELECT id FROM mcp_tool_call_records WHERE virtual_mcp_id=?)) OR (kind<>'call' AND server_id IN ?)", q.VirtualMCPId, q.ServerIds)
	} else if len(q.ServerIds) > 0 {
		db = db.Where("server_id IN ?", q.ServerIds)
	}
	if q.ExcludeCalls {
		db = db.Where("kind <> 'call'")
	}
	if q.Kind == "anomaly" {
		db = db.Where("(kind='call' OR kind='circuit' OR (kind='health' AND status IN ('degraded','unhealthy','recovered')) OR (kind='sync' AND status NOT IN ('success','running')))")
	} else if q.Kind != "" {
		db = db.Where("kind=?", q.Kind)
	}
	if window {
		db = db.Where("at_text >= ? AND at_text < ?", q.From.Format("2006-01-02T15:04:05.000Z"), q.To.Format("2006-01-02T15:04:05.000Z"))
	}
	return db
}
func (r *Gateway) RuntimeEvents(ctx context.Context, q model.EventQuery) (*model.EventPage, error) {
	sql := runtimeEventsSQL
	// Restrict window functions to this entity's sources before scanning history.
	if len(q.ServerIds) > 0 {
		ids := make([]string, len(q.ServerIds))
		for i, id := range q.ServerIds {
			ids[i] = strconv.FormatUint(uint64(id), 10)
		}
		list := strings.Join(ids, ",")
		for _, table := range []string{"mcp_circuit_events", "mcp_tool_sync_records", "mcp_server_health_events"} {
			sql = strings.ReplaceAll(sql, "FROM "+table+" e\n", "FROM "+table+" e WHERE e.server_id IN ("+list+")\n")
		}
	}
	out := &model.EventPage{GeneratedAt: time.Now().UTC(), Items: []model.RuntimeEvent{}, Trend: []model.EventPoint{}, Intervals: []model.RuntimeEvent{}}
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scope := func() *gorm.DB { return eventScope(tx, q, true) }
		rows := []eventRow{}
		if !q.IntervalsOnly {
			if err := tx.Raw(sql+"SELECT COUNT(*) FROM (?)", scope().Select("key")).Scan(&out.Total).Error; err != nil {
				return err
			}
			if !q.SummaryOnly {
				if err := tx.Raw(sql+"SELECT * FROM (?) ORDER BY at_text DESC,key DESC LIMIT ? OFFSET ?", scope(), q.PageSize, (q.Page-1)*q.PageSize).Scan(&rows).Error; err != nil {
					return err
				}
				out.Items = eventRows(rows)
			}
			var counts []struct {
				Bucket int
				Kind   string
				Count  int64
			}
			// Group all matching events, independently of the visible page.
			if err := tx.Raw(sql+`SELECT `+strings.ReplaceAll(bucketSQL, "started_at", "at_text")+` AS bucket,kind,COUNT(*) AS count FROM (?) GROUP BY bucket,kind`, append(bucketArgs(q.AnalysisQuery), scope())...).Scan(&counts).Error; err != nil {
				return err
			}
			for _, p := range counts {
				out.Trend = append(out.Trend, model.EventPoint{At: q.From.Add(time.Duration(int64(p.Bucket)*q.BucketSeconds) * time.Second), Kind: p.Kind, Count: p.Count})
			}
			if q.SummaryOnly {
				return nil
			}
		}
		// State bands include the preceding state at the left boundary. Limit visual detail, never raw history.
		rows = nil
		intervals := eventScope(tx, q, false).Where("kind IN ('circuit','health') AND at_text < ? AND (end_text='' OR end_text > ?)", q.To.Format("2006-01-02T15:04:05.000Z"), q.From.Format("2006-01-02T15:04:05.000Z"))
		if q.IntervalsOnly {
			// Sync is a point observation, never a carried-forward availability state.
			intervals = eventScope(tx, q, false).Where("(kind IN ('circuit','health') AND at_text < ? AND (end_text='' OR end_text > ?)) OR (kind='sync' AND at_text >= ? AND at_text < ?)", q.To.Format("2006-01-02T15:04:05.000Z"), q.From.Format("2006-01-02T15:04:05.000Z"), q.From.Format("2006-01-02T15:04:05.000Z"), q.To.Format("2006-01-02T15:04:05.000Z"))
		}
		if err := tx.Raw(sql+"SELECT * FROM (?) ORDER BY at_text DESC,key DESC LIMIT 501", intervals).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) > 500 {
			out.IntervalsTruncated = true
			rows = rows[:500]
		}
		out.Intervals = []model.RuntimeEvent{}
		for _, e := range eventRows(rows) {
			if e.Kind == "circuit" && e.Status == "opened" {
				cooldown := e.OccurredAt.Add(30 * time.Second)
				if cooldown.Before(q.To) && (e.EndedAt == nil || cooldown.Before(*e.EndedAt)) {
					waiting := e
					waiting.Key += ":cooldown"
					waiting.Status = "waiting"
					waiting.Summary = "冷却期已结束，等待实际试调用，尚未确认恢复"
					waiting.OccurredAt = cooldown
					e.EndedAt = &cooldown
					if cooldown.After(q.From) {
						out.Intervals = append(out.Intervals, e)
					}
					out.Intervals = append(out.Intervals, waiting)
					continue
				}
			}
			out.Intervals = append(out.Intervals, e)
		}
		return nil
	})
	return out, err
}

func (r *Gateway) MonitorScope(ctx context.Context, kind string, id uint) (model.AnalysisQuery, []model.Server, error) {
	q := model.AnalysisQuery{}
	servers := []model.Server{}
	if kind == "server" {
		s, err := r.ServerView(ctx, id)
		if err != nil {
			return q, nil, err
		}
		servers = append(servers, *s)
		q.ServerIds = []uint{id}
	} else {
		var v model.VirtualMCP
		if err := r.DB.WithContext(ctx).First(&v, id).Error; err != nil {
			return q, nil, err
		}
		q.VirtualMCPId = id
		if err := r.DB.WithContext(ctx).Where("id IN (SELECT server_id FROM mcp_virtual_mcp_sources WHERE virtual_mcp_id=?)", id).Order("id").Find(&servers).Error; err != nil {
			return q, nil, err
		}
		if err := r.populateServerViews(ctx, servers); err != nil {
			return q, nil, err
		}
		for _, s := range servers {
			q.ServerIds = append(q.ServerIds, s.Id)
		}
		// An empty virtual entry must never fall back to global upstream history.
		if len(q.ServerIds) == 0 {
			q.ServerIds = []uint{0}
		}
	}
	return q, servers, nil
}
func ScopeKey(kind string, id uint) string { return fmt.Sprintf("%s:%d", kind, id) }

// MonitorCallSummary computes only numeric summaries. It does not build time
// buckets, rankings, error series, health observations or state intervals.
func (r *Gateway) MonitorCallSummary(ctx context.Context, q model.AnalysisQuery) (*model.MonitorCallSummary, error) {
	out := &model.MonitorCallSummary{}
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range []struct {
			query  model.AnalysisQuery
			target *model.CallStats
		}{
			{query: q, target: &out.Selected},
			{query: model.AnalysisQuery{From: time.Time{}, To: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC), ServerIds: q.ServerIds, VirtualMCPId: q.VirtualMCPId, ToolName: q.ToolName}, target: &out.AllTime},
		} {
			rows, err := aggregateCalls(tx, item.query, "all")
			if err != nil {
				return err
			}
			if len(rows) > 0 {
				*item.target = rows[0].CallStats
			}
		}
		return nil
	})
	return out, err
}

// Tool cards include current catalog entries with zero calls and retained
// tools that have observations in the selected window, scoped to this entry.
func (r *Gateway) MonitorTools(ctx context.Context, q model.AnalysisQuery) ([]model.MonitorToolSummary, error) {
	out := []model.MonitorToolSummary{}
	err := r.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		catalog := tx.Table("mcp_tools t").Where("t.deleted_at IS NULL AND t.server_id IN ?", q.ServerIds)
		if q.VirtualMCPId > 0 {
			catalog = catalog.Joins("JOIN mcp_virtual_mcp_sources vs ON vs.server_id=t.server_id AND vs.virtual_mcp_id=?", q.VirtualMCPId).
				Where("vs.mode=? OR (vs.mode=? AND EXISTS (SELECT 1 FROM mcp_virtual_mcp_source_tools st WHERE st.virtual_mcp_id=vs.virtual_mcp_id AND st.server_id=t.server_id AND st.tool_name=t.name))", model.VirtualMCPSourceModeAll, model.VirtualMCPSourceModeSelected)
		}
		var tools []model.Tool
		if err := catalog.Select("t.*").Find(&tools).Error; err != nil {
			return err
		}
		byName := map[string]model.MonitorToolSummary{}
		for _, tool := range tools {
			byName[tool.GatewayName] = model.MonitorToolSummary{ToolName: tool.GatewayName, ServerId: tool.ServerId, Current: true}
		}
		rows, err := aggregateCalls(tx, q, "tool")
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.ToolName == "" {
				continue
			}
			card := byName[row.ToolName]
			card.ToolName, card.ServerId = row.ToolName, row.ServerId
			card.Total, card.SuccessRate, card.Failed, card.Rejected, card.P95Ms = row.Total, row.SuccessRate, row.Failed, row.Rejected, row.P95Ms
			byName[row.ToolName] = card
		}
		for _, card := range byName {
			out = append(out, card)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].ToolName < out[j].ToolName
	})
	return out, err
}
