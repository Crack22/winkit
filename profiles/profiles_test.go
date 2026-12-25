package profiles

import "testing"

// 内置 profile 必须全部能解析校验，且覆盖全部 tweak 类型。
func TestBuiltinProfiles(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("应有 4 个内置 profile，得到 %d", len(all))
	}
	kinds := map[string]bool{}
	for _, p := range all {
		for _, tw := range p.Tweaks {
			kinds[string(tw.Kind)] = true
			if tw.Description.Zh == "" || tw.Description.En == "" {
				t.Errorf("%s/%s 缺双语描述", p.Name, tw.ID)
			}
		}
	}
	for _, k := range []string{"registry", "service", "winget", "appx", "power", "schtask", "telemetry"} {
		if !kinds[k] {
			t.Errorf("内置 profile 未覆盖 tweak 类型 %s", k)
		}
	}
}
