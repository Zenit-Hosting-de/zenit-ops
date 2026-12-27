import { signal } from '@angular/core';
import type { WritableSignal } from '@angular/core';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { Observable } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZDialog, ZToast } from 'zenit-ui';
import type { ZConfirmConfig } from 'zenit-ui';
import type { MemoryEntry, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { MemoryComponent } from './memory.component';

interface MockWorkstationStateService {
  readonly selectedWorkspace: WritableSignal<Workspace | null>;
  readonly refreshWorkspaces: ReturnType<typeof vi.fn<() => Promise<void>>>;
  readonly selectWorkspace: ReturnType<typeof vi.fn<(id: string, syncUrl?: boolean) => void>>;
}

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly info: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly success: ReturnType<typeof vi.fn<(text: string) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string) => number>>;
}

interface MockDialog {
  readonly confirm: ReturnType<typeof vi.fn<(config: ZConfirmConfig) => Observable<boolean>>>;
}

function makeWorkspace(id: string, name: string, overrides: Partial<Workspace> = {}): Workspace {
  return {
    id,
    name,
    path: `/srv/${id}`,
    group: 'Default',
    defaultProvider: 'claude',
    createdAt: '2026-12-20T09:00:00.000Z',
    hasHarness: true,
    hasClaudeDir: false,
    runtime: {
      workspaceId: id,
      status: 'IDLE',
      queue: [],
    },
    ...overrides,
  };
}

function makeEntry(id: string, overrides: Partial<MemoryEntry> = {}): MemoryEntry {
  return {
    id,
    workspaceId: 'ws-alpha',
    type: 'adr',
    title: `Entry ${id}`,
    content: `Content for ${id}`,
    tags: ['backend'],
    pinned: false,
    createdAt: '2026-12-20T10:00:00.000Z',
    updatedAt: '2026-12-20T10:00:00.000Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

describe('MemoryComponent', () => {
  let fixture: ComponentFixture<MemoryComponent> | null = null;
  let component: MemoryComponent;
  let httpMock: HttpTestingController;
  let stateMock: MockWorkstationStateService;
  let toastMock: MockToast;
  let dialogMock: MockDialog;

  function mount(workspace: Workspace | null = null): ComponentFixture<MemoryComponent> {
    stateMock.selectedWorkspace.set(workspace);
    const created = TestBed.createComponent(MemoryComponent);
    fixture = created;
    component = created.componentInstance;
    created.detectChanges();
    return created;
  }

  function host(): HTMLElement {
    if (!fixture) {
      throw new Error('Expected MemoryComponent fixture to be mounted');
    }
    return fixture.nativeElement as HTMLElement;
  }

  function queryCards(): HTMLElement[] {
    return Array.from(host().querySelectorAll<HTMLElement>('.mem-card'));
  }

  function normalizedText(el: Element | null): string {
    return el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
  }

  beforeEach(() => {
    stateMock = {
      selectedWorkspace: signal<Workspace | null>(null),
      refreshWorkspaces: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      selectWorkspace: vi.fn<(id: string, syncUrl?: boolean) => void>(),
    };
    toastMock = {
      show: vi.fn<(text: string) => number>(() => 1),
      info: vi.fn<(text: string) => number>(() => 1),
      success: vi.fn<(text: string) => number>(() => 1),
      error: vi.fn<(text: string) => number>(() => 1),
    };
    dialogMock = {
      confirm: vi.fn<(config: ZConfirmConfig) => Observable<boolean>>().mockReturnValue(of(false)),
    };

    TestBed.configureTestingModule({
      imports: [MemoryComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: WorkstationStateService, useValue: stateMock },
        { provide: ZToast, useValue: toastMock },
        { provide: ZDialog, useValue: dialogMock },
      ],
    });

    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
    fixture?.destroy();
    fixture = null;
    TestBed.resetTestingModule();
  });

  describe('creation and empty workspace state', () => {
    it('creates cleanly with empty state, default computed signals, and no HTTP calls', () => {
      mount(null);

      expect(component).toBeTruthy();
      expect(component.entries()).toEqual([]);
      expect(component.pinnedCount()).toBe(0);
      expect(component.headerSub()).toBe(
        'Strukturiertes Langzeit-Wissen (ADRs, Konventionen, Gotchas) und portierbare Projekt-Blueprints',
      );
      expect(normalizedText(host().querySelector('h1.z-pagehead__title'))).toBe(
        'Langzeit-Speicher & Dauerhafte Projekte',
      );
      expect(normalizedText(host().querySelector('p.z-pagehead__sub'))).toBe(
        'Strukturiertes Langzeit-Wissen (ADRs, Konventionen, Gotchas) und portierbare Projekt-Blueprints',
      );
      expect(normalizedText(host().querySelector('.z-empty__title'))).toBe(
        'Kein Projekt ausgewählt',
      );
      expect(host().querySelector('#bp-import-empty')).not.toBeNull();
      expect(queryCards()).toHaveLength(0);
    });

    it('skips loading entries when no workspace is selected', async () => {
      mount(null);

      await component.loadEntries();

      expect(component.loadingEntries()).toBe(false);
      expect(component.entries()).toEqual([]);
    });

    it('clears entries and blueprint preview when selected workspace changes to null', async () => {
      const ws = makeWorkspace('ws-alpha', 'Alpha Core');
      const mounted = mount(ws);

      const initialReq = httpMock.expectOne('/api/workspaces/ws-alpha/ltm');
      initialReq.flush({ entries: [makeEntry('e-1', { pinned: true })] });
      await flushMicrotasks();
      mounted.detectChanges();

      expect(component.entries()).toHaveLength(1);
      expect(component.pinnedCount()).toBe(1);

      component.exportedBlueprintJson.set('{"schemaVersion":"1"}');
      stateMock.selectedWorkspace.set(null);
      mounted.detectChanges();

      expect(component.entries()).toEqual([]);
      expect(component.pinnedCount()).toBe(0);
      expect(component.exportedBlueprintJson()).toBe('');
      expect(normalizedText(host().querySelector('.z-empty__title'))).toBe(
        'Kein Projekt ausgewählt',
      );
    });
  });

  describe('workspace-loaded state and computed signals', () => {
    it('syncs meta form, fetches and sorts entries, and updates computed signals and DOM', async () => {
      const ws = makeWorkspace('ws-alpha', 'Alpha Core', {
        description: 'Core platform services',
        group: 'Platform',
        tags: ['go', 'angular'],
        pinned: true,
      });
      const mounted = mount(ws);

      expect(component.metaDescription).toBe('Core platform services');
      expect(component.metaGroup).toBe('Platform');
      expect(component.metaTagsText).toBe('go, angular');
      expect(component.metaPinned).toBe(true);
      expect(component.loadingEntries()).toBe(true);

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/ltm');
      expect(req.request.method).toBe('GET');

      req.flush({
        entries: [
          makeEntry('unpin-old', {
            type: 'gotcha',
            title: 'Old Gotcha',
            pinned: false,
            updatedAt: '2026-12-10T08:00:00.000Z',
          }),
          makeEntry('pin-old', {
            type: 'convention',
            title: 'Pinned Convention',
            pinned: true,
            updatedAt: '2026-12-15T08:00:00.000Z',
          }),
          makeEntry('unpin-new', {
            type: 'snippet',
            title: 'Useful Snippet',
            content: 'go test -race ./...',
            pinned: false,
            updatedAt: '2026-12-22T09:00:00.000Z',
          }),
          makeEntry('pin-new', {
            type: 'adr',
            title: 'Primary ADR',
            pinned: true,
            updatedAt: '2026-12-26T12:00:00.000Z',
          }),
        ],
      });

      await flushMicrotasks();
      mounted.detectChanges();

      expect(component.loadingEntries()).toBe(false);
      expect(component.entries().map((entry) => entry.id)).toEqual([
        'pin-new',
        'pin-old',
        'unpin-new',
        'unpin-old',
      ]);
      expect(component.pinnedCount()).toBe(2);
      expect(component.headerSub()).toBe(
        'Langzeit-Gedächtnis & dauerhafte Blueprints für Alpha Core (4 Einträge, 2 angepinnt)',
      );
      expect(normalizedText(host().querySelector('p.z-pagehead__sub'))).toBe(
        'Langzeit-Gedächtnis & dauerhafte Blueprints für Alpha Core (4 Einträge, 2 angepinnt)',
      );

      const cards = queryCards();
      expect(cards).toHaveLength(4);
      expect(cards[0].classList.contains('mem-card--pinned')).toBe(true);
      expect(cards[1].classList.contains('mem-card--pinned')).toBe(true);
      expect(cards[2].classList.contains('mem-card--pinned')).toBe(false);
      expect(cards[2].querySelector('pre.ops-code-box')?.textContent?.trim()).toBe(
        'go test -race ./...',
      );
      expect(cards[0].querySelector('p.mem-card__content')).not.toBeNull();
    });

    it('renders the workspace empty state when backend returns no entries', async () => {
      const mounted = mount(makeWorkspace('ws-alpha', 'Alpha Core'));

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/ltm');
      req.flush({ entries: [] });
      await flushMicrotasks();
      mounted.detectChanges();

      expect(component.entries()).toEqual([]);
      expect(component.pinnedCount()).toBe(0);
      expect(component.headerSub()).toBe(
        'Langzeit-Gedächtnis & dauerhafte Blueprints für Alpha Core (0 Einträge, 0 angepinnt)',
      );
      expect(queryCards()).toHaveLength(0);
      expect(normalizedText(host().querySelector('.z-empty__title'))).toBe(
        'Noch keine Wissens-Einträge gefunden',
      );
    });

    it('shows an error toast and clears loading state when fetching entries fails', async () => {
      mount(makeWorkspace('ws-alpha', 'Alpha Core'));

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/ltm');
      req.flush({ error: 'internal error' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();

      expect(component.loadingEntries()).toBe(false);
      expect(toastMock.error).toHaveBeenCalledWith('Langzeit-Wissen konnte nicht geladen werden.');
    });

    it('recomputes pinnedCount and headerSub and re-sorts entries after togglePin', async () => {
      const pinned = makeEntry('e-pin', {
        title: 'Already Pinned',
        pinned: true,
        updatedAt: '2026-12-20T10:00:00.000Z',
      });
      const unpinned = makeEntry('e-unpin', {
        title: 'Promote Me',
        pinned: false,
        updatedAt: '2026-12-21T10:00:00.000Z',
      });
      const mounted = mount(makeWorkspace('ws-alpha', 'Alpha Core'));

      httpMock.expectOne('/api/workspaces/ws-alpha/ltm').flush({ entries: [unpinned, pinned] });
      await flushMicrotasks();
      mounted.detectChanges();

      expect(component.pinnedCount()).toBe(1);
      expect(component.entries().map((entry) => entry.id)).toEqual(['e-pin', 'e-unpin']);

      const togglePromise = component.togglePin(unpinned);
      const putReq = httpMock.expectOne('/api/workspaces/ws-alpha/ltm/e-unpin');
      expect(putReq.request.method).toBe('PUT');
      expect(putReq.request.body).toEqual({ pinned: true });
      putReq.flush({ ...unpinned, pinned: true, updatedAt: '2026-12-27T12:00:00.000Z' });

      await togglePromise;
      mounted.detectChanges();

      expect(component.busyEntryId()).toBe('');
      expect(component.pinnedCount()).toBe(2);
      expect(component.entries().map((entry) => entry.id)).toEqual(['e-unpin', 'e-pin']);
      expect(component.headerSub()).toBe(
        'Langzeit-Gedächtnis & dauerhafte Blueprints für Alpha Core (2 Einträge, 2 angepinnt)',
      );
      expect(toastMock.success).toHaveBeenCalledWith('Eintrag im Prompt angepinnt.');
    });
  });

  describe('filtering and search', () => {
    beforeEach(async () => {
      const mounted = mount(makeWorkspace('ws-alpha', 'Alpha Core'));
      httpMock.expectOne('/api/workspaces/ws-alpha/ltm').flush({ entries: [makeEntry('seed')] });
      await flushMicrotasks();
      mounted.detectChanges();
    });

    it('uses the list endpoint with type filter when search query is blank', async () => {
      component.searchQuery = '   ';
      component.filterType = 'gotcha';

      const loadPromise = component.loadEntries();
      const req = httpMock.expectOne('/api/workspaces/ws-alpha/ltm?type=gotcha');
      expect(req.request.method).toBe('GET');
      req.flush({
        entries: [makeEntry('g-1', { type: 'gotcha', title: 'Watch Effect Order' })],
      });

      await loadPromise;
      fixture?.detectChanges();

      expect(component.entries().map((entry) => entry.id)).toEqual(['g-1']);
      expect(normalizedText(host().querySelector('.z-panel__title'))).toBe('Wissen durchsuchen & filtern');
      expect(queryCards()).toHaveLength(1);
    });

    it('uses the search endpoint with trimmed query and optional type filter', async () => {
      component.searchQuery = '  cookie  ';
      component.filterType = '';

      const queryOnlyPromise = component.loadEntries();
      const queryOnlyReq = httpMock.expectOne('/api/workspaces/ws-alpha/ltm/search?q=cookie');
      expect(queryOnlyReq.request.method).toBe('GET');
      queryOnlyReq.flush({ entries: [makeEntry('s-1', { title: 'Cookie Policy' })] });
      await queryOnlyPromise;
      expect(component.entries().map((entry) => entry.id)).toEqual(['s-1']);

      component.searchQuery = 'auth token';
      component.filterType = 'adr';

      const combinedPromise = component.loadEntries();
      const combinedReq = httpMock.expectOne(
        '/api/workspaces/ws-alpha/ltm/search?q=auth+token&type=adr',
      );
      expect(combinedReq.request.method).toBe('GET');
      combinedReq.flush({ entries: [] });
      await combinedPromise;
      fixture?.detectChanges();

      expect(component.entries()).toEqual([]);
      expect(component.pinnedCount()).toBe(0);
      expect(normalizedText(host().querySelector('.z-empty__title'))).toBe(
        'Noch keine Wissens-Einträge gefunden',
      );
    });

    it('resets query and type filter and reloads unfiltered entries via clearFilters', async () => {
      component.searchQuery = 'timeout';
      component.filterType = 'infra';

      component.clearFilters();

      expect(component.searchQuery).toBe('');
      expect(component.filterType).toBe('');

      const req = httpMock.expectOne('/api/workspaces/ws-alpha/ltm');
      expect(req.request.method).toBe('GET');
      req.flush({
        entries: [
          makeEntry('r-1', { pinned: true }),
          makeEntry('r-2', { pinned: false }),
        ],
      });
      await flushMicrotasks();

      expect(component.entries().map((entry) => entry.id)).toEqual(['r-1', 'r-2']);
      expect(component.pinnedCount()).toBe(1);
    });
  });

  describe('entry editing and deletion', () => {
    it('cancels and confirms deleteEntry while keeping edit state and computed signals consistent', async () => {
      const target = makeEntry('e-del', {
        type: 'adr',
        title: 'Legacy Cache',
        content: 'Remove in v2',
        tags: ['cache', 'perf'],
        pinned: true,
      });
      const mounted = mount(makeWorkspace('ws-alpha', 'Alpha Core'));
      httpMock.expectOne('/api/workspaces/ws-alpha/ltm').flush({ entries: [target] });
      await flushMicrotasks();
      mounted.detectChanges();

      component.startEdit(target);
      expect(component.editingEntryId()).toBe('e-del');
      expect(component.formTagsText).toBe('cache, perf');
      expect(component.formPinned).toBe(true);

      dialogMock.confirm.mockReturnValueOnce(of(false));
      await component.deleteEntry(target);
      httpMock.expectNone('/api/workspaces/ws-alpha/ltm/e-del');
      expect(component.entries()).toHaveLength(1);
      expect(component.editingEntryId()).toBe('e-del');

      dialogMock.confirm.mockReturnValueOnce(of(true));
      const deletePromise = component.deleteEntry(target);
      await Promise.resolve();
      const deleteReq = httpMock.expectOne('/api/workspaces/ws-alpha/ltm/e-del');
      expect(deleteReq.request.method).toBe('DELETE');
      deleteReq.flush({ deleted: 'e-del' });
      await deletePromise;
      mounted.detectChanges();

      expect(component.entries()).toEqual([]);
      expect(component.pinnedCount()).toBe(0);
      expect(component.editingEntryId()).toBe('');
      expect(component.headerSub()).toBe(
        'Langzeit-Gedächtnis & dauerhafte Blueprints für Alpha Core (0 Einträge, 0 angepinnt)',
      );
      expect(toastMock.show).toHaveBeenCalledWith('Eintrag „Legacy Cache“ gelöscht.');
    });
  });
});
