param(
    [switch]$Startup,
    [switch]$Force
)

$ErrorActionPreference = "Stop"

function Invoke-GoBuild([string]$Output, [string]$Package, [string]$Ldflags) {
    go build -o $Output "-ldflags=$Ldflags" $Package
    if ($LASTEXITCODE -ne 0) { throw "go build failed: $Package -> $Output" }
}

Set-Location (Split-Path -Parent $PSScriptRoot)
New-Item -ItemType Directory -Force -Path bin | Out-Null

$gitSha = 'nogit'
try {
    $shaOutput = git rev-parse --short HEAD 2>$null
    if ($LASTEXITCODE -eq 0 -and $shaOutput) { $gitSha = $shaOutput.Trim() }
}
catch { }
if ($env:ORBIT_BUILD_VERSION) {
    $buildVersion = $env:ORBIT_BUILD_VERSION
} else {
    $buildVersion = "$(Get-Date -Format 'yyyyMMdd.HHmm')-$gitSha"
}
$agentLdflags = "-X main.version=$buildVersion"
$controlLdflags = "-X main.buildVersion=$buildVersion"
Write-Host "build version: $buildVersion"

function Get-SourceFiles {
    $files = @()
    $files += Get-ChildItem cmd, internal -Recurse -File | Where-Object {
        $_.FullName -notmatch '\\internal\\control\\web\\dist\\' -and (
            ($_.Extension -eq '.go' -and $_.Name -notlike '*_test.go') -or
            $_.Name -like 'install_*.sh' -or
            $_.Name -like 'install_*.ps1'
        )
    } | ForEach-Object { $_.FullName }
    $files += Get-ChildItem web/src -Recurse -File | ForEach-Object { $_.FullName }
    foreach ($relative in @(
            'go.mod', 'go.sum',
            'web/package.json', 'web/package-lock.json', 'web/vite.config.ts', 'web/index.html',
            'scripts/build-all.ps1', 'scripts/build-all.sh'
        )) {
        if (Test-Path -LiteralPath $relative) { $files += (Resolve-Path -LiteralPath $relative).Path }
    }
    $files += Get-ChildItem web -File -Filter 'tsconfig*.json' | ForEach-Object { $_.FullName }
    return $files | Sort-Object -Unique
}

function Get-Sha256Hex([string]$Path) {
    $sha = [Security.Cryptography.SHA256]::Create()
    $stream = [IO.File]::OpenRead($Path)
    try {
        return -join ($sha.ComputeHash($stream) | ForEach-Object { $_.ToString('x2') })
    }
    finally {
        $stream.Dispose()
        $sha.Dispose()
    }
}

function Get-SourceStamp {
    $root = (Get-Location).Path
    $lines = foreach ($file in Get-SourceFiles) {
        $relative = $file.Substring($root.Length).TrimStart('\', '/')
        $hash = Get-Sha256Hex $file
        "$relative=$hash"
    }
    $joined = ($lines | Sort-Object) -join "`n"
    $bytes = [Text.Encoding]::UTF8.GetBytes($joined)
    $sha = [Security.Cryptography.SHA256]::Create()
    try {
        ($sha.ComputeHash($bytes) | ForEach-Object { $_.ToString('x2') }) -join ''
    }
    finally {
        $sha.Dispose()
    }
}

$stampPath = 'bin/.build-stamp'
$newControl = 'bin/orbit-console-control-windows-amd64.new.exe'
$startupOutputs = @(
    'bin/orbit-console-control-windows-amd64.exe',
    'bin/orbit-console-agent-windows-amd64.exe',
    'bin/orbit-console-agent-linux-amd64',
    'bin/orbit-console-agent-linux-arm64'
)

$stamp = Get-SourceStamp
if ($Startup -and -not $Force) {
    $outputsReady = $true
    foreach ($output in $startupOutputs) {
        if (-not (Test-Path -LiteralPath $output)) { $outputsReady = $false }
    }
    $unchanged = $outputsReady -and (Test-Path -LiteralPath $stampPath) -and
        ((Get-Content -LiteralPath $stampPath -Raw).Trim() -eq $stamp)
    if ($unchanged) {
        # A stale .new.exe from an interrupted build must never be promoted.
        if (Test-Path -LiteralPath $newControl) { Remove-Item -LiteralPath $newControl -Force }
        Write-Host 'Source unchanged since the last build; skipping rebuild.'
        exit 0
    }
}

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
$controlOutput = 'bin/orbit-console-control-windows-amd64.exe'
if ($Startup) {
    $controlOutput = $newControl
}
Invoke-GoBuild $controlOutput ./cmd/control $controlLdflags
Invoke-GoBuild 'bin/orbit-console-agent-windows-amd64.exe' ./cmd/agent $agentLdflags
$env:GOOS = "linux"
$env:GOARCH = "amd64"
if (-not $Startup) {
    Invoke-GoBuild 'bin/orbit-console-control-linux-amd64' ./cmd/control $controlLdflags
}
Invoke-GoBuild 'bin/orbit-console-agent-linux-amd64' ./cmd/agent $agentLdflags
$env:GOARCH = "arm64"
if (-not $Startup) {
    Invoke-GoBuild 'bin/orbit-console-control-linux-arm64' ./cmd/control $controlLdflags
}
Invoke-GoBuild 'bin/orbit-console-agent-linux-arm64' ./cmd/agent $agentLdflags
Set-Content -LiteralPath $stampPath -Value $stamp -Encoding ASCII
Write-Host 'build complete: bin/'
