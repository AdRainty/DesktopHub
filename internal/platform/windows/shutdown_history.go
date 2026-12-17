package platform

import (
	"encoding/xml"
	"errors"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	eventLogDLL = windows.NewLazySystemDLL("wevtapi.dll")
	evtQuery    = eventLogDLL.NewProc("EvtQuery")
	evtNext     = eventLogDLL.NewProc("EvtNext")
	evtClose    = eventLogDLL.NewProc("EvtClose")
	evtRender   = eventLogDLL.NewProc("EvtRender")
	reasonCode  = regexp.MustCompile(`(?i)^0x[0-9a-f]{1,8}$`)
	shutdownExe = regexp.MustCompile(`(?i)(?:^|[\\/])([^\\/:*?"<>|\p{Cc}]{1,170}\.exe)"?(?:\s+\([^()]*\))?$`)
)

// Only these four fields leave the event-log reader. No command lines,
// hostnames, account names, comments or unfiltered XML cross the bridge.
type ShutdownEntry struct {
	Stamp, Process, Kind, Code string
}

// RecentShutdownRequests is called only by an explicit request from the
// local panel. Windows requires EvtQuery and EvtNext on the same thread.
func RecentShutdownRequests() ([]ShutdownEntry, error) {
	const channelPath, reverse = 1, 0x200
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	events := []ShutdownEntry{}
	query, _, err := evtQuery.Call(0, uintptr(unsafe.Pointer(str("System"))), uintptr(unsafe.Pointer(str("*[System[EventID=1074]]"))), channelPath|reverse)
	if query == 0 {
		return nil, powerError("读取系统关机日志", err)
	}
	defer evtClose.Call(query)
	for i := 0; i < 20 && len(events) < 5; i++ {
		var event uintptr
		var n uint32
		ok, _, err := evtNext.Call(query, 1, uintptr(unsafe.Pointer(&event)), 500, 0, uintptr(unsafe.Pointer(&n)))
		if ok == 0 {
			if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
				break
			}
			return nil, powerError("EvtNext", err)
		}
		if event == 0 || n != 1 {
			if event != 0 {
				evtClose.Call(event)
			}
			return nil, errors.New("系统日志返回了无效事件")
		}
		raw, err := renderEvent(event)
		evtClose.Call(event)
		if err != nil {
			return nil, err
		}
		if row, valid := parseShutdown(raw); valid {
			events = append(events, row)
		}
	}
	return events, nil
}

func renderEvent(event uintptr) (string, error) {
	const eventXML = 1
	buf := make([]uint16, 4096)
	for {
		var used, props uint32
		size := uintptr(len(buf) * 2)
		ok, _, err := evtRender.Call(0, event, eventXML, size, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props)))
		if ok != 0 {
			return windows.UTF16ToString(buf), nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || uintptr(used) <= size || used > 256*1024 {
			return "", powerError("EvtRender", err)
		}
		buf = make([]uint16, (used+1)/2)
	}
}

func parseShutdown(raw string) (ShutdownEntry, bool) {
	var item struct {
		System struct {
			Provider struct {
				Name string `xml:"Name,attr"`
			}
			EventID     int
			TimeCreated struct {
				Time string `xml:"SystemTime,attr"`
			}
		}
		EventData struct {
			Data []struct {
				Name  string `xml:"Name,attr"`
				Value string `xml:",chardata"`
			} `xml:"Data"`
		}
	}
	if xml.Unmarshal([]byte(raw), &item) != nil || item.System.EventID != 1074 || !strings.EqualFold(item.System.Provider.Name, "User32") {
		return ShutdownEntry{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, item.System.TimeCreated.Time)
	if err != nil {
		return ShutdownEntry{}, false
	}
	row := ShutdownEntry{Stamp: t.Local().Format("2006-01-02 15:04:05"), Process: "未知进程", Kind: "系统请求", Code: "—"}
	for _, p := range item.EventData.Data {
		s := strings.TrimSpace(p.Value)
		switch p.Name {
		case "param1":
			// The value usually ends in " (COMPUTER)". Retain only the
			// executable basename even when the path contains spaces.
			if m := shutdownExe.FindStringSubmatch(strings.TrimPrefix(s, `"`)); m != nil {
				row.Process = m[1]
			}
		case "param4":
			if reasonCode.MatchString(s) {
				row.Code = s
			}
		case "param5":
			switch strings.ToLower(s) {
			case "restart", "reboot", "重新启动", "重启":
				row.Kind = "重启"
			case "shutdown", "shut down", "power off", "poweroff", "关机", "关闭电源":
				row.Kind = "关机"
			case "log off", "logoff", "注销":
				row.Kind = "注销"
			}
		}
	}
	return row, true
}
