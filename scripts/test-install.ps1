#requires -Version 5.1
$ErrorActionPreference = 'Stop'

function Assert-PrivateDirectory([string]$Path) {
    $acl = Get-Acl -LiteralPath $Path
    $rules = $acl.GetAccessRules($true, $true, [Security.Principal.SecurityIdentifier])
    $inheritance = [Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [Security.AccessControl.InheritanceFlags]::ObjectInherit
    if (!$acl.AreAccessRulesProtected -or $rules.Count -ne 1 -or
        $rules[0].IdentityReference -ne [Security.Principal.WindowsIdentity]::GetCurrent().User -or
        $rules[0].AccessControlType -ne [Security.AccessControl.AccessControlType]::Allow -or
        $rules[0].FileSystemRights -ne [Security.AccessControl.FileSystemRights]::FullControl -or
        $rules[0].InheritanceFlags -ne $inheritance -or
        $rules[0].PropagationFlags -ne [Security.AccessControl.PropagationFlags]::None -or $rules[0].IsInherited) {
        throw "Unexpected directory access rules at $Path"
    }
    $acl.GetSecurityDescriptorSddlForm([Security.AccessControl.AccessControlSections]::Access)
}

$root = Join-Path ([IO.Path]::GetTempPath()) "bridge installer test $([Guid]::NewGuid())"
$package = Join-Path $root 'package'
$destination = Join-Path $root 'destination'
$installedFiles = [ordered]@{
    'bin/codex-discord-bridge-windows-amd64-v0.0.0-test.exe' = 'bin/codex-discord-bridge.exe'
    'SKILL.md' = 'SKILL.md'
    'config.example.json' = 'config.example.json'
}
$savedFiles = @{
    'config.json' = '{"guild_id":"100","channel_id":"200"}'
    'private/credentials.json' = '{"bot_token":"test-token"}'
    'state/runtime.json' = '{"bot_id":"300"}'
}

try {
    [void][IO.Directory]::CreateDirectory((Join-Path $package 'bin'))
    Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'install.ps1') -Destination $package
    $installer = Join-Path $package 'install.ps1'
    foreach ($name in $installedFiles.Keys) {
        [IO.File]::WriteAllText((Join-Path $package $name), 'first package')
    }
    & $installer -Destination $destination
    foreach ($name in $savedFiles.Keys) {
        [IO.File]::WriteAllText((Join-Path $destination $name), $savedFiles[$name])
    }
    $private = Join-Path $destination 'private'
    $state = Join-Path $destination 'state'
    $privateAcl = Assert-PrivateDirectory $private
    $stateAcl = Assert-PrivateDirectory $state

    & $installer -Destination $destination
    if ((Assert-PrivateDirectory $private) -cne $privateAcl -or (Assert-PrivateDirectory $state) -cne $stateAcl) {
        throw 'Reinstall changed a compliant DACL.'
    }

    foreach ($name in $installedFiles.Keys) {
        [IO.File]::WriteAllText((Join-Path $package $name), 'updated package')
    }
    & icacls.exe $private /grant '*S-1-1-0:(OI)(CI)R'
    if ($LASTEXITCODE -ne 0) { throw 'Could not create the legacy ACL fixture.' }
    & $installer -Destination $destination
    [void](Assert-PrivateDirectory $private)
    [void](Assert-PrivateDirectory $state)
    foreach ($name in $installedFiles.Values) {
        if ([IO.File]::ReadAllText((Join-Path $destination $name)) -cne 'updated package') {
            throw "Upgrade did not replace $name"
        }
    }
    foreach ($name in $savedFiles.Keys) {
        if ([IO.File]::ReadAllText((Join-Path $destination $name)) -cne $savedFiles[$name]) {
            throw "Upgrade changed $name"
        }
    }
    if (Get-ChildItem -LiteralPath $destination -Recurse -Filter '*.tmp' -File) {
        throw 'Installation left temporary files.'
    }
    Write-Output "First install, reinstall and upgrade passed on PowerShell $($PSVersionTable.PSVersion)."
} finally {
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
}
