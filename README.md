# AppVault

[![ci](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml/badge.svg)](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/JohnWilson108/appvault)](https://github.com/JohnWilson108/appvault/releases)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![go](https://img.shields.io/badge/go-1.23-00ADD8.svg)](go.mod)

**简体中文** · [English](README.en.md)

AppVault 把 Windows 软件的配置备份成普通文件，每个应用配一份 YAML 规则，重装系统后照着同一份
规则写回去。仓库就是一个普通目录，扔给 `git` 就有了历史和异地副本。

它不装软件、不卸软件，也不往服务器同步任何东西。

![AppVault 窗口](docs/screenshot.png)

## 能做什么

- **内置 32 个应用的规则**：Git、VS Code、Cursor、Windows Terminal、PowerShell 7、
  Scoop、Conda、pip、npm、7-Zip、WinRAR、VLC、Everything、WPS、PowerToys、Notepad++、
  PotPlayer、浏览器书签等，装好就能备。
- **这台机器装了什么**：九个来源合并成一份清单——注册表、应用商店（MSIX）、winget、
  Scoop、Chocolatey、npm、pip、Cargo、.NET Tool，可按来源筛选。
- **扫描出配置在哪**：注册表、`%APPDATA%`、`%LOCALAPPDATA%`、便携版目录、
  `%LOCALAPPDATA%\Packages` 都会翻一遍，扫完直接生成 profile。
- **右键看配置位置**：任意一行应用上右键，列出这个 profile 读的目录，可以打开资源管理器或复制路径。
- **中英双语**：设置里选跟随系统 / 简体中文 / English，点完立刻换，不用重启。偏好写进
  `settings.json`，profile 可以用 `name_en` 给英文界面单独起个名字。
- **Material 3 外观，七套配色**：Pixel 那套色板与形状——左侧导航栏、浮动底栏、大圆角卡片，
  深浅各一套；配色有紫罗兰、雾蓝、青碧、苔绿、玫红、琥珀、石墨七种，色值都过了 WCAG 对比度。
- **快照能读**：文件树、语法高亮、就地编辑、sha256 校验、与当前机器的逐文件对比。
- **默认只看不写**：`restore` 不加 `--apply` 只打印差异；真要写盘时，被覆盖的旧文件先备份。
- **密钥脱敏**：键名像 `apiKey`、`token`、`password` 的值入库前替换成 `***REDACTED***`，
  含脱敏标记的文件默认不还原。
- **一个 8 MB 的单文件**：界面内嵌在 exe 里，双击即用；另有命令行和 MCP 服务器。

## 安装

从 [Releases](https://github.com/JohnWilson108/appvault/releases) 下载
`appvault_windows_amd64.zip`，解压后把 `appvault.exe` 放进任意一个 `PATH` 目录。

或者自己编（依赖已 vendor，不需要联网）：

```bash
git clone https://github.com/JohnWilson108/appvault
cd appvault
go build -mod=vendor -trimpath -ldflags "-s -w" -o appvault.exe .
```

需要 Go 1.23 以上。exe 没有代码签名，首次运行 SmartScreen 会拦一下，选「更多信息 → 仍要运行」。

## 快速开始

双击 `appvault.exe`。第一次打开会建仓库 `%USERPROFILE%\.appvault`，首页直接列出这台机器上装了什么。

同样的流程在命令行里：

```console
$ appvault list                      # 哪些 profile 在这台机器上检测到了
$ appvault pack --note "换机前"
  ok vscode           2 files · 1 cmd         864 B
  ok git              1 file  · 1 cmd         101 B
  ok notepadpp        8 files                 21.4 KB   1 redacted
  ok potplayer        1 reg                   18.2 KB

  done 4 apps · 11 files · 40.5 KB

$ appvault diff latest               # 现在还原会改哪些文件
$ appvault restore latest --apply    # 真的写回去
  ok restored 11 files, 1 registry key
  previous files saved to ~/.appvault/backups/restore-20261201-215520
```

`<snapshot>` 可以是完整 ID、唯一前缀或 `latest`。

## 界面

exe 自己创建 Win32 窗口，里面放一个 WebView2 控件，不是浏览器标签页；关掉窗口进程就退出。
本地服务只监听 `127.0.0.1` 的随机端口，跨域请求一律拒绝。

| 页签 | 内容 |
|---|---|
| **应用** | 这台机器装了什么：按来源筛、按名称或路径搜、一键隐藏系统组件，每张卡片可以直接「添加并备份」 |
| **备份** | 勾选应用、看进度、生成快照；「手动添加」收编任意目录或文件；每个应用都能改规则 |
| **历史** | 每份快照都能看文件、对比差异、校验、还原；文件树点开就是原文 |
| **设置** | 仓库与导出位置、额外扫描目录、界面语言、显示模式与配色、AI 审计接口、写入 MCP 配置、桌面快捷方式 |

在应用卡片或扫描结果上右键，会列出这份规则读的目录，可以直接打开或复制——「这个软件的配置到底
存在哪」通常就是这一个问题。

![右键看配置位置](docs/context-menu.png)

顶栏右上角那个「中 / EN」按钮直接切语言，设置页里也能选「跟随系统」。全程不重载页面，
扫描结果、快照列表、右键菜单都跟着换；偏好存在 `settings.json` 的 `lang` 字段里。

![英文界面](docs/screenshot-en.png)

外观在同一个页面往下两行：**显示模式**（跟随系统 / 浅色 / 深色）和**配色**（七颗圆点）。
顶栏的月亮/太阳是快捷开关，点一下就在明暗之间翻；选了「跟随系统」时，Windows 日落切暗色也跟着切。
两项分别写进 `settings.json` 的 `theme` 与 `accent`，换机器打开还是这套。配色不影响红/绿这类
功能色——错误、成功、警告永远是它们该有的颜色。

![显示模式与配色](docs/themes.png)

```console
$ appvault --vault D:\my-vault --size 1200,820   # 窗口模式（默认）
$ appvault gui --no-open                         # 只起服务，保留控制台输出
$ appvault shortcut                              # 用内嵌图标建桌面快捷方式
```

## 命令行

| 命令 | 作用 |
|---|---|
| `appvault` / `appvault app` | 打开窗口 |
| `appvault gui [--port n] [--no-open]` | 在默认浏览器里打开界面 |
| `appvault init [dir]` | 创建仓库（默认 `%USERPROFILE%\.appvault`） |
| `appvault list` | 列出 profile 和检测结果 |
| `appvault doctor [-p id]` | 检查路径、体积和命中的过滤规则 |
| `appvault pack [-p id] [--all] [--note s] [--no-redact] [--max-size n]` | 采集一份快照 |
| `appvault status` | 最新快照与当前机器的差异概览 |
| `appvault diff <snapshot>` | 逐文件预览还原会做什么 |
| `appvault restore <snapshot> [--apply] [-p id] [--force-redacted]` | 还原，不加 `--apply` 只预览 |
| `appvault verify <snapshot>` | 重新计算入库文件的 sha256 |
| `appvault scan [--json] [--add-all] [--add id] [--min-score n]` | 扫描本机，列出可添加的 profile |
| `appvault add <id> --from <path> [--to <path>] [--name s]` | 手工收编一个目录或文件 |
| `appvault export <snapshot> [--out <dir\|zip>] [--folder]` | 导出快照 |
| `appvault cat <snapshot> <app>/<rel>` | 打印快照里的某个文件 |
| `appvault search <q> [--regex] [--ext json,ini] [--dir d] [--profiles]` | 按文件名和内容搜索 |
| `appvault lint <file\|->` | 离线语法检查：JSON、YAML、XML、INI、`.reg`、TOML |
| `appvault audit <file\|-> [--no-ai] [--json]` | 语法检查，可选接大模型解释 |
| `appvault new <id>` | 生成一份 profile 骨架 |
| `appvault mcp [--vault dir]` | 以 MCP 服务器（stdio）身份运行 |
| `appvault config [set vault\|export\|scan-root\|lang\|theme\|accent <值>]` | 查看或修改保存的偏好 |

全局参数 `--vault <dir>`，也可以设环境变量 `APPVAULT_DIR`。

## Profile

一个应用一份 YAML。也可以写成 JSON——解码器是同一个（YAML 是 JSON 的超集），脚本生成规则时省事。

```yaml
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

放进 `~/.appvault/profiles/`，后缀 `.yaml`、`.yml`、`.json` 都会加载；同一 `id` 覆盖内置规则。

| 字段 | 说明 |
|---|---|
| `id` | 必填。小写字母、数字、`.`、`-`、`_`，也是快照里的目录名 |
| `name` | 显示名，缺省用 `id` |
| `name_en` | 英文界面下显示的名字，缺省用 `name` |
| `disabled` | 跳过这个 profile |
| `detect.exe` | 在 `PATH` 里找可执行文件 |
| `detect.paths` | 这些路径存在即视为已安装 |
| `detect.registry` | 这些注册表键存在即视为已安装 |
| `sources.files[].from` | 必填。文件或目录，支持 `%VAR%` 和 `~` |
| `sources.files[].to` | 还原到别处（`from` 是读取处） |
| `sources.files[].include` / `exclude` | glob 白名单与黑名单，黑名单优先 |
| `sources.files[].optional` | 路径不存在不算错误 |
| `sources.files[].max_file_size` | 单文件上限，默认 8 MB |
| `sources.files[].label` | 界面上显示的别名 |
| `sources.registry[].key` | `HKCU\...` 和完整写法都认 |
| `sources.commands[].run` | 把命令输出存成文本 |
| `restore.strategy` | `overwrite`、`merge`、`missing-only` |
| `restore.pre` / `post` | 还原前后钩子，通常用来 `taskkill` 释放文件锁 |
| `secrets.enabled` | 默认 `true`，`false` 关闭该应用的脱敏 |
| `secrets.patterns` | 匹配键名的正则 |

glob 语义：`*.log` 任意深度的同名文件，`snippets/*.json` 只一层，`**/*.json` 任意深度，
`Cache/**` 只匹配顶层的 `Cache`。大小写不敏感。

仓库就是个普通目录：

```
~/.appvault/
├── vault.json                 # schema 版本、创建时间、机器名
├── profiles/                  # 自己的规则，同 id 覆盖内置
├── snapshots/
│   └── 20261201-215508/
│       ├── snapshot.json      # 索引：来源模板、相对路径、sha256、脱敏标记
│       ├── files/vscode/settings.json
│       ├── registry/potplayer/HKEY_CURRENT_USER_Software_DAUM_PotPlayer.reg
│       └── commands/vscode/extensions.txt
└── backups/
    └── restore-20261201-220102/   # 上次 --apply 覆盖掉的原件
```

```bash
cd ~/.appvault && git init && git add -A && git commit -m "baseline"
```

## 内置 profile

列表顺序就是关注顺序：装了且采得到的在最前，装了但没配置的其次，没装的垫底。

| 分类 | profile |
|---|---|
| 开发 | `git`、`vscode`、`cursor`、`windowsterminal`、`powershell7`、`sublimetext`、`npm`、`pnpm`、`conda`、`pip`、`uv`、`scoop`、`ccswitch`、`wsl`、`docker`、`ssh` |
| 系统工具 | `everything`、`7zip`、`winrar`、`vlc`、`flameshot`、`snipaste`、`quicklook`、`powertoys`、`motrix`、`notepadpp`、`potplayer` |
| 文档 | `wps`、`typora`、`obsidian` |
| 浏览器 | `edge`、`chrome`（只备书签） |

即使和配置文件躺在同一个目录，下面这些也不会被采走：

- 私钥：`ssh` 只收 `config`、`*.pub`、`known_hosts`，`id_*`、`*.pem`、`*.ppk` 明确排除
- 浏览器凭据：只读 `Bookmarks`，不读 `Login Data`、`Cookies`、`Web Data`
- Electron 会话：只读 `Preferences`，不碰 `Local Storage`、`Network`
- 二进制凭据库：`cc-switch.db`、`*.kdbx`、钱包文件整体排除
- 聊天记录、代理订阅：不提供对应 profile

兜底还有一层：键名像 `apiKey`、`token`、`password` 的值入库前替换成 `***REDACTED***`，
含脱敏标记的文件还原时跳过，避免把掩码写成真密钥。

## 应用来源

清单回答「这台机器装了什么」。来源之所以重要，是因为它决定了配置落在哪：MSI 装的写在
`%APPDATA%` 和 `HKCU\Software`，Scoop 的配置在当前版本目录旁边，MSIX 包独占
`%LOCALAPPDATA%\Packages\<family>`，npm 和 pip 用各自的 rc 文件。

| 来源 | 怎么读 |
|---|---|
| 注册表 | 直接读 `Uninstall` 键（HKLM 64/32 位加 HKCU），跳过补丁、`ParentKeyName` 子项和 `SystemComponent` |
| 应用商店 | `%LOCALAPPDATA%\Packages` 下的包目录，经 AppModel 仓库找到安装位置，再读 `AppxManifest.xml` 拿显示名、版本、发布者，并据此区分应用和框架包 |
| winget | 调一次 `winget list`，按列位置解析（中英文表头都认） |
| Scoop | `%USERPROFILE%\scoop\apps\<name>\current\manifest.json` |
| Chocolatey | `%ProgramData%\chocolatey\lib\<pkg>\*.nuspec` |
| npm | `%APPDATA%\npm\node_modules`，含 `@scope/pkg` |
| pip | site-packages 下的 `*.dist-info`，CPython 与 conda 布局都覆盖 |
| Cargo | `%USERPROFILE%\.cargo\.crates.toml` |
| .NET Tool | `%USERPROFILE%\.dotnet\tools\.store\<id>\<ver>` |

除 winget 外都不执行命令，只读磁盘上已有的记录——包管理器没配好不该让整页空掉。

名称会先归一化：去掉 `64`/`x64`/`Portable` 后缀、厂商前缀，再过一张少量别名表，否则开始菜单里的
`Code`、注册表里的 `Microsoft Visual Studio Code`、winget 里的 `Microsoft.VisualStudioCode`
会变成三行。

按来源分类、跳过补丁和系统组件这几条借鉴自
[BCUninstaller](https://github.com/BCUninstaller/Bulk-Crap-Uninstaller)；把多个管理器合成一份清单、
按来源计数借鉴自 [UniGetUI](https://github.com/marticliment/UniGetUI)。AppVault 不做安装、卸载、
升级——那会让它变成更差的包管理器，而不是更好的备份工具。

## 安全

1. `restore` 不加 `--apply` 什么都不写。
2. 被覆盖的文件先进 `backups/restore-<时间戳>/`。
3. 含脱敏内容的文件还原时跳过，`--force-redacted` 才会写。
4. 私钥靠白名单排除，不靠黑名单。
5. 每个入库文件都有 sha256，`appvault verify` 随时核对。
6. `.reg` 保持 UTF-16LE，`reg import` 能直接吃，不做有损转换。

脱敏匹配的是键名，是张安全网，不是密钥管理器。存着生产凭据的配置，建议只备其中需要的部分。

## MCP

`appvault mcp` 通过 stdio 说 JSON-RPC，提供 17 个工具：`vault_status`、`list_apps`、
`list_snapshots`、`list_files`、`read_config`、`write_config`、`push_config`、`pack`、
`plan_restore`、`restore_snapshot`、`verify_snapshot`、`search`、`lint_config`、
`audit_config`、`add_profile`、`read_profile`、`export_snapshot`。

```json
{
  "mcpServers": {
    "appvault": {
      "command": "C:\\path\\to\\appvault.exe",
      "args": ["mcp"]
    }
  }
}
```

设置页可以把这段合并进 WorkBuddy、Claude、Cursor 或 VS Code，原文件先备份成 `.bak`。
工具刻意保守：`restore_snapshot` 默认只返回计划，`write_config` 改快照不动本机，
`push_config` 会先备份。

## 开发

```bash
go test ./...    # 单元测试
go vet ./...
```

```
main.go                 入口
internal/core/          引擎：检测、采集、还原、校验、浏览、导出
internal/cli/           命令与终端输出
internal/gui/           本机 HTTP 服务 + 内嵌页面（assets/：页面、样式、脚本、i18n）
internal/discover/      找已装程序及其配置目录
internal/sources/       来源探测：注册表、MSIX、winget、scoop、choco、npm、pip、cargo、dotnet
internal/manifest/      profile schema、校验、glob
internal/scan/          遍历、过滤、sha256、脱敏
internal/vault/         仓库布局与快照索引
internal/library/       内置与用户 profile 合并
internal/app/           桌面外壳：Win32 + WebView2，单实例
internal/search/        内嵌的文件名与内容搜索
internal/lint/          离线语法检查
internal/ai/            OpenAI 兼容的审计客户端
internal/mcp/           MCP 服务器
profiles/               内置 profile，编进二进制
```

界面是三个文件加一份字典：`assets/index.html` 起结构，`style.css` 是 Material 3 的色板与组件，
`app.js` 管渲染，`i18n.js` 放中英两套文案。加一条文案要两个语言都写，缺英文会回退到中文。

加一套配色只改 `style.css`：照着现有的块写一组 `primary / on-primary / primary-container /
on-primary-container / secondary-container / on-secondary-container / tertiary*`，明暗各一份，
再在 `app.js` 的 `ACCENTS` 和 `i18n.js` 的 `accent.*` 里各加一项。色值可以用 `.tools/palette.py`
从一颗种子色生成（按 M3 的 tone 40/90/10 取色，顺手核对 WCAG 对比度），改完跑一遍就能看到
哪些前景/背景组合不达标。

窗口没有系统边框，任务栏图标和快捷方式用的是编进 `rsrc_windows_*.syso` 的图标。换图标时：

```bash
go run ./tools/icongen
rsrc -ico assets/icon.ico -arch amd64 -o rsrc_windows_amd64.syso
```

把项目挂到自己的命名空间：

```bash
./scripts/set-module.sh github.com/<your-name>/appvault
```

## License

[MIT](LICENSE)
