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
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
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
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  SUBAGENT_CATEGORY_META,
  SubagentAgentFile,
  SubagentCategoryMeta,
  SubagentMergeResult,
  SubagentMergeStrategy,
  SubagentRunRecord,
  SubagentSpecConfig,
  SubagentTemplate,
  SubagentWorktreeDiff,
  SubagentsApiService,
  resolveSubagentCategoryMeta,
} from '../../core/subagents-api.service';
import { BusEvent, RuleFile } from '../../core/models';
import { extractError } from '../../core/utils/error.util';

type StudioTab = 'catalog' | 'editor' | 'swarm';
type RunFilter = 'all' | 'active' | 'completed' | 'failed' | 'worktree';

interface DiffLineItem {
  index: number;
  text: string;
  kind: 'add' | 'del' | 'hunk' | 'meta' | 'ctx';
}

interface SwarmCandidate {
  id: string;
  title: string;
  description: string;
  category: string;
  icon: string;
  access: string;
  model: string;
  effort: string;
  defaultPrompt: string;
  worktree: boolean;
  installed: boolean;
}

const ANALYSIS_SPECIALIST_IDS: readonly string[] = [
  'security-auditor',
  'code-quality',
  'performance-analyst',
  'ui-ux-reviewer',
  'api-architect',
];

const QUALITY_TEST_IDS: readonly string[] = [
  'code-quality',
  'test-engineer',
  'refactoring-specialist',
];

const MAX_PARALLEL_SWARM = 32;

const ICON_PRESETS: readonly string[] = [
  'shield',
  'verified',
  'speed',
  'palette',
  'api',
  'bug_report',
  'cloud_done',
  'build',
  'code',
  'web',
  'travel_explore',
  'architecture',
  'psychology',
  'smart_toy',
];

const MCP_TOOL_PRESETS: ReadonlyArray<{ label: string; tools: readonly string[] }> = [
  {
    label: 'Sicherheit',
    tools: [
      'zenit_graph_query',
      'zenit_graph_callchain',
      'zenit_graph_diff_impact',
      'zenit_graph_alerts',
      'zenit_api_routes',
      'zenit_env_check',
      'zenit_git_changes',
      'zenit_memory_search',
    ],
  },
  {
    label: 'Qualität & Graph',
    tools: [
      'zenit_graph_analytics',
      'zenit_graph_hotspots',
      'zenit_graph_similar',
      'zenit_graph_arch_check',
      'zenit_graph_diff_impact',
      'zenit_graph_alerts',
      'zenit_git_changes',
    ],
  },
  {
    label: 'Performance',
    tools: [
      'zenit_graph_hotspots',
      'zenit_graph_callchain',
      'zenit_graph_analytics',
      'zenit_graph_benchmark',
      'zenit_service_logs',
      'zenit_memory_search',
    ],
  },
  {
    label: 'UI & Browser',
    tools: [
      'zenit_browser_navigate',
      'zenit_browser_audit',
      'zenit_browser_dom',
      'zenit_browser_screenshot',
      'zenit_browser_console',
      'zenit_browser_test',
    ],
  },
  {
    label: 'API & Contracts',
    tools: [
      'zenit_graph_contracts',
      'zenit_api_routes',
      'zenit_api_request',
      'zenit_graph_callchain',
      'zenit_graph_brief',
    ],
  },
  {
    label: 'DevOps & Env',
    tools: [
      'zenit_env_analyze',
      'zenit_env_status',
      'zenit_env_check',
      'zenit_service_list',
      'zenit_service_logs',
      'zenit_forge_pipelines',
    ],
  },
];

const MODEL_QUICK_PRESETS: ReadonlyArray<{
  label: string;
  provider: string;
  model: string;
  effort: string;
  highlight?: boolean;
}> = [
  {
    label: 'gemini-4-hydrogen · high',
    provider: 'antigravity',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    highlight: true,
  },
  {
    label: 'gemini-4-neon · high',
    provider: 'antigravity',
    model: 'gemini-4-neon',
    effort: 'high',
  },
  {
    label: 'gemini-4-neon-xhigh',
    provider: 'antigravity',
    model: 'gemini-4-neon-xhigh',
    effort: '',
  },
  {
    label: 'claude-sonnet-4-6',
    provider: 'claude-code',
    model: 'claude-sonnet-4-6',
    effort: 'high',
  },
];

function normalizeSlug(raw: string): string {
  return raw
    .trim()
    .replace(/\.md$/i, '')
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '');
}

function emptySpec(): SubagentSpecConfig {
  return {
    id: '',
    name: '',
    title: '',
    description: '',
    category: 'quality',
    icon: 'smart_toy',
    tags: [],
    tier: 'reviewer',
    access: 'read-only',
    worktree: false,
    provider: '',
    model: 'gemini-4-hydrogen',
    effort: 'high',
    rules: ['00-single-point-of-contact.md'],
    allowedMcpTools: ['zenit_graph_query', 'zenit_memory_search'],
    maxTokens: 100000,
    timeoutSec: 420,
    escalateOnRetry: true,
    defaultPrompt: '',
    builtin: false,
    hasFrontmatter: true,
    body: '# Neuer Spezialist\n\nDu berichtest strukturiert und ausschließlich an den Master-Orchestrator.\n',
  };
}

@Component({
  selector: 'app-subagents',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZToggle,
    ZAlert,
    ZEmptyState,
    ZEmptyAction,
    ZMetrics,
    ZMetric,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .sa-page {
      display: grid;
      gap: var(--space-5);
      min-width: 0;
    }

    .sa-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .sa-filter-pills {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .sa-pill {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-3);
      border-radius: var(--radius-full);
      border: 1px solid var(--border);
      background: var(--surface);
      color: var(--text-muted);
      cursor: pointer;
      font-family: var(--font-body);
      font-size: 13px;
      line-height: 20px;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .sa-pill:hover {
      background: var(--surface-hover);
      color: var(--text);
    }

    .sa-pill--active {
      background: var(--surface-raised);
      border-color: var(--accent);
      color: var(--text);
      font-weight: 600;
    }

    .sa-catalog-grid {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 720px) {
      .sa-catalog-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    @media (min-width: 1200px) {
      .sa-catalog-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .sa-card {
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
      transition: border-color 120ms ease, background-color 120ms ease;
    }

    .sa-card:hover {
      border-color: var(--border-control);
      background: var(--surface-raised);
    }

    .sa-card--installed {
      border-left: 3px solid var(--success);
    }

    .sa-card__head {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .sa-card__title-wrap {
      display: flex;
      align-items: flex-start;
      gap: var(--space-2);
      min-width: 0;
    }

    .sa-card__desc {
      margin: 0;
      color: var(--text-muted);
    }

    .sa-card__footer {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-3);
      border-top: 1px solid var(--border);
    }

    .sa-tag {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 2px var(--space-2);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      color: var(--text-muted);
      font-family: var(--font-mono);
      font-size: 11px;
      line-height: 16px;
    }

    .sa-chip-remove {
      background: transparent;
      border: 0;
      color: var(--text-muted);
      cursor: pointer;
      padding: 0;
      line-height: 1;
      font-size: 13px;
    }

    .sa-chip-remove:hover {
      color: var(--danger);
    }

    .sa-editor-split {
      display: grid;
      gap: var(--space-5);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
    }

    @media (min-width: 980px) {
      .sa-editor-split {
        grid-template-columns: minmax(250px, 300px) minmax(0, 1fr);
      }
    }

    .sa-agent-list {
      display: grid;
      gap: var(--space-1);
      max-height: calc(var(--space-9) * 6.5);
      overflow-y: auto;
    }

    .sa-agent-item {
      display: grid;
      gap: var(--space-1);
      width: 100%;
      padding: var(--space-2) var(--space-3);
      border: 1px solid transparent;
      border-left: 3px solid transparent;
      border-radius: var(--radius-sm);
      background: transparent;
      color: var(--text-muted);
      text-align: left;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .sa-agent-item:hover {
      background: var(--surface-hover);
      color: var(--text);
    }

    .sa-agent-item--active {
      background: var(--surface-raised);
      border-color: var(--border);
      border-left-color: var(--accent);
      color: var(--text);
    }

    .sa-section {
      display: grid;
      gap: var(--space-3);
      padding-top: var(--space-3);
      border-top: 1px solid var(--border);
    }

    .sa-section:first-child {
      padding-top: 0;
      border-top: 0;
    }

    .sa-preset-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .sa-swarm-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 680px) {
      .sa-swarm-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    @media (min-width: 1160px) {
      .sa-swarm-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .sa-swarm-card {
      display: flex;
      align-items: flex-start;
      gap: var(--space-2);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface);
      cursor: pointer;
      min-width: 0;
      transition: border-color 120ms ease, background-color 120ms ease;
    }

    .sa-swarm-card:hover {
      background: var(--surface-hover);
    }

    .sa-swarm-card--selected {
      background: var(--surface-raised);
      border-color: var(--accent);
    }

    .sa-swarm-card__body {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
      flex: 1 1 auto;
    }

    .sa-run-list {
      display: grid;
      gap: var(--space-3);
    }

    .sa-run-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .sa-run-card--running {
      border-left-color: var(--info);
      background: var(--surface-raised);
    }

    .sa-run-card--completed {
      border-left-color: var(--success);
    }

    .sa-run-card--failed {
      border-left-color: var(--danger);
    }

    .sa-run-card--canceled {
      border-left-color: var(--warning);
    }

    .sa-run-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .sa-run-output {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      max-height: calc(var(--space-9) * 3.5);
      overflow: auto;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .sa-diff-panel {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .sa-diff-viewer {
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 5.2);
    }

    .sa-diff-line {
      display: grid;
      grid-template-columns: 3.2rem minmax(0, 1fr);
      gap: var(--space-2);
      padding: 0 var(--space-3);
      line-height: 1.5;
      white-space: pre;
      color: var(--text);
    }

    .sa-diff-line__num {
      color: var(--text-subtle);
      text-align: right;
      user-select: none;
      padding-right: var(--space-2);
      border-right: 1px solid var(--border);
    }

    .sa-diff-line--add {
      background: var(--success-subtle);
      color: var(--success);
    }

    .sa-diff-line--del {
      background: var(--danger-subtle);
      color: var(--danger);
    }

    .sa-diff-line--hunk {
      background: var(--info-subtle);
      color: var(--info);
    }

    .sa-diff-line--meta {
      color: var(--text-muted);
      font-weight: 600;
    }

    .sa-finding-row {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
    }

    .sa-icon-preview {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: var(--control-md);
      height: var(--control-md);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      color: var(--text);
      flex-shrink: 0;
    }
  `,
  template: `
    <div class="sa-page">
      <z-page-header
        title="Subagent-Studio"
        [sub]="
          state.selectedWorkspace()
            ? state.selectedWorkspace()!.name +
              ' — Konfigurierbare Spezialisten (Sicherheit, Qualität, Performance, UI/UX & mehr · bis zu 32 parallel)'
            : 'Konfigurierbare Subagent-Spezialisten, Editor & Parallel-Swarm'
        "
      >
        <a zBtn="ghost" size="sm" routerLink="/mission-control">
          <z-icon name="hub" size="sm" />
          Mission Control
        </a>
        <a zBtn="ghost" size="sm" routerLink="/pipelines">
          <z-icon name="alt_route" size="sm" />
          Pipelines
        </a>
        @if (state.selectedWorkspace(); as ws) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loadingWorkspace()"
            (click)="reloadAll()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Workspace ausgewählt">
          Wähle links in der Sidebar einen Workspace aus oder richte ein neues Projekt ein, um spezialisierte Subagents zu installieren, zu konfigurieren und parallel zu starten.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <!-- Summary Metrics & Main Segment Tabs -->
        <z-panel>
          <z-metrics>
            <z-metric
              label="Spezialisten-Katalog"
              [value]="'' + catalogTemplates().length"
              sub="Kuratierte Vorlagen"
            />
            <z-metric
              label="Im Workspace installiert"
              [value]="'' + workspaceAgents().length"
              [sub]="selectedLayerId() ? 'Layer: ' + selectedLayerId() : '.agent/agents/*.md'"
            />
            <z-metric
              label="Parallele Läufe aktiv"
              [value]="'' + activeRunsCount()"
              [unit]="'/ ' + maxParallelSwarm"
              [sub]="activeRunsCount() > 0 ? 'Live-Aktualisierung aktiv' : 'Bereit für Swarm-Start'"
            />
            <z-metric
              label="Aktive Worktrees"
              [value]="'' + worktreeRunsCount()"
              sub="Bereit für Diff &amp; Merge"
            />
          </z-metrics>
        </z-panel>

        <div class="sa-toolbar">
          <z-segment
            ariaLabel="Subagent-Studio Bereiche"
            [options]="tabOptions()"
            [value]="activeTab()"
            (valueChange)="setActiveTab($event)"
          />

          @if ((ws.layers?.length ?? 0) > 0) {
            <div class="z-cluster">
              <span class="caption z-muted">Ziel-Ebene:</span>
              <z-select size="sm">
                <select
                  aria-label="Ziel-Ebene wählen"
                  [ngModel]="selectedLayerId()"
                  (ngModelChange)="onLayerChange($event)"
                >
                  <option value="">Workspace-Root ({{ ws.name }})</option>
                  @for (l of ws.layers!; track l.id) {
                    <option [value]="l.id">{{ l.name }} ({{ l.role || l.id }})</option>
                  }
                </select>
              </z-select>
            </div>
          }
        </div>

        <!-- ================================================================ -->
        <!-- TAB 1: SPEZIALISTEN-KATALOG (12 KONFIGURIERBARE VORLAGEN)         -->
        <!-- ================================================================ -->
        @if (activeTab() === 'catalog') {
          <div class="z-stack">
            <z-panel title="Spezialisten-Katalog &amp; Schnell-Installation">
              <div class="z-cluster" zPanelActions>
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="installingBulk() === 'analysis'"
                  [disabled]="installingBulk() !== ''"
                  (click)="installAnalysisSpecialists()"
                >
                  <z-icon name="auto_awesome" size="sm" />
                  Alle Analyse-Spezialisten installieren
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="installingBulk() === 'all'"
                  [disabled]="installingBulk() !== ''"
                  (click)="installAllTemplates()"
                >
                  <z-icon name="download" size="sm" />
                  Alle {{ catalogTemplates().length || 12 }} installieren
                </button>
              </div>

              <div class="z-stack">
                <div class="sa-toolbar">
                  <div class="sa-filter-pills" role="group" aria-label="Kategorie filtern">
                    <button
                      type="button"
                      class="sa-pill"
                      [class.sa-pill--active]="catalogCategory() === 'all'"
                      (click)="catalogCategory.set('all')"
                    >
                      Alle ({{ catalogTemplates().length }})
                    </button>
                    @for (cat of catalogCategories(); track cat.id) {
                      <button
                        type="button"
                        class="sa-pill"
                        [class.sa-pill--active]="catalogCategory() === cat.id"
                        (click)="catalogCategory.set(cat.id)"
                      >
                        @if (cat.icon) {
                          <z-icon [name]="cat.icon" size="sm" />
                        }
                        {{ cat.label }} ({{ categoryCount(cat.id) }})
                      </button>
                    }
                  </div>

                  <input
                    zInput
                    size="sm"
                    [ngModel]="catalogSearch()"
                    (ngModelChange)="catalogSearch.set($event)"
                    placeholder="Spezialist oder Tag suchen..."
                    aria-label="Spezialisten durchsuchen"
                  />
                </div>

                @if (loadingCatalog() && catalogTemplates().length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">Lade Spezialisten-Katalog…</p>
                } @else if (filteredCatalog().length === 0) {
                  <z-empty-state title="Keine passenden Spezialisten gefunden">
                    Ändere Kategorie-Filter oder Suchbegriff, oder lege im Tab „Konfigurator“ einen eigenen Spezialisten an.
                    <button zBtn="secondary" type="button" zEmptyAction (click)="resetCatalogFilters()">
                      Filter zurücksetzen
                    </button>
                  </z-empty-state>
                } @else {
                  <div class="sa-catalog-grid">
                    @for (tpl of filteredCatalog(); track tpl.id) {
                      @let installed = isTemplateInstalled(tpl.id);
                      <article class="sa-card" [class.sa-card--installed]="installed">
                        <div class="z-stack" style="gap: var(--space-3);">
                          <div class="sa-card__head">
                            <div class="sa-card__title-wrap">
                              <z-icon [name]="tpl.icon || 'smart_toy'" />
                              <div class="z-stack" style="gap: 2px; min-width: 0;">
                                <span class="title-sm">{{ tpl.title }}</span>
                                <span class="caption z-mono z-subtle">{{ tpl.id }}</span>
                              </div>
                            </div>
                            <z-badge [status]="installed ? 'success' : 'neutral'" [dot]="installed">
                              {{ installed ? 'Installiert' : 'Vorlage' }}
                            </z-badge>
                          </div>

                          <div class="z-cluster">
                            <z-badge status="neutral">{{ categoryLabel(tpl.category) }}</z-badge>
                            <z-badge [status]="accessBadgeStatus(tpl.spec.access)">
                              {{ tpl.spec.access || 'read-only' }}
                            </z-badge>
                            @if (tpl.spec.model || tpl.spec.effort) {
                              <z-badge [status]="modelBadgeStatus(tpl.spec.model)">
                                {{ formatModelEffort(tpl.spec.model, tpl.spec.effort) }}
                              </z-badge>
                            }
                            <z-badge status="neutral">
                              {{ tpl.spec.allowedMcpTools?.length ?? 0 }} MCP-Tools
                            </z-badge>
                          </div>

                          <p class="body-sm sa-card__desc">{{ tpl.description }}</p>

                          @if (tpl.tags.length > 0) {
                            <div class="z-cluster">
                              @for (tag of tpl.tags; track tag) {
                                <span class="sa-tag">#{{ tag }}</span>
                              }
                            </div>
                          }
                        </div>

                        <div class="sa-card__footer">
                          <div class="z-cluster">
                            @if (!installed) {
                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                [loading]="installingTemplateId() === tpl.id"
                                (click)="installSingleTemplate(tpl)"
                              >
                                <z-icon name="download" size="sm" />
                                Installieren
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="configureFromTemplate(tpl)"
                              >
                                <z-icon name="tune" size="sm" />
                                Konfigurieren
                              </button>
                            } @else {
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                (click)="openAgentInEditor(tpl.id)"
                              >
                                <z-icon name="tune" size="sm" />
                                Konfigurieren
                              </button>
                            }
                          </div>

                          <button
                            [zBtn]="installed ? 'primary' : 'secondary'"
                            size="sm"
                            type="button"
                            [loading]="quickLaunchingId() === tpl.id"
                            (click)="quickLaunchTemplate(tpl)"
                          >
                            <z-icon name="bolt" size="sm" />
                            Direkt starten
                          </button>
                        </div>
                      </article>
                    }
                  </div>
                }
              </div>
            </z-panel>
          </div>
        }

        <!-- ================================================================ -->
        <!-- TAB 2: KONFIGURATOR (.agent/agents/*.md EDITOR & CRUD)           -->
        <!-- ================================================================ -->
        @if (activeTab() === 'editor') {
          <div class="sa-editor-split">
            <!-- Left Sidebar: Installed Subagents -->
            <z-panel [title]="'Installierte Subagents (' + workspaceAgents().length + ')'">
              <button
                zBtn="primary"
                size="sm"
                type="button"
                zPanelActions
                (click)="startNewSubagent()"
              >
                <z-icon name="add" size="sm" />
                Neuer Subagent
              </button>

              <div class="z-stack">
                <input
                  zInput
                  size="sm"
                  [ngModel]="editorSearch()"
                  (ngModelChange)="editorSearch.set($event)"
                  placeholder="Installierte filtern..."
                  aria-label="Installierte Subagents filtern"
                />

                @if (filteredInstalledAgents().length === 0) {
                  <z-empty-state title="Noch keine Subagents">
                    Installiere Spezialisten aus dem Katalog oder lege einen eigenen Subagent an.
                    <button zBtn="secondary" type="button" zEmptyAction (click)="setActiveTab('catalog')">
                      Zum Katalog
                    </button>
                  </z-empty-state>
                } @else {
                  <div class="sa-agent-list" role="listbox" aria-label="Installierte Subagents">
                    @for (agent of filteredInstalledAgents(); track agent.name) {
                      @let spec = agent.spec;
                      @let aid = spec?.id || stripMd(agent.name);
                      <button
                        type="button"
                        class="sa-agent-item"
                        [class.sa-agent-item--active]="!isNewDraft() && selectedEditorAgentId() === aid"
                        (click)="selectInstalledAgent(agent)"
                      >
                        <div class="z-cluster" style="justify-content: space-between; width: 100%;">
                          <div class="z-cluster" style="min-width: 0;">
                            <z-icon [name]="spec?.icon || 'smart_toy'" size="sm" />
                            <span class="title-sm" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
                              {{ spec?.title || aid }}
                            </span>
                          </div>
                        </div>
                        <div class="z-cluster">
                          <span class="caption z-mono z-subtle">{{ aid }}</span>
                          @if (spec?.access) {
                            <z-badge [status]="accessBadgeStatus(spec!.access)">{{ spec!.access }}</z-badge>
                          }
                          @if (spec?.model) {
                            <z-badge [status]="modelBadgeStatus(spec!.model)">{{ spec!.model }}</z-badge>
                          }
                        </div>
                      </button>
                    }
                  </div>
                }
              </div>
            </z-panel>

            <!-- Right: Structured Spec Editor -->
            <z-panel
              [title]="
                isNewDraft()
                  ? 'Neuer Subagent' + (formId ? ': ' + formId + '.md' : '')
                  : 'Konfigurator: .agent/agents/' + (formId || 'subagent') + '.md'
              "
            >
              <div class="z-cluster" zPanelActions>
                @if (isNewDraft()) {
                  <z-badge status="info">Entwurf</z-badge>
                } @else if (formBuiltin) {
                  <z-badge status="neutral">Katalog-Vorlage</z-badge>
                }
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="savingSpec()"
                  (click)="saveCurrentSpec()"
                  title="Speichern (Strg+S / Cmd+S)"
                >
                  <z-icon name="save" size="sm" />
                  Speichern
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="duplicateCurrentSpec()"
                >
                  <z-icon name="content_copy" size="sm" />
                  Duplizieren
                </button>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="testingSpec()"
                  (click)="testCurrentSpec()"
                >
                  <z-icon name="bolt" size="sm" />
                  Direkt testen/starten
                </button>
                @if (!isNewDraft() && selectedEditorAgentId()) {
                  <button
                    zBtn="danger"
                    size="sm"
                    type="button"
                    [loading]="deletingSpec()"
                    (click)="deleteCurrentSpec()"
                  >
                    <z-icon name="delete" size="sm" />
                    Löschen
                  </button>
                }
              </div>

              <form class="z-stack" (ngSubmit)="saveCurrentSpec()" (keydown)="onEditorKeydown($event)">
                <datalist id="sa-model-datalist">
                  <option value="gemini-4-hydrogen">Gemini 4 Hydrogen (Fast 4x)</option>
                  <option value="gemini-4-neon">Gemini 4 Neon (Planner)</option>
                  <option value="gemini-4-neon-xhigh">Gemini 4 Neon (xhigh)</option>
                  <option value="claude-sonnet-4-6">Claude Sonnet 4.6</option>
                  <option value="claude-opus-4-6">Claude Opus 4.6</option>
                </datalist>

                <!-- Section 1: Identity & Metadata -->
                <div class="sa-section">
                  <div class="title-sm">1. Identität &amp; Metadaten</div>
                  <div class="ops-form-row">
                    <z-field
                      label="Subagent-ID (Dateiname ohne .md)"
                      for="sa-id"
                      hint="Nur Kleinbuchstaben, Ziffern, Bindestrich (z. B. security-auditor)"
                    >
                      <input
                        zInput
                        id="sa-id"
                        name="formId"
                        [mono]="true"
                        [(ngModel)]="formId"
                        [readonly]="!isNewDraft()"
                        placeholder="z. B. security-auditor"
                      />
                    </z-field>

                    <z-field label="Anzeigename / Titel" for="sa-title">
                      <input
                        zInput
                        id="sa-title"
                        name="formTitle"
                        [(ngModel)]="formTitle"
                        placeholder="z. B. Sicherheits-Auditor"
                      />
                    </z-field>

                    <z-field label="Kategorie" for="sa-category">
                      <z-select>
                        <select id="sa-category" name="formCategory" [(ngModel)]="formCategory">
                          @for (cat of allCategories; track cat.id) {
                            <option [value]="cat.id">{{ cat.label }}</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Material-Icon" for="sa-icon">
                      <div class="z-cluster" style="flex-wrap: nowrap;">
                        <span class="sa-icon-preview" aria-hidden="true">
                          <z-icon [name]="formIcon || 'smart_toy'" />
                        </span>
                        <input
                          zInput
                          id="sa-icon"
                          name="formIcon"
                          [mono]="true"
                          [(ngModel)]="formIcon"
                          placeholder="shield"
                        />
                      </div>
                    </z-field>
                  </div>

                  <div class="z-cluster">
                    <span class="caption z-muted">Icon-Schnellwahl:</span>
                    @for (ic of iconPresets; track ic) {
                      <button
                        type="button"
                        class="sa-pill"
                        [class.sa-pill--active]="formIcon === ic"
                        [attr.aria-pressed]="formIcon === ic"
                        [attr.aria-label]="'Icon ' + ic + ' wählen'"
                        (click)="formIcon = ic"
                        [title]="ic"
                      >
                        <z-icon [name]="ic" size="sm" />
                      </button>
                    }
                  </div>

                  <div class="ops-form-row">
                    <z-field label="Kurzbeschreibung" for="sa-desc">
                      <input
                        zInput
                        id="sa-desc"
                        name="formDescription"
                        [(ngModel)]="formDescription"
                        placeholder="Was prüft oder implementiert dieser Spezialist?"
                      />
                    </z-field>

                    <z-field label="Tags (kommagetrennt)" for="sa-tags">
                      <input
                        zInput
                        id="sa-tags"
                        name="formTagsInput"
                        [mono]="true"
                        [(ngModel)]="formTagsInput"
                        placeholder="security, owasp, audit, appsec"
                      />
                    </z-field>
                  </div>
                </div>

                <!-- Section 2: Access, Model & Resource Limits -->
                <div class="sa-section">
                  <div class="title-sm">2. Zugriffsmodus, Modell &amp; Limits</div>

                  <div class="ops-form-row">
                    <z-field label="Zugriffsmodus" for="sa-access">
                      <z-select>
                        <select
                          id="sa-access"
                          name="formAccess"
                          [(ngModel)]="formAccess"
                          (ngModelChange)="onEditorAccessChange($event)"
                        >
                          <option value="read-only">read-only (strikt schreibgeschützt)</option>
                          <option value="worktree-write">worktree-write (isolierter git worktree)</option>
                          <option value="workspace-write">workspace-write (direkt im Workspace)</option>
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Tier / Rolle" for="sa-tier">
                      <z-select>
                        <select id="sa-tier" name="formTier" [(ngModel)]="formTier">
                          <option value="reviewer">reviewer</option>
                          <option value="verifier">verifier</option>
                          <option value="planner">planner</option>
                          <option value="builder">builder</option>
                          <option value="fast">fast</option>
                          <option value="orchestrator">orchestrator</option>
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Provider" for="sa-provider">
                      <z-select>
                        <select id="sa-provider" name="formProvider" [(ngModel)]="formProvider">
                          <option value="">Workspace-Standard verwenden</option>
                          <option value="antigravity">Antigravity (agy)</option>
                          <option value="claude-code">Claude Code (claude)</option>
                          <option value="codex">Codex CLI (codex)</option>
                          <option value="gemini-cli">Gemini CLI (gemini)</option>
                          <option value="custom">Custom CLI</option>
                        </select>
                      </z-select>
                    </z-field>
                  </div>

                  <div class="ops-form-row">
                    <z-field label="Modell" for="sa-model">
                      <input
                        zInput
                        id="sa-model"
                        name="formModel"
                        list="sa-model-datalist"
                        [mono]="true"
                        [(ngModel)]="formModel"
                        placeholder="z. B. gemini-4-hydrogen"
                      />
                    </z-field>

                    <z-field label="Effort" for="sa-effort">
                      <z-select>
                        <select id="sa-effort" name="formEffort" [(ngModel)]="formEffort">
                          <option value="">Auto</option>
                          <option value="low">low</option>
                          <option value="medium">medium</option>
                          <option value="high">high</option>
                          <option value="xhigh">xhigh</option>
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Timeout (Sek.)" for="sa-timeout">
                      <input
                        zInput
                        id="sa-timeout"
                        name="formTimeoutSec"
                        type="number"
                        min="30"
                        max="3600"
                        [mono]="true"
                        [(ngModel)]="formTimeoutSec"
                      />
                    </z-field>

                    <z-field label="Max-Tokens" for="sa-max-tokens">
                      <input
                        zInput
                        id="sa-max-tokens"
                        name="formMaxTokens"
                        type="number"
                        min="0"
                        step="10000"
                        [mono]="true"
                        [(ngModel)]="formMaxTokens"
                      />
                    </z-field>
                  </div>

                  <div class="sa-preset-strip">
                    <span class="caption z-muted">Modell-Schnellwahl:</span>
                    @for (preset of modelQuickPresets; track preset.label) {
                      <button
                        [zBtn]="formModel === preset.model && formEffort === preset.effort ? 'primary' : 'secondary'"
                        size="sm"
                        type="button"
                        (click)="applyEditorModelPreset(preset.provider, preset.model, preset.effort)"
                      >
                        {{ preset.label }}
                      </button>
                    }
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="applyEditorModelPreset('', '', '')"
                    >
                      Auto
                    </button>
                  </div>

                  <div class="z-cluster">
                    <z-toggle
                      [(checked)]="formWorktree"
                      [disabled]="formAccess === 'read-only'"
                      ariaLabel="Isolierten Worktree verwenden"
                    />
                    <span class="body-sm">
                      Isolierter <code>git worktree</code>
                      @if (formAccess === 'read-only') {
                        <span class="caption z-muted">(im Read-Only-Modus deaktiviert)</span>
                      }
                    </span>

                    <z-checkbox [(checked)]="formEscalateOnRetry" ariaLabel="Bei Retry automatisch eskalieren">
                      Escalate on Retry (z. B. Hydrogen → Neon)
                    </z-checkbox>
                  </div>
                </div>

                <!-- Section 3: MCP Tools, Rules & Default Prompt -->
                <div class="sa-section">
                  <div class="title-sm">3. Erlaubte MCP-Tools, Regeln &amp; Standard-Prompt</div>

                  <div class="z-stack" style="gap: var(--space-2);">
                    <span class="caption z-muted">Erlaubte MCP-Tools ({{ formMcpTools().length }})</span>
                    <div class="z-cluster">
                      @if (formMcpTools().length === 0) {
                        <span class="caption z-subtle">Keine Einschränkung — alle Workspace-MCP-Tools erlaubt.</span>
                      } @else {
                        @for (tool of formMcpTools(); track tool) {
                          <span class="sa-tag">
                            {{ tool }}
                            <button
                              type="button"
                              class="sa-chip-remove"
                              [attr.aria-label]="tool + ' entfernen'"
                              (click)="removeMcpTool(tool)"
                            >
                              ×
                            </button>
                          </span>
                        }
                      }
                    </div>

                    <div class="ops-inline-input">
                      <input
                        zInput
                        size="sm"
                        name="mcpToolDraft"
                        [mono]="true"
                        [(ngModel)]="mcpToolDraft"
                        placeholder="MCP-Tools hinzufügen (kommagetrennt, z. B. zenit_graph_query, zenit_api_routes)"
                        (keydown.enter)="$event.preventDefault(); addMcpToolDraft()"
                      />
                      <button zBtn="secondary" size="sm" type="button" (click)="addMcpToolDraft()">
                        Hinzufügen
                      </button>
                      @if (formMcpTools().length > 0) {
                        <button zBtn="ghost" size="sm" type="button" (click)="formMcpTools.set([])">
                          Leeren
                        </button>
                      }
                    </div>

                    <div class="z-cluster">
                      <span class="caption z-muted">Tool-Vorlagen:</span>
                      @for (tp of mcpToolPresets; track tp.label) {
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="applyMcpToolPreset(tp.tools)"
                        >
                          + {{ tp.label }}
                        </button>
                      }
                    </div>
                  </div>

                  <div class="z-stack" style="gap: var(--space-2);">
                    <span class="caption z-muted">Verknüpfte Regeln (<code>.agent/rules/*.md</code>)</span>
                    <div class="z-cluster">
                      @if (formRules().length === 0) {
                        <span class="caption z-subtle">Keine zusätzlichen Regeln verknüpft.</span>
                      } @else {
                        @for (rule of formRules(); track rule) {
                          <span class="sa-tag">
                            {{ rule }}
                            <button
                              type="button"
                              class="sa-chip-remove"
                              [attr.aria-label]="rule + ' entfernen'"
                              (click)="removeRule(rule)"
                            >
                              ×
                            </button>
                          </span>
                        }
                      }
                    </div>

                    <div class="ops-inline-input">
                      <input
                        zInput
                        size="sm"
                        name="ruleDraft"
                        [mono]="true"
                        [(ngModel)]="ruleDraft"
                        placeholder="Regel-Dateiname, z. B. 00-single-point-of-contact.md"
                        (keydown.enter)="$event.preventDefault(); addRuleDraft()"
                      />
                      <button zBtn="secondary" size="sm" type="button" (click)="addRuleDraft()">
                        Regel hinzufügen
                      </button>
                    </div>

                    @if (availableRuleFiles().length > 0) {
                      <div class="z-cluster">
                        <span class="caption z-muted">Workspace-Regeln:</span>
                        @for (rf of availableRuleFiles(); track rf.name) {
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            [disabled]="formRules().includes(rf.name)"
                            (click)="addRule(rf.name)"
                          >
                            + {{ rf.name }}
                          </button>
                        }
                      </div>
                    }
                  </div>

                  <z-field
                    label="Standard-Prompt (für 1-Klick-Start &amp; Parallel-Swarm)"
                    for="sa-default-prompt"
                  >
                    <textarea
                      zInput
                      id="sa-default-prompt"
                      name="formDefaultPrompt"
                      rows="2"
                      [(ngModel)]="formDefaultPrompt"
                      placeholder="Standard-Auftrag, wenn kein individueller Prompt angegeben wird..."
                    ></textarea>
                  </z-field>
                </div>

                <!-- Section 4: Markdown System Instructions -->
                <div class="sa-section">
                  <z-field
                    label="System-Instruktionen (Markdown Body)"
                    for="sa-body"
                    hint="Wird direkt unterhalb des YAML-Frontmatters in .agent/agents/<id>.md gespeichert. Strg+S / Cmd+S zum Speichern."
                  >
                    <textarea
                      zInput
                      id="sa-body"
                      name="formBody"
                      class="ops-editor"
                      rows="10"
                      [(ngModel)]="formBody"
                      placeholder="# Spezialist&#10;&#10;Beschreibe Prüfschwerpunkte, Arbeitsweise und Ausgabeformat..."
                    ></textarea>
                  </z-field>
                </div>

                <div class="z-cluster">
                  <button zBtn="primary" type="submit" [loading]="savingSpec()" title="Speichern (Strg+S / Cmd+S)">
                    <z-icon name="save" size="sm" />
                    Spezifikation speichern
                  </button>
                  <button zBtn="secondary" type="button" [loading]="testingSpec()" (click)="testCurrentSpec()">
                    <z-icon name="bolt" size="sm" />
                    Speichern &amp; direkt starten
                  </button>
                </div>
              </form>
            </z-panel>
          </div>
        }

        <!-- ================================================================ -->
        <!-- TAB 3: PARALLEL-SWARM & LIVE-LÄUFE (BIS ZU 20 SUBAGENTS)         -->
        <!-- ================================================================ -->
        @if (activeTab() === 'swarm') {
          <div class="z-stack">
            <!-- Section A: Multi-Specialist Swarm Launcher -->
            <z-panel title="1-Klick Multi-Spezialisten-Swarm (bis zu 32 Subagents parallel)">
              <div class="z-cluster" zPanelActions>
                <z-badge [status]="activeRunsCount() >= maxParallelSwarm ? 'danger' : activeRunsCount() > 0 ? 'info' : 'success'" [dot]="activeRunsCount() > 0">
                  {{ activeRunsCount() }} / {{ maxParallelSwarm }} parallel aktiv
                </z-badge>
                <z-badge status="neutral">{{ selectedSwarmIds().length }} ausgewählt</z-badge>
              </div>

              <div class="z-stack">
                <div class="sa-preset-strip">
                  <span class="caption z-muted">Swarm-Presets:</span>
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    (click)="selectSwarmPreset('full-audit')"
                  >
                    <z-icon name="auto_awesome" size="sm" />
                    Voll-Audit: Security + Qualität + Perf + UI + API
                  </button>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="selectSwarmPreset('quality-tests')"
                  >
                    Qualität + Tests + Refactoring
                  </button>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="selectSwarmPreset('installed')"
                  >
                    Alle installierten ({{ workspaceAgents().length }})
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="selectedSwarmIds.set([])"
                  >
                    Auswahl leeren
                  </button>
                </div>

                @if (swarmCandidates().length === 0) {
                  <z-empty-state title="Keine Spezialisten verfügbar">
                    Lade den Katalog neu oder lege eigene Subagents an.
                  </z-empty-state>
                } @else {
                  <div class="sa-swarm-grid">
                    @for (cand of swarmCandidates(); track cand.id) {
                      @let selected = selectedSwarmIds().includes(cand.id);
                      <label
                        class="sa-swarm-card"
                        [class.sa-swarm-card--selected]="selected"
                      >
                        <z-checkbox
                          [checked]="selected"
                          (checkedChange)="toggleSwarmSelection(cand.id, $event)"
                          [ariaLabel]="cand.title + ' für Parallel-Swarm auswählen'"
                        />
                        <div class="sa-swarm-card__body">
                          <div class="z-cluster" style="justify-content: space-between;">
                            <div class="z-cluster" style="min-width: 0;">
                              <z-icon [name]="cand.icon" size="sm" />
                              <span class="title-sm">{{ cand.title }}</span>
                            </div>
                            @if (!cand.installed) {
                              <z-badge status="neutral">Auto-Install</z-badge>
                            }
                          </div>
                          <div class="z-cluster">
                            <span class="caption z-mono z-subtle">{{ cand.id }}</span>
                            <z-badge [status]="accessBadgeStatus(cand.access)">{{ cand.access }}</z-badge>
                            @if (cand.model) {
                              <z-badge [status]="modelBadgeStatus(cand.model)">
                                {{ formatModelEffort(cand.model, cand.effort) }}
                              </z-badge>
                            }
                          </div>
                        </div>
                      </label>
                    }
                  </div>
                }

                <div class="ops-form-row">
                  <z-field label="Provider-Override (optional)" for="swarm-provider">
                    <z-select>
                      <select
                        id="swarm-provider"
                        name="swarmProvider"
                        [(ngModel)]="swarmProvider"
                      >
                        <option value="">Spezialist-Spec / Workspace-Standard</option>
                        <option value="antigravity">Antigravity (agy)</option>
                        <option value="claude-code">Claude Code (claude)</option>
                        <option value="codex">Codex CLI (codex)</option>
                        <option value="gemini-cli">Gemini CLI (gemini)</option>
                        <option value="custom">Custom CLI</option>
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Modell-Override (optional)" for="swarm-model">
                    <input
                      zInput
                      id="swarm-model"
                      name="swarmModel"
                      [mono]="true"
                      [(ngModel)]="swarmModel"
                      placeholder="Leer = Spec-Modell, oder z. B. gemini-4-hydrogen"
                    />
                  </z-field>

                  <z-field label="Effort-Override (optional)" for="swarm-effort">
                    <z-select>
                      <select id="swarm-effort" name="swarmEffort" [(ngModel)]="swarmEffort">
                        <option value="">Spezialist-Spec / Auto</option>
                        <option value="low">low</option>
                        <option value="medium">medium</option>
                        <option value="high">high</option>
                        <option value="xhigh">xhigh</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>

                <div class="sa-preset-strip">
                  <span class="caption z-muted">Modell-Override Schnellwahl:</span>
                  <button
                    [zBtn]="swarmProvider === 'antigravity' && swarmModel === 'gemini-4-hydrogen' && swarmEffort === 'high' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="applySwarmModelPreset('antigravity', 'gemini-4-hydrogen', 'high')"
                  >
                    <z-icon name="bolt" size="sm" />
                    gemini-4-hydrogen · high (4x Quota · empfohlen für Swarm)
                  </button>
                  <button
                    [zBtn]="swarmProvider === 'antigravity' && swarmModel === 'gemini-4-neon' && swarmEffort === 'high' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="applySwarmModelPreset('antigravity', 'gemini-4-neon', 'high')"
                  >
                    gemini-4-neon · high
                  </button>
                  <button
                    [zBtn]="swarmProvider === 'antigravity' && swarmModel === 'gemini-4-neon-xhigh' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="applySwarmModelPreset('antigravity', 'gemini-4-neon-xhigh', '')"
                  >
                    gemini-4-neon-xhigh
                  </button>
                  @if (swarmProvider || swarmModel || swarmEffort) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="applySwarmModelPreset('', '', '')"
                    >
                      Spec-Standard
                    </button>
                  }
                </div>

                <z-field
                  label="Optionales gemeinsames Ziel / Fokus-Prompt"
                  for="swarm-prompt"
                  hint="Leer lassen, um für jeden Spezialisten automatisch seinen konfigurierten Default-Prompt zu nutzen. Strg+Enter / Cmd+Enter startet den Swarm."
                >
                  <textarea
                    zInput
                    id="swarm-prompt"
                    name="swarmPrompt"
                    rows="2"
                    [(ngModel)]="swarmPrompt"
                    (keydown)="onSwarmPromptKeydown($event)"
                    placeholder="z. B. Prüfe alle kürzlich geänderten Dateien im Bereich Auth, Pipelines und Subagents auf Schwachstellen, Performance-Engpässe und UI-Konsistenz."
                  ></textarea>
                </z-field>

                <div class="z-cluster">
                  <button
                    zBtn="primary"
                    type="button"
                    [loading]="launchingSwarm()"
                    [disabled]="selectedSwarmIds().length === 0"
                    (click)="launchSwarm()"
                    title="Parallel-Swarm starten (Strg+Enter / Cmd+Enter im Prompt)"
                  >
                    <z-icon name="rocket_launch" size="sm" />
                    Ausgewählte parallel starten ({{ selectedSwarmIds().length }})
                  </button>
                  <z-checkbox [(checked)]="swarmKeepWorktree" ariaLabel="Worktrees nach Abschluss für Diff und Merge behalten">
                    Worktrees für Diff &amp; Merge behalten
                  </z-checkbox>
                </div>
              </div>
            </z-panel>

            <!-- Inline Worktree Diff Viewer Panel -->
            @if (activeDiff(); as diff) {
              <section class="sa-diff-panel" role="region" aria-label="Worktree-Diff Ansicht">
                <div class="sa-run-head">
                  <div class="z-cluster">
                    <z-icon name="difference" />
                    <span class="title-sm">Worktree-Diff: {{ diff.subagentId }} ({{ diff.runId }})</span>
                    <z-badge status="info">{{ diff.branch }}</z-badge>
                    @if (diff.baseBranch) {
                      <span class="caption z-mono z-muted">Basis: {{ diff.baseBranch }}</span>
                    }
                    <z-badge [status]="diff.hasChanges ? 'warning' : 'neutral'">
                      {{ diff.changedFiles.length }} Dateien · {{ diff.commitCount }} Commits
                    </z-badge>
                    @if (diff.reviewSafe === true) {
                      <z-badge status="success">Diff-Check OK</z-badge>
                    } @else if (diff.reviewSafe === false) {
                      <z-badge status="danger">Kritische Diff-Findings</z-badge>
                    }
                  </div>
                  <div class="z-cluster">
                    <z-select size="sm">
                      <select
                        aria-label="Merge-Strategie für Worktree"
                        [ngModel]="getMergeStrategy(diff.runId)"
                        (ngModelChange)="setMergeStrategy(diff.runId, $event)"
                      >
                        <option value="no-ff">Merge (--no-ff)</option>
                        <option value="squash">Squash</option>
                        <option value="ff-only">Fast-Forward (ff-only)</option>
                      </select>
                    </z-select>
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="mergingRunId() === diff.runId"
                      (click)="mergeWorktree(diff.runId)"
                    >
                      <z-icon name="call_merge" size="sm" />
                      In Main mergen
                    </button>
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="cleaningRunId() === diff.runId"
                      (click)="cleanupWorktree(diff.runId)"
                    >
                      <z-icon name="cleaning_services" size="sm" />
                      Worktree aufräumen
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="closeDiffPanel()">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                </div>

                @if (diff.changedFiles.length > 0) {
                  <div class="z-cluster">
                    @for (f of diff.changedFiles; track f.status + f.path) {
                      <span class="sa-tag">
                        <strong>{{ f.status }}</strong> {{ f.path }}
                      </span>
                    }
                  </div>
                }

                @if (diff.reviewFindings && diff.reviewFindings.length > 0) {
                  <div class="z-stack" style="gap: var(--space-1);">
                    <span class="caption"><strong>Statische Diff-Findings ({{ diff.reviewFindings.length }}):</strong></span>
                    @for (rf of diff.reviewFindings; track rf.file + (rf.line ?? 0) + rf.message) {
                      <div class="sa-finding-row caption">
                        <z-badge [status]="rf.severity === 'critical' ? 'danger' : rf.severity === 'warning' ? 'warning' : 'info'">
                          {{ rf.severity }}
                        </z-badge>
                        <span class="z-mono">{{ rf.file }}{{ rf.line ? ':' + rf.line : '' }}</span>
                        <span>{{ rf.message }}</span>
                      </div>
                    }
                  </div>
                }

                @if (diff.diffStat) {
                  <pre class="ops-pipe-log mono-sm">{{ diff.diffStat }}</pre>
                }

                @if (parsedDiffLines().length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine textuelle Diff-Ausgabe vorhanden (keine Änderungen oder nur binäre Dateien).
                  </p>
                } @else {
                  <div class="sa-diff-viewer mono-sm" role="region" aria-label="Farbiger Unified Diff">
                    @for (line of parsedDiffLines(); track line.index) {
                      <div
                        class="sa-diff-line"
                        [class.sa-diff-line--add]="line.kind === 'add'"
                        [class.sa-diff-line--del]="line.kind === 'del'"
                        [class.sa-diff-line--hunk]="line.kind === 'hunk'"
                        [class.sa-diff-line--meta]="line.kind === 'meta'"
                      >
                        <span class="sa-diff-line__num">{{ line.index }}</span>
                        <span>{{ line.text || ' ' }}</span>
                      </div>
                    }
                  </div>
                }
              </section>
            }

            <!-- Section B: Live Subagent Runs Dashboard -->
            <z-panel [title]="'Live Subagent-Läufe (' + runs().length + ')'">
              <div class="z-cluster" zPanelActions>
                @if (hasActiveRuns()) {
                  <z-badge status="info" [dot]="true">Auto-Refresh 3s</z-badge>
                }
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="loadingRuns()"
                  (click)="refreshRuns(true)"
                >
                  <z-icon name="refresh" size="sm" />
                  Aktualisieren
                </button>
              </div>

              <div class="z-stack">
                <div class="sa-filter-pills" role="group" aria-label="Läufe nach Status filtern">
                  <button
                    type="button"
                    class="sa-pill"
                    [class.sa-pill--active]="runFilter() === 'all'"
                    (click)="runFilter.set('all')"
                  >
                    Alle ({{ runs().length }})
                  </button>
                  <button
                    type="button"
                    class="sa-pill"
                    [class.sa-pill--active]="runFilter() === 'active'"
                    (click)="runFilter.set('active')"
                  >
                    Aktiv ({{ activeRunsCount() }})
                  </button>
                  <button
                    type="button"
                    class="sa-pill"
                    [class.sa-pill--active]="runFilter() === 'completed'"
                    (click)="runFilter.set('completed')"
                  >
                    Abgeschlossen ({{ completedRunsCount() }})
                  </button>
                  <button
                    type="button"
                    class="sa-pill"
                    [class.sa-pill--active]="runFilter() === 'failed'"
                    (click)="runFilter.set('failed')"
                  >
                    Fehlgeschlagen ({{ failedRunsCount() }})
                  </button>
                  <button
                    type="button"
                    class="sa-pill"
                    [class.sa-pill--active]="runFilter() === 'worktree'"
                    (click)="runFilter.set('worktree')"
                  >
                    Mit Worktree ({{ worktreeRunsCount() }})
                  </button>
                </div>

                @if (filteredRuns().length === 0) {
                  <z-empty-state title="Keine Subagent-Läufe vorhanden">
                    Wähle oben ein oder mehrere Spezialisten aus und klicke auf „Ausgewählte parallel starten“, um sie gleichzeitig auszuführen.
                  </z-empty-state>
                } @else {
                  <div class="sa-run-list">
                    @for (run of filteredRuns(); track run.id) {
                      @let isActive = run.status === 'RUNNING' || run.status === 'QUEUED';
                      @let hasActiveWT = !!run.usingWorktree && !run.worktreeCleaned;
                      @let merged = mergeResults()[run.id];
                      <article class="sa-run-card" [class]="runCardClass(run.status)">
                        <div class="sa-run-head">
                          <div class="z-cluster">
                            <z-badge [status]="runStatusBadge(run.status)" [dot]="true">
                              {{ run.status }}
                            </z-badge>
                            <span class="title-sm">{{ run.subagentTitle || run.subagentId }}</span>
                            <span class="caption z-mono z-subtle">{{ run.subagentId }} · {{ run.id }}</span>
                            @if (run.access) {
                              <z-badge [status]="accessBadgeStatus(run.access)">{{ run.access }}</z-badge>
                            }
                            @if (run.model || run.effort) {
                              <z-badge [status]="modelBadgeStatus(run.model)">
                                {{ formatModelEffort(run.model, run.effort) }}
                              </z-badge>
                            } @else {
                              <z-badge status="neutral">{{ run.provider }}</z-badge>
                            }
                            @if (run.layerId) {
                              <z-badge status="neutral">Layer: {{ run.layerId }}</z-badge>
                            }
                          </div>

                          <div class="z-cluster">
                            <span class="caption z-mono z-muted">
                              {{ formatDuration(runElapsedSec(run)) }}
                            </span>
                            <span class="caption z-mono z-subtle">
                              {{ formatTime(run.createdAt) }}
                            </span>
                          </div>
                        </div>

                        @if (run.usingWorktree || run.branch || (run.changedFiles?.length ?? 0) > 0 || run.reviewSafe !== undefined) {
                          <div class="z-cluster">
                            @if (run.branch) {
                              <z-badge status="info">{{ run.branch }}</z-badge>
                            }
                            @if (hasActiveWT) {
                              <z-badge status="success">Worktree aktiv</z-badge>
                            } @else if (run.worktreeCleaned) {
                              <z-badge status="neutral">Worktree aufgeräumt</z-badge>
                            }
                            @if ((run.changedFiles?.length ?? 0) > 0) {
                              <z-badge status="warning">{{ run.changedFiles!.length }} geänderte Datei(en)</z-badge>
                            }
                            @if (run.reviewSafe === true) {
                              <z-badge status="success">Diff OK</z-badge>
                            } @else if (run.reviewSafe === false) {
                              <z-badge status="danger">Diff kritisch</z-badge>
                            }
                          </div>
                        }

                        <div class="caption z-muted">
                          <strong>Auftrag:</strong> {{ truncateText(run.prompt, 240) }}
                        </div>

                        @if (run.error) {
                          <z-alert status="danger" title="Fehler im Subagent-Lauf">
                            {{ run.error }}
                          </z-alert>
                        }

                        @if (merged) {
                          <z-alert status="success" [title]="'In ' + merged.targetBranch + ' gemergt (' + merged.strategy + ')'">
                            {{ merged.message || ('Commit ' + (merged.commitSha || '') + ' erfolgreich übernommen.') }}
                          </z-alert>
                        }

                        @if (run.summary || run.output) {
                          <div class="z-stack" style="gap: var(--space-1);">
                            @if (run.summary && !expandedOutputs().has(run.id)) {
                              <p class="body-sm" style="margin: 0; white-space: pre-wrap; word-break: break-word;">
                                {{ run.summary }}
                              </p>
                            }
                            @if (expandedOutputs().has(run.id) && (run.output || run.summary)) {
                              <pre class="sa-run-output mono-sm">{{ run.output || run.summary }}</pre>
                            }
                            @if (run.output && run.output !== run.summary) {
                              <div>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  (click)="toggleOutputExpanded(run.id)"
                                >
                                  <z-icon [name]="expandedOutputs().has(run.id) ? 'expand_less' : 'expand_more'" size="sm" />
                                  {{ expandedOutputs().has(run.id) ? 'Ausgabe einklappen' : 'Vollständigen Bericht anzeigen' }}
                                </button>
                              </div>
                            }
                          </div>
                        }

                        @if (run.reviewFindings && run.reviewFindings.length > 0) {
                          <div class="z-stack" style="gap: var(--space-1);">
                            <span class="caption"><strong>Diff-Review Findings ({{ run.reviewFindings.length }}):</strong></span>
                            @for (f of run.reviewFindings.slice(0, 5); track f.file + (f.line ?? 0) + f.message) {
                              <div class="sa-finding-row caption">
                                <z-badge [status]="f.severity === 'critical' ? 'danger' : f.severity === 'warning' ? 'warning' : 'info'">
                                  {{ f.severity }}
                                </z-badge>
                                <span class="z-mono">{{ f.file }}{{ f.line ? ':' + f.line : '' }}</span>
                                <span>{{ f.message }}</span>
                              </div>
                            }
                          </div>
                        }

                        <div class="z-cluster">
                          @if (isActive) {
                            <button
                              zBtn="danger"
                              size="sm"
                              type="button"
                              [loading]="cancelingRunId() === run.id"
                              (click)="cancelRun(run.id)"
                            >
                              <z-icon name="stop_circle" size="sm" />
                              Abbrechen
                            </button>
                          }

                          @if (hasActiveWT) {
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="loadingDiffRunId() === run.id"
                              (click)="openWorktreeDiff(run.id)"
                            >
                              <z-icon name="difference" size="sm" />
                              Worktree-Diff ansehen
                            </button>

                            @if (!isActive) {
                              <z-select size="sm">
                                <select
                                  aria-label="Merge-Strategie"
                                  [ngModel]="getMergeStrategy(run.id)"
                                  (ngModelChange)="setMergeStrategy(run.id, $event)"
                                >
                                  <option value="no-ff">no-ff</option>
                                  <option value="squash">squash</option>
                                  <option value="ff-only">ff-only</option>
                                </select>
                              </z-select>

                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                [loading]="mergingRunId() === run.id"
                                (click)="mergeWorktree(run.id)"
                              >
                                <z-icon name="call_merge" size="sm" />
                                In Main mergen
                              </button>

                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                [loading]="cleaningRunId() === run.id"
                                (click)="cleanupWorktree(run.id)"
                              >
                                <z-icon name="cleaning_services" size="sm" />
                                Worktree aufräumen
                              </button>
                            }
                          }
                        </div>
                      </article>
                    }
                  </div>
                }
              </div>
            </z-panel>
          </div>
        }
      }
    </div>
  `,
})
export class SubagentsComponent {
  readonly state = inject(WorkstationStateService);
  private readonly subagentsApi = inject(SubagentsApiService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  readonly maxParallelSwarm = MAX_PARALLEL_SWARM;
  readonly allCategories = SUBAGENT_CATEGORY_META;
  readonly iconPresets = ICON_PRESETS;
  readonly mcpToolPresets = MCP_TOOL_PRESETS;
  readonly modelQuickPresets = MODEL_QUICK_PRESETS;

  // Navigation & Scope
  readonly activeTab = signal<StudioTab>('catalog');
  readonly selectedLayerId = signal<string>('');

  // Catalog state
  readonly catalogTemplates = signal<SubagentTemplate[]>([]);
  readonly rawCatalogCategories = signal<(string | SubagentCategoryMeta)[]>([]);
  readonly loadingCatalog = signal<boolean>(false);
  readonly catalogCategory = signal<string>('all');
  readonly catalogSearch = signal<string>('');
  readonly installingBulk = signal<'' | 'analysis' | 'all'>('');
  readonly installingTemplateId = signal<string>('');
  readonly quickLaunchingId = signal<string>('');

  // Workspace agents & rules state
  readonly workspaceAgents = signal<SubagentAgentFile[]>([]);
  readonly availableRuleFiles = signal<RuleFile[]>([]);
  readonly loadingWorkspace = signal<boolean>(false);

  // Editor state
  readonly editorSearch = signal<string>('');
  readonly selectedEditorAgentId = signal<string>('');
  readonly isNewDraft = signal<boolean>(true);
  readonly savingSpec = signal<boolean>(false);
  readonly deletingSpec = signal<boolean>(false);
  readonly testingSpec = signal<boolean>(false);

  formId = '';
  formTitle = '';
  formCategory = 'quality';
  formIcon = 'smart_toy';
  formDescription = '';
  formTagsInput = '';
  formAccess = 'read-only';
  formWorktree = false;
  formTier = 'reviewer';
  formProvider = '';
  formModel = 'gemini-4-hydrogen';
  formEffort = 'high';
  formTimeoutSec = 420;
  formMaxTokens = 100000;
  formEscalateOnRetry = true;
  formDefaultPrompt = '';
  formBody = '';
  formBuiltin = false;
  readonly formMcpTools = signal<string[]>([]);
  readonly formRules = signal<string[]>([]);
  mcpToolDraft = '';
  ruleDraft = '';

  // Swarm & Runs state
  readonly selectedSwarmIds = signal<string[]>([...ANALYSIS_SPECIALIST_IDS]);
  swarmProvider = 'antigravity';
  swarmModel = 'gemini-4-hydrogen';
  swarmEffort = 'high';
  swarmPrompt = '';
  swarmKeepWorktree = true;
  readonly launchingSwarm = signal<boolean>(false);

  readonly runs = signal<SubagentRunRecord[]>([]);
  readonly loadingRuns = signal<boolean>(false);
  readonly runFilter = signal<RunFilter>('all');
  readonly cancelingRunId = signal<string>('');
  readonly loadingDiffRunId = signal<string>('');
  readonly mergingRunId = signal<string>('');
  readonly cleaningRunId = signal<string>('');
  readonly activeDiff = signal<SubagentWorktreeDiff | null>(null);
  readonly mergeStrategies = signal<Record<string, SubagentMergeStrategy>>({});
  readonly mergeResults = signal<Record<string, SubagentMergeResult>>({});
  readonly expandedOutputs = signal<Set<string>>(new Set());
  readonly nowTick = signal<number>(Date.now());

  // Computed views
  readonly catalogCategories = computed<SubagentCategoryMeta[]>(() => {
    const raw = this.rawCatalogCategories();
    if (raw.length > 0) {
      return raw.map((c) => resolveSubagentCategoryMeta(c));
    }
    return [...SUBAGENT_CATEGORY_META];
  });

  readonly installedIdSet = computed<Set<string>>(() => {
    const ids = new Set<string>();
    for (const a of this.workspaceAgents()) {
      const id = (a.spec?.id || this.stripMd(a.name)).toLowerCase();
      if (id) ids.add(id);
    }
    return ids;
  });

  readonly filteredCatalog = computed<SubagentTemplate[]>(() => {
    const cat = this.catalogCategory();
    const q = this.catalogSearch().trim().toLowerCase();
    return this.catalogTemplates().filter((tpl) => {
      if (cat !== 'all' && tpl.category !== cat) return false;
      if (q) {
        const hay = `${tpl.id} ${tpl.title} ${tpl.description} ${tpl.category} ${tpl.tags.join(' ')}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  });

  readonly filteredInstalledAgents = computed<SubagentAgentFile[]>(() => {
    const q = this.editorSearch().trim().toLowerCase();
    return this.workspaceAgents().filter((a) => {
      if (!q) return true;
      const spec = a.spec;
      const hay = `${a.name} ${spec?.id ?? ''} ${spec?.title ?? ''} ${spec?.category ?? ''} ${(spec?.tags ?? []).join(' ')}`.toLowerCase();
      return hay.includes(q);
    });
  });

  readonly swarmCandidates = computed<SwarmCandidate[]>(() => {
    const byId = new Map<string, SwarmCandidate>();
    for (const a of this.workspaceAgents()) {
      const spec = a.spec;
      const id = spec?.id || this.stripMd(a.name);
      if (!id) continue;
      byId.set(id, {
        id,
        title: spec?.title || id,
        description: spec?.description || '',
        category: spec?.category || 'engineering',
        icon: spec?.icon || 'smart_toy',
        access: spec?.access || 'read-only',
        model: spec?.model || '',
        effort: spec?.effort || '',
        defaultPrompt: spec?.defaultPrompt || '',
        worktree: Boolean(spec?.worktree || spec?.access === 'worktree-write'),
        installed: true,
      });
    }
    for (const tpl of this.catalogTemplates()) {
      if (byId.has(tpl.id)) continue;
      byId.set(tpl.id, {
        id: tpl.id,
        title: tpl.title,
        description: tpl.description,
        category: tpl.category,
        icon: tpl.icon || 'smart_toy',
        access: tpl.spec.access || 'read-only',
        model: tpl.spec.model || '',
        effort: tpl.spec.effort || '',
        defaultPrompt: tpl.spec.defaultPrompt || '',
        worktree: Boolean(tpl.spec.worktree || tpl.spec.access === 'worktree-write'),
        installed: false,
      });
    }
    return Array.from(byId.values());
  });

  readonly activeRunsCount = computed<number>(
    () => this.runs().filter((r) => r.status === 'RUNNING' || r.status === 'QUEUED').length,
  );

  readonly completedRunsCount = computed<number>(
    () => this.runs().filter((r) => r.status === 'COMPLETED').length,
  );

  readonly failedRunsCount = computed<number>(
    () => this.runs().filter((r) => r.status === 'FAILED' || r.status === 'CANCELED').length,
  );

  readonly worktreeRunsCount = computed<number>(
    () => this.runs().filter((r) => Boolean(r.usingWorktree && !r.worktreeCleaned)).length,
  );

  readonly hasActiveRuns = computed<boolean>(() => this.activeRunsCount() > 0);

  readonly filteredRuns = computed<SubagentRunRecord[]>(() => {
    const filter = this.runFilter();
    return this.runs().filter((r) => {
      switch (filter) {
        case 'active':
          return r.status === 'RUNNING' || r.status === 'QUEUED';
        case 'completed':
          return r.status === 'COMPLETED';
        case 'failed':
          return r.status === 'FAILED' || r.status === 'CANCELED';
        case 'worktree':
          return Boolean(r.usingWorktree && !r.worktreeCleaned);
        default:
          return true;
      }
    });
  });

  readonly tabOptions = computed<readonly ZSegmentOption[]>(() => {
    const active = this.activeRunsCount();
    return [
      {
        value: 'catalog',
        label: `Spezialisten-Katalog (${this.catalogTemplates().length || 12})`,
      },
      {
        value: 'editor',
        label: `Konfigurator (${this.workspaceAgents().length})`,
      },
      {
        value: 'swarm',
        label: active > 0 ? `Parallel-Swarm & Läufe (${active} aktiv)` : 'Parallel-Swarm & Läufe',
      },
    ];
  });

  readonly parsedDiffLines = computed<DiffLineItem[]>(() => {
    const raw = this.activeDiff()?.diff ?? '';
    if (!raw.trim()) return [];
    const lines = raw.replace(/\r\n/g, '\n').split('\n');
    if (lines.length > 0 && lines[lines.length - 1] === '') {
      lines.pop();
    }
    return lines.map((text, idx) => {
      let kind: DiffLineItem['kind'] = 'ctx';
      if (text.startsWith('@@')) {
        kind = 'hunk';
      } else if (
        text.startsWith('diff --git') ||
        text.startsWith('index ') ||
        text.startsWith('--- ') ||
        text.startsWith('+++ ') ||
        text.startsWith('new file mode') ||
        text.startsWith('deleted file mode')
      ) {
        kind = 'meta';
      } else if (text.startsWith('+')) {
        kind = 'add';
      } else if (text.startsWith('-')) {
        kind = 'del';
      }
      return { index: idx + 1, text, kind };
    });
  });

  private lastWorkspaceId: string | null = null;
  private workspaceLoadSeq = 0;
  private runsRefreshInFlight = false;
  private runsPollTimer: ReturnType<typeof setInterval> | null = null;
  private clockTimer: ReturnType<typeof setInterval> | null = null;
  private eventRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSeenEventId = '';
  private pendingAgentQueryId = '';

  private readonly onVisibilityChange = (): void => {
    if (typeof document === 'undefined') return;
    if (document.hidden) {
      this.stopLiveTimers();
    } else {
      this.nowTick.set(Date.now());
      if (this.hasActiveRuns()) {
        void this.refreshRuns(false);
        this.startLiveTimers();
      }
    }
  };

  constructor() {
    this.applySpecToForm(emptySpec(), true);
    void this.loadCatalog();

    // React to ?tab= and ?agent= query parameters
    const qpSub = this.route.queryParamMap.subscribe((params) => {
      const tabParam = (params.get('tab') ?? '').trim().toLowerCase();
      if (tabParam === 'catalog' || tabParam === 'editor' || tabParam === 'swarm') {
        this.activeTab.set(tabParam);
      }
      const agentParam = (params.get('agent') ?? '').trim();
      if (agentParam) {
        this.pendingAgentQueryId = agentParam;
        this.tryOpenPendingAgentQuery();
      }
    });

    // Reload workspace agents/rules/runs on workspace change
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.lastSeenEventId = '';
      if (this.eventRefreshTimer) {
        clearTimeout(this.eventRefreshTimer);
        this.eventRefreshTimer = null;
      }
      untracked(() => {
        this.selectedLayerId.set('');
        this.activeDiff.set(null);
        this.mergeResults.set({});
        if (wsId) {
          void this.loadWorkspaceData(wsId, '');
        } else {
          this.workspaceAgents.set([]);
          this.runs.set([]);
          this.availableRuleFiles.set([]);
        }
      });
    });

    // Start/stop auto-refresh timer whenever active runs count changes
    effect(() => {
      const active = this.hasActiveRuns();
      untracked(() => {
        if (active && (typeof document === 'undefined' || !document.hidden)) {
          this.startLiveTimers();
        } else {
          this.stopLiveTimers();
        }
      });
    });

    // Reactively refresh runs when terminal subagent bus events arrive (debounced)
    effect(() => {
      const events = this.state.activeEvents();
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (!wsId || events.length === 0) return;

      const latest = events[events.length - 1];
      if (!this.lastSeenEventId) {
        this.lastSeenEventId = latest.id;
        return;
      }
      if (latest.id === this.lastSeenEventId) return;

      const prevIdx = events.findIndex((e) => e.id === this.lastSeenEventId);
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      const shouldRefresh = fresh.some((ev) => this.isSubagentLifecycleEvent(ev));
      if (shouldRefresh) {
        untracked(() => this.scheduleDebouncedRunsRefresh(wsId));
      }
    });

    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
    }

    this.destroyRef.onDestroy(() => {
      qpSub.unsubscribe();
      this.stopLiveTimers();
      if (this.eventRefreshTimer) {
        clearTimeout(this.eventRefreshTimer);
        this.eventRefreshTimer = null;
      }
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', this.onVisibilityChange);
      }
    });
  }

  private isSubagentLifecycleEvent(ev: BusEvent): boolean {
    const isSubagent = Boolean(ev.subagent) || (ev.agentName ?? '').startsWith('subagent:');
    if (!isSubagent && ev.type !== 'task' && ev.type !== 'error') {
      return false;
    }
    return ev.type === 'task' || ev.type === 'error' || ev.type === 'handoff';
  }

  private scheduleDebouncedRunsRefresh(workspaceId: string): void {
    if (this.eventRefreshTimer) {
      clearTimeout(this.eventRefreshTimer);
    }
    this.eventRefreshTimer = setTimeout(() => {
      this.eventRefreshTimer = null;
      if (this.state.selectedWorkspaceIdResolved() === workspaceId) {
        void this.refreshRuns(false);
      }
    }, 550);
  }

  private startLiveTimers(): void {
    if (!this.clockTimer) {
      this.clockTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.hasActiveRuns()) {
          this.nowTick.set(Date.now());
        }
      }, 1000);
    }
    if (!this.runsPollTimer) {
      this.runsPollTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.hasActiveRuns() && !this.runsRefreshInFlight) {
          void this.refreshRuns(false);
        }
      }, 3000);
    }
  }

  private stopLiveTimers(): void {
    if (this.clockTimer) {
      clearInterval(this.clockTimer);
      this.clockTimer = null;
    }
    if (this.runsPollTimer) {
      clearInterval(this.runsPollTimer);
      this.runsPollTimer = null;
    }
  }

  setActiveTab(tab: string): void {
    if (tab !== 'catalog' && tab !== 'editor' && tab !== 'swarm') return;
    this.activeTab.set(tab);
    void this.router.navigate([], {
      relativeTo: this.route,
      queryParams: { tab },
      queryParamsHandling: 'merge',
      replaceUrl: true,
    });
    if (tab === 'swarm') {
      void this.refreshRuns(false);
    }
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    const ws = this.state.selectedWorkspace();
    if (ws) {
      void this.loadWorkspaceData(ws.id, layerId);
    }
  }

  async reloadAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    await Promise.all([
      this.loadCatalog(),
      ws ? this.loadWorkspaceData(ws.id, this.selectedLayerId()) : Promise.resolve(),
    ]);
  }

  async loadCatalog(): Promise<void> {
    this.loadingCatalog.set(true);
    try {
      const res = await this.subagentsApi.getCatalog();
      this.catalogTemplates.set(res.templates ?? []);
      this.rawCatalogCategories.set(res.categories ?? []);
    } catch (err) {
      this.toast.error(extractError(err, 'Spezialisten-Katalog konnte nicht geladen werden.'));
    } finally {
      this.loadingCatalog.set(false);
    }
  }

  async loadWorkspaceData(workspaceId: string, layerId: string): Promise<void> {
    const seq = ++this.workspaceLoadSeq;
    this.loadingWorkspace.set(true);
    try {
      const [agentsRes, runsRes, rulesRes] = await Promise.all([
        this.subagentsApi.listWorkspaceAgents(workspaceId, layerId).catch(() => ({ agents: [] as SubagentAgentFile[] })),
        this.subagentsApi.listRuns(workspaceId).catch(() => ({ runs: [] as SubagentRunRecord[] })),
        this.api.listRuleFiles(workspaceId).catch(() => ({ rules: [] as RuleFile[] })),
      ]);
      if (seq !== this.workspaceLoadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      const list = agentsRes.agents ?? [];
      this.workspaceAgents.set(list);
      this.runs.set(runsRes.runs ?? []);
      this.availableRuleFiles.set(rulesRes.rules ?? []);

      if (this.pendingAgentQueryId) {
        this.tryOpenPendingAgentQuery();
      } else if (!this.isNewDraft()) {
        const curId = this.selectedEditorAgentId();
        const found = list.find((a) => (a.spec?.id || this.stripMd(a.name)) === curId);
        if (found) {
          this.selectInstalledAgent(found);
        } else if (list.length > 0) {
          this.selectInstalledAgent(list[0]);
        } else {
          this.startNewSubagent();
        }
      } else if (!this.formId && list.length > 0) {
        this.selectInstalledAgent(list[0]);
      }
    } finally {
      if (seq === this.workspaceLoadSeq) {
        this.loadingWorkspace.set(false);
      }
    }
  }

  private tryOpenPendingAgentQuery(): void {
    const wanted = normalizeSlug(this.pendingAgentQueryId);
    if (!wanted) return;
    const found = this.workspaceAgents().find(
      (a) => normalizeSlug(a.spec?.id || a.name) === wanted,
    );
    if (found) {
      this.selectInstalledAgent(found);
      this.activeTab.set('editor');
      this.pendingAgentQueryId = '';
      return;
    }
    const tpl = this.catalogTemplates().find((t) => normalizeSlug(t.id) === wanted);
    if (tpl) {
      this.configureFromTemplate(tpl);
      this.pendingAgentQueryId = '';
    }
  }

  // --- Tab 1: Catalog Actions ---

  isTemplateInstalled(id: string): boolean {
    return this.installedIdSet().has(id.toLowerCase());
  }

  categoryCount(catId: string): number {
    return this.catalogTemplates().filter((t) => t.category === catId).length;
  }

  categoryLabel(catId: string): string {
    return resolveSubagentCategoryMeta(catId).label;
  }

  resetCatalogFilters(): void {
    this.catalogCategory.set('all');
    this.catalogSearch.set('');
  }

  async installSingleTemplate(tpl: SubagentTemplate): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingTemplateId.set(tpl.id);
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateId: tpl.id,
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      this.toast.success(`Spezialist „${tpl.title}“ installiert.`);
    } catch (err) {
      this.toast.error(extractError(err, `Installation von „${tpl.title}“ fehlgeschlagen.`));
    } finally {
      this.installingTemplateId.set('');
    }
  }

  async installAnalysisSpecialists(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingBulk.set('analysis');
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateIds: [...ANALYSIS_SPECIALIST_IDS],
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      const count = res.installed?.length ?? 0;
      if (count > 0) {
        this.toast.success(`${count} Analyse-Spezialist(en) installiert (Security, Qualität, Performance, UI/UX, API).`);
      } else {
        this.toast.info('Alle 5 Analyse-Spezialisten sind bereits installiert.');
      }
    } catch (err) {
      this.toast.error(extractError(err, 'Analyse-Spezialisten konnten nicht installiert werden.'));
    } finally {
      this.installingBulk.set('');
    }
  }

  async installAllTemplates(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.installingBulk.set('all');
    try {
      const res = await this.subagentsApi.installTemplates(ws.id, {
        templateId: 'all',
        overwrite: false,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      const count = res.installed?.length ?? 0;
      if (count > 0) {
        this.toast.success(`${count} Spezialist(en) aus dem Katalog installiert.`);
      } else {
        this.toast.info('Alle 12 Spezialisten aus dem Katalog sind bereits installiert.');
      }
    } catch (err) {
      this.toast.error(extractError(err, 'Katalog-Installation fehlgeschlagen.'));
    } finally {
      this.installingBulk.set('');
    }
  }

  openAgentInEditor(id: string): void {
    const found = this.workspaceAgents().find(
      (a) => normalizeSlug(a.spec?.id || a.name) === normalizeSlug(id),
    );
    if (found) {
      this.selectInstalledAgent(found);
      this.setActiveTab('editor');
    } else {
      const tpl = this.catalogTemplates().find((t) => t.id === id);
      if (tpl) {
        this.configureFromTemplate(tpl);
      }
    }
  }

  configureFromTemplate(tpl: SubagentTemplate): void {
    const installed = this.workspaceAgents().find(
      (a) => normalizeSlug(a.spec?.id || a.name) === normalizeSlug(tpl.id),
    );
    if (installed) {
      this.selectInstalledAgent(installed);
    } else {
      this.applySpecToForm({ ...tpl.spec, id: tpl.id }, true);
    }
    this.setActiveTab('editor');
  }

  async quickLaunchTemplate(tpl: SubagentTemplate): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.quickLaunchingId.set(tpl.id);
    try {
      const layerId = this.selectedLayerId() || undefined;
      if (!this.isTemplateInstalled(tpl.id)) {
        const inst = await this.subagentsApi.installTemplates(ws.id, {
          templateId: tpl.id,
          overwrite: false,
          layerId,
        });
        this.workspaceAgents.set(inst.agents ?? []);
      }
      const installedSpec = this.workspaceAgents().find(
        (a) => normalizeSlug(a.spec?.id || a.name) === normalizeSlug(tpl.id),
      )?.spec;
      const spec = installedSpec ?? tpl.spec;
      const prompt =
        (spec.defaultPrompt || tpl.spec.defaultPrompt || '').trim() ||
        `Führe deine Analyse bzw. Aufgabe als ${tpl.title} für diesen Workspace aus.`;

      const res = await this.subagentsApi.spawnSubagent(ws.id, {
        subagent: tpl.id,
        prompt,
        layerId,
        provider: spec.provider || undefined,
        model: spec.model || undefined,
        effort: spec.effort || undefined,
        access: spec.access || undefined,
        useWorktree: spec.access === 'worktree-write' || Boolean(spec.worktree),
        keepWorktree: spec.access !== 'read-only',
      });
      this.runs.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`${tpl.title} gestartet (${res.run.id}).`);
      this.setActiveTab('swarm');
    } catch (err) {
      this.toast.error(extractError(err, `Start von „${tpl.title}“ fehlgeschlagen.`));
    } finally {
      this.quickLaunchingId.set('');
    }
  }

  // --- Tab 2: Configurator / Editor Actions ---

  startNewSubagent(): void {
    this.selectedEditorAgentId.set('');
    this.applySpecToForm(emptySpec(), true);
  }

  selectInstalledAgent(agent: SubagentAgentFile): void {
    const id = agent.spec?.id || this.stripMd(agent.name);
    this.selectedEditorAgentId.set(id);
    const spec: SubagentSpecConfig = agent.spec
      ? { ...agent.spec, id }
      : {
          ...emptySpec(),
          id,
          name: agent.name,
          title: id,
          body: agent.content,
        };
    this.applySpecToForm(spec, false);
  }

  private applySpecToForm(spec: SubagentSpecConfig, isNew: boolean): void {
    this.isNewDraft.set(isNew);
    this.formId = spec.id || '';
    this.formTitle = spec.title || '';
    this.formCategory = spec.category || 'quality';
    this.formIcon = spec.icon || 'smart_toy';
    this.formDescription = spec.description || '';
    this.formTagsInput = (spec.tags ?? []).join(', ');
    this.formAccess = spec.access || 'read-only';
    this.formWorktree =
      this.formAccess === 'read-only'
        ? false
        : Boolean(spec.worktree ?? this.formAccess === 'worktree-write');
    this.formTier = spec.tier || 'reviewer';
    this.formProvider = spec.provider || '';
    this.formModel = spec.model || '';
    this.formEffort = spec.effort || '';
    this.formTimeoutSec = spec.timeoutSec && spec.timeoutSec > 0 ? spec.timeoutSec : 420;
    this.formMaxTokens = spec.maxTokens && spec.maxTokens >= 0 ? spec.maxTokens : 100000;
    this.formEscalateOnRetry = Boolean(spec.escalateOnRetry);
    this.formDefaultPrompt = spec.defaultPrompt || '';
    this.formBody = spec.body || '';
    this.formBuiltin = Boolean(spec.builtin);
    this.formMcpTools.set([...(spec.allowedMcpTools ?? [])]);
    this.formRules.set([...(spec.rules ?? [])]);
    this.mcpToolDraft = '';
    this.ruleDraft = '';
  }

  private buildSpecFromForm(): SubagentSpecConfig {
    const id = normalizeSlug(this.formId || this.formTitle);
    const tags = this.formTagsInput
      .split(',')
      .map((t) => t.trim())
      .filter((t) => t.length > 0);
    return {
      id,
      name: id ? `${id}.md` : '',
      title: this.formTitle.trim() || id,
      description: this.formDescription.trim(),
      category: this.formCategory,
      icon: this.formIcon.trim() || 'smart_toy',
      tags,
      tier: this.formTier,
      access: this.formAccess,
      worktree: this.formAccess === 'read-only' ? false : this.formWorktree,
      provider: this.formProvider.trim(),
      model: this.formModel.trim(),
      effort: this.formEffort.trim(),
      rules: [...this.formRules()],
      allowedMcpTools: [...this.formMcpTools()],
      maxTokens: Number(this.formMaxTokens) || 0,
      timeoutSec: Number(this.formTimeoutSec) || 420,
      escalateOnRetry: this.formEscalateOnRetry,
      defaultPrompt: this.formDefaultPrompt.trim(),
      body: this.formBody,
    };
  }

  onEditorAccessChange(access: string): void {
    this.formAccess = access;
    if (access === 'read-only') {
      this.formWorktree = false;
    } else if (access === 'worktree-write') {
      this.formWorktree = true;
    }
  }

  applyEditorModelPreset(provider: string, model: string, effort: string): void {
    this.formProvider = provider;
    this.formModel = model;
    this.formEffort = effort;
  }

  addMcpToolDraft(): void {
    const parts = this.mcpToolDraft
      .split(',')
      .map((p) => p.trim())
      .filter((p) => p.length > 0);
    if (parts.length === 0) return;
    this.formMcpTools.update((list) => {
      const next = [...list];
      for (const p of parts) {
        if (!next.includes(p)) next.push(p);
      }
      return next;
    });
    this.mcpToolDraft = '';
  }

  removeMcpTool(tool: string): void {
    this.formMcpTools.update((list) => list.filter((t) => t !== tool));
  }

  applyMcpToolPreset(tools: readonly string[]): void {
    this.formMcpTools.update((list) => {
      const next = [...list];
      for (const t of tools) {
        if (!next.includes(t)) next.push(t);
      }
      return next;
    });
  }

  addRuleDraft(): void {
    const parts = this.ruleDraft
      .split(',')
      .map((p) => p.trim())
      .filter((p) => p.length > 0);
    if (parts.length === 0) return;
    for (const p of parts) {
      this.addRule(p);
    }
    this.ruleDraft = '';
  }

  addRule(ruleName: string): void {
    const trimmed = ruleName.trim();
    if (!trimmed) return;
    this.formRules.update((list) => (list.includes(trimmed) ? list : [...list, trimmed]));
  }

  removeRule(ruleName: string): void {
    this.formRules.update((list) => list.filter((r) => r !== ruleName));
  }

  async saveCurrentSpec(): Promise<SubagentSpecConfig | null> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return null;
    const spec = this.buildSpecFromForm();
    if (!spec.id) {
      this.toast.error('Bitte eine gültige Subagent-ID eingeben (z. B. security-auditor).');
      return null;
    }

    this.savingSpec.set(true);
    try {
      const res = await this.subagentsApi.saveSubagentSpec(ws.id, spec.id, {
        ...spec,
        layerId: this.selectedLayerId() || undefined,
      });
      this.workspaceAgents.set(res.agents ?? []);
      this.selectedEditorAgentId.set(res.spec.id);
      this.applySpecToForm(res.spec, false);
      this.toast.success(`Subagent „${res.spec.id}“ gespeichert (.agent/agents/${res.spec.id}.md).`);
      return res.spec;
    } catch (err) {
      this.toast.error(extractError(err, 'Subagent-Spezifikation konnte nicht gespeichert werden.'));
      return null;
    } finally {
      this.savingSpec.set(false);
    }
  }

  onEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      if (!this.savingSpec()) {
        void this.saveCurrentSpec();
      }
    }
  }

  onSwarmPromptKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (!this.launchingSwarm() && this.selectedSwarmIds().length > 0) {
        void this.launchSwarm();
      }
    }
  }

  duplicateCurrentSpec(): void {
    const spec = this.buildSpecFromForm();
    const baseId = spec.id || 'custom-subagent';
    let copyId = `${baseId}-copy`;
    let n = 2;
    while (this.installedIdSet().has(copyId)) {
      copyId = `${baseId}-copy-${n++}`;
    }
    this.selectedEditorAgentId.set('');
    this.applySpecToForm(
      {
        ...spec,
        id: copyId,
        name: `${copyId}.md`,
        title: spec.title ? `${spec.title} (Kopie)` : copyId,
        builtin: false,
      },
      true,
    );
    this.toast.info(`Kopie „${copyId}“ vorbereitet — zum Übernehmen speichern.`);
  }

  async deleteCurrentSpec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const id = this.selectedEditorAgentId();
    if (!ws || !id || this.deletingSpec()) return;

    const label = this.formTitle.trim() ? `${this.formTitle.trim()} (${id})` : id;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Subagent „${label}“ löschen?`,
        body: `Die Spezialisten-Datei .agent/agents/${id}.md wird dauerhaft aus dem Workspace entfernt. Dies lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingSpec.set(true);
    try {
      const res = await this.subagentsApi.deleteSubagent(
        ws.id,
        id,
        this.selectedLayerId() || undefined,
      );
      const list = res.agents ?? [];
      this.workspaceAgents.set(list);
      this.toast.show(`Subagent „${id}“ gelöscht.`, { status: 'warning' });
      if (list.length > 0) {
        this.selectInstalledAgent(list[0]);
      } else {
        this.startNewSubagent();
      }
    } catch (err) {
      this.toast.error(extractError(err, `Subagent „${id}“ konnte nicht gelöscht werden.`));
    } finally {
      this.deletingSpec.set(false);
    }
  }

  async testCurrentSpec(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.testingSpec.set(true);
    try {
      const saved = await this.saveCurrentSpec();
      if (!saved) return;
      const prompt =
        (saved.defaultPrompt || '').trim() ||
        `Führe deine konfigurierte Aufgabe als ${saved.title || saved.id} für diesen Workspace aus.`;
      const res = await this.subagentsApi.spawnSubagent(ws.id, {
        subagent: saved.id,
        prompt,
        layerId: this.selectedLayerId() || undefined,
        provider: saved.provider || undefined,
        model: saved.model || undefined,
        effort: saved.effort || undefined,
        access: saved.access || undefined,
        useWorktree: saved.access === 'worktree-write' || Boolean(saved.worktree),
        keepWorktree: saved.access !== 'read-only',
      });
      this.runs.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`Testlauf für „${saved.id}“ gestartet (${res.run.id}).`);
      this.setActiveTab('swarm');
    } catch (err) {
      this.toast.error(extractError(err, 'Subagent konnte nicht gestartet werden.'));
    } finally {
      this.testingSpec.set(false);
    }
  }

  // --- Tab 3: Parallel Swarm & Live Runs ---

  selectSwarmPreset(preset: 'full-audit' | 'quality-tests' | 'installed'): void {
    if (preset === 'full-audit') {
      this.selectedSwarmIds.set([...ANALYSIS_SPECIALIST_IDS]);
    } else if (preset === 'quality-tests') {
      this.selectedSwarmIds.set([...QUALITY_TEST_IDS]);
    } else {
      const ids = this.workspaceAgents()
        .map((a) => a.spec?.id || this.stripMd(a.name))
        .filter((id) => id.length > 0)
        .slice(0, MAX_PARALLEL_SWARM);
      this.selectedSwarmIds.set(ids);
    }
  }

  toggleSwarmSelection(id: string, checked: boolean): void {
    this.selectedSwarmIds.update((list) => {
      if (checked) {
        if (list.includes(id)) return list;
        if (list.length >= MAX_PARALLEL_SWARM) {
          this.toast.show(`Maximal ${MAX_PARALLEL_SWARM} parallele Subagents gleichzeitig wählbar.`, {
            status: 'warning',
          });
          return list;
        }
        return [...list, id];
      }
      return list.filter((x) => x !== id);
    });
  }

  applySwarmModelPreset(provider: string, model: string, effort: string): void {
    this.swarmProvider = provider;
    this.swarmModel = model;
    this.swarmEffort = effort;
  }

  async launchSwarm(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const selectedIds = this.selectedSwarmIds();
    if (!ws || selectedIds.length === 0 || this.launchingSwarm()) return;

    this.launchingSwarm.set(true);
    try {
      const layerId = this.selectedLayerId() || undefined;
      const candMap = new Map(this.swarmCandidates().map((c) => [c.id, c]));

      // Auto-install any selected catalog specialists that aren't installed yet
      const missingCatalogIds = selectedIds.filter(
        (id) => !this.isTemplateInstalled(id) && this.catalogTemplates().some((t) => t.id === id),
      );
      if (missingCatalogIds.length > 0) {
        const inst = await this.subagentsApi.installTemplates(ws.id, {
          templateIds: missingCatalogIds,
          overwrite: false,
          layerId,
        });
        this.workspaceAgents.set(inst.agents ?? []);
      }

      const sharedGoal = this.swarmPrompt.trim();
      const providerOverride = this.swarmProvider.trim() || undefined;
      const modelOverride = this.swarmModel.trim() || undefined;
      const effortOverride = this.swarmEffort.trim() || undefined;

      const results = await Promise.allSettled(
        selectedIds.map((id) => {
          const cand = candMap.get(id);
          const defaultPrompt =
            cand?.defaultPrompt ||
            `Führe deine Analyse bzw. Aufgabe als ${cand?.title || id} für diesen Workspace aus.`;
          const prompt = sharedGoal
            ? `${sharedGoal}\n\nSpezialisten-Fokus (${cand?.title || id}):\n${defaultPrompt}`
            : defaultPrompt;
          const isReadOnly = (cand?.access ?? 'read-only') === 'read-only';

          return this.subagentsApi.spawnSubagent(ws.id, {
            subagent: id,
            prompt,
            layerId,
            provider: providerOverride,
            model: modelOverride,
            effort: effortOverride,
            useWorktree: !isReadOnly && Boolean(cand?.worktree),
            keepWorktree: !isReadOnly && this.swarmKeepWorktree,
          });
        }),
      );

      const startedRuns: SubagentRunRecord[] = [];
      const errors: string[] = [];
      for (const r of results) {
        if (r.status === 'fulfilled') {
          startedRuns.push(r.value.run);
        } else {
          errors.push(extractError(r.reason, 'Start fehlgeschlagen'));
        }
      }

      if (startedRuns.length > 0) {
        const startedIds = new Set(startedRuns.map((r) => r.id));
        this.runs.update((list) => [...startedRuns, ...list.filter((r) => !startedIds.has(r.id))]);
        this.toast.success(
          `${startedRuns.length} Subagent(s) parallel gestartet${modelOverride ? ` (${modelOverride}${effortOverride ? ' · ' + effortOverride : ''})` : ''}.`,
        );
      }
      if (errors.length > 0) {
        this.toast.error(`${errors.length} Start(s) fehlgeschlagen: ${errors[0]}`);
      }
    } catch (err) {
      this.toast.error(extractError(err, 'Swarm konnte nicht gestartet werden.'));
    } finally {
      this.launchingSwarm.set(false);
    }
  }

  async refreshRuns(showSpinner = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!showSpinner && this.runsRefreshInFlight) return;
    this.runsRefreshInFlight = true;
    if (showSpinner) this.loadingRuns.set(true);
    try {
      const res = await this.subagentsApi.listRuns(ws.id);
      if (this.state.selectedWorkspaceIdResolved() === ws.id) {
        this.runs.set(res.runs ?? []);
      }
    } catch {
      if (showSpinner) {
        this.toast.error('Subagent-Läufe konnten nicht aktualisiert werden.');
      }
    } finally {
      this.runsRefreshInFlight = false;
      if (showSpinner) this.loadingRuns.set(false);
    }
  }

  async cancelRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.cancelingRunId.set(runId);
    try {
      const res = await this.subagentsApi.cancelRun(ws.id, runId);
      this.runs.update((list) => list.map((r) => (r.id === runId ? res.run : r)));
      this.toast.show(`Subagent ${runId} abgebrochen.`, { status: 'warning' });
    } catch (err) {
      this.toast.error(extractError(err, `Subagent ${runId} konnte nicht abgebrochen werden.`));
    } finally {
      this.cancelingRunId.set('');
    }
  }

  async openWorktreeDiff(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.loadingDiffRunId.set(runId);
    try {
      const diff = await this.subagentsApi.diffRunWorktree(ws.id, runId);
      this.activeDiff.set(diff);
    } catch (err) {
      this.toast.error(extractError(err, 'Worktree-Diff konnte nicht geladen werden.'));
    } finally {
      this.loadingDiffRunId.set('');
    }
  }

  closeDiffPanel(): void {
    this.activeDiff.set(null);
  }

  getMergeStrategy(runId: string): SubagentMergeStrategy {
    return this.mergeStrategies()[runId] ?? 'no-ff';
  }

  setMergeStrategy(runId: string, strategy: string): void {
    const normalized: SubagentMergeStrategy =
      strategy === 'squash' || strategy === 'ff-only' || strategy === 'cherry-pick' || strategy === 'merge'
        ? strategy
        : 'no-ff';
    this.mergeStrategies.update((map) => ({ ...map, [runId]: normalized }));
  }

  async mergeWorktree(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const strategy = this.getMergeStrategy(runId);
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Worktree von ${runId} in Main mergen?`,
        body: `Die Änderungen des Subagent-Worktrees werden per „${strategy}“ in den Hauptbranch gemergt.`,
        confirmLabel: 'Mergen',
        cancelLabel: 'Abbrechen',
      }),
    );
    if (!confirmed) return;
    this.mergingRunId.set(runId);
    try {
      const result = await this.subagentsApi.mergeRunWorktree(ws.id, runId, strategy);
      this.mergeResults.update((map) => ({ ...map, [runId]: result }));
      this.toast.success(
        result.message ||
          `Worktree erfolgreich in ${result.targetBranch} gemergt (${result.strategy}).`,
      );
      await this.refreshRuns(false);
    } catch (err) {
      this.toast.error(extractError(err, 'Merge des Worktrees fehlgeschlagen.'));
    } finally {
      this.mergingRunId.set('');
    }
  }

  async cleanupWorktree(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Worktree von ${runId} aufräumen?`,
        body: 'Das Worktree-Verzeichnis wird gelöscht. Nicht gemergte Änderungen gehen dabei unwiderruflich verloren.',
        confirmLabel: 'Aufräumen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
    this.cleaningRunId.set(runId);
    try {
      const res = await this.subagentsApi.cleanupRunWorktree(ws.id, runId);
      if (res.run) {
        this.runs.update((list) => list.map((r) => (r.id === runId ? res.run! : r)));
      } else {
        await this.refreshRuns(false);
      }
      if (this.activeDiff()?.runId === runId) {
        this.activeDiff.set(null);
      }
      this.toast.success(`Worktree für ${runId} aufgeräumt.`);
    } catch (err) {
      this.toast.error(extractError(err, 'Worktree konnte nicht aufgeräumt werden.'));
    } finally {
      this.cleaningRunId.set('');
    }
  }

  toggleOutputExpanded(runId: string): void {
    this.expandedOutputs.update((prev) => {
      const next = new Set(prev);
      if (next.has(runId)) {
        next.delete(runId);
      } else {
        next.add(runId);
      }
      return next;
    });
  }

  // --- Formatting & Badges ---

  stripMd(name: string): string {
    return (name ?? '').replace(/\.md$/i, '');
  }

  accessBadgeStatus(access?: string): ZBadgeStatus {
    switch ((access ?? '').toLowerCase()) {
      case 'read-only':
        return 'warning';
      case 'worktree-write':
        return 'success';
      case 'workspace-write':
        return 'info';
      default:
        return 'neutral';
    }
  }

  modelBadgeStatus(model?: string): ZBadgeStatus {
    const m = (model ?? '').toLowerCase();
    if (m.includes('hydrogen')) return 'success';
    if (m.includes('neon')) return 'info';
    if (m.includes('opus') || m.includes('carbon')) return 'warning';
    return 'neutral';
  }

  formatModelEffort(model?: string, effort?: string): string {
    if (model && effort) return `${model} · ${effort}`;
    if (model) return model;
    if (effort) return `Auto · ${effort}`;
    return 'Auto';
  }

  runStatusBadge(status: SubagentRunRecord['status']): ZBadgeStatus {
    switch (status) {
      case 'COMPLETED':
        return 'success';
      case 'FAILED':
        return 'danger';
      case 'CANCELED':
        return 'warning';
      default:
        return 'info';
    }
  }

  runCardClass(status: SubagentRunRecord['status']): string {
    switch (status) {
      case 'RUNNING':
      case 'QUEUED':
        return 'sa-run-card--running';
      case 'COMPLETED':
        return 'sa-run-card--completed';
      case 'FAILED':
        return 'sa-run-card--failed';
      case 'CANCELED':
        return 'sa-run-card--canceled';
      default:
        return '';
    }
  }

  runElapsedSec(run: SubagentRunRecord): number {
    if ((run.status === 'RUNNING' || run.status === 'QUEUED') && (run.startedAt || run.createdAt)) {
      const ref = new Date(run.startedAt || run.createdAt).getTime();
      const diff = (this.nowTick() - ref) / 1000;
      if (!Number.isNaN(diff) && diff >= 0) return diff;
    }
    return run.runtimeSec ?? 0;
  }

  formatDuration(sec: number): string {
    const s = Math.max(0, Math.floor(sec || 0));
    if (s < 60) return `${s}\u00a0s`;
    const m = Math.floor(s / 60);
    const r = s % 60;
    return r > 0 ? `${m}\u00a0m\u00a0${r}\u00a0s` : `${m}\u00a0m`;
  }

  formatTime(ts: string): string {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts;
    return d.toLocaleTimeString('de-DE');
  }

  truncateText(text: string, max: number): string {
    const clean = (text ?? '').trim();
    if (clean.length <= max) return clean;
    return `${clean.slice(0, max)}…`;
  }
}
