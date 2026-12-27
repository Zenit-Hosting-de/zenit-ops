import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CodeFilePreview, CodeSearchMatch, LayerConfig } from '../../core/models';
import type { MatchEditRequest, PreviewOpenRequest } from './code-explorer-search-tab.component';
import { CodeExplorerSearchTabComponent } from './code-explorer-search-tab.component';
import type { ExtendedCodeFilePreview } from './code-explorer-ui.util';
import { PREVIEW_PAGE_SIZE, matchKey, previewKey } from './code-explorer-ui.util';

interface SearchTabInputs {
  workspaceName: string;
  layers: readonly LayerConfig[];
  searchQuery: string;
  selectedLayer: string;
  searchPathGlob: string;
  searchRegex: boolean;
  searchCaseSensitive: boolean;
  searching: boolean;
  searchPerformed: boolean;
  lastSearchQuery: string;
  lastSearchRegex: boolean;
  lastSearchCaseSensitive: boolean;
  lastSearchPathGlob: string;
  searchError: string;
  matches: readonly CodeSearchMatch[];
  dispatchingKey: string;
  preview: ExtendedCodeFilePreview | null;
  previewStartLine: number;
  previewLayerLabel: string;
  previewHighlightLine: number | null;
  previewRangeLabel: string;
  formattedPreviewContent: string;
  previewError: string;
  loadingPreviewKey: string;
  loadingPreviewPage: boolean;
  sendingPreviewToAgent: boolean;
}

const SAMPLE_LAYERS: readonly LayerConfig[] = [
  {
    id: 'backend-api',
    name: 'Backend API',
    role: 'backend',
    path: '/repo/backend',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
  {
    id: 'docs-site',
    name: 'Docs',
    path: '/repo/docs',
    triggers: [],
    canRequest: [],
    requireApproval: false,
    maxHops: 2,
  },
];

const SAMPLE_MATCHES: readonly CodeSearchMatch[] = [
  {
    layerId: 'backend-api',
    layerName: 'Backend API',
    repoPath: '/repo/backend',
    file: 'internal/runner.go',
    line: 42,
    text: 'func runLayerJob(ctx context.Context) error {',
  },
  {
    layerId: 'frontend-ui',
    layerName: '',
    repoPath: '/repo/frontend',
    file: 'src/app/search.ts',
    line: 18,
    text: 'export function runSearch(): void {}',
  },
  {
    layerId: 'worker-daemon',
    layerName: 'Daemon',
    repoPath: '/repo/daemon',
    file: 'cmd/worker.go',
    line: 7,
    text: '// worker loop',
  },
  {
    layerId: '',
    layerName: '',
    repoPath: '/repo/root',
    file: 'README.md',
    line: 1,
    text: 'Zenit Ops',
  },
];

function makePreview(overrides: Partial<ExtendedCodeFilePreview> = {}): ExtendedCodeFilePreview {
  return {
    layerId: 'backend-api',
    file: 'internal/runner.go',
    content: 'package internal\nfunc runLayerJob() {}\n',
    lines: 2,
    truncated: false,
    startLine: 1,
    totalLines: 2,
    ...overrides,
  };
}

function defaultInputs(): SearchTabInputs {
  return {
    workspaceName: 'Zenit Ops',
    layers: SAMPLE_LAYERS,
    searchQuery: '',
    selectedLayer: '',
    searchPathGlob: '',
    searchRegex: false,
    searchCaseSensitive: false,
    searching: false,
    searchPerformed: false,
    lastSearchQuery: '',
    lastSearchRegex: false,
    lastSearchCaseSensitive: false,
    lastSearchPathGlob: '',
    searchError: '',
    matches: [],
    dispatchingKey: '',
    preview: null,
    previewStartLine: 1,
    previewLayerLabel: '',
    previewHighlightLine: null,
    previewRangeLabel: '',
    formattedPreviewContent: '',
    previewError: '',
    loadingPreviewKey: '',
    loadingPreviewPage: false,
    sendingPreviewToAgent: false,
  };
}

function findButtonsByText(root: ParentNode, label: string): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button')).filter((btn) =>
    (btn.textContent ?? '').includes(label),
  );
}

function requireButtonByText(root: ParentNode, label: string): HTMLButtonElement {
  const match = findButtonsByText(root, label)[0];
  expect(match, `button containing "${label}"`).toBeDefined();
  if (!match) {
    throw new Error(`Expected button containing "${label}" to exist`);
  }
  return match;
}

function requireElement<T extends Element>(root: ParentNode, selector: string): T {
  const el = root.querySelector<T>(selector);
  expect(el, selector).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element "${selector}" to exist`);
  }
  return el;
}

function setInputValue(input: HTMLInputElement, value: string): void {
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

function setSelectValue(select: HTMLSelectElement, value: string): void {
  select.value = value;
  select.dispatchEvent(new Event('change'));
}

function toggleCheckbox(input: HTMLInputElement, checked: boolean): void {
  input.checked = checked;
  input.dispatchEvent(new Event('change'));
}

describe('CodeExplorerSearchTabComponent', () => {
  let fixture: ComponentFixture<CodeExplorerSearchTabComponent>;
  let component: CodeExplorerSearchTabComponent;

  function host(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function getPanels(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('z-panel'));
  }

  function getPanelTitles(): string[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.z-panel__title')).map(
      (el) => el.textContent?.trim() ?? '',
    );
  }

  function applyInputs(overrides: Partial<SearchTabInputs> = {}): void {
    const next: SearchTabInputs = { ...defaultInputs(), ...overrides };
    fixture.componentRef.setInput('workspaceName', next.workspaceName);
    fixture.componentRef.setInput('layers', next.layers);
    fixture.componentRef.setInput('searchQuery', next.searchQuery);
    fixture.componentRef.setInput('selectedLayer', next.selectedLayer);
    fixture.componentRef.setInput('searchPathGlob', next.searchPathGlob);
    fixture.componentRef.setInput('searchRegex', next.searchRegex);
    fixture.componentRef.setInput('searchCaseSensitive', next.searchCaseSensitive);
    fixture.componentRef.setInput('searching', next.searching);
    fixture.componentRef.setInput('searchPerformed', next.searchPerformed);
    fixture.componentRef.setInput('lastSearchQuery', next.lastSearchQuery);
    fixture.componentRef.setInput('lastSearchRegex', next.lastSearchRegex);
    fixture.componentRef.setInput('lastSearchCaseSensitive', next.lastSearchCaseSensitive);
    fixture.componentRef.setInput('lastSearchPathGlob', next.lastSearchPathGlob);
    fixture.componentRef.setInput('searchError', next.searchError);
    fixture.componentRef.setInput('matches', next.matches);
    fixture.componentRef.setInput('dispatchingKey', next.dispatchingKey);
    fixture.componentRef.setInput('preview', next.preview);
    fixture.componentRef.setInput('previewStartLine', next.previewStartLine);
    fixture.componentRef.setInput('previewLayerLabel', next.previewLayerLabel);
    fixture.componentRef.setInput('previewHighlightLine', next.previewHighlightLine);
    fixture.componentRef.setInput('previewRangeLabel', next.previewRangeLabel);
    fixture.componentRef.setInput('formattedPreviewContent', next.formattedPreviewContent);
    fixture.componentRef.setInput('previewError', next.previewError);
    fixture.componentRef.setInput('loadingPreviewKey', next.loadingPreviewKey);
    fixture.componentRef.setInput('loadingPreviewPage', next.loadingPreviewPage);
    fixture.componentRef.setInput('sendingPreviewToAgent', next.sendingPreviewToAgent);
    fixture.detectChanges();
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CodeExplorerSearchTabComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(CodeExplorerSearchTabComponent);
    component = fixture.componentInstance;
    applyInputs();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    fixture.destroy();
  });

  describe('search form binding and controls', () => {
    it('binds query, layer select, path glob, and checkboxes and emits change outputs', async () => {
      const querySpy = vi.fn<(value: string) => void>();
      const layerSpy = vi.fn<(value: string) => void>();
      const globSpy = vi.fn<(value: string) => void>();
      const regexSpy = vi.fn<(value: boolean) => void>();
      const caseSpy = vi.fn<(value: boolean) => void>();

      const subs = [
        component.searchQueryChange.subscribe(querySpy),
        component.selectedLayerChange.subscribe(layerSpy),
        component.searchPathGlobChange.subscribe(globSpy),
        component.searchRegexChange.subscribe(regexSpy),
        component.searchCaseSensitiveChange.subscribe(caseSpy),
      ];

      applyInputs({
        searchQuery: 'AuthMiddleware',
        selectedLayer: 'backend-api',
        searchPathGlob: '*.go',
        searchRegex: true,
        searchCaseSensitive: false,
      });
      await fixture.whenStable();
      fixture.detectChanges();

      const queryInput = requireElement<HTMLInputElement>(host(), '#ce-search-query');
      const layerSelect = requireElement<HTMLSelectElement>(host(), '#ce-search-layer');
      const globInput = requireElement<HTMLInputElement>(host(), '#ce-search-glob');
      const checkboxes = Array.from(
        host().querySelectorAll<HTMLInputElement>('z-checkbox input[type="checkbox"]'),
      );

      expect(queryInput.value).toBe('AuthMiddleware');
      expect(layerSelect.value).toBe('backend-api');
      expect(Array.from(layerSelect.options).map((opt) => opt.textContent?.trim())).toEqual([
        'Alle Repos (2 Ebenen)',
        'Backend API (backend)',
        'Docs',
      ]);
      expect(globInput.value).toBe('*.go');
      expect(checkboxes).toHaveLength(2);
      expect(checkboxes[0].checked).toBe(true);
      expect(checkboxes[1].checked).toBe(false);

      setInputValue(queryInput, 'runLayerJob');
      setSelectValue(layerSelect, 'docs-site');
      setInputValue(globInput, 'frontend/**/*.ts');
      toggleCheckbox(checkboxes[0], false);
      toggleCheckbox(checkboxes[1], true);

      expect(querySpy).toHaveBeenCalledWith('runLayerJob');
      expect(layerSpy).toHaveBeenCalledWith('docs-site');
      expect(globSpy).toHaveBeenCalledWith('frontend/**/*.ts');
      expect(regexSpy).toHaveBeenCalledWith(false);
      expect(caseSpy).toHaveBeenCalledWith(true);

      applyInputs({ layers: [], workspaceName: 'Solo Repo' });
      await fixture.whenStable();
      fixture.detectChanges();

      expect(Array.from(layerSelect.options).map((opt) => opt.textContent?.trim())).toEqual([
        'Alle Repos (Solo Repo)',
      ]);

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });

    it('emits searchSubmit on form submission and marks the submit button busy while searching', () => {
      const submitSpy = vi.fn<() => void>();
      const sub = component.searchSubmit.subscribe(submitSpy);

      const submitBtn = requireElement<HTMLButtonElement>(host(), 'button[type="submit"]');
      expect(submitBtn.getAttribute('aria-busy')).toBeNull();

      submitBtn.click();
      expect(submitSpy).toHaveBeenCalledTimes(1);

      const form = requireElement<HTMLFormElement>(host(), 'form');
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      expect(submitSpy).toHaveBeenCalledTimes(2);

      fixture.componentRef.setInput('searching', true);
      fixture.detectChanges();
      expect(submitBtn.getAttribute('aria-busy')).toBe('true');

      sub.unsubscribe();
    });

    it('shows the reset button only when search state is non-empty and emits clearSearch', () => {
      const clearSpy = vi.fn<() => void>();
      const sub = component.clearSearch.subscribe(clearSpy);

      expect(findButtonsByText(host(), 'Zurücksetzen')).toHaveLength(0);

      applyInputs({ searchQuery: '   ', searchPathGlob: '\t ' });
      expect(findButtonsByText(host(), 'Zurücksetzen')).toHaveLength(0);

      const activatingOverrides: readonly Partial<SearchTabInputs>[] = [
        { searchPerformed: true },
        { searchQuery: 'todo' },
        { searchPathGlob: '*.ts' },
        { searchRegex: true },
        { searchCaseSensitive: true },
      ];

      for (const override of activatingOverrides) {
        applyInputs(override);
        expect(findButtonsByText(host(), 'Zurücksetzen')).toHaveLength(1);
      }

      requireButtonByText(host(), 'Zurücksetzen').click();
      expect(clearSpy).toHaveBeenCalledTimes(1);

      sub.unsubscribe();
    });
  });

  describe('match count badge, filter badges, and results table', () => {
    it('renders pre-search guidance and hides the status badge before a search runs', () => {
      expect(host().querySelector('z-badge[role="status"]')).toBeNull();
      expect(getPanelTitles()).toEqual([
        'Code über alle Repositories durchsuchen',
        'Suchergebnisse',
      ]);
      expect(host().textContent).toContain(
        'um alle Repos in Zenit Ops zu durchsuchen.',
      );
    });

    it('renders the role="status" match count badge and conditional filter badges', () => {
      applyInputs({
        searchPerformed: true,
        lastSearchQuery: 'runLayerJob',
        lastSearchRegex: true,
        lastSearchCaseSensitive: true,
        lastSearchPathGlob: 'internal/**/*.go',
        matches: SAMPLE_MATCHES,
      });

      const statusBadge = requireElement<HTMLElement>(host(), 'z-badge[role="status"]');
      expect(statusBadge.getAttribute('aria-live')).toBe('polite');
      expect(statusBadge.getAttribute('aria-atomic')).toBe('true');
      expect(statusBadge.classList.contains('z-badge')).toBe(true);
      expect(statusBadge.classList.contains('z-badge--info')).toBe(false);
      expect(statusBadge.textContent?.trim()).toBe('4 Treffer für „runLayerJob“');

      expect(getPanelTitles()).toEqual([
        'Code über alle Repositories durchsuchen',
        'Suchergebnisse (4 Treffer)',
      ]);

      const actionBadges = Array.from(
        host().querySelectorAll<HTMLElement>('.ce-search-actions z-badge'),
      ).map((badge) => badge.textContent?.trim());
      expect(actionBadges).toEqual([
        '4 Treffer für „runLayerJob“',
        'Regex',
        'Case-Sensitive',
        'Glob: internal/**/*.go',
      ]);

      applyInputs({
        searchPerformed: true,
        lastSearchQuery: 'plain',
        matches: [],
      });

      expect(host().querySelector<HTMLElement>('z-badge[role="status"]')?.textContent?.trim()).toBe(
        '0 Treffer für „plain“',
      );
      expect(host().querySelectorAll('.ce-search-actions z-badge')).toHaveLength(1);
      expect(host().textContent).toContain('Keine Treffer für „plain“ gefunden.');
      expect(getPanelTitles()[1]).toBe('Suchergebnisse (0 Treffer)');
    });

    it('renders layer badges with fallback labels, status classes, snippets, and busy keys', () => {
      applyInputs({
        workspaceName: 'Zenit Ops',
        searchPerformed: true,
        lastSearchQuery: 'run',
        matches: SAMPLE_MATCHES,
        loadingPreviewKey: previewKey('backend-api', 'internal/runner.go'),
        dispatchingKey: matchKey(SAMPLE_MATCHES[1], 1),
      });

      const rows = Array.from(host().querySelectorAll<HTMLTableRowElement>('tbody tr'));
      expect(rows).toHaveLength(4);

      const badges = rows.map((row) => requireElement<HTMLElement>(row, 'z-badge'));
      expect(badges[0].textContent?.trim()).toBe('Backend API');
      expect(badges[0].classList.contains('z-badge--info')).toBe(true);
      expect(badges[1].textContent?.trim()).toBe('frontend-ui');
      expect(badges[1].classList.contains('z-badge--success')).toBe(true);
      expect(badges[2].textContent?.trim()).toBe('Daemon');
      expect(badges[2].classList.contains('z-badge--warning')).toBe(true);
      expect(badges[3].textContent?.trim()).toBe('Zenit Ops');
      expect(badges[3].classList.contains('z-badge--info')).toBe(false);
      expect(badges[3].classList.contains('z-badge--success')).toBe(false);
      expect(badges[3].classList.contains('z-badge--warning')).toBe(false);

      expect(rows[0].textContent).toContain('internal/runner.go:42');
      const snippet = requireElement<HTMLElement>(rows[0], 'code.ce-snippet');
      expect(snippet.getAttribute('title')).toBe(SAMPLE_MATCHES[0].text);
      expect(snippet.textContent?.trim()).toBe(SAMPLE_MATCHES[0].text);

      const row0PreviewBtn = requireElement<HTMLButtonElement>(
        rows[0],
        'button[aria-label="Vorschau: internal/runner.go:42"]',
      );
      const row1PreviewBtn = requireElement<HTMLButtonElement>(
        rows[1],
        'button[aria-label="Vorschau: src/app/search.ts:18"]',
      );
      const row0EditBtn = requireElement<HTMLButtonElement>(
        rows[0],
        'button[aria-label="Mit Agent bearbeiten: internal/runner.go:42"]',
      );
      const row1EditBtn = requireElement<HTMLButtonElement>(
        rows[1],
        'button[aria-label="Mit Agent bearbeiten: src/app/search.ts:18"]',
      );

      expect(row0PreviewBtn.getAttribute('aria-busy')).toBe('true');
      expect(row1PreviewBtn.getAttribute('aria-busy')).toBeNull();
      expect(row0EditBtn.getAttribute('aria-busy')).toBeNull();
      expect(row1EditBtn.getAttribute('aria-busy')).toBe('true');
    });
  });

  describe('error alerts', () => {
    it('renders no role="alert" elements when searchError and previewError are empty', () => {
      expect(host().querySelectorAll('z-alert[role="alert"]')).toHaveLength(0);
    });

    it('renders search and preview error alerts independently and together', () => {
      applyInputs({ searchError: 'Ungültiger regulärer Ausdruck' });

      let alerts = Array.from(host().querySelectorAll<HTMLElement>('z-alert[role="alert"]'));
      expect(alerts).toHaveLength(1);
      expect(alerts[0].classList.contains('z-alert--danger')).toBe(true);
      expect(alerts[0].querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Code-Suche fehlgeschlagen',
      );
      expect(alerts[0].querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Ungültiger regulärer Ausdruck',
      );

      applyInputs({ previewError: 'Datei nicht gefunden' });

      alerts = Array.from(host().querySelectorAll<HTMLElement>('z-alert[role="alert"]'));
      expect(alerts).toHaveLength(1);
      expect(alerts[0].classList.contains('z-alert--danger')).toBe(true);
      expect(alerts[0].querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Dateivorschau fehlgeschlagen',
      );
      expect(alerts[0].querySelector('.z-alert__body')?.textContent?.trim()).toBe(
        'Datei nicht gefunden',
      );

      applyInputs({
        searchError: 'Suche abgebrochen',
        previewError: 'Zugriff verweigert',
      });

      alerts = Array.from(host().querySelectorAll<HTMLElement>('z-alert[role="alert"]'));
      expect(alerts).toHaveLength(2);
      expect(alerts.map((el) => el.querySelector('.z-alert__title')?.textContent?.trim())).toEqual([
        'Code-Suche fehlgeschlagen',
        'Dateivorschau fehlgeschlagen',
      ]);
      expect(alerts.map((el) => el.querySelector('.z-alert__body')?.textContent?.trim())).toEqual([
        'Suche abgebrochen',
        'Zugriff verweigert',
      ]);
    });
  });

  describe('row preview and edit action outputs', () => {
    it('emits openPreview and editMatchWithAgent with exact row payloads', () => {
      const previewRequests: PreviewOpenRequest[] = [];
      const editRequests: MatchEditRequest[] = [];
      const previewSub = component.openPreview.subscribe((req) => previewRequests.push(req));
      const editSub = component.editMatchWithAgent.subscribe((req) => editRequests.push(req));

      applyInputs({
        searchPerformed: true,
        lastSearchQuery: 'run',
        matches: SAMPLE_MATCHES,
      });

      requireElement<HTMLButtonElement>(
        host(),
        'button[aria-label="Vorschau: internal/runner.go:42"]',
      ).click();
      requireElement<HTMLButtonElement>(
        host(),
        'button[aria-label="Mit Agent bearbeiten: src/app/search.ts:18"]',
      ).click();

      expect(previewRequests).toEqual([
        {
          file: 'internal/runner.go',
          layerId: 'backend-api',
          layerName: 'Backend API',
          line: 42,
        },
      ]);
      expect(editRequests).toEqual([
        {
          match: SAMPLE_MATCHES[1],
          index: 1,
        },
      ]);

      previewSub.unsubscribe();
      editSub.unsubscribe();
    });
  });

  describe('file preview panel and pager outputs', () => {
    it('hides the preview panel when preview is null', () => {
      expect(getPanels()).toHaveLength(2);
      expect(host().querySelector('pre.ops-code-box')).toBeNull();
    });

    it('renders single-page preview details and hides pagers when not paginated', () => {
      const pv = makePreview({ layerId: '', file: 'README.md', truncated: false });
      applyInputs({
        workspaceName: 'Zenit Ops',
        preview: pv,
        previewStartLine: 1,
        previewLayerLabel: '',
        previewHighlightLine: 2,
        previewRangeLabel: 'Zeilen 1–2 von 2',
        formattedPreviewContent: '    1 | # Zenit\n>   2 | Ops',
      });

      expect(getPanels()).toHaveLength(3);
      const previewPanel = getPanels()[2];
      expect(previewPanel.querySelector('.z-panel__title')?.textContent?.trim()).toBe(
        'Dateivorschau (Read-only) — README.md',
      );
      expect(previewPanel.textContent).toContain('Zenit Ops');
      expect(previewPanel.textContent).toContain('Zeilen 1–2 von 2');
      expect(previewPanel.textContent).toContain('· Fundstelle: Zeile 2');
      expect(previewPanel.textContent).not.toContain('Weitere Zeilen verfügbar');
      expect(requireElement<HTMLElement>(previewPanel, 'pre.ops-code-box').textContent).toBe(
        '    1 | # Zenit\n>   2 | Ops',
      );
      expect(findButtonsByText(previewPanel, '« Anfang')).toHaveLength(0);
      expect(findButtonsByText(previewPanel, 'Vorherige')).toHaveLength(0);
      expect(findButtonsByText(previewPanel, `Nächste ${PREVIEW_PAGE_SIZE} Zeilen`)).toHaveLength(
        0,
      );
    });

    it('emits sendPreviewToAgent, closePreview, and next-page events on truncated page 1', () => {
      const pv = makePreview({ truncated: true, startLine: 1, lines: PREVIEW_PAGE_SIZE });
      const sentPreviews: CodeFilePreview[] = [];
      const closeSpy = vi.fn<() => void>();
      const nextSpy = vi.fn<() => void>();

      const subs = [
        component.sendPreviewToAgent.subscribe((payload) => sentPreviews.push(payload)),
        component.closePreview.subscribe(closeSpy),
        component.loadNextPreviewPage.subscribe(nextSpy),
      ];

      applyInputs({
        preview: pv,
        previewStartLine: 1,
        previewLayerLabel: 'Backend API',
        previewHighlightLine: null,
        previewRangeLabel: `Zeilen 1–${PREVIEW_PAGE_SIZE}+`,
        formattedPreviewContent: '    1 | package internal',
      });

      const previewPanel = getPanels()[2];
      expect(previewPanel.textContent).toContain('Backend API');
      expect(previewPanel.textContent).toContain('Weitere Zeilen verfügbar');
      expect(previewPanel.textContent).not.toContain('Fundstelle:');

      const layerBadge = requireElement<HTMLElement>(previewPanel, '[zPanelActions] z-badge');
      expect(layerBadge.classList.contains('z-badge--info')).toBe(true);

      expect(findButtonsByText(previewPanel, '« Anfang')).toHaveLength(0);
      const prevButtons = findButtonsByText(previewPanel, 'Vorherige');
      const nextButtons = findButtonsByText(previewPanel, `Nächste ${PREVIEW_PAGE_SIZE} Zeilen`);
      expect(prevButtons).toHaveLength(2);
      expect(nextButtons).toHaveLength(2);
      expect(prevButtons.every((btn) => btn.disabled)).toBe(true);
      expect(nextButtons.every((btn) => !btn.disabled)).toBe(true);

      nextButtons[0].click();
      nextButtons[1].click();
      expect(nextSpy).toHaveBeenCalledTimes(2);

      requireButtonByText(previewPanel, 'Datei an Agent senden').click();
      expect(sentPreviews).toEqual([pv]);

      requireButtonByText(previewPanel, 'Schließen').click();
      expect(closeSpy).toHaveBeenCalledTimes(1);

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });

    it('emits jump-to-start and previous-page events and applies busy/disabled states on later pages', () => {
      const pv = makePreview({
        startLine: PREVIEW_PAGE_SIZE + 1,
        lines: 25,
        totalLines: PREVIEW_PAGE_SIZE + 25,
        truncated: false,
      });
      const loadPageSpy = vi.fn<(page: number) => void>();
      const prevSpy = vi.fn<() => void>();

      const subs = [
        component.loadPreviewPage.subscribe(loadPageSpy),
        component.loadPreviousPreviewPage.subscribe(prevSpy),
      ];

      applyInputs({
        preview: pv,
        previewStartLine: PREVIEW_PAGE_SIZE + 1,
        previewLayerLabel: 'Backend API',
        previewRangeLabel: `Zeilen ${PREVIEW_PAGE_SIZE + 1}–${PREVIEW_PAGE_SIZE + 25} von ${PREVIEW_PAGE_SIZE + 25}`,
        formattedPreviewContent: '  401 | return nil',
      });

      const previewPanel = getPanels()[2];
      const startBtn = requireButtonByText(previewPanel, '« Anfang');
      const prevButtons = findButtonsByText(previewPanel, 'Vorherige');
      const nextButtons = findButtonsByText(previewPanel, `Nächste ${PREVIEW_PAGE_SIZE} Zeilen`);

      expect(startBtn.disabled).toBe(false);
      expect(prevButtons).toHaveLength(2);
      expect(prevButtons.every((btn) => !btn.disabled)).toBe(true);
      expect(nextButtons).toHaveLength(2);
      expect(nextButtons.every((btn) => btn.disabled)).toBe(true);

      startBtn.click();
      prevButtons[0].click();
      prevButtons[1].click();
      expect(loadPageSpy).toHaveBeenCalledWith(1);
      expect(prevSpy).toHaveBeenCalledTimes(2);

      applyInputs({
        preview: pv,
        previewStartLine: PREVIEW_PAGE_SIZE + 1,
        loadingPreviewPage: true,
        sendingPreviewToAgent: true,
      });

      const busyPanel = getPanels()[2];
      const busyStartBtn = requireButtonByText(busyPanel, '« Anfang');
      const busyPrevButtons = findButtonsByText(busyPanel, 'Vorherige');
      const busyNextButtons = findButtonsByText(busyPanel, `Nächste ${PREVIEW_PAGE_SIZE} Zeilen`);
      const sendBtn = requireButtonByText(busyPanel, 'Datei an Agent senden');

      expect(busyStartBtn.disabled).toBe(true);
      expect(busyPrevButtons.every((btn) => btn.disabled)).toBe(true);
      expect(busyNextButtons.every((btn) => btn.disabled)).toBe(true);
      expect(busyNextButtons.every((btn) => btn.getAttribute('aria-busy') === 'true')).toBe(true);
      expect(sendBtn.getAttribute('aria-busy')).toBe('true');

      for (const sub of subs) {
        sub.unsubscribe();
      }
    });
  });
});
