$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$root = Split-Path -Parent $PSScriptRoot
$cache = Join-Path $root 'dist\onionshare-cache'
$boot = Join-Path $root 'dist\onionshare-build-python'
$dest = Join-Path $root 'dist\Privacier\onionshare'
New-Item -ItemType Directory -Force -Path $cache | Out-Null
$archives = Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot 'runtime.lock.json') | ConvertFrom-Json
$python = $archives[0]
$file = Join-Path $cache $python.file
if (!(Test-Path $file)) { Invoke-WebRequest -UseBasicParsing -Uri $python.url -OutFile $file }
if ((Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash -ne $python.sha256) { throw 'Invalid Python runtime digest' }
Expand-Archive -LiteralPath $file -DestinationPath $boot -Force
& (Join-Path $boot 'python.exe') -I -B (Join-Path $PSScriptRoot 'package.py') $dest $cache
if ($LASTEXITCODE -ne 0) { throw 'OnionShare packaging failed' }
& (Join-Path $dest 'python.exe') -I -B (Join-Path $dest 'worker.py') --self-test
if ($LASTEXITCODE -ne 0) { throw 'OnionShare self-test failed' }
