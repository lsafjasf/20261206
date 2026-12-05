package service

import (
	"errors"

	"localesvc/internal/locale"
	"localesvc/internal/store"
)

func parseEntryLocale(s string) (locale.Tag, error) {
	return locale.ParseTag(s)
}

// Save 将当前全部条目与版本链持久化到 JSON 文件。
func (s *Service) Save() error {
	return s.store.Save()
}

// History 返回某条目的完整版本链，供按版本的并列核对。
func (s *Service) History(id string) ([]store.Version, error) {
	entry, ok := s.store.Get(id)
	if !ok {
		return nil, errors.New("entry not found: " + id)
	}
	return entry.Versions, nil
}

// Entries 暴露全部条目当前状态。
func (s *Service) Entries() []*store.Entry {
	return s.store.All()
}
