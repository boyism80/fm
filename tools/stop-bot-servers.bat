@echo off
rem Closes the windows that open-window.bat opened, with what runs in them, and names the ports still in use.
setlocal
taskkill /F /T /FI "IMAGENAME eq cmd.exe" /FI "WINDOWTITLE eq FM *" >nul 2>&1
for %%P in (50051 8091 8484 8485 8486 8487 8488 8596 8090) do (
    netstat -ano | findstr /r /c:":%%P .*LISTENING" >nul && echo Port %%P is still in use.
)
endlocal
exit /b 0
