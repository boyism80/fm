param(
    [Parameter(Mandatory = $true)][string]$Title,
    [Parameter(Mandatory = $true)][string]$Command,
    [string]$Folder = "."
)

# A console window takes its icon from the shortcut that opened it, not from the program running in it.
$folderPath = (Resolve-Path $Folder).Path
$shortcuts = Join-Path $env:TEMP "fm-windows"
New-Item -ItemType Directory -Force $shortcuts | Out-Null
$path = Join-Path $shortcuts "$Title.lnk"

$shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($path)
$shortcut.TargetPath = $env:ComSpec
# The command goes through the environment, so that a token in it is not written to the shortcut.
$shortcut.Arguments = "/k title $Title & %FM_WINDOW_COMMAND%"
$shortcut.WorkingDirectory = $folderPath
$shortcut.IconLocation = (Resolve-Path (Join-Path $PSScriptRoot "../resources/fm.ico")).Path + ",0"
$shortcut.Save()

$env:FM_WINDOW_COMMAND = $Command
Start-Process $path
