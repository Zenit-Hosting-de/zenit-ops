import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZAlertStatus,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  AgentBriefResponse,
  GraphIntelApiService,
} from '../../core/graph-intel-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  BusEvent,
  CodeGraphSummary,
  ContextPressure,
  FederatedGraphSummary,
  GraphEdge,
  GraphNode,
  GraphNodeExplain,
  GraphPathResult,
  GraphQueryResult,
  GraphWatcherStatus,
  HandoffRecord,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  RepoAuditResult,
  RepoOptimizeResult,
  RepoReadinessCheck,
} from '../../core/models';
import { GraphCanvasComponent } from './graph-canvas.component';
import { GraphAnalyticsComponent } from './graph-analytics.component';
import { GraphV3StudioComponent } from './graph-v3-studio.component';
import { GraphV4IntelComponent } from './graph-v4-intel.component';
import { GraphV5LabComponent } from './graph-v5-lab.component';
import { GraphApiConnectionsComponent } from './graph-api-connections.component';
import { GraphMultiProjectComponent } from './graph-multi-project.component';

type GraphHubTab =
  | 'graph'
  | 'api'
  | 'multi-project'
  | 'analytics'
  | 'guardrails'
  | 'intel'
  | 'lab'
  | 'optimizer'
  | 'handoff';

type GraphHubGroup = 'explore' | 'analyze' | 'optimizer' | 'handoff';

interface GraphSubTabOption {
  value: GraphHubTab;
  label: string;
  icon: string;
}

const GROUP_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'explore', label: 'Graph & Karten' },
  { value: 'analyze', label: 'Analyse & Lab' },
  { value: 'optimizer', label: 'AI-Repo-Setup' },
  { value: 'handoff', label: 'Context & Handoff' },
];

const SUB_TABS_BY_GROUP: Record<GraphHubGroup, readonly GraphSubTabOption[]> = {
  explore: [
    { value: 'graph', label: 'Code Knowledge Graph', icon: 'account_tree' },
    { value: 'api', label: 'API-Verbindungen', icon: 'cable' },
    { value: 'multi-project', label: 'Multi-Projekt-Graph', icon: 'hub' },
  ],
  analyze: [
    { value: 'analytics', label: 'Architektur & Impact', icon: 'analytics' },
    { value: 'guardrails', label: 'Guardrails & Export', icon: 'gavel' },
    { value: 'intel', label: 'GQL & Planer', icon: 'terminal' },
    { value: 'lab', label: 'Diff, Clones & Bench', icon: 'science' },
  ],
  optimizer: [],
  handoff: [],
};

function groupForGraphTab(tab: GraphHubTab): GraphHubGroup {
  switch (tab) {
    case 'graph':
    case 'api':
    case 'multi-project':
      return 'explore';
    case 'analytics':
    case 'guardrails':
    case 'intel':
    case 'lab':
      return 'analyze';
    case 'optimizer':
      return 'optimizer';
    case 'handoff':
      return 'handoff';
  }
}

const BRIEF_TOKEN_OPTIONS: readonly number[] = [500, 800, 1400, 2400];

@Component({
  selector: 'app-graph',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZCheckbox,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZDisclosure,
    ZIcon,
    GraphCanvasComponent,
    GraphAnalyticsComponent,
    GraphV3StudioComponent,
    GraphV4IntelComponent,
    GraphV5LabComponent,
    GraphApiConnectionsComponent,
    GraphMultiProjectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .gh-status-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gh-status-bar__left {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
      min-width: 0;
    }

    .gh-status-bar__right {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gh-layer-select {
      min-width: calc(var(--space-9) * 2.2);
    }

    .gh-nav {
      display: grid;
      gap: var(--space-2);
    }

    .gh-tab-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gh-subtab-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gh-subtab {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      min-height: var(--control-sm);
      padding: 0 var(--space-3);
      border: 1px solid transparent;
      border-radius: var(--radius-sm);
      background: transparent;
      color: var(--text-muted);
      font-family: var(--font-body);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .gh-subtab:hover {
      background: var(--surface-hover);
      color: var(--text);
    }

    .gh-subtab:focus-visible {
      outline: 2px solid var(--focus);
      outline-offset: 2px;
    }

    .gh-subtab--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
      font-weight: 600;
    }

    .gh-brief-panel {
      border-left: 3px solid var(--success);
    }

    .gh-watcher-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .gh-watcher-strip__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .gh-watcher-strip__actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .gh-highlight-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-md);
    }

    .gh-federated-panel {
      border-left: 3px solid var(--info);
    }

    .gh-cross-link-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 3.5);
      overflow-y: auto;
    }

    .gh-cross-link-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gh-cross-link-endpoints {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
      word-break: break-word;
    }

    .gh-chip-list {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .gh-node-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
      max-width: 100%;
    }

    .gh-node-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gh-node-chip--active {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gh-edge-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 3);
      overflow-y: auto;
    }

    .gh-edge-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .gh-path-chain {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .gh-path-hop {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gh-hub-list {
      display: grid;
      gap: var(--space-2);
    }

    .gh-hub-item {
      display: grid;
      gap: var(--space-2);
      width: 100%;
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      color: var(--text);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .gh-hub-item:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .gh-hub-item--selected {
      border-color: var(--accent);
      background: var(--accent-subtle);
    }

    .gh-hub-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .gh-subsystem-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 720px) {
      .gh-subsystem-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .gh-subsystem-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gh-progress-track {
      height: var(--space-2);
      width: 100%;
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      overflow: hidden;
    }

    .gh-progress-fill {
      height: 100%;
      border-radius: var(--radius-full);
      background: var(--info);
      transition: width 200ms ease, background-color 150ms ease;
    }

    .gh-progress-fill--success {
      background: var(--success);
    }

    .gh-progress-fill--warning {
      background: var(--warning);
    }

    .gh-progress-fill--danger {
      background: var(--danger);
    }

    .gh-progress-fill--accent {
      background: var(--accent);
    }

    .gh-score-hero {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-4);
    }

    .gh-score-figure {
      display: flex;
      align-items: baseline;
      gap: var(--space-3);
    }

    .gh-check-row {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .gh-check-row--passed {
      border-left-color: var(--success);
    }

    .gh-check-row--failed {
      border-left-color: var(--warning);
    }

    .gh-check-main {
      display: grid;
      gap: var(--space-1);
      flex: 1 1 260px;
      min-width: 0;
    }

    .gh-opt-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .gh-opt-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .gh-opt-bucket {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      align-content: start;
    }

    .gh-opt-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .gh-handoff-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .gh-handoff-head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .gh-handoff-foot {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .gh-steps-list {
      margin: 0;
      padding-left: var(--space-4);
      display: grid;
      gap: var(--space-1);
      color: var(--text);
    }

    .gh-muted-line {
      margin: 0;
      color: var(--text-muted);
      white-space: pre-wrap;
      word-break: break-word;
    }

    .gh-inspector-panel {
      border-left: 3px solid var(--accent);
    }

    .gh-wrap-code {
      white-space: pre-wrap;
      word-break: break-word;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Code Knowledge Graph &amp; Handoff Hub"
        [sub]="headerSubtitle()"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="buildingGraph()"
            (click)="buildGraph()"
          >
            <z-icon name="account_tree" size="sm" />
            Graph neu bauen
          </button>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="optimizing()"
            (click)="runOptimizeRepo()"
          >
            <z-icon name="auto_fix_high" size="sm" />
            Repo optimal einrichten
          </button>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="creatingHandoff()"
            (click)="jumpOrCreateHandoff()"
          >
            <z-icon name="sync_alt" size="sm" />
            Handoff erstellen
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder starte den Einrichtungs-Assistenten, um den Code Knowledge Graph, das AI-Repo-Setup und das Context-Guard Handoff-System zu nutzen.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- Context-Guard Status Bar & Workspace/Layer Switcher -->
        <section class="gh-status-bar" aria-label="Statusleiste für Workspace, AI-Readiness und Kontext-Druck">
          <div class="gh-status-bar__left">
            <div class="z-cluster">
              <z-icon name="folder_special" size="sm" />
              <span class="title-sm">{{ ws.name }}</span>
            </div>

            @if (layers().length > 0) {
              <div class="gh-layer-select">
                <z-select size="sm">
                  <select
                    aria-label="Repo oder Layer auswählen"
                    [ngModel]="selectedLayer()"
                    (ngModelChange)="onLayerChange($event)"
                  >
                    <option value="">Alle / Root-Repo ({{ ws.name }})</option>
                    @for (layer of layers(); track layer.id) {
                      <option [value]="layer.id">
                        {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                      </option>
                    }
                  </select>
                </z-select>
              </div>
            } @else {
              <span class="caption z-mono z-muted">{{ ws.path }}</span>
            }
          </div>

          <div class="gh-status-bar__right">
            @if (audit(); as a) {
              <z-badge [status]="readinessBadgeStatus(a.score)" [dot]="true">
                AI-Readiness: {{ a.score }}&nbsp;% (Note {{ a.grade }})
              </z-badge>
            } @else if (loadingAudit()) {
              <z-badge status="neutral">Audit lädt…</z-badge>
            }

            @if (pressure(); as p) {
              <z-badge [status]="pressureBadgeStatus(p.level)" [dot]="true">
                Kontext: {{ formatPercent(p.percentUsed) }}&nbsp;% · {{ pressureLevelLabel(p.level) }}
              </z-badge>
            } @else if (loadingPressure()) {
              <z-badge status="neutral">Kontext prüft…</z-badge>
            }

            <button
              zBtn="ghost"
              size="sm"
              type="button"
              [loading]="refreshingAll()"
              (click)="refreshActiveWorkspace()"
            >
              <z-icon name="refresh" size="sm" />
              Aktualisieren
            </button>
          </div>
        </section>

        @if (pressure()?.recommendHandoff && activeTab() !== 'handoff') {
          <z-alert
            [status]="pressureAlertStatus(pressure()!.level)"
            title="Kontext-Fenster stark ausgelastet — frisches Handoff empfohlen"
            icon="warning"
          >
            {{ pressure()!.message }} ({{ formatPercent(pressure()!.percentUsed) }}&nbsp;% von {{ formatNumber(pressure()!.contextWindow) }} Tokens belegt).
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              zAlertAction
              (click)="setActiveTab('handoff')"
            >
              Zum Handoff-Hub
            </button>
          </z-alert>
        }

        <!-- 2-Tier Hub Navigation: 4 Primary Groups + Secondary Sub-Bar -->
        <nav class="gh-nav" aria-label="Code Graph, Analyse, Repo-Setup und Handoff Bereiche">
          <div class="gh-tab-bar">
            <z-segment
              ariaLabel="Hauptbereiche im Graph Hub"
              [options]="groupOptions"
              [value]="activeGroup()"
              (valueChange)="onGroupSegmentChange($event)"
            />
            @if (graph(); as g) {
              <span class="caption z-muted">
                Graph-Stand: {{ formatTimestamp(g.generatedAt) }}
              </span>
            }
          </div>

          @if (activeSubTabs().length > 0) {
            <div
              class="gh-subtab-bar"
              role="tablist"
              [attr.aria-label]="activeGroup() === 'explore' ? 'Graph- und Karten-Ansichten' : 'Analyse- und Lab-Werkzeuge'"
            >
              @for (sub of activeSubTabs(); track sub.value; let i = $index) {
                <button
                  type="button"
                  role="tab"
                  class="gh-subtab body-sm"
                  [class.gh-subtab--active]="activeTab() === sub.value"
                  [attr.aria-selected]="activeTab() === sub.value"
                  [attr.tabindex]="activeTab() === sub.value ? 0 : -1"
                  (click)="setActiveTab(sub.value)"
                  (keydown)="onSubTabKeydown($event, i)"
                >
                  <z-icon [name]="sub.icon" size="sm" />
                  <span>{{ sub.label }}</span>
                </button>
              }
            </div>
          }
        </nav>

        <!-- ================================================================= -->
        <!-- TAB 1: CODE KNOWLEDGE GRAPH (GRAPH ENGINE v2)                      -->
        <!-- ================================================================= -->
        @if (activeTab() === 'graph') {
          <div class="z-stack">
            <!-- Live Background Graph Watcher & Build-Stats Strip -->
            <section
              class="gh-watcher-strip"
              aria-label="Live Background Graph Watcher und Build-Statistiken"
            >
              <div class="gh-watcher-strip__meta">
                @if (isWatcherActive()) {
                  <z-badge status="success" [dot]="true">Live-Watcher aktiv</z-badge>
                } @else {
                  <z-badge status="neutral" [dot]="true">Pausiert</z-badge>
                }

                @if (displayCacheHitRate() !== null) {
                  <z-badge [status]="cacheHitBadgeStatus(displayCacheHitRate()!)">
                    Cache-Hit: {{ displayCacheHitRate() }}&nbsp;%
                  </z-badge>
                }

                @if (displayBuildDurationMs() !== null) {
                  <z-badge status="neutral">
                    Build: {{ formatNumber(displayBuildDurationMs()) }}&nbsp;ms{{ graph()?.buildStats?.incremental ? ' · Inkrementell' : '' }}
                  </z-badge>
                }

                @if (graph()?.analytics; as ga) {
                  <button
                    type="button"
                    class="gh-node-chip caption"
                    (click)="setActiveTab('analytics')"
                  >
                    <z-badge [status]="healthBadgeStatus(ga.healthScore)" [dot]="true">
                      Architektur: {{ ga.healthGrade }} ({{ ga.healthScore }}/100)
                    </z-badge>
                  </button>
                }

                @if (liveSyncState() === 'pending') {
                  <z-badge status="info" [dot]="true">Live-Update empfangen · aktualisiere…</z-badge>
                } @else if (liveSyncState() === 'synced' && lastLiveEventMessage()) {
                  <z-badge status="success" [dot]="true" [title]="lastLiveEventMessage()">
                    Live synchronisiert
                  </z-badge>
                }

                @if (watcherStatus(); as wStat) {
                  @if (wStat.watchedRepos > 0) {
                    <span class="caption z-muted">
                      {{ formatNumber(wStat.watchedRepos) }} Repos überwacht · {{ formatNumber(wStat.totalAutoBuilds) }} Auto-Builds
                    </span>
                  }
                }
              </div>

              <div class="gh-watcher-strip__actions">
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="setActiveTab('api')"
                >
                  <z-icon name="api" size="sm" />
                  API-Verbindungen
                </button>

                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="setActiveTab('multi-project')"
                >
                  <z-icon name="hub" size="sm" />
                  Multi-Projekt
                </button>

                @if (layers().length > 1) {
                  <button
                    [zBtn]="federatedOpen() ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    [loading]="loadingFederated()"
                    (click)="toggleFederatedView()"
                  >
                    <z-icon name="layers" size="sm" />
                    Solution-Layer ({{ layers().length }})
                  </button>
                }

                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="togglingWatcher()"
                  (click)="toggleWatcher()"
                >
                  <z-icon [name]="watcherStatus()?.enabled ? 'pause_circle' : 'play_circle'" size="sm" />
                  {{ watcherStatus()?.enabled ? 'Watcher Aus' : 'Watcher An' }}
                </button>

                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="syncingWatcher()"
                  (click)="triggerWatcherSync()"
                >
                  <z-icon name="sync" size="sm" />
                  Jetzt synchronisieren
                </button>
              </div>
            </section>

            @if (watcherStatus()?.lastError; as wErr) {
              <z-alert status="warning" title="Live-Watcher Hinweis" icon="warning">
                {{ wErr }}
              </z-alert>
            }

            <!-- Federated Multi-Repo Graph Drawer / Panel -->
            @if (federatedOpen() && layers().length > 1) {
              <z-panel
                class="gh-federated-panel"
                title="Federated Multi-Repo Graph &amp; Cross-Layer Links"
                headingLevel="2"
              >
                <div class="z-cluster" zPanelActions>
                  @if (federatedGraph()?.unified) {
                    <button
                      [zBtn]="useUnifiedCanvas() ? 'primary' : 'secondary'"
                      size="sm"
                      type="button"
                      (click)="toggleUnifiedCanvas()"
                    >
                      <z-icon name="lan" size="sm" />
                      {{ useUnifiedCanvas() ? 'Unified-Graph aktiv' : 'Im Canvas anzeigen' }}
                    </button>
                  }
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="loadingFederated()"
                    (click)="loadFederatedGraph()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="closeFederatedView()"
                  >
                    Schließen
                  </button>
                </div>

                @if (federatedError(); as fErr) {
                  <z-alert status="danger" title="Federated Graph konnte nicht geladen werden" icon="error">
                    {{ fErr }}
                  </z-alert>
                } @else if (loadingFederated() && !federatedGraph()) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Aggregiere Multi-Repo Layer-Graphen und Cross-Layer API-Verknüpfungen…
                  </p>
                } @else if (federatedGraph(); as fg) {
                  <div class="z-stack">
                    <z-metrics>
                      <z-metric label="Layer" [value]="formatNumber(fg.layerCount)" />
                      <z-metric label="Dateien gesamt" [value]="formatNumber(fg.totalFiles)" />
                      <z-metric label="Knoten gesamt" [value]="formatNumber(fg.totalNodes)" />
                      <z-metric label="Kanten gesamt" [value]="formatNumber(fg.totalEdges)" />
                      <z-metric
                        label="Cross-Layer Links"
                        [value]="formatNumber(fg.crossLayerLinks.length)"
                        sub="API- &amp; Modul-Brücken"
                      />
                    </z-metrics>

                    <div class="z-stack" style="gap: var(--space-2);">
                      <span class="title-sm">
                        Cross-Layer API- &amp; Abhängigkeits-Links ({{ fg.crossLayerLinks.length }})
                      </span>
                      @if (fg.crossLayerLinks.length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Keine direkten Cross-Layer API- oder Paket-Brücken zwischen den Layern erkannt.
                        </p>
                      } @else {
                        <div class="gh-cross-link-list">
                          @for (link of fg.crossLayerLinks; track crossLinkKey(link, $index)) {
                            <div class="gh-cross-link-row">
                              <div class="gh-cross-link-endpoints mono-sm">
                                <z-badge status="info">{{ link.fromLayer }}</z-badge>
                                <span>{{ shortNodeId(link.fromNode) }}</span>
                                <span class="z-muted">→</span>
                                <z-badge status="success">{{ link.toLayer }}</z-badge>
                                <span>{{ shortNodeId(link.toNode) }}</span>
                              </div>
                              <div class="z-cluster">
                                <z-badge status="neutral">{{ link.relation }}</z-badge>
                                @if (link.route) {
                                  <z-badge status="info">{{ link.route }}</z-badge>
                                }
                              </div>
                            </div>
                          }
                        </div>
                      }
                    </div>

                    @if (fg.layers && fg.layers.length > 0) {
                      <div class="z-stack" style="gap: var(--space-2);">
                        <span class="title-sm">Enthaltene Layer-Graphen ({{ fg.layers.length }})</span>
                        <div class="gh-chip-list">
                          @for (lg of fg.layers; track lg.layerId || lg.rootPath) {
                            <button
                              type="button"
                              class="gh-node-chip caption"
                              [class.gh-node-chip--active]="selectedLayer() === (lg.layerId || '')"
                              (click)="focusFederatedLayer(lg.layerId || '')"
                            >
                              <span class="z-mono">{{ lg.layerName || lg.layerId || 'Root' }}</span>
                              <z-badge status="neutral">{{ formatNumber(lg.nodeCount) }} Nodes</z-badge>
                              <z-badge status="neutral">{{ formatNumber(lg.edgeCount) }} Edges</z-badge>
                            </button>
                          }
                        </div>
                      </div>
                    }
                  </div>
                }
              </z-panel>
            }

            @if (graphError(); as gErr) {
              <z-alert status="danger" title="Code Knowledge Graph konnte nicht geladen werden" icon="error">
                {{ gErr }}
              </z-alert>
            }

            @if (!graph() && !loadingGraph()) {
              <z-panel title="Code Knowledge Graph noch nicht erstellt">
                <z-empty-state title="Kein Knowledge Graph vorhanden">
                  Erstelle jetzt den strukturellen Code Knowledge Graph für {{ activeScopeLabel() }}, um Architektur-Hubs, Abhängigkeiten, Pfad-Tracer und kompakte AI-Kontext-Snippets zu nutzen.
                  <button
                    zBtn="primary"
                    type="button"
                    zEmptyAction
                    [loading]="buildingGraph()"
                    (click)="buildGraph()"
                  >
                    Graph jetzt bauen
                  </button>
                </z-empty-state>
              </z-panel>
            } @else if (graph(); as g) {
              <!-- Stats Row -->
              <z-panel title="Graph-Übersicht &amp; Token-Effizienz" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  @for (lang of languageEntries(); track lang.name) {
                    <z-badge status="neutral">{{ lang.name }}: {{ formatNumber(lang.count) }}</z-badge>
                  }
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="buildingGraph()"
                    (click)="buildGraph()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Neu indizieren
                  </button>
                </div>

                <z-metrics>
                  <z-metric label="Dateien" [value]="formatNumber(g.fileCount)" />
                  <z-metric label="Knoten (Nodes)" [value]="formatNumber(g.nodeCount)" />
                  <z-metric label="Beziehungen (Edges)" [value]="formatNumber(g.edgeCount)" />
                  <z-metric label="Subsysteme" [value]="formatNumber(g.subsystemCount)" />
                  <z-metric
                    label="Geschätzte Token-Ersparnis"
                    [value]="g.estimatedTokenSavings || '—'"
                    sub="durch kompakte Graph-Abfragen"
                  />
                </z-metrics>
              </z-panel>

              <!-- Interactive Graph Canvas (Graph Engine v2) -->
              <z-panel
                [title]="useUnifiedCanvas() && federatedGraph()?.unified ? 'Interaktive Architektur-Karte (Federated Unified Graph)' : 'Interaktive Architektur-Karte (Zoom, Pan, PageRank &amp; Filter)'"
                headingLevel="2"
              >
                <div class="z-cluster" zPanelActions>
                  @if (useUnifiedCanvas() && federatedGraph()?.unified) {
                    <z-badge status="info" [dot]="true">Federated Unified</z-badge>
                    <button zBtn="ghost" size="sm" type="button" (click)="useUnifiedCanvas.set(false)">
                      Einzel-Graph zeigen
                    </button>
                  }
                  @if (hasCanvasHighlights()) {
                    <z-badge status="warning" [dot]="true">
                      {{ highlightSourceLabel() }}: {{ effectiveSeedNodeIds().length }} Seeds · {{ effectiveHighlightedNodeIds().length }} markiert
                    </z-badge>
                    <button zBtn="ghost" size="sm" type="button" (click)="clearCanvasHighlights()">
                      <z-icon name="layers_clear" size="sm" />
                      Markierung leeren
                    </button>
                  }
                  @if (selectedNodeId()) {
                    <button zBtn="ghost" size="sm" type="button" (click)="closeInspector()">
                      Auswahl aufheben
                    </button>
                  }
                </div>

                <app-graph-canvas
                  [graph]="activeCanvasGraph()"
                  [selectedNodeId]="selectedNodeId() || null"
                  [highlightedNodeIds]="effectiveHighlightedNodeIds()"
                  [seedNodeIds]="effectiveSeedNodeIds()"
                  (nodeSelected)="onSelectNode($event)"
                />
              </z-panel>

              <!-- Inline Node-Inspector -->
              @if (loadingExplain() || explainedNode() || explainError()) {
                <z-panel
                  class="gh-inspector-panel"
                  [title]="explainedNode() ? 'Node-Inspector — ' + explainedNode()!.node.label : 'Node-Inspector'"
                  headingLevel="2"
                >
                  <div class="z-cluster" zPanelActions>
                    @if (explainedNode(); as ex) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="setPathFromNode(ex.node.id)"
                      >
                        Als Pfad-Start
                      </button>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="setPathToNode(ex.node.id)"
                      >
                        Als Pfad-Ziel
                      </button>
                    }
                    <button zBtn="ghost" size="sm" type="button" (click)="closeInspector()">
                      Schließen
                    </button>
                  </div>

                  @if (loadingExplain()) {
                    <p class="body-sm z-muted" style="margin: 0;">Lade Knoten-Details und Abhängigkeiten…</p>
                  } @else if (explainError(); as exErr) {
                    <z-alert status="danger" title="Knoten konnte nicht inspiziert werden">
                      {{ exErr }}
                    </z-alert>
                  } @else if (explainedNode(); as ex) {
                    <div class="z-stack">
                      <div class="z-cluster">
                        <z-badge status="info">{{ ex.node.kind }}</z-badge>
                        <z-badge status="neutral">Subsystem: {{ ex.node.subsystem }}</z-badge>
                        @if (ex.node.language) {
                          <z-badge status="neutral">{{ ex.node.language }}</z-badge>
                        }
                        <z-badge status="success">Grad: {{ ex.node.degree }} (In {{ ex.node.inDegree }} / Out {{ ex.node.outDegree }})</z-badge>
                        @if (ex.node.file) {
                          <span class="caption z-mono z-muted">
                            {{ ex.node.file }}{{ ex.node.line ? ':' + ex.node.line : '' }}
                          </span>
                        }
                      </div>

                      @if (ex.node.symbols && ex.node.symbols.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Exportierte Symbole ({{ ex.node.symbols.length }})</span>
                          <div class="gh-chip-list">
                            @for (sym of ex.node.symbols.slice(0, 20); track sym) {
                              <z-badge status="neutral">{{ sym }}</z-badge>
                            }
                          </div>
                        </div>
                      }

                      <div class="ops-grid-equal">
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Eingehende Aufrufer / Imports ({{ ex.incoming.length }})</span>
                          @if (ex.incoming.length === 0) {
                            <p class="body-sm z-muted" style="margin: 0;">Keine eingehenden Beziehungen erfasst.</p>
                          } @else {
                            <div class="gh-edge-list">
                              @for (edge of ex.incoming; track edgeKey(edge, $index)) {
                                <div class="gh-edge-row">
                                  <button
                                    type="button"
                                    class="gh-node-chip mono-sm"
                                    (click)="explainNode(edge.from)"
                                  >
                                    {{ shortNodeId(edge.from) }}
                                  </button>
                                  <div class="z-cluster">
                                    <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                    <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                      {{ edge.confidence }}
                                    </z-badge>
                                  </div>
                                </div>
                              }
                            </div>
                          }
                        </div>

                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Ausgehende Abhängigkeiten ({{ ex.outgoing.length }})</span>
                          @if (ex.outgoing.length === 0) {
                            <p class="body-sm z-muted" style="margin: 0;">Keine ausgehenden Beziehungen erfasst.</p>
                          } @else {
                            <div class="gh-edge-list">
                              @for (edge of ex.outgoing; track edgeKey(edge, $index)) {
                                <div class="gh-edge-row">
                                  <button
                                    type="button"
                                    class="gh-node-chip mono-sm"
                                    (click)="explainNode(edge.to)"
                                  >
                                    {{ shortNodeId(edge.to) }}
                                  </button>
                                  <div class="z-cluster">
                                    <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                    <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                      {{ edge.confidence }}
                                    </z-badge>
                                  </div>
                                </div>
                              }
                            </div>
                          }
                        </div>
                      </div>

                      @if (ex.neighbors.length > 0) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="title-sm">Direkte Nachbar-Knoten ({{ ex.neighbors.length }})</span>
                          <div class="gh-chip-list">
                            @for (nb of ex.neighbors; track nb.id) {
                              <button
                                type="button"
                                class="gh-node-chip mono-sm"
                                (click)="explainNode(nb.id)"
                              >
                                <span>{{ nb.label }}</span>
                                <span class="caption z-subtle">{{ nb.subsystem }}</span>
                              </button>
                            }
                          </div>
                        </div>
                      }
                    </div>
                  }
                </z-panel>
              }

              <!-- Collapsible Autonomous Agent Brief (Zero-LLM) -->
              <z-panel
                class="gh-brief-panel"
                title="Autonomous Agent Brief (Zero-LLM Architektur-Briefing)"
                headingLevel="2"
              >
                <div class="z-cluster" zPanelActions>
                  <z-badge status="info">0 LLM-Calls</z-badge>
                  @if (agentBrief(); as br) {
                    <z-badge status="neutral">~{{ formatNumber(br.estimatedTokens) }}&nbsp;Tokens</z-badge>
                    <z-badge [status]="healthBadgeStatus(br.healthScore)" [dot]="true">
                      Health {{ br.healthGrade }} ({{ br.healthScore }}/100)
                    </z-badge>
                  }
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingBrief()"
                    (click)="loadAgentBrief(false, true)"
                  >
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                  @if (agentBrief(); as br) {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="copyText(br.briefMarkdown, 'Agent-Brief Markdown')"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Kopieren
                    </button>
                  }
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="writingBrief()"
                    (click)="loadAgentBrief(true, true)"
                  >
                    <z-icon name="save" size="sm" />
                    In .zenit-graph/agent-brief.md schreiben
                  </button>
                </div>

                <z-disclosure
                  title="Kompaktes Architektur-Briefing für KI-Agenten anzeigen"
                  [summary]="agentBriefSummaryLabel()"
                  [open]="briefOpen()"
                  (openChange)="onBriefOpenChange($event)"
                >
                  <div class="z-stack" style="padding-top: var(--space-3);">
                    <div class="gh-hub-head">
                      <span class="caption z-muted">
                        Token-Budget für deterministisches Agent-Briefing (<span class="z-mono">GET /api/workspaces/{{ ws.id }}/graph/brief</span>):
                      </span>
                      <z-select size="sm">
                        <select
                          aria-label="Token-Budget für Agent Brief"
                          [ngModel]="briefMaxTokens()"
                          (ngModelChange)="onBriefMaxTokensChange($event)"
                        >
                          @for (tok of briefTokenOptions; track tok) {
                            <option [ngValue]="tok">{{ tok }} Tokens</option>
                          }
                        </select>
                      </z-select>
                    </div>

                    @if (briefError(); as bErr) {
                      <z-alert status="danger" title="Agent-Brief konnte nicht geladen werden" icon="error">
                        {{ bErr }}
                      </z-alert>
                    } @else if (loadingBrief() && !agentBrief()) {
                      <p class="body-sm z-muted" style="margin: 0;">
                        Erzeuge kompaktes Architektur-Briefing aus dem Code Knowledge Graph…
                      </p>
                    } @else if (agentBrief(); as br) {
                      <div class="z-cluster">
                        <z-badge [status]="healthBadgeStatus(br.healthScore)" [dot]="true">
                          Health: {{ br.healthScore }}/100 (Note {{ br.healthGrade }})
                        </z-badge>
                        <z-badge status="info">
                          Modularität Q={{ formatDecimal2(br.modularity) }}
                        </z-badge>
                        <z-badge status="neutral">
                          API-Coverage: {{ formatNumber(br.contractCoverage) }}&nbsp;%
                        </z-badge>
                        <z-badge [status]="br.cycleCount > 0 ? 'warning' : 'success'">
                          Zyklen: {{ formatNumber(br.cycleCount) }}
                        </z-badge>
                        <z-badge status="neutral">
                          ~{{ formatNumber(br.estimatedTokens) }}&nbsp;Tokens
                        </z-badge>
                      </div>

                      @if (br.writtenPath) {
                        <z-alert status="success" title="In Datei geschrieben" icon="check_circle">
                          Gespeichert unter <span class="z-mono">{{ br.writtenPath }}</span>
                        </z-alert>
                      }

                      @if ((br.activeWarnings ?? []).length > 0) {
                        <div class="gh-chip-list">
                          @for (w of br.activeWarnings ?? []; track w) {
                            <z-badge status="warning">{{ w }}</z-badge>
                          }
                        </div>
                      }

                      <pre class="ops-code-box mono-sm gh-wrap-code">{{ br.briefMarkdown }}</pre>
                    }
                  </div>
                </z-disclosure>
              </z-panel>

              <!-- Graph Query & Pfad-Tracer Side-by-Side -->
              <div class="ops-grid-equal">
                <!-- Left: Graph-Abfrage -->
                <z-panel title="Graph-Abfrage (Symbol, Datei, Route oder Konzept)" headingLevel="2">
                  <form class="z-stack" (ngSubmit)="runGraphQuery()">
                    <z-field
                      label="Suchbegriff im Knowledge Graph"
                      for="gh-query-input"
                    >
                      <div class="ops-inline-input">
                        <input
                          zInput
                          id="gh-query-input"
                          name="graphQuery"
                          data-page-search
                          [mono]="true"
                          [(ngModel)]="graphQueryInput"
                          placeholder="z. B. AuthService, /api/workspaces, Pipeline, handler"
                        />
                        <button
                          zBtn="primary"
                          size="sm"
                          type="submit"
                          [loading]="queryingGraph()"
                        >
                          <z-icon name="search" size="sm" />
                          Abfragen
                        </button>
                      </div>
                    </z-field>
                  </form>

                  @if (queryError(); as qErr) {
                    <div style="margin-top: var(--space-3);">
                      <z-alert status="danger" title="Graph-Abfrage fehlgeschlagen">{{ qErr }}</z-alert>
                    </div>
                  }

                  @if (queryResult(); as qr) {
                    <div class="z-stack" style="margin-top: var(--space-4);">
                      <div class="z-cluster">
                        <z-badge status="info">{{ qr.matchedNodes.length }} Treffer-Knoten</z-badge>
                        <z-badge status="neutral">{{ qr.relatedEdges.length }} Beziehungen</z-badge>
                      </div>

                      @if (qr.matchedNodes.length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Keine passenden Knoten für „{{ qr.query }}“ gefunden.
                        </p>
                      } @else {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="caption z-muted">Gefundene Knoten (Klick öffnet Inspector)</span>
                          <div class="gh-chip-list">
                            @for (node of qr.matchedNodes; track node.id) {
                              <button
                                type="button"
                                class="gh-node-chip mono-sm"
                                [class.gh-node-chip--active]="selectedNodeId() === node.id"
                                (click)="explainNode(node.id)"
                              >
                                <span>{{ node.label }}</span>
                                <span class="caption z-subtle">({{ node.degree }})</span>
                              </button>
                            }
                          </div>
                        </div>
                      }

                      @if (qr.relatedEdges.length > 0) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <span class="caption z-muted">Verknüpfte Kanten</span>
                          <div class="gh-edge-list">
                            @for (edge of qr.relatedEdges.slice(0, 20); track edgeKey(edge, $index)) {
                              <div class="gh-edge-row caption">
                                <span class="z-mono">{{ shortNodeId(edge.from) }} → {{ shortNodeId(edge.to) }}</span>
                                <div class="z-cluster">
                                  <z-badge status="neutral">{{ edge.relation }}</z-badge>
                                  <z-badge [status]="confidenceBadgeStatus(edge.confidence)">
                                    {{ edge.confidence }}
                                  </z-badge>
                                </div>
                              </div>
                            }
                          </div>
                        </div>
                      }

                      @if (qr.contextSnippet) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <div class="gh-hub-head">
                            <span class="title-sm">Kompaktes AI-Kontext-Snippet</span>
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              (click)="copyText(qr.contextSnippet, 'AI-Kontext-Snippet')"
                            >
                              <z-icon name="content_copy" size="sm" />
                              Kopieren
                            </button>
                          </div>
                          <pre class="ops-code-box mono-sm gh-wrap-code">{{ qr.contextSnippet }}</pre>
                        </div>
                      }
                    </div>
                  }
                </z-panel>

                <!-- Right: Pfad-Tracer (A -> B) -->
                <z-panel title="Pfad-Tracer (A → B)" headingLevel="2">
                  <datalist id="gh-node-suggestions">
                    @for (n of g.nodes.slice(0, 160); track n.id) {
                      <option [value]="n.id">{{ n.label }} ({{ n.subsystem }})</option>
                    }
                  </datalist>

                  <form class="z-stack" (ngSubmit)="runPathTrace()">
                    <div class="ops-form-row">
                      <z-field label="Start-Knoten (A)" for="gh-path-from">
                        <input
                          zInput
                          id="gh-path-from"
                          name="pathFrom"
                          list="gh-node-suggestions"
                          [mono]="true"
                          [(ngModel)]="pathFromInput"
                          placeholder="Knoten-ID oder Dateiname"
                        />
                      </z-field>

                      <z-field label="Ziel-Knoten (B)" for="gh-path-to">
                        <input
                          zInput
                          id="gh-path-to"
                          name="pathTo"
                          list="gh-node-suggestions"
                          [mono]="true"
                          [(ngModel)]="pathToInput"
                          placeholder="Ziel-Knoten oder Symbol"
                        />
                      </z-field>
                    </div>

                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="submit"
                        [loading]="tracingPath()"
                      >
                        <z-icon name="route" size="sm" />
                        Pfad verfolgen
                      </button>
                      <button
                        zBtn="ghost"
                        size="sm"
                        type="button"
                        (click)="swapPathEndpoints()"
                      >
                        <z-icon name="swap_horiz" size="sm" />
                        Tauschen
                      </button>
                    </div>
                  </form>

                  @if (pathError(); as pErr) {
                    <div style="margin-top: var(--space-3);">
                      <z-alert status="danger" title="Pfad-Analyse fehlgeschlagen">{{ pErr }}</z-alert>
                    </div>
                  }

                  @if (pathResult(); as pr) {
                    <div class="z-stack" style="margin-top: var(--space-4);">
                      <div class="z-cluster">
                        @if (pr.found) {
                          <z-badge status="success" [dot]="true">Pfad gefunden</z-badge>
                          <z-badge status="info">{{ pr.hops }} {{ pr.hops === 1 ? 'Hop' : 'Hops' }}</z-badge>
                        } @else {
                          <z-badge status="warning" [dot]="true">Kein direkter Pfad</z-badge>
                        }
                      </div>

                      @if (pr.found && pr.nodes.length > 0) {
                        <div class="gh-path-chain">
                          @for (node of pr.nodes; track node.id; let idx = $index) {
                            <button
                              type="button"
                              class="gh-node-chip mono-sm"
                              [class.gh-node-chip--active]="selectedNodeId() === node.id"
                              (click)="explainNode(node.id)"
                            >
                              <span>{{ node.label }}</span>
                              <span class="caption z-subtle">{{ node.subsystem }}</span>
                            </button>

                            @if (idx < pr.edges.length) {
                              <span class="gh-path-hop caption">
                                <span>→</span>
                                <z-badge status="neutral">{{ pr.edges[idx].relation }}</z-badge>
                                <z-badge [status]="confidenceBadgeStatus(pr.edges[idx].confidence)">
                                  {{ pr.edges[idx].confidence }}
                                </z-badge>
                                <span>→</span>
                              </span>
                            }
                          }
                        </div>
                      } @else if (!pr.found) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Zwischen „{{ pr.from }}“ und „{{ pr.to }}“ existiert im aktuellen Graph keine Verbindung.
                        </p>
                      }
                    </div>
                  }
                </z-panel>
              </div>

              <!-- God Nodes (Architecture Hubs) & Subsystems -->
              <div class="ops-grid-2">
                <z-panel title="God Nodes (Architektur-Hubs)" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="info">{{ g.godNodes.length }} Hubs</z-badge>
                  </div>

                  @if (g.godNodes.length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine zentralen Architektur-Hubs erkannt.
                    </p>
                  } @else {
                    <div class="gh-hub-list">
                      @for (hub of g.godNodes; track hub.id) {
                        <button
                          type="button"
                          class="gh-hub-item"
                          [class.gh-hub-item--selected]="selectedNodeId() === hub.id"
                          (click)="explainNode(hub.id)"
                        >
                          <div class="gh-hub-head">
                            <span class="title-sm z-mono">{{ hub.label }}</span>
                            <div class="z-cluster">
                              <z-badge status="info">{{ hub.subsystem }}</z-badge>
                              <z-badge status="neutral">Grad {{ hub.degree }}</z-badge>
                              <z-badge status="success">In {{ hub.inDegree }}</z-badge>
                              <z-badge status="neutral">Out {{ hub.outDegree }}</z-badge>
                            </div>
                          </div>

                          @if (hub.file) {
                            <span class="caption z-mono z-muted">{{ hub.file }}</span>
                          }

                          @if (hub.symbols && hub.symbols.length > 0) {
                            <div class="gh-chip-list">
                              @for (sym of hub.symbols.slice(0, 6); track sym) {
                                <z-badge status="neutral">{{ sym }}</z-badge>
                              }
                            </div>
                          }
                        </button>
                      }
                    </div>
                  }
                </z-panel>

                <z-panel title="Subsysteme &amp; Modul-Cluster" headingLevel="2">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="neutral">{{ g.subsystems.length }} Bereiche</z-badge>
                  </div>

                  @if (g.subsystems.length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine Subsysteme gefunden.
                    </p>
                  } @else {
                    <div class="gh-subsystem-grid">
                      @for (sub of g.subsystems; track sub.name) {
                        <article class="gh-subsystem-card">
                          <div class="gh-hub-head">
                            <span class="title-sm">{{ sub.name }}</span>
                            <div class="z-cluster">
                              <z-badge status="neutral">{{ sub.nodeCount }} Knoten</z-badge>
                              <z-badge status="neutral">{{ sub.edgeCount }} Kanten</z-badge>
                            </div>
                          </div>

                          @if (sub.topNodes && sub.topNodes.length > 0) {
                            <div class="gh-chip-list">
                              @for (topId of sub.topNodes; track topId) {
                                <button
                                  type="button"
                                  class="gh-node-chip caption z-mono"
                                  [class.gh-node-chip--active]="selectedNodeId() === topId"
                                  (click)="explainNode(topId)"
                                >
                                  {{ shortNodeId(topId) }}
                                </button>
                              }
                            </div>
                          }
                        </article>
                      }
                    </div>
                  }
                </z-panel>
              </div>
            }
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 2: API-VERBINDUNGEN (DEEP API FLOW & CONTRACT EXPLORER)        -->
        <!-- ================================================================= -->
        @if (activeTab() === 'api') {
          <app-graph-api-connections
            [workspaceId]="ws.id"
            [layerId]="selectedLayer()"
            [hasLayers]="layers().length > 1"
            [graphStamp]="graphRevisionStamp()"
            (inspectNode)="onAnalyticsInspectNode($event)"
          />
        }

        <!-- ================================================================= -->
        <!-- TAB 3: MULTI-PROJEKT-GRAPH & CROSS-REPO ANALYZER                   -->
        <!-- ================================================================= -->
        @if (activeTab() === 'multi-project') {
          <app-graph-multi-project
            [activeWorkspaceId]="ws.id"
            (inspectNode)="onAnalyticsInspectNode($event)"
          />
        }

        <!-- ================================================================= -->
        <!-- TAB 4: ARCHITEKTUR, IMPACT & SMART CONTEXT PACKER (ENGINE v2)      -->
        <!-- ================================================================= -->
        @if (activeTab() === 'analytics') {
          <div class="z-stack">
            @if (hasCanvasHighlights()) {
              <section class="gh-highlight-bar" aria-label="Synchronisierte Graph-Markierungen">
                <div class="z-cluster">
                  <z-badge status="warning" [dot]="true">
                    {{ effectiveSeedNodeIds().length }} Seeds · {{ effectiveHighlightedNodeIds().length }} Knoten im Canvas markiert
                  </z-badge>
                  <span class="caption z-muted">
                    Springe direkt zur interaktiven Karte, um Blast-Radius, Zyklen oder gepackte Dateien visuell zu prüfen.
                  </span>
                </div>
                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    (click)="setActiveTab('graph')"
                  >
                    <z-icon name="account_tree" size="sm" />
                    Im visuellen Graph anzeigen
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="clearCanvasHighlights()"
                  >
                    <z-icon name="layers_clear" size="sm" />
                    Leeren
                  </button>
                </div>
              </section>
            }

            <app-graph-analytics
              [workspaceId]="ws.id"
              [layerId]="selectedLayer()"
              [graph]="graph()"
              (highlightNodes)="onAnalyticsHighlight($event)"
              (inspectNode)="onAnalyticsInspectNode($event)"
            />
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 3: GUARDRAILS, COMMUNITIES, VERLAUF & EXPORT (ENGINE v3)       -->
        <!-- ================================================================= -->
        @if (activeTab() === 'guardrails') {
          <div class="z-stack">
            @if (hasCanvasHighlights()) {
              <section class="gh-highlight-bar" aria-label="Synchronisierte Graph-Markierungen">
                <div class="z-cluster">
                  <z-badge status="warning" [dot]="true">
                    {{ effectiveSeedNodeIds().length }} Seeds · {{ effectiveHighlightedNodeIds().length }} Knoten im Canvas markiert
                  </z-badge>
                  <span class="caption z-muted">
                    Springe direkt zur interaktiven Karte, um Regelverstöße, Communities oder extrahierte Subgraphen visuell zu prüfen.
                  </span>
                </div>
                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    (click)="setActiveTab('graph')"
                  >
                    <z-icon name="account_tree" size="sm" />
                    Im visuellen Graph anzeigen
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="clearCanvasHighlights()"
                  >
                    <z-icon name="layers_clear" size="sm" />
                    Leeren
                  </button>
                </div>
              </section>
            }

            <app-graph-v3-studio
              [workspaceId]="ws.id"
              [layerId]="selectedLayer()"
              [graph]="graph()"
              (highlightNodes)="onAnalyticsHighlight($event)"
              (inspectNode)="onAnalyticsInspectNode($event)"
            />
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 4: GQL, CONTRACTS, PLANER & CALL-CHAINS (ENGINE v4)            -->
        <!-- ================================================================= -->
        @if (activeTab() === 'intel') {
          <div class="z-stack">
            @if (hasCanvasHighlights()) {
              <section class="gh-highlight-bar" aria-label="Synchronisierte Graph-Markierungen">
                <div class="z-cluster">
                  <z-badge status="warning" [dot]="true">
                    {{ effectiveSeedNodeIds().length }} Seeds · {{ effectiveHighlightedNodeIds().length }} Knoten im Canvas markiert
                  </z-badge>
                  <span class="caption z-muted">
                    Springe direkt zur interaktiven Karte, um GQL-Treffer, Contract-Drift, Plan-Schritte oder Call-Chains visuell zu prüfen.
                  </span>
                </div>
                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    (click)="setActiveTab('graph')"
                  >
                    <z-icon name="account_tree" size="sm" />
                    Im visuellen Graph anzeigen
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="clearCanvasHighlights()"
                  >
                    <z-icon name="layers_clear" size="sm" />
                    Leeren
                  </button>
                </div>
              </section>
            }

            <app-graph-v4-intel
              [workspaceId]="ws.id"
              [layerId]="selectedLayer()"
              [graph]="graph()"
              (highlightNodes)="onAnalyticsHighlight($event)"
              (inspectNode)="onAnalyticsInspectNode($event)"
            />
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 5: SIMILARITY, GIT-DIFF, REFACTOR & BENCHMARK (ENGINE v5)      -->
        <!-- ================================================================= -->
        @if (activeTab() === 'lab') {
          <app-graph-v5-lab
            [workspaceId]="ws.id"
            [layer]="selectedLayer()"
            [selectedNode]="selectedNode()"
            (nodeSelected)="onAnalyticsInspectNode($event)"
          />
        }

        <!-- ================================================================= -->
        <!-- TAB 6: OPTIMALES AI-REPO-SETUP                                     -->
        <!-- ================================================================= -->
        @if (activeTab() === 'optimizer') {
          <div class="z-stack">
            @if (auditError(); as aErr) {
              <z-alert status="danger" title="Repo-Audit fehlgeschlagen" icon="error">
                {{ aErr }}
              </z-alert>
            }

            @if (audit(); as a) {
              <!-- Readiness Score Card -->
              <z-panel title="AI-Readiness Score &amp; Graph-Engine" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  @if (a.graphifyInstalled) {
                    <z-badge status="success" [dot]="true">graphify CLI erkannt</z-badge>
                  } @else {
                    <z-badge status="info" [dot]="true">Integrierter Go-Graph aktiv (kein Python nötig)</z-badge>
                  }
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    [loading]="loadingAudit()"
                    (click)="loadAudit()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Neu prüfen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="gh-score-hero">
                    <div class="gh-score-figure">
                      <span class="display-lg">{{ a.score }}&nbsp;%</span>
                      <z-badge [status]="readinessBadgeStatus(a.score)" [dot]="true">
                        Note {{ a.grade }}
                      </z-badge>
                    </div>

                    <div class="z-cluster caption z-muted">
                      <span class="z-mono">{{ a.repoPath }}</span>
                      @if (a.graphExists) {
                        <z-badge status="success">
                          Graph aktiv{{ a.graphAgeHours !== undefined ? ' · vor ' + formatHours(a.graphAgeHours) : '' }}
                        </z-badge>
                      } @else {
                        <z-badge status="warning">Graph noch nicht gebaut</z-badge>
                      }
                    </div>
                  </div>

                  <div
                    class="gh-progress-track"
                    role="progressbar"
                    aria-label="AI-Readiness Score"
                    aria-valuemin="0"
                    aria-valuemax="100"
                    [attr.aria-valuenow]="clampPercent(a.score)"
                  >
                    <div
                      class="gh-progress-fill"
                      [class.gh-progress-fill--success]="a.score >= 80"
                      [class.gh-progress-fill--warning]="a.score >= 50 && a.score < 80"
                      [class.gh-progress-fill--danger]="a.score < 50"
                      [style.width.%]="clampPercent(a.score)"
                    ></div>
                  </div>

                  @if (a.recommendations && a.recommendations.length > 0) {
                    <div class="z-stack" style="gap: var(--space-1);">
                      <span class="title-sm">Empfohlene Optimierungen</span>
                      <ul class="gh-steps-list body-sm">
                        @for (rec of a.recommendations; track rec) {
                          <li>{{ rec }}</li>
                        }
                      </ul>
                    </div>
                  }
                </div>
              </z-panel>

              <!-- 1-Click Optimizer Controls -->
              <z-panel title="1-Klick AI-Repo-Optimierung" headingLevel="2">
                <div class="z-stack">
                  <z-alert status="info" title="Generischer .agent/-Standard · Sicher &amp; nicht-destruktiv" icon="verified_user">
                    Fehlende Dateien (.agentignore, .agent/-Struktur, Contracts-/Agents-Map, Knowledge Graph) werden sauber ergänzt.
                    Bestehende Konfigurationen sowie <strong>.env und .git/</strong> bleiben strikt geschützt und werden niemals überschrieben.
                  </z-alert>

                  <div class="gh-hub-head">
                    <z-checkbox
                      [checked]="installGitHook()"
                      (checkedChange)="installGitHook.set($event)"
                    >
                      Git post-commit Hook für Graph-Aktualisierung einrichten
                    </z-checkbox>

                    <button
                      zBtn="primary"
                      type="button"
                      [loading]="optimizing()"
                      (click)="runOptimizeRepo()"
                    >
                      <z-icon name="auto_fix_high" size="sm" />
                      1-Klick: Repo jetzt optimal einrichten
                    </button>
                  </div>
                </div>
              </z-panel>

              @if (optimizeResult(); as opt) {
                <z-panel title="Ergebnis der letzten Optimierung" headingLevel="2">
                  <div class="z-stack">
                    <z-alert status="success" [title]="opt.message || 'Repository erfolgreich optimiert'" icon="check_circle">
                      Zielpfad: {{ opt.repoPath }} · Neuer AI-Readiness Score: {{ opt.audit.score }}&nbsp;% (Note {{ opt.audit.grade }}).
                    </z-alert>

                    <div class="gh-opt-grid">
                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Neu erstellt</span>
                          <z-badge status="success">{{ opt.created.length }}</z-badge>
                        </div>
                        @if (opt.created.length === 0) {
                          <span class="caption z-muted">Keine neuen Dateien erstellt.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.created; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>

                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Aktualisiert</span>
                          <z-badge status="info">{{ opt.updated.length }}</z-badge>
                        </div>
                        @if (opt.updated.length === 0) {
                          <span class="caption z-muted">Keine Dateien aktualisiert.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.updated; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>

                      <div class="gh-opt-bucket">
                        <div class="gh-hub-head">
                          <span class="title-sm">Übersprungen / Geschützt</span>
                          <z-badge status="neutral">{{ opt.skipped.length }}</z-badge>
                        </div>
                        @if (opt.skipped.length === 0) {
                          <span class="caption z-muted">Keine übersprungenen Einträge.</span>
                        } @else {
                          <ul class="gh-opt-list caption z-mono">
                            @for (item of opt.skipped; track item) {
                              <li>{{ item }}</li>
                            }
                          </ul>
                        }
                      </div>
                    </div>
                  </div>
                </z-panel>
              }

              <!-- Checklist of all audit.checks -->
              <z-panel title="AI-Readiness Checkliste" headingLevel="2">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="success">{{ passedChecksCount() }} bestanden</z-badge>
                  <z-badge status="neutral">{{ a.checks.length }} gesamt</z-badge>
                </div>

                <div class="z-stack" style="gap: var(--space-2);">
                  @for (chk of a.checks; track chk.id) {
                    <div
                      class="gh-check-row"
                      [class.gh-check-row--passed]="chk.passed"
                      [class.gh-check-row--failed]="!chk.passed"
                    >
                      <div class="gh-check-main">
                        <div class="z-cluster">
                          <span class="title-sm">{{ chk.title }}</span>
                          <z-badge status="neutral">{{ checkCategoryLabel(chk.category) }}</z-badge>
                        </div>
                        <span class="body-sm z-muted">{{ chk.detail }}</span>
                        @if (chk.filePath) {
                          <span class="caption z-mono z-subtle">{{ chk.filePath }}</span>
                        }
                      </div>

                      <div class="z-cluster">
                        <z-badge status="neutral">+{{ chk.weight }}&nbsp;Pkt.</z-badge>
                        <z-badge [status]="chk.passed ? 'success' : 'warning'" [dot]="true">
                          {{ chk.passed ? 'Bestanden' : 'Fehlt' }}
                        </z-badge>
                      </div>
                    </div>
                  }
                </div>
              </z-panel>
            } @else if (loadingAudit()) {
              <z-panel title="AI-Readiness Audit">
                <p class="body-sm z-muted" style="margin: 0;">Prüfe Repository-Konfiguration…</p>
              </z-panel>
            }
          </div>
        }

        <!-- ================================================================= -->
        <!-- TAB 3: CONTEXT-GUARD & HANDOFF-SYSTEM ("HANDOUT")                  -->
        <!-- ================================================================= -->
        @if (activeTab() === 'handoff') {
          <div class="z-stack">
            <!-- Live Context-Pressure Monitor -->
            <z-panel title="Live Context-Pressure Monitor" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-select size="sm">
                  <select
                    aria-label="Modellfenster für Kontext-Berechnung"
                    [ngModel]="pressureModel()"
                    (ngModelChange)="onPressureModelChange($event)"
                  >
                    <option value="">Aktives Modell-Fenster (Auto)</option>
                    @for (m of allKnownModels(); track m.id) {
                      <option [value]="m.id">{{ m.label }}</option>
                    }
                  </select>
                </z-select>

                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="loadingPressure()"
                  (click)="loadPressure()"
                >
                  <z-icon name="refresh" size="sm" />
                  Prüfen
                </button>
              </div>

              @if (pressureError(); as prErr) {
                <z-alert status="danger" title="Kontext-Status konnte nicht geladen werden">
                  {{ prErr }}
                </z-alert>
              } @else if (pressure(); as p) {
                <div class="z-stack">
                  @if (p.recommendHandoff) {
                    <z-alert
                      [status]="pressureAlertStatus(p.level)"
                      title="Handoff empfohlen — starte eine frische, komprimierte Session"
                      icon="warning"
                    >
                      {{ p.message }} Erstelle unten ein kompaktes Handout und setze nahtlos mit frischem Kontext-Fenster fort.
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        zAlertAction
                        [loading]="creatingHandoff()"
                        (click)="createHandoff('context_threshold')"
                      >
                        Sofort-Handoff erstellen
                      </button>
                    </z-alert>
                  }

                  <z-metrics>
                    <z-metric
                      label="Kontext-Auslastung"
                      [value]="formatPercent(p.percentUsed)"
                      unit="%"
                      [percent]="p.percentUsed"
                      [sub]="pressureLevelLabel(p.level) + ' · ' + formatNumber(p.estimatedTokens) + ' / ' + formatNumber(p.contextWindow) + ' Tokens'"
                    />
                    <z-metric
                      label="Modell-Fenster"
                      [value]="p.model || 'Standard'"
                      [sub]="formatNumber(p.contextWindow) + ' Tokens Kapazität'"
                    />
                    <z-metric
                      label="Aktuelle Jobs"
                      [value]="formatNumber(p.recentJobCount)"
                      [sub]="p.lastHandoffAt ? 'Letztes Handoff: ' + formatTimestamp(p.lastHandoffAt) : 'Noch kein Handoff gespeichert'"
                    />
                  </z-metrics>

                  <div class="z-stack" style="gap: var(--space-1);">
                    <div class="gh-hub-head">
                      <span class="caption z-muted">{{ p.message }}</span>
                      <z-badge [status]="pressureBadgeStatus(p.level)" [dot]="true">
                        {{ pressureLevelLabel(p.level) }} ({{ formatPercent(p.percentUsed) }}&nbsp;%)
                      </z-badge>
                    </div>
                    <div
                      class="gh-progress-track"
                      role="progressbar"
                      aria-label="Kontext-Auslastung in Prozent"
                      aria-valuemin="0"
                      aria-valuemax="100"
                      [attr.aria-valuenow]="clampPercent(p.percentUsed)"
                    >
                      <div
                        class="gh-progress-fill"
                        [class.gh-progress-fill--success]="p.level === 'healthy'"
                        [class.gh-progress-fill--warning]="p.level === 'warning'"
                        [class.gh-progress-fill--danger]="p.level === 'critical'"
                        [style.width.%]="clampPercent(p.percentUsed)"
                      ></div>
                    </div>
                  </div>
                </div>
              } @else {
                <p class="body-sm z-muted" style="margin: 0;">Lade Kontext-Auslastung…</p>
              }
            </z-panel>

            <!-- Neues Handoff / Handout erstellen -->
            <z-panel title="Neues Handoff / Handout erstellen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="info">Bereich: {{ activeScopeLabel() }}</z-badge>
              </div>

              <form class="z-stack" (ngSubmit)="createHandoff()">
                <z-field
                  label="Optionaler Titel"
                  for="gh-handoff-title"
                >
                  <input
                    zInput
                    id="gh-handoff-title"
                    name="handoffTitle"
                    [(ngModel)]="handoffTitle"
                    placeholder="z. B. Auth-Refactor abgeschlossen — bereit für Integrationstests"
                  />
                </z-field>

                <div class="ops-grid-equal">
                  <z-field
                    label="Zusammenfassung / aktueller Fokus"
                    for="gh-handoff-summary"
                  >
                    <textarea
                      zInput
                      id="gh-handoff-summary"
                      name="handoffSummary"
                      rows="4"
                      [(ngModel)]="handoffSummary"
                      placeholder="Was wurde erreicht, welche Entscheidungen stehen fest und worauf liegt der aktuelle Fokus?"
                    ></textarea>
                  </z-field>

                  <z-field
                    label="Nächste Schritte (eine Aufgabe pro Zeile)"
                    for="gh-handoff-steps"
                  >
                    <textarea
                      zInput
                      id="gh-handoff-steps"
                      name="handoffNextSteps"
                      rows="4"
                      [(ngModel)]="handoffNextStepsText"
                      placeholder="1. Unit-Tests für Graph-Query ergänzen&#10;2. Frontend-Build prüfen&#10;3. PR erstellen"
                    ></textarea>
                  </z-field>
                </div>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="creatingHandoff()"
                  >
                    <z-icon name="compress" size="sm" />
                    Kontext komprimieren &amp; Handoff speichern
                  </button>
                  @if (handoffTitle || handoffSummary || handoffNextStepsText) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="resetHandoffForm()"
                    >
                      Eingaben leeren
                    </button>
                  }
                </div>
              </form>
            </z-panel>

            <!-- Handoff-Historie & 1-Klick Fortsetzen -->
            <z-panel title="Handoff-Historie &amp; 1-Klick Fortsetzen" headingLevel="2">
              <div class="z-cluster" zPanelActions>
                <z-badge status="neutral">{{ handoffs().length }} gespeichert</z-badge>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [loading]="loadingHandoffs()"
                  (click)="loadHandoffs()"
                >
                  <z-icon name="refresh" size="sm" />
                  Aktualisieren
                </button>
              </div>

              <div class="z-stack">
                <!-- Quick Provider / Model Choice for Resume -->
                <div class="ops-form-row">
                  <z-field label="Provider für frische Session (optional)" for="gh-resume-provider">
                    <z-select size="sm">
                      <select
                        id="gh-resume-provider"
                        name="resumeProvider"
                        [ngModel]="resumeProvider()"
                        (ngModelChange)="onResumeProviderChange($event)"
                      >
                        <option value="">Standard-Provider ({{ ws.defaultProvider || state.activeProvider() }})</option>
                        @for (prov of availableProviders(); track prov.id) {
                          <option [value]="prov.id">
                            {{ prov.name }}{{ prov.found ? '' : ' (nicht gefunden)' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Modell für frische Session (optional)" for="gh-resume-model">
                    <z-select size="sm">
                      <select
                        id="gh-resume-model"
                        name="resumeModel"
                        [ngModel]="resumeModel()"
                        (ngModelChange)="resumeModel.set($event)"
                      >
                        <option value="">Provider-Standardmodell</option>
                        @for (m of resumeModelOptions(); track m.id) {
                          <option [value]="m.id">{{ m.label }}</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                </div>

                @if (handoffError(); as hErr) {
                  <z-alert status="danger" title="Handoffs konnten nicht geladen werden">
                    {{ hErr }}
                  </z-alert>
                }

                @if (handoffs().length === 0 && !loadingHandoffs()) {
                  <z-empty-state title="Noch keine Handoffs gespeichert">
                    Speichere oben dein erstes kompaktes Handout, um lange Agent-Sessions sauber und token-sparend fortzusetzen.
                  </z-empty-state>
                } @else {
                  @for (h of handoffs(); track h.id) {
                    <article class="gh-handoff-card">
                      <div class="gh-handoff-head">
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="title-sm">{{ h.title || 'Unbenanntes Handoff' }}</span>
                          <span class="caption z-muted">
                            Erstellt: {{ formatTimestamp(h.createdAt) }}
                          </span>
                        </div>

                        <div class="z-cluster">
                          <z-badge [status]="triggerBadgeStatus(h.trigger)">
                            {{ triggerLabel(h.trigger) }}
                          </z-badge>
                          @if (h.branch) {
                            <z-badge status="neutral">{{ h.branch }}</z-badge>
                          }
                          @if (h.layerId) {
                            <z-badge status="info">{{ h.layerId }}</z-badge>
                          }
                          <z-badge status="neutral">
                            {{ formatNumber(h.tokenEstimate) }}&nbsp;Tokens
                          </z-badge>
                          <z-badge status="success" [dot]="true">
                            ~{{ formatNumber(h.savedTokensEstimate) }}&nbsp;Tokens eingespart
                          </z-badge>
                        </div>
                      </div>

                      @if (h.summary) {
                        <p class="body-sm gh-muted-line">{{ h.summary }}</p>
                      }

                      @if (h.changedFiles && h.changedFiles.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Geänderte Dateien ({{ h.changedFiles.length }})</span>
                          <div class="gh-chip-list">
                            @for (file of h.changedFiles.slice(0, 12); track file) {
                              <z-badge status="neutral">{{ file }}</z-badge>
                            }
                            @if (h.changedFiles.length > 12) {
                              <z-badge status="neutral">+{{ h.changedFiles.length - 12 }} weitere</z-badge>
                            }
                          </div>
                        </div>
                      }

                      @if (h.nextSteps && h.nextSteps.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Nächste Schritte</span>
                          <ul class="gh-steps-list body-sm">
                            @for (step of h.nextSteps; track step) {
                              <li>{{ step }}</li>
                            }
                          </ul>
                        </div>
                      }

                      @if (h.graphHighlights && h.graphHighlights.length > 0) {
                        <div class="z-stack" style="gap: var(--space-1);">
                          <span class="caption z-muted">Graph-Highlights</span>
                          <div class="gh-chip-list">
                            @for (hl of h.graphHighlights.slice(0, 8); track hl) {
                              <z-badge status="info">{{ hl }}</z-badge>
                            }
                          </div>
                        </div>
                      }

                      @if (h.markdown) {
                        <z-disclosure title="Markdown-Vorschau anzeigen" [summary]="formatNumber(h.tokenEstimate) + '\u00a0Tokens'">
                          <div class="z-stack" style="padding-top: var(--space-2);">
                            <div class="z-cluster">
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="copyText(h.markdown, 'Handoff-Markdown')"
                              >
                                <z-icon name="content_copy" size="sm" />
                                Markdown kopieren
                              </button>
                              @if (h.resumePrompt) {
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="copyText(h.resumePrompt, 'Resume-Prompt')"
                                >
                                  <z-icon name="content_copy" size="sm" />
                                  Resume-Prompt kopieren
                                </button>
                              }
                            </div>
                            <pre class="ops-code-box mono-sm gh-wrap-code">{{ h.markdown }}</pre>
                          </div>
                        </z-disclosure>
                      }

                      <div class="gh-handoff-foot">
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [loading]="deletingHandoffId() === h.id"
                          (click)="deleteHandoff(h)"
                        >
                          <z-icon name="delete_outline" size="sm" />
                          Löschen
                        </button>

                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="resumingHandoffId() === h.id"
                          (click)="resumeHandoff(h)"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Frische Session mit Handoff starten
                        </button>
                      </div>
                    </article>
                  }
                }
              </div>
            </z-panel>
          </div>
        }
      }
    </div>
  `,
})
export class GraphComponent {
  private readonly api = inject(ApiService);
  private readonly intelApi = inject(GraphIntelApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly destroyRef = inject(DestroyRef);
  readonly state = inject(WorkstationStateService);

  readonly groupOptions = GROUP_OPTIONS;
  readonly briefTokenOptions = BRIEF_TOKEN_OPTIONS;
  readonly activeTab = signal<GraphHubTab>('graph');
  readonly activeGroup = computed<GraphHubGroup>(() => groupForGraphTab(this.activeTab()));
  readonly activeSubTabs = computed<readonly GraphSubTabOption[]>(
    () => SUB_TABS_BY_GROUP[this.activeGroup()],
  );
  readonly selectedLayer = signal<string>('');
  readonly refreshingAll = signal(false);

  private readonly lastSubTabByGroup: Record<'explore' | 'analyze', GraphHubTab> = {
    explore: 'graph',
    analyze: 'analytics',
  };

  // Tab 1: Code Knowledge Graph & Engine v2 Watcher / Federated state
  readonly graph = signal<CodeGraphSummary | null>(null);
  readonly loadingGraph = signal(false);
  readonly buildingGraph = signal(false);
  readonly graphError = signal('');

  readonly watcherStatus = signal<GraphWatcherStatus | null>(null);
  readonly togglingWatcher = signal(false);
  readonly syncingWatcher = signal(false);
  readonly liveSyncState = signal<'idle' | 'pending' | 'synced'>('idle');
  readonly lastLiveEventMessage = signal('');
  readonly graphRevision = signal(0);

  // Autonomous Agent Brief (Zero-LLM)
  readonly briefOpen = signal(false);
  readonly briefMaxTokens = signal(800);
  readonly loadingBrief = signal(false);
  readonly writingBrief = signal(false);
  readonly briefError = signal('');
  readonly agentBrief = signal<AgentBriefResponse | null>(null);

  readonly federatedOpen = signal(false);
  readonly loadingFederated = signal(false);
  readonly federatedError = signal('');
  readonly federatedGraph = signal<FederatedGraphSummary | null>(null);
  readonly useUnifiedCanvas = signal(false);

  readonly analyticsSeedIds = signal<string[]>([]);
  readonly analyticsHighlightedIds = signal<string[]>([]);
  readonly highlightSource = signal<'analytics' | 'path' | null>(null);

  graphQueryInput = '';
  readonly queryingGraph = signal(false);
  readonly queryResult = signal<GraphQueryResult | null>(null);
  readonly queryError = signal('');

  pathFromInput = '';
  pathToInput = '';
  readonly tracingPath = signal(false);
  readonly pathResult = signal<GraphPathResult | null>(null);
  readonly pathError = signal('');

  readonly selectedNodeId = signal('');
  readonly loadingExplain = signal(false);
  readonly explainedNode = signal<GraphNodeExplain | null>(null);
  readonly explainError = signal('');

  // Tab: Optimales AI-Repo-Setup
  readonly audit = signal<RepoAuditResult | null>(null);
  readonly loadingAudit = signal(false);
  readonly auditError = signal('');
  readonly installGitHook = signal(true);
  readonly optimizing = signal(false);
  readonly optimizeResult = signal<RepoOptimizeResult | null>(null);

  // Tab: Context-Guard & Handoff-System
  readonly pressureModel = signal('');
  readonly pressure = signal<ContextPressure | null>(null);
  readonly loadingPressure = signal(false);
  readonly pressureError = signal('');

  handoffTitle = '';
  handoffSummary = '';
  handoffNextStepsText = '';
  readonly creatingHandoff = signal(false);
  readonly handoffs = signal<HandoffRecord[]>([]);
  readonly loadingHandoffs = signal(false);
  readonly handoffError = signal('');
  readonly deletingHandoffId = signal('');
  readonly resumingHandoffId = signal('');

  readonly resumeProvider = signal('');
  readonly resumeModel = signal('');

  private lastWorkspaceId = '';
  private loadEpoch = 0;
  private briefSeq = 0;
  private eventsSeededForWs = '';
  private seenWatcherEventIds = new Set<string>();
  private watcherDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private liveSyncedBadgeTimer: ReturnType<typeof setTimeout> | null = null;

  private readonly numberFmt = new Intl.NumberFormat('de-DE');
  private readonly decimalFmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 0,
    maximumFractionDigits: 1,
  });
  private readonly dec2Fmt = new Intl.NumberFormat('de-DE', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });

  readonly layers = computed<LayerConfig[]>(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly graphRevisionStamp = computed<string>(() => {
    return `${this.graph()?.generatedAt ?? ''}::${this.graphRevision()}`;
  });

  readonly activeScopeLabel = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) return '';
    const layerId = this.selectedLayer();
    if (!layerId) return ws.name;
    const match = (ws.layers ?? []).find((l) => l.id === layerId);
    return match ? `${ws.name} / ${match.name}` : `${ws.name} / ${layerId}`;
  });

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Code Knowledge Graph, API-Verbindungen, Multi-Projekt-Analyse, Guardrails, GQL & Handoffs';
    }
    return `Graph Studio, API-Verbindungen, Multi-Projekt-Graph & Handoffs für ${this.activeScopeLabel()}`;
  });

  readonly isWatcherActive = computed<boolean>(() => {
    const st = this.watcherStatus();
    return Boolean(st?.enabled && st?.running);
  });

  readonly displayCacheHitRate = computed<number | null>(() => {
    const bs = this.graph()?.buildStats;
    if (bs !== undefined) return bs.cacheHitRate;
    const st = this.watcherStatus();
    return st ? st.cacheHitRate : null;
  });

  readonly displayBuildDurationMs = computed<number | null>(() => {
    const bs = this.graph()?.buildStats;
    if (bs !== undefined) return bs.durationMs;
    const st = this.watcherStatus();
    return st?.lastRebuildMs ?? null;
  });

  readonly activeCanvasGraph = computed<CodeGraphSummary | null>(() => {
    if (this.useUnifiedCanvas() && this.federatedGraph()?.unified) {
      return this.federatedGraph()!.unified!;
    }
    return this.graph();
  });

  readonly selectedNode = computed<GraphNode | null>(() => {
    const explained = this.explainedNode()?.node;
    if (explained) return explained;
    const id = this.selectedNodeId();
    if (!id) return null;
    const nodes = this.activeCanvasGraph()?.nodes ?? this.graph()?.nodes ?? [];
    return nodes.find((n) => n.id === id || n.file === id) ?? null;
  });

  readonly effectiveSeedNodeIds = computed<string[]>(() => {
    const src = this.highlightSource();
    if (src === 'path') {
      const pr = this.pathResult();
      if (!pr?.found || !pr.nodes || pr.nodes.length === 0) return [];
      const first = pr.nodes[0].id;
      const last = pr.nodes[pr.nodes.length - 1].id;
      return first === last ? [first] : [first, last];
    }
    if (src === 'analytics') {
      return this.analyticsSeedIds();
    }
    return [];
  });

  readonly effectiveHighlightedNodeIds = computed<string[]>(() => {
    const src = this.highlightSource();
    if (src === 'path') {
      const pr = this.pathResult();
      if (!pr?.found || !pr.nodes) return [];
      return pr.nodes.map((n) => n.id);
    }
    if (src === 'analytics') {
      return this.analyticsHighlightedIds();
    }
    return [];
  });

  readonly hasCanvasHighlights = computed<boolean>(() => {
    return (
      this.effectiveSeedNodeIds().length > 0 ||
      this.effectiveHighlightedNodeIds().length > 0
    );
  });

  readonly highlightSourceLabel = computed<string>(() => {
    return this.highlightSource() === 'path' ? 'Pfad-Tracer' : 'Impact / Analyse';
  });

  readonly agentBriefSummaryLabel = computed<string>(() => {
    const br = this.agentBrief();
    if (br) {
      return `~${this.formatNumber(br.estimatedTokens)} Tokens · Note ${br.healthGrade} · ${br.activeWarnings?.length ?? 0} Hinweise`;
    }
    return `~${this.briefMaxTokens()} Tokens Budget · Zero-LLM Orientierung`;
  });

  readonly languageEntries = computed<{ name: string; count: number }[]>(() => {
    const langs = this.graph()?.languages;
    if (!langs) return [];
    return Object.entries(langs)
      .map(([name, count]) => ({ name, count }))
      .sort((a, b) => b.count - a.count)
      .slice(0, 6);
  });

  readonly passedChecksCount = computed<number>(() => {
    const checks = this.audit()?.checks ?? [];
    return checks.filter((c) => c.passed).length;
  });

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly allKnownModels = computed<ModelOption[]>(() => {
    const seen = new Set<string>();
    const result: ModelOption[] = [];
    for (const p of this.state.providers()) {
      for (const m of p.models ?? []) {
        if (!seen.has(m.id)) {
          seen.add(m.id);
          result.push(m);
        }
      }
    }
    return result;
  });

  readonly resumeModelOptions = computed<ModelOption[]>(() => {
    const selectedProv =
      this.resumeProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const match = this.state.providers().find((p) => p.id === selectedProv);
    return match?.models ?? this.allKnownModels();
  });

  constructor() {
    this.destroyRef.onDestroy(() => {
      this.clearLiveTimers();
    });

    // Deep-link support for /graph?tab=api, /graph?tab=multi-project, /graph?tab=v3, etc. (survives F5)
    const initialTab = this.parseTabParam(this.route.snapshot.queryParamMap.get('tab'));
    if (initialTab) {
      this.activeTab.set(initialTab);
      this.recordLastSubTab(initialTab);
    }
    this.route.queryParamMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      const parsed = this.parseTabParam(params.get('tab'));
      if (parsed && parsed !== this.activeTab()) {
        this.activeTab.set(parsed);
        this.recordLastSubTab(parsed);
      }
    });

    // Reload graph data cleanly on workspace change
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.clearLiveTimers();
        this.eventsSeededForWs = '';
        this.seenWatcherEventIds.clear();
        this.liveSyncState.set('idle');
        this.lastLiveEventMessage.set('');
        this.selectedLayer.set('');
        this.resetGraphSubViews();
        this.agentBrief.set(null);
        this.briefError.set('');
        this.federatedOpen.set(false);
        this.federatedGraph.set(null);
        this.federatedError.set('');
        this.useUnifiedCanvas.set(false);
        this.optimizeResult.set(null);
        this.pressureModel.set('');
        this.resumeProvider.set('');
        this.resumeModel.set('');
        this.resetHandoffForm();
        this.graph.set(null);
        this.audit.set(null);
        this.pressure.set(null);
        this.handoffs.set([]);

        if (!ws) return;
        void this.refreshActiveWorkspace();
      });
    });

    // React smoothly with debounced refresh when live graph watcher/rebuild events stream in
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const events = this.state.activeEvents();
      const wsId = ws?.id ?? '';

      untracked(() => {
        if (!wsId) return;
        if (this.eventsSeededForWs !== wsId) {
          this.eventsSeededForWs = wsId;
          this.seenWatcherEventIds.clear();
          for (const ev of events) {
            if (ev.id) this.seenWatcherEventIds.add(ev.id);
          }
          return;
        }

        let newestGraphEvent: BusEvent | null = null;
        for (const ev of events) {
          if (!ev.id || this.seenWatcherEventIds.has(ev.id)) continue;
          this.seenWatcherEventIds.add(ev.id);
          if (this.isGraphWatcherEvent(ev)) {
            newestGraphEvent = ev;
          }
        }

        if (newestGraphEvent) {
          this.scheduleLiveGraphRefresh(newestGraphEvent.message || 'Code-Graph aktualisiert');
        }
      });
    });
  }

  onGroupSegmentChange(value: string): void {
    switch (value) {
      case 'explore':
        this.setActiveTab(this.lastSubTabByGroup.explore);
        break;
      case 'analyze':
        this.setActiveTab(this.lastSubTabByGroup.analyze);
        break;
      case 'optimizer':
        this.setActiveTab('optimizer');
        break;
      case 'handoff':
        this.setActiveTab('handoff');
        break;
      default: {
        const parsed = this.parseTabParam(value);
        if (parsed) {
          this.setActiveTab(parsed);
        }
      }
    }
  }

  onSubTabKeydown(event: KeyboardEvent, index: number): void {
    const subs = this.activeSubTabs();
    if (subs.length === 0) return;
    let nextIndex = index;
    switch (event.key) {
      case 'ArrowRight':
        nextIndex = (index + 1) % subs.length;
        break;
      case 'ArrowLeft':
        nextIndex = (index - 1 + subs.length) % subs.length;
        break;
      case 'Home':
        nextIndex = 0;
        break;
      case 'End':
        nextIndex = subs.length - 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    const nextSub = subs[nextIndex];
    if (!nextSub) return;
    this.setActiveTab(nextSub.value);
    const currentBtn = event.currentTarget as HTMLElement | null;
    const list = currentBtn?.parentElement;
    const buttons = list?.querySelectorAll<HTMLButtonElement>('[role="tab"]');
    buttons?.[nextIndex]?.focus();
  }

  setActiveTab(tab: GraphHubTab): void {
    this.activeTab.set(tab);
    this.recordLastSubTab(tab);
    const currentParam = this.route.snapshot.queryParamMap.get('tab');
    if (currentParam !== tab) {
      void this.router.navigate([], {
        relativeTo: this.route,
        queryParams: { tab },
        queryParamsHandling: 'merge',
        replaceUrl: true,
      });
    }
  }

  private recordLastSubTab(tab: GraphHubTab): void {
    const grp = groupForGraphTab(tab);
    if (grp === 'explore' || grp === 'analyze') {
      this.lastSubTabByGroup[grp] = tab;
    }
  }

  onLayerChange(layerId: string): void {
    this.selectedLayer.set(layerId);
    this.useUnifiedCanvas.set(false);
    this.resetGraphSubViews();
    this.agentBrief.set(null);
    this.briefError.set('');
    this.optimizeResult.set(null);
    void Promise.all([this.loadGraph(), this.loadAudit()]);
    if (this.briefOpen()) {
      void this.loadAgentBrief(false, false);
    }
  }

  onBriefOpenChange(isOpen: boolean): void {
    this.briefOpen.set(isOpen);
    if (isOpen && !this.agentBrief() && !this.loadingBrief()) {
      void this.loadAgentBrief(false, false);
    }
  }

  onBriefMaxTokensChange(value: number | string): void {
    const n = Number(value);
    if (Number.isFinite(n) && n >= 250) {
      this.briefMaxTokens.set(n);
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
    }
  }

  async loadAgentBrief(write = false, announce = true): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const seq = ++this.briefSeq;
    if (write) {
      this.writingBrief.set(true);
    } else {
      this.loadingBrief.set(true);
    }
    this.briefError.set('');
    try {
      const rep = await this.intelApi.getAgentBrief(ws.id, {
        layer: this.selectedLayer() || undefined,
        maxTokens: this.briefMaxTokens(),
        write,
      });
      if (seq !== this.briefSeq) return;
      this.agentBrief.set(rep);
      this.briefOpen.set(true);
      if (write) {
        this.toast.success(
          rep.writtenPath
            ? `Agent-Brief gespeichert: ${rep.writtenPath}`
            : 'Agent-Brief in .zenit-graph/agent-brief.md geschrieben',
        );
      } else if (announce) {
        this.toast.success(
          `Agent-Brief aktualisiert (~${this.formatNumber(rep.estimatedTokens)} Tokens · Note ${rep.healthGrade})`,
        );
      }
    } catch (err: unknown) {
      if (seq !== this.briefSeq) return;
      const msg = this.extractError(err, 'Agent-Brief konnte nicht geladen werden.');
      this.briefError.set(msg);
      if (announce || write) {
        this.toast.error(msg);
      }
    } finally {
      if (seq === this.briefSeq) {
        this.loadingBrief.set(false);
        this.writingBrief.set(false);
      }
    }
  }

  onPressureModelChange(model: string): void {
    this.pressureModel.set(model);
    void this.loadPressure();
  }

  onResumeProviderChange(providerId: string): void {
    this.resumeProvider.set(providerId);
    this.resumeModel.set('');
  }

  async refreshActiveWorkspace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.refreshingAll.set(true);
    try {
      await Promise.all([
        this.loadGraph(),
        this.loadWatcherStatus(),
        this.loadAudit(),
        this.loadPressure(),
        this.loadHandoffs(),
      ]);
      this.graphRevision.update((v) => v + 1);
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
      if (this.federatedOpen() && this.layers().length > 1) {
        void this.loadFederatedGraph();
      }
    } finally {
      this.refreshingAll.set(false);
    }
  }

  // --- Live Background Graph Watcher & Federated Multi-Repo ---

  async loadWatcherStatus(): Promise<void> {
    try {
      const status = await this.api.getGraphWatcherStatus();
      this.watcherStatus.set(status);
    } catch {
      // Watcher status is optional during startup; keep current state silently.
    }
  }

  async toggleWatcher(): Promise<void> {
    const nextEnabled = !(this.watcherStatus()?.enabled ?? true);
    this.togglingWatcher.set(true);
    try {
      const status = await this.api.toggleGraphWatcher(nextEnabled);
      this.watcherStatus.set(status);
      this.toast.success(
        status.enabled
          ? 'Live-Background-Watcher aktiviert'
          : 'Live-Background-Watcher pausiert',
      );
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, 'Live-Watcher konnte nicht umgeschaltet werden.'),
      );
    } finally {
      this.togglingWatcher.set(false);
    }
  }

  async triggerWatcherSync(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.syncingWatcher.set(true);
    try {
      const res = await this.api.triggerGraphWatcherSync(ws.id);
      if (res.status) {
        this.watcherStatus.set(res.status);
      }
      if (!this.isCurrent(ws.id)) return;
      if (!this.selectedLayer() && res.graph) {
        this.graph.set(res.graph);
      } else {
        await this.loadGraph();
      }
      const stats = res.graph?.buildStats;
      const detail = stats
        ? ` (${this.formatNumber(stats.durationMs)} ms · Cache-Hit ${stats.cacheHitRate} %)`
        : '';
      this.toast.success(`Graph erfolgreich synchronisiert${detail}`);
      if (this.federatedOpen() && this.layers().length > 1) {
        void this.loadFederatedGraph();
      }
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, 'Live-Graph-Synchronisation fehlgeschlagen.'),
      );
    } finally {
      this.syncingWatcher.set(false);
    }
  }

  toggleFederatedView(): void {
    const next = !this.federatedOpen();
    this.federatedOpen.set(next);
    if (!next) {
      this.useUnifiedCanvas.set(false);
      return;
    }
    if (!this.federatedGraph()) {
      void this.loadFederatedGraph();
    }
  }

  closeFederatedView(): void {
    this.federatedOpen.set(false);
    this.useUnifiedCanvas.set(false);
  }

  toggleUnifiedCanvas(): void {
    if (!this.federatedGraph()?.unified) return;
    this.useUnifiedCanvas.update((v) => !v);
  }

  focusFederatedLayer(layerId: string): void {
    this.useUnifiedCanvas.set(false);
    if (this.selectedLayer() !== layerId) {
      this.onLayerChange(layerId);
    }
  }

  async loadFederatedGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingFederated.set(true);
    this.federatedError.set('');
    try {
      const res = await this.api.getGraphFederated(ws.id);
      if (!this.isCurrent(ws.id)) return;
      this.federatedGraph.set(res);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id)) return;
      this.federatedError.set(
        this.extractError(err, 'Federated Multi-Repo Graph konnte nicht geladen werden.'),
      );
    } finally {
      this.loadingFederated.set(false);
    }
  }

  // --- Canvas & Analytics Event Handlers ---

  onSelectNode(node: GraphNode): void {
    if (!node?.id) return;
    void this.explainNode(node.id);
  }

  onAnalyticsHighlight(evt: { seeds: string[]; affected: string[] }): void {
    const seeds = evt.seeds ?? [];
    const affected = evt.affected ?? [];
    this.analyticsSeedIds.set(seeds);
    this.analyticsHighlightedIds.set(affected);
    if (seeds.length > 0 || affected.length > 0) {
      this.highlightSource.set('analytics');
    } else if (this.highlightSource() === 'analytics') {
      this.highlightSource.set(null);
    }
  }

  onAnalyticsInspectNode(nodeId: string): void {
    if (!nodeId) return;
    this.setActiveTab('graph');
    void this.explainNode(nodeId);
  }

  clearCanvasHighlights(): void {
    this.analyticsSeedIds.set([]);
    this.analyticsHighlightedIds.set([]);
    this.highlightSource.set(null);
  }

  // --- Tab 1: Graph Loading, Building, Query, Path, Explain ---

  async loadGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const epoch = ++this.loadEpoch;
    const layer = this.selectedLayer();

    this.loadingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.getCodeGraph(ws.id, layer);
      if (epoch !== this.loadEpoch) return;
      this.graph.set(res && res.nodeCount > 0 ? res : res ?? null);
    } catch (err: unknown) {
      if (epoch !== this.loadEpoch) return;
      if (this.isNotFoundError(err)) {
        this.graph.set(null);
      } else {
        this.graph.set(null);
        this.graphError.set(this.extractError(err, 'Graph konnte nicht geladen werden.'));
      }
    } finally {
      if (epoch === this.loadEpoch) {
        this.loadingGraph.set(false);
      }
    }
  }

  async buildGraph(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const layer = this.selectedLayer();

    this.buildingGraph.set(true);
    this.graphError.set('');
    try {
      const res = await this.api.buildCodeGraph(ws.id, layer);
      if (!this.isCurrent(ws.id) || layer !== this.selectedLayer()) return;
      this.graph.set(res);
      this.graphRevision.update((v) => v + 1);
      this.resetGraphSubViews();
      this.toast.success(
        `Knowledge Graph gebaut (${this.formatNumber(res.nodeCount)} Knoten, ${this.formatNumber(res.edgeCount)} Kanten)`,
      );
      void this.loadAudit();
      void this.loadWatcherStatus();
      if (this.briefOpen()) {
        void this.loadAgentBrief(false, false);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Knowledge Graph konnte nicht gebaut werden.');
      this.graphError.set(msg);
      this.toast.error(msg);
    } finally {
      this.buildingGraph.set(false);
    }
  }

  async runGraphQuery(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const q = this.graphQueryInput.trim();
    if (!ws) return;
    if (!q) {
      this.toast.warning('Bitte einen Suchbegriff für die Graph-Abfrage eingeben.');
      return;
    }

    this.queryingGraph.set(true);
    this.queryError.set('');
    try {
      const res = await this.api.queryCodeGraph(ws.id, q, this.selectedLayer());
      if (!this.isCurrent(ws.id)) return;
      this.queryResult.set(res);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id)) return;
      this.queryError.set(this.extractError(err, 'Graph-Abfrage fehlgeschlagen.'));
    } finally {
      this.queryingGraph.set(false);
    }
  }

  async runPathTrace(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const from = this.pathFromInput.trim();
    const to = this.pathToInput.trim();
    if (!ws) return;
    if (!from || !to) {
      this.toast.warning('Bitte sowohl Start-Knoten als auch Ziel-Knoten angeben.');
      return;
    }

    this.tracingPath.set(true);
    this.pathError.set('');
    try {
      const res = await this.api.traceCodeGraphPath(ws.id, from, to, this.selectedLayer());
      if (!this.isCurrent(ws.id)) return;
      this.pathResult.set(res);
      if (res.found && res.nodes && res.nodes.length > 0) {
        this.highlightSource.set('path');
      } else if (this.highlightSource() === 'path') {
        this.highlightSource.set(null);
      }
    } catch (err: unknown) {
      this.pathError.set(this.extractError(err, 'Pfad-Verfolgung fehlgeschlagen.'));
    } finally {
      this.tracingPath.set(false);
    }
  }

  swapPathEndpoints(): void {
    const prevFrom = this.pathFromInput;
    this.pathFromInput = this.pathToInput;
    this.pathToInput = prevFrom;
  }

  setPathFromNode(nodeId: string): void {
    this.pathFromInput = nodeId;
    this.toast.info(`Pfad-Start auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  setPathToNode(nodeId: string): void {
    this.pathToInput = nodeId;
    this.toast.info(`Pfad-Ziel auf „${this.shortNodeId(nodeId)}“ gesetzt`);
  }

  async explainNode(nodeId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !nodeId) return;

    this.selectedNodeId.set(nodeId);
    this.loadingExplain.set(true);
    this.explainError.set('');
    try {
      const res = await this.api.explainCodeGraphNode(ws.id, nodeId, this.selectedLayer());
      if (!this.isCurrent(ws.id) || this.selectedNodeId() !== nodeId) return;
      this.explainedNode.set(res);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id) || this.selectedNodeId() !== nodeId) return;
      this.explainedNode.set(null);
      this.explainError.set(this.extractError(err, 'Knoten-Details konnten nicht geladen werden.'));
    } finally {
      this.loadingExplain.set(false);
    }
  }

  closeInspector(): void {
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
  }

  // --- Tab 2: Repo Audit & 1-Click Optimizer ---

  async loadAudit(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingAudit.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.auditRepoReadiness(ws.id, this.selectedLayer());
      if (!this.isCurrent(ws.id)) return;
      this.audit.set(res);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id)) return;
      this.auditError.set(this.extractError(err, 'AI-Readiness Audit konnte nicht geladen werden.'));
    } finally {
      this.loadingAudit.set(false);
    }
  }

  async runOptimizeRepo(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.optimizing.set(true);
    this.auditError.set('');
    try {
      const res = await this.api.optimizeRepo(ws.id, {
        layer: this.selectedLayer() || undefined,
        installGitHook: this.installGitHook(),
        rebuildGraph: true,
      });
      if (!this.isCurrent(ws.id)) return;
      this.optimizeResult.set(res);
      if (res.audit) {
        this.audit.set(res.audit);
      }
      if (res.graph) {
        this.graph.set(res.graph);
      }
      this.toast.success(
        `Repository optimiert · AI-Readiness: ${res.audit.score} % (Note ${res.audit.grade})`,
      );
      this.setActiveTab('optimizer');
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Repository-Optimierung fehlgeschlagen.');
      this.auditError.set(msg);
      this.toast.error(msg);
    } finally {
      this.optimizing.set(false);
    }
  }

  // --- Tab 3: Context-Guard & Handoff-System ---

  async loadPressure(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingPressure.set(true);
    this.pressureError.set('');
    try {
      const res = await this.api.getContextPressure(ws.id, this.pressureModel());
      if (!this.isCurrent(ws.id)) return;
      this.pressure.set(res);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id)) return;
      this.pressureError.set(this.extractError(err, 'Kontext-Auslastung konnte nicht geladen werden.'));
    } finally {
      this.loadingPressure.set(false);
    }
  }

  async loadHandoffs(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingHandoffs.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.listHandoffs(ws.id);
      if (!this.isCurrent(ws.id)) return;
      this.handoffs.set(res.handoffs ?? []);
    } catch (err: unknown) {
      if (!this.isCurrent(ws.id)) return;
      this.handoffError.set(this.extractError(err, 'Handoffs konnten nicht geladen werden.'));
    } finally {
      this.loadingHandoffs.set(false);
    }
  }

  jumpOrCreateHandoff(): void {
    if (this.activeTab() !== 'handoff') {
      this.setActiveTab('handoff');
      return;
    }
    void this.createHandoff();
  }

  async createHandoff(
    explicitTrigger?: 'manual' | 'context_threshold' | 'pipeline_checkpoint',
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const nextSteps = this.handoffNextStepsText
      .split('\n')
      .map((line) => line.replace(/^[-*\d.)\s]+/, '').trim())
      .filter((line) => line.length > 0);

    const trigger =
      explicitTrigger ?? (this.pressure()?.recommendHandoff ? 'context_threshold' : 'manual');

    this.creatingHandoff.set(true);
    this.handoffError.set('');
    try {
      const res = await this.api.createHandoff(ws.id, {
        layerId: this.selectedLayer() || undefined,
        title: this.handoffTitle.trim() || undefined,
        summary: this.handoffSummary.trim() || undefined,
        nextSteps: nextSteps.length > 0 ? nextSteps : undefined,
        trigger,
      });
      if (!this.isCurrent(ws.id)) return;
      this.handoffs.update((list) => [res.handoff, ...list.filter((item) => item.id !== res.handoff.id)]);
      this.resetHandoffForm();
      this.toast.success(
        `Handoff gespeichert (~${this.formatNumber(res.handoff.savedTokensEstimate)} Tokens eingespart)`,
      );
      void this.loadPressure();
      void this.loadAudit();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Handoff konnte nicht erstellt werden.');
      this.handoffError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  async deleteHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Handoff „${handoff.title || handoff.id}“ löschen?`,
        body: 'Das gespeicherte Handoff wird dauerhaft entfernt und kann nicht mehr für eine frische Session genutzt werden.',
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || !this.isCurrent(ws.id)) return;

    this.deletingHandoffId.set(handoff.id);
    try {
      await this.api.deleteHandoff(ws.id, handoff.id);
      this.handoffs.update((list) => list.filter((item) => item.id !== handoff.id));
      this.toast.success('Handoff gelöscht');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Handoff konnte nicht gelöscht werden.'));
    } finally {
      this.deletingHandoffId.set('');
    }
  }

  async resumeHandoff(handoff: HandoffRecord): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.resumingHandoffId()) return;

    this.resumingHandoffId.set(handoff.id);
    try {
      const res = await this.api.resumeFromHandoff(ws.id, handoff.id, {
        provider: this.resumeProvider() || undefined,
        model: this.resumeModel() || undefined,
        layerId: handoff.layerId || this.selectedLayer() || undefined,
      });
      this.toast.success(
        `Frische Session mit Handoff „${res.handoff.title || handoff.title}“ gestartet`,
      );
      void this.state.refreshWorkspaces();
      void this.loadPressure();
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Session konnte nicht aus dem Handoff gestartet werden.'));
    } finally {
      this.resumingHandoffId.set('');
    }
  }

  resetHandoffForm(): void {
    this.handoffTitle = '';
    this.handoffSummary = '';
    this.handoffNextStepsText = '';
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Formatting & Status Helpers ---

  healthBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  cacheHitBadgeStatus(rate: number): ZBadgeStatus {
    if (rate >= 70) return 'success';
    if (rate >= 30) return 'info';
    return 'neutral';
  }

  crossLinkKey(
    link: FederatedGraphSummary['crossLayerLinks'][number],
    idx: number,
  ): string {
    return `${link.fromLayer}:${link.fromNode}->${link.toLayer}:${link.toNode}:${link.relation}:${idx}`;
  }

  readinessBadgeStatus(score: number): ZBadgeStatus {
    if (score >= 80) return 'success';
    if (score >= 60) return 'info';
    if (score >= 40) return 'warning';
    return 'danger';
  }

  pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
    if (level === 'healthy') return 'success';
    if (level === 'warning') return 'warning';
    return 'danger';
  }

  pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
    return level === 'critical' ? 'danger' : 'warning';
  }

  pressureLevelLabel(level: ContextPressure['level']): string {
    if (level === 'healthy') return 'Gesund';
    if (level === 'warning') return 'Erhöht';
    return 'Kritisch';
  }

  confidenceBadgeStatus(conf: GraphEdge['confidence']): ZBadgeStatus {
    return conf === 'EXTRACTED' ? 'success' : 'warning';
  }

  checkCategoryLabel(cat: RepoReadinessCheck['category']): string {
    switch (cat) {
      case 'graph':
        return 'Knowledge Graph';
      case 'handoff':
        return 'Handoff-System';
      case 'ignore':
        return '.agentignore';
      case 'contracts':
        return 'Contracts & Map';
      case 'hooks':
        return 'Git Hook';
      default:
        return cat;
    }
  }

  triggerBadgeStatus(trigger: HandoffRecord['trigger']): ZBadgeStatus {
    if (trigger === 'context_threshold') return 'warning';
    if (trigger === 'pipeline_checkpoint') return 'info';
    return 'neutral';
  }

  triggerLabel(trigger: HandoffRecord['trigger']): string {
    if (trigger === 'context_threshold') return 'Kontext-Limit';
    if (trigger === 'pipeline_checkpoint') return 'Pipeline-Checkpoint';
    return 'Manuell';
  }

  edgeKey(edge: GraphEdge, idx: number): string {
    return `${edge.from}-${edge.to}-${edge.relation}-${idx}`;
  }

  shortNodeId(id: string): string {
    const parts = id.split('/');
    return parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : id;
  }

  formatNumber(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.numberFmt.format(Math.round(value));
  }

  formatPercent(value: number | undefined | null): string {
    if (value === undefined || value === null || Number.isNaN(value)) return '0';
    return this.decimalFmt.format(value);
  }

  formatDecimal2(value: number | undefined | null): string {
    if (value === undefined || value === null || !Number.isFinite(value)) return '0,00';
    return this.dec2Fmt.format(value);
  }

  formatHours(hours: number): string {
    if (hours < 1) {
      const mins = Math.max(1, Math.round(hours * 60));
      return `${mins}\u00a0Min.`;
    }
    return `${this.decimalFmt.format(hours)}\u00a0Std.`;
  }

  formatTimestamp(iso?: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  clampPercent(value: number): number {
    return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  }

  private parseTabParam(raw: string | null): GraphHubTab | null {
    const val = (raw ?? '').trim().toLowerCase();
    switch (val) {
      case 'graph':
        return 'graph';
      case 'api':
      case 'api-connections':
        return 'api';
      case 'multi-project':
      case 'multiproject':
      case 'multi':
        return 'multi-project';
      case 'analytics':
      case 'v2':
      case 'impact':
        return 'analytics';
      case 'guardrails':
      case 'v3':
      case 'studio':
        return 'guardrails';
      case 'intel':
      case 'v4':
      case 'gql':
        return 'intel';
      case 'lab':
      case 'v5':
      case 'diff':
      case 'clones':
      case 'bench':
        return 'lab';
      case 'optimizer':
      case 'setup':
      case 'readiness':
        return 'optimizer';
      case 'handoff':
      case 'context':
        return 'handoff';
      default:
        return null;
    }
  }

  private isGraphWatcherEvent(ev: BusEvent): boolean {
    if (!ev) return false;
    const agent = (ev.agentName ?? '').toLowerCase();
    if (agent === 'graph-watcher' || agent === 'codegraph') {
      return true;
    }
    if (ev.data && (ev.data['rebuildMs'] !== undefined || ev.data['graphRebuilt'] === true)) {
      return true;
    }
    const msg = (ev.message ?? '').toLowerCase();
    return msg.includes('code-graph aktualisiert') || msg.includes('knowledge graph');
  }

  private scheduleLiveGraphRefresh(message: string): void {
    this.lastLiveEventMessage.set(message);
    this.liveSyncState.set('pending');

    if (this.watcherDebounceTimer) {
      clearTimeout(this.watcherDebounceTimer);
    }
    if (this.liveSyncedBadgeTimer) {
      clearTimeout(this.liveSyncedBadgeTimer);
      this.liveSyncedBadgeTimer = null;
    }

    this.watcherDebounceTimer = setTimeout(() => {
      this.watcherDebounceTimer = null;
      void Promise.all([this.loadGraph(), this.loadWatcherStatus()]).then(() => {
        this.graphRevision.update((v) => v + 1);
        if (this.briefOpen()) {
          void this.loadAgentBrief(false, false);
        }
        this.liveSyncState.set('synced');
        this.liveSyncedBadgeTimer = setTimeout(() => {
          this.liveSyncedBadgeTimer = null;
          if (this.liveSyncState() === 'synced') {
            this.liveSyncState.set('idle');
          }
        }, 6000);
      });
    }, 850);
  }

  private clearLiveTimers(): void {
    if (this.watcherDebounceTimer) {
      clearTimeout(this.watcherDebounceTimer);
      this.watcherDebounceTimer = null;
    }
    if (this.liveSyncedBadgeTimer) {
      clearTimeout(this.liveSyncedBadgeTimer);
      this.liveSyncedBadgeTimer = null;
    }
  }

  private resetGraphSubViews(): void {
    this.queryResult.set(null);
    this.queryError.set('');
    this.pathResult.set(null);
    this.pathError.set('');
    this.selectedNodeId.set('');
    this.explainedNode.set(null);
    this.explainError.set('');
    this.clearCanvasHighlights();
  }

  private isCurrent(wsId: string): boolean {
    return this.state.selectedWorkspace()?.id === wsId;
  }

  private isNotFoundError(err: unknown): boolean {
    if (typeof err === 'object' && err !== null && 'status' in err) {
      return (err as { status?: number }).status === 404;
    }
    return false;
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const e = err as { error?: { error?: string; message?: string } | string; message?: string };
      if (typeof e.error === 'string' && e.error.trim()) return e.error.trim();
      if (typeof e.error === 'object' && e.error !== null) {
        if (typeof e.error.error === 'string' && e.error.error.trim()) return e.error.error.trim();
        if (typeof e.error.message === 'string' && e.error.message.trim()) return e.error.message.trim();
      }
      if (typeof e.message === 'string' && e.message.trim()) return e.message.trim();
    }
    return fallback;
  }
}
