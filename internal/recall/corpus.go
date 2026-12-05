// Package recall implements deterministic local recall over an in-memory
// product corpus. Results are always returned per source, never flattened.
package recall

import "rewriteguard/internal/domain"

type product struct {
	id       string
	title    string
	category string
	price    int
	tags     []string
	features []string
}

func (p product) item(sourceID string) domain.RecallItem {
	return domain.RecallItem{
		ID:       p.id,
		Title:    p.title,
		Category: p.category,
		Price:    p.price,
		Tags:     append([]string(nil), p.tags...),
		SourceID: sourceID,
	}
}

func builtinCorpus() []product {
	return []product{
		{id: "p-phone-01", title: "Redmi Note 学生版", category: "phone", price: 1599, tags: []string{"手机", "smartphone", "学生"}},
		{id: "p-phone-02", title: "iQOO Z 长续航版", category: "phone", price: 1899, tags: []string{"手机", "smartphone"}},
		{id: "p-phone-03", title: "荣耀 Play 轻旗舰", category: "phone", price: 2199, tags: []string{"手机", "smartphone"}},
		{id: "p-digital-01", title: "小米平板 SE", category: "digital", price: 1799, tags: []string{"digital", "tablet", "数码"}},
		{id: "p-digital-02", title: "智能手环 8", category: "digital", price: 249, tags: []string{"digital", "wearable", "数码"}},
		{id: "p-snack-01", title: "海苔脆片组合", category: "snack", price: 39, tags: []string{"snack", "零食", "办公室"}},
		{id: "p-snack-02", title: "无坚果燕麦棒", category: "snack", price: 49, tags: []string{"snack", "零食", "燕麦"}},
		{id: "p-snack-03", title: "混合坚果礼盒", category: "snack", price: 69, tags: []string{"snack", "零食", "坚果"}},
		{id: "p-food-01", title: "低脂牛肉干", category: "food", price: 59, tags: []string{"food", "零食", "办公室"}},
		{id: "p-food-02", title: "果干分享装", category: "food", price: 45, tags: []string{"food", "零食", "果干"}},
		{id: "p-laptop-01", title: "ThinkBook Air 14", category: "laptop", price: 5299, tags: []string{"laptop", "notebook computer", "lightweight"}},
		{id: "p-laptop-02", title: "MateBook D 14", category: "laptop", price: 5799, tags: []string{"laptop", "notebook computer", "lightweight"}},
		{id: "p-laptop-03", title: "Creator 17 数字键盘版", category: "laptop", price: 5999, tags: []string{"laptop", "numeric keypad"}},
		{id: "p-tablet-01", title: "MatePad 11", category: "digital", price: 2699, tags: []string{"digital", "tablet", "portable computer"}},
		{id: "p-headphone-01", title: "WH-1000 头戴降噪", category: "headphone", price: 1399, tags: []string{"headphone", "降噪", "头戴式", "ANC headphones"}},
		{id: "p-headphone-02", title: "QC45 头戴降噪", category: "headphone", price: 1299, tags: []string{"headphone", "降噪", "头戴式", "ANC headphones"}},
		{id: "p-headphone-03", title: "AirPods 入耳降噪", category: "headphone", price: 999, tags: []string{"headphone", "降噪", "入耳式"}},
		{id: "p-audio-01", title: "桌面蓝牙音箱", category: "audio", price: 899, tags: []string{"audio", "speaker", "音响"}},
	}
}
