package third

import (
	"testing"
)

// checkLogPath 只接受形如 aim-sdk-core.yyyy-mm-dd 的日志文件名。
func TestLogMatch(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"aim-sdk-core.2026-12-11", true},
		{"aim-sdk-core.2023-09-18", true},
		{"aim-sdk-core.2023-13-40", false},
		{"aim-sdk-core", false},
		{"OpenIM.log.all.2023-09-18", false},
		{"OpenIM.CronTask.log.all.2023-09-18", false},
		{"log20230918.log", false},
		{"aim-sdk-core.2023-09-18.txt", false},
	}
	for _, c := range cases {
		if got := checkLogPath(c.name); got != c.want {
			t.Errorf("checkLogPath(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
