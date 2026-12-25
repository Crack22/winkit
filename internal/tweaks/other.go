//go:build !windows

// Package tweaks 是系统调用层。非 Windows 上只提供占位实现：
// dry-run / list 可用（当前值读不到，计划表显示 ?），apply/revert 明确拒绝。
package tweaks

import (
	"errors"
	"runtime"

	"github.com/Crack22/winkit/internal/engine"
	"github.com/Crack22/winkit/internal/plan"
)

var errUnsupported = errors.New("WinKit 的 apply/revert 只能在 Windows 上运行（当前系统 " + runtime.GOOS + "），--dry-run 与 list 不受影响")

type backend struct{}

// New 返回当前平台的后端。
func New() engine.Backend { return backend{} }

func (backend) IsAdmin() bool { return false }
func (backend) Current(plan.Tweak) (string, error) {
	return "", errUnsupported
}
func (backend) Snapshot(plan.Tweak) (engine.Prior, error) {
	return engine.Prior{}, errUnsupported
}
func (backend) Apply(plan.Tweak) error { return errUnsupported }
func (backend) Revert(plan.Tweak, engine.Prior) error {
	return errUnsupported
}
