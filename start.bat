@echo off
setlocal EnableExtensions
cd /d "%~dp0"
title Orbit Console

set "CONTROL_BIN=%CD%\bin\orbit-console-control-windows-amd64.exe"
set "NEW_CONTROL_BIN=%CD%\bin\orbit-console-control-windows-amd64.new.exe"

if /i "%~1"=="--stop" (
  call "%CD%\stop.bat"
  exit /b %errorlevel%
)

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

set "CAN_BUILD=1"
if not exist "%CD%\scripts\build-all.ps1" set "CAN_BUILD=0"
where go >nul 2>nul || set "CAN_BUILD=0"
where node >nul 2>nul || set "CAN_BUILD=0"
where npm >nul 2>nul || set "CAN_BUILD=0"

if "%CAN_BUILD%"=="1" goto build_from_source
if exist "%CONTROL_BIN%" (
  echo [Orbit Console] Go/Node.js not found; using prebuilt binaries.
  goto run
)
echo [Orbit Console] No prebuilt control binary found and the build toolchain is incomplete.
echo [Orbit Console] Install Go 1.24+ and Node.js 22 LTS+, or download a release package containing bin\.
goto failed

:build_from_source
rem PowerShell 7 puts its own module paths here; Windows PowerShell 5.1 then
rem fails to autoload built-in cmdlets such as Get-FileHash and Stop-Process.
set "PSModulePath="

echo [Orbit Console] Checking source changes and rebuilding when needed...
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%CD%\scripts\build-all.ps1" -Startup
if errorlevel 1 goto build_failed
if not exist "%CONTROL_BIN%" goto build_failed

call "%CD%\stop.bat"
if errorlevel 1 goto restart_failed

if exist "%NEW_CONTROL_BIN%" (
  move /y "%NEW_CONTROL_BIN%" "%CONTROL_BIN%" >nul
  if errorlevel 1 (
    echo [Orbit Console] Could not replace the control binary; starting the newly built copy directly.
    set "CONTROL_BIN=%NEW_CONTROL_BIN%"
  )
)
goto run_ready

:run
call "%CD%\stop.bat"
if errorlevel 1 goto restart_failed

:run_ready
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
:build_failed
echo [Orbit Console] Automatic build failed; fix the error above and run start.bat again.
goto failed
:restart_failed
echo [Orbit Console] Could not stop the previous Orbit Console service from this directory.
goto failed
:failed
pause
exit /b 1
