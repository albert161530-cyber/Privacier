# Windows PowerShell 5.1. Only the opt-in Compile.cmd path uses this helper.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$pf86 = [Environment]::GetFolderPath('ProgramFilesX86')
$vswhere = Join-Path $pf86 'Microsoft Visual Studio\Installer\vswhere.exe'
$vc = 'Microsoft.VisualStudio.Component.VC.Tools.x86.x64'
$sdk = 'Microsoft.VisualStudio.Component.Windows11SDK.26100'

function Show-BuildSpace {
    Get-PSDrive -PSProvider FileSystem | Where-Object { $null -ne $_.Free } |
        ForEach-Object { Write-Host ('{0}  {1:N1} GB free' -f $_.Root, ($_.Free / 1GB)) }
    Write-Host "Temporary folder $env:TEMP"
}

function Test-BuildSDK {
    $kits = Join-Path $pf86 'Windows Kits\10'
    $key = 'HKLM:\SOFTWARE\Microsoft\Windows Kits\Installed Roots'
    $registered = (Get-ItemProperty -LiteralPath $key -Name KitsRoot10 -ErrorAction SilentlyContinue).KitsRoot10
    if ($registered) { $kits = $registered }
    $versions = Get-ChildItem -LiteralPath (Join-Path $kits 'Include') -Directory -ErrorAction SilentlyContinue
    foreach ($v in $versions) {
        if ((Test-Path -LiteralPath (Join-Path $v.FullName 'um\fwpmu.h')) -and
            (Test-Path -LiteralPath (Join-Path $kits "Lib\$($v.Name)\um\x64\fwpuclnt.lib")) -and
            (Test-Path -LiteralPath (Join-Path $kits "Lib\$($v.Name)\ucrt\x64\libucrt.lib"))) { return $true }
    }
    return $false
}

function Test-BuildCompiler {
    if (!(Test-Path -LiteralPath $vswhere)) { return $false }
    $dir = & $vswhere -latest -products '*' -requires $vc -property installationPath
    if ($LASTEXITCODE -ne 0 -or !$dir) { return $false }
    $hasEnv = Test-Path -LiteralPath (Join-Path $dir 'VC\Auxiliary\Build\vcvars64.bat')
    $hasCompiler = Test-Path -Path (Join-Path $dir 'VC\Tools\MSVC\*\bin\Hostx64\x64\cl.exe')
    return ($hasEnv -and $hasCompiler)
}

function Install-BuildCompiler {
    $previous = $null
    if (Test-Path -LiteralPath $vswhere) {
        # Include an unfinished installation from an earlier disk-full failure.
        $previous = & $vswhere -products Microsoft.VisualStudio.Product.BuildTools -version '[17.0,18.0)' -all -latest -property installationPath
        if ($LASTEXITCODE -ne 0) { throw 'Visual Studio Installer query failed.' }
    }

    $work = Join-Path ([IO.Path]::GetTempPath()) ('Privacier-VS-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $work -ErrorAction Stop | Out-Null
    $exe = Join-Path $work 'vs_BuildTools.exe'
    try {
        Write-Host 'Downloading the Microsoft C++ Build Tools installer...'
        [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
        Invoke-WebRequest -UseBasicParsing -Uri 'https://aka.ms/vs/17/release/vs_BuildTools.exe' -OutFile $exe
        $sig = Get-AuthenticodeSignature -LiteralPath $exe
        if ($sig.Status -ne 'Valid' -or $sig.SignerCertificate.GetNameInfo('SimpleName', $false) -ne 'Microsoft Corporation') {
            throw 'Microsoft signature validation failed. The installer was skipped.'
        }
        $options = @('--wait','--passive','--norestart','--nocache','--add','Microsoft.VisualStudio.Workload.VCTools','--add',$vc)
        if (!(Test-BuildSDK)) { $options += @('--add',$sdk) }
        if ($previous) {
            Write-Host "Completing Build Tools 2022 in $previous"
            $options = @('modify','--installPath',('"' + $previous + '"'),'--channelId','VisualStudio.17.Release') + $options
        }
        $process = Start-Process -FilePath $exe -ArgumentList ($options -join ' ') -WorkingDirectory $work -Verb RunAs -Wait -PassThru
        $code = $process.ExitCode
        if ($code -in @(3010,1641)) { throw 'Restart Windows as requested by the installer, then run Compile.cmd again.' }
        if ($code -in @(-2147024784,2147942512,112)) {
            Show-BuildSpace
            throw 'Free space on the installation and temporary drives, then run Compile.cmd again.'
        }
        if ($code -ne 0) { throw "Visual Studio Build Tools returned $code. See dd_* logs in $env:TEMP." }
    } finally {
        if (Test-Path -LiteralPath $exe) { Remove-Item -LiteralPath $exe -Force -ErrorAction SilentlyContinue }
        try { [IO.Directory]::Delete($work, $false) } catch { Write-Verbose "Retained the temporary directory $work" }
    }
}

try {
    Show-BuildSpace
    if (!(Test-BuildCompiler) -or !(Test-BuildSDK)) { Install-BuildCompiler }
    if (!(Test-BuildCompiler)) { throw 'Missing x64 C++ compiler. Check Visual Studio Installer.' }
    if (!(Test-BuildSDK)) { throw 'Missing Windows 10 or 11 SDK for x64. Check Visual Studio Installer.' }
    Write-Host 'C++ compiler and Windows SDK ready.'
    exit 0
} catch {
    Write-Host $_.Exception.Message -ForegroundColor Red
    exit 1
}
