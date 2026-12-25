package plan

import (
	"os"
	"strings"
	"testing"
)

func TestParseSample(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sample.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "sample" || len(p.Tweaks) != 2 {
		t.Fatalf("解析结果不对: %+v", p)
	}
	// telemetry 必然需管理员，归一化必须补上（profile 里没写 requires_admin）
	if !p.Tweaks[1].RequiresAdmin {
		t.Fatal("telemetry 应被归一化为需管理员")
	}
	if p.Tweaks[0].RequiresAdmin {
		t.Fatal("HKCU 注册表不应需管理员")
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]string{
		"重复 id": `
name: x
tweaks:
  - {id: a, kind: registry, hive: HKCU, path: P, name: N, value_type: dword, value: "1"}
  - {id: a, kind: registry, hive: HKCU, path: P, name: N, value_type: dword, value: "1"}
`,
		"未知 kind": `
name: x
tweaks:
  - {id: a, kind: magic}
`,
		"dword 非数字": `
name: x
tweaks:
  - {id: a, kind: registry, hive: HKCU, path: P, name: N, value_type: dword, value: "abc"}
`,
		"telemetry 越界": `
name: x
tweaks:
  - {id: a, kind: telemetry, level: 9}
`,
		"未知字段": `
name: x
tweaks:
  - {id: a, kind: telemetry, level: 1, bogus: true}
`,
		"空 tweaks": `
name: x
tweaks: []
`,
	}
	for name, y := range cases {
		if _, err := Parse([]byte(y)); err == nil {
			t.Errorf("%s: 应报错却通过", name)
		}
	}
}

func TestNormalizeCannotDowngradeAdmin(t *testing.T) {
	// profile 谎称 HKLM 不需管理员，归一化必须纠正
	p, err := Parse([]byte(`
name: x
tweaks:
  - {id: a, kind: registry, hive: HKLM, path: P, name: N, value_type: dword, value: "1", requires_admin: false}
  - {id: b, kind: service, service: DiagTrack, start_type: disabled, requires_admin: false}
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tw := range p.Tweaks {
		if !tw.RequiresAdmin {
			t.Errorf("%s 应需管理员", tw.ID)
		}
	}
}

func TestBuildPlanPermission(t *testing.T) {
	p, err := Parse([]byte(`
name: x
tweaks:
  - {id: user1, kind: registry, hive: HKCU, path: P, name: N, value_type: dword, value: "1"}
  - {id: admin1, kind: registry, hive: HKLM, path: P, name: N, value_type: dword, value: "1"}
`))
	if err != nil {
		t.Fatal(err)
	}
	pl := BuildPlan(p, map[string]string{"user1": "0"}, false)
	if pl.BlockedCount() != 1 {
		t.Fatalf("未提权应拦 1 项，得到 %d", pl.BlockedCount())
	}
	if pl.Items[0].Blocked || !pl.Items[1].Blocked {
		t.Fatal("拦截对象不对")
	}
	if pl.Items[1].Current != "?" {
		t.Fatal("读不到当前值应显示 ?")
	}
	pl2 := BuildPlan(p, nil, true)
	if pl2.BlockedCount() != 0 {
		t.Fatal("已提权不应拦截")
	}
	if !strings.Contains(pl.Items[0].Target, "HKCU") {
		t.Fatal("目标描述应含 hive")
	}
}
