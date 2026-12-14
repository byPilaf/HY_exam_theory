param(
    [string]$Message = "",
    [switch]$DryRun,
    [switch]$NoPush,
    [switch]$Force
)

$ErrorActionPreference = "Stop"

# Clear inherited Git hook env vars (especially GIT_INDEX_FILE) so backup git never touches main repo index
foreach ($gitEnv in @("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES")) {
    Remove-Item "Env:$gitEnv" -ErrorAction SilentlyContinue
}

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[Console]::OutputEncoding = $utf8NoBom
$OutputEncoding = $utf8NoBom

$WorkTree  = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$GitDir    = Join-Path $env:USERPROFILE ".git-backups\exam-theory.git"
$RemoteUrl = "git@github.com:byPilaf/HY_exam_theory.git"
$Branch    = "main"
$LastShaFile = Join-Path $GitDir ".last-main-commit"

function Invoke-BackupGit {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$GitArgs)
    & git -C $WorkTree --git-dir=$GitDir --work-tree=$WorkTree @GitArgs
}

function Invoke-MainGit {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$GitArgs)
    & git -c i18n.logOutputEncoding=UTF-8 -C $WorkTree @GitArgs
}

$justImportedHistory = $false

# 1. Initialize isolated backup git directory on first run and import main repo history
if (-not (Test-Path $GitDir)) {
    Write-Host "[backup] Initializing isolated backup repo at $GitDir ..." -ForegroundColor Cyan
    New-Item -ItemType Directory -Path $GitDir -Force | Out-Null
    & git --git-dir=$GitDir init -b $Branch
    if ($LASTEXITCODE -ne 0) { throw "Failed to initialize backup git repo." }
    & git --git-dir=$GitDir config core.bare false
    & git --git-dir=$GitDir remote add origin $RemoteUrl

    $mainHead = (Invoke-MainGit rev-parse --verify HEAD 2>$null)
    if ($LASTEXITCODE -eq 0 -and -not [string]::IsNullOrWhiteSpace($mainHead)) {
        Write-Host "[backup] Importing existing commit history from main repo ..." -ForegroundColor Cyan
        & git --git-dir=$GitDir fetch $WorkTree HEAD
        if ($LASTEXITCODE -ne 0) { throw "Failed to import history from main repo." }
        & git --git-dir=$GitDir update-ref "refs/heads/$Branch" FETCH_HEAD
        if ($LASTEXITCODE -ne 0) { throw "Failed to point branch $Branch to imported history." }
        Invoke-BackupGit reset --mixed $Branch | Out-Null
        [System.IO.File]::WriteAllText($LastShaFile, $mainHead.Trim(), $utf8NoBom)
        $justImportedHistory = $true
    }
} else {
    $currentUrl = & git --git-dir=$GitDir remote get-url origin 2>$null
    if ($LASTEXITCODE -ne 0) {
        & git --git-dir=$GitDir remote add origin $RemoteUrl
    } elseif ($currentUrl -ne $RemoteUrl) {
        & git --git-dir=$GitDir remote set-url origin $RemoteUrl
    }
}

# 2. Stage all normal tracked/unignored files (respects project .gitignore)
Invoke-BackupGit add -A
if ($LASTEXITCODE -ne 0) { throw "git add -A failed." }

# 3. Force-stage docs/ except docs/apifox/
if (Test-Path (Join-Path $WorkTree "docs")) {
    Invoke-BackupGit add -f -- docs/ ':!docs/apifox/'
    if ($LASTEXITCODE -ne 0) { throw "git add docs/ failed." }
}

# Safety guard: ensure docs/apifox/ is never staged
$apifoxStaged = Invoke-BackupGit ls-files --cached -- docs/apifox/
if ($apifoxStaged) {
    Invoke-BackupGit rm -r --cached --quiet -- docs/apifox/
}

# 3.1 Force-stage static/debug/ only (other files under static/ remain ignored)
if (Test-Path (Join-Path $WorkTree "static\debug")) {
    Invoke-BackupGit add -A -f -- static/debug/
    if ($LASTEXITCODE -ne 0) { throw "git add static/debug/ failed." }
}

# Safety guard: ensure static/ files outside static/debug/ are never staged
$staticNonDebugStaged = Invoke-BackupGit ls-files --cached -- static/ ':!static/debug/'
if ($staticNonDebugStaged) {
    Invoke-BackupGit rm -r --cached --quiet -- static/ ':!static/debug/'
}

if ($DryRun) {
    Write-Host "[backup] Dry-run staged files:" -ForegroundColor Yellow
    Invoke-BackupGit status -s
    exit 0
}

# 4. Commit if there are staged changes
Invoke-BackupGit diff --cached --quiet
$hasChanges = ($LASTEXITCODE -ne 0)

$currentMainSha = (Invoke-MainGit rev-parse --verify HEAD 2>$null)
if ($LASTEXITCODE -eq 0 -and $currentMainSha) {
    $currentMainSha = $currentMainSha.Trim()
} else {
    $currentMainSha = ""
}

if ($hasChanges) {
    $commitMessage = $Message
    if ([string]::IsNullOrWhiteSpace($commitMessage)) {
        $lastMainSha = ""
        if (Test-Path $LastShaFile) {
            $lastMainSha = [System.IO.File]::ReadAllText($LastShaFile, $utf8NoBom).Trim()
        }

        if ($justImportedHistory) {
            $commitMessage = "chore(backup): add docs and backup script"
        } elseif (-not [string]::IsNullOrWhiteSpace($currentMainSha) -and $currentMainSha -ne $lastMainSha) {
            $commitCount = 0
            if (-not [string]::IsNullOrWhiteSpace($lastMainSha)) {
                $countStr = (Invoke-MainGit rev-list --count "$lastMainSha..$currentMainSha" 2>$null)
                if ($LASTEXITCODE -eq 0 -and $countStr) {
                    $commitCount = [int]$countStr.Trim()
                }
            }

            if ($commitCount -eq 1 -or [string]::IsNullOrWhiteSpace($lastMainSha)) {
                # 1:1 preserve the exact commit message from main repo
                $lines = Invoke-MainGit log -1 --format="%B"
                $commitMessage = ($lines -join "`n").Trim()
            } else {
                # Multiple commits since last backup: use latest subject + full list in body
                $subject = ((Invoke-MainGit log -1 --format="%s") -join "").Trim()
                $logLines = Invoke-MainGit log "$lastMainSha..$currentMainSha" --pretty=format:"- %h %s"
                $commitMessage = "$subject`n`nSynced commits from main repo:`n" + ($logLines -join "`n")
            }
        } else {
            $commitMessage = "docs(backup): $(Get-Date -Format 'yyyy-MM-dd HH:mm:ss')"
        }
    }

    $msgFile = Join-Path $GitDir ".backup-commit-msg.tmp"
    try {
        [System.IO.File]::WriteAllText($msgFile, $commitMessage, $utf8NoBom)
        Write-Host "[backup] Committing to backup repo ..." -ForegroundColor Cyan
        Invoke-BackupGit commit -F $msgFile
        if ($LASTEXITCODE -ne 0) { throw "git commit failed." }
    } finally {
        if (Test-Path $msgFile) { Remove-Item $msgFile -Force }
    }

    if (-not [string]::IsNullOrWhiteSpace($currentMainSha)) {
        [System.IO.File]::WriteAllText($LastShaFile, $currentMainSha, $utf8NoBom)
    }
} else {
    Write-Host "[backup] No new local changes to commit." -ForegroundColor Gray
}

# 5. Push to backup remote unless -NoPush is specified
if (-not $NoPush) {
    Write-Host "[backup] Pushing to $RemoteUrl ($Branch) ..." -ForegroundColor Cyan
    if ($Force) {
        Invoke-BackupGit push -u --force origin $Branch
    } else {
        Invoke-BackupGit push -u origin $Branch
    }
    if ($LASTEXITCODE -ne 0) { throw "git push failed." }
}

Write-Host "[backup] Done." -ForegroundColor Green
