# 墨签 InkNote

打开网页，写下内容，把地址发给另一台设备。双方都能直接编辑，内容实时同步，最后一次修改 **7 天后自动过期**。无需登录、注册或配置外部数据库。

支持 Linux AMD64 和 ARM64。可以部署在服务器、支持 Docker 的 NAS 或运行 Linux 容器的 Docker Desktop 上，无需安装飞牛系统。便签保存在部署设备的 SQLite 数据库中。

**任何知道或猜到地址的人都能读写和清空便签。** 四位地址容易枚举，请勿存放密码、隐私或重要资料。建议只在可信网络使用。

[Docker Hub](https://hub.docker.com/r/stevensign/inknote) · [Compose 文件](compose.yaml) · [配置示例](.env.example) · [旧版单管理员说明](docs/legacy.md)

## 用 Docker Compose 启动

仅需 Docker 和 Compose V2 或更新版本。在独立目录中保存 [compose.yaml](https://raw.githubusercontent.com/steven754/inknote-fnos/v0.3.1/compose.yaml)，也可以在终端执行以下命令。

```sh
mkdir inknote && cd inknote
curl -fL https://raw.githubusercontent.com/steven754/inknote-fnos/v0.3.1/compose.yaml -o compose.yaml
docker compose up -d
docker compose ps
```

打开 [http://127.0.0.1:18736/](http://127.0.0.1:18736/)。首次启动自动拉取 `stevensign/inknote:0.3.1` 和创建数据卷。镜像根据宿主机选择架构，无需指定 `platform`。健康检查访问 `/healthz`，不会生成新便签。

### 在手机或另一台电脑访问

默认只允许宿主机访问。在 `compose.yaml` 同级创建文本文件 `.env`，将示例 IP 换成**部署设备的局域网 IP**，再执行 `docker compose up -d`。

```dotenv
INKNOTE_BIND=192.168.1.50
INKNOTE_PORT=18736
```

例如在手机上打开 `http://192.168.1.50:18736/`。使用 NAS 图形界面时，也可以在项目环境变量中填写这两项。端口被占用时只改 `INKNOTE_PORT`，容器内仍使用 18736。绑定 `0.0.0.0` 会在所有 IPv4 接口开放免密读写。

反向代理请使用独立域名的根路径和 HTTPS，保留原始 Host，允许 `/events` 的 WebSocket 升级。公网部署请在代理层限制访问范围和请求频率。不要用首页做监控探针。

<details>
<summary>直接使用 docker run</summary>

与 Compose 方式任选一种。直接运行镜像时须显式传入 `INKNOTE_QUICK=1`，以兼容使用管理员密码的旧实例。

```sh
docker run -d --name inknote --restart unless-stopped \
  -p 127.0.0.1:18736:18736 -e INKNOTE_QUICK=1 \
  -v inknote-data:/data --read-only --cap-drop ALL \
  --security-opt no-new-privileges:true stevensign/inknote:0.3.1
```

这里的数据卷名为 `inknote-data`，与 Compose 默认创建的卷不同。

</details>

## 使用方式

- 每次打开根地址会分配一个未占用的四位小写字母地址，例如 `/abcd`。四位地址用完后才分配五位。点击右上角加号可另开新页。
- 刷新或分享完整地址可回到同一张便签。点击左上角可切换到已有地址。无效、不存在或已过期的地址会跳到新的空白页。
- 修改正文或手动格式会重置 7 天有效期，单纯查看不会延期。空白页也保留 7 天。过期的地址可能分配给其他人。
- 关闭页面前等待「已同步」。没有账号、后台、列表和历史恢复，正文上限 512 KiB，同步数据上限 3 MiB。

![墨签自动识别 Markdown 并显示语法高亮](docs/quick-desktop.png)

<details>
<summary>在手机上预览同一张便签</summary>

<img src="docs/quick-mobile.png" alt="手机上的 Markdown 预览" width="360">

</details>

## 编辑内容

- 默认开启自动识别。输入、粘贴或收到其他设备的编辑后会判断格式。支持纯文本、Markdown、JSON、YAML、JavaScript、TypeScript、Python、SQL、HTML 和 CSS。识别结果只控制显示，不会自动改写正文。
- 点击顶部的格式菜单可手动固定格式。这个选择随便签同步，刷新或在另一台设备打开仍生效。选回「自动识别」即可恢复自动切换。片段很短或语法相近时可能误判。
- 代码编辑器按需加载，支持高亮、行号、缩进和查找。JSON 可点击「格式化」整理缩进。Markdown 可切换编辑与预览。
- 从网页或文档复制包含标题、粗体、列表、表格的内容，可在自动模式的纯文本页或 Markdown 编辑区粘贴，转换为 Markdown。保留常见结构，不保证还原字体、颜色、图片或复杂表格。只想粘贴原文可先指定「纯文本」。

## 数据、更新与卸载

Compose 把项目的 `notes` 命名卷挂载到 `/data`，其中的 `inknote.db` 保存便签。数据库为明文。请只运行一个实例，避免多个容器同时操作同一个数据库。

| 操作 | 命令与影响 |
| --- | --- |
| 查看状态和日志 | `docker compose ps` 和 `docker compose logs --tail 50` |
| 停止后备份 | `docker compose stop`，再执行 `docker compose cp inknote:/data/. ./inknote-backup`，完成后 `docker compose start`。每次备份请选择新的空目录，保存完整数据和可能存在的 WAL 文件。 |
| 更新 | 将 Compose 中的镜像标签改为目标版本，然后执行 `docker compose pull` 和 `docker compose up -d`。保留原项目名和卷名。 |
| 卸载并保留数据 | `docker compose down`。在同一项目中再次启动可继续使用未过期便签。 |
| 彻底删除本项目数据 | **不可恢复。** 确认项目和备份后执行 `docker compose down --volumes`，会删除此项目的命名卷。外部备份和宿主机绑定目录不会随之删除。 |

需要文件夹映射时，可将服务下的 `notes:/data` 替换为 `./data:/data`，并提前确保该目录允许容器用户 `10001:10001` 读写。更换挂载方式不会自动迁移已有数据。

**从免密版 0.3.0 更新**时，原 `compose.quick.yaml` 文件名仍可使用。请在原项目目录保留服务名、挂载、地址和端口设置，只将镜像改为 `stevensign/inknote:0.3.1`，再执行 `docker compose -f compose.quick.yaml up -d`。

请勿直接复用单管理员或协作版数据卷。启用免密模式时，旧的无密码公开可编辑便签会按最后修改时间重新计算 7 天有效期，已经过期的便签会被清除。

## 从源码构建

克隆仓库后在根目录运行。Dockerfile 使用 Node.js 和 Go 分阶段编译并执行 Go 测试和 vet，最终镜像使用非 root 用户运行。构建需要联网获取依赖。

```sh
docker build -t inknote:local .
INKNOTE_IMAGE=inknote:local docker compose up -d --pull never
```

长期使用本地构建时，在 `.env` 中设置 `INKNOTE_IMAGE=inknote:local`。需要还原为发布版时删除此设置。

本地回归需要 Node.js 22 和 Go 1.24.13。运行 `npm ci`、`npm run build`、`go test -race ./server` 和 `go vet ./server`。构建本地镜像后可用 `INKNOTE_IMAGE=inknote:local node test/docker.cjs` 验证健康状态、免密编辑和重建后的数据保留。该测试使用随机临时项目，结束后清理该测试项目的卷。

[第三方组件许可](THIRD_PARTY.txt)
