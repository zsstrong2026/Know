# Run compile full-chain E2E against Lite server (SQLite + in-memory queue, no Docker).
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
Set-Location $root

$env:WEKNORA_COMPILE_E2E_LITE = '1'
$env:WEKNORA_COMPILE_E2E_DSN = ''
$env:WEKNORA_COMPILE_E2E_REDIS = ''

go test -count=1 -v ./tests/compile_standard/...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
