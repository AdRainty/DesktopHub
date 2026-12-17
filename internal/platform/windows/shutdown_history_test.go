package platform

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestShutdownSummary(t *testing.T) {
	const data = `<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event">
<System><Provider Name="User32"/><EventID>1074</EventID>
<TimeCreated SystemTime="2026-12-17T01:37:07.1234567Z"/><Computer>PRIVATE-HOST</Computer></System>
<EventData>
<Data Name="param1">C:\Users\PRIVATE-USER\client.exe.cache\HDPInput.exe (PRIVATE-HOST)</Data>
<Data Name="param2">PRIVATE-HOST</Data><Data Name="param3">PRIVATE-DETAIL</Data>
<Data Name="param4">0x0</Data><Data Name="param5">关闭电源</Data>
<Data Name="param6">PRIVATE-COMMENT</Data><Data Name="param7">PRIVATE-USER</Data>
</EventData></Event>`
	stamp := time.Date(2026, 12, 17, 1, 37, 7, 0, time.UTC).Local().Format("2006-01-02 15:04:05")
	row, ok := parseShutdown(data)
	if !ok || row != (ShutdownEntry{stamp, "HDPInput.exe", "关机", "0x0"}) {
		t.Fatalf("unexpected summary %+v", row)
	}
	source := `C:\Users\PRIVATE-USER\client.exe.cache\HDPInput.exe (PRIVATE-HOST)`
	for _, tc := range []struct{ file, process, action, kind string }{
		{`"C:\Program Files (x86)\Tools\工具 ABC.EXE" (PRIVATE-HOST)`, "工具 ABC.EXE", "restart", "重启"},
		{"HDPInput.exe", "HDPInput.exe", "power off", "关机"},
		{"shutdown.exe (PRIVATE-HOST)", "shutdown.exe", "注销", "注销"},
		{"PRIVATE-FOLDER", "未知进程", "PRIVATE-TEXT", "系统请求"},
		{`C:\secret.exe -arg PRIVATE-HOST`, "未知进程", "重启", "重启"},
	} {
		raw := strings.NewReplacer(source, tc.file, "关闭电源", tc.action, "0x0", "PRIVATE-REASON").Replace(data)
		row, ok := parseShutdown(raw)
		if !ok || row != (ShutdownEntry{stamp, tc.process, tc.kind, "—"}) {
			t.Errorf("summary mismatch %+v", row)
		}
	}
	for _, raw := range []string{
		"<Event>", strings.Replace(data, "User32", "Other", 1), strings.Replace(data, "1074", "1075", 1),
		strings.Replace(data, "2026-12-17", "invalid", 1),
	} {
		if _, ok := parseShutdown(raw); ok {
			t.Error("invalid event accepted")
		}
	}
}

func TestNativeShutdownHistory(t *testing.T) {
	if os.Getenv("HUB_CHECK_POWER") != "1" {
		t.Skip("requires local System event log access")
	}
	rows, err := RecentShutdownRequests()
	if err != nil || len(rows) > 5 {
		t.Fatal(len(rows), err)
	}
	var named, classified int
	for _, row := range rows {
		if _, err := time.Parse("2006-01-02 15:04:05", row.Stamp); err != nil {
			t.Fatal(err)
		}
		if row.Process != "未知进程" {
			named++
		}
		if row.Kind != "系统请求" {
			classified++
		}
	}
	t.Logf("%d event(s), %d with process name, %d classified", len(rows), named, classified)
}
