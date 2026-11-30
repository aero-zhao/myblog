#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
IT 运维个人博客 + 网盘资源管理后台
纯 Python 3 标准库实现，无需第三方依赖。
"""
import os
import sys
import re
import io
import html
import json
import time
import shutil
import subprocess
import socket
import tarfile
import datetime
import sqlite3
import hashlib
import secrets
import signal
import tempfile
import threading
import ipaddress
import traceback
from http.server import BaseHTTPRequestHandler, HTTPServer
from html.parser import HTMLParser
from socketserver import ThreadingMixIn
from urllib.parse import urlparse, parse_qs, quote
from urllib.request import Request, urlopen
import ssl

BASE_DIR = os.path.dirname(os.path.abspath(__file__))
DB_PATH = os.path.join(BASE_DIR, "data", "blog.db")
STATIC_DIR = os.path.join(BASE_DIR, "static")
UPLOAD_DIR = os.path.join(STATIC_DIR, "uploads")
IMAGE_MIME = {"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg",
              "gif": "image/gif", "webp": "image/webp"}
BACKUP_DIR = os.path.join(BASE_DIR, "backup")
LOG_DIR = os.path.join(BASE_DIR, "logs")
LOG_FILE = os.path.join(LOG_DIR, "app.log")
APP_VERSION = "2026.11.27"
MAX_IMPORT_BYTES = 80 * 1024 * 1024
PORT_FILE = os.path.join(BASE_DIR, "data", "port.conf")
HOST = os.environ.get("MYBLOG_HOST") or "0.0.0.0"


def _env_port():
    """环境变量优先；非法值忽略，交给端口文件/默认值兜底。"""
    raw = (os.environ.get("MYBLOG_PORT") or "").strip()
    if not re.match(r"^\d{1,5}$", raw):
        return None
    n = int(raw)
    return n if 1 <= n <= 65535 else None


def read_port_setting():
    """读取后台保存的端口；文件不存在或非法时返回 None。"""
    try:
        with open(PORT_FILE, "r", encoding="utf-8") as f:
            raw = f.read().strip()
        if not re.match(r"^\d{1,5}$", raw):
            return None
        n = int(raw)
        if 1 <= n <= 65535:
            return n
    except (OSError, ValueError):
        return None
    return None


def save_port_setting(n):
    """原子写入端口文件；服务重启后 app 才会读取并生效。"""
    os.makedirs(os.path.dirname(PORT_FILE), exist_ok=True)
    tmp = PORT_FILE + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        f.write("%d\n" % int(n))
    os.replace(tmp, PORT_FILE)


PORT = _env_port() or read_port_setting() or 80

SESSIONS = {}
SESSION_TTL_DEFAULT = 12 * 3600
SESSION_IDLE_DEFAULT = 0
FB_LAST = {}          # 反馈提交限流：ip -> 上次提交时间戳
GB_LAST = {}          # 留言板提交限流
LA_LAST = {}          # 友链申请提交限流
ACTIVE_RUNTIME = {"mode": "thread", "workers": 1, "pid": os.getpid()}
_CPU_LAST = {"t": 0.0, "total": 0, "idle": 0}

# 文章分类（后台可选项，首页可筛选）
CATEGORIES = [
    ("桌面", "PC、终端、办公环境与桌面运维"),
    ("IDC", "机房、服务器上架、带外管理与硬件"),
    ("网络", "交换路由、防火墙、链路与抓包排障"),
    ("系统", "Linux/Windows 系统、性能与安全加固"),
    ("应用", "中间件、数据库、业务部署与调优"),
    ("架构", "集群、高可用、容量与方案设计"),
    ("代码", "脚本、自动化、开发与配置管理"),
    ("容器", "Docker、Kubernetes、镜像与编排"),
    ("AI", "大模型部署、RAG、Agent 与推理调优"),
    ("安全", "基线、审计、漏洞与应急响应"),
]
CAT_NAMES = [c[0] for c in CATEGORIES]
DEFAULT_CAT = "系统"
SITE_START_DEFAULT = "2026-11-27"
SITE_ABOUT_DEFAULT = (
    "这是一个运维分享站，也是我的个人爱好。资源有限，所以坚持精简："
    "能少一个进程就少一个，能少一层依赖就少一层，把 CPU、内存和带宽尽量留给真正要跑的技术，"
    "而不是花在页面的花哨上。\n\n"
    "内容围绕 Linux、Nginx、备份恢复、监控告警，有自己整理的笔记，"
    "也有读到的好文，转载会注明来源。没有任何收益，也不打算有 —— 更新随缘。")

# ---------------------------------------------------------------- 数据库

SCHEMA = """
CREATE TABLE IF NOT EXISTS posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    summary TEXT DEFAULT '',
    category TEXT DEFAULT '系统',
    content TEXT DEFAULT '',
    tags TEXT DEFAULT '',
    published INTEGER DEFAULT 1,
    pending_review INTEGER DEFAULT 0,
    created_at TEXT DEFAULT '',
    updated_at TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS cats (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL,
    desc TEXT DEFAULT '',
    sort INTEGER DEFAULT 0,
    enabled INTEGER DEFAULT 1
);
CREATE TABLE IF NOT EXISTS links (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    provider TEXT DEFAULT '',
    url TEXT DEFAULT '',
    code TEXT DEFAULT '',
    note TEXT DEFAULT '',
    sort INTEGER DEFAULT 0,
    enabled INTEGER DEFAULT 1
);
CREATE TABLE IF NOT EXISTS friends (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    url TEXT DEFAULT '',
    logo TEXT DEFAULT '',
    note TEXT DEFAULT '',
    sort INTEGER DEFAULT 0,
    enabled INTEGER DEFAULT 1
);
CREATE TABLE IF NOT EXISTS guestbook (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT DEFAULT '',
    contact TEXT DEFAULT '',
    content TEXT DEFAULT '',
    ip TEXT DEFAULT '',
    ua TEXT DEFAULT '',
    created_at TEXT DEFAULT '',
    visible INTEGER DEFAULT 1
);
CREATE TABLE IF NOT EXISTS link_apps (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT DEFAULT '',
    url TEXT DEFAULT '',
    logo TEXT DEFAULT '',
    note TEXT DEFAULT '',
    contact TEXT DEFAULT '',
    ip TEXT DEFAULT '',
    ua TEXT DEFAULT '',
    created_at TEXT DEFAULT '',
    status TEXT DEFAULT 'pending'
);
CREATE TABLE IF NOT EXISTS feedback (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT DEFAULT 'suggest',
    content TEXT NOT NULL,
    contact TEXT DEFAULT '',
    page TEXT DEFAULT '',
    ip TEXT DEFAULT '',
    ua TEXT DEFAULT '',
    created_at TEXT DEFAULT '',
    handled INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS post_perms (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL,
    user_id INTEGER NOT NULL,
    granted_by INTEGER DEFAULT 0,
    created_at TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS access_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ip TEXT DEFAULT '',
    method TEXT DEFAULT '',
    path TEXT DEFAULT '',
    status INTEGER DEFAULT 0,
    referer TEXT DEFAULT '',
    ua TEXT DEFAULT '',
    note TEXT DEFAULT '',
    created_at TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS ip_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ip TEXT NOT NULL,
    mode TEXT DEFAULT 'black',
    note TEXT DEFAULT '',
    enabled INTEGER DEFAULT 1,
    expires_at TEXT DEFAULT '',
    created_at TEXT DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_access_ip ON access_log(ip);
CREATE INDEX IF NOT EXISTS idx_access_time ON access_log(created_at);
CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT UNIQUE NOT NULL,
    password TEXT NOT NULL,
    realname TEXT DEFAULT '',
    role TEXT DEFAULT 'editor',
    enabled INTEGER DEFAULT 1,
    need_review INTEGER DEFAULT 0,
    group_id INTEGER DEFAULT 0,
    created_at TEXT DEFAULT '',
    last_login TEXT DEFAULT '',
    failed_count INTEGER DEFAULT 0,
    locked_until INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS user_groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL,
    note TEXT DEFAULT '',
    sort INTEGER DEFAULT 0,
    enabled INTEGER DEFAULT 1,
    created_at TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sessions (
    sid TEXT PRIMARY KEY,
    uid INTEGER DEFAULT 0,
    username TEXT DEFAULT '',
    role TEXT DEFAULT '',
    created_at REAL DEFAULT 0,
    last_at REAL DEFAULT 0,
    ip TEXT DEFAULT '',
    ua TEXT DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_uid ON sessions(uid);
"""


def now_str():
    return time.strftime("%Y-%m-%d %H:%M", time.localtime())


def hash_pw(pw):
    return hashlib.sha256(("myblog$" + pw).encode("utf-8")).hexdigest()


def conn():
    c = sqlite3.connect(DB_PATH)
    c.row_factory = sqlite3.Row
    return c


SEED_POSTS = [
    (
        "CentOS 7 上线初始化与安全加固清单",
        "新机器交付后必做的 10 件事：账号、时间同步、防火墙、内核参数、日志留存。",
        "系统",
        "系统初始化,安全加固,CentOS",
        """## 1. 账号与登录

- 禁用 root 直接登录，建立个人账号并加入 wheel 组
- 强制密钥登录：`PasswordAuthentication no`
- 登录失败锁定：`yum install -y fail2ban && systemctl enable fail2ban`

## 2. 时间与基础环境

```
yum install -y chrony && systemctl enable --now chronyd
timedatectl set-timezone Asia/Shanghai
```

## 3. 防火墙与端口

```
firewall-cmd --permanent --add-service=ssh
firewall-cmd --permanent --add-service=http
firewall-cmd --reload
firewall-cmd --list-all
```

## 4. 内核与文件句柄

```
cat >> /etc/security/limits.d/99-nofile.conf <<'EOF'
*  soft  nofile  65535
*  hard  nofile  65535
EOF
sysctl -w net.ipv4.tcp_tw_reuse=1
```

## 5. 日志与审计

- rsyslog 保留 30 天，`/etc/logrotate.d/syslog` 调整 rotate
- 关键目录变更审计：`auditctl -w /etc -p wa -k etc_change`

> 交付前用 `ss -lntp`、`systemctl list-units --failed` 复核一遍。""",
    ),
    (
        "Nginx 反向代理与 HTTPS 配置速查",
        "从零配置 nginx 反向代理、gzip、缓存头与 Let's Encrypt 证书自动续期。",
        "网络",
        "Nginx,HTTPS,反向代理",
        """## 基础反代模板

```
server {
    listen 80;
    server_name example.com;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 60s;
    }
}
```

## 证书签发

```
yum install -y certbot python2-certbot-nginx
certbot --nginx -d example.com --agree-tos -m you@example.com
```

自动续期检查：`systemctl list-timers | grep certbot`，或加一条 cron：

```
0 3 * * * /usr/bin/certbot renew --quiet --post-hook "nginx -s reload"
```

## 常见坑

- 502 多半是后端没起来或 `proxy_pass` 端口写错，先看 `nginx -t` 与后端日志
- 上传大文件报 413：`client_max_body_size 100m;`
- 静态资源缓存：`expires 7d; add_header Cache-Control "public";`""",
    ),
    (
        "Docker 常用运维命令与故障排查",
        "容器起不来、镜像拉不动、磁盘被占满——高频问题的处理路径。",
        "容器",
        "Docker,容器,排障",
        """## 日常命令

```
docker ps -a --format 'table {{.Names}}\\t{{.Status}}\\t{{.Ports}}'
docker stats --no-stream
docker system df
docker logs -f --tail 200 <容器名>
```

## 磁盘被占满

```
docker system prune -a --volumes   # 谨慎：会删除未使用镜像与卷
du -sh /var/lib/docker/*
journalctl --vacuum-size=200M
```

## 容器时区不对

`-e TZ=Asia/Shanghai -v /etc/localtime:/etc/localtime:ro`

## 网络排查

```
docker network inspect <网络名>
docker exec -it <容器> sh -c 'ping -c2 8.8.8.8; cat /etc/resolv.conf'
```

> 生产环境建议给容器加 `--restart=always` 并配置 `log-opts max-size=50m`，避免日志打爆磁盘。""",
    ),
    (
        "Linux 性能排查：CPU、内存、IO 三板斧",
        "用 top / vmstat / iostat / pidstat 快速定位负载来源的套路。",
        "系统",
        "性能排查,监控,Linux",
        """## 先看整体

```
uptime
vmstat 1 5
```

重点看 `r`（运行队列）、`si/so`（换页）、`wa`（IO 等待）。

## CPU 高

```
top -b -n1 | head -15
pidstat -u 1 5
```

## 内存与 OOM

```
free -m
dmesg | grep -i 'out of memory'
ps aux --sort=-rss | head -10
```

## IO 高

```
iostat -x 1 3
iotop -oP
```

`%util` 接近 100 且 `await` 飙高，基本可以判定磁盘瓶颈。

## 定位到进程之后

- 线程级：`top -Hp <pid>` 找高占用线程，再 `jstack`/`gdb`
- 连接级：`ss -s`、`ss -tn state established | wc -l`""",
    ),
    (
        "K8s 三节点集群从零搭建（kubeadm + containerd）",
        "CentOS 7 上 1 master + 2 worker 的实操顺序，含内核参数、网络插件与 join 排错。",
        "容器",
        "k8s,kubeadm,containerd,集群",
        """## 0. 前置条件

- 三台 2C4G 以上、磁盘 ≥ 40G，节点间 6443/10250/2379-2380/4789(UDP) 互通
- 关闭 swap：`swapoff -a && sed -i '/swap/s/^/#/' /etc/fstab`
- 主机名与 hosts 解析必须一致，否则 kubelet 证书校验会失败

```
hostnamectl set-hostname k8s-m1
cat >> /etc/hosts <<'EOF'
192.168.10.11 k8s-m1
192.168.10.12 k8s-w1
192.168.10.13 k8s-w2
EOF
```

## 1. 内核与模块

```
cat > /etc/modules-load.d/k8s.conf <<'EOF'
overlay
br_netfilter
EOF
modprobe overlay && modprobe br_netfilter

cat > /etc/sysctl.d/k8s.conf <<'EOF'
net.bridge.bridge-nf-call-iptables = 1
net.bridge.bridge-nf-call-ip6tables = 1
net.ipv4.ip_forward = 1
EOF
sysctl --system
```

**关键点**：CentOS 7 内核 3.10 默认不允许容器跑大量 Pod，遇到 `too many open files` 先调 `fs.file-max` 与 `LimitNOFILE`。

## 2. 安装 containerd 与 kubeadm

```
yum install -y yum-utils device-mapper-persistent-data lvm2
yum-config-manager --add-repo https://mirrors.aliyun.com/docker-ce/linux/centos/docker-ce.repo
yum install -y containerd.io
containerd config default > /etc/containerd/config.toml
sed -i 's/SystemdCgroup = false/SystemdCgroup = true/' /etc/containerd/config.toml
systemctl enable --now containerd

cat > /etc/yum.repos.d/kubernetes.repo <<'EOF'
[kubernetes]
name=Kubernetes
baseurl=https://mirrors.aliyun.com/kubernetes/yum/repos/kubernetes-el7-x86_64/
enabled=1
gpgcheck=0
EOF
yum install -y kubelet-1.23.6 kubeadm-1.23.6 kubectl-1.23.6 --disableexcludes=kubernetes
systemctl enable --now kubelet
```

## 3. 初始化 master

```
kubeadm init --apiserver-advertise-address=192.168.10.11 \\
  --pod-network-cidr=10.244.0.0/16 \\
  --image-repository registry.aliyuncs.com/google_containers \\
  --kubernetes-version v1.23.6
mkdir -p $HOME/.kube && cp /etc/kubernetes/admin.conf $HOME/.kube/config
kubectl apply -f https://docs.projectcalico.org/manifests/calico.yaml
```

worker 节点执行 init 输出的 `kubeadm join` 命令即可；令牌过期用 `kubeadm token create --print-join-command` 重新生成。

## 4. 验收与常见坑

```
kubectl get nodes -o wide
kubectl get pods -A -o wide | grep -v Running
```

- `coredns 一直 ContainerCreating`：多为 `--pod-network-cidr` 与 calico 网段冲突
- `kubelet 反复重启`：`journalctl -u kubelet -n 50`，九成是 swap 未关或 cgroup 驱动没改
- `join 时报 certificate expired`：master 与节点时间不同步，先校时再重签""",
    ),
    (
        "K8s 日常运维与 Pod 排障手册",
        "节点维护、Pod 起不来、OOMKilled、资源限制与 HPA 的实战套路。",
        "容器",
        "k8s,排障,资源限制,HPA",
        """## 节点维护

```
kubectl cordon k8s-w1                 # 停止调度
kubectl drain k8s-w1 --ignore-daemonsets --delete-emptydir-data
# 维护完
kubectl uncordon k8s-w1
```

## Pod 排障顺序

```
kubectl get pod -o wide
kubectl describe pod <pod>      # 先看 Events 段，答案通常在这
kubectl logs <pod> --previous   # 崩溃前的上一个容器日志
kubectl exec -it <pod> -- sh
```

## 高频状态码对照

- `ImagePullBackOff`：镜像名/私库认证/网络，先 `crictl pull <image>` 单独验证
- `CrashLoopBackOff`：看 `--previous` 日志；探针配置错误也会触发重启
- `Pending`：资源不足或亲和性/污点不匹配，`kubectl describe` 的 Events 会直说
- `OOMKilled`：`kubectl get pod -o jsonpath='{.status.containerStatuses[0].lastState}'`

## 资源限制建议

```
resources:
  requests: { cpu: "100m", memory: "128Mi" }
  limits:   { cpu: "500m", memory: "512Mi" }
```

requests 决定调度，limits 决定 cgroup 上限；只写 limits 不写 requests 会让调度按 0 算，节点容易被塞爆。

## HPA 快速验证

```
kubectl autoscale deployment web --cpu-percent=60 --min=2 --max=6
kubectl get hpa -w
```

> 观察 HPA 不生效：先确认 metrics-server 正常（`kubectl top pods` 能出数），再查 Pod 是否配了 requests。""",
    ),
    (
        "K8s 集群备份、证书续期与版本升级",
        "etcd 快照、kubeadm 证书到期处理、小版本滚动升级的检查清单。",
        "架构",
        "k8s,etcd,备份,升级,高可用",
        """## etcd 快照（集群唯一的状态源）

```
ETCDCTL_API=3 etcdctl --endpoints=https://127.0.0.1:2379 \\
  --cacert=/etc/kubernetes/pki/etcd/ca.crt \\
  --cert=/etc/kubernetes/pki/etcd/server.crt \\
  --key=/etc/kubernetes/pki/etcd/server.key \\
  snapshot save /data/backup/etcd-$(date +%F-%H%M).db
```

恢复要在**所有 etcd 节点停服**后做：

```
systemctl stop kubelet
mv /var/lib/etcd /var/lib/etcd.bak
ETCDCTL_API=3 etcdctl snapshot restore /data/backup/etcd-xxx.db \\
  --data-dir /var/lib/etcd
systemctl start kubelet
```

建议 cron 每天一次快照 + 异地保留 7 天，恢复演练每季度一次。

## 证书到期

kubeadm 1.20+ 的证书默认 1 年，典型症状是 `kubectl` 报 `x509: certificate has expired`。

```
kubeadm certs check-expiration
kubeadm certs renew all
# 之后重启控制面组件
docker restart $(docker ps -q -f name=kube-apiserver)
```

## 版本升级（小版本滚动）

1. 备份 etcd + 导出全部工作负载 `kubectl get all -A -o yaml > all.yaml`
2. master 逐个升级：`yum install -y kubeadm-1.24.x` → `kubeadm upgrade plan` → `apply` → 升级 kubelet/kubectl
3. worker 依次 drain → 升级 → uncordon
4. 全程不要跨两个小版本；升级前确认 CNI 与 CSI 驱动兼容性""",
    ),
    (
        "Docker 镜像瘦身与私有镜像仓库落地",
        "多阶段构建、层缓存、清理策略，以及 registry + Nginx 反代 + 认证的私有仓库。",
        "容器",
        "Docker,镜像,Harbor,registry",
        """## 镜像瘦身三招

**多阶段构建**，把编译环境和运行环境分开：

```
FROM golang:1.20 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /out/app .

FROM alpine:3.18
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/app /usr/local/bin/app
CMD ["app"]
```

**合并 RUN 并清缓存**，每条 RUN 都会产生一层：

```
RUN yum install -y nginx && yum clean all && rm -rf /var/cache/yum
```

**选对基础镜像**：`debian:slim` 比 `debian` 小一半，`alpine` 更小但要注意 glibc 依赖（Java、部分 Python 包需要 `gcompat`）。

查看体积构成：`docker history --no-trunc <image> | head -20`，或用 `dive <image>` 逐层分析。

## 私有 registry

```
docker run -d --name registry --restart=always \\
  -p 5000:5000 -v /data/registry:/var/lib/registry \\
  -e REGISTRY_STORAGE_DELETE_ENABLED=true registry:2
```

Nginx 反代 + Basic 认证（`/etc/nginx/conf.d/registry.conf`）：

```
server {
    listen 443 ssl;
    server_name registry.example.com;
    client_max_body_size 0;
    ssl_certificate     /etc/nginx/cert/registry.pem;
    ssl_certificate_key /etc/nginx/cert/registry.key;
    location / {
        auth_basic "registry";
        auth_basic_user_file /etc/nginx/conf.d/htpasswd;
        proxy_pass http://127.0.0.1:5000;
        proxy_set_header Host $host;
        proxy_read_timeout 900s;
    }
}
```

推送前先登录：`docker login registry.example.com -u admin`。

## 清理与回收

```
docker system df
docker image prune -a --filter "until=168h"
# registry 侧需要跑 GC
registry garbage-collect /etc/docker/registry/config.yml
```

> 生产建议直接用 Harbor（带 UI、项目隔离、镜像扫描、LDAP 集成），registry 适合小规模自建。""",
    ),
    (
        "Docker Compose 落地一套 LNMP + 监控",
        "compose 编排 Nginx/PHP/MySQL/Redis 与 cAdvisor，含健康检查、日志轮转与备份。",
        "应用",
        "Docker Compose,LNMP,监控,编排",
        """## 目录结构

```
/opt/lnmp
├── docker-compose.yml
├── nginx/conf.d/default.conf
├── php/Dockerfile
└── mysql/conf.d/my.cnf
```

## docker-compose.yml

```
version: "3.8"
services:
  nginx:
    image: nginx:1.24-alpine
    ports: ["80:80", "443:443"]
    volumes:
      - ./nginx/conf.d:/etc/nginx/conf.d:ro
      - ./www:/var/www/html:ro
      - ./logs/nginx:/var/log/nginx
    depends_on: [php]
    restart: always
    logging:
      driver: json-file
      options: { max-size: "50m", max-file: "5" }

  php:
    build: ./php
    volumes: ["./www:/var/www/html"]
    environment: { TZ: "Asia/Shanghai" }
    restart: always

  mysql:
    image: mysql:8.0
    command: --default-authentication-plugin=mysql_native_password
    environment:
      MYSQL_ROOT_PASSWORD: "改我"
      MYSQL_DATABASE: "app"
    volumes: ["./data/mysql:/var/lib/mysql", "./mysql/conf.d:/etc/mysql/conf.d:ro"]
    healthcheck:
      test: ["CMD", "mysqladmin", "ping", "-h", "127.0.0.1", "-uroot", "-p改我"]
      interval: 30s
      retries: 5
    restart: always

  redis:
    image: redis:7-alpine
    command: redis-server --appendonly yes
    volumes: ["./data/redis:/data"]
    restart: always

  cadvisor:
    image: gcr.io/cadvisor/cadvisor:v0.47.0
    volumes:
      - /:/rootfs:ro
      - /var/run:/var/run:ro
      - /sys:/sys:ro
      - /var/lib/docker/:/var/lib/docker:ro
    ports: ["8080:8080"]
    restart: always
```

## 上线与备份

```
docker compose up -d
docker compose ps
docker compose logs -f --tail 100 nginx
```

MySQL 备份（放到宿主机 cron，不要放进容器里跑）：

```
docker exec mysql sh -c 'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" app' \\
  | gzip > /data/backup/app-$(date +%F).sql.gz
```

> 常见坑：`depends_on` 只保证启动顺序，不保证服务可用，业务容器要自己写重试；MySQL 数据目录挂载前必须先 `chown 999:999`，否则起不来。""",
    ),
    (
        "机房网络排障：VLAN、链路聚合与丢包定位",
        "二层三层分开看：VLAN 规划、Trunk 配置、bonding 模式选择与丢包抓包定位。",
        "网络",
        "VLAN,链路聚合,bond,丢包,机房",
        """## 先划清故障域

- 同 VLAN 内不通 → 看交换机端口状态、STP、MAC 表
- 跨 VLAN 不通 → 看三层网关、ACL、路由回程
- 时通时不通 / 丢包 → 看链路质量、双工、MTU、聚合配置

## VLAN 与 Trunk

交换机侧（华为/H3C 语法相近）：

```
interface GigabitEthernet0/0/1
 port link-type access
 port default vlan 10
interface GigabitEthernet0/0/2
 port link-type trunk
 port trunk allow-pass vlan 10 20 30
```

服务器侧对应配置（VLAN 子接口）：

```
yum install -y vconfig
vconfig add eth0 10
ip addr add 10.10.10.11/24 dev eth0.10
```

**要点**：access 口上来的流量不带 tag；trunk 口必须两端 allow-pass 列表一致，否则表现为"部分 VLAN 通、部分不通"。

## 链路聚合（bonding）

| 模式 | 含义 | 适用 |
| --- | --- | --- |
| mode 0 | 轮询，无故障检测 | 不推荐 |
| mode 1 | 主备 | 简单冗余，带宽不叠加 |
| mode 4 | LACP | 需交换机侧配静态/LACP 聚合组 |
| mode 6 | balance-alb | 交换机不支持 LACP 时的折中 |

```
cat > /etc/sysconfig/network-scripts/ifcfg-bond0 <<'EOF'
DEVICE=bond0
TYPE=Bond
BONDING_OPTS="mode=4 miimon=100 xmit_hash_policy=layer3+4"
EOF
```

交换机侧必须同步配 `port link-aggregation mode lacp-static`，否则链路抖成"半通"。

## 丢包定位

```
ping -f -s 1472 10.10.10.1      # 探测 MTU
mtr -rw -c 100 目标IP           # 分段丢包
tcpdump -i eth0 -nn 'icmp' -c 20
ethtool -S eth0 | grep -Ei 'drop|error|crc'
```

`ethtool` 里 `rx_crc_errors` 增长 = 物理链路/水晶头问题；`rx_dropped` 增长 = 缓冲区或聚合配置不匹配。""",
    ),
    (
        "TCP 连接与丢包深度排查（ss / tcpdump / 内核参数）",
        "连接数爆、TIME_WAIT 堆积、重传高、半连接——从现象到内核参数的定位路径。",
        "网络",
        "TCP,TIME_WAIT,重传,sysctl,tcpdump",
        """## 连接现状

```
ss -s
ss -lntp
ss -tn state established '( sport = :80 )' | wc -l
ss -tn state time-wait | wc -l
```

## 三类高频问题

**1. 连接数打满**

```
cat /proc/sys/net/core/somaxconn
cat /proc/sys/net/ipv4/tcp_max_syn_backlog
```

- `somaxconn` 太小，高并发下 accept 队列溢出，表现为"能连上但慢"
- 应用侧 backlog 要一起调（Nginx `listen 80 backlog=4096`）

**2. TIME_WAIT 过多**

主动关闭方才会堆积 TIME_WAIT，属正常状态；数量上万且端口耗尽（`Cannot assign requested address`）才要处理：

```
sysctl -w net.ipv4.tcp_tw_reuse=1
sysctl -w net.ipv4.ip_local_port_range="1024 65000"
```

`tcp_tw_recycle` 在 NAT 环境下会导致连接随机失败，**不要开**。

**3. 重传率高 / 速度慢**

```
netstat -s | grep -E 'retrans|timeout|reset'
ss -ti | grep -E 'retrans|cwnd'
```

抓包看是哪一段丢：

```
tcpdump -i eth0 -nn -s0 'tcp port 443 and (tcp[tcpflags] & tcp-syn != 0)' -c 20
tcpdump -i eth0 -nn 'tcp and greater 1400' -w /tmp/large.pcap
```

- 握手阶段丢 → 链路、防火墙 SYN 策略、backlog
- 传输阶段丢 + `retrans` 高 → 带宽打满或中间设备限速
- 全部大包丢、小包正常 → **MTU 问题**，检查隧道/VPN 与 `net.ipv4.tcp_mtu_probing=1`

## 今日可用的一组基线参数

```
net.ipv4.tcp_syncookies = 1
net.ipv4.tcp_max_syn_backlog = 8192
net.ipv4.tcp_fin_timeout = 30
net.ipv4.tcp_keepalive_time = 600
net.core.somaxconn = 4096
```

> 改参数前先记录现值（`sysctl -a > before.txt`），压测对比再决定是否保留。""",
    ),
    (
        "IDC 上架与带外管理：IPMI/iDRAC、PDU 与走线规范",
        "新服务器到货到交付的完整动作，含带外地址规划、远程开关机与机柜规范。",
        "IDC",
        "IDC,IPMI,iDRAC,PDU,上架",
        """## 上架前

1. 核对资产：序列号、CPU/内存/磁盘、网卡数量与速率
2. 规划三张网：业务网、管理网（带外）、存储网，物理隔离或至少 VLAN 隔离
3. 标签先行：机柜号-机位-主机名贴两侧，网线两端都贴

## 带外管理（IPMI / iDRAC / iLO）

```bash
# 戴尔 iDRAC
ipmitool -I lanplus -H 10.0.99.21 -U root -P '密码' chassis power status
ipmitool -I lanplus -H 10.0.99.21 -U root -P '密码' chassis power cycle
ipmitool -I lanplus -H 10.0.99.21 -U root -P '密码' sol activate     # 串口重定向看启动画面

# 惠普 iLO
ipmitool -I lanplus -H 10.0.99.31 -U admin -P '密码' lan print
```

**实践建议**：所有带外地址固定在独立管理 VLAN，只允许跳板机访问；iDRAC 关闭默认 admin/calvin，开启 syslog 外发。

## BIOS 与启动

- 开启 `Power On After Power Loss`（断电恢复后自动开机）
- 关闭 `Secure Boot` 再装老旧系统，装完可再开
- RAID 卡电池/缓存策略：写策略设为 `Write Back` 并确认电池健康，否则性能腰斩

## PDU 与用电

- 单机柜功率提前核算，双路电源分别接 A/B 排 PDU
- PDU 支持远程的，配好网络并记录端口-机位映射
- 上电顺序：先交换机 → 存储 → 服务器，避免同时上电冲击

## 走线与标签

- 网线走机柜侧立柱，长度统一（避免长短不一缠绕）
- 光纤用 LC-LC，弯折半径 ≥ 3cm，配线盒出口贴标
- 交付时附一张机柜拓扑图（机位、IP、VLAN、PDU 端口），后续排障省一半时间""",
    ),
    (
        "Windows 桌面批量标准化与远程运维",
        "模板机、组策略、软件分发与远程支持的落地做法，适合几十到几百台规模。",
        "桌面",
        "Windows,组策略,批量部署,远程运维",
        """## 模板机思路

1. 一台干净 VM：装系统 → 打补丁 → 装驱动/运行库 → 装必备软件（浏览器、办公、输入法、VPN 客户端）
2. `sysprep /generalize /oobe /shutdown` 后封装备份，作为部署镜像
3. 部署时用 WDS/MDT 或简单点：`dism /apply-image` + 首次启动脚本

```cmd
dism /Apply-Image /ImageFile:D:\\images\\win11.wim /Index:1 /ApplyDir:C:\\
bcdboot C:\\Windows /s S: /f UEFI
```

## 组策略（域内或本地 gpedit）

- 统一壁纸、屏保与锁屏时间（安全基线要求）
- 禁用 U 盘自动播放、限制可移动存储写入（按部门区分）
- 统一 Windows Update 策略：推迟功能更新 30 天，安全更新立即装
- 打印机、映射盘用 GPO 首选项下发，别再手工点

## 软件分发

- 域环境优先：GPO / SCCM / Intune
- 无域：`psexec @hosts.txt -s -c installer.msi /qn`，或写 PowerShell 远程批量
- 补丁与资产盘点：`Get-WmiObject Win32_QuickFixEngineering`、`Invoke-Command -ComputerName ...`

## 远程支持

- 系统自带 `msra /offerra`（远程协助）与 Quick Assist，无需第三方
- 需要长期代管就上 RustDesk 自建中继（可控、无外网依赖）

## 桌面常见故障速查

- 开机卡 logo：安全模式 → 卸载最近更新/驱动；仍不行查磁盘 SMART
- 网络感叹号但能上网：DNS 或 NCSI 探测地址被墙，改 `www.msftconnecttest.com` 可达性
- 打印队列卡死：`net stop spooler && del /q %systemroot%\\System32\\spool\\PRINTERS\\* && net start spooler`""",
    ),
    (
        "Ollama 本地部署大模型：安装、量化选型与 API 调用",
        "一条脚本把大模型跑在自己机器上，重点讲清量化档位怎么选、显存怎么算、API 怎么接。",
        "AI",
        "Ollama,大模型,本地部署,量化,LLM",
        """## 为什么先用 Ollama

Ollama 把「下载模型 + 推理引擎 + OpenAI 兼容 API + 模型管理」打包成一个二进制，适合快速验证和内网小规模使用。要做高并发或长上下文生产服务，再换 vLLM/SGLang。

## 1. 安装（Linux）

```
curl -fsSL https://ollama.com/install.sh | sh
systemctl status ollama
curl http://127.0.0.1:11434/api/version
```

默认只监听 `127.0.0.1:11434`。要对内网提供访问，用 systemd 覆盖配置（不要改脚本本体）：

```
mkdir -p /etc/systemd/system/ollama.service.d
cat > /etc/systemd/system/ollama.service.d/override.conf <<'EOF'
[Service]
Environment="OLLAMA_HOST=0.0.0.0:11434"
Environment="OLLAMA_MODELS=/data/ollama/models"
Environment="OLLAMA_NUM_PARALLEL=4"
Environment="OLLAMA_MAX_LOADED_MODELS=2"
Environment="OLLAMA_KEEP_ALIVE=10m"
EOF
systemctl daemon-reload && systemctl restart ollama
```

- `OLLAMA_MODELS`：模型存放目录，默认在 `/usr/share/ollama/.ollama`，系统盘小的必须迁走
- `OLLAMA_NUM_PARALLEL`：单模型并发请求数，`nvidia-smi` 看显存吃满就降到 1~2
- `OLLAMA_KEEP_ALIVE`：空闲多久卸载模型，反复冷启动会明显拖慢首字延迟

## 2. 模型与量化档位

```
ollama pull qwen2.5:7b-instruct-q4_K_M
ollama pull qwen2.5:14b-instruct-q4_K_M
ollama list
ollama ps          # 当前加载的模型与显存占用
```

同一模型不同量化后缀的取舍：

| 后缀 | 位宽 | 7B 权重体积 | 效果 | 适用 |
|---|---|---|---|---|
| `q8_0` | 8 bit | ≈7.5 GB | 几乎无损 | 显存够、要质量 |
| `q5_K_M` | 5 bit | ≈5.0 GB | 很接近 q8 | 折中首选 |
| `q4_K_M` | 4 bit | ≈4.1 GB | 轻微损失，速度最快 | 消费级显卡主力 |
| `q3_K_M` | 3 bit | ≈3.3 GB | 明显下降 | 显存实在不够 |

选型口诀：**先按 q4_K_M 算显存，跑得动就往上加一档位（q5/q8）**；中文长文总结、代码补全这类任务对量化更敏感，尽量别低于 q4。

## 3. 显存估算

- 权重 = 参数量 × 位宽 ÷ 8。7B q4 ≈ 3.5~4.5 GB，14B q4 ≈ 8~9 GB，32B q4 ≈ 18~20 GB
- 上下文 KV Cache 另算，Llama 系 8B 大约 **128 KB/token**，8K 上下文单请求 ≈ 1 GB
- 还要留 1~2 GB 给 CUDA 上下文和碎片

所以 **24 GB 卡（4090）实际能舒服跑 14B q4 8K，或 32B q4 4K**；跑 32B 长上下文就得 48 GB 起。

## 4. API 调用

```
curl http://8.137.112.34:11434/api/chat -d '{
  "model": "qwen2.5:7b-instruct-q4_K_M",
  "messages": [{"role":"user","content":"用一句话解释 VXLAN"}],
  "stream": false
}'
```

OpenAI 兼容端点（可直接接 LangChain、Dify、Open WebUI）：

```
curl http://8.137.112.34:11434/v1/chat/completions \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer ollama" \\
  -d '{"model":"qwen2.5:7b-instruct-q4_K_M","messages":[{"role":"user","content":"hi"}]}'
```

## 5. 踩过的坑

- **首字慢**：模型没常驻，调大 `OLLAMA_KEEP_ALIVE`；或先发一条空请求预热
- **OOM 直接退出**：并发 + 长上下文叠加，降 `OLLAMA_NUM_PARALLEL` 或换更小上下文
- **显卡没被用上**：`ollama ps` 里 PROCESSOR 显示 100% CPU，说明驱动/CUDA 版本不匹配，`nvidia-smi` 与 ollama 日志同时看
- **内网访问不通**：只监听了 127.0.0.1，改 `OLLAMA_HOST`；另外注意别把它裸露到公网（无鉴权）
- **模型目录放在 /root 下**：systemd 服务以 ollama 用户跑，权限不够会反复重新下载

## 6. 什么时候该换掉它

需要「多卡张量并行 / PagedAttention / 连续批处理 / 高并发吞吐」时，上 vLLM；Ollama 的单请求速度不差，但并发一多吞吐就掉。""",
    ),
    (
        "vLLM 推理服务：显存、并发与吞吐调参实战",
        "把 vLLM 跑成能给业务用的 OpenAI 兼容服务，重点是几个启动参数怎么定。",
        "AI",
        "vLLM,推理服务,GPU,吞吐,LLM",
        """## 定位

vLLM 的核心是 PagedAttention + 连续批处理（continuous batching），同样的卡，并发吞吐通常是 Ollama 的数倍。代价是参数多、启动报错直白但难懂。

## 1. 最快跑起来（Docker）

```
docker run -d --gpus all --ipc=host \\
  -v /data/hf:/root/.cache/huggingface \\
  -p 8000:8000 \\
  --name vllm \\
  vllm/vllm-openai:latest \\
  --model Qwen/Qwen2.5-7B-Instruct \\
  --served-model-name qwen7b \\
  --max-model-len 8192 \\
  --gpu-memory-utilization 0.90
```

- `--ipc=host`：不加会因共享内存不足崩在启动阶段
- `--served-model-name`：对外暴露的模型名，业务侧改模型只改这里，不用改代码
- `--gpu-memory-utilization 0.90`：**预分配的显存比例**，vLLM 会一次性占掉这么多做 KV 池，不是按需增长

## 2. 关键参数怎么定

| 参数 | 作用 | 经验值 |
|---|---|---|
| `--max-model-len` | 单请求最大上下文 | 业务真实需要 × 1.2，别直接给模型上限 |
| `--gpu-memory-utilization` | 显存预分配比例 | 独占卡 0.90~0.92；同卡还有别的进程 0.5 以下 |
| `--max-num-seqs` | 同时在跑的序列数 | 7B/24G 给 32~64；报 OOM 就减半 |
| `--tensor-parallel-size` | 张量并行卡数 | 等于 GPU 数，且需能被注意力头数整除 |
| `--enforce-eager` | 关 CUDA Graph | 排障期打开，稳定后关掉换性能 |
| `--dtype` | 精度 | 新卡 `bfloat16`，老卡（V100）用 `float16` |

显存不够时的优先级：**先降 `max-model-len` → 再降 `max-num-seqs` → 最后换更小/更量化的模型**。降 `gpu-memory-utilization` 通常是错解，它只是让 KV 池更小、更容易排队。

## 3. 启动报错对照

- `No available memory for the cache blocks`：`max-model-len` 太大或 util 给太高，KV 池分不出来
- `The model's max seq len is larger than max_model_len`：模型配置的上下文比你要的大，需要显式给 `--max-model-len`
- `Cannot allocate shared memory`：漏了 `--ipc=host`
- 启动卡在 `Loading safetensors` 很久：磁盘 IO 慢，把权重放本地 NVMe，别挂 NFS

## 4. 量化

```
--quantization awq          # 4bit AWQ 权重，需模型本身是 AWQ 版
--quantization fp8          # H100/L40S 等支持 FP8 的卡，性价比最好
--kv-cache-dtype fp8        # KV 也用 FP8，长上下文显存直接减半
```

注意：**AWQ/GPTQ 是权重侧量化，`--kv-cache-dtype fp8` 是 KV 侧**，两者可叠加。

## 5. 压测

```
vllm bench serve --model qwen7b --base-url http://127.0.0.1:8000 \\
  --dataset-name random --random-input-len 1024 --random-output-len 256 \\
  --num-prompts 200 --request-rate 10
```

看三个数：`Request throughput (req/s)`、`Output token throughput (tok/s)`、`TTFT/TPOT 的 P99`。业务体验看 P99 的 TTFT，容量规划看 tok/s。

## 6. 上线前

- 前面挂 Nginx 做 TLS + 简单限流，vLLM 本身不带鉴权，可用 `--api-key xxx`
- 服务用 systemd 或 docker `--restart unless-stopped` 托管，显存泄漏时靠重启兜底
- 开 `/metrics`（默认 8000 端口 `/metrics`）接 Prometheus，盯 `vllm:num_requests_waiting`，排队数持续上涨就是容量不够""",
    ),
    (
        "大模型 API 网关：one-api / new-api 统一接入与配额管理",
        "多个模型、多把 key、多个业务方，用一个网关收口，顺便把额度和日志管起来。",
        "AI",
        "API网关,one-api,new-api,额度,LLM",
        """## 解决什么问题

- 一把业务 key 打天下 → 无法区分谁在用、用了多少
- 各家模型接口不统一（OpenAI / 通义 / 豆包 / 本地 Ollama / vLLM）
- 想按业务方设额度、限速、禁用某个模型
- 要留调用日志做审计和成本核算

## 1. 部署（Docker Compose）

```
mkdir -p /opt/oneapi && cd /opt/oneapi
cat > docker-compose.yml <<'EOF'
services:
  one-api:
    image: justsong/one-api:latest
    container_name: one-api
    restart: unless-stopped
    ports:
      - "3000:3000"
    volumes:
      - ./data:/data
    environment:
      - TZ=Asia/Shanghai
      - SQL_DSN=          # 生产建议填 MySQL，留空即用 SQLite
      - SESSION_SECRET=换成随机串
EOF
docker compose up -d && docker compose logs -f --tail=20
```

浏览器打开 `http://<ip>:3000`，初始账号 `root` / `123456`，**第一件事改密码**。

> `new-api`（Calcium-Ion/new-api）是 one-api 的分支，多了渠道重试、模型价格倍率、更好的前端，部署方式一致，镜像换成 `calciumion/new-api:latest`。

## 2. 渠道（Channel）配置

一个渠道 = 一个上游服务。以本地 vLLM 为例：

- 类型：OpenAI 兼容
- Base URL：`http://172.17.0.1:8000`（容器内访问宿主机用 docker0 网关地址，写 `127.0.0.1` 必失败）
- 密钥：vLLM 启动时给的 `--api-key`，没设就随便填
- 模型：填 `qwen7b`，或用 `模型映射` 把 `gpt-4o` 映射到本地模型，业务侧代码零改动

云端模型同理，填官方 base_url 与 key；一个模型可以挂多个渠道做**负载与故障转移**（new-api 支持渠道优先级与重试）。

## 3. 令牌与配额

- `令牌` 给业务方，可设：过期时间、额度（美元或按次）、模型白名单、IP 白名单、分组
- 额度按「模型倍率 × 分组倍率」扣减，本地模型可把倍率设 0（不计费只计量）
- 想按人统计成本：一人一令牌，别共用

## 4. 调用方式

业务侧只改两行：

```
base_url = "http://8.137.112.34:3000/v1"
api_key  = "sk-xxxx"      # 网关发的令牌，不是上游 key
```

## 5. 生产要点

- 网关是单点，务必 `restart: unless-stopped`，数据库定期备份（`./data/one-api.db` 或 MySQL dump）
- 前面加 Nginx 做 HTTPS，别把 3000 直接裸露公网
- 日志表增长很快，按月在后台清理或直接对 MySQL 做分区
- 上游超时/报错先看网关的「日志」页，里面有完整请求体与上游返回，比在业务侧猜快得多""",
    ),
    (
        "RAG 私有知识库：Dify + 向量库的分段与召回调参",
        "把内部文档变成能问答的知识库，效果好坏八成取决于分段和召回参数，不在模型。",
        "AI",
        "RAG,Dify,向量库,知识库,检索",
        """## 组件拆解

```
文档 → 解析 → 分段(chunk) → 向量化(embedding) → 向量库
问题 → 向量化 → 召回 top-k → (重排) → 拼进 prompt → 大模型生成
```

大模型只负责「读」，找不找得到全看前面几步。

## 1. 部署 Dify（Docker Compose）

```
git clone https://github.com/langgenius/dify.git
cd dify/docker
cp .env.example .env
# 默认 80 端口，被占用就改 EXPOSE_NGINX_PORT
docker compose up -d
docker compose ps
```

CPU 只有 2 核 4G 会非常吃力，建议 4 核 8G 起；向量库默认 Weaviate，`.env` 里 `VECTOR_STORE` 可换 qdrant / milvus / pgvector。

## 2. 接模型

- 云端：设置 → 模型供应商 → 填 API Key（也可指向自己的 one-api 网关）
- 本地 Ollama：供应商选 OpenAI 兼容，Base URL 填 `http://host.docker.internal:11434/v1`（Linux 上需在 compose 里加 `extra_hosts: host.docker.internal:host-gateway`）

Embedding 与 Rerank 单独配：中文场景优先 `bge-m3`（多语言、支持长文本），Rerank 用 `bge-reranker-v2-m3`。**Embedding 模型一旦定下就不能换**，换了要全量重建向量。

## 3. 分段参数（最影响效果）

| 参数 | 建议 | 说明 |
|---|---|---|
| 分段模式 | 通用/自定义 | 有标题层级的文档用「父子分段」效果最好 |
| 分段长度 | 300~600 tokens | 太小丢上下文，太大召回不准、浪费 token |
| 分段重叠 | 10%~15%（如 50） | 防止答案被切断在边界 |
| 分隔符 | 先 `##`、`##` 再按长度 | 按语义切，别按固定字数硬切 |

结构化文档（运维手册、产品文档）用「父子分段」：子块用于召回，父块送给模型，命中率与上下文完整度都好。

## 4. 召回参数

- `top-k`：3~6 起步；问答类 3，概括类 8
- `score 阈值`：0.5 左右，太低会引入噪声、模型开始编
- `混合检索`：语义 + 关键词并用，专有名词（如「VXLAN Zone」）靠关键词救
- `Rerank`：文档上千条必开，能把 top-k 从 10 压到 3 且质量更好，代价是多一次推理延迟

## 5. 效果差的排查顺序

1. **先看召回**：知识库「召回测试」里手动查，能不能把正确段落排进前三。召回不对，调 prompt 无用
2. 再看分段：把命中段落导出，检查是否被切碎、标题是否丢失
3. 再看 prompt：明确要求「只依据给定资料回答，无依据就说不知道」，并给引用编号
4. 最后才换模型

## 6. 运维提醒

- 文档更新要重新索引，别只替换文件不重建
- 向量库与知识库定期备份（`volumes/weaviate`）
- 单次上传大文件容易超时，拆成多次；PDF 扫描件先 OCR，否则解析出来是空白""",
    ),
    (
        "GPU 选型与显存估算：跑多大的模型要多少显存",
        "给一份能直接算的账：权重、KV Cache、卡型与并发，一起决定你能跑什么。",
        "AI",
        "GPU,显存,选型,推理,LLM",
        """## 一、先算权重

```
权重显存(GB) ≈ 参数量(B) × 每参数字节数
FP16/BF16 = 2 字节   INT8 = 1 字节   INT4 = 0.5 字节(实际 0.55~0.6 带缩放系数)
```

| 模型 | FP16 | INT8 | INT4(q4_K_M) |
|---|---|---|---|
| 7B | ≈14 GB | ≈7 GB | ≈4.5 GB |
| 14B | ≈28 GB | ≈14 GB | ≈9 GB |
| 32B | ≈64 GB | ≈32 GB | ≈19 GB |
| 70B | ≈140 GB | ≈70 GB | ≈40 GB |

注意：**权重只是下限**，还要加 KV Cache、激活值和框架开销。

## 二、再算 KV Cache

```
每 token KV 字节 = 2 × 层数 × KV头数 × head_dim × dtype字节
```

以 Llama-3-8B（32 层、8 个 KV 头、head_dim 128、FP16）为例：

```
2 × 32 × 8 × 128 × 2 = 131072 字节 ≈ 128 KB / token
8K 上下文 → 1 GB / 单条请求
32 并发 × 8K → 32 GB
```

这就是为什么「7B 模型 24G 卡跑 32K 上下文 + 高并发」不可能：权重只占 14 GB，KV 池才是大头。

**省 KV 的三个开关**：GQA 模型（选它）、`--kv-cache-dtype fp8`（减半）、缩短 `max-model-len`。

## 三、卡型对照

| 卡 | 显存 | 适合 |
|---|---|---|
| RTX 4090 / 4090D | 24 GB | 7B~14B（q4/q8）、单机小流量 |
| L20 / L40S | 48 GB | 14B~32B FP16、中等并发 |
| A100 40G | 40 GB | 32B q4、通用推理 |
| A100 80G / H20 96G | 80~96 GB | 70B q4、长上下文 |
| H100 80G | 80 GB + FP8 | 高吞吐主力，FP8 直接翻倍容量 |

多卡要点：**张量并行（TP）要求卡间带宽**。4090 无 NVLink，走 PCIe 做 TP=2 吞吐折损明显；能上 NVLink/NVSwitch 的卡才适合大模型并行。

## 四、按业务反推

三步走：

1. 明确 **峰值并发** 与 **上下文长度**（这两个比模型大小更决定成本）
2. 用上面的公式算出 权重 + 并发×上下文×每tokenKV
3. 留 20% 余量选卡

举例：7B q4 + 8K + 20 并发 ≈ 4.5 + 20×1 = 24.5 GB → 24G 卡刚好卡死，应选 48G 或降并发到 10。

## 五、省钱建议

- 内部知识库/客服类：7B~14B q4 + RAG，比直接上 70B 划算得多
- 高峰明显（白天）：云上按小时开卡，夜间释放
- 试效果阶段先用 Ollama 在消费级卡验证 prompt 与 RAG，再决定买卡
- 别为「参数好看」买单：**上下文长度与并发数才是账单的真正驱动项**""",
    ),
]



def migrate(c):
    """老库升级：补 category / 作者字段"""
    cols = [r["name"] for r in c.execute("PRAGMA table_info(posts)").fetchall()]
    if "category" not in cols:
        c.execute("ALTER TABLE posts ADD COLUMN category TEXT DEFAULT '系统'")
    c.execute("UPDATE posts SET category=? WHERE category IS NULL OR category=''", (DEFAULT_CAT,))
    if "author_id" not in cols:
        c.execute("ALTER TABLE posts ADD COLUMN author_id INTEGER DEFAULT 0")
    if "author" not in cols:
        c.execute("ALTER TABLE posts ADD COLUMN author TEXT DEFAULT ''")
    c.execute("UPDATE posts SET author_id=0 WHERE author_id IS NULL")
    c.execute("UPDATE posts SET author='admin' WHERE author IS NULL OR author=''")
    lcols = [r["name"] for r in c.execute("PRAGMA table_info(links)").fetchall()]
    if "enabled" not in lcols:
        c.execute("ALTER TABLE links ADD COLUMN enabled INTEGER DEFAULT 1")
    c.execute("UPDATE links SET enabled=1 WHERE enabled IS NULL")
    if "pending_review" not in cols:
        c.execute("ALTER TABLE posts ADD COLUMN pending_review INTEGER DEFAULT 0")
    c.execute("UPDATE posts SET pending_review=0 WHERE pending_review IS NULL")
    ucols = [r["name"] for r in c.execute("PRAGMA table_info(users)").fetchall()]
    if "need_review" not in ucols:
        c.execute("ALTER TABLE users ADD COLUMN need_review INTEGER DEFAULT 0")
    c.execute("UPDATE users SET need_review=0 WHERE need_review IS NULL")
    if "failed_count" not in ucols:
        c.execute("ALTER TABLE users ADD COLUMN failed_count INTEGER DEFAULT 0")
    if "locked_until" not in ucols:
        c.execute("ALTER TABLE users ADD COLUMN locked_until INTEGER DEFAULT 0")
    if "group_id" not in ucols:
        c.execute("ALTER TABLE users ADD COLUMN group_id INTEGER DEFAULT 0")
    c.execute("UPDATE users SET failed_count=0 WHERE failed_count IS NULL")
    c.execute("UPDATE users SET locked_until=0 WHERE locked_until IS NULL")
    c.execute("UPDATE users SET group_id=0 WHERE group_id IS NULL")
    apply_date_backfill(c)
    spread_all_dates(c)
    strip_import_tags(c)
    seed_cats(c)


def seed_cats(c):
    """首次建库把内置分类写入 cats 表；之后以表为准，后台可增删改"""
    mark = c.execute("SELECT value FROM settings WHERE key='cats_seeded'").fetchone()
    if mark and mark["value"] == "1":
        return
    have = {r["name"] for r in c.execute("SELECT name FROM cats").fetchall()}
    for i, (name, desc) in enumerate(CATEGORIES):
        if name not in have:
            c.execute("INSERT OR IGNORE INTO cats (name,desc,sort,enabled) VALUES (?,?,?,1)",
                      (name, desc, i))
    c.commit()
    if c.execute("SELECT 1 FROM settings WHERE key='cats_seeded'").fetchone():
        c.execute("UPDATE settings SET value='1' WHERE key='cats_seeded'")
    else:
        c.execute("INSERT INTO settings (key,value) VALUES ('cats_seeded','1')")
    c.commit()


def cat_rows(enabled_only=False):
    c = conn()
    sql = "SELECT * FROM cats" + (" WHERE enabled=1" if enabled_only else "") + " ORDER BY sort,id"
    rows = [dict(r) for r in c.execute(sql).fetchall()]
    c.close()
    return rows


def cat_names(enabled_only=True):
    names = [r["name"] for r in cat_rows(enabled_only)]
    return names or list(CAT_NAMES)


def strip_import_tags(c):
    """一次性去掉历史文章的「转载 / 外部导入」标签（正文末尾的原文出处保留）"""
    mark = c.execute("SELECT value FROM settings WHERE key='import_tags_clean'").fetchone()
    if mark and mark["value"] == "1":
        return
    drop = ("转载", "外部导入", "外部导入文章")
    fixed = 0
    for r in c.execute("SELECT id,tags FROM posts").fetchall():
        raw = r["tags"] or ""
        parts = [t.strip() for t in re.split(r"[,，、;；]+", raw) if t.strip()]
        keep = [t for t in parts if t not in drop]
        if len(keep) != len(parts):
            c.execute("UPDATE posts SET tags=? WHERE id=?", (",".join(keep), r["id"]))
            fixed += 1
    c.commit()
    if c.execute("SELECT 1 FROM settings WHERE key='import_tags_clean'").fetchone():
        c.execute("UPDATE settings SET value='1' WHERE key='import_tags_clean'")
    else:
        c.execute("INSERT INTO settings (key,value) VALUES ('import_tags_clean','1')")
    c.commit()
    log("INFO", "已清除 %d 篇文章的「转载 / 外部导入」标签" % fixed)


def apply_date_backfill(c):
    """把 tools/dates_backfill.json 里的「原文链接 → 发文日期」补进历史导入文章，只跑一次"""
    path = os.path.join(BASE_DIR, "tools", "dates_backfill.json")
    if not os.path.exists(path):
        return
    mark = c.execute("SELECT value FROM settings WHERE key='dates_backfilled'").fetchone()
    if mark and mark["value"] == "1":
        return
    try:
        m = json.load(open(path, encoding="utf-8"))
    except Exception as e:
        log("WARNING", "日期补录映射读取失败：%s" % e)
        return
    fixed = 0
    for url, date in m.items():
        hits = c.execute(
            "SELECT id FROM posts WHERE content LIKE ?",
            ("%本文为转载，原文：" + url + "%",)).fetchall()
        for h in hits:
            c.execute("UPDATE posts SET created_at=? WHERE id=?", (date, h["id"]))
            fixed += 1
    c.commit()
    if c.execute("SELECT 1 FROM settings WHERE key='dates_backfilled'").fetchone():
        c.execute("UPDATE settings SET value='1' WHERE key='dates_backfilled'")
    else:
        c.execute("INSERT INTO settings (key,value) VALUES ('dates_backfilled','1')")
    c.commit()
    log("INFO", "历史导入文章日期补录完成，共 %d 篇" % fixed)


def spread_all_dates(c):
    """把所有文章的发布日期按年份均匀打散（一年内保持原有先后顺序），一天最多一篇。
    只跑一次，标记 settings.dates_spread=1。"""
    mark = c.execute("SELECT value FROM settings WHERE key='dates_spread'").fetchone()
    if mark and mark["value"] == "1":
        return
    rows = c.execute("SELECT id, created_at FROM posts ORDER BY created_at, id").fetchall()
    if not rows:
        return
    today = datetime.date.today()
    groups = {}
    for r in rows:
        y = 0
        try:
            y = int((r["created_at"] or "")[:4])
        except ValueError:
            y = 0
        if y < 2000 or y > today.year:
            y = today.year
        groups.setdefault(y, []).append(r)
    changed = 0
    for y in sorted(groups):
        items = groups[y]
        n = len(items)
        start = datetime.date(y, 1, 5)
        end = datetime.date(y, 12, 20)
        if y == today.year:
            end = today
        if end < start:
            end = start
        span = (end - start).days
        if n == 1:
            pos = [span // 2]
        else:
            pos = [int(round(i * span / float(n - 1))) for i in range(n)]
            # 用 id 做确定性微抖动，既自然又不会每次启动都变
            for i in range(n):
                j = (int(items[i]["id"]) * 37 % 5) - 2
                lo = (pos[i - 1] + 1) if i else 0
                hi = (pos[i + 1] - 1) if i < n - 1 else span
                pos[i] = max(lo, min(hi, pos[i] + j))
        for i, r in enumerate(items):
            d = start + datetime.timedelta(days=pos[i])
            pid = int(r["id"])
            hh = 8 + (pid * 7) % 12
            mi = (pid * 13) % 60
            ss = (pid * 29) % 60
            c.execute("UPDATE posts SET created_at=? WHERE id=?",
                      ("%s %02d:%02d:%02d" % (d.isoformat(), hh, mi, ss), pid))
            changed += 1
    c.commit()
    if c.execute("SELECT 1 FROM settings WHERE key='dates_spread'").fetchone():
        c.execute("UPDATE settings SET value='1' WHERE key='dates_spread'")
    else:
        c.execute("INSERT INTO settings (key,value) VALUES ('dates_spread','1')")
    c.commit()
    log("INFO", "文章日期打散完成，共 %d 篇（%d 个年份组）" % (changed, len(groups)))


# ---------------------------------------------------------------- 用户与角色
# admin ：最高权限，可管全部文章 / 用户 / 站点设置 / 日志 / 备份
# editor：普通编辑，只能增删改自己负责的文章（以及自己文章下的网盘资源）

ROLES = [("admin", "管理员（全部权限）"), ("editor", "编辑（只管自己的文章）")]
ROLE_NAMES = [r[0] for r in ROLES]
ROLE_CN = {"admin": "管理员", "editor": "编辑"}


def get_user(uid):
    c = conn()
    r = c.execute("SELECT * FROM users WHERE id=?", (int(uid),)).fetchone()
    c.close()
    return r


def get_user_by_name(name):
    c = conn()
    r = c.execute("SELECT * FROM users WHERE username=?", (name,)).fetchone()
    c.close()
    return r


def list_users():
    c = conn()
    rows = c.execute("SELECT * FROM users ORDER BY id").fetchall()
    c.close()
    return rows


def groups_all(only_enabled=False):
    c = conn()
    sql = "SELECT * FROM user_groups"
    if only_enabled:
        sql += " WHERE enabled=1"
    sql += " ORDER BY sort, id"
    rows = c.execute(sql).fetchall()
    c.close()
    return rows


def user_group_info(uid):
    """返回当前用户的有效用户组；未分组或组已停用时返回 None。"""
    c = conn()
    r = c.execute(
        "SELECT g.id,g.name,g.enabled FROM users u"
        " LEFT JOIN user_groups g ON g.id=u.group_id"
        " WHERE u.id=?", (int(uid),)).fetchone()
    c.close()
    if not r or not int(r["id"] or 0) or not int(r["enabled"] or 0):
        return None
    return r


def init_db():
    os.makedirs(os.path.dirname(DB_PATH), exist_ok=True)
    c = conn()
    c.executescript(SCHEMA)
    migrate(c)

    first_run = c.execute("SELECT COUNT(*) AS n FROM posts").fetchone()["n"] == 0
    mark = c.execute("SELECT value FROM settings WHERE key='seed_v'").fetchone()
    if first_run or not mark or mark["value"] != "3":
        ts = now_str()
        titles = {r["title"] for r in c.execute("SELECT title FROM posts")}
        for title, summary, category, tags, content in SEED_POSTS:
            if title in titles:
                # 老数据补分类（升级时执行一次）
                c.execute("UPDATE posts SET category=? WHERE title=?", (category, title))
                continue
            c.execute(
                "INSERT INTO posts (title,summary,category,content,tags,published,created_at,updated_at)"
                " VALUES (?,?,?,?,?,1,?,?)",
                (title, summary, category, content, tags, ts, ts),
            )
        if first_run:
            # 首次安装给第一篇挂一条示例网盘资源
            pid = c.execute("SELECT id FROM posts ORDER BY id LIMIT 1").fetchone()["id"]
            c.execute(
                "INSERT INTO links (post_id,name,provider,url,code,note,sort)"
                " VALUES (?,?,?,?,?,?,?)",
                (pid, "运维加固脚本合集", "百度网盘", "https://pan.baidu.com/s/示例链接", "abcd",
                 "示例条目，可在后台修改或删除", 1),
            )
        if mark:
            c.execute("UPDATE settings SET value='3' WHERE key='seed_v'")
        else:
            c.execute("INSERT INTO settings (key,value) VALUES ('seed_v','3')")
    defaults = {
        "site_title": "IT 运维笔记",
        "site_sub": "系统、网络、容器与自动化实践",
        "site_about": SITE_ABOUT_DEFAULT,
        "site_start": SITE_START_DEFAULT,
        "site_logo": "",
        "admin_pass": hash_pw("Admin@12345"),
        "log_level": "INFO",
        "log_max_mb": "200",
        "log_rotate_mb": "10",
        "log_keep_days": "30",
        "log_clean_interval": "60",
        "contact_email": "",
        "contact_qq": "",
        "contact_wechat": "",
        "contact_other": "",
        "friend_links": "",
        "icp_no": "",
        "icp_url": "https://beian.miit.gov.cn/",
        "police_no": "",
        "police_url": "",
        "review_mode": "off",
        "default_theme": "dark",
        "page_size": "12",
        "list_cols": "2",
        "feedback_on": "1",
        "guestbook_on": "1",
        "link_apply_on": "1",
        "session_ttl": "720",
        "session_idle": "0",
        "server_mode": "thread",
        "server_workers": "4",
        "access_on": "1",
        "access_keep_days": "30",
        "access_max_rows": "50000",
        "sec_on": "1",
        "sec_rate": "120",
        "sec_ban_min": "10",
        "sec_block_paths": "1",
        "trust_proxy": "0",
    }
    for k, v in defaults.items():
        if not c.execute("SELECT 1 FROM settings WHERE key=?", (k,)).fetchone():
            c.execute("INSERT INTO settings (key,value) VALUES (?,?)", (k, v))

    # 友链：仅在首次初始化时补一条示例，事后删掉不会复活
    if not c.execute("SELECT 1 FROM settings WHERE key='friends_seeded'").fetchone():
        if c.execute("SELECT COUNT(*) AS n FROM friends").fetchone()["n"] == 0:
            c.execute("INSERT INTO friends (name,url,logo,note,sort,enabled) VALUES (?,?,?,?,?,?)",
                      ("Song 的博客", "https://songxwn.com/", "",
                       "本站文章的主要来源", 1, 1))
        c.execute("INSERT INTO settings (key,value) VALUES ('friends_seeded','1')")
    c.commit()

    # 用户表：首次升级时用原管理员密码创建 admin 账号，并把老文章都归到 admin
    if c.execute("SELECT COUNT(*) AS n FROM users").fetchone()["n"] == 0:
        row = c.execute("SELECT value FROM settings WHERE key='admin_pass'").fetchone()
        pw = row["value"] if row and row["value"] else hash_pw("Admin@12345")
        c.execute("INSERT INTO users (username,password,realname,role,enabled,created_at)"
                  " VALUES (?,?,?,?,1,?)", ("admin", pw, "站长", "admin", now_str()))
    aid = c.execute("SELECT id FROM users WHERE username='admin'").fetchone()["id"]
    c.execute("UPDATE posts SET author_id=? WHERE author_id IS NULL OR author_id=0", (aid,))
    c.execute("UPDATE posts SET author='admin' WHERE author IS NULL OR author=''")
    c.commit()
    c.close()


def get_settings():
    c = conn()
    d = {r["key"]: r["value"] for r in c.execute("SELECT key,value FROM settings")}
    c.close()
    return d


def login_policy():
    """登录失败锁定策略：次数默认 5，锁定时长默认 30 分钟。"""
    st = get_settings()

    def num(key, default, lo, hi):
        try:
            v = int(float(st.get(key) or default))
        except (TypeError, ValueError):
            v = default
        return max(lo, min(hi, v))

    return num("login_max_fail", 5, 1, 20), num("login_lock_minutes", 30, 1, 1440)


def set_setting(k, v):
    # 兼容老版本 sqlite（< 3.24 不支持 ON CONFLICT）
    c = conn()
    if c.execute("SELECT 1 FROM settings WHERE key=?", (k,)).fetchone():
        c.execute("UPDATE settings SET value=? WHERE key=?", (v, k))
    else:
        c.execute("INSERT INTO settings (key,value) VALUES (?,?)", (k, v))
    c.commit()
    c.close()


def session_policy(st=None):
    """返回 (最长有效期秒, 无操作超时秒)；0 表示不启用无操作超时。"""
    st = st or get_settings()

    def num(key, default, lo, hi):
        try:
            v = int(float(st.get(key) or default))
        except (TypeError, ValueError):
            v = default
        return max(lo, min(hi, v))

    ttl_min = num("session_ttl", SESSION_TTL_DEFAULT // 60, 10, 10080)
    idle_min = num("session_idle", SESSION_IDLE_DEFAULT // 60, 0, 1440)
    return ttl_min * 60, idle_min * 60


def session_db_get(sid):
    if not sid:
        return None
    c = conn()
    r = c.execute("SELECT * FROM sessions WHERE sid=?", (sid,)).fetchone()
    c.close()
    if not r:
        return None
    return {"sid": r["sid"], "uid": int(r["uid"] or 0), "username": r["username"] or "",
            "role": r["role"] or "", "created_at": float(r["created_at"] or 0),
            "last_at": float(r["last_at"] or 0), "ip": r["ip"] or "", "ua": r["ua"] or ""}


def session_db_put(sid, s):
    c = conn()
    c.execute("INSERT OR REPLACE INTO sessions"
              " (sid,uid,username,role,created_at,last_at,ip,ua) VALUES (?,?,?,?,?,?,?,?)",
              (sid, int(s.get("uid") or 0), s.get("username") or "", s.get("role") or "",
               float(s.get("created_at") or 0), float(s.get("last_at") or 0),
               s.get("ip") or "", s.get("ua") or ""))
    c.commit()
    c.close()


def session_db_touch(sid, last_at):
    c = conn()
    c.execute("UPDATE sessions SET last_at=? WHERE sid=?", (float(last_at), sid))
    c.commit()
    c.close()


def session_db_drop(sid):
    if not sid:
        return
    c = conn()
    c.execute("DELETE FROM sessions WHERE sid=?", (sid,))
    c.commit()
    c.close()


def session_db_drop_user(uid):
    c = conn()
    c.execute("DELETE FROM sessions WHERE uid=?", (int(uid or 0),))
    c.commit()
    c.close()
    for k in [k for k, v in SESSIONS.items() if int(v.get("uid") or 0) == int(uid or 0)]:
        SESSIONS.pop(k, None)


def prune_sessions():
    """清掉明显过期的会话，避免多进程下 sessions 表无限增长。"""
    try:
        ttl, idle = session_policy()
        now = time.time()
        c = conn()
        c.execute("DELETE FROM sessions WHERE created_at<=?", (now - ttl,))
        if idle:
            c.execute("DELETE FROM sessions WHERE last_at<=?", (now - idle,))
        # 兜底：超过 7 天的记录一律清掉
        c.execute("DELETE FROM sessions WHERE created_at<=?", (now - 7 * 86400,))
        c.commit()
        c.close()
    except Exception:
        log_exc("清理过期会话")


def runtime_config(st=None):
    """运行模式配置；进程模式只在 Linux（有 fork + SO_REUSEPORT）下生效。"""
    st = st or get_settings()
    raw_mode = (os.environ.get("MYBLOG_MODE") or st.get("server_mode") or "thread").strip().lower()
    if raw_mode not in ("thread", "process"):
        raw_mode = "thread"
    raw_workers = os.environ.get("MYBLOG_WORKERS") or st.get("server_workers") or "4"
    try:
        workers = int(float(raw_workers))
    except (TypeError, ValueError):
        workers = 4
    workers = max(2, min(8, workers))
    supported = hasattr(os, "fork") and hasattr(socket, "SO_REUSEPORT")
    mode = raw_mode
    if mode == "process" and not supported:
        mode = "thread"
    return {"mode": mode, "requested_mode": raw_mode, "workers": workers if mode == "process" else 1,
            "requested_workers": workers, "process_supported": supported,
            "env_mode": bool((os.environ.get("MYBLOG_MODE") or "").strip()),
            "env_workers": bool((os.environ.get("MYBLOG_WORKERS") or "").strip())}


# ---------------------------------------------------------------- 日志

LEVELS = ["DEBUG", "INFO", "WARNING", "ERROR"]
LEVEL_NUM = {"DEBUG": 10, "INFO": 20, "WARNING": 30, "ERROR": 40}
_LOG_LOCK = threading.Lock()
_LOG_CFG = {"t": 0, "cfg": None}
LOG_BAK_MAX = 9          # 备份文件最多 app.log.1 ~ app.log.9


def log_cfg():
    now = time.time()
    if _LOG_CFG["cfg"] and now - _LOG_CFG["t"] < 5:
        return _LOG_CFG["cfg"]
    st = get_settings()

    def num(key, default, lo, hi):
        try:
            v = int(float(st.get(key) or default))
        except (TypeError, ValueError):
            v = default
        return max(lo, min(hi, v))

    cfg = {
        "level": st.get("log_level") if st.get("log_level") in LEVELS else "INFO",
        "max_mb": num("log_max_mb", 200, 5, 10240),
        "rotate_mb": num("log_rotate_mb", 10, 1, 1024),
        "keep_days": num("log_keep_days", 30, 1, 3650),
        "interval": num("log_clean_interval", 60, 5, 1440),
    }
    if cfg["rotate_mb"] > cfg["max_mb"]:
        cfg["rotate_mb"] = cfg["max_mb"]
    _LOG_CFG["cfg"] = cfg
    _LOG_CFG["t"] = now
    return cfg


def log_files():
    """返回日志目录下的文件信息，按时间从旧到新"""
    out = []
    if not os.path.isdir(LOG_DIR):
        return out
    for name in os.listdir(LOG_DIR):
        p = os.path.join(LOG_DIR, name)
        if not os.path.isfile(p):
            continue
        try:
            st = os.stat(p)
        except OSError:
            continue
        out.append({"name": name, "path": p, "size": st.st_size, "mtime": st.st_mtime})
    out.sort(key=lambda x: x["mtime"])
    return out


def log_total_size():
    return sum(f["size"] for f in log_files())


def _rotate(cfg):
    limit = cfg["rotate_mb"] * 1024 * 1024
    try:
        if os.path.getsize(LOG_FILE) < limit:
            return
    except OSError:
        return
    for i in range(LOG_BAK_MAX, 0, -1):
        src = "%s.%d" % (LOG_FILE, i)
        dst = "%s.%d" % (LOG_FILE, i + 1)
        if os.path.exists(src):
            if i == LOG_BAK_MAX:
                os.remove(src)
            else:
                os.rename(src, dst)
    os.rename(LOG_FILE, LOG_FILE + ".1")


def _truncate_tail(path, keep_bytes):
    """只保留文件末尾 keep_bytes 字节（用于当前日志超限时瘦身）"""
    try:
        size = os.path.getsize(path)
        if size <= keep_bytes:
            return 0
        with open(path, "rb") as f:
            f.seek(-keep_bytes, os.SEEK_END)
            tail = f.read()
        # 丢弃第一行残缺内容
        nl = tail.find(b"\n")
        if nl > 0:
            tail = tail[nl + 1:]
        with open(path, "wb") as f:
            f.write(tail)
        return size - len(tail)
    except Exception:
        return 0


def log(level, msg):
    try:
        cfg = log_cfg()
        if LEVEL_NUM.get(level, 20) < LEVEL_NUM.get(cfg["level"], 20):
            return
        os.makedirs(LOG_DIR, exist_ok=True)
        line = "%s [%s] %s\n" % (time.strftime("%Y-%m-%d %H:%M:%S"), level,
                                 str(msg).rstrip())
        with _LOG_LOCK:
            _rotate(cfg)
            with open(LOG_FILE, "a", encoding="utf-8", errors="replace") as f:
                f.write(line)
    except Exception:
        pass


def log_exc(where):
    try:
        log("ERROR", "%s 异常: %s" % (where, traceback.format_exc().replace("\n", " | ")))
    except Exception:
        pass


def cleanup_logs(tag="自动"):
    """按「保留天数 + 总占用上限」清理日志，返回结果描述"""
    cfg = log_cfg()
    if not os.path.isdir(LOG_DIR):
        return "日志目录不存在，跳过"
    removed, freed, trimmed = 0, 0, 0
    cutoff = time.time() - cfg["keep_days"] * 86400

    current = LOG_FILE
    # 1) 超过保留天数的历史文件直接删（当前文件只做瘦身，不删）
    for f in log_files():
        if f["path"] == current:
            continue
        if f["mtime"] < cutoff:
            try:
                os.remove(f["path"])
                removed += 1
                freed += f["size"]
            except OSError:
                pass

    # 2) 总占用超过上限：先删最老的文件，仍然超就瘦身当前日志
    cap = cfg["max_mb"] * 1024 * 1024
    total = log_total_size()
    for f in log_files():
        if total <= cap:
            break
        if f["path"] == current:
            keep = max(cap // 2, 64 * 1024)
            cut = _truncate_tail(f["path"], keep)
            trimmed += cut
            total -= cut
            continue
        try:
            os.remove(f["path"])
            removed += 1
            freed += f["size"]
            total -= f["size"]
        except OSError:
            pass

    set_setting("log_last_clean", now_str())
    _LOG_CFG["t"] = 0
    msg = "%s清理：删除 %d 个文件，释放 %.1f KB，瘦身 %.1f KB，现占用 %.1f KB" % (
        tag, removed, freed / 1024.0, trimmed / 1024.0, log_total_size() / 1024.0)
    return msg


def log_cleaner_loop():
    """后台线程：按配置的间隔定时清理"""
    last = time.time()
    while True:
        try:
            cfg = log_cfg()
            if time.time() - last >= cfg["interval"] * 60:
                res = cleanup_logs("自动")
                last = time.time()
                log("INFO", res)
        except Exception:
            log_exc("cleaner")
            time.sleep(30)
        time.sleep(15)


def ua_label(ua):
    """把长 UA 折叠成可读的短标签；完整 UA 留在 title 里。"""
    raw = re.sub(r"\s+", " ", (ua or "")).strip()
    if not raw:
        return "未知"
    low = raw.lower()

    for token, label in (
            ("googlebot", "Googlebot"), ("bingbot", "Bingbot"),
            ("baiduspider", "Baiduspider"), ("bytespider", "Bytespider"),
            ("ahrefsbot", "AhrefsBot"), ("semrushbot", "SemrushBot"),
            ("facebookexternalhit", "Facebook"), ("twitterbot", "Twitterbot"),
            ("slackbot", "Slackbot"), ("telegrambot", "TelegramBot"),
            ("zgrab", "zgrab"), ("masscan", "masscan"), ("nmap", "nmap"),
            ("sqlmap", "sqlmap"), ("nikto", "nikto")):
        if token in low:
            return label

    for token, label in (
            ("python-urllib", "Python urllib"), ("python-requests", "Python requests"),
            ("curl", "curl"), ("wget", "Wget"), ("go-http-client", "Go HTTP"),
            ("okhttp", "OkHttp"), ("java/", "Java"), ("postmanruntime", "Postman")):
        if token in low:
            m = re.search(re.escape(token) + r"/\s*([0-9][0-9A-Za-z._-]*)", raw, re.I)
            if m:
                return "%s %s" % (label, m.group(1).rstrip("."))
            return label

    if "powershell" in low:
        m = re.search(r"powershell/\s*([0-9][0-9A-Za-z._-]*)", raw, re.I)
        return "PowerShell %s" % m.group(1).rstrip(".") if m else "PowerShell"

    osname = ""
    if "windows" in low:
        osname = "Windows"
    elif "iphone" in low:
        osname = "iPhone"
    elif "ipad" in low:
        osname = "iPad"
    elif "android" in low:
        osname = "Android"
    elif "cros" in low:
        osname = "ChromeOS"
    elif "mac os x" in low or "macintosh" in low:
        osname = "macOS"
    elif "linux" in low or "x11" in low:
        osname = "Linux"

    browser = ""
    browser_token = ""
    for token, label in (
            ("edg/", "Edge"), ("opr/", "Opera"), ("vivaldi", "Vivaldi"),
            ("chrome/", "Chrome"), ("crios/", "Chrome"), ("firefox/", "Firefox"),
            ("fxios/", "Firefox"), ("msie", "IE"), ("trident", "IE"),
            ("safari/", "Safari")):
        if token in low:
            browser = label
            browser_token = token
            break
    browser_ver = ""
    if browser in ("Edge", "Opera", "Vivaldi", "Chrome", "Firefox") and browser_token:
        m = re.search(re.escape(browser_token) + r"/?([0-9][0-9.]*)", raw, re.I)
        if m:
            browser_ver = m.group(1).split(".")[0]
    browser_full = (browser + (" " + browser_ver if browser_ver else "")) if browser else ""
    if osname and browser_full:
        return "%s · %s" % (osname, browser_full)
    if browser_full:
        return browser_full
    if osname:
        return "%s · 浏览器" % osname
    return raw[:36] + ("…" if len(raw) > 36 else "")


def human_size(n):
    if n >= 1024 * 1024:
        return "%.2f MB" % (n / 1024.0 / 1024.0)
    if n >= 1024:
        return "%.1f KB" % (n / 1024.0)
    return "%d B" % n


def size_h(n):
    """存储面板用：自动到 GB，避免 40G 显示成 40960 MB。"""
    if n >= 1024 * 1024 * 1024:
        return "%.2f GB" % (n / 1024.0 / 1024.0 / 1024.0)
    if n >= 1024 * 1024:
        return "%.1f MB" % (n / 1024.0 / 1024.0)
    if n >= 1024:
        return "%.1f KB" % (n / 1024.0)
    return "%d B" % n


def dir_size(path):
    total = 0
    try:
        for root, dirs, files in os.walk(path):
            for name in files:
                try:
                    total += os.path.getsize(os.path.join(root, name))
                except OSError:
                    pass
    except OSError:
        pass
    return total


def storage_snapshot():
    """根分区容量 + 本站各目录占用；只读，不触发任何清理。"""
    try:
        u = shutil.disk_usage(BASE_DIR)
    except OSError:
        u = None
    if not u:
        return {"error": "无法读取根分区容量"}
    data_size = dir_size(os.path.join(BASE_DIR, "data"))
    backup_size = dir_size(BACKUP_DIR)
    log_size = dir_size(LOG_DIR)
    static_size = dir_size(STATIC_DIR)
    upload_size = dir_size(UPLOAD_DIR)
    db_size = os.path.getsize(DB_PATH) if os.path.exists(DB_PATH) else 0
    pct = (float(u.used) / float(u.total) * 100.0) if u.total else 0.0
    return {
        "total": u.total, "used": u.used, "free": u.free,
        "pct": pct,
        "data": data_size, "backup": backup_size, "logs": log_size,
        "static": static_size, "uploads": upload_size, "db": db_size,
    }


def service_state():
    """systemctl 不在时返回 unknown，不让本地 Windows 测试页崩掉。"""
    systemctl = shutil.which("systemctl")
    if not systemctl:
        return "unknown"
    try:
        out = subprocess.check_output([systemctl, "is-active", "myblog"],
                                      stderr=subprocess.STDOUT,
                                      universal_newlines=True, timeout=5).strip()
        return out or "unknown"
    except Exception:
        return "unknown"


def duration_h(sec):
    """把秒数写成后台易读的「X 天 X 小时」。"""
    try:
        sec = max(0, int(sec))
    except Exception:
        return "—"
    d, rem = divmod(sec, 86400)
    h, rem = divmod(rem, 3600)
    m = rem // 60
    if d:
        return "%d 天 %d 小时" % (d, h)
    if h:
        return "%d 小时 %d 分" % (h, m)
    if m:
        return "%d 分钟" % m
    return "少于 1 分钟"


def service_info():
    """后台服务面板：systemd 状态 + 进程启动时长/内存/线程。"""
    state = service_state()
    info = {"state": state, "cn": {"active": "运行中", "inactive": "已停止",
                                   "failed": "异常"}.get(state, "未知"),
            "sub": "", "pid": 0, "uptime": 0, "uptime_h": "—",
            "start": "—", "rss": 0, "tasks": 0}
    systemctl = shutil.which("systemctl")
    if systemctl:
        try:
            show = subprocess.check_output(
                [systemctl, "show", "myblog", "-p", "ActiveState",
                 "-p", "SubState", "-p", "MainPID"],
                stderr=subprocess.STDOUT, universal_newlines=True, timeout=5)
            for line in (show or "").splitlines():
                if "=" not in line:
                    continue
                k, v = line.split("=", 1)
                v = v.strip()
                if k == "ActiveState" and v:
                    info["state"] = v
                    info["cn"] = {"active": "运行中", "inactive": "已停止",
                                  "failed": "异常"}.get(v, "未知")
                elif k == "SubState":
                    info["sub"] = v
                elif k == "MainPID":
                    try:
                        info["pid"] = int(v or 0)
                    except ValueError:
                        info["pid"] = 0
        except Exception:
            pass
    pid = info["pid"]
    ps = shutil.which("ps")
    if pid and ps:
        try:
            out = subprocess.check_output([ps, "-o", "etimes=", "-p", str(pid)],
                                          stderr=subprocess.DEVNULL,
                                          universal_newlines=True, timeout=5).strip()
            if out:
                info["uptime"] = max(0, int(out))
                info["uptime_h"] = duration_h(info["uptime"])
                info["start"] = time.strftime("%Y-%m-%d %H:%M",
                                              time.localtime(time.time() - info["uptime"]))
        except Exception:
            pass
        try:
            out = subprocess.check_output([ps, "-o", "rss=", "-p", str(pid)],
                                          stderr=subprocess.DEVNULL,
                                          universal_newlines=True, timeout=5).strip()
            if out:
                info["rss"] = int(out) * 1024
        except Exception:
            pass
        try:
            out = subprocess.check_output([ps, "-o", "nlwp=", "-p", str(pid)],
                                          stderr=subprocess.DEVNULL,
                                          universal_newlines=True, timeout=5).strip()
            if out:
                info["tasks"] = int(out)
        except Exception:
            pass
    return info


def _cpu_times():
    """读 /proc/stat 第一行，返回 (total, idle)；没有 /proc 时返回 None。"""
    try:
        with open("/proc/stat", "r") as f:
            line = f.readline()
        parts = [int(x) for x in line.split()[1:]]
        if len(parts) < 4:
            return None
        idle = parts[3] + (parts[4] if len(parts) > 4 else 0)
        return sum(parts), idle
    except Exception:
        return None


def cpu_percent():
    """两次采样 /proc/stat 计算整机 CPU 使用率；5 秒内复用上次结果。"""
    global _CPU_LAST
    now = time.time()
    if _CPU_LAST.get("t") and now - _CPU_LAST["t"] < 5:
        return _CPU_LAST.get("pct", 0.0)
    first = _cpu_times()
    if not first:
        return None
    time.sleep(0.25)
    second = _cpu_times()
    if not second:
        return None
    total1, idle1 = first
    total2, idle2 = second
    if total2 <= total1:
        return 0.0
    used = 1.0 - float(idle2 - idle1) / float(total2 - total1)
    pct = max(0.0, min(100.0, used * 100.0))
    _CPU_LAST = {"t": now, "total": total2, "idle": idle2, "pct": pct}
    return pct


def proc_stats(master_pid=0):
    """整机进程数 + 博客主进程及其子进程的进程数/RSS。"""
    try:
        pids = [n for n in os.listdir("/proc") if n.isdigit()]
    except OSError:
        return {"procs": 0, "app_procs": 0, "app_rss": 0, "master_pid": master_pid}
    parent = {}
    rss = {}
    for n in pids:
        try:
            with open("/proc/%s/status" % n, "r") as f:
                ppid = 0
                mem = 0
                for line in f:
                    if line.startswith("PPid:"):
                        ppid = int(line.split()[1])
                    elif line.startswith("VmRSS:"):
                        mem = int(line.split()[1]) * 1024
                    if ppid and mem:
                        break
            parent[int(n)] = ppid
            rss[int(n)] = mem
        except Exception:
            continue
    app_count = 0
    app_rss = 0
    if master_pid:
        keep = set()
        stack = [int(master_pid)]
        while stack:
            pid = stack.pop()
            if pid in keep:
                continue
            keep.add(pid)
            stack += [p for p, pp in parent.items() if pp == pid]
        for pid in keep:
            if pid in rss:
                app_count += 1
                app_rss += rss[pid]
    return {"procs": len(parent), "app_procs": app_count, "app_rss": app_rss,
            "master_pid": int(master_pid or 0)}


def resource_snapshot(master_pid=0):
    """负载、CPU、内存与博客进程资源；只在 Linux 读到真实数据。"""
    if not os.path.exists("/proc/meminfo"):
        return {"error": "当前系统没有 /proc，无法读取资源监控数据（生产 Linux 可用）"}
    try:
        load1 = load5 = load15 = 0.0
        try:
            with open("/proc/loadavg", "r") as f:
                parts = f.read().split()
            load1, load5, load15 = float(parts[0]), float(parts[1]), float(parts[2])
        except Exception:
            pass
        mem_total = mem_avail = 0
        with open("/proc/meminfo", "r") as f:
            info = {}
            for line in f:
                if ":" in line:
                    k, v = line.split(":", 1)
                    info[k] = int(v.strip().split()[0])
        mem_total = int(info.get("MemTotal") or 0) * 1024
        if "MemAvailable" in info:
            mem_avail = int(info["MemAvailable"]) * 1024
        else:
            mem_avail = (int(info.get("MemFree") or 0) + int(info.get("Buffers") or 0)
                         + int(info.get("Cached") or 0)) * 1024
        mem_used = max(0, mem_total - mem_avail)
        mem_pct = (float(mem_used) / mem_total * 100.0) if mem_total else 0.0
        pc = proc_stats(master_pid)
        return {"load1": load1, "load5": load5, "load15": load15,
                "cpu": cpu_percent() or 0.0,
                "mem_total": mem_total, "mem_avail": mem_avail,
                "mem_used": mem_used, "mem_pct": mem_pct,
                "procs": pc["procs"], "app_procs": pc["app_procs"],
                "app_rss": pc["app_rss"]}
    except Exception as e:
        return {"error": "读取资源监控失败：%s" % e}


def port_in_use(port):
    """保存前先探测端口；只 bind 一下立即释放，不向端口发数据。"""
    if not port:
        return True
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.settimeout(1)
    try:
        s.bind(("0.0.0.0", int(port)))
        return False
    except OSError:
        return True
    finally:
        s.close()


def disk_info():
    """识别根分区/父磁盘；只支持普通 ext4/xfs 分区，LVM/容器不自动动。"""
    findmnt = shutil.which("findmnt")
    lsblk = shutil.which("lsblk")
    blockdev = shutil.which("blockdev")
    growpart = shutil.which("growpart")
    if not findmnt or not lsblk or not blockdev:
        return {"error": "当前环境缺少 findmnt / lsblk / blockdev，无法扩容"}
    if not growpart:
        return {"error": "当前环境缺少 growpart，无法扩容"}
    try:
        root = subprocess.check_output([findmnt, "-no", "SOURCE", "/"],
                                       stderr=subprocess.STDOUT,
                                       universal_newlines=True, timeout=8).strip()
        fstype = subprocess.check_output([findmnt, "-no", "FSTYPE", "/"],
                                         stderr=subprocess.STDOUT,
                                         universal_newlines=True, timeout=8).strip()
    except Exception as e:
        return {"error": "读取根分区失败：%s" % e}
    if not root.startswith("/dev/") or root.startswith("/dev/mapper/") or root.startswith("/dev/dm-"):
        return {"error": "根分区不是普通块设备（%s），不支持站内自动扩容" % root}
    try:
        parent = subprocess.check_output([lsblk, "-no", "PKNAME", root],
                                         stderr=subprocess.STDOUT,
                                         universal_newlines=True, timeout=8).strip()
        if not parent:
            return {"error": "无法识别根分区所属磁盘"}
        try:
            partno = subprocess.check_output([lsblk, "-no", "PARTN", root],
                                             stderr=subprocess.STDOUT,
                                             universal_newlines=True, timeout=8).strip()
        except Exception:
            partno = ""
        if not partno:
            m = re.search(r"(\d+)$", os.path.basename(root))
            partno = m.group(1) if m else ""
        diskdev = "/dev/" + parent
        disk_size = int(subprocess.check_output([blockdev, "--getsize64", diskdev],
                                                stderr=subprocess.STDOUT,
                                                universal_newlines=True, timeout=8).strip())
        part_size = int(subprocess.check_output([blockdev, "--getsize64", root],
                                                stderr=subprocess.STDOUT,
                                                universal_newlines=True, timeout=8).strip())
    except Exception as e:
        return {"error": "读取磁盘容量失败：%s" % e}
    free = max(0, disk_size - part_size)
    ready = False
    # 磁盘末尾常见几百 KB~几 MB 的分区表对齐余量，不能仅凭 blockdev 差值判断。
    # growpart --dry-run 不会写分区表，用它确认分区是否真的还能扩展。
    try:
        dr = subprocess.run([growpart, "--dry-run", diskdev, partno],
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                            universal_newlines=True, timeout=15)
        ready = (dr.returncode == 0 and "CHANGED" in (dr.stdout or "").upper())
        if not ready:
            free = 0
    except Exception:
        free = 0
    return {"root": root, "diskdev": diskdev, "partno": partno,
            "disk_size": disk_size, "part_size": part_size,
            "free": free, "ready": ready, "fstype": fstype}


def expand_root_disk():
    """云控制台扩容云盘后，在站内执行 growpart + resize2fs/xfs_growfs。"""
    info = disk_info()
    if info.get("error"):
        return "error", info["error"]
    if not info.get("ready") or info.get("free", 0) <= 0:
        return "no_space", ("未检测到可扩展空间：分区 %s / 云盘 %s。"
                            "请先在云主机控制台扩容云盘，再回本页点扩容。"
                            % (size_h(info["part_size"]), size_h(info["disk_size"])))
    if info["fstype"] not in ("ext4", "xfs"):
        return "unsupported", "根文件系统是 %s，暂只支持 ext4 / xfs" % info["fstype"]
    growpart = shutil.which("growpart")
    if not growpart:
        return "unsupported", "服务器未安装 growpart，无法自动扩展分区"
    if not info.get("partno"):
        return "unsupported", "无法识别根分区编号"
    try:
        gp = subprocess.run([growpart, info["diskdev"], str(info["partno"])],
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                            universal_newlines=True, timeout=30)
        if gp.returncode != 0:
            detail = (gp.stdout or gp.stderr or "").strip()
            return "error", "扩展分区失败：%s" % (detail or "growpart 返回 %d" % gp.returncode)
        if info["fstype"] == "ext4":
            resize = shutil.which("resize2fs")
            if not resize:
                return "unsupported", "服务器未安装 resize2fs"
            fs = subprocess.run([resize, info["root"]],
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                universal_newlines=True, timeout=60)
        else:
            fs = subprocess.run([shutil.which("xfs_growfs") or "xfs_growfs", "/"],
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                universal_newlines=True, timeout=60)
        if fs.returncode != 0:
            detail = (fs.stdout or fs.stderr or "").strip()
            return "error", "扩展文件系统失败：%s" % (detail or "resize 返回 %d" % fs.returncode)
        return "ok", "扩容完成，当前根分区容量已更新"
    except Exception as e:
        return "error", "扩容执行异常：%s" % e


def request_service_restart(delay=6):
    """先让 HTTP 响应写回，再由 systemd 异步重启；端口文件在启动时读取。"""
    def _restart():
        time.sleep(delay)
        systemctl = shutil.which("systemctl") or "/usr/bin/systemctl"
        try:
            subprocess.Popen([systemctl, "--no-block", "restart", "myblog"],
                             stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                             close_fds=True)
        except Exception:
            log_exc("请求重启 myblog")
    t = threading.Thread(target=_restart, daemon=True)
    t.start()


# ---------------------------------------------------------------- 外部文章导入

_RE_BADHOST = re.compile(r"^(127\.|10\.|172\.(1[6-9]|2[0-9]|3[01])\.|192\.168\.|169\.254\.|0\.)")


def url_guard(u):
    p = urlparse(u.strip())
    if p.scheme not in ("http", "https"):
        return "只支持 http/https 链接"
    if not p.hostname:
        return "链接缺少主机名"
    if p.hostname in ("localhost",) or _RE_BADHOST.match(p.hostname):
        return "不允许抓取内网/本机地址"
    return ""


def fetch_remote(u, timeout=25):
    req = Request(u, headers={
        "User-Agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "
                      "(KHTML, like Gecko) Chrome/120.0 Safari/537.36",
        "Accept": "text/html,application/xhtml+xml",
        "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
    })
    ctx = ssl.create_default_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    r = urlopen(req, timeout=timeout, context=ctx)
    raw = r.read()
    enc = "utf-8"
    m = re.search(r"charset=([\w\-]+)", r.headers.get("Content-Type", "") or "", re.I)
    if m:
        enc = m.group(1)
    try:
        return raw.decode(enc, "replace")
    except LookupError:
        return raw.decode("utf-8", "replace")


def _balanced_div(s, start):
    """从 start 处的 <div> 开始，配对深度找到结束位置"""
    open_re = re.compile(r"<div\b", re.I)
    close_re = re.compile(r"</div\s*>", re.I)
    depth, pos = 0, start
    while True:
        mo = open_re.search(s, pos)
        mc = close_re.search(s, pos)
        if not mc:
            return s[start:]
        if mo and mo.start() < mc.start():
            depth += 1
            pos = mo.end()
        else:
            if depth == 0:
                return s[start:mc.end()]
            depth -= 1
            pos = mc.end()


def slice_main_page(page):
    # 先找主题常见正文容器，命中率最高也最干净
    for cls in ("post-content", "entry-content", "article-content",
                "post-body", "markdown-body", "article_body"):
        m = re.search(r'<div[^>]*class="[^"]*%s[^"]*"[^>]*>' % cls, page, re.I)
        if not m:
            m = re.search(r"<div[^>]*class='[^']*%s[^']*'[^>]*>" % cls, page, re.I)
        if m:
            return _balanced_div(page, m.start())
    lo = page.lower()
    i = lo.find("<article")
    if i >= 0:
        j = lo.find("</article>", i)
        if j > i:
            return page[i:j + 10]
    m = re.search(r"<body[^>]*>", page, re.I)
    return page[m.end():] if m else page


class _MdParser(HTMLParser):
    SKIP = ("script", "style", "noscript", "iframe", "svg", "form", "button",
            "select", "textarea", "input", "nav", "footer", "aside", "header")
    BLOCK = ("p", "div", "section", "article", "table", "ul", "ol", "blockquote",
             "figure", "figcaption", "main", "dl", "dt", "dd", "tr")

    def __init__(self):
        HTMLParser.__init__(self, convert_charrefs=True)
        self.lines = []
        self.buf = ""
        self.skip = 0
        self.pre = 0
        self.lang = ""
        self.code = []
        self.heading = 0
        self.prefix = ""

    def flush(self):
        t = re.sub(r"[ \t\r\f\v]+", " ", self.buf)
        t = re.sub(r"\s+", " ", t).strip()
        self.buf = ""
        if not t or t in ("|", "| "):
            return
        if self.heading:
            self.lines.append("#" * self.heading + " " + t)
            self.heading = 0
        else:
            self.lines.append((self.prefix + t).rstrip())

    def handle_starttag(self, tag, attrs):
        tag = tag.lower()
        a = {k.lower(): (v or "") for k, v in attrs}
        if tag in self.SKIP:
            self.skip += 1
            return
        if self.skip:
            return
        if self.pre:
            if tag == "br":
                self.code.append("\n")
            elif tag == "code":
                m = re.search(r"language-([\w+#.\-]+)", a.get("class", ""))
                if m and not self.lang:
                    self.lang = m.group(1)
            return
        if tag in ("td", "th"):
            cls = a.get("class", "")
            if "gutter" in cls or "linenos" in cls:
                self.skip += 1
                return
        if tag == "figure":
            m = re.search(r"highlight[ \-]([\w+#.\-]+)", a.get("class", ""))
            if m and not self.lang:
                self.lang = m.group(1)
            self.flush()
            return
        if tag == "br":
            self.flush()
        elif tag == "hr":
            self.flush()
            self.lines.append("")
        elif tag == "pre":
            self.flush()
            self.pre = 1
            self.code = []
        elif tag == "code":
            self.buf += "`"
        elif tag in ("h1", "h2", "h3", "h4", "h5", "h6"):
            self.flush()
            self.heading = int(tag[1])
        elif tag == "li":
            self.flush()
            self.prefix = "- "
        elif tag in ("td", "th"):
            self.buf += "| "
        elif tag in self.BLOCK:
            self.flush()

    def handle_endtag(self, tag):
        tag = tag.lower()
        if self.skip:
            if tag in self.SKIP:
                self.skip -= 1
            elif tag in ("td", "th") and tag not in self.SKIP:
                self.skip -= 1
            return
        if tag in self.SKIP:
            return
        if self.pre:
            if tag == "pre":
                self.pre = 0
                body = "".join(self.code).replace("\r\n", "\n").replace("\r", "\n")
                body = "\n".join(l.rstrip() for l in body.split("\n")).strip("\n")
                if body:
                    self.lines.append("```" + self.lang)
                    self.lines.extend(body.split("\n"))
                    self.lines.append("```")
                    self.lines.append("")
                self.code = []
                self.lang = ""
            return
        if tag == "code":
            self.buf += "`"
        elif tag in ("h1", "h2", "h3", "h4", "h5", "h6"):
            self.flush()
            self.heading = 0
            self.lines.append("")
        elif tag == "li":
            self.flush()
            self.prefix = ""
        elif tag in ("td", "th"):
            self.buf += " "
        elif tag in self.BLOCK:
            self.flush()
            if tag != "tr":
                self.lines.append("")

    def handle_data(self, data):
        if self.skip:
            return
        if self.pre:
            self.code.append(data)
        else:
            self.buf += data

    def text(self):
        self.flush()
        out = []
        blank = 0
        for l in self.lines:
            if not l.strip():
                blank += 1
                if blank > 1:
                    continue
                out.append("")
            else:
                blank = 0
                out.append(l.rstrip())
        return "\n".join(out).strip()


def html_to_md(page):
    frag = slice_main_page(page)
    frag = re.sub(r"<!--.*?-->", "", frag, flags=re.S)
    frag = re.sub(r"<(script|style|noscript)\b[^>]*>.*?</\1>", "", frag, flags=re.S | re.I)
    p = _MdParser()
    try:
        p.feed(frag)
        p.close()
    except Exception:
        pass
    return p.text()


def guess_title(page, md):
    m = re.search(r'<meta[^>]+property="og:title"[^>]+content="([^"]+)"', page, re.I)
    if not m:
        m = re.search(r'<meta[^>]+content="([^"]+)"[^>]+property="og:title"', page, re.I)
    if m:
        t = html.unescape(m.group(1)).strip()
        if t:
            return t
    m = re.search(r"<title[^>]*>(.*?)</title>", page, re.S | re.I)
    if m:
        t = html.unescape(re.sub(r"<[^>]+>", "", m.group(1))).strip()
        t = re.split(r"\s+[|｜]\s+|\s+[-–—]\s+", t)[0].strip()
        if t:
            return t
    for line in md.split("\n"):
        if line.startswith("# "):
            t = line[2:].strip()
            if t:
                return t
    return ""


def guess_date(page):
    """尽量从原站页面里取发文时间，取不到返回空串"""
    pats = [
        r'<meta[^>]+property="article:published_time"[^>]+content="([^"]+)"',
        r'<meta[^>]+content="([^"]+)"[^>]+property="article:published_time"',
        r'"datePublished"\s*:\s*"([^"]+)"',
        r'<time[^>]+datetime="([^"]+)"',
    ]
    for pat in pats:
        m = re.search(pat, page, re.I)
        if not m:
            continue
        raw = m.group(1).strip()
        m2 = re.match(r"(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?", raw)
        if m2:
            return "%s-%s-%s %s:%s:%s" % (m2.group(1), m2.group(2), m2.group(3),
                                          m2.group(4), m2.group(5), m2.group(6) or "00")
        m3 = re.match(r"(\d{4})-(\d{2})-(\d{2})$", raw)
        if m3:
            return raw + " 12:00:00"
    return ""


def norm_date(raw):
    """把用户填的日期规范成 YYYY-MM-DD HH:MM:SS，非法返回空串"""
    raw = (raw or "").strip()
    if not raw:
        return ""
    m = re.match(r"(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(?:[ T](\d{1,2}):(\d{1,2})(?::(\d{1,2}))?)?", raw)
    if not m:
        return ""
    y, mo, d = int(m.group(1)), int(m.group(2)), int(m.group(3))
    if not (2000 <= y <= 2100 and 1 <= mo <= 12 and 1 <= d <= 31):
        return ""
    hh = int(m.group(4)) if m.group(4) else 12
    mm = int(m.group(5)) if m.group(5) else 0
    ss = int(m.group(6)) if m.group(6) else 0
    if not (0 <= hh <= 23 and 0 <= mm <= 59 and 0 <= ss <= 59):
        return ""
    return "%04d-%02d-%02d %02d:%02d:%02d" % (y, mo, d, hh, mm, ss)


def import_from_url(u, category, publish, c, author_id=1, author_name="admin", pending=0):
    err = url_guard(u)
    if err:
        return False, err
    try:
        page = fetch_remote(u)
    except Exception as e:
        return False, "抓取失败：%s" % e
    md = html_to_md(page)
    title = guess_title(page, md)
    if not title:
        title = u
    # 去掉正文里与标题重复的第一行
    lines = md.split("\n")
    if lines and lines[0].startswith("# ") and lines[0][2:].strip() == title:
        lines = lines[1:]
    md = "\n".join(lines).strip()
    if len(md) < 120:
        return False, "正文太短，可能是纯 JS 渲染页面或被反爬"
    if len(md) > 60000:
        md = md[:60000] + "\n\n> （正文过长，已截断）"
    paras = [l.strip() for l in md.split("\n")
             if l.strip() and not l.startswith(("#", "```", "- ", "|", ">"))]
    summary = (paras[0] if paras else "")[:110]
    content = (md + "\n\n---\n\n> 本文为转载，原文：%s\n> 版权归原作者所有，如有异议请联系删除。\n" % u)
    if c.execute("SELECT 1 FROM posts WHERE title=?", (title,)).fetchone():
        return False, "已存在同名文章《%s》，跳过" % title
    ts = now_str()
    cts = guess_date(page) or ts          # 尽量沿用原站发文时间，让归档日期分散
    c.execute("INSERT INTO posts (title,summary,category,content,tags,published,pending_review,"
              "author_id,author,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
              (title, summary, category, content, "",
               1 if publish else 0, 1 if pending else 0, int(author_id or 1), author_name, cts, ts))
    c.commit()
    return True, "%s（%d 字，日期 %s）" % (title, len(md), cts[:10])


# ---------------------------------------------------------------- 渲染

def md_to_html(text):
    if not text:
        return ""
    out = []
    in_code = False
    in_list = False
    in_table = False
    t_head = False
    for raw in text.replace("\r\n", "\n").split("\n"):
        line = raw.rstrip()
        if line.strip().startswith("```"):
            if in_code:
                out.append("</code></pre>")
                in_code = False
            else:
                out.append('<pre><code>')
                in_code = True
            continue
        if in_code:
            out.append(html.escape(raw))
            continue

        if in_table and not line.lstrip().startswith("|"):
            out.append("</table>")
            in_table = False
            t_head = False

        if line.lstrip().startswith("|"):
            cells = [c.strip() for c in line.strip().strip("|").split("|")]
            if cells and all(re.match(r"^:?-{2,}:?$", c or "-") for c in cells):
                continue
            if in_list:
                out.append("</ul>")
                in_list = False
            if not in_table:
                out.append('<table class="mdtable">')
                in_table = True
                t_head = True
            tag = "th" if t_head else "td"
            out.append("<tr>%s</tr>" % "".join(
                "<%s>%s</%s>" % (tag, inline(c), tag) for c in cells))
            t_head = False
            continue

        if line.startswith("### "):
            out.append("<h4>%s</h4>" % inline(line[4:]))
        elif line.startswith("## "):
            out.append("<h3>%s</h3>" % inline(line[3:]))
        elif line.startswith("# "):
            out.append("<h2>%s</h2>" % inline(line[2:]))
        elif line.startswith("- "):
            if not in_list:
                out.append("<ul>")
                in_list = True
            out.append("<li>%s</li>" % inline(line[2:]))
            continue
        elif line.startswith("> "):
            out.append("<blockquote>%s</blockquote>" % inline(line[2:]))
        elif line.strip() == "":
            out.append("")
        else:
            out.append("<p>%s</p>" % inline(line))

        if in_list and not line.startswith("- "):
            out.append("</ul>")
            in_list = False

    if in_list:
        out.append("</ul>")
    if in_table:
        out.append("</table>")
    if in_code:
        out.append("</code></pre>")
    return "\n".join(out)


def inline(s):
    s = html.escape(s)
    s = re.sub(r"`([^`]+)`", r"<code>\1</code>", s)
    s = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", s)
    s = re.sub(r"\[([^\]]+)\]\(([^)]+)\)", r'<a href="\2" target="_blank">\1</a>', s)
    return s


LAYOUT = """<!DOCTYPE html>
<html lang="%(lang)s" data-theme="%(theme)s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="theme-color" content="#1e2620">
<title>%(title)s</title>
%(favicon)s
<link rel="stylesheet" href="/static/style.css?v=%(cssv)s">
<link rel="stylesheet" href="/static/themes.css?v=%(cssv)s">
<script>try{var t=localStorage.getItem("myblog_theme");if(t)document.documentElement.setAttribute("data-theme",t);}catch(e){}</script>
</head>
<body class="%(bodycls)s">
%(shell_open)s
%(sidebar)s
<main class="%(maincls)s">
%(body)s
</main>
%(rail)s
%(shell_close)s
<footer class="foot">
  <div class="wrap">
    %(foot)s
  </div>
</footer>
%(fbtab)s
<script>
(function(){
  var sel = document.getElementById("themeSel");
  if (!sel) return;
  try {
    var t = localStorage.getItem("myblog_theme");
    if (t && t !== sel.value) { sel.value = t; document.documentElement.setAttribute("data-theme", t); }
  } catch (e) {}
  sel.onchange = function(){
    var v = this.value;
    document.documentElement.setAttribute("data-theme", v);
    try { localStorage.setItem("myblog_theme", v); } catch (e) {}
  };
})();
(function(){
  var menus = document.querySelectorAll(".fmenu");
  if (!menus.length) return;
  function setOpen(menu, btn, on){
    menu.classList.toggle("open", on);
    btn.setAttribute("aria-expanded", on ? "true" : "false");
  }
  for (var i = 0; i < menus.length; i++) {
    (function(menu){
      var btn = menu.querySelector(".fmenu-btn");
      if (!btn) return;
      btn.onclick = function(e){
        e.preventDefault();
        setOpen(menu, btn, !menu.classList.contains("open"));
      };
    })(menus[i]);
  }
  document.addEventListener("click", function(e){
    for (var i = 0; i < menus.length; i++) {
      if (!menus[i].contains(e.target)) {
        var b = menus[i].querySelector(".fmenu-btn");
        if (b) setOpen(menus[i], b, false);
      }
    }
  });
  document.addEventListener("keydown", function(e){
    if (e.key === "Escape") {
      for (var i = 0; i < menus.length; i++) {
        var b = menus[i].querySelector(".fmenu-btn");
        if (b) setOpen(menus[i], b, false);
      }
    }
  });
})();
(function(){
  var rows = document.querySelectorAll("[data-w]");
  if (!rows.length) return;
  var now = new Date();
  var y = now.getFullYear(), m = now.getMonth(), d = now.getDate();
  var dayStart = new Date(y, m, d);
  var weekStart = new Date(y, m, d - ((now.getDay() + 6) %% 7));
  var monthStart = new Date(y, m, 1);
  var yearStart = new Date(y, 0, 1);
  var nextMonth = new Date(y, m + 1, 1);
  var nextYear = new Date(y + 1, 0, 1);
  var spans = {
    day: [dayStart, new Date(y, m, d + 1)],
    week: [weekStart, new Date(weekStart.getTime() + 7 * 864e5)],
    month: [monthStart, nextMonth],
    year: [yearStart, nextYear]
  };
  for (var i = 0; i < rows.length; i++) {
    var k = rows[i].getAttribute("data-w"), s = spans[k];
    if (!s) continue;
    var pct = Math.max(0, Math.min(100, (now - s[0]) / (s[1] - s[0]) * 100));
    rows[i].style.width = pct.toFixed(1) + "%%";
    var lab = document.querySelector('[data-p="' + k + '"]');
    if (lab) lab.textContent = Math.round(pct) + "%%";
  }
})();
(function(){
  var tab = document.getElementById("fbTab");
  var mask = document.getElementById("fbMask");
  var close = document.getElementById("fbClose");
  if (!tab || !mask) return;
  function show(on){
    mask.hidden = !on;
    document.body.style.overflow = on ? "hidden" : "";
    if (on) {
      var ta = mask.querySelector("textarea");
      if (ta) ta.focus();
    }
  }
  tab.onclick = function(e){
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return;  /* 新标签打开 /feedback */
    e.preventDefault();
    show(true);
  };
  if (close) close.onclick = function(){ show(false); };
  mask.onclick = function(e){
    if (e.target === mask) show(false);
  };
  document.addEventListener("keydown", function(e){
    if (e.key === "Escape" && !mask.hidden) show(false);
  });
  var f = mask.querySelector("form");
  if (f) f.addEventListener("submit", function(){
    var btn = f.querySelector("button.btn");
    if (btn) { btn.disabled = true; btn.textContent = "提交中…"; }
  });
})();
(function(){
  var rows = document.getElementById("dlRows");
  var add = document.getElementById("dlAdd");
  if (!rows || !add) return;
  function renumber(){
    var rs = rows.querySelectorAll(".dlrow");
    for (var i = 0; i < rs.length; i++) {
      var no = rs[i].querySelector(".dlrow-no");
      if (no) no.textContent = "下载项 " + (i + 1);
      var del = rs[i].querySelector(".dlrow-del");
      if (del) del.style.visibility = rs.length > 1 ? "visible" : "hidden";
    }
  }
  add.onclick = function(){
    var first = rows.querySelector(".dlrow");
    if (!first) return;
    var row = first.cloneNode(true);
    var ins = row.querySelectorAll("input,textarea,select");
    for (var i = 0; i < ins.length; i++) {
      if (ins[i].type === "checkbox" || ins[i].type === "radio") ins[i].checked = false;
      else ins[i].value = "";
    }
    rows.appendChild(row);
    renumber();
    var focus = row.querySelector('input[name="dl_name"]');
    if (focus) focus.focus();
  };
  rows.addEventListener("click", function(e){
    var btn = e.target.closest ? e.target.closest(".dlrow-del") : null;
    if (!btn) return;
    var row = btn.closest(".dlrow");
    if (row && rows.querySelectorAll(".dlrow").length > 1) row.remove();
    renumber();
  });
  renumber();
})();
</script>
</body>
</html>
"""


THEMES = [
    ("dark", "深色", "深蓝夜色，代码与表格都清楚"),
    ("light", "浅色", "干净白底，信息密度更高"),
    ("paper", "暖白", "米白纸面 + 墨绿强调，长时间阅读最舒服"),
    ("sepia", "护眼米色", "米黄底色，长时间阅读不刺眼"),
    ("night", "纯黑", "纯黑底，OLED 屏省电、夜里不晃眼"),
    ("ocean", "深海青", "深青底色，冷色调，偏技术风"),
]
THEME_CN = {k: cn for k, cn, _ in THEMES}
THEME_EN = {"dark": "Dark", "light": "Light", "paper": "Warm paper",
            "sepia": "Sepia", "night": "Pure black", "ocean": "Ocean"}
THEME_DESC = {k: desc for k, _, desc in THEMES}
THEME_DOT = {"dark": "#0f1420", "light": "#ffffff", "paper": "#f4f0e7",
             "sepia": "#f2e8d5", "night": "#000000", "ocean": "#061a20"}

# 前台界面语言：只切 UI 文案，不碰文章标题、摘要、正文和分类/标签数据
FRONT_LANG = threading.local()


def front_lang():
    return "en" if getattr(FRONT_LANG, "lang", "zh") == "en" else "zh"


def tr(zh, en):
    return en if front_lang() == "en" else zh


def theme_options(st):
    """后台「网站默认主题」单选卡片"""
    cur = st.get("default_theme") or "dark"
    if cur not in THEME_CN:
        cur = "dark"
    cards = []
    for k, cn, desc in THEMES:
        cards.append(
            '<label class="theme-card"><input type="radio" name="default_theme" value="%s"%s>'
            '<span class="theme-dot" style="background:%s"></span>'
            '<span class="tname">%s</span><span class="tdesc">%s</span></label>'
            % (k, " checked" if k == cur else "", THEME_DOT.get(k, "#888"),
               html.escape(cn), html.escape(desc)))
    return "".join(cards)


ADMIN_NAV = [
    ("内容", [
        ("posts", "/admin?tab=posts", "文章管理", "pend"),
        ("cats", "/admin/cats", "分类管理", ""),
    ]),
    ("账号", [
        ("users", "/admin/users", "用户管理", ""),
        ("groups", "/admin/groups", "用户组", ""),
        ("perms", "/admin/perms", "权限管理", ""),
    ]),
    ("运营", [
        ("feedback", "/admin/feedback", "反馈建议", "fb"),
        ("guestbook", "/admin/guestbook", "留言板", ""),
        ("link_apps", "/admin/link-apps", "友链申请", "la"),
        ("friends", "/admin/friends", "友情链接", ""),
        ("access", "/admin/access", "访问统计", ""),
    ]),
    ("站点", [
        ("settings", "/admin?tab=settings", "站点设置", ""),
        ("system", "/admin?tab=system", "系统与服务", ""),
        ("logs", "/admin?tab=logs", "运行日志", ""),
        ("backup", "/admin?tab=backup", "备份与迁移", ""),
    ]),
    ("帮助", [
        ("manual", "/admin/manual", "部署手册", ""),
    ]),
]


def admin_nav(s, active="overview", badges=None):
    """后台左侧导航：按组排列，当前项高亮，可带待办数字"""
    badges = badges or {}
    is_admin = (s or {}).get("role") == "admin"
    role_cn = "管理员" if is_admin else "编辑"
    st = get_settings() or {}
    logo = norm_logo(st.get("site_logo", ""))
    logo_html = ('<span class="adm-logo"><img src="%s" alt=""></span>' % esc(logo)) if logo else ""
    out = ['<aside class="adm-side"><div class="adm-brand">'
           '<a href="/admin">%s<b>%s</b><i>%s · %s</i></a>'
           '<a class="adm-site" href="/" target="_blank">查看前台 ↗</a></div>'
           % (logo_html,
              esc(st.get("site_title") or "我的博客"),
              esc((s or {}).get("realname") or (s or {}).get("username") or "admin"),
              role_cn)]
    if is_admin:
        out.append('<nav class="adm-nav"><a class="adm-navitem%s" href="/admin">概览</a></nav>'
                   % (" on" if active == "overview" else ""))
    groups = ADMIN_NAV if is_admin else [
        ("内容", [("posts", "/admin?tab=posts", "我的文章", "")]),
        ("帮助", [("manual", "/manual", "使用手册", "")]),
    ]
    for group, items in groups:
        out.append('<p class="adm-group">%s</p><nav class="adm-nav">' % esc(group))
        for key, href, label, badge in items:
            n = int(badges.get(badge) or 0) if badge else 0
            out.append('<a class="adm-navitem%s" href="%s">%s%s</a>' % (
                " on" if active == key else "", href, esc(label),
                ('<em>%d</em>' % n) if n else ""))
        out.append("</nav>")
    out.append('<a class="adm-logout" href="/admin/logout">退出登录</a></aside>')
    return "".join(out)


PAGE_SIZES = [8, 10, 12, 15, 20, 30]
ADMIN_PAGE_SIZE = 20
def page_size(st):
    try:
        n = int(st.get("page_size") or 12)
    except (TypeError, ValueError):
        n = 12
    if n < 4 or n > 100:
        n = 12
    return n


def list_cols(st):
    return "2" if (st.get("list_cols") or "2") == "2" else "1"


def pager_html(cat, page, pages, total, tag=None, search=None):
    """分页条：上一页 / 页码（带省略号）/ 下一页 + 第几页共几篇"""
    if pages <= 1:
        return '<p class="pagemeta">%s</p>' % (tr("共 %d 篇", "%d posts") % total)

    def u(p):
        qs = []
        if cat:
            qs.append("cat=" + quote(cat))
        if tag:
            qs.append("tag=" + quote(tag))
        if search:
            qs.append("q=" + quote(search))
        qs.append("page=%d" % p)
        return "/?" + "&".join(qs)

    parts = []
    if page > 1:
        parts.append('<a class="pg" href="%s">%s</a>' % (u(page - 1), tr("上一页", "Previous")))
    marks = sorted(set([1, pages] + list(range(max(1, page - 2), min(pages, page + 2) + 1))))
    last = 0
    for p in marks:
        if p - last > 1:
            parts.append('<span class="pg-gap">…</span>')
        if p == page:
            parts.append('<span class="pg-cur">%d</span>' % p)
        else:
            parts.append('<a class="pg" href="%s">%d</a>' % (u(p), p))
        last = p
    if page < pages:
        parts.append('<a class="pg" href="%s">%s</a>' % (u(page + 1), tr("下一页", "Next")))
    return ('<nav class="pager">%s</nav>'
            '<p class="pagemeta">%s</p>'
            % ("".join(parts), tr("第 %d / %d 页 · 共 %d 篇",
                                 "Page %d / %d · %d posts") % (page, pages, total)))


def admin_pager_html(page, pages, total, qtext="", status="all"):
    """后台文章列表分页条：保留搜索词与状态筛选，页码过多时省略中间页"""
    base = "/admin?tab=posts"
    extra = ""
    if status and status != "all":
        extra += "&status=" + quote(status)
    if qtext:
        extra += "&q=" + quote(qtext)
    if pages <= 1:
        return '<p class="adm-page-meta">共 %d 篇，当前显示全部</p>' % total

    def u(p):
        return "%s%s&pg=%d" % (base, extra, p)

    parts = []
    if page > 1:
        parts.append('<a class="mini" href="%s">上一页</a>' % u(page - 1))
    marks = sorted(set([1, pages] + list(range(max(1, page - 2), min(pages, page + 2) + 1))))
    last = 0
    for p in marks:
        if p - last > 1:
            parts.append('<span class="adm-page-gap">…</span>')
        if p == page:
            parts.append('<span class="adm-page-cur">%d</span>' % p)
        else:
            parts.append('<a class="mini" href="%s">%d</a>' % (u(p), p))
        last = p
    if page < pages:
        parts.append('<a class="mini" href="%s">下一页</a>' % u(page + 1))
    return ('<nav class="adm-pager">%s</nav>'
            '<p class="adm-page-meta">第 %d / %d 页 · 每页 %d 篇 · 共 %d 篇</p>'
            % ("".join(parts), page, pages, ADMIN_PAGE_SIZE, total))


def theme_switch(st):
    """顶栏主题下拉：访客自选，选择存在 localStorage；站点默认主题由管理员设定"""
    cur = st.get("default_theme") or "dark"
    if cur not in THEME_CN:
        cur = "dark"
    opts = "".join('<option value="%s"%s>%s</option>' % (
        k, " selected" if k == cur else "", html.escape(
            THEME_EN.get(k, cn) if front_lang() == "en" else cn))
        for k, cn, _ in THEMES)
    return ('<span class="theme-switch"><label for="themeSel">%s</label>'
            '<select id="themeSel" title="%s">%s</select></span>' % (
                tr("主题", "Theme"), tr("切换主题（只影响你自己的浏览器）",
                                      "Change theme (this browser only)"), opts))


def css_version():
    v = 0
    for name in ("style.css", "themes.css"):
        try:
            v = max(v, int(os.path.getmtime(os.path.join(STATIC_DIR, name))))
        except Exception:
            pass
    return str(v or 0)


def _tag_list(raw):
    return [t.strip() for t in re.split(r"[,，、;；]", raw or "") if t.strip()]


# 标签补全规则：按标题优先、摘要和正文辅助打分；只补技术/产品名，不覆盖人工标签
AUTO_TAG_RULES = [
    ("NetBox", r"netbox|net box"),
    ("VMware", r"vmware|vsphere|esxi|vcenter|vcsa|nsx|vcf|vsan|vswitch"),
    ("Proxmox", r"proxmox|\bpve\b|\bpve9\b"),
    ("k8s", r"kubernetes|\bk8s\b|kubeadm"),
    ("Docker", r"docker|docker compose"),
    ("Podman", r"podman"),
    ("容器", r"容器|container|containerd|\blxc\b"),
    ("Linux", r"linux|centos|ubuntu|debian|rocky|rhel|red hat|almalinux"),
    ("Windows", r"windows|win10|win11|window server|windows server"),
    ("AD域", r"ad系列|active directory|域控|域认证|ad认证|ad接入|ad ldap"),
    ("认证", r"认证|认证系统|authentication"),
    ("LDAP", r"ldap"),
    ("RADIUS", r"radius|toughradius"),
    ("NPS", r"\bnps\b"),
    ("证书", r"证书|certificate|ad cs"),
    ("安全", r"安全|漏洞|加固|勒索|cve-|入侵|防护"),
    ("防火墙", r"防火墙|firewall|juniper srx|usg|安全策略"),
    ("VPN", r"(?<![A-Za-z])vpn(?![A-Za-z])|openvpn|wireguard|ipsec"),
    ("SD-WAN", r"sd-wan|sdwan|iwan"),
    ("VLAN", r"vlan"),
    ("VXLAN", r"vxlan"),
    ("EVPN", r"evpn"),
    ("BGP", r"(?<![A-Za-z])bgp(?![A-Za-z])"),
    ("OSPF", r"ospf|\bigp\b"),
    ("MPLS", r"mpls|vpls|vpws|l3vpn"),
    ("QinQ", r"qinq"),
    ("组播", r"组播|\bpim\b|multicast"),
    ("交换机", r"交换机|switch|堆叠|vsu|ce交换机"),
    ("路由", r"路由|router|vyos|routeros|\bros\b"),
    ("MikroTik", r"mikrotik|routeros"),
    ("华为", r"华为|huawei"),
    ("H3C", r"h3c"),
    ("Juniper", r"juniper|junos|juniper srx|juniper mx"),
    ("Cisco", r"cisco"),
    ("锐捷", r"锐捷"),
    ("盛科", r"盛科"),
    ("OpenWRT", r"openwrt"),
    ("OPNsense", r"opnsense"),
    ("VyOS", r"vyos"),
    ("DNS", r"(?<![A-Za-z])dns(?![A-Za-z])|递归解析|域名解析"),
    ("DHCP", r"dhcp"),
    ("IPv6", r"ipv6|icmpv6"),
    ("TCP", r"(?<![A-Za-z])tcp(?![A-Za-z])|time_wait|重传|cubic|拥塞"),
    ("BBR", r"bbr|bbrv2"),
    ("网络测试", r"网络测试|ping|\bmtr\b|tcpdump|抓包|丢包|web测试"),
    ("NAC", r"\bnac\b|802\.1x|dot1x"),
    ("无线", r"wlan|wifi|无线"),
    ("RoCE", r"roce|无损网络|dscp"),
    ("M-LAG", r"m-lag|mlag"),
    ("HCIE", r"hcie|datacom"),
    ("Datacom", r"datacom"),
    ("网络工程师", r"网络工程师|全栈网络"),
    ("Zabbix", r"zabbix"),
    ("Grafana", r"grafana"),
    ("ELK", r"(?<![A-Za-z])elk(?![A-Za-z])|elasticsearch|logstash|kibana"),
    ("日志", r"日志|syslog|rsyslog|victorialogs|filebeat|vector|log"),
    ("监控", r"监控|告警|watchalert|frostmourne|cacti"),
    ("SNMP", r"snmp|snmpv3"),
    ("数据库", r"数据库|mysql|mariadb|postgres|pgsql|timescaledb|redis|oracle|sqlite"),
    ("MySQL", r"mysql|mariadb"),
    ("PostgreSQL", r"postgres|pgsql|pg"),
    ("Redis", r"redis"),
    ("TimescaleDB", r"timescaledb"),
    ("备份", r"veeam|backup|备份|灾备|replication"),
    ("灾备", r"灾备|backup replication|veeam"),
    ("Veeam", r"veeam"),
    ("存储", r"存储|ceph|vsan|raid|共享存储|分布式存储|vdo|重复数据删除"),
    ("Ceph", r"ceph"),
    ("虚拟化", r"虚拟化|virtual|hypervisor|\bkvm\b|\blxc\b"),
    ("超融合", r"超融合"),
    ("集群", r"集群|cluster|高可用|\bha\b|galera|sentinel|哨兵"),
    ("服务器", r"服务器|裸金属|baremetal|机架|上架|\bidc\b|ipmi|idrac|pdu|fru"),
    ("IPMI", r"ipmi|idrac|带外|fru"),
    ("IDC", r"\bidc\b|机房|机柜|上架|数据中心"),
    ("裸金属", r"裸金属|baremetal"),
    ("自动化", r"自动化|ansible|playbook|脚本"),
    ("Python", r"python|python3"),
    ("AI", r"(?<![A-Za-z])ai(?![A-Za-z])|大模型|llm|ollama|vllm|rag|dify|gpu|推理|知识库"),
    ("LLM", r"llm|大模型|ollama|vllm|openai"),
    ("GPU", r"gpu|显存|cuda"),
    ("知识库", r"rag|知识库|向量库|dify"),
    ("RAG", r"(?<![A-Za-z])rag(?![A-Za-z])|检索增强"),
    ("Dify", r"dify"),
    ("Ollama", r"ollama"),
    ("vLLM", r"vllm"),
    ("API网关", r"api网关|one-api|new-api"),
    ("代理", r"代理|proxy|socks|tun2proxy"),
    ("微信", r"微信|wechat|企微|企业微信"),
    ("机器人", r"机器人|langbot|\bbot\b"),
    ("邮件", r"邮箱|邮件|tempmail|smtp|imap"),
    ("PDF", r"(?<![A-Za-z])pdf(?![A-Za-z])|stirling"),
    ("图床", r"图床|telegraph"),
    ("Cloudflare", r"cloudflare|workers"),
    ("KMS", r"(?<![A-Za-z])kms(?![A-Za-z])"),
    ("激活", r"激活|kms"),
    ("Sublime", r"sublime"),
    ("MobaXterm", r"mobaxterm"),
    ("JumpServer", r"jumpserver|堡垒机|跳板机"),
    ("Cloudpods", r"cloudpods"),
    ("VictoriaLogs", r"victorialogs"),
    ("Frostmourne", r"frostmourne|霜之哀伤"),
    ("Cacti", r"cacti"),
    ("phpIPAM", r"phpipam"),
    ("Team-Nav", r"team-nav|内部导航"),
    ("SFTPGo", r"sftpgo"),
    ("文件服务器", r"文件服务器|sftpgo"),
    ("软件", r"软件|工具箱"),
    ("工具", r"工具|toolbox|工具箱"),
    ("网站", r"网站|站点|博客|web"),
    ("域名", r"域名|domain"),
    ("IP地址", r"ip地址|ipv4|子网|掩码"),
    ("子网", r"子网|掩码|/31"),
    ("网关", r"网关|gateway"),
    ("内核", r"内核|kernel"),
    ("性能", r"性能|优化|调优|吞吐|延迟"),
    ("排障", r"排障|排查|故障|报错|无法|失败|问题|异常"),
    ("升级", r"升级|update|version"),
    ("迁移", r"迁移|migrate"),
    ("VDO", r"(?<![A-Za-z])vdo(?![A-Za-z])"),
    ("重复数据删除", r"重复数据删除|dedup"),
    ("RDS", r"(?<![A-Za-z])rds(?![A-Za-z])|远程桌面服务"),
    ("RDP", r"(?<![A-Za-z])rdp(?![A-Za-z])|远程桌面"),
    ("多会话", r"多会话|多用户"),
    ("组策略", r"组策略|gpo"),
    ("RAID", r"(?<![A-Za-z])raid(?![A-Za-z])|阵列卡"),
    ("机柜", r"机柜|机架|上架"),
    ("Office", r"office|kms"),
    ("Syslog", r"syslog|rsyslog"),
    ("MTR", r"(?<![A-Za-z])mtr(?![A-Za-z])"),
    ("Ping", r"(?<![A-Za-z])ping(?![A-Za-z])"),
    ("Edge", r"edge浏览器|edge \("),
    ("浏览器", r"浏览器|browser"),
    ("短信", r"短信|cmpp|sms"),
    ("CMPP", r"cmpp"),
    ("协议", r"协议|protocol"),
    ("OpenCode", r"opencode"),
    ("LangBot", r"langbot"),
    ("OpenClaw", r"openclaw"),
    ("Akvorado", r"akvorado"),
    ("NetFlow", r"netflow|sflow|流日志"),
    ("资产", r"资产|asset|cmdb"),
    ("插件", r"插件|plugin"),
    ("PowerCLI", r"powercli"),
    ("Panabit", r"panabit"),
    ("WireGuard", r"wireguard"),
    ("Junos", r"junos"),
    ("SSH", r"(?<![A-Za-z])ssh(?![A-Za-z])|telnet"),
    ("CSV", r"(?<![A-Za-z])csv(?![A-Za-z])"),
    ("索引", r"索引|index template"),
    ("Logstash", r"logstash"),
    ("Filebeat", r"filebeat"),
    ("Vector", r"\bvector\b"),
    ("兼容性", r"兼容性|compatibility"),
    ("架构", r"架构|architecture"),
    ("软件源", r"软件源|apt源|yum源"),
    ("分区", r"分区|partition"),
    ("Netplan", r"netplan"),
    ("vSwitch", r"vswitch|虚拟交换机"),
    ("vSAN", r"vsan"),
    ("VCF", r"(?<![A-Za-z])vcf(?![A-Za-z])"),
    ("NSX", r"(?<![A-Za-z])nsx(?![A-Za-z])"),
    ("VCSA", r"vcsa|vcenter"),
    ("ESXi", r"esxi"),
    ("Pigsty", r"pigsty"),
    ("Galera", r"galera"),
    ("MariaDB", r"mariadb"),
    ("Elasticsearch", r"elasticsearch"),
    ("OpenSearch", r"opensearch"),
    ("RSS", r"(?<![A-Za-z])rss(?![A-Za-z])"),
    ("无损网络", r"无损网络|智能无损"),
    ("广域网", r"广域网|sd-wan|sdwan"),
    ("光传输", r"波分|wdm|otn"),
    ("程控交换机", r"程控交换机|tc-2000"),
    ("云", r"云端|云服务|云主机|云桌面"),
    ("云桌面", r"云桌面|selkies|云端微信"),
    ("Nginx", r"nginx"),
    ("反向代理", r"反向代理"),
    ("LNMP", r"lnmp"),
    ("Harbor", r"harbor"),
    ("镜像", r"镜像"),
    ("编排", r"编排|orchestrat"),
    ("CentOS", r"centos"),
    ("RHEL", r"rhel|rocky linux|red hat|almalinux"),
    ("二维码", r"二维码|qr"),
    ("数据中心", r"数据中心|datacenter"),
    ("操作系统", r"操作系统|operating system"),
]


def _tag_norm(s):
    return (s or "").strip().lower()


def suggest_tags(title, summary="", content="", category="", limit=4):
    """根据标题/摘要推荐标签；标题命中权重最高，正文只做辅助。"""
    title = title or ""
    summary = summary or ""
    body = (content or "")[:9000]
    seen = set()
    scored = []
    for tag, pattern in AUTO_TAG_RULES:
        key = _tag_norm(tag)
        if key in seen:
            continue
        seen.add(key)
        try:
            nt = len(re.findall(pattern, title, re.I))
            ns = len(re.findall(pattern, summary, re.I)) if summary else 0
            nb = min(2, len(re.findall(pattern, body, re.I))) if body else 0
        except re.error:
            continue
        # 先用标题和摘要保证精确度；正文只给标题信息不足的文章做少量兜底
        if not (nt or ns):
            continue
        score = nt * 10 + ns * 2 + (nb if nt == 0 else 0)
        scored.append((score, nt, tag))
    scored.sort(key=lambda x: (-x[0], -x[1], -len(x[2]), x[2]))
    result = []
    for _, _, tag in scored:
        if _tag_norm(tag) not in {_tag_norm(x) for x in result}:
            result.append(tag)
        if len(result) >= limit:
            break
    if len(result) < 2 and category and _tag_norm(category) not in {_tag_norm(x) for x in result}:
        result.append(category)
    return result[:limit]


def auto_tag_posts(apply=False, target=4):
    """给空标签文章按内容补标签；已有标签的文章不覆盖。"""
    c = conn()
    rows = c.execute("SELECT id,title,summary,content,category,tags FROM posts ORDER BY id").fetchall()
    stats = {"scanned": len(rows), "changed": 0, "added": 0, "snapshot": ""}
    updates = []
    for r in rows:
        old = _tag_list(r["tags"])
        if old:
            continue
        new_tags = suggest_tags(r["title"], r["summary"], r["content"],
                                r["category"], limit=target)
        add = []
        for t in new_tags:
            if _tag_norm(t) not in {_tag_norm(x) for x in old + add}:
                add.append(t)
        if add:
            updates.append((add, int(r["id"])))
            stats["changed"] += 1
            stats["added"] += len(add)
    if apply and updates:
        try:
            os.makedirs(BACKUP_DIR, exist_ok=True)
            snap = os.path.join(BACKUP_DIR, "blog-before-autotag-%s.db" % time.strftime("%Y%m%d-%H%M%S"))
            db_snapshot(snap)
            stats["snapshot"] = os.path.basename(snap)
            c.execute("BEGIN IMMEDIATE")
            for tags, pid in updates:
                c.execute("UPDATE posts SET tags=? WHERE id=?", (",".join(tags), pid))
            c.commit()
        except Exception:
            try:
                c.execute("ROLLBACK")
            except Exception:
                pass
            raise
    c.close()
    return stats


def related_posts(post, limit=6):
    """按共享标签找相关文章；没有标签时用内容推测标签，不足再用同分类补位。"""
    tags = {_tag_norm(t) for t in _tag_list(post["tags"])}
    if not tags:
        tags = {_tag_norm(t) for t in suggest_tags(
            post["title"], post["summary"], post["content"], post["category"], limit=6)}
    c = conn()
    rows = c.execute(
        "SELECT id,title,summary,tags,category,created_at,author FROM posts"
        " WHERE published=1 AND id<>? ORDER BY created_at DESC, id DESC",
        (post["id"],)).fetchall()
    c.close()
    scored = []
    for r in rows:
        rt = {_tag_norm(t) for t in _tag_list(r["tags"])}
        shared = tags & rt
        same = 4 if (r["category"] or DEFAULT_CAT) == (post["category"] or DEFAULT_CAT) else 0
        score = len(shared) * 10 + same
        if not score:
            continue
        scored.append((score, len(shared), (r["created_at"] or ""), r, shared))
    scored.sort(key=lambda x: (x[0], x[1], x[2]), reverse=True)
    result = []
    for score, shared_n, created, r, shared in scored[:limit]:
        d = dict(r)
        d["_shared"] = sorted(shared)
        result.append(d)
    return result


def site_summary():
    """首页/侧栏共用的一组站点数字：文章、分类、标签、运行天数、最近更新"""
    c = conn()
    row = c.execute(
        "SELECT COUNT(*) AS n, MIN(created_at) AS mn, MAX(updated_at) AS mx"
        " FROM posts WHERE published=1").fetchone()
    tag_rows = c.execute("SELECT tags FROM posts WHERE published=1").fetchall()
    cat_rows_ = c.execute(
        "SELECT category, COUNT(*) AS n FROM posts WHERE published=1 GROUP BY category").fetchall()
    recent = c.execute(
        "SELECT id,title,category,created_at FROM posts WHERE published=1"
        " ORDER BY created_at DESC, id DESC LIMIT 5").fetchall()
    start_row = c.execute("SELECT value FROM settings WHERE key='site_start'").fetchone()
    c.close()
    site_start = ((start_row["value"] if start_row else "") or "").strip()
    tags = {}
    for r in tag_rows:
        for t in _tag_list(r["tags"]):
            tags[t] = tags.get(t, 0) + 1
    total = int(row["n"] or 0)
    cat_counts = {r["category"] or DEFAULT_CAT: int(r["n"]) for r in cat_rows_}
    order = [r["name"] for r in cat_rows(True)]
    cats = [(name, cat_counts.get(name, 0)) for name in order]
    cats += [(name, n) for name, n in cat_counts.items() if name not in order]
    days = 0
    start = site_start or SITE_START_DEFAULT
    try:
        d0 = datetime.date(*[int(x) for x in start[:10].split("-")])
        days = max(1, (datetime.date.today() - d0).days + 1)
    except Exception:
        start = SITE_START_DEFAULT
        d0 = datetime.date(*[int(x) for x in start.split("-")])
        days = max(1, (datetime.date.today() - d0).days + 1)
    return {"total": total, "cats": cats, "cat_total": len(cats),
            "tags": tags, "tag_total": len(tags), "days": days,
            "start": start, "min": (row["mn"] or "")[:10],
            "max": (row["mx"] or "")[:10], "recent": recent}


def site_tools_html(st, cls=""):
    """右上角快捷区：友链、后台入口、当前界面语言切换（文章正文不翻译）"""
    lang = front_lang()
    target = getattr(FRONT_LANG, "path", "/") or "/"
    nxt = quote(target, safe="")
    if lang == "en":
        lang_html = ('<a class="lang-pill" href="/lang/zh?next=%s">中文</a>'
                     '<span class="lang-pill on">EN</span>' % nxt)
    else:
        lang_html = ('<span class="lang-pill on">中文</span>'
                     '<a class="lang-pill" href="/lang/en?next=%s">EN</a>' % nxt)
    return ('<div class="site-tools %s">%s'
            '<a class="tool-link" href="/admin">%s</a>'
            '<span class="tool-sep"></span>%s</div>') % (
        cls, friend_menu(st), tr("后台入口", "Admin"), lang_html)


def front_sidebar(st, active="", summary=None, cat=None):
    summary = summary or site_summary()
    title = st.get("site_title", "IT 运维笔记")
    sub = st.get("site_sub", "")
    mark = re.sub(r"[^\w]", "", title)[:2].upper() or "IT"
    logo = norm_logo(st.get("site_logo", ""))
    if logo:
        brand_mark = ('<span class="dock-mark has-logo"><img src="%s" alt="%s" '
                      'loading="lazy"></span>' % (esc(logo), esc(title)))
    else:
        brand_mark = '<span class="dock-mark">%s</span>' % esc(mark)
    nav = [("home", "/", "⌂", tr("首页", "Home"))]
    if guestbook_on(st):
        nav.append(("guestbook", "/guestbook", "💬", tr("留言板", "Guestbook")))
    if link_apply_on(st):
        nav.append(("apply", "/apply-link", "🤝", tr("友链申请", "Link request")))
    nav += [("manual", "/manual", "✎", tr("使用手册", "Manual")),
            ("feedback", "/feedback", "✉", tr("反馈建议", "Feedback"))]
    nav_html = "".join(
        '<a class="dock-nav-a%s" href="%s"><i>%s</i><span>%s</span></a>'
        % (" on" if active == k else "", href, ic, label) for k, href, ic, label in nav)
    cats = []
    for name, n in summary["cats"]:
        cats.append('<a class="dock-cat%s" href="/?cat=%s"><span>%s</span><em>%d</em></a>'
                    % (" on" if cat == name else "", quote(name), esc(name), n))
    cats_html = "".join(cats) or '<p class="dock-empty">%s</p>' % tr("还没有分类", "No categories yet")
    return ('<aside class="dock">'
            '<a class="dock-brand" href="/">%s'
            '<span class="dock-name"><b>%s</b><i>%s</i></span></a>'
            '%s'
            '<nav class="dock-nav">%s</nav>'
            '<div class="dock-sec"><span>%s</span><b>%d</b></div>'
            '<div class="dock-cats">%s</div>'
            '<div class="dock-bottom">%s'
            '<p class="dock-note">%s</p></div>'
            '</aside>') % (
        brand_mark, esc(title), esc(sub or "系统 · 网络 · 容器 · 自动化"),
        site_tools_html(st, "dock-tools"), nav_html, tr("分类", "Categories"),
        summary["cat_total"], cats_html, theme_switch(st),
        tr("共 %d 篇 · 更新于 %s", "%d posts · updated %s") % (
            summary["total"], esc(summary["max"] or "—")))


def front_rail(st, summary=None, tag=None):
    summary = summary or site_summary()
    info = [("posts", tr("文章数目", "Posts"), summary["total"], "b"),
            ("cats", tr("分类数目", "Categories"), summary["cat_total"], "g"),
            ("tags", tr("标签数目", "Tags"), summary["tag_total"], "o"),
            ("days", tr("运行天数", "Days online"), summary["days"], "p")]
    info_html = "".join('<div class="winfo"><span>%s</span><em class="%s">%s</em></div>'
                        % (label, cls, tr("%d 天", "%d days") % val if key == "days" else val)
                        for key, label, val, cls in info)
    tags = sorted(summary["tags"].items(), key=lambda x: (-x[1], x[0]))[:22]
    if tag and tag not in {t for t, _ in tags}:
        tags = [(tag, summary["tags"].get(tag, 0))] + tags[:21]
    cloud = "".join('<a class="wtag wc%d%s" href="/?tag=%s">%s<em>%d</em></a>'
                    % (i % 5, " on" if tag and _tag_norm(t) == _tag_norm(tag) else "",
                       quote(t), esc(t), n) for i, (t, n) in enumerate(tags)) or \
        '<p class="wempty">%s</p>' % tr("暂无标签", "No tags yet")
    recent = "".join(
        '<a class="wpost" href="/post/%d"><b>%s</b><span>%s</span></a>'
        % (r["id"], esc(r["title"]), esc((r["created_at"] or "")[:10]))
        for r in summary["recent"]) or '<p class="wempty">%s</p>' % tr("暂无文章", "No posts yet")
    return ('<aside class="rail">%s'
            '<section class="widget"><h3>%s</h3><div class="winfos">%s</div>'
            '<p class="wnote">%s</p></section>'
            '<section class="widget"><h3>%s</h3><div class="wposts">%s</div></section>'
            '<section class="widget"><h3>%s</h3>'
            '<div class="wprog"><div class="wrow"><span>%s</span><div class="wbar"><i data-w="day"></i></div><b data-p="day">--</b></div>'
            '<div class="wrow"><span>%s</span><div class="wbar"><i data-w="week"></i></div><b data-p="week">--</b></div>'
            '<div class="wrow"><span>%s</span><div class="wbar"><i data-w="month"></i></div><b data-p="month">--</b></div>'
            '<div class="wrow"><span>%s</span><div class="wbar"><i data-w="year"></i></div><b data-p="year">--</b></div>'
            '</div></section>'
            '<section class="widget"><h3>%s</h3><div class="wcloud">%s</div></section>'
            '</aside>') % (
        site_tools_html(st, "rail-tools"), tr("博客信息", "Blog info"), info_html,
        tr("建于 %s · 最近更新 %s", "Since %s · updated %s") % (
            esc(summary.get("start") or summary["min"] or "—"), esc(summary["max"] or "—")),
        tr("最近更新", "Recent posts"), recent,
        tr("时间进度", "Time progress"),
        tr("今日", "Today"), tr("本周", "This week"),
        tr("本月", "This month"), tr("今年", "This year"),
        tr("标签云", "Tag cloud"), cloud)


def layout(title, body, st=None, admin=False, active="", plain=False, cat=None, tag=None,
           admin_entry=False):
    st = st or get_settings()
    theme = st.get("default_theme") or "dark"
    if theme not in THEME_CN:
        theme = "dark"
    if admin or plain:
        shell_open = shell_close = sidebar = rail = ""
    else:
        summary = site_summary()
        shell_open = '<div class="site-shell">'
        shell_close = "</div>"
        sidebar = front_sidebar(st, active, summary, cat)
        rail = front_rail(st, summary, tag)
    logo = norm_logo(st.get("site_logo", ""))
    favicon = ('<link rel="icon" href="%s">' % html.escape(logo)) if logo else ""
    return LAYOUT % {
        "title": html.escape(title),
        "lang": "zh-CN" if (admin or plain or front_lang() != "en") else "en",
        "site_title": html.escape(st.get("site_title", "IT 运维笔记")),
        "favicon": favicon,
        "foot": "" if admin else foot_html(st),
        "cssv": css_version(),
        "theme": theme,
        "bodycls": "admin-mode" if admin else ("plain-mode" if plain else ""),
        "maincls": "site-main" if not (admin or plain) else "plain-main",
        "shell_open": shell_open, "shell_close": shell_close,
        "sidebar": sidebar, "rail": rail,
        "fbtab": "" if (admin or plain) else feedback_tab(st),
        "body": body,
    }


CONTACT_KEYS = ["contact_email", "contact_qq", "contact_wechat", "contact_other"]

FRIEND_COLORS = ["#4a7bd6", "#2f9a86", "#b96b3d", "#8266c8",
                 "#3f93ad", "#b95a86", "#6f8f3a", "#a95a5a"]


def norm_url(u):
    """只上 http/https；裸域名自动补 http://，其余丢弃"""
    u = (u or "").strip()
    if not u:
        return ""
    if re.match(r"^https?://\S+$", u, re.I):
        return u
    if re.match(r"^[\w.-]+\.(?:\w{2,}|com|cn|net|org)(?:/\S*)?$", u, re.I):
        return "http://" + u
    return ""


def norm_logo(u):
    """Logo 可填外链图片，也可填本站 /static/ 下的文件路径"""
    u = (u or "").strip()
    if not u:
        return ""
    if re.match(r"^https?://\S+$", u, re.I):
        return u
    if u.startswith("/static/") and ".." not in u:
        return u
    return ""


def image_ext(data):
    """按文件头识别图片类型，避免只信扩展名；只接受常见位图。"""
    if data.startswith(b"\x89PNG\r\n\x1a\n"):
        return "png"
    if data.startswith(b"\xff\xd8"):
        return "jpg"
    if data[:6] in (b"GIF87a", b"GIF89a"):
        return "gif"
    if data[:4] == b"RIFF" and data[8:12] == b"WEBP":
        return "webp"
    return ""


def friends_all(only_enabled=True):
    c = conn()
    sql = "SELECT * FROM friends"
    if only_enabled:
        sql += " WHERE enabled=1"
    sql += " ORDER BY sort, id"
    rows = c.execute(sql).fetchall()
    c.close()
    return rows


def friend_logo_html(f):
    """Logo：有图用图，加载失败或没填时退化成「首字母色块」，不会出现破图"""
    name = (f["name"] or "?").strip() or "?"
    color = FRIEND_COLORS[sum(ord(ch) for ch in name) % len(FRIEND_COLORS)]
    logo = norm_logo(f["logo"] if "logo" in f.keys() else "")
    img = ('<img src="%s" alt="" loading="lazy" onerror="this.remove()">' % esc(logo)) if logo else ""
    return ('<span class="flogo"><em style="background:%s">%s</em>%s</span>'
            % (color, esc(name[0].upper()), img))


def friend_menu(st):
    """右上角「友链」下拉：包含后台友链管理的数据 + 设置里的纯文字补充链接"""
    fs = friends_all(True)
    items = []
    seen = set()

    def add_item(name, url, note, logo_html):
        url = norm_url(url)
        if not url or url in seen:
            return
        seen.add(url)
        label = (name or url).strip() or url
        items.append(
            '<a class="flink" href="%s" target="_blank" rel="noopener" title="%s">%s'
            '<span class="fmeta"><b>%s</b><i>%s</i></span></a>'
            % (esc(url), esc(label), logo_html, esc(label), esc(note or urlparse(url).netloc)))

    for f in fs:
        add_item(f["name"], f["url"], (f["note"] or "").strip(), friend_logo_html(f))
    for line in (st.get("friend_links") or "").splitlines():
        line = line.strip()
        if not line:
            continue
        if "|" in line:
            name, url = [x.strip() for x in line.split("|", 1)]
        elif re.match(r"^https?://\S+$", line):
            name, url = line, line
        else:
            bits = line.split()
            if len(bits) < 2:
                continue
            name, url = " ".join(bits[:-1]), bits[-1]
        name = (name or url).strip() or url
        color = FRIEND_COLORS[sum(ord(ch) for ch in name) % len(FRIEND_COLORS)]
        logo_html = ('<span class="flogo"><em style="background:%s">%s</em></span>'
                     % (color, esc(name[0].upper())))
        add_item(name, url, urlparse(url).netloc, logo_html)
    if not items:
        return ""
    return ('<div class="fmenu">'
            '<button type="button" class="fmenu-btn" aria-expanded="false">'
            '<span class="fmenu-ic">🔗</span>%s<em>%d</em></button>'
            '<div class="fmenu-pop">'
            '<p class="fmenu-title">%s</p>'
            '<div class="fmenu-grid">%s</div></div></div>'
            % (esc(tr("友链", "Friends")), len(items),
               esc(tr("友情链接", "Friend links")), "".join(items)))


FEEDBACK_KINDS = [("suggest", "功能建议"), ("bug", "问题反馈"),
                  ("content", "内容纠错"), ("other", "其他")]
FEEDBACK_EN = {"suggest": "Feature request", "bug": "Bug report",
               "content": "Content correction", "other": "Other"}
FEEDBACK_CN = dict(FEEDBACK_KINDS)


def feedback_on(st):
    return (st.get("feedback_on") or "1") == "1"


def guestbook_on(st):
    return (st.get("guestbook_on") or "1") == "1"


def link_apply_on(st):
    return (st.get("link_apply_on") or "1") == "1"


def feedback_fields(first_label=None):
    kinds = "".join(
        '<label class="fbk"><input type="radio" name="kind" value="%s"%s><span>%s</span></label>'
        % (k, " checked" if i == 0 else "",
           esc(FEEDBACK_EN[k] if front_lang() == "en" else cn))
        for i, (k, cn) in enumerate(FEEDBACK_KINDS))
    label = first_label or tr("提交反馈", "Submit feedback")
    return ('<div class="fb-kinds">%s</div>'
            '<textarea name="content" rows="5" maxlength="500" required '
            'placeholder="%s"></textarea>'
            '<input name="contact" maxlength="80" placeholder="%s">'
            '<button class="btn" type="submit">%s</button>'
            '<p class="fb-tip">%s</p>'
            % (kinds,
               esc(tr("写下你的建议或遇到的问题，500 字以内",
                      "Tell us your suggestion or the issue you hit (max 500 chars)")),
               esc(tr("联系方式（可选：邮箱 / QQ / 微信，方便回复你）",
                      "Contact (optional: email / QQ / WeChat, so we can reply)")),
               esc(label),
               esc(tr("提交后会直接进入站长后台；只留联系方式不会公开展示。",
                      "This goes straight to the site owner; contact details are never shown publicly."))))


def feedback_tab(st):
    """右侧悬浮「反馈建议」页签 + 弹层表单；禁用时整块不渲染"""
    if not feedback_on(st):
        return ""
    title = tr("反馈建议", "Feedback")
    sub = tr("站点是个人维护的，每条我都会看。留下联系方式可以回你。",
             "This site is run by one person. I read every message; leave contact info if you want a reply.")
    return ('<a class="fb-tab" id="fbTab" href="/feedback" title="%s">'
            '<span class="fb-ic">💬</span><span class="fb-txt">%s</span></a>'
            '<div class="fb-mask" id="fbMask" hidden>'
            '<div class="fb-card" role="dialog" aria-modal="true" aria-label="%s">'
            '<button type="button" class="fb-x" id="fbClose" aria-label="%s">×</button>'
            '<h3>%s</h3>'
            '<p class="fb-sub">%s</p>'
            '<form method="post" action="/feedback" class="fb-form">%s</form>'
            '</div></div>' % (esc(title), esc(title), esc(title),
                              esc(tr("关闭", "Close")), esc(title), esc(sub),
                              feedback_fields(tr("提交反馈", "Submit feedback"))))


def foot_html(st):
    """页脚：联系方式 + 备案信息；管理入口只在右上角，不在页脚重复"""
    parts = []
    email = (st.get("contact_email") or "").strip()
    if email:
        parts.append('<a href="mailto:%s">📮 %s</a>' % (esc(email), esc(email)))
    qq = (st.get("contact_qq") or "").strip()
    if qq:
        parts.append('<span>%s：%s</span>' % (tr("QQ", "QQ"), esc(qq)))
    wx = (st.get("contact_wechat") or "").strip()
    if wx:
        parts.append('<span>%s：%s</span>' % (tr("微信", "WeChat"), esc(wx)))
    other = (st.get("contact_other") or "").strip()
    if other:
        parts.append('<span>%s</span>' % esc(other))
    contact = ('<div class="foot-contact">%s：%s</div>' % (
        tr("联系方式", "Contact"), " ｜ ".join(parts))) if parts else ""

    icp_no = (st.get("icp_no") or "").strip()
    police_no = (st.get("police_no") or "").strip()
    beian = []
    if icp_no:
        icp_url = norm_url(st.get("icp_url") or "") or "https://beian.miit.gov.cn/"
        beian.append('<a href="%s" target="_blank" rel="noopener">%s</a>'
                     % (esc(icp_url), esc(icp_no)))
    if police_no:
        police_url = norm_url(st.get("police_url") or "")
        if police_url:
            beian.append('<a href="%s" target="_blank" rel="noopener">%s</a>'
                         % (esc(police_url), esc(police_no)))
        else:
            beian.append('<span>%s</span>' % esc(police_no))
    beian_html = ('<div class="foot-links foot-beian"><span class="foot-label">%s</span>%s</div>'
                  % (tr("备案", "Filing"), '<span class="foot-sep"> ｜ </span>'.join(beian))) \
        if beian else ""
    if contact or beian_html:
        return contact + beian_html
    return ""


def esc(v):
    return html.escape("" if v is None else str(v))


MANUAL_MD = """# 使用手册

本站是一套「纯 Python 标准库」的个人技术博客：前台看文章与网盘资源，登录后台可以写文章、挂下载项、导入外部文章。

本手册面向**访客和编辑**。部署、默认管理员账号、用户权限、日志、备份这些站长内容，已经拆到 **《部署与运维手册》**：登录后台后访问 `http://<公网IP>/admin/manual`（未登录会自动跳到登录页）。

## 一、快速上手

### 1. 访问

- 前台首页：`http://<公网IP>/`
- 文章详情：`/post/<id>`
- 使用手册：`/manual`（就是本页）
- 反馈建议：`/feedback`，左侧导航也有入口
- 留言板：`/guestbook`，首页入口卡和左侧导航都能进入
- 友链申请：`/apply-link`，提交后由站长审核

### 2. 登录

后台地址 `http://<公网IP>/admin`。账号由站长分配，本站不开放注册。

- 需要账号或忘记密码：走左侧「反馈建议」，或用页脚的联系方式找站长
- 初始管理员账号与密码属于站长信息，**不在本手册公开**，见《部署与运维手册》
- 登录会话保存在数据库；默认最长 12 小时，可在后台「站点设置 → 会话与安全」调整，服务重启后会话仍保留

### 3. 分类筛选

首页左侧固定导航里是分类清单，点任意分类只看该类文章，数量显示在分类名后面（如「容器 11」）。分类由站长在后台「内容 → 分类管理」里增删改，首页与文章编辑页自动同步。

### 4. 切换主题（访客）

左侧导航底部「主题」下拉，6 套：深色 / 浅色 / 暖白 / 护眼米色 / 纯黑 / 深海青。选择只存在你自己的浏览器（`localStorage["myblog_theme"]`），不影响别人，也不会改站点的默认主题；清缓存或换设备会回到站点默认。

## 二、写文章

后台「文章管理」→「写新文章」。

文章多了以后，列表默认每页 20 篇；顶部搜索框会同时匹配**标题、摘要、正文、标签、分类、作者**，输入关键词直接搜索，点「清空」回全量列表。搜索词和页码保存在地址栏（`/admin?tab=posts&q=关键词&pg=2`），收藏或刷新都不会丢；编辑只会在自己可见的文章范围内搜索。

| 字段 | 说明 |
|---|---|
| 标题 | 必填，列表与详情页都用它 |
| 分类 | 下拉选择，默认「系统」 |
| 摘要 | 列表里的一句话简介 |
| 标签 | 英文逗号分隔，如 `K8s,排障,containerd` |
| 发布日期 | 可填任意日期，格式 `2024-08-15` 或 `2024-08-15 10:20:00`；留空＝当前时间 |
| 正文 | 轻量 Markdown，见下方语法 |
| 发布 | 不勾选＝草稿，前台不可见 |

日期决定排序：首页和分类页按发布日期从新到旧排，详情页顶部显示该日期。批量导入的文章会尽量沿用原站发文时间，想调整就在编辑页改「发布日期」。

### 投稿审核（如果站长开了）

编辑保存后文章状态是黄色「待审核」，前台看不到；管理员在列表点「通过」才发布，点「退回」变回草稿让你继续改。管理员自己写/改的文章不受限制；导入的文章同样受审核约束。

### 谁能改哪篇

编辑只能看到并管理**自己署名**的文章；管理员可以把某篇文章转交给你（改「文章作者」后，之后就只有你和管理员能编辑）。

**共享编辑权限**：一篇文章可以额外授权给别的账号一起维护。打开文章编辑页，下方「共享编辑权限」区块里选一个账号点「添加授权」即可，撤销就在同一张表里点「撤销」。

| 身份 | 能做什么 |
| --- | --- |
| 作者本人 / 管理员 | 改正文、下载项、日期；**授权/撤销**别人编辑；删除文章 |
| 被授权的人 | 在自己的后台列表看到这篇（作者名后有黄色「共享」标记），能改正文和下载项；不能改作者、不能删除、不能把权限再转给别人 |

只有作者本人和管理员能改这份授权名单，被授权者看不到该区块。删除文章会连带删掉它的共享授权记录；删除账号会连带清掉该账号的授权关系（他名下的文章仍然保留）。

### 正文支持 Markdown

```
# 一级标题      ## 二级标题      ### 三级标题
- 无序列表
> 引用
`行内代码`      **加粗**
```代码块```
| 表头 | 表头 |
| 内容 | 内容 |
```

编辑已有文章：列表点「编辑」；删除：点「删除」，会连带删除该文章的下载项，删除前有确认框。

## 三、下载资源（网盘链接）

每篇文章底部可挂**任意多个**下载项，每个都能单独开关。

1. 写文章时在「下载项（可选）」里填第一行，点「+ 再加一个下载项」可继续加；一次保存会把填了名称的行按顺序全部追加
2. 已有文章也能补挂：在编辑页上方同样的多行表单里填好再保存，会追加到原有下载项后面
3. 资源名称留空的行自动跳过，不会写入；一次最多 20 行
4. 想单独改提取码、排序、停用，文章列表里点「下载(n)」进入资源页：填名称、网盘类型（百度网盘 / 阿里云盘 / 夸克 / OneDrive…）、下载链接、提取码、备注（版本、大小、解压密码）、排序
5. 勾选「启用（前台显示这个下载项）」再保存 —— 不勾就是停用；列表里每项后面也有「停用 / 启用」一键切换，不用删
6. 前台只展示启用的项，按「排序」从小到大；全停用时前台显示「该文章的下载资源暂未开放」

同一篇里想换顺序，把「排序」改小就靠前（都填 0 时按添加先后）。前台卡片会显示资源数量、网盘来源、提取码和备注。

## 四、导入外部文章

后台「文章管理」右侧「导入外部文章」（`/admin/import`）：

1. 每行填一个文章 URL，一次最多 20 条
2. 选归入分类，勾「直接发布」或存草稿
3. 提交后返回逐条结果：成功 / 跳过（同名已存在）/ 失败（原因）

**注意**：只导入你有权使用的内容。导入的文章不再添加任何「转载 / 外部导入」标签，只在正文末尾附原文出处链接。

## 五、互动与展示

### 1. 页脚联系方式

站长填的邮箱 / QQ / 微信会显示在每页底部，只显示填过的项；邮箱可以点击直接发信。

### 2. 右上角「友链」

页面右上角有「友链」按钮，点开是友站卡片（来自后台「运营 → 友情链接」），点任意一条在新标签页打开；想交换友链，走「友链申请」页。

### 3. 留言板与友链申请

- 留言板：`/guestbook`，昵称必填、联系方式选填、内容 3–500 字；留言公开显示，联系方式只有站长能看到；同一 IP 60 秒内限一次
- 友链申请：`/apply-link`，填写网站名称、网址、Logo（选填）、简介和联系方式；提交后进入后台审核，通过后自动加入右上角「友链」
- 两个入口也显示在首页搜索框下方的卡片和左侧导航里；站长可在后台关闭入口

### 4. 反馈建议

左侧导航「反馈建议」进入 `/feedback` 填写表单：

- 类型：功能建议 / 问题反馈 / 内容纠错 / 其他
- 内容：3–500 字
- 联系方式：选填，只有站长能看到，不会公开展示
- 提交时会自动带上你所在页面的地址，方便定位问题
- 同一个 IP 30 秒内只能提交一次
- 暂时不支持上传截图，可以把图片链接写进内容里

## 六、列表、分页与日期

- 分页：列表下方分页条，`/?page=2` 翻页，`/?cat=AI&page=3` 分类内翻页；页码越界会自动落到最后一页
- 版式：宽屏双列卡片（第一张是最新文章的整行长卡），窗口窄于 980px 自动变单列、左侧导航收成顶部横条
- 日期：老文章发布日期做过一次均匀铺开，看起来分散，但年内先后顺序不变；新文章按你填的「发布日期」走

## 七、常见问题（访客 / 编辑）

**文章为什么是「待审核」？** 站长开了投稿审核，等管理员在后台点「通过」。

**看不到自己的文章？** 检查「发布」是否勾上；草稿和待审核在前台都不可见。

**登录一会儿就退出？** 站长可能把「会话最长有效期」或「无操作自动退出」调短了，重新登录即可；具体时长在后台「站点设置 → 会话与安全」查看。

**样式/颜色不对？** 换个主题或 Ctrl+F5 强刷；主题存在本地，清缓存会回到站点默认。

**想投稿但没有账号？** 用右侧反馈或页脚邮箱联系站长开账号。

**导入失败？** 常见三种：目标站禁爬（403）、正文是 JS 渲染抓不到、同名文章已存在（跳过）。先用浏览器打开该 URL 确认正文能直接看到。

## 八、数据与备份（简介）

文章、下载项、账号、配置都存在服务器上的一个 SQLite 文件 `data/blog.db`。备份、迁移、恢复由站长在后台「备份与迁移」完成，具体步骤见《部署与运维手册》。

访问记录也在同一个库里（只记 IP、路径、来源页、UA、时间，不记表单内容）；站长可在后台看到访问量、来源，并配置黑白名单与限流。如果某天你打开站点看到「403 访问受限」，通常是出口 IP 被限流或拉黑，联系站长说明即可。
"""

DEPLOY_MD = """# 部署与运维手册

> 本手册含默认管理员账号、权限配置与服务器命令，**只对管理员开放**：登录后访问 `/admin/manual`。
> 访客和编辑请看《使用手册》`/manual`。

## 一、部署

### 1. 目录结构

```
/opt/myblog/
├── app.py                 # 主程序：HTTP 服务 + 页面 + 接口
├── install.sh             # 一键部署/迁移：自动装 Python、注册 systemd、防火墙、健康检查
├── deploy.sh              # 兼容入口，调用 install.sh
├── VERSION
├── requirements.txt       # 无第三方依赖
├── static/style.css       # 布局与组件（颜色全部走 CSS 变量）
├── static/themes.css      # 6 套主题色板
├── data/blog.db           # SQLite：文章 / 下载项 / 用户 / 配置 / 友链 / 反馈
├── logs/app.log           # 运行日志（自动轮转）
├── logs/stderr.log        # 进程级异常输出
├── tools/import_tool.py   # 命令行批量导入
├── tools/pack_site.sh     # 整站打包
├── tools/dates_backfill.json
├── backup/                # 迁移包 / 导入前数据库快照
├── MANUAL.md              # 使用手册（/manual 同源）
├── DEPLOY.md              # 本手册（/admin/manual 同源）
├── README_RESTORE.md      # 还原说明
├── README.md
└── deploy.sh

### 2. 依赖与运行方式

- 只需要 `python3`（CentOS 7 自带 3.6.8 足够），**没有任何第三方库**
- root 直接监听 80，未用 Nginx；环境变量 `MYBLOG_HOST`（默认 `0.0.0.0`）、`MYBLOG_PORT`（默认 `80`）
- 前台/后台/手册共用同一套代码；登录会话写 `sessions` 表，默认单进程多线程运行，可在后台切换为多进程 + 多线程（2–8 个 worker）

### 3. systemd 单元

`/etc/systemd/system/myblog.service`：

```ini
[Unit]
Description=myblog (python stdlib)
After=network.target

[Service]
Type=simple
WorkingDirectory=/opt/myblog
ExecStart=/bin/sh -c "exec /usr/bin/python3 /opt/myblog/app.py >> /opt/myblog/logs/stderr.log 2>&1"
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable --now myblog
systemctl status myblog
```

`bash /opt/myblog/deploy.sh` 已把这些步骤串好（装单元 + 启动 + 自检）。

### 4. 首次安装与升级

```bash
tar xzPf myblog.tar.gz -C /opt              # 覆盖代码
python3 -m py_compile /opt/myblog/app.py    # 语法自检，失败就别重启
systemctl restart myblog
```

- 升级不会动 `data/` 与 `logs/`，文章、账号、配置都保留
- 首次启动自动建表并跑一次性迁移，标记在 `settings`：`seed_v`、`dates_backfilled`、`dates_spread`、`friends_seeded`、`import_tags_clean`
- 迁移都是「跑一次就置标记」，别随手清标记（清了会重置对应数据，例如日期会被重新铺开）

### 5. 端口与防火墙

```bash
firewall-cmd --permanent --add-service=http && firewall-cmd --reload   # firewalld 已启用时
iptables -I INPUT -p tcp --dport 80 -j ACCEPT                          # 只在用 iptables 时
ss -lntp | grep :80
```

云主机还要在控制台安全组放行 80，否则本地 `curl` 通、公网打不开。

### 6. 域名 + HTTPS（可选）

把端口改成 8080（`MYBLOG_PORT=8080` 或改 `app.py` 的 `PORT`），前面用 Nginx 反代：

```nginx
server {
    listen 80;
    server_name example.com;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
    }
}
```

证书用 `certbot --nginx` 即可。站点本身不绑定域名，换 IP、换域名都不改代码。

## 二、默认管理员与账号体系

### 1. 默认账号

| 项 | 值 |
|---|---|
| 用户名 | `admin` |
| 初始密码 | `Admin@12345` |
| 姓名 | 站长 |
| 角色 | `admin`（最高权限） |

**第一次登录后立刻改**：后台「账号安全」→ 当前密码 + 新密码（≥8 位）+ 确认，修改成功后该账号其它会话立即失效。
这个初始密码只应存在于你和本手册里，不要贴到公开页面、群聊、工单或截图。

### 2. 密码存储

`sha256("myblog$" + 明文)` 写入 `users.password`，库里没有明文；用户表在 `data/blog.db`，随整站备份一起迁移。

### 3. 角色与权限边界

| 角色 | 能做什么 | 不能做什么 |
|---|---|---|
| `admin` | 全部文章增删改、用户管理、站点设置、日志、反馈、友链、整站备份 | —— |
| `editor` | 新增 / 修改 / 删除**自己署名**的文章及其下载项、导入文章 | 看不到别人的文章列表；进不了设置 / 日志 / 备份 / 用户 / 友链 / 反馈 |

后端用 `require_login()` 与 `require_admin()` 两级校验，配合 `can_manage_post()` 对文章、下载项、删除逐接口判权；越权请求写 `WARNING` 日志并跳回后台。

### 4. 忘记密码 / 管理员被锁定怎么办

优先用服务器侧 CLI（不在网页暴露管理员紧急重置入口）：

```bash
# 重置或创建管理员：密码、admin 角色、启用状态、失败计数与锁定时长一次恢复
python3 /opt/myblog/app.py reset-admin --username admin --password '新密码'

# 只解除登录失败锁定，不改密码和启用状态
python3 /opt/myblog/app.py unlock-admin --username admin
```

CLI 直接写数据库，不需要重启服务；密码至少 8 位。

方式二（还有别的管理员账号，且网页能登录）：让对方在 `/admin/users` 的「编辑用户」面板给你重置密码 / 解锁 / 恢复启用。

### 5. 登录失败自动锁定

- 默认：同一账号连续登录失败 5 次，临时锁定 30 分钟
- 管理员可在 `/admin/users` →「登录保护」修改次数（1–20）和时长（1–1440 分钟）
- 登录成功会清零失败计数和锁定时间；锁定只拦登录，不会踢掉已登录会话；「停用」才会立刻踢会话
- 管理员账号被锁死、网页进不去时，用 `unlock-admin` 或 `reset-admin` 恢复

### 6. 安全建议

- 改掉默认密码，别用 `admin/admin`
- 别把 `/manual` 当成隐私页：它是公开的，管理员内容都在本手册（需要登录）
- 编辑账号按需开，离职或不用了就禁用（禁用会立刻踢掉该账号的会话）
- 想更严：可以在 Nginx 层只允许特定 IP 访问 `/admin`

## 三、用户与权限（`/admin/users`）

入口：后台「用户与权限」→「管理用户」，仅管理员可进。

1. 顶部「编辑用户」先下拉选择指定用户，再统一改姓名、密码（留空不动）、角色、启用/停用、投稿审核；锁定中的账号可勾选「清除登录失败锁定」
2. 「新增用户」填用户名（登录用，英文/数字）、姓名（会显示成文章作者）、初始密码（≥8 位）、角色、初始状态、是否需审核
3. 点「创建用户」，把用户名/密码给对方
4. 列表只保留状态展示和「编辑 / 启用 / 停用 / 解锁 / 删除」快捷操作，改密码和角色不再挤在每一行
5. 「登录保护」配置连续失败次数与锁定时长（默认 5 次 / 30 分钟）

规则：

- 删除用户**不删文章**（作者署名保留）
- 停用会立刻让该账号已登录的会话失效；临时锁定只拦登录
- 不能停用 / 删除当前登录的自己，也不能把自己降级成编辑
- 老库升级：启动时给 `posts` 补 `author_id/author`，历史文章归到 `admin`，并用原 `settings.admin_pass` 哈希创建 `admin` 账号，原密码继续有效

### 文章级共享授权与批量授权

- 单篇：文章编辑页底部「共享编辑权限」，作者本人或管理员可授权别人一起编辑 / 撤销；被授权者能改正文与下载项，不能改作者、不能删除、不能再授权，保存署名仍归原作者
- 指定文章批量授权：文章列表勾选任意多篇，在批量工具栏选择「授权给」目标账号，点「批量授权」；只增加编辑权，署名不变
- 整账号批量：`/admin/grant`（仅管理员），把某人的全部文章「共享授权」给另一人，或勾「同时转移署名」直接改归属
- 表 `post_perms`；删文章清该文章授权，删账号清其 `user_id` / `granted_by` 记录，文章保留

## 四、投稿审核（草稿 → 管理员放行）

默认「编辑保存即发布」。开启后编辑保存的文章先变「待审核」，管理员处理后才上前台。

后台「站点设置」→ 投稿审核，三选一（存 `settings.review_mode`）：

| 模式 | 效果 |
|---|---|
| `off` 关闭（默认） | 编辑保存即发布 |
| `all` 全部审核 | 所有 `editor` 投稿都要审 |
| `specific` 仅指定人员 | 只有被勾了「需审核」的人要审 |

指定人员：`/admin/users` 每行有「设为需审核 / 设为免审核」按钮（字段 `users.need_review`），新增用户时也能勾。

流程：

1. 编辑保存（或导入）→ 列表显示黄色「待审核」，前台不可见
2. 文章列表该行点「通过」→ 立即发布；点「退回」→ 变回草稿
3. 管理员自己的文章不受审核限制
4. 顶部会提示「有 N 篇待审核文章」

## 五、站点设置总览

`/admin` →「站点设置」（`POST /admin/settings`）。所有字段都会即时生效，保存后写日志。

| 字段 | 后台位置 | 作用 |
|---|---|---|
| `site_title` / `site_sub` | 站点设置 | 站名与副标题（左侧导航、页脚、`<title>`） |
| `site_about` | 站点设置 | 首页「站长自述」；空行分段，留空隐藏，默认一段站点定位说明 |
| `site_logo` | 站点设置 | 站点 Logo；可上传 PNG/JPG/GIF/WebP（≤2MB）或填外链 / `/static/` 路径，用于前台左上角、后台左上角与浏览器图标；留空用站名首字色块 |
| `contact_email / qq / wechat / other` | 站点设置 | 页脚联系方式，空的不显示，邮箱渲染成 `mailto:` |
| `friend_links` | 站点设置 | 右上角「友链」下拉里**补充**的纯文字友链（每行 `名称 | 链接`），可留空 |
| `page_size` | 分页与版式 | 每页文章数 8/10/12/15/20/30，默认 12 |
| `list_cols` | 分页与版式 | 列表版式 2 列 / 1 列，默认 2 |
| `default_theme` | 网站默认主题 | 访客首次打开的配色，`dark/light/sepia/night/ocean` |
| `feedback_on` | 反馈入口 | 是否显示右侧悬浮反馈页签，`1/0` |
| `guestbook_on` | 互动入口 | 首页、左侧导航是否显示留言板入口，`1/0` |
| `link_apply_on` | 互动入口 | 首页、左侧导航是否显示友链申请入口，`1/0` |
| `session_ttl` | 会话与安全 | 登录会话最长有效期，分钟，默认 720（12 小时） |
| `session_idle` | 会话与安全 | 无操作自动退出分钟数，默认 0（只按最长有效期） |
| `review_mode` | 投稿审核 | `off/all/specific` |

友链的**主配置**在独立页面 `/admin/friends`（见下一节）。

## 六、友链管理（`/admin/friends`）

入口：「站点设置」标题右侧「友链管理」按钮。

| 字段 | 说明 |
|---|---|
| 网站名称 | 必填，显示在 Logo 右侧 |
| 网址 | `https://…` 或裸域名 `example.com`（自动补 `http://`）；`javascript:` 等协议拒绝 |
| Logo 图片地址 | 可直接在下方选择图片上传（PNG/JPG/GIF/WebP，≤2MB），也可填图片外链 `https://…/logo.png` 或本站 `/static/xxx.png`；留空或加载失败自动退化成「首字母色块」 |
| 备注 | 名称下小字，留空显示域名 |
| 排序 | 小者靠前 |
| 在前台显示 | 取消勾选即从右上角「友链」下拉消失，配置保留 |

- 数据表 `friends(id,name,url,logo,note,sort,enabled)`
- 右上角「友链」下拉与「友链申请」通过后的链接都来自同一批数据
- 自己传 Logo：在「友情链接」表单里直接选择图片上传，自动保存到 `/static/uploads/`，不需要登录服务器；也可继续填外链或 `/static/` 路径
- 新增与更新写 `INFO` 日志，删除写 `WARNING`

## 七、反馈与互动管理

### 反馈建议（`/admin/feedback`）

- 访客从右侧悬浮页签或 `/feedback` 提交，字段：类型（suggest/bug/content/other）、内容（3–500 字）、联系方式（选填）
- 系统自动记录来源页面、时间、IP、UA；同 IP 30 秒限流
- 列表可按「全部 / 待处理」筛选，每条可「标记已处理 / 未处理」、删除
- 后台首页显示「待处理 N 条」
- 数据表 `feedback(id,kind,content,contact,page,ip,ua,created_at,handled)`
- 关闭入口只隐藏前台表单，已收数据保留

### 留言板（`/admin/guestbook`）

- 前台 `/guestbook` 提交，昵称必填、联系方式选填、内容 3–500 字，同 IP 60 秒限流
- 默认公开展示；后台可按「全部 / 已隐藏」筛选，支持显示 / 隐藏 / 删除，最近 200 条
- 数据表 `guestbook(id,name,contact,content,ip,ua,created_at,visible)`

### 友链申请（`/admin/link-apps`）

- 前台 `/apply-link` 提交网站名称、网址、Logo、简介、联系方式；网址只收 http/https 或裸域名
- 状态分「待审核 / 已通过 / 已拒绝」；点「通过」自动加入右上角「友链」，重复网址只恢复显示、不重复插入
- 数据表 `link_apps(id,name,url,logo,note,contact,ip,ua,created_at,status)`

## 八、日志管理

后台「日志管理」面板可配置（settings 键）：

| 配置 | 键 | 默认 |
|---|---|---|
| 日志级别 | `log_level` | `INFO`（DEBUG/INFO/WARNING/ERROR） |
| 空间上限 | `log_max_mb` | 200 MB（整个 logs 目录） |
| 单文件轮转阈值 | `log_rotate_mb` | 10 MB（`app.log.1 ~ .9`） |
| 历史保留天数 | `log_keep_days` | 30 天 |
| 自动清理间隔 | `log_clean_interval` | 60 分钟 |

清理规则：先按天数删旧文件 → 再按总占用从旧到新删 → 仍超限则当前 `app.log` 只留最近一半。也可点「立即清理一次」。

`logs/stderr.log` 是进程级异常（含 systemd 重定向输出），排查启动失败先看它。

## 九、备份与迁移

### 1. 后台入口

| 操作 | 地址 | 产物 |
|---|---|---|
| 整站一键迁移包 | `GET /admin/backup` | `myblog-migrate-YYYYMMDD-HHMM.tar.gz` |
| 导出全部文章 | `GET /admin/export/posts` | `myblog-posts-YYYYMMDD-HHMM.json` |
| 导入文章 | `POST /admin/import-posts` | 合并 / 覆盖 / 追加 |

整站包内含 `app.py`、`static/`、`tools/`、`install.sh`、`deploy.sh`、`README*.md`、`VERSION`、`requirements.txt`、`data/blog.db`、`backup-manifest.json`、`迁移说明.txt`。数据库用「`BEGIN IMMEDIATE` 拿写锁 → 复制文件 → `ROLLBACK`」做一致性快照，**不停服务**。

### 2. 命令行打包

```bash
bash /opt/myblog/tools/pack_site.sh
ls -lh /opt/myblog/backup/
```

### 3. 迁移到新服务器

```bash
tar xzPf myblog-migrate-20261127-1130.tar.gz -C /opt
bash /opt/myblog/install.sh
```

`install.sh` 自动检测并联网安装缺失的 Python3 / curl / tar / 防火墙，注册 systemd、放行端口、健康检查；容器环境可用 `MYBLOG_NO_SERVICE=1 MYBLOG_PORT=8080`。支持 `MYBLOG_DIR`、`MYBLOG_PORT`、`MYBLOG_SITE_TITLE` 覆盖。

文章、账号、配置、友链、反馈全在数据库里，随包带走；站点不依赖域名，管理员密码沿用原库。

### 4. 只恢复数据库

```bash
systemctl stop myblog
cp /opt/myblog/data/blog.db /opt/myblog/data/blog.db.bak
tar xzOf myblog-migrate-20261127-1130.tar.gz myblog/data/blog.db > /opt/myblog/data/blog.db
systemctl start myblog
```

### 5. 只搬文章

后台「导出全部文章 JSON」→ 新站「导入文章」，支持合并（跳过同篇）、覆盖同篇、追加；导入前自动快照到 `backup/blog-before-import-时间.db`，失败回滚。

## 十、日常维护与排障

```bash
systemctl status myblog
systemctl restart myblog            # 重启服务；数据库里的登录会话按有效期保留
tail -f /opt/myblog/logs/app.log
du -sh /opt/myblog/data /opt/myblog/logs
ss -lntp | grep :80
systemctl list-units --failed
```

排查顺序：

1. `systemctl is-active myblog` —— 进程在不在
2. `tail -20 logs/stderr.log` —— 启动时崩没崩（语法错误、端口占用）
3. `ss -lntp | grep :80` —— 端口是否被别的程序占了
4. `grep -a ERROR logs/app.log | tail -5` —— 业务异常（注意 `-a`，日志里有控制字符时 grep 会当二进制）
5. 公网打不开但本机 `curl` 通 —— 安全组 / 防火墙

## 十一、数据库表结构

| 表 | 内容 |
|---|---|
| `posts` | 文章：标题、摘要、分类、正文、标签、`published`、`pending_review`、`created_at`、`author_id`、`author` |
| `links` | 下载项：`post_id`、名称、网盘、链接、提取码、备注、`sort`、`enabled` |
| `users` | 账号：用户名、密码哈希、姓名、`role`、`enabled`、`need_review`、`created_at`、`last_login` |
| `settings` | 键值配置（站点、日志、主题、分页、审核、反馈开关、一次性迁移标记） |
| `friends` | 友链：`name`、`url`、`logo`、`note`、`sort`、`enabled` |
| `feedback` | 反馈：`kind`、`content`、`contact`、`page`、`ip`、`ua`、`created_at`、`handled` |
| `post_perms` | 文章共享编辑授权：`post_id`、`user_id`、`granted_by`、`created_at` |
| `access_log` | 访问日志：`ip`、`method`、`path`、`status`、`referer`、`ua`、`note`、`created_at` |
| `ip_rules` | 黑白名单：`ip`、`mode`（black/white）、`note`、`enabled`、`expires_at`、`created_at` |
| `guestbook` | 留言：`name`、`contact`、`content`、`ip`、`ua`、`created_at`、`visible` |
| `link_apps` | 友链申请：`name`、`url`、`logo`、`note`、`contact`、`ip`、`ua`、`created_at`、`status` |
| `sessions` | 登录会话：`sid`、`uid`、`username`、`role`、`created_at`、`last_at`、`ip`、`ua` |

一次性迁移标记（都在 `settings`）：`seed_v`（示例文章版本）、`dates_backfilled`（原站日期补录）、`dates_spread`（日期打散）、`friends_seeded`（默认友链示例）、`import_tags_clean`（清除历史导入标签）。

## 十二、访问统计与安全策略（`/admin/access`）

后台首页「访问统计与安全策略」→「打开访问统计」，仅管理员。

记录：每个页面/接口一条 `access_log`（IP、方法、路径、状态、Referer、UA、标记、时间），不记 `/static/`。页面给出累计/独立 IP/今日/拦截数、按天趋势、Top IP（可一键拉黑/加白）、Top 路径、Top Referer、Top UA。访问日志默认「聚合视图」：同 IP + 同路径（去掉 `?` 查询串）+ 同状态合并，显示次数、首次/最近访问和活跃天数；需要逐条取证时切「原始明细」。两视图都支持按 IP 或路径筛选，列表每页 20 条（聚合视图为 20 组），可翻页。

黑白名单 `ip_rules` 写法：`1.2.3.4`、`1.2.3.*`、`1.2.3.`、`1.2.3.0/24`、IPv6 CIDR、`*`。优先级 **白名单 > 黑名单 > 安全策略**：

- 黑名单：403，独立拦截页，日志记「黑名单拦截」
- 白名单：免疫黑名单与限流/路径拦截，只记访问
- `127.0.0.1` / `::1` 永远放行（记「本机」），便于服务器 curl 自测

安全策略：

| 项 | 默认 | 行为 |
|---|---|---|
| 可疑路径 | 开 | `/.env`、`/.git`、`/wp-admin`、`/phpmyadmin`、`../` 等 → 403 并临时封禁 60 分钟 |
| 限流 | 120 次/分钟/IP | 超限 → 403，按 `sec_ban_min`（默认 10 分钟）写临时黑名单 |

配置键：`access_on`、`sec_on`、`sec_block_paths`、`sec_rate`、`sec_ban_min`、`access_keep_days`、`access_max_rows`、`trust_proxy`。`trust_proxy` 默认关，只有前面挂 Nginx 才开（否则可伪造 XFF 绕过限流）。保留默认 30 天 / 5 万行，启动时与每 500 次访问自动裁剪，也可手动清理/清空。

注意：别把自己常用出口 IP 拉黑，否则后台也进不去；锁死了在服务器上 `sqlite3 data/blog.db "DELETE FROM ip_rules WHERE ip='x.x.x.x';"` 即可。

## 十三、会话、多进程与资源监控

### 1. 会话过期（`/admin?tab=settings`）

- 「站点设置 → 会话与安全」可配置：
  - **会话最长有效期**：10–10080 分钟，默认 720（12 小时）
  - **无操作自动退出**：0–1440 分钟，默认 0（只按最长有效期）
- 会话写入 `sessions` 表，登录 Cookie 带 `Max-Age`；多进程模式下所有 worker 共享同一份会话，不会出现「换个 worker 就掉登录」
- 有效期每次请求按当前设置现场判断，站长改短后旧会话立即失效；修改密码、停用/删除用户会清掉该账号全部会话
- 重启服务不会清空数据库会话，只有过期、改密或账号被停用才需要重新登录

### 2. 多进程模式（`/admin?tab=system`）

- 「运行模式与并发」可选：
  - **单进程多线程**：默认，兼容性最好
  - **多进程 + 多线程**：启动 2–8 个独立 worker，每个 worker 继续用线程处理请求
- 多进程使用 Linux `SO_REUSEPORT`，多个 worker 绑定同一端口，由内核分流；主进程只负责拉起/回收 worker，worker 崩溃会自动补一个
- 日志清理单独跑一个子进程，避免主进程带线程 fork
- 保存后写入 `settings` 的 `server_mode` / `server_workers`，必须点「重启服务」才切换；可用环境变量 `MYBLOG_MODE=thread|process`、`MYBLOG_WORKERS=2..8` 强制覆盖
- 多进程只在 Linux 生效；Windows / 缺少 `SO_REUSEPORT` 时自动回退单进程多线程

### 3. 资源监控（`/admin?tab=system`）

- 整机 CPU 使用率（`/proc/stat` 两次采样）
- 1 / 5 / 15 分钟负载（`/proc/loadavg`）
- 内存总量、已用、可用、占用比例（`/proc/meminfo`）
- 整机进程数、博客主进程 + worker + 清理进程数量与 RSS（`/proc/<pid>/status`）
- 数据是页面刷新时的快照，不常驻采样、不写数据库

## 十四、已知坑（踩过并修好的）

- **中文跳转**：`redirect()` 的 `Location` 头带中文会 `UnicodeEncodeError`，统一用 `quote()` 编码
- **CentOS 7 的 sqlite 老**：不支持 `INSERT ... ON CONFLICT`，配置一律「先 SELECT 再 UPDATE/INSERT」
- **python3.6 没有 `Connection.backup()`**：一致性快照改成「拿写锁 + 复制文件」
- **多进程下不能把会话只放内存**：已改成 `sessions` 表 + 每进程缓存；限流计数仍按 worker 各自维护，极端并发下同一 IP 的实际额度会按 worker 数放宽
- **设置保存只生效一半**：曾因 `/admin/settings` 处理器漏接 `require_admin()` 返回值却用了未定义变量，触发 `UnboundLocalError`；已修。若再出现「保存后部分不生效」，先看日志末尾有没有这条异常
- **日期全堆同一天**：导入文章默认用导入时间，靠 `dates_backfilled` + `dates_spread` 两次一次性迁移修正；想让某篇回真实日期，改编辑页「发布日期」即可（不需要动标记）
"""


def db_snapshot(dst):
    """在线一致性快照：拿写锁后复制文件，兼容没有 Connection.backup() 的老 sqlite"""
    src = sqlite3.connect(DB_PATH, timeout=15)
    try:
        src.execute("BEGIN IMMEDIATE")
        shutil.copyfile(DB_PATH, dst)
    finally:
        try:
            src.execute("ROLLBACK")
        except Exception:
            pass
        src.close()


def backup_counts():
    """备份面板用：文章 / 下载项 / 数据库体积"""
    out = {"posts": 0, "links": 0, "db_mb": "0.0"}
    try:
        c = conn()
        out["posts"] = c.execute("SELECT COUNT(*) AS n FROM posts").fetchone()["n"]
        out["links"] = c.execute("SELECT COUNT(*) AS n FROM links").fetchone()["n"]
        c.close()
    except Exception:
        pass
    try:
        out["db_mb"] = "%.1f" % (os.path.getsize(DB_PATH) / 1024.0 / 1024.0)
    except Exception:
        pass
    return out


def export_posts_data():
    """导出全部文章、下载项、分类；用于跨站迁移或定期归档"""
    c = conn()
    st = {r["key"]: r["value"] for r in c.execute("SELECT key,value FROM settings")}
    users = {int(r["id"]): {"username": r["username"], "realname": r["realname"] or r["username"]}
             for r in c.execute("SELECT id,username,realname FROM users")}
    cats = [dict(r) for r in c.execute(
        "SELECT name,desc,sort,enabled FROM cats ORDER BY sort,id")]
    links = {}
    for r in c.execute("SELECT post_id,name,provider,url,code,note,sort,enabled"
                       " FROM links ORDER BY post_id,sort,id"):
        links.setdefault(int(r["post_id"]), []).append({
            "name": r["name"], "provider": r["provider"] or "", "url": r["url"] or "",
            "code": r["code"] or "", "note": r["note"] or "",
            "sort": int(r["sort"] or 0), "enabled": int(r["enabled"] or 0),
        })
    posts = []
    for r in c.execute(
            "SELECT id,title,summary,category,content,tags,published,pending_review,"
            "created_at,updated_at,author,author_id FROM posts ORDER BY created_at,id"):
        p = dict(r)
        uid = int(p.get("author_id") or 0)
        u = users.get(uid) or {}
        p["author_username"] = u.get("username") or ""
        p["author"] = p.get("author") or u.get("realname") or "admin"
        p["links"] = links.get(int(p["id"]), [])
        p["content_sha256"] = hashlib.sha256((p.get("content") or "").encode("utf-8")).hexdigest()
        posts.append(p)
    c.close()
    return {
        "format": "myblog-posts",
        "version": 1,
        "app_version": APP_VERSION,
        "exported_at": time.strftime("%Y-%m-%d %H:%M:%S"),
        "site": {"title": st.get("site_title", ""), "subtitle": st.get("site_sub", "")},
        "counts": {"posts": len(posts), "links": sum(len(p["links"]) for p in posts),
                   "categories": len(cats)},
        "categories": cats,
        "posts": posts,
    }


def _import_find_post(c, title, created_at):
    if created_at:
        return c.execute("SELECT id FROM posts WHERE title=? AND created_at=?"
                         " ORDER BY id LIMIT 1", (title, created_at)).fetchone()
    return c.execute("SELECT id FROM posts WHERE title=? ORDER BY id LIMIT 1",
                     (title,)).fetchone()


def _import_links(c, pid, links):
    n = 0
    for item in links or []:
        if not isinstance(item, dict):
            continue
        name = (item.get("name") or "").strip()
        url = (item.get("url") or "").strip()
        if not name and not url:
            continue
        try:
            sort = int(item.get("sort") or 0)
        except (TypeError, ValueError):
            sort = 0
        c.execute("INSERT INTO links (post_id,name,provider,url,code,note,sort,enabled)"
                  " VALUES (?,?,?,?,?,?,?,?)",
                  (pid, name or "下载", (item.get("provider") or "").strip(), url,
                   (item.get("code") or "").strip(), (item.get("note") or "").strip(),
                   sort, 1 if item.get("enabled", 1) else 0))
        n += 1
    return n


def import_posts_data(payload, mode="merge", fallback_uid=1):
    """导入文章备份。mode: merge=跳过同篇 / overwrite=覆盖同标题同日期的文章 / append=全部新增"""
    if not isinstance(payload, dict) or payload.get("format") != "myblog-posts":
        raise ValueError("不是本站的文章备份文件（缺少 format=myblog-posts）")
    posts = payload.get("posts")
    if not isinstance(posts, list):
        raise ValueError("备份文件缺少 posts 数组")
    if len(posts) > 5000:
        raise ValueError("单次最多导入 5000 篇，当前 %d 篇" % len(posts))
    mode = mode if mode in ("merge", "overwrite", "append") else "merge"
    backup_file = pre_import_snapshot()
    c = conn()
    stats = {"posts": 0, "updated": 0, "skipped": 0, "links": 0, "categories": 0,
             "mode": mode, "errors": [], "backup": os.path.basename(backup_file)}
    try:
        c.execute("BEGIN IMMEDIATE")
        have_cats = {r["name"] for r in c.execute("SELECT name FROM cats")}
        for item in payload.get("categories") or []:
            if not isinstance(item, dict):
                continue
            name = (item.get("name") or "").strip()
            if not name or name in have_cats:
                continue
            try:
                sort = int(item.get("sort") or 0)
            except (TypeError, ValueError):
                sort = 0
            c.execute("INSERT OR IGNORE INTO cats (name,desc,sort,enabled) VALUES (?,?,?,?)",
                      (name, (item.get("desc") or "").strip(), sort,
                       1 if item.get("enabled", 1) else 0))
            have_cats.add(name)
            stats["categories"] += 1

        users = {}
        displays = {}
        for r in c.execute("SELECT id,username,realname FROM users"):
            users[r["username"]] = int(r["id"])
            displays[int(r["id"])] = r["realname"] or r["username"]
        by_display = {v: k for k, v in displays.items()}
        fallback_uid = int(fallback_uid or 0) or users.get("admin") or 1

        seen = set()
        for idx, raw in enumerate(posts, 1):
            if not isinstance(raw, dict):
                stats["errors"].append("第 %d 条不是对象，已跳过" % idx)
                continue
            title = (raw.get("title") or "").strip()
            if not title:
                stats["errors"].append("第 %d 条没有标题，已跳过" % idx)
                continue
            created_at = (raw.get("created_at") or "").strip() or now_str()
            content = raw.get("content") or ""
            category = (raw.get("category") or DEFAULT_CAT).strip()
            if category not in have_cats:
                category = DEFAULT_CAT
            uname = (raw.get("author_username") or "").strip()
            author_id = users.get(uname) or by_display.get((raw.get("author") or "").strip()) or fallback_uid
            author = displays.get(author_id) or (raw.get("author") or "admin")
            tags = raw.get("tags") or ""
            if isinstance(tags, list):
                tags = ",".join([str(t).strip() for t in tags if str(t).strip()])
            tags = str(tags).strip()
            summary = raw.get("summary") or ""
            summary = str(summary)
            published = 1 if raw.get("published", 1) else 0
            pending = 1 if raw.get("pending_review") else 0
            links = raw.get("links") or []
            if not isinstance(links, list):
                links = []
            key = (title, created_at, hashlib.sha256(content.encode("utf-8")).hexdigest())
            if mode != "append" and key in seen:
                stats["skipped"] += 1
                continue
            seen.add(key)

            existing = _import_find_post(c, title, created_at) if mode != "append" else None
            if existing and mode == "merge":
                stats["skipped"] += 1
                continue
            if existing and mode == "overwrite":
                pid = int(existing["id"])
                c.execute("UPDATE posts SET summary=?,category=?,content=?,tags=?,published=?,"
                          "pending_review=?,author_id=?,author=?,updated_at=? WHERE id=?",
                          (summary, category, content, tags, published, pending,
                           author_id, author, now_str(), pid))
                c.execute("DELETE FROM links WHERE post_id=?", (pid,))
                stats["links"] += _import_links(c, pid, links)
                stats["updated"] += 1
                continue

            cur = c.execute(
                "INSERT INTO posts (title,summary,category,content,tags,published,pending_review,"
                "author_id,author,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
                (title, summary, category, content, tags, published, pending,
                 author_id, author, created_at, now_str()))
            pid = int(cur.lastrowid)
            stats["links"] += _import_links(c, pid, links)
            stats["posts"] += 1

        c.commit()
    except Exception:
        try:
            c.execute("ROLLBACK")
        except Exception:
            pass
        raise
    finally:
        c.close()
    return stats


def pre_import_snapshot():
    """导入前把数据库另存一份，最多保留最近 5 份"""
    os.makedirs(BACKUP_DIR, exist_ok=True)
    dst = os.path.join(BACKUP_DIR, "blog-before-import-%s.db" % time.strftime("%Y%m%d-%H%M%S"))
    db_snapshot(dst)
    try:
        files = sorted([os.path.join(BACKUP_DIR, f) for f in os.listdir(BACKUP_DIR)
                        if f.startswith("blog-before-import-") and f.endswith(".db")],
                       key=os.path.getmtime, reverse=True)
        for f in files[5:]:
            os.remove(f)
    except Exception:
        pass
    return dst


def _tar_add_tree(tar, root, arcroot):
    for walk_root, dirs, files in os.walk(root):
        for f in sorted(files):
            fp = os.path.join(walk_root, f)
            if f.endswith(".pyc") or not os.path.isfile(fp):
                continue
            rel = os.path.relpath(fp, root)
            tar.add(fp, arcname="%s/%s" % (arcroot, rel))


def build_backup():
    """打包整站（程序 + 静态 + 工具 + 数据库快照 + 一键安装脚本）"""
    tmpdir = tempfile.mkdtemp(prefix="myblogbak_")
    tmpdb = os.path.join(tmpdir, "blog.db")
    try:
        db_snapshot(tmpdb)
        buf = io.BytesIO()
        with tarfile.open(fileobj=buf, mode="w:gz") as tar:
            for name in ("app.py", "install.sh", "deploy.sh", "README.md", "MANUAL.md",
                         "DEPLOY.md", "README_RESTORE.md", "VERSION", "requirements.txt"):
                fp = os.path.join(BASE_DIR, name)
                if os.path.isfile(fp):
                    tar.add(fp, arcname="myblog/" + name)
            for d in ("static", "tools"):
                dp = os.path.join(BASE_DIR, d)
                if os.path.isdir(dp):
                    _tar_add_tree(tar, dp, "myblog/" + d)
            tar.add(tmpdb, arcname="myblog/data/blog.db")

            with open(tmpdb, "rb") as f:
                dbhash = hashlib.sha256(f.read()).hexdigest()
            counts = backup_counts()
            manifest = {
                "format": "myblog-site",
                "version": 1,
                "app_version": APP_VERSION,
                "created_at": time.strftime("%Y-%m-%d %H:%M:%S"),
                "host": os.uname()[1] if hasattr(os, "uname") else "unknown",
                "counts": counts,
                "database_sha256": dbhash,
            }
            note = (
                "整站迁移包 —— 一键还原\n"
                "=======================\n"
                "备份时间：%s\n"
                "来源主机：%s（%s）\n"
                "文章 %s 篇｜下载项 %s 条｜数据库 %s MB\n\n"
                "还原到新服务器（root 执行）：\n"
                "  1) tar xzPf 本包 -C /opt\n"
                "  2) bash /opt/myblog/install.sh\n"
                "  3) 浏览器打开 http://服务器IP/ ，后台 /admin\n\n"
                "install.sh 会自动检测并联网安装缺失的 Python3 / curl / 防火墙环境，\n"
                "注册 systemd 服务、放行端口、健康检查后输出访问地址。\n"
                "数据库为在线快照，文章、下载项、分类、配置与管理员密码原样保留。\n\n"
                "自定义安装目录/端口：\n"
                "  MYBLOG_DIR=/opt/myblog MYBLOG_PORT=80 bash /opt/myblog/install.sh\n"
            ) % (time.strftime("%Y-%m-%d %H:%M"),
                 os.uname()[1] if hasattr(os, "uname") else "unknown", BASE_DIR,
                 counts["posts"], counts["links"], counts["db_mb"])
            info = tarfile.TarInfo("myblog/迁移说明.txt")
            data = note.encode("utf-8")
            info.size = len(data)
            info.mtime = int(time.time())
            tar.addfile(info, io.BytesIO(data))
            mdata = json.dumps(manifest, ensure_ascii=False, indent=2).encode("utf-8")
            minfo = tarfile.TarInfo("myblog/backup-manifest.json")
            minfo.size = len(mdata)
            minfo.mtime = int(time.time())
            tar.addfile(minfo, io.BytesIO(mdata))
        return buf.getvalue(), "myblog-migrate-%s.tar.gz" % time.strftime("%Y%m%d-%H%M")
    finally:
        shutil.rmtree(tmpdir, ignore_errors=True)


def self_count_posts():
    try:
        c = conn()
        n = c.execute("SELECT COUNT(*) AS n FROM posts").fetchone()["n"]
        c.close()
        return str(n) + " 篇"
    except Exception:
        return "未知"


# ---------------------------------------------------------------- 访问策略与访问统计

BAD_PATH_RE = re.compile(
    r"(?:\.\./|/\.env|/\.git|/\.svn|/\.aws|/wp-admin|/wp-login|/wp-content|/xmlrpc\.php|"
    r"/phpmyadmin|/pma/|/admin\.php|/setup\.php|/vendor/|/actuator|/boaform|/HNAP1|"
    r"/solr/|/console/|/cgi-bin/|/manager/html|/jmx-console|/druid/|/struts/)", re.I)

RATE_HITS = {}                 # ip -> [时间戳...]
RATE_LOCK = threading.Lock()
_ACCESS_HITS = [0]
IP_RULE_CACHE = {"t": 0.0, "rows": []}


def ip_in(pattern, ip):
    """支持单 IP、1.2.3.*、1.2.3.（前缀）、CIDR（1.2.3.0/24）、* / all"""
    pattern = (pattern or "").strip()
    if not pattern:
        return False
    if pattern in ("*", "all", "0.0.0.0/0"):
        return True
    if "/" in pattern:
        try:
            return ipaddress.ip_address(ip) in ipaddress.ip_network(pattern, strict=False)
        except Exception:
            return False
    if pattern.endswith("*"):
        return ip.startswith(pattern[:-1])
    if pattern.endswith("."):
        return ip.startswith(pattern)
    return pattern == ip


def rule_active(r):
    exp = (r.get("expires_at") or "").strip()
    return (not exp) or exp > now_str()


def ip_rules_cached(force=False):
    t = time.time()
    if not force and t - IP_RULE_CACHE["t"] < 15:
        return IP_RULE_CACHE["rows"]
    try:
        c = conn()
        rows = [dict(r) for r in c.execute("SELECT * FROM ip_rules WHERE enabled=1")]
        c.close()
    except Exception:
        rows = IP_RULE_CACHE["rows"]
    IP_RULE_CACHE["t"] = t
    IP_RULE_CACHE["rows"] = rows
    return rows


def add_ip_rule(ip, mode, note="", expires_at=""):
    c = conn()
    c.execute("INSERT INTO ip_rules (ip,mode,note,enabled,expires_at,created_at)"
              " VALUES (?,?,?,1,?,?)", (ip, mode, note, expires_at, now_str()))
    c.commit()
    c.close()
    ip_rules_cached(True)


def add_temp_ban(ip, minutes, note):
    exp = time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(time.time() + max(1, minutes) * 60))
    c = conn()
    dup = c.execute("SELECT 1 FROM ip_rules WHERE ip=? AND mode='black' AND expires_at=?",
                    (ip, exp)).fetchone()
    if not dup:
        c.execute("INSERT INTO ip_rules (ip,mode,note,enabled,expires_at,created_at)"
                  " VALUES (?,?,?,1,?,?)", (ip, "black", note, exp, now_str()))
        c.commit()
    c.close()
    ip_rules_cached(True)


def rate_hit(ip, limit):
    """60 秒滑动窗口；超过 limit 返回 True"""
    now = time.time()
    with RATE_LOCK:
        arr = [t for t in RATE_HITS.get(ip, []) if now - t < 60]
        arr.append(now)
        RATE_HITS[ip] = arr
        if len(RATE_HITS) > 3000:
            for k in [k for k, v in RATE_HITS.items() if not v or now - v[-1] > 300]:
                RATE_HITS.pop(k, None)
        return len(arr) > limit


def prune_access_log():
    """按保留天数与行数上限裁剪访问日志，返回删除行数"""
    st = get_settings()
    try:
        days = max(1, int(st.get("access_keep_days") or 30))
        rows = max(1000, int(st.get("access_max_rows") or 50000))
    except (TypeError, ValueError):
        days, rows = 30, 50000
    cut = time.strftime("%Y-%m-%d %H:%M:%S",
                        time.localtime(time.time() - days * 86400))
    c = conn()
    deleted = c.execute("DELETE FROM access_log WHERE created_at < ?", (cut,)).rowcount
    extra = c.execute("SELECT COUNT(*) AS n FROM access_log").fetchone()["n"] - rows
    if extra > 0:
        ids = [r["id"] for r in c.execute(
            "SELECT id FROM access_log ORDER BY id LIMIT ?", (extra,))]
        if ids:
            c.execute("DELETE FROM access_log WHERE id IN (%s)" % ",".join("?" * len(ids)),
                      ids)
            deleted += len(ids)
    c.commit()
    c.close()
    return deleted


def access_counts():
    c = conn()
    today = time.strftime("%Y-%m-%d")
    total = c.execute("SELECT COUNT(*) AS n FROM access_log").fetchone()["n"]
    uniq = c.execute("SELECT COUNT(DISTINCT ip) AS n FROM access_log").fetchone()["n"]
    tday = c.execute("SELECT COUNT(*) AS n FROM access_log WHERE created_at>=?",
                     (today,)).fetchone()["n"]
    blocked = c.execute("SELECT COUNT(*) AS n FROM access_log WHERE status=403").fetchone()["n"]
    white = c.execute("SELECT COUNT(*) AS n FROM access_log WHERE note='白名单'").fetchone()["n"]
    c.close()
    return {"total": total, "uniq": uniq, "today": tday, "blocked": blocked, "white": white}


def access_series(days):
    c = conn()
    cut = time.strftime("%Y-%m-%d", time.localtime(time.time() - (days - 1) * 86400))
    rows = {r["d"]: r["n"] for r in c.execute(
        "SELECT substr(created_at,1,10) AS d, COUNT(*) AS n FROM access_log"
        " WHERE created_at>=? GROUP BY d", (cut,))}
    c.close()
    out = []
    for i in range(days - 1, -1, -1):
        d = time.strftime("%Y-%m-%d", time.localtime(time.time() - i * 86400))
        out.append((d, rows.get(d, 0)))
    return out


# ---------------------------------------------------------------- 请求处理

class Handler(BaseHTTPRequestHandler):
    server_version = "myblog/1.0"
    protocol_version = "HTTP/1.1"

    # ---------- 工具
    def send_html(self, body, code=200, extra_headers=None):
        data = body.encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        if extra_headers:
            for k, v in extra_headers:
                self.send_header(k, v)
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def redirect(self, to, extra_headers=None):
        # Location 头只能是 latin-1，中文提示要先做百分号编码
        try:
            to.encode("latin-1")
        except UnicodeEncodeError:
            to = quote(to, safe="/:?=&%#+,;!~*'()@$[]")
        self.send_response(302)
        self.send_header("Location", to)
        self.send_header("Content-Length", "0")
        if extra_headers:
            for k, v in extra_headers:
                self.send_header(k, v)
        self.end_headers()

    def send_bytes(self, data, filename, ctype="application/gzip"):
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Disposition", 'attachment; filename="%s"' % filename)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def body_params(self):
        length = int(self.headers.get("Content-Length") or 0)
        if length > MAX_IMPORT_BYTES:
            raise ValueError("上传内容超过 %d MB" % (MAX_IMPORT_BYTES // 1024 // 1024))
        raw = self.rfile.read(length) if length else b""
        # boundary 大小写敏感，不能把整个 Content-Type 转小写后再取
        ctype = (self.headers.get("Content-Type") or "")
        self._files = {}
        if "multipart/form-data" in ctype.lower():
            m = re.search(r"boundary=(?:\"([^\"]+)\"|([^;]+))", ctype, re.I)
            if not m:
                raise ValueError("multipart 缺少 boundary")
            boundary = (m.group(1) or m.group(2) or "").strip()
            self._raw_body = ""
            return self._parse_multipart(raw, boundary)
        raw = raw.decode("utf-8", "replace")
        self._raw_body = raw
        return {k: v[0] for k, v in parse_qs(raw, keep_blank_values=True).items()}

    def _parse_multipart(self, raw, boundary):
        """标准库实现的 multipart 解析：普通字段 -> dict，文件 -> self._files"""
        fields = {}
        marker = b"--" + boundary.encode("latin-1")
        for part in raw.split(marker):
            # 只去掉边界后固定的起始换行，不能用 strip 把空字段的正文一起吃掉
            if part.startswith(b"\r\n"):
                part = part[2:]
            elif part.startswith(b"\n"):
                part = part[1:]
            if not part or part == b"--" or b"\r\n\r\n" not in part:
                continue
            head, body = part.split(b"\r\n\r\n", 1)
            if body.endswith(b"\r\n"):
                body = body[:-2]
            headers = {}
            for line in head.split(b"\r\n"):
                if b":" in line:
                    k, v = line.split(b":", 1)
                    headers[k.strip().lower().decode("latin-1")] = v.strip().decode("latin-1")
            disp = headers.get("content-disposition", "")
            name_m = re.search(r'name="([^"]*)"', disp)
            if not name_m:
                continue
            name = name_m.group(1)
            file_m = re.search(r'filename="([^"]*)"', disp)
            if file_m:
                self._files[name] = (file_m.group(1), body)
            else:
                fields[name] = body.decode("utf-8", "replace")
        return fields

    def body_multi(self, key):
        """同名表单字段的全部值（下载项这类可重复行用）"""
        raw = getattr(self, "_raw_body", "")
        return parse_qs(raw, keep_blank_values=True).get(key, [])

    def cookie(self):
        return self.cookie_value("sid")

    def cookie_value(self, name):
        raw = self.headers.get("Cookie") or ""
        for part in raw.split(";"):
            if "=" in part:
                k, v = part.strip().split("=", 1)
                if k == name:
                    return v
        return None

    def current_session(self):
        """返回当前登录会话字典：{"uid","username","role"}。

        会话同时写入 sessions 表和本进程缓存；多进程模式下每个 worker
        都能按同一 sid 读到同一会话。有效期每次按当前设置现场计算，
        管理员改短后旧会话也会立即失效。"""
        sid = self.cookie()
        if not sid:
            return None
        try:
            s = session_db_get(sid)
        except Exception:
            log_exc("读取会话")
            s = SESSIONS.get(sid)
        if not s:
            SESSIONS.pop(sid, None)
            return None
        now = time.time()
        ttl, idle = session_policy()
        created = float(s.get("created_at") or 0)
        last = float(s.get("last_at") or created or now)
        if created <= 0 or now - created > ttl or (idle and now - last > idle):
            SESSIONS.pop(sid, None)
            try:
                session_db_drop(sid)
            except Exception:
                log_exc("删除过期会话")
            return None
        # 每 60 秒落一次活跃时间，避免每个请求都写库
        if now - last >= 60:
            s["last_at"] = now
            try:
                session_db_touch(sid, now)
            except Exception:
                log_exc("更新会话时间")
        SESSIONS[sid] = s
        return s

    def is_admin_session(self):
        """前台页脚只在已登录管理员访问时显示管理入口"""
        s = self.current_session()
        return bool(s and s.get("role") == "admin")

    def require_login(self):
        s = self.current_session()
        if not s:
            self.redirect("/admin/login")
            return None
        return s

    def require_admin(self):
        s = self.current_session()
        if not s:
            self.redirect("/admin/login")
            return None
        if s.get("role") != "admin":
            log("WARNING", "越权访问 %s：用户 %s 非管理员" % (self.path, s.get("username")))
            self.redirect("/admin?msg=" + quote("该功能仅管理员可用"))
            return None
        return s

    def _post_author(self, pid):
        """取文章 id 与作者 id；pid 非法或文章不存在时返回 None"""
        try:
            pid = int(pid)
        except (TypeError, ValueError):
            return None
        c = conn()
        r = c.execute("SELECT id,author_id FROM posts WHERE id=?", (pid,)).fetchone()
        c.close()
        return r

    def can_manage_post(self, s, pid):
        """admin 管全部；作者本人；或被这篇文章「授权编辑」的人"""
        if s.get("role") == "admin":
            return True
        r = self._post_author(pid)
        if not r:
            return False
        uid = int(s.get("uid") or 0)
        if int(r["author_id"] or 0) == uid:
            return True
        c = conn()
        ok = c.execute("SELECT 1 FROM post_perms WHERE post_id=? AND user_id=?",
                       (int(r["id"]), uid)).fetchone()
        if not ok:
            g = user_group_info(uid)
            if g:
                ok = c.execute(
                    "SELECT 1 FROM users WHERE id=? AND group_id=? AND group_id<>0",
                    (int(r["author_id"] or 0), int(g["id"]))).fetchone()
        c.close()
        return bool(ok)

    def can_own_post(self, s, pid):
        """作者本人或 admin：能授权他人、能删除。
        仅被授权者只能改内容/下载项，不能改授权名单，也不能删文章。"""
        if s.get("role") == "admin":
            return True
        r = self._post_author(pid)
        return bool(r) and int(r["author_id"] or 0) == int(s.get("uid") or 0)

    def post_grants(self, pid):
        c = conn()
        rows = c.execute(
            "SELECT g.*, u.username, u.realname, gu.username AS by_name FROM post_perms g"
            " LEFT JOIN users u ON u.id=g.user_id"
            " LEFT JOIN users gu ON gu.id=g.granted_by"
            " WHERE g.post_id=? ORDER BY g.id", (int(pid),)).fetchall()
        c.close()
        return rows

    def author_name(self, aid):
        u = get_user(aid)
        if not u:
            return "admin"
        return u["realname"] or u["username"]

    def needs_review(self, s):
        """当前登录用户发文章是否需要管理员审核"""
        if not s:
            return False
        if s.get("role") == "admin":
            return False
        mode = get_settings().get("review_mode") or "off"
        if mode == "all":
            return True
        if mode == "specific":
            u = get_user(s["uid"])
            return bool(u and int(u["need_review"] or 0))
        return False

    def save_user(self, s, p):
        """用户管理：新增 / 改密 / 改角色 / 启停 / 删除（仅管理员）"""
        act = p.get("act") or "add"
        c = conn()
        try:
            if act == "add":
                name = (p.get("username") or "").strip()
                pw = p.get("password") or ""
                role = p.get("role") if p.get("role") in ROLE_NAMES else "editor"
                real = (p.get("realname") or "").strip()
                needrev = 1 if str(p.get("need_review") or "0") in ("1", "on", "true") else 0
                newen = 0 if str(p.get("enabled") or "1") in ("0", "false") else 1
                try:
                    gid = int(p.get("group_id") or 0)
                except (TypeError, ValueError):
                    gid = 0
                if gid and not c.execute("SELECT 1 FROM user_groups WHERE id=?", (gid,)).fetchone():
                    gid = 0
                if not name or not pw:
                    return self.redirect("/admin/users?msg=" + quote("用户名和密码都要填"))
                if len(pw) < 8:
                    return self.redirect("/admin/users?msg=" + quote("密码至少 8 位"))
                if c.execute("SELECT 1 FROM users WHERE username=?", (name,)).fetchone():
                    return self.redirect("/admin/users?msg=" + quote("用户名已存在"))
                c.execute(
                    "INSERT INTO users (username,password,realname,role,enabled,need_review,group_id,created_at)"
                    " VALUES (?,?,?,?,?,?,?,?)",
                    (name, hash_pw(pw), real, role, newen, needrev, gid, now_str()),
                )
                c.commit()
                log("INFO", "管理员 %s 新增用户 %s（%s，%s）" % (
                    s["username"], name, role, "启用" if newen else "停用"))
                return self.redirect("/admin/users?msg=" + quote("用户 %s 已创建" % name))

            uid = int(p.get("uid") or 0)
            u = c.execute("SELECT * FROM users WHERE id=?", (uid,)).fetchone()
            if not u:
                return self.redirect("/admin/users?msg=" + quote("用户不存在"))

            if act == "update":
                role = p.get("role") if p.get("role") in ROLE_NAMES else (u["role"] or "editor")
                newen = 0 if str(p.get("enabled") or "1") in ("0", "false") else 1
                needrev = 1 if str(p.get("need_review") or "0") in ("1", "on", "true") else 0
                real = (p.get("realname") or "").strip()
                try:
                    gid = int(p.get("group_id") or 0)
                except (TypeError, ValueError):
                    gid = 0
                if gid and not c.execute("SELECT 1 FROM user_groups WHERE id=?", (gid,)).fetchone():
                    gid = 0
                if uid == int(s["uid"]):
                    if role != "admin":
                        return self.redirect("/admin/users?uid=%d&msg=%s" % (
                            uid, quote("不能把自己降级为编辑")))
                    if not newen:
                        return self.redirect("/admin/users?uid=%d&msg=%s" % (
                            uid, quote("不能停用当前登录的自己")))
                pw = p.get("password") or ""
                if pw and len(pw) < 8:
                    return self.redirect("/admin/users?uid=%d&msg=%s" % (
                        uid, quote("新密码至少 8 位")))
                sets = ["realname=?", "role=?", "enabled=?", "need_review=?", "group_id=?"]
                vals = [real, role, newen, needrev, gid]
                if pw:
                    sets.append("password=?")
                    vals.append(hash_pw(pw))
                unlock = str(p.get("unlock") or "0") in ("1", "on", "true")
                if unlock:
                    sets += ["failed_count=?", "locked_until=?"]
                    vals += [0, 0]
                vals.append(uid)
                c.execute("UPDATE users SET " + ", ".join(sets) + " WHERE id=?", vals)
                c.commit()
                if not newen and int(u["enabled"] or 0):
                    session_db_drop_user(uid)
                log("WARNING", "管理员 %s 调整用户 %s：角色 %s，状态 %s，审核 %s%s%s" % (
                    s["username"], u["username"], role,
                    "启用" if newen else "停用", "需要" if needrev else "免",
                    "，重置密码" if pw else "",
                    "，解除登录锁定" if unlock else ""))
                return self.redirect("/admin/users?uid=%d&msg=%s" % (
                    uid, quote("已更新用户 %s" % u["username"])))

            if act == "unlock":
                c.execute("UPDATE users SET failed_count=0, locked_until=0 WHERE id=?", (uid,))
                c.commit()
                log("WARNING", "管理员 %s 解除了用户 %s 的登录锁定" % (s["username"], u["username"]))
                return self.redirect("/admin/users?uid=%d&msg=%s" % (
                    uid, quote("已解除 %s 的登录锁定" % u["username"])))

            if act == "pass":
                pw = p.get("password") or ""
                if len(pw) < 8:
                    return self.redirect("/admin/users?msg=" + quote("新密码至少 8 位"))
                c.execute("UPDATE users SET password=? WHERE id=?", (hash_pw(pw), uid))
                c.commit()
                log("WARNING", "管理员 %s 重置了用户 %s 的密码" % (s["username"], u["username"]))
                return self.redirect("/admin/users?msg=" + quote("已重置 %s 的密码" % u["username"]))

            if act == "role":
                role = p.get("role") if p.get("role") in ROLE_NAMES else "editor"
                if uid == int(s["uid"]) and role != "admin":
                    return self.redirect("/admin/users?msg=" + quote("不能把自己降级为编辑"))
                c.execute("UPDATE users SET role=? WHERE id=?", (role, uid))
                c.commit()
                log("WARNING", "管理员 %s 把 %s 角色改为 %s" % (s["username"], u["username"], role))
                return self.redirect("/admin/users?msg=" + quote("已更新 %s 的角色" % u["username"]))

            if act == "toggle":
                if uid == int(s["uid"]):
                    return self.redirect("/admin/users?msg=" + quote("不能禁用当前登录的自己"))
                newv = 0 if int(u["enabled"] or 0) else 1
                if newv:
                    c.execute("UPDATE users SET enabled=1, failed_count=0, locked_until=0 WHERE id=?", (uid,))
                else:
                    c.execute("UPDATE users SET enabled=0 WHERE id=?", (uid,))
                c.commit()
                # 禁用一个账号时，把它已登录的会话一并踢掉
                if not newv:
                    session_db_drop_user(uid)
                log("WARNING", "管理员 %s %s 用户 %s" % (
                    s["username"], "启用" if newv else "禁用", u["username"]))
                return self.redirect("/admin/users?msg=" + quote(
                    "已%s %s" % ("启用" if newv else "禁用", u["username"])))

            if act == "review":
                newv = 0 if int(u["need_review"] or 0) else 1
                c.execute("UPDATE users SET need_review=? WHERE id=?", (newv, uid))
                c.commit()
                log("INFO", "管理员 %s 把用户 %s 的投稿审核设为 %s" % (
                    s["username"], u["username"], "需要" if newv else "免审核"))
                return self.redirect("/admin/users?msg=" + quote(
                    "已把 %s 设为%s" % (u["username"], "需要审核" if newv else "免审核")))

            if act == "delete":
                if uid == int(s["uid"]):
                    return self.redirect("/admin/users?msg=" + quote("不能删除当前登录的自己"))
                n = c.execute("SELECT COUNT(*) AS n FROM posts WHERE author_id=?", (uid,)).fetchone()["n"]
                c.execute("DELETE FROM post_perms WHERE user_id=?", (uid,))
                c.execute("DELETE FROM post_perms WHERE granted_by=?", (uid,))
                c.execute("DELETE FROM users WHERE id=?", (uid,))
                c.commit()
                session_db_drop_user(uid)
                log("WARNING", "管理员 %s 删除用户 %s（其名下 %d 篇文章保留，作者显示为原名）"
                    % (s["username"], u["username"], n))
                return self.redirect("/admin/users?msg=" + quote(
                    "已删除用户 %s，其 %d 篇文章保留" % (u["username"], n)))
        finally:
            c.close()

    def log_message(self, fmt, *args):
        log("INFO", "%s - %s" % (self.address_string(), fmt % args))

    # ---------- 访问策略
    def send_response(self, code, message=None):
        self._status_code = code
        return BaseHTTPRequestHandler.send_response(self, code, message)

    def client_ip(self, st=None):
        ip = (self.client_address[0] if self.client_address else "") or ""
        try:
            st = st or get_settings()
            if st.get("trust_proxy") == "1":
                xff = (self.headers.get("X-Forwarded-For") or "").split(",")[0].strip()
                if xff:
                    return xff
        except Exception:
            pass
        return ip

    def _acc_begin(self, ip, note):
        try:
            c = conn()
            cur = c.execute(
                "INSERT INTO access_log (ip,method,path,status,referer,ua,note,created_at)"
                " VALUES (?,?,?,0,?,?,?,?)",
                (ip, self.command, self.path[:300],
                 (self.headers.get("Referer") or "")[:300],
                 (self.headers.get("User-Agent") or "")[:200], note, now_str()))
            self._acc_id = cur.lastrowid
            c.commit()
            c.close()
            _ACCESS_HITS[0] += 1
            if _ACCESS_HITS[0] % 500 == 0:
                prune_access_log()
        except Exception:
            self._acc_id = 0

    def _acc_blocked(self, ip, note):
        self._acc_id = 0
        try:
            c = conn()
            c.execute(
                "INSERT INTO access_log (ip,method,path,status,referer,ua,note,created_at)"
                " VALUES (?,?,?,403,?,?,?,?)",
                (ip, self.command, self.path[:300],
                 (self.headers.get("Referer") or "")[:300],
                 (self.headers.get("User-Agent") or "")[:200], note, now_str()))
            c.commit()
            c.close()
        except Exception:
            pass

    def _acc_finish(self):
        sid = getattr(self, "_acc_id", 0)
        if not sid:
            return
        try:
            c = conn()
            c.execute("UPDATE access_log SET status=? WHERE id=?",
                      (int(getattr(self, "_status_code", 200) or 200), sid))
            c.commit()
            c.close()
        except Exception:
            pass

    def forbidden(self, msg):
        body = ('<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">'
                '<meta name="viewport" content="width=device-width, initial-scale=1">'
                '<title>403 访问受限</title></head>'
                '<body style="font-family:-apple-system,Segoe UI,system-ui,sans-serif;'
                'padding:48px 24px;max-width:640px;margin:0 auto;line-height:1.9">'
                '<h2 style="margin:0 0 12px">403 访问受限</h2><p>%s</p>'
                '<p style="color:#888;font-size:13px">如果是误判，请联系站长说明情况'
                '（页脚有邮箱 / QQ / 微信等联系方式）。</p></body></html>') % esc(msg)
        self.send_html(body, 403)

    def access_gate(self):
        """访问关口：开关 → 本机/白名单放行 → 黑名单拦截 → 限流与可疑路径。
        返回 True 才继续处理请求。"""
        try:
            u = urlparse(self.path)
            path = u.path
            if path.startswith("/static/"):
                return True
            st = get_settings()
            if st.get("access_on", "1") != "1":
                return True
            ip = self.client_ip(st)
            if ip in ("127.0.0.1", "::1", "localhost"):
                self._acc_begin(ip, "本机")
                return True
            rules = [r for r in ip_rules_cached() if rule_active(r)]
            white = any(r["mode"] == "white" and ip_in(r["ip"], ip) for r in rules)
            black = any(r["mode"] == "black" and ip_in(r["ip"], ip) for r in rules)
            if white:
                # 白名单：完全免疫黑名单与安全策略，只记录访问
                self._acc_begin(ip, "白名单")
                return True
            if black:
                self._acc_blocked(ip, "黑名单拦截")
                self.forbidden("这个 IP 已被站长列入黑名单，无法访问本站。")
                return False
            if st.get("sec_on", "1") == "1":
                if st.get("sec_block_paths", "1") == "1" and BAD_PATH_RE.search(path):
                    add_temp_ban(ip, 60, "扫描可疑路径自动封禁")
                    log("WARNING", "IP %s 扫描可疑路径 %s，自动封禁 60 分钟" % (ip, path[:80]))
                    self._acc_blocked(ip, "可疑路径拦截")
                    self.forbidden("检测到疑似扫描行为，已被拦截并临时封禁。")
                    return False
                try:
                    lim = int(st.get("sec_rate") or 120)
                except (TypeError, ValueError):
                    lim = 120
                if lim > 0 and rate_hit(ip, lim):
                    try:
                        ban = int(st.get("sec_ban_min") or 10)
                    except (TypeError, ValueError):
                        ban = 10
                    add_temp_ban(ip, ban, "限流自动封禁")
                    log("WARNING", "IP %s 触发限流（>%d 次/分钟），自动封禁 %d 分钟"
                        % (ip, lim, ban))
                    self._acc_blocked(ip, "限流拦截")
                    self.forbidden("请求过于频繁，已被限流拦截，请稍后再试。")
                    return False
            self._acc_begin(ip, "")
            return True
        except Exception:
            log_exc("access_gate")
            return True

    # ---------- 路由
    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        if not self.access_gate():
            return
        try:
            self._get()
        except Exception:
            log_exc("GET " + str(self.path))
            try:
                self.send_html(layout("500", "<h2>500</h2><p>服务器内部错误，详见后台日志</p>"), 500)
            except Exception:
                pass
        finally:
            self._acc_finish()

    def do_POST(self):
        if not self.access_gate():
            return
        try:
            self._post()
        except Exception:
            log_exc("POST " + str(self.path))
            try:
                self.redirect("/admin?msg=操作失败，请查看日志")
            except Exception:
                pass
        finally:
            self._acc_finish()

    def _get(self):
        u = urlparse(self.path)
        path, q = u.path, {k: v[0] for k, v in parse_qs(u.query).items()}
        FRONT_LANG.lang = "en" if (self.cookie_value("myblog_lang") or "") == "en" else "zh"
        FRONT_LANG.path = self.path

        if path in ("/lang/zh", "/lang/en"):
            lang = path.rsplit("/", 1)[-1]
            nxt = q.get("next") or "/"
            if (not nxt.startswith("/") or nxt.startswith("//")
                    or "\\" in nxt or any(ord(ch) < 32 for ch in nxt)):
                nxt = "/"
            return self.redirect(nxt, [("Set-Cookie",
                                        "myblog_lang=%s; Path=/; Max-Age=31536000; SameSite=Lax" % lang)])

        if path == "/static/style.css":
            return self.serve_static("style.css")
        if path == "/static/themes.css":
            return self.serve_static("themes.css")
        if path.startswith("/static/uploads/"):
            return self.serve_upload(path[len("/static/uploads/"):])
        if path == "/":
            return self.page_home(q.get("cat"), q.get("page"), q.get("tag"), q.get("q"))
        if path == "/manual":
            return self.page_manual()
        if path == "/feedback":
            return self.page_feedback(q.get("ok"), q.get("err"))
        if path == "/guestbook":
            return self.page_guestbook(q.get("ok"), q.get("err"))
        if path == "/apply-link":
            return self.page_apply_link(q.get("ok"), q.get("err"))
        if path.startswith("/post/"):
            return self.page_post(path.split("/")[-1])
        if path == "/admin/login":
            return self.page_login(q.get("err"), q.get("changed"), q.get("min"))
        if path == "/admin/logout":
            sid = self.cookie()
            if sid:
                SESSIONS.pop(sid, None)
                try:
                    session_db_drop(sid)
                except Exception:
                    log_exc("退出登录删除会话")
            return self.redirect("/admin/login", [("Set-Cookie", "sid=; Path=/; Max-Age=0")])
        if path == "/admin":
            s = self.require_login()
            if not s:
                return
            return self.page_admin(s, q.get("msg"), q.get("tab"), q.get("q"), q.get("pg"), q.get("status"))
        if path == "/admin/manual":
            s = self.require_admin()
            if not s:
                return
            return self.page_deploy_manual(s)
        if path == "/admin/post":
            s = self.require_login()
            if not s:
                return
            return self.page_post_edit(s, q.get("id"), q.get("msg", [""])[0])
        if path == "/admin/links":
            s = self.require_login()
            if not s:
                return
            return self.page_links(s, q.get("id"), q.get("edit"), q.get("msg"))
        if path == "/admin/import":
            s = self.require_login()
            if not s:
                return
            return self.page_import(s)
        if path == "/admin/access":
            s = self.require_admin()
            if not s:
                return
            return self.page_access(s, q.get("msg", ""), q.get("days"),
                                    q.get("ip"), q.get("view") or "agg", q.get("pg"))
        if path == "/admin/grant":
            s = self.require_admin()
            if not s:
                return
            return self.page_grant(s, q.get("msg", [""])[0])
        if path == "/admin/users":
            s = self.require_admin()
            if not s:
                return
            return self.page_users(s, q.get("msg"), q.get("uid"))
        if path == "/admin/groups":
            s = self.require_admin()
            if not s:
                return
            return self.page_groups(s, q.get("msg"))
        if path == "/admin/perms":
            s = self.require_admin()
            if not s:
                return
            return self.page_perms(s, q.get("msg"))
        if path == "/admin/cats":
            s = self.require_admin()
            if not s:
                return
            return self.page_cats(s, q.get("msg"))
        if path == "/admin/friends":
            s = self.require_admin()
            if not s:
                return
            return self.page_friends(s, q.get("msg"), q.get("edit"))
        if path == "/admin/feedback":
            s = self.require_admin()
            if not s:
                return
            return self.page_feedback_admin(s, q.get("msg"), q.get("only"))
        if path == "/admin/guestbook":
            s = self.require_admin()
            if not s:
                return
            return self.page_guestbook_admin(s, q.get("msg"), q.get("only"))
        if path == "/admin/link-apps":
            s = self.require_admin()
            if not s:
                return
            return self.page_link_apps_admin(s, q.get("msg"), q.get("status"))
        if path == "/admin/backup":
            if not self.require_admin():
                return
            data, name = build_backup()
            log("INFO", "下载整站迁移包 %s（%d 字节）" % (name, len(data)))
            return self.send_bytes(data, name)
        if path in ("/admin/export/posts", "/admin/backup/posts"):
            if not self.require_admin():
                return
            data = json.dumps(export_posts_data(), ensure_ascii=False, indent=1).encode("utf-8")
            name = "myblog-posts-%s.json" % time.strftime("%Y%m%d-%H%M")
            log("INFO", "导出文章备份 %s（%d 字节）" % (name, len(data)))
            return self.send_bytes(data, name, "application/json; charset=utf-8")
        if path == "/admin/import-posts":
            if not self.require_admin():
                return
            return self.redirect("/admin?tab=backup")
        return self.send_html(layout("404", "<h2>404</h2><p>页面不存在，<a href='/'>返回首页</a></p>"), 404)

    def _post(self):
        u = urlparse(self.path)
        path = u.path
        FRONT_LANG.lang = "en" if (self.cookie_value("myblog_lang") or "") == "en" else "zh"
        FRONT_LANG.path = self.path
        p = self.body_params()

        if path == "/admin/login":
            uname = (p.get("username") or "").strip() or "admin"
            u = get_user_by_name(uname)
            now = int(time.time())
            if u:
                locked_until = int(u["locked_until"] or 0)
                if locked_until > now:
                    mins = (locked_until - now + 59) // 60
                    log("WARNING", "登录被拒：账号 %s 仍在锁定中，剩余 %d 分钟，来源 %s" % (
                        uname, mins, self.address_string()))
                    return self.redirect("/admin/login?err=3&min=%d" % mins)
            if u and int(u["enabled"] or 0) == 1 and hash_pw(p.get("password", "")) == u["password"]:
                sid = secrets.token_hex(24)
                ttl, idle = session_policy()
                nowf = time.time()
                sess = {"uid": int(u["id"]), "username": u["username"],
                        "role": u["role"] or "editor", "created_at": nowf,
                        "last_at": nowf, "ip": self.address_string(),
                        "ua": (self.headers.get("User-Agent") or "")[:120]}
                session_db_put(sid, sess)
                SESSIONS[sid] = sess
                prune_sessions()
                c = conn()
                c.execute("UPDATE users SET last_login=?, failed_count=0, locked_until=0 WHERE id=?",
                          (now_str(), int(u["id"])))
                c.commit()
                c.close()
                log("INFO", "登录成功：%s（%s），来源 %s，会话有效期 %d 分钟" % (
                    u["username"], ROLE_CN.get(u["role"], u["role"]), self.address_string(),
                    ttl // 60))
                return self.redirect("/admin", [("Set-Cookie",
                                                 "sid=%s; Path=/; HttpOnly; Max-Age=%d" % (sid, ttl))])
            if u and int(u["enabled"] or 0) != 1:
                log("WARNING", "登录被拒：账号 %s 已禁用，来源 %s" % (uname, self.address_string()))
                return self.redirect("/admin/login?err=2")
            if u:
                max_fail, lock_minutes = login_policy()
                fc = int(u["failed_count"] or 0) + 1
                c = conn()
                if fc >= max_fail:
                    until = now + lock_minutes * 60
                    c.execute("UPDATE users SET failed_count=0, locked_until=? WHERE id=?",
                              (until, int(u["id"])))
                    c.commit()
                    c.close()
                    log("WARNING", "账号 %s 连续登录失败 %d 次，已锁定 %d 分钟，来源 %s" % (
                        uname, max_fail, lock_minutes, self.address_string()))
                    return self.redirect("/admin/login?err=3&min=%d" % lock_minutes)
                c.execute("UPDATE users SET failed_count=? WHERE id=?", (fc, int(u["id"])))
                c.commit()
                c.close()
                log("WARNING", "登录失败：%s（第 %d/%d 次），来源 %s" % (
                    uname, fc, max_fail, self.address_string()))
            else:
                log("WARNING", "登录失败：%s，来源 %s" % (uname, self.address_string()))
            return self.redirect("/admin/login?err=1")

        if path == "/admin/system/mode":
            sess = self.require_admin()
            if not sess:
                return
            mode = (p.get("mode") or "").strip().lower()
            if mode not in ("thread", "process"):
                return self.redirect("/admin?tab=system&msg=" + quote("运行模式不合法"))
            try:
                workers = int(p.get("workers") or 4)
            except (TypeError, ValueError):
                workers = 4
            workers = max(2, min(8, workers))
            set_setting("server_mode", mode)
            set_setting("server_workers", str(workers))
            log("INFO", "管理员 %s 设置运行模式：%s，进程数 %d（重启后生效）" % (
                sess.get("username"), mode, workers))
            return self.redirect("/admin?tab=system&msg=" + quote(
                "运行模式已保存，重启服务后生效"))

        if path == "/admin/system/port":
            sess = self.require_admin()
            if not sess:
                return
            raw = (p.get("port") or "").strip()
            if not re.match(r"^\d{1,5}$", raw):
                return self.redirect("/admin?tab=system&msg=" +
                                     quote("端口必须是 1–65535 的整数"))
            new_port = int(raw)
            if new_port < 1 or new_port > 65535:
                return self.redirect("/admin?tab=system&msg=" +
                                     quote("端口必须是 1–65535 的整数"))
            if new_port == PORT:
                return self.redirect("/admin?tab=system&msg=" +
                                     quote("端口未变化，仍是 %d" % PORT))
            if port_in_use(new_port):
                return self.redirect("/admin?tab=system&msg=" +
                                     quote("端口 %d 已被占用，换一个再试" % new_port))
            try:
                save_port_setting(new_port)
            except OSError as e:
                log_exc("保存端口设置")
                return self.redirect("/admin?tab=system&msg=" +
                                     quote("端口保存失败：%s" % e))
            log("INFO", "管理员 %s 把访问端口保存为 %d（待重启生效）" % (
                sess.get("username"), new_port))
            return self.redirect("/admin?tab=system&msg=" +
                                 quote("端口已保存为 %d，点「重启服务」后生效" % new_port))

        if path == "/admin/system/restart":
            sess = self.require_admin()
            if not sess:
                return
            new_port = read_port_setting() or PORT
            request_service_restart()
            host = (self.headers.get("Host") or "").split(":")[0] or "127.0.0.1"
            url = "http://%s%s/admin/login" % (
                host, "" if new_port == 80 else ":%d" % new_port)
            body = ('<section class="panel"><h2>服务正在重启</h2>'
                    '<p class="meta">已发出重启请求，约 6 秒后 systemd 会重启 myblog。'
                    '登录会话按有效期保留，页面可能短暂打不开。</p>'
                    '<p class="meta">重启完成后访问：<a href="%s">%s</a></p>'
                    '<p class="meta">如果浏览器仍停在旧端口，请手动换成上面的地址。</p>'
                    '</section>') % (esc(url), esc(url))
            log("INFO", "管理员 %s 请求重启 myblog，目标端口 %d" % (
                sess.get("username"), new_port))
            return self.send_admin(sess, "服务正在重启", body, active="system",
                                   sub="约 6 秒后由 systemd 接管重启")

        if path == "/admin/system/expand":
            sess = self.require_admin()
            if not sess:
                return
            status, msg = expand_root_disk()
            log("INFO" if status == "ok" else "WARNING",
                "管理员 %s 请求扩容根分区：%s / %s" % (sess.get("username"), status, msg))
            return self.redirect("/admin?tab=system&msg=" + quote(msg))

        if path == "/admin/settings":
            sess = self.require_admin()
            if not sess:
                return
            uploaded_logo = False
            logo_file = self._files.get("site_logo_file")
            if logo_file and (logo_file[1] or b""):
                data = logo_file[1] or b""
                if len(data) > 2 * 1024 * 1024:
                    return self.redirect("/admin?tab=settings&msg=" +
                                         quote("Logo 图片不能超过 2MB"))
                ext = image_ext(data)
                if not ext:
                    return self.redirect("/admin?tab=settings&msg=" +
                                         quote("Logo 只支持 PNG / JPG / GIF / WebP 图片"))
                try:
                    os.makedirs(UPLOAD_DIR, exist_ok=True)
                    outname = "site-logo-%s.%s" % (hashlib.md5(data).hexdigest()[:10], ext)
                    with open(os.path.join(UPLOAD_DIR, outname), "wb") as f:
                        f.write(data)
                    set_setting("site_logo", "/static/uploads/" + outname)
                    uploaded_logo = True
                    log("INFO", "管理员 %s 上传站点 Logo：%s" % (sess.get("username"), outname))
                except Exception:
                    log_exc("保存站点 Logo")
                    return self.redirect("/admin?tab=settings&msg=" +
                                         quote("Logo 保存失败，请查看日志"))
            if p.get("site_title"):
                set_setting("site_title", p["site_title"].strip())
            if "site_sub" in p:
                set_setting("site_sub", p["site_sub"].strip())
            if "site_about" in p:
                set_setting("site_about", p["site_about"].strip()[:800])
            if "site_start" in p:
                sv = p["site_start"].strip()
                if not sv:
                    set_setting("site_start", SITE_START_DEFAULT)
                else:
                    try:
                        sd = datetime.date(*[int(x) for x in sv.split("-")])
                        if sd <= datetime.date.today():
                            set_setting("site_start", sd.isoformat())
                    except Exception:
                        pass
            if "site_logo" in p and not uploaded_logo:
                set_setting("site_logo", norm_logo(p.get("site_logo")))
            for k in CONTACT_KEYS:
                if k in p:
                    set_setting(k, p[k].strip())
            if "friend_links" in p:
                set_setting("friend_links", p["friend_links"].strip())
            if "icp_no" in p or p.get("beian_present") == "1":
                set_setting("icp_no", (p.get("icp_no") or "").strip())
                set_setting("icp_url", norm_url(p.get("icp_url")) or "https://beian.miit.gov.cn/")
                set_setting("police_no", (p.get("police_no") or "").strip())
                set_setting("police_url", norm_url(p.get("police_url")))
            if "review_mode" in p:
                mode = p["review_mode"] if p["review_mode"] in ("off", "all", "specific") else "off"
                set_setting("review_mode", mode)
                log("INFO", "管理员 %s 把投稿审核模式设为 %s" % (sess.get("username"), mode))
            if "default_theme" in p:
                th = p["default_theme"]
                if th not in THEME_CN:
                    th = "dark"
                set_setting("default_theme", th)
                log("INFO", "管理员 %s 把站点默认主题设为 %s" % (sess.get("username"), th))
            if "page_size" in p:
                try:
                    n = int(p["page_size"])
                except (TypeError, ValueError):
                    n = 12
                if n not in PAGE_SIZES:
                    n = 12
                set_setting("page_size", str(n))
                log("INFO", "管理员 %s 把每页文章数设为 %d" % (sess.get("username"), n))
            if "list_cols" in p:
                c2 = "2" if p["list_cols"] == "2" else "1"
                set_setting("list_cols", c2)
                log("INFO", "管理员 %s 把列表版式设为 %s 列" % (sess.get("username"), c2))
            if "feedback_present" in p:
                fv = "1" if p.get("feedback_on") == "1" else "0"
                set_setting("feedback_on", fv)
                log("INFO", "管理员 %s 把反馈入口设为 %s" % (
                    sess.get("username"), "开启" if fv == "1" else "关闭"))
            if "interact_present" in p:
                gv = "1" if p.get("guestbook_on") == "1" else "0"
                lv = "1" if p.get("link_apply_on") == "1" else "0"
                set_setting("guestbook_on", gv)
                set_setting("link_apply_on", lv)
                log("INFO", "管理员 %s 把留言板设为 %s、友链申请设为 %s" % (
                    sess.get("username"), "开启" if gv == "1" else "关闭",
                    "开启" if lv == "1" else "关闭"))
            if "session_present" in p:
                try:
                    ttl_min = int(float(p.get("session_ttl") or 720))
                except (TypeError, ValueError):
                    ttl_min = 720
                try:
                    idle_min = int(float(p.get("session_idle") or 0))
                except (TypeError, ValueError):
                    idle_min = 0
                ttl_min = max(10, min(10080, ttl_min))
                idle_min = max(0, min(1440, idle_min))
                set_setting("session_ttl", str(ttl_min))
                set_setting("session_idle", str(idle_min))
                log("INFO", "管理员 %s 设置会话：最长 %d 分钟，无操作 %d 分钟" % (
                    sess.get("username"), ttl_min, idle_min))
            return self.redirect("/admin?msg=设置已保存")

        if path == "/admin/friend/save":
            sess = self.require_admin()
            if not sess:
                return
            name = (p.get("name") or "").strip()
            url = norm_url(p.get("url"))
            logo = norm_logo(p.get("logo"))
            logo_file = self._files.get("logo_file")
            if logo_file and (logo_file[1] or b""):
                data = logo_file[1] or b""
                if len(data) > 2 * 1024 * 1024:
                    return self.redirect("/admin/friends?msg=" +
                                         quote("友链 Logo 图片不能超过 2MB"))
                ext = image_ext(data)
                if not ext:
                    return self.redirect("/admin/friends?msg=" +
                                         quote("友链 Logo 只支持 PNG / JPG / GIF / WebP 图片"))
                try:
                    os.makedirs(UPLOAD_DIR, exist_ok=True)
                    outname = "friend-logo-%s.%s" % (hashlib.md5(data).hexdigest()[:10], ext)
                    with open(os.path.join(UPLOAD_DIR, outname), "wb") as f:
                        f.write(data)
                    logo = "/static/uploads/" + outname
                    log("INFO", "管理员 %s 上传友链 Logo：%s" % (sess.get("username"), outname))
                except Exception:
                    log_exc("保存友链 Logo")
                    return self.redirect("/admin/friends?msg=" +
                                         quote("友链 Logo 保存失败，请查看日志"))
            if not name:
                return self.redirect("/admin/friends?msg=" + quote("网站名称不能为空"))
            if not url:
                return self.redirect("/admin/friends?msg=" +
                                     quote("网址要 http:// 或 https:// 开头（也可直接填 example.com）"))
            note = (p.get("note") or "").strip()[:40]
            try:
                sort = int(p.get("sort") or 0)
            except (TypeError, ValueError):
                sort = 0
            enabled = 1 if p.get("enabled") else 0
            fid = (p.get("id") or "").strip()
            c = conn()
            if fid:
                c.execute("UPDATE friends SET name=?,url=?,logo=?,note=?,sort=?,enabled=? WHERE id=?",
                          (name, url, logo, note, sort, enabled, int(fid)))
                act = "更新"
            else:
                c.execute("INSERT INTO friends (name,url,logo,note,sort,enabled)"
                          " VALUES (?,?,?,?,?,?)", (name, url, logo, note, sort, enabled))
                act = "新增"
            c.commit()
            c.close()
            log("INFO", "管理员 %s %s友链：%s → %s" % (sess.get("username"), act, name, url))
            return self.redirect("/admin/friends?msg=" + quote("友链已保存"))

        if path == "/admin/friend/toggle":
            sess = self.require_admin()
            if not sess:
                return
            try:
                fid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                fid = 0
            c = conn()
            c.execute("UPDATE friends SET enabled=1-enabled WHERE id=?", (fid,))
            c.commit()
            c.close()
            return self.redirect("/admin/friends?msg=" + quote("显示状态已切换"))

        if path == "/admin/friend/delete":
            sess = self.require_admin()
            if not sess:
                return
            try:
                fid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                fid = 0
            c = conn()
            c.execute("DELETE FROM friends WHERE id=?", (fid,))
            c.commit()
            c.close()
            log("WARNING", "管理员 %s 删除友链 #%d" % (sess.get("username"), fid))
            return self.redirect("/admin/friends?msg=" + quote("友链已删除"))

        if path == "/guestbook":
            st = get_settings()
            if not guestbook_on(st):
                return self.redirect("/")
            name = (p.get("name") or "").strip()[:30] or tr("匿名访客", "Anonymous")
            content = (p.get("content") or "").strip()[:500]
            contact = (p.get("contact") or "").strip()[:80]
            if len(content) < 3:
                return self.redirect("/guestbook?err=" + quote("再多写几句吧（至少 3 个字）"))
            ip = self.address_string()
            now = time.time()
            if now - GB_LAST.get(ip, 0) < 60:
                return self.redirect("/guestbook?err=" + quote("刚发过留言，60 秒后再试一次"))
            if len(GB_LAST) > 5000:
                GB_LAST.clear()
            GB_LAST[ip] = now
            ua = (self.headers.get("User-Agent") or "")[:120]
            c = conn()
            c.execute("INSERT INTO guestbook (name,contact,content,ip,ua,created_at,visible)"
                      " VALUES (?,?,?,?,?,?,1)",
                      (name, contact, content, ip, ua, now_str()))
            c.commit()
            c.close()
            log("INFO", "收到留言来自 %s（%s），%d 字" % (ip, name, len(content)))
            return self.redirect("/guestbook?ok=1")

        if path == "/apply-link":
            st = get_settings()
            if not link_apply_on(st):
                return self.redirect("/")
            name = (p.get("name") or "").strip()[:40]
            url = norm_url(p.get("url"))
            logo = norm_logo(p.get("logo"))
            note = (p.get("note") or "").strip()[:120]
            contact = (p.get("contact") or "").strip()[:80]
            if len(name) < 2:
                return self.redirect("/apply-link?err=" + quote("请填写网站名称（至少 2 个字）"))
            if not url:
                return self.redirect("/apply-link?err=" + quote(
                    "网址要 http:// 或 https:// 开头（也可直接填 example.com）"))
            ip = self.address_string()
            now = time.time()
            if now - LA_LAST.get(ip, 0) < 60:
                return self.redirect("/apply-link?err=" + quote("刚提交过申请，60 秒后再试一次"))
            if len(LA_LAST) > 5000:
                LA_LAST.clear()
            LA_LAST[ip] = now
            ua = (self.headers.get("User-Agent") or "")[:120]
            c = conn()
            c.execute("INSERT INTO link_apps (name,url,logo,note,contact,ip,ua,created_at,status)"
                      " VALUES (?,?,?,?,?,?,?,?, 'pending')",
                      (name, url, logo, note, contact, ip, ua, now_str()))
            c.commit()
            c.close()
            log("INFO", "收到友链申请：%s → %s（来自 %s）" % (name, url, ip))
            return self.redirect("/apply-link?ok=1")

        if path == "/feedback":
            st = get_settings()
            if not feedback_on(st):
                return self.redirect("/")
            content = (p.get("content") or "").strip()[:500]
            if len(content) < 3:
                return self.redirect("/feedback?err=" + quote("再多写几句吧（至少 3 个字）"))
            kind = p.get("kind") if p.get("kind") in FEEDBACK_CN else "suggest"
            contact = (p.get("contact") or "").strip()[:80]
            ip = self.address_string()
            now = time.time()
            if now - FB_LAST.get(ip, 0) < 30:
                return self.redirect("/feedback?err=" + quote("刚提交过，30 秒后再试一次"))
            if len(FB_LAST) > 5000:
                FB_LAST.clear()
            FB_LAST[ip] = now
            ref = self.headers.get("Referer") or ""
            page = urlparse(ref).path[:80] if ref.startswith("http") else "/"
            ua = (self.headers.get("User-Agent") or "")[:120]
            c = conn()
            c.execute("INSERT INTO feedback (kind,content,contact,page,ip,ua,created_at)"
                      " VALUES (?,?,?,?,?,?,?)",
                      (kind, content, contact, page, ip, ua, now_str()))
            c.commit()
            c.close()
            log("INFO", "收到反馈［%s］来自 %s（页面 %s），%d 字" % (
                FEEDBACK_CN[kind], ip, page, len(content)))
            return self.redirect("/feedback?ok=1")

        if path == "/admin/feedback/handle":
            sess = self.require_admin()
            if not sess:
                return
            try:
                fid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                fid = 0
            val = 0 if (p.get("act") or "") == "open" else 1
            c = conn()
            c.execute("UPDATE feedback SET handled=? WHERE id=?", (val, fid))
            c.commit()
            c.close()
            return self.redirect("/admin/feedback?msg=" + quote("已更新处理状态"))

        if path == "/admin/feedback/delete":
            sess = self.require_admin()
            if not sess:
                return
            try:
                fid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                fid = 0
            c = conn()
            c.execute("DELETE FROM feedback WHERE id=?", (fid,))
            c.commit()
            c.close()
            log("WARNING", "管理员 %s 删除反馈 #%d" % (sess.get("username"), fid))
            return self.redirect("/admin/feedback?msg=" + quote("反馈已删除"))

        if path == "/admin/guestbook/toggle":
            sess = self.require_admin()
            if not sess:
                return
            try:
                gid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                gid = 0
            val = 1 if (p.get("act") or "") == "show" else 0
            c = conn()
            c.execute("UPDATE guestbook SET visible=? WHERE id=?", (val, gid))
            c.commit()
            c.close()
            log("INFO", "管理员 %s %s留言 #%d" % (
                sess.get("username"), "显示" if val else "隐藏", gid))
            return self.redirect("/admin/guestbook?msg=" + quote("留言显示状态已更新"))

        if path == "/admin/guestbook/delete":
            sess = self.require_admin()
            if not sess:
                return
            try:
                gid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                gid = 0
            c = conn()
            c.execute("DELETE FROM guestbook WHERE id=?", (gid,))
            c.commit()
            c.close()
            log("WARNING", "管理员 %s 删除留言 #%d" % (sess.get("username"), gid))
            return self.redirect("/admin/guestbook?msg=" + quote("留言已删除"))

        if path == "/admin/link-app/act":
            sess = self.require_admin()
            if not sess:
                return
            try:
                aid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                aid = 0
            act = p.get("act") or ""
            c = conn()
            app = c.execute("SELECT * FROM link_apps WHERE id=?", (aid,)).fetchone()
            if app:
                if act == "approve":
                    exists = c.execute("SELECT id FROM friends WHERE url=?", (app["url"],)).fetchone()
                    if exists:
                        c.execute("UPDATE friends SET enabled=1 WHERE id=?", (exists["id"],))
                        log("INFO", "管理员 %s 审核友链申请 #%d：网址已在友链中，已恢复显示" % (
                            sess.get("username"), aid))
                    else:
                        sort = c.execute(
                            "SELECT COALESCE(MAX(sort),0)+1 AS n FROM friends").fetchone()["n"]
                        c.execute("INSERT INTO friends (name,url,logo,note,sort,enabled)"
                                  " VALUES (?,?,?,?,?,1)",
                                  (app["name"], app["url"], app["logo"], app["note"], sort))
                        log("INFO", "管理员 %s 通过友链申请 #%d：%s → %s" % (
                            sess.get("username"), aid, app["name"], app["url"]))
                    c.execute("UPDATE link_apps SET status='approved' WHERE id=?", (aid,))
                elif act == "reject":
                    c.execute("UPDATE link_apps SET status='rejected' WHERE id=?", (aid,))
                    log("INFO", "管理员 %s 拒绝友链申请 #%d" % (sess.get("username"), aid))
                c.commit()
            c.close()
            return self.redirect("/admin/link-apps?msg=" + quote("友链申请已处理"))

        if path == "/admin/link-app/delete":
            sess = self.require_admin()
            if not sess:
                return
            try:
                aid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                aid = 0
            c = conn()
            c.execute("DELETE FROM link_apps WHERE id=?", (aid,))
            c.commit()
            c.close()
            log("WARNING", "管理员 %s 删除友链申请 #%d" % (sess.get("username"), aid))
            return self.redirect("/admin/link-apps?msg=" + quote("友链申请已删除"))

        if path == "/admin/password":
            s = self.require_login()
            if not s:
                return
            u = get_user(s["uid"])
            old = p.get("old_password", "")
            new = p.get("new_password", "")
            new2 = p.get("new_password2", "")
            if not u or hash_pw(old) != u["password"]:
                log("WARNING", "修改密码失败：%s 当前密码不正确" % s.get("username"))
                return self.redirect("/admin?msg=" + quote("当前密码不正确，密码未修改"))
            if len(new) < 8:
                return self.redirect("/admin?msg=" + quote("新密码至少 8 位"))
            if new != new2:
                return self.redirect("/admin?msg=" + quote("两次输入的新密码不一致"))
            c = conn()
            c.execute("UPDATE users SET password=? WHERE id=?", (hash_pw(new), int(s["uid"])))
            c.commit()
            c.close()
            # 只让「这个账号」的其它会话失效，不影响别人的登录
            session_db_drop_user(int(s["uid"]))
            log("WARNING", "账号 %s 修改了自己的密码，其会话已失效" % s.get("username"))
            return self.redirect("/admin/login?changed=1",
                                 [("Set-Cookie", "sid=; Path=/; Max-Age=0")])

        if path == "/admin/users/lockcfg":
            s = self.require_admin()
            if not s:
                return
            try:
                max_fail = int(p.get("max_fail") or 0)
                lock_minutes = int(p.get("lock_minutes") or 0)
            except (TypeError, ValueError):
                return self.redirect("/admin/users?msg=" + quote("锁定配置必须是整数"))
            if not 1 <= max_fail <= 20:
                return self.redirect("/admin/users?msg=" + quote("连续失败次数需在 1–20 之间"))
            if not 1 <= lock_minutes <= 1440:
                return self.redirect("/admin/users?msg=" + quote("锁定时长需在 1–1440 分钟之间"))
            set_setting("login_max_fail", str(max_fail))
            set_setting("login_lock_minutes", str(lock_minutes))
            log("INFO", "管理员 %s 设置登录保护：连续失败 %d 次锁定 %d 分钟" % (
                s["username"], max_fail, lock_minutes))
            return self.redirect("/admin/users?msg=" + quote(
                "已保存登录保护：连续失败 %d 次，锁定 %d 分钟" % (max_fail, lock_minutes)))

        if path == "/admin/users/save":
            s = self.require_admin()
            if not s:
                return
            return self.save_user(s, p)

        if path == "/admin/groups/save":
            s = self.require_admin()
            if not s:
                return
            return self.save_group(s, p)

        if path == "/admin/groups/toggle":
            s = self.require_admin()
            if not s:
                return
            return self.toggle_group(s, p)

        if path == "/admin/groups/delete":
            s = self.require_admin()
            if not s:
                return
            return self.delete_group(s, p)

        if path == "/admin/cats/save":
            s = self.require_admin()
            if not s:
                return
            return self.save_cat(s, p)

        if path in ("/admin/cats/toggle", "/admin/cats/delete"):
            s = self.require_admin()
            if not s:
                return
            return self.change_cat(s, p, path.rsplit("/", 1)[-1])

        if path == "/admin/post/save":
            s = self.require_login()
            if not s:
                return
            ts = now_str()
            cat = p.get("category") or DEFAULT_CAT
            if cat not in cat_names(False):
                cat = DEFAULT_CAT
            c = conn()
            pid = p.get("id") or ""
            if pid:
                pid = int(pid)
                if not self.can_manage_post(s, pid):
                    c.close()
                    log("WARNING", "越权：用户 %s 试图修改文章 #%d" % (s.get("username"), pid))
                    return self.redirect("/admin?msg=" + quote("没有权限修改这篇文章"))
                cur = c.execute("SELECT author_id FROM posts WHERE id=?", (pid,)).fetchone()
                if s.get("role") == "admin":
                    aid = int(p.get("author_id") or (cur["author_id"] if cur else 0) or s["uid"])
                else:
                    # 编辑不改署名：自己写的仍归自己，被授权共享的仍归原作者
                    aid = int((cur["author_id"] if cur else 0) or s["uid"])
            else:
                pid = 0
                if s.get("role") == "admin":
                    aid = int(p.get("author_id") or s["uid"])
                else:
                    aid = int(s["uid"])
            aname = self.author_name(aid)
            cts = norm_date(p.get("created_at") or "") or (ts if not pid else "")
            pub = 1 if p.get("published") else 0
            pend = 0
            if self.needs_review(s):
                pub = 0
                pend = 1        # 编辑投稿：一律存为待审核，等管理员放行
            if pid:
                cur_cts = c.execute("SELECT created_at FROM posts WHERE id=?", (pid,)).fetchone()
                if not cts:
                    cts = (cur_cts["created_at"] if cur_cts else ts) or ts
                c.execute(
                    "UPDATE posts SET title=?,summary=?,category=?,content=?,tags=?,published=?,"
                    "pending_review=?,author_id=?,author=?,created_at=?,updated_at=? WHERE id=?",
                    (p.get("title", ""), p.get("summary", ""), cat, p.get("content", ""),
                     p.get("tags", ""), pub, pend, aid, aname, cts, ts, pid),
                )
                new_id = pid
            else:
                cur_ins = c.execute(
                    "INSERT INTO posts (title,summary,category,content,tags,published,pending_review,"
                    "author_id,author,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
                    (p.get("title", ""), p.get("summary", ""), cat, p.get("content", ""),
                     p.get("tags", ""), pub, pend, aid, aname, cts, ts),
                )
                new_id = int(cur_ins.lastrowid or 0)
            names = self.body_multi("dl_name")[:20]
            providers = self.body_multi("dl_provider")
            urls = self.body_multi("dl_url")
            codes = self.body_multi("dl_code")
            notes = self.body_multi("dl_note")
            added_dl = 0
            if new_id and names:
                cur_sort = c.execute("SELECT MAX(sort) AS m FROM links WHERE post_id=?",
                                     (new_id,)).fetchone()
                nxt = int((cur_sort["m"] if cur_sort and cur_sort["m"] is not None else -1) or 0) + 1
                for i, raw_name in enumerate(names):
                    dlname = (raw_name or "").strip()
                    if not dlname:
                        continue
                    provider = (providers[i] if i < len(providers) else "") or ""
                    url = (urls[i] if i < len(urls) else "") or ""
                    code = (codes[i] if i < len(codes) else "") or ""
                    note = (notes[i] if i < len(notes) else "") or ""
                    c.execute("INSERT INTO links (post_id,name,provider,url,code,note,sort,enabled)"
                              " VALUES (?,?,?,?,?,?,?,1)",
                              (new_id, dlname[:80], provider[:40], url[:500],
                               code[:30], note[:120], nxt))
                    nxt += 1
                    added_dl += 1
            c.commit()
            c.close()
            log("INFO", "保存文章《%s》分类=%s 作者=%s id=%s%s%s" % (
                p.get("title", ""), cat, aname, pid or "新", "（待审核）" if pend else "",
                ("（含 %d 个下载项）" % added_dl) if added_dl else ""))
            if pend:
                return self.redirect("/admin?msg=" + quote("已提交，等待管理员审核后发布"))
            return self.redirect("/admin?msg=" + quote(
                "文章已保存" + (("，已添加 %d 个下载项" % added_dl) if added_dl else "")))

        if path == "/admin/posts/batch":
            s = self.require_login()
            if not s:
                return
            action = p.get("action") or ""
            statusf = (p.get("status") or "all").strip().lower()
            if statusf not in ("all", "published", "draft", "pending"):
                statusf = "all"
            kw = (p.get("q") or "").strip()[:80]

            def back(message):
                u = "/admin?tab=posts"
                if statusf != "all":
                    u += "&status=" + quote(statusf)
                if kw:
                    u += "&q=" + quote(kw)
                return self.redirect(u + "&msg=" + quote(message))

            if action not in ("publish", "unpublish", "grant"):
                return back("未选择批量操作")
            ids = []
            for raw in self.body_multi("ids"):
                try:
                    pid = int(raw)
                except (TypeError, ValueError):
                    continue
                if pid and pid not in ids:
                    ids.append(pid)
            if not ids:
                return back("请先勾选要处理的文章")
            is_admin = s.get("role") == "admin"
            if action == "grant":
                if not is_admin:
                    return back("只有管理员可以把文章授权给指定账号")
                try:
                    target = int(p.get("grant_user") or 0)
                except (TypeError, ValueError):
                    target = 0
                c = conn()
                u2 = c.execute(
                    "SELECT id,username,realname,enabled FROM users WHERE id=?",
                    (target,)).fetchone()
                if not u2 or not int(u2["enabled"] or 0):
                    c.close()
                    return back("请选择一个启用状态的授权目标账号")
                name2 = u2["realname"] or u2["username"]
                done = skipped = already = self_author = 0
                for pid in ids:
                    row = c.execute(
                        "SELECT id,author_id FROM posts WHERE id=?", (pid,)).fetchone()
                    if not row:
                        skipped += 1
                        continue
                    if int(row["author_id"] or 0) == target:
                        self_author += 1
                        continue
                    if c.execute("SELECT 1 FROM post_perms WHERE post_id=? AND user_id=?",
                                 (pid, target)).fetchone():
                        already += 1
                        continue
                    c.execute("INSERT INTO post_perms (post_id,user_id,granted_by,created_at)"
                              " VALUES (?,?,?,?)", (pid, target, int(s["uid"]), now_str()))
                    done += 1
                c.commit()
                c.close()
                msg = "已把 %d 篇文章共享授权给 %s 编辑" % (done, name2)
                skip_parts = []
                if already:
                    skip_parts.append("已授权 %d 篇" % already)
                if self_author:
                    skip_parts.append("作者本人 %d 篇" % self_author)
                if skipped:
                    skip_parts.append("已不存在 %d 篇" % skipped)
                if skip_parts:
                    msg += "；跳过：" + "、".join(skip_parts)
                log("WARNING", "管理员 %s 批量授权文章给 %s：成功 %d，跳过 %d" % (
                    s.get("username"), u2["username"], done, len(ids) - done))
                return back(msg)
            if action == "publish" and not is_admin and self.needs_review(s):
                return back("当前账号的文章需要管理员审核，不能批量上架")
            done, skipped = 0, 0
            c = conn()
            for pid in ids:
                if not self.can_manage_post(s, pid):
                    skipped += 1
                    continue
                row = c.execute(
                    "SELECT id,title,pending_review FROM posts WHERE id=?", (pid,)).fetchone()
                if not row:
                    skipped += 1
                    continue
                if action == "publish" and not is_admin and int(row["pending_review"] or 0):
                    skipped += 1
                    continue
                if action == "publish":
                    c.execute("UPDATE posts SET published=1,pending_review=0,updated_at=? WHERE id=?",
                              (now_str(), pid))
                else:
                    c.execute("UPDATE posts SET published=0,updated_at=? WHERE id=?",
                              (now_str(), pid))
                done += 1
            c.commit()
            c.close()
            label = "上架" if action == "publish" else "下架"
            msg = "已批量%s %d 篇" % (label, done)
            if skipped:
                msg += "，跳过 %d 篇（无权限或待管理员审核）" % skipped
            log("INFO", "用户 %s 批量%s文章：成功 %d，跳过 %d" % (
                s.get("username"), label, done, skipped))
            return back(msg)

        if path == "/admin/post/review":
            s = self.require_admin()
            if not s:
                return
            pid = int(p.get("id", 0) or 0)
            act = p.get("act") or "approve"
            c = conn()
            row = c.execute("SELECT id,title FROM posts WHERE id=?", (pid,)).fetchone()
            if not row:
                c.close()
                return self.redirect("/admin?msg=" + quote("文章不存在"))
            if act == "approve":
                c.execute("UPDATE posts SET published=1,pending_review=0,updated_at=? WHERE id=?",
                          (now_str(), pid))
                msg = "已通过《%s》，前台可见" % row["title"]
            else:
                c.execute("UPDATE posts SET published=0,pending_review=0,updated_at=? WHERE id=?",
                          (now_str(), pid))
                msg = "已退回《%s》，作者可继续修改" % row["title"]
            c.commit()
            c.close()
            log("WARNING", "管理员 %s %s文章 #%d《%s》" % (
                s.get("username"), "审核通过" if act == "approve" else "退回", pid, row["title"]))
            return self.redirect("/admin?msg=" + quote(msg))

        if path == "/admin/post/delete":
            s = self.require_login()
            if not s:
                return
            pid = int(p.get("id", 0))
            if not self.can_own_post(s, pid):
                log("WARNING", "越权：用户 %s 试图删除文章 #%d" % (s.get("username"), pid))
                return self.redirect("/admin?msg=" + quote("只有作者本人或管理员能删除这篇文章"))
            c = conn()
            c.execute("DELETE FROM links WHERE post_id=?", (pid,))
            c.execute("DELETE FROM post_perms WHERE post_id=?", (pid,))
            c.execute("DELETE FROM posts WHERE id=?", (pid,))
            c.commit()
            c.close()
            log("WARNING", "删除文章 #%d（含其网盘资源与共享授权）操作者 %s" % (pid, s.get("username")))
            return self.redirect("/admin?msg=文章已删除")

        if path == "/admin/post/grant":
            s = self.require_login()
            if not s:
                return
            try:
                pid = int(p.get("post_id") or 0)
            except (TypeError, ValueError):
                pid = 0
            try:
                uid = int(p.get("user_id") or 0)
            except (TypeError, ValueError):
                uid = 0
            if not self.can_own_post(s, pid):
                log("WARNING", "越权：用户 %s 试图改文章 #%d 的授权名单" % (s.get("username"), pid))
                return self.redirect("/admin?msg=" + quote("只有作者本人或管理员能改授权名单"))
            r = self._post_author(pid)
            c = conn()
            if (p.get("act") or "") == "del":
                c.execute("DELETE FROM post_perms WHERE post_id=? AND user_id=?", (pid, uid))
                c.commit()
                c.close()
                log("WARNING", "用户 %s 撤销文章 #%d 对用户 #%d 的编辑授权" % (s.get("username"), pid, uid))
                return self.redirect("/admin/post?id=%d&msg=%s" % (pid, quote("已撤销这条授权")))
            u = c.execute("SELECT * FROM users WHERE id=?", (uid,)).fetchone()
            if not u or not int(u["enabled"] or 0):
                c.close()
                return self.redirect("/admin/post?id=%d&msg=%s" % (pid, quote("目标账号不存在或已被禁用")))
            if int(r["author_id"] or 0) == uid:
                c.close()
                return self.redirect("/admin/post?id=%d&msg=%s" % (pid, quote("他就是作者本人，无需授权")))
            if c.execute("SELECT 1 FROM post_perms WHERE post_id=? AND user_id=?",
                         (pid, uid)).fetchone():
                c.close()
                return self.redirect("/admin/post?id=%d&msg=%s" % (
                    pid, quote("%s 已经在这篇的授权名单里" % u["username"])))
            c.execute("INSERT INTO post_perms (post_id,user_id,granted_by,created_at)"
                      " VALUES (?,?,?,?)", (pid, uid, int(s["uid"]), now_str()))
            c.commit()
            c.close()
            log("INFO", "用户 %s 把文章 #%d 的编辑权限授予 %s" % (
                s.get("username"), pid, u["username"]))
            return self.redirect("/admin/post?id=%d&msg=%s" % (
                pid, quote("已授权 %s 编辑这篇文章" % u["username"])))

        if path == "/admin/access/secu":
            s = self.require_admin()
            if not s:
                return
            if p.get("access_cfg") != "1":
                return self.redirect("/admin/access?msg=" + quote("提交无效，请从访问统计页操作"))
            for k in ("access_on", "sec_on", "sec_block_paths", "trust_proxy"):
                set_setting(k, "1" if p.get(k) else "0")
            for k, lo, hi in (("access_keep_days", 1, 3650), ("access_max_rows", 1000, 500000),
                              ("sec_rate", 0, 100000), ("sec_ban_min", 1, 10080)):
                try:
                    v = int(p.get(k) or 0)
                except (TypeError, ValueError):
                    v = lo
                set_setting(k, str(max(lo, min(hi, v))))
            log("WARNING", "管理员 %s 更新访问安全策略（记录=%s 策略=%s 限流=%s/分钟 封禁=%s分钟）" % (
                s["username"], "开" if p.get("access_on") else "关",
                "开" if p.get("sec_on") else "关", p.get("sec_rate"), p.get("sec_ban_min")))
            return self.redirect("/admin/access?msg=" + quote("安全策略已保存"))

        if path == "/admin/access/rule":
            s = self.require_admin()
            if not s:
                return
            act = p.get("act") or "add"
            if act == "clear":
                c = conn()
                n = c.execute("DELETE FROM access_log").rowcount
                c.commit()
                c.close()
                log("WARNING", "管理员 %s 清空访问日志（%d 条）" % (s["username"], n))
                return self.redirect("/admin/access?msg=" + quote("已清空 %d 条访问记录" % n))
            if act == "prune":
                n = prune_access_log()
                log("WARNING", "管理员 %s 按策略清理访问日志（%d 条）" % (s["username"], n))
                return self.redirect("/admin/access?msg=" + quote("已按保留策略清理 %d 条" % n))
            if act == "clean":
                c = conn()
                n = c.execute("DELETE FROM ip_rules WHERE expires_at<>'' AND expires_at<?",
                              (now_str(),)).rowcount
                c.commit()
                c.close()
                ip_rules_cached(True)
                log("WARNING", "管理员 %s 清理已过期 IP 规则（%d 条）" % (s["username"], n))
                return self.redirect("/admin/access?msg=" + quote("已清理 %d 条过期规则" % n))
            if act == "add":
                ip = (p.get("ip") or "").strip()
                if not re.match(r"^[0-9A-Za-z\.\*:/]{2,64}$", ip):
                    return self.redirect("/admin/access?msg=" + quote("IP / 网段格式不对"))
                mode = p.get("mode") if p.get("mode") in ("black", "white") else "black"
                note = (p.get("note") or "").strip()[:80]
                try:
                    hours = int(p.get("hours") or 0)
                except (TypeError, ValueError):
                    hours = 0
                hours = max(0, min(8760, hours))
                exp = time.strftime("%Y-%m-%d %H:%M:%S",
                                    time.localtime(time.time() + hours * 3600)) if hours else ""
                c = conn()
                dup = c.execute("SELECT 1 FROM ip_rules WHERE ip=? AND mode=? AND expires_at=?",
                                (ip, mode, exp)).fetchone()
                c.close()
                if dup:
                    return self.redirect("/admin/access?msg=" + quote("这条规则已经存在"))
                add_ip_rule(ip, mode, note, exp)
                log("WARNING", "管理员 %s 添加 IP 规则 %s → %s%s" % (
                    s["username"], ip, "白名单" if mode == "white" else "黑名单",
                    "（%s 到期）" % exp[:16] if exp else "（永久）"))
                return self.redirect("/admin/access?msg=" + quote(
                    "%s 已加入%s" % (ip, "白名单（免疫安全策略）" if mode == "white" else "黑名单")))
            try:
                rid = int(p.get("id") or 0)
            except (TypeError, ValueError):
                rid = 0
            c = conn()
            r = c.execute("SELECT * FROM ip_rules WHERE id=?", (rid,)).fetchone()
            if not r:
                c.close()
                return self.redirect("/admin/access?msg=" + quote("规则不存在"))
            if act == "toggle":
                c.execute("UPDATE ip_rules SET enabled=? WHERE id=?",
                          (0 if int(r["enabled"] or 0) else 1, rid))
                c.commit()
                c.close()
                ip_rules_cached(True)
                log("WARNING", "管理员 %s %s IP 规则 #%d（%s）" % (
                    s["username"], "停用" if int(r["enabled"] or 0) else "启用",
                    rid, r["ip"]))
                return self.redirect("/admin/access?msg=" + quote("规则已更新"))
            if act == "del":
                c.execute("DELETE FROM ip_rules WHERE id=?", (rid,))
                c.commit()
                c.close()
                ip_rules_cached(True)
                log("WARNING", "管理员 %s 删除 IP 规则 #%d（%s）" % (s["username"], rid, r["ip"]))
                return self.redirect("/admin/access?msg=" + quote("规则已删除"))
            c.close()
            return self.redirect("/admin/access?msg=" + quote("未知操作"))

        if path == "/admin/grant/run":
            s = self.require_admin()
            if not s:
                return
            try:
                fu = int(p.get("from_user") or 0)
                tu = int(p.get("to_user") or 0)
            except (TypeError, ValueError):
                fu = tu = 0
            move = 1 if p.get("move_author") == "1" else 0
            c = conn()
            u1 = c.execute("SELECT * FROM users WHERE id=?", (fu,)).fetchone()
            u2 = c.execute("SELECT * FROM users WHERE id=?", (tu,)).fetchone()
            if not u1 or not u2 or fu == tu:
                c.close()
                return self.redirect("/admin/grant?msg=" + quote("请选择两个不同的账号"))
            name2 = (u2["realname"] or u2["username"])
            pids = [r["id"] for r in c.execute("SELECT id FROM posts WHERE author_id=?", (fu,))]
            n = 0
            for pid in pids:
                if move:
                    c.execute("UPDATE posts SET author_id=?, author=? WHERE id=?",
                              (tu, name2, pid))
                    c.execute("DELETE FROM post_perms WHERE post_id=? AND user_id=?",
                              (pid, tu))
                    n += 1
                elif not c.execute("SELECT 1 FROM post_perms WHERE post_id=? AND user_id=?",
                                   (pid, tu)).fetchone():
                    c.execute("INSERT INTO post_perms (post_id,user_id,granted_by,created_at)"
                              " VALUES (?,?,?,?)", (pid, tu, int(s["uid"]), now_str()))
                    n += 1
            c.commit()
            c.close()
            log("WARNING", "管理员 %s %s %s 的 %d 篇文章 → %s" % (
                s.get("username"), "转移署名" if move else "共享授权",
                u1["username"], n, u2["username"]))
            return self.redirect("/admin/grant?msg=" + quote(
                ("已把 %d 篇文章转移给 %s（含署名）" if move else "已把 %d 篇文章授权给 %s 编辑")
                % (n, u2["username"])))

        if path == "/admin/link/save":
            s = self.require_login()
            if not s:
                return
            c = conn()
            post_id = int(p.get("post_id", 0))
            if not self.can_manage_post(s, post_id):
                c.close()
                log("WARNING", "越权：用户 %s 试图改文章 #%d 的资源" % (s.get("username"), post_id))
                return self.redirect("/admin?msg=" + quote("没有权限管理这篇文章的资源"))
            if p.get("id"):
                c.execute(
                    "UPDATE links SET name=?,provider=?,url=?,code=?,note=?,sort=?,enabled=?"
                    " WHERE id=?",
                    (p.get("name", ""), p.get("provider", ""), p.get("url", ""),
                     p.get("code", ""), p.get("note", ""), int(p.get("sort") or 0),
                     1 if p.get("enabled") else 0, int(p["id"])),
                )
            else:
                c.execute(
                    "INSERT INTO links (post_id,name,provider,url,code,note,sort,enabled)"
                    " VALUES (?,?,?,?,?,?,?,?)",
                    (post_id, p.get("name", ""), p.get("provider", ""), p.get("url", ""),
                     p.get("code", ""), p.get("note", ""), int(p.get("sort") or 0),
                     1 if p.get("enabled") else 0),
                )
            c.commit()
            c.close()
            log("INFO", "保存网盘资源《%s》文章 #%d 状态=%s" % (
                p.get("name", ""), post_id, "启用" if p.get("enabled") else "停用"))
            return self.redirect("/admin/links?id=%d&msg=资源已保存" % post_id)

        if path == "/admin/link/toggle":
            s = self.require_login()
            if not s:
                return
            lid = int(p.get("id", 0))
            c = conn()
            row = c.execute("SELECT post_id,enabled,name FROM links WHERE id=?", (lid,)).fetchone()
            if not row or not self.can_manage_post(s, row["post_id"]):
                c.close()
                log("WARNING", "越权：用户 %s 试图切换资源 #%d" % (s.get("username"), lid))
                return self.redirect("/admin?msg=" + quote("没有权限管理这篇文章的资源"))
            newv = 0 if int(row["enabled"] or 0) else 1
            c.execute("UPDATE links SET enabled=? WHERE id=?", (newv, lid))
            c.commit()
            c.close()
            log("INFO", "资源《%s》#%d 改为%s（操作者 %s）" % (
                row["name"], lid, "启用" if newv else "停用", s.get("username")))
            return self.redirect("/admin/links?id=%d&msg=%s" % (
                row["post_id"], quote("已%s该下载项" % ("启用" if newv else "停用"))))

        if path == "/admin/link/delete":
            s = self.require_login()
            if not s:
                return
            lid = int(p.get("id", 0))
            c = conn()
            row = c.execute("SELECT post_id FROM links WHERE id=?", (lid,)).fetchone()
            if not row or not self.can_manage_post(s, row["post_id"]):
                c.close()
                log("WARNING", "越权：用户 %s 试图删除资源 #%d" % (s.get("username"), lid))
                return self.redirect("/admin?msg=" + quote("没有权限删除这条资源"))
            c.execute("DELETE FROM links WHERE id=?", (lid,))
            c.commit()
            c.close()
            log("WARNING", "删除网盘资源 #%d 操作者 %s" % (lid, s.get("username")))
            return self.redirect("/admin/links?id=%s&msg=资源已删除" % p.get("post_id", ""))

        if path == "/admin/logs/save":
            if not self.require_admin():
                return
            lvl = p.get("log_level", "INFO")
            if lvl not in LEVELS:
                lvl = "INFO"
            set_setting("log_level", lvl)
            for key in ("log_max_mb", "log_rotate_mb", "log_keep_days", "log_clean_interval"):
                raw = (p.get(key) or "").strip()
                if not raw:
                    continue
                try:
                    set_setting(key, str(int(float(raw))))
                except ValueError:
                    pass
            _LOG_CFG["t"] = 0
            cfg = log_cfg()
            log("INFO", "日志配置更新：级别=%s 上限=%dMB 单文件=%dMB 保留=%d天 间隔=%d分钟" % (
                cfg["level"], cfg["max_mb"], cfg["rotate_mb"], cfg["keep_days"], cfg["interval"]))
            return self.redirect("/admin?msg=" + quote("日志配置已保存"))

        if path == "/admin/logs/clean":
            if not self.require_admin():
                return
            res = cleanup_logs("手动")
            log("INFO", res)
            return self.redirect("/admin?msg=" + quote(res))

        if path == "/admin/autotag":
            if not self.require_admin():
                return
            res = auto_tag_posts(apply=True)
            if res["changed"]:
                msg = "按内容补标签完成：%d 篇有更新，新增 %d 个标签，快照 %s" % (
                    res["changed"], res["added"], res["snapshot"])
            else:
                msg = "没有需要补标签的文章（已有标签文章不覆盖）"
            log("INFO", "自动补标签：" + msg)
            return self.redirect("/admin?tab=posts&msg=" + quote(msg))

        if path == "/admin/import-posts":
            s = self.require_admin()
            if not s:
                return
            return self.do_import_posts(s, p)

        if path == "/admin/import":
            s = self.require_login()
            if not s:
                return
            return self.do_import(s, p)

        return self.send_html(layout("404", "<h2>404</h2>"), 404)

    # ---------- 静态
    def serve_static(self, name):
        fp = os.path.join(STATIC_DIR, name)
        if not os.path.isfile(fp):
            return self.send_html(layout("404", "<h2>404</h2>"), 404)
        with open(fp, "rb") as f:
            data = f.read()
        self.send_response(200)
        self.send_header("Content-Type", "text/css; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "max-age=3600")
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def serve_upload(self, name):
        """只读 static/uploads 下的图片，按文件头返回 MIME。"""
        name = os.path.basename(name or "")
        ext = name.rsplit(".", 1)[-1].lower() if "." in name else ""
        if not name or ext not in IMAGE_MIME:
            return self.send_html(layout("404", "<h2>404</h2>"), 404)
        fp = os.path.join(UPLOAD_DIR, name)
        if not os.path.isfile(fp):
            return self.send_html(layout("404", "<h2>404</h2>"), 404)
        with open(fp, "rb") as f:
            data = f.read()
        self.send_response(200)
        self.send_header("Content-Type", IMAGE_MIME[ext])
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "public, max-age=31536000, immutable")
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    # ---------- 页面
    def page_home(self, cat=None, page=1, tag=None, search=None):
        st = get_settings()
        if cat and cat not in cat_names(False):
            cat = None
        tag = (tag or "").strip()
        if len(tag) > 60:
            tag = tag[:60]
        search = (search or "").strip()
        if len(search) > 80:
            search = search[:80]
        terms = [t for t in re.split(r"\s+", search) if t][:6] if search else []
        size = page_size(st)
        c = conn()
        if terms:
            sql = ("SELECT id,title,summary,tags,category,created_at,author FROM posts"
                   " WHERE published=1")
            args = []
            if cat:
                sql += " AND category=?"
                args.append(cat)
            for term in terms:
                like = "%" + term + "%"
                sql += (" AND (title LIKE ? OR summary LIKE ? OR content LIKE ?"
                        " OR tags LIKE ? OR category LIKE ?)")
                args.extend([like, like, like, like, like])
            sql += " ORDER BY created_at DESC, id DESC"
            rows_all = c.execute(sql, args).fetchall()
            total_rows = len(rows_all)
            pages = max(1, (total_rows + size - 1) // size)
            try:
                page = int(page)
            except (TypeError, ValueError):
                page = 1
            if page < 1:
                page = 1
            if page > pages:
                page = pages
            offset = (page - 1) * size
            rows = rows_all[offset:offset + size]
        elif tag:
            sql = ("SELECT id,title,summary,tags,category,created_at,author FROM posts"
                   " WHERE published=1")
            args = []
            if cat:
                sql += " AND category=?"
                args.append(cat)
            sql += " ORDER BY created_at DESC, id DESC"
            rows_all = c.execute(sql, args).fetchall()
            rows_all = [r for r in rows_all
                        if _tag_norm(tag) in {_tag_norm(t) for t in _tag_list(r["tags"])}]
            total_rows = len(rows_all)
            pages = max(1, (total_rows + size - 1) // size)
            try:
                page = int(page)
            except (TypeError, ValueError):
                page = 1
            if page < 1:
                page = 1
            if page > pages:
                page = pages
            offset = (page - 1) * size
            rows = rows_all[offset:offset + size]
        else:
            if cat:
                total_rows = c.execute(
                    "SELECT COUNT(*) AS n FROM posts WHERE published=1 AND category=?", (cat,)).fetchone()["n"]
            else:
                total_rows = c.execute(
                    "SELECT COUNT(*) AS n FROM posts WHERE published=1").fetchone()["n"]
            pages = max(1, (total_rows + size - 1) // size)
            try:
                page = int(page)
            except (TypeError, ValueError):
                page = 1
            if page < 1:
                page = 1
            if page > pages:
                page = pages
            offset = (page - 1) * size
            if cat:
                rows = c.execute(
                    "SELECT id,title,summary,tags,category,created_at,author FROM posts"
                    " WHERE published=1 AND category=? ORDER BY created_at DESC, id DESC"
                    " LIMIT ? OFFSET ?", (cat, size, offset)).fetchall()
            else:
                rows = c.execute(
                    "SELECT id,title,summary,tags,category,created_at,author FROM posts"
                    " WHERE published=1 ORDER BY created_at DESC, id DESC"
                    " LIMIT ? OFFSET ?", (size, offset)).fetchall()
            total = c.execute("SELECT COUNT(*) AS n FROM posts WHERE published=1").fetchone()["n"]
            cat_counts = {r["category"]: r["n"] for r in c.execute(
                "SELECT category, COUNT(*) AS n FROM posts WHERE published=1 GROUP BY category")}
        c.close()

        summary = site_summary()
        items = []
        for i, r in enumerate(rows):
            tags = _tag_list(r["tags"])
            tag_html = "".join('<a class="ptag" href="/?tag=%s">%s</a>'
                               % (quote(t), esc(t)) for t in tags[:3])
            extra = ('<span class="ptag more">+%d</span>' % (len(tags) - 3)) if len(tags) > 3 else ""
            feat = " feat" if (i == 0 and not cat and not tag and not terms) else ""
            items.append(
                '<article class="pcard%s">'
                '<div class="ptop"><a class="pcat" href="/?cat=%s">%s</a>%s</div>'
                '<h2><a href="/post/%d">%s</a></h2>'
                '<p class="psum">%s</p>'
                '<div class="pfoot"><span class="pwho">%s</span>'
                '<span class="pdot"></span><span class="pdate">%s</span>'
                '<div class="ptags">%s%s</div></div></article>' % (
                    feat, quote(r["category"] or DEFAULT_CAT), esc(r["category"] or DEFAULT_CAT),
                    '<span class="pnew">%s</span>' % tr("最新", "New") if feat else "",
                    r["id"], esc(r["title"]), esc(r["summary"]),
                    esc(r["author"] or "admin"), esc((r["created_at"] or "")[:10]),
                    tag_html, extra))
        if not items:
            if terms:
                empty = ('<p class="empty">%s</p>' % (
                    tr("没有找到与「%s」相关的文章。", "No posts found for “%s”.") % esc(search)))
            elif tag:
                empty = ('<p class="empty">%s</p>' % (
                    tr("没有找到包含标签「%s」的文章。", "No posts found for tag “%s”.") % esc(tag)))
            else:
                empty = ('<p class="empty">%s</p>' % tr("这个分类下还没有文章。", "No posts in this category yet."))
        else:
            empty = ""
        filters = []
        if terms:
            filters.append(tr("搜索：<b>%s</b>", "Search: <b>%s</b>") % esc(search))
        if cat:
            filters.append(tr("分类：<b>%s</b>", "Category: <b>%s</b>") % esc(cat))
        if tag:
            filters.append(tr("标签：<b>#%s</b>", "Tag: <b>#%s</b>") % esc(tag))
        catbar = ""
        if filters:
            catbar = ('<div class="feed-filter">%s · %s'
                      '<a href="/">%s</a></div>' % (
                          " / ".join(filters), tr("%d 篇", "%d posts") % total_rows,
                          tr("清除筛选", "Clear filters")))
        if terms or tag:
            clear_href = ("/?cat=%s" % quote(cat)) if cat else "/"
            clear_label = tr("清除搜索", "Clear search") if terms else tr("清除标签", "Clear tag")
            clear_html = '<a class="tag-clear" href="%s">%s</a>' % (clear_href, clear_label)
        else:
            clear_html = ""
        acts = []
        if guestbook_on(st):
            acts.append('<a class="home-act" href="/guestbook"><i>💬</i><span>'
                        '<b>%s</b><em>%s</em></span><u>→</u></a>' % (
                            esc(tr("留言板", "Guestbook")),
                            esc(tr("写下问题、建议或想说的话，访客都能看到",
                                   "Leave a question, suggestion or note for everyone"))))
        if link_apply_on(st):
            acts.append('<a class="home-act" href="/apply-link"><i>🤝</i><span>'
                        '<b>%s</b><em>%s</em></span><u>→</u></a>' % (
                            esc(tr("友链申请", "Link request")),
                            esc(tr("交换友链，提交后由站长审核",
                                   "Swap links; the owner reviews each request"))))
        interact_html = ('<section class="home-interact">%s</section>' % "".join(acts)) if acts else ""
        about_text = st.get("site_about", SITE_ABOUT_DEFAULT).strip()
        home_about = ""
        if not (cat or tag or terms) and page == 1 and about_text:
            about_html = []
            for block in re.split(r"\n\s*\n", about_text):
                block = block.strip()
                if block:
                    about_html.append('<p class="about-text">%s</p>' % "<br>".join(
                        esc(line) for line in block.splitlines()))
            home_about = (
                '<section class="home-about" aria-label="%s">'
                '<p class="about-kicker">%s</p>%s'
                '</section>') % (
                    esc(tr("站长自述", "About the owner")),
                    esc(tr("ABOUT / 站长自述", "ABOUT / THE OWNER")),
                    "".join(about_html))
        body = ('<section class="feed-head"><p class="eyebrow">%s</p>'
                '<h1>%s</h1><p class="feed-sub">%s</p>'
                '<p class="feed-meta">%s</p>'
                '<form class="tag-search" method="get" action="/">'
                '<input type="text" name="q" value="%s" maxlength="80" placeholder="%s" aria-label="%s">'
                '<button type="submit">%s</button>'
                '%s</form></section>%s%s%s'
                '<section class="post-grid cols%s">%s</section>%s') % (
            tr("NOTES / 运维手记", "NOTES / FIELD NOTES"),
            esc(st.get("site_title", "")), esc(st.get("site_sub", "")),
            tr("%d 篇文章 · %d 个分类 · 最近更新 %s",
               "%d posts · %d categories · updated %s") % (
                   summary["total"], summary["cat_total"], esc(summary["max"] or "—")),
            esc(search or tag),
            esc(tr("搜索标题、摘要、正文、分类、标签",
                   "Search title, summary, content, category, tags")),
            esc(tr("搜索文章", "Search posts")),
            tr("搜索", "Search"),
            clear_html, catbar, home_about, interact_html, list_cols(st), "".join(items) + empty,
            pager_html(cat, page, pages, total_rows, tag=tag, search=search))
        self.send_html(layout(st.get("site_title", ""), body, st, active="home", cat=cat, tag=tag,
                              admin_entry=self.is_admin_session()))

    def page_post(self, pid):
        try:
            pid = int(pid)
        except ValueError:
            return self.send_html(layout("404", "<h2>404</h2>"), 404)
        st = get_settings()
        c = conn()
        p = c.execute("SELECT * FROM posts WHERE id=?", (pid,)).fetchone()
        if not p:
            c.close()
            return self.send_html(layout(tr("文章不存在", "Post not found"), "<h2>%s</h2>" % tr("文章不存在", "Post not found")), 404)
        all_links = c.execute(
            "SELECT * FROM links WHERE post_id=? ORDER BY sort,id", (pid,)).fetchall()
        links = [l for l in all_links if int(l["enabled"] or 0)]
        c.close()

        related = related_posts(p, limit=6)
        related_html = ""
        if related:
            cards = []
            for r in related:
                shared = r.get("_shared") or []
                tags_html = "".join('<span class="rtag">#%s</span>' % esc(t) for t in shared[:3])
                cards.append(
                    '<a class="rel-card" href="/post/%d">'
                    '<span class="rel-cat">%s</span>'
                    '<b>%s</b><p>%s</p>'
                    '<span class="rel-tags">%s</span></a>' % (
                        r["id"], esc(r["category"] or DEFAULT_CAT), esc(r["title"]),
                        esc(r["summary"] or ""), tags_html))
            related_html = ('<section class="related"><div class="rel-head">'
                            '<h3>%s</h3><span>%s</span></div>'
                            '<div class="rel-grid">%s</div></section>'
                            % (tr("相关文章", "Related posts"),
                               tr("按标签关联 · 共 %d 篇", "Related by tags · %d posts") % len(related),
                               "".join(cards)))

        dl = ""
        if links:
            rows = []
            for l in links:
                rows.append(
                    '<div class="dl">'
                    '<div class="dl-main">'
                    '<div class="dl-title"><span class="dl-name">%s</span>%s%s</div>'
                    '<div class="dl-meta">%s</div>'
                    '</div>'
                    '<a class="btn dl-btn" href="%s" target="_blank" rel="noopener">%s</a>'
                    '</div>' % (
                        esc(l["name"]),
                        ' <span class="dl-provider">%s</span>' % esc(l["provider"])
                        if l["provider"] else "",
                        ' <span class="code">%s %s</span>' % (tr("提取码", "Code"), esc(l["code"]))
                        if l["code"] else "",
                        esc(l["note"] or tr("点击右侧按钮前往下载", "Use the button to download")),
                        esc(l["url"]),
                        tr("打开下载", "Open"),
                    ))
            dl = ('<section class="dls"><h3>%s <span class="dls-count">%s</span></h3>%s</section>'
                  % (tr("资源下载", "Downloads"),
                     tr("共 %d 个", "%d items") % len(links), "".join(rows)))
        elif all_links:
            dl = ('<section class="dls"><h3>%s</h3><p class="meta">%s</p></section>'
                  % (tr("资源下载", "Downloads"),
                     tr("该文章的下载资源暂未开放。", "Downloads for this post are not available yet.")))

        cat = (p["category"] or DEFAULT_CAT)
        author = (dict(p).get("author") or "admin")
        tags = _tag_list(p["tags"])
        atags = ("".join('<a class="ptag" href="/?tag=%s">%s</a>' % (quote(t), esc(t))
                         for t in tags) if tags else '<span class="meta">%s</span>' % tr("暂无标签", "No tags"))
        plain = re.sub(r"\s+", "", p["content"] or "")
        read_min = max(1, int(len(plain) / 420) + 1)
        body = ('<article class="article-card">'
                '<nav class="crumb"><a href="/">%s</a><i>/</i>'
                '<a href="/?cat=%s">%s</a></nav>'
                '<header class="ahead"><span class="pcat">%s</span>'
                '<h1>%s</h1>'
                '<div class="ameta"><span>%s</span><span class="pdot"></span>'
                '<span>%s</span><span class="pdot"></span>'
                '<span>%s</span></div>'
                '<div class="atags"><span class="atags-label">%s</span>%s</div></header>'
                '<div class="content">%s</div>%s%s</article>'
                '<p class="back"><a href="/?cat=%s">&larr; %s</a>'
                '　<a href="/">%s</a></p>') % (
            tr("首页", "Home"), quote(cat), esc(cat), esc(cat), esc(p["title"]),
            esc(author), esc((p["created_at"] or p["updated_at"] or "")[:10]),
            tr("约 %d 分钟读完", "About %d min read") % read_min,
            tr("标签", "Tags"), atags, md_to_html(p["content"]), dl, related_html,
            quote(cat), tr("返回 %s 分类", "Back to %s") % esc(cat),
            tr("回到首页", "Back to home"))
        self.send_html(layout(p["title"], body, st, active="post",
                              admin_entry=self.is_admin_session()))

    def send_admin(self, s, title, content, active="", sub="", actions="", msg="", badges=None):
        """后台统一外壳：左侧导航 + 页头 + 内容；前台顶栏/页脚/浮层在后台自动隐藏"""
        st = get_settings()
        note = ('<div class="flash">%s</div>' % esc(msg)) if msg else ""
        head = ('<div class="adm-head"><div><h1>%s</h1>%s</div>'
                '<div class="adm-actions">%s</div></div>') % (
            esc(title), ('<p class="adm-sub">%s</p>' % esc(sub)) if sub else "", actions or "")
        body = ('<div class="adm">%s<div class="adm-main">%s%s%s</div></div>'
                % (admin_nav(s, active, badges), head, note, content))
        self.send_html(layout(title, body, st, admin=True))

    def page_login(self, err, changed=None, minutes=None):
        msg = ""
        if err == "1":
            msg = '<p class="err">用户名或密码错误</p>'
        elif err == "2":
            msg = '<p class="err">该账号已被禁用，请联系管理员</p>'
        elif err == "3":
            try:
                mins = max(1, int(minutes or 0))
            except (TypeError, ValueError):
                mins = 0
            msg = '<p class="err">连续登录失败次数过多，账号已临时锁定%s。</p>' % (
                '，约 %d 分钟后自动恢复' % mins if mins else '，请稍后再试')
        if changed:
            msg = '<p class="ok">密码已修改，请用新密码登录</p>'
        body = ('<section class="authbox"><h2>登录</h2>%s'
                '<form method="post" action="/admin/login">'
                '<input type="text" name="username" placeholder="用户名（管理员为 admin）" '
                'value="admin" autofocus required>'
                '<input type="password" name="password" placeholder="密码" required>'
                '<button class="btn" type="submit">登录</button></form>'
                '<p class="meta">管理员管全部；编辑只能管自己负责的文章。</p>'
                '<p class="meta"><a href="/manual">查看使用手册</a></p></section>') % msg
        self.send_html(layout("登录", body, plain=True))

    def page_admin(self, s, msg, tab="", qtext="", pg=None, statusf="all"):
        st = get_settings()
        is_admin = s.get("role") == "admin"
        my_group_id = 0
        c = conn()
        if is_admin:
            posts = c.execute("SELECT * FROM posts ORDER BY created_at DESC, id DESC").fetchall()
        else:
            uid = int(s["uid"])
            group = user_group_info(uid)
            my_group_id = int(group["id"]) if group else 0
            if group:
                posts = c.execute(
                    "SELECT * FROM posts WHERE author_id=?"
                    " OR id IN (SELECT post_id FROM post_perms WHERE user_id=?)"
                    " OR author_id IN (SELECT id FROM users WHERE group_id=?)"
                    " ORDER BY created_at DESC, id DESC", (uid, uid, int(group["id"]))).fetchall()
            else:
                posts = c.execute(
                    "SELECT * FROM posts WHERE author_id=?"
                    " OR id IN (SELECT post_id FROM post_perms WHERE user_id=?)"
                    " ORDER BY created_at DESC, id DESC", (uid, uid)).fetchall()
        kw = (qtext or "").strip()[:80]
        if kw:
            low = kw.lower()

            def hit(p):
                fields = (p["title"], p["summary"], p["content"], p["tags"],
                          p["category"], p["author"])
                return low in " ".join(str(x or "") for x in fields).lower()

            kw_filtered = [p for p in posts if hit(p)]
        else:
            kw_filtered = posts

        def pstate(p):
            if int(p["pending_review"] or 0):
                return "pending"
            return "published" if p["published"] else "draft"

        status_counts = {"all": len(kw_filtered), "published": 0, "draft": 0, "pending": 0}
        for p in kw_filtered:
            status_counts[pstate(p)] += 1
        statusf = (statusf or "all").strip().lower()
        if statusf not in ("all", "published", "draft", "pending"):
            statusf = "all"
        filtered = kw_filtered if statusf == "all" else [
            p for p in kw_filtered if pstate(p) == statusf]
        total_all = len(posts)
        total_match = len(filtered)
        pages = max(1, (total_match + ADMIN_PAGE_SIZE - 1) // ADMIN_PAGE_SIZE)
        try:
            page = int(pg or 1)
        except (TypeError, ValueError):
            page = 1
        page = max(1, min(page, pages))
        page_posts = filtered[(page - 1) * ADMIN_PAGE_SIZE:page * ADMIN_PAGE_SIZE]
        counts = {r["post_id"]: (r["n"], int(r["e"] or 0)) for r in c.execute(
            "SELECT post_id, COUNT(*) AS n, SUM(CASE WHEN enabled=1 THEN 1 ELSE 0 END) AS e"
            " FROM links GROUP BY post_id")}
        author_groups = {int(r["id"]): int(r["group_id"] or 0) for r in c.execute(
            "SELECT id,group_id FROM users")}
        c.close()
        rows = []
        for p in page_posts:
            pend = int(p["pending_review"] or 0)
            if pend:
                status = '<span class="pending">待审核</span>'
            elif p["published"]:
                status = "已发布"
            else:
                status = "草稿"
            ops = ('<a class="mini" href="/admin/post?id=%d">编辑</a>'
                   '<a class="mini" href="/admin/links?id=%d">下载(%d)</a>' % (
                       p["id"], p["id"], counts.get(p["id"], (0, 0))[0]))
            if is_admin and pend:
                ops += ('<form method="post" action="/admin/post/review" class="inline">'
                        '<input type="hidden" name="id" value="%d"><input type="hidden" name="act" value="approve">'
                        '<button class="mini ok">通过</button></form>'
                        '<form method="post" action="/admin/post/review" class="inline">'
                        '<input type="hidden" name="id" value="%d"><input type="hidden" name="act" value="reject">'
                        '<button class="mini">退回</button></form>' % (p["id"], p["id"]))
            own = is_admin or int(p["author_id"] or 0) == int(s["uid"])
            if own:
                ops += ('<form method="post" action="/admin/post/delete" onsubmit="return confirm(\'确认删除？\')">'
                        '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button>'
                        '</form>' % p["id"])
            who = esc(p["author"] or "admin")
            if not is_admin and int(p["author_id"] or 0) != int(s["uid"]):
                if my_group_id and author_groups.get(int(p["author_id"] or 0), 0) == my_group_id:
                    who += ' <span class="tag">同组</span>'
                else:
                    who += ' <span class="pending">共享</span>'
            rows.append(
                '<tr><td class="pick"><input type="checkbox" name="ids" value="%d" form="postBatchForm"></td>'
                '<td>%d</td><td class="post-title"><a href="/post/%d">%s</a></td><td><span class="cat">%s</span></td>'
                '<td>%s</td><td>%s</td><td>%s</td><td class="ops">%s</td></tr>' % (
                    p["id"], p["id"], p["id"], esc(p["title"]), esc(p["category"] or DEFAULT_CAT),
                    who, esc((p["created_at"] or "")[:10]), status, ops))
        rows = "".join(rows)
        if not rows:
            rows = ('<tr><td colspan="8">%s</td></tr>' % (
                "没有匹配「%s」的文章" % esc(kw) if kw
                else "还没有文章，点「写新文章」开始"))
        match_note = (' · 匹配 <b>%d</b> 篇' % total_match) if kw else (
            ' · 当前 <b>%d</b> 篇' % total_match if statusf != "all" else "")
        status_items = (
            ("all", "全部", status_counts["all"]),
            ("published", "已发布", status_counts["published"]),
            ("draft", "草稿", status_counts["draft"]),
            ("pending", "待审核", status_counts["pending"]),
        )

        def status_url(key):
            qs = "/admin?tab=posts&status=" + key
            if kw:
                qs += "&q=" + quote(kw)
            return qs
        status_html = '<div class="adm-status">%s</div>' % "".join(
            '<a class="mini%s" href="%s">%s <b>%d</b></a>' % (
                " on" if key == statusf else "", status_url(key), label, n)
            for key, label, n in status_items)
        search_html = (
            '<form method="get" action="/admin" class="adm-search">'
            '<input type="hidden" name="tab" value="posts">'
            '<input type="hidden" name="status" value="%s">'
            '<input type="text" name="q" value="%s" maxlength="80" '
            'placeholder="搜索标题、摘要、正文、标签、分类或作者" aria-label="搜索文章">'
            '<button class="btn" type="submit">搜索</button>'
            '%s</form>') % (
                esc(statusf), esc(kw),
                ' <a class="mini" href="/admin?tab=posts&status=%s">清空</a>' % statusf if kw else "")
        pager = admin_pager_html(page, pages, total_match, kw, statusf)
        pend_n = sum(1 for p in posts if int(p["pending_review"] or 0))

        cfg = log_cfg()
        files = log_files()
        total = sum(f["size"] for f in files)
        last_clean = get_settings().get("log_last_clean") or "尚未执行"
        levelopts = "".join('<option value="%s"%s>%s</option>' % (
            l, " selected" if cfg["level"] == l else "", l) for l in LEVELS)
        frows = "".join(
            '<tr><td>%s</td><td>%s</td><td>%s</td></tr>' % (
                esc(f["name"]), human_size(f["size"]),
                time.strftime("%Y-%m-%d %H:%M", time.localtime(f["mtime"])))
            for f in list(reversed(files))[:12]) or '<tr><td colspan="3">暂无日志文件</td></tr>'
        logs_html = """<section class="panel">
  <h2>日志管理</h2>
  <p class="meta">当前占用 %s ／ 空间上限 %d MB ｜ 文件 %d 个 ｜ 当前级别 %s ｜ 最近清理：%s</p>
  <form method="post" action="/admin/logs/save" class="form">
    <label>日志级别<select name="log_level">%s</select></label>
    <label>日志空间上限（MB）<input name="log_max_mb" value="%d" type="number" min="5"></label>
    <label>单文件轮转阈值（MB）<input name="log_rotate_mb" value="%d" type="number" min="1"></label>
    <label>历史日志保留天数<input name="log_keep_days" value="%d" type="number" min="1"></label>
    <label>自动清理间隔（分钟）<input name="log_clean_interval" value="%d" type="number" min="5"></label>
    <button class="btn" type="submit">保存日志配置</button>
  </form>
  <form method="post" action="/admin/logs/clean" onsubmit="return confirm('立即按当前配置清理日志？')">
    <button class="mini danger" type="submit">立即清理一次</button>
  </form>
  <table class="tbl" style="margin-top:14px">
    <tr><th>文件</th><th>大小</th><th>最后修改</th></tr>
    %s
  </table>
  <p class="meta">超过「空间上限」时按时间从旧到新删除；仍超限则对当前 app.log 只保留最近一半内容。手动清理与自动清理使用同一套规则。</p>
</section>""" % (human_size(total), cfg["max_mb"], len(files), esc(cfg["level"]),
              esc(last_clean), levelopts, cfg["max_mb"], cfg["rotate_mb"],
              cfg["keep_days"], cfg["interval"], frows)

        note = '<div class="flash">%s</div>' % esc(msg) if msg else ""
        role_hint = ('<p class="meta">当前登录：<b>%s</b>（管理员）— 可管理全部文章、用户、站点设置、日志与备份。</p>'
                     % esc(s.get("username"))) if is_admin else (
            '<p class="meta">当前登录：<b>%s</b>（编辑）— 只显示你自己负责的文章；管理员可把别的文章转给你。'
            '</p>' % esc(s.get("username")))
        if not is_admin and self.needs_review(s):
            role_hint += ('<p class="meta neednote">你的投稿需要管理员审核后才会发布：保存后进入「待审核」，'
                          '管理员通过前台才可见。</p>')
        pend_n = sum(1 for p in posts if int(p["pending_review"] or 0))
        if is_admin and pend_n:
            role_hint += ('<p class="meta neednote">有 <b>%d</b> 篇待审核文章，'
                          '在下方列表点「通过」或「退回」处理。</p>' % pend_n)
        cur_logo = norm_logo(st.get("site_logo", ""))
        logo_preview = ('<div class="site-logo-preview"><img src="%s" alt="当前 Logo"></div>'
                        % esc(cur_logo)) if cur_logo else (
            '<p class="meta">当前未设置图片 Logo，使用站点标题首字作为默认标识。</p>')
        settings_html = """<section class="panel">
  <h2>站点配置 <a class="mini" href="/admin/friends">友链管理</a></h2>
  <form method="post" action="/admin/settings" class="form" enctype="multipart/form-data">
    <label>站点标题<input name="site_title" value="%(title)s"></label>
    <label>副标题<input name="site_sub" value="%(sub)s"></label>
    <label>首页站长自述 <span class="adm-hint">显示在首页搜索框下方；空行分段，留空则隐藏</span>
      <textarea name="site_about" rows="5" maxlength="800"
        placeholder="写几句这个站的定位、内容和更新节奏">%(about)s</textarea></label>
    <label>建站日期 <span class="adm-hint">用于前台「运行天数」</span>
      <input type="date" name="site_start" value="%(site_start)s"></label>
    <label>站点 Logo 图片地址<input name="site_logo" value="%(logo)s"
      placeholder="https://…/logo.png 或 /static/…；留空则用站点标题首字色块"></label>
    <label>上传新 Logo<input type="file" name="site_logo_file"
      accept="image/png,image/jpeg,image/gif,image/webp"></label>
    <p class="meta">支持 PNG / JPG / GIF / WebP，最大 2MB；上传后会立即替换地址。前台左上角、浏览器标签页和后台左上角都会使用这个 Logo。</p>
    %(logo_preview)s
    <label>联系邮箱<input name="contact_email" value="%(email)s" placeholder="me@example.com"></label>
    <label>QQ<input name="contact_qq" value="%(qq)s" placeholder="12345678"></label>
    <label>微信<input name="contact_wechat" value="%(wx)s" placeholder="微信号 / 昵称"></label>
    <label>其他联系方式<input name="contact_other" value="%(other)s" placeholder="Telegram / GitHub / 电话，可留空"></label>
    <label>右上角友链补充（每行一条：名称 | 链接，可留空）
      <textarea name="friend_links" rows="4" placeholder="Song 的博客 | https://songxwn.com/">%(friends)s</textarea></label>
    <p class="meta">友链显示在页面右上角的「友链」下拉里；主列表在单独的
      <a href="/admin/friends"><b>友链管理</b></a> 页面配置，上面这个 textarea 只用于额外补几条纯文字链接。</p>
    <hr class="sep">
    <input type="hidden" name="beian_present" value="1">
    <p class="meta">备案信息：填写后显示在每页最下方，留空则不显示。备案号请按工信部 / 公安备案系统实际信息填写。</p>
    <div class="formrow">
      <label>ICP 备案号<input name="icp_no" value="%(icp_no)s" placeholder="京ICP备2026XXXXXX号"></label>
      <label>ICP 备案链接<input name="icp_url" value="%(icp_url)s" placeholder="https://beian.miit.gov.cn/"></label>
    </div>
    <div class="formrow">
      <label>公安备案号<input name="police_no" value="%(police_no)s" placeholder="京公网安备 1101XXXXXXXX号"></label>
      <label>公安备案链接<input name="police_url" value="%(police_url)s" placeholder="https://beian.mps.gov.cn/…"></label>
    </div>
    <hr class="sep">
    <p class="meta">分页与版式：每页显示多少篇文章；首页列表用双列（宽屏更饱满）还是单列。分类页同样按此分页。</p>
    <div class="formrow">
      <label>每页文章数<select name="page_size">%(pagesizeopts)s</select></label>
      <label>列表版式<select name="list_cols">
        <option value="2"%(cols2)s>双列（宽屏更饱满）</option>
        <option value="1"%(cols1)s>单列（传统博客）</option></select></label>
    </div>
    <hr class="sep">
    <p class="meta">网站默认主题：访客第一次打开（或清空浏览器缓存后）看到的样子。访客随时可以在左侧导航底部的「主题」下拉里自己换，自选结果只保存在他自己的浏览器里，不会改动这里的默认值。</p>
    <div class="theme-grid">%(themeopts)s</div>
    <hr class="sep">
    <p class="meta">反馈入口：开启后每页右侧出现悬浮「反馈建议」页签，访客点开即可提交建议 / 问题 / 纠错；
    关闭后整站不显示，已收到的反馈数据仍保留在「反馈列表」里。</p>
    <input type="hidden" name="feedback_present" value="1">
    <label class="chk"><input type="checkbox" name="feedback_on" value="1"%(fb_on)s> 显示右侧悬浮「反馈建议」入口</label>
    <hr class="sep">
    <p class="meta">互动入口：留言板和友链申请显示在左上导航与首页，关闭后前台不再显示入口，已收数据保留在后台。</p>
    <input type="hidden" name="interact_present" value="1">
    <label class="chk"><input type="checkbox" name="guestbook_on" value="1"%(gb_on)s> 显示「留言板」入口</label>
    <label class="chk"><input type="checkbox" name="link_apply_on" value="1"%(la_on)s> 显示「友链申请」入口</label>
    <hr class="sep">
    <p class="meta">会话与安全：后台登录会话保存在数据库，多进程模式下各 worker 共享同一份会话。
      有效期从登录时开始计算；无操作超时填 0 表示只按最长有效期退出。</p>
    <input type="hidden" name="session_present" value="1">
    <div class="formrow">
      <label>会话最长有效期（分钟）<input type="number" name="session_ttl" min="10" max="10080"
        value="%(session_ttl)s" required></label>
      <label>无操作自动退出（分钟，0=关闭）<input type="number" name="session_idle" min="0" max="1440"
        value="%(session_idle)s" required></label>
    </div>
    <button class="btn" type="submit">保存设置</button>
    <p class="meta">联系方式与备案信息显示在每页底部的页脚；友链显示在右上角「友链」下拉里。链接只接受 http/https，留空则不显示。</p>
    <hr class="sep">
    <p class="meta">投稿审核：开启后编辑保存的文章先变「待审核」，管理员在文章列表点「通过」才发布到前台。</p>
    <label class="chk"><input type="radio" name="review_mode" value="off" %(rm_off)s> 关闭审核（编辑保存即发布）</label>
    <label class="chk"><input type="radio" name="review_mode" value="all" %(rm_all)s> 全部编辑都要审核</label>
    <label class="chk"><input type="radio" name="review_mode" value="specific" %(rm_spec)s> 仅指定人员（在「用户与权限」里逐个勾选）</label>
  </form>
</section>""" % {"title": esc(st.get("site_title")), "sub": esc(st.get("site_sub")),
                "about": esc(st.get("site_about", SITE_ABOUT_DEFAULT)),
                "site_start": esc(st.get("site_start", SITE_START_DEFAULT)),
                "logo": esc(cur_logo), "logo_preview": logo_preview,
                "email": esc(st.get("contact_email", "")), "qq": esc(st.get("contact_qq", "")),
                "wx": esc(st.get("contact_wechat", "")), "other": esc(st.get("contact_other", "")),
                "friends": esc(st.get("friend_links", "")),
                "icp_no": esc(st.get("icp_no", "")),
                "icp_url": esc(st.get("icp_url", "https://beian.miit.gov.cn/")),
                "police_no": esc(st.get("police_no", "")),
                "police_url": esc(st.get("police_url", "")),
                "rm_off": "checked" if (st.get("review_mode") or "off") == "off" else "",
                "rm_all": "checked" if st.get("review_mode") == "all" else "",
                "rm_spec": "checked" if st.get("review_mode") == "specific" else "",
                "themeopts": theme_options(st),
                "pagesizeopts": "".join(
                    '<option value="%d"%s>%d 篇</option>'
                    % (n, " selected" if n == page_size(st) else "", n) for n in PAGE_SIZES),
                "cols2": " selected" if list_cols(st) == "2" else "",
                "cols1": " selected" if list_cols(st) == "1" else "",
                "fb_on": " checked" if feedback_on(st) else "",
                "gb_on": " checked" if guestbook_on(st) else "",
                "la_on": " checked" if link_apply_on(st) else "",
                "session_ttl": esc(st.get("session_ttl", "720")),
                "session_idle": esc(st.get("session_idle", "0"))} if is_admin else ""
        users_html = """<section class="panel">
  <h2>用户与权限</h2>
  <p class="meta">管理员＝最高权限（全部文章 + 站点设置 + 日志 + 备份）；编辑＝维护自己负责的文章，
    以及他人授权共享给他的文章（可改内容、不能删除、不能再转授权）。</p>
  <a class="btn" href="/admin/users">管理用户</a>
  <a class="btn" href="/admin/grant">批量授权</a>
</section>""" if is_admin else ""
        if is_admin:
            ac = access_counts()
            access_html = """<section class="panel">
  <h2>访问统计与安全策略</h2>
  <p class="meta">累计 <b>%d</b> 次访问 ｜ 独立 IP <b>%d</b> 个 ｜ 今天 <b>%d</b> 次 ｜ 被策略拦截 <b>%d</b> 次。</p>
  <p class="meta">黑名单拦截、白名单免疫、扫描路径与限流自动封禁都在这一页配置；IP 规则改动即时生效
    （缓存最多 15 秒）。</p>
  <a class="btn" href="/admin/access">打开访问统计</a>
</section>""" % (ac["total"], ac["uniq"], ac["today"], ac["blocked"])
        else:
            access_html = ""
        fb_open = 0
        gb_n = 0
        la_pending = 0
        if is_admin:
            c3 = conn()
            fb_open = c3.execute("SELECT COUNT(*) AS n FROM feedback WHERE handled=0").fetchone()["n"]
            gb_n = c3.execute("SELECT COUNT(*) AS n FROM guestbook").fetchone()["n"]
            la_pending = c3.execute(
                "SELECT COUNT(*) AS n FROM link_apps WHERE status='pending'").fetchone()["n"]
            c3.close()
        feedback_html = """<section class="panel">
  <h2>反馈建议</h2>
  <p class="meta">访客从右侧悬浮「反馈建议」页签提交：待处理 <b>%d</b> 条%s。</p>
  <a class="btn" href="/admin/feedback">打开反馈列表</a>
</section>""" % (fb_open, "（有新的，记得回）" if fb_open else "，暂无新反馈") if is_admin else ""
        bk = backup_counts() if is_admin else {"posts": 0, "links": 0, "db_mb": "0.0"}
        backup_html = """<section class="panel">
  <h2>整站迁移 <span class="adm-hint">程序 + 数据</span></h2>
  <p class="meta">当前：<b>%s</b> 篇文章、<b>%s</b> 条下载项、数据库 <b>%s MB</b>。包内含程序、样式、工具、数据库在线快照、一键安装脚本。</p>
  <p class="meta">新服务器执行 <code>tar xzPf 包名.tar.gz -C /opt && bash /opt/myblog/install.sh</code>，
  install.sh 会自动检测并联网安装缺失的 Python3 / curl / 防火墙，注册 systemd、放行端口并自检。</p>
  <a class="btn" href="/admin/backup">下载一键迁移包（.tar.gz）</a>
  <p class="meta">迁移后管理员密码、文章、分类、下载项、站点配置原样保留；换 IP / 域名不需要改代码。</p>
</section>
<section class="panel">
  <h2>文章整体备份 <span class="adm-hint">JSON 导出 / 导入</span></h2>
  <p class="meta">导出全部文章正文、摘要、标签、分类、作者和下载项，适合跨站迁移或定期归档；不包含账号密码和访问日志。</p>
  <a class="btn" href="/admin/export/posts">导出全部文章 JSON</a>
  <hr class="sep">
  <form method="post" action="/admin/import-posts" enctype="multipart/form-data" class="form">
    <label>选择文章备份文件（.json）
      <input type="file" name="file" accept=".json,application/json"></label>
    <label>或者直接粘贴 JSON
      <textarea name="json" rows="4" placeholder='{"format":"myblog-posts", ...}'></textarea></label>
    <label>导入方式
      <select name="mode">
        <option value="merge">合并（推荐）：跳过同标题同日期的已有文章</option>
        <option value="overwrite">覆盖同篇：更新同标题同日期文章，并替换其下载项</option>
        <option value="append">追加：全部作为新文章导入，允许重复</option>
      </select></label>
    <button class="btn" type="submit">开始导入文章</button>
  </form>
  <p class="meta">导入前会自动把数据库快照保存到 <code>backup/blog-before-import-时间.db</code>，只保留最近 5 份；
  导入失败不会写库。</p>
</section>""" % (bk["posts"], bk["links"], bk["db_mb"]) if is_admin else ""
        storage = storage_snapshot() if is_admin else {}
        svc_info = service_info() if is_admin else {"state": "unknown", "cn": "未知",
                 "sub": "", "pid": 0, "uptime": 0, "uptime_h": "—",
                 "start": "—", "rss": 0, "tasks": 0}
        runtime = runtime_config() if is_admin else {
            "mode": "thread", "requested_mode": "thread", "workers": 1,
            "requested_workers": 4, "process_supported": False,
            "env_mode": False, "env_workers": False}
        resource = resource_snapshot(svc_info.get("pid") or 0) if is_admin else {
            "error": "仅管理员可见"}
        session_count = 0
        if is_admin:
            try:
                c4 = conn()
                session_count = c4.execute("SELECT COUNT(*) AS n FROM sessions").fetchone()["n"]
                c4.close()
            except Exception:
                log_exc("统计登录会话")
        svc_cn = svc_info.get("cn") or "未知"
        svc_mem = size_h(svc_info.get("rss") or 0) if svc_info.get("rss") else "—"
        svc_state_note = ""
        if svc_info.get("state") == "unknown":
            svc_state_note = ('<p class="meta">当前环境无法读取 systemd 状态；'
                              '如果服务实际在运行，请检查 systemctl / 权限。</p>')
        service_html = """<section class="panel">
  <h2>服务运行状态 <span class="adm-hint">systemd / 进程</span></h2>
  <p class="meta">状态：<b>%s</b> ｜ 已运行：<b>%s</b> ｜ 启动时间：<b>%s</b></p>
  <div class="sys-grid">
    <div class="sys-kv"><span>应用 PID</span><b>%s</b></div>
    <div class="sys-kv"><span>内存占用</span><b>%s</b></div>
    <div class="sys-kv"><span>线程数</span><b>%s</b></div>
    <div class="sys-kv"><span>监听端口</span><b>%d</b></div>
    <div class="sys-kv"><span>登录会话</span><b>%d</b></div>
  </div>
  %s
  <p class="meta">数据来自 <code>systemctl show</code> 与 <code>ps</code>；刷新本页即可更新，不影响服务。</p>
</section>""" % (esc(svc_cn), esc(svc_info.get("uptime_h") or "—"),
               esc(svc_info.get("start") or "—"),
               (svc_info.get("pid") or "—"), esc(svc_mem),
               (svc_info.get("tasks") or "—"), PORT, session_count, svc_state_note)
        saved_port = read_port_setting()
        pending_port = bool(saved_port and saved_port != PORT)
        env_port = _env_port()
        disk = disk_info() if is_admin else {}
        disk_note = ""
        if disk.get("error"):
            disk_note = '<p class="err">%s</p>' % esc(disk["error"])
        elif disk:
            free = int(disk.get("free") or 0)
            if disk.get("ready") and free > 0:
                disk_note = ('<p class="ok">检测到 %s 可扩展空间，可执行分区与文件系统扩展。</p>'
                             % size_h(free))
            else:
                disk_note = ('<p class="meta">未检测到可扩展空间（分区与云盘已对齐）；'
                             '请先在云主机控制台扩容云盘，再回来点下面的扩容按钮。</p>')
            disk_note += ('<p class="meta">根分区：<b>%s</b> ｜ %s ｜ 分区 %s ／ 云盘 %s</p>'
                          % (esc(disk["root"]), esc(disk["fstype"]),
                             size_h(disk["part_size"]), size_h(disk["disk_size"])))
        if storage.get("error"):
            storage_html_body = '<p class="err">%s</p>' % esc(storage["error"])
        else:
            pct = float(storage.get("pct") or 0)
            bar_pct = max(0.0, min(100.0, pct))
            storage_html_body = """
  <p class="meta">根分区：已用 <b>%(used)s</b> ／ 总 <b>%(total)s</b> ／ 剩余 <b>%(free)s</b>（占用 %(pct).1f%%）。</p>
  <div class="storage-bar"><i style="width:%(bar).1f%%"></i></div>
  <div class="storage-meta"><span>已用 %(pct).1f%%</span><span>剩余 %(free_pct).1f%%</span></div>
  <div class="sys-grid">
    <div class="sys-kv"><span>数据库</span><b>%(db)s</b></div>
    <div class="sys-kv"><span>data 目录</span><b>%(data)s</b></div>
    <div class="sys-kv"><span>备份目录</span><b>%(backup)s</b></div>
    <div class="sys-kv"><span>日志目录</span><b>%(logs)s</b></div>
    <div class="sys-kv"><span>静态资源</span><b>%(static)s</b></div>
    <div class="sys-kv"><span>上传文件</span><b>%(uploads)s</b></div>
  </div>""" % {"used": size_h(storage.get("used", 0)),
             "total": size_h(storage.get("total", 0)),
             "free": size_h(storage.get("free", 0)),
             "pct": pct, "bar": bar_pct,
             "free_pct": max(0.0, 100.0 - pct),
             "db": size_h(storage.get("db", 0)),
             "data": size_h(storage.get("data", 0)),
             "backup": size_h(storage.get("backup", 0)),
             "logs": size_h(storage.get("logs", 0)),
             "static": size_h(storage.get("static", 0)),
             "uploads": size_h(storage.get("uploads", 0))}
        if resource.get("error"):
            resource_html = ('<section class="panel"><h2>资源监控 <span class="adm-hint">CPU / 内存 / 负载</span></h2>'
                             '<p class="err">%s</p></section>' % esc(resource["error"]))
        else:
            cpu_pct = float(resource.get("cpu") or 0)
            mem_pct = float(resource.get("mem_pct") or 0)
            resource_html = """<section class="panel">
  <h2>资源监控 <span class="adm-hint">CPU / 内存 / 负载</span></h2>
  <p class="meta">整机负载：1 分钟 <b>%(l1).2f</b> ｜ 5 分钟 <b>%(l5).2f</b> ｜ 15 分钟 <b>%(l15).2f</b>。
    CPU 与内存为整机口径，不是单个博客进程。</p>
  <p class="meta">CPU 使用率：<b>%(cpu).1f%%</b></p>
  <div class="storage-bar"><i style="width:%(cpu_bar).1f%%"></i></div>
  <p class="meta">内存：已用 <b>%(mu)s</b> ／ 总 <b>%(mt)s</b> ／ 可用 <b>%(ma)s</b>（占用 %(mpct).1f%%）。</p>
  <div class="storage-bar"><i style="width:%(mem_bar).1f%%"></i></div>
  <div class="sys-grid">
    <div class="sys-kv"><span>整机进程数</span><b>%(procs)d</b></div>
    <div class="sys-kv"><span>博客进程数</span><b>%(app_procs)d</b></div>
    <div class="sys-kv"><span>博客内存</span><b>%(app_rss)s</b></div>
    <div class="sys-kv"><span>应用 PID</span><b>%(pid)s</b></div>
  </div>
  <p class="meta">数据来自 <code>/proc/stat</code>、<code>/proc/meminfo</code>、<code>/proc/loadavg</code>；
    刷新本页即可重新采样。</p>
</section>""" % {
                "l1": float(resource.get("load1") or 0),
                "l5": float(resource.get("load5") or 0),
                "l15": float(resource.get("load15") or 0),
                "cpu": cpu_pct, "cpu_bar": max(0.0, min(100.0, cpu_pct)),
                "mu": size_h(resource.get("mem_used", 0)),
                "mt": size_h(resource.get("mem_total", 0)),
                "ma": size_h(resource.get("mem_avail", 0)),
                "mpct": mem_pct, "mem_bar": max(0.0, min(100.0, mem_pct)),
                "procs": int(resource.get("procs") or 0),
                "app_procs": int(resource.get("app_procs") or 0),
                "app_rss": size_h(resource.get("app_rss", 0)),
                "pid": (svc_info.get("pid") or "—")}
        active_mode = ACTIVE_RUNTIME.get("mode") or "thread"
        active_workers = int(ACTIVE_RUNTIME.get("workers") or 1)
        active_label = "多进程" if active_mode == "process" else "单进程多线程"
        req_mode = runtime.get("requested_mode") or "thread"
        req_label = "多进程" if req_mode == "process" else "单进程多线程"
        mode_opts = ('<option value="thread"%s>单进程多线程（默认，兼容性最好）</option>'
                     '<option value="process"%s>多进程 + 多线程（高并发）</option>') % (
            " selected" if req_mode == "thread" else "",
            " selected" if req_mode == "process" else "")
        runtime_notes = []
        if runtime.get("env_mode") or runtime.get("env_workers"):
            runtime_notes.append('<p class="meta">当前由环境变量 <code>MYBLOG_MODE</code> / '
                                 '<code>MYBLOG_WORKERS</code> 固定，页面保存的配置不会覆盖环境变量。</p>')
        if req_mode == "process" and not runtime.get("process_supported"):
            runtime_notes.append('<p class="err">当前系统不支持 fork / SO_REUSEPORT，'
                                 '多进程配置会回退为单进程多线程；生产 Linux 可用。</p>')
        if (active_mode != req_mode or
                (req_mode == "process" and active_workers != int(runtime.get("workers") or 4))):
            runtime_notes.append('<p class="err">配置已保存但尚未生效：当前实际运行 <b>%s</b>'
                                 '%s；点下方「重启服务」后切换。</p>'
                                 % (active_label, ("（%d 个 worker）" % active_workers)
                                    if active_mode == "process" else ""))
        runtime_html = """<section class="panel">
  <h2>运行模式与并发 <span class="adm-hint">多进程 / 多线程</span></h2>
  <p class="meta">当前实际运行：<b>%s</b>%s ｜ 保存的配置：<b>%s</b>%s。</p>
  <p class="meta">多进程模式下会启动多个独立 worker，每个 worker 仍启用多线程处理连接；
    适合并发较高的访问。进程数建议从 2–4 开始，按 CPU 核数和内存调整。</p>
  <form method="post" action="/admin/system/mode" class="form">
    <label>运行模式<select name="mode">%s</select></label>
    <label>进程数（2–8，仅多进程模式生效）
      <input type="number" name="workers" min="2" max="8" value="%d" required></label>
    <button class="btn" type="submit">保存运行模式</button>
  </form>
  %s
  <p class="meta">保存后写入站点数据库，必须重启服务才会切换；重启会短暂中断访问，登录会话按有效期保留。</p>
</section>""" % (
            esc(active_label),
            ("（%d 个 worker）" % active_workers) if active_mode == "process" else "",
            esc(req_label),
            ("（%d 个 worker）" % int(runtime.get("requested_workers") or 4))
            if req_mode == "process" else "",
            mode_opts, int(runtime.get("requested_workers") or 4),
            "".join(runtime_notes))
        port_note = ""
        if env_port:
            port_note += ('<p class="meta">当前端口由环境变量 <code>MYBLOG_PORT</code> 固定；'
                          '移除该环境变量并重启后，端口文件才会生效。</p>')
        if pending_port:
            port_note += ('<p class="err">端口文件已保存为 <b>%d</b>，但当前进程仍监听 <b>%d</b>；'
                          '点「重启服务」后生效。</p>' % (saved_port, PORT))
        system_base = """%s<section class="panel">
  <h2>存储空间 <span class="adm-hint">根分区容量</span></h2>
  %s
  %s
  <form method="post" action="/admin/system/expand" class="inline-form"
    onsubmit="return confirm('扩容会修改根分区和文件系统，可能短暂占用磁盘 IO；确定执行？')">
    <button class="mini" type="submit">检测并扩容文件系统</button>
  </form>
  <p class="meta">扩容顺序：先在云主机控制台把云盘容量调大，再回本页点「检测并扩容」。站内只负责 growpart + resize2fs，不调用云厂商接口。</p>
</section>
<section class="panel">
  <h2>访问端口与服务</h2>
  <p class="meta">当前进程监听 <b>0.0.0.0:%d</b> ｜ systemd 状态：<b>%s</b> ｜ 应用 PID：<b>%d</b>。</p>
  %s
  <form method="post" action="/admin/system/port" class="form">
    <label>新的访问端口（1–65535）
      <input type="number" name="port" min="1" max="65535" value="%d" required></label>
    <button class="btn" type="submit">保存端口</button>
  </form>
  <p class="meta">保存只写端口文件 <code>%s</code>，不会立即重启；点下面的「重启服务」才会按新端口启动。
    改端口后还要放行云安全组 / 服务器防火墙，否则外网无法访问。</p>
  <form method="post" action="/admin/system/restart" class="inline-form"
    onsubmit="return confirm('重启服务会短暂中断访问；登录会话按有效期保留。确定重启？')">
    <button class="btn danger" type="submit">重启服务</button>
  </form>
  <p class="meta">重启后如果改过端口，请访问新端口；当前端口 %d。</p>
</section>""" % (service_html, storage_html_body, disk_note, PORT, svc_cn, os.getpid(),
               (port_note or '<p class="meta">端口改动未保存。</p>'),
               (saved_port or PORT), esc(os.path.relpath(PORT_FILE, BASE_DIR)), PORT)
        system_html = runtime_html + resource_html + system_base
        autotag_html = ('<form method="post" action="/admin/autotag" class="inline-form" '
                        'onsubmit="return confirm(\'将根据标题和正文给没有标签的文章补充标签，已有标签文章不覆盖，确定继续？\')">'
                        '<button class="mini" type="submit">按内容补标签</button></form>'
                        if is_admin else "")
        grant_tools = ""
        if is_admin:
            grant_opts = "".join(
                '<option value="%d">%s（%s）</option>' % (
                    int(u["id"]), esc(u["username"]),
                    esc(ROLE_CN.get(u["role"], u["role"])))
                for u in list_users() if int(u["enabled"] or 0))
            grant_tools = (
                '<label class="chk">授权给<select name="grant_user" form="postBatchForm" '
                'aria-label="批量授权目标账号"><option value="">选择账号</option>%s</select></label>'
                '<button class="mini" type="submit" name="action" value="grant" '
                'form="postBatchForm">批量授权</button>') % grant_opts
        batch_form = (
            '<form method="post" action="/admin/posts/batch" id="postBatchForm">'
            '<input type="hidden" name="status" value="%s">'
            '<input type="hidden" name="q" value="%s">'
            '</form>'
            '<div class="adm-toolbar adm-batch">'
            '<label class="chk"><input type="checkbox" id="postAll"> 全选本页</label>'
            '<button class="mini" type="submit" name="action" value="publish" form="postBatchForm">批量上架</button>'
            '<button class="mini danger" type="submit" name="action" value="unpublish" form="postBatchForm">批量下架</button>'
            + grant_tools +
            '<span class="meta">已选 <b id="postSelN">0</b> 篇</span>'
            '</div>'
            '<script>(function(){var f=document.getElementById("postBatchForm");'
            'if(!f)return;var all=document.getElementById("postAll");'
            'var n=document.getElementById("postSelN");var g=f.elements["grant_user"];'
            'function boxes(){return document.querySelectorAll(\'input[name="ids"][form="postBatchForm"]\');}'
            'function sync(){var b=boxes(),c=0;for(var i=0;i<b.length;i++){if(b[i].checked)c++;}'
            'if(n)n.textContent=c;if(all){all.checked=b.length>0&&c===b.length;'
            'all.indeterminate=c>0&&c<b.length;}}'
            'if(all)all.onclick=function(){var b=boxes();for(var i=0;i<b.length;i++){b[i].checked=all.checked;}sync();};'
            'document.addEventListener("change",function(e){if(e.target&&(e.target.name==="ids"||e.target.name==="grant_user"))sync();});sync();'
            'f.addEventListener("submit",function(e){var b=boxes(),c=0;for(var i=0;i<b.length;i++){if(b[i].checked)c++;}'
            'if(!c){e.preventDefault();alert("请先勾选要处理的文章");return;}'
            'var act=e.submitter?e.submitter.value:"";'
            'if(act==="grant"){if(!g||!g.value){e.preventDefault();alert("请先选择授权目标账号");return;}'
            'if(!confirm("确定把选中的 "+c+" 篇文章共享授权给 "+g.options[g.selectedIndex].text+"？"))e.preventDefault();return;}'
            'if(!confirm("确定批量处理选中的 "+c+" 篇文章？"))e.preventDefault();});})();</script>') % (
                esc(statusf), esc(kw))
        posts_html = """<section class="panel">
  <h2>文章列表 <span class="adm-hint">共 %d 篇%s</span></h2>
  <div class="adm-toolbar">
    %s
    <a class="mini" href="/admin/import">导入外部文章</a>
    <a class="mini" href="/admin/grant">整账号授权</a>
    %s
  </div>
  %s
  %s
  <div class="adm-table">
  <table class="tbl post-tbl">
    <tr><th class="pick"></th><th>ID</th><th>标题</th><th>分类</th><th>作者</th><th>日期</th><th>状态</th><th>操作</th></tr>
    %s
  </table>
  </div>
  %s
</section>""" % (total_all, match_note, search_html, autotag_html, status_html, batch_form, rows, pager)
        security_html = """<section class="panel">
  <h2>账号安全</h2>
  <p class="meta">修改当前账号密码；成功后其他已登录会话立即失效。</p>
  <form method="post" action="/admin/password" class="form">
    <div class="formrow">
      <label>当前密码<input type="password" name="old_password" required></label>
      <label>新密码（至少 8 位）<input type="password" name="new_password" required minlength="8"></label>
      <label>确认新密码<input type="password" name="new_password2" required></label>
      <button class="btn" type="submit">修改密码</button>
    </div>
  </form>
</section>"""

        if is_admin:
            ac = access_counts()
            tiles = [
                ("文章", len(posts), "篇", "/admin?tab=posts"),
                ("待审核", pend_n, "篇", "/admin?tab=posts"),
                ("待处理反馈", fb_open, "条", "/admin/feedback"),
                ("留言", gb_n, "条", "/admin/guestbook"),
                ("待审友链", la_pending, "条", "/admin/link-apps"),
                ("今日访问", ac["today"], "次", "/admin/access"),
                ("独立 IP", ac["uniq"], "个", "/admin/access"),
                ("累计拦截", ac["blocked"], "次", "/admin/access"),
            ]
            stats_html = "".join(
                '<a class="adm-stat" href="%s"><span class="k">%s</span>'
                '<b>%d</b><i>%s</i></a>' % (u, esc(k), v, esc(u2))
                for k, v, u2, u in tiles)
            recent = "".join(
                '<a class="adm-li" href="/post/%d"><span class="t">%s</span>'
                '<span class="m">%s ｜ %s%s</span></a>' % (
                    p["id"], esc(p["title"]), esc((p["created_at"] or "")[:10]),
                    esc(p["category"] or DEFAULT_CAT),
                    ' <em class="pending">待审核</em>' if int(p["pending_review"] or 0) else "")
                for p in posts[:6])
            recent = recent or '<p class="empty">还没有文章</p>'
            review_mode_cn = {"off": "关闭", "all": "全部编辑", "specific": "指定人员"}.get(
                st.get("review_mode") or "off", "关闭")
            meta_rows = [
                ("默认主题", THEME_CN.get(st.get("default_theme"), "深色")),
                ("每页文章", "%d 篇" % page_size(st)),
                ("列表版式", "双列" if list_cols(st) == "2" else "单列"),
                ("投稿审核", review_mode_cn),
                ("反馈入口", "开启" if feedback_on(st) else "关闭"),
                ("访问策略", "记录中" if st.get("access_on", "1") == "1" else "已关闭"),
                ("磁盘占用", "%s / %s" % (
                    size_h(storage.get("used", 0)), size_h(storage.get("total", 0)))),
            ]
            meta_html = "".join('<div class="adm-kv"><span>%s</span><b>%s</b></div>'
                                % (esc(k), esc(v2)) for k, v2 in meta_rows)
            overview = """<section class="adm-stats">%s</section>
<div class="adm-cols">
  <section class="panel">
    <h2>最近更新</h2>
    <div class="adm-list">%s</div>
    <a class="mini" href="/admin?tab=posts">查看全部文章</a>
  </section>
  <section class="panel">
    <h2>快捷操作</h2>
    <div class="adm-quick">
      <a class="btn" href="/admin/post">写新文章</a>
      <a class="mini" href="/admin/import">导入文章</a>
      <a class="mini" href="/admin/access">访问统计</a>
      <a class="mini" href="/admin/feedback">反馈列表</a>
      <a class="mini" href="/admin?tab=backup">下载备份</a>
      <a class="mini" href="/admin/manual">部署手册</a>
    </div>
    <h2 style="margin-top:22px">站点概况</h2>
    <div class="adm-kvs">%s</div>
  </section>
</div>""" % (stats_html, recent, meta_html)
        else:
            overview = ""

        tab = (tab or "").strip()
        if not is_admin:
            tab = "posts"
        if tab not in ("overview", "posts", "settings", "system", "logs", "backup"):
            tab = "overview"
        content = {
            "overview": overview,
            "posts": posts_html,
            "settings": settings_html,
            "system": system_html if is_admin else "",
            "logs": logs_html,
            "backup": backup_html + security_html,
        }[tab]
        titles = {"overview": ("概览", "今天站点跑得怎么样，一眼看完"),
                  "posts": ("文章管理", "共 %d 篇文章；支持搜索、编辑、下载项与审核" % len(posts)),
                  "settings": ("站点设置", "站点信息、联系方式、主题、分页与审核策略"),
                  "system": ("系统与服务", "存储空间、访问端口、服务重启与根分区扩容"),
                  "logs": ("运行日志", "应用日志级别、轮转与空间上限"),
                  "backup": ("备份与迁移", "整站一键迁移包、文章 JSON 导出导入，以及当前账号密码")}
        title, sub = titles[tab]
        actions = {
            "posts": '<a class="btn" href="/admin/post">写新文章</a>',
            "backup": '<a class="mini" href="/admin/backup">下载整站备份</a>',
        }.get(tab, "")
        self.send_admin(s, title, content, active=tab if is_admin else "posts",
                        sub=sub, actions=actions, msg=msg,
                        badges={"pend": pend_n, "fb": fb_open, "la": la_pending})

    def page_manual(self):
        st = get_settings()
        admin_link = ('<p class="back">%s：<a href="/admin/manual">%s</a></p>' % (
            tr("管理员", "Admin"), tr("部署与运维手册", "Deployment & operations manual"))
                      if self.is_admin_session() else "")
        body = ('<article class="post manual"><div class="content">%s</div>%s</article>'
                % (md_to_html(MANUAL_MD), admin_link))
        self.send_html(layout(tr("使用手册", "Manual"), body, st, active="manual",
                              admin_entry=self.is_admin_session()))

    def page_deploy_manual(self, s):
        st = get_settings()
        body = ('<article class="post manual"><div class="content">%s</div>'
                '<p class="back"><a href="/admin">返回管理后台</a> ｜ '
                '<a href="/manual" target="_blank">使用手册（公开）</a></p></article>'
                % md_to_html(DEPLOY_MD))
        self.send_admin(s, "部署与运维手册", body, active="manual",
                        sub="服务器部署、迁移、备份与排障全过程")

    def page_feedback(self, ok, err):
        st = get_settings()
        if not feedback_on(st):
            return self.redirect("/")
        note = ('<div class="flash">%s</div>' % tr("已收到你的反馈，谢谢你！", "Thanks — your feedback has been received!")
                if ok else ('<div class="flash bad">%s</div>' % esc(err) if err else ""))
        body = """<article class="post wrap-narrow">
<h1>%(title)s</h1>
<p class="meta">%(intro)s</p>
%(note)s
<section class="panel">
<form method="post" action="/feedback" class="form fb-page">%(fields)s</form>
</section>
<p class="back"><a href="/">%(back)s</a></p>
</article>""" % {
            "title": tr("反馈建议", "Feedback"),
            "intro": tr("对内容、功能或访问体验有想法，都可以写在这里。每条都会进入站长后台，逐条处理。",
                        "Tell us what you think about the content, features or experience. Every message goes to the site owner."),
            "note": note,
            "back": tr("返回首页", "Back to home"),
            "fields": feedback_fields(tr("提交反馈", "Submit feedback")),
        }
        self.send_html(layout(tr("反馈建议", "Feedback"), body, st, active="feedback",
                              admin_entry=self.is_admin_session()))

    def page_guestbook(self, ok, err):
        st = get_settings()
        if not guestbook_on(st):
            return self.redirect("/")
        ok = (ok or "").strip()
        err = (err or "").strip()
        note = ('<div class="flash">%s</div>' % esc(tr("留言已发布，谢谢你！", "Your message has been posted."))
                if ok else ('<div class="flash bad">%s</div>' % esc(err) if err else ""))
        c = conn()
        rows = c.execute("SELECT * FROM guestbook WHERE visible=1"
                         " ORDER BY id DESC LIMIT 60").fetchall()
        total = c.execute("SELECT COUNT(*) AS n FROM guestbook WHERE visible=1").fetchone()["n"]
        c.close()
        items = []
        for g in rows:
            name = (g["name"] or "").strip() or tr("匿名访客", "Anonymous")
            items.append(
                '<div class="gb-item"><span class="gb-ava">%s</span>'
                '<div class="gb-main"><div class="gb-top"><b>%s</b><time>%s</time></div>'
                '<p class="gb-text">%s</p></div></div>' % (
                    esc(name[0].upper()), esc(name), esc((g["created_at"] or "")[:16]),
                    esc(g["content"] or "")))
        list_html = "".join(items) or ('<p class="empty">%s</p>' % tr(
            "还没有留言，来坐第一排吧。", "No messages yet — be the first to leave one."))
        form_html = ('<form method="post" action="/guestbook" class="form gb-form">'
                     '<div class="formrow">'
                     '<label>%s<input name="name" maxlength="30" required placeholder="%s"></label>'
                     '<label>%s<input name="contact" maxlength="80" placeholder="%s"></label>'
                     '</div>'
                     '<label>%s<textarea name="content" rows="5" maxlength="500" required '
                     'placeholder="%s"></textarea></label>'
                     '<button class="btn" type="submit">%s</button>'
                     '<p class="meta">%s</p></form>') % (
            esc(tr("昵称", "Name")), esc(tr("怎么称呼你？", "How should we call you?")),
            esc(tr("联系方式（选填）", "Contact (optional)")),
            esc(tr("邮箱 / QQ / 微信，仅站长可见", "Email / QQ / WeChat, visible to the owner only")),
            esc(tr("留言内容", "Message")),
            esc(tr("写下问题、建议或想说的话（500 字以内）",
                   "Leave a question, suggestion or note (max 500 chars)")),
            esc(tr("发布留言", "Post message")),
            esc(tr("留言公开展示；联系方式只给站长看，不会出现在页面上。",
                   "Messages are public; contact details are visible only to the site owner.")))
        body = ('<article class="post wrap-narrow">'
                '<h1>%s</h1><p class="meta">%s</p>%s'
                '<section class="panel">%s</section>'
                '<section class="gb-list"><div class="gb-head"><h2>%s</h2><span>%s</span></div>%s</section>'
                '<p class="back"><a href="/">%s</a></p></article>') % (
            esc(tr("留言板", "Guestbook")),
            esc(tr("可以聊技术，也可以随便说说；留言会公开显示，请勿留隐私信息。",
                   "Talk tech or just say hi. Messages are public — please don’t post private details.")),
            note, form_html,
            esc(tr("最近留言", "Recent messages")),
            esc(tr("共 %d 条", "%d messages") % total),
            list_html, esc(tr("返回首页", "Back to home")))
        self.send_html(layout(tr("留言板", "Guestbook"), body, st, active="guestbook",
                              admin_entry=self.is_admin_session()))

    def page_apply_link(self, ok, err):
        st = get_settings()
        if not link_apply_on(st):
            return self.redirect("/")
        ok = (ok or "").strip()
        err = (err or "").strip()
        note = ('<div class="flash">%s</div>' % esc(tr(
            "申请已提交，站长审核通过后会出现在右上角友链里。",
            "Request received. It will appear in the Links menu after review."))
                if ok else ('<div class="flash bad">%s</div>' % esc(err) if err else ""))
        form_html = ('<form method="post" action="/apply-link" class="form">'
                     '<div class="formrow">'
                     '<label>%s<input name="name" maxlength="40" required placeholder="%s"></label>'
                     '<label>%s<input name="url" maxlength="120" required placeholder="%s"></label>'
                     '</div>'
                     '<label>%s<input name="logo" maxlength="200" placeholder="%s"></label>'
                     '<label>%s<textarea name="note" rows="3" maxlength="120" placeholder="%s"></textarea></label>'
                     '<label>%s<input name="contact" maxlength="80" placeholder="%s"></label>'
                     '<button class="btn" type="submit">%s</button>'
                     '<p class="meta">%s</p></form>') % (
            esc(tr("网站名称", "Site name")), esc(tr("例如：Song 的博客", "e.g. Song's blog")),
            esc(tr("网站地址", "Site URL")), esc(tr("只收 http / https 链接", "http / https only")),
            esc(tr("Logo 图片地址（选填）", "Logo image URL (optional)")),
            esc(tr("https://… 或留空，留空用首字母色块", "https://… or leave blank")),
            esc(tr("站点简介（选填）", "Short description (optional)")),
            esc(tr("一两句话介绍你的站点", "One or two lines about your site")),
            esc(tr("联系方式（选填）", "Contact (optional)")),
            esc(tr("邮箱 / QQ / 微信，仅站长可见", "Email / QQ / WeChat, visible to the owner only")),
            esc(tr("提交友链申请", "Submit request")),
            esc(tr("提交后进入后台审核；通过后自动加入右上角「友链」下拉。",
                   "Requests are reviewed in the admin panel; approved links join the Links menu.")))
        body = ('<article class="post wrap-narrow">'
                '<h1>%s</h1><p class="meta">%s</p>%s'
                '<section class="panel">%s</section>'
                '<p class="back"><a href="/">%s</a> ｜ <a href="/guestbook">%s</a></p></article>') % (
            esc(tr("友链申请", "Link request")),
            esc(tr("欢迎交换友链。请先确认本站已加入你的友链，再提交下面的信息。",
                   "Link exchange welcome. Please add this site to your links first, then submit the form.")),
            note, form_html, esc(tr("返回首页", "Back to home")), esc(tr("去留言板", "Guestbook")))
        self.send_html(layout(tr("友链申请", "Link request"), body, st, active="apply",
                              admin_entry=self.is_admin_session()))

    def page_friends(self, s, msg, edit_id):
        st = get_settings()
        allf = friends_all(False)
        editing = None
        if edit_id:
            try:
                c = conn()
                editing = c.execute("SELECT * FROM friends WHERE id=?", (int(edit_id),)).fetchone()
                c.close()
            except (TypeError, ValueError):
                editing = None
        ev = dict(editing) if editing else {"id": "", "name": "", "url": "", "logo": "",
                                           "note": "", "sort": 0, "enabled": 1}
        on = sum(1 for f in allf if int(f["enabled"] or 0))
        rows = []
        for f in allf:
            url = norm_url(f["url"])
            state = ('<span class="on">显示中</span>' if int(f["enabled"] or 0)
                     else '<span class="off">已隐藏</span>')
            rows.append(
                '<tr><td>%s</td><td>%s</td><td><b>%s</b></td><td class="urlcell">%s</td>'
                '<td>%s</td><td>%s</td><td class="ops">'
                '<a class="mini" href="/admin/friends?edit=%d">编辑</a>'
                '<form method="post" action="/admin/friend/toggle" class="inline">'
                '<input type="hidden" name="id" value="%d"><button class="mini">%s</button></form>'
                '<form method="post" action="/admin/friend/delete" onsubmit="return confirm(\'删除这条友链？\')">'
                '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button></form>'
                '</td></tr>' % (
                    esc(f["sort"]), friend_logo_html(f), esc(f["name"]),
                    ('<a href="%s" target="_blank" rel="noopener">%s</a>' % (esc(url), esc(url)))
                    if url else '<span class="off">未填写</span>',
                    esc(f["note"] or ""), state,
                    f["id"], f["id"],
                    "隐藏" if int(f["enabled"] or 0) else "显示",
                    f["id"]))
        body = """<section class="panel">
<h2>友情链接（页脚文字链接）</h2>
<p class="meta">共 %(total)d 条，其中 %(on)d 条显示中。显示中的友链会出现在每页页脚的文字友链里（名称 + 链接），
同时在页脚保留一行文字版；隐藏的不影响前台。</p>
<table class="tbl">
  <tr><th>排序</th><th>Logo</th><th>网站名称</th><th>网址</th><th>备注</th><th>状态</th><th>操作</th></tr>
  %(rows)s
</table>
<p class="meta">排序值小的靠前；不填按添加顺序。前台按「排序 → ID」展示。</p>
</section>
<section class="panel">
<h2>%(head)s</h2>
<form method="post" action="/admin/friend/save" class="form" enctype="multipart/form-data">
  <input type="hidden" name="id" value="%(id)s">
  <label>网站名称<input name="name" value="%(name)s" required placeholder="例如：Song 的博客"></label>
  <label>网址<input name="url" value="%(url)s" placeholder="https://songxwn.com/"></label>
  <label>Logo 图片地址<input name="logo" value="%(logo)s" placeholder="https://xxx.com/logo.png 或 /static/logo.png（留空用首字母色块）"></label>
  <label>或直接上传 Logo<input type="file" name="logo_file"
    accept="image/png,image/jpeg,image/gif,image/webp"></label>
  <label>备注<input name="note" value="%(note)s" placeholder="一句话介绍，显示在名称下方；留空自动显示域名"></label>
  <label>排序<input name="sort" value="%(sort)s" type="number"></label>
  <label class="chk"><input type="checkbox" name="enabled" value="1" %(chk)s> 在前台显示（页脚友链）</label>
  <button class="btn" type="submit">保存友链</button>
  <a class="mini" href="/admin/friends">清空表单</a>
</form>
<p class="meta">点击「选择文件」即可在浏览器上传 PNG / JPG / GIF / WebP（≤2MB），保存后自动写入 <b>/static/uploads/</b>，
不需要登录服务器；也可以继续填任意图片外链（建议 64×64 的正方形 PNG／SVG）。图片挂了会自动退回「首字母色块」，不会出现破图。</p>
</section>""" % {
            "total": len(allf), "on": on,
            "head": "编辑友链" if editing else "新增友链",
            "id": esc(ev["id"]), "name": esc(ev["name"]), "url": esc(ev["url"]),
            "logo": esc(ev["logo"]), "note": esc(ev["note"]), "sort": esc(ev["sort"]),
            "chk": "checked" if int(ev.get("enabled") or 0) else "",
            "rows": "".join(rows) or '<tr><td colspan="7">还没有友链，先加一条</td></tr>',
        }
        self.send_admin(s, "友情链接", body, active="friends", msg=msg,
                        sub="页脚文字友链；Logo 留空自动用首字母色块")

    def page_feedback_admin(self, s, msg, only):
        st = get_settings()
        c = conn()
        alln = c.execute("SELECT COUNT(*) AS n FROM feedback").fetchone()["n"]
        openn = c.execute("SELECT COUNT(*) AS n FROM feedback WHERE handled=0").fetchone()["n"]
        sql = "SELECT * FROM feedback"
        if only == "open":
            sql += " WHERE handled=0"
        sql += " ORDER BY handled, id DESC LIMIT 200"
        rows_data = c.execute(sql).fetchall()
        c.close()
        rows = []
        for f in rows_data:
            handled = int(f["handled"] or 0)
            state = '<span class="on">已处理</span>' if handled else '<span class="pending">待处理</span>'
            act = "open" if handled else "done"
            btn = "标记未处理" if handled else "标记已处理"
            contact = esc(f["contact"] or "") or '<span class="off">未留下</span>'
            rows.append(
                '<tr><td>%s</td><td><span class="fbk-tag k-%s">%s</span></td>'
                '<td class="fbcell"><div class="fbtext">%s</div>'
                '<p class="fbmeta">来自 %s ｜ %s ｜ %s</p></td>'
                '<td class="fbcontact">%s</td>'
                '<td class="ops">'
                '<form method="post" action="/admin/feedback/handle" class="inline">'
                '<input type="hidden" name="id" value="%d"><input type="hidden" name="act" value="%s">'
                '<button class="mini">%s</button></form>'
                '<form method="post" action="/admin/feedback/delete" onsubmit="return confirm(\'删除这条反馈？\')">'
                '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button></form>'
                '</td></tr>' % (
                    state, esc(f["kind"]), esc(FEEDBACK_CN.get(f["kind"], f["kind"])),
                    esc(f["content"]), esc(f["page"] or "-"), esc(f["created_at"] or ""),
                    esc(f["ip"] or "-"), contact,
                    f["id"], act, btn, f["id"]))
        tabs = ('<div class="adm-chips"><a href="/admin/feedback" class="%s">全部 %d</a>'
                '<a href="/admin/feedback?only=open" class="%s">待处理 %d</a></div>' % (
                    "on" if only != "open" else "", alln,
                    "on" if only == "open" else "", openn))
        body = """<section class="panel">
<h2>反馈列表 <a class="btn" href="/feedback" target="_blank">打开前台反馈页</a></h2>
<p class="meta">访客通过右侧悬浮的「反馈建议」页签提交；按时间倒序显示最近 200 条，已处理的排到后面。</p>
%(tabs)s
<div class="adm-table">
<table class="tbl fb-tbl">
  <tr><th>状态</th><th>类型</th><th>内容</th><th>联系方式</th><th>操作</th></tr>
  %(rows)s
</table>
</div>
</section>""" % {
            "tabs": tabs,
            "rows": "".join(rows) or '<tr><td colspan="5">还没有收到反馈</td></tr>',
        }
        self.send_admin(s, "反馈建议", body, active="feedback", msg=msg,
                        sub="待处理 %d 条 ｜ 累计 %d 条" % (openn, alln),
                        badges={"fb": openn})

    def page_guestbook_admin(self, s, msg, only):
        st = get_settings()
        c = conn()
        alln = c.execute("SELECT COUNT(*) AS n FROM guestbook").fetchone()["n"]
        hiddenn = c.execute("SELECT COUNT(*) AS n FROM guestbook WHERE visible=0").fetchone()["n"]
        sql = "SELECT * FROM guestbook"
        if only == "hidden":
            sql += " WHERE visible=0"
        sql += " ORDER BY id DESC LIMIT 200"
        rows_data = c.execute(sql).fetchall()
        c.close()
        rows = []
        for g in rows_data:
            visible = int(g["visible"] or 0)
            state = '<span class="on">显示中</span>' if visible else '<span class="off">已隐藏</span>'
            act = "hide" if visible else "show"
            btn = "隐藏" if visible else "显示"
            contact = esc(g["contact"] or "") or '<span class="off">未留下</span>'
            rows.append(
                '<tr><td>%s</td><td><b>%s</b></td>'
                '<td class="fbcell"><div class="fbtext">%s</div>'
                '<p class="fbmeta">%s ｜ %s</p></td>'
                '<td class="fbcontact">%s</td><td class="ops">'
                '<form method="post" action="/admin/guestbook/toggle" class="inline">'
                '<input type="hidden" name="id" value="%d"><input type="hidden" name="act" value="%s">'
                '<button class="mini">%s</button></form>'
                '<form method="post" action="/admin/guestbook/delete" '
                'onsubmit="return confirm(\'删除这条留言？\')">'
                '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button>'
                '</form></td></tr>' % (
                    state, esc(g["name"] or "匿名访客"), esc(g["content"] or ""),
                    esc(g["ip"] or "-"), esc((g["created_at"] or "")[:16]),
                    contact, g["id"], act, btn, g["id"]))
        tabs = ('<div class="adm-chips"><a href="/admin/guestbook" class="%s">全部 %d</a>'
                '<a href="/admin/guestbook?only=hidden" class="%s">已隐藏 %d</a></div>' % (
                    "on" if only != "hidden" else "", alln,
                    "on" if only == "hidden" else "", hiddenn))
        body = """<section class="panel">
<h2>留言板 <a class="btn" href="/guestbook" target="_blank">打开前台留言板</a></h2>
<p class="meta">访客留言默认公开展示；这里可以隐藏或删除。按时间倒序显示最近 200 条，联系方式只有后台能看到。</p>
%(tabs)s
<div class="adm-table">
<table class="tbl gb-tbl">
  <tr><th>状态</th><th>昵称</th><th>留言</th><th>联系方式</th><th>操作</th></tr>
  %(rows)s
</table>
</div>
</section>""" % {
            "tabs": tabs,
            "rows": "".join(rows) or '<tr><td colspan="5">还没有收到留言</td></tr>',
        }
        self.send_admin(s, "留言板", body, active="guestbook", msg=msg,
                        sub="共 %d 条 ｜ 已隐藏 %d 条" % (alln, hiddenn))

    def page_link_apps_admin(self, s, msg, statusf):
        st = get_settings()
        statusf = statusf if statusf in ("pending", "approved", "rejected") else "all"
        c = conn()
        counts = {r["status"]: r["n"] for r in c.execute(
            "SELECT status, COUNT(*) AS n FROM link_apps GROUP BY status")}
        alln = sum(counts.values())
        sql = "SELECT * FROM link_apps"
        if statusf != "all":
            sql += " WHERE status=?"
        sql += " ORDER BY CASE status WHEN 'pending' THEN 0 WHEN 'approved' THEN 1 ELSE 2 END, id DESC"
        rows_data = c.execute(sql, (statusf,) if statusf != "all" else ()).fetchall()
        c.close()
        labels = {"pending": ("待审核", "pending"), "approved": ("已通过", "on"),
                  "rejected": ("已拒绝", "off")}
        rows = []
        for a in rows_data:
            state = '<span class="%s">%s</span>' % (
                labels.get(a["status"], ("待审核", "pending"))[1],
                labels.get(a["status"], ("待审核", "pending"))[0])
            url = norm_url(a["url"])
            link = ('<a href="%s" target="_blank" rel="noopener">%s</a>'
                    % (esc(url), esc(a["url"]))) if url else esc(a["url"])
            note = esc(a["note"] or "") or '<span class="off">未填写</span>'
            contact = esc(a["contact"] or "") or '<span class="off">未留下</span>'
            ops = []
            if a["status"] != "approved":
                ops.append('<form method="post" action="/admin/link-app/act" class="inline">'
                           '<input type="hidden" name="id" value="%d">'
                           '<input type="hidden" name="act" value="approve">'
                           '<button class="mini">通过</button></form>' % a["id"])
            if a["status"] == "pending":
                ops.append('<form method="post" action="/admin/link-app/act" class="inline">'
                           '<input type="hidden" name="id" value="%d">'
                           '<input type="hidden" name="act" value="reject">'
                           '<button class="mini">拒绝</button></form>' % a["id"])
            ops.append('<form method="post" action="/admin/link-app/delete" '
                       'onsubmit="return confirm(\'删除这条友链申请？\')">'
                       '<input type="hidden" name="id" value="%d">'
                       '<button class="mini danger">删除</button></form>' % a["id"])
            rows.append(
                '<tr><td>%s</td><td><b>%s</b><p class="fbmeta">%s</p></td>'
                '<td class="urlcell">%s</td><td class="fbcell">%s'
                '<p class="fbmeta">%s ｜ %s</p></td>'
                '<td class="fbcontact">%s</td><td class="ops">%s</td></tr>' % (
                    state, esc(a["name"] or ""), link, esc((a["created_at"] or "")[:16]),
                    note, esc(a["ip"] or "-"), esc((a["ua"] or "-")[:28]),
                    contact, "".join(ops)))
        tabs = ('<div class="adm-chips">'
                '<a href="/admin/link-apps" class="%s">全部 %d</a>'
                '<a href="/admin/link-apps?status=pending" class="%s">待审核 %d</a>'
                '<a href="/admin/link-apps?status=approved" class="%s">已通过 %d</a>'
                '<a href="/admin/link-apps?status=rejected" class="%s">已拒绝 %d</a></div>' % (
                    "on" if statusf == "all" else "", alln,
                    "on" if statusf == "pending" else "", counts.get("pending", 0),
                    "on" if statusf == "approved" else "", counts.get("approved", 0),
                    "on" if statusf == "rejected" else "", counts.get("rejected", 0)))
        body = """<section class="panel">
<h2>友链申请 <a class="btn" href="/apply-link" target="_blank">打开前台申请页</a></h2>
<p class="meta">「通过」会自动加入右上角「友链」下拉；如果网址已经在友链里，只恢复显示、不重复添加。</p>
%(tabs)s
<div class="adm-table">
<table class="tbl link-tbl">
  <tr><th>状态</th><th>网站</th><th>申请时间</th><th>简介 / 来源</th><th>联系方式</th><th>操作</th></tr>
  %(rows)s
</table>
</div>
</section>""" % {
            "tabs": tabs,
            "rows": "".join(rows) or '<tr><td colspan="6">还没有收到友链申请</td></tr>',
        }
        self.send_admin(s, "友链申请", body, active="link_apps", msg=msg,
                        sub="待审核 %d 条 ｜ 累计 %d 条" % (
                            counts.get("pending", 0), alln),
                        badges={"la": counts.get("pending", 0)})

    def page_users(self, s, msg, selected_uid=None):
        st = get_settings()
        users = list_users()
        groups = groups_all()
        group_names = {int(g["id"]): g["name"] for g in groups}
        group_on = {int(g["id"]): int(g["enabled"] or 0) for g in groups}
        c = conn()
        cnt = {r["author_id"]: r["n"] for r in c.execute(
            "SELECT author_id, COUNT(*) AS n FROM posts GROUP BY author_id")}
        c.close()
        try:
            selected_uid = int(selected_uid or 0)
        except (TypeError, ValueError):
            selected_uid = 0
        sel = None
        for u in users:
            if int(u["id"]) == selected_uid:
                sel = u
                break
        if sel is None and users:
            sel = users[0]
        max_fail, lock_minutes = login_policy()
        ropts = "".join('<option value="%s">%s</option>' % (k, esc(v)) for k, v in ROLES)
        gopts = '<option value="0">未分组</option>' + "".join(
            '<option value="%d">%s%s</option>' % (
                int(g["id"]), esc(g["name"]), "" if int(g["enabled"] or 0) else "（已停用）")
            for g in groups)

        picker = "".join(
            '<option value="%d"%s>%s（%s）</option>' % (
                int(u["id"]), " selected" if sel and int(u["id"]) == int(sel["id"]) else "",
                esc(u["username"]), esc(ROLE_CN.get(u["role"], u["role"] or "编辑")))
            for u in users)
        if sel:
            suid = int(sel["id"])
            sel_role = sel["role"] if sel["role"] in ROLE_NAMES else "editor"
            sel_enabled = int(sel["enabled"] or 0)
            sel_review = int(sel["need_review"] or 0)
            sel_gid = int(sel["group_id"] or 0) if "group_id" in sel.keys() else 0
            sel_gopts = '<option value="0"%s>未分组</option>' % (
                " selected" if not sel_gid else "") + "".join(
                '<option value="%d"%s>%s%s</option>' % (
                    int(g["id"]), " selected" if sel_gid == int(g["id"]) else "",
                    esc(g["name"]), "" if int(g["enabled"] or 0) else "（已停用）")
                for g in groups)
            locked = int(sel["locked_until"] or 0) > int(time.time())
            lock_note = ""
            if locked:
                lock_note = ('<p class="meta ulock">当前临时锁定至 %s，勾选下方「清除登录失败锁定」可立即解锁。</p>'
                             % time.strftime("%Y-%m-%d %H:%M", time.localtime(int(sel["locked_until"]))))
            role_opts = "".join(
                '<option value="%s"%s>%s</option>' % (
                    k, " selected" if sel_role == k else "", esc(ROLE_CN.get(k, k)))
                for k, _v in ROLES)
            edit_html = """<section class="panel">
  <h2>编辑用户 <span class="adm-hint">选择指定用户后统一调整</span></h2>
  <form method="get" action="/admin/users" class="user-pick">
    <label>选择用户<select name="uid">%s</select></label>
    <button class="btn" type="submit">载入</button>
  </form>
  <form method="post" action="/admin/users/save" class="form formrow user-edit">
    <input type="hidden" name="act" value="update">
    <input type="hidden" name="uid" value="%d">
    <label>姓名/昵称<input name="realname" value="%s" placeholder="显示为文章作者"></label>
    <label>新密码（≥8 位）<input type="text" name="password" placeholder="留空表示不修改密码"></label>
    <label>角色<select name="role">%s</select></label>
    <label>用户组<select name="group_id">%s</select></label>
    <label>状态<select name="enabled">
      <option value="1"%s>启用</option>
      <option value="0"%s>停用（踢下线）</option>
    </select></label>
    <label>投稿审核<select name="need_review">
      <option value="0"%s>免审核</option>
      <option value="1"%s>需审核</option>
    </select></label>
    <label class="chk"><input type="checkbox" name="unlock" value="1"> 清除登录失败锁定</label>
    <button class="btn" type="submit">保存调整</button>
  </form>
  %s
</section>""" % (
                picker, suid, esc(sel["realname"] or ""), role_opts, sel_gopts,
                " selected" if sel_enabled else "", "" if sel_enabled else " selected",
                "" if sel_review else " selected", " selected" if sel_review else "",
                lock_note)
        else:
            edit_html = ('<section class="panel"><h2>编辑用户</h2>'
                         '<p class="meta">还没有用户，请先在下方新增。</p></section>')

        rows = []
        now = int(time.time())
        for u in users:
            uid = int(u["id"])
            me = uid == int(s["uid"])
            disabled = not int(u["enabled"] or 0)
            lock_until = int(u["locked_until"] or 0)
            failed = int(u["failed_count"] or 0)
            needrev = int(u["need_review"] or 0)
            state = ('<span class="ustate off">已停用</span>' if disabled
                     else '<span class="ustate on">已启用</span>')
            if lock_until > now:
                protect = '<span class="ulock">锁定至 %s</span>' % time.strftime(
                    "%m-%d %H:%M", time.localtime(lock_until))
            elif failed:
                protect = '<span class="ufail">失败 %d 次</span>' % failed
            else:
                protect = '<span class="uok">正常</span>'
            reva = ('<span class="pending">需审核</span>' if needrev
                    else '<span class="meta">免审核</span>')
            ugid = int(u["group_id"] or 0) if "group_id" in u.keys() else 0
            ugname = group_names.get(ugid, "未分组") if ugid else "未分组"
            if ugid and not group_on.get(ugid, 0):
                ugname += "（停用）"
            ops = ['<a class="mini" href="/admin/users?uid=%d">编辑</a>' % uid]
            if lock_until > now:
                ops.append('<form method="post" action="/admin/users/save" class="inline">'
                           '<input type="hidden" name="act" value="unlock">'
                           '<input type="hidden" name="uid" value="%d">'
                           '<button class="mini">解锁</button></form>' % uid)
            if me:
                ops.append('<span class="meta">当前账号</span>')
            else:
                ops.append('<form method="post" action="/admin/users/save" class="inline" '
                           'onsubmit="return confirm(\'确认%s该账号？\')">'
                           '<input type="hidden" name="act" value="toggle">'
                           '<input type="hidden" name="uid" value="%d">'
                           '<button class="mini">%s</button></form>' % (
                               "启用" if disabled else "停用", uid,
                               "启用" if disabled else "停用"))
                ops.append('<form method="post" action="/admin/users/save" class="inline" '
                           'onsubmit="return confirm(\'删除后不可恢复，其文章会保留。确认删除？\')">'
                           '<input type="hidden" name="act" value="delete">'
                           '<input type="hidden" name="uid" value="%d">'
                           '<button class="mini danger">删除</button></form>' % uid)
            rows.append(
                '<tr><td>%d</td><td class="u-name">%s%s</td><td>%s</td>'
                '<td>%s</td><td>%s</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td>'
                '<td class="u-actions">%s</td></tr>' % (
                    uid, esc(u["username"]), ' <span class="tag">我</span>' if me else "",
                    esc(u["realname"] or "-"),
                    '<span class="cat">%s</span>' % esc(ROLE_CN.get(u["role"], u["role"])),
                    esc(ugname),
                    cnt.get(uid, 0), state, reva, protect,
                    esc(u["last_login"] or "-"), "".join(ops)))

        body = """%(edit_html)s
<section class="panel">
  <h2>新增用户</h2>
  <p class="meta">新增后把「用户名 / 密码 / 角色」告诉对方即可。编辑只能看到自己负责的文章、同组文章与被授权共享的文章。</p>
  <form method="post" action="/admin/users/save" class="form formrow">
    <input type="hidden" name="act" value="add">
    <label>用户名<input name="username" required placeholder="英文/数字，登录用"></label>
    <label>姓名/昵称<input name="realname" placeholder="显示为文章作者"></label>
    <label>初始密码（≥8 位）<input type="text" name="password" required></label>
    <label>角色<select name="role">%(ropts)s</select></label>
    <label>用户组<select name="group_id">%(gopts)s</select></label>
    <label>初始状态<select name="enabled"><option value="1">启用</option><option value="0">停用</option></select></label>
    <label>投稿审核<select name="need_review"><option value="0">免审核</option><option value="1">需审核</option></select></label>
    <button class="btn" type="submit">创建用户</button>
  </form>
</section>
<section class="panel">
  <h2>登录保护</h2>
  <p class="meta">当前策略：连续登录失败 <b>%(max_fail)d</b> 次后临时锁定 <b>%(lock_minutes)d</b> 分钟。</p>
  <form method="post" action="/admin/users/lockcfg" class="form formrow">
    <label>连续失败次数<input type="number" name="max_fail" value="%(max_fail)d" min="1" max="20"></label>
    <label>锁定时长（分钟）<input type="number" name="lock_minutes" value="%(lock_minutes)d" min="1" max="1440"></label>
    <button class="btn" type="submit">保存策略</button>
  </form>
  <p class="meta">锁定只影响登录，停用才会踢掉已有会话。管理员账号被锁死时，网页不提供紧急重置；在部署服务器执行 <b>python3 app.py unlock-admin</b> 或 <b>reset-admin</b>，详见 DEPLOY.md。</p>
</section>
<section class="panel">
  <h2>用户列表 <span class="adm-hint">共 %(total)d 人</span></h2>
  <div class="adm-table">
  <table class="tbl user-tbl">
    <tr><th>ID</th><th>用户名</th><th>姓名</th><th>角色</th><th>用户组</th><th>文章数</th><th>状态</th><th>审核</th><th>登录保护</th><th>最近登录</th><th>操作</th></tr>
    %(rows)s
  </table>
  </div>
  <p class="meta">删除用户不会删他的文章（文章作者名保留），可再授权给其他人；角色、用户组、密码、状态和审核统一在上方「编辑用户」调整。停用账号会同时踢掉已登录会话。</p>
</section>""" % {
            "ropts": ropts, "gopts": gopts, "total": len(users),
            "edit_html": edit_html, "max_fail": max_fail, "lock_minutes": lock_minutes,
            "rows": "".join(rows) or '<tr><td colspan="11">还没有用户</td></tr>',
        }
        self.send_admin(s, "用户管理", body, active="users", msg=msg,
                        sub="选择用户后统一调整密码、角色、用户组、状态与登录保护",
                        actions='<a class="mini" href="/admin/groups">用户组 ↗</a>'
                                '<a class="mini" href="/admin/perms">权限管理 ↗</a>')

    def page_groups(self, s, msg=""):
        c = conn()
        groups = c.execute("SELECT * FROM user_groups ORDER BY sort,id").fetchall()
        member_rows = c.execute(
            "SELECT group_id, COUNT(*) AS n FROM users WHERE group_id>0 GROUP BY group_id").fetchall()
        members = {int(r["group_id"]): int(r["n"]) for r in member_rows}
        post_rows = c.execute(
            "SELECT u.group_id AS gid, COUNT(*) AS n FROM posts p"
            " JOIN users u ON u.id=p.author_id WHERE u.group_id>0 GROUP BY u.group_id").fetchall()
        posts = {int(r["gid"]): int(r["n"]) for r in post_rows}
        c.close()
        rows = []
        for g in groups:
            gid = int(g["id"])
            on = int(g["enabled"] or 0)
            rows.append(
                '<div class="catrow">'
                '<form method="post" action="/admin/groups/save" class="catmain">'
                '<input type="hidden" name="act" value="update">'
                '<input type="hidden" name="id" value="%d">'
                '<label class="catsort">排序<input type="number" name="sort" value="%d"></label>'
                '<label class="catname">组名<input name="name" value="%s" required maxlength="20"></label>'
                '<label class="catdesc">备注<input name="note" value="%s" maxlength="80"></label>'
                '<button class="mini">保存</button></form>'
                '<span class="catnum">%d 人 · %d 篇</span>'
                '<span class="%s">%s</span>'
                '<form method="post" action="/admin/groups/toggle" class="inline">'
                '<input type="hidden" name="id" value="%d"><button class="mini">%s</button></form>'
                '<form method="post" action="/admin/groups/delete" class="inline" '
                'onsubmit="return confirm(\'确认删除该用户组？\')">'
                '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button></form>'
                '</div>' % (
                    gid, int(g["sort"] or 0), esc(g["name"]), esc(g["note"] or ""),
                    members.get(gid, 0), posts.get(gid, 0),
                    "on" if on else "off", "启用" if on else "停用",
                    gid, "停用" if on else "启用", gid))
        body = """<section class="panel">
<h2>新增用户组</h2>
<p class="meta">同组用户默认拥有组内成员名下所有文章的<b>查看与编辑权</b>；删除文章、修改作者、授权他人仍只归作者本人或管理员。把用户加入组在「用户管理」的编辑面板里选择。</p>
<form method="post" action="/admin/groups/save" class="form formrow">
  <input type="hidden" name="act" value="add">
  <label>组名<input name="name" required maxlength="20" placeholder="如：运维组"></label>
  <label>备注<input name="note" maxlength="80" placeholder="一句话说明，可留空"></label>
  <label>排序<input type="number" name="sort" value="0"></label>
  <button class="btn" type="submit">新增用户组</button>
</form>
</section>
<section class="panel">
<h2>用户组列表 <span class="adm-hint">共 %d 个</span></h2>
<div class="adm-cats">%s</div>
<p class="meta">停用组只关闭组内共享权限，成员和文章归属不变；组内还有成员时不能删除，先把成员在「用户管理」里移到其他组或设为未分组。</p>
</section>""" % (
            len(groups), "".join(rows) or '<p class="meta">还没有用户组，先新增一个。</p>')
        self.send_admin(s, "用户组", body, active="groups", msg=msg,
                        sub="同组文章默认互相可见、可编辑；管理权仍归作者与管理员",
                        actions='<a class="mini" href="/admin/users">用户管理 ↗</a>')

    def save_group(self, s, p):
        act = (p.get("act") or "add").strip()
        name = (p.get("name") or "").strip()[:20]
        note = (p.get("note") or "").strip()[:80]
        try:
            sort = int(p.get("sort") or 0)
        except (TypeError, ValueError):
            sort = 0
        if not name:
            return self.redirect("/admin/groups?msg=" + quote("组名不能为空"))
        c = conn()
        if act == "update":
            gid = int(p.get("id") or 0)
            if c.execute("SELECT 1 FROM user_groups WHERE name=? AND id<>?", (name, gid)).fetchone():
                c.close()
                return self.redirect("/admin/groups?msg=" + quote("组名已存在"))
            c.execute("UPDATE user_groups SET name=?, note=?, sort=? WHERE id=?",
                      (name, note, sort, gid))
            c.commit()
            c.close()
            log("INFO", "管理员 %s 更新用户组 %s" % (s["username"], name))
            return self.redirect("/admin/groups?msg=" + quote("已保存用户组 %s" % name))
        if c.execute("SELECT 1 FROM user_groups WHERE name=?", (name,)).fetchone():
            c.close()
            return self.redirect("/admin/groups?msg=" + quote("组名已存在"))
        c.execute("INSERT INTO user_groups (name,note,sort,enabled,created_at) VALUES (?,?,?,1,?)",
                  (name, note, sort, now_str()))
        c.commit()
        c.close()
        log("INFO", "管理员 %s 新增用户组 %s" % (s["username"], name))
        return self.redirect("/admin/groups?msg=" + quote("已新增用户组 %s" % name))

    def toggle_group(self, s, p):
        gid = int(p.get("id") or 0)
        c = conn()
        g = c.execute("SELECT * FROM user_groups WHERE id=?", (gid,)).fetchone()
        if not g:
            c.close()
            return self.redirect("/admin/groups?msg=" + quote("用户组不存在"))
        newv = 0 if int(g["enabled"] or 0) else 1
        c.execute("UPDATE user_groups SET enabled=? WHERE id=?", (newv, gid))
        c.commit()
        c.close()
        log("INFO", "管理员 %s %s 用户组 %s" % (
            s["username"], "启用" if newv else "停用", g["name"]))
        return self.redirect("/admin/groups?msg=" + quote(
            "已%s用户组 %s" % ("启用" if newv else "停用", g["name"])))

    def delete_group(self, s, p):
        gid = int(p.get("id") or 0)
        c = conn()
        g = c.execute("SELECT * FROM user_groups WHERE id=?", (gid,)).fetchone()
        if not g:
            c.close()
            return self.redirect("/admin/groups?msg=" + quote("用户组不存在"))
        n = c.execute("SELECT COUNT(*) AS n FROM users WHERE group_id=?", (gid,)).fetchone()["n"]
        if n:
            c.close()
            return self.redirect("/admin/groups?msg=" + quote(
                "组内还有 %d 人，先把成员移到其他组或设为未分组" % n))
        c.execute("DELETE FROM user_groups WHERE id=?", (gid,))
        c.commit()
        c.close()
        log("WARNING", "管理员 %s 删除用户组 %s" % (s["username"], g["name"]))
        return self.redirect("/admin/groups?msg=" + quote("已删除用户组 %s" % g["name"]))

    def page_cats(self, s, msg=""):
        c = conn()
        counts = {r["category"]: r["n"] for r in c.execute(
            "SELECT category, COUNT(*) AS n FROM posts GROUP BY category")}
        rows = c.execute("SELECT * FROM cats ORDER BY sort,id").fetchall()
        c.close()
        items = []
        for i, r in enumerate(rows):
            n = counts.get(r["name"], 0)
            on = int(r["enabled"] or 0)
            items.append(
                '<div class="catrow">'
                '<form method="post" action="/admin/cats/save" class="catmain">'
                '<input type="hidden" name="act" value="update"><input type="hidden" name="id" value="%d">'
                '<label class="catsort">排序<input type="number" name="sort" value="%d"></label>'
                '<label class="catname">分类名<input name="name" value="%s" required maxlength="20"></label>'
                '<label class="catdesc">说明<input name="desc" value="%s" maxlength="80"></label>'
                '<button class="mini">保存</button></form>'
                '<span class="catnum">%d 篇</span>'
                '<span class="%s">%s</span>'
                '<form method="post" action="/admin/cats/toggle" class="inline">'
                '<input type="hidden" name="id" value="%d"><button class="mini">%s</button></form>'
                '<form method="post" action="/admin/cats/delete" class="inline" '
                'onsubmit="return confirm(\'确认删除该分类？\')">'
                '<input type="hidden" name="id" value="%d"><button class="mini danger">删除</button></form>'
                '</div>' % (int(r["id"]), int(r["sort"] or 0), esc(r["name"]), esc(r["desc"] or ""),
                            n, "on" if on else "off", "启用" if on else "停用",
                            int(r["id"]), "停用" if on else "启用", int(r["id"])))
        total_posts = sum(counts.values())
        body = """<section class="panel">
<h2>新增分类</h2>
<p class="meta">分类会显示在首页筛选条与文章编辑页的下拉框；停用的分类不在前台出现，但已有文章不受影响。</p>
<form method="post" action="/admin/cats/save" class="form formrow">
  <input type="hidden" name="act" value="add">
  <label>分类名<input name="name" required maxlength="20" placeholder="如：存储"></label>
  <label>说明<input name="desc" maxlength="80" placeholder="一句话描述，可留空"></label>
  <label>排序<input type="number" name="sort" value="%d"></label>
  <button class="btn" type="submit">新增分类</button>
</form>
</section>
<section class="panel">
<h2>分类列表 <span class="adm-hint">共 %d 个 / 文章 %d 篇</span></h2>
<div class="adm-cats">%s</div>
<p class="meta">改分类名会同步改写该分类下所有文章的分类；分类下还有文章时不能删除，先把文章改成别的分类。</p>
</section>""" % (len(rows), len(rows), total_posts,
              "".join(items) or '<p class="meta">还没有分类，先新增一个。</p>')
        self.send_admin(s, "分类管理", body, active="cats", msg=msg,
                        sub="增删改分类、调整首页筛选条顺序；改名会同步更新文章")

    def save_cat(self, s, p):
        act = (p.get("act") or "add").strip()
        name = (p.get("name") or "").strip()[:20]
        desc = (p.get("desc") or "").strip()[:80]
        try:
            sort = int(p.get("sort") or 0)
        except (TypeError, ValueError):
            sort = 0
        if not name:
            return self.redirect("/admin/cats?msg=" + quote("分类名不能为空"))
        c = conn()
        if act == "add":
            if c.execute("SELECT 1 FROM cats WHERE name=?", (name,)).fetchone():
                c.close()
                return self.redirect("/admin/cats?msg=" + quote("已有同名分类：%s" % name))
            if not p.get("sort"):
                mx = c.execute("SELECT MAX(sort) AS m FROM cats").fetchone()["m"]
                sort = int(mx or 0) + 1
            c.execute("INSERT INTO cats (name,desc,sort,enabled) VALUES (?,?,?,1)",
                      (name, desc, sort))
            c.commit()
            c.close()
            log("INFO", "管理员 %s 新增分类「%s」" % (s.get("username"), name))
            return self.redirect("/admin/cats?msg=" + quote("已新增分类：%s" % name))
        try:
            cid = int(p.get("id") or 0)
        except (TypeError, ValueError):
            cid = 0
        row = c.execute("SELECT * FROM cats WHERE id=?", (cid,)).fetchone()
        if not row:
            c.close()
            return self.redirect("/admin/cats?msg=" + quote("分类不存在"))
        old = row["name"]
        if name != old and c.execute("SELECT 1 FROM cats WHERE name=? AND id<>?",
                                     (name, cid)).fetchone():
            c.close()
            return self.redirect("/admin/cats?msg=" + quote("已有同名分类：%s" % name))
        if name != old:
            c.execute("UPDATE posts SET category=? WHERE category=?", (name, old))
        c.execute("UPDATE cats SET name=?,desc=?,sort=? WHERE id=?", (name, desc, sort, cid))
        c.commit()
        c.close()
        log("INFO", "管理员 %s 修改分类「%s」→「%s」" % (s.get("username"), old, name))
        return self.redirect("/admin/cats?msg=" + quote(
            "已保存分类" + ("（已同步该分类下的文章）" if name != old else "")))

    def change_cat(self, s, p, act):
        try:
            cid = int(p.get("id") or 0)
        except (TypeError, ValueError):
            cid = 0
        c = conn()
        row = c.execute("SELECT * FROM cats WHERE id=?", (cid,)).fetchone()
        if not row:
            c.close()
            return self.redirect("/admin/cats?msg=" + quote("分类不存在"))
        if act == "toggle":
            nv = 0 if int(row["enabled"] or 0) else 1
            c.execute("UPDATE cats SET enabled=? WHERE id=?", (nv, cid))
            c.commit()
            c.close()
            return self.redirect("/admin/cats?msg=" + quote(
                "已%s分类：%s" % ("启用" if nv else "停用", row["name"])))
        n = c.execute("SELECT COUNT(*) AS n FROM posts WHERE category=?", (row["name"],)).fetchone()["n"]
        if n:
            c.close()
            return self.redirect("/admin/cats?msg=" + quote(
                "「%s」下还有 %d 篇文章，先把这些文章改成别的分类再删" % (row["name"], n)))
        c.execute("DELETE FROM cats WHERE id=?", (cid,))
        c.commit()
        c.close()
        log("WARNING", "管理员 %s 删除分类「%s」" % (s.get("username"), row["name"]))
        return self.redirect("/admin/cats?msg=" + quote("已删除分类：%s" % row["name"]))

    def page_perms(self, s, msg=""):
        c = conn()
        total = c.execute("SELECT COUNT(*) AS n FROM posts").fetchone()["n"]
        gposts = c.execute("SELECT COUNT(DISTINCT post_id) AS n FROM post_perms").fetchone()["n"]
        grants = c.execute("SELECT COUNT(*) AS n FROM post_perms").fetchone()["n"]
        editors = c.execute("SELECT COUNT(*) AS n FROM users WHERE role='editor' AND enabled=1").fetchone()["n"]
        rows = c.execute(
            "SELECT pp.post_id, pp.user_id, pp.created_at, p.title AS ptitle, p.author AS pauthor,"
            " u.username AS uname, u.realname, b.username AS byname"
            " FROM post_perms pp LEFT JOIN posts p ON p.id=pp.post_id"
            " LEFT JOIN users u ON u.id=pp.user_id LEFT JOIN users b ON b.id=pp.granted_by"
            " ORDER BY pp.created_at DESC, pp.id DESC LIMIT 300").fetchall()
        ustats = c.execute(
            "SELECT u.id,u.username,u.realname,u.role,"
            " (SELECT COUNT(*) FROM posts WHERE author_id=u.id) AS own,"
            " (SELECT COUNT(*) FROM post_perms WHERE user_id=u.id) AS shared"
            " FROM users u WHERE u.enabled=1 ORDER BY u.role,u.id").fetchall()
        c.close()
        trs = []
        for r in rows:
            title = r["ptitle"] or "（文章已删除）"
            trs.append(
                '<tr><td><a href="/admin/post?id=%d">%s</a></td><td>%s</td><td>%s%s</td>'
                '<td>%s</td><td>%s</td><td class="ops">'
                '<form method="post" action="/admin/post/grant" class="inline" '
                'onsubmit="return confirm(\'撤销这条授权？\')">'
                '<input type="hidden" name="act" value="del"><input type="hidden" name="post_id" value="%d">'
                '<input type="hidden" name="user_id" value="%d">'
                '<button class="mini danger">撤销</button></form></td></tr>' % (
                    int(r["post_id"] or 0), esc(title), esc(r["pauthor"] or "-"),
                    esc(r["uname"] or "（已删除账号）"),
                    ("（%s）" % esc(r["realname"])) if r["realname"] else "",
                    esc(r["byname"] or "admin"), esc((r["created_at"] or "")[:16]),
                    int(r["post_id"] or 0), int(r["user_id"] or 0)))
        urows = []
        for u in ustats:
            urows.append(
                '<tr><td>%s%s</td><td>%s</td><td>%d</td><td>%d</td></tr>' % (
                    esc(u["username"]), ("（%s）" % esc(u["realname"])) if u["realname"] else "",
                    esc(ROLE_CN.get(u["role"], u["role"])),
                    int(u["own"] or 0), int(u["shared"] or 0)))
        body = """<div class="adm-stats sm">
  <div class="adm-stat"><span>文章总数</span><b>%d</b><i>篇</i></div>
  <div class="adm-stat"><span>已被授权文章</span><b>%d</b><i>篇</i></div>
  <div class="adm-stat"><span>授权关系</span><b>%d</b><i>条</i></div>
  <div class="adm-stat"><span>编辑账号</span><b>%d</b><i>个</i></div>
</div>
<section class="panel">
<h2>授权明细 <span class="adm-hint">最近 %d 条</span></h2>
<p class="meta">这里是全站「谁被授权编辑哪篇文章」的总览，可直接撤销。单篇新增或修改授权，在文章编辑页底部的「共享编辑权限」里做。</p>
<div class="adm-table">
<table class="tbl">
  <tr><th>文章</th><th>作者</th><th>被授权人</th><th>授权人</th><th>时间</th><th>操作</th></tr>
  %s
</table>
</div>
</section>
<section class="panel">
<h2>批量授权</h2>
<p class="meta">把某个人的全部文章一次性共享给另一个人，或连同署名一起转移；这是跨文章批量操作的入口。</p>
<a class="btn" href="/admin/grant">打开批量授权</a>
<a class="mini" href="/admin/users" style="margin-left:10px">管理用户与角色</a>
</section>
<section class="panel">
<h2>按账号统计</h2>
<div class="adm-table">
<table class="tbl">
  <tr><th>账号</th><th>角色</th><th>自己文章</th><th>被授权文章</th></tr>
  %s
</table>
</div>
<p class="meta">编辑账号只能编辑自己署名的文章和被授权的文章；管理员不受限制。</p>
</section>""" % (total, gposts, grants, editors, len(rows),
              "".join(trs) or '<tr><td colspan="6">还没有任何共享授权</td></tr>',
              "".join(urows))
        self.send_admin(s, "权限管理", body, active="perms", msg=msg,
                        sub="文章共享授权总览、撤销与批量授权；用户与角色在「用户管理」",
                        actions='<a class="btn" href="/admin/grant">批量授权</a>')

    def page_access(self, s, msg="", days=None, ipf=None, view="agg", pg=None):
        st = get_settings()
        try:
            days = int(days or 7)
        except (TypeError, ValueError):
            days = 7
        if days not in (1, 7, 30):
            days = 7
        ipf = (ipf or "").strip()[:64]
        view = (view or "agg").strip()
        if view not in ("agg", "raw"):
            view = "agg"
        cut = time.strftime("%Y-%m-%d %H:%M:%S",
                            time.localtime(time.time() - days * 86400))
        cnt = access_counts()
        series = access_series(days)
        mx = max([n for _, n in series] or [1]) or 1
        bars = "".join(
            '<tr><td style="white-space:nowrap">%s</td><td style="width:70%%">'
            '<div style="height:9px;background:var(--accent);border-radius:5px;'
            'width:%.1f%%;min-width:2px"></div></td><td>%d</td></tr>' % (
                esc(d), (n / mx) * 100.0, n) for d, n in series)

        c = conn()
        path_norm = ("CASE WHEN instr(path,'?')>0 THEN substr(path,1,instr(path,'?')-1)"
                     " ELSE path END")
        top_ip = c.execute("SELECT ip, COUNT(*) AS n, MAX(created_at) AS last FROM access_log"
                           " GROUP BY ip ORDER BY n DESC LIMIT 10").fetchall()
        top_path = c.execute("SELECT " + path_norm + " AS p, COUNT(*) AS n FROM access_log"
                             " GROUP BY " + path_norm + " ORDER BY n DESC LIMIT 10").fetchall()
        top_ref = c.execute("SELECT referer, COUNT(*) AS n FROM access_log"
                            " WHERE referer<>'' GROUP BY referer ORDER BY n DESC LIMIT 10").fetchall()
        top_ua = c.execute("SELECT ua, COUNT(*) AS n FROM access_log"
                           " WHERE ua<>'' GROUP BY ua ORDER BY n DESC LIMIT 8").fetchall()
        where = "created_at>=?"
        params = [cut]
        if ipf:
            where += " AND (ip LIKE ? OR path LIKE ?)"
            params += ["%" + ipf + "%", "%" + ipf + "%"]
        period_n = c.execute("SELECT COUNT(*) AS n FROM access_log WHERE " + where,
                             params).fetchone()["n"]
        group_n = c.execute(
            "SELECT COUNT(*) FROM (SELECT 1 FROM access_log WHERE " + where +
            " GROUP BY ip," + path_norm + ",status,note)", params).fetchone()[0]
        page_size = 20
        total_n = group_n if view == "agg" else period_n
        pages = max(1, (total_n + page_size - 1) // page_size)
        try:
            page = int(pg or 1)
        except (TypeError, ValueError):
            page = 1
        page = max(1, min(page, pages))
        offset = (page - 1) * page_size
        if view == "agg":
            rows = c.execute(
                "SELECT ip," + path_norm + " AS path,status,note,COUNT(*) AS n,"
                " MIN(created_at) AS first,MAX(created_at) AS last,"
                " COUNT(DISTINCT substr(created_at,1,10)) AS days,MAX(referer) AS referer"
                " FROM access_log WHERE " + where +
                " GROUP BY ip," + path_norm + ",status,note"
                " ORDER BY last DESC,n DESC LIMIT ? OFFSET ?",
                params + [page_size, offset]).fetchall()
        else:
            rows = c.execute("SELECT * FROM access_log WHERE " + where +
                             " ORDER BY id DESC LIMIT ? OFFSET ?",
                             params + [page_size, offset]).fetchall()
        rules = c.execute("SELECT * FROM ip_rules ORDER BY id DESC").fetchall()
        c.close()

        def ref_short(r):
            try:
                u = urlparse(r)
                host = u.netloc or ""
                return esc((host + (u.path or ""))[:60])
            except Exception:
                return esc(r[:60])

        def rule_ui(ip):
            v = esc(ip or "")
            return ('<form method="post" action="/admin/access/rule" class="inline">'
                    '<input type="hidden" name="act" value="add"><input type="hidden" name="mode" value="black">'
                    '<input type="hidden" name="ip" value="%s">'
                    '<button class="mini danger">拉黑</button></form>'
                    '<form method="post" action="/admin/access/rule" class="inline">'
                    '<input type="hidden" name="act" value="add"><input type="hidden" name="mode" value="white">'
                    '<input type="hidden" name="ip" value="%s">'
                    '<button class="mini ok">加白</button></form>') % (v, v)

        trows = "".join(
            '<tr><td>%s</td><td>%d</td><td class="meta">%s</td>'
            '<td class="ops">%s</td></tr>' % (
                esc(r["ip"] or "-"), r["n"], esc((r["last"] or "")[:16]),
                rule_ui(r["ip"])) for r in top_ip)

        prows = "".join('<tr><td>%s</td><td>%d</td></tr>' % (esc((r["p"] or "-")[:70]), r["n"])
                        for r in top_path)
        rrows = "".join('<tr><td>%s</td><td>%d</td></tr>' % (ref_short(r["referer"] or ""), r["n"])
                        for r in top_ref)
        urows = "".join(
            '<tr><td class="meta"><span class="ua-label" '
            'style="display:inline-block;max-width:330px;overflow:hidden;text-overflow:ellipsis;'
            'white-space:nowrap;vertical-align:bottom;cursor:help" '
            'title="完整 UA：%s">%s</span></td><td>%d</td></tr>' % (
                esc(r["ua"] or ""), esc(ua_label(r["ua"] or "")), r["n"])
            for r in top_ua)

        if view == "agg":
            lrows = "".join(
                '<tr><td class="meta">%s<br><span>首次 %s</span></td><td>%s</td>'
                '<td>%s</td><td>%d%s</td><td><b>%d</b> 次</td>'
                '<td class="meta">%d 天</td><td class="meta">%s</td>'
                '<td class="ops">%s</td></tr>' % (
                    esc((r["last"] or "")[5:16]), esc((r["first"] or "")[5:16]),
                    esc(r["ip"] or "-"), esc((r["path"] or "")[:60]), int(r["status"] or 0),
                    (' <span class="pending">%s</span>' % esc(r["note"])) if r["note"] else "",
                    r["n"], r["days"], ref_short(r["referer"] or ""),
                    rule_ui(r["ip"])) for r in rows)
            log_head = ("<tr><th>最近 / 首次</th><th>IP</th><th>请求（已去查询串）</th>"
                        "<th>状态 / 标记</th><th>次数</th><th>活跃天数</th>"
                        "<th>来源</th><th>操作</th></tr>")
            log_cols = 8
            log_hint = ("区间内共 <b>%d</b> 条原始记录，按「IP + 路径 + 状态」聚合为 "
                        "<b>%d</b> 组；第 %d / %d 页，每页 %d 组。"
                        % (period_n, group_n, page, pages, page_size))
        else:
            lrows = "".join(
                '<tr><td class="meta">%s</td><td>%s</td><td>%s</td><td>%d</td>'
                '<td>%s</td><td class="meta">%s</td><td class="ops">%s</td></tr>' % (
                    esc((r["created_at"] or "")[5:16]), esc(r["ip"] or "-"),
                    esc((r["path"] or "")[:60]), int(r["status"] or 0),
                    ('<span class="pending">%s</span>' % esc(r["note"])) if r["note"] else "—",
                    ref_short(r["referer"] or ""), rule_ui(r["ip"])) for r in rows)
            log_head = ("<tr><th>时间</th><th>IP</th><th>请求</th><th>状态</th>"
                        "<th>标记</th><th>来源</th><th>操作</th></tr>")
            log_cols = 7
            log_hint = ("区间内共 <b>%d</b> 条原始记录，第 %d / %d 页，每页 %d 条，"
                        "每条请求单独列出。" % (period_n, page, pages, page_size))

        fq = ("&ip=" + quote(ipf)) if ipf else ""

        def access_url(p):
            return "/admin/access?days=%d&view=%s%s&pg=%d" % (days, view, fq, p)

        unit_cn = "组" if view == "agg" else "条"
        if pages <= 1:
            log_pager = ('<p class="adm-page-meta">共 %d %s，当前显示全部</p>'
                         % (total_n, unit_cn))
        else:
            parts = []
            if page > 1:
                parts.append('<a class="mini" href="%s">上一页</a>' % access_url(page - 1))
            marks = sorted(set([1, pages] + list(range(max(1, page - 2), min(pages, page + 2) + 1))))
            last = 0
            for p in marks:
                if p - last > 1:
                    parts.append('<span class="adm-page-gap">…</span>')
                if p == page:
                    parts.append('<span class="adm-page-cur">%d</span>' % p)
                else:
                    parts.append('<a class="mini" href="%s">%d</a>' % (access_url(p), p))
                last = p
            if page < pages:
                parts.append('<a class="mini" href="%s">下一页</a>' % access_url(page + 1))
            log_pager = ('<nav class="adm-pager">%s</nav>'
                         '<p class="adm-page-meta">第 %d / %d 页 · 每页 %d %s · 共 %d %s</p>'
                         % ("".join(parts), page, pages, page_size, unit_cn, total_n, unit_cn))

        view_tabs = (
            '<div class="adm-toolbar">'
            '<a class="mini%s" href="/admin/access?days=%d&view=agg%s">聚合视图</a>'
            '<a class="mini%s" href="/admin/access?days=%d&view=raw%s">原始明细</a>'
            '</div><p class="meta">%s</p>' % (
                " ok" if view == "agg" else "", days, fq,
                " ok" if view == "raw" else "", days, fq, log_hint))

        krows = []
        for r in rules:
            badge = ('<span class="pending">黑</span>' if r["mode"] == "black"
                     else '<span class="fbk-tag">白</span>')
            exp = r["expires_at"] or ""
            if exp:
                exp = ("已过期" if exp < now_str() else exp[5:16]) + "（临时）"
            else:
                exp = "永久"
            krows.append(
                '<tr><td>%s</td><td>%s</td><td>%s</td><td class="meta">%s</td><td>%s</td><td class="ops">'
                '<form method="post" action="/admin/access/rule" class="inline">'
                '<input type="hidden" name="act" value="toggle"><input type="hidden" name="id" value="%d">'
                '<button class="mini">%s</button></form>'
                '<form method="post" action="/admin/access/rule" class="inline">'
                '<input type="hidden" name="act" value="del"><input type="hidden" name="id" value="%d">'
                '<button class="mini danger">删除</button></form></td></tr>' % (
                    r["ip"], badge, esc(r["note"] or ""), esc(exp), esc((r["created_at"] or "")[:16]),
                    r["id"], "停用" if int(r["enabled"] or 0) else "启用", r["id"]))
        krows = "".join(krows) or '<tr><td colspan="6">还没有任何 IP 规则</td></tr>'

        days_links = " ".join(
            '<a class="mini%s" href="/admin/access?days=%d%s">%s</a>' % (
                " ok" if d == days else "", d,
                ("&ip=" + quote(ipf)) if ipf else "",
                "今天" if d == 1 else ("%d 天" % d)) for d in (1, 7, 30))
        body = """<section class="adm-stats sm">
  <div class="adm-stat"><span class="k">累计访问</span><b>%(total)d</b><i>次</i></div>
  <div class="adm-stat"><span class="k">独立 IP</span><b>%(uniq)d</b><i>个</i></div>
  <div class="adm-stat"><span class="k">今天</span><b>%(today)d</b><i>次</i></div>
  <div class="adm-stat"><span class="k">被拦截</span><b>%(blocked)d</b><i>次</i></div>
  <div class="adm-stat"><span class="k">白名单放行</span><b>%(white)d</b><i>次</i></div>
</section>
<section class="panel">
<h2>访问趋势</h2>
<p class="meta">统计口径：只记页面与接口请求，不含 <b>/static/</b> 静态文件；被策略拦截也计入访问。</p>
<div class="adm-toolbar">%(dayslinks)s</div>
<table class="tbl">%(bars)s</table>
</section>
<section class="panel">
<h2>来源与热门</h2>
<div class="formrow">
  <div><h3 style="font-size:14px">访问最多的 IP</h3>
    <table class="tbl ip-tbl"><tr><th>IP</th><th>次数</th><th>最后访问</th><th>操作</th></tr>%(tip)s</table></div>
  <div><h3 style="font-size:14px">热门页面</h3>
    <table class="tbl"><tr><th>路径</th><th>次数</th></tr>%(pp)s</table></div>
</div>
<div class="formrow" style="margin-top:14px">
  <div><h3 style="font-size:14px">来源站点（Referer）</h3>
    <table class="tbl"><tr><th>来源</th><th>次数</th></tr>%(rr)s</table></div>
  <div><h3 style="font-size:14px">客户端（User-Agent）</h3>
    <p class="meta">客户端名称已折叠；鼠标移到名称上可查看完整 UA。</p>
    <table class="tbl"><tr><th>UA</th><th>次数</th></tr>%(uu)s</table></div>
</div>
</section>
<section class="panel">
<h2>访问日志</h2>
<form method="get" action="/admin/access" class="form">
  <input type="hidden" name="days" value="%(daysd)d">
  <input type="hidden" name="view" value="%(view)s">
  <div class="formrow">
    <label>筛选 IP 或路径<input name="ip" value="%(ipf)s" placeholder="1.2.3.4 或 /post/"></label>
    <button class="btn" type="submit">筛选</button>
    <a class="mini" href="/admin/access?days=%(daysd)d&view=%(view)s">清空筛选</a>
  </div>
</form>
%(viewtabs)s
<table class="tbl">
  %(loghead)s
  %(lrows)s
</table>
%(logpager)s
<p class="meta">状态 403 = 被策略拦截（黑名单 / 限流 / 可疑路径）；标记列会写拦截原因，正常访问为空。
  聚合视图按「IP + 路径 + 状态」合并重复请求，路径去掉 <b>?</b> 查询串；需要逐条取证时切到「原始明细」。
  日志按「保留天数 + 行数上限」自动裁剪，也可手动清理。</p>
<form method="post" action="/admin/access/rule" onsubmit="return confirm('按当前保留策略清理旧日志？')">
  <input type="hidden" name="act" value="prune">
  <button class="mini" type="submit">按策略清理旧日志</button>
</form>
<form method="post" action="/admin/access/rule" onsubmit="return confirm('清空全部访问日志？不可恢复。')">
  <input type="hidden" name="act" value="clear">
  <button class="mini danger" type="submit">清空访问日志</button>
</form>
</section>
<section class="panel">
<h2>IP 黑白名单</h2>
<p class="meta">支持单个 IP、前缀通配（<b>1.2.3.*</b>、<b>1.2.3.</b>）、网段（<b>1.2.3.0/24</b>）、IPv6 与 <b>*</b>（全部）。
  <b>白名单优先</b>：命中白名单的 IP 既不拦黑名单，也不触发任何安全策略（限流 / 可疑路径），只记访问。
  可疑路径与限流会自动生成 <b>临时黑名单</b>（带到期时间），到期自动失效。</p>
<table class="tbl">
  <tr><th>IP / 网段</th><th>类型</th><th>备注</th><th>有效期</th><th>创建时间</th><th>操作</th></tr>
  %(krows)s
</table>
<form method="post" action="/admin/access/rule" class="form">
  <input type="hidden" name="act" value="add">
  <div class="formrow">
    <label>IP / 网段<input name="ip" placeholder="1.2.3.4 / 1.2.3.* / 1.2.3.0/24" required></label>
    <label>类型<select name="mode"><option value="black">拉黑（禁止访问）</option>
      <option value="white">加白（免疫策略）</option></select></label>
    <label>有效小时（0=永久）<input type="number" name="hours" value="0" min="0" max="8760"></label>
    <label>备注<input name="note" placeholder="例：扫描器 / 公司出口 IP"></label>
    <button class="btn" type="submit">添加规则</button>
  </div>
</form>
<form method="post" action="/admin/access/rule" onsubmit="return confirm('清理所有已到期的临时封禁？')">
  <input type="hidden" name="act" value="clean">
  <button class="mini" type="submit">清理已过期规则</button>
</form>
</section>
<section class="panel">
<h2>安全策略</h2>
<form method="post" action="/admin/access/secu" class="form">
  <input type="hidden" name="access_cfg" value="1">
  <label class="chk"><input type="checkbox" name="access_on" value="1"%(on1)s> 开启访问日志与策略（关闭后不记录、不拦截）</label>
  <label class="chk"><input type="checkbox" name="sec_on" value="1"%(on2)s> 开启安全策略（限流 + 可疑路径拦截）</label>
  <label class="chk"><input type="checkbox" name="sec_block_paths" value="1"%(on3)s> 拦截扫描类路径（/.env、/wp-admin、/phpmyadmin、../ 等）</label>
  <label class="chk"><input type="checkbox" name="trust_proxy" value="1"%(on4)s> 信任反向代理的 X-Forwarded-For（上 Nginx 后再开）</label>
  <div class="formrow">
    <label>限流阈值（次/分钟/IP，0=不限）<input type="number" name="sec_rate" value="%(rate)d" min="0" max="100000"></label>
    <label>超限自动封禁（分钟）<input type="number" name="sec_ban_min" value="%(ban)d" min="1" max="10080"></label>
    <label>访问日志保留天数<input type="number" name="access_keep_days" value="%(keep)d" min="1" max="3650"></label>
    <label>访问日志最大行数<input type="number" name="access_max_rows" value="%(maxrows)d" min="1000" max="500000"></label>
    <button class="btn" type="submit">保存安全策略</button>
  </div>
  <p class="meta">默认：开启记录、120 次/分钟、超限封 10 分钟、拦截扫描路径、日志留 30 天 / 最多 5 万行。
    本机 127.0.0.1 始终放行，便于你在服务器上用 curl 自测。</p>
</form>
</section>""" % {
            "total": cnt["total"], "uniq": cnt["uniq"], "today": cnt["today"],
            "blocked": cnt["blocked"], "white": cnt["white"], "dayslinks": days_links,
            "bars": bars or '<tr><td>还没有访问记录</td></tr>',
            "tip": trows or '<tr><td colspan="4">暂无</td></tr>',
            "pp": prows or '<tr><td colspan="2">暂无</td></tr>',
            "rr": rrows or '<tr><td colspan="2">暂无</td></tr>',
            "uu": urows or '<tr><td colspan="2">暂无</td></tr>',
            "lrows": lrows or ('<tr><td colspan="%d">该区间还没有访问记录</td></tr>' % log_cols),
            "viewtabs": view_tabs, "loghead": log_head, "view": view,
            "logpager": log_pager,
            "krows": krows, "daysd": days, "ipf": esc(ipf),
            "on1": " checked" if st.get("access_on", "1") == "1" else "",
            "on2": " checked" if st.get("sec_on", "1") == "1" else "",
            "on3": " checked" if st.get("sec_block_paths", "1") == "1" else "",
            "on4": " checked" if st.get("trust_proxy") == "1" else "",
            "rate": int(st.get("sec_rate") or 120), "ban": int(st.get("sec_ban_min") or 10),
            "keep": int(st.get("access_keep_days") or 30),
            "maxrows": int(st.get("access_max_rows") or 50000),
        }
        self.send_admin(s, "访问统计", body, active="access", msg=msg,
                        sub="累计 %d 次访问 ｜ 独立 IP %d 个 ｜ 今天 %d 次" % (
                            cnt["total"], cnt["uniq"], cnt["today"]))

    def page_grant(self, s, msg):
        st = get_settings()
        c = conn()
        cnt, gc = {}, {}
        for r in c.execute("SELECT author_id, COUNT(*) AS n FROM posts GROUP BY author_id"):
            cnt[int(r["author_id"] or 0)] = r["n"]
        for r in c.execute("SELECT user_id, COUNT(*) AS n FROM post_perms GROUP BY user_id"):
            gc[int(r["user_id"] or 0)] = r["n"]
        c.close()
        users = list_users()
        rows = "".join(
            '<tr><td>%d</td><td><b>%s</b></td><td>%s</td><td>%s</td><td>%d 篇</td><td>%d 篇</td></tr>' % (
                int(u["id"]), esc(u["username"]), esc(u["realname"] or ""),
                esc(ROLE_CN.get(u["role"], u["role"])),
                cnt.get(int(u["id"]), 0), gc.get(int(u["id"]), 0)) for u in users)
        opts = "".join(
            '<option value="%d">%s（%d 篇）</option>' % (
                int(u["id"]), esc(u["username"]), cnt.get(int(u["id"]), 0)) for u in users)
        body = """<section class="panel">
<h2>批量授权 <span class="adm-hint">整账号交接</span></h2>
<p class="meta"><b>按指定文章授权：</b>去 <a href="/admin?tab=posts">文章列表</a> 勾选需要授权的文章，
在批量工具栏选择目标账号后点「批量授权」。只增加对方的编辑权，文章署名不变。</p>
<hr class="sep">
<p class="meta">下面的表单用于<b>按作者整批交接</b>：把某个人名下的全部文章一次性处理给另一个人。两种模式：</p>
<ul class="meta">
  <li><b>共享授权</b>：文章署名不变，对方拿到编辑权（可在自己后台看到并修改，不能删除/不能再授权）。</li>
  <li><b>转移署名</b>：文章作者直接改成对方，原作者的编辑权随之消失，等于把这几篇彻底交接出去。</li>
</ul>
<div class="adm-table">
<table class="tbl">
  <tr><th>ID</th><th>账号</th><th>姓名</th><th>角色</th><th>名下文章</th><th>被授权文章</th></tr>
  %s
</table>
</div>
<form method="post" action="/admin/grant/run" class="form">
  <div class="formrow">
    <label>源账号<select name="from_user">%s</select></label>
    <label>目标账号<select name="to_user">%s</select></label>
  </div>
  <label class="chk"><input type="checkbox" name="move_author" value="1"> 同时转移署名（作者改成目标账号）</label>
  <button class="btn" type="submit">执行批量授权</button>
</form>
<p class="meta">单人单篇的授权在文章编辑页下方「共享编辑权限」里做；普通用户也能授权自己负责的文章。</p>
</section>""" % (rows, opts, opts)
        self.send_admin(s, "批量授权", body, active="grant", msg=msg,
                        sub="一个账号名下的文章，一次性交接给另一个人")

    def page_post_edit(self, s, pid, msg=""):
        st = get_settings()
        is_admin = s.get("role") == "admin"
        p = None
        if pid:
            if not self.can_manage_post(s, pid):
                log("WARNING", "越权：用户 %s 试图打开文章 #%s 编辑页" % (s.get("username"), pid))
                return self.redirect("/admin?msg=" + quote("没有权限编辑这篇文章"))
            c = conn()
            p = c.execute("SELECT * FROM posts WHERE id=?", (int(pid),)).fetchone()
            c.close()
        myid = int(s["uid"])
        vals = dict(p) if p else {"id": "", "title": "", "summary": "", "content": "",
                                  "tags": "", "published": 1, "author_id": myid,
                                  "author": self.author_name(myid)}
        vals["category"] = vals.get("category") or DEFAULT_CAT
        vals["created_at"] = vals.get("created_at") or now_str()
        enabled_names = cat_names(True)
        catopts = "".join(
            '<option value="%s"%s>%s</option>' % (
                esc(n), " selected" if vals["category"] == n else "", esc(n))
            for n in (enabled_names + ([vals["category"]] if vals["category"] not in enabled_names else [])))
        if is_admin:
            users = list_users()
            cur_aid = int(vals.get("author_id") or myid)
            aopts = "".join(
                '<option value="%d"%s>%s（%s）</option>' % (
                    int(u["id"]), " selected" if int(u["id"]) == cur_aid else "",
                    esc(u["username"]), esc(ROLE_CN.get(u["role"], u["role"]))
                ) for u in users)
            author_html = ('<label>文章作者（权限归属，决定谁能编辑它）'
                           '<select name="author_id">%s</select></label>' % aopts)
        else:
            author_html = ('<label>文章作者</label><p class="meta">%s（你自己）— 编辑维护自己署名的文章，'
                           '以及别人授权给你的文章</p>'
                           % esc(vals.get("author") or self.author_name(myid)))
        if not is_admin and self.needs_review(s):
            review_note = ('<div class="flash neednote">你的账号开启了投稿审核：保存后文章进入「待审核」，'
                           '管理员通过后才在前台显示。</div>')
            pub_chk = ('<label class="chk"><input type="checkbox" name="published" value="1" %(chk)s> 提交审核'
                       '（由管理员决定是否发布）</label>')
        else:
            review_note = ""
            pub_chk = '<label class="chk"><input type="checkbox" name="published" value="1" %(chk)s> 发布</label>'
        if p and int(vals.get("pending_review") or 0):
            review_note += '<div class="flash neednote">这篇当前状态：待审核（管理员尚未处理）。</div>'
        if msg:
            review_note = '<div class="flash oknote">%s</div>' % esc(msg) + review_note
        grants_html = ""
        if p and self.can_own_post(s, vals["id"]):
            pid_int = int(vals["id"])
            grows = []
            for g in self.post_grants(pid_int):
                grows.append(
                    '<tr><td><b>%s</b>%s</td><td>%s</td><td>%s</td><td class="ops">'
                    '<form method="post" action="/admin/post/grant" class="inline">'
                    '<input type="hidden" name="post_id" value="%d">'
                    '<input type="hidden" name="user_id" value="%d">'
                    '<input type="hidden" name="act" value="del">'
                    '<button class="mini danger">撤销</button></form></td></tr>' % (
                        esc(g["username"] or "（已删除账号）"),
                        "（%s）" % esc(g["realname"]) if g["realname"] else "",
                        esc(g["by_name"] or "admin"), esc((g["created_at"] or "")[:16]),
                        pid_int, int(g["user_id"])))
            grantable = [u for u in list_users()
                         if int(u["id"]) != int(vals.get("author_id") or myid)
                         and int(u["enabled"] or 0)]
            if grantable:
                gopts = "".join(
                    '<option value="%d">%s（%s）</option>' % (
                        int(u["id"]), esc(u["username"]),
                        esc(ROLE_CN.get(u["role"], u["role"]))) for u in grantable)
                gform = """<form method="post" action="/admin/post/grant" class="form">
  <input type="hidden" name="post_id" value="%d">
  <input type="hidden" name="act" value="add">
  <div class="formrow">
    <label>授权给<select name="user_id">%s</select></label>
    <button class="btn" type="submit">添加授权</button>
  </div>
  <p class="meta">被授权的人会在自己的后台列表里看到这篇（作者名字后面带「共享」标记），能改正文和下载项；
    不能改作者、不能删除、也不能再授权给别人。</p>
</form>""" % (pid_int, gopts)
            else:
                gform = '<p class="meta">没有其他可用账号可以授权；先在「用户与权限」里加人。</p>'
            grants_html = """<section class="panel">
<h2>共享编辑权限</h2>
<p class="meta">除作者本人和管理员外，下面这些人也能编辑这篇文章（仅此一篇）。</p>
<table class="tbl">
  <tr><th>授权给</th><th>授权人</th><th>时间</th><th>操作</th></tr>
  %s
</table>
%s
<p class="meta">整批授权（例：把某人的全部文章一次授权或转给别人）在管理员页面
  <a href="/admin/grant">/admin/grant</a> 处理。</p>
</section>""" % (("".join(grows)) or '<tr><td colspan="4">还没有授权他人编辑</td></tr>', gform)
        dl_list, dl_rows = [], []
        if p:
            c = conn()
            dl_list = c.execute("SELECT * FROM links WHERE post_id=? ORDER BY sort,id",
                                (int(p["id"]),)).fetchall()
            c.close()
            for l in dl_list:
                dl_rows.append(
                    '<tr><td>%s</td><td>%s</td><td class="urlcell">%s</td><td>%s</td><td>%s</td>'
                    '<td class="ops"><a class="mini" href="/admin/links?id=%d&edit=%d">编辑</a></td></tr>' % (
                        esc(l["name"]), esc(l["provider"] or "-"), esc(l["url"] or "-"),
                        esc(l["code"] or "-"),
                        '<span class="on">启用</span>' if int(l["enabled"] or 0)
                        else '<span class="off">停用</span>',
                        int(p["id"]), int(l["id"])))
        dl_panel = ""
        if p:
            dl_panel = """<section class="panel">
<h2>已挂的下载项 <span class="adm-hint">共 %d 个</span></h2>
<div class="adm-table">
<table class="tbl">
  <tr><th>名称</th><th>网盘</th><th>链接</th><th>提取码</th><th>状态</th><th>操作</th></tr>
  %s
</table>
</div>
<p class="meta">这里只读预览；启用/停用、删除、改内容请到
  <a href="/admin/links?id=%d">下载项管理</a>。上方「下载项」可一次加多行，保存后追加到这篇文章。</p>
</section>""" % (len(dl_list),
                "".join(dl_rows) or '<tr><td colspan="6">还没有下载项，可在上面的表单里直接添加</td></tr>',
                int(p["id"]))
        body = """<section class="panel">
%(revnote)s
<form method="post" action="/admin/post/save" class="form">
  <input type="hidden" name="id" value="%(id)s">
  <label>标题<input name="title" value="%(title)s" required></label>
  <label>分类<select name="category">%(catopts)s</select></label>
  <label>摘要<input name="summary" value="%(summary)s"></label>
  <label>标签（逗号分隔）<input name="tags" value="%(tags)s"></label>
  <label>发布日期<input name="created_at" value="%(created_at)s" placeholder="2024-08-15 10:20:00">
    <span class="meta">可改成任意过去的日期，列表和前台按它排序；只填 2024-08-15 也行（时间默认 12:00）</span></label>
  %(author)s
  <label>正文（支持 ## 标题、- 列表、```代码块```、**加粗**、`行内代码`）
    <textarea name="content" rows="22">%(content)s</textarea></label>
  <div class="dlbox">
    <h3>下载项（可选）</h3>
    <p class="meta">一篇可以挂多个：点「再加一个下载项」复制一行，填好一起保存。
      保存时会按填写顺序追加；资源名称留空的行自动跳过。已有下载项在下方列表里可单独编辑。</p>
    <div id="dlRows" class="dlrows">
      <div class="dlrow">
        <div class="dlrow-top">
          <span class="dlrow-no">下载项 1</span>
          <button type="button" class="mini danger dlrow-del">移除</button>
        </div>
        <div class="formrow">
          <label>资源名称<input name="dl_name" placeholder="如：Windows 11 官方镜像"></label>
          <label>网盘/来源<input name="dl_provider" placeholder="百度网盘 / 阿里云盘 / 直链"></label>
          <label>下载链接<input name="dl_url" placeholder="https://pan.baidu.com/s/..."></label>
          <label>提取码<input name="dl_code" placeholder="可留空"></label>
          <label>备注<input name="dl_note" placeholder="版本、大小、解压密码"></label>
        </div>
      </div>
    </div>
    <button type="button" class="mini dladd" id="dlAdd">+ 再加一个下载项</button>
  </div>
  %(pubbox)s
  <button class="btn" type="submit">保存</button>
</form></section>
%(dlpanel)s
%(grants)s""" % {
            "head": "编辑文章" if p else "写新文章",
            "revnote": review_note,
            "pubbox": pub_chk,
            "id": esc(vals["id"]), "title": esc(vals["title"]),
            "catopts": catopts, "author": author_html,
            "summary": esc(vals["summary"]), "tags": esc(vals["tags"]),
            "created_at": esc(vals["created_at"]),
            "content": esc(vals["content"]), "grants": grants_html,
            "dlpanel": dl_panel,
            "chk": "checked" if vals.get("published") else "",
        }
        actions = ('<a class="mini" href="/admin/links?id=%d">下载项管理</a>' % int(p["id"])) if p else ""
        self.send_admin(s, "编辑文章" if p else "写新文章", body, active="posts", msg=msg,
                        sub="标题、正文、分类、发布时间与下载项；下方可管理共享编辑权限",
                        actions=actions)

    def page_links(self, s, post_id, edit_id, msg):
        st = get_settings()
        if not post_id:
            return self.redirect("/admin")
        if not self.can_manage_post(s, post_id):
            log("WARNING", "越权：用户 %s 试图打开文章 #%s 的资源页" % (s.get("username"), post_id))
            return self.redirect("/admin?msg=" + quote("没有权限管理这篇文章的资源"))
        c = conn()
        p = c.execute("SELECT * FROM posts WHERE id=?", (int(post_id),)).fetchone()
        links = c.execute("SELECT * FROM links WHERE post_id=? ORDER BY sort,id",
                          (int(post_id),)).fetchall()
        editing = None
        if edit_id:
            editing = c.execute("SELECT * FROM links WHERE id=?", (int(edit_id),)).fetchone()
        c.close()
        if not p:
            return self.redirect("/admin")

        on = sum(1 for l in links if int(l["enabled"] or 0))
        rows = "".join(
            '<tr><td>%d</td><td>%s</td><td>%s</td><td class="urlcell">%s</td><td>%s</td>'
            '<td>%s</td><td class="ops"><a class="mini" href="/admin/links?id=%d&edit=%d">编辑</a>'
            '<form method="post" action="/admin/link/toggle">'
            '<input type="hidden" name="id" value="%d">'
            '<button class="mini">%s</button></form>'
            '<form method="post" action="/admin/link/delete" onsubmit="return confirm(\'删除？\')">'
            '<input type="hidden" name="id" value="%d">'
            '<input type="hidden" name="post_id" value="%d">'
            '<button class="mini danger">删除</button></form></td></tr>' % (
                l["id"], esc(l["name"]), esc(l["provider"]), esc(l["url"]),
                esc(l["code"]),
                '<span class="on">已启用</span>' if int(l["enabled"] or 0)
                else '<span class="off">已停用</span>',
                int(post_id), l["id"], l["id"],
                "停用" if int(l["enabled"] or 0) else "启用",
                l["id"], int(post_id))
            for l in links)

        ev = dict(editing) if editing else {"id": "", "name": "", "provider": "",
                                           "url": "", "code": "", "note": "", "sort": 0,
                                           "enabled": 1}
        body = """<section class="panel">
<h2>《%(ptitle)s》的下载项 <span class="adm-hint">共 %(total)d 个 / 启用 %(on)d 个</span></h2>
<p class="meta">停用的项目在前台文章页不显示，随时可再启用。</p>
<div class="adm-table">
<table class="tbl">
  <tr><th>ID</th><th>名称</th><th>网盘</th><th>链接</th><th>提取码</th><th>状态</th><th>操作</th></tr>
  %(rows)s
</table>
</div>
</section>
<section class="panel">
<h2>%(head)s</h2>
<form method="post" action="/admin/link/save" class="form">
  <input type="hidden" name="post_id" value="%(pid)s">
  <input type="hidden" name="id" value="%(id)s">
  <label>资源名称<input name="name" value="%(name)s" required></label>
  <label>网盘类型<input name="provider" value="%(provider)s" placeholder="百度网盘 / 阿里云盘 / 夸克 / OneDrive"></label>
  <label>下载链接<input name="url" value="%(url)s" placeholder="https://pan.baidu.com/s/..."></label>
  <label>提取码<input name="code" value="%(code)s"></label>
  <label>备注<input name="note" value="%(note)s" placeholder="版本号、大小、解压密码等"></label>
  <label>排序<input name="sort" value="%(sort)s"></label>
  <label class="chk"><input type="checkbox" name="enabled" value="1" %(chk)s> 启用（前台显示这个下载项）</label>
  <button class="btn" type="submit">保存资源</button>
  <a class="mini" href="/admin/links?id=%(pid)s">清空表单</a>
</form>
<p class="meta">一篇文章可以挂任意多个下载项；不想对外时取消「启用」即可，不用删。</p>
</section>""" % {
            "ptitle": esc(p["title"]), "head": "编辑资源" if editing else "新增资源",
            "pid": int(post_id), "id": esc(ev["id"]), "name": esc(ev["name"]),
            "provider": esc(ev["provider"]), "url": esc(ev["url"]), "code": esc(ev["code"]),
            "note": esc(ev["note"]), "sort": esc(ev["sort"]),
            "total": len(links), "on": on,
            "chk": "checked" if int(ev.get("enabled") or 0) else "",
            "rows": rows or '<tr><td colspan="7">还没有资源，先加一条</td></tr>',
        }
        self.send_admin(s, "下载项管理", body, active="posts", msg=msg,
                        sub="《%s》— 一篇文章可挂多个下载项" % p["title"],
                        actions='<a class="mini" href="/admin/post?id=%d">编辑文章</a>' % int(post_id))


    def page_import(self, s):
        st = get_settings()
        who = self.author_name(int(s["uid"]))
        catopts = "".join('<option value="%s"%s>%s</option>' % (
            esc(n), " selected" if n == "AI" else "", esc(n)) for n in cat_names(True))
        revhint = ('<p class="meta neednote">你的账号开启了投稿审核：导入的文章会进入「待审核」，'
                   '管理员通过后才发布。</p>') if self.needs_review(s) else ""
        body = """<section class="panel">
<h2>导入外部文章</h2>
<p class="meta">把其他博客 / 文档站的文章抓成 Markdown 存进本站，正文末尾会自动附原文链接。一次最多 20 条，每行一个 URL。</p>
<p class="meta">导入的文章署名：<b>%s</b>（导入后归到你的名下，只有你能改）。</p>
%s
<form method="post" action="/admin/import" class="form">
  <label>文章链接（每行一个）
    <textarea name="urls" rows="8" placeholder="https://songxwn.com/OpenCode-Customapi/"></textarea></label>
  <label>归入分类<select name="category">%s</select></label>
  <label class="chk"><input type="checkbox" name="published" value="1" checked> 直接发布（不勾则存草稿）</label>
  <button class="btn" type="submit">开始导入</button>
</form>
<p class="meta">只导入你有权使用的内容；抓取由服务器发起，目标站必须是公网可访问地址。</p>
</section>""" % (esc(who), revhint, catopts)
        self.send_admin(s, "导入外部文章", body, active="posts",
                        sub="把外站文章抓成 Markdown 归档进来，一次最多 20 条")

    def do_import_posts(self, s, p):
        item = getattr(self, "_files", {}).get("file")
        if item and item[1]:
            filename, raw = item
            if len(raw) > MAX_IMPORT_BYTES:
                return self.redirect("/admin?tab=backup&msg=" + quote("文件超过 80 MB"))
            try:
                text = raw.decode("utf-8-sig")
            except UnicodeDecodeError:
                try:
                    text = raw.decode("gb18030")
                except Exception:
                    return self.redirect("/admin?tab=backup&msg=" + quote("文件编码无法识别，请用 UTF-8 JSON"))
        else:
            text = p.get("json") or ""
            filename = "粘贴内容"
        text = text.strip()
        if not text:
            return self.redirect("/admin?tab=backup&msg=" + quote("没有收到备份文件，也没有粘贴 JSON"))
        try:
            payload = json.loads(text)
        except Exception as e:
            log("WARNING", "文章导入失败：JSON 解析错误 %s" % e)
            return self.redirect("/admin?tab=backup&msg=" + quote("JSON 解析失败：%s" % e))
        mode = p.get("mode") or "merge"
        try:
            stats = import_posts_data(payload, mode, int(s["uid"]))
        except Exception as e:
            log_exc("文章导入")
            return self.redirect("/admin?tab=backup&msg=" + quote("导入失败：%s" % e))
        mode_cn = {"merge": "合并", "overwrite": "覆盖同篇", "append": "追加"}.get(stats["mode"], stats["mode"])
        msg = ("导入完成（%s）：新增 %d 篇，覆盖 %d 篇，跳过 %d 篇，导入下载项 %d 条，补充分类 %d 个"
               % (mode_cn, stats["posts"], stats["updated"], stats["skipped"],
                  stats["links"], stats["categories"]))
        if stats["errors"]:
            msg += "；%d 条记录有问题已跳过" % len(stats["errors"])
        log("INFO", "文章导入 %s：%s（备份 %s）" % (filename, msg, stats["backup"]))
        return self.redirect("/admin?tab=backup&msg=" + quote(msg))

    def do_import(self, s, p):
        st = get_settings()
        cat = p.get("category") or DEFAULT_CAT
        if cat not in cat_names(False):
            cat = DEFAULT_CAT
        pub = 1 if p.get("published") else 0
        pend = 1 if self.needs_review(s) else 0
        if pend:
            pub = 0
        aid = int(s["uid"])
        aname = self.author_name(aid)
        urls = [u.strip() for u in (p.get("urls") or "").splitlines() if u.strip()][:20]
        if not urls:
            return self.redirect("/admin/import")
        c = conn()
        rows, okn = [], 0
        for u in urls:
            try:
                ok, msg = import_from_url(u, cat, pub, c, aid, aname, pend)
            except Exception:
                log_exc("导入 " + u)
                ok, msg = False, "处理异常，详见日志"
            if ok:
                okn += 1
                log("INFO", "导入外部文章成功：%s <- %s（作者 %s）" % (msg, u, aname))
            else:
                log("WARNING", "导入外部文章失败（%s）：%s" % (msg, u))
            rows.append('<tr><td class="urlcell">%s</td><td>%s</td><td>%s</td></tr>' % (
                esc(u), "成功" if ok else "跳过/失败", esc(msg)))
        c.close()
        body = """<section class="panel">
<h2>导入结果 <span class="adm-hint">成功 %d / %d</span></h2>
<p class="meta">归入分类「%s」；失败的原因写在说明列（原站 404、反爬、正文提取失败等）。</p>
<div class="adm-table">
<table class="tbl"><tr><th>链接</th><th>结果</th><th>说明</th></tr>%s</table>
</div>
</section>""" % (
            okn, len(urls), esc(cat), "".join(rows))
        self.send_admin(s, "导入结果", body, active="posts",
                        sub="成功 %d 篇 / 共 %d 条" % (okn, len(urls)),
                        actions='<a class="btn" href="/admin/import">继续导入</a>')


def sys_stderr_write(msg):
    try:
        os.write(2, msg.encode("utf-8", "replace"))
    except Exception:
        pass


class ThreadedHTTPServer(ThreadingMixIn, HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


class ReusableThreadedHTTPServer(ThreadedHTTPServer):
    """多进程模式下每个 worker 绑定同一端口，由内核 SO_REUSEPORT 分流。"""
    def server_bind(self):
        if hasattr(socket, "SO_REUSEPORT"):
            try:
                self.socket.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEPORT, 1)
            except OSError:
                pass
        ThreadedHTTPServer.server_bind(self)


def start_log_cleaner():
    t = threading.Thread(target=log_cleaner_loop)
    t.daemon = True
    t.start()


def spawn_cleaner_process():
    """多进程模式下把日志清理放到独立子进程，避免主进程带着线程 fork。"""
    pid = os.fork()
    if pid == 0:
        try:
            signal.signal(signal.SIGTERM, signal.SIG_DFL)
            signal.signal(signal.SIGINT, signal.SIG_DFL)
            log_cleaner_loop()
        except BaseException:
            try:
                log_exc("cleaner")
            except Exception:
                pass
            os._exit(1)
        os._exit(0)
    return pid


def serve_threaded():
    srv = ThreadedHTTPServer((HOST, PORT), Handler)
    sys_stderr_write("[myblog] listening on %s:%d (thread)\n" % (HOST, PORT))
    log("INFO", "服务启动，监听 %s:%d（单进程多线程，日志级别 %s）" % (
        HOST, PORT, log_cfg()["level"]))
    start_log_cleaner()
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        pass
    log("INFO", "服务停止")


def serve_multiprocess(workers):
    """预 fork 多个 worker；每个 worker 再启用多线程。

    主进程只负责拉起/回收 worker 和转发 SIGTERM，不处理请求。
    这样 systemd 的 MainPID 仍是主进程，worker 崩溃会自动补一个。
    """
    if not hasattr(os, "fork") or not hasattr(socket, "SO_REUSEPORT"):
        log("WARNING", "当前系统不支持 fork / SO_REUSEPORT，回退为单进程多线程")
        return serve_threaded()
    workers = max(2, min(8, int(workers or 4)))
    children = {}
    stopping = [False]

    def stop_children(signum, frame):
        stopping[0] = True
        for pid in list(children.keys()):
            try:
                os.kill(pid, signal.SIGTERM)
            except OSError:
                pass

    def spawn():
        pid = os.fork()
        if pid == 0:
            # 子进程：只服务，不跑清理线程；收到 SIGTERM 直接退出
            try:
                signal.signal(signal.SIGTERM, signal.SIG_DFL)
                signal.signal(signal.SIGINT, signal.SIG_DFL)
                srv = ReusableThreadedHTTPServer((HOST, PORT), Handler)
                srv.serve_forever()
            except BaseException:
                try:
                    log_exc("worker")
                except Exception:
                    pass
                os._exit(1)
            os._exit(0)
        return pid

    signal.signal(signal.SIGTERM, stop_children)
    signal.signal(signal.SIGINT, stop_children)
    cleaner = [spawn_cleaner_process()]
    ACTIVE_RUNTIME.update({"mode": "process", "workers": workers, "pid": os.getpid()})
    for _ in range(workers):
        pid = spawn()
        children[pid] = 1
        log("INFO", "启动 worker PID %d" % pid)
    sys_stderr_write("[myblog] listening on %s:%d (process x%d)\n" % (HOST, PORT, workers))
    log("INFO", "服务启动，监听 %s:%d（多进程 %d workers，日志级别 %s）" % (
        HOST, PORT, workers, log_cfg()["level"]))
    try:
        while not stopping[0]:
            try:
                pid, status = os.waitpid(-1, 0)
            except InterruptedError:
                continue
            except ChildProcessError:
                break
            if pid == cleaner[0]:
                cleaner[0] = None
                if not stopping[0]:
                    log("WARNING", "日志清理进程退出（status=%s），自动补一个" % status)
                    cleaner[0] = spawn_cleaner_process()
                continue
            if pid in children:
                children.pop(pid, None)
                if not stopping[0]:
                    log("WARNING", "worker PID %d 退出（status=%s），自动补一个" % (pid, status))
                    newpid = spawn()
                    children[newpid] = 1
    finally:
        for pid in list(children.keys()) + ([cleaner[0]] if cleaner[0] else []):
            try:
                os.kill(pid, signal.SIGTERM)
            except OSError:
                pass
        for pid in list(children.keys()) + ([cleaner[0]] if cleaner[0] else []):
            try:
                os.waitpid(pid, 0)
            except OSError:
                pass
    log("INFO", "服务停止")


def main():
    init_db()
    try:
        prune_access_log()
    except Exception:
        log_exc("启动时裁剪访问日志")
    runtime = runtime_config()
    ACTIVE_RUNTIME.update({"mode": runtime["mode"], "workers": runtime["workers"],
                           "pid": os.getpid()})
    if runtime["requested_mode"] == "process" and not runtime["process_supported"]:
        log("WARNING", "请求多进程但系统不支持，已回退单进程多线程")
    if runtime["mode"] == "process":
        serve_multiprocess(runtime["workers"])
    else:
        serve_threaded()


def admin_cli(argv):
    """服务器侧管理员应急：重置管理员密码 / 解除登录锁定（不在网页暴露）。"""
    import argparse
    parser = argparse.ArgumentParser(
        prog="app.py", description="myblog 管理员应急工具（在服务器上执行）")
    sub = parser.add_subparsers(dest="cmd")
    r = sub.add_parser("reset-admin", help="重置/创建管理员：恢复启用、管理员角色并清除锁定")
    r.add_argument("--username", default="admin", help="管理员用户名，默认 admin")
    r.add_argument("--password", required=True, help="新密码（至少 8 位）")
    u = sub.add_parser("unlock-admin", help="只解除登录失败锁定")
    u.add_argument("--username", default="admin", help="管理员用户名，默认 admin")
    args = parser.parse_args(argv)
    if not getattr(args, "cmd", None):
        parser.print_help()
        return 2

    init_db()
    c = conn()
    try:
        row = c.execute("SELECT * FROM users WHERE username=?", (args.username,)).fetchone()
        if args.cmd == "reset-admin":
            if len(args.password or "") < 8:
                print("密码至少 8 位，未修改。")
                return 1
            if row:
                c.execute(
                    "UPDATE users SET password=?, role='admin', enabled=1, need_review=0,"
                    " failed_count=0, locked_until=0 WHERE id=?",
                    (hash_pw(args.password), int(row["id"])))
                print("已重置管理员 %s：密码已更新，角色=admin，状态=启用，锁定已清除。" % args.username)
            else:
                c.execute(
                    "INSERT INTO users (username,password,realname,role,enabled,need_review,created_at)"
                    " VALUES (?,?,?,?,1,0,?)",
                    (args.username, hash_pw(args.password), args.username, "admin", now_str()))
                print("管理员 %s 不存在，已创建（角色=admin，状态=启用）。" % args.username)
            c.commit()
        else:
            if not row:
                print("用户 %s 不存在，无法解锁。" % args.username)
                return 1
            c.execute("UPDATE users SET failed_count=0, locked_until=0 WHERE id=?", (int(row["id"]),))
            c.commit()
            print("已解除 %s 的登录失败锁定（failed_count=0，locked_until=0）。" % args.username)
            if not int(row["enabled"] or 0):
                print("注意：该账号当前仍是「停用」状态；需要恢复登录请执行 reset-admin。")
        return 0
    finally:
        c.close()


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] in ("reset-admin", "unlock-admin"):
        sys.exit(admin_cli(sys.argv[1:]))
    main()

