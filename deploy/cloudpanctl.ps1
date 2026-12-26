#Requires -Version 5.1
<#
CloudPan Windows 管理脚本
用法: powershell -ExecutionPolicy Bypass -File cloudpanctl.ps1 <start|stop|restart|status|logs [N]|upgrade [--version vX.Y.Z]|uninstall [-Purge]>
#>
[CmdletBinding()]
param(
    [Parameter(Position = 0)][string]$Command = 'status',
    [Parameter(Position = 1)][string]$Arg1 = '',
    [switch]$Purge,
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$Rest = @()
)
$ErrorActionPreference = 'Stop'
$Dir = $PSScriptRoot
$EnvFile = Join-Path $Dir 'env.local'
$MetaFile = Join-Path $Dir 'cloudpan.meta'
$Exe = Join-Path $Dir 'cloudpan.exe'
$Runner = Join-Path $Dir 'cloudpan-run.cmd'
$TaskName = 'CloudPan'
$LogFile = Join-Path $Dir 'logs\cloudpan.log'

function Say([string]$m) { Write-Host "[cloudpanctl] $m" }
function Die([string]$m) { Write-Host "[cloudpanctl] 错误: $m" -ForegroundColor Red; exit 1 }
if (-not (Test-Path $EnvFile)) { Die "未找到配置文件 $EnvFile" }

function Load-Env {
    foreach ($line in Get-Content -LiteralPath $EnvFile -Encoding UTF8) {
        $t = $line.Trim()
        if (-not $t -or $t.StartsWith('#')) { continue }
        $i = $t.IndexOf('=')
        if ($i -lt 1) { continue }
        $k = $t.Substring(0, $i).Trim()
        $v = $t.Substring($i + 1)
        Set-Item -Path "Env:$k" -Value $v
    }
    if (-not $env:CP_PORT) { $env:CP_PORT = '18322' }
}
Load-Env

function Get-CloudPanProc {
    Get-Process -Name 'cloudpan' -ErrorAction SilentlyContinue | Where-Object {
        try { $_.Path -and ([IO.Path]::GetFullPath($_.Path) -ieq [IO.Path]::GetFullPath($Exe)) } catch { $false }
    }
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
function Test-Task {
    return ((Invoke-Schtasks /Query /TN $TaskName) -eq 0)
}
function Get-HealthCode {
    try {
        $r = Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:$($env:CP_PORT)/api/site/public" -TimeoutSec 2
        return [string]$r.StatusCode
    } catch { return '000' }
}
function Start-Service {
    if (-not (Test-Path $Exe)) { Die "找不到可执行文件 $Exe" }
    if (Get-CloudPanProc) { Say 'CloudPan 已在运行'; return }
    if (Test-Task) {
        $null = Invoke-Schtasks /Run /TN $TaskName
        Start-Sleep -Seconds 2
        if (Get-CloudPanProc) { Say '已通过计划任务启动 CloudPan'; return }
    }
    if (-not (Test-Path $Runner)) { Die "缺少启动包装脚本 $Runner" }
    Say '后台启动 CloudPan ...'
    Start-Process -FilePath 'cmd.exe' -ArgumentList "/c `"$Runner`"" -WindowStyle Hidden
}
function Stop-Service {
    $procs = @(Get-CloudPanProc)
    # 先清理本安装目录数据目录下的插件子进程，避免核心被强杀后残留
    $appsPrefix = [IO.Path]::GetFullPath((Join-Path $Dir 'data\apps')).TrimEnd('\') + '\'
    $pluginProcs = @(Get-Process -ErrorAction SilentlyContinue | Where-Object {
        try { $_.Path -and ([IO.Path]::GetFullPath($_.Path)).StartsWith($appsPrefix, [StringComparison]::OrdinalIgnoreCase) } catch { $false }
    })
    if (Test-Task) { $null = Invoke-Schtasks /End /TN $TaskName }
    foreach ($p in $procs) {
        try { Stop-Process -Id $p.Id -Force -ErrorAction Stop; Say "已停止进程 PID $($p.Id)" } catch {}
    }
    foreach ($p in $pluginProcs) {
        try { Stop-Process -Id $p.Id -Force -ErrorAction Stop } catch {}
    }
    if ($procs.Count -eq 0 -and $pluginProcs.Count -eq 0) { Say '未在运行' }
}
function Show-Status {
    Say "目录: $Dir"
    Say "端口: $($env:CP_PORT)  数据目录: $($env:CP_DATA)  数据库: $($env:CP_DB)"
    if (Test-Task) { Say "自启动: Windows 计划任务 $TaskName 已注册" } else { Say '自启动: 未注册计划任务' }
    $procs = @(Get-CloudPanProc)
    if ($procs.Count -gt 0) { Say "进程: PID $($procs[0].Id) 运行中" } else { Say '进程: 未运行' }
    $code = Get-HealthCode
    if ($code -eq '200') { Say "健康检查: 正常 (HTTP 200)  访问地址: http://127.0.0.1:$($env:CP_PORT)/" }
    else { Say "健康检查: 异常 (HTTP $code)"; exit 1 }
}
function Show-Logs([string]$n) {
    $num = 80
    if ($n -and ($n -match '^\d+$')) { $num = [int]$n }
    if (-not (Test-Path $LogFile)) { Die "日志文件不存在: $LogFile" }
    Get-Content -LiteralPath $LogFile -Tail $num
}
function Uninstall-Service {
    Stop-Service
    if (Test-Task) {
        $null = Invoke-Schtasks /Delete /TN $TaskName /F
        Say "已移除计划任务 $TaskName"
    }
    try {
        $old = [Environment]::GetEnvironmentVariable('Path', 'User')
        if ($old) {
            $items = $old -split ';' | Where-Object { $_ -and ($_ -ine $Dir) }
            [Environment]::SetEnvironmentVariable('Path', ($items -join ';'), 'User')
        }
    } catch {}
    if ($Purge) {
        $full = [IO.Path]::GetFullPath($Dir).TrimEnd('\')
        $root = [IO.Path]::GetPathRoot($full).TrimEnd('\')
        if (-not $full -or $full -ieq $root -or $full -match '^[A-Za-z]:\\Windows$') { Die "拒绝删除目录: $Dir" }
        if (-not (Test-Path (Join-Path $Dir 'env.local')) -and -not (Test-Path (Join-Path $Dir 'cloudpan.meta'))) { Die "目录不像 CloudPan 安装目录，拒绝删除: $Dir" }
        Set-Location $env:TEMP
        Remove-Item -LiteralPath $Dir -Recurse -Force
        Say "已彻底删除安装目录与数据: $Dir"
    } else {
        Say "已停止服务并移除自启动；安装目录与数据仍保留在: $Dir"
        Say "如需彻底删除请执行: powershell -ExecutionPolicy Bypass -File `"$Dir\cloudpanctl.ps1`" uninstall -Purge"
    }
}

switch ($Command.ToLowerInvariant()) {
    'start' { Start-Service }
    'stop' { Stop-Service }
    'restart' { Stop-Service; Start-Sleep -Seconds 1; Start-Service }
    'status' { Show-Status }
    'logs' { Show-Logs $Arg1 }
    'upgrade' {
        if (-not (Test-Path $Exe)) { Die "找不到可执行文件 $Exe" }
        $upArgs = @()
        if ($Arg1) { $upArgs += $Arg1 }
        if ($Rest) { $upArgs += $Rest }
        & $Exe upgrade @upArgs
        exit $LASTEXITCODE
    }
    'uninstall' { Uninstall-Service }
    default { Die "未知命令: $Command（可用: start|stop|restart|status|logs|upgrade|uninstall）" }
}