// Command genmock regenerates mock/vectors.json from the deterministic
// multi-dimension fixture generator.
package main

import (
	"flag"
	"log"

	"vectormigrate/internal/mockdata"
)

func main() {
	out := flag.String("out", "mock/vectors.json", "output mock file path")
	seed := flag.Int64("seed", 40052, "deterministic generation seed")
	flag.Parse()

	mf := mockdata.Generate(*seed)
	if err := mockdata.WriteJSON(*out, mf); err != nil {
		log.Fatalf("write mock: %v", err)
	}
	log.Printf("wrote %s: %d datasets, %d vectors, dimensions %v",
		*out, len(mf.Datasets), countVectors(mf), dimensions(mf))
}

func countVectors(mf *mockdata.MockFile) int {
	total := 0
	for _, ds := range mf.Datasets {
		total += len(ds.Vectors)
	}
	return total
}

func dimensions(mf *mockdata.MockFile) []int {
	seen := map[int]bool{}
	for _, ds := range mf.Datasets {
		seen[ds.Dim] = true
	}
	out := make([]int, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
