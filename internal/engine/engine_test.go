package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Crack22/winkit/internal/plan"
)

// fakeBackend 是内存假后端，记录调用顺序，验证编排不变式。
type fakeBackend struct {
	admin       bool
	state       map[string]string // tweak id -> 当前规范值
	snapshotErr map[string]bool
	applyErr    map[string]bool
	applied     []string
	reverted    []string
}

func newFake(admin bool) *fakeBackend {
	return &fakeBackend{admin: admin, state: map[string]string{},
		snapshotErr: map[string]bool{}, applyErr: map[string]bool{}}
}
func (f *fakeBackend) IsAdmin() bool { return f.admin }
func (f *fakeBackend) Current(t plan.Tweak) (string, error) {
	if v, ok := f.state[t.ID]; ok {
		return v, nil
	}
	return "(不存在)", nil
}
func (f *fakeBackend) Snapshot(t plan.Tweak) (Prior, error) {
	if f.snapshotErr[t.ID] {
		return Prior{}, errors.New("读不到")
	}
	v, ok := f.state[t.ID]
	return Prior{Existed: ok, Value: v}, nil
}
func (f *fakeBackend) Apply(t plan.Tweak) error {
	if f.applyErr[t.ID] {
		return errors.New("写失败")
	}
	f.state[t.ID] = t.ExpectedCurrent()
	f.applied = append(f.applied, t.ID)
	return nil
}
func (f *fakeBackend) Revert(t plan.Tweak, prior Prior) error {
	if prior.Existed {
		f.state[t.ID] = prior.Value
	} else {
		delete(f.state, t.ID)
	}
	f.reverted = append(f.reverted, t.ID)
	return nil
}

func mustProfile(t *testing.T, y string) *plan.Profile {
	t.Helper()
	p, err := plan.Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const twoUserTweaks = `
name: x
tweaks:
  - {id: a, kind: registry, hive: HKCU, path: P, name: A, value_type: dword, value: "1"}
  - {id: b, kind: registry, hive: HKCU, path: P, name: B, value_type: dword, value: "2"}
`

func TestApplyAndRevertRoundTrip(t *testing.T) {
	b := newFake(false)
	b.state["a"] = "dword:9"
	store := &Store{Dir: t.TempDir()}
	p := mustProfile(t, twoUserTweaks)
	sf, err := Apply(p, b, store, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if b.state["a"] != "dword:1" || b.state["b"] != "dword:2" {
		t.Fatalf("apply 后状态不对: %v", b.state)
	}
	if _, err := os.Stat(filepath.Join(store.Dir, sf.ID+".json")); err != nil {
		t.Fatal("快照文件应落盘")
	}
	res, err := Revert("last", b, store)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) != 0 || b.state["a"] != "dword:9" {
		t.Fatalf("revert 后应还原 a=dword:9，得到 %v / %v", b.state, res)
	}
	if _, ok := b.state["b"]; ok {
		t.Fatal("b 原本不存在，revert 后应删除")
	}
}

func TestNeedsAdminRefusesWholeBatch(t *testing.T) {
	b := newFake(false) // 未提权
	store := &Store{Dir: t.TempDir()}
	p := mustProfile(t, `
name: x
tweaks:
  - {id: a, kind: registry, hive: HKCU, path: P, name: A, value_type: dword, value: "1"}
  - {id: b, kind: registry, hive: HKLM, path: P, name: B, value_type: dword, value: "2"}
`)
	_, err := Apply(p, b, store, time.Now())
	if !errors.Is(err, ErrNeedsAdmin) {
		t.Fatalf("应返回 ErrNeedsAdmin，得到 %v", err)
	}
	if len(b.applied) != 0 {
		t.Fatal("被权限拦下时绝不能有部分写入")
	}
	ids, _ := store.List()
	if len(ids) != 0 {
		t.Fatal("被拒绝时不应产生快照文件")
	}
}

func TestSnapshotFailureAbortsBeforeAnyWrite(t *testing.T) {
	b := newFake(false)
	b.snapshotErr["b"] = true
	store := &Store{Dir: t.TempDir()}
	_, err := Apply(mustProfile(t, twoUserTweaks), b, store, time.Now())
	if err == nil {
		t.Fatal("快照失败应报错")
	}
	if len(b.applied) != 0 {
		t.Fatal("无快照不写：快照失败时零写入")
	}
}

func TestApplyFailureRollsBackCompleted(t *testing.T) {
	b := newFake(false)
	b.state["a"] = "dword:9"
	b.applyErr["b"] = true
	store := &Store{Dir: t.TempDir()}
	_, err := Apply(mustProfile(t, twoUserTweaks), b, store, time.Now())
	if err == nil {
		t.Fatal("apply 失败应报错")
	}
	if b.state["a"] != "dword:9" {
		t.Fatalf("已完成项应被回滚，a=%s", b.state["a"])
	}
}

func TestSnapshotJSONRoundTrip(t *testing.T) {
	store := &Store{Dir: t.TempDir()}
	sf := &SnapshotFile{ID: "20260101-000000-x", ProfileName: "x",
		Entries: []Entry{{Tweak: plan.Tweak{ID: "a", Kind: plan.KindRegistry},
			Prior: Prior{Existed: true, Value: "dword:3"}, Applied: true}}}
	if err := store.Save(sf); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("last")
	if err != nil {
		t.Fatal(err)
	}
	if got.Entries[0].Prior.Value != "dword:3" || !got.Entries[0].Applied {
		t.Fatalf("快照往返不对: %+v", got)
	}
}

func TestDoctor(t *testing.T) {
	b := newFake(false)
	b.state["a"] = "dword:1" // 已匹配
	items := Doctor(mustProfile(t, twoUserTweaks), b)
	if items[0].Status != "match" || items[1].Status != "drift" {
		t.Fatalf("doctor 判定不对: %+v", items)
	}
}
