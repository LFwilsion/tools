# Tools

[![GitHub stars](https://img.shields.io/github/stars/LFwilsion/tools?style=flat&logo=github&label=Stars)](https://github.com/LFwilsion/tools/stargazers)

开发测试常用工具，不用于保管真实资产。请勿向本系统导入真实资产的助记词、私钥或生产验证码种子。

| 菜单 | 支持的功能 |
| --- | --- |
| 谷歌验证码 | 添加、搜索、编辑和删除账号，查看和复制动态验证码。支持导入 Google Authenticator 迁移二维码，以及将一个或多个账号导出为标准验证器二维码或 Google 迁移二维码。 |
| Cron 表达式 | 编辑 Quartz 表达式，选择常用定时和 UTC 偏移，预览接下来 8 次触发时间。 |
| 助记词 | 支持逐词编辑、整组粘贴及英文截图的浏览器本地 OCR；核对后加密保存，可查看和导出原图。 |
| IP | 检测当前公网 IPv4 / IPv6，查询指定 IP 的地区、运营商、组织、ASN 与时区，支持复制和备用检测服务。 |
| 换算 | 支持多行时间戳与日期时间独立转换和对比，每行可选择单位与 UTC 偏移；支持二、八、十、十六进制整数换算。 |

## IP 查询

支持浏览器当前网络出口的 IPv4 / IPv6 检测、指定 IP 归属查询和地址复制。检测结果可能受代理或 VPN 影响；检测失败不代表没有 IPv6。公网检测优先使用 ident.me，失败时尝试 IP.SB，详情查询使用 IPWhois；相关 IP 会发送至第三方，不保存查询历史。归属信息仅供参考，不代表设备实际位置。切换代理或 TUN 后，网络连接可能需要时间恢复；结果反映检测请求实际使用的出口。

## 界面预览
![Tools 谷歌验证码界面](docs/images/tools-code.png)

![Tools 多行时间戳转换界面](docs/images/tools-convert.png)

## Docker 部署

源码构建使用完整项目；免构建使用 [Release](https://github.com/LFwilsion/tools/releases/tag/v1.0.3) 中的 `tools-deploy-v1.0.3.zip`。两者均需要 Docker Compose 和 OpenSSL。仅下载镜像可运行 `docker pull laughingliu/tools:v1.0.3`，不会自动启动服务。

1. 在项目根目录编辑 `.env`，设置 `TOOLS_ADMIN_USERNAME` 和 `TOOLS_ADMIN_PASSWORD`。密码至少 6 个字节。若 `.env` 尚不存在，先运行 `install -m 600 .env.example .env`。
2. 运行 `sh scripts/init.sh` 生成本机独立主密钥；常规 Docker Engine 的 Linux 主机首次部署时，再运行 `sudo chown 10001:10001 ./data`。
3. 选择一种方式启动：

   ```sh
   docker compose up -d                  # 拉取 laughingliu/tools:v1.0.3，无需本地构建
   docker compose -f compose.yaml -f compose.build.yaml up -d --build  # 从源码构建（二选一）
   ```

4. 打开 `http://localhost:8848`，使用配置的账号和密码登录。

SQLite 数据库位于 `./data/tools.db`，容器以 UID `10001` 写入。备份或迁移前运行 `docker compose stop`，保存整个 `data/` 和 `secrets/master.key`；恢复时停服放回原位置并恢复目录权限。升级前先备份，再更换镜像版本并运行 `docker compose pull && docker compose up -d`；数据库不兼容时须连同备份一起回退。

## Chrome 自动填充

1. 解压 [Release](https://github.com/LFwilsion/tools/releases/tag/v1.0.3) 中的 `tools-extension-v1.0.3.zip`（扩展版本 `1.0.3`），或使用源码的 `extension/`。在 Chrome 打开 `chrome://extensions`，开启「开发者模式」，点击「加载已解压的扩展程序」，选择包含 `manifest.json` 的目录。
2. 扩展固定连接本机 `http://localhost:8848`，使用扩展时请保留该地址和端口。在同一 Chrome 配置文件中登录 `http://localhost:8848`。编辑验证码账号，在「填充网址」中添加实际输入验证码的登录网址并保存。扩展按协议、主机和端口精确匹配。
3. 打开登录网站，点进验证码输入框，再点击 Tools 扩展图标或按 `Alt+Shift+Y`（Mac 为 `Option+Shift+Y`）。单账号静默填写，仅在同一网站绑定多个账号时显示选择列表。需要 Chrome 127 或更高版本。可在 `chrome://extensions/shortcuts` 调整快捷键。

## 源码与测试

`backend/` 是 Go 服务，`web/` 是 Vue 前端，`extension/` 是独立加载的 Chrome 扩展。部署入口在根目录，`scripts/` 存放初始化脚本。`data/`、`secrets/` 和 `.env` 只保存在部署主机。需要临时存放二维码、助记词图片或数据库备份时，使用已被 Git 忽略的 `exports/` 或 `backups/`。

本地开发需要 Node.js 22、Go 1.25.5 或兼容版本、C 编译器和 Google Chrome。从根目录运行：

```sh
npm ci --prefix web
npm test --prefix web
(cd backend && go vet ./... && go test -race ./...)
node --test extension/tests/*.test.mjs
```

前端测试会先构建 `backend/dist/`，供 Go 嵌入。只开发后端时可先运行 `npm run build --prefix web`。

## 许可与安全反馈

项目采用 [MIT 许可证](LICENSE)。浏览器端依赖声明随构建生成，部署后可访问 `/third-party-licenses.md`。镜像内的 `/usr/share/licenses/tools/` 包含项目、前端依赖、Go 和 go-sqlite3 的许可文件。安全问题请参考 [SECURITY.md](SECURITY.md)。
