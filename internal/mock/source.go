// Package mock 提供本地确定性的分层候选样本数据源，不依赖任何外部服务。
package mock

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"time"

	"covergrid/internal/domain"
)

// Source 按运行编号生成覆盖全部矩阵单元格的分层候选样本。
type Source struct {
	baseTime time.Time
}

// New 创建 mock 数据源，baseTime 固定候选样本的生成时间基准，保证可复现。
func New(baseTime time.Time) *Source {
	return &Source{baseTime: baseTime}
}

// Generate 为指定运行生成候选样本。同一 runNumber 永远产生同样的数据；
// 部分单元格被刻意保留为空或长期欠额，用于验证总量增长不掩盖局部缺口。
func (s *Source) Generate(runNumber int) domain.Run {
	runID := fmt.Sprintf("run-%04d", runNumber)
	rng := rand.New(rand.NewPCG(uint64(runNumber)*1_000_003, 42))
	run := domain.Run{
		RunID:     runID,
		StartedAt: s.baseTime.Add(time.Duration(runNumber-1) * 24 * time.Hour),
	}

	for _, key := range domain.AllCellKeys() {
		quota := domain.QuotaFor(key.Risk)
		effective := targetEffective(key, runNumber, quota)
		// 每个单元格至少保留一条候选记录（空缺口单元格则是隔离状态），
		// 再额外产生若干不会计入覆盖的候选，覆盖全部生命周期状态。
		noise := 4 + int(rng.Uint64()%3)
		total := effective + noise
		for i := 0; i < total; i++ {
			cand := domain.Candidate{
				ID:          fmt.Sprintf("%s-%s-%02d", runID, key.String(), i+1),
				RunID:       runID,
				Cell:        key,
				GeneratedAt: s.baseTime.Add(time.Duration(runNumber-1)*24*time.Hour + time.Duration(i)*time.Minute).Format(time.RFC3339),
			}
			sourceURI, checksum := sourceFor(key, i)
			cand.Source = sourceURI
			cand.SourceChecksum = checksum
			if i < effective {
				cand.State = domain.StateIncluded
				cand.ProcessingStatus = domain.ProcAccepted
				cand.Confidence = confidenceFor(rng, key)
			} else {
				applyNoiseLifecycle(&cand, rng, i)
			}
			run.Candidates = append(run.Candidates, cand)
		}
	}
	return run
}

// targetEffective 决定每个单元格的有效样本数，缺口模式跨运行保持稳定，
// 让长期缺口语义可以被真实触发。
func targetEffective(key domain.CellKey, runNumber, quota int) int {
	switch {
	case key.Language == domain.LangAR && key.Risk == domain.RiskCritical:
		// 阿拉伯语高风险方向持续零样本：长期空缺口。
		return 0
	case key.Language == domain.LangJA && key.Task == domain.TaskTranslate:
		// 日语翻译方向长期欠额，且每轮只缓慢补样。
		return max(1, min(quota-5, runNumber))
	case key.Task == domain.TaskClassify && key.Risk == domain.RiskHigh:
		// 分类高风险区域样本够量但置信度偏低：低置信区域。
		return quota
	case key.Language == domain.LangEN && key.Task == domain.TaskQA:
		// 英语问答方向首轮欠额，后续逐步补齐，用于对照缺口闭合。
		return min(quota, max(1, runNumber*4))
	default:
		return quota
	}
}

func applyNoiseLifecycle(cand *domain.Candidate, rng *rand.Rand, index int) {
	switch index % 4 {
	case 0:
		cand.State = domain.StateExcluded
		cand.ProcessingStatus = domain.ProcAccepted
	case 1:
		cand.State = domain.StateHeld
		cand.ProcessingStatus = domain.ProcProposed
	case 2:
		cand.State = domain.StateIncluded
		cand.ProcessingStatus = domain.ProcRejected
	default:
		cand.State = domain.StateHeld
		cand.ProcessingStatus = domain.ProcQuarantine
	}
	cand.Confidence = round2(0.3 + rng.Float64()*0.2)
}

func confidenceFor(rng *rand.Rand, key domain.CellKey) float64 {
	if key.Task == domain.TaskClassify && key.Risk == domain.RiskHigh {
		return round2(0.42 + rng.Float64()*0.12) // 稳定落在 0.6 阈值之下
	}
	return round2(0.62 + rng.Float64()*0.35)
}

func sourceFor(key domain.CellKey, index int) (string, string) {
	uri := fmt.Sprintf("local-mock://%s/%s/%s/sample-%02d.jsonl",
		key.Language, key.Task, key.Risk, index+1)
	sum := sha256.Sum256([]byte(uri))
	return uri, hex.EncodeToString(sum[:12])
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}
