package repo

import (
	"context"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) toolCallSource(tx *gorm.DB) *gorm.DB {
	return tx.Model(&model.ToolCallRecord{}).Select("id,call_id,server_id,server_name,namespace,virtual_mcp_id,virtual_mcp_name,virtual_mcp_slug,gateway_tool_name,upstream_tool_name,started_at,finished_at,timing_version,queue_duration_ms,queue_started,connect_started,execute_started,duration_ms,connect_duration_ms,execute_duration_ms,status,phase,error_type,error_summary,error_code,outcome_known,trace_id,span_id,parent_span_id,trace_sampled,user_agent")
}

func (r *Gateway) ToolCallQuery(ctx context.Context, req query.Request) (*CatalogResult[model.ToolCallRow], error) {
	return catalogQuery[model.ToolCallRow](ctx, r.DB, toolCallSchema, req, r.toolCallSource)
}

func (r *Gateway) ToolCallExport(ctx context.Context, req query.Request, emit func(model.ToolCallRow) error) (int64, error) {
	return catalogExport[model.ToolCallRow](ctx, r.DB, toolCallSchema, req, r.toolCallSource, nil, emit)
}
