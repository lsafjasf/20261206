package locale

// NumberRule 描述数字与百分比的分组、小数和正负号格式。
type NumberRule struct {
	DecimalSeparator  string `json:"decimalSeparator"`
	GroupSeparator    string `json:"groupSeparator"`
	GroupSize         int    `json:"groupSize"`
	MinFractionDigits int    `json:"minFractionDigits"`
	MaxFractionDigits int    `json:"maxFractionDigits"`
	NegativePattern   string `json:"negativePattern"` // 用 {v} 占位，例如 "-{v}"、"({v})"
	PercentSymbol     string `json:"percentSymbol"`
	PercentPattern    string `json:"percentPattern"` // 用 {v} 占位，例如 "{v}%"
}

// CurrencyRule 描述金额的货币符号位置与小数位。
type CurrencyRule struct {
	Code             string `json:"code"`
	Symbol           string `json:"symbol"`
	Pattern          string `json:"pattern"` // 占位 {v} 与 {s}，例如 "{s}{v}"、"{v} {s}"
	FractionDigits   int    `json:"fractionDigits"`
	GroupSeparator   string `json:"groupSeparator"`
	DecimalSeparator string `json:"decimalSeparator"`
	GroupSize        int    `json:"groupSize"`
}

// DateRule 描述日期时间的 Go reference-time 模式与默认时区。
type DateRule struct {
	DatePattern string `json:"datePattern"` // Go 时间布局，例如 2006-01-02
	TimePattern string `json:"timePattern"` // Go 时间布局，例如 15:04:05
	Zone        string `json:"zone"`        // IANA 时区名，回放时用于定位样本时区
}

// Rules 是一个语言标签下的全部区域规则。
type Rules struct {
	Tag      string       `json:"tag"`
	Number   NumberRule   `json:"number"`
	Currency CurrencyRule `json:"currency"`
	Date     DateRule     `json:"date"`
}

// RuleCatalog 按标签键保存规则，键为 zh-CN、en、de-DE 等。
type RuleCatalog struct {
	DefaultTag string           `json:"defaultTag"`
	Rules      map[string]Rules `json:"rules"`
}
