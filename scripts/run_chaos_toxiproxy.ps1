#Requires -Version 5.1
<#
.SYNOPSIS
    Runs the deterministic loopback network chaos test suite (0 double publish, 0 double revenue, 0 lost tasks).
.DESCRIPTION
    Executes `go test -v ./tests/chaos_toxiproxy/... -count=1` using the pure-Go loopback FaultProxy.
    If Shopify/toxiproxy (`toxiproxy-server.exe`) is installed in PATH or `tools\toxiproxy\`,
    passing `-UseToxiproxy` spins it up on 127.0.0.1 for optional side-by-side manual verification.
    Never targets real accounts or external networks.
#>
[CmdletBinding()]
param(
    [string]$Root = '',
    [switch]$UseToxiproxy,
    [int]$ToxiproxyPort = 8474
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $Root) {
    $Root = Split-Path -Parent $PSScriptRoot
}

$cacheRoot = Join-Path $Root '.cache'
if (Test-Path -LiteralPath (Join-Path $cacheRoot 'go-build')) {
    $env:GOCACHE = Join-Path $cacheRoot 'go-build'
}
if (Test-Path -LiteralPath (Join-Path $cacheRoot 'gomod')) {
    $env:GOMODCACHE = Join-Path $cacheRoot 'gomod'
}
if (Test-Path -LiteralPath (Join-Path $cacheRoot 'gopath')) {
    $env:GOPATH = Join-Path $cacheRoot 'gopath'
}
$env:GOTOOLCHAIN = 'local'

function Find-ToxiproxyServer {
    param([string]$RepoRoot)
    $localCand = Join-Path $RepoRoot 'tools\toxiproxy\toxiproxy-server.exe'
    if (Test-Path -LiteralPath $localCand -PathType Leaf) {
        return $localCand
    }
    $cmd = Get-Command 'toxiproxy-server' -ErrorAction SilentlyContinue
    if ($cmd) {
        return $cmd.Source
    }
    return ''
}

$toxiBin = Find-ToxiproxyServer -RepoRoot $Root
$toxiProc = $null

Push-Location $Root
try {
    if ($toxiBin) {
        Write-Output "INFO: Detected optional toxiproxy-server: $toxiBin"
        if ($UseToxiproxy) {
            Write-Output "INFO: Starting toxiproxy-server on 127.0.0.1:$ToxiproxyPort"
            $toxiProc = Start-Process -FilePath $toxiBin `
                -ArgumentList @('-host', '127.0.0.1', '-port', "$ToxiproxyPort") `
                -PassThru -WindowStyle Hidden
            Start-Sleep -Milliseconds 350
            if ($toxiProc.HasExited) {
                throw "toxiproxy-server exited immediately with code $($toxiProc.ExitCode)"
            }
            $env:TOXIPROXY_ADDR = "127.0.0.1:$ToxiproxyPort"
        } else {
            Write-Output "INFO: Pass -UseToxiproxy to start toxiproxy-server alongside the Go chaos suite."
        }
    } else {
        Write-Output "INFO: Optional toxiproxy-server not found (running built-in pure-Go loopback FaultProxy)."
        Write-Output "HINT: To install Shopify/toxiproxy (MIT), place toxiproxy-server.exe in tools\toxiproxy\ or PATH."
        if ($UseToxiproxy) {
            Write-Output "WARN: -UseToxiproxy requested but toxiproxy-server binary is missing; continuing with FaultProxy."
        }
    }

    Write-Output "Running chaos suite: go test -v ./tests/chaos_toxiproxy/... -count=1"
    & go test -v ./tests/chaos_toxiproxy/... -count=1
    $exitCode = $LASTEXITCODE
    if ($exitCode -ne 0) {
        exit $exitCode
    }
    Write-Output "OK: Chaos suite passed (0 double publish, 0 double revenue, 0 lost tasks)."
    exit 0
}
finally {
    if ($toxiProc -and -not $toxiProc.HasExited) {
        Write-Output "INFO: Stopping toxiproxy-server PID $($toxiProc.Id)"
        Stop-Process -Id $toxiProc.Id -Force -ErrorAction SilentlyContinue
    }
    Pop-Location
}
