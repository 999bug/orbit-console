#Requires -Version 5.1
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)][string]$Server,
  [Parameter(Mandatory = $true)][string]$Token,
  [string[]]$AllowedRoot = @(),
  [switch]$ConfirmChanges,
  [string]$InstallDir = (Join-Path $env:ProgramData 'orbit-console-agent')
)

$ErrorActionPreference = 'Stop'
$TaskName = 'OrbitConsoleAgent'

function Stop-Installer([string]$Message) {
  [Console]::Error.WriteLine($Message)
  exit 1
}

function Invoke-Schtasks([string]$ArgumentLine) {
  # schtasks reports expected failures (missing task, not running) on stderr.
  # Redirected .NET streams avoid PowerShell turning native stderr into a
  # terminating error under ErrorActionPreference=Stop, and keep the message
  # readable on localized Windows.
  $startInfo = New-Object System.Diagnostics.ProcessStartInfo
  $startInfo.FileName = (Join-Path $env:SystemRoot 'System32\schtasks.exe')
  $startInfo.Arguments = $ArgumentLine
  $startInfo.UseShellExecute = $false
  $startInfo.CreateNoWindow = $true
  $startInfo.RedirectStandardOutput = $true
  $startInfo.RedirectStandardError = $true
  $process = [System.Diagnostics.Process]::Start($startInfo)
  $stdout = $process.StandardOutput.ReadToEnd()
  $stderr = $process.StandardError.ReadToEnd()
  $process.WaitForExit()
  $text = (($stdout + ' ' + $stderr) -replace '\s+', ' ').Trim()
  return [pscustomobject]@{
    Code   = $process.ExitCode
    Output = $text
  }
}

if (-not $ConfirmChanges) {
  Stop-Installer 'target machine changes require explicit confirmation; re-run with -ConfirmChanges'
}

$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  Stop-Installer 'run this installer from an elevated PowerShell (Run as Administrator)'
}

$currentVersion = Get-ItemProperty -LiteralPath 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
$major = 0
if ($null -ne $currentVersion.CurrentMajorVersionNumber) {
  $major = [int]$currentVersion.CurrentMajorVersionNumber
} elseif ($currentVersion.CurrentVersion) {
  $major = [int]($currentVersion.CurrentVersion.Split('.')[0])
}
if ($major -lt 10) {
  Stop-Installer 'Windows 10 or later is required'
}

$Server = $Server.TrimEnd('/')

$normalizedRoots = @()
foreach ($root in $AllowedRoot) {
  if ([string]::IsNullOrWhiteSpace($root)) { continue }
  $trimmed = $root.Trim()
  if ($trimmed -notmatch '^[A-Za-z]:[\\/]') {
    Stop-Installer "allowed root must be an absolute Windows path such as D:\data: $trimmed"
  }
  if ($trimmed -match '^[A-Za-z]:[\\/]*$') {
    Stop-Installer "using a drive root is not allowed: $trimmed"
  }
  $full = [IO.Path]::GetFullPath($trimmed).TrimEnd('\')
  if (-not (Test-Path -LiteralPath $full -PathType Container)) {
    Stop-Installer "allowed root is not an existing directory: $trimmed"
  }
  if ($normalizedRoots -notcontains $full) { $normalizedRoots += $full }
}

$binDir = Join-Path $InstallDir 'bin'
$binPath = Join-Path $binDir 'orbit-console-agent.exe'
$statePath = Join-Path $InstallDir 'state.json'
$launcherPath = Join-Path $InstallDir 'start-agent.cmd'
$logPath = Join-Path $InstallDir 'agent.log'
New-Item -ItemType Directory -Force -Path $binDir | Out-Null

$downloadUrl = '{0}/api/agent/download/{1}?os=windows&arch=amd64' -f $Server, $Token
Write-Host "Downloading agent from $downloadUrl"
$tmpPath = $binPath + '.download'
Invoke-WebRequest -UseBasicParsing -Uri $downloadUrl -OutFile $tmpPath

# The running agent locks the executable, so stop the scheduled task and any
# leftover process before replacing the binary (fresh install and upgrades).
$query = Invoke-Schtasks ('/Query /TN "' + $TaskName + '"')
if ($query.Code -eq 0) {
  [void](Invoke-Schtasks ('/End /TN "' + $TaskName + '"'))
  $delete = Invoke-Schtasks ('/Delete /TN "' + $TaskName + '" /F')
  if ($delete.Code -ne 0) {
    Stop-Installer "failed to remove the existing OrbitConsoleAgent task: $($delete.Output)"
  }
}
Get-Process -Name 'orbit-console-agent' -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

$replaced = $false
for ($attempt = 0; $attempt -lt 10; $attempt++) {
  try {
    Move-Item -Force -LiteralPath $tmpPath -Destination $binPath
    $replaced = $true
    break
  } catch {
    Start-Sleep -Milliseconds 500
  }
}
if (-not $replaced) {
  Stop-Installer "failed to replace $binPath; stop the running agent process and retry"
}

$launcher = @"
@echo off
"$binPath" -server "$Server" -token "$Token" -state "$statePath" >> "$logPath" 2>&1
"@
Set-Content -LiteralPath $launcherPath -Value $launcher -Encoding ASCII

$create = Invoke-Schtasks ('/Create /TN "' + $TaskName + '" /TR "' + $launcherPath + '" /SC ONSTART /RU SYSTEM /RL HIGHEST /F')
if ($create.Code -ne 0) {
  Stop-Installer "failed to create the OrbitConsoleAgent scheduled task: $($create.Output)"
}
$run = Invoke-Schtasks ('/Run /TN "' + $TaskName + '"')
if ($run.Code -ne 0) {
  Stop-Installer "scheduled task created but failed to start: $($run.Output); run: schtasks /Run /TN OrbitConsoleAgent"
}

Write-Host 'Orbit Console Agent installed and started.'
Write-Host "Install directory: $InstallDir"
Write-Host "Scheduled task: $TaskName (runs as SYSTEM at startup)"
Write-Host "Log file: $logPath"
if ($normalizedRoots.Count -gt 0) {
  Write-Host ('Allowed roots: ' + ($normalizedRoots -join ', '))
} else {
  Write-Host 'No allowed roots were supplied.'
}
