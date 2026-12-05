package sniff

import (
	"testing"

	"csvimport/internal/model"
)

func TestDetectEncodingBOMAndUTF8(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want model.Encoding
	}{
		{"utf8 bom", append(append([]byte{}, utf8BOM...), "héllo"...), model.EncUTF8},
		{"utf16le bom", []byte{0xff, 0xfe, 0x48, 0x00, 0x69, 0x00}, model.EncUTF16LE},
		{"utf16be bom", []byte{0xfe, 0xff, 0x00, 0x48, 0x00, 0x69}, model.EncUTF16BE},
		{"plain ascii", []byte("a,b,c\n1,2,3"), model.EncUTF8},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectEncoding(tc.raw)
			if got.Encoding != tc.want {
				t.Fatalf("got %s want %s (reasons=%v)", got.Encoding, tc.want, got.Reasons)
			}
		})
	}
}

func TestDetectEncodingGBK(t *testing.T) {
	// "你好" in GBK followed by ASCII.
	raw := []byte{0xc4, 0xe3, 0xba, 0xc3, ',', '1'}
	got := DetectEncoding(raw)
	if got.Encoding != model.EncGBK {
		t.Fatalf("got %s want gbk, reasons=%v", got.Encoding, got.Reasons)
	}
	decoded := Decode(raw, model.EncGBK)
	if string(decoded) != "你好,1" {
		t.Fatalf("decoded %q", decoded)
	}
}

func TestDetectDelimiterSemicolon(t *testing.T) {
	text := "a;b;c\n1;2;3\n4;5;6\n7;8;9"
	got := DetectDelimiter(text, nil, 0)
	if got.Delimiter != ';' {
		t.Fatalf("got %q want ;", got.Delimiter)
	}
	if got.Stats[0].ModeFieldCount != 3 {
		t.Fatalf("mode fields = %d", got.Stats[0].ModeFieldCount)
	}
}

func TestDetectDelimiterQuotedSeparator(t *testing.T) {
	// Commas inside quotes must not inflate the field count.
	text := "id,name\n1,\"lee, carol\"\n2,\"kim, sam\""
	got := DetectDelimiter(text, nil, 0)
	if got.Delimiter != ',' {
		t.Fatalf("got %q want comma", got.Delimiter)
	}
	stat := findStat(got.Stats, ",")
	if stat.ModeFieldCount != 2 {
		t.Fatalf("mode = %d, hist=%v", stat.ModeFieldCount, stat.FieldCountHist)
	}
}

func findStat(stats []model.DelimiterStat, delim string) model.DelimiterStat {
	for _, s := range stats {
		if s.Delimiter == delim {
			return s
		}
	}
	return model.DelimiterStat{}
}
