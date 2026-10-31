package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestEmbeddingChunksRespectProviderLimitAndResponseOrder(t *testing.T) {
	for _, badDimensions := range []bool{false, true} {
		t.Run(fmt.Sprint("badDimensions=", badDimensions), func(t *testing.T) {
			g := virtualServiceGateway(t)
			batches := []int{}
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Input []string `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				batches = append(batches, len(body.Input))
				if len(body.Input) > 10 {
					w.WriteHeader(400)
					return
				}
				data := []any{}
				// Provider indices restart at zero for each chunk and may arrive out of order.
				for i := len(body.Input) - 1; i >= 0; i-- {
					value, _ := strconv.Atoi(body.Input[i])
					vector := []float64{float64(value + 1), 1}
					if badDimensions && len(batches) == 2 {
						vector = append(vector, 1)
					}
					data = append(data, map[string]any{"index": i, "embedding": vector})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer provider.Close()
			settings, err := g.SaveSearchSettings(context.Background(), model.SearchSettingsInput{SearchSettings: model.SearchSettings{Embedding: model.SearchProvider{BaseURL: provider.URL, Model: "batch-limit"}}})
			if err != nil {
				t.Fatal(err)
			}
			texts := make([]string, 25)
			for i := range texts {
				texts[i] = strconv.Itoa(i)
			}
			result, err := g.embedSearch(context.Background(), settings, texts)
			if badDimensions {
				if err == nil || result != nil {
					t.Fatal("cross-chunk dimension mismatch accepted")
				}
				if !reflect.DeepEqual(batches, []int{10, 10}) {
					t.Fatalf("continued after failure: %v", batches)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(batches, []int{10, 10, 5}) {
				t.Fatalf("incorrect chunks: %v", batches)
			}
			for i, v := range result {
				if v[0] != float64(i+1) {
					t.Fatalf("incorrect position %d: %v", i, v)
				}
			}
		})
	}
}
