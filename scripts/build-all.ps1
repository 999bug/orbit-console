param(
    [switch]$Startup
)

$ErrorActionPreference = "Stop"

function Invoke-GoBuild([string]$Output, [string]$Package) {
    go build -o $Output $Package
    if ($LASTEXITCODE -ne 0) { throw "go build failed: $Package -> $Output" }
}

Set-Location (Split-Path -Parent $PSScriptRoot)
New-Item -ItemType Directory -Force -Path bin | Out-Null
Push-Location web
try {
    npm install
    if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
}
finally {
    Pop-Location
}
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$controlOutput = "bin/orbit-console-control-windows-amd64.exe"
if ($Startup) {
    $controlOutput = "bin/orbit-console-control-windows-amd64.new.exe"
}
Invoke-GoBuild $controlOutput ./cmd/control
if (-not $Startup) {
    Invoke-GoBuild "bin/orbit-console-agent-windows-amd64.exe" ./cmd/agent
}
$env:GOOS = "linux"
$env:GOARCH = "amd64"
if (-not $Startup) {
    Invoke-GoBuild "bin/orbit-console-control-linux-amd64" ./cmd/control
}
Invoke-GoBuild "bin/orbit-console-agent-linux-amd64" ./cmd/agent
$env:GOARCH = "arm64"
if (-not $Startup) {
    Invoke-GoBuild "bin/orbit-console-control-linux-arm64" ./cmd/control
}
Invoke-GoBuild "bin/orbit-console-agent-linux-arm64" ./cmd/agent
Write-Host "build complete: bin/"
