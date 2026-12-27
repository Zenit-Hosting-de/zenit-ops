import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { GraphIntelApiService } from '../../core/graph-intel-api.service';
import type {
  APIConnectionMap,
  APIEndpointConnection,
  APIGroupSummary,
} from '../../core/graph-intel-api.service';
import {
  MAX_DIAGRAM_ENDPOINTS,
  SCOPE_OPTIONS,
  STATUS_FILTER_OPTIONS,
  groupStatusLabel,
  groupTooltip,
  isAPIStatusFilter,
  isEndpointProblem,
  matchesApiFilter,
  problemBannerTitle,
} from './graph-api-connections.util';
import type { APIScopeMode, APIStatusFilter } from './graph-api-connections.util';
import { GraphApiEndpointInspectorComponent } from './graph-api-endpoint-inspector.component';
import { GraphApiEndpointsTableComponent } from './graph-api-endpoints-table.component';
import { GraphApiFlowDiagramComponent } from './graph-api-flow-diagram.component';
import {
  clampPercent,
  extractError,
  formatInt,
  gradeBadgeStatus,
} from './graph-ui.util';

@Component({
  selector: 'app-graph-api-connections',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZAlert,
    ZMetrics,
    ZMetric,
    ZIcon,
    GraphApiFlowDiagramComponent,
    GraphApiEndpointInspectorComponent,
    GraphApiEndpointsTableComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-api-connections.component.html',
  styleUrl: './graph-api-connections.component.css',
})
export class GraphApiConnectionsComponent {
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);

  // --- Public Inputs & Outputs ---
  readonly workspaceId = input<string>('');
  readonly layerId = input<string>('');
  readonly hasLayers = input<boolean>(false);
  readonly graphStamp = input<string>('');
  readonly embeddedData = input<APIConnectionMap | null>(null);

  readonly inspectNode = output<string>();

  // --- Constants & Pure Helpers exposed to template ---
  readonly scopeOptions = SCOPE_OPTIONS;
  readonly statusFilterOptions = STATUS_FILTER_OPTIONS;
  readonly maxDiagramEndpoints = MAX_DIAGRAM_ENDPOINTS;

  readonly clampPercent = clampPercent;
  readonly formatInt = formatInt;
  readonly gradeBadgeStatus = gradeBadgeStatus;
  readonly groupStatusLabel = groupStatusLabel;
  readonly groupTooltip = groupTooltip;
  readonly problemBannerTitle = problemBannerTitle;

  // --- Component State ---
  readonly scopeMode = signal<APIScopeMode>('single');
  readonly loading = signal(false);
  readonly error = signal('');
  readonly fetchedMap = signal<APIConnectionMap | null>(null);

  readonly selectedGroup = signal<string>('');
  readonly statusFilter = signal<APIStatusFilter>('all');
  readonly searchQuery = signal<string>('');
  readonly diagramPage = signal<number>(0);

  readonly selectedEndpointId = signal<string>('');

  private loadSeq = 0;
  private lastLoadKey = '';

  readonly isEmbedded = computed(() => this.embeddedData() !== null);

  readonly apiMap = computed<APIConnectionMap | null>(() => {
    return this.embeddedData() ?? this.fetchedMap();
  });

  readonly allEndpoints = computed<APIEndpointConnection[]>(() => {
    return this.apiMap()?.endpoints ?? [];
  });

  readonly groups = computed<APIGroupSummary[]>(() => {
    return this.apiMap()?.summary?.groups ?? [];
  });

  readonly problemCount = computed<number>(() => {
    return this.allEndpoints().filter((ep) => isEndpointProblem(ep)).length;
  });

  readonly hasActiveFilters = computed<boolean>(() => {
    return (
      this.selectedGroup() !== '' ||
      this.statusFilter() !== 'all' ||
      this.searchQuery().trim() !== ''
    );
  });

  readonly filteredEndpoints = computed<APIEndpointConnection[]>(() => {
    const list = this.allEndpoints();
    const grp = this.selectedGroup();
    const status = this.statusFilter();
    const q = this.searchQuery().trim().toLowerCase();
    return list.filter((ep) => matchesApiFilter(ep, grp, status, q));
  });

  readonly totalDiagramPages = computed<number>(() => {
    return Math.max(1, Math.ceil(this.filteredEndpoints().length / MAX_DIAGRAM_ENDPOINTS));
  });

  readonly diagramEndpoints = computed<APIEndpointConnection[]>(() => {
    const list = this.filteredEndpoints();
    const maxPage = Math.max(0, Math.ceil(list.length / MAX_DIAGRAM_ENDPOINTS) - 1);
    const page = Math.min(this.diagramPage(), maxPage);
    const start = page * MAX_DIAGRAM_ENDPOINTS;
    return list.slice(start, start + MAX_DIAGRAM_ENDPOINTS);
  });

  readonly diagramRangeLabel = computed<string>(() => {
    const total = this.filteredEndpoints().length;
    if (total === 0) return '0';
    const maxPage = Math.max(0, Math.ceil(total / MAX_DIAGRAM_ENDPOINTS) - 1);
    const page = Math.min(this.diagramPage(), maxPage);
    const start = page * MAX_DIAGRAM_ENDPOINTS + 1;
    const end = Math.min(total, start + MAX_DIAGRAM_ENDPOINTS - 1);
    return `${start}–${end} von ${formatInt(total)}`;
  });

  readonly selectedEndpoint = computed<APIEndpointConnection | null>(() => {
    const id = this.selectedEndpointId();
    if (!id) return null;
    return this.allEndpoints().find((ep) => ep.id === id) ?? null;
  });

  constructor() {
    // Auto-load API connections whenever workspace, layer, scope, or graph revision changes (unless embeddedData is provided)
    effect(() => {
      const embedded = this.embeddedData();
      const wsId = this.workspaceId();
      const layer = this.layerId();
      const scope = this.scopeMode();
      const stamp = this.graphStamp();

      untracked(() => {
        if (embedded) {
          this.error.set('');
          this.loading.set(false);
          this.autoSelectInitialEndpoint(embedded.endpoints ?? []);
          return;
        }
        if (!wsId) {
          this.fetchedMap.set(null);
          this.selectedEndpointId.set('');
          return;
        }
        const key = `${wsId}::${layer}::${scope}::${stamp}`;
        if (key === this.lastLoadKey) return;
        this.lastLoadKey = key;
        void this.loadConnections();
      });
    });

    // Reset pagination when filters change
    effect(() => {
      this.selectedGroup();
      this.statusFilter();
      this.searchQuery();
      untracked(() => {
        this.diagramPage.set(0);
      });
    });
  }

  onScopeChange(value: string): void {
    if (value === 'single' || value === 'federated') {
      this.scopeMode.set(value);
      this.selectedGroup.set('');
      this.selectedEndpointId.set('');
      this.diagramPage.set(0);
    }
  }

  onSearchChange(val: string): void {
    this.searchQuery.set(val);
  }

  onStatusFilterChange(val: string): void {
    if (isAPIStatusFilter(val)) {
      this.statusFilter.set(val);
    }
  }

  selectGroup(group: string): void {
    this.selectedGroup.set(this.selectedGroup() === group ? '' : group);
  }

  resetFilters(): void {
    this.selectedGroup.set('');
    this.statusFilter.set('all');
    this.searchQuery.set('');
    this.diagramPage.set(0);
  }

  prevDiagramPage(): void {
    this.diagramPage.update((p) => Math.max(0, p - 1));
  }

  nextDiagramPage(): void {
    this.diagramPage.update((p) => Math.min(this.totalDiagramPages() - 1, p + 1));
  }

  async loadConnections(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.isEmbedded()) return;

    const seq = ++this.loadSeq;
    this.loading.set(true);
    this.error.set('');
    try {
      const map = await this.intelApi.getAPIConnections(wsId, {
        layer: this.scopeMode() === 'single' ? this.layerId() || undefined : undefined,
        federated: this.scopeMode() === 'federated',
      });
      if (seq !== this.loadSeq) return;
      this.fetchedMap.set(map);
      this.autoSelectInitialEndpoint(map.endpoints ?? []);
    } catch (err: unknown) {
      if (seq !== this.loadSeq) return;
      const msg = extractError(err, 'API-Verbindungen konnten nicht geladen werden.');
      this.error.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.loadSeq) {
        this.loading.set(false);
      }
    }
  }

  selectEndpoint(ep: APIEndpointConnection): void {
    this.selectedEndpointId.set(ep.id);
  }

  openInApiStudio(ep: APIEndpointConnection): void {
    void this.router.navigate(['/api-studio'], {
      queryParams: {
        method: ep.method || 'GET',
        path: ep.path,
      },
    });
  }

  checkWithApiArchitect(ep: APIEndpointConnection): void {
    void this.router.navigate(['/agents'], {
      queryParams: {
        agent: 'api-architect',
        endpoint: `${ep.method || 'ANY'} ${ep.path}`,
      },
    });
  }

  onInspectNode(nodeId: string): void {
    const cleaned = nodeId.trim();
    if (!cleaned) return;
    this.inspectNode.emit(cleaned);
  }

  private autoSelectInitialEndpoint(endpoints: APIEndpointConnection[]): void {
    const curr = this.selectedEndpointId();
    if (curr && endpoints.some((e) => e.id === curr)) return;
    const firstProblem = endpoints.find((e) => isEndpointProblem(e));
    if (firstProblem) {
      this.selectedEndpointId.set(firstProblem.id);
    } else if (endpoints.length > 0) {
      this.selectedEndpointId.set(endpoints[0].id);
    } else {
      this.selectedEndpointId.set('');
    }
  }
}
