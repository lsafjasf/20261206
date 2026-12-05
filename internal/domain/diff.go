package domain

// DiffRange quantifies how far two text bodies diverge.
// Offsets are byte offsets; Rune offsets are also kept for multilingual text.
type DiffRange struct {
	CommonRunes   int    `json:"common_runes"`
	DeletedRunes  int    `json:"deleted_runes"`
	InsertedRunes int    `json:"inserted_runes"`
	FromLength    int    `json:"from_length"`
	ToLength      int    `json:"to_length"`
	Hunks         []Hunk `json:"hunks"`
}

// Hunk is one contiguous differing region inside the text.
type Hunk struct {
	FromStart int    `json:"from_start"`
	FromEnd   int    `json:"from_end"`
	ToStart   int    `json:"to_start"`
	ToEnd     int    `json:"to_end"`
	Deleted   string `json:"deleted"`
	Inserted  string `json:"inserted"`
}

// ChangeRatio returns the edit distance relative to the longer text,
// a value in [0,1] where 0 means identical and 1 means fully different.
func (d DiffRange) ChangeRatio() float64 {
	longest := d.FromLength
	if d.ToLength > longest {
		longest = d.ToLength
	}
	if longest == 0 {
		return 0
	}
	return float64(d.DeletedRunes+d.InsertedRunes) / float64(2*longest)
}
