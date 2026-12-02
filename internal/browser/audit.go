package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	auditDOMWarningThreshold  = 1500
	auditDOMCriticalThreshold = 3000
	auditSlowLoadThresholdMs  = 3000
	auditSlowTTFBThresholdMs  = 800
)

type rawDOMAudit struct {
	URL                         string   `json:"url"`
	Title                       string   `json:"title"`
	Lang                        string   `json:"lang"`
	HasViewport                 bool     `json:"hasViewport"`
	HasMainLandmark             bool     `json:"hasMainLandmark"`
	TTFBMs                      int64    `json:"ttfbMs"`
	DOMContentLoadedMs          int64    `json:"domContentLoadedMs"`
	LoadTimeMs                  int64    `json:"loadTimeMs"`
	DOMNodeCount                int      `json:"domNodeCount"`
	ResourceCount               int      `json:"resourceCount"`
	ImageCount                  int      `json:"imageCount"`
	MissingAltImages            int      `json:"missingAltImages"`
	FirstMissingAltSelector     string   `json:"firstMissingAltSelector"`
	UnlabeledControls           int      `json:"unlabeledControls"`
	FirstUnlabeledControlSel    string   `json:"firstUnlabeledControlSelector"`
	DuplicateIDs                []string `json:"duplicateIds"`
	DuplicateIDCount            int      `json:"duplicateIdCount"`
	FirstDuplicateIDSelector    string   `json:"firstDuplicateIdSelector"`
	HeadingCount                int      `json:"headingCount"`
	H1Count                     int      `json:"h1Count"`
	SecondH1Selector            string   `json:"secondH1Selector"`
	SkippedHeadingCount         int      `json:"skippedHeadingCount"`
	FirstSkippedHeadingSelector string   `json:"firstSkippedHeadingSelector"`
	FirstSkippedHeadingJump     string   `json:"firstSkippedHeadingJump"`
}

const pageAuditJS = `(() => {
	const cssEscape = (v) => {
		if (window.CSS && typeof window.CSS.escape === 'function') return window.CSS.escape(v);
		return String(v).replace(/([!"#$%&'()*+,.\/:;<=>?@[\\\]^` + "`" + `{|}~])/g, '\\$1');
	};
	const norm = (s) => String(s || '').replace(/\s+/g, ' ').trim();
	const isUnique = (sel) => {
		try { return document.querySelectorAll(sel).length === 1; } catch (_) { return false; }
	};
	const attrVal = (v) => String(v).replace(/\\/g, '\\\\').replace(/"/g, '\\"');

	const buildSelector = (el) => {
		if (!el || el.nodeType !== 1) return '';
		const id = el.getAttribute('id');
		if (id) {
			const idSel = '#' + cssEscape(id);
			if (isUnique(idSel)) return idSel;
		}
		const tag = el.tagName.toLowerCase();
		for (const attr of ['data-testid', 'data-cy', 'data-test', 'name', 'aria-label', 'placeholder']) {
			const val = el.getAttribute(attr);
			if (val && val.length <= 80) {
				const s = tag + '[' + attr + '="' + attrVal(val) + '"]';
				if (isUnique(s)) return s;
			}
		}
		const parts = [];
		let cur = el;
		while (cur && cur.nodeType === 1 && cur.tagName !== 'HTML') {
			const curId = cur.getAttribute('id');
			if (curId) {
				const idSel = '#' + cssEscape(curId);
				if (isUnique(idSel)) {
					parts.unshift(idSel);
					break;
				}
			}
			const curTag = cur.tagName.toLowerCase();
			let idx = 1;
			let sib = cur.previousElementSibling;
			while (sib) {
				if (sib.tagName === cur.tagName) idx++;
				sib = sib.previousElementSibling;
			}
			parts.unshift(curTag + ':nth-of-type(' + idx + ')');
			const candidate = parts.join(' > ');
			if (isUnique(candidate)) return candidate;
			cur = cur.parentElement;
		}
		return parts.join(' > ') || tag;
	};

	const getLabelledByText = (el) => {
		const raw = norm(el.getAttribute('aria-labelledby'));
		if (!raw) return '';
		return raw.split(/\s+/)
			.map((id) => {
				const ref = document.getElementById(id);
				return ref ? norm(ref.innerText || ref.textContent) : '';
			})
			.filter(Boolean)
			.join(' ')
			.trim();
	};

	const hasAssociatedLabel = (el) => {
		if (el.labels && el.labels.length > 0) {
			for (const lbl of el.labels) {
				if (norm(lbl.innerText || lbl.textContent) !== '') return true;
			}
		}
		const id = el.getAttribute('id');
		if (id) {
			for (const lbl of document.querySelectorAll('label[for]')) {
				if (lbl.getAttribute('for') === id && norm(lbl.innerText || lbl.textContent) !== '') {
					return true;
				}
			}
		}
		const wrapping = typeof el.closest === 'function' ? el.closest('label') : null;
		if (wrapping) {
			const clone = wrapping.cloneNode(true);
			for (const ctrl of clone.querySelectorAll('input, select, textarea, button')) {
				ctrl.remove();
			}
			if (norm(clone.textContent) !== '') return true;
		}
		return false;
	};

	const isHidden = (el) => {
		let cur = el;
		while (cur && cur.nodeType === 1) {
			if (cur.hasAttribute('hidden') || cur.getAttribute('aria-hidden') === 'true') return true;
			const st = window.getComputedStyle(cur);
			if (st && (st.display === 'none' || st.visibility === 'hidden')) return true;
			cur = cur.parentElement;
		}
		return false;
	};

	const hasAccessibleName = (el) => {
		if (norm(el.getAttribute('aria-label')) !== '') return true;
		if (getLabelledByText(el) !== '') return true;
		if (norm(el.getAttribute('title')) !== '') return true;

		const tag = el.tagName.toLowerCase();
		if (tag === 'button') {
			if (norm(el.innerText || el.textContent) !== '') return true;
			const labeledChild = el.querySelector('img[alt], [aria-label], svg title');
			if (labeledChild) {
				const alt = norm(labeledChild.getAttribute && labeledChild.getAttribute('alt'));
				const al = norm(labeledChild.getAttribute && labeledChild.getAttribute('aria-label'));
				const titleText = labeledChild.tagName && labeledChild.tagName.toLowerCase() === 'title'
					? norm(labeledChild.textContent)
					: '';
				if (alt !== '' || al !== '' || titleText !== '') return true;
			}
			return false;
		}

		if (tag === 'input' && (el.getAttribute('type') || '').toLowerCase() === 'image' && norm(el.getAttribute('alt')) !== '') {
			return true;
		}
		if (hasAssociatedLabel(el)) return true;
		return false;
	};

	// Performance timings
	let ttfbMs = 0;
	let domContentLoadedMs = 0;
	let loadTimeMs = 0;
	let resourceCount = 0;
	try {
		if (window.performance && typeof window.performance.getEntriesByType === 'function') {
			const navEntries = window.performance.getEntriesByType('navigation');
			const nav = navEntries && navEntries.length > 0 ? navEntries[0] : null;
			if (nav) {
				const startTime = Number(nav.startTime || 0);
				const reqStart = Number(nav.requestStart || nav.fetchStart || startTime);
				const respStart = Number(nav.responseStart || 0);
				if (respStart > 0 && respStart >= reqStart) {
					ttfbMs = Math.max(0, Math.round(respStart - reqStart));
				}
				const dclEnd = Number(nav.domContentLoadedEventEnd || nav.domInteractive || 0);
				if (dclEnd > 0) {
					domContentLoadedMs = Math.max(0, Math.round(dclEnd - startTime));
				}
				const loadEnd = Number(nav.loadEventEnd || nav.duration || 0);
				if (loadEnd > 0) {
					loadTimeMs = Math.max(0, Math.round(loadEnd - startTime));
				}
			}
			const resEntries = window.performance.getEntriesByType('resource');
			if (resEntries) {
				resourceCount = resEntries.length;
			}
		}
	} catch (_) {}

	// Document metadata
	const lang = norm(document.documentElement ? document.documentElement.getAttribute('lang') : '');
	const title = norm(document.title);
	let hasViewport = false;
	try {
		hasViewport = Boolean(document.querySelector('meta[name="viewport" i]'));
	} catch (_) {
		hasViewport = Boolean(document.querySelector('meta[name="viewport"]'));
	}
	const hasMainLandmark = Boolean(document.querySelector('main, [role="main"]'));
	const domNodeCount = document.getElementsByTagName('*').length;

	// Headings
	const headings = document.querySelectorAll('h1, h2, h3, h4, h5, h6');
	let h1Count = 0;
	let secondH1Selector = '';
	let skippedHeadingCount = 0;
	let firstSkippedHeadingSelector = '';
	let firstSkippedHeadingJump = '';
	let prevLevel = 0;
	for (const h of headings) {
		const level = parseInt(h.tagName.slice(1), 10);
		if (level === 1) {
			h1Count++;
			if (h1Count === 2) {
				secondH1Selector = buildSelector(h);
			}
		}
		if (prevLevel > 0 && level > prevLevel + 1) {
			skippedHeadingCount++;
			if (!firstSkippedHeadingSelector) {
				firstSkippedHeadingSelector = buildSelector(h);
				firstSkippedHeadingJump = 'h' + prevLevel + ' -> h' + level;
			}
		}
		prevLevel = level;
	}

	// Visible images without non-empty alt
	const images = document.querySelectorAll('img');
	let missingAltImages = 0;
	let firstMissingAltSelector = '';
	for (const img of images) {
		if (isHidden(img)) {
			continue;
		}
		const role = norm(img.getAttribute('role')).toLowerCase();
		if (role === 'presentation' || role === 'none') {
			continue;
		}
		if (!img.hasAttribute('alt') || norm(img.getAttribute('alt')) === '') {
			missingAltImages++;
			if (!firstMissingAltSelector) {
				firstMissingAltSelector = buildSelector(img);
			}
		}
	}

	// Visible interactive controls without accessible name
	const controls = document.querySelectorAll('button, input, select, textarea');
	let unlabeledControls = 0;
	let firstUnlabeledControlSelector = '';
	for (const ctrl of controls) {
		if (isHidden(ctrl)) {
			continue;
		}
		const tag = ctrl.tagName.toLowerCase();
		if (tag === 'input') {
			const inputType = norm(ctrl.getAttribute('type')).toLowerCase();
			if (inputType === 'hidden' || inputType === 'submit' || inputType === 'button') {
				continue;
			}
		}
		if (!hasAccessibleName(ctrl)) {
			unlabeledControls++;
			if (!firstUnlabeledControlSelector) {
				firstUnlabeledControlSelector = buildSelector(ctrl);
			}
		}
	}

	// Duplicate non-empty IDs
	const idCounts = Object.create(null);
	const duplicateIds = [];
	const seenDuplicateIds = Object.create(null);
	let firstDuplicateIdSelector = '';
	for (const el of document.querySelectorAll('[id]')) {
		const id = norm(el.getAttribute('id'));
		if (!id) continue;
		idCounts[id] = (idCounts[id] || 0) + 1;
		if (idCounts[id] === 2 && !seenDuplicateIds[id]) {
			seenDuplicateIds[id] = true;
			duplicateIds.push(id);
			if (!firstDuplicateIdSelector) {
				firstDuplicateIdSelector = '#' + cssEscape(id);
			}
		}
	}

	return JSON.stringify({
		url: location.href || '',
		title,
		lang,
		hasViewport,
		hasMainLandmark,
		ttfbMs,
		domContentLoadedMs,
		loadTimeMs,
		domNodeCount,
		resourceCount,
		imageCount: images.length,
		missingAltImages,
		firstMissingAltSelector,
		unlabeledControls,
		firstUnlabeledControlSelector,
		duplicateIds: duplicateIds.slice(0, 10),
		duplicateIdCount: duplicateIds.length,
		firstDuplicateIdSelector,
		headingCount: headings.length,
		h1Count,
		secondH1Selector,
		skippedHeadingCount,
		firstSkippedHeadingSelector,
		firstSkippedHeadingJump
	});
})()`

// AuditPage performs a Lighthouse-inspired live Accessibility, Performance, and DOM Hygiene audit.
// When targetURL is non-empty, it navigates to targetURL first; otherwise it audits the currently loaded page.
func (m *Manager) AuditPage(ctx context.Context, targetURL string) (PageAuditReport, error) {
	if m == nil {
		return PageAuditReport{}, errors.New("browser manager is nil")
	}

	m.runMu.Lock()
	defer m.runMu.Unlock()

	startedAt := time.Now()
	trimmedURL := strings.TrimSpace(targetURL)
	if trimmedURL != "" {
		if _, err := m.Navigate(ctx, trimmedURL); err != nil {
			return PageAuditReport{}, fmt.Errorf("audit navigate failed: %w", err)
		}
	} else {
		st := m.Status()
		cur := strings.TrimSpace(st.CurrentURL)
		if !st.Running || cur == "" || strings.EqualFold(cur, "about:blank") {
			return PageAuditReport{}, errors.New("keine geladene Seite zum Auditieren vorhanden; bitte targetURL angeben oder zuerst navigieren")
		}
	}

	val, err := m.Eval(ctx, pageAuditJS)
	if err != nil {
		return PageAuditReport{}, fmt.Errorf("audit evaluation failed: %w", err)
	}

	var payload []byte
	switch v := val.(type) {
	case string:
		payload = []byte(v)
	default:
		payload, err = json.Marshal(v)
		if err != nil {
			return PageAuditReport{}, fmt.Errorf("marshal audit evaluation result: %w", err)
		}
	}

	var raw rawDOMAudit
	if err := json.Unmarshal(payload, &raw); err != nil {
		return PageAuditReport{}, fmt.Errorf("unmarshal audit evaluation result: %w", err)
	}

	if raw.URL == "" {
		raw.URL = trimmedURL
	}
	if raw.URL != "" {
		m.stateMu.Lock()
		m.currentURL = raw.URL
		m.title = raw.Title
		m.stateMu.Unlock()
	}

	m.waitPendingErrorBodies(ctx, 500*time.Millisecond)

	consoleErrs := make([]ConsoleEntry, 0)
	for _, entry := range m.ConsoleLogs() {
		if entry.Level == "error" {
			consoleErrs = append(consoleErrs, entry)
		}
	}
	netErrs := m.NetworkErrors()

	report := evaluatePageAudit(raw, consoleErrs, netErrs, time.Now().UTC(), time.Since(startedAt).Milliseconds())
	return report, nil
}

func evaluatePageAudit(
	raw rawDOMAudit,
	consoleErrs []ConsoleEntry,
	netErrs []NetworkError,
	auditedAt time.Time,
	durationMs int64,
) PageAuditReport {
	a11yScore := 100
	perfScore := 100
	hygieneScore := 100
	findings := make([]AuditFinding, 0)

	// --- Accessibility & Document Metadata checks ---

	if strings.TrimSpace(raw.Lang) == "" {
		a11yScore -= 8
		findings = append(findings, AuditFinding{
			ID:       "a11y-missing-lang",
			Category: "a11y",
			Severity: "warning",
			Title:    "Fehlendes lang-Attribut auf <html>",
			Detail:   "Das Wurzelelement <html> besitzt kein gültiges lang-Attribut (z. B. lang=\"de\"). Screenreader können die Aussprache sonst nicht zuverlässig bestimmen.",
			Selector: "html",
		})
	}

	if strings.TrimSpace(raw.Title) == "" {
		a11yScore -= 8
		findings = append(findings, AuditFinding{
			ID:       "seo-missing-title",
			Category: "seo",
			Severity: "warning",
			Title:    "Fehlender oder leerer Seitentitel (<title>)",
			Detail:   "Das Dokument hat keinen aussagekräftigen <title>. Ein präziser Titel ist wichtig für Barrierefreiheit (WCAG 2.4.2), Browser-Tabs und SEO.",
			Selector: "head > title",
		})
	}

	switch {
	case raw.H1Count == 0:
		a11yScore -= 10
		findings = append(findings, AuditFinding{
			ID:       "a11y-missing-h1",
			Category: "a11y",
			Severity: "warning",
			Title:    "Keine Hauptüberschrift (<h1>) gefunden",
			Detail:   "Die Seite enthält kein <h1>-Element. Jede Seite sollte genau eine primäre Hauptüberschrift besitzen.",
			Selector: "body",
		})
	case raw.H1Count > 1:
		a11yScore -= 3
		findings = append(findings, AuditFinding{
			ID:       "a11y-multiple-h1",
			Category: "a11y",
			Severity: "info",
			Title:    fmt.Sprintf("Mehrere <h1>-Überschriften (%d)", raw.H1Count),
			Detail:   fmt.Sprintf("Es wurden %d <h1>-Elemente gefunden. Für eine klare Dokumenthierarchie sollte idealerweise nur eine <h1> verwendet werden.", raw.H1Count),
			Selector: raw.SecondH1Selector,
			Count:    raw.H1Count,
		})
	}

	if raw.SkippedHeadingCount > 0 {
		a11yScore -= 4
		jumpInfo := ""
		if raw.FirstSkippedHeadingJump != "" {
			jumpInfo = fmt.Sprintf(" (z. B. %s)", raw.FirstSkippedHeadingJump)
		}
		findings = append(findings, AuditFinding{
			ID:       "a11y-skipped-heading",
			Category: "a11y",
			Severity: "info",
			Title:    fmt.Sprintf("Übersprungene Überschriftenebenen (%d)", raw.SkippedHeadingCount),
			Detail:   fmt.Sprintf("Die Überschriften-Hierarchie überspringt %d-mal mindestens eine Ebene%s.", raw.SkippedHeadingCount, jumpInfo),
			Selector: raw.FirstSkippedHeadingSelector,
			Count:    raw.SkippedHeadingCount,
		})
	}

	if raw.MissingAltImages > 0 {
		penalty := 20 + min(raw.MissingAltImages-1, 5)*3
		a11yScore -= penalty
		findings = append(findings, AuditFinding{
			ID:       "a11y-missing-alt",
			Category: "a11y",
			Severity: "critical",
			Title:    fmt.Sprintf("Bilder ohne Alternativtext (%d)", raw.MissingAltImages),
			Detail:   fmt.Sprintf("%d von %d <img>-Elementen haben kein nicht-leeres alt-Attribut.", raw.MissingAltImages, raw.ImageCount),
			Selector: raw.FirstMissingAltSelector,
			Count:    raw.MissingAltImages,
		})
	}

	if raw.UnlabeledControls > 0 {
		penalty := 20 + min(raw.UnlabeledControls-1, 5)*3
		a11yScore -= penalty
		findings = append(findings, AuditFinding{
			ID:       "a11y-unlabeled-controls",
			Category: "a11y",
			Severity: "critical",
			Title:    fmt.Sprintf("Interaktive Elemente ohne zugänglichen Namen (%d)", raw.UnlabeledControls),
			Detail:   fmt.Sprintf("%d Bedienelemente (button, input, select, textarea) besitzen weder sichtbaren Text noch aria-label, aria-labelledby, title oder ein verknüpftes <label>.", raw.UnlabeledControls),
			Selector: raw.FirstUnlabeledControlSel,
			Count:    raw.UnlabeledControls,
		})
	}

	if !raw.HasMainLandmark {
		a11yScore -= 8
		findings = append(findings, AuditFinding{
			ID:       "a11y-missing-main",
			Category: "a11y",
			Severity: "warning",
			Title:    "Fehlender <main>-Landmark-Bereich",
			Detail:   "Die Seite besitzt weder ein <main>-Element noch [role=\"main\"]. Landmarks erleichtern Tastatur- und Screenreader-Navigation.",
			Selector: "body",
		})
	}

	dupCount := raw.DuplicateIDCount
	if dupCount == 0 && len(raw.DuplicateIDs) > 0 {
		dupCount = len(raw.DuplicateIDs)
	}
	if dupCount > 0 {
		hygieneScore -= 10 + min(dupCount-1, 5)*2
		sampleIDs := ""
		if len(raw.DuplicateIDs) > 0 {
			limit := min(len(raw.DuplicateIDs), 5)
			sampleIDs = fmt.Sprintf(" (Beispiele: %s)", strings.Join(raw.DuplicateIDs[:limit], ", "))
		}
		sel := raw.FirstDuplicateIDSelector
		if sel == "" && len(raw.DuplicateIDs) > 0 {
			sel = "#" + raw.DuplicateIDs[0]
		}
		findings = append(findings, AuditFinding{
			ID:       "hygiene-duplicate-ids",
			Category: "hygiene",
			Severity: "warning",
			Title:    fmt.Sprintf("Doppelte HTML-IDs im DOM (%d)", dupCount),
			Detail:   fmt.Sprintf("Es wurden %d mehrfach vergebene id-Attribute gefunden%s. Doppelte IDs brechen Label-Verknüpfungen, ARIA-Referenzen und Selektoren.", dupCount, sampleIDs),
			Selector: sel,
			Count:    dupCount,
		})
	}

	// --- Hygiene & Runtime checks ---

	if len(consoleErrs) > 0 {
		hygieneScore -= 30 + min(len(consoleErrs)-1, 4)*5
		samples := make([]string, 0, min(len(consoleErrs), 3))
		for i := 0; i < len(consoleErrs) && i < 3; i++ {
			txt := strings.TrimSpace(consoleErrs[i].Text)
			if txt != "" {
				samples = append(samples, txt)
			}
		}
		detail := fmt.Sprintf("%d JavaScript- oder Konsolenfehler während des Seitenaufrufs erkannt.", len(consoleErrs))
		if len(samples) > 0 {
			detail += " Beispiele: " + strings.Join(samples, " | ")
		}
		findings = append(findings, AuditFinding{
			ID:       "hygiene-console-errors",
			Category: "hygiene",
			Severity: "critical",
			Title:    fmt.Sprintf("Konsolenfehler erkannt (%d)", len(consoleErrs)),
			Detail:   detail,
			Count:    len(consoleErrs),
		})
	}

	if len(netErrs) > 0 {
		hygieneScore -= 30 + min(len(netErrs)-1, 4)*5
		samples := make([]string, 0, min(len(netErrs), 3))
		for i := 0; i < len(netErrs) && i < 3; i++ {
			ne := netErrs[i]
			if ne.Status > 0 {
				samples = append(samples, fmt.Sprintf("HTTP %d %s", ne.Status, ne.URL))
			} else {
				samples = append(samples, fmt.Sprintf("%s (%s)", ne.URL, ne.ErrorText))
			}
		}
		detail := fmt.Sprintf("%d fehlgeschlagene Netzwerkanfragen oder HTTP-4xx/5xx-Antworten erkannt.", len(netErrs))
		if len(samples) > 0 {
			detail += " Beispiele: " + strings.Join(samples, " | ")
		}
		findings = append(findings, AuditFinding{
			ID:       "hygiene-network-errors",
			Category: "hygiene",
			Severity: "critical",
			Title:    fmt.Sprintf("Netzwerkfehler erkannt (%d)", len(netErrs)),
			Detail:   detail,
			Count:    len(netErrs),
		})
	}

	if !raw.HasViewport {
		hygieneScore -= 12
		findings = append(findings, AuditFinding{
			ID:       "hygiene-missing-viewport",
			Category: "hygiene",
			Severity: "warning",
			Title:    "Fehlendes <meta name=\"viewport\">-Tag",
			Detail:   "Im <head> fehlt ein Viewport-Meta-Tag für korrektes Responsive-Rendering auf Mobilgeräten.",
			Selector: "head",
		})
	}

	// --- Performance checks ---

	switch {
	case raw.DOMNodeCount > auditDOMCriticalThreshold:
		perfScore -= 35
		findings = append(findings, AuditFinding{
			ID:       "perf-excessive-dom",
			Category: "performance",
			Severity: "critical",
			Title:    fmt.Sprintf("Extrem großer DOM-Baum (%d Knoten)", raw.DOMNodeCount),
			Detail:   fmt.Sprintf("Die Seite rendert %d DOM-Knoten (Schwellenwert: > %d). Das verlangsamt Layout, Style-Berechnung und Interaktivität erheblich.", raw.DOMNodeCount, auditDOMCriticalThreshold),
			Count:    raw.DOMNodeCount,
		})
	case raw.DOMNodeCount > auditDOMWarningThreshold:
		perfScore -= 15
		findings = append(findings, AuditFinding{
			ID:       "perf-large-dom",
			Category: "performance",
			Severity: "warning",
			Title:    fmt.Sprintf("Großer DOM-Baum (%d Knoten)", raw.DOMNodeCount),
			Detail:   fmt.Sprintf("Die Seite enthält %d DOM-Knoten (Empfehlung: <= %d). Prüfe Virtualisierung oder schlankere Komponenten.", raw.DOMNodeCount, auditDOMWarningThreshold),
			Count:    raw.DOMNodeCount,
		})
	}

	if raw.LoadTimeMs > auditSlowLoadThresholdMs {
		perfScore -= 25
		findings = append(findings, AuditFinding{
			ID:       "perf-slow-load",
			Category: "performance",
			Severity: "warning",
			Title:    fmt.Sprintf("Langsame Seitenladezeit (%d ms)", raw.LoadTimeMs),
			Detail:   fmt.Sprintf("Das Load-Event dauerte %d ms (Schwellenwert: > %d ms). Optimiere Bundle-Größen, Bilder und blockierende Skripte.", raw.LoadTimeMs, auditSlowLoadThresholdMs),
		})
	}

	if raw.TTFBMs > auditSlowTTFBThresholdMs {
		perfScore -= 15
		findings = append(findings, AuditFinding{
			ID:       "perf-slow-ttfb",
			Category: "performance",
			Severity: "warning",
			Title:    fmt.Sprintf("Hohe Server-Antwortzeit / TTFB (%d ms)", raw.TTFBMs),
			Detail:   fmt.Sprintf("Die Time-To-First-Byte betrug %d ms (Schwellenwert: > %d ms). Prüfe Backend-Latenz, Caching und Datenbankabfragen.", raw.TTFBMs, auditSlowTTFBThresholdMs),
		})
	}

	a11yScore = clampAuditScore(a11yScore)
	perfScore = clampAuditScore(perfScore)
	hygieneScore = clampAuditScore(hygieneScore)
	overallScore := computeOverallAuditScore(a11yScore, perfScore, hygieneScore)
	grade := auditScoreToGrade(overallScore)

	sort.SliceStable(findings, func(i, j int) bool {
		return severityRank(findings[i].Severity) < severityRank(findings[j].Severity)
	})

	critCount, warnCount, infoCount := 0, 0, 0
	for _, f := range findings {
		switch f.Severity {
		case "critical":
			critCount++
		case "warning":
			warnCount++
		default:
			infoCount++
		}
	}

	summary := fmt.Sprintf(
		"Note %s (%d/100) – Keine Auffälligkeiten gefunden (A11y %d, Perf %d, Hygiene %d).",
		grade, overallScore, a11yScore, perfScore, hygieneScore,
	)
	if len(findings) > 0 {
		summary = fmt.Sprintf(
			"Note %s (%d/100) – %d kritisch, %d Warnungen, %d Hinweise (A11y %d, Perf %d, Hygiene %d).",
			grade, overallScore, critCount, warnCount, infoCount, a11yScore, perfScore, hygieneScore,
		)
	}

	return PageAuditReport{
		URL:          raw.URL,
		Title:        raw.Title,
		Lang:         raw.Lang,
		HasViewport:  raw.HasViewport,
		AuditedAt:    auditedAt,
		DurationMs:   durationMs,
		OverallScore: overallScore,
		A11yScore:    a11yScore,
		PerfScore:    perfScore,
		HygieneScore: hygieneScore,
		Grade:        grade,
		Metrics: AuditMetrics{
			TTFBMs:             raw.TTFBMs,
			DOMContentLoadedMs: raw.DOMContentLoadedMs,
			LoadTimeMs:         raw.LoadTimeMs,
			DOMNodeCount:       raw.DOMNodeCount,
			ResourceCount:      raw.ResourceCount,
			ImageCount:         raw.ImageCount,
			MissingAltImages:   raw.MissingAltImages,
			UnlabeledControls:  raw.UnlabeledControls,
			DuplicateIDCount:   dupCount,
			HeadingCount:       raw.HeadingCount,
			H1Count:            raw.H1Count,
			ConsoleErrors:      len(consoleErrs),
			NetworkErrors:      len(netErrs),
		},
		Findings: findings,
		Summary:  summary,
	}
}

func clampAuditScore(score int) int {
	if score < 0 {
		return 0
	}
	if score > 100 {
		return 100
	}
	return score
}

func computeOverallAuditScore(a11y, perf, hygiene int) int {
	weighted := float64(clampAuditScore(a11y))*0.40 +
		float64(clampAuditScore(perf))*0.25 +
		float64(clampAuditScore(hygiene))*0.35
	return clampAuditScore(int(math.Round(weighted)))
}

func auditScoreToGrade(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}

func severityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

// BuildAuditFixPrompt creates a focused German fix prompt for an autonomous QA/frontend agent
// based on a PageAuditReport and an optional user focus area.
func BuildAuditFixPrompt(report PageAuditReport, focus string) string {
	var sb strings.Builder

	urlLabel := strings.TrimSpace(report.URL)
	if urlLabel == "" {
		urlLabel = "(aktuelle Seite)"
	}
	grade := strings.TrimSpace(report.Grade)
	if grade == "" {
		grade = auditScoreToGrade(report.OverallScore)
	}

	sb.WriteString("Du bist ein autonomer **QA- & Frontend-Fix-Agent** von Zenit Ops.\n")
	sb.WriteString("Behebe die Befunde aus dem Live-Browser-Audit gezielt, sauber und minimalinvasiv im Quellcode.\n\n")

	sb.WriteString("### Audit-Überblick\n")
	sb.WriteString(fmt.Sprintf("- **Geprüfte URL:** %s\n", urlLabel))
	if t := strings.TrimSpace(report.Title); t != "" {
		sb.WriteString(fmt.Sprintf("- **Seitentitel:** %s\n", t))
	}
	sb.WriteString(fmt.Sprintf(
		"- **Gesamt-Score:** %d/100 (Note **%s**) — Accessibility: %d/100 | Performance: %d/100 | Hygiene: %d/100\n",
		report.OverallScore, grade, report.A11yScore, report.PerfScore, report.HygieneScore,
	))
	sb.WriteString(fmt.Sprintf(
		"- **Metriken:** TTFB %d ms | DCL %d ms | Load %d ms | DOM-Knoten %d | Konsolenfehler %d | Netzwerkfehler %d\n",
		report.Metrics.TTFBMs, report.Metrics.DOMContentLoadedMs, report.Metrics.LoadTimeMs,
		report.Metrics.DOMNodeCount, report.Metrics.ConsoleErrors, report.Metrics.NetworkErrors,
	))
	if f := strings.TrimSpace(focus); f != "" {
		sb.WriteString(fmt.Sprintf("- **Zusätzlicher Fokus:** %s\n", f))
	}

	criticalFindings := make([]AuditFinding, 0)
	warningFindings := make([]AuditFinding, 0)
	infoFindings := make([]AuditFinding, 0)
	for _, f := range report.Findings {
		switch strings.ToLower(strings.TrimSpace(f.Severity)) {
		case "critical":
			criticalFindings = append(criticalFindings, f)
		case "warning":
			warningFindings = append(warningFindings, f)
		default:
			infoFindings = append(infoFindings, f)
		}
	}

	sb.WriteString("\n### Zu behebende Befunde\n")
	if len(criticalFindings) == 0 && len(warningFindings) == 0 {
		sb.WriteString("Keine kritischen Fehler oder Warnungen gefunden.")
		if len(infoFindings) > 0 {
			sb.WriteString(fmt.Sprintf(" Es liegen lediglich %d optionale Hinweise vor.\n", len(infoFindings)))
		} else {
			sb.WriteString("\n")
		}
	} else {
		writeFinding := func(label string, f AuditFinding) {
			sb.WriteString(fmt.Sprintf("- **[%s] (%s) %s**: %s", label, f.Category, f.Title, f.Detail))
			if sel := strings.TrimSpace(f.Selector); sel != "" {
				sb.WriteString(fmt.Sprintf(" — Selektor: `%s`", sel))
			}
			if f.Count > 0 {
				sb.WriteString(fmt.Sprintf(" (Anzahl: %d)", f.Count))
			}
			sb.WriteString("\n")
		}
		for _, f := range criticalFindings {
			writeFinding("KRITISCH", f)
		}
		for _, f := range warningFindings {
			writeFinding("WARNUNG", f)
		}
	}

	if len(infoFindings) > 0 {
		sb.WriteString("\n### Weitere Hinweise (optional)\n")
		for _, f := range infoFindings {
			sb.WriteString(fmt.Sprintf("- **[INFO] (%s) %s**: %s", f.Category, f.Title, f.Detail))
			if sel := strings.TrimSpace(f.Selector); sel != "" {
				sb.WriteString(fmt.Sprintf(" — Selektor: `%s`", sel))
			}
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n### Vorgehensweise & strikte Regeln\n")
	sb.WriteString("1. **Kontext zuerst prüfen**: Lies `.zenit-graph/GRAPH_REPORT.md` (falls im Workspace vorhanden), um die betroffenen Komponenten, Templates und Abhängigkeiten zielgerichtet zu finden.\n")
	sb.WriteString("2. **Ursachen sauber beheben**: Korrigiere alle kritischen Befunde zuerst, danach die Warnungen. Achte auf valide Semantik, zugängliche Labels/Alt-Texte, eindeutige IDs sowie fehlerfreie Konsole und Netzwerkanfragen.\n")
	sb.WriteString("3. **Re-Audit zur Verifikation**: Führe nach deinen Änderungen zwingend erneut `zenit_browser_audit` auf derselben URL aus, um zu bestätigen, dass alle kritischen Befunde behoben sind und sich der Score verbessert hat.\n")
	sb.WriteString("4. **Striktes Änderungsverbot**: Modifiziere **NIEMALS** Dateien im Verzeichnis `.claude/` oder die Datei `CLAUDE.md`.\n")

	return sb.String()
}
