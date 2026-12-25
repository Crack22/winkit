// Package plan 是 WinKit 的纯逻辑层：profile 解析、tweak 校验与归一化、
// 计划生成与权限判定。这里不做任何系统调用，可跨平台单测。
package plan

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Kind 是 tweak 的类型。
type Kind string

const (
	KindRegistry  Kind = "registry"  // 注册表写入/删除
	KindService   Kind = "service"   // 服务启动类型
	KindWinget    Kind = "winget"    // winget 软件包安装
	KindAppx      Kind = "appx"      // UWP（Appx）卸载
	KindPower     Kind = "power"     // 电源方案与休眠
	KindSchTask   Kind = "schtask"   // 计划任务启用/禁用
	KindTelemetry Kind = "telemetry" // 遥测等级（HKLM 策略）
)

// Risk 是 tweak 的风险等级。
type Risk string

const (
	RiskLow    Risk = "low"
	RiskMedium Risk = "medium"
	RiskHigh   Risk = "high"
)

// Description 是中英文双语描述。
type Description struct {
	Zh string `yaml:"zh" json:"zh"`
	En string `yaml:"en" json:"en"`
}

// Text 按语言取描述，缺失时回退到另一语言。
func (d Description) Text(lang string) string {
	if lang == "en" && d.En != "" {
		return d.En
	}
	if d.Zh != "" {
		return d.Zh
	}
	return d.En
}

// Tweak 是 profile 里的一条声明式改动。
// 不同 Kind 使用不同字段子集，Validate 负责检查必填项。
type Tweak struct {
	ID            string      `yaml:"id" json:"id"`
	Kind          Kind        `yaml:"kind" json:"kind"`
	Risk          Risk        `yaml:"risk" json:"risk"`
	RequiresAdmin bool        `yaml:"requires_admin" json:"requires_admin"`
	Description   Description `yaml:"description" json:"description"`

	// registry / telemetry
	Hive      string `yaml:"hive,omitempty" json:"hive,omitempty"`             // HKCU / HKLM
	Path      string `yaml:"path,omitempty" json:"path,omitempty"`             // 注册表路径（不含 hive）
	Name      string `yaml:"name,omitempty" json:"name,omitempty"`             // 值名
	ValueType string `yaml:"value_type,omitempty" json:"value_type,omitempty"` // dword / string
	Value     string `yaml:"value,omitempty" json:"value,omitempty"`           // 目标值（dword 用十进制字符串）
	Action    string `yaml:"action,omitempty" json:"action,omitempty"`         // set / delete / install / remove / disable / enable

	// service
	Service   string `yaml:"service,omitempty" json:"service,omitempty"`
	StartType string `yaml:"start_type,omitempty" json:"start_type,omitempty"` // auto / manual / disabled

	// winget
	Package string `yaml:"package,omitempty" json:"package,omitempty"` // winget 包 ID

	// appx
	Appx string `yaml:"appx,omitempty" json:"appx,omitempty"` // Appx 包名（如 Microsoft.BingNews）

	// power
	Scheme    string `yaml:"scheme,omitempty" json:"scheme,omitempty"`       // balanced / high-performance / power-saver
	Hibernate string `yaml:"hibernate,omitempty" json:"hibernate,omitempty"` // on / off

	// schtask
	Task string `yaml:"task,omitempty" json:"task,omitempty"` // 计划任务完整路径

	// telemetry
	Level *int `yaml:"level,omitempty" json:"level,omitempty"` // 0-3
}

// Profile 是一份声明式调优清单。
type Profile struct {
	Name        string      `yaml:"name" json:"name"`
	Description Description `yaml:"description" json:"description"`
	Tweaks      []Tweak     `yaml:"tweaks" json:"tweaks"`
}

// Parse 解析 YAML profile 并做校验与归一化。
func Parse(data []byte) (*Profile, error) {
	var p Profile
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("解析 profile 失败: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	p.Normalize()
	return &p, nil
}

// Validate 检查 profile 结构合法性（纯函数）。
func (p *Profile) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("profile 缺少 name")
	}
	if len(p.Tweaks) == 0 {
		return fmt.Errorf("profile %q 没有任何 tweak", p.Name)
	}
	seen := map[string]bool{}
	for i := range p.Tweaks {
		t := &p.Tweaks[i]
		if t.ID == "" {
			return fmt.Errorf("第 %d 条 tweak 缺少 id", i+1)
		}
		if seen[t.ID] {
			return fmt.Errorf("tweak id 重复: %s", t.ID)
		}
		seen[t.ID] = true
		switch t.Risk {
		case RiskLow, RiskMedium, RiskHigh:
		case "":
			t.Risk = RiskLow
		default:
			return fmt.Errorf("tweak %s: 未知风险等级 %q", t.ID, t.Risk)
		}
		if err := t.validateKind(); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tweak) validateKind() error {
	switch t.Kind {
	case KindRegistry:
		if t.Hive != "HKCU" && t.Hive != "HKLM" {
			return fmt.Errorf("tweak %s: hive 必须是 HKCU 或 HKLM", t.ID)
		}
		if t.Path == "" || t.Name == "" {
			return fmt.Errorf("tweak %s: registry 需要 path 与 name", t.ID)
		}
		if t.Action == "" {
			t.Action = "set"
		}
		if t.Action != "set" && t.Action != "delete" {
			return fmt.Errorf("tweak %s: registry action 必须是 set 或 delete", t.ID)
		}
		if t.Action == "set" {
			if t.ValueType != "dword" && t.ValueType != "string" {
				return fmt.Errorf("tweak %s: value_type 必须是 dword 或 string", t.ID)
			}
			if t.ValueType == "dword" {
				var n uint64
				if _, err := fmt.Sscan(t.Value, &n); err != nil || fmt.Sprint(n) != strings.TrimSpace(t.Value) {
					return fmt.Errorf("tweak %s: dword value 必须是十进制整数，得到 %q", t.ID, t.Value)
				}
			}
		}
	case KindService:
		if t.Service == "" {
			return fmt.Errorf("tweak %s: service 需要 service 名", t.ID)
		}
		switch t.StartType {
		case "auto", "manual", "disabled":
		default:
			return fmt.Errorf("tweak %s: start_type 必须是 auto/manual/disabled", t.ID)
		}
	case KindWinget:
		if t.Package == "" {
			return fmt.Errorf("tweak %s: winget 需要 package", t.ID)
		}
		if t.Action == "" {
			t.Action = "install"
		}
		if t.Action != "install" {
			return fmt.Errorf("tweak %s: winget 目前只支持 install", t.ID)
		}
	case KindAppx:
		if t.Appx == "" {
			return fmt.Errorf("tweak %s: appx 需要 appx 包名", t.ID)
		}
		if t.Action == "" {
			t.Action = "remove"
		}
		if t.Action != "remove" {
			return fmt.Errorf("tweak %s: appx 目前只支持 remove", t.ID)
		}
	case KindPower:
		switch t.Scheme {
		case "", "balanced", "high-performance", "power-saver":
		default:
			return fmt.Errorf("tweak %s: 未知电源方案 %q", t.ID, t.Scheme)
		}
		switch t.Hibernate {
		case "", "on", "off":
		default:
			return fmt.Errorf("tweak %s: hibernate 必须是 on 或 off", t.ID)
		}
		if t.Scheme == "" && t.Hibernate == "" {
			return fmt.Errorf("tweak %s: power 至少需要 scheme 或 hibernate", t.ID)
		}
	case KindSchTask:
		if t.Task == "" {
			return fmt.Errorf("tweak %s: schtask 需要 task 路径", t.ID)
		}
		if t.Action == "" {
			t.Action = "disable"
		}
		if t.Action != "disable" && t.Action != "enable" {
			return fmt.Errorf("tweak %s: schtask action 必须是 disable 或 enable", t.ID)
		}
	case KindTelemetry:
		if t.Level == nil || *t.Level < 0 || *t.Level > 3 {
			return fmt.Errorf("tweak %s: telemetry level 必须是 0-3", t.ID)
		}
	default:
		return fmt.Errorf("tweak %s: 未知 kind %q", t.ID, t.Kind)
	}
	return nil
}

// DerivedRequiresAdmin 按 tweak 类型推导是否必然需要管理员。
// profile 里写 false 也不能降级：HKLM/服务/计划任务/遥测/电源就是需要提权。
func (t *Tweak) DerivedRequiresAdmin() bool {
	switch t.Kind {
	case KindService, KindSchTask, KindTelemetry, KindPower:
		return true
	case KindRegistry:
		return t.Hive == "HKLM"
	default:
		return false
	}
}

// Normalize 归一化：权限取「声明值 OR 推导值」，保证计划判定不被 profile 写错降级。
func (p *Profile) Normalize() {
	for i := range p.Tweaks {
		if p.Tweaks[i].DerivedRequiresAdmin() {
			p.Tweaks[i].RequiresAdmin = true
		}
	}
}

// Target 描述这条 tweak 想把系统改成什么样（中文，兼容旧调用）。
func (t *Tweak) Target() string { return t.TargetText("zh") }

// TargetText 按语言描述目标状态。
func (t *Tweak) TargetText(lang string) string {
	en := lang == "en"
	_ = en
	switch t.Kind {
	case KindRegistry:
		if t.Action == "delete" {
			if en {
				return fmt.Sprintf("delete %s\\%s %s", t.Hive, t.Path, t.Name)
			}
			return fmt.Sprintf("删除 %s\\%s 的 %s", t.Hive, t.Path, t.Name)
		}
		return fmt.Sprintf("%s\\%s %s = %s (%s)", t.Hive, t.Path, t.Name, t.Value, t.ValueType)
	case KindService:
		if en {
			return fmt.Sprintf("service %s start type = %s", t.Service, t.StartType)
		}
		return fmt.Sprintf("服务 %s 启动类型 = %s", t.Service, t.StartType)
	case KindWinget:
		if en {
			return fmt.Sprintf("winget install %s", t.Package)
		}
		return fmt.Sprintf("winget 安装 %s", t.Package)
	case KindAppx:
		if en {
			return fmt.Sprintf("remove Appx %s", t.Appx)
		}
		return fmt.Sprintf("卸载 Appx %s", t.Appx)
	case KindPower:
		parts := []string{}
		if t.Scheme != "" {
			if en {
				parts = append(parts, "scheme="+t.Scheme)
			} else {
				parts = append(parts, "电源方案="+t.Scheme)
			}
		}
		if t.Hibernate != "" {
			if en {
				parts = append(parts, "hibernate="+t.Hibernate)
			} else {
				parts = append(parts, "休眠="+t.Hibernate)
			}
		}
		return strings.Join(parts, "，")
	case KindSchTask:
		if en {
			return fmt.Sprintf("scheduled task %s %s", t.Task, t.Action)
		}
		return fmt.Sprintf("计划任务 %s %s", t.Task, t.Action)
	case KindTelemetry:
		if en {
			return fmt.Sprintf("telemetry level = %d", *t.Level)
		}
		return fmt.Sprintf("遥测等级 = %d", *t.Level)
	default:
		return string(t.Kind)
	}
}

// ExpectedCurrent 返回 apply 后 Current 应呈现的规范形式，
// 后端 Current 必须用同一格式，doctor 靠它判 match/drift。
func (t *Tweak) ExpectedCurrent() string {
	switch t.Kind {
	case KindRegistry:
		if t.Action == "delete" {
			return "(不存在)"
		}
		return t.ValueType + ":" + t.Value
	case KindService:
		return t.StartType
	case KindWinget:
		return "installed"
	case KindAppx:
		return "not installed"
	case KindPower:
		parts := []string{}
		if t.Scheme != "" {
			parts = append(parts, "scheme="+t.Scheme)
		}
		if t.Hibernate != "" {
			parts = append(parts, "hibernate="+t.Hibernate)
		}
		return strings.Join(parts, ",")
	case KindSchTask:
		if t.Action == "enable" {
			return "enabled"
		}
		return "disabled"
	case KindTelemetry:
		return fmt.Sprintf("dword:%d", *t.Level)
	default:
		return "?"
	}
}

// PlanItem 是计划表里的一行。
type PlanItem struct {
	Tweak       Tweak
	Current     string // 当前值（读不到时为 "?"，不存在时为 "(不存在)" 由调用方填）
	Target      string
	NeedsAdmin  bool
	Blocked     bool   // 因权限不足被拦
	BlockReason string // 被拦原因（内部标识，渲染层翻译）
}

// Plan 是一次 apply 的完整计划。
type Plan struct {
	ProfileName string
	Items       []PlanItem
}

// BlockedCount 返回被权限拦下的项数。
func (pl *Plan) BlockedCount() int {
	n := 0
	for _, it := range pl.Items {
		if it.Blocked {
			n++
		}
	}
	return n
}

// BuildPlan 生成计划（纯函数）：current 是每条 tweak 的当前值描述，
// isAdmin 表示当前进程是否已提权。需提权但未提权的项标 Blocked，
// 调用方必须在 BlockedCount>0 时整批拒绝，不产生部分写入。
func BuildPlan(p *Profile, current map[string]string, isAdmin bool) *Plan {
	pl := &Plan{ProfileName: p.Name}
	for _, t := range p.Tweaks {
		cur, ok := current[t.ID]
		if !ok || cur == "" {
			cur = "?"
		}
		it := PlanItem{
			Tweak:      t,
			Current:    cur,
			Target:     t.Target(),
			NeedsAdmin: t.RequiresAdmin,
		}
		if t.RequiresAdmin && !isAdmin {
			it.Blocked = true
			it.BlockReason = "needs_admin"
		}
		pl.Items = append(pl.Items, it)
	}
	return pl
}

// SortedIDs 返回排序后的 tweak id（给 list 稳定输出用）。
func (p *Profile) SortedIDs() []string {
	ids := make([]string, 0, len(p.Tweaks))
	for _, t := range p.Tweaks {
		ids = append(ids, t.ID)
	}
	sort.Strings(ids)
	return ids
}
