# 读取 VERSION 并把版本、提交号、构建时间注入二进制。
# 用法: pwsh -File scripts/build.ps1 [-OutDir <目录>]
param(
    [string]$OutDir = "bin"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
try {
    $version = (Get-Content VERSION -Raw).Trim()
    $commit = "none"
    if (Test-Path .git) { $commit = (git rev-parse --short HEAD 2>$null) }
    if (-not $commit) { $commit = "none" }
    $builtAt = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

    $ldflags = "-s -w -X main.version=$version -X main.commit=$commit -X main.builtAt=$builtAt"
    Write-Host "构建 unionstudio-engine $version ($commit)"

    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
    go build -trimpath -ldflags $ldflags -o "$OutDir/unionstudio-engine.exe" ./cmd/unionstudio-engine
    if ($LASTEXITCODE -ne 0) { throw "go build 失败" }

    $size = [math]::Round((Get-Item "$OutDir/unionstudio-engine.exe").Length / 1MB, 2)
    Write-Host "完成: $OutDir/unionstudio-engine.exe  ($size MB)"

    # 默认社区插件按「插件包」的目录形态发布：plugins/modelscope/ 里放可执行文件和清单，
    # 平台启动时读清单拿参数定义，和第三方插件走完全相同的加载路径。
    # 根目录仍留一份同名 exe，老配置里写的是文件名，换过来也能直接用。
    Write-Host "构建 unionstudio-hub-modelscope $version"
    $plugDir = Join-Path $OutDir "plugins/modelscope"
    New-Item -ItemType Directory -Force -Path $plugDir | Out-Null
    go build -trimpath -ldflags "-s -w" -o "$plugDir/unionstudio-hub-modelscope.exe" ./cmd/hub-modelscope
    if ($LASTEXITCODE -ne 0) { throw "go build 插件失败" }
    Copy-Item -Force "$plugDir/unionstudio-hub-modelscope.exe" "$OutDir/unionstudio-hub-modelscope.exe"
    Copy-Item -Force "packaging/hub-modelscope/plugin.json" "$plugDir/plugin.json"
    $psize = [math]::Round((Get-Item "$plugDir/unionstudio-hub-modelscope.exe").Length / 1MB, 2)
    Write-Host "完成: $OutDir/plugins/modelscope/  ($psize MB)"

    # 默认容器（模型仓库页）打成插件包：首次启动解到 plugins/hub/ 并登记。
    # 它只有一个 plugin.json——容器只声明页面，不跑进程。
    # 同一个 zip 也可以在设置里重新安装，删掉容器后靠它恢复。
    $packDir = Join-Path $OutDir "packaging"
    New-Item -ItemType Directory -Force -Path $packDir | Out-Null
    $coreZip = Join-Path $packDir "hub-core.zip"
    if (Test-Path -LiteralPath $coreZip) { Remove-Item -LiteralPath $coreZip -Force }
    Compress-Archive -Path "packaging/hub-core/*" -DestinationPath $coreZip -CompressionLevel Optimal
    Write-Host "完成: $OutDir/packaging/hub-core.zip"
}
finally {
    Pop-Location
}
