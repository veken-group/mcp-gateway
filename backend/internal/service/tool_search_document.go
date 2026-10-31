package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func shortText(s string, limit int) string {
	r := []rune(s)
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
func toolDescription(t model.Tool) string {
	var def struct {
		Description string `json:"description"`
	}
	_ = json.Unmarshal([]byte(t.Definition), &def)
	return def.Description
}

type searchDocument struct {
	Tool        model.Tool
	Server      string
	Description string
	Parameters  string
	Text        string
	Keywords    string
}

func (g *Gateway) searchDocuments(ctx context.Context, tools []model.Tool) ([]searchDocument, error) {
	out := make([]searchDocument, 0, len(tools))
	if len(tools) == 0 {
		return out, nil
	}
	servers := []model.Server{}
	if err := g.Repo.DB.WithContext(ctx).Select("id", "name").Find(&servers).Error; err != nil {
		return nil, err
	}
	labels := map[uint]string{}
	for _, s := range servers {
		labels[s.Id] = serverLabel(&s)
	}
	ids := make([]uint, len(tools))
	for i, tool := range tools {
		ids[i] = tool.Id
	}
	profiles := []model.SearchProfile{}
	for start := 0; start < len(ids); start += 400 {
		var batch []model.SearchProfile
		if err := g.Repo.DB.WithContext(ctx).Where("tool_id IN ?", ids[start:min(start+400, len(ids))]).Find(&batch).Error; err != nil {
			return nil, err
		}
		profiles = append(profiles, batch...)
	}
	byID := map[uint]model.SearchProfile{}
	for _, p := range profiles {
		byID[p.ToolID] = p
	}
	for _, tool := range tools {
		d := searchDocument{Tool: tool, Server: labels[tool.ServerId], Description: toolDescription(tool), Keywords: tool.GatewayName + " " + tool.Name + " " + labels[tool.ServerId]}
		if p, ok := byID[tool.Id]; ok && p.PublishedHash == toolFingerprint(tool) {
			d.Keywords += " " + strings.Join(p.Published.Tags, " ") + " " + strings.Join(p.Published.Aliases, " ")
			if p.Published.Purpose != "" {
				d.Description = p.Published.Purpose + "；" + d.Description
			}
		}
		// Match FastMCP searchable fields: parameter names AND their descriptions.
		// Keep full index text separate from the short MCP candidate summary.
		var def struct {
			InputSchema struct {
				Properties map[string]struct {
					Description string `json:"description"`
				} `json:"properties"`
			} `json:"inputSchema"`
		}
		_ = json.Unmarshal([]byte(tool.Definition), &def)
		keys := []string{}
		for key := range def.InputSchema.Properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parameterParts := []string{}
		for _, key := range keys {
			parameterParts = append(parameterParts, key, def.InputSchema.Properties[key].Description)
		}
		d.Parameters = strings.Join(parameterParts, "\n")
		d.Text = strings.Join([]string{d.Keywords, d.Description}, "\n")
		if d.Parameters != "" {
			d.Text += "\n" + d.Parameters
		}
		out = append(out, d)
	}
	return out, nil
}
