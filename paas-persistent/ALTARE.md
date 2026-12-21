# Altare 部署说明（US 出口版）

Altare 不能自己构建 Dockerfile，只能拉现成镜像，所以流程是：
GitHub Actions 构建并推送镜像到 GHCR → Altare 用 Docker image 方式拉取。

## 1. 构建镜像

推送到 `main` 且改动了 `paas-persistent/` 时，`.github/workflows/docker.yml`
会自动构建并推送：

```
ghcr.io/weynidrop/cf-sstp-home-broadband-skill:latest
```

也可以在仓库 Actions 页手动运行 "Build and publish image"。

首次推送后，去 GitHub 个人页 → Packages → 该镜像 → Package settings，
确认可见性为 **Public**（Altare 控制台目前只支持公开镜像）。
镜像里不含任何密钥：UUID 和订阅 token 全部走环境变量注入。

## 2. 在 Altare 创建 App

console.altare.gg → Apps → New app → **Docker image**：

| 字段 | 值 |
| --- | --- |
| Image | `ghcr.io/weynidrop/cf-sstp-home-broadband-skill:latest` |
| Port | `8080` |
| 区域 | Singapore（离国内近） |
| 内存 | 512 MiB ~ 1 GiB 足够，不要用默认占满 4 GiB |

环境变量：

| 变量 | 值 |
| --- | --- |
| `CLIENT_UUID` | 自己生成一个 UUID，如 `uuidgen` |
| `FEED_TOKEN` | 自己生成一段随机串（16~128 位字母/数字/`-`/`_`），如 `openssl rand -hex 16` |
| `PUBLIC_HOSTNAME` | 你的 Altare 地址，如 `<app名>.go.altare.global`（app 名被占用时会带随机后缀，以控制台实际分配为准；填错了改变量重启即可，订阅链接会重新生成） |

`PORT` 不用填，默认 8080，与上面 Port 字段一致即可。

## 3. 订阅地址

容器启动后（首次启动要拉 VPN Gate 列表生成种子，稍等几十秒）：

```
https://<PUBLIC_HOSTNAME>/feed-<FEED_TOKEN>
```

里面是 Base64 的 vless 链接列表（小火箭 / v2rayN 用），目前只有美国一个出口（`/ch/us`）。

Clash / Mihomo 客户端不认 Base64 列表，用 YAML 订阅地址：

```
https://<PUBLIC_HOSTNAME>/clash-<FEED_TOKEN>
```

## 注意

- 启动时若 VPN Gate 当下没有可达的美国 TCP 网关，容器会重试 5 次后退出，
  靠平台重启再试；日志里能看到原因。
- 之后每 45 分钟自动拉新换血（`REFRESH_SECONDS` 可调），同国 fallback 自动切备。
- 出口是公开志愿者家宽，会下线、会换 IP；不要登录主力银行/券商账号。
- 部署前请自行确认平台条款对代理/VPN 类用途的规定。


## 管理前端

设置环境变量 `ADMIN_PASSWORD`（至少 12 位）后，打开
`https://<PUBLIC_HOSTNAME>/admin/` 登录管理：查看出口池状态/延迟、
手动立即刷新、修改自动刷新频率（5–1440 分钟，保存后立即按新频率计时；
有持久化目录时跨重启保留）。不设置该变量则管理前端关闭。

防暴力破解：同一 IP 连续 5 次登录失败锁定 15 分钟（重复触发翻倍，
上限 2 小时）；10 分钟内全局失败 20 次锁定全部登录 15 分钟；失败响应
延迟 1 秒；会话为随机令牌 + HttpOnly/Secure/SameSite=Strict Cookie，
12 小时过期。


## 多地区出口

默认开放 JP,KR,HK,TW,SG,US,CA,DE 八个地区的家宽出口，每地区最多
4 条（种子 4 + 刷新池 4）。可用环境变量 `COUNTRIES` 覆盖
（逗号分隔的 ISO 国家码，如 `JP,US`）。某地区当轮拿不到种子时自动
跳过该地区（或复用 /data 里的上次种子），不影响其他地区启动。
Clash 订阅里每地区有 VMess/VLESS 两个节点，自动选择组跨地区测速。
