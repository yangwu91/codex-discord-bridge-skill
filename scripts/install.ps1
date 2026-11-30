#requires -Version 5.1
param(
    [string]$Destination = (Join-Path $HOME '.agents/skills/codex-discord')
)

$ErrorActionPreference = 'Stop'
$Destination = [IO.Path]::GetFullPath($Destination)
$binary = 'bin/codex-discord-bridge.exe'
$sources = [ordered]@{
    $binary = (Join-Path $PSScriptRoot $binary)
    'SKILL.md' = (Join-Path $PSScriptRoot 'SKILL.md')
    'config.example.json' = (Join-Path $PSScriptRoot 'config.example.json')
}
if (!(Test-Path -LiteralPath ($sources[$binary]) -PathType Leaf)) {
    $binDir = Join-Path $PSScriptRoot 'bin'
    if (Test-Path -LiteralPath $binDir -PathType Container) {
        $candidates = @(Get-ChildItem -LiteralPath $binDir -File -Filter 'codex-discord-bridge-windows-amd64-v*.exe')
        if ($candidates.Count -eq 1) {
            $sources[$binary] = $candidates[0].FullName
        }
    }
}
foreach ($source in $sources.Values) {
    if (!(Test-Path -LiteralPath $source -PathType Leaf)) {
        throw 'Run install.ps1 from the extracted Windows x64 release package.'
    }
}

[void][IO.Directory]::CreateDirectory((Join-Path $Destination 'bin'))
$identity = [Security.Principal.WindowsIdentity]::GetCurrent().User
$access = [Security.AccessControl.AccessControlSections]::Access
$privateDacl = "D:P(A;OICI;FA;;;$identity)"
foreach ($name in @('private', 'state')) {
    $directory = [IO.Directory]::CreateDirectory((Join-Path $Destination $name))
    if ($directory.Attributes -band [IO.FileAttributes]::ReparsePoint) {
        throw "Expected a local directory at $($directory.FullName)"
    }
    $current = Get-Acl -LiteralPath $directory.FullName
    $required = [Security.AccessControl.DirectorySecurity]::new()
    $required.SetSecurityDescriptorSddlForm($privateDacl, $access)
    # Automatic inheritance flags may differ even when the protected DACL grants identical access.
    $currentRules = $current.GetSecurityDescriptorSddlForm($access) -replace '^D:[^(]*'
    $requiredRules = $required.GetSecurityDescriptorSddlForm($access) -replace '^D:[^(]*'
    if ($current.AreAccessRulesProtected -and $currentRules -ceq $requiredRules) {
        continue
    }

    # Persist only the DACL so this does not require permission to change the SACL.
    if ($PSVersionTable.PSEdition -eq 'Desktop') {
        $directory.SetAccessControl($required)
    } else {
        [IO.FileSystemAclExtensions]::SetAccessControl($directory, $required)
    }
}

foreach ($name in $sources.Keys) {
    $source = $sources[$name]
    $target = Join-Path $Destination $name
    $temporary = "$target.$([Guid]::NewGuid()).tmp"
    try {
        [IO.File]::Copy($source, $temporary)
        if ([IO.File]::Exists($target)) {
            [IO.File]::Replace($temporary, $target, [System.Management.Automation.Language.NullString]::Value)
        } else {
            [IO.File]::Move($temporary, $target)
        }
    } finally {
        [IO.File]::Delete($temporary)
    }
}

$config = Join-Path $Destination 'config.json'
if (![IO.File]::Exists($config)) {
    try {
        [IO.File]::Copy((Join-Path $Destination 'config.example.json'), $config)
    } catch [IO.IOException] {
        if (![IO.File]::Exists($config)) { throw }
    }
}

Write-Output "Installed Codex Discord Bridge at $Destination"
