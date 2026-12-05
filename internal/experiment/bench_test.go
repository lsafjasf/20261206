package experiment_test

import (
	"fmt"
	"testing"

	"abquality/internal/experiment"
	"abquality/internal/mock"
	"abquality/internal/store"
)

func BenchmarkIngest(b *testing.B) {
	dir := b.TempDir()
	repo, err := store.New(dir)
	if err != nil {
		b.Fatal(err)
	}
	engine := experiment.NewEngine(repo, mock.NewSource("bench-seed", 0))
	st, err := engine.Create(experiment.ExperimentSpec{
		ID: "bench", ModelVersion: "m1", ConfigVersion: "c1", SampleVersion: "s1",
		AnomalyRateLimit: 0.9,
		Metrics: []experiment.MetricSpec{
			{Name: "lat", Type: experiment.MetricLatency, Alpha: 0.05, Beta: 0.2, MDE: 8, SigmaSD: 30},
		},
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := engine.Ingest(st.Spec.ID, experiment.IngestRequest{
			SubjectID: fmt.Sprintf("sub-%06d", i),
			Caller:    "bench-caller",
			Scenario:  "search",
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
