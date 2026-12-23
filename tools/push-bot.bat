@echo off
setlocal

rem push-bot.bat [master=ws://192.168.0.180:30090]
rem Gives a bot dashboard the bot code of this working tree. Its next tests and measurements run it.
rem The dashboard's token is read from FM_BOT_TOKEN.
set "MASTER=%~1"
if "%MASTER%"=="" set "MASTER=ws://192.168.0.180:30090"

cd /d "%~dp0..\bot"
if errorlevel 1 (
    echo Failed to change directory to bot.
    exit /b 1
)

go run ../cmd/bot -mode push -master %MASTER%
