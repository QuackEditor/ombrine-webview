# Ombrine installer for Windows 10 and 11, served at
# https://ombrine.org/install.ps1. In PowerShell:
#
#   irm https://ombrine.org/install.ps1 | iex
#
# Downloads the latest release from GitHub and checks its size and
# SHA-256 against the release list on ombrine.org (a second host: a file
# changed on GitHub alone is caught), then installs it for the current
# user, without administrator rights:
#
# - x64 PCs: runs the official setup silently (setup.exe /S), which
#   installs into %LOCALAPPDATA%\Programs\Ombrine, adds Ombrine to the
#   Start menu, Default apps and Settings > Apps.
# - ARM PCs (no setup yet): unpacks the arm64 ZIP into the same folder
#   and adds the same Start menu shortcut, Default apps registration and
#   an uninstaller.
#
# Your profile (%LOCALAPPDATA%\Ombrine\User Data) is never touched. Run
# the command again to update; close Ombrine first. Nothing runs in the
# background and nothing updates itself.
#
# Licensed under the Apache License 2.0. Source:
# https://github.com/ombrine/ombrine/blob/main/website/static/install.ps1

& {
	Set-StrictMode -Version 2
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue'

	$Site = 'https://ombrine.org'
	$Repo = 'https://github.com/ombrine/ombrine'
	$Mark = '.ombrine-install'

	function Say([string]$m) { Write-Host "ombrine: $m" }
	function Fail([string]$m) { throw "ombrine: $m" }

	# Download Url to File, refusing more than Max bytes.
	function Get-Capped([string]$Url, [string]$File, [long]$Max) {
		$req = [System.Net.HttpWebRequest]::Create($Url)
		$req.UserAgent = 'ombrine-install'
		$req.AllowAutoRedirect = $true
		$req.Timeout = 60000
		$req.ReadWriteTimeout = 60000
		try { $resp = $req.GetResponse() } catch { Fail "could not download ${Url}: $($_.Exception.Message)" }
		try {
			if (-not $resp.ResponseUri.AbsoluteUri.StartsWith('https://')) { Fail "$Url was redirected away from HTTPS" }
			if ($resp.ContentLength -gt $Max) { Fail "$Url is larger than expected" }
			$in = $resp.GetResponseStream()
			$out = [System.IO.File]::Create($File)
			try {
				$buf = New-Object byte[] 65536
				[long]$total = 0
				while (($n = $in.Read($buf, 0, $buf.Length)) -gt 0) {
					$total += $n
					if ($total -gt $Max) { Fail "$Url is larger than expected" }
					$out.Write($buf, 0, $n)
				}
			} finally { $out.Close(); $in.Close() }
		} finally { $resp.Close() }
	}

	# Download a release file and check it against the release list.
	function Get-Checked($List, [string]$Version, [string]$Name, [string]$File) {
		$want = @($List.files | Where-Object { $_.name -ceq $Name })
		if ($want.Count -ne 1) { Fail "$Name is not in the release list of $Site" }
		[long]$size = $want[0].size
		[string]$hash = $want[0].sha256
		if ($size -le 0 -or $hash -notmatch '^[0-9a-f]{64}$') { Fail "bad entry for $Name in the release list" }
		Say "downloading $Name"
		Get-Capped "$Repo/releases/download/v$Version/$Name" $File $size
		$got = (Get-Item -LiteralPath $File).Length
		$gotHash = (Get-FileHash -LiteralPath $File -Algorithm SHA256).Hash.ToLowerInvariant()
		if ($got -ne $size -or $gotHash -ne $hash) { Fail "$Name does not match the release list of ${Site}: not installed" }
		Say 'checked: size and SHA-256 match the release list'
	}

	# Running copies of the installed browser block the update.
	function Assert-NotRunning([string]$Dir) {
		$exe = Join-Path $Dir 'ombrine.exe'
		$p = @(Get-Process -Name ombrine -ErrorAction SilentlyContinue | Where-Object {
			try { $_.Path -eq $exe } catch { $false }
		})
		if ($p.Count -gt 0) { Fail 'close Ombrine first, then run the command again' }
	}

	function Install-Setup($List, [string]$Version, [string]$Tmp, [string]$Dest) {
		$name = "ombrine-$Version-windows-amd64-setup.exe"
		$file = Join-Path $Tmp $name
		Get-Checked $List $Version $name $file
		Say 'running setup'
		$p = Start-Process -FilePath $file -ArgumentList '/S' -Wait -PassThru
		if ($p.ExitCode -ne 0) { Fail "setup failed (exit code $($p.ExitCode))" }
		if (-not (Test-Path -LiteralPath (Join-Path $Dest 'ombrine.exe'))) { Fail 'setup did not install ombrine.exe' }
	}

	function Set-Reg([string]$Key, [string]$Name, $Value, [string]$Type = 'String') {
		$path = "HKCU:\$Key"
		if (-not (Test-Path -LiteralPath $path)) { New-Item -Path $path -Force | Out-Null }
		if ($Name -eq '') {
			Set-Item -LiteralPath $path -Value $Value
		} else {
			New-ItemProperty -LiteralPath $path -Name $Name -Value $Value -PropertyType $Type -Force | Out-Null
		}
	}

	function Install-Zip($List, [string]$Version, [string]$Tmp, [string]$Dest) {
		# Replace only a folder this script made, or an empty one: a folder
		# made by setup (x64 under emulation) or by hand is left alone.
		if (Test-Path -LiteralPath $Dest) {
			$item = Get-Item -LiteralPath $Dest -Force
			if (-not $item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
				Fail "$Dest exists and is not an Ombrine install"
			}
			$hasMark = Test-Path -LiteralPath (Join-Path $Dest $Mark)
			$empty = @(Get-ChildItem -LiteralPath $Dest -Force).Count -eq 0
			if (-not $hasMark -and -not $empty) { Fail "$Dest exists and was not installed by this script: uninstall it first" }
		}
		$name = "ombrine-$Version-windows-arm64.zip"
		$file = Join-Path $Tmp $name
		Get-Checked $List $Version $name $file

		$parent = Split-Path -Parent $Dest
		New-Item -ItemType Directory -Path $parent -Force | Out-Null
		$stage = Join-Path $parent (".ombrine-new." + [guid]::NewGuid().ToString('N'))
		$old = Join-Path $parent (".ombrine-old." + [guid]::NewGuid().ToString('N'))
		$moved = $false
		try {
			Expand-Archive -LiteralPath $file -DestinationPath $stage
			if (-not (Test-Path -LiteralPath (Join-Path $stage 'ombrine.exe'))) { Fail 'the archive has no ombrine.exe' }
			New-Item -ItemType File -Path (Join-Path $stage $Mark) | Out-Null
			Set-Content -LiteralPath (Join-Path $stage 'uninstall.ps1') -Encoding UTF8 -Value $Uninstaller
			if (Test-Path -LiteralPath $Dest) {
				Move-Item -LiteralPath $Dest -Destination $old
				$moved = $true
			}
			Move-Item -LiteralPath $stage -Destination $Dest
			$moved = $false
		} catch {
			if ($moved -and -not (Test-Path -LiteralPath $Dest)) {
				try { Move-Item -LiteralPath $old -Destination $Dest; Say "kept your earlier install in $Dest" }
				catch { Say "your earlier install is in $old" ; $old = $null }
			}
			throw
		} finally {
			if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
			if ($old -and (Test-Path -LiteralPath $old)) { Remove-Item -LiteralPath $old -Recurse -Force }
		}

		# The same entries setup writes (scripts/windows.nsi).
		$exe = Join-Path $Dest 'ombrine.exe'
		$lnk = Join-Path ([Environment]::GetFolderPath('Programs')) 'Ombrine.lnk'
		$sh = New-Object -ComObject WScript.Shell
		$s = $sh.CreateShortcut($lnk)
		$s.TargetPath = $exe
		$s.WorkingDirectory = $Dest
		$s.Save()
		$arp = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\Ombrine'
		$caps = 'Software\Ombrine\Capabilities'
		$prog = 'Software\Classes\OmbrineURL'
		Set-Reg $arp 'DisplayName' 'Ombrine'
		Set-Reg $arp 'DisplayVersion' $Version
		Set-Reg $arp 'DisplayIcon' "`"$exe`",0"
		Set-Reg $arp 'InstallLocation' $Dest
		Set-Reg $arp 'UninstallString' ("powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"" + (Join-Path $Dest 'uninstall.ps1') + "`"")
		Set-Reg $arp 'NoModify' 1 'DWord'
		Set-Reg $arp 'NoRepair' 1 'DWord'
		Set-Reg $prog '' 'Ombrine URL'
		Set-Reg $prog 'URL Protocol' ''
		Set-Reg "$prog\DefaultIcon" '' "`"$exe`",0"
		Set-Reg "$prog\shell\open\command" '' "`"$exe`" -- `"%1`""
		Set-Reg $caps 'ApplicationName' 'Ombrine'
		Set-Reg $caps 'ApplicationDescription' 'Ombrine web browser'
		Set-Reg $caps 'ApplicationIcon' "`"$exe`",0"
		Set-Reg "$caps\URLAssociations" 'http' 'OmbrineURL'
		Set-Reg "$caps\URLAssociations" 'https' 'OmbrineURL'
		Set-Reg 'Software\RegisteredApplications' 'Ombrine' $caps
	}

	# Written next to an ARM install; Settings > Apps runs it.
	$Uninstaller = @'
# Removes an Ombrine install made by install.ps1 (your profile stays).
$ErrorActionPreference = 'Stop'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not (Test-Path -LiteralPath (Join-Path $dir '.ombrine-install'))) { throw 'not an Ombrine install made by install.ps1' }
if (@(Get-Process -Name ombrine -ErrorAction SilentlyContinue | Where-Object { try { $_.Path -eq (Join-Path $dir 'ombrine.exe') } catch { $false } }).Count -gt 0) { throw 'close Ombrine first' }
Remove-Item -LiteralPath (Join-Path ([Environment]::GetFolderPath('Programs')) 'Ombrine.lnk') -ErrorAction SilentlyContinue
Remove-ItemProperty -LiteralPath 'HKCU:\Software\RegisteredApplications' -Name 'Ombrine' -ErrorAction SilentlyContinue
foreach ($k in 'Software\Ombrine\Capabilities', 'Software\Classes\OmbrineURL', 'Software\Microsoft\Windows\CurrentVersion\Uninstall\Ombrine') {
	if (Test-Path -LiteralPath "HKCU:\$k") { Remove-Item -LiteralPath "HKCU:\$k" -Recurse -Force }
}
if ((Test-Path -LiteralPath 'HKCU:\Software\Ombrine') -and @(Get-ChildItem -LiteralPath 'HKCU:\Software\Ombrine').Count -eq 0) { Remove-Item -LiteralPath 'HKCU:\Software\Ombrine' }
Set-Location -LiteralPath $env:TEMP
Remove-Item -LiteralPath $dir -Recurse -Force
Write-Host 'Ombrine was removed. Your profile is in %LOCALAPPDATA%\Ombrine.'
'@

	if ([Environment]::OSVersion.Version.Major -lt 10) { Fail 'Ombrine needs Windows 10 or later' }
	# GitHub and ombrine.org need TLS 1.2 (Windows PowerShell 5.1 may
	# default to older protocols).
	[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

	$arch = $null
	try { $arch = [string][System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture } catch { }
	if (-not $arch) {
		$arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
	}
	switch -regex ($arch) {
		'^(X64|AMD64)$' { $arch = 'amd64' }
		'^(Arm64|ARM64)$' { $arch = 'arm64' }
		default { Fail "no Windows build for $arch (x64 and ARM64 only)" }
	}

	$local = [Environment]::GetFolderPath('LocalApplicationData')
	if (-not $local -or -not [IO.Path]::IsPathRooted($local)) { Fail 'cannot find your local application data folder' }
	$dest = Join-Path $local 'Programs\Ombrine'

	$tmp = Join-Path ([IO.Path]::GetTempPath()) ('ombrine-install.' + [guid]::NewGuid().ToString('N'))
	New-Item -ItemType Directory -Path $tmp | Out-Null
	try {
		$listFile = Join-Path $tmp 'release.json'
		Get-Capped "$Site/release.json" $listFile 65536
		$list = Get-Content -LiteralPath $listFile -Raw -Encoding UTF8 | ConvertFrom-Json
		[string]$version = $list.latest
		if ($version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') { Fail "bad version '$version' in the release list" }
		$exp = [string]$list.expires
		if ($exp -match '^\d{4}-\d{2}-\d{2}$' -and [DateTime]::UtcNow.ToString('yyyy-MM-dd') -gt $exp) {
			Say "warning: the release list expired on $exp; check $Site for news"
		}
		Assert-NotRunning $dest
		if ($arch -eq 'amd64') {
			Install-Setup $list $version $tmp $dest
		} else {
			Install-Zip $list $version $tmp $dest
		}
	} finally {
		Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
	}
	Say "installed Ombrine $version in $dest"
	Say 'start it from the Start menu; set it as your browser in Settings > Apps > Default apps'
}
