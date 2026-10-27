package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Snapshots contain tool definitions only, never Server credentials or call data.
type CatalogTool struct {
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
}
type FieldChange struct {
	Path   string          `json:"path"`
	Kind   string          `json:"kind"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}
type ToolChange struct {
	Name   string          `json:"name"`
	Kind   string          `json:"kind"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
	Fields []FieldChange   `json:"fields"`
}
type ToolCatalogRevision struct {
	Id                   uint          `json:"id" gorm:"primaryKey"`
	ServerId             uint          `json:"serverId" gorm:"index:catalog_server_time,priority:1"`
	ServerName           string        `json:"serverName"`
	Namespace            string        `json:"namespace"`
	SyncRecordId         uint          `json:"syncRecordId"`
	DetectedAt           time.Time     `json:"detectedAt" gorm:"index:catalog_server_time,priority:2"`
	PublishedAt          *time.Time    `json:"publishedAt"`
	Status               string        `json:"status" gorm:"index"`
	Baseline             bool          `json:"baseline"`
	Added                int           `json:"added"`
	Updated              int           `json:"updated"`
	Removed              int           `json:"removed"`
	PublishedChanges     []ToolChange  `json:"-" gorm:"serializer:json"`
	Snapshot             []CatalogTool `json:"-" gorm:"serializer:json"`
	Changes              []ToolChange  `json:"changes" gorm:"serializer:json"`
	NotificationStatus   string        `json:"notificationStatus" gorm:"index"`
	NotificationAttempts int           `json:"notificationAttempts"`
	NotificationNextAt   time.Time     `json:"-"`
	NotificationError    string        `json:"notificationError"`
	// Freeze the detection-time wording; later publication never changes an email.
	NotificationPublished bool `json:"-"`
}

func (ToolCatalogRevision) TableName() string { return "mcp_tool_catalog_revisions" }

type ToolChangeDetail struct {
	ToolCatalogRevision
	PublishChanges []ToolChange `json:"publishChanges"`
	CurrentChanges []ToolChange `json:"currentChanges"`
	CanPublish     bool         `json:"canPublish"`
}

// CanonicalJSON makes formatting and object-key order irrelevant without losing large integers.
func CanonicalJSON(raw []byte) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, fmt.Errorf("工具定义不是有效的 JSON")
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func NormalizeCatalog(tools []CatalogTool) ([]CatalogTool, error) {
	out := make([]CatalogTool, len(tools))
	seen := map[string]bool{}
	for i, tool := range tools {
		if tool.Name == "" || seen[tool.Name] {
			return nil, fmt.Errorf("工具名为空或重复")
		}
		seen[tool.Name] = true
		raw, err := CanonicalJSON(tool.Definition)
		if err != nil {
			return nil, err
		}
		out[i] = CatalogTool{Name: tool.Name, Definition: raw}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func CatalogDiff(before, after []CatalogTool) []ToolChange {
	old, next := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	names := map[string]bool{}
	for _, t := range before {
		old[t.Name] = t.Definition
		names[t.Name] = true
	}
	for _, t := range after {
		next[t.Name] = t.Definition
		names[t.Name] = true
	}
	keys := make([]string, 0, len(names))
	for name := range names {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	changes := []ToolChange{}
	for _, name := range keys {
		a, b := old[name], next[name]
		if string(a) == string(b) {
			continue
		}
		kind := "modified"
		if a == nil {
			kind = "added"
		} else if b == nil {
			kind = "removed"
		}
		changes = append(changes, ToolChange{Name: name, Kind: kind, Before: a, After: b, Fields: definitionDiff(a, b)})
	}
	return changes
}
func ChangeCounts(changes []ToolChange) (added, updated, removed int) {
	for _, c := range changes {
		switch c.Kind {
		case "added":
			added++
		case "modified":
			updated++
		case "removed":
			removed++
		}
	}
	return
}
func definitionDiff(a, b json.RawMessage) []FieldChange {
	decode := func(raw json.RawMessage) any {
		var v any
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.UseNumber()
		_ = d.Decode(&v)
		return v
	}
	out := []FieldChange{}
	var walk func(string, any, any, bool, bool)
	walk = func(path string, old, next any, hasOld, hasNext bool) {
		if hasOld && hasNext && reflect.DeepEqual(old, next) {
			return
		}
		am, aok := old.(map[string]any)
		bm, bok := next.(map[string]any)
		if hasOld && hasNext && aok && bok {
			keys := map[string]bool{}
			for k := range am {
				keys[k] = true
			}
			for k := range bm {
				keys[k] = true
			}
			sorted := make([]string, 0, len(keys))
			for k := range keys {
				sorted = append(sorted, k)
			}
			sort.Strings(sorted)
			for _, k := range sorted {
				av, ah := am[k]
				bv, bh := bm[k]
				walk(path+"/"+strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1"), av, bv, ah, bh)
			}
			return
		}
		item := FieldChange{Path: path, Kind: "modified"}
		if path == "" {
			item.Path = "/"
		}
		if !hasOld {
			item.Kind = "added"
		} else if !hasNext {
			item.Kind = "removed"
		}
		if hasOld {
			item.Before, _ = json.Marshal(old)
		}
		if hasNext {
			item.After, _ = json.Marshal(next)
		}
		out = append(out, item)
	}
	walk("", decode(a), decode(b), a != nil, b != nil)
	return out
}
