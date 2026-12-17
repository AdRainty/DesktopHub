package platform

import (
	"desktophub/internal/search"
	"errors"
	"fmt"
	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func Validate(v search.Item) error {
	if strings.TrimSpace(v.Name) == "" || len(v.Name) > 512 || len(v.Args) > 8192 || len(v.Target) > 32000 || strings.ContainsAny(v.Target+v.Name+v.Dir+v.Args+v.Alias+v.Icon+v.Keywords, "\x00\r\n") {
		return errors.New("名称、路径或参数无效")
	}
	if v.Kind == "网址" {
		u, e := url.Parse(v.Target)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(v.Target, "\"\\ ") {
			return errors.New("请输入不含凭据的 HTTP 或 HTTPS 地址")
		}
	} else if v.Source == "应用列表" && strings.HasPrefix(v.Target, "shell:AppsFolder\\") && appID.MatchString(strings.TrimPrefix(v.Target, "shell:AppsFolder\\")) {
		return nil
	} else {
		if !Local(v.Target) {
			return errors.New("请选择本机绝对路径")
		}
		f, e := os.Stat(v.Target)
		if e != nil {
			return fmt.Errorf("目标不可用 %w", e)
		}
		if v.Dir != "" {
			if !Local(v.Dir) {
				return errors.New("工作目录无效")
			}
			d, e := os.Stat(v.Dir)
			if e != nil || !d.IsDir() {
				return errors.New("工作目录不可用")
			}
		}
		if v.Kind == "文件夹" && !f.IsDir() || v.Kind == "文件" && f.IsDir() {
			return errors.New("目标类型与文件系统不匹配")
		}
		if v.Kind == "应用" && (f.IsDir() || !strings.EqualFold(filepath.Ext(v.Target), ".exe") && !strings.EqualFold(filepath.Ext(v.Target), ".lnk")) {
			return errors.New("应用仅支持 exe 和 lnk")
		}
	}
	if (v.Args != "" || v.Dir != "") && (v.Kind != "应用" || !strings.EqualFold(filepath.Ext(v.Target), ".exe")) {
		return errors.New("仅 EXE 可以设置参数和工作目录")
	}
	return nil
}
func Launch(v search.Item) error {
	if e := Validate(v); e != nil {
		return e
	}
	ext := strings.ToLower(filepath.Ext(v.Target))
	if v.Kind != "网址" && (v.Args != "" || v.IsFile() && ext != ".txt" && ext != ".pdf" && v.Kind != "文件夹" || v.Source == "注册表" || v.Source == "App Paths" || v.Source == "自定义" && v.Kind == "应用") {
		if !Confirm("确认打开以下本机目标？\n" + v.Target + "\n" + v.Args) {
			return errors.New("已取消")
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if initSTA() == nil {
		defer ole.CoUninitialize()
	}
	return shellLaunch("open", v.Target, v.Args, v.Dir)
}

func shellLaunch(verb, target, parameters, working string) error {
	var args, dir *uint16
	if parameters != "" {
		args = str(parameters)
	}
	if working != "" {
		dir = str(working)
	}
	return windows.ShellExecute(0, str(verb), str(target), args, dir, 1)
}
