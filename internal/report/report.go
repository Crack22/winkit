// Package report 负责把计划、列表、doctor 结果渲染成终端文本（中英文）。
package report

import (
	"fmt"
	"strings"

	"github.com/Crack22/winkit/internal/plan"
)

// Lang 归一化语言标识：只认 en，其余按 zh。
func Lang(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "en") {
		return "en"
	}
	return "zh"
}

func t(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}

// RenderPlan 渲染 apply 计划表：项、当前值、将改成、风险、是否需管理员。
func RenderPlan(pl *plan.Plan, lang string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", t(lang, "计划", "Plan"), pl.ProfileName)
	for _, it := range pl.Items {
		admin := t(lang, "否", "no")
		if it.NeedsAdmin {
			admin = t(lang, "是", "yes")
		}
		mark := " "
		if it.Blocked {
			mark = "!"
		}
		fmt.Fprintf(&b, "%s [%s] %s\n", mark, it.Tweak.ID, it.Tweak.Description.Text(lang))
		fmt.Fprintf(&b, "    %s: %s\n", t(lang, "当前", "current"), it.Current)
		fmt.Fprintf(&b, "    %s: %s\n", t(lang, "目标", "target"), it.Tweak.TargetText(lang))
		fmt.Fprintf(&b, "    %s: %s  %s: %s", t(lang, "风险", "risk"), it.Tweak.Risk, t(lang, "需管理员", "admin"), admin)
		if it.Blocked {
			fmt.Fprintf(&b, "  (%s)", t(lang, "未提权，将被拒绝", "not elevated, will be refused"))
		}
		b.WriteString("\n")
	}
	if n := pl.BlockedCount(); n > 0 {
		fmt.Fprintf(&b, "%s\n", fmt.Sprintf(
			t(lang, "注意：%d 项需要管理员权限，当前未提权，apply 将整批拒绝、不会部分写入。请用管理员终端重跑。",
				"Note: %d item(s) need admin rights and this process is not elevated; apply will refuse the whole batch with no partial writes. Re-run from an elevated terminal."), n))
	}
	return b.String()
}

// RenderProfileList 渲染内置 profile 列表。
func RenderProfileList(profiles []*plan.Profile, lang string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s:\n", t(lang, "可用 profile", "Available profiles"))
	for _, p := range profiles {
		fmt.Fprintf(&b, "  %-10s %s (%d %s)\n", p.Name, p.Description.Text(lang), len(p.Tweaks), t(lang, "项", "tweaks"))
	}
	return b.String()
}

// RenderProfileDetail 渲染单个 profile 的 tweak 明细。
func RenderProfileDetail(p *plan.Profile, lang string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n%s\n", t(lang, "Profile", "Profile"), p.Name, p.Description.Text(lang))
	for _, tw := range p.Tweaks {
		admin := ""
		if tw.RequiresAdmin {
			admin = t(lang, " [需管理员]", " [admin]")
		}
		fmt.Fprintf(&b, "  [%s] (%s/%s)%s %s\n      %s\n",
			tw.ID, tw.Kind, tw.Risk, admin, tw.Description.Text(lang), tw.TargetText(lang))
	}
	return b.String()
}

// DoctorItem 是 doctor 的一行结果。
type DoctorItem struct {
	Tweak   plan.Tweak
	Current string
	Target  string
	Status  string // match / drift / unknown
}

// RenderDoctor 渲染 doctor 结果。
func RenderDoctor(profileName string, items []DoctorItem, lang string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "doctor: %s\n", profileName)
	match, drift, unknown := 0, 0, 0
	for _, it := range items {
		var label string
		switch it.Status {
		case "match":
			label = t(lang, "已匹配", "match")
			match++
		case "drift":
			label = t(lang, "不一致", "drift")
			drift++
		default:
			label = t(lang, "无法读取", "unknown")
			unknown++
		}
		fmt.Fprintf(&b, "  [%s] %s: %s (%s: %s / %s: %s)\n",
			it.Tweak.ID, label, it.Tweak.Description.Text(lang),
			t(lang, "当前", "current"), it.Current, t(lang, "目标", "target"), it.Tweak.TargetText(lang))
	}
	fmt.Fprintf(&b, "%s: %d %s, %d %s, %d %s\n", t(lang, "汇总", "Summary"),
		match, t(lang, "已匹配", "match"), drift, t(lang, "不一致", "drift"), unknown, t(lang, "无法读取", "unknown"))
	return b.String()
}
