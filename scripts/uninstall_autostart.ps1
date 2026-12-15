#Requires -Version 5.1
<#
.SYNOPSIS
    Видаляє автозапуск Farm Workbench з Планувальника завдань Windows.
.DESCRIPTION
    За замовчуванням уже запущений Workbench продовжує працювати до виходу з Windows.
    Параметр -Stop також зупиняє фоновий Workbench цього проєкту. Перервані задачі
    повернуться в чергу після наступного запуску.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\uninstall_autostart.ps1 -Stop
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [ValidateNotNullOrEmpty()]
    [string]$TaskName = 'Farm Workbench',
    [switch]$Stop
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$exe = Join-Path (Split-Path -Parent $PSScriptRoot) 'bin\factory.exe'
$task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
if ($null -eq $task) {
    Write-Output "Завдання '$TaskName' не знайдено."
}
elseif ($PSCmdlet.ShouldProcess($TaskName, 'Видалити завдання Планувальника')) {
    if ($Stop) {
        Stop-ScheduledTask -TaskName $TaskName
    }
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
    Write-Output "Автозапуск '$TaskName' видалено."
}

if ($Stop) {
    # Лише фоновий екземпляр цього проєкту. Вікно start_factory.bat не має --no-browser.
    $background = @(Get-CimInstance -ClassName Win32_Process -Filter "Name='factory.exe'" |
            Where-Object { $_.ExecutablePath -eq $exe -and $_.CommandLine -like '*ui --no-browser*' })
    foreach ($process in $background) {
        if ($PSCmdlet.ShouldProcess("factory.exe PID $($process.ProcessId)", 'Зупинити фоновий Workbench')) {
            Stop-Process -Id $process.ProcessId -Force
        }
    }
}
