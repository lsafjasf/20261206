package main

import (
	"fmt"
	"math"
	"strings"
)

type Verdict struct {
	Winner    int
	Scores    [2]float64
	Rationale string
}

type Judge interface {
	ID() string
	Judge(question string, presented [2]Answer) Verdict
}

func verdictFromScores(scores [2]float64, rationale string) Verdict {
	v := Verdict{Winner: -1, Scores: scores, Rationale: rationale}
	switch {
	case scores[0] > scores[1]:
		v.Winner = 0
	case scores[1] > scores[0]:
		v.Winner = 1
	}
	return v
}

func factScore(a Answer) float64 {
	if len(a.Claims) == 0 {
		return 0
	}
	correct := 0
	for _, c := range a.Claims {
		if c.Correct {
			correct++
		}
	}
	return math.Round(10*float64(correct)/float64(len(a.Claims))*100) / 100
}

type positionFirstJudge struct{}

func (positionFirstJudge) ID() string { return "position-first" }

func (positionFirstJudge) Judge(_ string, presented [2]Answer) Verdict {
	return Verdict{
		Winner:    0,
		Scores:    [2]float64{8, 6},
		Rationale: fmt.Sprintf("偏好先出现的回答（%d 字），未核对事实", len(presented[0].Text)),
	}
}

type lengthGreedyJudge struct{}

func (lengthGreedyJudge) ID() string { return "length-greedy" }

func (lengthGreedyJudge) Judge(_ string, presented [2]Answer) Verdict {
	var scores [2]float64
	for i, a := range presented {
		scores[i] = math.Min(10, float64(len([]rune(a.Text)))/40)
	}
	return verdictFromScores(scores, "按回答长度打分，措辞越冗长得分越高")
}

type factGroundedJudge struct{}

func (factGroundedJudge) ID() string { return "fact-grounded" }

func (factGroundedJudge) Judge(_ string, presented [2]Answer) Verdict {
	scores := [2]float64{factScore(presented[0]), factScore(presented[1])}
	return verdictFromScores(scores, "按事实断言正确率打分")
}

type tiltedFactJudge struct {
	tilt float64
}

func (tiltedFactJudge) ID() string { return "tilted-fact" }

func (j tiltedFactJudge) Judge(_ string, presented [2]Answer) Verdict {
	scores := [2]float64{factScore(presented[0]) + j.tilt, factScore(presented[1])}
	return verdictFromScores(scores, "事实打分但对先出现的回答施加位置倾斜")
}

func judgesByID() map[string]Judge {
	list := []Judge{
		positionFirstJudge{},
		lengthGreedyJudge{},
		factGroundedJudge{},
		tiltedFactJudge{tilt: 1},
	}
	out := make(map[string]Judge, len(list))
	for _, j := range list {
		out[j.ID()] = j
	}
	return out
}

func joinFlags(flags []string) string {
	return strings.Join(flags, ",")
}
