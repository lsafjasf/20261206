package store

import "time"

// AppendVersion 在条目末尾追加一个新版本并切换 current 指针。
// 条目不存在时按 id/locale/kind 创建；旧版本一律保留，不做覆盖。
func (s *Store) AppendVersion(id, locale, kind string, v Version) *Entry {
	e, ok := s.entries[id]
	if !ok {
		e = &Entry{ID: id, Locale: locale, Kind: kind}
		s.entries[id] = e
	}
	v.Version = len(e.Versions) + 1
	if v.CreatedAt == "" {
		v.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	e.Versions = append(e.Versions, v)
	e.Current = v.Version
	return e
}

// IsManualCurrent 判断当前版本是否为人工修订例外。
func (e *Entry) IsManualCurrent() bool {
	if len(e.Versions) == 0 {
		return false
	}
	return e.Versions[e.Current-1].Manual
}

// CurrentVersion 返回当前版本快照。
func (e *Entry) CurrentVersion() Version {
	return e.Versions[e.Current-1]
}
