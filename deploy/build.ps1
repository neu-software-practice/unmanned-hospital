$ErrorActionPreference = 'Stop'
$env:GOOS = 'linux'
$env:CGO_ENABLED = '0'
$env:GOCACHE = Join-Path (Get-Location) '.cache/go-build'
$env:GOMODCACHE = Join-Path (Get-Location) '.cache/go-mod'
New-Item -ItemType Directory -Force -Path $env:GOCACHE | Out-Null
New-Item -ItemType Directory -Force -Path $env:GOMODCACHE | Out-Null
go build -tags timetzdata -o bin/ ./cmd/...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
# Java services are built with pinned Maven/JDK versions by Docker Compose.
