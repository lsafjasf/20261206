package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ValueKind identifies the scalar type held by a spreadsheet cell.
type ValueKind string

const (
	KindBlank  ValueKind = "blank"
	KindNumber ValueKind = "number"
	KindText   ValueKind = "text"
	KindBool   ValueKind = "bool"
	KindError  ValueKind = "error"
)

// Value is a single spreadsheet scalar. The zero value is a blank cell.
type Value struct {
	Kind   ValueKind `json:"kind"`
	Number float64   `json:"number,omitempty"`
	Text   string    `json:"text,omitempty"`
	Bool   bool      `json:"bool,omitempty"`
	Error  string    `json:"error,omitempty"`
}

func Blank() Value { return Value{Kind: KindBlank} }

func Number(n float64) Value {
	return Value{Kind: KindNumber, Number: n}
}

func Text(s string) Value {
	return Value{Kind: KindText, Text: s}
}

func Bool(b bool) Value {
	return Value{Kind: KindBool, Bool: b}
}

func Errorf(format string, args ...any) Value {
	return Value{Kind: KindError, Error: fmt.Sprintf(format, args...)}
}

func (v Value) IsBlank() bool { return v.Kind == "" || v.Kind == KindBlank }
func (v Value) IsError() bool { return v.Kind == KindError }

func (v Value) String() string {
	switch v.Kind {
	case "", KindBlank:
		return ""
	case KindNumber:
		if math.IsNaN(v.Number) {
			return "#NUM!"
		}
		if math.IsInf(v.Number, 0) {
			return "#DIV/0!"
		}
		return strconv.FormatFloat(v.Number, 'f', -1, 64)
	case KindText:
		return v.Text
	case KindBool:
		if v.Bool {
			return "TRUE"
		}
		return "FALSE"
	case KindError:
		return v.Error
	default:
		return fmt.Sprintf("#BAD_VALUE_KIND(%s)", v.Kind)
	}
}

// AsNumber converts numeric-looking scalars to a number.
func (v Value) AsNumber() (float64, bool) {
	switch v.Kind {
	case KindNumber:
		return v.Number, true
	case KindBool:
		if v.Bool {
			return 1, true
		}
		return 0, true
	case KindText:
		n, err := strconv.ParseFloat(strings.TrimSpace(v.Text), 64)
		return n, err == nil
	case "", KindBlank:
		return 0, true
	default:
		return 0, false
	}
}

func (v Value) Equal(other Value) bool {
	if v.IsBlank() && other.IsBlank() {
		return true
	}
	if v.Kind != other.Kind {
		vn, vok := v.AsNumber()
		on, ook := other.AsNumber()
		return vok && ook && vn == on
	}
	switch v.Kind {
	case KindNumber:
		return v.Number == other.Number
	case KindText:
		return v.Text == other.Text
	case KindBool:
		return v.Bool == other.Bool
	case KindError:
		return v.Error == other.Error
	default:
		return true
	}
}

// MarshalJSON normalizes the zero value to an explicit blank kind so archived
// snapshots round-trip without changing meaning.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.Kind == "" {
		v.Kind = KindBlank
	}
	type plain Value
	return json.Marshal(plain(v))
}

// UnmarshalJSON accepts both the typed representation and convenient raw
// scalars such as 42, "open", true, and null.
func (v *Value) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*v = Blank()
		return nil
	}
	switch data[0] {
	case '"':
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*v = Text(s)
		return nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(data, &b); err != nil {
			return err
		}
		*v = Bool(b)
		return nil
	case '[':
		return fmt.Errorf("model.Value: arrays are not scalar values")
	}
	if data[0] == '-' || data[0] == '+' || (data[0] >= '0' && data[0] <= '9') {
		var n float64
		if err := json.Unmarshal(data, &n); err != nil {
			return err
		}
		*v = Number(n)
		return nil
	}
	type plain Value
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	if p.Kind == "" {
		switch {
		case p.Error != "":
			p.Kind = KindError
		case p.Text != "":
			p.Kind = KindText
		case p.Number != 0:
			p.Kind = KindNumber
		default:
			p.Kind = KindBlank
		}
	}
	*v = Value(p)
	return nil
}
