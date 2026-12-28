#Requires -Version 5.1
<#
.SYNOPSIS
    Видаляє автозапуск Farm Workbench (завдання Планувальника та/або службу Windows).
.DESCRIPTION
    За замовчуванням уже запущений Workbench або демон продовжує працювати.
    Параметр -Stop зупиняє завдання/службу та фоновий процес factory.exe цього проєкту.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\uninstall_autostart.ps1 -Stop
    powershell -ExecutionPolicy Bypass -File scripts\uninstall_autostart.ps1 -Mode Service -Stop
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [ValidateSet('All', 'AtLogOn', 'HeadlessS4U', 'Service')]
    [string]$Mode = 'All',
    [ValidateNotNullOrEmpty()]
    [string]$TaskName = 'Farm Workbench',
    [ValidateNotNullOrEmpty()]
    [string]$ServiceName = 'FarmWorkbench',
    [switch]$Stop
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Test-IsAdministrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($identity)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\factory.exe'

if ($Mode -in @('All', 'AtLogOn', 'HeadlessS4U')) {
    $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    if ($null -eq $task) {
        Write-Output "Завдання '$TaskName' не знайдено."
    } elseif ($PSCmdlet.ShouldProcess($TaskName, 'Видалити завдання Планувальника')) {
        if ($Stop) {
            Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
        }
        Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
        Write-Output "Автозапуск '$TaskName' видалено."
    }
}

if ($Mode -in @('All', 'Service')) {
    $null = & sc.exe query $ServiceName 2>&1
    if ($LASTEXITCODE -ne 0) {
        if ($Mode -eq 'Service') {
            Write-Output "Службу '$ServiceName' не знайдено."
        }
    } elseif (-not (Test-IsAdministrator)) {
        $msg = "Видалення служби '$ServiceName' потребує прав адміністратора."
        if ($Mode -eq 'Service' -and -not $WhatIfPreference) {
            throw $msg
        }
        Write-Warning $msg
    } elseif ($PSCmdlet.ShouldProcess($ServiceName, 'Видалити службу Windows')) {
        if ($Stop) {
            & sc.exe stop $ServiceName | Out-Host
            # Демон завершує поточні задачі сам. Примусова зупинка нижче — лише якщо він не встиг.
            $service = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
            if ($service) {
                try {
                    $service.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(60))
                } catch [System.ServiceProcess.TimeoutException] {
                    Write-Warning "Служба '$ServiceName' не зупинилася за 60 с."
                }
            }
        }
        # Права прибираємо, доки ім'я облікового запису служби ще існує.
        foreach ($dir in @($root) + @('data', 'temp', 'logs', 'outbox', 'backups', 'tools\python-cache' | ForEach-Object { Join-Path $root $_ })) {
            if (Test-Path -LiteralPath $dir) { & icacls.exe $dir /remove:g "NT SERVICE\$ServiceName" /q | Out-Host }
        }
        & sc.exe delete $ServiceName | Out-Host
        if ($LASTEXITCODE -ne 0) {
            throw "Не вдалося видалити службу '$ServiceName' (код sc.exe: $LASTEXITCODE)."
        }
        Write-Output "Службу '$ServiceName' видалено."
    }
}

# Копія ключів для фонового ядра більше не потрібна.
if ($Mode -in @('All', 'Service', 'HeadlessS4U') -and (Test-Path -LiteralPath (Join-Path $root '.env.vault-service')) -and (Test-Path -LiteralPath $exe) -and
    $PSCmdlet.ShouldProcess('.env.vault-service', 'Видалити копію ключів для служби')) {
    & $exe secrets service-off --root $root | Out-Host
}

if ($Stop) {
    # Лише фонові екземпляри цього проєкту (ui --no-browser або daemon --root).
    $background = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='factory.exe'" |
            Where-Object {
                $_.ExecutablePath -eq $exe -and (
                    $_.CommandLine -like '*ui --no-browser*' -or
                    $_.CommandLine -like '*daemon --root*'
                )
            })
    foreach ($process in $background) {
        if ($PSCmdlet.ShouldProcess("factory.exe PID $($process.ProcessId)", 'Зупинити фоновий процес Farm Workbench')) {
            Stop-Process -Id $process.ProcessId -Force
        }
    }
}
