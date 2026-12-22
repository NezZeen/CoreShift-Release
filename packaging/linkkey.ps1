# Dot-sourced by the build scripts: puts CoreShift's secret keys for
# encrypted links (coreshift://crypt/…) and subscription bodies into a build.
#
#   . "$PSScriptRoot\..\linkkey.ps1"
#   $ldflags = "-s -w -X ... $(LinkKeyLdflag)"
#
# The identities are read from the CORESHIFT_LINK_IDENTITIES variable
# (comma-separated; for CI) or else from %USERPROFILE%\.coreshift\link-identity.txt,
# one per line, made by `coreshift-release linkkey init`. They go into the
# binary through the linker (-X coreshift/engine/internal/linkkey.identities)
# and nowhere else: not into the repository, not into a file, not into the
# output of this script. Without a key the build still works; it just cannot
# open such links and says so.
function LinkKeyIdentities {
    $raw = $env:CORESHIFT_LINK_IDENTITIES
    if (-not $raw) {
        $file = Join-Path $env:USERPROFILE '.coreshift\link-identity.txt'
        if (Test-Path $file) {
            $raw = ((Get-Content $file) | Where-Object { $_ -match '^AGE-SECRET-KEY-(PQ-)?1' } | ForEach-Object { $_.Trim() }) -join ','
        }
    }
    return $raw
}

# The linker flag, with a leading space, or '' when there is no key.
function LinkKeyLdflag {
    $raw = LinkKeyIdentities
    if (-not $raw) {
        Write-Warning 'no link key (~\.coreshift\link-identity.txt): this build cannot open coreshift://crypt/ links or encrypted subscriptions'
        return ''
    }
    return " -X coreshift/engine/internal/linkkey.identities=$raw"
}
