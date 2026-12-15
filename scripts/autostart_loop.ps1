#Requires -Version 5.1
<#
.SYNOPSIS
    Тримає Workbench запущеним. Викликається завданням, яке створює install_autostart.ps1.
.DESCRIPTION
    Планувальник Windows не перезапускає програму, що завершилася з кодом помилки, тому це робить цикл.
    Код 0 означає звичайне завершення або вже запущений Workbench. Тоді цикл закінчується.
#>
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\factory.exe'
$logs = Join-Path $root 'logs'
$minDelay = 5
$maxDelay = 300
$delay = $minDelay

Set-Location -LiteralPath $root
New-Item -ItemType Directory -Force -Path $logs | Out-Null
while ($true) {
    $started = Get-Date
    & $exe ui --no-browser
    $code = $LASTEXITCODE
    if ($code -eq 0) {
        exit 0
    }
    # Пауза росте, якщо програма падає одразу, і скидається після стабільної роботи.
    if (((Get-Date) - $started).TotalMinutes -ge 10) {
        $delay = $minDelay
    }
    $line = '{0:yyyy-MM-dd HH:mm:ss} factory.exe завершено з кодом {1}, перезапуск через {2} с' -f (Get-Date), $code, $delay
    Add-Content -LiteralPath (Join-Path $logs 'autostart.log') -Value $line -Encoding UTF8
    Start-Sleep -Seconds $delay
    $delay = [Math]::Min($delay * 2, $maxDelay)
}
