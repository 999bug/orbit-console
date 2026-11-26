@echo off
setlocal
cd /d "%~dp0"

set "CONTROL_BIN=bin\orbit-console-control-windows-amd64.exe"
if not exist "%CONTROL_BIN%" (
  echo [Orbit Console] Control binary not found: %CONTROL_BIN%
  echo [Orbit Console] Run "bash scripts/build-all.sh" or "powershell -ExecutionPolicy Bypass -File scripts/build-all.ps1" first.
  pause
  exit /b 1
)

if not defined ORBITCONSOLE_LISTEN set "ORBITCONSOLE_LISTEN=127.0.0.1:8080"
if not defined ORBITCONSOLE_PUBLIC_URL set "ORBITCONSOLE_PUBLIC_URL=http://127.0.0.1:8080"
if not defined ORBITCONSOLE_DATA_DIR set "ORBITCONSOLE_DATA_DIR=%CD%\data"
if not defined ORBITCONSOLE_AGENT_BIN_DIR set "ORBITCONSOLE_AGENT_BIN_DIR=%CD%\bin"
if not defined ORBITCONSOLE_ADMIN_USERNAME set "ORBITCONSOLE_ADMIN_USERNAME=admin"

if not exist "%ORBITCONSOLE_DATA_DIR%" mkdir "%ORBITCONSOLE_DATA_DIR%"
if not exist "%ORBITCONSOLE_AGENT_BIN_DIR%" mkdir "%ORBITCONSOLE_AGENT_BIN_DIR%"

echo [Orbit Console] Starting at %ORBITCONSOLE_PUBLIC_URL%
echo [Orbit Console] Press Ctrl+C to stop.
if defined ORBITCONSOLE_ADMIN_PASSWORD (
  echo [Orbit Console] Initial admin: %ORBITCONSOLE_ADMIN_USERNAME%
) else (
  echo [Orbit Console] If this is the first startup, check the log below for the generated admin password.
)

"%CONTROL_BIN%"
exit /b %errorlevel%
