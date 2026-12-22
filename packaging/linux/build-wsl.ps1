# Builds the Linux packages from Windows, inside WSL: a clean clone of
# -Ref (a tag such as v0.7.0, or a branch) in the distribution's own file
# system, then packaging/linux/build.sh there. The packages land in
# -OutDir (default dist\linux):
#
#   powershell -ExecutionPolicy Bypass -File packaging\linux\build-wsl.ps1 -Ref v0.7.0
#
# The distribution (-Distro, default Ubuntu-24.04) needs Go, Flutter and
# the build tools of packaging/linux/README.md; packaging\release.ps1 calls
# this script for the Linux part of a release. Cores come from
# engine\testdata\bin\linux-amd64 when it holds them, else from
# /root/coreshift-cores/linux-amd64 in the distribution, downloaded there
# the first time and again when it is over a week old: a cache filled once
# kept shipping the cores of its day release after release.
param(
    [Parameter(Mandatory = $true)][string]$Ref,
    [string]$Distro = 'Ubuntu-24.04',
    [string]$OutDir
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
if (-not $OutDir) { $OutDir = Join-Path $root 'dist\linux' }
New-Item -ItemType Directory $OutDir -Force | Out-Null

# The distribution must be there: a missing one would make wsl.exe print a
# hint in UTF-16 and return, which reads as a failed build much later.
if (-not (Get-Command wsl.exe -ErrorAction SilentlyContinue)) {
    throw 'WSL is not installed: the Linux packages are built in WSL (or pass -NoLinux to release.ps1)'
}
$env:WSL_UTF8 = '1'
$distros = (wsl.exe -l -q) | ForEach-Object { $_.Trim([char]0, ' ') } | Where-Object { $_ }
if ($distros -notcontains $Distro) {
    throw "WSL distribution $Distro not found (have: $($distros -join ', ')); install it or pass -NoLinux to release.ps1"
}
# Woken first, and again when its VM times out starting
# (Wsl/Service/CreateInstance/CreateVm/ERROR_TIMEOUT): that happens now and
# then and would otherwise fail a release at its end.
foreach ($try in 1..3) {
    wsl.exe -d $Distro -- true
    if ($LASTEXITCODE -eq 0) { break }
    if ($try -eq 3) { throw "WSL $Distro does not start (exit code $LASTEXITCODE)" }
    Write-Warning "WSL $Distro did not start (exit code $LASTEXITCODE); trying again"
    Start-Sleep -Seconds 10
}

function WslPath([string]$p) {
    $full = (Resolve-Path $p).Path
    '/mnt/' + $full.Substring(0, 1).ToLower() + $full.Substring(2).Replace('\', '/')
}

# Clone from the repository itself (.git), which also works from a worktree.
Push-Location $root
try { $gitDir = (Resolve-Path (git rev-parse --git-common-dir).Trim()).Path } finally { Pop-Location }
# Cores: engine\testdata\bin\linux-amd64 when it holds them; else a cache
# in the distribution (/root/coreshift-cores), filled with the latest
# releases the first time, so a release does not hang on GitHub's speed.
$cores = Join-Path $root 'engine\testdata\bin\linux-amd64'
$haveCores = (Test-Path "$cores\xray") -and (Test-Path "$cores\sing-box") -and (Test-Path "$cores\mihomo")
$coresDir = if ($haveCores) { WslPath $cores } else { '/root/coreshift-cores/linux-amd64' }

# Through a script file: quotes and pipes do not survive the way from
# Windows PowerShell through wsl.exe to bash.
$script = @"
set -euo pipefail
# wsl.exe starts in the Windows folder this runs from. In a worktree its
# .git file names a Windows path, which git in WSL cannot follow and
# then refuses every command there, "git config --global" too.
cd /
# One folder per build: two builds at once (two worktrees) must not
# delete each other's clone.
work=/root/coreshift-release-build-$PID
rm -rf "`$work"
# The repository on the Windows disk belongs to another user as WSL sees
# it; git refuses to read it unless told it is safe.
git config --global --get-all safe.directory | grep -qx '$(WslPath $gitDir)' ||
	git config --global --add safe.directory '$(WslPath $gitDir)'
git -c advice.detachedHead=false clone -q --branch '$Ref' '$(WslPath $gitDir)' "`$work"
cd "`$work"
cores='$coresDir'
if [ ! -x "`$cores/xray" ] || [ ! -x "`$cores/sing-box" ] || [ ! -x "`$cores/mihomo" ] ||
	[ -n "`$(find "`$cores" -maxdepth 1 -name xray -mtime +6)" ]; then
	(cd engine && go run ./cmd/coreshiftd cores fetch -dir "`$cores")
fi
packaging/linux/build.sh --cores "`$cores" --out "`$work/dist"
cp "`$work"/dist/coreshift[-_]* '$(WslPath $OutDir)/'
rm -rf "`$work"
"@
# CoreShift's key for encrypted links goes to the build in the environment
# (WSLENV), never into a file or the repository.
. "$PSScriptRoot\..\linkkey.ps1"
$linkIds = LinkKeyIdentities
$oldWslEnv = $env:WSLENV
if ($linkIds) {
    $env:CORESHIFT_LINK_IDENTITIES = $linkIds
    $env:WSLENV = if ($oldWslEnv) { "$oldWslEnv`:CORESHIFT_LINK_IDENTITIES" } else { 'CORESHIFT_LINK_IDENTITIES' }
}
$tmp = Join-Path $env:TEMP "coreshift-build-linux-$PID.sh"
[IO.File]::WriteAllText($tmp, $script.Replace("`r`n", "`n"), (New-Object Text.UTF8Encoding $false))
try {
    # Tools in WSL write progress and notes to stderr; under "Stop" Windows
    # PowerShell turns the first such line into a terminating error (it did
    # with git's "switching to <tag>" note). The exit code decides instead.
    $ErrorActionPreference = 'Continue'
    wsl.exe -d $Distro -u root -- bash -l (WslPath $tmp) 2>&1 | ForEach-Object { "$_" }
    $code = $LASTEXITCODE
    $ErrorActionPreference = 'Stop'
    if ($code -ne 0) { throw "the Linux build in WSL $Distro failed (exit code $code)" }
} finally {
    Remove-Item $tmp -ErrorAction SilentlyContinue
    if ($linkIds) { $env:WSLENV = $oldWslEnv; Remove-Item Env:\CORESHIFT_LINK_IDENTITIES -ErrorAction SilentlyContinue }
}
Get-ChildItem $OutDir -Filter 'coreshift*' | ForEach-Object { Write-Host "  $($_.FullName)" }
