package repo

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) RecoverCircuitEvents(ctx context.Context) error {
	// A process boundary ends observation, not an upstream outage.
	return r.DB.WithContext(ctx).Exec(`INSERT INTO mcp_circuit_events(server_id,server_name,run_id,kind,occurred_at)
 SELECT e.server_id,e.server_name,?,'reset',? FROM mcp_circuit_events e
 WHERE e.id=(SELECT MAX(x.id) FROM mcp_circuit_events x WHERE x.server_id=e.server_id) AND e.kind NOT IN ('recovered','reset')`, r.HealthRunId, time.Now().UTC()).Error
}

// All streams keep their own durable raw records. UNION is a read-only projection.
func (d sqlDialect) runtimeEventsSQL() string {
	return `WITH circuit AS (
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
 SELECT 'call:'||CAST(id AS TEXT) AS key,'call' AS kind,server_id,server_name,` + d.eventTime("started_at") + ` AS event_at,NULL AS end_at,status,error_type,error_summary AS summary,call_id,id AS record_id,duration_ms,NULL AS start_at,
 ` + d.jsonObject(`'工具',gateway_tool_name,'阶段',phase,'结果已确定',outcome_known,'排队耗时（ms）',queue_duration_ms,'连接耗时（ms）',connect_duration_ms,'执行耗时（ms）',execute_duration_ms`) + ` AS details
 FROM mcp_tool_call_records WHERE status NOT IN ('success','running')
 UNION ALL
 SELECT 'circuit:'||CAST(e.id AS TEXT),'circuit',e.server_id,COALESCE(NULLIF(e.server_name,''),s.name,'已删除 Server'),` + d.eventTime("e.occurred_at") + `,` + d.eventTime("e.next_at") + `,e.kind,'circuit_'||e.kind,
 CASE e.kind WHEN 'opened' THEN '连续连接失败或执行超时，暂停调用' WHEN 'recovered' THEN '试调用成功，确认恢复' WHEN 'probing' THEN '正在试调用' WHEN 'waiting' THEN '试调用未证明恢复，等待下一次试调用' ELSE '进程重启，先前状态观察结束，未确认恢复' END,e.call_id,COALESCE((SELECT id FROM mcp_tool_call_records WHERE call_id=e.call_id),0),
 CASE WHEN e.kind='recovered' THEN ` + d.elapsedMS("e.occurred_at", "e.episode_start") + ` ELSE 0 END,
 ` + d.eventTime("e.episode_start") + `,'{}'
 FROM circuit e LEFT JOIN mcp_servers s ON s.id=e.server_id
 UNION ALL
 SELECT 'health:'||CAST(id AS TEXT),'health',server_id,server_name,` + d.eventTime("occurred_at") + `,` + d.eventTime("next_at") + `,CASE WHEN event_type='recovered' THEN 'recovered' ELSE to_status END,error_category,
 CASE WHEN event_type='recovered' THEN '健康检查确认恢复' WHEN error_message<>'' THEN error_message ELSE event_type END,'',id,CASE WHEN event_type='recovered' AND recovery_started_at IS NOT NULL THEN ` + d.elapsedMS("occurred_at", "recovery_started_at") + ` ELSE COALESCE(outage_duration_ms,duration_ms) END,` + d.eventTime("COALESCE(recovery_started_at,unhealthy_since)") + `,
 ` + d.jsonObject(`'事件',event_type,'探测结果',check_outcome,'触发来源',source,'之前状态',from_status,'当前状态',to_status,'检查耗时（ms）',duration_ms`) + ` FROM health
 UNION ALL
 SELECT 'sync:'||CAST(id AS TEXT),'sync',server_id,server_name,` + d.eventTime("COALESCE(finished_at,started_at)") + `,` + d.eventTime("finished_at") + `,
 CASE WHEN status='success' AND previous_status IN ('failed','error') THEN 'recovered' ELSE status END,'',error_message,'',id,
 CASE WHEN status='success' AND previous_status IN ('failed','error') THEN ` + d.elapsedMS("finished_at", "failure_start") + ` ELSE duration_ms END,
 ` + d.eventTime("failure_start") + `,
 ` + d.jsonObject(`'触发来源',"trigger",'尝试次数',attempt,'同步前工具数',tools_before,'同步后工具数',tools_after,'新增',added,'更新',updated,'删除',removed,'同步耗时（ms）',duration_ms`) + ` FROM sync
) `
}

func (d sqlDialect) eventProjection() string {
	return "SELECT sub.*, " + d.eventText("event_at") + " AS at_text, " +
		d.eventText("end_at") + " AS end_text, " + d.eventText("start_at") + " AS started_text FROM (?) AS sub ORDER BY event_at DESC,key DESC"
}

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
	d := dialect(tx)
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
		db = db.Where("event_at >= ? AND event_at < ?", d.eventBound(q.From), d.eventBound(q.To))
	}
	return db
}
func (r *Gateway) RuntimeEvents(ctx context.Context, q model.EventQuery) (*model.EventPage, error) {
	d := dialect(r.DB)
	sql := d.runtimeEventsSQL()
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
	err := readSnapshot(r.DB.WithContext(ctx), func(tx *gorm.DB) error {
		scope := func() *gorm.DB { return eventScope(tx, q, true) }
		rows := []eventRow{}
		if !q.IntervalsOnly {
			if err := tx.Raw(sql+"SELECT COUNT(*) FROM (?) AS sub", scope().Select("key")).Scan(&out.Total).Error; err != nil {
				return err
			}
			if !q.SummaryOnly {
				if err := tx.Raw(sql+d.eventProjection()+" LIMIT ? OFFSET ?", scope(), q.PageSize, (q.Page-1)*q.PageSize).Scan(&rows).Error; err != nil {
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
			bucket, args := d.bucketSQL("event_at", q.AnalysisQuery)
			if err := tx.Raw(sql+`SELECT `+bucket+` AS bucket,kind,COUNT(*) AS count FROM (?) AS sub GROUP BY bucket,kind`, append(args, scope())...).Scan(&counts).Error; err != nil {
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
		intervals := eventScope(tx, q, false).Where("kind IN ('circuit','health') AND event_at < ? AND (end_at IS NULL OR end_at > ?)", d.eventBound(q.To), d.eventBound(q.From))
		if q.IntervalsOnly {
			// Sync is a point observation, never a carried-forward availability state.
			intervals = eventScope(tx, q, false).Where("(kind IN ('circuit','health') AND event_at < ? AND (end_at IS NULL OR end_at > ?)) OR (kind='sync' AND event_at >= ? AND event_at < ?)", d.eventBound(q.To), d.eventBound(q.From), d.eventBound(q.From), d.eventBound(q.To))
		}
		if err := tx.Raw(sql+d.eventProjection()+" LIMIT 501", intervals).Scan(&rows).Error; err != nil {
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
	err := readSnapshot(r.DB.WithContext(ctx), func(tx *gorm.DB) error {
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
	err := readSnapshot(r.DB.WithContext(ctx), func(tx *gorm.DB) error {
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
