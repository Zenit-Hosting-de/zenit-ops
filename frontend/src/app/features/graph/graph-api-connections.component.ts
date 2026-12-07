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
  ZBadgeStatus,
  ZButton,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import {
  APICallerInfo,
  APIConnectionMap,
  APIEndpointConnection,
  APIGroupSummary,
  GraphIntelApiService,
} from '../../core/graph-intel-api.service';

type APIStatusFilter =
  | 'all'
  | 'problems'
  | 'method_mismatch'
  | 'broken_call'
  | 'unused_route'
  | 'matched';

type APIScopeMode = 'single' | 'federated';

interface FlowFrontendNode {
  id: string;
  file: string;
  shortLabel: string;
  layer?: string;
  callCount: number;
  hasProblem: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

interface FlowEndpointNode {
  id: string;
  endpoint: APIEndpointConnection;
  shortPath: string;
  verbColor: string;
  statusColor: string;
  hasMismatch: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

interface FlowBackendNode {
  id: string;
  file: string;
  line?: number;
  handler: string;
  shortTitle: string;
  shortSubtitle: string;
  layer?: string;
  endpointCount: number;
  hasProblem: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
  cy: number;
}

interface FlowEdge {
  key: string;
  tier: 'fe-ep' | 'ep-be';
  fromId: string;
  toId: string;
  endpointId: string;
  pathD: string;
  stroke: string;
  dashed: boolean;
  label: string;
}

interface FlowDiagramModel {
  width: number;
  height: number;
  frontends: FlowFrontendNode[];
  endpoints: FlowEndpointNode[];
  backends: FlowBackendNode[];
  edges: FlowEdge[];
  endpointToFrontends: Map<string, Set<string>>;
  endpointToBackend: Map<string, string>;
  frontendToEndpoints: Map<string, Set<string>>;
  backendToEndpoints: Map<string, Set<string>>;
}

interface FlowHighlightState {
  active: boolean;
  focusKind: 'none' | 'frontend' | 'endpoint' | 'backend';
  focusId: string;
  frontends: Set<string>;
  endpoints: Set<string>;
  backends: Set<string>;
  edgeKeys: Set<string>;
}

const MAX_DIAGRAM_ENDPOINTS = 40;
const SVG_WIDTH = 1080;
const COL1_X = 20;
const COL1_W = 268;
const COL2_X = 364;
const COL2_W = 352;
const COL3_X = 792;
const COL3_W = 268;
const HEADER_H = 44;

const SCOPE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'single', label: 'Aktuelles Repo / Layer' },
  { value: 'federated', label: 'Federated Cross-Repo' },
];

const STATUS_FILTER_OPTIONS: readonly { value: APIStatusFilter; label: string }[] = [
  { value: 'all', label: 'Alle Status' },
  { value: 'problems', label: 'Nur Probleme (Mismatches & Defekte)' },
  { value: 'method_mismatch', label: 'Method-Mismatch' },
  { value: 'broken_call', label: 'Defekte Aufrufe' },
  { value: 'unused_route', label: 'Ungenutzte Routen' },
  { value: 'matched', label: 'Verbunden (OK)' },
];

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
    ZEmptyState,
    ZMetrics,
    ZMetric,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gac-shell {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .gac-controls {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gac-controls__top {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gac-controls__filters {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 820px) {
      .gac-controls__filters {
        grid-template-columns: minmax(0, 1.3fr) minmax(220px, 0.7fr) auto;
      }
    }

    .gac-group-pills {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gac-pill {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .gac-pill:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gac-pill--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--accent-text);
      font-weight: 600;
    }

    .gac-pill__dot {
      width: 7px;
      height: 7px;
      border-radius: var(--radius-full);
      flex-shrink: 0;
    }

    .gac-pill__dot--danger {
      background: var(--danger);
    }

    .gac-pill__dot--warning {
      background: var(--warning);
    }

    .gac-pill__dot--success {
      background: var(--success);
    }

    .gac-muted-p {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .gac-row-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gac-flow-viewport {
      width: 100%;
      overflow: auto;
      max-height: 620px;
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gac-flow-svg {
      display: block;
      width: 100%;
      min-width: 860px;
      height: auto;
      user-select: none;
    }

    .gac-flow-edge {
      fill: none;
      stroke-width: 1.5;
      stroke-opacity: 0.45;
      transition: stroke-opacity 90ms ease, stroke-width 90ms ease;
      pointer-events: stroke;
    }

    .gac-flow-edge--active {
      stroke-width: 2.6;
      stroke-opacity: 0.98;
    }

    .gac-flow-edge--dimmed {
      stroke-opacity: 0.08;
    }

    .gac-flow-node {
      cursor: pointer;
      transition: opacity 90ms ease;
    }

    .gac-flow-node--dimmed {
      opacity: 0.24;
    }

    .gac-flow-node:focus:not(:focus-visible) {
      outline: none;
    }

    .gac-flow-node:focus-visible {
      outline: none;
    }

    .gac-flow-node:focus-visible .gac-flow-card {
      stroke: var(--focus);
      stroke-width: 2.5;
    }

    .gac-flow-card {
      fill: var(--surface);
      stroke: var(--border);
      stroke-width: 1.1;
      transition: stroke 90ms ease, stroke-width 90ms ease, fill 90ms ease;
    }

    .gac-flow-node:hover .gac-flow-card {
      stroke: var(--accent);
      stroke-width: 1.8;
    }

    .gac-flow-node--active .gac-flow-card {
      stroke: var(--accent);
      stroke-width: 2;
      fill: var(--surface-raised);
    }

    .gac-flow-node--selected .gac-flow-card {
      stroke: var(--accent);
      stroke-width: 2.3;
      fill: var(--accent-subtle);
    }

    .gac-flow-node--problem .gac-flow-card {
      stroke: var(--danger);
    }

    .gac-flow-legend {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding-top: var(--space-1);
    }

    .gac-legend-group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
      color: var(--text-muted);
    }

    .gac-legend-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
    }

    .gac-verb-pill {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      min-width: 54px;
      padding: 2px 8px;
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      font-weight: 600;
      font-size: 11px;
      letter-spacing: 0.03em;
      color: var(--bg);
    }

    .gac-verb-pill--get {
      background: var(--info);
    }

    .gac-verb-pill--post {
      background: var(--success);
    }

    .gac-verb-pill--put,
    .gac-verb-pill--patch {
      background: var(--warning);
    }

    .gac-verb-pill--delete {
      background: var(--danger);
    }

    .gac-verb-pill--other {
      background: var(--text-subtle);
    }

    .gac-inspector {
      border-left: 3px solid var(--accent);
    }

    .gac-inspector--danger {
      border-left-color: var(--danger);
    }

    .gac-inspector--warning {
      border-left-color: var(--warning);
    }

    .gac-inspector--success {
      border-left-color: var(--success);
    }

    .gac-inspector-grid {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 920px) {
      .gac-inspector-grid {
        grid-template-columns: minmax(0, 1fr) minmax(0, 1.35fr);
      }
    }

    .gac-detail-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
      min-width: 0;
    }

    .gac-caller-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .gac-caller-card--mismatch {
      border-left-color: var(--warning);
      background: var(--warning-subtle);
    }

    .gac-caller-card--broken {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .gac-mismatch-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--danger-subtle);
      border: 1px solid var(--danger);
      border-left: 4px solid var(--danger);
      border-radius: var(--radius-md);
    }

    .gac-mismatch-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text);
    }

    .gac-chip-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .gac-param-chip {
      display: inline-flex;
      align-items: center;
      padding: 2px 7px;
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text);
    }

    .gac-param-chip--warn {
      background: var(--danger-subtle);
      border-color: var(--danger);
      color: var(--danger);
      font-weight: 600;
    }

    .gac-link-btn {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
      word-break: break-all;
    }

    .gac-link-btn:hover {
      color: var(--accent-text);
    }

    .gac-table-row {
      cursor: pointer;
      transition: background-color 110ms ease;
    }

    .gac-table-row:hover {
      background: var(--surface-hover);
    }

    .gac-table-row--selected {
      background: var(--accent-subtle);
    }

    .gac-break {
      word-break: break-word;
    }
  `,
  template: `
    <div class="gac-shell">
      <!-- Controls & Filter Bar -->
      <section class="gac-controls" aria-label="Steuerung für API-Verbindungen">
        <div class="gac-controls__top">
          <div class="z-cluster">
            @if (!isEmbedded()) {
              <z-segment
                ariaLabel="API-Verbindungs-Bereich"
                [options]="scopeOptions"
                [value]="scopeMode()"
                (valueChange)="onScopeChange($event)"
              />
            } @else {
              <z-badge status="info" [dot]="true">Multi-Projekt API-Verbindungs-Map</z-badge>
            }

            @if (apiMap()?.summary; as sum) {
              <z-badge [status]="gradeBadgeStatus(sum.healthGrade)" [dot]="true">
                Note {{ sum.healthGrade || '—' }} · {{ formatInt(sum.coveragePercent) }}&nbsp;% Abdeckung
              </z-badge>
              @if (sum.methodMismatchCount > 0) {
                <z-badge status="danger" [dot]="true">
                  {{ formatInt(sum.methodMismatchCount) }} Method-Mismatch{{ sum.methodMismatchCount === 1 ? '' : 'es' }}
                </z-badge>
              }
              @if (sum.brokenCallCount > 0) {
                <z-badge status="danger">
                  {{ formatInt(sum.brokenCallCount) }} Defekte Aufrufe
                </z-badge>
              }
            }
          </div>

          <div class="z-cluster">
            @if (!isEmbedded()) {
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loading()"
                (click)="loadConnections()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            }
          </div>
        </div>

        <div class="gac-controls__filters">
          <z-field label="API-Suche (Pfad, Datei, Handler, Query-Param, DTO)">
            <input
              zInput
              type="text"
              name="apiConnSearch"
              class="mono-sm"
              placeholder="z. B. /api/workspaces, handleGraph, api.service.ts, search, Workspace…"
              [ngModel]="searchQuery()"
              (ngModelChange)="onSearchChange($event)"
            />
          </z-field>

          <z-field label="Status-Filter">
            <z-select size="sm">
              <select
                aria-label="API-Status filtern"
                [ngModel]="statusFilter()"
                (ngModelChange)="onStatusFilterChange($event)"
              >
                @for (opt of statusFilterOptions; track opt.value) {
                  <option [value]="opt.value">{{ opt.label }}</option>
                }
              </select>
            </z-select>
          </z-field>

          <div class="z-cluster">
            @if (hasActiveFilters()) {
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="resetFilters()"
              >
                <z-icon name="filter_alt_off" size="sm" />
                Filter zurücksetzen
              </button>
            }
          </div>
        </div>

        <!-- Domain / Route Prefix Group Filter Pills -->
        @if (groups().length > 0) {
          <div class="gac-group-pills" role="group" aria-label="API-Domain-Gruppen">
            <button
              type="button"
              class="gac-pill caption"
              [class.gac-pill--active]="selectedGroup() === ''"
              (click)="selectGroup('')"
            >
              <span>Alle Gruppen</span>
              <z-badge status="neutral">{{ formatInt(allEndpoints().length) }}</z-badge>
            </button>

            @for (grp of groups(); track grp.group) {
              <button
                type="button"
                class="gac-pill caption"
                [class.gac-pill--active]="selectedGroup() === grp.group"
                [title]="groupTooltip(grp)"
                (click)="selectGroup(grp.group)"
              >
                @if (grp.brokenCallCount > 0 || grp.methodMismatchCount > 0) {
                  <span class="gac-pill__dot gac-pill__dot--danger"></span>
                } @else if (grp.unusedRouteCount > 0 && grp.matchedCount === 0) {
                  <span class="gac-pill__dot gac-pill__dot--warning"></span>
                } @else {
                  <span class="gac-pill__dot gac-pill__dot--success"></span>
                }
                <span class="z-mono">{{ grp.group }}</span>
                <z-badge
                  [status]="grp.brokenCallCount > 0 || grp.methodMismatchCount > 0 ? 'danger' : 'neutral'"
                >
                  {{ formatInt(grp.totalEndpoints) }}
                </z-badge>
              </button>
            }
          </div>
        }
      </section>

      @if (error(); as err) {
        <z-alert status="danger" title="API-Verbindungen konnten nicht geladen werden" icon="error">
          {{ err }}
        </z-alert>
      }

      @if (loading() && !apiMap()) {
        <z-panel title="API-Verbindungen werden analysiert…" headingLevel="2">
          <p class="body-sm gac-muted-p">
            Scanne Backend-Routen, Frontend-HTTP-Aufrufe, Query-Parameter und Cross-Repo-Verknüpfungen…
          </p>
        </z-panel>
      } @else if (apiMap(); as data) {
        <!-- KPI Metrics Strip -->
        <z-panel title="API-Verbindungs-Übersicht &amp; Contract-Gesundheit" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge [status]="gradeBadgeStatus(data.summary.healthGrade)" [dot]="true">
              Health-Note {{ data.summary.healthGrade || '—' }}
            </z-badge>
            @if (data.summary.methodMismatchCount > 0) {
              <button
                zBtn="danger"
                size="sm"
                type="button"
                (click)="statusFilter.set('method_mismatch')"
              >
                <z-icon name="warning" size="sm" />
                {{ formatInt(data.summary.methodMismatchCount) }} Method-Mismatch{{ data.summary.methodMismatchCount === 1 ? '' : 'es' }} prüfen
              </button>
            }
            @if (problemCount() > 0 && statusFilter() !== 'problems') {
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                (click)="statusFilter.set('problems')"
              >
                <z-icon name="bug_report" size="sm" />
                Alle {{ formatInt(problemCount()) }} Probleme zeigen
              </button>
            }
          </div>

          <div class="z-stack">
            <z-metrics>
              <z-metric
                label="Gesamt-Endpoints"
                [value]="formatInt(data.summary.totalEndpoints)"
                [sub]="formatInt(data.summary.totalBackendRoutes) + ' Backend · ' + formatInt(data.summary.totalFrontendCalls) + ' FE-Calls'"
              />
              <z-metric
                label="Verbunden (OK)"
                [value]="formatInt(data.summary.matchedCount)"
                sub="Verifizierte API-Contracts"
              />
              <z-metric
                label="Method-Mismatches"
                [value]="formatInt(data.summary.methodMismatchCount)"
                sub="HTTP-Verb Konflikte"
              />
              <z-metric
                label="Defekte Aufrufe"
                [value]="formatInt(data.summary.brokenCallCount)"
                sub="Frontend ohne Backend-Route"
              />
              <z-metric
                label="Ungenutzte Routen"
                [value]="formatInt(data.summary.unusedRouteCount)"
                sub="Backend ohne FE-Aufruf"
              />
              <z-metric
                label="Cross-Repo"
                [value]="formatInt(data.summary.crossRepoConnections)"
                sub="Projektübergreifend"
              />
              <z-metric
                label="Coverage"
                [value]="formatInt(data.summary.coveragePercent)"
                unit="%"
                [percent]="clampPercent(data.summary.coveragePercent)"
                [sub]="'Health-Note ' + (data.summary.healthGrade || '—')"
              />
            </z-metrics>

            @if (data.summary.summary) {
              <p class="body-sm gac-muted-p">{{ data.summary.summary }}</p>
            }

            @if (data.summary.methodMismatchCount > 0 || data.summary.brokenCallCount > 0) {
              <z-alert
                status="danger"
                [title]="problemBannerTitle(data.summary)"
                icon="error"
              >
                Klicke im Flussdiagramm oder in der Tabelle unten auf einen markierten Endpunkt, um exakte Zeilennummern, HTTP-Methoden, Query-Parameter und DTO-Typen zu prüfen.
              </z-alert>
            }
          </div>
        </z-panel>

        <!-- Interactive 3-Tier API Flow SVG Diagram -->
        <z-panel title="Interaktiver 3-Tier API-Datenfluss (Frontend → API-Endpoint → Backend)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="info">
              {{ formatInt(diagramEndpoints().length) }} / {{ formatInt(filteredEndpoints().length) }} Endpoints im Diagramm
            </z-badge>
            <z-badge status="neutral">
              {{ formatInt(flowDiagram().frontends.length) }} FE-Caller · {{ formatInt(flowDiagram().backends.length) }} BE-Handler
            </z-badge>
            @if (totalDiagramPages() > 1) {
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [disabled]="diagramPage() <= 0"
                (click)="prevDiagramPage()"
              >
                <z-icon name="chevron_left" size="sm" />
                Zurück
              </button>
              <span class="caption z-mono z-muted">
                Seite {{ diagramPage() + 1 }} / {{ totalDiagramPages() }}
              </span>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [disabled]="diagramPage() + 1 >= totalDiagramPages()"
                (click)="nextDiagramPage()"
              >
                Weiter
                <z-icon name="chevron_right" size="sm" />
              </button>
            }
          </div>

          @if (filteredEndpoints().length === 0) {
            <z-empty-state title="Keine API-Verbindungen für die aktuellen Filter">
              @if (allEndpoints().length === 0) {
                Im aktuellen Repository wurden keine HTTP-API-Routen oder Frontend-HTTP-Aufrufe erkannt. Schalte ggf. oben auf „Federated Cross-Repo“ um.
              } @else {
                Passe Suchbegriff, Gruppen-Filter oder Status-Filter an, um Endpunkte anzuzeigen.
              }
            </z-empty-state>
          } @else {
            <div class="z-stack">
              @if (filteredEndpoints().length > maxDiagramEndpoints) {
                <span class="caption z-muted">
                  Hinweis: Für maximale Übersichtlichkeit zeigt das Flussdiagramm bis zu {{ maxDiagramEndpoints }} Endpunkte gleichzeitig (aktuell {{ diagramRangeLabel() }}). Wähle oben eine Domain-Gruppe für fokussierte Analyse.
                </span>
              }

              <div class="gac-flow-viewport">
                <svg
                  class="gac-flow-svg"
                  [attr.viewBox]="'0 0 ' + flowDiagram().width + ' ' + flowDiagram().height"
                  role="img"
                  aria-label="3-Tier API-Flussdiagramm: Frontend Caller zu API-Endpoints zu Backend Handlern"
                  (mouseleave)="clearFlowHover()"
                >
                  <!-- Column Background Lanes -->
                  <rect
                    [attr.x]="col1X - 8"
                    y="8"
                    [attr.width]="col1W + 16"
                    [attr.height]="flowDiagram().height - 16"
                    rx="10"
                    fill="var(--surface)"
                    fill-opacity="0.45"
                    stroke="var(--border)"
                    stroke-dasharray="3 3"
                  />
                  <rect
                    [attr.x]="col2X - 8"
                    y="8"
                    [attr.width]="col2W + 16"
                    [attr.height]="flowDiagram().height - 16"
                    rx="10"
                    fill="var(--surface)"
                    fill-opacity="0.45"
                    stroke="var(--border)"
                    stroke-dasharray="3 3"
                  />
                  <rect
                    [attr.x]="col3X - 8"
                    y="8"
                    [attr.width]="col3W + 16"
                    [attr.height]="flowDiagram().height - 16"
                    rx="10"
                    fill="var(--surface)"
                    fill-opacity="0.45"
                    stroke="var(--border)"
                    stroke-dasharray="3 3"
                  />

                  <!-- Column Headers -->
                  <text
                    [attr.x]="col1X + 4"
                    y="30"
                    fill="var(--text)"
                    font-family="var(--font-display)"
                    font-size="12"
                    font-weight="700"
                  >
                    1. FRONTEND CALLER ({{ flowDiagram().frontends.length }})
                  </text>
                  <text
                    [attr.x]="col2X + 4"
                    y="30"
                    fill="var(--text)"
                    font-family="var(--font-display)"
                    font-size="12"
                    font-weight="700"
                  >
                    2. API ENDPOINTS ({{ flowDiagram().endpoints.length }})
                  </text>
                  <text
                    [attr.x]="col3X + 4"
                    y="30"
                    fill="var(--text)"
                    font-family="var(--font-display)"
                    font-size="12"
                    font-weight="700"
                  >
                    3. BACKEND HANDLER ({{ flowDiagram().backends.length }})
                  </text>

                  <!-- Curved Bezier Flow Edges -->
                  @for (edge of flowDiagram().edges; track edge.key) {
                    <path
                      class="gac-flow-edge"
                      [class.gac-flow-edge--active]="isFlowEdgeActive(edge.key)"
                      [class.gac-flow-edge--dimmed]="isFlowEdgeDimmed(edge.key)"
                      [attr.d]="edge.pathD"
                      [attr.stroke]="edge.stroke"
                      [attr.stroke-dasharray]="edge.dashed ? '5 4' : null"
                    >
                      <title>{{ edge.label }}</title>
                    </path>
                  }

                  <!-- Column 1: Frontend Caller Nodes -->
                  @for (fe of flowDiagram().frontends; track fe.id) {
                    <g
                      class="gac-flow-node"
                      [class.gac-flow-node--active]="isFlowNodeActive('frontend', fe.id)"
                      [class.gac-flow-node--dimmed]="isFlowNodeDimmed('frontend', fe.id)"
                      [class.gac-flow-node--problem]="fe.hasProblem"
                      role="button"
                      tabindex="0"
                      [attr.aria-label]="'Frontend Caller: ' + fe.file"
                      (mouseenter)="setFlowHover('frontend', fe.id)"
                      (mouseleave)="clearFlowHover()"
                      (click)="onClickFrontendNode(fe.id)"
                      (keydown.enter)="onClickFrontendNode(fe.id)"
                      (keydown.space)="$event.preventDefault(); onClickFrontendNode(fe.id)"
                    >
                      <title>{{ fe.layer ? '[' + fe.layer + '] ' : '' }}{{ fe.file }} ({{ fe.callCount }} API-Calls)</title>
                      <rect
                        class="gac-flow-card"
                        [attr.x]="fe.x"
                        [attr.y]="fe.y"
                        [attr.width]="fe.w"
                        [attr.height]="fe.h"
                        rx="7"
                      />
                      <rect
                        [attr.x]="fe.x"
                        [attr.y]="fe.y"
                        width="4"
                        [attr.height]="fe.h"
                        rx="2"
                        [attr.fill]="fe.hasProblem ? 'var(--danger)' : 'var(--info)'"
                      />
                      <text
                        [attr.x]="fe.x + 12"
                        [attr.y]="fe.y + 18"
                        fill="var(--text)"
                        font-family="var(--font-mono)"
                        font-size="11"
                        font-weight="600"
                      >
                        {{ fe.shortLabel }}
                      </text>
                      <text
                        [attr.x]="fe.x + 12"
                        [attr.y]="fe.y + 33"
                        fill="var(--text-muted)"
                        font-family="var(--font-mono)"
                        font-size="9.5"
                      >
                        {{ fe.layer ? fe.layer + ' · ' : '' }}{{ fe.callCount }} {{ fe.callCount === 1 ? 'Call' : 'Calls' }}
                      </text>
                      <!-- Anchor Dot -->
                      <circle
                        [attr.cx]="fe.x + fe.w"
                        [attr.cy]="fe.cy"
                        r="3.5"
                        [attr.fill]="fe.hasProblem ? 'var(--danger)' : 'var(--info)'"
                      />
                    </g>
                  }

                  <!-- Column 2: API Endpoint Nodes -->
                  @for (ep of flowDiagram().endpoints; track ep.id) {
                    <g
                      class="gac-flow-node"
                      [class.gac-flow-node--active]="isFlowNodeActive('endpoint', ep.id)"
                      [class.gac-flow-node--selected]="selectedEndpointId() === ep.id"
                      [class.gac-flow-node--dimmed]="isFlowNodeDimmed('endpoint', ep.id)"
                      [class.gac-flow-node--problem]="ep.hasMismatch"
                      role="button"
                      tabindex="0"
                      [attr.aria-label]="'Endpoint inspizieren: ' + ep.endpoint.method + ' ' + ep.endpoint.path"
                      (mouseenter)="setFlowHover('endpoint', ep.id)"
                      (mouseleave)="clearFlowHover()"
                      (click)="selectEndpoint(ep.endpoint)"
                      (keydown.enter)="selectEndpoint(ep.endpoint)"
                      (keydown.space)="$event.preventDefault(); selectEndpoint(ep.endpoint)"
                    >
                      <title>{{ ep.endpoint.method }} {{ ep.endpoint.path }} [{{ statusLabel(ep.endpoint.status) }}]</title>
                      <rect
                        class="gac-flow-card"
                        [attr.x]="ep.x"
                        [attr.y]="ep.y"
                        [attr.width]="ep.w"
                        [attr.height]="ep.h"
                        rx="7"
                      />
                      <!-- HTTP Verb Pill -->
                      <rect
                        [attr.x]="ep.x + 8"
                        [attr.y]="ep.y + 9"
                        width="52"
                        height="22"
                        rx="4"
                        [attr.fill]="ep.verbColor"
                      />
                      <text
                        [attr.x]="ep.x + 34"
                        [attr.y]="ep.y + 23.5"
                        text-anchor="middle"
                        fill="var(--bg)"
                        font-family="var(--font-mono)"
                        font-size="10"
                        font-weight="700"
                      >
                        {{ ep.endpoint.method || 'ANY' }}
                      </text>
                      <!-- Normalized Path -->
                      <text
                        [attr.x]="ep.x + 68"
                        [attr.y]="ep.y + 24"
                        fill="var(--text)"
                        font-family="var(--font-mono)"
                        font-size="11"
                        font-weight="500"
                      >
                        {{ ep.shortPath }}
                      </text>
                      <!-- Status Dot -->
                      <circle
                        [attr.cx]="ep.x + ep.w - 14"
                        [attr.cy]="ep.cy"
                        r="5"
                        [attr.fill]="ep.statusColor"
                      />
                      <!-- Left / Right Anchor Dots -->
                      <circle
                        [attr.cx]="ep.x"
                        [attr.cy]="ep.cy"
                        r="3"
                        [attr.fill]="ep.statusColor"
                      />
                      <circle
                        [attr.cx]="ep.x + ep.w"
                        [attr.cy]="ep.cy"
                        r="3"
                        [attr.fill]="ep.statusColor"
                      />
                    </g>
                  }

                  <!-- Column 3: Backend Handler Nodes -->
                  @for (be of flowDiagram().backends; track be.id) {
                    <g
                      class="gac-flow-node"
                      [class.gac-flow-node--active]="isFlowNodeActive('backend', be.id)"
                      [class.gac-flow-node--dimmed]="isFlowNodeDimmed('backend', be.id)"
                      [class.gac-flow-node--problem]="be.hasProblem"
                      role="button"
                      tabindex="0"
                      [attr.aria-label]="'Backend Handler: ' + be.shortTitle"
                      (mouseenter)="setFlowHover('backend', be.id)"
                      (mouseleave)="clearFlowHover()"
                      (click)="onClickBackendNode(be.id)"
                      (keydown.enter)="onClickBackendNode(be.id)"
                      (keydown.space)="$event.preventDefault(); onClickBackendNode(be.id)"
                    >
                      <title>{{ be.layer ? '[' + be.layer + '] ' : '' }}{{ be.handler || be.file }} — {{ formatFileLine(be.file, be.line) }}</title>
                      <rect
                        class="gac-flow-card"
                        [attr.x]="be.x"
                        [attr.y]="be.y"
                        [attr.width]="be.w"
                        [attr.height]="be.h"
                        rx="7"
                      />
                      <rect
                        [attr.x]="be.x + be.w - 4"
                        [attr.y]="be.y"
                        width="4"
                        [attr.height]="be.h"
                        rx="2"
                        [attr.fill]="be.hasProblem ? 'var(--warning)' : 'var(--success)'"
                      />
                      <text
                        [attr.x]="be.x + 12"
                        [attr.y]="be.y + 18"
                        fill="var(--text)"
                        font-family="var(--font-mono)"
                        font-size="11"
                        font-weight="600"
                      >
                        {{ be.shortTitle }}
                      </text>
                      <text
                        [attr.x]="be.x + 12"
                        [attr.y]="be.y + 33"
                        fill="var(--text-muted)"
                        font-family="var(--font-mono)"
                        font-size="9.5"
                      >
                        {{ be.shortSubtitle }}
                      </text>
                      <!-- Anchor Dot -->
                      <circle
                        [attr.cx]="be.x"
                        [attr.cy]="be.cy"
                        r="3.5"
                        [attr.fill]="be.hasProblem ? 'var(--warning)' : 'var(--success)'"
                      />
                    </g>
                  }
                </svg>
              </div>

              <!-- Compact Legend -->
              <div class="gac-flow-legend caption">
                <div class="gac-legend-group">
                  <span class="gac-legend-item">
                    <span class="gac-verb-pill gac-verb-pill--get">GET</span>
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-verb-pill gac-verb-pill--post">POST</span>
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-verb-pill gac-verb-pill--put">PUT/PATCH</span>
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-verb-pill gac-verb-pill--delete">DELETE</span>
                  </span>
                </div>

                <div class="gac-legend-group">
                  <span class="gac-legend-item">
                    <span class="gac-pill__dot gac-pill__dot--success"></span>
                    Verbunden
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-pill__dot gac-pill__dot--warning"></span>
                    Method-Mismatch
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-pill__dot gac-pill__dot--danger"></span>
                    Defekter Aufruf
                  </span>
                  <span class="gac-legend-item">
                    <span class="gac-pill__dot" style="background: var(--text-subtle);"></span>
                    Ungenutzte Route
                  </span>
                </div>
              </div>
            </div>
          }
        </z-panel>

        <!-- Endpoint Detail Inspector -->
        @if (selectedEndpoint(); as ep) {
          <z-panel
            class="gac-inspector"
            [class.gac-inspector--danger]="ep.status === 'broken_call' || ep.status === 'method_mismatch'"
            [class.gac-inspector--warning]="ep.status === 'unused_route' || (ep.status === 'matched' && (ep.mismatchDetails ?? []).length > 0)"
            [class.gac-inspector--success]="ep.status === 'matched' && (ep.mismatchDetails ?? []).length === 0"
            [title]="'Endpoint-Inspector — ' + (ep.method || 'ANY') + ' ' + ep.path"
            headingLevel="2"
          >
            <div class="z-cluster" zPanelActions>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                (click)="openInApiStudio(ep)"
              >
                <z-icon name="api" size="sm" />
                Im API-Studio testen
              </button>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                (click)="checkWithApiArchitect(ep)"
              >
                <z-icon name="psychology" size="sm" />
                Mit API-Architekt prüfen
              </button>
              @if (ep.backendFile || ep.graphNodeId) {
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="onInspectNode(ep.backendFile || ep.graphNodeId || '')"
                >
                  <z-icon name="account_tree" size="sm" />
                  Im Graph
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="selectedEndpointId.set('')"
              >
                Schließen
              </button>
            </div>

            <div class="z-stack">
              <div class="z-cluster">
                <span [class]="verbPillClass(ep.method)">{{ ep.method || 'ANY' }}</span>
                <span class="title-sm z-mono gac-break">{{ ep.path }}</span>
                <z-badge [status]="endpointStatusBadge(ep.status)" [dot]="true">
                  {{ statusLabel(ep.status) }}
                </z-badge>
                <z-badge status="neutral">{{ ep.group }}</z-badge>
                @if (ep.normPath && ep.normPath !== ep.path) {
                  <span class="caption z-mono z-muted">Normalisiert: {{ ep.normPath }}</span>
                }
              </div>

              <!-- Highlighted Mismatch Warnings -->
              @if ((ep.mismatchDetails ?? []).length > 0) {
                <div class="gac-mismatch-box" role="alert">
                  <div class="z-cluster">
                    <z-icon name="warning" size="sm" />
                    <span class="title-sm">
                      Erkannte Contract- &amp; Parameter-Konflikte ({{ (ep.mismatchDetails ?? []).length }})
                    </span>
                  </div>
                  <ul class="gac-mismatch-list body-sm">
                    @for (warn of ep.mismatchDetails ?? []; track warn) {
                      <li>{{ warn }}</li>
                    }
                  </ul>
                </div>
              }

              <div class="gac-inspector-grid">
                <!-- Backend Handler Panel -->
                <div class="gac-detail-box">
                  <div class="gac-row-head">
                    <span class="title-sm">Backend-Handler</span>
                    @if (ep.backendLayer) {
                      <z-badge status="info">{{ ep.backendLayer }}</z-badge>
                    }
                  </div>

                  @if (ep.backendFile || ep.backendHandler) {
                    <div class="z-stack" style="gap: var(--space-2);">
                      @if (ep.backendHandler) {
                        <div class="z-cluster">
                          <span class="caption z-muted">Symbol:</span>
                          <span class="mono-sm">{{ ep.backendHandler }}</span>
                        </div>
                      }
                      @if (ep.backendFile) {
                        <div class="z-cluster">
                          <span class="caption z-muted">Datei:</span>
                          <button
                            type="button"
                            class="gac-link-btn mono-sm"
                            (click)="onInspectNode(ep.backendFile!)"
                          >
                            <z-icon name="open_in_new" size="sm" />
                            {{ formatFileLine(ep.backendFile, ep.backendLine) }}
                          </button>
                        </div>
                      }

                      <div class="z-stack" style="gap: var(--space-1);">
                        <span class="caption z-muted">
                          Erkannte Backend Query-Parameter ({{ (ep.backendQueryParams ?? []).length }})
                        </span>
                        @if ((ep.backendQueryParams ?? []).length > 0) {
                          <div class="gac-chip-row">
                            @for (qp of ep.backendQueryParams ?? []; track qp) {
                              <span class="gac-param-chip">?{{ qp }}=</span>
                            }
                          </div>
                        } @else {
                          <span class="caption z-muted">Keine statisch gelesenen Query-Parameter erkannt.</span>
                        }
                      </div>
                    </div>
                  } @else {
                    <z-alert status="danger" title="Kein registrierter Backend-Handler" icon="error">
                      Für diesen Frontend-Aufruf existiert keine passende Route im gescannten Backend-Graph.
                    </z-alert>
                  }
                </div>

                <!-- Frontend Callers Panel -->
                <div class="gac-detail-box">
                  <div class="gac-row-head">
                    <span class="title-sm">
                      Frontend-Caller ({{ (ep.frontendCallers ?? []).length }})
                    </span>
                    <z-badge [status]="(ep.frontendCallers ?? []).length > 0 ? 'info' : 'neutral'">
                      {{ (ep.frontendCallers ?? []).length }} Aufrufstelle{{ (ep.frontendCallers ?? []).length === 1 ? '' : 'n' }}
                    </z-badge>
                  </div>

                  @if ((ep.frontendCallers ?? []).length === 0) {
                    <span class="body-sm z-muted">
                      Kein Frontend-Aufruf für diese Backend-Route gefunden (möglicherweise CLI-/Webhook-/interner Endpunkt oder ungenutzte Route).
                    </span>
                  } @else {
                    <div class="z-stack" style="gap: var(--space-2);">
                      @for (caller of ep.frontendCallers ?? []; track callerKey(caller, $index)) {
                        <article
                          class="gac-caller-card"
                          [class.gac-caller-card--mismatch]="caller.status === 'method_mismatch' || !!caller.note"
                          [class.gac-caller-card--broken]="caller.status === 'broken_call'"
                        >
                          <div class="gac-row-head">
                            <div class="z-cluster">
                              <span [class]="verbPillClass(caller.method || ep.method)">
                                {{ caller.method || ep.method || 'ANY' }}
                              </span>
                              <button
                                type="button"
                                class="gac-link-btn mono-sm"
                                (click)="onInspectNode(caller.file)"
                              >
                                {{ formatFileLine(caller.file, caller.line) }}
                              </button>
                            </div>

                            <div class="z-cluster">
                              @if (caller.layer) {
                                <z-badge status="info">{{ caller.layer }}</z-badge>
                              }
                              <z-badge [status]="endpointStatusBadge(caller.status)">
                                {{ statusLabel(caller.status) }}
                              </z-badge>
                            </div>
                          </div>

                          @if (caller.rawUrl) {
                            <div class="caption z-mono z-muted gac-break">
                              URL: {{ caller.rawUrl }}
                            </div>
                          }

                          @if (caller.requestType || caller.responseType) {
                            <div class="gac-chip-row">
                              @if (caller.requestType) {
                                <z-badge status="neutral">Req: {{ caller.requestType }}</z-badge>
                              }
                              @if (caller.responseType) {
                                <z-badge status="info">Res: {{ caller.responseType }}</z-badge>
                              }
                            </div>
                          }

                          @if ((caller.queryParams ?? []).length > 0) {
                            <div class="gac-chip-row">
                              <span class="caption z-muted">Query-Params:</span>
                              @for (qp of caller.queryParams ?? []; track qp) {
                                <span
                                  class="gac-param-chip"
                                  [class.gac-param-chip--warn]="isQueryParamMismatched(ep, qp)"
                                  [title]="isQueryParamMismatched(ep, qp) ? 'Parameter wird im Backend-Handler nicht gelesen!' : 'Query-Parameter'"
                                >
                                  ?{{ qp }}=
                                </span>
                              }
                            </div>
                          }

                          @if (caller.note) {
                            <span class="caption" style="color: var(--danger); font-weight: 500;">
                              {{ caller.note }}
                            </span>
                          }
                        </article>
                      }
                    </div>
                  }
                </div>
              </div>
            </div>
          </z-panel>
        }

        <!-- Searchable Endpoint Table -->
        <z-panel title="Alle API-Endpoints &amp; Verbindungen (Detail-Tabelle)" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            <z-badge status="neutral">
              {{ formatInt(filteredEndpoints().length) }} / {{ formatInt(allEndpoints().length) }} angezeigt
            </z-badge>
          </div>

          @if (filteredEndpoints().length === 0) {
            <p class="body-sm gac-muted-p">Keine Einträge für die gewählten Filter.</p>
          } @else {
            <z-table-container ariaLabel="API-Verbindungen Detail-Tabelle">
              <table zTable>
                <thead>
                  <tr>
                    <th scope="col">Status</th>
                    <th scope="col">Methode</th>
                    <th scope="col">Endpoint-Pfad</th>
                    <th scope="col">Gruppe</th>
                    <th scope="col" zNum>Caller</th>
                    <th scope="col">Frontend-Dateien</th>
                    <th scope="col">Backend-Handler</th>
                    <th scope="col">Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @for (ep of filteredEndpoints(); track ep.id) {
                    <tr
                      class="gac-table-row"
                      [class.gac-table-row--selected]="selectedEndpointId() === ep.id"
                      tabindex="0"
                      (click)="selectEndpoint(ep)"
                      (keydown.enter)="selectEndpoint(ep)"
                      (keydown.space)="$event.preventDefault(); selectEndpoint(ep)"
                    >
                      <td>
                        <div class="z-cluster">
                          <z-badge [status]="endpointStatusBadge(ep.status)" [dot]="true">
                            {{ statusShortLabel(ep.status) }}
                          </z-badge>
                          @if ((ep.mismatchDetails ?? []).length > 0 && ep.status === 'matched') {
                            <z-badge status="warning" [title]="(ep.mismatchDetails ?? []).join(' | ')">
                              Param-Konflikt
                            </z-badge>
                          }
                        </div>
                      </td>
                      <td>
                        <span [class]="verbPillClass(ep.method)">{{ ep.method || 'ANY' }}</span>
                      </td>
                      <td>
                        <div class="z-stack" style="gap: 2px;">
                          <span class="mono-sm gac-break">{{ ep.path }}</span>
                          @if (ep.backendLayer) {
                            <span class="caption z-muted">Layer: {{ ep.backendLayer }}</span>
                          }
                        </div>
                      </td>
                      <td>
                        <z-badge status="neutral">{{ ep.group }}</z-badge>
                      </td>
                      <td zNum>{{ formatInt((ep.frontendCallers ?? []).length) }}</td>
                      <td>
                        @if ((ep.frontendCallers ?? []).length > 0) {
                          <div class="z-stack" style="gap: 2px;">
                            <span class="mono-sm gac-break">
                              {{ shortFile(ep.frontendCallers[0].file) }}{{ ep.frontendCallers[0].line ? ':' + ep.frontendCallers[0].line : '' }}
                            </span>
                            @if (ep.frontendCallers.length > 1) {
                              <span class="caption z-muted">+{{ ep.frontendCallers.length - 1 }} weitere</span>
                            }
                          </div>
                        } @else {
                          <span class="caption z-muted">—</span>
                        }
                      </td>
                      <td>
                        @if (ep.backendHandler || ep.backendFile) {
                          <div class="z-stack" style="gap: 2px;">
                            @if (ep.backendHandler) {
                              <span class="mono-sm">{{ ep.backendHandler }}</span>
                            }
                            @if (ep.backendFile) {
                              <span class="caption z-mono z-muted">
                                {{ shortFile(ep.backendFile) }}{{ ep.backendLine ? ':' + ep.backendLine : '' }}
                              </span>
                            }
                          </div>
                        } @else {
                          <span class="caption" style="color: var(--danger);">Route fehlt</span>
                        }
                      </td>
                      <td>
                        <div class="z-cluster">
                          <button
                            zBtn="ghost"
                            size="sm"
                            [iconOnly]="true"
                            type="button"
                            title="Im API-Studio testen"
                            [attr.aria-label]="'Endpunkt ' + ep.method + ' ' + ep.path + ' im API-Studio testen'"
                            (click)="$event.stopPropagation(); openInApiStudio(ep)"
                          >
                            <z-icon name="api" size="sm" />
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            [iconOnly]="true"
                            type="button"
                            title="Mit API-Architekt prüfen"
                            [attr.aria-label]="'Endpunkt ' + ep.method + ' ' + ep.path + ' mit API-Architekt prüfen'"
                            (click)="$event.stopPropagation(); checkWithApiArchitect(ep)"
                          >
                            <z-icon name="psychology" size="sm" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </z-table-container>
          }
        </z-panel>
      }
    </div>
  `,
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

  // --- Constants exposed to template ---
  readonly scopeOptions = SCOPE_OPTIONS;
  readonly statusFilterOptions = STATUS_FILTER_OPTIONS;
  readonly maxDiagramEndpoints = MAX_DIAGRAM_ENDPOINTS;
  readonly col1X = COL1_X;
  readonly col1W = COL1_W;
  readonly col2X = COL2_X;
  readonly col2W = COL2_W;
  readonly col3X = COL3_X;
  readonly col3W = COL3_W;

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
  readonly hoveredFlow = signal<{ kind: 'frontend' | 'endpoint' | 'backend'; id: string } | null>(
    null,
  );

  private loadSeq = 0;
  private lastLoadKey = '';
  private readonly intFmt = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 0 });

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
    return this.allEndpoints().filter((ep) => this.isEndpointProblem(ep)).length;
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

    return list.filter((ep) => {
      if (grp && ep.group !== grp) return false;
      if (status === 'problems' && !this.isEndpointProblem(ep)) return false;
      if (status !== 'all' && status !== 'problems' && ep.status !== status) return false;

      if (q) {
        const hayParts = [
          ep.method,
          ep.path,
          ep.normPath,
          ep.group,
          ep.status,
          ep.backendLayer ?? '',
          ep.backendFile ?? '',
          ep.backendHandler ?? '',
          ...(ep.backendQueryParams ?? []),
          ...(ep.mismatchDetails ?? []),
        ];
        for (const c of ep.frontendCallers ?? []) {
          hayParts.push(
            c.file,
            c.layer ?? '',
            c.method ?? '',
            c.rawUrl ?? '',
            c.responseType ?? '',
            c.requestType ?? '',
            c.note ?? '',
            ...(c.queryParams ?? []),
          );
        }
        if (!hayParts.join(' ').toLowerCase().includes(q)) {
          return false;
        }
      }
      return true;
    });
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
    return `${start}–${end} von ${this.formatInt(total)}`;
  });

  readonly selectedEndpoint = computed<APIEndpointConnection | null>(() => {
    const id = this.selectedEndpointId();
    if (!id) return null;
    return this.allEndpoints().find((ep) => ep.id === id) ?? null;
  });

  /**
   * Pure geometric 3-tier SVG flow layout — NEVER reads hoveredFlow() so mouse hover stays 60 FPS!
   */
  readonly flowDiagram = computed<FlowDiagramModel>(() => this.buildFlowDiagram());

  /**
   * Lightweight visual highlight lookup separating mouse hover / selection from SVG layout calculation.
   */
  readonly flowHighlight = computed<FlowHighlightState>(() => {
    const hover = this.hoveredFlow();
    const selectedId = this.selectedEndpointId();
    const diagram = this.flowDiagram();

    const frontends = new Set<string>();
    const endpoints = new Set<string>();
    const backends = new Set<string>();
    const edgeKeys = new Set<string>();

    let focusKind: FlowHighlightState['focusKind'] = 'none';
    let focusId = '';

    if (hover) {
      focusKind = hover.kind;
      focusId = hover.id;
    } else if (selectedId && diagram.endpoints.some((e) => e.id === selectedId)) {
      focusKind = 'endpoint';
      focusId = selectedId;
    }

    if (focusKind === 'none') {
      return { active: false, focusKind, focusId, frontends, endpoints, backends, edgeKeys };
    }

    if (focusKind === 'endpoint') {
      endpoints.add(focusId);
      const fes = diagram.endpointToFrontends.get(focusId);
      if (fes) fes.forEach((id) => frontends.add(id));
      const be = diagram.endpointToBackend.get(focusId);
      if (be) backends.add(be);
    } else if (focusKind === 'frontend') {
      frontends.add(focusId);
      const eps = diagram.frontendToEndpoints.get(focusId);
      if (eps) {
        for (const epId of eps) {
          endpoints.add(epId);
          const be = diagram.endpointToBackend.get(epId);
          if (be) backends.add(be);
        }
      }
    } else if (focusKind === 'backend') {
      backends.add(focusId);
      const eps = diagram.backendToEndpoints.get(focusId);
      if (eps) {
        for (const epId of eps) {
          endpoints.add(epId);
          const fes = diagram.endpointToFrontends.get(epId);
          if (fes) fes.forEach((id) => frontends.add(id));
        }
      }
    }

    for (const edge of diagram.edges) {
      if (focusKind === 'endpoint') {
        if (edge.endpointId === focusId) edgeKeys.add(edge.key);
      } else if (focusKind === 'frontend') {
        if (
          (edge.tier === 'fe-ep' && edge.fromId === focusId) ||
          (edge.tier === 'ep-be' && endpoints.has(edge.endpointId))
        ) {
          edgeKeys.add(edge.key);
        }
      } else if (focusKind === 'backend') {
        if (
          (edge.tier === 'ep-be' && edge.toId === focusId) ||
          (edge.tier === 'fe-ep' && endpoints.has(edge.endpointId))
        ) {
          edgeKeys.add(edge.key);
        }
      }
    }

    return { active: true, focusKind, focusId, frontends, endpoints, backends, edgeKeys };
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
    if (
      val === 'all' ||
      val === 'problems' ||
      val === 'method_mismatch' ||
      val === 'broken_call' ||
      val === 'unused_route' ||
      val === 'matched'
    ) {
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
      // Drop the previous map: it may belong to another workspace/layer/scope.
      this.fetchedMap.set(null);
      const msg = this.extractError(err, 'API-Verbindungen konnten nicht geladen werden.');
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

  setFlowHover(kind: 'frontend' | 'endpoint' | 'backend', id: string): void {
    this.hoveredFlow.set({ kind, id });
  }

  clearFlowHover(): void {
    if (this.hoveredFlow() !== null) {
      this.hoveredFlow.set(null);
    }
  }

  onClickFrontendNode(feId: string): void {
    const eps = this.flowDiagram().frontendToEndpoints.get(feId);
    if (!eps || eps.size === 0) return;
    const firstId = Array.from(eps)[0];
    const match = this.diagramEndpoints().find((e) => e.id === firstId);
    if (match) {
      this.selectEndpoint(match);
    }
  }

  onClickBackendNode(beId: string): void {
    const eps = this.flowDiagram().backendToEndpoints.get(beId);
    if (!eps || eps.size === 0) return;
    const firstId = Array.from(eps)[0];
    const match = this.diagramEndpoints().find((e) => e.id === firstId);
    if (match) {
      this.selectEndpoint(match);
    }
  }

  isFlowNodeActive(kind: 'frontend' | 'endpoint' | 'backend', id: string): boolean {
    const hl = this.flowHighlight();
    if (!hl.active) return false;
    if (kind === 'frontend') return hl.frontends.has(id);
    if (kind === 'endpoint') return hl.endpoints.has(id);
    return hl.backends.has(id);
  }

  isFlowNodeDimmed(kind: 'frontend' | 'endpoint' | 'backend', id: string): boolean {
    const hl = this.flowHighlight();
    if (!hl.active) return false;
    return !this.isFlowNodeActive(kind, id);
  }

  isFlowEdgeActive(edgeKey: string): boolean {
    const hl = this.flowHighlight();
    return hl.active && hl.edgeKeys.has(edgeKey);
  }

  isFlowEdgeDimmed(edgeKey: string): boolean {
    const hl = this.flowHighlight();
    return hl.active && !hl.edgeKeys.has(edgeKey);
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

  isQueryParamMismatched(ep: APIEndpointConnection, param: string): boolean {
    const backendParams = ep.backendQueryParams ?? [];
    if (backendParams.length === 0) return false;
    return !backendParams.includes(param);
  }

  isEndpointProblem(ep: APIEndpointConnection): boolean {
    return (
      ep.status === 'method_mismatch' ||
      ep.status === 'broken_call' ||
      (ep.mismatchDetails ?? []).length > 0
    );
  }

  problemBannerTitle(sum: APIConnectionMap['summary']): string {
    const parts: string[] = [];
    if (sum.methodMismatchCount > 0) {
      parts.push(
        `${this.formatInt(sum.methodMismatchCount)} HTTP-Methoden-Konflikt${sum.methodMismatchCount === 1 ? '' : 'e'}`,
      );
    }
    if (sum.brokenCallCount > 0) {
      parts.push(
        `${this.formatInt(sum.brokenCallCount)} defekte${sum.brokenCallCount === 1 ? 'r' : ''} Frontend-Aufruf${sum.brokenCallCount === 1 ? '' : 'e'}`,
      );
    }
    return `API-Contract-Probleme erkannt: ${parts.join(' · ')}`;
  }

  groupTooltip(grp: APIGroupSummary): string {
    return `${grp.group}: ${grp.totalEndpoints} Endpoints (${grp.matchedCount} OK, ${grp.methodMismatchCount} Method-Mismatch, ${grp.brokenCallCount} defekt, ${grp.unusedRouteCount} ungenutzt)`;
  }

  callerKey(caller: APICallerInfo, idx: number): string {
    return `${caller.layer ?? ''}:${caller.file}:${caller.line ?? 0}:${caller.method ?? ''}:${idx}`;
  }

  verbPillClass(method?: string): string {
    const m = (method ?? '').toUpperCase();
    if (m === 'GET') return 'gac-verb-pill gac-verb-pill--get';
    if (m === 'POST') return 'gac-verb-pill gac-verb-pill--post';
    if (m === 'PUT') return 'gac-verb-pill gac-verb-pill--put';
    if (m === 'PATCH') return 'gac-verb-pill gac-verb-pill--patch';
    if (m === 'DELETE') return 'gac-verb-pill gac-verb-pill--delete';
    return 'gac-verb-pill gac-verb-pill--other';
  }

  endpointStatusBadge(status: string): ZBadgeStatus {
    switch (status) {
      case 'matched':
        return 'success';
      case 'method_mismatch':
        return 'warning';
      case 'broken_call':
        return 'danger';
      case 'unused_route':
        return 'neutral';
      default:
        return 'neutral';
    }
  }

  statusLabel(status: string): string {
    switch (status) {
      case 'matched':
        return 'Verbunden';
      case 'method_mismatch':
        return 'Method-Mismatch';
      case 'broken_call':
        return 'Defekter Aufruf';
      case 'unused_route':
        return 'Ungenutzte Route';
      default:
        return status || 'Unbekannt';
    }
  }

  statusShortLabel(status: string): string {
    switch (status) {
      case 'matched':
        return 'OK';
      case 'method_mismatch':
        return 'Mismatch';
      case 'broken_call':
        return 'Defekt';
      case 'unused_route':
        return 'Ungenutzt';
      default:
        return status || '—';
    }
  }

  gradeBadgeStatus(grade?: string): ZBadgeStatus {
    const g = (grade ?? '').trim().toUpperCase();
    if (g === 'A' || g === 'A+' || g === 'B') return 'success';
    if (g === 'C') return 'info';
    if (g === 'D') return 'warning';
    if (g === 'E' || g === 'F') return 'danger';
    return 'neutral';
  }

  formatFileLine(file?: string, line?: number): string {
    if (!file) return '—';
    return line && line > 0 ? `${file}:${line}` : file;
  }

  shortFile(file: string): string {
    if (!file) return '—';
    const parts = file.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : file;
  }

  clampPercent(value: number | undefined | null): number {
    if (value === undefined || value === null || !Number.isFinite(value)) return 0;
    return Math.max(0, Math.min(100, value));
  }

  formatInt(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0';
    return this.intFmt.format(Math.round(value));
  }

  private autoSelectInitialEndpoint(endpoints: APIEndpointConnection[]): void {
    const curr = this.selectedEndpointId();
    if (curr && endpoints.some((e) => e.id === curr)) return;
    const firstProblem = endpoints.find((e) => this.isEndpointProblem(e));
    if (firstProblem) {
      this.selectedEndpointId.set(firstProblem.id);
    } else if (endpoints.length > 0) {
      this.selectedEndpointId.set(endpoints[0].id);
    } else {
      this.selectedEndpointId.set('');
    }
  }

  private buildFlowDiagram(): FlowDiagramModel {
    const eps = this.diagramEndpoints();
    const endpointToFrontends = new Map<string, Set<string>>();
    const endpointToBackend = new Map<string, string>();
    const frontendToEndpoints = new Map<string, Set<string>>();
    const backendToEndpoints = new Map<string, Set<string>>();

    if (eps.length === 0) {
      return {
        width: SVG_WIDTH,
        height: 180,
        frontends: [],
        endpoints: [],
        backends: [],
        edges: [],
        endpointToFrontends,
        endpointToBackend,
        frontendToEndpoints,
        backendToEndpoints,
      };
    }

    const feAcc = new Map<
      string,
      { file: string; layer?: string; callCount: number; hasProblem: boolean; order: number }
    >();
    const beAcc = new Map<
      string,
      {
        file: string;
        line?: number;
        handler: string;
        layer?: string;
        endpointCount: number;
        hasProblem: boolean;
        order: number;
      }
    >();

    let feOrder = 0;
    let beOrder = 0;

    for (const ep of eps) {
      const epFeSet = new Set<string>();
      endpointToFrontends.set(ep.id, epFeSet);
      const epProblem = this.isEndpointProblem(ep);

      for (const caller of ep.frontendCallers ?? []) {
        if (!caller.file) continue;
        const feId = `${caller.layer ?? ''}::${caller.file}`;
        epFeSet.add(feId);
        let feSet = frontendToEndpoints.get(feId);
        if (!feSet) {
          feSet = new Set<string>();
          frontendToEndpoints.set(feId, feSet);
        }
        feSet.add(ep.id);

        const existing = feAcc.get(feId);
        const callerProb =
          caller.status === 'method_mismatch' || caller.status === 'broken_call' || Boolean(caller.note);
        if (existing) {
          existing.callCount++;
          if (callerProb) existing.hasProblem = true;
        } else {
          feAcc.set(feId, {
            file: caller.file,
            layer: caller.layer,
            callCount: 1,
            hasProblem: callerProb,
            order: feOrder++,
          });
        }
      }

      if (ep.backendFile || ep.backendHandler) {
        const beFile = ep.backendFile || '';
        const beHandler = ep.backendHandler || '';
        const beId = `${ep.backendLayer ?? ''}::${beFile}::${beHandler}`;
        endpointToBackend.set(ep.id, beId);
        let beSet = backendToEndpoints.get(beId);
        if (!beSet) {
          beSet = new Set<string>();
          backendToEndpoints.set(beId, beSet);
        }
        beSet.add(ep.id);

        const existing = beAcc.get(beId);
        if (existing) {
          existing.endpointCount++;
          if (epProblem) existing.hasProblem = true;
        } else {
          beAcc.set(beId, {
            file: beFile,
            line: ep.backendLine,
            handler: beHandler,
            layer: ep.backendLayer,
            endpointCount: 1,
            hasProblem: epProblem,
            order: beOrder++,
          });
        }
      }
    }

    const epCardH = 40;
    const epGap = 8;
    const sideCardH = 42;
    const sideGap = 10;

    const feList = [...feAcc.entries()].sort((a, b) => a[1].order - b[1].order);
    const beList = [...beAcc.entries()].sort((a, b) => a[1].order - b[1].order);

    const col1TotalH = feList.length * sideCardH + Math.max(0, feList.length - 1) * sideGap;
    const col2TotalH = eps.length * epCardH + Math.max(0, eps.length - 1) * epGap;
    const col3TotalH = beList.length * sideCardH + Math.max(0, beList.length - 1) * sideGap;
    const contentH = Math.max(120, col1TotalH, col2TotalH, col3TotalH);
    const height = HEADER_H + contentH + 24;

    const col1StartY = HEADER_H + Math.max(0, (contentH - col1TotalH) / 2);
    const col2StartY = HEADER_H + Math.max(0, (contentH - col2TotalH) / 2);
    const col3StartY = HEADER_H + Math.max(0, (contentH - col3TotalH) / 2);

    const fePos = new Map<string, FlowFrontendNode>();
    const frontends: FlowFrontendNode[] = feList.map(([id, info], idx) => {
      const y = col1StartY + idx * (sideCardH + sideGap);
      const node: FlowFrontendNode = {
        id,
        file: info.file,
        shortLabel: this.truncate(this.baseName(info.file), 30),
        layer: info.layer,
        callCount: info.callCount,
        hasProblem: info.hasProblem,
        x: COL1_X,
        y,
        w: COL1_W,
        h: sideCardH,
        cy: y + sideCardH / 2,
      };
      fePos.set(id, node);
      return node;
    });

    const epPos = new Map<string, FlowEndpointNode>();
    const endpoints: FlowEndpointNode[] = eps.map((ep, idx) => {
      const y = col2StartY + idx * (epCardH + epGap);
      const node: FlowEndpointNode = {
        id: ep.id,
        endpoint: ep,
        shortPath: this.truncate(ep.normPath || ep.path, 35),
        verbColor: this.verbHexColor(ep.method),
        statusColor: this.statusSvgColor(ep.status),
        hasMismatch: this.isEndpointProblem(ep),
        x: COL2_X,
        y,
        w: COL2_W,
        h: epCardH,
        cy: y + epCardH / 2,
      };
      epPos.set(ep.id, node);
      return node;
    });

    const bePos = new Map<string, FlowBackendNode>();
    const backends: FlowBackendNode[] = beList.map(([id, info], idx) => {
      const y = col3StartY + idx * (sideCardH + sideGap);
      const title = info.handler || this.baseName(info.file) || 'Backend Handler';
      const subBase = info.file ? this.baseName(info.file) + (info.line ? `:${info.line}` : '') : '';
      const subPrefix = info.layer ? `${info.layer} · ` : '';
      const node: FlowBackendNode = {
        id,
        file: info.file,
        line: info.line,
        handler: info.handler,
        shortTitle: this.truncate(title, 30),
        shortSubtitle: this.truncate(
          `${subPrefix}${subBase || `${info.endpointCount} Routen`}`,
          34,
        ),
        layer: info.layer,
        endpointCount: info.endpointCount,
        hasProblem: info.hasProblem,
        x: COL3_X,
        y,
        w: COL3_W,
        h: sideCardH,
        cy: y + sideCardH / 2,
      };
      bePos.set(id, node);
      return node;
    });

    const edges: FlowEdge[] = [];
    const seenEdgeKeys = new Set<string>();

    for (const ep of eps) {
      const epNode = epPos.get(ep.id);
      if (!epNode) continue;

      // Left curves: Frontend Caller -> Endpoint
      for (const caller of ep.frontendCallers ?? []) {
        if (!caller.file) continue;
        const feId = `${caller.layer ?? ''}::${caller.file}`;
        const feNode = fePos.get(feId);
        if (!feNode) continue;

        const key = `fe:${feId}->${ep.id}`;
        if (seenEdgeKeys.has(key)) continue;
        seenEdgeKeys.add(key);

        const x1 = feNode.x + feNode.w;
        const y1 = feNode.cy;
        const x2 = epNode.x;
        const y2 = epNode.cy;
        const mx = (x1 + x2) / 2;
        const pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} C ${mx.toFixed(1)} ${y1.toFixed(1)}, ${mx.toFixed(1)} ${y2.toFixed(1)}, ${x2.toFixed(1)} ${y2.toFixed(1)}`;

        let stroke = 'var(--info)';
        let dashed = false;
        if (caller.status === 'broken_call') {
          stroke = 'var(--danger)';
          dashed = true;
        } else if (caller.status === 'method_mismatch' || Boolean(caller.note)) {
          stroke = 'var(--warning)';
          dashed = true;
        } else {
          stroke = 'var(--success)';
        }

        edges.push({
          key,
          tier: 'fe-ep',
          fromId: feId,
          toId: ep.id,
          endpointId: ep.id,
          pathD,
          stroke,
          dashed,
          label: `${caller.file} —[${caller.method || ep.method}]→ ${ep.path}`,
        });
      }

      // Right curves: Endpoint -> Backend Handler
      const beId = endpointToBackend.get(ep.id);
      if (beId) {
        const beNode = bePos.get(beId);
        if (beNode) {
          const key = `be:${ep.id}->${beId}`;
          if (!seenEdgeKeys.has(key)) {
            seenEdgeKeys.add(key);
            const x1 = epNode.x + epNode.w;
            const y1 = epNode.cy;
            const x2 = beNode.x;
            const y2 = beNode.cy;
            const mx = (x1 + x2) / 2;
            const pathD = `M ${x1.toFixed(1)} ${y1.toFixed(1)} C ${mx.toFixed(1)} ${y1.toFixed(1)}, ${mx.toFixed(1)} ${y2.toFixed(1)}, ${x2.toFixed(1)} ${y2.toFixed(1)}`;

            let stroke = 'var(--border-control)';
            let dashed = false;
            if (ep.status === 'matched') {
              stroke = 'var(--success)';
            } else if (ep.status === 'method_mismatch') {
              stroke = 'var(--warning)';
              dashed = true;
            } else if (ep.status === 'unused_route') {
              stroke = 'var(--text-subtle)';
              dashed = true;
            }

            edges.push({
              key,
              tier: 'ep-be',
              fromId: ep.id,
              toId: beId,
              endpointId: ep.id,
              pathD,
              stroke,
              dashed,
              label: `${ep.method} ${ep.path} —[HANDLED_BY]→ ${beNode.handler || beNode.file}`,
            });
          }
        }
      }
    }

    return {
      width: SVG_WIDTH,
      height,
      frontends,
      endpoints,
      backends,
      edges,
      endpointToFrontends,
      endpointToBackend,
      frontendToEndpoints,
      backendToEndpoints,
    };
  }

  private verbHexColor(method?: string): string {
    const m = (method ?? '').toUpperCase();
    if (m === 'GET') return 'var(--info)';
    if (m === 'POST') return 'var(--success)';
    if (m === 'PUT' || m === 'PATCH') return 'var(--warning)';
    if (m === 'DELETE') return 'var(--danger)';
    return 'var(--text-subtle)';
  }

  private statusSvgColor(status: string): string {
    switch (status) {
      case 'matched':
        return 'var(--success)';
      case 'method_mismatch':
        return 'var(--warning)';
      case 'broken_call':
        return 'var(--danger)';
      default:
        return 'var(--text-subtle)';
    }
  }

  private baseName(pathStr: string): string {
    const clean = pathStr.trim();
    if (!clean) return '';
    const idx = clean.lastIndexOf('/');
    return idx >= 0 ? clean.slice(idx + 1) : clean;
  }

  private truncate(text: string, maxLen: number): string {
    if (text.length <= maxLen) return text;
    return `${text.slice(0, maxLen - 1)}…`;
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) {
          return e.error.message.trim();
        }
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
