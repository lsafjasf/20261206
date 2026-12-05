package main

import (
	"encoding/json"
	"fmt"
	"os"

	"tooltrace/internal/demo"
)

const maxCacheItems = 3

func runDemo(dataDir string) error {
	if err := os.RemoveAll(dataDir); err != nil {
		return fmt.Errorf("reset data dir: %w", err)
	}
	observed, _, err := demo.Run(dataDir, maxCacheItems)
	if err != nil {
		return err
	}
	if err := demo.SaveObserved(dataDir, observed); err != nil {
		return err
	}

	compact, _ := json.MarshalIndent(map[string]any{
		"first":    observed.First,
		"cacheHit": observed.CacheHit,
		"degraded": observed.Degraded,
	}, "", "  ")
	fmt.Println("== observed responses (evidence expandable) ==")
	fmt.Println(string(compact))

	notes, failures := demo.Check(dataDir, observed)
	printReport(notes, failures)
	if len(failures) > 0 {
		os.Exit(1)
	}
	return nil
}

func runCheck(dataDir string) error {
	observed, err := demo.LoadObserved(dataDir)
	if err != nil {
		return err
	}
	notes, failures := demo.Check(dataDir, observed)
	printReport(notes, failures)
	if len(failures) > 0 {
		os.Exit(1)
	}
	return nil
}

func printReport(notes []string, failures []demo.Failure) {
	fmt.Println("== independent state check ==")
	for _, note := range notes {
		fmt.Println("  ok:", note)
	}
	if len(failures) == 0 {
		fmt.Println("  result: ALL CHECKS PASSED")
		return
	}
	for _, failure := range failures {
		fmt.Println("  FAIL:", failure.Name, "-", failure.Got)
	}
}
