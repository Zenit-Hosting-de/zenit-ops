package codegraph

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func init() {
	benchmarkSimilarityHook = func(g *CodeGraphSummary, rootPath, targetFile string, limit int) int64 {
		rep := FindSimilarFiles(g, rootPath, targetFile, limit)
		return rep.DurationMs
	}
}

const (
	similarityMaxFileBytes        = 512 * 1024
	similarityShingleSize         = 5
	similarityMinTokenLen         = 3
	similarityMinMatchScore       = 0.05
	similarityDefaultLimit        = 10
	similarityMaxLimit            = 50
	similarityDefaultDupThreshold = 0.50
	similarityDefaultDupLimit     = 25
	similarityMaxDupLimit         = 100
	similarityMinDupLines         = 15
	similarityMinDupTokens        = 20
	similarityTopSharedTokens     = 8
	similarityTopIndexTokens      = 20
	similarityMaxPostingDocs      = 128

	similarityFNVOffset64 uint64 = 14695981039346656037
	similarityFNVPrime64  uint64 = 1099511628211
)

type similarityTermWeight struct {
	id uint32
	w  float64
}

type similarityInterner struct {
	termToID  map[string]uint32
	idToToken []string
	df        []int
}

func newSimilarityInterner() *similarityInterner {
	return &similarityInterner{
		termToID:  make(map[string]uint32, 2048),
		idToToken: make([]string, 0, 2048),
		df:        make([]int, 0, 2048),
	}
}

func (in *similarityInterner) internBytes(b []byte) uint32 {
	if tid, ok := in.termToID[string(b)]; ok {
		return tid
	}
	s := string(b)
	tid := uint32(len(in.idToToken))
	in.termToID[s] = tid
	in.idToToken = append(in.idToToken, s)
	in.df = append(in.df, 0)
	return tid
}

func (in *similarityInterner) internString(s string) uint32 {
	if tid, ok := in.termToID[s]; ok {
		return tid
	}
	tid := uint32(len(in.idToToken))
	in.termToID[s] = tid
	in.idToToken = append(in.idToToken, s)
	in.df = append(in.df, 0)
	return tid
}

type similarityDoc struct {
	nodeID        string
	relPath       string
	subsystem     string
	language      string
	lineCount     int
	nonEmptyLines int
	totalTokens   int
	tfByID        map[uint32]int
	vec           []similarityTermWeight // sorted ascending by term id
	norm          float64
	shingles      []uint64 // sorted deduplicated 64-bit FNV-1a 5-gram hashes
}

type similarityCorpus struct {
	docs      []*similarityDoc
	idToToken []string
	idToIDF   []float64
}

type similarityPairMetrics struct {
	similarity        float64
	cosine            float64
	jaccard           float64
	sharedShingles    int
	sharedTokens      []string
	totalSharedTokens int
}

// FindSimilarFiles computes TF-IDF + 5-gram token shingle similarity against all indexed files in g
// and returns the closest semantic and structural neighbors for target.
func FindSimilarFiles(g *CodeGraphSummary, rootPath, target string, limit int) SimilarityReport {
	start := time.Now()
	if limit <= 0 {
		limit = similarityDefaultLimit
	}
	if limit > similarityMaxLimit {
		limit = similarityMaxLimit
	}

	cleanTarget := strings.TrimSpace(target)
	report := SimilarityReport{
		TargetFile: cleanTarget,
		Matches:    []SimilarFileMatch{},
	}

	if g == nil || len(g.Nodes) == 0 {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = "Kein Code-Graph oder keine Dateien zur Ähnlichkeitsanalyse vorhanden."
		return report
	}
	if cleanTarget == "" {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = "Keine Zieldatei für die Ähnlichkeitsanalyse angegeben."
		return report
	}
	if config.IsProtectedPath(cleanTarget) {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = "Geschützter Pfad wird von der Ähnlichkeitsanalyse ausgeschlossen."
		return report
	}

	corpus := buildSimilarityCorpus(g, rootPath)
	report.AnalyzedFiles = len(corpus.docs)
	if len(corpus.docs) == 0 {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = "Keine lesbaren Quelldateien für die Ähnlichkeitsanalyse gefunden."
		return report
	}

	targetDoc := similarityResolveTarget(corpus.docs, cleanTarget)
	if targetDoc == nil {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = fmt.Sprintf("Zieldatei %q wurde im Code-Graph nicht gefunden (%d Dateien analysiert).", cleanTarget, len(corpus.docs))
		return report
	}
	report.TargetFile = targetDoc.relPath

	matches := make([]SimilarFileMatch, 0, min(limit, len(corpus.docs)))
	for _, doc := range corpus.docs {
		if doc.relPath == targetDoc.relPath {
			continue
		}
		sim, cosine, jaccard, sharedShingles := similarityFastScore(targetDoc, doc, similarityMinMatchScore)
		if sim <= similarityMinMatchScore {
			continue
		}
		sharedTokens, totalShared := similarityExtractSharedTokens(targetDoc, doc, corpus)
		m := similarityPairMetrics{
			similarity:        sim,
			cosine:            cosine,
			jaccard:           jaccard,
			sharedShingles:    sharedShingles,
			sharedTokens:      sharedTokens,
			totalSharedTokens: totalShared,
		}
		sameSub := targetDoc.subsystem != "" && targetDoc.subsystem == doc.subsystem
		matches = append(matches, SimilarFileMatch{
			File:           doc.relPath,
			Subsystem:      doc.subsystem,
			Language:       doc.language,
			Similarity:     similarityRound4(m.similarity),
			SimilarityPct:  int(math.Round(m.similarity * 100)),
			SharedTokens:   m.sharedTokens,
			SharedShingles: m.sharedShingles,
			LineCount:      doc.lineCount,
			Reason:         similarityBuildReason(m, sameSub),
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Similarity != matches[j].Similarity {
			return matches[i].Similarity > matches[j].Similarity
		}
		return matches[i].File < matches[j].File
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}

	report.Matches = matches
	report.DurationMs = time.Since(start).Milliseconds()
	if len(matches) == 0 {
		report.Summary = fmt.Sprintf("Keine hinreichend ähnlichen Dateien zu %s gefunden (%d Dateien analysiert).", targetDoc.relPath, report.AnalyzedFiles)
	} else {
		report.Summary = fmt.Sprintf(
			"%d ähnliche Dateien zu %s gefunden (Top-Match: %s mit %d%% Ähnlichkeit, %d Dateien analysiert).",
			len(matches), targetDoc.relPath, matches[0].File, matches[0].SimilarityPct, report.AnalyzedFiles,
		)
	}
	return report
}

// DetectDuplicates scans all indexed non-trivial repository files using an inverted index over
// top-IDF tokens and 5-gram token shingles to detect near-duplicate / copy-pasted file pairs.
func DetectDuplicates(g *CodeGraphSummary, rootPath string, minSimilarity float64, limit int) DuplicateReport {
	start := time.Now()
	if minSimilarity <= 0 || minSimilarity > 1 {
		minSimilarity = similarityDefaultDupThreshold
	}
	if limit <= 0 {
		limit = similarityDefaultDupLimit
	}
	if limit > similarityMaxDupLimit {
		limit = similarityMaxDupLimit
	}

	report := DuplicateReport{
		MinSimilarity: minSimilarity,
		Pairs:         []DuplicatePair{},
	}

	if g == nil || len(g.Nodes) == 0 {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = "Kein Code-Graph oder keine Dateien zur Duplikaterkennung vorhanden."
		return report
	}

	corpus := buildSimilarityCorpus(g, rootPath)
	eligible := make([]*similarityDoc, 0, len(corpus.docs))
	for _, doc := range corpus.docs {
		if doc.nonEmptyLines < similarityMinDupLines || doc.totalTokens < similarityMinDupTokens {
			continue
		}
		eligible = append(eligible, doc)
	}
	report.AnalyzedFiles = len(eligible)

	if len(eligible) < 2 {
		report.DurationMs = time.Since(start).Milliseconds()
		report.Summary = fmt.Sprintf("Zu wenige substantielle Dateien für die Duplikaterkennung (%d analysiert).", len(eligible))
		return report
	}

	// Build inverted indices over top-20 highest-IDF tokens (dense termID slice) and 5-gram shingles.
	// Only allocate a shingle posting slice once a shingle appears in >= 2 documents (~95% fewer allocations).
	// Posting lists are naturally sorted ascending by doc index.
	tokenPostings := make([][]int, len(corpus.idToToken))
	topTokensByDoc := make([][]uint32, len(eligible))
	shingleFirstDoc := make(map[uint64]int, len(eligible)*16)
	shinglePostings := make(map[uint64][]int, len(eligible)*4)

	for idx, doc := range eligible {
		topToks := similarityTopIDFTermIDs(doc, corpus.idToIDF, corpus.idToToken, similarityTopIndexTokens)
		topTokensByDoc[idx] = topToks
		for _, tid := range topToks {
			tokenPostings[tid] = append(tokenPostings[tid], idx)
		}
		for _, sh := range doc.shingles {
			if first, seen := shingleFirstDoc[sh]; !seen {
				shingleFirstDoc[sh] = idx
			} else if first >= 0 {
				shinglePostings[sh] = []int{first, idx}
				shingleFirstDoc[sh] = -1
			} else {
				shinglePostings[sh] = append(shinglePostings[sh], idx)
			}
		}
	}
	shingleFirstDoc = nil

	// Generate and score candidate pairs per document using flat slices (zero pair-map hashing).
	mCount := len(eligible)
	tokenHits := make([]int, mCount)
	shingleHits := make([]int, mCount)
	touched := make([]int, 0, 64)
	pairs := make([]DuplicatePair, 0, min(limit, 32))

	for i := 0; i < mCount-1; i++ {
		for _, tid := range topTokensByDoc[i] {
			postings := tokenPostings[tid]
			if len(postings) < 2 || len(postings) > similarityMaxPostingDocs {
				continue
			}
			for k := len(postings) - 1; k >= 0 && postings[k] > i; k-- {
				j := postings[k]
				if tokenHits[j] == 0 && shingleHits[j] == 0 {
					touched = append(touched, j)
				}
				tokenHits[j]++
			}
		}

		for _, sh := range eligible[i].shingles {
			postings := shinglePostings[sh]
			if len(postings) < 2 || len(postings) > similarityMaxPostingDocs {
				continue
			}
			for k := len(postings) - 1; k >= 0 && postings[k] > i; k-- {
				j := postings[k]
				if tokenHits[j] == 0 && shingleHits[j] == 0 {
					touched = append(touched, j)
				}
				shingleHits[j]++
			}
		}

		docI := eligible[i]
		for _, j := range touched {
			tHits := tokenHits[j]
			sHits := shingleHits[j]
			tokenHits[j] = 0
			shingleHits[j] = 0

			if tHits < 2 && sHits < 2 {
				continue
			}

			docA, docB := docI, eligible[j]
			sim, _, _, sharedShingles := similarityFastScore(docA, docB, minSimilarity)
			if sim < minSimilarity {
				continue
			}

			if docA.relPath > docB.relPath {
				docA, docB = docB, docA
			}
			sharedTokens, _ := similarityExtractSharedTokens(docA, docB, corpus)
			simPct := int(math.Round(sim * 100))
			severity := similarityClassifySeverity(sim)
			pairs = append(pairs, DuplicatePair{
				FileA:          docA.relPath,
				FileB:          docB.relPath,
				SubsystemA:     docA.subsystem,
				SubsystemB:     docB.subsystem,
				Similarity:     similarityRound4(sim),
				SimilarityPct:  simPct,
				SharedShingles: sharedShingles,
				SharedTokens:   sharedTokens,
				Severity:       severity,
				Suggestion:     similarityBuildSuggestion(docA.subsystem, docB.subsystem, severity, simPct),
			})
		}
		touched = touched[:0]
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Similarity != pairs[j].Similarity {
			return pairs[i].Similarity > pairs[j].Similarity
		}
		if pairs[i].FileA != pairs[j].FileA {
			return pairs[i].FileA < pairs[j].FileA
		}
		return pairs[i].FileB < pairs[j].FileB
	})

	if len(pairs) > limit {
		pairs = pairs[:limit]
	}

	report.Pairs = pairs
	report.DuplicateCount = len(pairs)
	report.DurationMs = time.Since(start).Milliseconds()

	if len(pairs) == 0 {
		report.Summary = fmt.Sprintf(
			"Keine Code-Duplikate ab %d%% Ähnlichkeit gefunden (%d Dateien analysiert).",
			int(math.Round(minSimilarity*100)), report.AnalyzedFiles,
		)
	} else {
		highCount := 0
		for _, p := range pairs {
			if p.Severity == "high" {
				highCount++
			}
		}
		report.Summary = fmt.Sprintf(
			"%d Duplikat-Paare ab %d%% Ähnlichkeit erkannt (%d kritisch/hoch, Top-Paar: %s ↔ %s mit %d%%, %d Dateien analysiert).",
			len(pairs), int(math.Round(minSimilarity*100)), highCount,
			pairs[0].FileA, pairs[0].FileB, pairs[0].SimilarityPct, report.AnalyzedFiles,
		)
	}
	return report
}
