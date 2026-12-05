package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/model"
	"spreadsheetaudit/internal/service"
)

func main() {
	recordPath := flag.String("record", "", "path to an archived query JSON record")
	queryID := flag.String("query", "", "query id to load from -archive")
	archiveDir := flag.String("archive", "artifacts/queries", "query archive directory")
	outPath := flag.String("out", "", "optional replay result output path")
	demo := flag.Bool("demo", false, "build a local mock workbook/query and replay it")
	demoDir := flag.String("demo-dir", "artifacts/mock", "archive directory used by -demo")
	flag.Parse()

	var record *archive.QueryRecord
	var err error
	switch {
	case *demo:
		record, err = makeDemo(*demoDir)
	case *recordPath != "":
		record, err = archive.LoadPath(*recordPath)
	case *queryID != "":
		store, storeErr := archive.NewStore(*archiveDir)
		if storeErr != nil {
			err = storeErr
			break
		}
		record, err = store.Load(*queryID)
	default:
		flag.Usage()
		fmt.Fprintln(os.Stderr, "one of -record, -query, or -demo is required")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "load mock record: %v\n", err)
		os.Exit(1)
	}

	result := archive.Replay(record)
	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode replay result: %v\n", err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	if *outPath != "" {
		if err := os.MkdirAll(filepath.Dir(*outPath), 0o750); err != nil {
			fmt.Fprintf(os.Stderr, "create output directory: %v\n", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*outPath, raw, 0o640); err != nil {
			fmt.Fprintf(os.Stderr, "write replay result: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("replay %s: ok=%v -> %s\n", record.QueryID, result.OK, *outPath)
	} else {
		fmt.Print(string(raw))
	}
	if !result.OK {
		os.Exit(2)
	}
}

func makeDemo(dir string) (*archive.QueryRecord, error) {
	svc, err := service.New(dir)
	if err != nil {
		return nil, err
	}
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return clock })
	binding := &model.SourceBinding{SourceID: "orders", Locator: "orders.csv"}
	created, apiErr := svc.CreateWorkbook(service.CreateWorkbookRequest{
		Name: "mock orders",
		Sheets: []service.SheetInput{{
			Name: "Orders", Cells: []service.SheetCellInput{
				{Ref: "A1", Value: model.Text("open"), Source: binding},
				{Ref: "A2", Value: model.Text("closed"), Source: binding},
				{Ref: "A3", Value: model.Text("open"), Source: binding},
				{Ref: "B1", Value: model.Number(10), Source: binding},
				{Ref: "B2", Value: model.Number(20), Source: binding},
				{Ref: "B3", Value: model.Number(30), Source: binding},
				{Ref: "C1", Formula: `=SUMIF(Orders!A1:A3,"open",Orders!B1:B3)`},
			},
		}},
		Aggregations: []model.Aggregation{{
			ID: "open_total", Label: "Open order total",
			Formula: "=SUMIF(Orders!A1:A3,\"open\",Orders!B1:B3)+Orders!C1",
		}},
		Sources: []model.Source{{
			ID: "orders", URI: "file:///mock/orders.csv",
			Revision: "2026-12-05", Checksum: "sha256:mock-orders-v1",
		}},
	})
	if apiErr != nil {
		return nil, apiErr
	}
	formula := "=SUMIF(Orders!A1:A3,\"open\",Orders!B1:B3)*2"
	updated, apiErr := svc.UpdateWorkbook(created.Workbook.ID, service.UpdateRequest{
		Reason: "mock formula revision",
		Changes: []engine.Edit{
			{Ref: "Orders!C1", Formula: &formula},
			{Ref: "Orders!B2", Value: value(25)},
		},
	})
	if apiErr != nil {
		return nil, apiErr
	}
	response, apiErr := svc.Query(created.Workbook.ID, service.QueryRequest{
		Question:  "What is the open-order total after the source refresh?",
		Target:    "open_total",
		VersionID: updated.Version.ID,
	})
	if apiErr != nil {
		return nil, apiErr
	}
	record := response.QueryRecord
	return &record, nil
}

func value(n float64) *model.Value {
	v := model.Number(n)
	return &v
}
