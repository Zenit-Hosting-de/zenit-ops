import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { ZToast } from 'zenit-ui';
import type {
  APIConnectionMap,
  APIConnectionSummary,
  APIEndpointConnection,
  APIGroupSummary,
} from '../../core/graph-intel-api.service';
import { GraphApiConnectionsComponent } from './graph-api-connections.component';
import { MAX_DIAGRAM_ENDPOINTS } from './graph-api-connections.util';

function makeEndpoint(overrides: Partial<APIEndpointConnection> = {}): APIEndpointConnection {
  return {
    id: 'ep-matched',
    method: 'GET',
    path: '/api/health',
    normPath: '/api/health',
    group: 'health',
    status: 'matched',
    backendLayer: 'backend',
    backendFile: 'internal/server/server.go',
    backendLine: 42,
    backendHandler: 'handleHealth',
    backendQueryParams: ['verbose'],
    frontendCallers: [
      {
        layer: 'frontend',
        file: 'frontend/src/app/core/api.service.ts',
        line: 18,
        method: 'GET',
        rawUrl: '/api/health',
        queryParams: ['verbose'],
        responseType: 'HealthStatus',
        status: 'matched',
      },
    ],
    mismatchDetails: [],
    graphNodeId: 'route:GET:/api/health',
    ...overrides,
  };
}

function makeGroup(overrides: Partial<APIGroupSummary> = {}): APIGroupSummary {
  return {
    group: 'health',
    totalEndpoints: 1,
    matchedCount: 1,
    methodMismatchCount: 0,
    brokenCallCount: 0,
    unusedRouteCount: 0,
    callerCount: 1,
    ...overrides,
  };
}

function makeSummary(overrides: Partial<APIConnectionSummary> = {}): APIConnectionSummary {
  return {
    totalEndpoints: 1,
    totalBackendRoutes: 1,
    totalFrontendCalls: 1,
    matchedCount: 1,
    methodMismatchCount: 0,
    brokenCallCount: 0,
    unusedRouteCount: 0,
    crossRepoConnections: 0,
    coveragePercent: 100,
    healthGrade: 'A',
    groups: [makeGroup()],
    summary: '1 von 1 Endpunkten verifiziert.',
    ...overrides,
  };
}

function makeApiMap(overrides: Partial<APIConnectionMap> = {}): APIConnectionMap {
  return {
    summary: makeSummary(),
    endpoints: [makeEndpoint()],
    graphNodes: [],
    graphEdges: [],
    ...overrides,
  };
}

function makeMultiEndpointMap(): APIConnectionMap {
  const matched = makeEndpoint();
  const mismatch = makeEndpoint({
    id: 'ep-mismatch',
    method: 'POST',
    path: '/api/workspaces',
    normPath: '/api/workspaces',
    group: 'workspaces',
    status: 'method_mismatch',
    backendLayer: 'backend',
    backendFile: 'internal/server/workspaces.go',
    backendLine: 88,
    backendHandler: 'handleWorkspaces',
    backendQueryParams: ['id'],
    frontendCallers: [
      {
        layer: 'frontend',
        file: 'frontend/src/app/core/workspace-api.service.ts',
        line: 24,
        method: 'PUT',
        rawUrl: '/api/workspaces',
        queryParams: ['force'],
        requestType: 'WorkspacePayload',
        responseType: 'Workspace',
        status: 'method_mismatch',
        note: 'Frontend nutzt PUT statt POST',
      },
    ],
    mismatchDetails: ['HTTP-Methoden-Konflikt: PUT vs POST'],
    graphNodeId: 'route:POST:/api/workspaces',
  });
  const broken: APIEndpointConnection = {
    id: 'ep-broken',
    method: 'DELETE',
    path: '/api/legacy/items',
    normPath: '/api/legacy/items',
    group: 'legacy',
    status: 'broken_call',
    frontendCallers: [
      {
        layer: 'frontend',
        file: 'frontend/src/app/features/legacy/legacy.service.ts',
        line: 12,
        method: 'DELETE',
        rawUrl: '/api/legacy/items',
        status: 'broken_call',
      },
    ],
    mismatchDetails: ['Keine passende Backend-Route gefunden'],
    graphNodeId: 'route:DELETE:/api/legacy/items',
  };
  const unused: APIEndpointConnection = {
    id: 'ep-unused',
    method: 'GET',
    path: '/api/internal/metrics',
    normPath: '/api/internal/metrics',
    group: 'internal',
    status: 'unused_route',
    backendLayer: 'backend',
    backendFile: 'internal/server/metrics.go',
    backendLine: 19,
    backendHandler: 'handleMetrics',
    backendQueryParams: [],
    frontendCallers: [],
    mismatchDetails: [],
  };

  return makeApiMap({
    summary: makeSummary({
      totalEndpoints: 4,
      totalBackendRoutes: 3,
      totalFrontendCalls: 3,
      matchedCount: 1,
      methodMismatchCount: 1,
      brokenCallCount: 1,
      unusedRouteCount: 1,
      crossRepoConnections: 1,
      coveragePercent: 50,
      healthGrade: 'C',
      groups: [
        makeGroup({ group: 'health' }),
        makeGroup({
          group: 'workspaces',
          matchedCount: 0,
          methodMismatchCount: 1,
        }),
        makeGroup({
          group: 'legacy',
          matchedCount: 0,
          brokenCallCount: 1,
        }),
        makeGroup({
          group: 'internal',
          matchedCount: 0,
          unusedRouteCount: 1,
          callerCount: 0,
        }),
      ],
      summary: '4 Endpunkte analysiert: 2 kritische Contract-Abweichungen.',
    }),
    endpoints: [matched, mismatch, broken, unused],
  });
}

function makeEmptyMap(): APIConnectionMap {
  return makeApiMap({
    summary: makeSummary({
      totalEndpoints: 0,
      totalBackendRoutes: 0,
      totalFrontendCalls: 0,
      matchedCount: 0,
      coveragePercent: 0,
      healthGrade: '',
      groups: [],
      summary: '',
    }),
    endpoints: [],
  });
}

function makePaginatedMap(count: number): APIConnectionMap {
  const endpoints: APIEndpointConnection[] = [];
  for (let i = 0; i < count; i += 1) {
    endpoints.push(
      makeEndpoint({
        id: `ep-${i + 1}`,
        path: `/api/items/${i + 1}`,
        normPath: `/api/items/${i + 1}`,
        group: i % 2 === 0 ? 'even' : 'odd',
        backendHandler: `handleItem${i + 1}`,
        frontendCallers: [],
        mismatchDetails: [],
        graphNodeId: `route:GET:/api/items/${i + 1}`,
      }),
    );
  }
  return makeApiMap({
    summary: makeSummary({
      totalEndpoints: count,
      totalBackendRoutes: count,
      totalFrontendCalls: 0,
      matchedCount: count,
      groups: [
        makeGroup({
          group: 'even',
          totalEndpoints: Math.ceil(count / 2),
          matchedCount: Math.ceil(count / 2),
          callerCount: 0,
        }),
        makeGroup({
          group: 'odd',
          totalEndpoints: Math.floor(count / 2),
          matchedCount: Math.floor(count / 2),
          callerCount: 0,
        }),
      ],
      summary: `${count} Endpunkte für Pagination-Test.`,
    }),
    endpoints,
  });
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

describe('GraphApiConnectionsComponent', () => {
  let fixture: ComponentFixture<GraphApiConnectionsComponent> | undefined;
  let component: GraphApiConnectionsComponent;
  let httpMock: HttpTestingController;
  let router: Router;
  let mockToast: {
    info: ReturnType<typeof vi.fn<ZToast['info']>>;
    success: ReturnType<typeof vi.fn<ZToast['success']>>;
    warning: ReturnType<typeof vi.fn<ZToast['warning']>>;
    error: ReturnType<typeof vi.fn<ZToast['error']>>;
  };

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const getSegmentButtons = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('z-segment button'));

  const getGroupPills = (): HTMLButtonElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('.gac-group-pills button.gac-pill'));

  const getTableRows = (): HTMLTableRowElement[] =>
    Array.from(getRoot().querySelectorAll<HTMLTableRowElement>('tbody tr.gac-table-row'));

  const getButtonByText = (label: string): HTMLButtonElement => {
    const found = Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      (btn.textContent ?? '').replace(/\s+/g, ' ').includes(label),
    );
    if (!found) {
      throw new Error(`Button containing "${label}" not found`);
    }
    return found;
  };

  const mountWithWorkspace = async (
    map: APIConnectionMap,
    workspaceId = 'ws-1',
    layerId = 'backend',
  ): Promise<void> => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    fixture.componentRef.setInput('workspaceId', workspaceId);
    fixture.componentRef.setInput('layerId', layerId);
    fixture.detectChanges();

    const expectedUrl = layerId
      ? `/api/workspaces/${encodeURIComponent(workspaceId)}/graph/api-connections?layer=${encodeURIComponent(layerId)}`
      : `/api/workspaces/${encodeURIComponent(workspaceId)}/graph/api-connections`;
    const req = httpMock.expectOne(expectedUrl);
    expect(req.request.method).toBe('GET');
    req.flush(map);

    await flushMicrotasks();
    fixture.detectChanges();
  };

  const mountEmbedded = (map: APIConnectionMap): void => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    fixture.componentRef.setInput('embeddedData', map);
    fixture.detectChanges();
  };

  beforeEach(async () => {
    mockToast = {
      info: vi.fn<ZToast['info']>(() => 1),
      success: vi.fn<ZToast['success']>(() => 1),
      warning: vi.fn<ZToast['warning']>(() => 1),
      error: vi.fn<ZToast['error']>(() => 1),
    };

    await TestBed.configureTestingModule({
      imports: [GraphApiConnectionsComponent],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    fixture = TestBed.createComponent(GraphApiConnectionsComponent);
    component = fixture.componentInstance;
    httpMock = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    httpMock.verify();
  });

  describe('empty, loading, and error states', () => {
    it('stays idle without issuing requests when neither workspaceId nor embeddedData is set', () => {
      fixture?.detectChanges();

      expect(component.isEmbedded()).toBe(false);
      expect(component.loading()).toBe(false);
      expect(component.error()).toBe('');
      expect(component.apiMap()).toBeNull();
      expect(component.allEndpoints()).toEqual([]);
      expect(component.selectedEndpoint()).toBeNull();
      expect(getRoot().querySelector('z-segment')).not.toBeNull();
      expect(getRoot().querySelector('app-graph-api-flow-diagram')).toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')).toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoints-table')).toBeNull();
      expect(getRoot().textContent).toContain('Aktualisieren');
      httpMock.expectNone((req) => req.url.includes('/graph/api-connections'));
    });

    it('shows loading panel while fetching and renders metrics and auto-selected problem endpoint', async () => {
      fixture?.componentRef.setInput('workspaceId', 'ws-1');
      fixture?.componentRef.setInput('layerId', 'backend');
      fixture?.detectChanges();

      expect(component.loading()).toBe(true);
      expect(getRoot().querySelector('[aria-busy="true"]')).not.toBeNull();
      expect(getRoot().textContent).toContain('API-Verbindungen werden analysiert');
      expect(getRoot().textContent).toContain('Scanne Backend-Routen, Frontend-HTTP-Aufrufe');

      const map = makeMultiEndpointMap();
      const req = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/api-connections?layer=backend',
      );
      expect(req.request.method).toBe('GET');
      req.flush(map);

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.error()).toBe('');
      expect(component.apiMap()).toEqual(map);
      expect(component.selectedEndpointId()).toBe('ep-mismatch');
      expect(component.problemCount()).toBe(2);

      const text = getRoot().textContent ?? '';
      expect(text).toContain('Health-Note C');
      expect(text).toContain('4 Endpunkte analysiert: 2 kritische Contract-Abweichungen.');
      expect(text).toContain(
        'API-Contract-Probleme erkannt: 1 HTTP-Methoden-Konflikt · 1 defekter Frontend-Aufruf',
      );
      expect(getRoot().querySelector('app-graph-api-flow-diagram')).not.toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')).not.toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoints-table')).not.toBeNull();
    });

    it('renders error alert, notifies via toast, and recovers on manual refresh', async () => {
      fixture?.componentRef.setInput('workspaceId', 'ws-1');
      fixture?.detectChanges();

      const failedReq = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      failedReq.flush(
        { error: 'Graph-Analyse fehlgeschlagen' },
        { status: 500, statusText: 'Server Error' },
      );

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.error()).toBe('Graph-Analyse fehlgeschlagen');
      expect(mockToast.error).toHaveBeenCalledWith('Graph-Analyse fehlgeschlagen');
      expect(getRoot().querySelector('z-alert')).not.toBeNull();
      expect(getRoot().textContent).toContain('API-Verbindungen konnten nicht geladen werden');
      expect(getRoot().textContent).toContain('Graph-Analyse fehlgeschlagen');

      getButtonByText('Aktualisieren').click();
      fixture?.detectChanges();

      const retryReq = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      retryReq.flush(makeApiMap());

      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.loading()).toBe(false);
      expect(component.error()).toBe('');
      expect(component.allEndpoints().length).toBe(1);
      expect(getRoot().querySelector('z-alert')).toBeNull();
    });

    it('ignores stale responses and errors when a newer request is active', async () => {
      fixture?.componentRef.setInput('workspaceId', 'ws-1');
      fixture?.detectChanges();
      const staleReq = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');

      fixture?.componentRef.setInput('workspaceId', 'ws-2');
      fixture?.detectChanges();
      const latestReq = httpMock.expectOne('/api/workspaces/ws-2/graph/api-connections');

      const latestMap = makeApiMap({
        summary: makeSummary({ summary: 'Aktuelle Daten aus ws-2' }),
      });
      latestReq.flush(latestMap);
      await flushMicrotasks();
      fixture?.detectChanges();

      staleReq.flush({ error: 'Veralteter Fehler' }, { status: 500, statusText: 'Server Error' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.error()).toBe('');
      expect(mockToast.error).not.toHaveBeenCalled();
      expect(component.apiMap()).toEqual(latestMap);
      expect(getRoot().textContent).toContain('Aktuelle Daten aus ws-2');
    });

    it('re-fetches when graphStamp changes and clears fetched state when workspaceId becomes empty', async () => {
      await mountWithWorkspace(makeApiMap(), 'ws-1', 'backend');
      expect(component.allEndpoints().length).toBe(1);

      fixture?.componentRef.setInput('graphStamp', 'rev-2');
      fixture?.detectChanges();

      const refreshedReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/api-connections?layer=backend',
      );
      refreshedReq.flush(makeMultiEndpointMap());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.allEndpoints().length).toBe(4);

      fixture?.componentRef.setInput('workspaceId', '');
      fixture?.detectChanges();

      expect(component.fetchedMap()).toBeNull();
      expect(component.apiMap()).toBeNull();
      expect(component.selectedEndpointId()).toBe('');
      httpMock.expectNone((req) => req.url.includes('/graph/api-connections'));
    });
  });

  describe('embedded data rendering', () => {
    it('renders embedded data without HTTP calls and hides scope selector and refresh button', async () => {
      const embeddedMap = makeMultiEndpointMap();
      fixture?.componentRef.setInput('workspaceId', 'ws-ignored');
      mountEmbedded(embeddedMap);

      expect(component.isEmbedded()).toBe(true);
      expect(component.loading()).toBe(false);
      expect(component.error()).toBe('');
      expect(component.apiMap()).toEqual(embeddedMap);
      expect(component.selectedEndpointId()).toBe('ep-mismatch');
      expect(getRoot().querySelector('z-segment')).toBeNull();
      expect(getRoot().textContent).toContain('Multi-Projekt API-Verbindungs-Map');
      expect(getRoot().textContent).not.toContain('Aktualisieren');
      httpMock.expectNone((req) => req.url.includes('/graph/api-connections'));

      await component.loadConnections();
      httpMock.expectNone((req) => req.url.includes('/graph/api-connections'));
    });

    it('auto-selects first endpoint when embedded map has no problems and shows empty states for 0 endpoints', () => {
      mountEmbedded(makeApiMap());
      expect(component.selectedEndpointId()).toBe('ep-matched');
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')).not.toBeNull();

      mountEmbedded(makeEmptyMap());
      expect(component.selectedEndpointId()).toBe('');
      expect(component.selectedEndpoint()).toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')).toBeNull();
      expect(getRoot().textContent).toContain('Keine API-Verbindungen für die aktuellen Filter');
      expect(getRoot().textContent).toContain('Keine Einträge für die gewählten Filter.');
      expect(getGroupPills().length).toBe(0);
    });

    it('clears prior fetch error when switching to embeddedData', async () => {
      fixture?.componentRef.setInput('workspaceId', 'ws-1');
      fixture?.detectChanges();
      const failedReq = httpMock.expectOne('/api/workspaces/ws-1/graph/api-connections');
      failedReq.flush({ error: 'Offline' }, { status: 503, statusText: 'Service Unavailable' });
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.error()).toBe('Offline');

      mountEmbedded(makeApiMap());

      expect(component.error()).toBe('');
      expect(component.loading()).toBe(false);
      expect(getRoot().querySelector('z-alert')).toBeNull();
      expect(component.selectedEndpointId()).toBe('ep-matched');
    });
  });

  describe('scope, status, group, search filtering, and pagination', () => {
    it('switches scope between single layer and federated cross-repo and ignores invalid values', async () => {
      await mountWithWorkspace(makeMultiEndpointMap(), 'ws-1', 'backend');

      component.selectGroup('workspaces');
      expect(component.selectedGroup()).toBe('workspaces');
      expect(component.selectedEndpointId()).toBe('ep-mismatch');

      const buttons = getSegmentButtons();
      expect(buttons.length).toBe(2);
      buttons[1].click();
      fixture?.detectChanges();

      expect(component.scopeMode()).toBe('federated');
      expect(component.selectedGroup()).toBe('');
      expect(component.selectedEndpointId()).toBe('');
      expect(component.diagramPage()).toBe(0);

      const fedReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/api-connections?federated=true',
      );
      expect(fedReq.request.method).toBe('GET');
      fedReq.flush(makeMultiEndpointMap());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.selectedEndpointId()).toBe('ep-mismatch');

      component.onScopeChange('invalid-scope');
      fixture?.detectChanges();
      expect(component.scopeMode()).toBe('federated');
      httpMock.expectNone((req) => req.url.includes('/graph/api-connections'));

      buttons[0].click();
      fixture?.detectChanges();

      const singleReq = httpMock.expectOne(
        '/api/workspaces/ws-1/graph/api-connections?layer=backend',
      );
      expect(singleReq.request.method).toBe('GET');
      singleReq.flush(makeApiMap());
      await flushMicrotasks();
      fixture?.detectChanges();

      expect(component.scopeMode()).toBe('single');
    });

    it('filters endpoints by status select, quick-filter buttons, and ignores invalid status values', () => {
      mountEmbedded(makeMultiEndpointMap());

      const statusSelect = getRoot().querySelector<HTMLSelectElement>(
        'select[aria-label="API-Status filtern"]',
      );
      if (!statusSelect) {
        throw new Error('Status filter select not found');
      }

      statusSelect.value = 'broken_call';
      statusSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();
      expect(component.statusFilter()).toBe('broken_call');
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-broken']);
      expect(getTableRows().length).toBe(1);

      statusSelect.value = 'unused_route';
      statusSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-unused']);

      statusSelect.value = 'matched';
      statusSelect.dispatchEvent(new Event('change'));
      fixture?.detectChanges();
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-matched']);

      component.onStatusFilterChange('unknown_status');
      fixture?.detectChanges();
      expect(component.statusFilter()).toBe('matched');

      getButtonByText('1 Method-Mismatch prüfen').click();
      fixture?.detectChanges();
      expect(component.statusFilter()).toBe('method_mismatch');
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-mismatch']);

      getButtonByText('Alle 2 Probleme zeigen').click();
      fixture?.detectChanges();
      expect(component.statusFilter()).toBe('problems');
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual([
        'ep-mismatch',
        'ep-broken',
      ]);
    });

    it('filters by domain group pills, search input, and resets all filters cleanly', () => {
      mountEmbedded(makeMultiEndpointMap());

      const pills = getGroupPills();
      expect(pills.length).toBe(5);
      expect(pills[0].getAttribute('aria-pressed')).toBe('true');

      const workspacesPill = pills.find((pill) => pill.textContent?.includes('workspaces'));
      if (!workspacesPill) {
        throw new Error('workspaces group pill not found');
      }

      workspacesPill.click();
      fixture?.detectChanges();
      expect(component.selectedGroup()).toBe('workspaces');
      expect(workspacesPill.getAttribute('aria-pressed')).toBe('true');
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-mismatch']);

      // Clicking the active group pill toggles the group filter off.
      workspacesPill.click();
      fixture?.detectChanges();
      expect(component.selectedGroup()).toBe('');
      expect(component.filteredEndpoints().length).toBe(4);

      const searchInput = getRoot().querySelector<HTMLInputElement>('input[name="apiConnSearch"]');
      if (!searchInput) {
        throw new Error('Search input not found');
      }
      searchInput.value = 'handleHealth';
      searchInput.dispatchEvent(new Event('input'));
      fixture?.detectChanges();

      expect(component.searchQuery()).toBe('handleHealth');
      expect(component.hasActiveFilters()).toBe(true);
      expect(component.filteredEndpoints().map((ep) => ep.id)).toEqual(['ep-matched']);

      getButtonByText('Filter zurücksetzen').click();
      fixture?.detectChanges();

      expect(component.selectedGroup()).toBe('');
      expect(component.statusFilter()).toBe('all');
      expect(component.searchQuery()).toBe('');
      expect(component.hasActiveFilters()).toBe(false);
      expect(component.filteredEndpoints().length).toBe(4);
    });

    it('paginates diagram endpoints and resets page to 0 when filters change', () => {
      const total = MAX_DIAGRAM_ENDPOINTS + 5;
      mountEmbedded(makePaginatedMap(total));

      expect(component.totalDiagramPages()).toBe(2);
      expect(component.diagramEndpoints().length).toBe(MAX_DIAGRAM_ENDPOINTS);
      expect(component.diagramRangeLabel()).toBe(`1–${MAX_DIAGRAM_ENDPOINTS} von ${total}`);

      component.prevDiagramPage();
      expect(component.diagramPage()).toBe(0);

      component.nextDiagramPage();
      fixture?.detectChanges();
      expect(component.diagramPage()).toBe(1);
      expect(component.diagramEndpoints().length).toBe(5);
      expect(component.diagramRangeLabel()).toBe(`${MAX_DIAGRAM_ENDPOINTS + 1}–${total} von ${total}`);

      component.nextDiagramPage();
      expect(component.diagramPage()).toBe(1);

      component.onSearchChange('items');
      fixture?.detectChanges();
      expect(component.diagramPage()).toBe(0);

      component.nextDiagramPage();
      fixture?.detectChanges();
      expect(component.diagramPage()).toBe(1);

      component.selectGroup('even');
      fixture?.detectChanges();
      expect(component.diagramPage()).toBe(0);
    });
  });

  describe('endpoint selection, inspector navigation, and inspectNode output', () => {
    it('selects endpoints from table click, table keyboard Enter, and SVG diagram node click, and closes inspector', () => {
      mountEmbedded(makeMultiEndpointMap());
      expect(component.selectedEndpointId()).toBe('ep-mismatch');

      const rows = getTableRows();
      expect(rows.length).toBe(4);
      rows[0].click();
      fixture?.detectChanges();

      expect(component.selectedEndpointId()).toBe('ep-matched');
      expect(rows[0].classList.contains('gac-table-row--selected')).toBe(true);
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')?.textContent).toContain(
        'handleHealth',
      );

      rows[3].dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
      fixture?.detectChanges();
      expect(component.selectedEndpointId()).toBe('ep-unused');
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')?.textContent).toContain(
        'handleMetrics',
      );

      const brokenNode = getRoot().querySelector<SVGGElement>(
        'g[aria-label="Endpoint inspizieren: DELETE /api/legacy/items"]',
      );
      if (!brokenNode) {
        throw new Error('SVG node for DELETE /api/legacy/items not found');
      }
      brokenNode.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      fixture?.detectChanges();

      expect(component.selectedEndpointId()).toBe('ep-broken');
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')?.textContent).toContain(
        'Kein registrierter Backend-Handler',
      );

      getButtonByText('Schließen').click();
      fixture?.detectChanges();

      expect(component.selectedEndpointId()).toBe('');
      expect(component.selectedEndpoint()).toBeNull();
      expect(getRoot().querySelector('app-graph-api-endpoint-inspector')).toBeNull();
    });

    it('navigates to API-Studio and API-Architect with expected queryParams including method fallbacks', () => {
      const navigateSpy = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      mountEmbedded(makeMultiEndpointMap());

      component.selectEndpoint(makeEndpoint());
      fixture?.detectChanges();

      getButtonByText('Im API-Studio testen').click();
      expect(navigateSpy).toHaveBeenCalledWith(['/api-studio'], {
        queryParams: { method: 'GET', path: '/api/health' },
      });

      getButtonByText('Mit API-Architekt prüfen').click();
      expect(navigateSpy).toHaveBeenCalledWith(['/agents'], {
        queryParams: { agent: 'api-architect', endpoint: 'GET /api/health' },
      });

      const methodless = makeEndpoint({ id: 'ep-nomethod', method: '', path: '/api/custom' });
      component.openInApiStudio(methodless);
      expect(navigateSpy).toHaveBeenCalledWith(['/api-studio'], {
        queryParams: { method: 'GET', path: '/api/custom' },
      });

      component.checkWithApiArchitect(methodless);
      expect(navigateSpy).toHaveBeenCalledWith(['/agents'], {
        queryParams: { agent: 'api-architect', endpoint: 'ANY /api/custom' },
      });
    });

    it('emits trimmed node ids on inspectNode from inspector actions and ignores blank values', () => {
      mountEmbedded(makeMultiEndpointMap());

      const emitted: string[] = [];
      const sub = component.inspectNode.subscribe((nodeId: string) => {
        emitted.push(nodeId);
      });

      try {
        component.selectEndpoint(makeEndpoint());
        fixture?.detectChanges();

        getButtonByText('Im Graph').click();
        getButtonByText('internal/server/server.go:42').click();
        getButtonByText('frontend/src/app/core/api.service.ts:18').click();

        // Falls back to graphNodeId when backendFile is absent.
        const brokenEndpoint = component.allEndpoints().find((ep) => ep.id === 'ep-broken');
        if (!brokenEndpoint) {
          throw new Error('ep-broken not found');
        }
        component.selectEndpoint(brokenEndpoint);
        fixture?.detectChanges();
        getButtonByText('Im Graph').click();

        component.onInspectNode('  internal/server/routes.go  ');
        component.onInspectNode('');
        component.onInspectNode('   ');

        expect(emitted).toEqual([
          'internal/server/server.go',
          'internal/server/server.go',
          'frontend/src/app/core/api.service.ts',
          'route:DELETE:/api/legacy/items',
          'internal/server/routes.go',
        ]);
      } finally {
        sub.unsubscribe();
      }
    });
  });
});
