package repo

import (
	"sort"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) analysisHealth(tx *gorm.DB, q model.AnalysisQuery, now time.Time) (model.HealthAnalysis, error) {
	out := model.HealthAnalysis{Current: map[string]int64{"healthy": 0, "degraded": 0, "unhealthy": 0, "unknown": 0}, Servers: []model.HealthServerAnalysis{}, Trend: []model.ProbePoint{}, Outages: []model.Outage{}, Sources: []model.NamedCount{}}
	scope := func() *gorm.DB {
		db := tx.Model(&model.ServerHealthEvent{}).Where("occurred_at < ?", q.To)
		if len(q.ServerIds) > 0 {
			db = db.Where("server_id IN ?", q.ServerIds)
		}
		return db
	}
	// One preceding event per Server establishes the left boundary, without
	// treating a missing/pruned transition as evidence of continuous health.
	before := scope().Where("occurred_at < ?", q.From).Select("id,ROW_NUMBER() OVER(PARTITION BY server_id ORDER BY occurred_at DESC,id DESC) AS rn")
	preceding := tx.Table("(?) AS p", before).Select("id").Where("rn=1")
	events := []model.ServerHealthEvent{}
	if e := scope().Where("occurred_at >= ? OR id IN (?)", q.From, preceding).Order("server_id,occurred_at,id").Find(&events).Error; e != nil {
		return out, e
	}
	servers := map[uint]*model.HealthServerAnalysis{}
	ensure := func(id uint, name string) *model.HealthServerAnalysis {
		if servers[id] == nil {
			servers[id] = &model.HealthServerAnalysis{ServerId: id, ServerName: name, CurrentStatus: "removed"}
		}
		return servers[id]
	}
	points := pointTimes(q)
	for _, t := range points {
		out.Trend = append(out.Trend, model.ProbePoint{At: t[0], Until: t[1]})
	}
	sourceCount := map[string]int64{}
	var totalDuration int64
	durations := map[uint]int64{}
	bucketDuration := map[int]int64{}
	active := map[uint]*model.Outage{}
	recoveryTotal := int64(0)
	appendOutage := func(episode *model.Outage, end time.Time, reason string) {
		if episode == nil {
			return
		}
		left, right := maxTime(q.From, episode.StartedAt), minTime(q.To, end)
		if !left.Before(right) {
			return
		}
		episode.EndReason = reason
		if reason != "not_recovered_in_window" {
			finished := end
			episode.EndedAt = &finished
		}
		episode.WindowDurationMs = right.Sub(left).Milliseconds()
		out.OutageCount++
		out.OutageMs += episode.WindowDurationMs
		server := ensure(episode.ServerId, episode.ServerName)
		server.Outages++
		server.OutageMs += episode.WindowDurationMs
		out.Outages = append(out.Outages, *episode)
	}
	for index, e := range events {
		if index%1024 == 0 {
			if err := tx.Statement.Context.Err(); err != nil {
				return out, err
			}
		}
		server := ensure(e.ServerId, e.ServerName)
		inWindow := !e.OccurredAt.Before(q.From)
		if inWindow {
			if e.CheckOutcome == "success" || e.CheckOutcome == "failure" {
				bucket := int(e.OccurredAt.Sub(q.From) / time.Second / time.Duration(q.BucketSeconds))
				out.Samples++
				server.Samples++
				out.Trend[bucket].Samples++
				sourceCount[e.Source]++
				totalDuration += e.DurationMs
				durations[e.ServerId] += e.DurationMs
				bucketDuration[bucket] += e.DurationMs
				if e.CheckOutcome == "success" {
					out.Success++
					server.Success++
					out.Trend[bucket].Success++
				} else {
					out.Failed++
					server.Failed++
					out.Trend[bucket].Failed++
				}
			} else if e.Source != "config" {
				out.LegacyEvents++
				server.LegacyEvents++
			}
			if e.EventType == "recovered" && e.OutageDurationMs != nil {
				out.Recoveries++
				recoveryTotal += *e.OutageDurationMs
			}
		}
		// A process/configuration restart establishes a new observation baseline,
		// not a recovery of the previous monitoring interval.
		if e.EventType == "initial_result" && active[e.ServerId] != nil {
			appendOutage(active[e.ServerId], e.OccurredAt, "monitoring_interrupted")
			delete(active, e.ServerId)
		}
		if e.ToStatus == "unhealthy" {
			if active[e.ServerId] == nil {
				started := e.OccurredAt
				if e.UnhealthySince != nil {
					started = *e.UnhealthySince
				}
				active[e.ServerId] = &model.Outage{ServerId: e.ServerId, ServerName: e.ServerName, StartedAt: started}
			}
		} else if episode := active[e.ServerId]; episode != nil {
			reason := "monitoring_interrupted"
			if e.ToStatus == "healthy" && e.EventType == "recovered" {
				reason = "recovered"
			}
			appendOutage(episode, e.OccurredAt, reason)
			delete(active, e.ServerId)
		} else if e.EventType == "recovered" && e.UnhealthySince != nil && e.OutageDurationMs != nil {
			// A retained recovery snapshot can prove a start even when the
			// original transition has already been removed by retention.
			appendOutage(&model.Outage{ServerId: e.ServerId, ServerName: e.ServerName, StartedAt: *e.UnhealthySince}, e.OccurredAt, "recovered")
		}
	}
	for _, episode := range active {
		appendOutage(episode, minTime(q.To, now), "not_recovered_in_window")
	}
	// Inventory uses the same stale/configuration/run rules as the Server list.
	current := []struct {
		ServerId            uint
		ServerName          string
		HealthStatus        string
		HealthDisplayReason string
	}{}
	fields, args := r.healthSummarySQL(now)
	db := tx.Table("mcp_servers s").Joins("LEFT JOIN mcp_server_health_states hs ON hs.server_id=s.id").Select("s.id AS server_id,s.name AS server_name,"+fields, args...).Where("s.deleted_at IS NULL")
	if len(q.ServerIds) > 0 {
		db = db.Where("s.id IN ?", q.ServerIds)
	}
	if e := db.Scan(&current).Error; e != nil {
		return out, e
	}
	for _, v := range current {
		server := ensure(v.ServerId, v.ServerName)
		server.ServerName = v.ServerName
		server.CurrentStatus = v.HealthStatus
		server.CurrentReason = v.HealthDisplayReason
		out.Current[v.HealthStatus]++
	}
	finish := func(stats *model.ProbeStats, total int64) {
		stats.SuccessRate = ratio(stats.Success, stats.Samples)
		if stats.Samples > 0 {
			v := float64(total) / float64(stats.Samples)
			stats.AvgMs = &v
		}
	}
	finish(&out.ProbeStats, totalDuration)
	for id, server := range servers {
		finish(&server.ProbeStats, durations[id])
		out.Servers = append(out.Servers, *server)
	}
	for i := range out.Trend {
		finish(&out.Trend[i].ProbeStats, bucketDuration[i])
	}
	for name, count := range sourceCount {
		out.Sources = append(out.Sources, model.NamedCount{Name: name, Count: count})
	}
	sort.Slice(out.Sources, func(i, j int) bool { return out.Sources[i].Name < out.Sources[j].Name })
	sort.Slice(out.Servers, func(i, j int) bool { return out.Servers[i].ServerId < out.Servers[j].ServerId })
	sort.Slice(out.Outages, func(i, j int) bool { return out.Outages[i].StartedAt.After(out.Outages[j].StartedAt) })
	if len(out.Outages) > 100 {
		out.Outages = out.Outages[:100]
	}
	if out.Recoveries > 0 {
		v := float64(recoveryTotal) / float64(out.Recoveries)
		out.MTTRMs = &v
	}
	return out, nil
}
