package service

import (
	"context"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

var analysisBucketSeconds = [...]int64{60, 300, 900, 3600, 10800, 21600, 86400}

func (g *Gateway) Analysis(ctx context.Context, q model.AnalysisQuery) (*model.AnalysisResult, error) {
	q, err := g.normalizeAnalysis(q)
	if err != nil {
		return nil, err
	}
	return g.Repo.Analysis(ctx, q, time.Now().UTC())
}
func (g *Gateway) normalizeAnalysis(q model.AnalysisQuery) (model.AnalysisQuery, error) {
	now := time.Now().UTC()
	q.From, q.To = q.From.UTC(), q.To.UTC()
	if q.From.IsZero() || q.To.IsZero() || !q.From.Before(q.To) || q.To.After(now.Add(time.Minute)) || q.To.Sub(q.From) > 366*24*time.Hour {
		return q, ValidationError{"请选择有效时间范围（最多 366 天，结束时间不能晚于当前时间）"}
	}
	if len(q.ServerIds) > 100 || len(q.ToolName) > 256 {
		return q, ValidationError{"服务最多选择 100 个，工具名最多 256 字节"}
	}
	for _, id := range q.ServerIds {
		if id == 0 {
			return q, ValidationError{"服务 ID 无效"}
		}
	}
	if q.BucketSeconds == 0 {
		for _, step := range analysisBucketSeconds {
			q.BucketSeconds = step
			if q.To.Sub(q.From).Seconds()/float64(step) <= 96 {
				break
			}
		}
	}
	allowed := false
	for _, step := range analysisBucketSeconds {
		if step == q.BucketSeconds {
			allowed = true
		}
	}
	if !allowed || q.To.Sub(q.From).Seconds()/float64(q.BucketSeconds) > 500 {
		return q, ValidationError{"时间粒度无效或超过 500 个时间桶，请增大粒度"}
	}
	return q, nil
}
