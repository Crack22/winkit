package report

import (
	"strings"
	"testing"

	"github.com/Crack22/winkit/internal/plan"
)

func TestRenderPlanBilingual(t *testing.T) {
	p, err := plan.Parse([]byte(`
name: x
description: {zh: 测试, en: Test}
tweaks:
  - id: a
    kind: registry
    risk: low
    description: {zh: 显示扩展名, en: Show extensions}
    hive: HKLM
    path: P
    name: N
    value_type: dword
    value: "1"
`))
	if err != nil {
		t.Fatal(err)
	}
	pl := plan.BuildPlan(p, map[string]string{"a": "0"}, false)
	zh := RenderPlan(pl, "zh")
	if !strings.Contains(zh, "显示扩展名") || !strings.Contains(zh, "需管理员") || !strings.Contains(zh, "整批拒绝") {
		t.Fatalf("中文计划渲染缺内容:\n%s", zh)
	}
	en := RenderPlan(pl, "en")
	if !strings.Contains(en, "Show extensions") || !strings.Contains(en, "admin") {
		t.Fatalf("英文计划渲染缺内容:\n%s", en)
	}
	if Lang("en-US") != "en" || Lang("zh-CN") != "zh" || Lang("") != "zh" {
		t.Fatal("语言归一化不对")
	}
}
