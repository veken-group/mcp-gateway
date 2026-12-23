package openapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.yaml.in/yaml/v3"
)

const InternalMetaKey = "veken.openapi"

var (
	httpMethodOrder   = []string{"get", "post", "put", "patch", "delete"}
	unsafeNamePattern = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)
)

// OperationMeta stores execution metadata for a projected OpenAPI operation inside Tool.Meta.
type OperationMeta struct {
	Method       string   `json:"method"`
	Path         string   `json:"path"`
	BaseURL      string   `json:"baseUrl"`
	PathParams   []string `json:"pathParams,omitempty"`
	QueryParams  []string `json:"queryParams,omitempty"`
	HeaderParams []string `json:"headerParams,omitempty"`
	HasBody      bool     `json:"hasBody,omitempty"`
	BodyWrapped  bool     `json:"bodyWrapped,omitempty"`
	BodyMIME     string   `json:"bodyMime,omitempty"`
}

// ParseSpec parses an OpenAPI 3.0 or 3.1 document (JSON or YAML) and projects operations to MCP tools.
func ParseSpec(raw []byte, sourceURL, baseURLOverride string) ([]*mcp.Tool, string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, "", errors.New("OpenAPI 规范内容不能为空")
	}
	var rootAny any
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &rootAny); err != nil {
			return nil, "", fmt.Errorf("解析 OpenAPI JSON 失败: %w", err)
		}
	} else {
		if err := yaml.Unmarshal([]byte(trimmed), &rootAny); err != nil {
			return nil, "", fmt.Errorf("解析 OpenAPI YAML 失败: %w", err)
		}
	}
	doc, ok := normalizeValue(rootAny).(map[string]any)
	if !ok || doc == nil {
		return nil, "", errors.New("OpenAPI 规范根节点必须为对象")
	}
	specVersion, _ := doc["openapi"].(string)
	if !strings.HasPrefix(specVersion, "3.") {
		return nil, "", fmt.Errorf("仅支持 OpenAPI 3.x 规范，当前版本：%q", specVersion)
	}
	baseURL := resolveBaseURL(doc, sourceURL, baseURLOverride)
	registered := sourceURL
	if registered == "" {
		registered = baseURL
	}
	if !enterprise.SameOrigin(registered, baseURL) || !validServers(doc, registered) {
		return nil, "", errors.New("OpenAPI origin differs from registered server")
	}
	if baseURL == "" {
		return nil, "", errors.New("无法确定 OpenAPI 服务基础 URL，请在规范 servers 或配置中提供完整 HTTP(S) 地址")
	}
	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		return nil, "", errors.New("OpenAPI 规范中未定义任何 paths 接口")
	}

	pathKeys := make([]string, 0, len(paths))
	for p := range paths {
		pathKeys = append(pathKeys, p)
	}
	sort.Strings(pathKeys)

	usedNames := map[string]int{}
	tools := make([]*mcp.Tool, 0)
	for _, p := range pathKeys {
		pathItem, ok := resolveObject(doc, paths[p], 0, map[string]bool{}).(map[string]any)
		if !ok || pathItem == nil {
			continue
		}
		pathParams := parseParameters(doc, pathItem["parameters"])
		if !strings.HasPrefix(p, "/") || !validServers(pathItem, registered) || !validParameters(pathParams) {
			return nil, "", errors.New("unsafe OpenAPI path, origin or header")
		}
		for _, method := range httpMethodOrder {
			rawOp, exists := pathItem[method]
			if !exists {
				continue
			}
			op, ok := resolveObject(doc, rawOp, 0, map[string]bool{}).(map[string]any)
			if !ok || op == nil {
				continue
			}
			opOnly := parseParameters(doc, op["parameters"])
			if !validServers(op, registered) || !validParameters(opOnly) {
				return nil, "", errors.New("unsafe OpenAPI origin or header")
			}
			opParams := mergeParameters(pathParams, opOnly)
			tool := buildToolFromOperation(doc, strings.ToUpper(method), p, baseURL, op, opParams, usedNames)
			tools = append(tools, tool)
		}
	}
	if len(tools) == 0 {
		return nil, "", errors.New("OpenAPI 规范中没有可用的 GET/POST/PUT/PATCH/DELETE 接口")
	}
	return tools, "openapi-" + specVersion, nil
}

// StripInternalMeta returns a shallow copy of tool with veken.openapi metadata removed.
func StripInternalMeta(tool *mcp.Tool) mcp.Tool {
	if tool == nil {
		return mcp.Tool{}
	}
	copied := *tool
	if len(tool.Meta) > 0 {
		meta := make(mcp.Meta, len(tool.Meta))
		maps.Copy(meta, tool.Meta)
		delete(meta, InternalMetaKey)
		if len(meta) == 0 {
			copied.Meta = nil
		} else {
			copied.Meta = meta
		}
	}
	return copied
}

// ExtractOperationMeta extracts OpenAPI execution metadata from a tool definition.
func ExtractOperationMeta(def mcp.Tool) (*OperationMeta, error) {
	if def.Meta == nil {
		return nil, fmt.Errorf("工具 %s 缺少 OpenAPI 执行元数据", def.Name)
	}
	raw, ok := def.Meta[InternalMetaKey]
	if !ok || raw == nil {
		return nil, fmt.Errorf("工具 %s 缺少 OpenAPI 执行元数据", def.Name)
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var meta OperationMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func buildToolFromOperation(doc map[string]any, method, pathStr, baseURL string, op map[string]any, params []map[string]any, usedNames map[string]int) *mcp.Tool {
	opID, _ := op["operationId"].(string)
	name := uniqueToolName(deriveToolName(opID, method, pathStr), usedNames)

	summary, _ := op["summary"].(string)
	desc, _ := op["description"].(string)
	description := strings.TrimSpace(summary)
	if desc != "" && desc != summary {
		if description == "" {
			description = strings.TrimSpace(desc)
		} else {
			description += "\n" + strings.TrimSpace(desc)
		}
	}
	if description == "" {
		description = fmt.Sprintf("%s %s", method, pathStr)
	}

	props := map[string]any{}
	required := []string{}
	opMeta := OperationMeta{
		Method:  method,
		Path:    pathStr,
		BaseURL: baseURL,
	}

	for _, param := range params {
		paramName, _ := param["name"].(string)
		inLoc, _ := param["in"].(string)
		if paramName == "" {
			continue
		}
		switch inLoc {
		case "path":
			opMeta.PathParams = append(opMeta.PathParams, paramName)
		case "query":
			opMeta.QueryParams = append(opMeta.QueryParams, paramName)
		case "header":
			opMeta.HeaderParams = append(opMeta.HeaderParams, paramName)
		default:
			continue
		}
		propSchema := resolveSchema(doc, param["schema"], 0, map[string]bool{})
		if pDesc, _ := param["description"].(string); pDesc != "" {
			propSchema["description"] = pDesc
		}
		props[paramName] = propSchema
		if reqBool, _ := param["required"].(bool); reqBool || inLoc == "path" {
			required = append(required, paramName)
		}
	}

	if reqBody := resolveObject(doc, op["requestBody"], 0, map[string]bool{}); reqBody != nil {
		if rbMap, ok := reqBody.(map[string]any); ok {
			content, _ := rbMap["content"].(map[string]any)
			var mediaObj map[string]any
			var mediaType string
			for _, candidate := range []string{"application/json", "*/*"} {
				if m, exists := content[candidate].(map[string]any); exists {
					mediaObj = m
					mediaType = candidate
					break
				}
			}
			if mediaObj != nil {
				opMeta.HasBody = true
				opMeta.BodyMIME = mediaType
				bodySchema := resolveSchema(doc, mediaObj["schema"], 0, map[string]bool{})
				bodyProps, _ := bodySchema["properties"].(map[string]any)
				collision := false
				for k := range bodyProps {
					if _, exists := props[k]; exists {
						collision = true
						break
					}
				}
				if !collision && len(bodyProps) > 0 {
					for k, v := range bodyProps {
						props[k] = v
					}
					for _, reqName := range stringSlice(bodySchema["required"]) {
						if !slices.Contains(required, reqName) {
							required = append(required, reqName)
						}
					}
				} else {
					opMeta.BodyWrapped = true
					props["body"] = bodySchema
					if reqBool, _ := rbMap["required"].(bool); reqBool && !slices.Contains(required, "body") {
						required = append(required, "body")
					}
				}
			}
		}
	}

	inputSchema := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		inputSchema["required"] = required
	}

	annotations := &mcp.ToolAnnotations{Title: summary}
	switch method {
	case "GET":
		annotations.ReadOnlyHint = true
		annotations.IdempotentHint = true
	case "PUT":
		annotations.IdempotentHint = true
	case "DELETE":
		destructive := true
		annotations.DestructiveHint = &destructive
		annotations.IdempotentHint = true
	}

	return &mcp.Tool{
		Name:        name,
		Title:       summary,
		Description: description,
		InputSchema: inputSchema,
		Annotations: annotations,
		Meta: mcp.Meta{
			InternalMetaKey: opMeta,
		},
	}
}

func resolveBaseURL(doc map[string]any, sourceURL, override string) string {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return strings.TrimRight(trimmed, "/")
	}
	var base *url.URL
	if sourceURL != "" {
		base, _ = url.Parse(sourceURL)
	}
	if servers, ok := doc["servers"].([]any); ok && len(servers) > 0 {
		if first, ok := servers[0].(map[string]any); ok {
			if rawURL, _ := first["url"].(string); strings.TrimSpace(rawURL) != "" {
				parsed, err := url.Parse(strings.TrimSpace(rawURL))
				if err == nil {
					if !parsed.IsAbs() && base != nil {
						parsed = base.ResolveReference(parsed)
					}
					if parsed.Scheme == "http" || parsed.Scheme == "https" {
						return strings.TrimRight(parsed.String(), "/")
					}
				}
			}
		}
	}
	if base != nil && (base.Scheme == "http" || base.Scheme == "https") && base.Host != "" {
		return base.Scheme + "://" + base.Host
	}
	return ""
}

func deriveToolName(operationID, method, pathStr string) string {
	raw := strings.TrimSpace(operationID)
	if raw == "" {
		raw = strings.ToLower(method) + "_" + strings.Trim(pathStr, "/")
	}
	cleaned := unsafeNamePattern.ReplaceAllString(raw, "_")
	cleaned = strings.Trim(cleaned, "_.-")
	if cleaned == "" {
		cleaned = strings.ToLower(method) + "_op"
	}
	if len(cleaned) > 80 {
		cleaned = cleaned[:80]
	}
	return cleaned
}

func uniqueToolName(base string, used map[string]int) string {
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	return fmt.Sprintf("%s_%d", base, count+1)
}

func parseParameters(doc map[string]any, raw any) []map[string]any {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		resolved, ok := resolveObject(doc, item, 0, map[string]bool{}).(map[string]any)
		if ok && resolved != nil {
			out = append(out, resolved)
		}
	}
	return out
}

func mergeParameters(base, override []map[string]any) []map[string]any {
	key := func(p map[string]any) string {
		n, _ := p["name"].(string)
		loc, _ := p["in"].(string)
		return loc + ":" + n
	}
	merged := make([]map[string]any, 0, len(base)+len(override))
	idx := map[string]int{}
	for _, p := range base {
		k := key(p)
		idx[k] = len(merged)
		merged = append(merged, p)
	}
	for _, p := range override {
		k := key(p)
		if pos, exists := idx[k]; exists {
			merged[pos] = p
		} else {
			idx[k] = len(merged)
			merged = append(merged, p)
		}
	}
	return merged
}

func resolveSchema(doc map[string]any, raw any, depth int, seen map[string]bool) map[string]any {
	resolved, ok := resolveObject(doc, raw, depth, seen).(map[string]any)
	if !ok || resolved == nil {
		return map[string]any{"type": "string"}
	}
	out := make(map[string]any, len(resolved))
	for k, v := range resolved {
		if k == "$ref" {
			continue
		}
		switch k {
		case "properties":
			if props, ok := v.(map[string]any); ok {
				next := make(map[string]any, len(props))
				for pk, pv := range props {
					next[pk] = resolveSchema(doc, pv, depth+1, maps.Clone(seen))
				}
				out[k] = next
			}
		case "items":
			out[k] = resolveSchema(doc, v, depth+1, maps.Clone(seen))
		default:
			out[k] = v
		}
	}
	if _, hasType := out["type"]; !hasType {
		if _, hasProps := out["properties"]; hasProps {
			out["type"] = "object"
		}
	}
	return out
}

func resolveObject(doc map[string]any, raw any, depth int, seen map[string]bool) any {
	if depth > 20 {
		return raw
	}
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return raw
	}
	ref, _ := m["$ref"].(string)
	if ref == "" || !strings.HasPrefix(ref, "#/") {
		return m
	}
	if seen[ref] {
		return map[string]any{"type": "object"}
	}
	seen[ref] = true
	target := lookupPointer(doc, ref)
	if target == nil {
		return m
	}
	return resolveObject(doc, target, depth+1, seen)
}

func lookupPointer(doc any, ref string) any {
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	cur := doc
	for _, part := range parts {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[part]
		if !ok {
			return nil
		}
	}
	return cur
}

func normalizeValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalizeValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeValue(val)
		}
		return out
	default:
		return v
	}
}

func stringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func validParameters(params []map[string]any) bool {
	for _, param := range params {
		loc, _ := param["in"].(string)
		name, _ := param["name"].(string)
		if strings.EqualFold(loc, "header") && enterprise.ReservedHeader(name) {
			return false
		}
	}
	return true
}
func validServers(node map[string]any, registered string) bool {
	raw, exists := node["servers"]
	if !exists {
		return true
	}
	servers, ok := raw.([]any)
	if !ok {
		return false
	}
	base, err := url.Parse(registered)
	if err != nil {
		return false
	}
	for _, item := range servers {
		server, _ := item.(map[string]any)
		target, _ := server["url"].(string)
		u, e := base.Parse(strings.TrimSpace(target))
		if e != nil || target == "" || !enterprise.SameOrigin(registered, u.String()) {
			return false
		}
	}
	return true
}
