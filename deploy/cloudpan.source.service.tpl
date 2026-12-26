[Unit]
Description=CloudPan self-hosted cloud drive (source build)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=__WORKDIR__
EnvironmentFile=__ROOT__/env.local
ExecStart=__WORKDIR__/cloudpan
Restart=always
RestartSec=3
KillMode=process
TimeoutStopSec=20
LimitNOFILE=65535
StandardOutput=append:__LOG__
StandardError=append:__LOG__
SyslogIdentifier=cloudpan

[Install]
WantedBy=multi-user.target
