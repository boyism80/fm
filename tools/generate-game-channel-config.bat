@echo off
rem generate-game-channel-config.bat <template> <channel id> <output>
rem Writes the config of one channel: the template with its own channel id and port, and with the dev commands.
setlocal
if not exist "%~1" (
    echo Game template not found: %~1
    exit /b 1
)
set /a PORT=8485+%~2
if not exist "%~dp3" mkdir "%~dp3"
> "%~3" (
    echo port: %PORT%
    echo channel_id: %~2
    echo dev: true
    findstr /v /r /c:"^port:" /c:"^channel_id:" /c:"^dev:" "%~1"
)
if errorlevel 1 exit /b 1
echo Wrote %~3 ^(channel_id=%~2 port=%PORT%^)
endlocal
