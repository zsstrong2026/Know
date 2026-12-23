param(
  [int]$PgPort = 15432,
  [int]$RedisPort = 16379
)
# Standard-mode compile E2E: start PostgreSQL/ParadeDB + Redis and run tests.

$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
Set-Location $root
$composeFile = Join-Path $root 'docker-compose.compile-e2e.yml'

try {
  $env:COMPILE_E2E_PG_PORT = "$PgPort"
  $env:COMPILE_E2E_REDIS_PORT = "$RedisPort"
  docker compose -f $composeFile up -d --wait
  if ($LASTEXITCODE -ne 0) { throw "docker compose up failed" }

  $env:WEKNORA_COMPILE_E2E_DSN = "postgres://postgres:compilee2e@127.0.0.1:${PgPort}/weknora_compile_e2e?sslmode=disable"
  $env:WEKNORA_COMPILE_E2E_REDIS = "127.0.0.1:${RedisPort}"

  go test -count=1 -v ./tests/compile_standard/...
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  docker compose -f $composeFile down -v | Out-Null
}
