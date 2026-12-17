# Пакує цільову папку або весь репозиторій у стиснутий XML-контекст (Repomix + Tree-sitter + Secretlint).
# Використання:
#   .\scripts\pack_context.ps1 internal/server/web
#   .\scripts\pack_context.ps1 .
[CmdletBinding()]
param(
    [Parameter(Position = 0)]
    [string]$Target = '.'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $resolved = Resolve-Path -LiteralPath $Target -ErrorAction Stop
    $rel = Resolve-Path -Relative -LiteralPath $resolved.Path
    $slug = ($rel -replace '^[.\\/]+', '' -replace '[\\/:\s]+', '-').Trim('-')
    if (-not $slug -or $slug -eq '.') {
        $slug = 'repo'
    }

    $outDir = Join-Path $root 'temp\repomix'
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    $outRel = "temp/repomix/$slug.xml"

    & cmd.exe /c npx -y repomix@latest $Target --config repomix.config.json --output $outRel
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }

    $outFull = Join-Path $root $outRel
    if (Test-Path -LiteralPath $outFull) {
        $kb = [Math]::Round((Get-Item -LiteralPath $outFull).Length / 1KB, 1)
        Write-Host "OK: $outRel ($kb KB)"
    }
}
finally {
    Pop-Location
}
