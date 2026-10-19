package observation

import (
	"context"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.opentelemetry.io/otel/attribute"
)

func TestVirtualMCPObservationAttributes(t *testing.T) {
	info := VirtualMCPInfo{Id: 3, Name: "Demo", Slug: "demo"}
	ctx := WithVirtualMCP(context.Background(), info)
	got, ok := VirtualMCPFromContext(ctx)
	if !ok || got != info {
		t.Fatalf("context info = %+v, %v", got, ok)
	}

	unified := callAttributes(&callState{record: model.ToolCallRecord{ToolCallRow: model.ToolCallRow{ServerId: 7}}})
	if value := attributeValue(unified, "veken.mcp.entry.type"); value != "unified" {
		t.Fatalf("unified entry type = %q", value)
	}
	if _, ok := findAttribute(unified, "veken.mcp.virtual_mcp.id"); ok {
		t.Fatal("unified call has virtual mcp id")
	}

	virtual := callAttributes(&callState{record: model.ToolCallRecord{ToolCallRow: model.ToolCallRow{ServerId: 7, VirtualMCPId: 3, VirtualMCPSlug: "demo"}}})
	if value := attributeValue(virtual, "veken.mcp.entry.type"); value != "virtual" {
		t.Fatalf("virtual entry type = %q", value)
	}
	if value := attributeValue(virtual, "veken.mcp.virtual_mcp.id"); value != "3" {
		t.Fatalf("virtual id = %q", value)
	}
	if value := attributeValue(virtual, "veken.mcp.virtual_mcp.slug"); value != "demo" {
		t.Fatalf("virtual slug = %q", value)
	}
}

func findAttribute(attrs []attribute.KeyValue, key string) (attribute.Value, bool) {
	for _, item := range attrs {
		if string(item.Key) == key {
			return item.Value, true
		}
	}
	return attribute.Value{}, false
}

func attributeValue(attrs []attribute.KeyValue, key string) string {
	value, ok := findAttribute(attrs, key)
	if !ok {
		return ""
	}
	return value.Emit()
}
