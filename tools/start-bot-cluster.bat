@echo off
setlocal

rem start-bot-cluster.bat [agents=3] [seats=4] [listen=127.0.0.1:8090] [token]
set "AGENTS=%~1"
if "%AGENTS%"=="" set "AGENTS=3"
set "SEATS=%~2"
if "%SEATS%"=="" set "SEATS=4"
set "LISTEN=%~3"
if "%LISTEN%"=="" set "LISTEN=127.0.0.1:8090"
set "TOKEN=%~4"

cd /d "%~dp0..\bot"
if errorlevel 1 (
    echo Failed to change directory to bot.
    exit /b 1
)

netstat -ano | findstr /r /c:":8484 .*LISTENING" >nul
if errorlevel 1 (
    echo login 127.0.0.1:8484 is not listening. Run tools\run-bot-servers.bat first.
    exit /b 1
)

echo Building bot...
go build -o out\bot.exe ..\cmd\bot
if errorlevel 1 exit /b 1

set "TOKEN_ARG="
if not "%TOKEN%"=="" set "TOKEN_ARG=-token %TOKEN%"

echo Starting master on %LISTEN%
call "%~dp0open-window.bat" "FM Bot Master" "." "out\bot.exe -mode master -listen %LISTEN% %TOKEN_ARG%"

for /f "tokens=1,2 delims=:" %%A in ("%LISTEN%") do (
    set "HOST=%%A"
    set "PORT=%%B"
)
if "%HOST%"=="0.0.0.0" set "HOST=127.0.0.1"
curl -s -o nul --retry 60 --retry-delay 1 --retry-connrefused "http://%HOST%:%PORT%/"
if errorlevel 1 (
    echo master did not open %LISTEN%
    exit /b 1
)

echo Pushing the bot code...
out\bot.exe -mode push -master ws://%HOST%:%PORT% %TOKEN_ARG%
if errorlevel 1 exit /b 1

for /L %%N in (1,1,%AGENTS%) do (
    echo Starting agent-%%N with %SEATS% seats
    call "%~dp0open-window.bat" "FM Bot Agent %%N" "." "out\bot.exe -mode worker -job suites -master ws://%HOST%:%PORT% -name agent-%%N %TOKEN_ARG% -- -seats %SEATS%"
)

start "" "http://%HOST%:%PORT%"
endlocal
exit /b 0
