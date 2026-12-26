#Requires -Version 5.1
<#
CloudPan 公开源码版构建脚本（Windows，不依赖作者私有脚本）：
  构建前端 → 嵌入 server\internal\web\dist → 编译 server\cloudpan.exe 并复制到安装根目录 cloudpan.exe
用法: powershell -ExecutionPolicy Bypass -File .\build.ps1
可选环境变量: CP_VERSION（如 v2.6.1，构建时去掉前导 v 注入版本号）
#>
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$Root = $PSScriptRoot
$Version = if ($env:CP_VERSION) { $env:CP_VERSION } else { 'dev' }
$Ver = $Version.TrimStart('v')
if (-not $Ver) { $Ver = 'dev' }

$env:Path = $env:Path + ';C:\Program Files\Go\bin;C:\Program Files\nodejs;' + (Join-Path $env:LOCALAPPDATA 'Programs\Go\bin')
function Need([string]$cmd, [string]$hint) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) { throw "缺少命令 $cmd：$hint" }
}
Need 'go' '请安装 Go 1.27+'
Need 'node' '请安装 Node.js 18+'
Need 'npm' '请安装 npm'

Write-Host "[build] CloudPan 源码构建（版本 $Ver）"
Write-Host '[build] 1/3 安装前端依赖并构建'
Push-Location (Join-Path $Root 'web')
try {
    & npm ci --no-audit --no-fund
    if ($LASTEXITCODE -ne 0) { throw 'npm ci 失败' }
    if (Test-Path 'scripts\check-app-registry.mjs') {
        & node 'scripts\check-app-registry.mjs'
        if ($LASTEXITCODE -ne 0) { throw '应用注册表对账失败' }
    }
    & npm run build
    if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
} finally { Pop-Location }

Write-Host '[build] 2/3 嵌入前端产物'
$embedded = Join-Path $Root 'server\internal\web\dist'
if (Test-Path -LiteralPath $embedded) { Remove-Item -LiteralPath $embedded -Recurse -Force }
New-Item -ItemType Directory -Path $embedded -Force | Out-Null
Copy-Item -Path (Join-Path $Root 'web\dist\*') -Destination $embedded -Recurse -Force
New-Item -ItemType File -Path (Join-Path $embedded '.keep') -Force | Out-Null

Write-Host '[build] 3/3 编译后端'
Push-Location (Join-Path $Root 'server')
try {
    & go mod download
    if ($LASTEXITCODE -ne 0) { throw 'go mod download 失败' }
    $out = Join-Path $Root 'server\cloudpan.exe'
    if (Test-Path -LiteralPath $out) { Remove-Item -LiteralPath $out -Force }
    $env:CGO_ENABLED = '0'
    & go build -trimpath -ldflags "-s -w -X cloudpan/internal/handler.Version=$Ver" -o $out .
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $out)) { throw '后端编译失败' }
} finally { Pop-Location }
Copy-Item -LiteralPath (Join-Path $Root 'server\cloudpan.exe') -Destination (Join-Path $Root 'cloudpan.exe') -Force
Write-Host "[build] 完成：$(Join-Path $Root 'cloudpan.exe')（版本 $Ver）"
