# 旧版单管理员模式

<details>
<summary>展开查看管理模式的登录、分享、旧版部署包及飞牛本地调试说明</summary>

未启用 `INKNOTE_QUICK` 的原有实例保留原来的管理模式和独立密码。以下为该模式的说明和截图。新部署免密版请使用[仓库根目录的 Compose 文件](../compose.yaml)。

在自己的 NAS 上用网址打开文本便签。前端资源随程序打包，二维码在浏览器中生成。仅向部署地址发起数据请求，不依赖第三方便签服务。内置一个管理身份，每张便签可设置单独的访客权限。

[下载 Docker Compose 部署包](https://github.com/steven754/inknote-fnos/releases/download/v0.1.0/inknote-0.1.0-docker.zip) · [部署步骤](#docker-compose) · [发布说明和校验文件](https://github.com/steven754/inknote-fnos/releases/tag/v0.1.0) · [在线说明](https://github.com/steven754/inknote-fnos/tree/v0.1.0#readme)

![墨签桌面编辑界面](desktop.png)

<details>
<summary>查看分享设置和手机界面</summary>

![便签分享设置](sharing.png)

<img src="mobile.png" width="320" alt="墨签手机界面">

</details>

### 管理模式的使用方法

登录后打开 /123、/work、/工作笔记 等地址，或者点击「新建便签」输入地址。首次输入后自动保存，根路径指向 /home。地址区分大小写，支持 1 到 80 个字母、汉字、数字、下划线、短横线和点，不能以点开头。系统保留 api、events、assets、healthz、favicon.ico、logo.png。

分享面板可改地址，可选择随机生成。短地址与长地址权限完全一致。首次写入默认为私有，点击「分享」后可选公开只读或公开可编辑，密码可以留空。保存设置后可扫码或复制链接。改地址使旧地址失效。私有模式下只接受管理登录，访客密码仅在公开模式生效。公开模式下移除已有密码需勾选「移除密码」。

- 免密公开意味着知道或猜到地址的人都能按设定访问。公开可编辑不允许访客修改权限、管理历史或删除便签，但访客可覆盖或清空正文。请只对可信人员开放编辑。
- 一次性领取开启后访客需点击确认。首次领取时服务端先删除便签和历史，再返回内容，传输中断不能再次领取。到期也会永久删除。删除不保证清除其他设备已经复制的内容、磁盘物理痕迹或备份。
- 「我的便签」可按地址及正文前 95 个字符筛选、查看收藏和回收站，或导出所有当前正文（含回收站）。最近 30 次非空正文变更可回退。回收站最多保留 7 天，若更早到期则提前删除。恢复为私有。
- 单张便签正文上限 512 KiB，协作状态上限 3 MiB。活跃页面使用 WebSocket 通知和 Yjs 合并并发编辑，同时有定时刷新兜底。临时断网时保持页面开启，等待重新连接和已同步提示。没有持久离线草稿。Markdown 预览禁用远程图片及链接。仅支持文本类内容，暂无附件。
- 默认数据是本地 SQLite 明文。管理密码及访客密码的作用是控制访问，没有端到端加密。使用专属域名和 HTTPS，代理应保留 Host、Origin、X-Forwarded-Proto 以及 /events 的 WebSocket 升级。个人自托管测试版，不建议直接对陌生人开放可写服务。对外部署请配置流量和请求限制及备份。

### Docker Compose

请下载文件名以 `-docker.zip` 结尾的部署包。源码包需要先按下方说明编译，再进入 `build/docker/` 目录。

解压 Docker 包，进入含 compose.yaml 的目录。复制 .env.example 为 .env 并填写独立管理密码（8 到 72 字节），不要提交或公开 .env。默认绑定 127.0.0.1，仅宿主机可访问。需要同一局域网设备使用时，可将 INKNOTE_BIND 设为 NAS 内网地址。默认端口为 18736。运行以下命令。

```sh
docker compose config --quiet
docker compose up -d --build
docker compose ps
```

浏览器打开 http://127.0.0.1:18736/ 或 http://NAS内网地址:18736/ 。运行需要 Docker Compose V2 和 BuildKit，交付包附带 linux/amd64 和 linux/arm64 二进制，无需联网拉取基础镜像。Docker 数据保存在 notes 命名卷。更新时使用相同的项目名及数据卷，切勿使用 down -v。备份前建议停止服务，复制整个 /data 卷。修改 .env 管理密码后需重新创建容器，所有设备重新登录。容器仅运行单个服务实例。

### 飞牛本地调试

x86_64 设备使用 amd64 包，ARM64 设备使用 arm64 包。官方 fnpack 生成的未签名 FPK 仅用于本地调试。清单最低 fnOS 1.2.1200，使用独立 HTTP 端口 18736、非 root 用户和独立管理密码，启动健康检查使用 curl。安装时在向导中设置密码。数据位于 TRIM_PKGVAR/data，管理密码保存在受限文件 TRIM_PKGVAR/.admin-password。此版本未在真实 NAS 验收，也没有提交应用中心。Docker 与 FPK 请选择其中一种安装方式，默认端口相同。

</details>

## 从源码构建

使用 Go 1.24.13、Node.js 22、npm 和 Bash。在源码根目录执行 ./build.sh。需要同时生成未签名本地调试包时，设置 FNPACK 为官方 fnpack 可执行文件的绝对路径。脚本生成 build/docker/ 部署目录及当前平台的 build/inknote。执行 ./build/inknote -preview 可运行临时本机预览，登录链接仅供自己使用，重启生成新密码，数据保存在当前目录的 data 下。不要在生产目录使用 -preview。免密码模式设置 `INKNOTE_QUICK=1`，管理模式设置 `INKNOTE_ADMIN_PASSWORD`。两种模式均可通过 `INKNOTE_ADDR` 和 `INKNOTE_DATA` 指定监听地址和数据目录。

构建脚本运行 Go 测试和 go vet。浏览器回归使用独立临时目录，安装 Chrome 后运行 INKNOTE_BIN=./build/inknote npm test。使用 WebKit 时指定 WEBKIT=1 和相应的 WEBKIT_PATH。开源组件许可见 THIRD_PARTY.txt。
