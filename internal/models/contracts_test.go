package models

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

type jsonSchema struct {
	ID         string                 `json:"$id"`
	Required   []string               `json:"required"`
	Properties map[string]schemaField `json:"properties"`
}

type schemaField struct {
	Enum  []string    `json:"enum"`
	Items *schemaItem `json:"items,omitempty"`
}

type schemaItem struct {
	Properties map[string]schemaField `json:"properties,omitempty"`
}

func loadSchema(t *testing.T, name string) jsonSchema {
	t.Helper()
	path := filepath.Join("..", "..", "contracts", name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var s jsonSchema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("invalid json in %s: %v", path, err)
	}
	if s.ID == "" {
		t.Fatalf("missing $id in %s", path)
	}
	return s
}

func toStrings[T ~string](vals []T) []string {
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = string(v)
	}
	return out
}

func TestContractsMatchGoEnums(t *testing.T) {
	manifest := loadSchema(t, "adapter_manifest.schema.json")
	request := loadSchema(t, "adapter_request.schema.json")
	event := loadSchema(t, "pipeline_event.schema.json")
	result := loadSchema(t, "adapter_result.schema.json")

	wantStages := toStrings(AllStages)
	for name, sch := range map[string]jsonSchema{
		"adapter_manifest": manifest,
		"adapter_request":  request,
		"pipeline_event":   event,
	} {
		got := sch.Properties["stage"].Enum
		if !reflect.DeepEqual(got, wantStages) {
			t.Errorf("%s stage enum = %v, want %v", name, got, wantStages)
		}
	}

	if got := manifest.Properties["runtime"].Enum; !reflect.DeepEqual(got, toStrings(AllRuntimes)) {
		t.Errorf("runtime enum = %v, want %v", got, AllRuntimes)
	}
	for _, reqField := range []string{"timeout_sec", "idle_timeout_sec", "supports_batch"} {
		if !slices.Contains(manifest.Required, reqField) {
			t.Errorf("adapter_manifest required missing %q", reqField)
		}
	}

	if got := event.Properties["status"].Enum; !reflect.DeepEqual(got, toStrings(AllNodeStatuses)) {
		t.Errorf("status enum = %v, want %v", got, AllNodeStatuses)
	}
	if got := event.Properties["entity_type"].Enum; !reflect.DeepEqual(got, toStrings(AllEntityTypes)) {
		t.Errorf("entity_type enum = %v, want %v", got, AllEntityTypes)
	}

	wantErrs := toStrings(AllAdapterErrorCodes)
	if got := result.Properties["error_code"].Enum; !reflect.DeepEqual(got, wantErrs) {
		t.Errorf("error_code enum = %v, want %v", got, wantErrs)
	}

	itemsField := result.Properties["items"]
	if itemsField.Items == nil {
		t.Fatalf("adapter_result.items missing nested items schema")
	}
	if got := itemsField.Items.Properties["error_code"].Enum; !reflect.DeepEqual(got, wantErrs) {
		t.Errorf("items[].error_code enum = %v, want %v", got, wantErrs)
	}

	coreStrs := toStrings(AllCoreErrorCodes)
	for _, ac := range wantErrs {
		if !slices.Contains(coreStrs, ac) {
			t.Errorf("AllCoreErrorCodes missing adapter code %q", ac)
		}
	}
	for _, extra := range []string{"TIMEOUT", "CONTENT_REJECTED", "UNSUPPORTED_SOURCE", "VERIFY_IF_PUBLISHED"} {
		if !slices.Contains(coreStrs, extra) {
			t.Errorf("AllCoreErrorCodes missing core code %q", extra)
		}
	}
}

func TestContractJSONRoundTrip(t *testing.T) {
	brand := "brand_01"
	artifact := "temp/src_1/brand_01/video.mp4"
	ev := PipelineEvent{
		Type:         "event",
		JobID:        "src-1",
		NodeID:       "renderer-1",
		ItemID:       "item-1",
		EntityType:   EntityVariant,
		EntityID:     "var-1",
		Stage:        StageRenderer,
		BrandID:      &brand,
		Status:       NodeRunning,
		ProgressPct:  62.5,
		StepLabel:    "Накладання субтитрів",
		ArtifactPath: &artifact,
		Timestamp:    time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC),
	}

	rawEv, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal PipelineEvent: %v", err)
	}
	var gotEv PipelineEvent
	if err := json.Unmarshal(rawEv, &gotEv); err != nil {
		t.Fatalf("unmarshal PipelineEvent: %v", err)
	}
	if !reflect.DeepEqual(gotEv, ev) {
		t.Errorf("round-trip PipelineEvent mismatch: got %+v, want %+v", gotEv, ev)
	}

	res := AdapterResult{
		Type: "result",
		OK:   true,
		Items: []AdapterItemResult{
			{
				ItemID: "var-1",
				OK:     true,
				Data:   map[string]any{"audio_path": "temp/var-1.wav"},
			},
			{
				ItemID:      "var-2",
				OK:          false,
				ErrorCode:   ErrInvalidMedia,
				ErrorReason: "audio stream missing",
			},
		},
	}
	rawRes, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal AdapterResult: %v", err)
	}
	var gotRes AdapterResult
	if err := json.Unmarshal(rawRes, &gotRes); err != nil {
		t.Fatalf("unmarshal AdapterResult: %v", err)
	}
	if !reflect.DeepEqual(gotRes, res) {
		t.Errorf("round-trip AdapterResult mismatch: got %+v, want %+v", gotRes, res)
	}
}
