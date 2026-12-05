package csvio

import "testing"

func TestParseQuarantinesBadRows(t *testing.T) {
	text := "id,name,amount\n" +
		"1,alice,10\n" +
		"2,bob,20,extra\n" +
		"3,carol\n"
	res := Parse(text, Options{Delimiter: ','})
	if len(res.Header) != 3 {
		t.Fatalf("header = %v", res.Header)
	}
	if len(res.Rows) != 1 || res.Rows[0][1] != "alice" {
		t.Fatalf("good rows = %v", res.Rows)
	}
	if len(res.BadRows) != 2 {
		t.Fatalf("bad rows = %d", len(res.BadRows))
	}
	for _, br := range res.BadRows {
		if br.LineNumber == 0 || br.Error == "" {
			t.Fatalf("bad row missing context: %+v", br)
		}
	}
}

func TestParseNestedQuotes(t *testing.T) {
	text := "id,note\n1,\"she said \"\"hi\"\" ok\"\n2,plain"
	res := Parse(text, Options{Delimiter: ','})
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %v", res.Rows)
	}
	if res.Rows[0][1] != `she said "hi" ok` {
		t.Fatalf("nested quote field = %q", res.Rows[0][1])
	}
}

func TestParseReplacementRuneQuarantine(t *testing.T) {
	text := "id,name\n1,alice\n2,\ufffdgarbage\n"
	res := Parse(text, Options{Delimiter: ','})
	if len(res.BadRows) != 1 || res.BadRows[0].LineNumber != 3 {
		t.Fatalf("bad = %+v", res.BadRows)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %v", res.Rows)
	}
}
