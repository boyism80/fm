@echo off
setlocal EnableDelayedExpansion

cd /d "%~dp0.."
if errorlevel 1 (
    echo Failed to change directory to repo root.
    exit /b 1
)

call "%~dp0run-servers.bat" %*
if errorlevel 1 exit /b 1

set "GAME_TEMPLATE=%~2"
if "%GAME_TEMPLATE%"=="" set "GAME_TEMPLATE=config\game.yaml"
if not exist "%GAME_TEMPLATE%" (
    echo Game template not found: %GAME_TEMPLATE%
    exit /b 1
)

if not exist "config\dev" mkdir "config\dev"

set "CH_CFG=config\dev\game-ch0.yaml"
call "%~dp0generate-game-channel-config.bat" "%GAME_TEMPLATE%" 0 "%CH_CFG%"
if errorlevel 1 exit /b 1

echo Starting game server channel 0 with %CH_CFG%...
call "%~dp0open-window.bat" "FM Game Ch0" "services\game" "go run ../../cmd/game -config=%CH_CFG%"

echo Starting bot dashboard on http://127.0.0.1:8090...
call "%~dp0open-window.bat" "FM Bot Dashboard" "bot" "go run ../cmd/bot -mode master"

echo.
echo Bot servers started, including game channel 0 and the bot dashboard.
endlocal
