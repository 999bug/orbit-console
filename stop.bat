@echo off
setlocal EnableExtensions
cd /d "%~dp0"

set "ORBIT_STOP_DIR=%CD%\bin"
set "PSModulePath="

powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -Command ^
  "$ErrorActionPreference = 'Stop'; $dir = $env:ORBIT_STOP_DIR.TrimEnd('\'); $running = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -like 'orbit-console-control-windows-amd64*.exe' -and $_.ExecutablePath -and ((Split-Path -Parent $_.ExecutablePath) -ieq $dir) }); if ($running.Count -eq 0) { Write-Host '[Orbit Console] No control service is running from this directory.'; exit 3 }; foreach ($process in $running) { Write-Host ('[Orbit Console] Stopping control service (PID ' + $process.ProcessId + ')...'); Stop-Process -Id $process.ProcessId -Force -ErrorAction Stop }; Start-Sleep -Milliseconds 300; $left = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -like 'orbit-console-control-windows-amd64*.exe' -and $_.ExecutablePath -and ((Split-Path -Parent $_.ExecutablePath) -ieq $dir) }); if ($left.Count -gt 0) { Write-Host ('[Orbit Console] Failed to stop PID(s): ' + (($left | ForEach-Object { $_.ProcessId }) -join ', ')); exit 1 }; Write-Host '[Orbit Console] Stopped.'"

set "STOP_CODE=%errorlevel%"
if "%STOP_CODE%"=="3" exit /b 0
if not "%STOP_CODE%"=="0" (
  echo [Orbit Console] Could not stop the control service started from this directory.
  exit /b 1
)
exit /b 0
