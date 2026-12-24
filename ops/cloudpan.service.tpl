[Unit]
Description=CloudPan self-hosted cloud drive
After=network-online.target mysqld.service mariadb.service
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=__ROOT__/server
EnvironmentFile=__ROOT__/env.local
ExecStart=__ROOT__/server/cloudpan
Restart=always
RestartSec=3
KillMode=mixed
TimeoutStopSec=20
LimitNOFILE=65535
StandardOutput=append:/var/log/cloudpan/cloudpan.log
StandardError=append:/var/log/cloudpan/cloudpan.log
SyslogIdentifier=cloudpan

[Install]
WantedBy=multi-user.target
