# Releasing Niner

Run these commands from the repository root. You need Git and permission to push to the release repository. The Git commands work on Windows, macOS, and Linux. Choose one version-bump block for the shell you have installed.

## 1. Choose a version and commit the feature

Read the current version in [`VERSION`](VERSION) and replace with your target version.
Run the relevant tests and review the files you intend to release. If your feature is already committed, skip the commit commands.

```text
git status --short --branch
git diff
git add -- path/to/changed-file path/to/another-changed-file
git diff --cached
git commit -m "feat: describe the change"
```

The paths above are placeholders. Stage each changed file you intend to include.

## 2. Bump the stable version

### Bash on Linux or macOS, or Git Bash on Windows

```bash
bash scripts/bump-version.sh *.*.*
```

Then edit `releaseNotes` in `version.json` to describe the changes users will get. Keep `latestVersion` set to the target version.

### Native PowerShell on Windows

This block works in Windows PowerShell 5.1 and PowerShell 7. Edit both variables before running it.

```powershell
$Version = '*.*.*'
$ReleaseNotes = 'Describe the user-visible changes and any upgrade steps.'
$Utf8NoBom = [System.Text.UTF8Encoding]::new($false)

if ($Version -notmatch '^\d+\.\d+\.\d+$') {
    throw 'Enter a stable version in MAJOR.MINOR.PATCH format.'
}

$VersionPath = (Resolve-Path -LiteralPath 'VERSION').Path
$ManifestPath = (Resolve-Path -LiteralPath 'version.json').Path
$UpdaterPath = (Resolve-Path -LiteralPath 'internal/updater/updater.go').Path

$Manifest = [IO.File]::ReadAllText($ManifestPath) | ConvertFrom-Json
$Manifest.latestVersion = $Version
$Manifest.releaseNotes = $ReleaseNotes

$Updater = [IO.File]::ReadAllText($UpdaterPath)
$VersionPattern = '(?m)^var CurrentVersion = "[^"\r\n]+"'
if ([regex]::Matches($Updater, $VersionPattern).Count -ne 1) {
    throw 'Expected exactly one CurrentVersion declaration in internal/updater/updater.go.'
}
$Updater = [regex]::Replace($Updater, $VersionPattern, ('var CurrentVersion = "{0}"' -f $Version))

[IO.File]::WriteAllText($VersionPath, $Version, $Utf8NoBom)
[IO.File]::WriteAllText($ManifestPath, ($Manifest | ConvertTo-Json -Depth 10) + "`n", $Utf8NoBom)
[IO.File]::WriteAllText($UpdaterPath, $Updater, $Utf8NoBom)
```

If the release has pending `.changes/*.md` fragments, merge them into `CHANGELOG.md` and include the resulting changelog and fragment deletions in the release commit.

```text
go run ./cmd/changelog-merge --tag v*.*.*
git add -A -- CHANGELOG.md .changes/
```

## 3. Commit, tag, and push

Confirm that `VERSION`, `version.json`, and the updater fallback all show the target version. Check that the tag is unused locally and on the remote. Both tag lookup commands should return no matching tag. Stop if a command reports an error.

```text
git status --short
git diff -- VERSION version.json internal/updater/updater.go
git tag --list v*.*.*
git ls-remote --tags origin refs/tags/v*.*.*

git add -- VERSION version.json internal/updater/updater.go
git diff --cached
git commit -m "chore: release v*.*.*"
git tag -a v*.*.* -m "Niner v*.*.*"

git push origin main
git push origin v*.*.*
```

If your repository uses a pull request to release, merge the release commit first, then create the tag on the merged commit on `main` and push the tag.

## 4. Verify publication

Pushing the tag triggers the [Release workflow](.github/workflows/release.yml). Check the run in GitHub Actions, then confirm that the GitHub release for your tag contains the binaries and `SHA256SUMS.txt`.
