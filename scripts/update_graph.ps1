# Оновлює індекс кодового графа через GitNexus (--index-only, без ін'єкції в CLAUDE.md).
# Використання:
#   .\scripts\update_graph.ps1            інкрементальна або повна індексація
#   .\scripts\update_graph.ps1 -Force     повна перебудова графа та FTS
#   .\scripts\update_graph.ps1 -Status    лише показати стан індексу
[CmdletBinding()]
param(
    [switch]$Force,
    [switch]$Status
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$saved = @{}

Push-Location $root
try {
    foreach ($item in Get-ChildItem env:) {
        if ($item.Name -match 'KEY|TOKEN|SECRET|PASSWORD|PROXY') {
            $saved[$item.Name] = $item.Value
            Remove-Item "env:$($item.Name)"
        }
    }

    if ($Status) {
        & cmd.exe /c npx -y gitnexus@latest status
        exit $LASTEXITCODE
    }

    $argsList = @('/c', 'npx', '-y', 'gitnexus@latest', 'analyze', '--index-only')
    if ($Force) {
        $argsList += '--force'
    }
    & cmd.exe @argsList
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }

    & cmd.exe /c npx -y gitnexus@latest status
    exit $LASTEXITCODE
}
finally {
    foreach ($name in $saved.Keys) {
        Set-Item "env:$name" $saved[$name]
    }
    Pop-Location
}
