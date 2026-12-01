# AppVault

> 把 Windows 上每个软件的配置，变成声明式、可版本化、可撤销的一次快照。

[![ci](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml/badge.svg)](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/JohnWilson108/appvault)](https://github.com/JohnWilson108/appvault/releases)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![go](https://img.shields.io/badge/go-1.23-00ADD8.svg)](go.mod)

AppVault 不做整机镜像，也不做云同步。它只做一件事：**把「配置在哪、怎么拿、怎么放回去」写成一份 YAML（或 JSON，两者等价），然后照着执行。**

![AppVault 界面](docs/screenshot.png)

## 它能做什么

| 你要的 | AppVault 的做法 |
|---|---|
| **软件太多，懒得一个个配** | 扫描本机已装的程序，自动找出它们的配置目录，按「配置密度」排序，一键生成 profile 并备份 |
| **软件自己导出的配置也要进来** | 「手动添加」指向任意目录或单个文件；`from` 是读取处，`to` 是还原处，两者可以不在同一个地方 |
| **备份放到我想放的位置** | 仓库位置、导出位置、额外的扫描目录都能在设置里改，`export` 还能打包成 zip 丢进网盘 |
| **想看备份里到底存了什么** | 快照文件树逐层展开，点开就是原文：JSON / YAML / XML / INI / .reg 都带语法高亮，脱敏处有标记 |
| **想直接改一改** | 内置编辑器，改完存回快照（自动重算哈希），需要时一键写回本机的真实位置 |
| **找「这个配置写在哪」** | 内嵌 fd + grep：`Ctrl+K` 一个输入框，文件名和文件内容一起搜，结果带行号，点一下就跳到那一行 |
| **怕配置写错了** | 离线语法检查（JSON/YAML/XML/INI/.reg/TOML，带行号和改法）+ 可选的大模型审计：解释每个部分是干什么的、哪里该改 |
| **想让别的 AI 也能用** | `appvault mcp` 把仓库变成一个 MCP 服务器，17 个工具，任何支持 MCP 的智能体都能读快照、查配置、做审计 |

三种用法，同一套引擎：

```console
$ appvault            # 双击 exe：开一个 AppVault 窗口（进程就是 appvault.exe）
$ appvault gui        # 想用浏览器看：起服务并打开默认浏览器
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

扫描发现了什么：

```console
$ appvault scan
AppVault 扫描了 46 个目录 · 找到 148 个程序 · 35 个可备份的新应用

  ID                 NAME                     CONFIG   DETAIL
  jupyter-notebook   Jupyter Notebook         1        new
    %APPDATA%\jupyter 19 files · 23.6 KB
  motrix             Motrix                   1        new
    %APPDATA%\Motrix 91 files · 14.2 MB
  ccswitch           ccswitch                 2        new
    %APPDATA%\com.ccswitch.desktop 305 files · 30.6 MB
  ...
```

![自动发现](docs/discover.png)

备份里存了什么，点开就能看：

![文件浏览与编辑](docs/browse.png)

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

- **内置 32 个常用应用规则** — Git、VS Code、Cursor、终端、Scoop/Conda/npm、7-Zip、VLC、Everything、WPS、PowerToys、浏览器书签等开箱即备；扫描后**装了且采得到的排最前**，装了没配置的其次，没装的垫底，每张卡都能看到要采多少文件
- **应用清单是首页** — 打开就是这台机器装了什么：注册表 + winget + scoop + choco + npm + pip + Cargo + .NET Tool 八个来源合并，按来源筛选、按名字搜、系统组件可一键隐藏
- **自动发现** — 扫描装了什么程序、配置在哪，给出可添加的清单（缓存和索引会被排到后面），一键生成 profile，并标出每个程序是哪个包管理器装的
- **手动收编任意配置** — 软件自己导出的文件夹、单个 ini/json、甚至 U 盘里拷来的备份，指定路径即可纳入版本管理
- **看得见、改得动** — 快照内文件树 + 语法高亮查看器 + 编辑器，改完存回快照或直接写回本机
- **位置随你定** — 仓库目录、导出目录、额外扫描目录都可配置；`export` 可打包成 zip
- **双击就是一个应用** — 界面内嵌进二进制，窗口由 exe 自己创建（Win32 + WebView2 控件），进程、任务栏图标、标题都是 AppVault 的；关掉窗口进程就退出，不会跳到浏览器
- **内嵌 fd + grep** — 纯 Go 实现的文件名 / 内容搜索，不用装 ripgrep 或 fd，`Ctrl+K` 直接搜，结果带行号并能跳转
- **离线语法检查 + AI 审计** — 先本地解析出语法错误（带行号和改法），再可选地让大模型解释每个部分、指出危险设置；接口地址、Key、模型都能自己填，任何 OpenAI 兼容服务都行
- **可被别的智能体调用（MCP）** — `appvault mcp` 走 stdio 提供 17 个工具：读快照、比对、备份、还原、搜索、语法检查、AI 审计
- **声明式 Profile** — 每个软件一份 YAML 或 JSON（两种写法都能读），描述路径、包含/排除规则、注册表键、还原钩子
- **默认只预览** — `restore` 不加 `--apply` 绝不写盘；`diff` 逐文件展示 `new / changed / same`
- **还原前自动备份** — 被覆盖的旧文件进 `backups/restore-<时间戳>/`，可手工回退
- **密钥脱敏** — `apiKey` / `token` / `password` 等键的值在入库前替换为 `***REDACTED***`，且**脱敏文件默认不还原**，避免把掩码写回真实配置
- **注册表支持** — 走 `reg.exe export/import`，跨用户名、跨机器可还原
- **零依赖单文件** — 约 8 MB 静态二进制（含界面资源与按架构内嵌的 WebView2 加载器），依赖已 vendor，`go build` 无需联网
- **Git 友好** — 快照是纯目录 + JSON 索引，`git diff` 能看清每一次配置变更

---

## 安装

从 [Releases](https://github.com/JohnWilson108/appvault/releases) 下载 `appvault_windows_amd64.zip`，解压后把 `appvault.exe` 放进 `PATH`。

或者自己编译（仓库已 vendor，离线可编）：

```bash
git clone https://github.com/JohnWilson108/appvault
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

双击 `appvault.exe` 就是一个应用窗口：

![主界面](docs/screenshot.png)

- **窗口是自己的**：`appvault.exe` 直接创建一个 Win32 窗口，里面放 WebView2 控件。进程、任务栏图标、窗口类全都属于 AppVault——不是"让 Edge 帮忙开个页面"，也不存在退化成浏览器标签页的路径
- **引擎内嵌**：`WebView2Loader.dll` 按架构编进了二进制，运行时从内存加载，exe 旁边不需要放任何 DLL；Windows 11 和更新过的 Windows 10 自带 WebView2 运行时，没有的话程序会直接告诉你下载地址
- **关窗即退出**：窗口消息循环结束，本地服务跟着关；再次双击不会开第二个实例，只会把已有窗口叫到前面
- **尺寸自适应**：默认 1280×880，但会按屏幕工作区收窄，1366×768 的笔记本上也不会被任务栏挡住底部按钮
- **数据不出本机**：页面与接口全部走 `127.0.0.1` 随机端口，跨域请求被拒绝（`Origin` 校验 + JSON 内容类型）
- 想用浏览器、或者要看日志：`appvault gui`（会保留控制台输出）

四个页签：

| 页签 | 能做什么 |
|---|---|
| **应用**（首页） | 这台机器上装了什么：按来源筛选（注册表 / winget / scoop / choco / npm / pip / Cargo / .NET Tool）、按名称或路径搜索、只看可备份或只看找不到配置的；每张卡片直接「添加并备份」 |
| **备份** | 勾选要备份的应用 → 看实时进度 → 生成快照；「+ 手动添加」收编任意配置目录；每个应用都有「规则」可直接改 YAML |
| **历史** | 每份快照可「文件 / 差异 / 校验 / 还原」；文件树点开就是原文，能编辑、能写回本机；还原前先给出 `新增 / 变更 / 一致 / 脱敏` 的数量和逐文件列表 |
| **设置** | 仓库位置、导出位置、额外扫描目录、导出 zip、校验；AI 审计的接口与 Key；一键把 AppVault 写进其他客户端的 MCP 配置；创建桌面快捷方式 |

界面上做的事和命令行完全一致——都调用同一套 `internal/core`，所以 GUI 里的备份，`appvault diff` 里也能看到。

```console
$ appvault --vault D:\my-vault --size 1200,820    # 窗口模式（默认）
$ appvault gui --vault D:\my-vault --no-open      # 浏览器模式，不自动打开
$ appvault gui --port 8080                        # 固定端口
```

| 参数 | 说明 |
|---|---|
| `--vault <dir>` | 指定仓库位置，默认 `%USERPROFILE%\.appvault`（不存在会自动创建） |
| `--size 1200,820` | 窗口尺寸（仅窗口模式；超出屏幕时会自动收窄） |
| `--browser` | 不改窗口，直接用默认浏览器打开（适合远程桌面 / 想看控制台输出） |
| `--port <n>` | 固定端口，默认随机 |
| `--no-open` | 不自动打开浏览器（仅 `gui`） |

窗口没有系统 chrome，所以留一个桌面入口更方便：

```console
$ appvault shortcut
  ok  快捷方式已创建：C:\Users\me\Desktop\AppVault.lnk
```

快捷方式用 exe 里已经嵌好的图标（`rsrc_windows_*.syso`），Explorer 和任务栏显示的都是它。

---

## 搜索：内嵌的 fd + grep

`Ctrl+K` 或右上角的搜索框，一个输入框同时搜**文件名**和**文件内容**：

![搜索面板](docs/search.png)

```console
$ appvault search font                          # 文件名 + 内容
$ appvault search 'editor\.(font|tab)' --regex
$ appvault search "C:\Users" --ext json,ini --limit 50
$ appvault search theme --snapshot 20261130-225610
$ appvault search node_modules --dir "%APPDATA%\Code"   # 直接搜任意目录
```

- 纯 Go 实现，不依赖 `fd` / `rg`；配置那种「几千个小文件」的目录也是毫秒级
- 默认大小写不敏感，`--case` 区分；`--regex` 按正则解释；`--profiles` 连规则库一起搜
- 每行命中都带行号，点结果直接跳到那一行（查看器左侧有行号栏）
- 结果按应用分组，默认最多 200 条，超出会提示截断

---

## AI 审计：这份配置有没有写错

打开快照里的任意配置文件，点「检查这份配置」：

1. **先离线**：按真实格式解析（JSON/JSONC、YAML、XML、INI、`.reg`、TOML），报出语法错误的**行号、原因、改法**。常见坑都认识——尾逗号、单引号、没转义的反斜杠（`"C:\Users"` 写成单反斜杠）、重复键、YAML 用 tab 缩进、`.reg` 缺头、XML 标签不配对、BOM / UTF-16。
2. **再按需**：配置了 AI 就把它交给模型，拿到「这句话是什么意思 / 哪里危险 / 该怎么改」，以及每个顶层键（或 `[节]`）的作用说明。

```
设置 → AI 审计 → 服务商（DeepSeek / OpenAI / Kimi / GLM / 通义 / OpenRouter / 本地 Ollama / 自定义）
```

- 任何 **OpenAI 兼容** 的 `chat/completions` 都能用，`base_url` 填到 `/v1` 即可，程序会自己补全
- Key 存在 `%APPDATA%\AppVault\settings.json`（明文，权限 0600）；不想落盘就设环境变量，优先级更高：

```console
set APPVAULT_AI_KEY=sk-...
set APPVAULT_AI_BASE=https://api.deepseek.com/v1
set APPVAULT_AI_MODEL=deepseek-chat
```

- 没配 Key 也能用：语法检查完全离线，一个字节都不出本机
- 命令行同样可用：

```console
$ appvault lint settings.json                 # 只做离线检查
$ appvault audit settings.json                # 语法检查 + 模型审计
$ appvault audit settings.json --json         # 结构化输出，方便接脚本
$ type settings.json | appvault lint -        # 从管道读
```

---

## 接给别的智能体（MCP）

```console
$ appvault mcp
```

stdio 传输的 MCP 服务器（JSON-RPC 2.0，一行一条消息），注册到任意 MCP 客户端即可：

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

设置页有「写入 WorkBuddy / Claude / Cursor / VS Code 配置」按钮，会先把原文件备份成 `.bak` 再合并进去。

| 工具 | 作用 |
|---|---|
| `vault_status` / `list_apps` / `list_snapshots` | 仓库概览、应用与安装检测、快照列表 |
| `list_files` / `read_config` | 快照里存了什么、某个文件的原文（含格式与还原目标路径） |
| `write_config` / `push_config` | 改写快照里的文件；或写回本机真实位置（先自动备份旧文件） |
| `pack` | 采集一份新快照 |
| `plan_restore` / `restore_snapshot` | 预览差异；`apply=true` 才真正写盘 |
| `verify_snapshot` | 用 sha256 校验快照 |
| `search` | 内嵌 fd + grep：按文件名或内容找配置 |
| `lint_config` / `audit_config` | 语法检查；带 AI 的审计 |
| `add_profile` / `read_profile` | 新增应用规则、读现有规则 |
| `export_snapshot` | 导出 zip 或文件夹 |

设计上刻意保守：`restore_snapshot` 默认只返回计划，`write_config` 只改快照不动本机，`push_config` 会先备份——让智能体有能力干活，但不会一上来就把你的配置改坏。

---

## 命令参考

| 命令 | 作用 |
|---|---|
| `appvault` / `appvault app` | 打开应用窗口（无参数运行时默认执行它） |
| `appvault gui` | 起本地服务并用默认浏览器打开（保留控制台输出） |
| `appvault init [dir]` | 创建 vault（默认 `%USERPROFILE%\.appvault`） |
| `appvault list` | 列出所有 profile 及安装检测结果 |
| `appvault doctor [-p id]` | 体检：路径是否存在、件数与体积、命中的过滤规则 |
| `appvault pack [-p id] [--all] [--note s] [--no-redact] [--max-size n]` | 采集为一个新快照 |
| `appvault status` | 最新快照 vs 当前机器 |
| `appvault diff <snapshot>` | 逐文件预览还原会改什么 |
| `appvault restore <snapshot> [--apply] [-p id] [--force-redacted]` | 还原；默认 dry-run |
| `appvault verify <snapshot>` | 用 sha256 校验快照完整性 |
| `appvault scan [--json] [--add-all] [--add id] [--min-score n]` | 扫描本机，列出/写入可添加的 profile |
| `appvault add <id> --from <path> [--to <path>] [--name s]` | 为手工指定的目录或文件创建 profile |
| `appvault export <snapshot> [--out <dir\|zip>] [--folder]` | 导出快照为 zip 或普通目录 |
| `appvault cat <snapshot> <app>/<rel>` | 直接打印快照里的某个文件 |
| `appvault config [set vault\|export\|scan-root <path>]` | 查看/修改保存的偏好 |
| `appvault new <id>` | 扫描 `%APPDATA%` 等目录，生成 profile 骨架 |
| `appvault search <query> [--snapshot s] [--content] [--regex] [--profiles] [--ext a,b] [--dir d]` | 内嵌 fd + grep，搜文件名与内容 |
| `appvault lint <file\|-> [--snapshot s --app id --rel p] [--json]` | 离线语法检查 |
| `appvault audit <file\|-> [--no-ai] [--json]` | 语法检查 + AI 审计 |
| `appvault mcp [--vault dir]` | 以 MCP 服务器（stdio）身份运行 |
| `appvault shortcut [--out p]` | 创建带图标的桌面快捷方式 |

`<snapshot>` 可以是 ID、唯一前缀或 `latest`。全局参数 `--vault <dir>`（等价环境变量 `APPVAULT_DIR`）。

---

## 内置 profile：32 个常用应用

装好就能备，不用自己写规则。列表的顺序就是「该不该管它」的顺序：**装了且采得到的在最前，装了但还没配置的其次，没装的排在最后**，每组内按名称排。

### 开发与终端

| profile | 采集 | 不含 |
|---|---|---|
| `git` | `~/.gitconfig`、include、生效配置快照 | 凭据缓存 |
| `vscode` | User 下的设置、快捷键、片段、profile、扩展清单 | `globalStorage`、`workspaceStorage`、`History` |
| `cursor` | 同 vscode（Cursor 是 VS Code 分支） | 同上，外加对话状态 |
| `windowsterminal` | `settings.json`（profile、配色、字号） | — |
| `powershell7` | `profile.ps1`、PSReadLine 显示选项 | 命令历史（常含粘过的 token） |
| `npm` / `pnpm` | `.npmrc`、store 与镜像配置 | 依赖实体 |
| `conda` / `pip` / `uv` | `.condarc`、`pip.ini`、`uv.toml` | 环境包体 |
| `scoop` | `config.json`、bucket 与应用清单 | `scoop/apps` 里的程序本身 |
| `ccswitch` | 界面设置与切换历史 | `cc-switch.db`（供应商密钥） |
| `sublimetext` | `Packages/User` 下的设置与插件配置 | Package Control 缓存 |
| `wsl` | `.wslconfig`（内存/网络/默认发行版） | 发行版磁盘 |
| `docker` | Docker Desktop 的 `settings.json` | `~/.docker/config.json` 里的仓库凭据 |
| `ssh` | `config`、`*.pub`、`known_hosts` | `id_*` 私钥、`*.pem`、`*.ppk` |

### 系统与常用工具

| profile | 采集 | 不含 |
|---|---|---|
| `everything` | `Everything.ini` | 索引数据库（会自己重建）、搜索历史 |
| `7zip` | `HKCU\Software\7-Zip`、便携版 `7zFM.ini` | — |
| `winrar` | `WinRAR.ini`、`rarreg.key` | 主题图片 |
| `vlc` | `vlcrc`、`vlc-qt-interface.ini` | 媒体库播放列表、封面缓存 |
| `flameshot` / `snipaste` | 截图工具的快捷键与保存路径 | 截图文件本身 |
| `quicklook` | 各插件 `.config` | — |
| `powertoys` | 各模块 `settings.json`（FancyZones、Run 等） | 日志、更新包 |
| `motrix` | `Preferences` | Chromium 缓存、会话存储 |
| `notepadpp` | `config.xml`、快捷键、自定义语言、主题 | `backup/`、`session.xml` |
| `potplayer` | 偏好（注册表）＋ 便携版 ini | `Cache/` |

### 文档与内容

| profile | 采集 | 不含 |
|---|---|---|
| `wps` | `configs/`、`customui/`、界面设置 | 缓存、词典、云盘副本、头像 |
| `typora` | `conf.user.json`、主题 | — |
| `obsidian` | 保险库列表与界面设置 | 笔记内容（在各 vault 里） |

### 浏览器（只备书签）

| profile | 采集 | 不含 |
|---|---|---|
| `edge` / `chrome` | `Bookmarks`（Default、Profile 1、Profile 2） | `Login Data`、`Cookies`、`Web Data`、`History` |

### 这些永远不进快照

配置备份最容易出的问题不是漏备，而是把不该备的备走了。下面这些，即使和配置文件躺在同一个目录里，内置 profile 也不会去读：

| 类型 | 例子 | 处理方式 |
|---|---|---|
| 私钥 | `~/.ssh/id_*`、`*.pem`、`*.ppk` | 白名单只放行 `config`/`*.pub`/`known_hosts` |
| 浏览器凭据 | `Login Data`、`Cookies`、`Web Data` | 只收 `Bookmarks`，其余不读 |
| Electron 应用会话 | `Local Storage`、`Network`、`Session Storage` | 只收 `Preferences` |
| 二进制凭据库 | `cc-switch.db`、`*.kdbx`、钱包文件 | 整文件排除——脱敏只认文本格式 |
| 聊天记录 | `Documents\WeChat Files`、`Tencent Files` | 不提供对应 profile |
| 注册表里的加密口令 | WinSCP / Navicat / Xshell 的会话表 | 不提供对应 profile |
| 代理节点 | Clash / FlClash 的订阅配置 | 不提供对应 profile |

兜底还有一层：JSON / INI / YAML / TOML / XML / `.reg` 里键名像 `apiKey`、`token`、`password` 的值，入库前替换成 `***REDACTED***`，并且**脱敏文件默认不还原**，免得把掩码写回真实配置。规则自己写时，`secrets.patterns` 可以放宽到 `.*_authToken.*` 这类嵌套键名。

## 应用清单：来源与筛选

首页回答的是「这台机器上装了什么」。和卸载器不同，AppVault 关心来源不是为了卸载，而是**来源决定了配置会落在哪**：MSI 装的写在 `%APPDATA%` 和 `HKCU\Software`，scoop 的配置常常就在 `scoop\apps\<name>\current` 旁边，npm 全局包用 rc 文件，pip 包散在各自的项目里。

| 来源 | 怎么读 | 读不到时 |
|---|---|---|
| 注册表 | 直接读 `Uninstall` 键（HKLM 64/32 位 + HKCU），跳过补丁、`ParentKeyName` 子项和 `SystemComponent` | 权限不足时显示「注册表不可读」 |
| winget | 调一次 `winget list`，按列宽解析（中英文表头都认） | 没装就显示「没有安装 winget」 |
| Scoop | `%USERPROFILE%\scoop\apps\<name>\current\manifest.json` | 路径不存在 |
| Chocolatey | `%ProgramData%\chocolatey\lib\<pkg>\*.nuspec` | 路径不存在 |
| npm | `%APPDATA%\npm\node_modules`（含 `@scope/pkg`）读 `package.json` | 路径不存在 |
| pip | site-packages 下的 `*.dist-info`，覆盖 CPython 与 conda 布局 | 路径不存在 |
| Cargo | `%USERPROFILE%\.cargo\.crates.toml` | 路径不存在 |
| .NET Tool | `%USERPROFILE%\.dotnet\tools\.store\<id>\<ver>` | 路径不存在 |

除 winget 外都不执行命令，只读磁盘上的既有记录——包管理器本身可能没在 `PATH` 里，而一个备份工具不该因为 `choco` 没配好就整页空掉。

清单上能做四件事：

- **按来源筛**：点 `Scoop 12` 这样的标签只看该来源，再点一次取消；计数是当前「隐藏系统组件」状态下的真实条数
- **按状态筛**：全部 / 可备份（找到配置目录）/ 找不到配置（装了但没东西可采）
- **搜索**：名称、包名、`package.json` 里的 id、配置目录模板都能匹配
- **隐藏系统组件**：`npm`、`corepack`、`pip`、`setuptools` 这类自带的工具默认折叠，免得把真正装的东西淹掉

名称匹配做了归一化：去掉 `64`/`x64`/`Portable` 后缀、厂商前缀（Microsoft/Google/…）、常见别名（`Visual Studio Code` → `vscode`），否则 Start Menu 里的 `Code`、注册表里的 `Microsoft Visual Studio Code`、winget 里的 `Microsoft.VisualStudioCode` 会变成三行。

**借鉴与边界**：来源分类、按来源筛选、跳过补丁和系统组件这几条来自 [BCUninstaller](https://github.com/BCUninstaller/Bulk-Crap-Uninstaller)；多管理器合并成一个列表、按来源分组计数、把「已安装」和「可添加」分开的做法来自 [UniGetUI](https://github.com/marticliment/UniGetUI)。**不做的是安装、卸载、升级**——AppVault 只负责备份配置，把这三件事做成半个包管理器只会让人误以为它能管好软件。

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

同一份规则也可以写成 JSON。解码器是同一个（YAML 是 JSON 的超集），字段名与结构完全一致，适合用脚本生成规则：

```json
{
  "id": "potplayer",
  "name": "PotPlayer",
  "detect": { "exe": ["PotPlayerMini64.exe"], "registry": ["HKCU\\Software\\DAUM\\PotPlayer"] },
  "sources": {
    "files": [
      { "from": "%APPDATA%\\PotPlayerMini64", "include": ["*.ini", "*.dps"], "exclude": ["Cache/**"], "optional": true }
    ]
  },
  "restore": { "strategy": "overwrite", "pre": ["taskkill /IM PotPlayerMini64.exe /F"] }
}
```

放进 `~/.appvault/profiles/` 时，`.yaml` / `.yml` / `.json` 三种后缀都会被加载，同一个 `id` 覆盖内置规则。在界面里编辑一份 JSON 规则并保存，落盘仍然是合法 JSON（编辑器内部按 YAML 表达）。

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
| `sources.files[].to` | **还原到别处**：`from` 是读取位置，`to` 是写回位置（手工导出的配置常用） |
| `sources.files[].label` | 界面里显示的别名，替代原始路径 |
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
├── profiles/                      # 用户自定义 profile（YAML 或 JSON，同 id 覆盖内置）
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
- [x] **自动发现** — 扫描已装程序与配置目录，一键生成 profile
- [x] **手动收编 + 还原目标重定向** — `add --from --to`
- [x] **快照文件浏览与编辑** — 语法高亮、就地修改、写回本机
- [x] **可配置位置** — 仓库 / 导出 / 扫描范围
- [x] **`export`** — 打包成 zip，便于分发与云备份
- [x] **桌面应用窗口** — Win32 + 内嵌 WebView2，窗口归 exe 自己、自带图标、单实例、桌面快捷方式
- [x] **内嵌 fd + grep** — 文件名 / 内容搜索，`Ctrl+K` 直达
- [x] **离线语法检查 + AI 审计** — 带行号的错误与改法，可选接大模型解释
- [x] **MCP 服务器** — `appvault mcp`，把仓库开放给其他智能体
- [ ] `watch` — 监听配置目录变化，自动生成快照
- [ ] `import <zip>` — 新机器上一条命令拉起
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
internal/core/           引擎：检测、采集、还原、校验、浏览/编辑、导出（CLI 与 GUI 共用）
internal/cli/            命令实现与终端输出
internal/gui/            本机 HTTP 服务 + 内嵌网页（assets/）
internal/discover/       扫描已装程序与配置目录，生成 profile
internal/sources/        应用来源探测（注册表 / winget / scoop / choco / npm / pip / Cargo / .NET Tool）
internal/settings/       保存的偏好（仓库 / 导出 / 扫描范围）
internal/manifest/       profile schema、校验、glob 匹配
internal/vars/           %VAR% 与 {placeholder} 展开
internal/scan/           遍历 / 过滤 / sha256 / 脱敏
internal/reg/            reg.exe 封装
internal/vault/          vault 布局与快照索引
internal/library/        内置 + 用户 profile 合并
internal/app/            桌面外壳：Win32 + WebView2 窗口、隐藏控制台、单实例、尺寸自适应
internal/shortcut/       桌面快捷方式
internal/search/         内嵌 fd + grep
internal/lint/           离线语法检查（JSON/YAML/XML/INI/.reg/TOML）
internal/ai/             OpenAI 兼容的审计客户端
internal/mcp/            MCP 服务器（stdio + 17 个工具）
profiles/                内置 profile（go:embed 进二进制）
assets/                  应用图标（.ico / .png / .svg）
tools/icongen/           图标生成器（纯 Go 画图，无外部依赖）
```

图标改样后重新生成（会同时写出 `assets/icon.ico`、`icon-256.png`、`icon.svg` 和界面用的 favicon）：

```bash
go run ./tools/icongen
rsrc -ico assets/icon.ico -arch amd64 -o rsrc_windows_amd64.syso
```

`.syso` 已经提交进仓库，平时编译不需要额外工具；只有换图标时才跑上面两条。

依赖已 `go mod vendor`，clone 后无需联网即可编译。若要把项目挂到自己的命名空间：

```bash
./scripts/set-module.sh github.com/<your-name>/appvault
```

---

## License

[MIT](LICENSE)
