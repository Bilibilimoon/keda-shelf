# 可达书柜（mangagate）开发文档

面向后续维护者：记录架构、目录布局、构建与签名流程、生命周期脚本约定、网关鉴权、
路径校验、文件权限、发版清单和 fnOS 平台坑。用户安装与使用见 [README.md](README.md)。

- 当前版本：**0.6.1**；源码仓库：`github.com/Bilibilimoon/keda-shelf`
- 发布渠道：GitHub Releases（每个 tag 挂签名后的 `mangagate.fpk`）

---

## 1. 项目是什么

飞牛 fnOS 应用「可达书柜」（appname `mangagate`）。它把 NAS 上的漫画目录变成
OPDS 1.2 书架，让 iOS 的「可达阅读器」直接连接阅读。单进程、单端口、自包含
二进制，不依赖 Node/Python/Docker/PHP。

明确不做的事：

- 不做 SMB 服务，不提供 WebDAV（0.1.2 起移除，App 走 OPDS）
- 不写漫画文件，不做在线编辑，不做漫画源抓取
- 不把 App 流量引到 fnOS 统一网关（原因见 §6）

## 2. 目录布局

### 仓库

```
.
├── build.sh                     # 构建、校验、签名、打包一体化入口
├── src/                         # Go 服务端（main 包，含内嵌管理页）
│   ├── main.go                  # 参数、listener、路由、appVersion
│   ├── auth.go / config.go      # 鉴权、配置与用户、路径校验
│   ├── library.go / opds.go     # 扫描模型、OPDS feed 与下载
│   ├── cover.go / cache.go      # 封面链与封面缓存生命周期
│   ├── scrape.go / search.go    # 刮削、搜索
│   ├── admin.go / admin.html    # 管理页 API 与前端（go:embed）
│   ├── tls.go / util.go         # 同端口 TLS 嗅探、原子写、SSRF 校验
│   └── *_test.go                # 单元测试（含 security_test.go）
├── pkg/mangagate/
│   ├── manifest                 # 应用清单（service_port=${wizard_port}）
│   ├── config/privilege         # run-as package，用户/组 mangagate
│   ├── config/resource          # 资源声明（空）
│   ├── ui/config                # 桌面入口（iframe + 网关）
│   ├── wizard/install|config|uninstall
│   ├── cmd/                     # 生命周期脚本（见 §5）
│   ├── app/                     # build.sh 生成的二进制与图标
│   ├── ICON.PNG / ICON_256.PNG  # 构建产物
│   └── mangagate.fpk            # 构建产物（已签名）
├── tools/                       # Go 工具链（build.sh 下载）、图标源、样本生成、冒烟测试
├── testdata/                    # 冒烟测试样本库
├── CHANGELOG.md
└── README.md / DEVELOPMENT.md / SECURITY.md / CONTRIBUTING.md
```

### 安装后（fnOS 标准布局）

| 用途 | 路径 | 环境变量 |
|---|---|---|
| 安装文件 / 二进制 | `/vol1/@appcenter/mangagate/`（`/var/apps/mangagate/target`） | `TRIM_APPDEST` |
| 配置、`config.json`、`users.json` | `/vol1/@appconf/mangagate/` | `TRIM_PKGETC` |
| 运行数据、扫描缓存、封面缓存、日志 | `/vol1/@appdata/mangagate/` | `TRIM_PKGVAR` |
| 应用 home | `/vol1/@apphome/mangagate/` | `TRIM_PKGHOME` |
| 生命周期脚本 | `/var/apps/mangagate/cmd/` | — |
| 网关 socket | `/vol1/@appcenter/mangagate/mangagate.sock` | — |
| 授权漫画目录 | 用户选择的目录 | `TRIM_DATA_ACCESSIBLE_PATHS`（冒号分隔） |

## 3. 构建

### 工具链

- Go **1.23.4**，由 `build.sh` 下载到仓库内 `tools/go/`，不安装进系统。
- 模块代理：`GOPROXY=https://goproxy.cn,direct`、`GOSUMDB=off`、`GOFLAGS=-mod=mod`
  （`proxy.golang.org` 在常见家宽不可达；可用环境变量覆盖）。
- 外部依赖：`curl`、`tar`、`fnpack`；签名证书由 `fnpack cert` 管理。

### 签名证书

`build.sh` 在编译前执行 `fnpack cert status`，输出不含 `ready` 就直接失败：

```bash
fnpack cert import -key <私钥文件> -crt <证书文件>
fnpack cert status
```

签名证书属于发布者身份，**不要提交进仓库**，也不要把证书/私钥内容写进文档。

### build.sh 做什么

1. **版本一致性校验**：从 `pkg/mangagate/manifest` 提取 `version`，从
   `src/main.go` 提取 `const appVersion`，任一缺失或两者不一致即失败。
2. 检查 `fnpack cert status`，确认证书就绪。
3. 在 `src/` 模块目录下运行 `tools/gen_icon.go` 生成 `ICON.PNG`（64×64）、
   `ICON_256.PNG`（256×256）和 `ui/images/icon_*.png`；校验尺寸与 ≤1024KB。
4. `go vet ./...`、`go test ./...`（在 `src/` 下）。
5. 交叉编译 `CGO_ENABLED=0 GOOS=linux` 的 arm64 与 amd64 二进制，
   `-trimpath -ldflags '-s -w'`，输出到 `pkg/mangagate/app/server/mangagate-{arch}`。
6. 把 `pkg/mangagate/` 复制到 `build/fpk-stage/`，规范权限（目录 755、文件 644、
   `cmd/` 与 `app/server/` 下的可执行文件 755），在该目录内 `fnpack build` 完成签名
   打包。
7. 把产物复制回 `pkg/mangagate/mangagate.fpk`，并校验包内包含
   `META-INF/signature.json`、`META-INF/checksums.json`、`META-INF/developer.crt`
   以及 `manifest`、`ICON.PNG`、`ICON_256.PNG`、`wizard/{install,config,uninstall}`。

产物是**已签名**的 fpk。不要手工改包内文件，否则签名失效；改完源码重新跑
`./build.sh`。

## 4. 运行时架构

```
                 可达阅读器（Basic Auth, HTTP/HTTPS）
                                │
                                ▼
                 TCP 监听 0.0.0.0:<wizard_port>  ──► requireAuth(mux)
                                │
   fnOS 桌面 iframe ──► Unix socket mangagate.sock ──► gatewayAuth(stripPrefix(mux))
                                │
                                ▼
                 授权目录（TRIM_DATA_ACCESSIBLE_PATHS，只读）
```

- 端口来源优先级：`wizard_port` → `port` → `TRIM_SERVICE_PORT` → 内部默认 `5080`。
  这里同时兼容旧版安装留下的 `port` 变量和平台注入的 `TRIM_SERVICE_PORT`。
  `src/main.go:resolvePort` 的最终回退也是 5080，两侧保持一致。
- manifest 写 `service_port = ${wizard_port}`、`checkport = true`、`os_min_version =
  1.2.1200`：端口由向导字段决定，平台按该端口探测，被占用会安装/启动失败。
- TCP 监听设置 `ReadHeaderTimeout` 与 `IdleTimeout`，**不设 `WriteTimeout`**
  （大文件下载不能超时）。
- Unix socket 权限 `0660`，只给 fnOS 网关（root）用；客户端永远直连 TCP。
  socket 侧多剥一层 `/app/mangagate` 前缀，与管理页里的相对路径请求对应。
- 两个 listener 共用同一个 `routes()` mux；`/healthz` 免认证，生命周期脚本用它
  判断启动成功。
- `auto_scan_minutes` 默认 10（0 关闭），到点在后台做增量扫描；扫描结果无变化
  时不替换当前库、不写缓存。

## 5. 生命周期脚本约定

脚本都在 `pkg/mangagate/cmd/`，打包后在 `/var/apps/mangagate/cmd/`。安装/启动流程
依赖退出码：

| 退出码 | 含义 |
|---|---|
| `0` | 成功 |
| `1` | 失败（参数错误、二进制缺失、启动/停止失败） |
| `3` | `main status` 专用：应用未运行 |

### 脚本清单

| 脚本 | 解释器 | 行为 |
|---|---|---|
| `install_init` / `install_callback` | `/bin/sh` | 空实现，`exit 0`；账号由服务端在首次启动时用向导变量创建 |
| `config_init` | `/bin/sh` | 空实现，`exit 0` |
| `config_callback` | `/bin/sh` | 应用设置保存后：若被 root 直接执行，用 `setpriv --reuid=mangagate --regid=mangagate --init-groups` 降权重跑；记录原本是否运行，先 `main stop`，原本运行则 `main start` |
| `upgrade_init` / `upgrade_callback` | `/bin/sh` | 空实现，`exit 0` |
| `uninstall_init` | `/bin/sh` | 把 `wizard_data_action` 写入 `$TRIM_PKGVAR/.uninstall_data_action`，停止进程、清理 socket |
| `uninstall_callback` | `/bin/bash` | 读取卸载选项（向导变量 → 落盘文件 → 默认 `keep`），`delete` 时只清 `TRIM_PKGVAR` 与 `TRIM_PKGETC` |
| `main` | `/bin/bash` | `start` / `stop` / `status` / `restart`，见下 |

### `cmd/main`

- 按 `uname -m` 选择 `app/server/mangagate-amd64` 或 `mangagate-arm64`
  （非 x86_64 默认 arm64）。
- 日志固定在 `$TRIM_PKGVAR/app.log`，单个文件超过 **5MB** 轮转为 `app.log.1`
  （只保留一份），防止长时间运行撑满数据分区。
- PID 文件 `$TRIM_PKGVAR/app.pid`；进程查找先读 PID 文件，失败再用
  `pgrep -x <二进制名>` 兜底，避免孤儿进程被重复启动。
- `start`：启动后最多等 30 次 × 0.5s 探测进程与 `http://127.0.0.1:<port>/healthz`。
  大库首次扫描时健康检查迟迟不 ready，**进程存活即视为启动成功**，避免误判失败。
- `stop`：先 `SIGTERM`，等 5 秒仍在则 `SIGKILL`，清理 PID 与 socket。
- 启动参数：
  `--config <etc> --data <var> --port <port> --socket <socket>
  --roots "$TRIM_DATA_ACCESSIBLE_PATHS" --tls-cert --tls-key
  --scrape-source --scrape-proxy --auto-scan`。
- 未知操作 `exit 1`。

### 卸载数据选项

`wizard/uninstall` 提供 `wizard_data_action`（`keep` 默认 / `delete`）。`delete` 只
清理应用自己的 `var` 与 `etc`，且 `safe_clear_dir` 有白名单（`$APP_ROOT/var|etc`、
`/vol*/@appdata/mangagate`、`/vol*/@appconf/mangagate`），**不碰 home 与漫画目录**。
默认保留数据，重装后可直接继续使用。

## 6. 网关与鉴权

信任边界：

- **TCP 端口 + Basic Auth**：只有应用账号，`requireAuth` 强制 `Admin=false`、
  `Gateway=false`，无论 `users.json` 里历史字段写的是什么。
- **Unix socket + fnOS 网关**：网关先校验 NAS 登录，再注入 `X-Trim-Username`、
  `X-Trim-Isadmin`（以及 `X-Trim-Userid`）后转发。`gatewayAuth` **只认这几个头**：
  `X-Trim-Username` 为空直接返回 `401 gateway identity headers missing`，**不回退
  Basic Auth**；`X-Trim-Isadmin: true`（大小写不敏感）才赋予管理员身份。
- `isAdmin` 要求 `Gateway && Admin`，因此管理 API 在 TCP 侧永远不可达。
- 所有 POST 类管理 API 要求请求头 `X-Requested-With: mangagate`，否则 403，
  降低跨站表单风险。
- 安全响应头：所有响应带 `X-Content-Type-Options: nosniff`；`/app/mangagate/`
  下的管理页额外带 `Content-Security-Policy: frame-ancestors 'self'; object-src
  'none'; base-uri 'none'`（允许同源 iframe，替代已废弃的 `X-Frame-Options`）。
- 登录失败按 IP 限速：每分钟 3 次后返回 `429` + `Retry-After: 60`；计数在内存里，
  进程重启清空。未知用户名也跑一次占位 bcrypt 比较，避免用户名枚举的时序差异。

实测结论（勿删）：fnOS 1.2.x 的 `/app/{appname}/` 由网关处理，没有 NAS 会话时
返回 `200 invalid token`；带 Basic Auth / Bearer / 假 cookie 都不放行。所以 iOS App
只能直连 TCP 端口，桌面 iframe 走网关，这是刻意的分工。不要改
`/usr/trim/nginx` 或 `trim_http_cgi` 去"放行" App，那属于修改系统组件。

## 7. 授权目录与路径校验

- manifest `disable_authorization_path = false`，用户在「应用设置 → 授权目录」里
  选择目录，平台通过 `TRIM_DATA_ACCESSIBLE_PATHS`（冒号分隔）传给启动脚本。
- `resolveRoots` **只认本次启动的授权路径**，不信任 `config.json` 里保存的历史
  路径（撤销授权必须生效）；没有授权路径时，`cfg.Root` 仅作本地开发回退。
- 每个授权路径都要过 `validateRoot`：去空白、必须是绝对路径、`filepath.Clean` 后
  做 `EvalSymlinks`、解析结果必须以 `/vol` 或 `/vol/` 开头、且必须是真实目录。
  不满足的路径被忽略（日志里会有记录）。
- 多目录时每个目录是一个书库，系列 `Rel` 带书库名前缀；单目录时不带前缀以兼容
  0.2.x。**Rel/ID 一旦变化，用户已配置的权限和刮削匹配全部失效**，改路径规则前
  必须做兼容评估。
- 权限模型：`grantedDirs()` 从系列路径生成所有层级前缀，根目录系列（`Rel == "/"`）
  跳过——**顶层散书/根级系列不可单独授权，最小授权单位是目录**。保存权限时
  `normalizePermDirs` 去掉已不存在的目录、去重，并让父目录覆盖子目录。
- 授权目录变更不会通知运行中的进程，`config_callback` 在保存后重启应用使其生效；
  若平台没有触发回调，手动停止/启动。

## 8. 数据文件与权限

服务端所有写入都在 `TRIM_PKGETC` / `TRIM_PKGVAR` 内：

| 文件/目录 | 权限 | 内容 |
|---|---|---|
| `etc/config.json` | `0600` | 端口、书库名、自动扫描间隔、TLS 路径、刮削源/代理 |
| `etc/users.json` | `0600` | 账号（bcrypt 哈希）与目录权限 |
| `var/library.json` | `0600` | 扫描缓存（v2，含 roots 数组） |
| `var/series-meta.json` | `0600` | 刮削匹配、建议/忽略、手动封面记录 |
| `var/covers/` | `0700` | 缩略图/原图/刮削封面/手动封面 |
| `var/app.log` | 由应用用户写 | 运行日志，5MB 轮转 |
| `mangagate.sock` | `0660` | 网关 socket |

- 配置目录用 `MkdirAll(..., 0o700)`，文件用 `writeFileAtomic` 写入：同目录
  `CreateTemp` → `Chmod(0o600)` → 写 → `Sync` → `Rename` → 目录 `Sync`。
  不要改回"先写 `.tmp` 再 `rename`"的手写逻辑。
- 服务端以 `mangagate` 用户运行（`run-as: package`）。若生命周期脚本被 root 手动
  执行，必须先 `setpriv` 降权，否则会把 `config.json` 写成 `root:root 600`，
  下次以 `mangagate` 启动就会 permission denied，表现为「点启用没反应」。

## 9. 向导字段

| 向导 | 字段 | 说明 |
|---|---|---|
| `wizard/install` | `admin_user` / `admin_pass` | 初始应用账号；账号规则 `^[A-Za-z0-9_.-]{2,32}$`，密码 ≥6 位 |
| `wizard/install` | `wizard_port` | 服务端口，默认 `5080`，范围 1024–65535 |
| `wizard/config` | `wizard_port` | 同上，修改后重启生效 |
| `wizard/config` | `tls_cert` / `tls_key` | 证书链/私钥绝对路径，留空则纯 HTTP；填写后同端口双协议 |
| `wizard/config` | `auto_scan_minutes` | 默认 `10`，`0` 关闭 |
| `wizard/config` | `scrape_source` | 默认 `anilist`，可选 `bangumi` |
| `wizard/config` | `scrape_proxy` | 刮削 HTTP 代理，留空直连 |
| `wizard/uninstall` | `wizard_data_action` | `keep`（默认）/ `delete` |

向导字段会变成同名环境变量。账号只在不存在时用向导值创建，已有账号不会被启动
时的旧向导值覆盖；改密码请走管理页，不要往 `wizard/config` 加密码字段。

## 10. 关键行为

**扫描与识别**（`library.go:scanDir`）：跳过隐藏项、`@eaDir`、`#recycle`、
`$RECYCLE.BIN`、`System Volume Information`、`lost+found` 等；跳过符号链接；目录
内有压缩包 → 一个系列，每个压缩包一本书；只有图片 → 一本书；某一层只有子目录且
子目录名像卷（`第01卷`、`番外04`、`Vol. 3`、`Ch. 12`、纯数字，可带 `[汉化组]`
前缀）→ 整层合成一个系列；归类目录和单作品中间层不算系列；最大深度 8；自然排序，
`番外/特典/画集/短篇` 排在正篇之后；读不了的目录与坏压缩包记入 `problems`（上限
500）；`library.json` 缓存命中且根一致时立即服务并后台重扫。

**封面**：手动封面 > 刮削封面 > 声明封面 > 首图 > 占位。缩略图最长边 640
（JPEG q=82），原图单独缓存；zip/cbz 取自然排序第一张图，RAR/CBR 用纯 Go 解压取
首个可解码图片（条目上限 2000，页数不统计）。所有解码走 `decodeLimited`：编码数据
≤32MB、像素 ≤4000 万。缓存文件名带 `t6` 版本后缀，改渲染规则时换后缀即可惰性
重生成。自动清理 24 小时节流，跳过 10 分钟内新文件；只删可再生成的文件，刮削与
手动封面原图永久保留。

**刮削**（`scrape.go`）：AniList 与 Bangumi 双源，默认 `anilist`；AniList 中文
关键词命中率低是已知短板。批量尝试限速 700ms/系列；`scrapeConfident` 门槛保守：
归一化后完全相等，或字符集重合 ≥0.9 且长度差 ≤2 才自动应用，其余生成待确认建议。
覆盖层存 `series-meta.json`，独立于扫描缓存。`cleanSearchTerm` 处理卷/话尾缀、
`.kepub.epub` 双后缀、`卷 01`、`卷13_1`、`話NNN-NNN` 区间，标题在方括号内时回退
括号内文本。

**手动封面与 SSRF 防护**：URL 抓取只允许 http/https，`safeCoverURL` 要求域名解析
出的**所有** IP 都是公网地址（排除 loopback、私网、link-local、组播、CGNAT）；
重定向每一跳重新校验且最多 5 跳；响应上限 16MB；解码后统一重编码为 JPEG 入库。

**编码**：`Path`/`Rel`/`ID` 永远用文件系统原始字节，只有显示名经 `displayName`
做 GBK/GB18030 转换；zip 条目按 `NonUTF8` 标志处理；内嵌元数据按 UTF-8 解析失败
再转 GBK 重试。

## 11. 测试与验收

```bash
# 单元测试（纯逻辑）
cd src && ../tools/go/bin/go test ./...

# 输入校验/原子写/SSRF/网关前缀的定向测试
cd src && ../tools/go/bin/go test -run 'TestValidateRoot|TestSafeCoverURL|TestValidBcryptHash|TestWriteFileAtomic|TestSecurityHeaders|TestStripPrefix'

# 生成冒烟测试样本
./tools/go/bin/go run tools/gen_sample.go --out testdata/library

# HTTP 冒烟测试（本地起测试实例，参数见脚本 --help）
python3 tools/smoke_test.py --help
```

`smoke_test.py` 覆盖：healthz 免认证、匿名/错密 401、catalog 结构、书库入口、
最近添加、搜索、Range 206、封面、epub 元数据、管理页、Basic Auth 调管理 API 403，
以及 `--gateway-admin` 模拟网关管理员（权限/日志/导出）和 `--scrape` 本地 mock
（搜索 → 匹配 → 批量 → 建议 → 忽略 → 导入导出回路）。发版前单根、双根各跑一遍，
全部 PASS。

## 12. 发版清单

1. **版本三处同步**：`pkg/mangagate/manifest` 的 `version`、`src/main.go` 的
   `const appVersion`、`README.md` / `CHANGELOG.md` 的版本号。前两处不一致
   `build.sh` 会直接失败。
2. 更新 manifest 的 `changelog`（与 CHANGELOG.md 当版条目一致）和
   `release-notes-vX.Y.Z.md`。
3. 运行 `./build.sh`：自动跑 `go vet`、`go test`，产出**已签名**的
   `pkg/mangagate/mangagate.fpk`。
4. 本机安装验证（已安装应用需先卸载）：

   ```bash
   sudo appcenter-cli uninstall mangagate
   sudo appcenter-cli install-fpk pkg/mangagate/mangagate.fpk -e /tmp/mg.env
   sudo appcenter-cli start mangagate
   ```

   `/tmp/mg.env` 只需 `admin_user` / `admin_pass` / `wizard_port` 三项。
   验证：管理页能打开、授权目录后能扫描、健康检查正常、日志无异常。
5. **每一次**提交前都过隐私扫描（真实域名/IP/账号/路径/密钥），尤其是文档、脚本类提交——
   不要只在发版时扫一次。扫描通过后提交并打 tag：
   `git tag -a vX.Y.Z -m "<标题>" && git push origin main && git push origin vX.Y.Z`。
6. 用 `gh` 建 Release 并上传 fpk（凭据见 §12.1，本机已登录 `Bilibilimoon`）：

   ```bash
   # gh 在 agent 用户的 $HOME/bin/gh，登录态在 $HOME/.config/gh（见 §12.1）
   HTTPS_PROXY=http://127.0.0.1:7890 GH_CONFIG_DIR="$HOME/.config/gh" \
     "$HOME/bin/gh" release create vX.Y.Z \
     --title "<标题>" --notes-file release-notes-vX.Y.Z.md \
     pkg/mangagate/mangagate.fpk
   ```

   上传前对 fpk 解包再扫一次（产物不在 git 里）：

   ```bash
   rm -rf /tmp/fpkscan && mkdir -p /tmp/fpkscan && cd /tmp/fpkscan
   tar -xzf <仓库>/pkg/mangagate/mangagate.fpk && tar -xzf app.tgz -C app
   grep -rIl -i -E "真实域名|本机路径|密钥" app/ ; strings app/server/mangagate-arm64 | grep -E "/vol1|/home/" | head
   ```

   也可以直接用 `tools/release.sh vX.Y.Z "<标题>"`：它会校验工作区干净、跑
   `build.sh`、打 tag 推送并建 Release（不负责改版本号和写 release notes）。

7. 在真机上用可达阅读器验证一遍（最大未自动化项）。

### 12.1 发版凭据（由 agent 执行发版时使用）

- **git push**：SSH key `~/.ssh/id_ed25519`（GitHub 账号 `Bilibilimoon`，即仓库
  owner），`git config --global core.sshCommand` 已指向它；换机器时把 key 放到
  运行 agent 的用户的 home 下即可，文档不写死绝对路径。
- **gh CLI**：`$HOME/bin/gh`（2.106+），登录态在 `$HOME/.config/gh/hosts.yml`
  （明文，勿提交）。
- **代理**：gh 访问 GitHub API 必须走本机代理
  （`HTTPS_PROXY=http://127.0.0.1:7890`），否则 device flow 与 Release 上传会超时。
- **签名证书**：`fnpack cert` 管理，`build.sh` 自动签名。
- 发版后核对：`gh release view vX.Y.Z --json assets`，资产 `mangagate.fpk`
  应为 `uploaded` 且大小约 6.7 MB。


## 13. fnOS 平台坑

### 13.1 `install-fpk` 不会升级

对已安装应用，`appcenter-cli install-fpk` 只输出 `Application [x] is installed.`，
即使版本号更高、应用已 stop 也不替换文件。正确流程：先 `uninstall` 再
`install-fpk`，最后 `start`。卸载默认保留数据（见 §5），但 `appcenter` 数据库里的
**授权目录记录会随卸载删除**，重装后需要重新授权一次。验证是否真的换了：

```bash
grep '^version' /var/apps/mangagate/manifest
ls -l --time-style=long-iso /vol1/@appcenter/mangagate/server/
```

**每次发版必须递增 manifest.version**，否则分发的包不会被识别为更新。

### 13.2 向导变量与端口

向导字段名就是生命周期脚本的环境变量名：`wizard_port`、`tls_cert`、`tls_key`、
`auto_scan_minutes`、`scrape_source`、`scrape_proxy`、`wizard_data_action`。
`cmd/main` 取端口顺序是 `wizard_port` → `port` → `TRIM_SERVICE_PORT` → `5080`，
`service_port = ${wizard_port}` 需要 `os_min_version = 1.2.1200` 才支持；旧包若残留
`port` 变量仍能工作。`checkport = true` 表示平台会检查端口占用，被占用时安装/启动
失败，错误信息可从应用中心日志确认。

### 13.3 运行身份与脚本路径

- `run-as: package`，用户/组均为 `mangagate`，无特权。
- 二进制在 `target/server/`，socket 在 `target/` 下（`gatewaySocket` 只写文件名）。
- 生命周期脚本在 `/var/apps/{appname}/cmd/`，**不在** `TRIM_APPDEST/cmd`；脚本里用
  `$(dirname "$0")` 定位同目录的 `main`。
- `healthz` 必须免认证，`cmd/main` 依赖它判断启动成功。

### 13.4 工作区文件权限

在本工作区新建的文件可能继承 `000` 权限（NAS 的 ACL/umask 行为），`Write`/`Edit`
后自己都读不了。构建前统一：

```bash
chmod -R u+rwX,go+rX .
```

`build.sh` 已对产物做 755/644 修正；注意 `chmod -R` 会清掉 `build.sh` 自身的可执行
位，需要单独 `chmod +x build.sh`。

### 13.5 本机 `install-local` 的 644 竞争（个别机器）

实测某台 fnOS 1.2.0701（同版本的另一台正常）：`install-local` 把 fpk 解包到
`/tmp/appcenter.pack.<ts>` 时根目录 mode 是 644（无 x 位），导致
`fork/exec cmd/install_init: permission denied`，报错码 10237
（`APP_INSTALL_FAILED_INSTALL_INIT_EXCEPTION`）。真实报错只在
`/var/log/trim_app_center/error.log`，`journalctl` 里看不到。

绕过：后台跑一个无 sleep 的紧密 chmod 循环赢得竞争：

```python
import glob, os, time
end = time.time() + 60
while time.time() < end:
    for d in glob.glob('/tmp/appcenter.pack.*'):
        try: os.chmod(d, 0o755)
        except OSError: pass
```

配套坑：卸载后 `appcenter` 的 `app_package` 表可能残留孤儿记录（指向已消失的
`/tmp` 路径）挡住重装，需手工
`DELETE FROM app_package WHERE app_name='mangagate'`；卸载也可能残留 `mangagate`
系统用户/组，`userdel`/`groupdel` 清掉再装。

### 13.6 网络

- `proxy.golang.org` 不通、`goproxy.cn` 可用；Go 官方下载走 `dl.google.com`（可用）。
- 开发机为 aarch64 fnOS，局域网 IP 以实际为准；文档里一律用占位地址。
- `*.fnos.net` 走 fnConnect 中继，只开放门户端口，第三方应用端口不可达，不要宣称
  该域名可用于 OPDS。

## 14. 已知限制

- 无内置证书申请：80/443 被 fnOS nginx 占用，做不了 HTTP-01/TLS-ALPN-01；证书需
  用户自己申请后在配置向导里填路径。
- RAR/CBR 只提取封面，页数不统计；加密 RAR 或首图格式（HEIC/AVIF）不支持时是
  占位图。
- 图片目录动态打 zip，不支持 Range。
- PDF 无内嵌元数据，只靠在线刮削。
- 权限按目录路径绑定：目录改名/换根后失效，保存时自动归并并清失效项；顶层散书
  不可单独授权。
- 刮削：AniList 无中文元数据且中文关键词命中率低；Bangumi 在部分网络不可达（需
  代理）；全自动匹配刻意不做。
- 搜索是内存子串匹配，没有分词和拼音搜索。
- 自动扫描是全量目录遍历（未变化压缩包不重开，但每个文件仍会 stat），超大库可调大
  间隔或设 0。

## 15. 修改指南

### 加一个配置项

1. `Config` 结构加字段 + JSON tag，`loadConfig` 给默认值。
2. 需要用户输入就在 `wizard/config` 加同名字段，并在 `cmd/main` 启动命令里透传成
   `--flag`；`build.sh` 不需要改。
3. `saveConfig` 持久化；管理页需要的话加 API + 前端表单。
4. 同步 README 的「应用设置与配置项」表格和本文档 §9。

### 加一个 OPDS 端点

在 `handleOPDS` 的 switch 里加分支，复用 `newFeed` / `seriesEntry` / `bookEntry` /
`pageEntries`；绝对链接一律用 `baseURL(r)`，不要硬编码 host；入口类 feed 必须过
`reqPerm(r)` 权限过滤。

### 改扫描规则

只改 `scanDir`，保持「一个目录要么是 Series 要么产出一本 dir Book」的模型，否则
统计与封面选择会不一致。改动会影响 Rel/ID，必须做兼容评估，并补 `gen_sample` 样本
与单测。

### 不要做

- 不要引入 CGO，不要依赖 NAS 上的 Python/Node。
- 不要改 `/usr/trim`、`/usr/trim/nginx` 或系统服务。
- 不要把密码写进日志、URL 或 manifest。
- 不要让管理 API 接受 Basic Auth 账号（管理只认网关的 NAS 管理员）。
- 不要移除 `/healthz` 的免认证。
- 不要在文档或代码里写入真实域名/IP/账号/私人路径。
- 不要改动系列 Rel/ID 生成规则而不做兼容评估。
