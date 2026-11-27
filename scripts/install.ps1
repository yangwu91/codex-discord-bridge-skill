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
foreach ($name in @('private', 'state')) {
    $directory = [IO.Directory]::CreateDirectory((Join-Path $Destination $name))
    if ($directory.Attributes -band [IO.FileAttributes]::ReparsePoint) {
        throw "Expected a local directory at $($directory.FullName)"
    }
    $acl = New-Object Security.AccessControl.DirectorySecurity
    $acl.SetAccessRuleProtection($true, $false)
    $inherit = [Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [Security.AccessControl.InheritanceFlags]::ObjectInherit
    $rule = [Security.AccessControl.FileSystemAccessRule]::new(
        $identity, [Security.AccessControl.FileSystemRights]::FullControl, $inherit,
        [Security.AccessControl.PropagationFlags]::None, [Security.AccessControl.AccessControlType]::Allow
    )
    $acl.AddAccessRule($rule)
    Set-Acl -LiteralPath $directory.FullName -AclObject $acl
}

foreach ($name in $sources.Keys) {
    $source = $sources[$name]
    $target = Join-Path $Destination $name
    $temporary = "$target.$([Guid]::NewGuid()).tmp"
    try {
        [IO.File]::Copy($source, $temporary)
        if ([IO.File]::Exists($target)) {
            [IO.File]::Replace($temporary, $target, $null)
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
