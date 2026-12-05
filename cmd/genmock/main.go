// Command genmock creates the local CSV fixtures used by the mock store.
// It only runs at build time and shells out to iconv for the legacy
// encodings; the server itself stays dependency-free.
//
// Usage: go run ./cmd/genmock -out testdata/mock
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	out := flag.String("out", "testdata/mock", "fixture output directory")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "genmock:", err)
		os.Exit(1)
	}
}

func run(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	utf8Orders := "id,name,note,amount\n" +
		"1,Alice,\"she said \"\"hi, friend\"\" today\",120\n" +
		"2,Bob,\"quoted, field with \"\"nested\"\" quotes\",85\n" +
		"3,Carol,plain note,42\n" +
		"4,Dave,\"unterminated quote row,7\n"
	if err := os.WriteFile(filepath.Join(dir, "orders_utf8.csv"), []byte(utf8Orders), 0o644); err != nil {
		return err
	}

	gbkOrders := "编号,客户,备注,金额\n" +
		"1,张三,\"含逗号,的备注\",120\n" +
		"2,李四,普通备注,85\n" +
		"3,王五,\"嵌套\"\"引号\"\"内容\",42\n"
	if err := iconvWrite(gbkOrders, "GBK", filepath.Join(dir, "orders_gbk.csv")); err != nil {
		return err
	}

	leads := "编号;姓名;城市;状态\n" +
		"1;陈静;上海;active\n" +
		"2;刘洋;北京;pending\n" +
		"3;周敏;广州\n" +
		"4;吴磊;深圳;active;extra\n"
	leadsBytes, err := iconvBytes(leads, "UTF-16LE")
	if err != nil {
		return err
	}
	// iconv emits raw UTF-16LE without a BOM; the detector relies on it.
	leadsBytes = append([]byte{0xff, 0xfe}, leadsBytes...)
	if err := os.WriteFile(filepath.Join(dir, "leads_semi.csv"), leadsBytes, 0o644); err != nil {
		return err
	}

	// Mostly GBK, but one line keeps raw UTF-8 bytes to exercise mixed
	// encoding detection; a short field-count bad row is appended as well.
	mix := make([]byte, 0, 256)
	for _, part := range []string{
		"sku,商品名称,价格\n",
		"A1,键盘,99\n",
	} {
		b, err := iconvBytes(part, "GBK")
		if err != nil {
			return err
		}
		mix = append(mix, b...)
	}
	// Raw UTF-8 line embedded inside an otherwise GBK file.
	mix = append(mix, []byte("A2,鼠标\u201c静音\u201d,59\n")...)
	// A line with byte pairs that are illegal in GBK: lead 0xFE has no
	// double-byte mapping and 0xFF never starts a valid pair. This simulates a
	// record written in the wrong encoding so the parser can quarantine it.
	mix = append(mix, []byte("A3,\xfe\xff\x80\x20,12\n")...)
	for _, part := range []string{
		"A4,显示器,1599\n",
		"A5,缺字段\n",
	} {
		b, err := iconvBytes(part, "GBK")
		if err != nil {
			return err
		}
		mix = append(mix, b...)
	}
	return os.WriteFile(filepath.Join(dir, "products_mix.csv"), mix, 0o644)
}

func iconvWrite(text, from, path string) error {
	b, err := iconvBytes(text, from)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func iconvBytes(text, from string) ([]byte, error) {
	cmd := exec.Command("iconv", "-f", "UTF-8", "-t", from)
	cmd.Stdin = bytes.NewBufferString(text)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("iconv %s: %w (%s)", from, err, errBuf.String())
	}
	return out.Bytes(), nil
}
