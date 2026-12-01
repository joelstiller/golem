# Builds the Linux release tarball in Docker and drops it in build\linux\.
# Requires Docker Desktop to be running. Usage, from anywhere:
#
#   .\tools\build-linux.ps1
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$out  = Join-Path $root 'build\linux'

docker build -f (Join-Path $PSScriptRoot 'linux-build\Dockerfile') --output $out $root
if ($LASTEXITCODE -ne 0) { throw "docker build failed" }

Get-ChildItem $out -Filter *.tar.gz | ForEach-Object { Write-Output "Built $($_.FullName)" }
