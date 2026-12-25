#Requires -Version 5.1
<#
.SYNOPSIS
    Installs or verifies optional AMD whisper.cpp Vulkan binary and GGML model (MIT license).
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [switch]$VerifyOnly,
    [switch]$Download,
    [string]$Root = '',
    [string]$ExpectedBinarySha256 = '',
    [string]$ExpectedModelSha256 = '1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b',
    [string]$BinaryUrl = 'https://github.com/ggml-org/whisper.cpp/releases/latest/download/whisper-vulkan-bin-x64.zip',
    [string]$ModelUrl = 'https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}

$binDir = Join-Path $Root 'tools\whisper-cpp'
$modelDir = Join-Path $Root 'tools\models\whisper'
$binPath = Join-Path $binDir 'whisper-cli.exe'
$modelPath = Join-Path $modelDir 'ggml-small.bin'

$hasBin = Test-Path -LiteralPath $binPath -PathType Leaf
$hasModel = Test-Path -LiteralPath $modelPath -PathType Leaf

Write-Output "whisper.cpp Vulkan status (license: MIT):"
Write-Output "  binary: $binPath -> $(if ($hasBin) { 'PRESENT' } else { 'MISSING (optional)' })"
Write-Output "  model:  $modelPath -> $(if ($hasModel) { 'PRESENT' } else { 'MISSING (optional)' })"

if ($hasModel -and $ExpectedModelSha256) {
    $h = (Get-FileHash -LiteralPath $modelPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($h -ne $ExpectedModelSha256.ToLowerInvariant()) {
        throw "FAIL SHA256 ggml-small.bin: got $h expected $ExpectedModelSha256"
    }
    Write-Output "  model SHA-256: OK ($h)"
}

if ($VerifyOnly -or -not $Download) {
    if (-not $hasBin -or -not $hasModel) {
        Write-Output "Default fallback active: faster-whisper CPU int8."
        Write-Output "To install optional Vulkan backend: powershell -ExecutionPolicy Bypass -File scripts\install_whisper_vulkan.ps1 -Download"
    }
    exit 0
}

if (-not $hasBin) {
    if ($PSCmdlet.ShouldProcess($BinaryUrl, "Download whisper.cpp Vulkan zip -> $binDir")) {
        New-Item -ItemType Directory -Force -Path $binDir | Out-Null
        $zip = Join-Path $env:TEMP 'whisper-vulkan-bin-x64.zip'
        Invoke-WebRequest -Uri $BinaryUrl -OutFile $zip -UseBasicParsing
        $zh = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
        Write-Output "  downloaded binary zip SHA-256: $zh"
        if ($ExpectedBinarySha256 -and $zh -ne $ExpectedBinarySha256.ToLowerInvariant()) {
            Remove-Item -LiteralPath $zip -Force
            throw "FAIL SHA256 binary zip: got $zh expected $ExpectedBinarySha256"
        }
        Expand-Archive -LiteralPath $zip -DestinationPath $binDir -Force
        Remove-Item -LiteralPath $zip -Force
    }
}

if (-not $hasModel) {
    if ($PSCmdlet.ShouldProcess($ModelUrl, "Download ggml-small.bin -> $modelPath")) {
        New-Item -ItemType Directory -Force -Path $modelDir | Out-Null
        Invoke-WebRequest -Uri $ModelUrl -OutFile $modelPath -UseBasicParsing
        $mh = (Get-FileHash -LiteralPath $modelPath -Algorithm SHA256).Hash.ToLowerInvariant()
        Write-Output "  downloaded model SHA-256: $mh"
        if ($ExpectedModelSha256 -and $mh -ne $ExpectedModelSha256.ToLowerInvariant()) {
            throw "FAIL SHA256 model: got $mh expected $ExpectedModelSha256"
        }
    }
}
Write-Output "whisper.cpp Vulkan installation completed."
