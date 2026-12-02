package codegraph

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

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

var similarityStopKeywords = map[string]bool{
	"import":    true,
	"package":   true,
	"return":    true,
	"func":      true,
	"const":     true,
	"var":       true,
	"let":       true,
	"if":        true,
	"else":      true,
	"for":       true,
	"range":     true,
	"switch":    true,
	"case":      true,
	"default":   true,
	"type":      true,
	"struct":    true,
	"interface": true,
	"export":    true,
	"from":      true,
	"class":     true,
	"public":    true,
	"private":   true,
	"protected": true,
	"readonly":  true,
	"async":     true,
	"await":     true,
	"true":      true,
	"false":     true,
	"nil":       true,
	"null":      true,
	"undefined": true,
	"string":    true,
	"int":       true,
	"bool":      true,
	"error":     true,
	"err":       true,
	"void":      true,
	"number":    true,
	"boolean":   true,
	"this":      true,
	"self":      true,
	"def":       true,
	"fn":        true,
	"pub":       true,
	"use":       true,
	"mod":       true,
}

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

func buildSimilarityCorpus(g *CodeGraphSummary, rootPath string) *similarityCorpus {
	corpus := &similarityCorpus{
		docs: []*similarityDoc{},
	}
	if g == nil || len(g.Nodes) == 0 {
		return corpus
	}

	effectiveRoot := strings.TrimSpace(rootPath)
	if effectiveRoot == "" {
		effectiveRoot = strings.TrimSpace(g.RootPath)
	}
	if effectiveRoot != "" {
		effectiveRoot = filepath.Clean(effectiveRoot)
		if isProtectedCodegraphPath(effectiveRoot) {
			return corpus
		}
	}

	type candidateFile struct {
		node     GraphNode
		slashRel string
		fullPath string
	}
	candidates := make([]candidateFile, 0, len(g.Nodes))
	seen := make(map[string]bool, len(g.Nodes))

	for _, n := range g.Nodes {
		if n.Kind != "file" {
			continue
		}
		relPath := strings.TrimSpace(n.File)
		if relPath == "" {
			relPath = strings.TrimSpace(n.ID)
		}
		if relPath == "" {
			continue
		}
		slashRel := filepath.ToSlash(filepath.Clean(relPath))
		if seen[slashRel] {
			continue
		}
		if config.IsProtectedPath(slashRel) || config.IsProtectedPath(n.ID) {
			continue
		}

		fullPath, ok := similarityResolveDiskPath(effectiveRoot, slashRel)
		if !ok || config.IsProtectedPath(fullPath) {
			continue
		}
		seen[slashRel] = true
		candidates = append(candidates, candidateFile{
			node:     n,
			slashRel: slashRel,
			fullPath: fullPath,
		})
	}

	type preppedFile struct {
		ok            bool
		lineCount     int
		nonEmptyLines int
		stripped      []byte
	}
	prepped := make([]preppedFile, len(candidates))
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(candidates) {
		workers = len(candidates)
	}
	if workers <= 1 {
		for idx, c := range candidates {
			raw, ok := similarityReadSourceFile(c.fullPath)
			if !ok {
				continue
			}
			lc, nel := similarityCountLines(raw)
			prepped[idx] = preppedFile{
				ok:            true,
				lineCount:     lc,
				nonEmptyLines: nel,
				stripped:      similarityStripCommentsForLang(raw, similarityEffectiveLang(c.node.Language, c.slashRel)),
			}
		}
	} else {
		jobs := make(chan int, len(candidates))
		for idx := range candidates {
			jobs <- idx
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					c := candidates[idx]
					raw, ok := similarityReadSourceFile(c.fullPath)
					if !ok {
						continue
					}
					lc, nel := similarityCountLines(raw)
					prepped[idx] = preppedFile{
						ok:            true,
						lineCount:     lc,
						nonEmptyLines: nel,
						stripped:      similarityStripCommentsForLang(raw, similarityEffectiveLang(c.node.Language, c.slashRel)),
					}
				}
			}()
		}
		wg.Wait()
	}

	interner := newSimilarityInterner()
	for idx, c := range candidates {
		p := prepped[idx]
		if !p.ok {
			continue
		}
		doc := similarityExtractFeaturesPrepped(c.node, c.slashRel, p.lineCount, p.nonEmptyLines, p.stripped, interner)
		if len(doc.tfByID) == 0 {
			continue
		}
		corpus.docs = append(corpus.docs, doc)
		for tid := range doc.tfByID {
			interner.df[tid]++
		}
	}

	nDocs := float64(len(corpus.docs))
	if nDocs == 0 {
		return corpus
	}

	// Smoothed IDF: log((N+1)/(df+1)) + 1
	idToIDF := make([]float64, len(interner.df))
	for tid, freq := range interner.df {
		idToIDF[tid] = math.Log((nDocs+1.0)/(float64(freq)+1.0)) + 1.0
	}
	corpus.idToToken = interner.idToToken
	corpus.idToIDF = idToIDF

	// Build sorted dense TF-IDF vectors and L2 norms for fast two-pointer cosine scoring.
	for _, doc := range corpus.docs {
		vec := make([]similarityTermWeight, 0, len(doc.tfByID))
		var sumSq float64
		for tid, count := range doc.tfByID {
			tfWeight := 1.0 + math.Log(float64(count))
			w := tfWeight * idToIDF[tid]
			vec = append(vec, similarityTermWeight{id: tid, w: w})
			sumSq += w * w
		}
		sort.Slice(vec, func(i, j int) bool {
			return vec[i].id < vec[j].id
		})
		doc.vec = vec
		doc.norm = math.Sqrt(sumSq)
		doc.tfByID = nil
	}

	// Deterministic ordering by relative path.
	sort.Slice(corpus.docs, func(i, j int) bool {
		return corpus.docs[i].relPath < corpus.docs[j].relPath
	})

	return corpus
}

func similarityResolveDiskPath(effectiveRoot, slashRel string) (string, bool) {
	nativeRel := filepath.FromSlash(slashRel)
	if filepath.IsAbs(nativeRel) {
		return filepath.Clean(nativeRel), true
	}
	if effectiveRoot == "" {
		return filepath.Clean(nativeRel), true
	}
	fullPath := filepath.Clean(filepath.Join(effectiveRoot, nativeRel))
	relCheck, err := filepath.Rel(effectiveRoot, fullPath)
	if err != nil {
		return "", false
	}
	if relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return fullPath, true
}

func similarityReadSourceFile(fullPath string) ([]byte, bool) {
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > similarityMaxFileBytes {
		return nil, false
	}

	raw, err := io.ReadAll(io.LimitReader(f, similarityMaxFileBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > similarityMaxFileBytes {
		return nil, false
	}
	// Skip binary files (null byte check).
	if bytes.IndexByte(raw, 0) >= 0 {
		return nil, false
	}
	return raw, true
}

func similarityExtractFeatures(node GraphNode, relPath string, raw []byte, interner *similarityInterner) *similarityDoc {
	lineCount, nonEmptyLines := similarityCountLines(raw)
	stripped := similarityStripCommentsForLang(raw, similarityEffectiveLang(node.Language, relPath))
	return similarityExtractFeaturesPrepped(node, relPath, lineCount, nonEmptyLines, stripped, interner)
}

func similarityExtractFeaturesPrepped(node GraphNode, relPath string, lineCount, nonEmptyLines int, stripped []byte, interner *similarityInterner) *similarityDoc {
	tfByID := make(map[uint32]int, 64)
	shingleIDs := make([]uint32, 0, 128)
	totalTokens := 0

	// Single-pass identifier scanner over comment-stripped source.
	n := len(stripped)
	i := 0
	for i < n {
		b := stripped[i]
		if similarityIsASCIIIdentStart(b) {
			start := i
			i++
			for i < n && similarityIsASCIIIdentPart(stripped[i]) {
				i++
			}
			totalTokens += similarityEmitASCIIIdent(stripped[start:i], interner, tfByID, &shingleIDs)
			continue
		}
		if b >= 0x80 {
			r, size := utf8.DecodeRune(stripped[i:])
			if unicode.IsLetter(r) {
				start := i
				i += size
				for i < n {
					if stripped[i] < 0x80 {
						if !similarityIsASCIIIdentPart(stripped[i]) {
							break
						}
						i++
					} else {
						r2, sz2 := utf8.DecodeRune(stripped[i:])
						if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) {
							break
						}
						i += sz2
					}
				}
				totalTokens += similarityEmitUnicodeIdent(string(stripped[start:i]), interner, tfByID, &shingleIDs)
			} else {
				if size <= 0 {
					size = 1
				}
				i += size
			}
			continue
		}
		i++
	}

	var shingles []uint64
	if len(shingleIDs) >= similarityShingleSize {
		shingles = make([]uint64, len(shingleIDs)-similarityShingleSize+1)
		for idx := 0; idx <= len(shingleIDs)-similarityShingleSize; idx++ {
			shingles[idx] = similarityHashShingleIDs(shingleIDs[idx : idx+similarityShingleSize])
		}
		slices.Sort(shingles)
		shingles = slices.Compact(shingles)
	}

	return &similarityDoc{
		nodeID:        node.ID,
		relPath:       relPath,
		subsystem:     node.Subsystem,
		language:      node.Language,
		lineCount:     lineCount,
		nonEmptyLines: nonEmptyLines,
		totalTokens:   totalTokens,
		tfByID:        tfByID,
		shingles:      shingles,
	}
}

// similarityEmitASCIIIdent splits an ASCII identifier by camelCase/PascalCase/acronyms/snake_case
// using stack-allocated lowercase buffers and zero-allocation map interning for known tokens.
func similarityEmitASCIIIdent(ident []byte, interner *similarityInterner, tfByID map[uint32]int, shingleIDs *[]uint32) int {
	start := 0
	end := len(ident)
	for start < end && ident[start] == '_' {
		start++
	}
	for end > start && ident[end-1] == '_' {
		end--
	}
	if start >= end {
		return 0
	}
	trimmed := ident[start:end]

	partCount := 0
	emitted := 0
	var stackBuf [64]byte

	emitPart := func(seg []byte) {
		if len(seg) == 0 {
			return
		}
		partCount++
		if len(seg) < similarityMinTokenLen {
			return
		}
		var lower []byte
		if len(seg) <= len(stackBuf) {
			lower = stackBuf[:len(seg)]
		} else {
			lower = make([]byte, len(seg))
		}
		hasLetter := false
		for k, c := range seg {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
				hasLetter = true
			} else if c >= 'a' && c <= 'z' {
				hasLetter = true
			}
			lower[k] = c
		}
		if !hasLetter || similarityStopKeywords[string(lower)] {
			return
		}
		tid := interner.internBytes(lower)
		tfByID[tid]++
		*shingleIDs = append(*shingleIDs, tid)
		emitted++
	}

	segStart := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c == '_' {
			if segStart < i {
				emitPart(trimmed[segStart:i])
			}
			segStart = i + 1
			continue
		}
		if i > segStart && similarityIsASCIIUpper(c) {
			prev := trimmed[i-1]
			if similarityIsASCIILower(prev) || similarityIsASCIIDigit(prev) {
				emitPart(trimmed[segStart:i])
				segStart = i
			} else if similarityIsASCIIUpper(prev) && i+1 < len(trimmed) && similarityIsASCIILower(trimmed[i+1]) {
				emitPart(trimmed[segStart:i])
				segStart = i
			}
		}
	}
	if segStart < len(trimmed) {
		emitPart(trimmed[segStart:])
	}

	// Emit full lowercased original identifier only when compound (partCount > 1).
	if partCount > 1 && len(trimmed) >= similarityMinTokenLen {
		var orig []byte
		if len(trimmed) <= len(stackBuf) {
			orig = stackBuf[:len(trimmed)]
		} else {
			orig = make([]byte, len(trimmed))
		}
		hasLetter := false
		for k, c := range trimmed {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
				hasLetter = true
			} else if c >= 'a' && c <= 'z' {
				hasLetter = true
			}
			orig[k] = c
		}
		if hasLetter && !similarityStopKeywords[string(orig)] {
			tid := interner.internBytes(orig)
			tfByID[tid]++
			if emitted == 0 {
				*shingleIDs = append(*shingleIDs, tid)
				emitted++
			}
		}
	}

	return emitted
}

func similarityEmitUnicodeIdent(ident string, interner *similarityInterner, tfByID map[uint32]int, shingleIDs *[]uint32) int {
	parts := SplitCodeTokens(ident)
	emitted := 0
	for _, p := range parts {
		if len(p) < similarityMinTokenLen || similarityStopKeywords[p] || !similarityHasLetter(p) {
			continue
		}
		tid := interner.internString(p)
		tfByID[tid]++
		*shingleIDs = append(*shingleIDs, tid)
		emitted++
	}

	orig := strings.Trim(strings.ToLower(ident), "_")
	if len(orig) >= similarityMinTokenLen && !similarityStopKeywords[orig] && similarityHasLetter(orig) {
		if len(parts) != 1 || parts[0] != orig {
			tid := interner.internString(orig)
			tfByID[tid]++
			if emitted == 0 {
				*shingleIDs = append(*shingleIDs, tid)
				emitted++
			}
		}
	}
	return emitted
}

func similarityCountLines(raw []byte) (lineCount int, nonEmptyLines int) {
	if len(raw) == 0 {
		return 0, 0
	}
	hasContentOnLine := false
	for _, b := range raw {
		if b == '\n' {
			lineCount++
			if hasContentOnLine {
				nonEmptyLines++
				hasContentOnLine = false
			}
			continue
		}
		if b != ' ' && b != '\t' && b != '\r' {
			hasContentOnLine = true
		}
	}
	if raw[len(raw)-1] != '\n' {
		lineCount++
		if hasContentOnLine {
			nonEmptyLines++
		}
	}
	return lineCount, nonEmptyLines
}

func similarityEffectiveLang(nodeLang, relPath string) string {
	lang := strings.ToLower(strings.TrimSpace(nodeLang))
	if lang != "" {
		return lang
	}
	switch strings.ToLower(filepath.Ext(relPath)) {
	case ".py":
		return "python"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".ts", ".tsx":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".rs":
		return "rust"
	case ".go":
		return "go"
	case ".c", ".h", ".cc", ".cpp", ".hpp":
		return "c"
	default:
		return ""
	}
}

func similarityUsesHashComments(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "python", "py", "shell", "sh", "bash", "zsh", "yaml", "yml", "toml":
		return true
	default:
		return false
	}
}

// similarityStripComments strips // and /* ... */ comments while respecting string literals.
// For language-aware '#' comment handling (Python/Shell/YAML/TOML only), use similarityStripCommentsForLang.
func similarityStripComments(raw []byte) []byte {
	return similarityStripCommentsForLang(raw, "")
}

// similarityStripCommentsForLang strips language-appropriate comments while respecting string literals
// so JS/TS private fields (`this.#field`), Rust attributes (`#[derive]`), and C/C++ preprocessor
// directives (`#include`) are never truncated as comments.
func similarityStripCommentsForLang(raw []byte, lang string) []byte {
	allowHash := similarityUsesHashComments(lang)
	allowSlash := !allowHash

	out := make([]byte, 0, len(raw))
	n := len(raw)
	i := 0

	const (
		stateCode = iota
		stateDoubleQuote
		stateSingleQuote
		stateBacktick
		stateLineComment
		stateBlockComment
	)
	state := stateCode

	for i < n {
		c := raw[i]
		switch state {
		case stateCode:
			if allowSlash && c == '/' && i+1 < n && raw[i+1] == '/' {
				out = append(out, ' ')
				state = stateLineComment
				i += 2
				continue
			}
			if allowSlash && c == '/' && i+1 < n && raw[i+1] == '*' {
				out = append(out, ' ')
				state = stateBlockComment
				i += 2
				continue
			}
			if allowHash && c == '#' {
				out = append(out, ' ')
				state = stateLineComment
				i++
				continue
			}
			if c == '"' {
				out = append(out, ' ')
				state = stateDoubleQuote
				i++
				continue
			}
			if c == '\'' {
				out = append(out, ' ')
				state = stateSingleQuote
				i++
				continue
			}
			if c == '`' {
				out = append(out, ' ')
				state = stateBacktick
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateDoubleQuote:
			if c == '\\' && i+1 < n {
				out = append(out, ' ')
				i += 2
				continue
			}
			if c == '"' || c == '\n' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateSingleQuote:
			if c == '\\' && i+1 < n {
				out = append(out, ' ')
				i += 2
				continue
			}
			if c == '\'' || c == '\n' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateBacktick:
			if c == '`' {
				out = append(out, ' ')
				state = stateCode
				i++
				continue
			}
			out = append(out, c)
			i++

		case stateLineComment:
			if c == '\n' {
				out = append(out, '\n')
				state = stateCode
			}
			i++

		case stateBlockComment:
			if c == '*' && i+1 < n && raw[i+1] == '/' {
				out = append(out, ' ')
				state = stateCode
				i += 2
				continue
			}
			if c == '\n' {
				out = append(out, '\n')
			}
			i++
		}
	}

	return out
}

// similarityHashShingleIDs computes a 64-bit FNV-1a hash over 5 consecutive interned token IDs.
func similarityHashShingleIDs(ids []uint32) uint64 {
	h := similarityFNVOffset64
	for _, id := range ids {
		h ^= uint64(byte(id))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 8))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 16))
		h *= similarityFNVPrime64
		h ^= uint64(byte(id >> 24))
		h *= similarityFNVPrime64
	}
	return h
}

func similarityIsASCIIIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func similarityIsASCIIIdentPart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func similarityIsASCIIUpper(b byte) bool { return b >= 'A' && b <= 'Z' }
func similarityIsASCIILower(b byte) bool { return b >= 'a' && b <= 'z' }
func similarityIsASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func similarityHasLetter(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
			return true
		}
		if b >= 0x80 {
			for _, r := range s {
				if unicode.IsLetter(r) {
					return true
				}
			}
			return false
		}
	}
	return false
}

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

func similarityResolveTarget(docs []*similarityDoc, rawTarget string) *similarityDoc {
	q := filepath.ToSlash(strings.TrimSpace(rawTarget))
	q = strings.TrimPrefix(q, "./")
	if q == "" {
		return nil
	}
	qLower := strings.ToLower(q)
	qBase := path.Base(q)
	qBaseLower := strings.ToLower(qBase)

	// Tier 1: Exact match on relPath or nodeID (case-sensitive, then case-insensitive).
	for _, d := range docs {
		if d.relPath == q || d.nodeID == q {
			return d
		}
	}
	for _, d := range docs {
		if strings.EqualFold(d.relPath, q) || strings.EqualFold(d.nodeID, q) {
			return d
		}
	}

	// Tier 2: Suffix match (prefers path-boundary "/q", then general suffix; shortest path wins).
	var bestSuffix *similarityDoc
	bestSuffixRank := 99
	for _, d := range docs {
		dLower := strings.ToLower(d.relPath)
		rank := 99
		switch {
		case strings.HasSuffix(d.relPath, "/"+q):
			rank = 0
		case strings.HasSuffix(dLower, "/"+qLower):
			rank = 1
		case strings.HasSuffix(d.relPath, q):
			rank = 2
		case strings.HasSuffix(dLower, qLower):
			rank = 3
		}
		if rank < bestSuffixRank || (rank == bestSuffixRank && bestSuffix != nil && similarityPreferShorterPath(d.relPath, bestSuffix.relPath)) {
			bestSuffix = d
			bestSuffixRank = rank
		}
	}
	if bestSuffix != nil {
		return bestSuffix
	}

	// Tier 3: Basename match (case-sensitive, then case-insensitive).
	var bestBase *similarityDoc
	bestBaseRank := 99
	for _, d := range docs {
		base := path.Base(d.relPath)
		rank := 99
		if base == qBase {
			rank = 0
		} else if strings.ToLower(base) == qBaseLower {
			rank = 1
		}
		if rank < bestBaseRank || (rank == bestBaseRank && bestBase != nil && similarityPreferShorterPath(d.relPath, bestBase.relPath)) {
			bestBase = d
			bestBaseRank = rank
		}
	}
	if bestBase != nil {
		return bestBase
	}

	// Tier 4: Case-insensitive contains match.
	var bestContains *similarityDoc
	for _, d := range docs {
		if strings.Contains(strings.ToLower(d.relPath), qLower) || strings.Contains(strings.ToLower(d.nodeID), qLower) {
			if bestContains == nil || similarityPreferShorterPath(d.relPath, bestContains.relPath) {
				bestContains = d
			}
		}
	}
	return bestContains
}

func similarityPreferShorterPath(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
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
