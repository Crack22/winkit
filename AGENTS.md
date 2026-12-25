# AGENTS.md

WinKit：Windows 声明式调优与初始化 CLI（Go）。

## 约定

- 注释与 README 用简体中文；用户可见文案走中英文双语（`-lang zh|en`）。
- 纯逻辑（`internal/plan`、`internal/report`、快照结构）必须可跨平台单测，
  系统调用只放在 `internal/tweaks` 的 Windows 实现里。
- 安全红线：任何验证都不得在真实系统上执行真实 apply；
  本地只跑 `--dry-run` 与纯逻辑测试，Windows 冒烟只在 CI 动 HKCU 临时测试键。
- 无快照不写：apply 前整批快照，任一失败整批中止。
- 需提权未提权时整批拒绝，不产生部分写入。
- 依赖只用标准库 + `golang.org/x/sys/windows/registry` + `gopkg.in/yaml.v3`。
- 小步提交，每个里程碑跑 `go vet ./...` 与 `go test ./...`。
