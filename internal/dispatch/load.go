package dispatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func LoadSeed(directory string) (Seed, error) {
	var seed Seed
	if err := decodeJSONFile(filepath.Join(directory, "reviewers.json"), &seed.Reviewers); err != nil {
		return Seed{}, err
	}
	if err := decodeJSONFile(filepath.Join(directory, "tasks.json"), &seed.Tasks); err != nil {
		return Seed{}, err
	}
	if err := decodeJSONFile(filepath.Join(directory, "workloads.json"), &seed.Workloads); err != nil {
		return Seed{}, err
	}
	return seed, nil
}

func decodeJSONFile(path string, target any) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open seed file %s: %w", path, err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode seed file %s: %w", path, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("seed file %s contains trailing JSON data", path)
	}
	return nil
}
