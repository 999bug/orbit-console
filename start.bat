@echo off
setlocal EnableExtensions
cd /d "%~dp0"
title Orbit Console

set "CONTROL_BIN=%CD%\bin\orbit-console-control-windows-amd64.exe"
set "NEW_CONTROL_BIN=%CD%\bin\orbit-console-control-windows-amd64.new.exe"

if /i "%~1"=="--lan" (
  if "%~2"=="" (
    echo [Orbit Console] Usage: start.bat --lan ^<control-host-ip-or-domain^>
    pause
    exit /b 1
  )
  set "ORBITCONSOLE_LISTEN=0.0.0.0:8080"
  set "ORBITCONSOLE_PUBLIC_URL=http://%~2:8080"
)

if not defined ORBITCONSOLE_LISTEN set "ORBITCONSOLE_LISTEN=127.0.0.1:8080"
if not defined ORBITCONSOLE_PUBLIC_URL set "ORBITCONSOLE_PUBLIC_URL=http://127.0.0.1:8080"
if not defined ORBITCONSOLE_DATA_DIR set "ORBITCONSOLE_DATA_DIR=%CD%\data"
if not defined ORBITCONSOLE_AGENT_BIN_DIR set "ORBITCONSOLE_AGENT_BIN_DIR=%CD%\bin"
if not defined ORBITCONSOLE_ADMIN_USERNAME set "ORBITCONSOLE_ADMIN_USERNAME=admin"

where powershell.exe >nul 2>nul
if errorlevel 1 goto missing_powershell
where go >nul 2>nul
if errorlevel 1 goto missing_go
where node >nul 2>nul
if errorlevel 1 goto missing_node
where npm >nul 2>nul
if errorlevel 1 goto missing_npm

rem PowerShell 7 puts its own module paths here; Windows PowerShell 5.1 then
rem fails to autoload built-in cmdlets such as Get-FileHash and Stop-Process.
set "PSModulePath="

echo [Orbit Console] Checking source changes and rebuilding when needed...
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%CD%\scripts\build-all.ps1" -Startup
if errorlevel 1 goto build_failed
if not exist "%CONTROL_BIN%" goto build_failed

set "ORBITCONSOLE_CONTROL_BIN=%CONTROL_BIN%"
powershell.exe -NoLogo -NoProfile -Command "$ErrorActionPreference = 'Stop'; $target = $env:ORBITCONSOLE_CONTROL_BIN; Get-CimInstance Win32_Process | Where-Object { $_.Name -eq 'orbit-console-control-windows-amd64.exe' -and $_.ExecutablePath -eq $target } | ForEach-Object { Write-Host ('[Orbit Console] Stopping previous service (PID ' + $_.ProcessId + ')...'); $processId = $_.ProcessId; Stop-Process -Id $processId -Force; Wait-Process -Id $processId -Timeout 10 -ErrorAction SilentlyContinue }"
if errorlevel 1 goto restart_failed

if exist "%NEW_CONTROL_BIN%" (
  move /y "%NEW_CONTROL_BIN%" "%CONTROL_BIN%" >nul
  if errorlevel 1 (
    echo [Orbit Console] Could not replace the control binary; starting the newly built copy directly.
    set "CONTROL_BIN=%NEW_CONTROL_BIN%"
  )
)

if not exist "%ORBITCONSOLE_DATA_DIR%" mkdir "%ORBITCONSOLE_DATA_DIR%"
if not exist "%ORBITCONSOLE_AGENT_BIN_DIR%" mkdir "%ORBITCONSOLE_AGENT_BIN_DIR%"

echo [Orbit Console] Build check complete.
echo [Orbit Console] Starting at %ORBITCONSOLE_PUBLIC_URL%
echo [Orbit Console] Remote Agents must be able to reach this URL; 127.0.0.1 and localhost only work on this machine.
echo [Orbit Console] Press Ctrl+C to stop.
if defined ORBITCONSOLE_ADMIN_PASSWORD (
  echo [Orbit Console] Initial admin: %ORBITCONSOLE_ADMIN_USERNAME%
) else (
  echo [Orbit Console] If this is the first startup, check the log below for the generated admin password.
)

"%CONTROL_BIN%"
exit /b %errorlevel%

:missing_powershell
echo [Orbit Console] Windows PowerShell is required.
goto failed
:missing_go
echo [Orbit Console] Go 1.24 or newer is required: https://go.dev/dl/
goto failed
:missing_node
echo [Orbit Console] Node.js 22 LTS or newer is required: https://nodejs.org/
goto failed
:missing_npm
echo [Orbit Console] npm is required; install it with Node.js.
goto failed
:build_failed
echo [Orbit Console] Automatic build failed; fix the error above and run start.bat again.
goto failed
:restart_failed
echo [Orbit Console] Could not stop the previous Orbit Console service from this directory.
goto failed
:failed
pause
exit /b 1
