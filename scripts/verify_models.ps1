#Requires -Version 5.1
<#
.SYNOPSIS
    Verifies SHA-256 checksums and byte sizes of local models against config/models_manifest.json.
#>
[CmdletBinding()]
param(
    [string]$Root = '',
    [string]$Manifest = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}

if (-not $Manifest) {
    $Manifest = Join-Path $Root 'config\models_manifest.json'
}
if (-not (Test-Path -LiteralPath $Manifest -PathType Leaf)) {
    throw "Manifest not found: $Manifest"
}

$data = Get-Content -LiteralPath $Manifest -Raw -Encoding UTF8 | ConvertFrom-Json
$ok = 0
$missing = 0
$failed = 0

foreach ($m in $data.models) {
    $rel = $m.path -replace '/', [IO.Path]::DirectorySeparatorChar
    $full = Join-Path $Root $rel
    if (-not (Test-Path -LiteralPath $full -PathType Leaf)) {
        if ($m.required) {
            Write-Output "FAIL MISSING $($m.id) ($($m.path))"
            $failed++
        } else {
            Write-Output "SKIP MISSING $($m.id) ($($m.path))"
            $missing++
        }
        continue
    }
    $size = (Get-Item -LiteralPath $full).Length
    if ($m.size_bytes -gt 0 -and $size -ne $m.size_bytes) {
        Write-Output "FAIL SIZE    $($m.id): got $size expected $($m.size_bytes)"
        $failed++
        continue
    }
    $hash = (Get-FileHash -LiteralPath $full -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($m.sha256 -and $hash -ne $m.sha256.ToLowerInvariant()) {
        Write-Output "FAIL SHA256  $($m.id): got $hash expected $($m.sha256)"
        $failed++
        continue
    }
    Write-Output "OK           $($m.id) [$($m.license)]"
    $ok++
}

Write-Output "Summary: ok=$ok missing_optional=$missing failed=$failed"
if ($failed -gt 0) { exit 1 }
exit 0
