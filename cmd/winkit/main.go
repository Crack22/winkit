// WinKit：Windows 声明式调优与初始化 CLI。
// 把重装系统后的设置写成 YAML profile，一条命令 apply，
// 每条 tweak 都有快照与回滚，--dry-run 先看计划再动手。
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Crack22/winkit/internal/engine"
	"github.com/Crack22/winkit/internal/plan"
	"github.com/Crack22/winkit/internal/report"
	"github.com/Crack22/winkit/internal/tweaks"
	"github.com/Crack22/winkit/profiles"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

// 全局选项：-lang zh|en（默认跟随系统语言环境变量）、-backup-dir。
type options struct {
	lang      string
	backupDir string
}

func defaultLang() string {
	for _, k := range []string{"WINKIT_LANG", "LANG", "LANGUAGE"} {
		if v := os.Getenv(k); v != "" {
			return report.Lang(v)
		}
	}
	return "zh"
}

func t(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}

func usage(lang string) {
	fmt.Print(t(lang, `WinKit - Windows 声明式调优与初始化 CLI

用法:
  winkit list [profile]              列出内置 profile，或某个 profile 的明细
  winkit apply <profile|文件.yaml>    应用 profile（默认先展示计划并确认）
      --dry-run                      只打印计划，无任何写入
      --yes                          跳过确认（脚本化场景）
  winkit revert <快照id|last>        按快照回滚
  winkit doctor [profile|文件.yaml]   检查当前系统与 profile 的匹配情况（默认 minimal）
  winkit version                     版本

全局选项（放在子命令后）:
  -lang zh|en                        输出语言（默认跟随系统）
  -backup-dir <目录>                 快照目录（默认 %ProgramData%\WinKit\backups）

内置 profile: minimal（隐私/无广告） dev（开发） gaming（游戏） cleanup（清理预装）
`, `WinKit - declarative Windows tuning & setup CLI

Usage:
  winkit list [profile]              List built-in profiles, or one profile in detail
  winkit apply <profile|file.yaml>   Apply a profile (shows plan, asks first)
      --dry-run                      Print the plan only, no writes
      --yes                          Skip confirmation (scripting)
  winkit revert <snapshot-id|last>   Roll back from a snapshot
  winkit doctor [profile|file.yaml]  Check system vs profile (default minimal)
  winkit version                     Version

Global flags (after the subcommand):
  -lang zh|en                        Output language (default: system)
  -backup-dir <dir>                  Snapshot dir (default %ProgramData%\WinKit\backups)

Built-in profiles: minimal, dev, gaming, cleanup
`))
}

// loadProfile 参数可以是内置 profile 名，也可以是 YAML 文件路径。
func loadProfile(arg string) (*plan.Profile, error) {
	if strings.HasSuffix(arg, ".yaml") || strings.HasSuffix(arg, ".yml") || strings.Contains(arg, "/") || strings.Contains(arg, `\`) {
		data, err := os.ReadFile(arg)
		if err != nil {
			return nil, err
		}
		return plan.Parse(data)
	}
	return profiles.Load(arg)
}

func run(args []string) int {
	lang := defaultLang()
	if len(args) == 0 {
		usage(lang)
		return 2
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list":
		return cmdList(rest, lang)
	case "apply":
		return cmdApply(rest, lang)
	case "revert":
		return cmdRevert(rest, lang)
	case "doctor":
		return cmdDoctor(rest, lang)
	case "version", "-version", "--version":
		fmt.Println("winkit", version, runtime.GOOS+"/"+runtime.GOARCH)
		return 0
	case "help", "-h", "--help":
		usage(lang)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "%s: %s\n", t(lang, "未知命令", "Unknown command"), cmd)
		usage(lang)
		return 2
	}
}

func parseFlags(name string, args []string, lang string, extra func(*flag.FlagSet)) (*options, []string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	opts := &options{lang: lang, backupDir: engine.DefaultDir()}
	fs.StringVar(&opts.lang, "lang", lang, "zh|en")
	fs.StringVar(&opts.backupDir, "backup-dir", opts.backupDir, "snapshot dir")
	if extra != nil {
		extra(fs)
	}
	// 允许 flag 出现在位置参数前后：反复解析直到只剩位置参数。
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	opts.lang = report.Lang(opts.lang)
	return opts, positional, nil
}

func cmdList(args []string, lang string) int {
	opts, pos, err := parseFlags("list", args, lang, nil)
	if err != nil {
		return 2
	}
	if len(pos) == 0 {
		all, err := profiles.All()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Print(report.RenderProfileList(all, opts.lang))
		return 0
	}
	p, err := loadProfile(pos[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(report.RenderProfileDetail(p, opts.lang))
	return 0
}

func cmdApply(args []string, lang string) int {
	var dryRun, yes bool
	opts, pos, err := parseFlags("apply", args, lang, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "plan only")
		fs.BoolVar(&yes, "yes", false, "skip confirmation")
	})
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(os.Stderr, t(opts.lang, "用法: winkit apply <profile|文件.yaml> [--dry-run] [--yes]",
			"Usage: winkit apply <profile|file.yaml> [--dry-run] [--yes]"))
		return 2
	}
	p, err := loadProfile(pos[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	backend := tweaks.New()
	pl := engine.MakePlan(p, backend)
	fmt.Print(report.RenderPlan(pl, opts.lang))

	if dryRun {
		fmt.Println(t(opts.lang, "（dry-run：未做任何写入）", "(dry-run: nothing was written)"))
		return 0
	}
	if pl.BlockedCount() > 0 {
		fmt.Fprintln(os.Stderr, t(opts.lang,
			"拒绝执行：有 tweak 需要管理员权限而当前未提权，未做任何写入。请用管理员终端重跑。",
			"Refused: some tweaks need admin rights and this process is not elevated; nothing was written. Re-run from an elevated terminal."))
		return 1
	}
	if !yes {
		fmt.Print(t(opts.lang, "确认应用以上计划？[y/N] ", "Apply this plan? [y/N] "))
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.ToLower(strings.TrimSpace(line))
		if line != "y" && line != "yes" {
			fmt.Println(t(opts.lang, "已取消，未做任何写入。", "Cancelled, nothing was written."))
			return 0
		}
	}
	store := &engine.Store{Dir: opts.backupDir}
	sf, err := engine.Apply(p, backend, store, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, engine.ErrNeedsAdmin) {
			return 1
		}
		return 1
	}
	fmt.Printf(t(opts.lang, "已应用 %s（%d 项）。快照: %s\n回滚: winkit revert %s\n",
		"Applied %s (%d tweaks). Snapshot: %s\nRoll back: winkit revert %s\n"),
		p.Name, len(sf.Entries), sf.ID, sf.ID)
	return 0
}

func cmdRevert(args []string, lang string) int {
	opts, pos, err := parseFlags("revert", args, lang, nil)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(os.Stderr, t(opts.lang, "用法: winkit revert <快照id|last>", "Usage: winkit revert <snapshot-id|last>"))
		return 2
	}
	store := &engine.Store{Dir: opts.backupDir}
	res, err := engine.Revert(pos[0], tweaks.New(), store)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf(t(opts.lang, "快照 %s：已还原 %d 项", "Snapshot %s: reverted %d item(s)"), res.SnapshotID, len(res.Done))
	if len(res.Done) > 0 {
		fmt.Printf(" (%s)", strings.Join(res.Done, ", "))
	}
	fmt.Println()
	if len(res.Failed) > 0 {
		for id, msg := range res.Failed {
			fmt.Fprintf(os.Stderr, "  %s: %s\n", id, msg)
		}
		fmt.Fprintln(os.Stderr, t(opts.lang, "以上项回滚失败，请按提示手动处理。", "The items above failed to revert; handle them manually as noted."))
		return 1
	}
	return 0
}

func cmdDoctor(args []string, lang string) int {
	opts, pos, err := parseFlags("doctor", args, lang, nil)
	if err != nil {
		return 2
	}
	name := "minimal"
	if len(pos) > 0 {
		name = pos[0]
	}
	p, err := loadProfile(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	items := engine.Doctor(p, tweaks.New())
	fmt.Print(report.RenderDoctor(p.Name, items, opts.lang))
	return 0
}
