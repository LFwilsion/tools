# Tools

[![GitHub stars](https://img.shields.io/github/stars/LFwilsion/tools?style=flat&logo=github&label=Stars)](https://github.com/LFwilsion/tools/stargazers)

开发测试常用工具，不用于保管真实资产。请勿向本系统导入真实资产的助记词、私钥或生产验证码种子。

| 菜单 | 支持的功能 |
| --- | --- |
| 谷歌验证码 | 管理账号和动态验证码。支持标准账号二维码、Google Authenticator 迁移二维码和 Tools 备份文件。 |
| Cron 表达式 | 编辑 Quartz 表达式，选择常用定时和 UTC 偏移，预览接下来 8 次触发时间。 |
| 助记词 | 支持逐词编辑、整组粘贴和原图备份；手动核对后加密保存，可查看和导出原图。 |
| IP | 检测当前公网 IPv4 / IPv6，查询指定 IP 的地区、运营商、组织、ASN 与时区，支持复制和备用检测服务。 |
| 换算 | 支持多行时间戳与日期时间独立转换和对比，每行可选择单位与 UTC 偏移；支持二、八、十、十六进制整数换算。 |

## IP 查询

支持浏览器当前网络出口的 IPv4 / IPv6 检测、指定 IP 归属查询和地址复制。检测结果可能受代理或 VPN 影响；检测失败不代表没有 IPv6。公网检测优先使用 ident.me，失败时尝试 IP.SB，详情查询使用 IPWhois；相关 IP 会发送至第三方，不保存查询历史。归属信息仅供参考，不代表设备实际位置。切换代理或 TUN 后，网络连接可能需要时间恢复；结果反映检测请求实际使用的出口。

## 界面预览
![Tools 谷歌验证码界面](docs/images/tools-code.png)

![Tools 多行时间戳转换界面](docs/images/tools-convert.png)

## Docker 部署

源码构建使用完整项目；免构建使用 [Release](https://github.com/LFwilsion/tools/releases/tag/v1.0.5) 中的 `tools-deploy-v1.0.5.zip`。两者均需要 Docker Compose 和 OpenSSL。仅下载镜像可运行 `docker pull laughingliu/tools:v1.0.5`，不会自动启动服务。

1. 在项目根目录编辑 `.env`，设置 `TOOLS_ADMIN_USERNAME` 和 `TOOLS_ADMIN_PASSWORD`。密码至少 6 个字节。若 `.env` 尚不存在，先运行 `install -m 600 .env.example .env`。
2. 运行 `sh scripts/init.sh` 生成本机独立主密钥；常规 Docker Engine 的 Linux 主机首次部署时，再运行 `sudo chown 10001:10001 ./data`。
3. 选择一种方式启动：

   ```sh
   docker compose up -d                  # 拉取 laughingliu/tools:v1.0.5，无需本地构建
   docker compose -f compose.yaml -f compose.build.yaml up -d --build  # 从源码构建（二选一）
   ```

4. 打开 `http://localhost:8848`，使用配置的账号和密码登录。

SQLite 数据库位于 `./data/tools.db`，容器以 UID `10001` 写入。备份或迁移前运行 `docker compose stop`，保存整个 `data/` 和 `secrets/master.key`；恢复时停服放回原位置并恢复目录权限。升级前先备份，再更换镜像版本并运行 `docker compose pull && docker compose up -d`；数据库不兼容时须连同备份一起回退。

## Chrome 自动填充

1. 在 Chrome 127 或以上版本打开 `chrome://extensions`，开启「开发者模式」，加载与服务端配套的扩展，或直接选择源码目录 `extension/`。
2. 在同一 Chrome 配置文件中登录 `http://localhost:8848`。编辑账号，在「填充网址」中逐行粘贴网址，点击「添加」提取协议、主机和端口作为整站规则；在「将绑定到」里可改网址与匹配方式，再保存。
3. 在目标网页点进验证码输入框，点击 Tools 扩展图标或按 `Alt+Shift+Y`（Mac：`Option+Shift+Y`）。优先匹配精确页面，其次是最长的路由前缀，最后是整站。最高优先级只有一个账号时直接填充，有多个时才选择；不自动提交。

路由前缀按 `/` 分段：`https://example.test/#/child/` 匹配 `#/child/login`，不匹配 `#/childish/login`。`#/` 路由与父页面路径分别匹配，普通锚点与查询参数（包括 hash 路由内的查询）不参与。已有网址继续作为整站规则，无需转换数据库。旧扩展只在没有页面或路由规则的站点继续工作；新扩展需要新版服务端。添加范围规则后，不应回退到旧服务端并继续使用已修改的数据，应恢复升级前的数据库备份。

## Tools 验证码备份

单个账号与批量导出均可选「Tools 备份文件」。版本 1 的 JSON 文件包含账号、明文密钥、算法、位数、周期及网址规则；不包含登录信息或助记词。请妥善保管。导入会先预览，同一账号的相同凭据默认不变；可单独勾选合并网址规则，只追加未绑定的规则。名称相同而凭据不同的账号仍须手动确认，确认后独立导入，不覆盖原账号。文件上限 1 MiB，账号上限 4096，单账号规则上限 64；较大的备份请分批导出。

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
