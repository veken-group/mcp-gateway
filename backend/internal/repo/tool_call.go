package repo

import (
	"context"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

func (r *Gateway) ToolCallPage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ToolCallRow], error) {
	return catalogPage[model.ToolCallRow](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.ToolCallRecord{}).Select("id,call_id,server_id,server_name,namespace,virtual_mcp_id,virtual_mcp_name,virtual_mcp_slug,gateway_tool_name,upstream_tool_name,started_at,finished_at,timing_version,queue_duration_ms,queue_started,connect_started,execute_started,duration_ms,connect_duration_ms,execute_duration_ms,status,phase,error_type,error_summary,error_code,outcome_known,trace_id,span_id,parent_span_id,trace_sampled,user_agent")
	})
}
