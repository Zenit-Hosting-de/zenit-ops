$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$FrontendDir = Join-Path $RootDir "frontend"
$EmbedDist = Join-Path $RootDir "internal\webui\dist"
$FrontendOut = Join-Path $FrontendDir "dist\zenit-ops"
$OutBin = Join-Path $RootDir "zenit-ops.exe"

Write-Host "[1/4] Building Angular frontend (zenit-ui)..."
Push-Location $FrontendDir
try {
    npm ci
    if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "npm run build failed" }
} finally {
    Pop-Location
}

Write-Host "[2/4] Copying frontend build artifacts into Go embed directory..."
if (Test-Path $EmbedDist) {
    Remove-Item -Recurse -Force $EmbedDist
}
New-Item -ItemType Directory -Force -Path $EmbedDist | Out-Null
Copy-Item -Recurse -Force (Join-Path $FrontendOut "*") $EmbedDist
New-Item -ItemType File -Force -Path (Join-Path $EmbedDist ".gitkeep") | Out-Null

Write-Host "[3/4] Running Go test suite..."
Push-Location $RootDir
try {
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }

    Write-Host "[4/4] Compiling single-binary zenit-ops.exe..."
    go build -trimpath -ldflags="-s -w" -o $OutBin ./cmd/zenit-ops
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

Write-Host ""
Write-Host "Build complete: $OutBin"
Write-Host "Start with: .\zenit-ops.exe --port 3333"
