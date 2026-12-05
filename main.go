package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
)

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	dataDir := fs.String("data", ".data", "数据目录")
	reportPath := fs.String("report", "artifacts/pair-review-report.json", "报告输出路径")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store := NewStore(*dataDir)
	res, err := runPipeline(store)
	if err != nil {
		return err
	}
	check := runChecks(store)
	rep := buildReport(res, store, check)
	if err := writeReport(*reportPath, rep); err != nil {
		return err
	}
	fmt.Printf("pairs=%d evaluations=%d consistent=%d inconsistent=%d mandatoryReviews=%d advisoryReviews=%d checkOK=%v\n",
		rep.PairsTotal, rep.EvaluationsTotal, rep.Consistent, rep.Inconsistent,
		rep.MandatoryReviews, rep.AdvisoryReviews, check.OK)
	if !check.OK {
		return fmt.Errorf("checks failed: %v", check.Failures)
	}
	return nil
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	dataDir := fs.String("data", ".data", "数据目录")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rep := runChecks(NewStore(*dataDir))
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
	if !rep.OK {
		return fmt.Errorf("checks failed: %v", rep.Failures)
	}
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	dataDir := fs.String("data", ".data", "数据目录")
	addr := fs.String("addr", ":8080", "监听地址")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Printf("serving blind review API on %s (data=%s)\n", *addr, *dataDir)
	return http.ListenAndServe(*addr, NewServer(NewStore(*dataDir)))
}

func cmdQuery(args []string) error {
	fs := flag.NewFlagSet("query", flag.ContinueOnError)
	dataDir := fs.String("data", ".data", "数据目录")
	pairID := fs.String("pair", "pair-control-http", "配对 ID")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store := NewStore(*dataDir)
	pairs, sources, err := loadPairs(store)
	if err != nil {
		return err
	}
	for _, p := range pairs {
		if p.ID == *pairID {
			out, _ := json.MarshalIndent(BlindQuery(p, sources), "", "  ")
			fmt.Println(string(out))
			return nil
		}
	}
	return fmt.Errorf("pair %q not found", *pairID)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: pairreview <run|check|serve|query> [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "check":
		err = cmdCheck(os.Args[2:])
	case "serve":
		err = cmdServe(os.Args[2:])
	case "query":
		err = cmdQuery(os.Args[2:])
	default:
		err = fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
