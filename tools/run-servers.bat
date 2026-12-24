@echo off
setlocal EnableDelayedExpansion

cd /d "%~dp0.."
if errorlevel 1 (
    echo Failed to change directory to repo root.
    exit /b 1
)

set "LOGIN_CFG=%~1"
set "GAME_TEMPLATE=%~2"
set "GC1=%~3"
set "GC2=%~4"
set "GC3=%~5"

if "%GAME_TEMPLATE%"=="" set "GAME_TEMPLATE=config\game.yaml"
if not exist "%GAME_TEMPLATE%" (
    echo Game template not found: %GAME_TEMPLATE%
    exit /b 1
)

if not exist "config\dev" mkdir "config\dev"

set "LOGIN_CMD=go run ./cmd/login"
if not "%LOGIN_CFG%"=="" (
    set "LOGIN_CMD=!LOGIN_CMD! -config=%LOGIN_CFG%"
)

rem npm start would put its own name on the window.
set "NODE_CMD=node --import tsx src/server.ts"

echo Starting internal server...
call "%~dp0open-window.bat" "FM Internal" "services\internal" "%NODE_CMD%"

echo Starting admin tool on http://127.0.0.1:8091...
call "%~dp0open-window.bat" "FM Admin" "services\admin" "%NODE_CMD%"

echo Starting login server...
call "%~dp0open-window.bat" "FM Login" "." "!LOGIN_CMD!"

echo Starting cash shop server...
call "%~dp0open-window.bat" "FM CashShop" "." "go run ./cmd/cash -config=config\dev\cashshop-0.yaml"

set "IDX=0"
for %%C in (1 2 3) do (
    set /a IDX+=1
    set "CH_CFG="
    if !IDX!==1 if not "!GC1!"=="" set "CH_CFG=!GC1!"
    if !IDX!==2 if not "!GC2!"=="" set "CH_CFG=!GC2!"
    if !IDX!==3 if not "!GC3!"=="" set "CH_CFG=!GC3!"
    if "!CH_CFG!"=="" (
        set "CH_CFG=config\dev\game-ch%%C.yaml"
        call "%~dp0generate-game-channel-config.bat" "%GAME_TEMPLATE%" %%C "!CH_CFG!"
        if errorlevel 1 exit /b 1
    )
    echo Starting game server channel %%C with !CH_CFG!...
    call "%~dp0open-window.bat" "FM Game Ch%%C" "services\game" "go run ../../cmd/game -config=!CH_CFG!"
)

echo.
echo Servers started in separate windows. Channel 0 is not started.
echo   Internal: services/internal
echo   Admin:    services/admin ^(http://127.0.0.1:8091^)
echo   Login:    optional arg 1 = login config ^(default config/login.yaml^)
echo   Game:     optional arg 2 = template for generated configs ^(default config/game.yaml^)
echo             optional args 3-5 = configs for channels 1-3 ^(skip generation^)
echo.
echo Bot tests, including channel 0: tools\run-bot-servers.bat
endlocal
