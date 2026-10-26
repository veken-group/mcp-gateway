package repo

import (
	"strconv"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func bucketKey(i int) string { return strconv.Itoa(i) }

// Raw observation timestamps are UTC. Integer seconds plus the original
// fractional digits avoid julianday's millisecond rounding at bucket boundaries.
const bucketSQL = `CAST(((unixepoch(substr(started_at,1,19))-?)*1000000000 +
 CASE WHEN substr(started_at,20,1)='.' THEN CAST(substr(replace(replace(substr(started_at,21),'+00:00',''),'Z','')||'000000000',1,9) AS INTEGER) ELSE 0 END - ?) / ? AS INTEGER)`

func bucketArgs(q model.AnalysisQuery) []any {
	return []any{q.From.Unix(), int64(q.From.Nanosecond()), q.BucketSeconds * 1000000000}
}

func aggregateCalls(tx *gorm.DB, q model.AnalysisQuery, kind string) ([]model.CallGroup, error) {
	expr := "'all'"
	args := []any{}
	switch kind {
	case "bucket":
		expr = "CAST(" + bucketSQL + " AS TEXT)"
		args = bucketArgs(q)
	case "server":
		expr = "CAST(server_id AS TEXT)"
	case "tool":
		expr = "CAST(server_id AS TEXT)||':'||gateway_tool_name"
	}
	base := callScope(tx, q).Select(expr+` AS group_key,server_id,server_name,gateway_tool_name,status,phase,queue_started,queue_duration_ms,duration_ms,connect_duration_ms,execute_duration_ms,finished_at`, args...)
	out := []model.CallGroup{}
	// Nearest-rank percentiles are calculated by SQLite over all retained samples,
	// never by averaging percentiles or sampling a page of records.
	sql := `WITH f AS (?), ranked AS (
 SELECT group_key,duration_ms,ROW_NUMBER() OVER(PARTITION BY group_key ORDER BY duration_ms) AS rn,COUNT(*) OVER(PARTITION BY group_key) AS n
 FROM f WHERE finished_at IS NOT NULL AND status NOT IN ('running','interrupted')
 ), percentiles AS (
 SELECT group_key,MAX(CASE WHEN rn=CAST((n*50+99)/100 AS INTEGER) THEN duration_ms END) AS p50_ms,
 MAX(CASE WHEN rn=CAST((n*90+99)/100 AS INTEGER) THEN duration_ms END) AS p90_ms,
 MAX(CASE WHEN rn=CAST((n*95+99)/100 AS INTEGER) THEN duration_ms END) AS p95_ms,
 MAX(CASE WHEN rn=CAST((n*99+99)/100 AS INTEGER) THEN duration_ms END) AS p99_ms
 FROM ranked GROUP BY group_key)
 SELECT f.group_key AS key,MAX(f.server_id) AS server_id,MAX(f.server_name) AS server_name,MAX(f.gateway_tool_name) AS tool_name,
 COUNT(*) AS total,SUM(status='success') AS success,SUM(status IN ('tool_error','gateway_error','timeout')) AS failed,
 SUM(status='rejected') AS rejected,SUM(status='running') AS running,SUM(status='cancelled') AS cancelled,SUM(status='interrupted') AS interrupted,SUM(status='input_required') AS input_required,
 SUM(finished_at IS NOT NULL AND status NOT IN ('running','interrupted')) AS latency_samples,
 AVG(CASE WHEN finished_at IS NOT NULL AND status NOT IN ('running','interrupted') THEN duration_ms END) AS avg_ms,
 AVG(CASE WHEN finished_at IS NOT NULL AND queue_started THEN queue_duration_ms END) AS queue_avg_ms,
 AVG(CASE WHEN finished_at IS NOT NULL AND status NOT IN ('running','interrupted') AND phase IN ('connect','execute') THEN connect_duration_ms END) AS connect_avg_ms,
 AVG(CASE WHEN finished_at IS NOT NULL AND status NOT IN ('running','interrupted') AND phase='execute' THEN execute_duration_ms END) AS execute_avg_ms,
 MAX(p.p50_ms) AS p50_ms,MAX(p.p90_ms) AS p90_ms,MAX(p.p95_ms) AS p95_ms,MAX(p.p99_ms) AS p99_ms
 FROM f LEFT JOIN percentiles p ON f.group_key=p.group_key GROUP BY f.group_key ORDER BY total DESC,key ASC`
	err := tx.Raw(sql, base).Scan(&out).Error
	for i := range out {
		out[i].SuccessRate = ratio(out[i].Success, out[i].Success+out[i].Failed)
	}
	return out, err
}
func analysisErrors(tx *gorm.DB, q model.AnalysisQuery) ([]model.ErrorGroup, error) {
	out := []model.ErrorGroup{}
	e := callScope(tx, q).Select("status,error_type,COUNT(*) AS count").Where("status IN ('tool_error','gateway_error','timeout','rejected','cancelled','interrupted')").Group("status,error_type").Order("count DESC,status,error_type").Scan(&out).Error
	return out, e
}
func analysisLatency(tx *gorm.DB, q model.AnalysisQuery) ([]model.LatencyBand, error) {
	out := []model.LatencyBand{}
	bounds := []int64{0, 100, 500, 1000, 3000, 10000}
	// One grouped SQL scan, including empty bands in the response.
	type bandCount struct {
		Band  int
		Count int64
	}
	counts := []bandCount{}
	e := callScope(tx, q).Select(`CASE WHEN duration_ms<100 THEN 0 WHEN duration_ms<500 THEN 1 WHEN duration_ms<1000 THEN 2 WHEN duration_ms<3000 THEN 3 WHEN duration_ms<10000 THEN 4 ELSE 5 END AS band,COUNT(*) AS count`).Where("finished_at IS NOT NULL AND status NOT IN ('running','interrupted')").Group("band").Scan(&counts).Error
	by := map[int]int64{}
	for _, c := range counts {
		by[c.Band] = c.Count
	}
	labels := []string{"<100 ms", "100–500 ms", "0.5–1 s", "1–3 s", "3–10 s", "≥10 s"}
	for i, n := range bounds {
		b := model.LatencyBand{Label: labels[i], MinMs: n, Count: by[i]}
		if i+1 < len(bounds) {
			upper := bounds[i+1]
			b.MaxMs = &upper
		}
		out = append(out, b)
	}
	return out, e
}

func analysisErrorTrend(tx *gorm.DB, q model.AnalysisQuery) ([]model.ErrorPoint, error) {
	var rows []struct {
		Bucket int64
		model.ErrorGroup
	}
	base := callScope(tx, q).Where("status IN ('tool_error','gateway_error','timeout','rejected','cancelled','interrupted')")
	err := base.Select(bucketSQL+" AS bucket,status,error_type,COUNT(*) AS count", bucketArgs(q)...).Group("bucket,status,error_type").Order("bucket,error_type").Scan(&rows).Error
	out := make([]model.ErrorPoint, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.ErrorPoint{At: q.From.Add(time.Duration(r.Bucket*q.BucketSeconds) * time.Second), ErrorGroup: r.ErrorGroup})
	}
	return out, err
}
