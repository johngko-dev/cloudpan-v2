[Unit]
Description=CloudPan self-hosted cloud drive
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=__DIR__
EnvironmentFile=__DIR__/env.local
ExecStart=__DIR__/cloudpan
Restart=always
RestartSec=3
KillMode=mixed
TimeoutStopSec=20
LimitNOFILE=65535
StandardOutput=append:__LOG__
StandardError=append:__LOG__
SyslogIdentifier=cloudpan

[Install]
WantedBy=multi-user.target