#Requires -Version 5.1
<#
.SYNOPSIS
    Реєструє автозапуск Farm Workbench у Планувальнику завдань Windows.
.DESCRIPTION
    Завдання стартує після входу поточного користувача, без прав адміністратора та без вікна.
    Workbench працює у фоні на адресі HTTP_ADDR з .env. Після збою його перезапускає autostart_loop.ps1.
    Повторний запуск скрипта оновлює наявне завдання.
.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\install_autostart.ps1 -WhatIf
    Показує, що буде зроблено, без змін у системі.
#>
[CmdletBinding(SupportsShouldProcess)]
param(
    [ValidateNotNullOrEmpty()]
    [string]$TaskName = 'Farm Workbench'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
$loop = Join-Path $PSScriptRoot 'autostart_loop.ps1'
foreach ($file in @((Join-Path $root 'bin\factory.exe'), (Join-Path $root '.env'), $loop)) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
        throw "Не знайдено $file. Спершу запустіть start_factory.bat та перевірте Workbench."
    }
}

$user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
$shell = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
$arguments = '-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "{0}"' -f $loop

$action = New-ScheduledTaskAction -Execute $shell -Argument $arguments -WorkingDirectory $root
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$trigger.Delay = 'PT30S'
# Camoufox, відеокодер AMD та LM Studio потребують звичайного сеансу користувача, а не служби.
$principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries `
    -MultipleInstances IgnoreNew -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)

if ($PSCmdlet.ShouldProcess("$TaskName ($user)", 'Зареєструвати завдання Планувальника')) {
    Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings `
        -Description "Farm Workbench у фоні. Проєкт $root" -Force | Out-Null
    Write-Output "Готово. Workbench запуститься після наступного входу в Windows."
    Write-Output "Запустити зараз: Start-ScheduledTask -TaskName '$TaskName'"
}
