package repo

import (
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

const syncSelect = `COUNT(*) AS total,SUM(CASE WHEN status='success' THEN 1 ELSE 0 END) AS success,SUM(CASE WHEN status IN ('error','interrupted') THEN 1 ELSE 0 END) AS failed,SUM(CASE WHEN status='running' THEN 1 ELSE 0 END) AS running,
 AVG(CASE WHEN finished_at IS NOT NULL AND status<>'interrupted' THEN duration_ms END) AS avg_ms,
 COALESCE(SUM(CASE WHEN status='success' THEN added ELSE 0 END),0) AS added,
 COALESCE(SUM(CASE WHEN status='success' THEN updated ELSE 0 END),0) AS updated,
 COALESCE(SUM(CASE WHEN status='success' THEN removed ELSE 0 END),0) AS removed`

func analysisSync(tx *gorm.DB, q model.AnalysisQuery) (model.SyncAnalysis, error) {
	out := model.SyncAnalysis{Trend: []model.SyncPoint{}, Sources: []model.NamedCount{}}
	base := func() *gorm.DB { return analysisScope(tx.Model(&model.ToolSyncRecord{}), q, "started_at") }
	if e := base().Select(syncSelect).Scan(&out.SyncStats).Error; e != nil {
		return out, e
	}
	out.SuccessRate = ratio(out.Success, out.Success+out.Failed)
	type row struct {
		Bucket int
		model.SyncStats
	}
	rows := []row{}
	bucket, args := dialect(tx).bucketSQL("started_at", q)
	if e := base().Select(bucket+" AS bucket,"+syncSelect, args...).Group("bucket").Scan(&rows).Error; e != nil {
		return out, e
	}
	by := map[int]model.SyncStats{}
	for _, v := range rows {
		v.SuccessRate = ratio(v.Success, v.Success+v.Failed)
		by[v.Bucket] = v.SyncStats
	}
	for i, t := range pointTimes(q) {
		out.Trend = append(out.Trend, model.SyncPoint{At: t[0], Until: t[1], SyncStats: by[i]})
	}
	e := base().Select("trigger AS name,COUNT(*) AS count").Group("trigger").Order("count DESC,trigger").Scan(&out.Sources).Error
	return out, e
}
