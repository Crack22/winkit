//go:build windows

// Package tweaks 是系统调用层（Windows 实现）：
// 注册表走 golang.org/x/sys/windows/registry；
// 服务/winget/Appx/电源/计划任务走系统自带命令行工具，不引入 COM 绑定。
package tweaks

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Crack22/winkit/internal/engine"
	"github.com/Crack22/winkit/internal/plan"
)

type backend struct{}

// New 返回 Windows 后端。
func New() engine.Backend { return backend{} }

// IsAdmin 判断当前进程是否已提权。
func (backend) IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

// ---------- 注册表 ----------

func hiveKey(hive string) (registry.Key, error) {
	switch hive {
	case "HKCU":
		return registry.CURRENT_USER, nil
	case "HKLM":
		return registry.LOCAL_MACHINE, nil
	default:
		return 0, fmt.Errorf("未知 hive %q", hive)
	}
}

// regRead 读取注册表值，返回规范形式 "dword:N" / "string:S"。
// 值或键不存在时 existed=false，不算错误。
func regRead(hive, path, name string) (val string, existed bool, err error) {
	root, err := hiveKey(hive)
	if err != nil {
		return "", false, err
	}
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	if n, _, err := k.GetIntegerValue(name); err == nil {
		return fmt.Sprintf("dword:%d", n), true, nil
	} else if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if s, _, err := k.GetStringValue(name); err == nil {
		return "string:" + s, true, nil
	} else if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	} else {
		return "", false, fmt.Errorf("不支持的注册表值类型（%s\\%s %s），只支持 dword/string", hive, path, name)
	}
}

func regWrite(hive, path, name, canonical string) error {
	root, err := hiveKey(hive)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if strings.HasPrefix(canonical, "dword:") {
		n, err := strconv.ParseUint(strings.TrimPrefix(canonical, "dword:"), 10, 32)
		if err != nil {
			return err
		}
		return k.SetDWordValue(name, uint32(n))
	}
	if strings.HasPrefix(canonical, "string:") {
		return k.SetStringValue(name, strings.TrimPrefix(canonical, "string:"))
	}
	return fmt.Errorf("无法识别的值编码 %q", canonical)
}

func regDelete(hive, path, name string) error {
	root, err := hiveKey(hive)
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(root, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	err = k.DeleteValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// telemetry 固定落在 HKLM 遥测策略键。
const (
	telemetryPath = `SOFTWARE\Policies\Microsoft\Windows\DataCollection`
	telemetryName = "AllowTelemetry"
)

// ---------- 各 kind 的 Current / Snapshot / Apply / Revert ----------

func (b backend) Current(t plan.Tweak) (string, error) {
	switch t.Kind {
	case plan.KindRegistry:
		v, existed, err := regRead(t.Hive, t.Path, t.Name)
		if err != nil {
			return "", err
		}
		if !existed {
			return "(不存在)", nil
		}
		return v, nil
	case plan.KindTelemetry:
		v, existed, err := regRead("HKLM", telemetryPath, telemetryName)
		if err != nil {
			return "", err
		}
		if !existed {
			return "(不存在)", nil
		}
		return v, nil
	case plan.KindService:
		return serviceStartType(t.Service)
	case plan.KindWinget:
		installed, err := wingetInstalled(t.Package)
		if err != nil {
			return "", err
		}
		if installed {
			return "installed", nil
		}
		return "not installed", nil
	case plan.KindAppx:
		full, err := appxFullName(t.Appx)
		if err != nil {
			return "", err
		}
		if full == "" {
			return "not installed", nil
		}
		return "installed", nil
	case plan.KindPower:
		return powerCurrent(t)
	case plan.KindSchTask:
		return schtaskState(t.Task)
	default:
		return "", fmt.Errorf("未知 kind %q", t.Kind)
	}
}

func (b backend) Snapshot(t plan.Tweak) (engine.Prior, error) {
	switch t.Kind {
	case plan.KindRegistry:
		v, existed, err := regRead(t.Hive, t.Path, t.Name)
		return engine.Prior{Existed: existed, Value: v}, err
	case plan.KindTelemetry:
		v, existed, err := regRead("HKLM", telemetryPath, telemetryName)
		return engine.Prior{Existed: existed, Value: v}, err
	case plan.KindService:
		st, err := serviceStartType(t.Service)
		return engine.Prior{Existed: true, Value: st}, err
	case plan.KindWinget:
		installed, err := wingetInstalled(t.Package)
		return engine.Prior{Existed: installed}, err
	case plan.KindAppx:
		full, err := appxFullName(t.Appx)
		return engine.Prior{Existed: full != "", Value: full}, err
	case plan.KindPower:
		guid, err := powerSchemeGUID()
		if err != nil {
			return engine.Prior{}, err
		}
		hib, err := hibernateState()
		if err != nil {
			return engine.Prior{}, err
		}
		return engine.Prior{Existed: true, Value: guid + "|" + hib}, nil
	case plan.KindSchTask:
		st, err := schtaskState(t.Task)
		return engine.Prior{Existed: true, Value: st}, err
	default:
		return engine.Prior{}, fmt.Errorf("未知 kind %q", t.Kind)
	}
}

func (b backend) Apply(t plan.Tweak) error {
	switch t.Kind {
	case plan.KindRegistry:
		if t.Action == "delete" {
			return regDelete(t.Hive, t.Path, t.Name)
		}
		return regWrite(t.Hive, t.Path, t.Name, t.ValueType+":"+t.Value)
	case plan.KindTelemetry:
		return regWrite("HKLM", telemetryPath, telemetryName, fmt.Sprintf("dword:%d", *t.Level))
	case plan.KindService:
		return serviceSetStartType(t.Service, t.StartType)
	case plan.KindWinget:
		installed, err := wingetInstalled(t.Package)
		if err != nil {
			return err
		}
		if installed {
			return nil // 已装，幂等
		}
		out, err := run("winget", "install", "--id", t.Package, "--exact", "--silent",
			"--accept-package-agreements", "--accept-source-agreements")
		if err != nil {
			return fmt.Errorf("winget 安装 %s 失败: %v\n%s", t.Package, err, out)
		}
		return nil
	case plan.KindAppx:
		_, err := run("powershell", "-NoProfile", "-Command",
			fmt.Sprintf("Get-AppxPackage -Name '%s' | Remove-AppxPackage", t.Appx))
		return err
	case plan.KindPower:
		if t.Scheme != "" {
			if out, err := run("powercfg", "/setactive", schemeGUIDs[t.Scheme]); err != nil {
				return fmt.Errorf("设置电源方案失败: %v\n%s", err, out)
			}
		}
		if t.Hibernate != "" {
			if out, err := run("powercfg", "/hibernate", t.Hibernate); err != nil {
				return fmt.Errorf("设置休眠失败: %v\n%s", err, out)
			}
		}
		return nil
	case plan.KindSchTask:
		flag := "/DISABLE"
		if t.Action == "enable" {
			flag = "/ENABLE"
		}
		out, err := run("schtasks", "/Change", "/TN", t.Task, flag)
		if err != nil {
			return fmt.Errorf("修改计划任务 %s 失败: %v\n%s", t.Task, err, out)
		}
		return nil
	default:
		return fmt.Errorf("未知 kind %q", t.Kind)
	}
}

func (b backend) Revert(t plan.Tweak, prior engine.Prior) error {
	switch t.Kind {
	case plan.KindRegistry:
		if !prior.Existed {
			return regDelete(t.Hive, t.Path, t.Name)
		}
		return regWrite(t.Hive, t.Path, t.Name, prior.Value)
	case plan.KindTelemetry:
		if !prior.Existed {
			return regDelete("HKLM", telemetryPath, telemetryName)
		}
		return regWrite("HKLM", telemetryPath, telemetryName, prior.Value)
	case plan.KindService:
		return serviceSetStartType(t.Service, prior.Value)
	case plan.KindWinget:
		if prior.Existed {
			return nil // 装之前就有，不动
		}
		out, err := run("winget", "uninstall", "--id", t.Package, "--exact", "--silent",
			"--accept-source-agreements")
		if err != nil {
			return fmt.Errorf("winget 卸载 %s 失败: %v\n%s", t.Package, err, out)
		}
		return nil
	case plan.KindAppx:
		if !prior.Existed {
			return nil
		}
		// 尝试从 WindowsApps 重新注册；包文件已被清理时如实报错，需去商店重装。
		manifest := fmt.Sprintf(`$env:ProgramFiles\WindowsApps\%s\AppxManifest.xml`, prior.Value)
		out, err := run("powershell", "-NoProfile", "-Command",
			fmt.Sprintf("Add-AppxPackage -DisableDevelopmentMode -Register \"%s\"", manifest))
		if err != nil {
			return fmt.Errorf("重新注册 Appx %s 失败（可能需从 Microsoft Store 重装）: %v\n%s", prior.Value, err, out)
		}
		return nil
	case plan.KindPower:
		parts := strings.SplitN(prior.Value, "|", 2)
		if len(parts) != 2 {
			return fmt.Errorf("电源快照损坏: %q", prior.Value)
		}
		if out, err := run("powercfg", "/setactive", parts[0]); err != nil {
			return fmt.Errorf("还原电源方案失败: %v\n%s", err, out)
		}
		if out, err := run("powercfg", "/hibernate", parts[1]); err != nil {
			return fmt.Errorf("还原休眠状态失败: %v\n%s", err, out)
		}
		return nil
	case plan.KindSchTask:
		flag := "/ENABLE"
		if prior.Value == "disabled" {
			flag = "/DISABLE"
		}
		out, err := run("schtasks", "/Change", "/TN", t.Task, flag)
		if err != nil {
			return fmt.Errorf("还原计划任务 %s 失败: %v\n%s", t.Task, err, out)
		}
		return nil
	default:
		return fmt.Errorf("未知 kind %q", t.Kind)
	}
}

// ---------- 服务 ----------

func serviceStartType(name string) (string, error) {
	out, err := run("sc.exe", "qc", name)
	if err != nil {
		return "", fmt.Errorf("查询服务 %s 失败（服务可能不存在）: %v\n%s", name, err, out)
	}
	switch {
	case strings.Contains(out, "AUTO_START"):
		return "auto", nil
	case strings.Contains(out, "DEMAND_START"):
		return "manual", nil
	case strings.Contains(out, "DISABLED"):
		return "disabled", nil
	default:
		return "", fmt.Errorf("无法解析服务 %s 的启动类型:\n%s", name, out)
	}
}

func serviceSetStartType(name, startType string) error {
	scVal := map[string]string{"auto": "auto", "manual": "demand", "disabled": "disabled"}[startType]
	if scVal == "" {
		return fmt.Errorf("未知启动类型 %q", startType)
	}
	// sc.exe 的 start= 后面必须有空格，这是它的历史语法。
	out, err := run("sc.exe", "config", name, "start=", scVal)
	if err != nil {
		return fmt.Errorf("设置服务 %s 启动类型失败: %v\n%s", name, err, out)
	}
	return nil
}

// ---------- winget ----------

func wingetInstalled(id string) (bool, error) {
	if _, err := exec.LookPath("winget"); err != nil {
		return false, fmt.Errorf("未找到 winget，请先从 Microsoft Store 安装「应用安装程序」")
	}
	out, err := run("winget", "list", "--id", id, "--exact", "--accept-source-agreements")
	if err != nil {
		// winget 找不到包时退出码非 0，这属于「未安装」而不是错误。
		if strings.Contains(out, "No installed package") || strings.Contains(out, "找不到") {
			return false, nil
		}
		return false, nil
	}
	return strings.Contains(out, id), nil
}

// ---------- Appx ----------

func appxFullName(name string) (string, error) {
	out, err := run("powershell", "-NoProfile", "-Command",
		fmt.Sprintf("Get-AppxPackage -Name '%s' | Select-Object -First 1 -ExpandProperty PackageFullName", name))
	if err != nil {
		return "", fmt.Errorf("查询 Appx %s 失败: %v\n%s", name, err, out)
	}
	return strings.TrimSpace(out), nil
}

// ---------- 电源 ----------

var schemeGUIDs = map[string]string{
	"balanced":         "381b4222-f694-41f0-9685-ff5bb260df2e",
	"high-performance": "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c",
	"power-saver":      "a1841308-3541-4fab-bc81-f71556f20b4a",
}

var guidRe = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func powerSchemeGUID() (string, error) {
	out, err := run("powercfg", "/getactivescheme")
	if err != nil {
		return "", fmt.Errorf("查询电源方案失败: %v\n%s", err, out)
	}
	guid := guidRe.FindString(out)
	if guid == "" {
		return "", fmt.Errorf("无法解析电源方案:\n%s", out)
	}
	return strings.ToLower(guid), nil
}

func hibernateState() (string, error) {
	v, existed, err := regRead("HKLM", `SYSTEM\CurrentControlSet\Control\Power`, "HibernateEnabled")
	if err != nil {
		return "", err
	}
	if existed && v == "dword:1" {
		return "on", nil
	}
	return "off", nil
}

func powerCurrent(t plan.Tweak) (string, error) {
	parts := []string{}
	if t.Scheme != "" {
		guid, err := powerSchemeGUID()
		if err != nil {
			return "", err
		}
		name := guid
		for n, g := range schemeGUIDs {
			if g == guid {
				name = n
			}
		}
		parts = append(parts, "scheme="+name)
	}
	if t.Hibernate != "" {
		hib, err := hibernateState()
		if err != nil {
			return "", err
		}
		parts = append(parts, "hibernate="+hib)
	}
	return strings.Join(parts, ","), nil
}

// ---------- 计划任务 ----------

func schtaskState(task string) (string, error) {
	out, err := run("schtasks", "/Query", "/TN", task, "/FO", "LIST", "/V")
	if err != nil {
		return "", fmt.Errorf("查询计划任务 %s 失败（任务可能不存在）: %v\n%s", task, err, out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Disabled") || strings.Contains(line, "已禁用") {
			return "disabled", nil
		}
	}
	return "enabled", nil
}
