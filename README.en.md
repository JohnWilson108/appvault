# AppVault

[![ci](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml/badge.svg)](https://github.com/JohnWilson108/appvault/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/JohnWilson108/appvault)](https://github.com/JohnWilson108/appvault/releases)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![go](https://img.shields.io/badge/go-1.23-00ADD8.svg)](go.mod)

**English** · [简体中文](README.md)

AppVault backs up the configuration of Windows applications as plain files plus one
YAML rule per app, and writes them back after a reinstall. Everything lives in a normal
folder, so `git` gives you history and a second copy.

It does not install software, uninstall software, or sync anything to a server.

![AppVault window](docs/screenshot-en.png)

## What it does

- **32 built-in profiles** for common apps: Git, VS Code, Cursor, Windows Terminal,
  PowerShell 7, Scoop, Conda, pip, npm, 7-Zip, WinRAR, VLC, Everything, WPS, PowerToys,
  Notepad++, PotPlayer, browser bookmarks, and more.
- **Machine inventory** from nine sources — registry, Microsoft Store (MSIX), winget,
  Scoop, Chocolatey, npm, pip, Cargo, .NET tools — filterable by source.
- **Scanner** that finds where each installed program keeps its settings and turns that
  into a profile. Registry, `%APPDATA%`, `%LOCALAPPDATA%`, portable folders and
  `%LOCALAPPDATA%\Packages` are all inspected.
- **Right-click any app** to see the paths it reads, open them in Explorer, or copy them.
- **Chinese and English UI**: pick System / 简体中文 / English in Settings and the whole
  window switches instantly. The choice is stored in `settings.json`; a profile can carry
  `name_en` to show a different name in English.
- **Material 3 look, seven colour schemes**: the Pixel palette and shapes — navigation rail,
  floating bottom bar, large rounded cards, in light and dark. Schemes are Violet, Mist blue,
  Teal, Moss, Rose, Amber and Graphite; every one is checked for WCAG contrast.
- **Snapshots you can read**: file tree, syntax highlighting, in-place editing, sha256
  verification, per-file diff against the current machine.
- **Dry run by default**: `restore` prints what it would change, `--apply` writes, and
  every overwritten file is copied to `backups/` first.
- **Secrets redacted** before they enter the vault; redacted files are skipped on restore.
- **One 8 MB binary** with the UI embedded, plus a CLI and an MCP server for agents.

## Install

Download `appvault_windows_amd64.zip` from [Releases](https://github.com/JohnWilson108/appvault/releases),
unzip it, and put `appvault.exe` anywhere on `PATH`.

Or build it (dependencies are vendored, no network needed):

```bash
git clone https://github.com/JohnWilson108/appvault
cd appvault
go build -mod=vendor -trimpath -ldflags "-s -w" -o appvault.exe .
```

Requires Go 1.23+. The binary is not code-signed, so SmartScreen shows a warning on first
run — choose *More info → Run anyway*.

## Quick start

Double-click `appvault.exe`. The first launch creates `%USERPROFILE%\.appvault` and opens
the inventory of this machine.

The same flow on the command line:

```console
$ appvault list                      # which profiles are detected here
$ appvault pack --note "before reinstall"
  ok vscode           2 files · 1 cmd         864 B
  ok git              1 file  · 1 cmd         101 B
  ok notepadpp        8 files                 21.4 KB   1 redacted
  ok potplayer        1 reg                   18.2 KB

  done 4 apps · 11 files · 40.5 KB

$ appvault diff latest               # what would change if you restored now
$ appvault restore latest --apply    # actually write it back
  ok restored 11 files, 1 registry key
  previous files saved to ~/.appvault/backups/restore-20261201-215520
```

`<snapshot>` accepts an id, an unambiguous prefix, or `latest`.

## The window

The exe creates its own Win32 window with a WebView2 control inside — it is not a browser
tab, and closing the window ends the process. The local server binds `127.0.0.1` on a
random port and rejects cross-origin requests.

| Tab | What is there |
|---|---|
| **Apps** | What this machine has: filter by source, search by name or path, hide system components, add a profile and pack it in one click |
| **Backup** | Pick apps, watch progress, write a snapshot; "Add manually" adopts any folder or file; every app has an editable rule |
| **History** | Per snapshot: files, diff, verify, restore. The file tree opens the actual text |
| **Settings** | Vault and export locations, extra scan roots, interface language, display mode and colour scheme, AI audit endpoint, MCP registration, desktop shortcut |

Right-clicking an app — in either the app grid or the scan results — lists the directories
that profile reads. The menu opens them in Explorer or copies the paths, which is the
quickest way to answer "where does this program actually keep its settings".

![Context menu with configuration paths](docs/context-menu-en.png)

The `中 / EN` button in the top bar flips the language, and Settings offers "System" as
well. Nothing reloads: the inventory, snapshot list and context menus all follow, and the
preference is written to `lang` in `settings.json`.

Two rows below it: **Appearance** (System / Light / Dark) and **Colour scheme** (seven dots).
The moon/sun button in the top bar is a shortcut for the former, and picking "System" makes
the window follow Windows' day/night switch. Both choices are stored as `theme` and `accent`
in `settings.json`. A scheme never touches the semantic colours — error, success and warning
keep their meaning.

![Display mode and colour scheme](docs/themes.png)

```console
$ appvault --vault D:\my-vault --size 1200,820   # window (default)
$ appvault gui --no-open                         # serve only, keep the console
$ appvault shortcut                              # desktop shortcut with the embedded icon
```

## CLI

| Command | Purpose |
|---|---|
| `appvault` / `appvault app` | Open the window |
| `appvault gui [--port n] [--no-open]` | Serve the UI in the default browser |
| `appvault init [dir]` | Create a vault (default `%USERPROFILE%\.appvault`) |
| `appvault list` | Profiles and whether they are detected |
| `appvault doctor [-p id]` | Check paths, sizes and the filters that apply |
| `appvault pack [-p id] [--all] [--note s] [--no-redact] [--max-size n]` | Capture a snapshot |
| `appvault status` | Latest snapshot vs. this machine |
| `appvault diff <snapshot>` | Per-file preview of a restore |
| `appvault restore <snapshot> [--apply] [-p id] [--force-redacted]` | Restore (dry run without `--apply`) |
| `appvault verify <snapshot>` | Check sha256 of every stored file |
| `appvault scan [--json] [--add-all] [--add id] [--min-score n]` | List installed apps and the profiles they would need |
| `appvault add <id> --from <path> [--to <path>] [--name s]` | Adopt a folder or file by hand |
| `appvault export <snapshot> [--out <dir\|zip>] [--folder]` | Export a snapshot |
| `appvault cat <snapshot> <app>/<rel>` | Print one file from a snapshot |
| `appvault search <q> [--regex] [--ext json,ini] [--dir d] [--profiles]` | Filename and content search |
| `appvault lint <file\|->` | Offline syntax check: JSON, YAML, XML, INI, `.reg`, TOML |
| `appvault audit <file\|-> [--no-ai] [--json]` | Syntax check plus an optional model review |
| `appvault new <id>` | Generate a profile skeleton |
| `appvault mcp [--vault dir]` | Run as an MCP server over stdio |
| `appvault config [set vault\|export\|scan-root\|lang\|theme\|accent <value>]` | Read or change saved preferences |

Global flag: `--vault <dir>` (or `APPVAULT_DIR`).

## Profiles

One YAML file per application. JSON works too — the decoder is the same, since YAML is a
superset of JSON — which is convenient when a profile is generated by a script.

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

Drop it into `~/.appvault/profiles/` as `.yaml`, `.yml` or `.json`; a user file with the
same `id` replaces the built-in one.

| Field | Meaning |
|---|---|
| `id` | Required. Lowercase letters, digits, `.`, `-`, `_`. Becomes the snapshot folder name |
| `name` | Display name, defaults to `id` |
| `name_en` | Name shown when the UI is in English, defaults to `name` |
| `disabled` | Skip this profile |
| `detect.exe` | Look for an executable on `PATH` |
| `detect.paths` | Treat the app as installed when these paths exist |
| `detect.registry` | Treat the app as installed when these keys exist |
| `sources.files[].from` | Required. File or directory, supports `%VAR%` and `~` |
| `sources.files[].to` | Restore here instead of `from` |
| `sources.files[].include` / `exclude` | Glob allow/deny lists; deny wins |
| `sources.files[].optional` | Missing path is not an error |
| `sources.files[].max_file_size` | Per-file limit, 8 MB by default |
| `sources.files[].label` | Name shown in the UI instead of the path |
| `sources.registry[].key` | `HKCU\...` and the long form both work |
| `sources.commands[].run` | Capture stdout of a command as text |
| `restore.strategy` | `overwrite`, `merge` or `missing-only` |
| `restore.pre` / `post` | Hooks around a restore, typically `taskkill` to release file locks |
| `secrets.enabled` | Defaults to `true`; `false` disables redaction for this app |
| `secrets.patterns` | Regexes matched against key names |

Glob rules: `*.log` matches at any depth, `snippets/*.json` only one level, `**/*.json` any
depth, `Cache/**` only the top-level `Cache`. Matching is case-insensitive.

A vault is a plain directory:

```
~/.appvault/
├── vault.json                 # schema version, created, machine
├── profiles/                  # your own rules, same id overrides built-ins
├── snapshots/
│   └── 20261201-215508/
│       ├── snapshot.json      # index: source template, path, sha256, redaction flag
│       ├── files/vscode/settings.json
│       ├── registry/potplayer/HKEY_CURRENT_USER_Software_DAUM_PotPlayer.reg
│       └── commands/vscode/extensions.txt
└── backups/
    └── restore-20261201-220102/   # files replaced by the last --apply
```

```bash
cd ~/.appvault && git init && git add -A && git commit -m "baseline"
```

## Built-in profiles

Installed and backed-up apps sort first, then installed apps with nothing to collect, then
apps that are not on this machine.

| Group | Profiles |
|---|---|
| Development | `git`, `vscode`, `cursor`, `windowsterminal`, `powershell7`, `sublimetext`, `npm`, `pnpm`, `conda`, `pip`, `uv`, `scoop`, `ccswitch`, `wsl`, `docker`, `ssh` |
| System tools | `everything`, `7zip`, `winrar`, `vlc`, `flameshot`, `snipaste`, `quicklook`, `powertoys`, `motrix`, `notepadpp`, `potplayer` |
| Documents | `wps`, `typora`, `obsidian` |
| Browsers | `edge`, `chrome` (bookmarks only) |

Notable exclusions, even when they sit next to the files being backed up:

- private keys — `ssh` takes `config`, `*.pub` and `known_hosts`, never `id_*`, `*.pem`, `*.ppk`
- browser credentials — only `Bookmarks` is read, not `Login Data`, `Cookies` or `Web Data`
- Electron sessions — `Preferences` only, no `Local Storage` or `Network`
- binary credential stores — `cc-switch.db`, `*.kdbx`, wallet files are excluded wholesale
- chat history and proxy subscriptions — no profile is offered for them

On top of that, values whose key looks like `apiKey`, `token` or `password` become
`***REDACTED***` before storage, and files containing redactions are skipped on restore so a
mask can never overwrite a real secret.

## Where apps come from

The inventory answers "what is installed here". The source matters because it decides where
the settings live: an MSI package writes to `%APPDATA%` and `HKCU\Software`, a Scoop install
keeps its config next to the current version, an MSIX package owns
`%LOCALAPPDATA%\Packages\<family>`, npm and pip use rc files.

| Source | How it is read |
|---|---|
| Registry | `Uninstall` keys directly (HKLM 64/32-bit plus HKCU); patches, `ParentKeyName` children and `SystemComponent` are skipped |
| Microsoft Store | Package folders under `%LOCALAPPDATA%\Packages`, resolved through the AppModel repository, then `AppxManifest.xml` for the display name, version, publisher and whether it is a real app rather than a framework |
| winget | One `winget list` call, parsed by column positions (Chinese and English headers) |
| Scoop | `%USERPROFILE%\scoop\apps\<name>\current\manifest.json` |
| Chocolatey | `%ProgramData%\chocolatey\lib\<pkg>\*.nuspec` |
| npm | `%APPDATA%\npm\node_modules`, including scoped packages |
| pip | `*.dist-info` under site-packages, CPython and conda layouts |
| Cargo | `%USERPROFILE%\.cargo\.crates.toml` |
| .NET tools | `%USERPROFILE%\.dotnet\tools\.store\<id>\<ver>` |

Only winget runs a command; everything else reads records already on disk, so a missing or
misconfigured package manager never blanks the page.

Names are normalised before matching — `64`/`x64`/`Portable` suffixes, vendor prefixes and a
short alias table — otherwise the Start Menu's `Code`, the registry's `Microsoft Visual
Studio Code` and winget's `Microsoft.VisualStudioCode` would be three rows.

The idea of classifying by source and skipping patches comes from
[BCUninstaller](https://github.com/BCUninstaller/Bulk-Crap-Uninstaller); merging several
managers into one list with per-source counts comes from
[UniGetUI](https://github.com/marticliment/UniGetUI). AppVault does not install, uninstall
or upgrade anything — that would make it a worse package manager, not a better backup tool.

## Safety

1. `restore` does nothing without `--apply`.
2. Every overwritten file is copied to `backups/restore-<timestamp>/` first.
3. Files with redacted secrets are skipped on restore; `--force-redacted` overrides that.
4. Private keys are excluded by an allow list, not a deny list.
5. Every stored file has a sha256; `appvault verify` re-checks them.
6. `.reg` files stay UTF-16LE so `reg import` consumes them unchanged.

Redaction matches on key names. It is a safety net, not a secret manager — for a config that
holds production credentials, back up only the parts you need.

## MCP

`appvault mcp` speaks JSON-RPC over stdio and exposes 17 tools: `vault_status`, `list_apps`,
`list_snapshots`, `list_files`, `read_config`, `write_config`, `push_config`, `pack`,
`plan_restore`, `restore_snapshot`, `verify_snapshot`, `search`, `lint_config`,
`audit_config`, `add_profile`, `read_profile`, `export_snapshot`.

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

Settings can merge this into WorkBuddy, Claude, Cursor or VS Code for you, after copying the
existing file to `.bak`. The tools are deliberately conservative: `restore_snapshot` returns
a plan unless told to apply, `write_config` edits the snapshot rather than the machine, and
`push_config` backs up what it replaces.

## Development

```bash
go test ./...    # unit tests
go vet ./...
```

```
main.go                 entry point
internal/core/          engine: detect, pack, restore, verify, browse, export
internal/cli/           commands and terminal output
internal/gui/           loopback HTTP server and the embedded UI (assets/)
internal/discover/      find installed apps and their config directories
internal/sources/       source detection: registry, MSIX, winget, scoop, choco, npm, pip, cargo, dotnet
internal/manifest/      profile schema, validation, glob matching
internal/scan/          walking, filtering, sha256, redaction
internal/vault/         vault layout and snapshot index
internal/library/       built-in plus user profiles
internal/app/           desktop shell: Win32 + WebView2, single instance
internal/search/        embedded filename and content search
internal/lint/          offline syntax checks
internal/ai/            OpenAI-compatible audit client
internal/mcp/           MCP server
profiles/               built-in profiles, embedded into the binary
```

The UI is three files plus one dictionary: `assets/index.html` for structure, `style.css`
for the Material 3 palette and components, `app.js` for rendering, and `i18n.js` for the
two languages. A new string needs both; a missing English one falls back to Chinese.

Adding a colour scheme is a `style.css` change: copy an existing block and give it its own
`primary / on-primary / primary-container / on-primary-container / secondary-container /
on-secondary-container / tertiary*` in light and dark, then add the name to `ACCENTS` in
`app.js` and `accent.*` in `i18n.js`. `.tools/palette.py` derives the values from a seed
colour using the M3 tone steps (40 / 90 / 10) and checks the WCAG ratio of every
foreground/background pair it produces.

The window has no system chrome, so the taskbar entry and shortcut use the icon compiled
into `rsrc_windows_*.syso`. To change that icon:

```bash
go run ./tools/icongen
rsrc -ico assets/icon.ico -arch amd64 -o rsrc_windows_amd64.syso
```

To move the project under your own namespace:

```bash
./scripts/set-module.sh github.com/<your-name>/appvault
```

## License

[MIT](LICENSE)
