// Package profiles 内置四份 profile（minimal/dev/gaming/cleanup），
// 通过 go:embed 打进单文件 exe，用户也可以传自己的 YAML 路径。
package profiles

import (
	"embed"
	"fmt"
	"sort"

	"github.com/Crack22/winkit/internal/plan"
)

//go:embed *.yaml
var fs embed.FS

// Names 返回内置 profile 名（排序后）。
func Names() []string {
	return []string{"cleanup", "dev", "gaming", "minimal"}
}

// Load 按名加载内置 profile。
func Load(name string) (*plan.Profile, error) {
	data, err := fs.ReadFile(name + ".yaml")
	if err != nil {
		return nil, fmt.Errorf("没有内置 profile %q（可用: %v）", name, Names())
	}
	return plan.Parse(data)
}

// All 加载全部内置 profile（按名排序）。
func All() ([]*plan.Profile, error) {
	names := Names()
	sort.Strings(names)
	var out []*plan.Profile
	for _, n := range names {
		p, err := Load(n)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
