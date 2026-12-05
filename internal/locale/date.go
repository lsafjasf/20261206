package locale

import (
	"errors"
	"time"
)

// loadZone 按规则中的 IANA 名称加载时区；空值或 local 退回 UTC，保证回放确定性。
func loadZone(name string) (*time.Location, error) {
	if name == "" || name == "local" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, errors.New("unknown zone " + name + ": " + err.Error())
	}
	return loc, nil
}

// FormatDate 把 RFC3339（或仅日期）原值转换到规则时区后按模式渲染。
func FormatDate(raw string, rule DateRule) (string, error) {
	t, err := parseTime(raw)
	if err != nil {
		return "", err
	}
	zone, err := loadZone(rule.Zone)
	if err != nil {
		return "", err
	}
	local := t.In(zone)
	pattern := rule.DatePattern
	if pattern == "" {
		pattern = "2006-01-02"
	}
	return local.Format(pattern), nil
}

// FormatDateTime 渲染日期+时间组合模式。
func FormatDateTime(raw string, rule DateRule) (string, error) {
	t, err := parseTime(raw)
	if err != nil {
		return "", err
	}
	zone, err := loadZone(rule.Zone)
	if err != nil {
		return "", err
	}
	local := t.In(zone)
	datePattern := rule.DatePattern
	if datePattern == "" {
		datePattern = "2006-01-02"
	}
	timePattern := rule.TimePattern
	if timePattern == "" {
		timePattern = "15:04:05"
	}
	return local.Format(datePattern + " " + timePattern), nil
}

func parseTime(raw string) (time.Time, error) {
	layouts := []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"}
	var lastErr error
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		} else {
			lastErr = err
		}
	}
	return time.Time{}, errors.New("unparseable time: " + raw + " (" + lastErr.Error() + ")")
}
