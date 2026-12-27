package codegraph

import (
	"bytes"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
