#Requires -Version 5.1
<#
.SYNOPSIS
    Deploy static brand bio pages to Cloudflare Pages via wrangler.
.DESCRIPTION
    Validates built index.html files under data\bio_pages\<slug> and deploys
    each target folder using wrangler pages deploy --project-name <prefix>-<slug>.
#>
param(
    [string]$Root = ".",
    [string]$Brand = "",
    [string]$ProjectPrefix = "farm-bio",
    [switch]$DryRun
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if ([string]::IsNullOrWhiteSpace($ProjectPrefix)) {
    throw "ProjectPrefix must not be empty."
}

$resolvedRoot = (Resolve-Path -LiteralPath $Root).Path
$bioPagesRoot = Join-Path $resolvedRoot 'data\bio_pages'

$targets = @()
if (-not [string]::IsNullOrWhiteSpace($Brand)) {
    if ($Brand -notmatch '^[a-z0-9_-]{1,64}$') {
        throw "Invalid Brand slug '$Brand'. Expected ^[a-z0-9_-]{1,64}$."
    }
    $brandDir = Join-Path $bioPagesRoot $Brand
    $indexFile = Join-Path $brandDir 'index.html'
    if (-not (Test-Path -LiteralPath $indexFile -PathType Leaf)) {
        throw "Missing bio page index.html at '$indexFile'."
    }
    $targets += [pscustomobject]@{
        Slug = $Brand
        Dir  = $brandDir
    }
} else {
    if (-not (Test-Path -LiteralPath $bioPagesRoot -PathType Container)) {
        Write-Output "[SKIP] Bio pages directory not found: $bioPagesRoot"
        exit 0
    }
    $dirs = Get-ChildItem -LiteralPath $bioPagesRoot -Directory | Sort-Object Name
    foreach ($d in $dirs) {
        $indexFile = Join-Path $d.FullName 'index.html'
        if (Test-Path -LiteralPath $indexFile -PathType Leaf) {
            $targets += [pscustomobject]@{
                Slug = $d.Name
                Dir  = $d.FullName
            }
        }
    }
    if ($targets.Count -eq 0) {
        Write-Output "[SKIP] No bio pages with index.html found under $bioPagesRoot"
        exit 0
    }
}

function Resolve-WranglerCommand {
    $wranglerCmd = Get-Command -Name 'wrangler' -ErrorAction SilentlyContinue
    if ($null -ne $wranglerCmd) {
        return @($wranglerCmd.Source)
    }
    $npxCmd = Get-Command -Name 'npx' -ErrorAction SilentlyContinue
    if ($null -ne $npxCmd) {
        $prevPref = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        try {
            & $npxCmd.Source --no-install wrangler --version *> $null
            if ($LASTEXITCODE -eq 0) {
                return @($npxCmd.Source, '--no-install', 'wrangler')
            }
        } catch {
        } finally {
            $ErrorActionPreference = $prevPref
        }
    }
    return $null
}

$wrangler = Resolve-WranglerCommand
if (-not $DryRun -and $null -eq $wrangler) {
    Write-Output "[SKIP] wrangler CLI not found on PATH or local node_modules. Install wrangler or use -DryRun."
    exit 0
}

foreach ($t in $targets) {
    $projectName = "$ProjectPrefix-$($t.Slug)"
    if ($DryRun) {
        Write-Output "[DRY-RUN] wrangler pages deploy `"$($t.Dir)`" --project-name `"$projectName`""
        continue
    }

    Write-Output "[DEPLOY] Deploying $($t.Slug) to Cloudflare Pages project '$projectName'..."
    $exe = $wrangler[0]
    $baseArgs = @()
    if ($wrangler.Count -gt 1) {
        $baseArgs = $wrangler[1..($wrangler.Count - 1)]
    }
    $allArgs = $baseArgs + @('pages', 'deploy', $t.Dir, '--project-name', $projectName)
    & $exe @allArgs
    if ($LASTEXITCODE -ne 0) {
        throw "wrangler pages deploy failed for '$($t.Slug)' with exit code $LASTEXITCODE."
    }
}

Write-Output "[OK] Processed $($targets.Count) bio page(s)."
