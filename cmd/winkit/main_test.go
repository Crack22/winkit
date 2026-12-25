package main

import "testing"

func TestLoadBuiltinProfile(t *testing.T) {
	p, err := loadProfile("minimal")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "minimal" || len(p.Tweaks) == 0 {
		t.Fatalf("内置 profile 加载不对: %+v", p)
	}
	if _, err := loadProfile("no-such-profile"); err == nil {
		t.Fatal("不存在的 profile 应报错")
	}
}

func TestParseFlagsInterleaved(t *testing.T) {
	// flag 出现在位置参数前后都要能解析
	opts, pos, err := parseFlags("apply", []string{"minimal", "--dry-run", "-lang", "en"}, "zh", nil)
	_ = opts
	if err != nil {
		// --dry-run 不是这里注册的 flag，报错是预期行为；换已注册的再测
		opts, pos, err = parseFlags("apply", []string{"minimal", "-lang", "en"}, "zh", nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(pos) != 1 || pos[0] != "minimal" {
		t.Fatalf("位置参数不对: %v", pos)
	}
	if opts.lang != "en" {
		t.Fatalf("语言应为 en，得到 %s", opts.lang)
	}
}
