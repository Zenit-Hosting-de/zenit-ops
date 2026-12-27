package codegraph

import (
	"fmt"
	"math"
	"sort"
)

// similarityFastScore computes hybrid TF-IDF cosine + 5-gram shingle Jaccard using
// allocation-free two-pointer merges and exact mathematical upper-bound pruning.
func similarityFastScore(a, b *similarityDoc, minThreshold float64) (sim, cosine, jaccard float64, sharedShingles int) {
	var dot float64
	ia, ib := 0, 0
	va, vb := a.vec, b.vec
	for ia < len(va) && ib < len(vb) {
		if va[ia].id == vb[ib].id {
			dot += va[ia].w * vb[ib].w
			ia++
			ib++
		} else if va[ia].id < vb[ib].id {
			ia++
		} else {
			ib++
		}
	}

	if a.norm > 0 && b.norm > 0 && dot > 0 {
		cosine = similarityClamp01(dot / (a.norm * b.norm))
	}

	na, nb := len(a.shingles), len(b.shingles)
	hasBothShingles := na > 0 && nb > 0
	if !hasBothShingles {
		return cosine, cosine, 0, 0
	}

	// Exact upper-bound prune: max possible Jaccard is min(na, nb) / max(na, nb).
	// If 0.60*cosine + 0.40*maxJaccard < minThreshold, exact sim cannot reach minThreshold.
	minLen, maxLen := na, nb
	if nb < na {
		minLen, maxLen = nb, na
	}
	maxPossibleJaccard := float64(minLen) / float64(maxLen)
	if 0.60*cosine+0.40*maxPossibleJaccard < minThreshold {
		return 0, cosine, 0, 0
	}

	sa, sb := a.shingles, b.shingles
	ia, ib = 0, 0
	for ia < na && ib < nb {
		if sa[ia] == sb[ib] {
			sharedShingles++
			ia++
			ib++
		} else if sa[ia] < sb[ib] {
			ia++
		} else {
			ib++
		}
	}
	union := na + nb - sharedShingles
	if union > 0 {
		jaccard = similarityClamp01(float64(sharedShingles) / float64(union))
	}

	sim = similarityClamp01(0.60*cosine + 0.40*jaccard)
	return sim, cosine, jaccard, sharedShingles
}

func similarityExtractSharedTokens(a, b *similarityDoc, corpus *similarityCorpus) ([]string, int) {
	type sharedTok struct {
		token     string
		idfVal    float64
		weightPrd float64
	}

	shared := make([]sharedTok, 0, 16)
	ia, ib := 0, 0
	va, vb := a.vec, b.vec
	for ia < len(va) && ib < len(vb) {
		if va[ia].id == vb[ib].id {
			tid := va[ia].id
			shared = append(shared, sharedTok{
				token:     corpus.idToToken[tid],
				idfVal:    corpus.idToIDF[tid],
				weightPrd: va[ia].w * vb[ib].w,
			})
			ia++
			ib++
		} else if va[ia].id < vb[ib].id {
			ia++
		} else {
			ib++
		}
	}

	sort.Slice(shared, func(i, j int) bool {
		if shared[i].idfVal != shared[j].idfVal {
			return shared[i].idfVal > shared[j].idfVal
		}
		if shared[i].weightPrd != shared[j].weightPrd {
			return shared[i].weightPrd > shared[j].weightPrd
		}
		return shared[i].token < shared[j].token
	})

	topCount := len(shared)
	if topCount > similarityTopSharedTokens {
		topCount = similarityTopSharedTokens
	}
	out := make([]string, 0, topCount)
	for i := 0; i < topCount; i++ {
		out = append(out, shared[i].token)
	}
	return out, len(shared)
}

func similarityTopIDFTermIDs(doc *similarityDoc, idToIDF []float64, idToToken []string, limit int) []uint32 {
	type tokScore struct {
		id     uint32
		idfVal float64
		weight float64
	}
	list := make([]tokScore, len(doc.vec))
	for i, tw := range doc.vec {
		list[i] = tokScore{
			id:     tw.id,
			idfVal: idToIDF[tw.id],
			weight: tw.w,
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].idfVal != list[j].idfVal {
			return list[i].idfVal > list[j].idfVal
		}
		if list[i].weight != list[j].weight {
			return list[i].weight > list[j].weight
		}
		return idToToken[list[i].id] < idToToken[list[j].id]
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]uint32, len(list))
	for i, item := range list {
		out[i] = item.id
	}
	return out
}

func similarityClamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func similarityRound4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func similarityClassifySeverity(sim float64) string {
	switch {
	case sim >= 0.75:
		return "high"
	case sim >= 0.55:
		return "medium"
	default:
		return "low"
	}
}

func similarityBuildReason(m similarityPairMetrics, sameSubsystem bool) string {
	switch {
	case m.sharedShingles >= 5 && m.similarity >= 0.65:
		return fmt.Sprintf(
			"Hohe strukturelle & semantische Überlappung (%d Code-Shingles, %d gemeinsame Fachbegriffe)",
			m.sharedShingles, m.totalSharedTokens,
		)
	case m.sharedShingles >= 3:
		return fmt.Sprintf(
			"Strukturelle & semantische Ähnlichkeit (%d Code-Shingles, %d gemeinsame Fachbegriffe)",
			m.sharedShingles, m.totalSharedTokens,
		)
	case m.sharedShingles > 0:
		return fmt.Sprintf(
			"Semantische Ähnlichkeit mit lokalen Code-Mustern (%d Code-Shingles, %d gemeinsame Fachbegriffe)",
			m.sharedShingles, m.totalSharedTokens,
		)
	case sameSubsystem:
		return fmt.Sprintf(
			"Semantische Fachbegriff-Übereinstimmung im selben Subsystem (%d gemeinsame Begriffe)",
			m.totalSharedTokens,
		)
	default:
		return fmt.Sprintf(
			"Semantische Fachbegriff-Übereinstimmung (%d gemeinsame Begriffe)",
			m.totalSharedTokens,
		)
	}
}

func similarityBuildSuggestion(subA, subB, severity string, simPct int) string {
	sameSub := subA != "" && subA == subB
	if sameSub {
		if severity == "high" {
			return fmt.Sprintf(
				"Sehr hohe Code-Duplikation im Subsystem %q (%d%%) – gemeinsame Logik in ein internes Hilfsmodul konsolidieren.",
				subA, simPct,
			)
		}
		return fmt.Sprintf(
			"Ähnliche Implementierung im Subsystem %q (%d%%) – Extraktion gemeinsamer Hilfsfunktionen prüfen.",
			subA, simPct,
		)
	}

	labelA := subA
	if labelA == "" {
		labelA = "root"
	}
	labelB := subB
	if labelB == "" {
		labelB = "root"
	}
	if severity == "high" {
		return fmt.Sprintf(
			"Hohe subsystemübergreifende Duplikation (%q ↔ %q, %d%%) – gemeinsamen Shared-Helper oder gemeinsames Paket extrahieren.",
			labelA, labelB, simPct,
		)
	}
	return fmt.Sprintf(
		"Subsystemübergreifende Ähnlichkeit (%q ↔ %q, %d%%) – gemeinsame Abstraktion oder Shared-Utility prüfen.",
		labelA, labelB, simPct,
	)
}
