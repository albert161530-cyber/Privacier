# Called only after publication succeeds. 20 means keep using the new folder.
param([Parameter(Mandatory=$true)][ValidatePattern('^Privacier-new-[0-9]{1,5}-[0-9]{1,5}$')][string]$Stage)
$ErrorActionPreference = 'Stop'
$dist = Join-Path (Split-Path -Parent $PSScriptRoot) 'dist'
$root = Join-Path $dist 'Privacier'
$new = Join-Path $dist $Stage

function Assert-BuildDirectory([string]$Path) {
    $item = Get-Item -LiteralPath $Path -Force
    if (!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Unexpected build output path $Path"
    }
}

function Move-BuildDirectory([string]$Path, [string]$Name) {
    for ($n=0; $n -lt 5; $n++) {
        Assert-BuildDirectory $Path
        if (Test-Path -LiteralPath (Join-Path $dist $Name)) { return $false }
        try {
            Rename-Item -LiteralPath $Path -NewName $Name -ErrorAction Stop
            return $true
        } catch {
            if ($n -eq 4) {
                Write-Host "Folder still busy. $($_.Exception.Message)"
                return $false
            }
            Start-Sleep -Milliseconds (250 * ($n + 1))
        }
    }
}

Assert-BuildDirectory $dist
Assert-BuildDirectory $new
foreach ($name in @('Privacier.exe','data\directory.json','locales\languages.json')) {
    $file = Get-Item -LiteralPath (Join-Path $new $name) -Force
    if ($file.PSIsContainer -or $file.Length -eq 0 -or ($file.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Invalid new publication file $name"
    }
}

$saved = $null
if (Test-Path -LiteralPath $root) {
    Assert-BuildDirectory $root
    # Only the new tree needs a complete bundle. An interrupted publish may
    # have left just a few DLLs, resource directories or a zero-byte EXE.
    $items = @(Get-ChildItem -LiteralPath $root -Force)
    foreach ($item in $items) {
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            throw "Linked output entry $($item.Name)"
        }
        if ($item.Name -in @('settings.json','snapshot.json','logs','cache','pending-python.json','relay-state.json','tor-data','tor-node-data','components','current-app.json','pending-app.json','versions','Privacier.install','Uninstall.exe','tunnel-guid.json','before-import.json','restored-python.json')) {
            throw 'Portable user data detected. The previous output was left untouched.'
        }
    }
    $known = @($items | Where-Object { $_.Name -in @('Privacier.exe','Privacier.dll','tsc-engine.exe','data','locales','privacier-wfp.dll','onionshare','coreclr.dll','clrjit.dll','D3DCompiler_47_cor3.dll','PresentationNative_cor3.dll','PenImc_cor3.dll','wpfgfx_cor3.dll','vcruntime140_cor3.dll') })
    if ($items.Count -and !$known.Count) {
        Write-Host "Existing output left in place. Using dist\$Stage for this build."
        exit 20
    }
    # Windows may allow a parent rename even while its EXE is mapped. Probe
    # the old file without truncating it or terminating whoever is using it.
    $previousExe = Join-Path $root 'Privacier.exe'
    if (Test-Path -LiteralPath $previousExe -PathType Leaf) {
        try {
            $probe = [IO.File]::Open($previousExe, [IO.FileMode]::Open, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
            $probe.Dispose()
        } catch {
            Write-Host "Privacier.exe is busy or read-only. Previous output left in place. Using dist\$Stage."
            exit 20
        }
    }
    $saved = 'Privacier-build-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fffffff')
    if (!(Move-BuildDirectory $root $saved)) {
        Write-Host "Previous output left in place. Using dist\$Stage for this build."
        exit 20
    }
    Write-Host "Previous build retained in dist\$saved"
}
if (!(Move-BuildDirectory $new 'Privacier')) {
    if ($saved -and !(Test-Path -LiteralPath $root)) {
        $null = Move-BuildDirectory (Join-Path $dist $saved) 'Privacier'
    }
    Assert-BuildDirectory $new
    Write-Host "Using dist\$Stage for this build."
    exit 20
}
exit 0
