# 贡献指南

感谢关注「可达书柜」！欢迎提 issue、报 bug、贡献代码。

## 环境

任意 Linux 都能开发（fnOS NAS 本机也可以），不需要在系统里装 Go：

```bash
git clone https://github.com/Bilibilimoon/keda-shelf.git
cd keda-shelf
./build.sh          # 自动下载 Go 1.23.4 工具链到 tools/（不装进系统）
```

依赖只有 `curl`、`tar`、`fnpack` 和一份 `fnpack` 签名证书。构建前先准备证书：

```bash
fnpack cert import -key <私钥文件> -crt <证书文件>
fnpack cert status   # 输出需含 ready
```

证书/私钥只放在本机，**不要提交进仓库，也不要贴进 issue/PR**。

## 开发流程

1. Fork 并建分支（`git checkout -b feat/xxx`）。
2. 改代码：保持标准库风格与现有注释密度；架构与「为什么这么做」见
   [DEVELOPMENT.md](DEVELOPMENT.md)——尤其 §2 目录布局、§6 网关鉴权、§7 路径校验
   和 §15 修改指南。改动系列 Rel/ID 生成规则前先确认不会让用户已配置的权限和
   刮削匹配失效。
3. 跑检查与测试：

   ```bash
   cd src && ../tools/go/bin/go vet ./...
   cd src && ../tools/go/bin/go test ./...
   python3 tools/smoke_test.py --help        # HTTP 冒烟测试，用法见 DEVELOPMENT.md §11
   ```

4. 提交：commit message 用一行主题 + `feat:` / `fix:` / `docs:` / `security:` /
   `chore:` 前缀。
5. 发 PR：描述动机、改动点和验证方式（跑过哪些测试）。

## 约束

- **保持 `CGO_ENABLED=0`、纯 Go 依赖**。引入新第三方库前先开 issue 讨论，说明理由
  （会被静态编译进双架构二进制）。
- **不要在代码、文档、日志、测试数据里写入真实的域名、公网/内网 IP、账号、私人
  路径或密钥**——这是公开仓库，用占位符（例如 `http://<NAS 地址>:<端口>/...`）。
- 不修改 fnOS 系统组件（`/usr/trim` 等），不依赖 NAS 上的 Python/Node 运行时。
- 管理 API 只认 fnOS 网关注入的身份头，不要让 Basic Auth 账号获得管理权限；
  `/healthz` 必须保持免认证。
- 不要手工修改签名后的 fpk；改完源码重新 `./build.sh`。
- 涉及账号、鉴权、路径、网络请求（刮削/封面 URL）的改动，请补单测说明边界。
- 面向用户的改动（安装、配置、管理页行为、卸载数据选项）请同步更新
  [README.md](README.md)；架构决策与平台坑同步 [DEVELOPMENT.md](DEVELOPMENT.md)；
  版本变更写入 [CHANGELOG.md](CHANGELOG.md)。发版时版本号要三处同步：manifest、
  `src/main.go` 的 `appVersion`、README/CHANGELOG。

## 许可

提交 PR 即表示同意该贡献以 [PolyForm Noncommercial 1.0.0](LICENSE) 随本项目分发。
