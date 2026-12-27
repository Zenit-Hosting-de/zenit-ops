import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast } from 'zenit-ui';
import type { ZToastOptions } from 'zenit-ui';
import { GitDiffViewerComponent } from './git-diff-viewer.component';
import type { DiffHunkBlock, DiffHunkEvent } from './git-diff-viewer.component';

interface MockZToast {
  success: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

const SINGLE_FILE_MULTI_HUNK_DIFF =
  [
    'diff --git a/src/app.ts b/src/app.ts',
    'index 1111111..2222222 100644',
    '--- a/src/app.ts',
    '+++ b/src/app.ts',
    '@@ -1,3 +1,4 @@ export function a() {',
    ' const a = 1;',
    '-const b = 2;',
    '+const b = 3;',
    '+const c = 4;',
    '@@ -10,2 +11,2 @@ export function d() {',
    '-return false;',
    '+return true;',
  ].join('\n') + '\n';

const EXPECTED_HUNK_0_PATCH =
  [
    'diff --git a/src/app.ts b/src/app.ts',
    'index 1111111..2222222 100644',
    '--- a/src/app.ts',
    '+++ b/src/app.ts',
    '@@ -1,3 +1,4 @@ export function a() {',
    ' const a = 1;',
    '-const b = 2;',
    '+const b = 3;',
    '+const c = 4;',
  ].join('\n') + '\n';

const EXPECTED_HUNK_1_PATCH =
  [
    'diff --git a/src/app.ts b/src/app.ts',
    'index 1111111..2222222 100644',
    '--- a/src/app.ts',
    '+++ b/src/app.ts',
    '@@ -10,2 +11,2 @@ export function d() {',
    '-return false;',
    '+return true;',
  ].join('\n') + '\n';

const PARTIAL_HEADER_DIFF = [
  'diff --git a/only-header.ts b/only-header.ts',
  '@@ -1,2 +1,2 @@',
  '-old line',
  '+new line',
].join('\n');

const HUNKLESS_DIFF = [
  'diff --git a/notes.txt b/notes.txt',
  ' context line',
  '-removed line',
  '+added line',
].join('\n');

const EMPTY_CTX_AND_BODY_META_DIFF = [
  '--- a/sample.txt',
  '+++ b/sample.txt',
  '@@ -1,3 +1,3 @@',
  '',
  '--- separator line',
  '+after',
].join('\n');

function getButtons(root: ParentNode): HTMLButtonElement[] {
  return Array.from(root.querySelectorAll<HTMLButtonElement>('button'));
}

function findButtonByText(root: ParentNode, label: string): HTMLButtonElement | undefined {
  return getButtons(root).find((btn) => (btn.textContent ?? '').includes(label));
}

function requireElement<T extends Element>(el: T | null, description: string): T {
  expect(el, description).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element to exist: ${description}`);
  }
  return el;
}

function requireButton(root: ParentNode, label: string): HTMLButtonElement {
  const button = findButtonByText(root, label);
  expect(button, `button "${label}"`).toBeDefined();
  if (!button) {
    throw new Error(`Expected button "${label}" to exist`);
  }
  return button;
}

describe('GitDiffViewerComponent', () => {
  let fixture: ComponentFixture<GitDiffViewerComponent>;
  let component: GitDiffViewerComponent;
  let toastMock: MockZToast;
  let originalClipboard: PropertyDescriptor | undefined;
  let originalExecCommand: PropertyDescriptor | undefined;

  function setClipboard(value: { writeText?: (text: string) => Promise<void> } | undefined): void {
    Object.defineProperty(navigator, 'clipboard', {
      value,
      configurable: true,
    });
  }

  function setExecCommand(fn: ((commandId: string) => boolean) | undefined): void {
    Object.defineProperty(document, 'execCommand', {
      value: fn,
      configurable: true,
      writable: true,
    });
  }

  function rootElement(): HTMLElement {
    return fixture.nativeElement as HTMLElement;
  }

  function setInputs(values: {
    diff?: string;
    ariaLabel?: string;
    showLineNumbers?: boolean;
    emptyTitle?: string;
    emptyMessage?: string;
    hunkActionMode?: 'none' | 'unstaged' | 'staged';
    hunkBusyIndex?: number | null;
    hunkActionsDisabled?: boolean;
  }): void {
    for (const [key, value] of Object.entries(values)) {
      if (value !== undefined) {
        fixture.componentRef.setInput(key, value);
      }
    }
    fixture.detectChanges();
  }

  beforeEach(async () => {
    vi.useFakeTimers();
    originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
    originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand');

    toastMock = {
      success: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(2),
    };

    await TestBed.configureTestingModule({
      imports: [GitDiffViewerComponent],
      providers: [{ provide: ZToast, useValue: toastMock }],
    }).compileComponents();

    fixture = TestBed.createComponent(GitDiffViewerComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture.destroy();
    if (originalClipboard) {
      Object.defineProperty(navigator, 'clipboard', originalClipboard);
    } else {
      Object.defineProperty(navigator, 'clipboard', {
        value: undefined,
        configurable: true,
      });
    }

    if (originalExecCommand) {
      Object.defineProperty(document, 'execCommand', originalExecCommand);
    } else {
      Reflect.deleteProperty(document, 'execCommand');
    }

    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  describe('empty diff state', () => {
    it('renders default empty state when diff is empty', () => {
      const root = rootElement();
      const emptyState = requireElement(root.querySelector<HTMLElement>('z-empty-state'), 'z-empty-state');

      expect(component.lines()).toHaveLength(0);
      expect(component.blocks()).toHaveLength(0);
      expect(emptyState.querySelector('.z-empty__title')?.textContent?.trim()).toBe('Kein Diff verfügbar');
      expect(emptyState.textContent).toContain(
        'Keine textuelle Differenz vorhanden (z. B. leere oder binäre Datei).',
      );
      expect(root.querySelector('.gdv-wrap')).toBeNull();
      expect(root.querySelector('.gdv-toolbar')).toBeNull();
      expect(root.querySelector('.gdv-viewer')).toBeNull();
    });

    it('renders empty state when diff contains only whitespace', () => {
      setInputs({ diff: '   \n\t\r\n  ' });

      const root = rootElement();
      expect(component.lines()).toHaveLength(0);
      expect(root.querySelector('z-empty-state')).not.toBeNull();
      expect(root.querySelector('.gdv-wrap')).toBeNull();
    });

    it('renders custom emptyTitle and emptyMessage inputs', () => {
      setInputs({
        diff: '',
        emptyTitle: 'Binärdatei',
        emptyMessage: 'Für diese Datei wird keine Vorschau erzeugt.',
      });

      const emptyState = requireElement(
        rootElement().querySelector<HTMLElement>('z-empty-state'),
        'z-empty-state',
      );
      expect(emptyState.querySelector('.z-empty__title')?.textContent?.trim()).toBe('Binärdatei');
      expect(emptyState.textContent).toContain('Für diese Datei wird keine Vorschau erzeugt.');
    });
  });

  describe('parsed hunk blocks, stats, aria label, and line numbers', () => {
    it('computes diff stats, parses blocks, and renders toolbar and region aria label', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF });

      const root = rootElement();
      expect(root.querySelector('z-empty-state')).toBeNull();
      expect(component.lines()).toHaveLength(12);
      expect(component.diffStats()).toEqual({ additions: 3, deletions: 2 });

      const blocks = component.blocks();
      expect(blocks).toHaveLength(3);
      expect(blocks[0].kind).toBe('meta');
      expect(blocks[1].kind).toBe('hunk');
      expect(blocks[2].kind).toBe('hunk');
      if (blocks[1].kind === 'hunk' && blocks[2].kind === 'hunk') {
        expect(blocks[1].hunkIndex).toBe(0);
        expect(blocks[1].canApply).toBe(true);
        expect(blocks[1].patch).toBe(EXPECTED_HUNK_0_PATCH);
        expect(blocks[2].hunkIndex).toBe(1);
        expect(blocks[2].canApply).toBe(true);
        expect(blocks[2].patch).toBe(EXPECTED_HUNK_1_PATCH);
      }

      const stats = requireElement(
        root.querySelector<HTMLElement>('.gdv-stats[aria-label="Diff-Statistik"]'),
        '.gdv-stats',
      );
      expect(stats.querySelector('.gdv-stat-add')?.textContent?.trim()).toBe('+3');
      expect(stats.querySelector('.gdv-stat-del')?.textContent?.trim()).toBe('-2');
      expect(stats.querySelector('.gdv-stat-meta')?.textContent?.trim()).toBe('12 Zeilen');

      const region = requireElement(
        root.querySelector<HTMLElement>('.gdv-viewer[role="region"]'),
        '.gdv-viewer',
      );
      expect(region.getAttribute('aria-label')).toBe('Unified Diff');

      setInputs({ ariaLabel: 'Commit-Diff für src/app.ts' });
      expect(region.getAttribute('aria-label')).toBe('Commit-Diff für src/app.ts');
    });

    it('shows 1-based line numbers by default and switches to compact mode when showLineNumbers is false', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'none' });

      const root = rootElement();
      const lineNumbers = Array.from(root.querySelectorAll<HTMLElement>('.gdv-line__num')).map((el) =>
        el.textContent?.trim(),
      );
      expect(lineNumbers).toEqual(['1', '2', '3', '4', '5', '6', '7', '8', '9', '10', '11', '12']);
      expect(root.querySelectorAll('.gdv-line--compact')).toHaveLength(0);

      setInputs({ showLineNumbers: false });

      expect(root.querySelectorAll('.gdv-line__num')).toHaveLength(0);
      expect(root.querySelectorAll('.gdv-line')).toHaveLength(12);
      expect(root.querySelectorAll('.gdv-line--compact')).toHaveLength(12);
    });

    it('applies compact class without line numbers to meta, fallback hunk header, and body lines', () => {
      setInputs({
        diff: PARTIAL_HEADER_DIFF,
        hunkActionMode: 'unstaged',
        showLineNumbers: false,
      });

      const root = rootElement();
      expect(root.querySelector('.gdv-hunk-bar')).toBeNull();
      expect(root.querySelectorAll('.gdv-line__num')).toHaveLength(0);
      expect(root.querySelectorAll('.gdv-line--meta.gdv-line--compact')).toHaveLength(1);
      expect(root.querySelectorAll('.gdv-line--hunk.gdv-line--compact')).toHaveLength(1);
      expect(root.querySelectorAll('.gdv-line--del.gdv-line--compact')).toHaveLength(1);
      expect(root.querySelectorAll('.gdv-line--add.gdv-line--compact')).toHaveLength(1);
    });
  });

  describe('line classification classes', () => {
    it('applies meta, hunk, ctx, del, and add classes in parsed hunk diffs', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'none' });

      const lineEls = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-line'));
      expect(lineEls).toHaveLength(12);

      // Meta lines (1-4)
      for (const idx of [0, 1, 2, 3]) {
        expect(lineEls[idx].classList.contains('gdv-line--meta')).toBe(true);
        expect(lineEls[idx].classList.contains('gdv-line--add')).toBe(false);
        expect(lineEls[idx].classList.contains('gdv-line--del')).toBe(false);
        expect(lineEls[idx].classList.contains('gdv-line--hunk')).toBe(false);
      }

      // Hunk header lines (5, 10)
      for (const idx of [4, 9]) {
        expect(lineEls[idx].classList.contains('gdv-line--hunk')).toBe(true);
        expect(lineEls[idx].classList.contains('gdv-line--meta')).toBe(false);
      }

      // Context line (6)
      expect(lineEls[5].classList.contains('gdv-line--add')).toBe(false);
      expect(lineEls[5].classList.contains('gdv-line--del')).toBe(false);
      expect(lineEls[5].classList.contains('gdv-line--hunk')).toBe(false);
      expect(lineEls[5].classList.contains('gdv-line--meta')).toBe(false);

      // Deletions (7, 11)
      for (const idx of [6, 10]) {
        expect(lineEls[idx].classList.contains('gdv-line--del')).toBe(true);
        expect(lineEls[idx].classList.contains('gdv-line--add')).toBe(false);
      }

      // Additions (8, 9, 12)
      for (const idx of [7, 8, 11]) {
        expect(lineEls[idx].classList.contains('gdv-line--add')).toBe(true);
        expect(lineEls[idx].classList.contains('gdv-line--del')).toBe(false);
      }
    });

    it('applies add, del, meta, and plain context classes in hunkless meta blocks', () => {
      setInputs({ diff: HUNKLESS_DIFF });

      const lineEls = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-line'));
      expect(lineEls).toHaveLength(4);
      expect(lineEls[0].classList.contains('gdv-line--meta')).toBe(true);
      expect(lineEls[1].classList.contains('gdv-line--meta')).toBe(false);
      expect(lineEls[1].classList.contains('gdv-line--add')).toBe(false);
      expect(lineEls[1].classList.contains('gdv-line--del')).toBe(false);
      expect(lineEls[1].classList.contains('gdv-line--hunk')).toBe(false);
      expect(lineEls[2].classList.contains('gdv-line--del')).toBe(true);
      expect(lineEls[3].classList.contains('gdv-line--add')).toBe(true);
    });

    it('renders a space fallback for empty context lines and classifies meta lines inside hunk bodies', () => {
      setInputs({ diff: EMPTY_CTX_AND_BODY_META_DIFF, hunkActionMode: 'none' });

      const root = rootElement();
      const lineEls = Array.from(root.querySelectorAll<HTMLElement>('.gdv-line'));
      expect(lineEls).toHaveLength(6);
      expect(component.diffStats()).toEqual({ additions: 1, deletions: 0 });

      const emptyCtxCode = lineEls[3].querySelector<HTMLElement>('.gdv-line__code');
      expect(emptyCtxCode?.textContent).toBe(' ');
      expect(lineEls[4].classList.contains('gdv-line--meta')).toBe(true);
      expect(lineEls[4].classList.contains('gdv-line--del')).toBe(false);
      expect(lineEls[5].classList.contains('gdv-line--add')).toBe(true);
    });
  });

  describe('hunk action bars and outputs', () => {
    it('does not render hunk bars when hunkActionMode is none or block cannot be applied', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'none' });
      expect(rootElement().querySelectorAll('.gdv-hunk-bar')).toHaveLength(0);
      expect(rootElement().querySelectorAll('.gdv-line--hunk')).toHaveLength(2);

      setInputs({ diff: PARTIAL_HEADER_DIFF, hunkActionMode: 'unstaged' });
      expect(rootElement().querySelectorAll('.gdv-hunk-bar')).toHaveLength(0);
      expect(rootElement().querySelectorAll('.gdv-line--hunk')).toHaveLength(1);

      setInputs({ hunkActionMode: 'staged' });
      expect(rootElement().querySelectorAll('.gdv-hunk-bar')).toHaveLength(0);
      expect(rootElement().querySelectorAll('.gdv-line--hunk')).toHaveLength(1);
    });

    it('renders hunk headers and emits stageHunk with the matching hunkIndex and patch in unstaged mode', () => {
      const stagedEvents: DiffHunkEvent[] = [];
      component.stageHunk.subscribe((event: DiffHunkEvent) => stagedEvents.push(event));

      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'unstaged' });

      const bars = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-hunk-bar'));
      expect(bars).toHaveLength(2);
      expect(bars[0].querySelector('.gdv-hunk-bar__header')?.textContent?.trim()).toBe(
        '@@ -1,3 +1,4 @@ export function a() {',
      );
      expect(bars[0].querySelector('.gdv-hunk-bar__header')?.getAttribute('title')).toBe(
        '@@ -1,3 +1,4 @@ export function a() {',
      );
      expect(findButtonByText(bars[0], 'Hunk unstagen')).toBeUndefined();

      requireButton(bars[0], 'Hunk verwerfen').click();
      fixture.detectChanges();
      expect(component.confirmDiscardHunkIndex()).toBe(0);

      requireButton(bars[1], 'Hunk stagen').click();
      fixture.detectChanges();

      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(stagedEvents).toEqual([{ hunkIndex: 1, patch: EXPECTED_HUNK_1_PATCH }]);

      requireButton(bars[0], 'Hunk stagen').click();
      expect(stagedEvents).toEqual([
        { hunkIndex: 1, patch: EXPECTED_HUNK_1_PATCH },
        { hunkIndex: 0, patch: EXPECTED_HUNK_0_PATCH },
      ]);
    });

    it('handles discard confirmation, cancel, and confirmed discardHunk emission', () => {
      const discardedEvents: DiffHunkEvent[] = [];
      component.discardHunk.subscribe((event: DiffHunkEvent) => discardedEvents.push(event));

      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'unstaged' });

      const bars = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-hunk-bar'));
      requireButton(bars[0], 'Hunk verwerfen').click();
      fixture.detectChanges();

      expect(component.confirmDiscardHunkIndex()).toBe(0);
      expect(findButtonByText(bars[0], 'Hunk verwerfen')).toBeUndefined();
      expect(findButtonByText(bars[0], 'Verwerfen bestätigen')).toBeDefined();
      expect(findButtonByText(bars[0], 'Abbrechen')).toBeDefined();
      // Second hunk stays unconfirmed.
      expect(findButtonByText(bars[1], 'Hunk verwerfen')).toBeDefined();

      requireButton(bars[0], 'Abbrechen').click();
      fixture.detectChanges();

      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(discardedEvents).toHaveLength(0);
      expect(findButtonByText(bars[0], 'Hunk verwerfen')).toBeDefined();

      requireButton(bars[0], 'Hunk verwerfen').click();
      fixture.detectChanges();
      requireButton(bars[0], 'Verwerfen bestätigen').click();
      fixture.detectChanges();

      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(discardedEvents).toEqual([{ hunkIndex: 0, patch: EXPECTED_HUNK_0_PATCH }]);
    });

    it('renders only Hunk unstagen in staged mode, clears pending confirm, and emits unstageHunk', () => {
      const unstagedEvents: DiffHunkEvent[] = [];
      component.unstageHunk.subscribe((event: DiffHunkEvent) => unstagedEvents.push(event));

      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'staged' });

      const bars = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-hunk-bar'));
      expect(bars).toHaveLength(2);
      expect(findButtonByText(bars[0], 'Hunk stagen')).toBeUndefined();
      expect(findButtonByText(bars[0], 'Hunk verwerfen')).toBeUndefined();

      component.confirmDiscardHunkIndex.set(0);
      requireButton(bars[0], 'Hunk unstagen').click();
      fixture.detectChanges();

      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(unstagedEvents).toEqual([{ hunkIndex: 0, patch: EXPECTED_HUNK_0_PATCH }]);

      requireButton(bars[1], 'Hunk unstagen').click();
      expect(unstagedEvents).toEqual([
        { hunkIndex: 0, patch: EXPECTED_HUNK_0_PATCH },
        { hunkIndex: 1, patch: EXPECTED_HUNK_1_PATCH },
      ]);
    });

    it('sets busy aria-busy and disabled states accurately for hunkBusyIndex and hunkActionsDisabled', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'unstaged' });

      const bars = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-hunk-bar'));
      requireButton(bars[0], 'Hunk verwerfen').click();
      fixture.detectChanges();

      setInputs({ hunkBusyIndex: 0 });

      const hunk0Stage = requireButton(bars[0], 'Hunk stagen');
      const hunk0Confirm = requireButton(bars[0], 'Verwerfen bestätigen');
      const hunk0Cancel = requireButton(bars[0], 'Abbrechen');
      const hunk1Stage = requireButton(bars[1], 'Hunk stagen');
      const hunk1Discard = requireButton(bars[1], 'Hunk verwerfen');

      expect(hunk0Stage.getAttribute('aria-busy')).toBe('true');
      expect(hunk0Stage.disabled).toBe(true);
      expect(hunk0Confirm.getAttribute('aria-busy')).toBe('true');
      expect(hunk0Confirm.disabled).toBe(true);
      expect(hunk0Cancel.disabled).toBe(false);

      expect(hunk1Stage.getAttribute('aria-busy')).toBeNull();
      expect(hunk1Stage.disabled).toBe(true);
      expect(hunk1Discard.getAttribute('aria-busy')).toBeNull();
      expect(hunk1Discard.disabled).toBe(true);

      setInputs({ hunkBusyIndex: null, hunkActionsDisabled: true });

      expect(hunk0Stage.getAttribute('aria-busy')).toBeNull();
      expect(hunk0Stage.disabled).toBe(true);
      expect(hunk0Confirm.getAttribute('aria-busy')).toBeNull();
      expect(hunk0Confirm.disabled).toBe(true);
      expect(hunk1Stage.disabled).toBe(true);
      expect(hunk1Discard.disabled).toBe(true);

      setInputs({ hunkActionMode: 'staged', hunkBusyIndex: 1, hunkActionsDisabled: false });

      const stagedBars = Array.from(rootElement().querySelectorAll<HTMLElement>('.gdv-hunk-bar'));
      const staged0 = requireButton(stagedBars[0], 'Hunk unstagen');
      const staged1 = requireButton(stagedBars[1], 'Hunk unstagen');

      expect(staged0.getAttribute('aria-busy')).toBeNull();
      expect(staged0.disabled).toBe(true);
      expect(staged1.getAttribute('aria-busy')).toBe('true');
      expect(staged1.disabled).toBe(true);
    });

    it('ignores hunk action handler calls when canApply is false or patch is empty', () => {
      const stageSpy = vi.fn<(event: DiffHunkEvent) => void>();
      const unstageSpy = vi.fn<(event: DiffHunkEvent) => void>();
      const discardSpy = vi.fn<(event: DiffHunkEvent) => void>();
      component.stageHunk.subscribe(stageSpy);
      component.unstageHunk.subscribe(unstageSpy);
      component.discardHunk.subscribe(discardSpy);

      const nonApplicableBlock: DiffHunkBlock = {
        kind: 'hunk',
        key: 'hunk-0-1',
        hunkIndex: 0,
        headerLine: { index: 1, text: '@@ -1 +1 @@', kind: 'hunk' },
        bodyLines: [{ index: 2, text: '-a', kind: 'del' }],
        patch: '',
        canApply: false,
      };
      const emptyPatchBlock: DiffHunkBlock = {
        ...nonApplicableBlock,
        canApply: true,
        patch: '',
      };

      component.confirmDiscardHunkIndex.set(0);
      for (const block of [nonApplicableBlock, emptyPatchBlock]) {
        component.onStageHunk(block);
        component.onUnstageHunk(block);
        component.onConfirmDiscardHunk(block);
      }

      expect(stageSpy).not.toHaveBeenCalled();
      expect(unstageSpy).not.toHaveBeenCalled();
      expect(discardSpy).not.toHaveBeenCalled();
      expect(component.confirmDiscardHunkIndex()).toBe(0);
    });

    it('resets confirmDiscardHunkIndex and copied state when diff or hunkActionMode changes', () => {
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF, hunkActionMode: 'unstaged' });

      component.confirmDiscardHunkIndex.set(0);
      component.copied.set(true);
      fixture.detectChanges();
      expect(component.confirmDiscardHunkIndex()).toBe(0);
      expect(component.copied()).toBe(true);

      setInputs({ hunkActionMode: 'staged' });
      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(component.copied()).toBe(false);

      component.confirmDiscardHunkIndex.set(1);
      component.copied.set(true);
      setInputs({ diff: PARTIAL_HEADER_DIFF });
      expect(component.confirmDiscardHunkIndex()).toBeNull();
      expect(component.copied()).toBe(false);
    });
  });

  describe('clipboard copy behavior', () => {
    it('does nothing when copyDiff is called with empty or whitespace-only diff', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      setClipboard({ writeText });

      await component.copyDiff();
      expect(writeText).not.toHaveBeenCalled();
      expect(toastMock.success).not.toHaveBeenCalled();
      expect(toastMock.error).not.toHaveBeenCalled();

      setInputs({ diff: '  \n\t ' });
      await component.copyDiff();
      expect(writeText).not.toHaveBeenCalled();
      expect(component.copied()).toBe(false);
      expect(toastMock.success).not.toHaveBeenCalled();
      expect(toastMock.error).not.toHaveBeenCalled();
    });

    it('copies raw diff, updates button label and icon, shows success toast, and resets after 1800ms', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      setClipboard({ writeText });
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF });

      const copyButton = requireElement(
        rootElement().querySelector<HTMLButtonElement>('button[aria-label="Diff in Zwischenablage kopieren"]'),
        'copy button',
      );
      expect(copyButton.textContent).toContain('Diff kopieren');
      expect(copyButton.querySelector('z-icon')?.textContent?.trim()).toBe('content_copy');

      await component.copyDiff();
      fixture.detectChanges();

      expect(writeText).toHaveBeenCalledTimes(1);
      expect(writeText).toHaveBeenCalledWith(SINGLE_FILE_MULTI_HUNK_DIFF);
      expect(component.copied()).toBe(true);
      expect(copyButton.textContent).toContain('Kopiert');
      expect(copyButton.querySelector('z-icon')?.textContent?.trim()).toBe('check');
      expect(toastMock.success).toHaveBeenCalledWith('Diff in die Zwischenablage kopiert.');

      vi.advanceTimersByTime(1799);
      expect(component.copied()).toBe(true);

      vi.advanceTimersByTime(1);
      fixture.detectChanges();
      expect(component.copied()).toBe(false);
      expect(copyButton.textContent).toContain('Diff kopieren');
      expect(copyButton.querySelector('z-icon')?.textContent?.trim()).toBe('content_copy');
    });

    it('restarts the copy reset timer when copying again before 1800ms elapses', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      setClipboard({ writeText });
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF });

      await component.copyDiff();
      vi.advanceTimersByTime(1000);
      expect(component.copied()).toBe(true);

      await component.copyDiff();
      vi.advanceTimersByTime(1000);
      expect(component.copied()).toBe(true);

      vi.advanceTimersByTime(799);
      expect(component.copied()).toBe(true);

      vi.advanceTimersByTime(1);
      expect(component.copied()).toBe(false);
    });

    it('shows error toast and keeps copied false when clipboard copy fails', async () => {
      const writeText = vi.fn<(text: string) => Promise<void>>().mockRejectedValue(new Error('denied'));
      const execCommand = vi.fn<(commandId: string) => boolean>().mockReturnValue(false);
      setClipboard({ writeText });
      setExecCommand(execCommand);
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF });

      await component.copyDiff();
      fixture.detectChanges();

      expect(component.copied()).toBe(false);
      expect(toastMock.success).not.toHaveBeenCalled();
      expect(toastMock.error).toHaveBeenCalledWith(
        'Diff konnte nicht in die Zwischenablage kopiert werden.',
      );
    });

    it('clears a pending copy reset timer when the component is destroyed', async () => {
      const clearTimeoutSpy = vi.spyOn(globalThis, 'clearTimeout');
      const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
      setClipboard({ writeText });
      setInputs({ diff: SINGLE_FILE_MULTI_HUNK_DIFF });

      await component.copyDiff();
      expect(component.copied()).toBe(true);

      fixture.destroy();
      expect(clearTimeoutSpy).toHaveBeenCalled();
    });
  });
});
