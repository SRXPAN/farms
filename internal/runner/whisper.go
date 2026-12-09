package runner

import (
	"context"

	"farms/internal/models"
	"farms/internal/orchestrator"
)

// ExecuteWithCPUFallback runs a GPU-capable adapter (such as faster-whisper) on CUDA when allowCUDA is true,
// automatically preserving completed DoneItems and retrying remaining items on cpu/int8 if the native
// GPU runtime crashes (for example Windows 0xC0000409) or exits without a final AdapterResult.
func (r *Runner) ExecuteWithCPUFallback(ctx context.Context, call Call, allowCUDA bool) (Outcome, error) {
	if !allowCUDA {
		return r.Execute(ctx, prepareWhisperCall(call, "cpu", "int8", false, nil))
	}

	cudaCall := prepareWhisperCall(call, "cuda", "float16", call.Manifest.GPURequired, nil)
	out, err := r.Execute(ctx, cudaCall)
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil || (out.Result != nil && out.ExitCode == 0) {
		return out, err
	}

	var remaining []models.AdapterRequestItem
	if len(call.Request.Items) > 0 {
		for _, it := range call.Request.Items {
			if _, done := out.DoneItems[it.ItemID]; !done {
				remaining = append(remaining, it)
			}
		}
		if len(remaining) == 0 {
			return out, err
		}
	}

	cpuCall := prepareWhisperCall(call, "cpu", "int8", false, remaining)
	cpuOut, cpuErr := r.Execute(ctx, cpuCall)
	if cpuOut.DoneItems == nil {
		cpuOut.DoneItems = make(map[string]string)
	}
	for id, artPath := range out.DoneItems {
		if _, exists := cpuOut.DoneItems[id]; !exists {
			cpuOut.DoneItems[id] = artPath
		}
	}
	if cpuOut.Result != nil && len(out.DoneItems) > 0 {
		present := make(map[string]bool, len(cpuOut.Result.Items))
		for _, it := range cpuOut.Result.Items {
			present[it.ItemID] = true
		}
		var merged []models.AdapterItemResult
		for id, artPath := range out.DoneItems {
			if !present[id] {
				merged = append(merged, models.AdapterItemResult{
					ItemID: id,
					OK:     true,
					Data:   map[string]any{"transcript_path": artPath},
				})
			}
		}
		cpuOut.Result.Items = append(merged, cpuOut.Result.Items...)
	}
	return cpuOut, cpuErr
}

func prepareWhisperCall(
	src Call,
	device, computeType string,
	gpuRequired bool,
	itemsOverride []models.AdapterRequestItem,
) Call {
	cloned := src
	cloned.Manifest.GPURequired = gpuRequired

	payload := make(map[string]any, len(src.Request.Payload)+2)
	for k, v := range src.Request.Payload {
		payload[k] = v
	}
	payload["device"] = device
	payload["compute_type"] = computeType
	cloned.Request.Payload = payload

	if itemsOverride != nil {
		cloned.Request.Items = append([]models.AdapterRequestItem(nil), itemsOverride...)
	}
	if !gpuRequired && len(src.Locks) > 0 {
		var filtered []orchestrator.LockKey
		gpuKey := orchestrator.GPULock()
		for _, lk := range src.Locks {
			if lk != gpuKey {
				filtered = append(filtered, lk)
			}
		}
		cloned.Locks = filtered
	}
	return cloned
}
