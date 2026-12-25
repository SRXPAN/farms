package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/llm"
)

func TestStudioFrameBudgetReachesVision(t *testing.T) {
	for n, desc := range map[int]string{1: "the middle of each shot", 2: "the first and last moments", 3: "the first, middle and last moments"} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			ctx := context.Background()
			f := newMoneyFarm(t, nil)
			st := db.DefaultStudioBrand()
			st.VisionFrames = n
			if err := f.Store.SetStudioBrand(ctx, f.topic.BrandID, st, regressNow); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var q struct {
					Messages []struct{ Content []struct{ Text, Type string } }
				}
				if err := json.NewDecoder(r.Body).Decode(&q); err != nil || len(q.Messages) != 1 {
					t.Error("empty vision request")
					w.WriteHeader(400)
					return
				}
				content := q.Messages[0].Content
				if len(content) != n+1 || !strings.Contains(content[0].Text, desc) || strings.Contains(content[0].Text, "{{views}}") {
					t.Errorf("wanted %d views (%s), got %v", n, desc, content)
				}
				var shots []map[string]any
				for i := 121; i <= 136; i++ {
					shots = append(shots, map[string]any{"n": i, "is_clean": true, "tags": []string{"city"}})
				}
				raw, _ := json.Marshal(map[string]any{"shots": shots})
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(raw)}}}})
			}))
			defer srv.Close()
			f.Config.LLMBaseURL = srv.URL + "/v1"
			f.LLM = llm.NewClient(f.Config, f.Cache, nil)
			report, err := f.scoutTopic(ctx, f.topic.ID)
			if err != nil || report.Clean != 16 || report.Untagged != 0 {
				t.Fatal(report, err)
			}
		})
	}
}
