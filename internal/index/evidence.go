package index

import "slideqa/internal/deck"

func baseRef(d *deck.Deck, page *deck.Page, channel string) SourceRef {
	return SourceRef{
		Channel: channel,
		DeckID:  d.DeckID,
		Version: d.Version,
		PageID:  page.PageID,
		PageNum: page.Number,
	}
}

func toEvidence(ref SourceRef, facts []deck.Fact, fallbackText string) []Evidence {
	out := make([]Evidence, 0, len(facts)+1)
	if len(facts) == 0 && fallbackText != "" {
		facts = []deck.Fact{{Text: fallbackText}}
	}
	for _, fact := range facts {
		text := fact.Text
		if text == "" {
			text = joinFact(fact)
		}
		evRef := ref
		evRef.Excerpt = text
		out = append(out, Evidence{
			Source: evRef,
			Fact:   fact,
			Tokens: Tokenize(text),
		})
	}
	return out
}

func joinFact(f deck.Fact) string {
	switch {
	case f.Subject != "" && f.Verb != "" && f.Object != "":
		return f.Subject + " " + f.Verb + " " + f.Object
	case f.Object != "":
		return f.Object
	default:
		return f.Subject + " " + f.Verb
	}
}

func bodyEvidence(d *deck.Deck, page *deck.Page) []Evidence {
	ref := baseRef(d, page, ChannelBody)
	return toEvidence(ref, page.BodyFacts, page.Body)
}

func notesEvidence(d *deck.Deck, page *deck.Page) []Evidence {
	if page.Notes == nil {
		// No speaker-notes block: nothing to index and nothing to guess from.
		return nil
	}
	ref := baseRef(d, page, ChannelNotes)
	return toEvidence(ref, page.NotesFacts, *page.Notes)
}

func figureEvidence(d *deck.Deck, page *deck.Page) []Evidence {
	var out []Evidence
	for _, shape := range page.Shapes {
		region := shape.Region
		ref := baseRef(d, page, ChannelFigure)
		ref.ShapeID = shape.ShapeID
		ref.ShapeKind = shape.Kind
		ref.Label = shape.Label
		ref.Region = &region
		if shape.Caption == "" && len(shape.Facts) == 0 {
			// A bare graphic without a caption is not evidence. It is still
			// recorded nowhere so answers never infer meaning from the image.
			continue
		}
		out = append(out, toEvidence(ref, shape.Facts, shape.Caption)...)
	}
	return out
}

// detectConflicts groups page facts by subject and reports subjects whose
// distinct objects disagree across channels.
func detectConflicts(evidence []Evidence) []Conflict {
	type entry struct {
		object string
		ref    SourceRef
	}
	groups := map[string][]entry{}
	order := []string{}
	for _, ev := range evidence {
		if ev.Fact.Subject == "" || ev.Fact.Object == "" {
			continue
		}
		if _, ok := groups[ev.Fact.Subject]; !ok {
			order = append(order, ev.Fact.Subject)
		}
		groups[ev.Fact.Subject] = append(groups[ev.Fact.Subject], entry{
			object: ev.Fact.Object,
			ref:    ev.Source,
		})
	}
	var conflicts []Conflict
	for _, subject := range order {
		entries := groups[subject]
		values := map[string]bool{}
		for _, e := range entries {
			values[e.object] = true
		}
		if len(values) <= 1 {
			continue
		}
		c := Conflict{Subject: subject}
		seenValues := map[string]bool{}
		seenSources := map[string]bool{}
		for _, e := range entries {
			if !seenValues[e.object] {
				c.Values = append(c.Values, e.object)
				seenValues[e.object] = true
			}
			key := sourceKey(e.ref)
			if !seenSources[key] {
				c.Sources = append(c.Sources, e.ref)
				seenSources[key] = true
			}
		}
		conflicts = append(conflicts, c)
	}
	return conflicts
}

func sourceKey(ref SourceRef) string {
	return ref.Channel + "|" + ref.ShapeID + "|" + ref.Excerpt
}
