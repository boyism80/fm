@echo off
rem open-window.bat <title> <folder> <command>
rem Runs a command in a console window of its own. Such a window takes its icon from the shortcut that opened it, not from
rem the program running in it. window.lnk runs "cmd /k title %%FM_WINDOW_TITLE%% & %%FM_WINDOW_COMMAND%%", so one shortcut
rem does for every window and a token in a command is not written to a file. The taskbar reads the icon by itself and knows
rem no variable set here, so the shortcut has it at %%TEMP%%\fm-windows\fm.ico.
rem Windows writes the id of the user into a shortcut it opens, so a copy is opened and not the file of the repository.
setlocal
if not exist "%TEMP%\fm-windows" mkdir "%TEMP%\fm-windows"
copy /y "%~dp0..\resources\fm.ico" "%TEMP%\fm-windows\fm.ico" >nul
set "FM_WINDOW_TITLE=%~1"
set "FM_WINDOW_COMMAND=%~3"
copy /y "%~dp0window.lnk" "%TEMP%\fm-windows\%~1.lnk" >nul
start "" /D "%~f2" "%TEMP%\fm-windows\%~1.lnk"
endlocal
