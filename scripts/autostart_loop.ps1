#Requires -Version 5.1
<#
.SYNOPSIS
    Тримає Workbench запущеним 24/7 із health-watchdog через /api/health.
.DESCRIPTION
    Запускає factory.exe ui --no-browser --addr <HTTP_ADDR>, перевіряє GET /api/health раз на 30 с
    (ok і корінь саме цієї ферми, а не будь-яка програма на порту)
    і перезапускає завислий або впалий процес із експоненційною паузою (5..300 с).
    Код виходу 0 означає штатну зупинку.
#>
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\factory.exe'
$envFile = Join-Path $root '.env'
$logs = Join-Path $root 'logs'
$logFile = Join-Path $logs 'autostart.log'
$heartbeatFile = Join-Path $logs 'watchdog_heartbeat.json'
$minDelay = 5
$maxDelay = 300
$delay = $minDelay
$graceSec = 45
$probeIntervalSec = 30
$maxHealthFails = 3
$restarts = 0

function Get-HttpAddr {
    param([string]$Path)
    $addr = '127.0.0.1:8080'
    if (Test-Path -LiteralPath $Path -PathType Leaf) {
        foreach ($line in (Get-Content -LiteralPath $Path -ErrorAction SilentlyContinue)) {
            $t = $line.Trim()
            if ($t -match '^HTTP_ADDR\s*=\s*(.+)$') {
                $val = $Matches[1].Trim().Trim('"').Trim("'")
                if ($val) { $addr = $val }
            }
        }
    }
    return $addr
}

function Write-WatchdogLog {
    param([string]$Message)
    try {
        if ((Test-Path -LiteralPath $logFile) -and ((Get-Item -LiteralPath $logFile).Length -gt 10MB)) {
            $tail = Get-Content -LiteralPath $logFile -Tail 500 -ErrorAction SilentlyContinue
            Set-Content -LiteralPath $logFile -Value $tail -Encoding UTF8
        }
        $line = '{0:yyyy-MM-dd HH:mm:ss} {1}' -f (Get-Date), $Message
        Add-Content -LiteralPath $logFile -Value $line -Encoding UTF8
    } catch { }
}

function Test-WorkbenchHealth {
    param([string]$Addr)
    # HTTP 200 alone is not health: another farm or app may own the port. The core must report
    # ok and its root must be this farm.
    try {
        $resp = Invoke-WebRequest -Uri ("http://{0}/api/health" -f $Addr) -UseBasicParsing -TimeoutSec 8 -ErrorAction Stop
        if ($resp.StatusCode -ne 200) { return $false }
        $health = $resp.Content | ConvertFrom-Json
        if (-not $health.ok) { return $false }
        $mine = [System.IO.Path]::GetFullPath($root).TrimEnd('\')
        $theirs = [System.IO.Path]::GetFullPath([string]$health.root).TrimEnd('\')
        return [string]::Equals($mine, $theirs, [System.StringComparison]::OrdinalIgnoreCase)
    } catch {
        return $false
    }
}

function Write-WatchdogHeartbeat {
    param([int]$ProcessId, [string]$Addr, [int]$Restarts)
    try {
        $payload = ([ordered]@{
            pid         = $ProcessId
            addr        = $Addr
            last_ok_utc = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
            restarts    = $Restarts
        } | ConvertTo-Json -Compress)
        $tmp = "$heartbeatFile.tmp"
        [System.IO.File]::WriteAllText($tmp, $payload, (New-Object System.Text.UTF8Encoding($false)))
        Move-Item -LiteralPath $tmp -Destination $heartbeatFile -Force
    } catch { }
}

Set-Location -LiteralPath $root
New-Item -ItemType Directory -Force -Path $logs | Out-Null

while ($true) {
    $addr = Get-HttpAddr -Path $envFile
    $started = Get-Date
    $proc = Start-Process -FilePath $exe -ArgumentList @('ui', '--no-browser', '--addr', $addr) -WorkingDirectory $root -WindowStyle Hidden -PassThru
    $fails = 0
    $hung = $false

    while (-not $proc.HasExited) {
        Start-Sleep -Seconds $probeIntervalSec
        $proc.Refresh()
        if ($proc.HasExited) { break }
        if (((Get-Date) - $started).TotalSeconds -lt $graceSec) { continue }
        if (Test-WorkbenchHealth -Addr $addr) {
            $fails = 0
            Write-WatchdogHeartbeat -ProcessId $proc.Id -Addr $addr -Restarts $restarts
        } else {
            $fails++
            Write-WatchdogLog ("health-check /api/health не підтвердив цю ферму на {0} ({1}/{2})" -f $addr, $fails, $maxHealthFails)
            if ($fails -ge $maxHealthFails) {
                $hung = $true
                Write-WatchdogLog ("процес PID={0} завис, примусовий перезапуск" -f $proc.Id)
                try { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue } catch { }
                break
            }
        }
    }

    $proc.WaitForExit(5000) | Out-Null
    $code = if ($hung) { -1 } else { $proc.ExitCode }
    if (-not $hung -and $code -eq 0) {
        exit 0
    }
    if (((Get-Date) - $started).TotalMinutes -ge 10) {
        $delay = $minDelay
    }
    $restarts++
    Write-WatchdogLog ("factory.exe завершено з кодом {0}, перезапуск через {1} с" -f $code, $delay)
    Start-Sleep -Seconds $delay
    $delay = [Math]::Min($delay * 2, $maxDelay)
}
