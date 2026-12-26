#Requires -Version 5.1
<#
.SYNOPSIS
    Benchmarks faster-whisper (CPU int8) vs whisper.cpp (Vulkan under GPU_LOCK) on 12m and 45m audio.
    -GenerateSynthetic repeats a short clip spoken by the local Piper voice; -SkipCpu leaves the CPU out.
#>
[CmdletBinding()]
param(
    [string]$Root = '',
    [string]$Audio12m = '',
    [string]$Audio45m = '',
    [string]$LMStudioURL = '',
    [switch]$GenerateSynthetic,
    [switch]$SkipCpu
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}

$work = Join-Path $Root 'temp\whisper_bench'
New-Item -ItemType Directory -Force -Path $work | Out-Null

$ff = Join-Path $Root 'tools\ffmpeg\ffmpeg.exe'
if (-not (Test-Path -LiteralPath $ff)) { $ff = 'ffmpeg' }

if ($GenerateSynthetic) {
    # Whisper skips pure tones, so only speech gives a meaningful time.
    $clip = Join-Path $work 'speech.wav'
    $text = 'Octopuses have three hearts. Two of them pump blood through the gills, and the third one sends it to the rest of the body. Honey never spoils. Archaeologists found jars in Egyptian tombs that were three thousand years old and still safe to eat.'
    & (Join-Path $Root 'adapters\mutator\tts\.venv\Scripts\python.exe') -m piper_tts -m (Join-Path $Root 'tools\models\piper\en_US-lessac-medium.onnx') -f $clip $text
    if ($LASTEXITCODE -ne 0) { throw "Piper could not speak the test clip (code $LASTEXITCODE)" }
    if (-not $Audio12m) {
        $Audio12m = Join-Path $work 'synth_12m.wav'
        & $ff -y -hide_banner -loglevel error -stream_loop -1 -i $clip -t 720 -ac 1 -ar 16000 $Audio12m
    }
    if (-not $Audio45m) {
        $Audio45m = Join-Path $work 'synth_45m.wav'
        & $ff -y -hide_banner -loglevel error -stream_loop -1 -i $clip -t 2700 -ac 1 -ar 16000 $Audio45m
    }
}

# The core gives the adapters these variables; here the script does.
$env:PATH = (Join-Path $Root 'tools\ffmpeg') + ';' + $env:PATH
$env:HF_HOME = Join-Path $Root 'tools\models'
$env:HF_HUB_OFFLINE = '1'
$py = Join-Path $Root 'adapters\ingestion\faster_whisper\.venv\Scripts\python.exe'
$wcpp = Join-Path $Root 'tools\whisper-cpp\whisper-cli.exe'
$ggml = Join-Path $Root 'tools\models\whisper\ggml-small.bin'

# Never benchmark an unverified model: this throws on a missing or wrong pinned hash.
& (Join-Path $PSScriptRoot 'install_whisper_vulkan.ps1') -VerifyOnly -Root $Root

function Test-LMStudioLatency([string]$Url) {
    if (-not $Url) { return 'skipped' }
    $sw = [Diagnostics.Stopwatch]::StartNew()
    try {
        $null = Invoke-RestMethod -Uri ($Url.TrimEnd('/') + '/v1/models') -TimeoutSec 5
        $sw.Stop()
        return "$([Math]::Round($sw.Elapsed.TotalMilliseconds)) ms"
    } catch {
        return "unreachable ($($_.Exception.Message))"
    }
}

$results = @()
foreach ($case in @(@{ Label = '12m'; Path = $Audio12m }, @{ Label = '45m'; Path = $Audio45m })) {
    if (-not $case.Path -or -not (Test-Path -LiteralPath $case.Path -PathType Leaf)) {
        Write-Output "SKIP $($case.Label): audio file not provided (use -Audio12m/-Audio45m or -GenerateSynthetic)"
        continue
    }
    Write-Output "=== Benchmark $($case.Label): $($case.Path) ==="
    Write-Output "LM Studio health before: $(Test-LMStudioLatency $LMStudioURL)"

    if (-not $SkipCpu -and (Test-Path -LiteralPath $py -PathType Leaf)) {
        $outCpu = Join-Path $work "cpu_$($case.Label).json"
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $reqJson = @{
            job_id = "bench_$($case.Label)"
            stage = 'ingestion'
            schema_version = '1.1'
            workdir = $work
            payload = @{ model = 'small'; device = 'cpu'; compute_type = 'int8'; audio_path = (Resolve-Path $case.Path).Path; output_path = $outCpu }
        } | ConvertTo-Json -Depth 5 -Compress
        $null = $reqJson | & $py (Join-Path $Root 'adapters\ingestion\faster_whisper\main.py')
        $sw.Stop()
        $results += [PSCustomObject]@{ Case = $case.Label; Backend = 'faster_whisper_cpu_int8'; Seconds = [Math]::Round($sw.Elapsed.TotalSeconds, 2); ExitCode = $LASTEXITCODE }
    }

    if ((Test-Path -LiteralPath $wcpp -PathType Leaf) -and (Test-Path -LiteralPath $ggml -PathType Leaf)) {
        $outPrefix = Join-Path $work "vk_$($case.Label)"
        $sw = [Diagnostics.Stopwatch]::StartNew()
        $null = & $wcpp -m $ggml -f $case.Path -l auto -ojf -of $outPrefix
        $sw.Stop()
        $results += [PSCustomObject]@{ Case = $case.Label; Backend = 'whisper_cpp_vulkan'; Seconds = [Math]::Round($sw.Elapsed.TotalSeconds, 2); ExitCode = $LASTEXITCODE }
    } else {
        Write-Output "SKIP whisper_cpp_vulkan: binary or ggml-small.bin absent (see scripts\install_whisper_vulkan.ps1)"
    }
    Write-Output "LM Studio health after:  $(Test-LMStudioLatency $LMStudioURL)"
}

if ($results.Count -gt 0) {
    $results | Format-Table -AutoSize
}
Write-Output 'Note: run GPU benchmarks exclusively under GPU_LOCK when sharing RX 6600 XT 8 GB VRAM with LM Studio.'
