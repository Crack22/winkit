# WinKit

Windows 声明式调优与初始化 CLI。把「重装系统后那一堆设置」写成一份 YAML profile，
一条命令应用；每条 tweak 都有快照与回滚，`--dry-run` 先看计划再动手。

单文件 exe，零运行时依赖，支持 windows/amd64 与 arm64。

## 为什么

网上的一次性调优脚本看不见要改什么、改错了退不回去、下次重装还得重找。
WinKit 的核心是三件事：

- **声明式**：想要的系统状态写在 YAML 里，可以进 Git、可以 diff、新机器原样复用。
- **快照 + 回滚**：apply 前把每一项的改动前状态导出为 JSON 快照到
  `%ProgramData%\WinKit\backups\`，`winkit revert last` 按快照逐项还原。
  **没有快照的项绝不写**——快照阶段任何一项失败，整批中止、零写入。
- **权限分级**：HKCU 等用户级改动直接执行；HKLM、服务、计划任务等需管理员的
  改动在未提权时**整批拒绝并明确提示**，不产生部分写入，不静默提权、不绕 UAC。

设计取舍详见 [docs/THINKING.md](docs/THINKING.md)。

## 安装

从 [Releases](https://github.com/Crack22/winkit/releases) 下载对应架构的 zip，
解压得到 `winkit.exe`，放进 PATH 或直接运行。无安装程序、无运行时依赖。

从源码构建（Go 1.22+）：

```powershell
go build -o winkit.exe ./cmd/winkit
```

## 用法

```powershell
winkit list                     # 列出内置 profile
winkit list minimal             # 看某个 profile 的明细
winkit apply minimal --dry-run  # 只打印计划表，无任何写入
winkit apply minimal            # 展示计划，确认后应用（需管理员项请用管理员终端）
winkit apply my.yaml --yes      # 应用自己的 profile，跳过确认
winkit doctor minimal           # 检查当前系统与 profile 的匹配情况
winkit revert last              # 按最近一次快照回滚
winkit revert 20261225-120000-minimal
```

全局选项（放在子命令后）：`-lang zh|en` 输出语言（默认跟随系统）、
`-backup-dir <目录>` 快照目录（默认 `%ProgramData%\WinKit\backups`，
也可用环境变量 `WINKIT_BACKUP_DIR`）。

### 内置 profile

| profile | 内容 |
| --- | --- |
| `minimal` | 隐私与无广告：关广告 ID、关个性化提示、开始菜单不联网搜索、显示扩展名、遥测降到基本、禁用 DiagTrack、禁用 CEIP 任务 |
| `dev` | 开发环境：显示扩展名/隐藏文件、长路径、开发者模式、winget 装 Git / VS Code / Windows Terminal |
| `gaming` | 游戏：游戏模式、高性能电源、关鼠标加速 |
| `cleanup` | 清理预装：关消费者功能、卸载 Clipchamp / News / 获取帮助 / 反馈中心 |

## 自定义 profile

每个 tweak 带 id、描述、风险等级、是否需管理员。支持的 kind：
`registry`（写入/删除，dword/string）、`service`（启动类型）、
`winget`（安装）、`appx`（卸载 UWP）、`power`（电源方案/休眠）、
`schtask`（计划任务禁用/启用）、`telemetry`（遥测等级 0-3）。

```yaml
name: my-setup
description: {zh: 我的初始化, en: My setup}
tweaks:
  - id: show-extensions
    kind: registry
    risk: low
    description: {zh: 显示文件扩展名, en: Show file extensions}
    hive: HKCU
    path: Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced
    name: HideFileExt
    value_type: dword
    value: "0"
  - id: install-git
    kind: winget
    risk: low
    description: {zh: 安装 Git, en: Install Git}
    package: Git.Git
```

注意：HKLM / 服务 / 计划任务 / 遥测 / 电源类 tweak 必然需要管理员，
profile 里写 `requires_admin: false` 也不会降级，计划生成时会按类型推导纠正。

## 风险提示与回滚方式

- 调优类工具是高风险领域。**先 `--dry-run` 看清计划再 apply**，
  重要机器请先建系统还原点。
- 回滚：`winkit revert last`（或指定快照 id）。快照在
  `%ProgramData%\WinKit\backups\`，是普通 JSON，可以自己检查。
- Appx 卸载不完全可逆：回滚会尝试从 WindowsApps 重新注册，
  若包文件已被系统清理，只能从 Microsoft Store 重装；回滚结果会如实报告每一项。
- winget 回滚只卸载「apply 时由 WinKit 装上」的包，原本就有的不动。
- WinKit 不做「一键清理垃圾」式的激进操作，只做可声明、可快照、可回滚的改动。

## 已知限制

- 注册表只支持 dword 与 string（含删除），binary / multi-string 会明确报错。
- 服务/计划任务名称随 Windows 版本变化时，快照阶段查不到就整批中止，不猜、不跳过。
- winget 需要系统装有「应用安装程序」；没有时 winget 类 tweak 会报错并整批中止。
- 非管理员执行含需提权 tweak 的 profile 会整批拒绝；把用户级与系统级拆成两个
  profile，或用管理员终端运行。

## 开发

```bash
go vet ./...
go test ./...        # 纯逻辑单测，跨平台
GOOS=windows GOARCH=amd64 go build ./cmd/winkit
```

CI：ubuntu 跑 vet/test + amd64/arm64 交叉编译；windows-latest 跑原生测试与
HKCU 临时测试键冒烟（apply → 断言变更 → revert → 断言完全还原，
见 `scripts/smoke.ps1`）。打 `v*` tag 自动发布双架构 zip + SHA256。

## 免责声明

本工具会修改系统设置。使用前请阅读计划表、备份重要数据；
因使用本工具造成的系统问题，作者不承担责任。MIT 许可证。
