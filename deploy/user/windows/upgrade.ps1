#Requires -Version 5.1
<#
CloudPan Windows 公开升级脚本：从 GitHub Release 下载最新核心包，校验 SHA256 后替换 cloudpan.exe，保留 env.local / 数据 / 站点目录。
用法：双击 upgrade.bat，或 powershell -ExecutionPolicy Bypass -File upgrade.ps1
可选环境变量：HTTPS_PROXY（网络需要代理时）、GH_TOKEN（避免 GitHub API 限流）
#>
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$Dir = $PSScriptRoot
$Owner = if ($env:CP_GH_OWNER) { $env:CP_GH_OWNER } else { 'johngko-dev' }
$Repo = if ($env:CP_GH_REPO) { $env:CP_GH_REPO } else { 'cloudpan-v2' }
$Headers = @{ 'User-Agent' = 'CloudPan-Upgrade' }
if ($env:GH_TOKEN) { $Headers['Authorization'] = "Bearer $($env:GH_TOKEN)" }
$api = "https://api.github.com/repos/$Owner/$Repo/releases/latest"
Write-Host "[upgrade] 查询最新版本: $api"
$rel = Invoke-RestMethod -Uri $api -Headers $Headers -UseBasicParsing
$tag = [string]$rel.tag_name
if (-not $tag) { throw '无法获取最新版本 tag' }
$asset = "cloudpan-windows-amd64-$tag.zip"
$item = $rel.assets | Where-Object { $_.name -eq $asset } | Select-Object -First 1
$sumItem = $rel.assets | Where-Object { $_.name -eq 'SHA256SUMS' } | Select-Object -First 1
if (-not $item -or -not $sumItem) { throw "Release $tag 中缺少 $asset 或 SHA256SUMS" }
$tmp = Join-Path $env:TEMP ("cloudpan-upgrade-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp -Force | Out-Null
try {
    $zip = Join-Path $tmp $asset
    $sums = Join-Path $tmp 'SHA256SUMS'
    Write-Host "[upgrade] 下载 $tag ($asset)"
    Invoke-WebRequest -Uri $item.browser_download_url -OutFile $zip -UseBasicParsing
    Invoke-WebRequest -Uri $sumItem.browser_download_url -OutFile $sums -UseBasicParsing
    $line = Get-Content -LiteralPath $sums | Where-Object { $_ -match ("\s" + [regex]::Escape($asset) + '$') } | Select-Object -First 1
    if (-not $line) { throw 'SHA256SUMS 中没有当前平台包记录' }
    $expect = ($line -split '\s+')[0].ToLowerInvariant()
    $actual = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expect) { throw "SHA256 校验失败: 期望 $expect 实际 $actual" }
    $new = Join-Path $tmp 'new'
    Expand-Archive -LiteralPath $zip -DestinationPath $new -Force
    if (-not (Test-Path (Join-Path $new 'cloudpan.exe'))) { throw '新包内缺少 cloudpan.exe' }
    $ctl = Join-Path $Dir 'cloudpanctl.ps1'
    if (Test-Path $ctl) { & powershell -NoProfile -ExecutionPolicy Bypass -File $ctl stop | Out-Host }
    $exe = Join-Path $Dir 'cloudpan.exe'
    if (Test-Path $exe) {
        $bak = Join-Path $Dir 'backups'
        New-Item -ItemType Directory -Path $bak -Force | Out-Null
        Copy-Item -LiteralPath $exe -Destination (Join-Path $bak ("cloudpan.exe." + (Get-Date -Format 'yyyyMMddHHmmss') + '.bak')) -Force
    }
    Copy-Item -LiteralPath (Join-Path $new 'cloudpan.exe') -Destination $exe -Force
    foreach ($f in @('cloudpanctl.ps1','start.bat','stop.bat','restart.bat','status.bat','logs.bat','upgrade.bat','upgrade.ps1','README-install.txt')) {
        $src = Join-Path $new $f
        if (Test-Path $src) { Copy-Item -LiteralPath $src -Destination (Join-Path $Dir $f) -Force }
    }
    if (Test-Path $ctl) { & powershell -NoProfile -ExecutionPolicy Bypass -File $ctl start | Out-Host }
    Write-Host "[upgrade] 已升级到 $tag"
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
