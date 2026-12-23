# Packs the app into the .zip of a release, and writes the text of the release from CHANGELOG.md.
param([string]$Exe, [string]$Out, [string]$Version, [string]$Notes)
$ErrorActionPreference = "Stop"
$real = (Get-Item $Exe).VersionInfo.ProductVersion
if (-not $Version) { $Version = (Get-Content winres/winres.json -Raw | ConvertFrom-Json).RT_VERSION."#1"."0000".info."0409".ProductVersion }
if ($real -ne $Version) { throw "the app says it is $real, not $Version. Run go-winres again" }
if (-not $Notes) {
  $m = [regex]::Match((Get-Content CHANGELOG.md -Raw), "(?ms)^## $([regex]::Escape($Version))\r?\n(.*?)(?=^## |\z)")
  $Notes = $m.Groups[1].Value.Trim()
  if (-not $Notes) { throw "CHANGELOG.md says nothing about $Version" }
}
$dir = Join-Path $Out "ZZZ Mod Configurator"
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item $Exe, README.md, THIRD-PARTY-LICENSES.txt $dir
Compress-Archive -Force $dir (Join-Path $Out "ZZZ-Mod-Configurator-$Version.zip")
@"
$Notes

## Download

If you have version 2.7.0 or newer, the app updates itself. Otherwise:

1. Download **ZZZ-Mod-Configurator-$Version.zip** below. The "Source code" files are only for building the app yourself.
2. Unpack it into a folder of its own, not in ``Program Files``. The app keeps its settings, backups and XXMI there. If you have an older version, close it and only replace its ``ZZZ Mod Configurator.exe``.
3. Open ``ZZZ Mod Configurator.exe``. The first time, press **Set up XXMI**. To only edit the mods of another manager, paste its path in Settings instead.

For 64-bit Windows 10 and 11. The app is not signed, so Windows may say it does not know it.

This is a fan project. It is not connected to HoYoverse, GameBanana or the makers of XXMI. Using mods is at your own risk.
"@ | Set-Content (Join-Path $Out "notes.md")
"Packed $Version"
