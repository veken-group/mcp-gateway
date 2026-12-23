package openapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
)

func TestOpenAPIParseJSONAndYAMLWithRefs(t *testing.T) {
	jsonSpec := `{
		"openapi": "3.0.3",
		"servers": [{"url": "https://api.example.com/v1"}],
		"components": {
			"parameters": {
				"PetId": {
					"name": "petId",
					"in": "path",
					"required": true,
					"schema": {"type": "string"}
				}
			},
			"schemas": {
				"CreatePet": {
					"type": "object",
					"required": ["name"],
					"properties": {
						"name": {"type": "string", "description": "Pet name"},
						"age": {"type": "integer"}
					}
				}
			}
		},
		"paths": {
			"/pets": {
				"post": {
					"operationId": "createPet",
					"summary": "Create pet",
					"requestBody": {
						"required": true,
						"content": {
							"application/json": {
								"schema": {"$ref": "#/components/schemas/CreatePet"}
							}
						}
					}
				}
			},
			"/pets/{petId}": {
				"parameters": [{"$ref": "#/components/parameters/PetId"}],
				"get": {
					"operationId": "getPet",
					"parameters": [
						{"name": "verbose", "in": "query", "schema": {"type": "boolean"}}
					]
				},
				"delete": {
					"operationId": "deletePet"
				}
			}
		}
	}`

	tools, ver, err := ParseSpec([]byte(jsonSpec), "", "")
	if err != nil {
		t.Fatalf("ParseSpec JSON error: %v", err)
	}
	if ver != "openapi-3.0.3" || len(tools) != 3 {
		t.Fatalf("expected openapi-3.0.3 and 3 tools, got %q len=%d", ver, len(tools))
	}

	byName := map[string]int{}
	for i, tool := range tools {
		byName[tool.Name] = i
	}
	getTool := tools[byName["getPet"]]
	if getTool.Annotations == nil || !getTool.Annotations.ReadOnlyHint {
		t.Fatalf("expected getPet ReadOnlyHint=true")
	}
	delTool := tools[byName["deletePet"]]
	if delTool.Annotations == nil || delTool.Annotations.DestructiveHint == nil || !*delTool.Annotations.DestructiveHint {
		t.Fatalf("expected deletePet DestructiveHint=true")
	}

	stripped := StripInternalMeta(getTool)
	if stripped.Meta != nil && stripped.Meta[InternalMetaKey] != nil {
		t.Fatalf("expected internal meta stripped, got %+v", stripped.Meta)
	}

	yamlSpec := `
openapi: "3.1.0"
servers:
  - url: /api
paths:
  /orders:
    get:
      summary: List orders
`
	yamlTools, yVer, err := ParseSpec([]byte(yamlSpec), "https://shop.example.com/openapi.yaml", "")
	if err != nil {
		t.Fatalf("ParseSpec YAML error: %v", err)
	}
	if yVer != "openapi-3.1.0" || len(yamlTools) != 1 {
		t.Fatalf("expected openapi-3.1.0 and 1 tool, got %q len=%d", yVer, len(yamlTools))
	}
	meta, err := ExtractOperationMeta(*yamlTools[0])
	if err != nil || meta.BaseURL != "https://shop.example.com/api" {
		t.Fatalf("unexpected resolved BaseURL: %+v err=%v", meta, err)
	}
}

func TestOpenAPIExecuteREST(t *testing.T) {
	key := rand.Text()
	security.SetDefaultCipher(security.NewCipher(rand.Text()))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/items/a%2Fb" || r.URL.RawPath == "/v1/items/a%2Fb" || r.URL.Path == "/v1/items/a/b" {
			if r.Header.Get("X-API-Key") != key {
				http.Error(w, "missing api key", http.StatusUnauthorized)
				return
			}
			if r.Method == http.MethodPost {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":     true,
					"tag":    r.URL.Query().Get("tag"),
					"custom": r.Header.Get("X-Custom"),
					"body":   body,
				})
				return
			}
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	spec := `{
		"openapi": "3.0.3",
		"servers": [{"url": "` + srv.URL + `/v1"}],
		"paths": {
			"/items/{id}": {
				"post": {
					"operationId": "updateItem",
					"parameters": [
						{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}},
						{"name": "tag", "in": "query", "schema": {"type": "string"}},
						{"name": "X-Custom", "in": "header", "schema": {"type": "string"}}
					],
					"requestBody": {
						"content": {
							"application/json": {
								"schema": {
									"type": "object",
									"properties": {"title": {"type": "string"}}
								}
							}
						}
					}
				}
			}
		}
	}`
	tools, _, err := ParseSpec([]byte(spec), "", "")
	if err != nil {
		t.Fatalf("ParseSpec failed: %v", err)
	}
	encHeaders, _ := security.DefaultCipher().Encrypt(`{"X-API-Key":"` + key + `"}`)
	modelSrv := &model.Server{URL: &srv.URL,
		TransportType: "openapi",
		Headers:       encHeaders,
	}
	res, err := Execute(context.Background(), http.DefaultTransport, modelSrv, *tools[0], map[string]any{
		"id":       "a/b",
		"tag":      "v2",
		"X-Custom": "hi",
		"title":    "widget",
	}, nil)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected non-error response, got error: %+v", res.Content)
	}
	structured, ok := res.StructuredContent.(map[string]any)
	if !ok || structured["tag"] != "v2" || structured["custom"] != "hi" {
		t.Fatalf("unexpected structured output: %+v", res.StructuredContent)
	}
}
