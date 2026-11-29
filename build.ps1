param(
    [switch]$SkipWeb
)

$ErrorActionPreference = "Stop"

if (-not $SkipWeb) {
    Write-Host "==> [1/2] Building Frontend SPA (pnpm --dir web build)..." -ForegroundColor Cyan
    pnpm --dir web install
    if ($LASTEXITCODE -ne 0) { throw "pnpm install failed with exit code $LASTEXITCODE" }
    pnpm --dir web build
    if ($LASTEXITCODE -ne 0) { throw "pnpm build failed with exit code $LASTEXITCODE" }
    New-Item -ItemType File -Force -Path "web/dist/.keep" | Out-Null
}

$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
$env:GOGC = "20"

New-Item -ItemType Directory -Force -Path "bin" | Out-Null

Write-Host "==> [2/2] Building Sealo Open-Source Edition (bin/sealo.exe)..." -ForegroundColor Green
go build -trimpath -ldflags "-s -w" -o "bin/sealo.exe" ./cmd/sealo
if ($LASTEXITCODE -ne 0) { throw "go build sealo failed" }
Write-Host "Done! Output: bin/sealo.exe" -ForegroundColor Green
