@echo off
setlocal

rem push-bot.bat [master=FM_BOT_MASTER]
rem Gives a bot dashboard the bot code of this working tree. Its next tests and measurements run it.
rem The dashboard's address (ws://host:port) and token are read from FM_BOT_MASTER and FM_BOT_TOKEN.
set "MASTER=%~1"
if "%MASTER%"=="" set "MASTER=%FM_BOT_MASTER%"
if "%MASTER%"=="" (
    echo FM_BOT_MASTER is not set.
    exit /b 1
)

cd /d "%~dp0..\bot"
if errorlevel 1 (
    echo Failed to change directory to bot.
    exit /b 1
)

go run ../cmd/bot -mode push -master %MASTER%
