# AppVault

> 把 Windows 上每个软件的配置，变成声明式、可版本化、可撤销的一次快照。

[![ci](https://github.com/appvault/appvault/actions/workflows/ci.yml/badge.svg)](https://github.com/appvault/appvault/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/appvault/appvault)](https://github.com/appvault/appvault/releases)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![go](https://img.shields.io/badge/go-1.23-00ADD8.svg)](go.mod)

AppVault 不做整机镜像，也不做云同步。它只做一件事：**把「配置在哪、怎么拿、怎么放回去」写成一份 YAML，然后照着执行。**

![AppVault 界面](docs/screenshot.png)

有两种用法，同一套引擎：

```console
$ appvault            # 双击 exe 或直接运行，打开图形界面
$ appvault pack       # 命令行
```

命令行一条龙：

```console
$ appvault pack --note "换机前最后的备份"
  ok vscode           2 files · 1 cmd         864 B
  ok git              1 file · 1 cmd          101 B
  ok notepadpp        8 files                 21.4 KB   1 redacted
  ok potplayer        1 reg                   18.2 KB

  done 4 apps · 11 files · 40.5 KB
```

重装系统后：

```console
$ appvault restore latest --apply
  ok restored 11 files, 1 registry key
  replaced files were backed up to ~/.appvault/backups/restore-20261130-215520
```

---

## 为什么再造一个轮子

Windows 上的软件配置散落在**三种介质**里，没有任何单一工具能同时覆盖：

| 介质 | 例子 | 难点 |
|---|---|---|
| 文件 | `%APPDATA%\Code\User`、`%APPDATA%\Notepad++` | 混着几百 MB 的 Cache、logs、sqlite 缓存 |
| 注册表 | PotPlayer 默认存 `HKCU\Software\DAUM\PotPlayer` | 无法当文件拷贝，导入还有 UTF-16 编码坑 |
| 云端账号 | VS Code Settings Sync、浏览器同步 | 第三方再导一份会和云端打架 |

现有工具的取舍：

| 工具 | 覆盖 | 缺口 |
|---|---|---|
| CloneApp | 文件 + 注册表，几百个内置模板 | 已停更，无 CLI、无版本化、无差异预览 |
| chezmoi | 文件，Git 版本化极佳 | 注册表完全管不了 |
| VS Code Settings Sync | 只管 VS Code | 不通用 |
| 系统还原点 / AOMEI | 整机 | 太重，不能只挑一个软件 |

AppVault 的定位：**用 chezmoi 的思路（声明式 + Git + 模板）解决 CloneApp 的问题域（文件 + 注册表）。**

---

## 特性

- **双击即用的图形界面** — 网页内嵌进二进制，本机回环打开，零运行时依赖；不想点鼠标时全部功能都有等价命令
- **声明式 Profile** — 每个软件一份 YAML，描述路径、包含/排除规则、注册表键、还原钩子
- **默认只预览** — `restore` 不加 `--apply` 绝不写盘；`diff` 逐文件展示 `new / changed / same`
- **还原前自动备份** — 被覆盖的旧文件进 `backups/restore-<时间戳>/`，可手工回退
- **密钥脱敏** — `apiKey` / `token` / `password` 等键的值在入库前替换为 `***REDACTED***`，且**脱敏文件默认不还原**，避免把掩码写回真实配置
- **注册表支持** — 走 `reg.exe export/import`，跨用户名、跨机器可还原
- **零依赖单文件** — 约 6 MB 静态二进制（含界面资源），依赖已 vendor，`go build` 无需联网
- **Git 友好** — 快照是纯目录 + JSON 索引，`git diff` 能看清每一次配置变更

---

## 安装

从 [Releases](https://github.com/appvault/appvault/releases) 下载 `appvault_windows_amd64.zip`，解压后把 `appvault.exe` 放进 `PATH`。

或者自己编译（仓库已 vendor，离线可编）：

```bash
git clone https://github.com/appvault/appvault
cd appvault
go build -mod=vendor -trimpath -ldflags "-s -w" -o appvault.exe .
```

> 需要 Go 1.23+，仅 Windows 运行时需要 `reg.exe`（系统自带）。

---

## 快速开始

```console
$ appvault init                    # 创建 ~/.appvault
$ appvault list                    # 看哪些软件被识别到了
$ appvault doctor -p notepadpp     # 体检：路径、体积、过滤规则
$ appvault pack --note "baseline"  # 打第一个快照
$ appvault status                  # 对比最新快照和当前机器
$ appvault restore latest --apply  # 真的写回去
```

`list` 的输出（自动检测是否安装）：

```console
  ID               NAME                       SOURCE    STATE
  git              Git                        builtin   detected  C:\Program Files\Git\cmd\git.exe
  notepadpp        Notepad++                  builtin   not found
  potplayer        PotPlayer                  builtin   detected  C:\Program Files\DAUM\PotPlayer
  vscode           Visual Studio Code         builtin   detected  C:\Users\me\AppData\Local\Programs\Microsoft VS Code\bin\code.cmd
```

`diff` 的输出：

```console
snapshot 20261130-212508 · 2026-11-30 21:25 · 2 days ago

  vscode
    changed  settings.json                    1.4 KB → 1.6 KB
    new      keybindings.json                 412 B
    redacted secrets.json                     masked secret — skipped
    same     snippets/go.json

  1 new · 1 changed · 1 unchanged · 1 redacted
```

---

## 图形界面

不想敲命令的话，双击 `appvault.exe` 就行（无参数启动即为图形界面，等价于 `appvault gui`）。

界面是**编译进二进制的网页**，启动时在 `127.0.0.1` 上开一个随机端口并打开默认浏览器：

- 依然是**单文件、零运行时**，不需要 Node、WebView2 或任何安装包
- 页面与接口全部走本机回环，没有任何外部请求；跨域请求会被拒绝（`Origin` 校验 + JSON 内容类型）
- 关闭那个控制台窗口即退出

三个页签：

| 页签 | 能做什么 |
|---|---|
| **备份** | 勾选要备份的应用 → 看实时进度 → 生成快照；底部可写备注 |
| **历史** | 每份快照的差异 / 校验 / 还原；还原前先给出 `新增 / 变更 / 一致 / 脱敏` 的数量和逐文件列表，确认后才写盘 |
| **设置** | 仓库位置、机器名、版本、打开仓库目录、校验最新快照 |

界面上做的事和命令行完全一致——都调用同一套 `internal/core`，所以 GUI 里的备份，`appvault diff` 里也能看到。

```console
$ appvault gui --vault D:\my-vault --port 8080 --no-open
```

| 参数 | 说明 |
|---|---|
| `--vault <dir>` | 指定仓库位置，默认 `%USERPROFILE%\.appvault`（不存在会自动创建） |
| `--port <n>` | 固定端口，默认随机 |
| `--no-open` | 不自动打开浏览器 |

---

## 命令参考

| 命令 | 作用 |
|---|---|
| `appvault gui` | 打开图形界面（无参数运行时默认执行它） |
| `appvault init [dir]` | 创建 vault（默认 `%USERPROFILE%\.appvault`） |
| `appvault list` | 列出所有 profile 及安装检测结果 |
| `appvault doctor [-p id]` | 体检：路径是否存在、件数与体积、命中的过滤规则 |
| `appvault pack [-p id] [--all] [--note s] [--no-redact] [--max-size n]` | 采集为一个新快照 |
| `appvault status` | 最新快照 vs 当前机器 |
| `appvault diff <snapshot>` | 逐文件预览还原会改什么 |
| `appvault restore <snapshot> [--apply] [-p id] [--force-redacted]` | 还原；默认 dry-run |
| `appvault verify <snapshot>` | 用 sha256 校验快照完整性 |
| `appvault new <id>` | 扫描 `%APPDATA%` 等目录，生成 profile 骨架 |

`<snapshot>` 可以是 ID、唯一前缀或 `latest`。全局参数 `--vault <dir>`（等价环境变量 `APPVAULT_DIR`）。

---

## Profile 参考

```yaml
# 最小可用示例：PotPlayer（注册表 + 便携 ini 两路都覆盖）
id: potplayer
name: PotPlayer
detect:
  exe: [PotPlayerMini64.exe]
  registry: ['HKCU\Software\DAUM\PotPlayer']

sources:
  registry:
    - key: 'HKCU\Software\DAUM\PotPlayer'
  files:
    - from: '%APPDATA%\PotPlayerMini64'
      include: ['*.ini', '*.dps']
      exclude: ['Cache/**']
      optional: true

restore:
  strategy: overwrite
  pre: ['taskkill /IM PotPlayerMini64.exe /F']
```

| 字段 | 说明 |
|---|---|
| `id` | **必填**，小写字母/数字/`.`/`-`/`_`，决定快照目录名 |
| `name` | 显示名，缺省取 `id` |
| `disabled` | `true` 时跳过该 profile |
| `detect.exe` | 在 `PATH` 里找可执行文件 |
| `detect.paths` | 目录存在即视为已安装，支持 `%VAR%` |
| `detect.registry` | 注册表键存在即视为已安装 |
| `sources.files[].from` | **必填**，文件或目录，支持 `%APPDATA%` 等与 `~` |
| `sources.files[].include` | glob 白名单，空表示全收 |
| `sources.files[].exclude` | glob 黑名单，优先于 include |
| `sources.files[].optional` | 路径不存在时静默跳过（推荐给非核心路径） |
| `sources.files[].max_file_size` | 单文件上限，默认 8 MB |
| `sources.registry[].key` | `HKCU\...` 或 `HKEY_CURRENT_USER\...` 均可 |
| `sources.commands[].run` | 用 `cmd /c` 执行，输出存为文本（如扩展列表） |
| `restore.strategy` | `overwrite` / `merge` / `missing-only` |
| `restore.pre` / `post` | 还原前后钩子，典型用途是先 `taskkill` 释放文件锁 |
| `secrets.enabled` | 默认 `true`；`false` 关闭该应用脱敏 |
| `secrets.patterns` | 匹配**键名**的正则，默认覆盖 `api_key`/`token`/`password` 等 |

### glob 语义

| 写法 | 含义 |
|---|---|
| `*.log` | 任意目录下的 `.log`（无 `/` 时按文件名任意深度匹配） |
| `snippets/*.json` | 仅 `snippets` 下一层 |
| `**/*.json` | 任意深度 |
| `**/globalStorage/**` | 任意层级里的 `globalStorage` 目录 |
| `Cache/**` | 仅顶层的 `Cache` 目录 |

匹配大小写不敏感，与 Windows 文件系统一致。

### Vault 目录结构

```
~/.appvault/
├── vault.json                     # schema 版本、创建时间、机器名
├── profiles/                      # 用户自定义 profile，同 id 覆盖内置
├── snapshots/
│   └── 20261130-212508/
│       ├── snapshot.json          # 索引：源模板、相对路径、sha256、脱敏标记
│       ├── files/vscode/settings.json
│       ├── registry/potplayer/HKEY_CURRENT_USER_Software_DAUM_PotPlayer.reg
│       └── commands/vscode/extensions.txt
└── backups/
    └── restore-20261130-215520/   # 每次 --apply 覆盖前的原件
```

因为快照是普通目录，直接用 Git 版本化即可获得历史、分支和异地备份：

```bash
cd ~/.appvault && git init && git add -A && git commit -m "baseline"
```

---

## 安全设计

1. **默认不写盘** — `restore` 必须显式 `--apply`，否则只打印差异。
2. **覆盖前必留底** — 所有被替换的文件先进 `backups/restore-<ts>/`。
3. **脱敏不可逆，因此不还原** — 含 `***REDACTED***` 的文件在还原时被标记为 `redacted` 并跳过（`--force-redacted` 可强制写入），防止把掩码当成真密钥用。
4. **私钥永不入库** — 内置 `ssh` profile 用白名单只收 `config` / `*.pub` / `known_hosts`，`id_*` 明确排除。
5. **完整性可校验** — 每个文件与注册表导出都记录 sha256，`appvault verify` 可随时核对。
6. **注册表原样保存** — `.reg` 保持 UTF-16LE，`reg import` 可直接消费，不做有损转换。

> 脱敏是**基于键名**的启发式规则，不能替代密钥管理。含生产凭据的配置建议配合 `--no-redact` 之外的手段（如只备份非敏感部分）。

---

## 与同类工具对比

| | AppVault | CloneApp | chezmoi | Settings Sync |
|---|---|---|---|---|
| 文件配置 | ✅ | ✅ | ✅ | 仅 VS Code |
| 注册表 | ✅ | ✅ | ❌ | ❌ |
| 差异预览 | ✅ 逐文件 | ❌ | ✅ | ❌ |
| 还原前备份 | ✅ 自动 | ❌ | 手动 | n/a |
| 密钥脱敏 | ✅ | ❌ | 模板 + 加密 | 云端 |
| CLI / 可脚本化 | ✅ | ❌ | ✅ | ❌ |
| 仍在维护 | ✅ | ❌ | ✅ | ✅ |

---

## 路线图

- [x] **图形界面** — 内嵌页面的本机窗口，零运行时，双击即用
- [ ] `watch` — 监听配置目录变化，自动生成快照
- [ ] `export` — 打包成单个 `.zip` / zstd 存档，便于分发
- [ ] `restore --from <git-url>` — 新机器一条命令拉起
- [ ] 更多内置 profile：JetBrains 全家桶、Obsidian、Warp、Sublime、Total Commander
- [ ] profile 分享仓库 / 校验和签名

欢迎 PR —— 尤其是新 profile，一个 YAML 就够。

---

## 开发

```bash
go test ./...                 # 单元测试
go vet ./...                  # 静态检查
go test -run TestMatchGlob -v ./internal/manifest
```

目录：

```
main.go                  入口
internal/core/           引擎：检测、采集、还原、校验（CLI 与 GUI 共用）
internal/cli/            命令实现与终端输出
internal/gui/            本机 HTTP 服务 + 内嵌网页（assets/）
internal/manifest/       profile schema、校验、glob 匹配
internal/vars/           %VAR% 与 {placeholder} 展开
internal/scan/           遍历 / 过滤 / sha256 / 脱敏
internal/reg/            reg.exe 封装
internal/vault/          vault 布局与快照索引
internal/library/        内置 + 用户 profile 合并
profiles/                内置 profile（go:embed 进二进制）
```

依赖已 `go mod vendor`，clone 后无需联网即可编译。若要把项目挂到自己的命名空间：

```bash
./scripts/set-module.sh github.com/<your-name>/appvault
```

---

## License

[MIT](LICENSE)
