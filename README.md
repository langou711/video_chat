# 随机视频聊天

一个双人随机视频聊天项目。用户注册并登录后可以开始匹配，等待时可以取消。匹配成功后，双方可以在浏览器里进行音视频通话，挂断后可以再次匹配。

- 前端使用 React、TypeScript 和 Vite。
- 后端使用 Go、Gin 和 Gorilla WebSocket。MySQL 存储用户资料，Redis 保存登录会话，Go 在内存中管理等待和配对。
- WebSocket 传递匹配结果和 WebRTC 信令。音视频通过浏览器的 WebRTC 连接传输。

## Docker Compose 一键启动

启动 Docker Desktop 或 Docker Engine。从仓库根目录运行一条命令即可构建前端和后端镜像，并启动 MySQL 和 Redis。

```sh
docker compose up -d --build --wait
```

启动后，默认打开 [http://127.0.0.1:9090/](http://127.0.0.1:9090/)。如果在 `.env` 或终端中设置了 `RVC_WEB_PORT`，请使用对应端口。例如，直接复制 `.env.example` 为 `.env` 后，访问地址为 [http://127.0.0.1:8088/](http://127.0.0.1:8088/)。

注册两个不同账号，在两个浏览器标签页分别登录，点击「开始匹配」并允许摄像头和麦克风权限，即可在本机验收通话。

- [前端 Dockerfile](frontend/Dockerfile) 构建 React 网页，由 Nginx 提供网页并转发 HTTP 和 WebSocket 请求。
- [后端 Dockerfile](backend/Dockerfile) 构建并运行 Go 服务。后端、MySQL 和 Redis 在 Compose 内部网络通信。
- MySQL 和 Redis 使用命名卷保存数据。MySQL 首次初始化时会执行[建表 SQL](docker/mysql/001_users.sql)。

`--wait` 会等待服务通过健康检查。可用下面两条命令查看状态和停止服务。`stop` 会保留数据卷。

```sh
docker compose ps
docker compose stop
```

Compose 提供固定的本机演示密码和签名密钥，网站端口仅绑定 `127.0.0.1`。如需改端口或自定义凭据，可参照 [`.env.example`](.env.example) 在仓库根目录创建 `.env`。为新数据卷设置自己的 MySQL 密码时，请在第一次启动前配置。已有数据卷继续使用初始化时的密码。

## HTTP 接口

带请求体的接口接收 `application/json`。需要登录的接口在请求头中带上 `Authorization: Bearer <access_token>`。接口失败时响应包含 `message`。

| 方法与路径 | 凭据 | 请求参数 | 成功响应 |
| --- | --- | --- | --- |
| `GET /healthz` | 无 | 无 | `200`，`{"health":"ok"}` |
| `POST /user/register` | 无 | `username`、`password`、`confirm_password` | `201`，注册成功提示 |
| `POST /user/login` | 用户名和密码 | `username`、`password` | `200`，返回访问令牌和刷新令牌 |
| `POST /user/refresh` | 刷新令牌 | `id`（数字）、`refresh_token` | `200`，返回更新后的令牌 |
| `POST /user/changepassword` | 用户名和旧密码 | `username`、`old_password`、`new_password`、`confirm_password` | `200`，提示重新登录 |
| `GET /user/info/:id` | 无 | 路径参数 `id` | `200`，返回 `id`、`username`、`bio` |
| `POST /user/changename` | 访问令牌 | `new_username` | `200`，用户名修改成功提示 |
| `POST /user/changebio` | 访问令牌 | `bio` | `200`，简介修改成功提示 |
| `POST /user/logout` | 访问令牌 | 空 | `200`，退出登录并关闭该会话的 WebSocket |

登录和刷新成功时，响应字段是 `access_token`、`refresh_token`、`token_type` 和 `expires_in`。访问令牌有效期为 900 秒。

### 后端存活检查

Compose 在后端容器内定期请求 `GET /healthz`，后端通过健康检查后才启动 Web 服务。该接口只检查 Go HTTP 服务能否响应，不检查 MySQL 和 Redis 是否可用。Gin 不记录该路径的访问日志。

```sh
docker compose exec backend wget -qO- http://127.0.0.1:8080/healthz
```

## WebSocket 接口

连接 `GET /ws` 后，客户端先发送一条 JSON 文本消息 `{"type":"auth","access_token":"<access_token>"}`。服务器回复 `auth_ok` 后，客户端可以发送匹配和通话消息。

| 客户端消息 `type` | 附加字段 | 用途 |
| --- | --- | --- |
| `match_start` | 空 | 开始匹配。等待时收到 `match_waiting`，配对时收到 `match_found` |
| `match_cancel` | `ticket_id` | 取消当前等待。成功时收到 `match_cancelled` |
| `match_end` | `match_id` | 结束当前配对。双方收到 `match_ended` |
| `webrtc_offer` | `match_id`、`sdp` | 发起方发送 Offer，服务器转发给对端 |
| `webrtc_answer` | `match_id`、`sdp` | 应答方发送 Answer，服务器转发给对端 |
| `webrtc_ice_candidate` | `match_id`、`candidate` 对象 | 双向转发 ICE 候选 |

`match_waiting` 提供 `ticket_id`，`match_found` 提供 `match_id`、`peer_user_id` 和 `initiator`。匹配编号和等待编号使用字符串。

## 本机运行

需要 Go 1.26.4 或更高的兼容版本、Node.js 20 系列的 20.19 及以上版本或 Node.js 22.12 及以上版本，以及本机运行的 MySQL 和 Redis。MySQL 使用 `random_video_chat` 数据库和同名数据库用户，默认连接端口是 `13306`。Redis 默认端口是 `16379`，可分别通过 `RVC_MYSQL_PORT` 和 `RVC_REDIS_PORT` 调整。

<details>
<summary>初始化 MySQL 用户表</summary>

创建 `random_video_chat` 数据库后，在该数据库中执行以下 SQL，并给应用数据库用户授权。

```sql
CREATE TABLE users (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    username VARBINARY(30) NOT NULL,
    password_hash VARCHAR(60) CHARACTER SET ascii NOT NULL,
    bio VARCHAR(100) CHARACTER SET utf8mb4 NOT NULL DEFAULT '',
    PRIMARY KEY (id),
    UNIQUE KEY ux_users_username (username)
) ENGINE=InnoDB;
```

</details>

在仓库根目录打开 PowerShell，设置数据库密码和签名密钥，然后启动后端。签名密钥至少为 32 字节。

```powershell
$env:RVC_MYSQL_PASSWORD = '你的数据库用户密码'
$env:RVC_JWT_SIGNING_KEY = '你自己生成的至少 32 字节的随机密钥'
Set-Location backend
go run ./cmd/server
```

另开一个终端，在仓库根目录启动前端。

```powershell
Set-Location frontend
npm.cmd ci
npm.cmd run dev
```

打开 [http://127.0.0.1:5173/](http://127.0.0.1:5173/)。Vite 会将 `/user` 和 `/ws` 转发到默认监听 `127.0.0.1:8080` 的 Go 服务。可在两个浏览器标签页分别登录不同账号，验证匹配和通话。
