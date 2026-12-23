param(
  [int]$PgPort = 15432,
  [int]$RedisPort = 16379,
  [switch]$BuildFrontend
)
# Compile browser regression baseline: start PG/Redis, build backend, run headless browser checks.

$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
Set-Location $root
$composeFile = Join-Path $root 'docker-compose.compile-e2e.yml'
$distIndex = Join-Path $root 'frontend\dist\index.html'

$needBuild = $BuildFrontend -or -not (Test-Path $distIndex)
if (-not $needBuild) {
  $latestSrc = Get-ChildItem (Join-Path $root 'frontend\src') -Recurse -File |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
  $inputs = @(
    (Join-Path $root 'frontend\package.json'),
    (Join-Path $root 'frontend\vite.config.ts')
  ) | Where-Object { Test-Path $_ } | ForEach-Object { Get-Item $_ }
  $latestTime = ($latestSrc.LastWriteTime, ($inputs | ForEach-Object { $_.LastWriteTime }) | Measure-Object -Maximum).Maximum
  if ($latestTime -gt (Get-Item $distIndex).LastWriteTime) { $needBuild = $true }
}
if ($needBuild) {
  Push-Location (Join-Path $root 'frontend')
  try {
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
  } finally {
    Pop-Location
  }
}

try {
  $env:COMPILE_E2E_PG_PORT = "$PgPort"
  $env:COMPILE_E2E_REDIS_PORT = "$RedisPort"
  docker compose -f $composeFile up -d --wait
  if ($LASTEXITCODE -ne 0) { throw "docker compose up failed" }

  $env:WEKNORA_COMPILE_E2E_DSN = "postgres://postgres:compilee2e@127.0.0.1:${PgPort}/weknora_compile_e2e?sslmode=disable"
  $env:WEKNORA_COMPILE_E2E_REDIS = "127.0.0.1:${RedisPort}"

  node scripts/compile_e2e/browser/compile_regression.mjs
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  docker compose -f $composeFile down -v | Out-Null
}
