& {
    $ErrorActionPreference = 'Stop'
    # Windows PowerShell 5.1 downloads many times slower while it draws progress.
    $ProgressPreference = 'SilentlyContinue'
    $Repo = 'hyperion-cs/appleseum'
    $ReleaseType = if ($env:APPLESEUM_RELEASE_TYPE) { $env:APPLESEUM_RELEASE_TYPE } else { 'prod' }
    if (@('prod', 'dev') -cnotcontains $ReleaseType) { throw 'APPLESEUM_RELEASE_TYPE must be prod or dev' }
    $AddPath = if ([string]::IsNullOrEmpty($env:APPLESEUM_ADD_PATH)) { '1' } else { $env:APPLESEUM_ADD_PATH }
    if (@('0', '1') -cnotcontains $AddPath) { throw 'APPLESEUM_ADD_PATH must be 0 or 1' }
    if ($env:OS -ne 'Windows_NT') { throw 'This installer requires Windows' }
    $Arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    # Windows 11 on ARM64 runs the AMD64 build through emulation.
    if ($Arch -notin 'AMD64', 'ARM64') { throw "Unsupported Windows architecture: $Arch (requires AMD64 or ARM64)" }
    $AppDir = if ($env:APPLESEUM_INSTALL_DIR) { $env:APPLESEUM_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Appleseum' }
    $AppDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($AppDir)
    $Destination = Join-Path $AppDir 'appleseum.exe'
    if (Test-Path -LiteralPath $Destination -PathType Container) {
        throw "The executable path is not a file: $Destination"
    }
    # Installation only replaces the executable. The server migrates its data on startup.
    $Updating = Test-Path -LiteralPath $Destination
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $Target = 'windows-amd64'
    $VersionPattern = 'v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*)?'
    $ReleasesUrl = "https://github.com/$Repo/releases"
    $SumsUrl = "$ReleasesUrl/latest/download/SHA256SUMS"
    $Selected = $null
    if ($ReleaseType -ceq 'dev') {
        $ApiUrl = "https://api.github.com/repos/$Repo/releases"
        $Headers = @{ Accept = 'application/vnd.github+json' }
        $PageSize = 100
        for ($Page = 1; ; $Page++) {
            $Releases = Invoke-RestMethod -UseBasicParsing -Headers $Headers -Uri "${ApiUrl}?per_page=$PageSize&page=$Page"
            foreach ($Release in $Releases) {
                if ($Release.draft -or -not $Release.prerelease -or -not $Release.published_at) { continue }
                $Tag = [regex]::Match([string]$Release.tag_name, "\Aappleseum-dev-($VersionPattern)\z")
                if (-not $Tag.Success) { continue }

                $Published = [DateTimeOffset]$Release.published_at
                $Id = [long]$Release.id
                if ($Selected -and ($Published -lt $Selected.Published -or ($Published -eq $Selected.Published -and $Id -le $Selected.Id))) {
                    continue
                }

                $Name = "appleseum-$($Tag.Groups[1].Value)-$Target.zip"
                $UploadedNames = $Release.assets | Where-Object { $_.state -ceq 'uploaded' } | Select-Object -ExpandProperty name
                if ($UploadedNames -cnotcontains 'SHA256SUMS' -or $UploadedNames -cnotcontains $Name) { continue }

                $Selected = [pscustomobject]@{ Tag = $Tag.Value; Archive = $Name; Published = $Published; Id = $Id }
            }
            if ($Releases.Count -lt $PageSize) { break }
        }

        if (-not $Selected) { throw "No installable dev release found for $Target" }
        $SumsUrl = "$ReleasesUrl/download/$($Selected.Tag)/SHA256SUMS"
    }

    $TmpDir = Join-Path ([IO.Path]::GetTempPath()) ('appleseum-install-' + [guid]::NewGuid().ToString('N'))
    $Staged = Join-Path $AppDir ('appleseum-install-' + [guid]::NewGuid().ToString('N') + '.tmp')
    New-Item -ItemType Directory -Path $TmpDir | Out-Null
    try {
        $Sums = Join-Path $TmpDir 'SHA256SUMS'
        Invoke-WebRequest -UseBasicParsing -Uri $SumsUrl -OutFile $Sums
        $ArchivePattern = if ($Selected) { [regex]::Escape($Selected.Archive) } else { "(?<Tag>appleseum-$VersionPattern)-$Target\.zip" }
        $EntryPattern = "(?m)^(?<Hash>[0-9a-f]{64})  (?<Archive>$ArchivePattern)\r?$"
        $Entry = [regex]::Match([IO.File]::ReadAllText($Sums), $EntryPattern)
        if (-not $Entry.Success) { throw "The $ReleaseType release has no archive checksum for $Target" }

        $Archive = $Entry.Groups['Archive'].Value
        $ReleaseTag = if ($Selected) { $Selected.Tag } else { $Entry.Groups['Tag'].Value }
        $Action = if ($Updating) { 'Updating' } else { 'Installing' }
        Write-Host "$Action $ReleaseTag ($Target)"

        $Zip = Join-Path $TmpDir $Archive
        Invoke-WebRequest -UseBasicParsing -Uri "$ReleasesUrl/download/$ReleaseTag/$Archive" -OutFile $Zip
        if ((Get-FileHash -LiteralPath $Zip -Algorithm SHA256).Hash -ne $Entry.Groups['Hash'].Value) {
            throw 'Checksum mismatch; the existing installation was not changed'
        }
        $Extracted = Join-Path $TmpDir 'extracted'
        Expand-Archive -LiteralPath $Zip -DestinationPath $Extracted
        $Executable = Join-Path $Extracted 'appleseum.exe'
        if (-not (Test-Path -LiteralPath $Executable -PathType Leaf)) { throw "$Archive contains no appleseum.exe" }
        [IO.Directory]::CreateDirectory($AppDir) | Out-Null
        Move-Item -LiteralPath $Executable -Destination $Staged
        try {
            if ($Updating) {
                [IO.File]::Replace($Staged, $Destination, [NullString]::Value)
            } else {
                [IO.File]::Move($Staged, $Destination)
            }
        } catch {
            throw "Could not replace appleseum.exe. Stop Appleseum and check the installation directory permissions before retrying. $($_.Exception.Message)"
        }

        $AppDirEntry = $AppDir.TrimEnd('\')
        if ($AddPath -ceq '1') {
            # The registry keeps entries such as %USERPROFILE%\bin unexpanded; .NET would expand them.
            $Environment = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
            try {
                $UserPath = $Environment.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
                $Entries = $UserPath -split ';' | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_.Trim().Trim('"')).TrimEnd('\') }
                if ($Entries -notcontains $AppDirEntry) {
                    $TrimmedUserPath = $UserPath.TrimEnd(';')
                    $NewPath = if ($TrimmedUserPath) { "$TrimmedUserPath;$AppDir" } else { $AppDir }
                    $Environment.SetValue('Path', $NewPath, 'ExpandString')
                    # .NET broadcasts WM_SETTINGCHANGE after any user variable change, so new terminals see PATH.
                    [Environment]::SetEnvironmentVariable('APPLESEUM_INSTALLER', $null, 'User')
                }
            } finally {
                $Environment.Close()
            }
            $SessionEntries = $env:Path -split ';' | ForEach-Object { $_.Trim().Trim('"').TrimEnd('\') }
            if ($SessionEntries -notcontains $AppDirEntry) {
                $TrimmedSessionPath = if ($env:Path) { $env:Path.TrimEnd(';') } else { '' }
                $env:Path = if ($TrimmedSessionPath) { "$TrimmedSessionPath;$AppDir" } else { $AppDir }
            }
        }

        $Resolved = Get-Command appleseum -ErrorAction SilentlyContinue | Select-Object -First 1
        $OnPath = $Resolved -and ($Resolved.CommandType -eq 'Application') -and ([IO.Path]::GetFullPath($Resolved.Source) -ieq [IO.Path]::GetFullPath($Destination))
        $Run = if ($OnPath) { 'appleseum' } else { "& '$($Destination -replace "'", "''")'" }

        $Action = if ($Updating) { 'Updated' } else { 'Installed' }
        Write-Host "${Action}: $Destination"
        if (-not $OnPath -and $Resolved) {
            $Shadow = if ($Resolved.Source) { $Resolved.Source } else { "$($Resolved.CommandType) $($Resolved.Name)" }
            Write-Host "Note: 'appleseum' resolves to $Shadow earlier in this session."
        }
        if ($Updating) {
            Write-Host 'Data was not changed. If you used --data, keep the same path when starting Appleseum.'
        }
        Write-Host "Run: $Run"
    } finally {
        Remove-Item -LiteralPath $TmpDir, $Staged -Recurse -Force -ErrorAction SilentlyContinue
    }
}
