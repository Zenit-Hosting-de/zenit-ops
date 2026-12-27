import type { ComponentFixture } from '@angular/core/testing';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ZSegmentOption } from 'zenit-ui';
import type { APIEnvironment, DeepSavedAPIRequest } from '../../core/devops-deep-api.service';
import type { APIHistoryEntry, DiscoveredRoute } from '../../core/models';
import { ApiStudioExplorerPanelComponent } from './api-studio-explorer-panel.component';
import type { ExplorerTab } from './api-studio-ui.util';
import {
  ROUTE_METHOD_FILTERS,
  buildExplorerTabOptions,
  formatApiStudioNum,
  formatApiStudioTime,
} from './api-studio-ui.util';

interface ExplorerPanelInputs {
  loadingState: boolean;
  explorerTab: ExplorerTab;
  explorerTabOptions: readonly ZSegmentOption[];
  routes: DiscoveredRoute[];
  filteredRoutes: DiscoveredRoute[];
  routeSearch: string;
  routeMethodFilter: string;
  activeRouteSourceId: string | null;
  savedRequests: DeepSavedAPIRequest[];
  filteredSavedRequests: DeepSavedAPIRequest[];
  savedSearch: string;
  activeSavedId: string;
  deletingSavedId: string;
  environments: APIEnvironment[];
  historyEntries: APIHistoryEntry[];
  historySnapshotIds: ReadonlySet<string>;
}

interface Unsubscribable {
  unsubscribe(): void;
}

function makeRoute(overrides: Partial<DiscoveredRoute> = {}): DiscoveredRoute {
  return {
    id: 'route-health',
    method: 'GET',
    path: '/api/health',
    framework: 'Go net/http',
    handler: 'handleHealth',
    file: 'internal/server/health.go',
    line: 24,
    ...overrides,
  };
}

function makeSavedRequest(overrides: Partial<DeepSavedAPIRequest> = {}): DeepSavedAPIRequest {
  return {
    id: 'saved-1',
    name: 'Health Check',
    group: 'Core',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    headers: { Accept: 'application/json' },
    assertions: [{ type: 'status_eq', expected: '200' }],
    environmentId: 'env-local',
    auth: { type: 'bearer', token: '{{token}}' },
    followRedirects: true,
    updatedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeEnvironment(overrides: Partial<APIEnvironment> = {}): APIEnvironment {
  return {
    id: 'env-local',
    name: 'Local',
    variables: { baseUrl: 'http://localhost:8080' },
    updatedAt: '2026-12-27T09:00:00Z',
    ...overrides,
  };
}

function makeHistoryEntry(overrides: Partial<APIHistoryEntry> = {}): APIHistoryEntry {
  return {
    id: 'hist-1',
    timestamp: '2026-12-27T10:05:00Z',
    method: 'GET',
    url: 'http://localhost:8080/api/health',
    statusCode: 200,
    latencyMs: 42,
    allPassed: true,
    ...overrides,
  };
}

function defaultInputs(): ExplorerPanelInputs {
  return {
    loadingState: false,
    explorerTab: 'routes',
    explorerTabOptions: buildExplorerTabOptions(0, 0, 0),
    routes: [],
    filteredRoutes: [],
    routeSearch: '',
    routeMethodFilter: 'ALL',
    activeRouteSourceId: null,
    savedRequests: [],
    filteredSavedRequests: [],
    savedSearch: '',
    activeSavedId: '',
    deletingSavedId: '',
    environments: [],
    historyEntries: [],
    historySnapshotIds: new Set<string>(),
  };
}

function requireEl<T extends Element>(parent: ParentNode, selector: string): T {
  const el = parent.querySelector<T>(selector);
  expect(el, selector).not.toBeNull();
  if (!el) {
    throw new Error(`Expected element "${selector}" to exist`);
  }
  return el;
}

function badgeStatusModifiers(badge: Element): string[] {
  return ['z-badge--info', 'z-badge--success', 'z-badge--warning', 'z-badge--danger'].filter(
    (cls) => badge.classList.contains(cls),
  );
}

function cardModifiers(card: Element): string[] {
  return [
    'api-item-card--selected',
    'api-item-card--info',
    'api-item-card--success',
    'api-item-card--warning',
    'api-item-card--danger',
  ].filter((cls) => card.classList.contains(cls));
}

describe('ApiStudioExplorerPanelComponent', () => {
  let fixture: ComponentFixture<ApiStudioExplorerPanelComponent>;
  let component: ApiStudioExplorerPanelComponent;
  let subscriptions: Unsubscribable[];

  const host = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    host().querySelector<T>(selector);

  const getAll = <T extends HTMLElement>(selector: string): T[] =>
    Array.from(host().querySelectorAll<T>(selector));

  const findButtonByText = (parent: ParentNode, label: string): HTMLButtonElement | undefined =>
    Array.from(parent.querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      (btn.textContent ?? '').includes(label),
    );

  const track = (sub: Unsubscribable): void => {
    subscriptions.push(sub);
  };

  function applyInputs(overrides: Partial<ExplorerPanelInputs> = {}): void {
    const next: ExplorerPanelInputs = { ...defaultInputs(), ...overrides };
    fixture.componentRef.setInput('loadingState', next.loadingState);
    fixture.componentRef.setInput('explorerTab', next.explorerTab);
    fixture.componentRef.setInput('explorerTabOptions', next.explorerTabOptions);
    fixture.componentRef.setInput('routes', next.routes);
    fixture.componentRef.setInput('filteredRoutes', next.filteredRoutes);
    fixture.componentRef.setInput('routeSearch', next.routeSearch);
    fixture.componentRef.setInput('routeMethodFilter', next.routeMethodFilter);
    fixture.componentRef.setInput('activeRouteSourceId', next.activeRouteSourceId);
    fixture.componentRef.setInput('savedRequests', next.savedRequests);
    fixture.componentRef.setInput('filteredSavedRequests', next.filteredSavedRequests);
    fixture.componentRef.setInput('savedSearch', next.savedSearch);
    fixture.componentRef.setInput('activeSavedId', next.activeSavedId);
    fixture.componentRef.setInput('deletingSavedId', next.deletingSavedId);
    fixture.componentRef.setInput('environments', next.environments);
    fixture.componentRef.setInput('historyEntries', next.historyEntries);
    fixture.componentRef.setInput('historySnapshotIds', next.historySnapshotIds);
    fixture.detectChanges();
  }

  beforeEach(async () => {
    subscriptions = [];
    await TestBed.configureTestingModule({
      imports: [ApiStudioExplorerPanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(ApiStudioExplorerPanelComponent);
    component = fixture.componentInstance;
    applyInputs();
  });

  afterEach(() => {
    for (const sub of subscriptions) {
      sub.unsubscribe();
    }
    subscriptions = [];
    vi.restoreAllMocks();
    fixture.destroy();
    TestBed.resetTestingModule();
  });

  describe('header actions and tab segment', () => {
    it('renders the panel heading, emits scan when clicked, and marks scan button busy while loading', () => {
      const scanSpy = vi.fn<() => void>();
      track(component.scan.subscribe(scanSpy));

      expect(requireEl(host(), 'h2.z-panel__title').textContent?.trim()).toBe('Endpoint-Explorer');

      const scanBtn = findButtonByText(host(), 'Scannen');
      expect(scanBtn).toBeDefined();
      expect(scanBtn?.textContent).toContain('Scannen');
      expect(scanBtn?.getAttribute('aria-busy')).toBeNull();
      expect(scanBtn?.getAttribute('aria-disabled')).toBeNull();
      expect(scanBtn?.querySelector('z-spinner')).toBeNull();

      scanBtn?.click();
      expect(scanSpy).toHaveBeenCalledTimes(1);

      applyInputs({ loadingState: true });
      const loadingScanBtn = findButtonByText(host(), 'Scannen');
      expect(loadingScanBtn?.getAttribute('aria-busy')).toBe('true');
      expect(loadingScanBtn?.getAttribute('aria-disabled')).toBe('true');
      expect(loadingScanBtn?.querySelector('z-spinner')).not.toBeNull();
    });

    it('renders segment options, sets aria-pressed, and emits explorerTabChange only for a different tab', () => {
      const tabChangeSpy = vi.fn<(tab: string) => void>();
      track(component.explorerTabChange.subscribe(tabChangeSpy));

      applyInputs({
        explorerTab: 'routes',
        explorerTabOptions: buildExplorerTabOptions(3, 2, 5),
      });

      const segment = requireEl<HTMLElement>(host(), 'z-segment');
      expect(segment.getAttribute('role')).toBe('group');
      expect(segment.getAttribute('aria-label')).toBe('Endpoint-Explorer Bereiche');

      const tabButtons = Array.from(segment.querySelectorAll<HTMLButtonElement>('button'));
      expect(tabButtons.map((btn) => btn.textContent?.trim())).toEqual([
        'Routen (3)',
        'Gespeichert (2)',
        'Verlauf (5)',
      ]);
      expect(tabButtons.map((btn) => btn.getAttribute('aria-pressed'))).toEqual([
        'true',
        'false',
        'false',
      ]);

      tabButtons[0].click();
      expect(tabChangeSpy).not.toHaveBeenCalled();

      tabButtons[1].click();
      tabButtons[2].click();
      expect(tabChangeSpy).toHaveBeenNthCalledWith(1, 'saved');
      expect(tabChangeSpy).toHaveBeenNthCalledWith(2, 'history');

      applyInputs({
        explorerTab: 'saved',
        explorerTabOptions: buildExplorerTabOptions(3, 2, 5),
      });
      expect(tabButtons.map((btn) => btn.getAttribute('aria-pressed'))).toEqual([
        'false',
        'true',
        'false',
      ]);
    });
  });

  describe('routes tab', () => {
    it('shows scanning copy when loading with no routes, and keeps list visible when loading with existing routes', () => {
      applyInputs({ loadingState: true, explorerTab: 'routes', routes: [], filteredRoutes: [] });

      expect(getEl('p.api-muted-p')?.textContent).toContain(
        'Scanne Quellcode & OpenAPI-Spezifikationen nach Endpunkten…',
      );
      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).toBeNull();

      const route = makeRoute();
      applyInputs({
        loadingState: true,
        explorerTab: 'routes',
        routes: [route],
        filteredRoutes: [route],
      });

      expect(getEl('p.api-muted-p')).toBeNull();
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).not.toBeNull();
      expect(getAll('button.api-item-card')).toHaveLength(1);
    });

    it('renders distinct empty states for no discovered routes vs. no filtered matches', () => {
      applyInputs({ explorerTab: 'routes', routes: [], filteredRoutes: [] });

      expect(requireEl(host(), 'z-empty-state .z-empty__title').textContent?.trim()).toBe(
        'Keine Routen entdeckt',
      );
      expect(requireEl(host(), 'z-empty-state .z-empty__body').textContent).toContain(
        'Im Workspace wurden keine statisch erkennbaren HTTP-Routen gefunden.',
      );
      expect(getEl('[aria-label="Gespeicherte API-Requests"]')).toBeNull();
      expect(getEl('[aria-label="Verlauf ausgeführter API-Requests"]')).toBeNull();

      applyInputs({
        explorerTab: 'routes',
        routes: [makeRoute({ id: 'r-1' }), makeRoute({ id: 'r-2', path: '/api/users' })],
        filteredRoutes: [],
      });

      expect(requireEl(host(), 'z-empty-state .z-empty__title').textContent?.trim()).toBe(
        'Keine passenden Routen',
      );
      expect(requireEl(host(), 'z-empty-state .z-empty__body').textContent).toContain(
        'Passe Suchbegriff oder Methoden-Filter an, um alle 2 entdeckten Routen zu sehen.',
      );
    });

    it('binds search input and method filter select and emits change outputs', async () => {
      const searchSpy = vi.fn<(value: string) => void>();
      const methodSpy = vi.fn<(value: string) => void>();
      track(component.routeSearchChange.subscribe(searchSpy));
      track(component.routeMethodFilterChange.subscribe(methodSpy));

      applyInputs({
        explorerTab: 'routes',
        routeSearch: 'health',
        routeMethodFilter: 'POST',
      });
      await fixture.whenStable();
      fixture.detectChanges();

      const searchInput = requireEl<HTMLInputElement>(
        host(),
        'input[aria-label="Routen durchsuchen"]',
      );
      const methodSelect = requireEl<HTMLSelectElement>(
        host(),
        'select[aria-label="Nach HTTP-Methode filtern"]',
      );

      expect(searchInput.value).toBe('health');
      expect(searchInput.getAttribute('placeholder')).toBe('Pfad, Datei, Handler…');
      expect(methodSelect.value).toBe('POST');
      expect(
        Array.from(methodSelect.options).map((opt) => ({
          value: opt.value,
          label: opt.textContent?.trim() ?? '',
        })),
      ).toEqual(ROUTE_METHOD_FILTERS.map((opt) => ({ value: opt.value, label: opt.label })));

      searchInput.value = 'users';
      searchInput.dispatchEvent(new Event('input'));
      methodSelect.value = 'DELETE';
      methodSelect.dispatchEvent(new Event('change'));

      expect(searchSpy).toHaveBeenCalledWith('users');
      expect(methodSpy).toHaveBeenCalledWith('DELETE');
    });

    it('renders method/selection modifiers, optional layer and handler metadata, and emits selectRoute', () => {
      const selectSpy = vi.fn<(route: DiscoveredRoute) => void>();
      track(component.selectRoute.subscribe(selectSpy));

      const routes: DiscoveredRoute[] = [
        makeRoute({
          id: 'r-selected',
          method: 'GET',
          path: '/api/selected',
          framework: 'Go net/http',
          layerName: 'Backend',
          handler: 'handleSelected',
          file: 'internal/selected.go',
          line: 10,
        }),
        makeRoute({
          id: 'r-get',
          method: 'get',
          path: '/api/get',
          framework: 'Express',
          handler: '',
          file: 'src/get.ts',
          line: 11,
        }),
        makeRoute({
          id: 'r-post',
          method: 'POST',
          path: '/api/post',
          framework: 'Express',
          file: 'src/post.ts',
          line: 12,
        }),
        makeRoute({
          id: 'r-put',
          method: 'PUT',
          path: '/api/put',
          framework: 'FastAPI',
          file: 'app/put.py',
          line: 13,
        }),
        makeRoute({
          id: 'r-patch',
          method: 'PATCH',
          path: '/api/patch',
          framework: 'FastAPI',
          file: 'app/patch.py',
          line: 14,
        }),
        makeRoute({
          id: 'r-delete',
          method: 'DELETE',
          path: '/api/delete',
          framework: 'NestJS',
          file: 'src/delete.ts',
          line: 15,
        }),
        makeRoute({
          id: 'r-options',
          method: 'OPTIONS',
          path: '/api/options',
          framework: 'Go net/http',
          file: 'internal/options.go',
          line: 16,
        }),
        makeRoute({
          id: 'r-any',
          method: 'ANY',
          path: '/api/any',
          framework: 'Gin',
          file: 'internal/any.go',
          line: 17,
        }),
        makeRoute({
          id: 'r-empty',
          method: '',
          path: '/api/default',
          framework: 'Gin',
          file: 'internal/default.go',
          line: 18,
        }),
      ];

      applyInputs({
        explorerTab: 'routes',
        routes,
        filteredRoutes: routes,
        activeRouteSourceId: 'r-selected',
      });

      const list = requireEl<HTMLElement>(host(), '[role="list"][aria-label="Entdeckte API-Routen"]');
      const cards = Array.from(list.querySelectorAll<HTMLButtonElement>('button.api-item-card'));
      expect(cards).toHaveLength(routes.length);

      expect(cardModifiers(cards[0])).toEqual(['api-item-card--selected']);
      expect(cardModifiers(cards[1])).toEqual(['api-item-card--info']);
      expect(cardModifiers(cards[2])).toEqual(['api-item-card--success']);
      expect(cardModifiers(cards[3])).toEqual(['api-item-card--warning']);
      expect(cardModifiers(cards[4])).toEqual(['api-item-card--warning']);
      expect(cardModifiers(cards[5])).toEqual(['api-item-card--danger']);
      expect(cardModifiers(cards[6])).toEqual([]);
      expect(cardModifiers(cards[7])).toEqual([]);
      expect(cardModifiers(cards[8])).toEqual(['api-item-card--info']);

      const expectedBadges: readonly { label: string; mods: string[] }[] = [
        { label: 'GET', mods: ['z-badge--info'] },
        { label: 'GET', mods: ['z-badge--info'] },
        { label: 'POST', mods: ['z-badge--success'] },
        { label: 'PUT', mods: ['z-badge--warning'] },
        { label: 'PATCH', mods: ['z-badge--warning'] },
        { label: 'DELETE', mods: ['z-badge--danger'] },
        { label: 'OPTIONS', mods: ['z-badge--info'] },
        { label: 'ANY', mods: [] },
        { label: 'GET', mods: ['z-badge--info'] },
      ];

      cards.forEach((card, idx) => {
        const methodBadge = requireEl(card, '.z-cluster z-badge');
        expect(methodBadge.textContent?.trim()).toBe(expectedBadges[idx].label);
        expect(badgeStatusModifiers(methodBadge)).toEqual(expectedBadges[idx].mods);
      });

      const selectedBadges = Array.from(cards[0].querySelectorAll('.z-cluster z-badge')).map((b) =>
        b.textContent?.trim(),
      );
      expect(selectedBadges).toEqual(['GET', 'Go net/http', 'Backend']);
      expect(requireEl(cards[0], '.api-path-text').textContent?.trim()).toBe('/api/selected');
      expect(requireEl(cards[0], '.api-path-text').getAttribute('title')).toBe('/api/selected');
      expect(requireEl(cards[0], '.api-source-line').textContent?.trim()).toBe(
        'internal/selected.go:10',
      );
      expect(requireEl(cards[0], '.api-source-line').getAttribute('title')).toBe(
        'internal/selected.go:10',
      );
      expect(requireEl(cards[0], '.caption.z-muted.api-truncate').textContent?.trim()).toBe(
        'handleSelected',
      );

      const getBadges = Array.from(cards[1].querySelectorAll('.z-cluster z-badge')).map((b) =>
        b.textContent?.trim(),
      );
      expect(getBadges).toEqual(['GET', 'Express']);
      expect(cards[1].querySelector('.caption.z-muted.api-truncate')).toBeNull();

      cards[2].click();
      expect(selectSpy).toHaveBeenCalledTimes(1);
      expect(selectSpy).toHaveBeenCalledWith(routes[2]);
    });
  });

  describe('saved requests tab', () => {
    it('shows the saved search input only when more than 3 saved requests exist and emits savedSearchChange', async () => {
      const searchSpy = vi.fn<(value: string) => void>();
      track(component.savedSearchChange.subscribe(searchSpy));

      const threeSaved = [
        makeSavedRequest({ id: 's-1' }),
        makeSavedRequest({ id: 's-2', name: 'Users' }),
        makeSavedRequest({ id: 's-3', name: 'Orders' }),
      ];

      applyInputs({
        explorerTab: 'saved',
        savedRequests: threeSaved,
        filteredSavedRequests: threeSaved,
      });
      await fixture.whenStable();
      fixture.detectChanges();

      expect(getEl('input[aria-label="Gespeicherte Requests durchsuchen"]')).toBeNull();

      const fourSaved = [...threeSaved, makeSavedRequest({ id: 's-4', name: 'Billing' })];
      applyInputs({
        explorerTab: 'saved',
        savedRequests: fourSaved,
        filteredSavedRequests: fourSaved,
        savedSearch: 'bill',
      });
      await fixture.whenStable();
      fixture.detectChanges();

      const searchInput = requireEl<HTMLInputElement>(
        host(),
        'input[aria-label="Gespeicherte Requests durchsuchen"]',
      );
      expect(searchInput.value).toBe('bill');
      expect(searchInput.getAttribute('placeholder')).toBe('Name, URL oder Gruppe…');

      searchInput.value = 'core';
      searchInput.dispatchEvent(new Event('input'));
      expect(searchSpy).toHaveBeenCalledWith('core');
    });

    it('renders distinct empty states for no saved requests vs. no search hits', () => {
      applyInputs({ explorerTab: 'saved', savedRequests: [], filteredSavedRequests: [] });

      expect(requireEl(host(), 'z-empty-state .z-empty__title').textContent?.trim()).toBe(
        'Noch keine gespeicherten Requests',
      );
      expect(requireEl(host(), 'z-empty-state .z-empty__body').textContent).toContain('Speichern');
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).toBeNull();
      expect(getEl('[aria-label="Verlauf ausgeführter API-Requests"]')).toBeNull();

      applyInputs({
        explorerTab: 'saved',
        savedRequests: [makeSavedRequest()],
        filteredSavedRequests: [],
      });

      expect(requireEl(host(), 'z-empty-state .z-empty__title').textContent?.trim()).toBe(
        'Keine Treffer',
      );
      expect(requireEl(host(), 'z-empty-state .z-empty__body').textContent).toContain(
        'Kein gespeicherter Request passt zum aktuellen Suchbegriff.',
      );
    });

    it('renders selection, group, singular/plural assertions, auth, environment, and timestamp metadata', () => {
      const envs = [makeEnvironment({ id: 'env-local', name: 'Local' })];
      const saved: DeepSavedAPIRequest[] = [
        makeSavedRequest({
          id: 's-1',
          name: 'Health Check',
          group: 'Core',
          method: 'POST',
          url: 'http://localhost:8080/api/health',
          assertions: [{ type: 'status_eq', expected: '200' }],
          auth: { type: 'bearer', token: '{{token}}' },
          environmentId: 'env-local',
          updatedAt: '2026-12-27T10:00:00Z',
        }),
        makeSavedRequest({
          id: 's-2',
          name: 'List Users',
          group: '',
          method: 'GET',
          url: 'http://localhost:8080/api/users',
          assertions: [{ type: 'status_2xx' }, { type: 'latency_lt_ms', expected: '500' }],
          auth: { type: 'basic', username: 'u', password: 'p' },
          environmentId: 'env-missing',
          updatedAt: '',
        }),
        makeSavedRequest({
          id: 's-3',
          name: 'Admin Ping',
          group: undefined,
          method: 'DELETE',
          url: 'http://localhost:8080/api/admin',
          assertions: [],
          auth: { type: 'api_key', headerName: 'X-Key', value: '{{key}}' },
          environmentId: undefined,
          updatedAt: '',
        }),
        makeSavedRequest({
          id: 's-4',
          name: 'Public Status',
          group: undefined,
          method: 'PATCH',
          url: 'http://localhost:8080/status',
          assertions: undefined,
          auth: { type: 'none' },
          environmentId: '',
          updatedAt: '',
        }),
      ];

      applyInputs({
        explorerTab: 'saved',
        savedRequests: saved,
        filteredSavedRequests: saved,
        activeSavedId: 's-1',
        environments: envs,
      });

      const list = requireEl<HTMLElement>(
        host(),
        '[role="list"][aria-label="Gespeicherte API-Requests"]',
      );
      const cards = Array.from(list.querySelectorAll<HTMLElement>('.api-saved-card'));
      expect(cards).toHaveLength(4);

      expect(cards[0].classList.contains('api-saved-card--selected')).toBe(true);
      expect(cards[1].classList.contains('api-saved-card--selected')).toBe(false);

      const headerRows = cards.map((card) => card.querySelectorAll<HTMLElement>('.api-row-between')[0]);
      const metaRows = cards.map((card) => card.querySelectorAll<HTMLElement>('.api-row-between')[1]);

      const card0HeaderBadges = Array.from(headerRows[0].querySelectorAll('z-badge')).map((b) =>
        b.textContent?.trim(),
      );
      expect(card0HeaderBadges).toEqual(['POST', 'Core']);
      expect(badgeStatusModifiers(requireEl(headerRows[0], 'z-badge'))).toEqual(['z-badge--success']);
      expect(requireEl(headerRows[0], '.title-sm').textContent?.trim()).toBe('Health Check');
      expect(requireEl(cards[0], '.api-path-text').textContent?.trim()).toBe(
        'http://localhost:8080/api/health',
      );
      expect(requireEl(cards[0], '.api-path-text').getAttribute('title')).toBe(
        'http://localhost:8080/api/health',
      );
      expect(Array.from(metaRows[0].querySelectorAll('z-badge')).map((b) => b.textContent?.trim())).toEqual([
        '1 Assertion',
        'Bearer Token',
        'Env: Local',
      ]);
      expect(badgeStatusModifiers(requireEl(metaRows[0], 'z-badge'))).toEqual(['z-badge--info']);
      expect(requireEl(metaRows[0], '.caption.z-subtle').textContent?.trim()).toBe(
        formatApiStudioTime('2026-12-27T10:00:00Z'),
      );

      expect(Array.from(headerRows[1].querySelectorAll('z-badge')).map((b) => b.textContent?.trim())).toEqual([
        'GET',
      ]);
      expect(Array.from(metaRows[1].querySelectorAll('z-badge')).map((b) => b.textContent?.trim())).toEqual([
        '2 Assertions',
        'Basic Auth',
      ]);
      expect(metaRows[1].querySelector('.caption.z-subtle')).toBeNull();

      expect(Array.from(metaRows[2].querySelectorAll('z-badge')).map((b) => b.textContent?.trim())).toEqual([
        'API Key',
      ]);
      expect(metaRows[3].querySelectorAll('z-badge')).toHaveLength(0);
    });

    it('emits loadSaved and deleteSaved and locks only the card currently being deleted', () => {
      const loadSpy = vi.fn<(req: DeepSavedAPIRequest) => void>();
      const deleteSpy = vi.fn<(req: DeepSavedAPIRequest) => void>();
      track(component.loadSaved.subscribe(loadSpy));
      track(component.deleteSaved.subscribe(deleteSpy));

      const first = makeSavedRequest({ id: 's-1', name: 'First' });
      const second = makeSavedRequest({ id: 's-2', name: 'Second' });

      applyInputs({
        explorerTab: 'saved',
        savedRequests: [first, second],
        filteredSavedRequests: [first, second],
        deletingSavedId: 's-1',
      });

      const cards = getAll('.api-saved-card');
      expect(cards).toHaveLength(2);

      const loadBtnFirst = findButtonByText(cards[0], 'Laden');
      expect(loadBtnFirst?.textContent).toContain('Laden');
      loadBtnFirst?.click();
      expect(loadSpy).toHaveBeenCalledTimes(1);
      expect(loadSpy).toHaveBeenCalledWith(first);

      const deleteBtnFirst = requireEl<HTMLButtonElement>(
        cards[0],
        'button[aria-label="Gespeicherten Request löschen"]',
      );
      const deleteBtnSecond = requireEl<HTMLButtonElement>(
        cards[1],
        'button[aria-label="Gespeicherten Request löschen"]',
      );

      expect(deleteBtnFirst.disabled).toBe(true);
      expect(deleteBtnFirst.getAttribute('aria-busy')).toBe('true');
      expect(deleteBtnFirst.getAttribute('aria-disabled')).toBeNull();
      expect(deleteBtnFirst.querySelector('z-spinner')).not.toBeNull();

      expect(deleteBtnSecond.disabled).toBe(false);
      expect(deleteBtnSecond.getAttribute('aria-busy')).toBeNull();
      expect(deleteBtnSecond.querySelector('z-spinner')).toBeNull();

      deleteBtnFirst.click();
      expect(deleteSpy).not.toHaveBeenCalled();

      deleteBtnSecond.click();
      expect(deleteSpy).toHaveBeenCalledTimes(1);
      expect(deleteSpy).toHaveBeenCalledWith(second);
    });
  });

  describe('history tab', () => {
    it('renders the empty state when historyEntries is empty', () => {
      applyInputs({ explorerTab: 'history', historyEntries: [] });

      expect(requireEl(host(), 'z-empty-state .z-empty__title').textContent?.trim()).toBe(
        'Noch kein Ausführungsverlauf',
      );
      expect(requireEl(host(), 'z-empty-state .z-empty__body').textContent).toContain(
        'Sende rechts deinen ersten HTTP-Request',
      );
      expect(getEl('[aria-label="Entdeckte API-Routen"]')).toBeNull();
      expect(getEl('[aria-label="Gespeicherte API-Requests"]')).toBeNull();
    });

    it('renders status modifiers, badges, snapshot indicators, formatted metrics, and emits loadHistory', () => {
      const loadHistorySpy = vi.fn<(entry: APIHistoryEntry) => void>();
      track(component.loadHistory.subscribe(loadHistorySpy));

      const entries: APIHistoryEntry[] = [
        makeHistoryEntry({
          id: 'h-ok',
          method: 'GET',
          url: 'http://localhost:8080/ok',
          statusCode: 200,
          latencyMs: 42,
          allPassed: true,
          timestamp: '2026-12-27T10:05:00Z',
        }),
        makeHistoryEntry({
          id: 'h-assert-fail',
          method: 'POST',
          url: 'http://localhost:8080/assert-fail',
          statusCode: 200,
          latencyMs: 1250,
          allPassed: false,
          timestamp: '2026-12-27T10:06:00Z',
        }),
        makeHistoryEntry({
          id: 'h-redirect',
          method: 'HEAD',
          url: 'http://localhost:8080/redirect',
          statusCode: 302,
          latencyMs: 15,
          allPassed: true,
          timestamp: '2026-12-27T10:07:00Z',
        }),
        makeHistoryEntry({
          id: 'h-404-pass',
          method: 'GET',
          url: 'http://localhost:8080/expected-404',
          statusCode: 404,
          latencyMs: 28,
          allPassed: true,
          timestamp: '2026-12-27T10:08:00Z',
        }),
        makeHistoryEntry({
          id: 'h-404-fail',
          method: 'PUT',
          url: 'http://localhost:8080/missing',
          statusCode: 404,
          latencyMs: 31,
          allPassed: false,
          timestamp: '2026-12-27T10:09:00Z',
        }),
        makeHistoryEntry({
          id: 'h-503',
          method: 'DELETE',
          url: 'http://localhost:8080/down',
          statusCode: 503,
          latencyMs: 500,
          allPassed: false,
          timestamp: '2026-12-27T10:10:00Z',
        }),
        makeHistoryEntry({
          id: 'h-net-err',
          method: 'GET',
          url: 'http://localhost:8080/timeout',
          statusCode: 0,
          latencyMs: 15000,
          allPassed: false,
          error: 'Timeout',
          timestamp: '2026-12-27T10:11:00Z',
        }),
        makeHistoryEntry({
          id: '',
          method: 'GET',
          url: 'http://localhost:8080/err-with-200',
          statusCode: 200,
          latencyMs: 19,
          allPassed: true,
          error: 'Stream aborted',
          timestamp: '2026-12-27T10:12:00Z',
        }),
      ];

      applyInputs({
        explorerTab: 'history',
        historyEntries: entries,
        historySnapshotIds: new Set<string>(['h-ok', '']),
      });

      const list = requireEl<HTMLElement>(
        host(),
        '[role="list"][aria-label="Verlauf ausgeführter API-Requests"]',
      );
      const cards = Array.from(list.querySelectorAll<HTMLButtonElement>('button.api-item-card'));
      expect(cards).toHaveLength(entries.length);

      const expectedCards: readonly {
        cardMods: string[];
        methodLabel: string;
        statusLabel: string;
        statusMods: string[];
        rightBadges: string[];
        resultMods: string[];
      }[] = [
        {
          cardMods: ['api-item-card--success'],
          methodLabel: 'GET',
          statusLabel: '200',
          statusMods: ['z-badge--success'],
          rightBadges: ['Vollständig', 'OK'],
          resultMods: ['z-badge--success'],
        },
        {
          cardMods: ['api-item-card--danger'],
          methodLabel: 'POST',
          statusLabel: '200',
          statusMods: ['z-badge--success'],
          rightBadges: ['Fehlgeschlagen'],
          resultMods: ['z-badge--danger'],
        },
        {
          cardMods: [],
          methodLabel: 'HEAD',
          statusLabel: '302',
          statusMods: ['z-badge--info'],
          rightBadges: ['OK'],
          resultMods: ['z-badge--success'],
        },
        {
          cardMods: ['api-item-card--warning'],
          methodLabel: 'GET',
          statusLabel: '404',
          statusMods: ['z-badge--warning'],
          rightBadges: ['OK'],
          resultMods: ['z-badge--success'],
        },
        {
          cardMods: ['api-item-card--warning', 'api-item-card--danger'],
          methodLabel: 'PUT',
          statusLabel: '404',
          statusMods: ['z-badge--warning'],
          rightBadges: ['Fehlgeschlagen'],
          resultMods: ['z-badge--danger'],
        },
        {
          cardMods: ['api-item-card--danger'],
          methodLabel: 'DELETE',
          statusLabel: '503',
          statusMods: ['z-badge--danger'],
          rightBadges: ['Fehlgeschlagen'],
          resultMods: ['z-badge--danger'],
        },
        {
          cardMods: ['api-item-card--danger'],
          methodLabel: 'GET',
          statusLabel: 'Fehler',
          statusMods: ['z-badge--danger'],
          rightBadges: ['Fehlgeschlagen'],
          resultMods: ['z-badge--danger'],
        },
        {
          cardMods: ['api-item-card--danger'],
          methodLabel: 'GET',
          statusLabel: '200',
          statusMods: ['z-badge--danger'],
          rightBadges: ['Fehlgeschlagen'],
          resultMods: ['z-badge--danger'],
        },
      ];

      cards.forEach((card, idx) => {
        const expected = expectedCards[idx];
        const entry = entries[idx];
        const clusters = card.querySelectorAll<HTMLElement>('.api-row-between .z-cluster');
        const leftBadges = Array.from(clusters[0].querySelectorAll('z-badge'));
        const rightBadges = Array.from(clusters[1].querySelectorAll('z-badge'));

        expect(cardModifiers(card)).toEqual(expected.cardMods);
        expect(leftBadges[0].textContent?.trim()).toBe(expected.methodLabel);
        expect(leftBadges[1].textContent?.trim()).toBe(expected.statusLabel);
        expect(badgeStatusModifiers(leftBadges[1])).toEqual(expected.statusMods);
        expect(rightBadges.map((b) => b.textContent?.trim())).toEqual(expected.rightBadges);
        expect(badgeStatusModifiers(rightBadges[rightBadges.length - 1])).toEqual(expected.resultMods);
        if (expected.rightBadges.includes('Vollständig')) {
          expect(badgeStatusModifiers(rightBadges[0])).toEqual(['z-badge--info']);
        }

        expect(requireEl(card, '.api-path-text').textContent?.trim()).toBe(entry.url);
        expect(requireEl(card, '.api-path-text').getAttribute('title')).toBe(entry.url);
        expect(requireEl(card, '.caption.z-mono.z-muted').textContent?.trim()).toBe(
          `${formatApiStudioNum(entry.latencyMs)}\u00a0ms`,
        );
        expect(requireEl(card, '.caption.z-subtle').textContent?.trim()).toBe(
          formatApiStudioTime(entry.timestamp),
        );
      });

      cards[1].click();
      expect(loadHistorySpy).toHaveBeenCalledTimes(1);
      expect(loadHistorySpy).toHaveBeenCalledWith(entries[1]);
    });
  });

  describe('helper methods', () => {
    it('resolves environment names and history snapshot membership safely', () => {
      applyInputs({
        environments: [
          makeEnvironment({ id: 'env-local', name: 'Local' }),
          makeEnvironment({ id: 'env-stage', name: 'Staging' }),
        ],
        historySnapshotIds: new Set<string>(['hist-1', '']),
      });

      expect(component.environmentNameById(undefined)).toBe('');
      expect(component.environmentNameById('')).toBe('');
      expect(component.environmentNameById('env-unknown')).toBe('');
      expect(component.environmentNameById('env-stage')).toBe('Staging');

      expect(component.hasHistorySnapshot('')).toBe(false);
      expect(component.hasHistorySnapshot('hist-missing')).toBe(false);
      expect(component.hasHistorySnapshot('hist-1')).toBe(true);
    });
  });
});
