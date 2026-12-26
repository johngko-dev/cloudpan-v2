#Requires -Version 5.1
<#
CloudPan Windows 公开升级入口：与管理台在线更新共用同一 Go updater 引擎（自动识别二进制版/源码版）。
用法：双击 upgrade.bat，或 powershell -ExecutionPolicy Bypass -File upgrade.ps1 [-Version vX.Y.Z]
可选环境变量：HTTPS_PROXY（访问 GitHub 的网络代理）、CP_UPDATE_PROXY（下载地址前缀镜像）
#>
[CmdletBinding()]
param([string]$Version = '')
$ErrorActionPreference = 'Stop'
$Dir = $PSScriptRoot
$exe = Join-Path $Dir 'cloudpan.exe'
if (-not (Test-Path $exe)) { $exe = Join-Path $Dir 'server\cloudpan.exe' }
if (-not (Test-Path $exe)) { throw '未找到 CloudPan 可执行文件 cloudpan.exe' }
$upArgs = @('upgrade')
if ($Version) { $upArgs += @('--version', $Version) }
& $exe @upArgs
exit $LASTEXITCODE
