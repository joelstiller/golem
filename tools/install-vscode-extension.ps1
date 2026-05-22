$src = Join-Path $PSScriptRoot "vscode-golem-gs"
$dest = Join-Path $env:USERPROFILE ".vscode\extensions\golem-vscode-golem-gs-0.1.0"

Copy-Item -Recurse -Force $src $dest
Write-Output "Installed to $dest"
Write-Output "Reload VS Code (Ctrl+Shift+P -> Reload Window) if it was already running."
