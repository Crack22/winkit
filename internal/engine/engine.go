// Package engine 编排 apply / revert / doctor：
// 权限判定 → 整批快照 → 落盘 → 逐项应用（失败回滚已完成项）。
// 核心不变式：无快照不写；被权限拦下时零写入、不产生快照文件。
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Crack22/winkit/internal/plan"
	"github.com/Crack22/winkit/internal/report"
)

// Prior 是一条 tweak 改动前的状态。Value 是后端自定的不透明编码
// （如注册表的 "dword:1" / "string:abc"），engine 不解释它。
type Prior struct {
	Existed bool   `json:"existed"`
	Value   string `json:"value,omitempty"`
}

// Backend 是系统调用抽象。真实实现只在 Windows 上可用
// （internal/tweaks），测试用假后端验证编排逻辑。
type Backend interface {
	IsAdmin() bool
	// Current 返回与 plan.Tweak.ExpectedCurrent 同格式的当前值描述。
	Current(t plan.Tweak) (string, error)
	// Snapshot 读取改动前状态；读不到必须报错，engine 会整批中止。
	Snapshot(t plan.Tweak) (Prior, error)
	Apply(t plan.Tweak) error
	Revert(t plan.Tweak, prior Prior) error
}

// Entry 是快照文件里的一条记录。
type Entry struct {
	Tweak   plan.Tweak `json:"tweak"`
	Prior   Prior      `json:"prior"`
	Applied bool       `json:"applied"`
}

// SnapshotFile 是一次 apply 的完整快照，JSON 落盘。
type SnapshotFile struct {
	ID          string    `json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	ProfileName string    `json:"profile_name"`
	Entries     []Entry   `json:"entries"`
}

// ErrNeedsAdmin 表示有 tweak 需要管理员但当前未提权，整批已拒绝。
var ErrNeedsAdmin = errors.New("needs admin")

// Store 管理快照目录（默认 %ProgramData%\WinKit\backups）。
type Store struct {
	Dir string
}

// DefaultDir 返回默认快照目录，可用环境变量 WINKIT_BACKUP_DIR 覆盖。
func DefaultDir() string {
	if d := os.Getenv("WINKIT_BACKUP_DIR"); d != "" {
		return d
	}
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "WinKit", "backups")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "winkit-backups")
	}
	return filepath.Join(home, ".winkit", "backups")
}

func (s *Store) path(id string) string {
	return filepath.Join(s.Dir, id+".json")
}

// Save 把快照写入磁盘（原子替换，避免写一半崩溃留下坏文件）。
func (s *Store) Save(sf *SnapshotFile) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path(sf.ID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(sf.ID))
}

// List 返回全部快照 ID（按时间升序，ID 本身带时间戳）。
func (s *Store) List() ([]string, error) {
	ents, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".json") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// Load 读取快照；id 为 "last" 时取最近一次。
func (s *Store) Load(id string) (*SnapshotFile, error) {
	if id == "last" {
		ids, err := s.List()
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("没有可回滚的快照")
		}
		id = ids[len(ids)-1]
	}
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, fmt.Errorf("读取快照 %s 失败: %w", id, err)
	}
	var sf SnapshotFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("快照 %s 损坏: %w", id, err)
	}
	return &sf, nil
}

// CurrentMap 读取每条 tweak 的当前值（读不到的留空，计划表显示 ?）。
func CurrentMap(p *plan.Profile, b Backend) map[string]string {
	m := map[string]string{}
	for _, t := range p.Tweaks {
		if cur, err := b.Current(t); err == nil {
			m[t.ID] = cur
		}
	}
	return m
}

// MakePlan 生成计划（dry-run 与 apply 共用，保证看到的和执行的判定一致）。
func MakePlan(p *plan.Profile, b Backend) *plan.Plan {
	return plan.BuildPlan(p, CurrentMap(p, b), b.IsAdmin())
}

// Apply 执行一次完整的声明式应用。
// 顺序：权限判定（被拦→整批拒绝）→ 整批快照（任一失败→整批中止）
// → 快照落盘 → 逐项应用（中途失败→回滚已完成项）。
func Apply(p *plan.Profile, b Backend, store *Store, now time.Time) (*SnapshotFile, error) {
	pl := MakePlan(p, b)
	if n := pl.BlockedCount(); n > 0 {
		return nil, fmt.Errorf("%w: %d 项需要管理员权限，当前未提权，已整批拒绝、未做任何写入", ErrNeedsAdmin, n)
	}

	sf := &SnapshotFile{
		ID:          now.Format("20060102-150405") + "-" + p.Name,
		CreatedAt:   now,
		ProfileName: p.Name,
	}
	// 先整批快照：无快照不写。
	for _, t := range p.Tweaks {
		prior, err := b.Snapshot(t)
		if err != nil {
			return nil, fmt.Errorf("快照 %s 失败，整批中止、未做任何写入: %w", t.ID, err)
		}
		sf.Entries = append(sf.Entries, Entry{Tweak: t, Prior: prior})
	}
	// 快照先落盘再动手，崩溃后也能 revert。
	if err := store.Save(sf); err != nil {
		return nil, fmt.Errorf("保存快照失败，整批中止、未做任何写入: %w", err)
	}

	for i := range sf.Entries {
		if err := b.Apply(sf.Entries[i].Tweak); err != nil {
			// 回滚已完成项（逆序），如实汇总回滚失败。
			var rbErrs []string
			for j := i - 1; j >= 0; j-- {
				if rerr := b.Revert(sf.Entries[j].Tweak, sf.Entries[j].Prior); rerr != nil {
					rbErrs = append(rbErrs, fmt.Sprintf("%s: %v", sf.Entries[j].Tweak.ID, rerr))
				} else {
					sf.Entries[j].Applied = false
				}
			}
			_ = store.Save(sf)
			if len(rbErrs) > 0 {
				return sf, fmt.Errorf("应用 %s 失败: %w；且以下回滚也失败（快照 %s 保留，可手动 revert）: %s",
					sf.Entries[i].Tweak.ID, err, sf.ID, strings.Join(rbErrs, "; "))
			}
			return sf, fmt.Errorf("应用 %s 失败: %w；已完成项已回滚，快照 %s 保留", sf.Entries[i].Tweak.ID, err, sf.ID)
		}
		sf.Entries[i].Applied = true
		_ = store.Save(sf) // 每项后更新落盘，崩溃时 Applied 状态可信
	}
	return sf, nil
}

// RevertResult 是回滚的逐项结果。
type RevertResult struct {
	SnapshotID string
	Done       []string
	Failed     map[string]string
}

// Revert 按快照逆序还原。逐项尽力而为，失败如实报告、不假装成功。
func Revert(id string, b Backend, store *Store) (*RevertResult, error) {
	sf, err := store.Load(id)
	if err != nil {
		return nil, err
	}
	res := &RevertResult{SnapshotID: sf.ID, Failed: map[string]string{}}
	for i := len(sf.Entries) - 1; i >= 0; i-- {
		e := sf.Entries[i]
		if err := b.Revert(e.Tweak, e.Prior); err != nil {
			res.Failed[e.Tweak.ID] = err.Error()
		} else {
			res.Done = append(res.Done, e.Tweak.ID)
		}
	}
	return res, nil
}

// Doctor 对比 profile 期望与当前系统状态。
func Doctor(p *plan.Profile, b Backend) []report.DoctorItem {
	var items []report.DoctorItem
	for _, t := range p.Tweaks {
		it := report.DoctorItem{Tweak: t, Target: t.ExpectedCurrent(), Status: "unknown", Current: "?"}
		if cur, err := b.Current(t); err == nil {
			it.Current = cur
			if cur == it.Target {
				it.Status = "match"
			} else {
				it.Status = "drift"
			}
		}
		items = append(items, it)
	}
	return items
}
