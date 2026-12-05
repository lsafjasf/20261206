package qa

import (
	"fmt"
	"strings"

	"slideqa/internal/index"
)

// buildAnswerBlock renders one page's evidence as a factual summary. It only
// reuses source excerpts; when notes are missing it says so explicitly instead
// of inferring anything from shapes on the slide.
func buildAnswerBlock(receipt Receipt, evidence []index.Evidence) string {
	var b strings.Builder
	fmt.Fprintf(&b, "第%d页 %s（%s）：", receipt.PageNum, receipt.Title, receipt.PageID)

	for _, channel := range channelOrder {
		excerpts := excerptsByChannel(evidence, channel)
		switch channel {
		case index.ChannelBody:
			writeExcerpts(&b, "正文", excerpts)
		case index.ChannelNotes:
			if len(excerpts) == 0 && receipt.NotesMissing {
				b.WriteString("\n- 讲稿：缺失（不以图片内容臆测）")
				continue
			}
			writeExcerpts(&b, "讲稿", excerpts)
		case index.ChannelFigure:
			for _, ev := range evidence {
				if ev.Source.Channel != index.ChannelFigure {
					continue
				}
				r := ev.Source.Region
				fmt.Fprintf(&b, "\n- 图表说明（%s/%s，区域 x=%.0f y=%.0f 宽=%.0f 高=%.0f）：%s",
					ev.Source.ShapeID, ev.Source.Label,
					r.X, r.Y, r.Width, r.Height, ev.Source.Excerpt)
			}
		}
	}

	for _, conflict := range receipt.Conflicts {
		fmt.Fprintf(&b, "\n- 冲突：关于「%s」存在相互矛盾的来源 %v", conflict.Subject, conflict.Values)
		for _, ref := range conflict.Sources {
			fmt.Fprintf(&b, "\n  - %s 来源（%s）：%s", ref.Channel, ref.ShapeID, ref.Excerpt)
		}
	}
	return b.String()
}

func writeExcerpts(b *strings.Builder, label string, excerpts []string) {
	if len(excerpts) == 0 {
		return
	}
	fmt.Fprintf(b, "\n- %s：%s", label, strings.Join(excerpts, "；"))
}

func excerptsByChannel(evidence []index.Evidence, channel string) []string {
	seen := map[string]bool{}
	var out []string
	for _, ev := range evidence {
		if ev.Source.Channel != channel || seen[ev.Source.Excerpt] {
			continue
		}
		seen[ev.Source.Excerpt] = true
		out = append(out, ev.Source.Excerpt)
	}
	return out
}
