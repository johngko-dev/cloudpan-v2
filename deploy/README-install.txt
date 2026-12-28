# CloudPan 二进制包安装说明
#
# 推荐直接使用在线一键安装命令（见项目 README「一键在线安装部署」）。
#
# 也可以下载对应平台压缩包后，在包目录内运行本地一键部署：
#   Linux / macOS:  bash install.sh
#   Windows x64:    powershell -ExecutionPolicy Bypass -File .\install.ps1
#                   （也可直接双击 install.bat；在解压目录直接双击 start.bat 会自动完成安装并启动）
#
# 默认端口：18322
# 默认数据目录：<安装目录>/data
# 默认本地 C 盘挂载目录：<安装目录>/storage/c
# 应用中心固定从 https://yun.johngko.com/appstore/v1 下载并验签插件，
# 本包中不包含任何插件源码、插件二进制或插件资源。
#
# 常用管理命令（安装完成后）：
#   Linux / macOS: cloudpanctl status|logs|restart|stop|uninstall [--purge]
#   Windows:       powershell -ExecutionPolicy Bypass -File "%LOCALAPPDATA%\Programs\CloudPan\cloudpanctl.ps1" status
#                  安装目录内同样提供 start.bat / stop.bat / restart.bat / status.bat / logs.bat / upgrade.bat 可直接双击