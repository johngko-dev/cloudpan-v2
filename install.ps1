#Requires -Version 5.1
<#
CloudPan 一键在线安装脚本（Windows x64）
  二进制版（默认，无需 Go/Node）:
    powershell -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.ps1 | iex"
  源码版（需 Go 1.27+ / Node 18+，可自动用 winget 安装）:
    powershell -ExecutionPolicy Bypass -Command "$env:CP_INSTALL_SOURCE='1'; irm https://raw.githubusercontent.com/johngko-dev/cloudpan-v2/main/install.ps1 | iex"
  也可下载 Release 压缩包后在包目录执行:
    powershell -ExecutionPolicy Bypass -File .\install.ps1
#>
[CmdletBinding()]
param(
    [string]$Version = 'latest',
    [string]$Dir = '',
    [int]$Port = 18322,
    [string]$AdminUser = 'admin',
    [string]$AdminPassword = '',
    [switch]$Source,
    [switch]$NoStart,
    [switch]$Help
)

$ErrorActionPreference = 'Stop'
$Repo = 'johngko-dev/cloudpan-v2'
$StoreUrl = 'https://yun.johngko.com/appstore/v1'
$Mode = 'binary'
if ($Source -or $env:CP_INSTALL_SOURCE -eq '1') { $Mode = 'source' }
if ($Help) {
    Write-Host $MyInvocation.MyCommand.Definition
    Write-Host '用法: .\install.ps1 [-Version vX.Y.Z] [-Dir 路径] [-Port 18322] [-AdminUser admin] [-AdminPassword 密码] [-NoStart] [-Source]'
    exit 0
}

function Say([string]$m) { Write-Host "[CloudPan] $m" }
function Warn([string]$m) { Write-Host "[CloudPan] 提示: $m" -ForegroundColor Yellow }
function Die([string]$m) { Write-Host "[CloudPan] 错误: $m" -ForegroundColor Red; exit 1 }

try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 -bor [Net.SecurityProtocolType]::Tls11 } catch {}

$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if ($arch -ne 'AMD64') { Die "当前仅提供 Windows x64（AMD64）二进制包，检测到架构: $arch" }
if ($Port -lt 1 -or $Port -gt 65535) { Die "端口超出范围: $Port" }
if ($AdminUser -notmatch '^[A-Za-z0-9_-]+$') { Die '管理员用户名只允许字母/数字/下划线/短横线' }
if ($AdminPassword -and $AdminPassword.Length -lt 8) { Die '管理员密码至少 8 位' }

$scriptDir = $null
if ($PSScriptRoot) { $scriptDir = $PSScriptRoot }

$tmpDir = Join-Path $env:TEMP ("cloudpan-install-" + [guid]::NewGuid().ToString('N').Substring(0, 8))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
try {

function Normalize-Version([string]$Raw) {
    if (-not $Raw) { return '' }
    $v = $Raw.Trim()
    if ($v -notmatch '^v?[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$') { return '' }
    if (-not $v.StartsWith('v')) { $v = "v$v" }
    return $v
}

function Resolve-Version {
    # 1) 命令行显式指定的版本优先
    if ($Version -and $Version -ne 'latest') {
        $norm = Normalize-Version $Version
        if (-not $norm) { Die "版本号格式无效: $Version" }
        $script:Version = $norm
        return
    }
    # 2) 本地发布包内附 VERSION 文件（或目录名 cloudpan-windows-amd64-vX.Y.Z）优先，避免把本地旧包误当成最新版
    if ($scriptDir) {
        $versionFile = Join-Path $scriptDir 'VERSION'
        if (Test-Path -LiteralPath $versionFile) {
            $raw = Get-Content -LiteralPath $versionFile -TotalCount 1 -ErrorAction SilentlyContinue
            $norm = Normalize-Version ([string]$raw)
            if (-not $norm) { Die "本地发布包 VERSION 文件内容无效: $versionFile" }
            $script:Version = $norm
            return
        }
        if (Test-Path -LiteralPath (Join-Path $scriptDir 'cloudpan.exe')) {
            $leaf = Split-Path -Leaf $scriptDir
            if ($leaf -match '^cloudpan-windows-amd64-(v?[0-9]+\.[0-9]+\.[0-9]+[-.0-9A-Za-z]*)$') {
                $norm = Normalize-Version $Matches[1]
                if ($norm) { $script:Version = $norm; return }
            }
            Die '无法从本地发布包确定版本，请使用 -Version vX.Y.Z 指定'
        }
    }
    # 3) 在线安装：仓库还发布 render-helper 等非核心 Release，/releases/latest 可能指向 helper-v*；
    # 从 releases.atom 中筛选最新的 vX.Y.Z 核心发布标签。
    $feed = ''
    try {
        $feed = (Invoke-WebRequest -UseBasicParsing -Uri "https://github.com/$Repo/releases.atom" -TimeoutSec 30).Content
    } catch {
        Die "无法获取 Release 列表（可检查网络或使用 -Version vX.Y.Z）"
    }
    $tag = $null
    foreach ($m in [regex]::Matches($feed, '/releases/tag/([^"<]+)')) {
        $candidate = $m.Groups[1].Value
        if ($candidate -match '^v[0-9]+\.[0-9]+\.[0-9]+([-.][0-9A-Za-z.-]+)?$') { $tag = $candidate; break }
    }
    if (-not $tag) { Die '无法解析最新核心 Release 版本（可检查网络或使用 -Version vX.Y.Z）' }
    $script:Version = $tag
}

function Download-File([string]$url, [string]$out) {
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $out -TimeoutSec 600
    } catch {
        Die "下载失败: $url ($($_.Exception.Message))"
    }
}

function Verify-Checksum([string]$file, [string]$sumsFile, [string]$name) {
    $expected = $null
    foreach ($line in Get-Content -LiteralPath $sumsFile) {
        $parts = ($line.Trim() -split '\s+')
        if ($parts.Count -ge 2 -and $parts[1] -eq $name) { $expected = $parts[0]; break }
    }
    if (-not $expected) { Die "SHA256SUMS 中没有 $name 的校验值" }
    $actual = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
    if ($actual.ToLowerInvariant() -ne $expected.ToLowerInvariant()) { Die "文件校验失败: $name（可能下载损坏）" }
    Say "完整性校验通过: $name"
}

function Wait-Health([int]$p, [string]$Expected = '') {
    for ($i = 0; $i -lt 60; $i++) {
        try {
            $r = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:$p/api/site/public" -TimeoutSec 2
            if ($r.StatusCode -eq 200) {
                if (-not $Expected) { return $true }
                $j = $r.Content | ConvertFrom-Json
                if ($j.data -and ([string]$j.data.version).TrimStart('v') -eq $Expected.TrimStart('v')) { return $true }
            }
        } catch {}
        Start-Sleep -Seconds 1
    }
    return $false
}

function Is-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $pr = New-Object Security.Principal.WindowsPrincipal($id)
    return $pr.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Write-Runner([string]$installDir) {
    $runner = Join-Path $installDir 'cloudpan-run.cmd'
    $psRunner = Join-Path $installDir 'cloudpan-run.ps1'
    $psContent = @'
# CloudPan Windows launcher: load env.local as UTF-8, then run cloudpan.exe with logs appended.
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$envFile = Join-Path $root 'env.local'
if (Test-Path -LiteralPath $envFile) {
    foreach ($line in [IO.File]::ReadAllLines($envFile, [Text.Encoding]::UTF8)) {
        $t = $line.Trim()
        if (-not $t -or $t.StartsWith('#')) { continue }
        $i = $t.IndexOf('=')
        if ($i -gt 0) {
            [Environment]::SetEnvironmentVariable($t.Substring(0, $i).Trim(), $t.Substring($i + 1), 'Process')
        }
    }
}
$logDir = Join-Path $root 'logs'
if (-not (Test-Path -LiteralPath $logDir)) { New-Item -ItemType Directory -Path $logDir -Force | Out-Null }
$log = Join-Path $logDir 'cloudpan.log'
$exe = Join-Path $root 'cloudpan.exe'
try {
    & $exe *>> $log
} catch {
    Add-Content -LiteralPath $log -Value ("[cloudpan-run] " + $_.Exception.Message)
    exit 1
}
'@
    [IO.File]::WriteAllText($psRunner, $psContent, (New-Object System.Text.UTF8Encoding($false)))
    $content = @"
@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0cloudpan-run.ps1"
"@
    Set-Content -LiteralPath $runner -Value $content -Encoding ASCII
}

function Invoke-Schtasks {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$TaskArgs)
    $prev = $ErrorActionPreference
    $ErrorActionPreference = 'SilentlyContinue'
    try {
        $null = & schtasks.exe @TaskArgs 2>&1
        return $LASTEXITCODE
    } catch {
        return 1
    } finally {
        $ErrorActionPreference = $prev
    }
}

function Get-CloudPanTaskName([string]$installDir) {
    $full = [IO.Path]::GetFullPath($installDir).TrimEnd('\')
    $std = ''
    if ($env:LOCALAPPDATA) { $std = [IO.Path]::GetFullPath((Join-Path $env:LOCALAPPDATA 'Programs\CloudPan')).TrimEnd('\') }
    if ($std -and ($full -ieq $std)) { return 'CloudPan' }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try {
        $bytes = [Text.Encoding]::UTF8.GetBytes($full.ToLowerInvariant())
        $hex = -join ($sha.ComputeHash($bytes) | ForEach-Object { $_.ToString('x2') })
    } finally { $sha.Dispose() }
    return 'CloudPan-' + $hex.Substring(0, 8)
}

function Register-Service([string]$installDir) {
    $runner = Join-Path $installDir 'cloudpan-run.cmd'
    $taskName = Get-CloudPanTaskName $installDir
    $taskAction = '"' + $runner + '"'
    if (Is-Admin) {
        $rc = Invoke-Schtasks /Create /TN $taskName /TR $taskAction /SC ONSTART /RU 'SYSTEM' /RL HIGHEST /F
    } else {
        $rc = Invoke-Schtasks /Create /TN $taskName /TR $taskAction /SC ONLOGON /F
    }
    if ($rc -ne 0) { Die "创建 Windows 计划任务（$taskName）失败" }
    $null = Invoke-Schtasks /Run /TN $taskName
    # 计划任务拉起失败时直接后台启动；只认当前安装目录的 cloudpan.exe，避免误判其他实例进程
    Start-Sleep -Seconds 2
    $exePath = [IO.Path]::GetFullPath((Join-Path $installDir 'cloudpan.exe'))
    $ours = @(Get-Process -Name 'cloudpan' -ErrorAction SilentlyContinue | Where-Object {
        try { $_.Path -and ([IO.Path]::GetFullPath($_.Path) -ieq $exePath) } catch { $false }
    })
    if ($ours.Count -eq 0) {
        Start-Process -FilePath 'cmd.exe' -ArgumentList "/c `"$runner`"" -WindowStyle Hidden
    }
}

function Add-UserPath([string]$p) {
    $old = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not $old) { $old = '' }
    $items = $old -split ';'
    if ($items -notcontains $p) {
        $new = if ($old.TrimEnd(';')) { $old.TrimEnd(';') + ';' + $p } else { $p }
        [Environment]::SetEnvironmentVariable('Path', $new, 'User')
    }
    $env:Path = $env:Path + ';' + $p
}

function Print-Summary([string]$m, [string]$pw, [string]$installDir, [string]$ctl) {
    Write-Host ''
    Say '================ 安装完成 ================'
    Say "版本: $Version  模式: $m"
    Say "访问地址: http://127.0.0.1:$Port/"
    Say "管理员账号: $AdminUser"
    if ($pw) { Say "管理员初始密码: $pw （只显示一次，请登录后修改；也保存在 env.local）" }
    else { Say '管理员密码: 使用你设置的密码（env.local 中保存）' }
    Say "安装目录: $installDir"
    Say "配置文件: $installDir\env.local（仅当前用户可读）"
    Say "数据目录: $(Join-Path $installDir 'data')"
    Say "应用中心: $StoreUrl（官方签名插件，按需在线安装）"
    if (-not $NoStart) { Say "管理命令: powershell -ExecutionPolicy Bypass -File `"$ctl`" status | logs | restart | stop | uninstall" }
    else { Say '本次使用 -NoStart，未注册自启动；稍后可运行 cloudpanctl.ps1 start' }
    Say '========================================='
}

if (-not $Dir) {
    $Dir = Join-Path $env:LOCALAPPDATA 'Programs\CloudPan'
}
$Dir = [IO.Path]::GetFullPath($Dir)
# 盘符后的冒号是合法路径前缀；其余位置禁止冒号（防 NTFS 备用数据流）及 Windows 非法文件名字符
$dirCheck = $Dir
if ($dirCheck -match '^[A-Za-z]:') { $dirCheck = $dirCheck.Substring(2) }
if ($dirCheck -match '[\x00-\x1f<>:"|?*]') { Die "安装目录包含非法字符: $Dir" }

Resolve-Version
Say "目标版本: $Version  平台: windows-amd64  模式: $Mode"

if (Test-Path (Join-Path $Dir 'env.local')) {
    Die "检测到已有 CloudPan 安装: $Dir（为保护数据已中止；升级请用管理后台在线更新或 cloudpanctl.ps1 upgrade）"
}

New-Item -ItemType Directory -Path $Dir -Force | Out-Null
New-Item -ItemType Directory -Path (Join-Path $Dir 'data') -Force | Out-Null
New-Item -ItemType Directory -Path (Join-Path $Dir 'logs') -Force | Out-Null

if ($Mode -eq 'binary') {
    $srcDir = $null
    if ($scriptDir -and (Test-Path (Join-Path $scriptDir 'cloudpan.exe'))) {
        Say "使用本地二进制包目录: $scriptDir"
        $srcDir = $scriptDir
    } else {
        Say "下载 CloudPan 二进制发布包 $Version (windows-amd64)..."
        $asset = "cloudpan-windows-amd64-$Version.zip"
        $zipPath = Join-Path $tmpDir $asset
        Download-File "https://github.com/$Repo/releases/download/$Version/$asset" $zipPath
        $sumsPath = Join-Path $tmpDir 'SHA256SUMS'
        Download-File "https://github.com/$Repo/releases/download/$Version/SHA256SUMS" $sumsPath
        Verify-Checksum $zipPath $sumsPath $asset
        $srcDir = Join-Path $tmpDir 'pkg'
        Expand-Archive -LiteralPath $zipPath -DestinationPath $srcDir -Force
    }
    if (-not (Test-Path (Join-Path $srcDir 'cloudpan.exe'))) { Die '发布包中缺少 cloudpan.exe' }
    Copy-Item -LiteralPath (Join-Path $srcDir 'cloudpan.exe') -Destination (Join-Path $Dir 'cloudpan.exe') -Force
    foreach ($f in @('cloudpanctl.ps1', 'install.ps1', 'install.bat', 'start.bat', 'stop.bat', 'restart.bat', 'status.bat', 'logs.bat', 'upgrade.bat', 'upgrade.ps1', 'env.example', 'LICENSE', 'README-install.txt')) {
        if (Test-Path (Join-Path $srcDir $f)) { Copy-Item -LiteralPath (Join-Path $srcDir $f) -Destination (Join-Path $Dir $f) -Force }
    }
    if (Test-Path (Join-Path $srcDir 'deploy')) {
        if (Test-Path (Join-Path $Dir 'deploy')) { Remove-Item -LiteralPath (Join-Path $Dir 'deploy') -Recurse -Force }
        Copy-Item -LiteralPath (Join-Path $srcDir 'deploy') -Destination (Join-Path $Dir 'deploy') -Recurse -Force
    }
    if (-not (Test-Path (Join-Path $Dir 'cloudpanctl.ps1')) -and $scriptDir -and (Test-Path (Join-Path $scriptDir 'cloudpanctl.ps1'))) {
        Copy-Item -LiteralPath (Join-Path $scriptDir 'cloudpanctl.ps1') -Destination (Join-Path $Dir 'cloudpanctl.ps1') -Force
    }
    if (-not (Test-Path (Join-Path $Dir 'cloudpanctl.ps1'))) { Die '安装包缺少 cloudpanctl.ps1 管理脚本' }
} else {
    # 源码版：下载源码 Release 资产（cloudpan-source-vX.Y.Z.tar.gz）→ 校验 SHA256 → 本机 build.ps1 构建
    $env:Path = $env:Path + ';C:\Program Files\Go\bin;C:\Program Files\nodejs;' + (Join-Path $env:LOCALAPPDATA 'Programs\Go\bin')
    if (-not (Get-Command go -ErrorAction SilentlyContinue) -or -not (Get-Command node -ErrorAction SilentlyContinue) -or -not (Get-Command npm -ErrorAction SilentlyContinue)) {
        if (Get-Command winget -ErrorAction SilentlyContinue) {
            Say '缺少 Go/Node，尝试通过 winget 安装（可能需要几分钟）...'
            if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
                & winget install -e --id GoLang.Go --accept-source-agreements --accept-package-agreements --silent | Out-Null
            }
            if (-not (Get-Command node -ErrorAction SilentlyContinue)) {
                & winget install -e --id OpenJS.NodeJS.LTS --accept-source-agreements --accept-package-agreements --silent | Out-Null
            }
            $env:Path = $env:Path + ';C:\Program Files\Go\bin;C:\Program Files\nodejs;' + (Join-Path $env:LOCALAPPDATA 'Programs\Go\bin')
        }
        if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Die '缺少 Go 1.27+，请安装后重试: winget install -e --id GoLang.Go' }
        if (-not (Get-Command node -ErrorAction SilentlyContinue)) { Die '缺少 Node.js 18+，请安装后重试: winget install -e --id OpenJS.NodeJS.LTS' }
    }
    $goVer = ((& go version) -replace '^go version go','').Split(' ')[0]
    Say "Go: $goVer  Node: $(& node --version)"
    Say "下载源码发布包 cloudpan-source-$Version.tar.gz ..."
    $asset = "cloudpan-source-$Version.tar.gz"
    $tarPath = Join-Path $tmpDir $asset
    $sumsPath = Join-Path $tmpDir 'SHA256SUMS'
    Download-File "https://github.com/$Repo/releases/download/$Version/$asset" $tarPath
    Download-File "https://github.com/$Repo/releases/download/$Version/SHA256SUMS" $sumsPath
    Verify-Checksum $tarPath $sumsPath $asset
    $extractDir = Join-Path $tmpDir 'src'
    New-Item -ItemType Directory -Path $extractDir -Force | Out-Null
    & tar.exe -xzf $tarPath -C $extractDir
    if ($LASTEXITCODE -ne 0) { Die '源码归档解压失败' }
    $srcRoot = Join-Path $extractDir "cloudpan-source-$Version"
    if (-not (Test-Path (Join-Path $srcRoot 'build.ps1'))) {
        $found = Get-ChildItem -LiteralPath $extractDir -Recurse -Depth 2 -Filter 'build.ps1' -File | Select-Object -First 1
        if ($found) { $srcRoot = $found.DirectoryName } else { Die '源码发布包不完整（缺少 build.ps1）' }
    }
    Copy-Item -Path (Join-Path $srcRoot '*') -Destination $Dir -Recurse -Force
    if (-not (Test-Path (Join-Path $Dir 'cloudpanctl.ps1'))) {
        if (Test-Path (Join-Path $Dir 'deploy\cloudpanctl.ps1')) {
            Copy-Item -LiteralPath (Join-Path $Dir 'deploy\cloudpanctl.ps1') -Destination (Join-Path $Dir 'cloudpanctl.ps1') -Force
        }
    }
    if (-not (Test-Path (Join-Path $Dir 'cloudpanctl.ps1'))) { Die '源码包缺少 cloudpanctl.ps1' }

    Say '构建源码版（build.ps1：npm ci + 前端构建 + 嵌入 + Go 编译）...'
    $env:CP_VERSION = $Version
    & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Dir 'build.ps1')
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path (Join-Path $Dir 'cloudpan.exe'))) { Die '源码版构建失败' }
}

$pw = $AdminPassword
$generated = $false
if (-not $pw) {
    $pw = ([guid]::NewGuid().ToString('N')).Substring(0, 16)
    $generated = $true
}
$dataDir = Join-Path $Dir 'data'
$envContent = @"
# CloudPan 运行配置（由一键安装脚本自动生成；含管理员初始密码，请勿泄露/提交到 Git）
# 仅首次初始化建库时读取 CP_ADMIN_USER / CP_ADMIN_PASSWORD，之后修改请使用管理后台或 cloudpan reset-admin
CP_PORT=$Port
CP_DATA=$dataDir
CP_DB=sqlite
CP_PUBLIC_URL=
CP_EDITION=community
CP_APPSTORE_URL=$StoreUrl
CP_ADMIN_USER=$AdminUser
CP_ADMIN_PASSWORD=$pw
"@
$envContent += "`r`n"
$envFile = Join-Path $Dir 'env.local'
[IO.File]::WriteAllText($envFile, $envContent, (New-Object System.Text.UTF8Encoding($false)))
try {
    $acl = Get-Acl -LiteralPath $envFile
    $acl.SetAccessRuleProtection($true, $false)
    $me = [Security.Principal.WindowsIdentity]::GetCurrent().Name
    $rule = New-Object Security.AccessControl.FileSystemAccessRule($me, 'FullControl', 'Allow')
    $acl.AddAccessRule($rule)
    if (Is-Admin) {
        $sys = New-Object Security.AccessControl.FileSystemAccessRule('NT AUTHORITY\SYSTEM', 'FullControl', 'Allow')
        $acl.AddAccessRule($sys)
    }
    Set-Acl -LiteralPath $envFile -AclObject $acl
} catch { Warn '未能收紧 env.local 文件权限，请自行确保该文件不被他人读取' }
Set-Content -LiteralPath (Join-Path $Dir 'cloudpan.meta') -Value "MODE=$Mode`r`nVERSION=$Version`r`nINSTALL_ROOT=$Dir`r`nLOG=$(Join-Path $Dir 'logs\cloudpan.log')`r`n" -Encoding ASCII
Write-Runner $Dir
Add-UserPath $Dir

$ctl = Join-Path $Dir 'cloudpanctl.ps1'
if (-not $NoStart) {
    Register-Service $Dir
    if (Wait-Health $Port ($Version.TrimStart('v'))) {
        Say '服务健康检查通过'
    } else {
        Warn '健康检查超时，最近日志：'
        $log = Join-Path $Dir 'logs\cloudpan.log'
        if (Test-Path $log) { Get-Content -LiteralPath $log -Tail 30 | ForEach-Object { Write-Host $_ } }
        Die '服务启动失败，请检查上方日志'
    }
}
$showPw = if ($generated -and -not $AdminPassword) { $pw } else { '' }
Print-Summary $Mode $showPw $Dir $ctl
} finally {
    if (Test-Path $tmpDir) { Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue }
}