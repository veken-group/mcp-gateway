package model

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type ToolTestInput struct {
	ServerId     uint            `json:"serverId"`
	ToolName     string          `json:"toolName"`
	VirtualMCPId uint            `json:"virtualMcpId"`
	Arguments    json.RawMessage `json:"arguments"`
}
type ToolTestOutput struct {
	Result *mcp.CallToolResult `json:"result"`
	Error  string              `json:"error,omitempty"`
	Call   ToolCallRow         `json:"call"`
}
