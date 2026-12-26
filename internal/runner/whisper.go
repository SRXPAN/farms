package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"farms/internal/models"
	"farms/internal/orchestrator"
)

// WhisperOptions configures optional whisper.cpp Vulkan acceleration with automatic CPU fallback.
type WhisperOptions struct {
	Backend     string
	AllowCUDA   bool
	BinaryPath  string
	ModelPath   string
	ModelSHA256 string
	ProjectRoot string
}

// ExecuteWhisper runs transcription using the requested backend.
// For whisper_cpp_vulkan, GPU_LOCK is held exclusively during the Vulkan call and released
// BEFORE any automatic faster-whisper cpu/int8 fallback executes (protecting shared VRAM).
func (r *Runner) ExecuteWhisper(ctx context.Context, call Call, opts WhisperOptions) (Outcome, error) {
	if opts.Backend != "whisper_cpp_vulkan" {
		return r.ExecuteWithCPUFallback(ctx, call, opts.AllowCUDA)
	}
	if !validSHA256(opts.ModelSHA256) {
		r.logger.Warn("whisper.cpp пропущено: SHA-256 моделі немає в config/models_manifest.json, працює faster-whisper")
		return r.ExecuteWithCPUFallback(ctx, call, opts.AllowCUDA)
	}
	vulkanCall := prepareVulkanCall(call, opts)
	out, err := r.Execute(ctx, vulkanCall)
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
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
	// GPU_LOCK has already been released by r.Execute(vulkanCall) before CPU fallback starts.
	cpuCall := prepareWhisperCall(call, "cpu", "int8", false, remaining)
	cpuCall.Request.Payload["backend"] = "faster_whisper"
	cpuOut, cpuErr := r.Execute(ctx, cpuCall)
	return mergeDoneItems(out, cpuOut), cpuErr
}

func validSHA256(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == sha256.Size
}

func prepareVulkanCall(src Call, opts WhisperOptions) Call {
	cloned := src
	cloned.Manifest.GPURequired = true
	payload := make(map[string]any, len(src.Request.Payload)+5)
	for k, v := range src.Request.Payload {
		payload[k] = v
	}
	payload["backend"] = "whisper_cpp_vulkan"
	if opts.BinaryPath != "" {
		payload["whisper_cpp_path"] = opts.BinaryPath
	}
	if opts.ModelPath != "" {
		payload["whisper_cpp_model"] = opts.ModelPath
	}
	payload["whisper_cpp_sha256"] = opts.ModelSHA256
	if opts.ProjectRoot != "" {
		payload["project_root"] = opts.ProjectRoot
	}
	cloned.Request.Payload = payload
	gpuKey := orchestrator.GPULock()
	hasGPU := false
	for _, lk := range src.Locks {
		if lk == gpuKey {
			hasGPU = true
			break
		}
	}
	if !hasGPU {
		cloned.Locks = append(append([]orchestrator.LockKey(nil), src.Locks...), gpuKey)
	}
	return cloned
}

func mergeDoneItems(first, second Outcome) Outcome {
	if second.DoneItems == nil {
		second.DoneItems = make(map[string]string)
	}
	for id, artPath := range first.DoneItems {
		if _, exists := second.DoneItems[id]; !exists {
			second.DoneItems[id] = artPath
		}
	}
	if second.Result != nil && len(first.DoneItems) > 0 {
		present := make(map[string]bool, len(second.Result.Items))
		for _, it := range second.Result.Items {
			present[it.ItemID] = true
		}
		var merged []models.AdapterItemResult
		for id, artPath := range first.DoneItems {
			if !present[id] {
				merged = append(merged, models.AdapterItemResult{
					ItemID: id,
					OK:     true,
					Data:   map[string]any{"transcript_path": artPath},
				})
			}
		}
		second.Result.Items = append(merged, second.Result.Items...)
	}
	return second
}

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
