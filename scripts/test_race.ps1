#Requires -Version 5.1
<#
.SYNOPSIS
    Запускає `go test -race ./... -count=1`, якщо встановлено MinGW-w64 GCC.
.DESCRIPTION
    Шукає gcc.exe або x86_64-w64-mingw32-gcc.exe у PATH і типових каталогах Windows.
    Якщо компілятор не знайдено, чесно повідомляє про це, друкує команди встановлення
    і завершується з кодом 2 (ніколи не імітує успішний прогін).
#>
[CmdletBinding()]
param(
    [string[]]$Packages = @('./...')
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Find-MinGWCompiler {
    foreach ($cmdName in @('x86_64-w64-mingw32-gcc.exe', 'gcc.exe')) {
        $cmd = Get-Command $cmdName -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($null -ne $cmd -and $cmd.Source) {
            return $cmd.Source
        }
    }

    $candidates = @(
        (Join-Path $PSScriptRoot '..\.cache\race-gcc\mingw64\bin'),
        'C:\msys64\mingw64\bin',
        'C:\mingw64\bin',
        'C:\tools\mingw64\bin',
        (Join-Path $env:USERPROFILE 'scoop\apps\mingw\current\bin')
    )
    foreach ($dir in $candidates) {
        foreach ($exe in @('x86_64-w64-mingw32-gcc.exe', 'gcc.exe')) {
            $full = Join-Path $dir $exe
            if (Test-Path -LiteralPath $full -PathType Leaf) {
                return $full
            }
        }
    }

    $wingetRoot = Join-Path $env:LOCALAPPDATA 'Microsoft\WinGet\Packages'
    if (Test-Path -LiteralPath $wingetRoot -PathType Container) {
        $found = Get-ChildItem -LiteralPath $wingetRoot -Recurse -File -Filter 'x86_64-w64-mingw32-gcc.exe' -ErrorAction SilentlyContinue |
            Select-Object -First 1
        if ($null -eq $found) {
            $found = Get-ChildItem -LiteralPath $wingetRoot -Recurse -File -Filter 'gcc.exe' -ErrorAction SilentlyContinue |
                Select-Object -First 1
        }
        if ($null -ne $found) {
            return $found.FullName
        }
    }
    return $null
}

$root = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).ProviderPath
$gcc = Find-MinGWCompiler
if (-not $gcc) {
    Write-Output "SKIP/MISSING: go test -race was NOT executed because MinGW-w64 GCC (CGO toolchain) was not found."
    Write-Output "ПРОПУЩЕНО: go test -race НЕ виконувався, бо не знайдено MinGW-w64 GCC."
    Write-Output "Install via WinGet: winget install BrechtSanders.WinLibs.POSIX.UCRT"
    Write-Output "Or via MSYS2:       pacman -S mingw-w64-x86_64-gcc"
    exit 2
}

$gccDir = Split-Path -Parent $gcc
$target = & $gcc -dumpmachine
if ($LASTEXITCODE -ne 0 -or $target -ne 'x86_64-w64-mingw32') {
    throw "Expected x86_64-w64-mingw32, got $target"
}
$env:CC = $gcc
$env:CGO_ENABLED = '1'
$env:PATH = "$gccDir;$env:PATH"
$env:GOCACHE = Join-Path $root '.cache\go-build'
$env:GOMODCACHE = Join-Path $root '.cache\gomod'
$env:GOPATH = Join-Path $root '.cache\gopath'
$env:GOTOOLCHAIN = 'local'

Write-Output "Using MinGW-w64 GCC: $gcc"
Push-Location -LiteralPath $root
try {
    & go test -race -timeout 60m @Packages -count=1
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
