$ErrorActionPreference = "Stop"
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
go build -o bin/orbit-console-control-windows-amd64.exe ./cmd/control
go build -o bin/orbit-console-agent-windows-amd64.exe ./cmd/agent
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -o bin/orbit-console-control-linux-amd64 ./cmd/control
go build -o bin/orbit-console-agent-linux-amd64 ./cmd/agent
$env:GOARCH = "arm64"
go build -o bin/orbit-console-control-linux-arm64 ./cmd/control
go build -o bin/orbit-console-agent-linux-arm64 ./cmd/agent
Write-Host "build complete: bin/"
