package repository_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"tg-downloader/src/features/system/data/repository"
)

var (
	uptimePattern = regexp.MustCompile(`^(\d+d \d+h \d+m|\d+h \d+m|\d+m)$`)
	bytesPattern  = regexp.MustCompile(`^(\d+ B|\d+\.\d [KMGTPE]B)$`)
)

func hasErrorWithPrefix(errs []string, prefix string) bool {
	for _, e := range errs {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

func TestGetSystemInfo_ReturnsConsistentSnapshot(t *testing.T) {
	repo := repository.NewSystemRepository()

	before := time.Now()
	info, err := repo.GetSystemInfo()
	after := time.Now()

	if err != nil {
		t.Fatalf("GetSystemInfo returned error: %v", err)
	}
	if info == nil {
		t.Fatal("GetSystemInfo returned nil info")
	}

	t.Run("timestamp is within the call window", func(t *testing.T) {
		if info.Timestamp.Before(before) || info.Timestamp.After(after) {
			t.Fatalf("timestamp %v outside [%v, %v]", info.Timestamp, before, after)
		}
	})

	t.Run("sections are present unless an error entry explains the absence", func(t *testing.T) {
		sections := []struct {
			name    string
			prefix  string
			present bool
		}{
			{"host", "Host info:", info.Host != nil},
			{"cpu", "CPU info:", info.CPU != nil},
			{"memory", "Memory info:", info.Memory != nil},
		}
		for _, s := range sections {
			hasErr := hasErrorWithPrefix(info.Errors, s.prefix)
			if !s.present && !hasErr {
				t.Errorf("%s section is nil and no %q error entry exists", s.name, s.prefix)
			}
			if s.present && hasErr {
				t.Errorf("%s section is set although a %q error entry exists", s.name, s.prefix)
			}
		}
	})

	t.Run("host uptime is formatted", func(t *testing.T) {
		if info.Host == nil {
			t.Skip("host section unavailable on this machine")
		}
		if info.Host.UptimeFormatted == nil {
			if info.Host.Uptime != nil {
				t.Fatal("uptime seconds set but formatted uptime missing")
			}
			return
		}
		if !uptimePattern.MatchString(*info.Host.UptimeFormatted) {
			t.Fatalf("uptime %q does not match %s", *info.Host.UptimeFormatted, uptimePattern)
		}
		if info.Host.Uptime == nil || *info.Host.Uptime == 0 {
			t.Fatal("formatted uptime set without positive uptime seconds")
		}
	})

	t.Run("cpu reports at least one logical core", func(t *testing.T) {
		if info.CPU == nil {
			t.Skip("cpu section unavailable on this machine")
		}
		if info.CPU.LogicalCores == nil || *info.CPU.LogicalCores < 1 {
			t.Fatalf("logical cores = %v, want >= 1", info.CPU.LogicalCores)
		}
		if info.CPU.UsagePercent != nil && (*info.CPU.UsagePercent < 0 || *info.CPU.UsagePercent > 100.0001) {
			t.Fatalf("cpu usage %v outside [0, 100]", *info.CPU.UsagePercent)
		}
	})

	t.Run("memory totals are positive and formatted", func(t *testing.T) {
		if info.Memory == nil {
			t.Skip("memory section unavailable on this machine")
		}
		if info.Memory.Total == nil || *info.Memory.Total == 0 {
			t.Fatalf("memory total = %v, want > 0", info.Memory.Total)
		}
		formatted := map[string]*string{
			"total":      info.Memory.TotalFormatted,
			"available":  info.Memory.AvailableFormatted,
			"used":       info.Memory.UsedFormatted,
			"swap total": info.Memory.SwapTotalFormatted,
			"swap used":  info.Memory.SwapUsedFormatted,
		}
		if info.Memory.TotalFormatted == nil {
			t.Fatal("total formatted string missing although total is set")
		}
		for name, value := range formatted {
			if value == nil {
				continue
			}
			if !bytesPattern.MatchString(*value) {
				t.Errorf("%s %q does not match %s", name, *value, bytesPattern)
			}
		}
		if info.Memory.Used != nil && *info.Memory.Used > *info.Memory.Total {
			t.Errorf("used %d exceeds total %d", *info.Memory.Used, *info.Memory.Total)
		}
	})
}
