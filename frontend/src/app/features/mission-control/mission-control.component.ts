import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { CdkMenuTrigger } from '@angular/cdk/menu';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTabGroup,
  ZTabPanel,
  ZToast,
  Z_MENU,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  AgentFile,
  BusEvent,
  ContextBreakdown,
  ContextOptions,
  ContextPressure,
  Job,
  ModelOption,
  SubagentRun,
  WorkflowTemplate,
} from '../../core/models';

@Component({
  selector: 'app-mission-control',
  imports: [
    FormsModule,
    RouterLink,
    CdkMenuTrigger,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZTabGroup,
    ZTabPanel,
    ZAlert,
    ZEmptyState,
    ZIcon,
    Z_MENU,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Mission Control"
      [sub]="state.selectedWorkspace() ? state.selectedWorkspace()!.name + ' — ' + state.selectedWorkspace()!.path : 'Multi-Agent-Orchestrierung & Live-Comms-Bus'"
    >
      @if (state.selectedWorkspace(); as ws) {
        @if (contextPressure(); as cp) {
          <a
            zBtn="ghost"
            size="sm"
            routerLink="/graph"
            [title]="cp.message"
          >
            <z-badge [status]="cp.level === 'critical' ? 'danger' : cp.level === 'warning' ? 'warning' : 'success'" [dot]="true">
              Kontext {{ cp.percentUsed }}&nbsp;%
            </z-badge>
          </a>
        }
        <button zBtn="primary" size="sm" type="button" (click)="triggerQuickAction('round')">
          <z-icon name="play_arrow" size="sm" />
          Runde starten
        </button>
        <button
          zBtn="danger"
          size="sm"
          type="button"
          [disabled]="ws.runtime.status !== 'RUNNING' && ws.runtime.queue.length === 0"
          (click)="stopKill(false)"
        >
          <z-icon name="stop_circle" size="sm" />
          Stop / Kill
        </button>
        <button
          zBtn="secondary"
          size="sm"
          type="button"
          aria-label="Weitere Mission-Control-Aktionen"
          [cdkMenuTriggerFor]="mcHeaderMenu"
        >
          <z-icon name="more_vert" size="sm" />
          Aktionen
        </button>
        <ng-template #mcHeaderMenu>
          <z-menu>
            <button zMenuItem icon="verified" (triggered)="triggerQuickAction('verifier')">
              Verifier prüfen
            </button>
            <button zMenuItem icon="summarize" [disabled]="creatingHandoff()" (triggered)="createQuickHandoff()">
              Handoff erstellen
            </button>
            <z-menu-separator />
            <a zMenuItem icon="groups" routerLink="/agents">
              Subagent-Studio &amp; Spezialisten
            </a>
            <a zMenuItem icon="add_circle" routerLink="/setup">
              Projekt &amp; Session
            </a>
            <z-menu-separator />
            <button
              zMenuItem
              icon="stop_circle"
              danger
              [disabled]="ws.runtime.status !== 'RUNNING' && ws.runtime.queue.length === 0"
              (triggered)="stopKill(true)"
            >
              Prozess &amp; Queue stoppen
            </button>
          </z-menu>
        </ng-template>
      } @else {
        <a zBtn="primary" size="sm" routerLink="/setup">
          <z-icon name="add_circle" size="sm" />
          Projekt &amp; Session
        </a>
        <a zBtn="secondary" size="sm" routerLink="/agents">
          <z-icon name="groups" size="sm" />
          Subagent-Studio &amp; Spezialisten
        </a>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Willkommen bei Zenit Ops">
        Richte dein erstes Projekt in 3 geführten Schritten ein — inkl. automatischer Git-Repo-Suche, generischem .agent/-Setup und fertiger Session-Vorlagen.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Geführte Einrichtung starten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;

      @if (ws.runtime.status === 'BLOCKED' && ws.runtime.blockReason) {
        <z-alert status="danger" title="Workspace pausiert (Budget-Wächter)">
          {{ ws.runtime.blockReason }}
        </z-alert>
      }

      @if (contextPressure()?.recommendHandoff) {
        <z-alert status="warning" [title]="'Kontext-Limit naht (' + contextPressure()!.percentUsed + ' %) — Handoff empfohlen'">
          <div class="z-cluster">
            <span>{{ contextPressure()!.message }}</span>
            <button zBtn="primary" size="sm" (click)="createQuickHandoff()" [disabled]="creatingHandoff()">
              Kontext jetzt als Handoff komprimieren
            </button>
            <a zBtn="secondary" size="sm" routerLink="/graph">Handoff-Hub öffnen</a>
          </div>
        </z-alert>
      }

      <div class="mc-layout-grid">
        <!-- Left column: Live Comms Stream + Master Chat -->
        <div class="z-stack">
          <z-panel title="Live-Comms-Stream">
            <div class="z-cluster" zPanelActions>
              <z-select size="sm">
                <select aria-label="Event-Typ filtern" [ngModel]="typeFilter()" (ngModelChange)="typeFilter.set($event)">
                  <option value="all">Alle Events</option>
                  <option value="chat">Chat</option>
                  <option value="task">Tasks</option>
                  <option value="tool_call">Tool-Calls</option>
                  <option value="handoff">Handoffs</option>
                  <option value="metric">Metriken</option>
                  <option value="error">Fehler</option>
                </select>
              </z-select>
              <input
                zInput
                size="sm"
                data-page-search
                aria-label="Event-Stream filtern"
                [ngModel]="searchQuery()"
                (ngModelChange)="searchQuery.set($event)"
                placeholder="Stream filtern..."
              />
              <button
                [zBtn]="followLive() ? 'secondary' : 'ghost'"
                size="sm"
                type="button"
                [attr.aria-pressed]="followLive()"
                (click)="toggleFollowLive()"
                title="Automatisches Mitscrollen bei neuen Events umschalten"
              >
                <z-icon [name]="followLive() ? 'vertical_align_bottom' : 'pause_circle'" size="sm" />
                Live folgen
              </button>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="exportSessionMarkdown()"
                title="Aktuellen Session-Stream als Markdown-Report exportieren"
              >
                <z-icon name="download" size="sm" />
                Markdown-Export
              </button>
            </div>

            <div class="mc-stream-wrap">
              <div #streamEl class="ops-stream" aria-live="polite" (scroll)="onStreamScroll()">
                @if (filteredEvents().length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Noch keine Events in diesem Workspace. Wähle unten eine Schnell-Vorlage oder sende eine Anweisung an den Master-Orchestrator.
                  </p>
                } @else {
                  @for (ev of filteredEvents(); track ev.id) {
                    <article class="ops-event" [class]="eventClass(ev)">
                      <div class="ops-event__head">
                        <div class="z-cluster">
                          <z-badge [status]="eventBadgeStatus(ev)">{{ ev.type }}</z-badge>
                          <span class="title-sm">{{ ev.agentName || 'master' }}</span>
                          <span class="caption z-muted z-mono">{{ ev.provider }}</span>
                        </div>
                        <span class="caption z-subtle z-mono">{{ formatTime(ev.timestamp) }}</span>
                      </div>
                      <p class="ops-event__body body-sm">{{ ev.message }}</p>
                    </article>
                  }
                }
              </div>

              @if ((streamScrolledUp() || !followLive()) && filteredEvents().length > 0) {
                <div class="mc-stream-jump-bar" role="status">
                  <div class="z-cluster">
                    <z-badge [status]="followLive() ? 'info' : 'warning'" [dot]="true">
                      {{ followLive() ? 'Live folgen aktiv' : 'Auto-Scroll pausiert' }}
                    </z-badge>
                    @if (pausedNewEvents() > 0) {
                      <span class="caption z-muted">{{ pausedNewEvents() }} neue Events</span>
                    }
                  </div>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="jumpToStreamBottom()"
                  >
                    <z-icon name="arrow_downward" size="sm" />
                    Zum Ende
                  </button>
                </div>
              }
            </div>
          </z-panel>

          <z-panel title="Neue Session / Master-Orchestrator">
            <form class="z-stack" (ngSubmit)="sendChat()">
              <div class="z-cluster">
                <span class="caption z-muted">Schnell-Vorlagen:</span>
                <button zBtn="ghost" size="sm" type="button" (click)="applyQuickPrompt('chat', 'Analysiere den aktuellen Projektstand und schlage die nächsten 3 sinnvollen Aufgaben vor.')">
                  Codebase-Check
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="applyQuickPrompt('round', 'Lies HANDOFF.md und CONTRACTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md.')">
                  Nächste Runde
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="applyQuickPrompt('verifier', 'Prüfe Build, Tests und git diff und melde einen klaren PASS/FAIL-Bericht.')">
                  Tests &amp; Review
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="applyQuickPrompt('chat', 'Behebe folgenden Bug sauber inklusive Unit-Test: ')">
                  Bugfix
                </button>
              </div>

              <div class="ops-form-row">
                @if ((ws.layers?.length ?? 0) > 0) {
                  <z-field label="Ziel-Repo / Agent" for="mc-layer">
                    <z-select>
                      <select
                        id="mc-layer"
                        name="targetLayer"
                        [(ngModel)]="targetLayerId"
                        (ngModelChange)="onTargetLayerChange($event)"
                      >
                        <option value="">Gesamt-Projekt ({{ ws.name }})</option>
                        @for (l of ws.layers!; track l.id) {
                          <option [value]="l.id">{{ l.name }} ({{ l.role || l.id }} · eigenes Repo)</option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                }

                <z-field label="Provider für Auftrag" for="mc-provider">
                  <z-select>
                    <select
                      id="mc-provider"
                      name="chatProvider"
                      [ngModel]="selectedProvider()"
                      (ngModelChange)="onProviderChange($event)"
                    >
                      <option value="claude-code">Claude Code (claude)</option>
                      <option value="antigravity">Antigravity (agy)</option>
                      <option value="codex">Codex CLI (codex)</option>
                      <option value="gemini-cli">Gemini CLI (gemini)</option>
                      <option value="custom">Custom CLI</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Modus" for="mc-mode">
                  <z-select>
                    <select id="mc-mode" name="chatMode" [(ngModel)]="chatMode">
                      <option value="chat">Master-Chat</option>
                      <option value="round">Arbeitsrunde</option>
                      <option value="verifier">Verifier-Prüfung</option>
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Modell" for="mc-model">
                  <z-select>
                    <select
                      id="mc-model"
                      name="selectedModel"
                      [ngModel]="selectedModel()"
                      (ngModelChange)="onModelChange($event)"
                    >
                      <option value="">Modell: Auto</option>
                      @if (!hasSelectedModelInList()) {
                        <option [value]="selectedModel()">{{ selectedModel() }}</option>
                      }
                      @for (m of availableModels(); track m.id) {
                        <option [value]="m.id">{{ formatModelOption(m) }}</option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field
                  label="Effort"
                  for="mc-effort"
                  [class.mc-field--dimmed]="effortDisabled()"
                >
                  <z-select>
                    <select
                      id="mc-effort"
                      name="selectedEffort"
                      [disabled]="effortDisabled()"
                      [ngModel]="effortDisabled() ? '' : selectedEffort()"
                      (ngModelChange)="selectedEffort.set($event)"
                    >
                      <option value="">Effort: Auto</option>
                      <option value="low">Low</option>
                      <option value="medium">Medium</option>
                      <option value="high">High</option>
                      <option value="xhigh">XHigh</option>
                    </select>
                  </z-select>
                </z-field>
              </div>

              @if (effectiveProvider() === 'antigravity') {
                <div class="z-cluster mc-preset-bar">
                  <span class="caption z-muted">Antigravity-Schnellwahl:</span>
                  <button
                    [zBtn]="selectedModel() === 'gemini-4-neon' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="applyAntigravityPreset('gemini-4-neon', 'high')"
                  >
                    Neon (Planner)
                  </button>
                  <button
                    [zBtn]="selectedModel() === 'gemini-4-hydrogen' ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="applyAntigravityPreset('gemini-4-hydrogen', 'high')"
                  >
                    Hydrogen (Fast 4x)
                  </button>
                  @if (selectedModel()) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="applyAntigravityPreset('', '')"
                    >
                      Auto
                    </button>
                  }
                </div>
              }

              @if (workflowTemplates().length > 0) {
                <div class="mc-template-bar">
                  <span class="caption z-muted mc-template-bar__label">Vorlagen:</span>
                  <div class="mc-template-chips">
                    @for (t of workflowTemplates(); track t.id) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [title]="t.description"
                        (click)="applyWorkflowTemplate(t)"
                      >
                        {{ t.title }}
                      </button>
                    }
                  </div>
                </div>
              }

              <z-field
                label="Auftrag an den Agenten"
                for="mc-prompt"
                hint="Strg+Enter zum Senden · Subagents antworten niemals direkt an den Nutzer — alle Rückfragen konsolidiert der Master."
              >
                <textarea
                  zInput
                  id="mc-prompt"
                  name="chatPrompt"
                  rows="3"
                  [(ngModel)]="chatPrompt"
                  (keydown)="onPromptKeydown($event)"
                  placeholder="Beschreibe den nächsten Entwicklungsschritt oder ein Cross-Repo-Feature..."
                ></textarea>
              </z-field>

              <div class="mc-context-strip">
                <div class="mc-context-strip__head">
                  <div class="z-cluster">
                    <span class="caption z-muted">Kontext prüfen:</span>
                    <z-checkbox
                      [checked]="ctxPolicies()"
                      (checkedChange)="toggleContextOption('policies', $event)"
                    >
                      Policies
                    </z-checkbox>
                    <z-checkbox
                      [checked]="ctxMemory()"
                      (checkedChange)="toggleContextOption('memory', $event)"
                    >
                      Memory
                    </z-checkbox>
                    <z-checkbox
                      [checked]="ctxGraph()"
                      (checkedChange)="toggleContextOption('graph', $event)"
                    >
                      Code-Graph
                    </z-checkbox>
                    <z-checkbox
                      [checked]="ctxSSH()"
                      (checkedChange)="toggleContextOption('ssh', $event)"
                    >
                      SSH
                    </z-checkbox>
                  </div>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingPreview()"
                    (click)="loadContextPreview()"
                  >
                    <z-icon name="visibility" size="sm" />
                    Token-Vorschau
                  </button>
                </div>

                @if (contextPreview(); as cp) {
                  <div class="z-cluster mc-context-preview" aria-live="polite">
                    <z-badge [status]="cp.totalTokens >= 12000 ? 'warning' : 'info'">
                      Gesamt ~{{ cp.totalTokens }} Tok
                    </z-badge>
                    <z-badge status="neutral">Policies ~{{ cp.policyTokens }}</z-badge>
                    <z-badge status="neutral">Memory ~{{ cp.memoryTokens }}</z-badge>
                    <z-badge status="neutral">Graph ~{{ cp.graphTokens }}</z-badge>
                    <z-badge status="neutral">SSH ~{{ cp.sshTokens }}</z-badge>
                    <z-badge status="neutral">Prompt ~{{ cp.promptTokens }}</z-badge>
                  </div>
                }
              </div>

              <div class="z-cluster">
                <button zBtn="primary" type="submit" [loading]="sending()">
                  <z-icon name="send" size="sm" />
                  {{ targetLayerId ? 'Auf Repo-Agent starten' : 'Session starten' }}
                </button>
                @if ((ws.layers?.length ?? 0) > 1) {
                  <button zBtn="secondary" type="button" [loading]="sending()" (click)="startCrossRepoPipeline()">
                    <z-icon name="alt_route" size="sm" />
                    Als Cross-Repo-Pipeline starten
                  </button>
                }
                <button zBtn="ghost" type="button" (click)="clearComposer()">Leeren</button>
              </div>
            </form>
          </z-panel>
        </div>

        <!-- Right column: Queue + Harness Docs / Subagent Editor -->
        <div class="z-stack">
          <z-panel title="Prozess-Lock & Warteschlange">
            @if (ws.runtime.queue.length > 0 || ws.runtime.activeJob) {
              <button zBtn="danger" size="sm" zPanelActions (click)="stopKill(true)">
                Alles stoppen
              </button>
            }
            <div class="z-stack">
              <div class="z-cluster">
                <span class="body-sm z-muted">Status:</span>
                <z-badge [status]="ws.runtime.status === 'RUNNING' ? 'info' : ws.runtime.status === 'BLOCKED' ? 'danger' : 'success'" [dot]="true">
                  {{ ws.runtime.status }}
                </z-badge>
                <span class="caption z-subtle">Max. 1 schreibender Master pro Workspace</span>
              </div>

              @if (ws.runtime.activeJob; as job) {
                <div class="ops-check-row">
                  <div class="mc-job-meta">
                    <div class="title-sm z-mono">{{ job.id }} · {{ job.provider }}</div>
                    <div class="z-cluster">
                      <span class="caption z-muted">{{ job.mode }} ({{ job.agentName }})</span>
                      @if (job.model) {
                        <z-badge [status]="modelBadgeStatus(job.model)">{{ job.model }}</z-badge>
                      }
                      @if (job.effort) {
                        <z-badge status="neutral">{{ job.effort }}</z-badge>
                      }
                    </div>
                  </div>
                  <button zBtn="danger" size="sm" (click)="stopKill(false)">Kill</button>
                </div>
              } @else {
                <p class="body-sm z-muted" style="margin: 0;">Kein aktiver Schreibprozess.</p>
              }

              @if (ws.runtime.queue.length > 0) {
                <hr class="ops-divider" />
                <div class="z-stack">
                  <div class="title-sm">Warteschlange ({{ ws.runtime.queue.length }})</div>
                  @for (q of ws.runtime.queue; track q.id) {
                    <div class="ops-check-row">
                      <div class="mc-job-meta">
                        <div class="body-sm z-mono">{{ q.id }} · {{ q.provider }}</div>
                        <div class="z-cluster">
                          <span class="caption z-muted">{{ q.mode }}</span>
                          @if (q.model) {
                            <z-badge [status]="modelBadgeStatus(q.model)">{{ q.model }}</z-badge>
                          }
                          @if (q.effort) {
                            <z-badge status="neutral">{{ q.effort }}</z-badge>
                          }
                        </div>
                      </div>
                      <button zBtn="ghost" size="sm" (click)="cancelQueued(q.id)">Entfernen</button>
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>

          <z-panel title="Harness-Dateien, Subagents &amp; Job-Historie">
            <button zBtn="ghost" size="sm" zPanelActions (click)="loadDocs(ws.id)">Neu laden</button>

            <z-tab-group ariaLabel="Harness-Dokumente und Job-Historie" [(value)]="activeDocTab">
              <z-tab-panel value="handoff" label="HANDOFF.md">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <textarea
                    zInput
                    class="ops-editor mc-harness-editor"
                    [ngModel]="handoffContent()"
                    (ngModelChange)="handoffContent.set($event)"
                    (keydown)="onDocEditorKeydown($event, 'HANDOFF.md')"
                    placeholder="# HANDOFF.md"
                  ></textarea>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" type="button" (click)="saveDoc('HANDOFF.md', handoffContent())">
                      HANDOFF.md speichern
                    </button>
                    <span class="caption z-subtle">Strg+S</span>
                  </div>
                </div>
              </z-tab-panel>

              <z-tab-panel value="contracts" label="CONTRACTS.md">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <textarea
                    zInput
                    class="ops-editor mc-harness-editor"
                    [ngModel]="contractsContent()"
                    (ngModelChange)="contractsContent.set($event)"
                    (keydown)="onDocEditorKeydown($event, 'CONTRACTS.md')"
                    placeholder="# CONTRACTS.md"
                  ></textarea>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" type="button" (click)="saveDoc('CONTRACTS.md', contractsContent())">
                      CONTRACTS.md speichern
                    </button>
                    <span class="caption z-subtle">Strg+S</span>
                  </div>
                </div>
              </z-tab-panel>

              <z-tab-panel value="subagents" label="Subagents">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <div class="ops-check-row">
                    <div class="z-stack" style="gap: 2px; min-width: 0;">
                      <span class="title-sm">12 konfigurierbare Spezialisten &amp; Parallel-Swarm</span>
                      <span class="caption z-muted">Sicherheit, Code-Qualität, Performance, UI/UX, API &amp; bis zu 20 parallele Subagents</span>
                    </div>
                    <a zBtn="primary" size="sm" routerLink="/agents">
                      <z-icon name="groups" size="sm" />
                      Subagent-Studio &amp; Spezialisten
                    </a>
                  </div>

                  <div class="ops-inline-input">
                    <z-select size="sm">
                      <select
                        aria-label="Subagent auswählen"
                        [ngModel]="selectedAgentName()"
                        (ngModelChange)="selectAgent($event)"
                      >
                        @for (a of subagents(); track a.name) {
                          <option [value]="a.name">{{ a.name }}</option>
                        }
                      </select>
                    </z-select>
                    <input
                      zInput
                      size="sm"
                      [(ngModel)]="newAgentName"
                      placeholder="neuer-agent.md"
                    />
                    <button zBtn="secondary" size="sm" type="button" (click)="createSubagent()">Neu</button>
                  </div>

                  @if (selectedAgentSpec(); as spec) {
                    <div class="z-cluster">
                      @if (spec.tier) {
                        <z-badge status="info">Tier: {{ spec.tier }}</z-badge>
                      }
                      @if (spec.access) {
                        <z-badge [status]="spec.access === 'read-only' ? 'warning' : 'success'">
                          {{ spec.access }}
                        </z-badge>
                      }
                      @if (spec.timeoutSec) {
                        <z-badge status="neutral">Timeout: {{ spec.timeoutSec }}s</z-badge>
                      }
                      @if (spec.rules && spec.rules.length > 0) {
                        <z-badge status="neutral">{{ spec.rules.length }} Regeln</z-badge>
                      }
                      @if (spec.allowedMcpTools && spec.allowedMcpTools.length > 0) {
                        <z-badge status="neutral">{{ spec.allowedMcpTools.length }} MCP-Tools</z-badge>
                      }
                    </div>
                  }

                  @if (selectedAgentName()) {
                    <div class="z-stack" style="padding: var(--space-3); border: 1px solid var(--border); border-radius: var(--radius-md);">
                      <span class="caption z-muted"><strong>Subagent direkt delegieren (Spawn)</strong></span>
                      <input
                        zInput
                        size="sm"
                        [(ngModel)]="subagentSpawnPrompt"
                        placeholder="Fokussierten Teilauftrag für diesen Subagenten eingeben..."
                      />
                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="spawningSubagent()"
                          (click)="spawnSelectedSubagent()"
                        >
                          <z-icon name="bolt" size="sm" />
                          {{ selectedAgentName().replace('.md', '') }} starten
                        </button>
                        <z-checkbox [(checked)]="subagentUseWorktree" ariaLabel="In isoliertem Worktree starten">
                          Isolierter Worktree
                        </z-checkbox>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="refreshSubagentRuns()"
                        >
                          <z-icon name="refresh" size="sm" />
                          Runs ({{ subagentRuns().length }})
                        </button>
                      </div>
                    </div>

                    @if (subagentRuns().length > 0) {
                      <div class="z-stack">
                        @for (sr of subagentRuns().slice(0, 6); track sr.id) {
                          <div style="padding: var(--space-2) var(--space-3); border: 1px solid var(--border); border-radius: var(--radius-md);">
                            <div class="z-cluster" style="justify-content: space-between;">
                              <div class="z-cluster">
                                <z-badge [status]="jobStatusBadge(sr.status)" [dot]="true">{{ sr.status }}</z-badge>
                                <span class="title-sm">{{ sr.subagentId }}</span>
                                @if (sr.access === 'read-only') {
                                  <z-badge status="warning">read-only</z-badge>
                                }
                                @if (sr.usingWorktree) {
                                  <z-badge status="success">Worktree</z-badge>
                                }
                                @if (sr.reviewSafe === true) {
                                  <z-badge status="success">Diff OK</z-badge>
                                } @else if (sr.reviewSafe === false) {
                                  <z-badge status="danger">Diff kritisch</z-badge>
                                }
                              </div>
                              <div class="z-cluster">
                                <span class="caption z-mono z-subtle">{{ sr.id }}</span>
                                @if (sr.status === 'RUNNING' || sr.status === 'QUEUED') {
                                  <button zBtn="danger" size="sm" type="button" (click)="cancelSubagentRun(sr.id)">
                                    Stopp
                                  </button>
                                }
                              </div>
                            </div>
                            @if (sr.summary || sr.error) {
                              <p class="caption z-muted" style="margin: var(--space-1) 0 0;">
                                {{ sr.error || sr.summary }}
                              </p>
                            }
                          </div>
                        }
                      </div>
                    }

                    <textarea
                      zInput
                      class="ops-editor"
                      [ngModel]="selectedAgentContent()"
                      (ngModelChange)="selectedAgentContent.set($event)"
                      (keydown)="onSubagentEditorKeydown($event)"
                    ></textarea>
                    <div class="z-cluster">
                      <button zBtn="primary" size="sm" type="button" (click)="saveSubagent()">
                        .agent/agents/{{ selectedAgentName() }} speichern
                      </button>
                      <span class="caption z-subtle">Strg+S</span>
                    </div>
                  } @else {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine Subagent-Dateien gefunden. Führe das 1-Klick Harness-Setup unter „Repos &amp; Git“ aus oder lege einen neuen Subagent an.
                    </p>
                  }
                </div>
              </z-tab-panel>

              <z-tab-panel value="history" label="Job-Historie">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <div class="mc-history-head">
                    <div class="z-cluster">
                      <span class="caption z-muted">Letzte gespeicherte Läufe</span>
                      <z-badge status="neutral">{{ jobHistory().length }}</z-badge>
                    </div>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [loading]="loadingJobHistory()"
                      (click)="refreshJobHistory()"
                    >
                      <z-icon name="refresh" size="sm" />
                      Aktualisieren
                    </button>
                  </div>

                  @if (jobHistory().length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Noch keine gespeicherten Jobs in diesem Workspace. Starte links eine Session oder Arbeitsrunde.
                    </p>
                  } @else {
                    <div class="mc-history-list">
                      @for (job of jobHistory(); track job.id) {
                        <article
                          class="mc-history-item"
                          [class.mc-history-item--failed]="job.status === 'FAILED'"
                        >
                          <div class="mc-history-item__top">
                            <div class="z-cluster">
                              <z-badge [status]="jobStatusBadge(job.status)" [dot]="true">
                                {{ job.status }}
                              </z-badge>
                              <z-badge status="neutral">{{ job.mode || 'chat' }}</z-badge>
                              <span class="title-sm">{{ job.agentName || 'master' }}</span>
                              <span class="caption z-mono z-subtle">{{ job.provider }}</span>
                            </div>
                            <span class="caption z-mono z-muted">
                              {{ formatDateTime(job.createdAt) }}
                            </span>
                          </div>

                          @if (job.model || job.effort || formatJobDuration(job) || (job.totalTokens && job.totalTokens > 0) || (job.costUsd && job.costUsd > 0)) {
                            <div class="z-cluster">
                              @if (job.model) {
                                <z-badge [status]="modelBadgeStatus(job.model)">{{ job.model }}</z-badge>
                              }
                              @if (job.effort) {
                                <z-badge status="neutral">{{ job.effort }}</z-badge>
                              }
                              @if (formatJobDuration(job); as dur) {
                                <z-badge status="neutral">{{ dur }}</z-badge>
                              }
                              @if (job.totalTokens && job.totalTokens > 0) {
                                <z-badge status="neutral">{{ formatTokens(job.totalTokens) }}&nbsp;Tok</z-badge>
                              }
                              @if (job.costUsd && job.costUsd > 0) {
                                <z-badge status="neutral">{{ formatCostUsd(job.costUsd) }}</z-badge>
                              }
                            </div>
                          }

                          @if (jobSummary(job); as summary) {
                            <p class="body-sm mc-history-summary" [title]="summary">
                              {{ summary }}
                            </p>
                          }

                          @if (job.error) {
                            <p class="caption mc-history-error">{{ job.error }}</p>
                          }

                          <div class="z-cluster">
                            <button
                              zBtn="secondary"
                              size="sm"
                              type="button"
                              [loading]="rerunningJobId() === job.id"
                              [disabled]="rerunningJobId() !== ''"
                              (click)="rerunJobNow(job)"
                            >
                              <z-icon name="replay" size="sm" />
                              Wiederholen
                            </button>
                            <button
                              zBtn="primary"
                              size="sm"
                              type="button"
                              (click)="escalateJobWithNeon(job)"
                            >
                              <z-icon name="bolt" size="sm" />
                              Mit Neon eskalieren
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="replayJob(job)"
                              title="Auftrag zum Anpassen in den Composer übernehmen"
                            >
                              In Composer
                            </button>
                          </div>
                        </article>
                      }
                    </div>
                  }
                </div>
              </z-tab-panel>
            </z-tab-group>
          </z-panel>
        </div>
      </div>
    }
  `,
  styles: `
    .mc-layout-grid {
      display: grid;
      gap: var(--space-5);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
    }

    @media (min-width: 1280px) {
      .mc-layout-grid {
        grid-template-columns: minmax(0, 1.45fr) minmax(380px, 1fr);
      }
    }

    .mc-harness-editor {
      min-height: 260px;
    }

    .mc-field--dimmed {
      opacity: 0.55;
    }

    .mc-preset-bar {
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .mc-template-bar {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
    }

    .mc-template-bar__label {
      flex-shrink: 0;
    }

    .mc-template-chips {
      display: flex;
      align-items: center;
      gap: var(--space-2);
      overflow-x: auto;
      padding-bottom: var(--space-1);
      min-width: 0;
    }

    .mc-template-chips > button {
      flex-shrink: 0;
    }

    .mc-context-strip {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .mc-context-strip__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .mc-context-preview {
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .mc-job-meta {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .mc-history-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .mc-history-list {
      display: grid;
      gap: var(--space-2);
      max-height: calc(var(--space-9) * 5.2);
      overflow-y: auto;
    }

    .mc-history-item {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .mc-history-item--failed {
      border-left: 3px solid var(--danger);
    }

    .mc-history-item__top {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .mc-history-summary {
      margin: 0;
      color: var(--text);
      display: -webkit-box;
      -webkit-line-clamp: 2;
      -webkit-box-orient: vertical;
      overflow: hidden;
      word-break: break-word;
    }

    .mc-history-error {
      margin: 0;
      padding: var(--space-2);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--danger);
      word-break: break-word;
    }

    .mc-stream-wrap {
      display: grid;
      gap: var(--space-2);
    }

    .mc-stream-jump-bar {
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
  `,
})
export class MissionControlComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  private readonly streamContainer = viewChild<ElementRef<HTMLDivElement>>('streamEl');

  readonly typeFilter = signal<string>('all');
  readonly searchQuery = signal<string>('');
  readonly followLive = signal<boolean>(true);
  readonly streamScrolledUp = signal<boolean>(false);
  readonly pausedNewEvents = signal<number>(0);
  readonly sending = signal<boolean>(false);
  readonly contextPressure = signal<ContextPressure | null>(null);
  readonly creatingHandoff = signal<boolean>(false);

  readonly workflowTemplates = signal<WorkflowTemplate[]>([]);
  readonly ctxPolicies = signal<boolean>(true);
  readonly ctxMemory = signal<boolean>(true);
  readonly ctxGraph = signal<boolean>(true);
  readonly ctxSSH = signal<boolean>(true);
  readonly contextPreview = signal<ContextBreakdown | null>(null);
  readonly loadingPreview = signal<boolean>(false);

  readonly selectedProvider = signal<string>('claude-code');
  readonly selectedModel = signal<string>('');
  readonly selectedEffort = signal<string>('');

  targetLayerId = '';
  chatMode = 'chat';
  chatPrompt = '';

  activeDocTab = 'handoff';
  readonly handoffContent = signal<string>('');
  readonly contractsContent = signal<string>('');
  /** Workspace whose harness docs are in the editors; saving is blocked until they loaded. */
  private docsWorkspaceId = '';
  readonly subagents = signal<AgentFile[]>([]);
  readonly subagentRuns = signal<SubagentRun[]>([]);
  readonly spawningSubagent = signal(false);
  subagentSpawnPrompt = '';
  subagentUseWorktree = true;
  readonly selectedAgentName = signal<string>('');
  readonly selectedAgentContent = signal<string>('');
  readonly selectedAgentSpec = computed(() => {
    const name = this.selectedAgentName();
    return this.subagents().find((a) => a.name === name)?.spec ?? null;
  });
  readonly jobHistory = signal<Job[]>([]);
  readonly loadingJobHistory = signal<boolean>(false);
  readonly rerunningJobId = signal<string>('');
  newAgentName = '';

  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  readonly effectiveProvider = computed<string>(() => {
    return (
      this.selectedProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.providers()[0]?.id ||
      'claude-code'
    );
  });

  readonly availableModels = computed<ModelOption[]>(() => {
    const provId = this.effectiveProvider();
    const provider = this.state.providers().find((p) => p.id === provId);
    return provider?.models ?? [];
  });

  readonly hasSelectedModelInList = computed<boolean>(() => {
    const id = this.selectedModel();
    return !id || this.availableModels().some((m) => m.id === id);
  });

  readonly effortDisabled = computed<boolean>(() => {
    const id = this.selectedModel();
    if (!id) return false;
    const found = this.availableModels().find((m) => m.id === id) as
      | (ModelOption & { supportsEffort?: boolean })
      | undefined;
    if (found && typeof found.supportsEffort === 'boolean') {
      return !found.supportsEffort;
    }
    return id === 'gemini-4-neon-xhigh';
  });

  readonly filteredEvents = computed(() => {
    const type = this.typeFilter();
    const q = this.searchQuery().trim().toLowerCase();
    return this.state.activeEvents().filter((ev) => {
      if (type !== 'all' && ev.type !== type) return false;
      if (q && !ev.message.toLowerCase().includes(q) && !ev.agentName.toLowerCase().includes(q) && !ev.provider.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  });

  private lastWorkspaceId: string | null = null;
  private loadSeq = 0;
  private reactiveRefreshSeq = 0;
  private reactiveRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSeenEventWorkspaceId = '';
  private lastSeenEventId = '';
  private lastStreamWorkspaceId = '';
  private lastStreamEventCount = 0;
  private isProgrammaticScroll = false;
  private streamScrollRaf: number | null = null;
  private programmaticScrollTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    void this.loadWorkflowTemplates();

    effect(() => {
      const prov = this.state.activeProvider();
      if (prov) {
        untracked(() => this.onProviderChange(prov));
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.lastSeenEventWorkspaceId = wsId;
      this.lastSeenEventId = '';
      this.clearReactiveRefreshTimer();
      this.reactiveRefreshSeq++;
      if (wsId) {
        this.targetLayerId = '';
        untracked(() => {
          this.contextPreview.set(null);
          this.followLive.set(true);
          this.streamScrolledUp.set(false);
          this.pausedNewEvents.set(0);
        });
        void this.loadDocs(wsId);
      } else {
        this.loadSeq++;
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.state.activeEvents();
      if (!wsId || events.length === 0) return;

      const latest = events[events.length - 1];
      if (this.lastSeenEventWorkspaceId !== wsId || !this.lastSeenEventId) {
        this.lastSeenEventWorkspaceId = wsId;
        this.lastSeenEventId = latest.id;
        return;
      }
      if (latest.id === this.lastSeenEventId) return;

      const prevIdx = events.findIndex((e) => e.id === this.lastSeenEventId);
      const fresh = prevIdx >= 0 ? events.slice(prevIdx + 1) : [latest];
      this.lastSeenEventId = latest.id;

      if (fresh.some((ev) => this.isTerminalBusEvent(ev))) {
        untracked(() => this.scheduleReactiveRefresh(wsId));
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const events = this.filteredEvents();
      const shouldFollow = this.followLive();

      untracked(() => {
        if (this.lastStreamWorkspaceId !== wsId) {
          this.lastStreamWorkspaceId = wsId;
          this.lastStreamEventCount = events.length;
          this.pausedNewEvents.set(0);
          if (shouldFollow && events.length > 0) {
            this.scrollStreamToBottom();
          }
          return;
        }

        const delta = Math.max(0, events.length - this.lastStreamEventCount);
        this.lastStreamEventCount = events.length;

        if (shouldFollow) {
          if (events.length > 0) {
            this.scrollStreamToBottom();
          }
        } else if (delta > 0) {
          this.pausedNewEvents.update((n) => n + delta);
        }
      });
    });

    this.destroyRef.onDestroy(() => {
      this.clearReactiveRefreshTimer();
      this.clearStreamScrollTimers();
    });
  }

  private clearStreamScrollTimers(): void {
    if (this.streamScrollRaf !== null && typeof cancelAnimationFrame === 'function') {
      cancelAnimationFrame(this.streamScrollRaf);
      this.streamScrollRaf = null;
    }
    if (this.programmaticScrollTimer !== null) {
      clearTimeout(this.programmaticScrollTimer);
      this.programmaticScrollTimer = null;
    }
  }

  onStreamScroll(): void {
    if (this.isProgrammaticScroll) return;
    const el = this.streamContainer()?.nativeElement;
    if (!el) return;
    const maxScroll = el.scrollHeight - el.clientHeight;
    if (maxScroll <= 8) {
      this.streamScrolledUp.set(false);
      return;
    }
    const distFromBottom = maxScroll - el.scrollTop;
    if (distFromBottom > 32) {
      this.streamScrolledUp.set(true);
      if (this.followLive()) {
        this.followLive.set(false);
      }
    } else if (distFromBottom <= 24) {
      this.streamScrolledUp.set(false);
      if (!this.followLive()) {
        this.followLive.set(true);
        this.pausedNewEvents.set(0);
      }
    }
  }

  toggleFollowLive(): void {
    const next = !this.followLive();
    this.followLive.set(next);
    if (next) {
      this.pausedNewEvents.set(0);
      this.streamScrolledUp.set(false);
      this.scrollStreamToBottom();
    }
  }

  jumpToStreamBottom(): void {
    this.followLive.set(true);
    this.streamScrolledUp.set(false);
    this.pausedNewEvents.set(0);
    this.scrollStreamToBottom();
  }

  private scrollStreamToBottom(): void {
    this.clearStreamScrollTimers();
    const run = (): void => {
      this.streamScrollRaf = null;
      const el = this.streamContainer()?.nativeElement;
      if (!el) return;
      this.isProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      this.streamScrolledUp.set(false);
      this.programmaticScrollTimer = setTimeout(() => {
        this.programmaticScrollTimer = null;
        this.isProgrammaticScroll = false;
      }, 60);
    };
    if (typeof requestAnimationFrame === 'function') {
      this.streamScrollRaf = requestAnimationFrame(run);
    } else {
      queueMicrotask(run);
    }
  }

  onPromptKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      if (!this.sending() && this.chatPrompt.trim()) {
        void this.sendChat();
      }
    }
  }

  onDocEditorKeydown(event: KeyboardEvent, name: 'HANDOFF.md' | 'CONTRACTS.md'): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      const content = name === 'HANDOFF.md' ? this.handoffContent() : this.contractsContent();
      void this.saveDoc(name, content);
    }
  }

  onSubagentEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      void this.saveSubagent();
    }
  }

  private clearReactiveRefreshTimer(): void {
    if (this.reactiveRefreshTimer) {
      clearTimeout(this.reactiveRefreshTimer);
      this.reactiveRefreshTimer = null;
    }
  }

  private isTerminalBusEvent(ev: BusEvent): boolean {
    if (ev.type === 'error') {
      return true;
    }
    const status = String(ev.data?.['status'] ?? '').toUpperCase();
    const hasTerminalStatus =
      status === 'COMPLETED' ||
      status === 'FAILED' ||
      status === 'CANCELED' ||
      status === 'DONE' ||
      status === 'ABORTED';
    if (ev.type === 'task') {
      if (hasTerminalStatus) return true;
      const msg = (ev.message ?? '').toLowerCase();
      return (
        msg.includes('abgeschlossen') ||
        msg.includes('fehlgeschlagen') ||
        msg.includes('gestoppt') ||
        msg.includes('abgebrochen') ||
        msg.includes('completed') ||
        msg.includes('failed') ||
        msg.includes('canceled')
      );
    }
    if (ev.type === 'handoff' && (hasTerminalStatus || Boolean(ev.data?.['jobId']))) {
      return true;
    }
    return false;
  }

  private scheduleReactiveRefresh(workspaceId: string): void {
    this.clearReactiveRefreshTimer();
    this.reactiveRefreshTimer = setTimeout(() => {
      this.reactiveRefreshTimer = null;
      if (this.state.selectedWorkspaceIdResolved() === workspaceId) {
        void this.refreshReactiveTelemetryAndRuns(workspaceId);
      }
    }, 650);
  }

  private async refreshReactiveTelemetryAndRuns(workspaceId: string): Promise<void> {
    const seq = ++this.reactiveRefreshSeq;
    const [pressure, history, subRuns] = await Promise.all([
      this.api.getContextPressure(workspaceId, this.selectedModel() || '').catch(() => null),
      this.api.getJobHistory(workspaceId, 25).catch(() => null),
      this.api.listSubagentRuns(workspaceId).catch(() => null),
    ]);
    if (seq !== this.reactiveRefreshSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
      return;
    }
    if (pressure !== null) {
      this.contextPressure.set(pressure);
    }
    if (history !== null) {
      this.jobHistory.set(history.jobs ?? []);
    }
    if (subRuns !== null) {
      this.subagentRuns.set(subRuns.runs ?? []);
    }
  }

  private async loadWorkflowTemplates(): Promise<void> {
    try {
      const res = await this.api.getWorkflowTemplates();
      this.workflowTemplates.set(res.templates ?? []);
    } catch {
      this.workflowTemplates.set([]);
    }
  }

  onProviderChange(providerId: string): void {
    this.selectedProvider.set(providerId);
    const currentModel = this.selectedModel();
    if (currentModel) {
      const nextProvider = this.state.providers().find((p) => p.id === providerId);
      const nextModels = nextProvider?.models ?? [];
      if (!nextModels.some((m) => m.id === currentModel)) {
        this.selectedModel.set('');
      }
    }
  }

  onModelChange(modelId: string): void {
    this.selectedModel.set(modelId);
    if (this.effortDisabled()) {
      this.selectedEffort.set('');
    }
  }

  applyAntigravityPreset(modelId: string, effort: string): void {
    this.selectedProvider.set('antigravity');
    this.selectedModel.set(modelId);
    this.selectedEffort.set(effort);
  }

  formatModelOption(m: ModelOption): string {
    const tier = this.formatTierHint(m.tier);
    return tier ? `${m.label} [${tier}]` : m.label;
  }

  private formatTierHint(tier?: string): string {
    if (!tier) return '';
    switch (tier.toLowerCase()) {
      case 'fast':
        return 'Fast';
      case 'planner':
        return 'Planner';
      case 'deep':
        return 'Deep';
      case 'balanced':
        return 'Balanced';
      case 'standard':
        return 'Standard';
      default:
        return tier.charAt(0).toUpperCase() + tier.slice(1);
    }
  }

  modelBadgeStatus(model: string): ZBadgeStatus {
    const lower = model.toLowerCase();
    if (lower.includes('hydrogen')) return 'success';
    if (lower.includes('neon')) return 'info';
    if (lower.includes('carbon') || lower.includes('opus')) return 'warning';
    return 'neutral';
  }

  onTargetLayerChange(layerId: string): void {
    const ws = this.state.selectedWorkspace();
    const layer = ws?.layers?.find((l) => l.id === layerId);
    if (layer?.provider) {
      this.onProviderChange(layer.provider);
    }
  }

  async loadDocs(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.docsWorkspaceId = '';
    this.loadingJobHistory.set(true);
    try {
      const [h, c, a, pressure, history, subRuns] = await Promise.all([
        this.api.readDoc(workspaceId, 'HANDOFF.md').catch(() => null),
        this.api.readDoc(workspaceId, 'CONTRACTS.md').catch(() => null),
        this.api.listSubagents(workspaceId).catch(() => ({ agents: [] })),
        this.api.getContextPressure(workspaceId, this.selectedModel() || '').catch(() => null),
        this.api.getJobHistory(workspaceId, 25).catch(() => ({ jobs: [] })),
        this.api.listSubagentRuns(workspaceId).catch(() => ({ runs: [] })),
      ]);
      if (seq !== this.loadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      this.handoffContent.set(h?.content ?? '');
      this.contractsContent.set(c?.content ?? '');
      this.contextPressure.set(pressure);
      this.jobHistory.set(history.jobs ?? []);
      this.subagentRuns.set(subRuns.runs ?? []);
      const list = a.agents ?? [];
      this.subagents.set(list);
      if (list.length > 0) {
        this.selectedAgentName.set(list[0].name);
        this.selectedAgentContent.set(list[0].content);
      } else {
        this.selectedAgentName.set('');
        this.selectedAgentContent.set('');
      }
      if (h && c) {
        this.docsWorkspaceId = workspaceId;
      } else {
        this.toast.error('Harness-Dateien konnten nicht geladen werden — Speichern ist gesperrt, bitte neu laden.');
      }
    } finally {
      if (seq === this.loadSeq) {
        this.loadingJobHistory.set(false);
      }
    }
  }

  async refreshJobHistory(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingJobHistory()) return;
    this.loadingJobHistory.set(true);
    try {
      const res = await this.api.getJobHistory(ws.id, 25);
      if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
      this.jobHistory.set(res.jobs ?? []);
    } catch {
      this.toast.error('Job-Historie konnte nicht aktualisiert werden.');
    } finally {
      this.loadingJobHistory.set(false);
    }
  }

  jobStatusBadge(status: Job['status']): ZBadgeStatus {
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

  jobSummary(job: Job): string {
    const raw = (job.rawPrompt ?? '').trim();
    if (raw) return raw;
    const withSummary = job as Job & { taskSummary?: string };
    const summary = (withSummary.taskSummary ?? '').trim();
    if (summary) return summary;
    return (job.prompt ?? '').trim();
  }

  formatJobDuration(job: Job): string {
    let sec: number | null = null;
    if (typeof job.durationSec === 'number' && Number.isFinite(job.durationSec) && job.durationSec > 0) {
      sec = Math.round(job.durationSec);
    } else {
      const startRaw = job.startedAt || job.createdAt;
      if (startRaw && job.finishedAt) {
        const startMs = new Date(startRaw).getTime();
        const endMs = new Date(job.finishedAt).getTime();
        if (!Number.isNaN(startMs) && !Number.isNaN(endMs) && endMs >= startMs) {
          sec = Math.max(0, Math.round((endMs - startMs) / 1000));
        }
      }
    }
    if (sec === null) return '';
    if (sec < 60) return `${sec}\u00a0s`;
    const mins = Math.floor(sec / 60);
    const rem = sec % 60;
    return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
  }

  formatTokens(tokens: number): string {
    return this.numberFmt.format(Math.round(tokens));
  }

  formatCostUsd(cost: number): string {
    if (cost < 0.01) {
      return `$${cost.toFixed(4)}`;
    }
    return `$${cost.toFixed(2)}`;
  }

  formatDateTime(ts: string): string {
    if (!ts) return '—';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return ts;
    return d.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  async rerunJobNow(job: Job): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.rerunningJobId()) return;
    this.rerunningJobId.set(job.id);
    try {
      const res = await this.api.rerunJob(ws.id, job.id);
      this.toast.success(`Job ${res.job.id} erneut gestartet.`);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
    } catch (err: unknown) {
      const msg =
        (err as { error?: { error?: string } })?.error?.error ??
        'Job konnte nicht erneut gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.rerunningJobId.set('');
    }
  }

  replayJob(job: Job): void {
    const promptText = this.jobSummary(job);
    this.chatMode = job.mode || 'chat';
    this.chatPrompt = promptText;
    if (job.provider) {
      this.onProviderChange(job.provider);
    }
    this.selectedModel.set(job.model ?? '');
    this.selectedEffort.set(this.effortDisabled() ? '' : (job.effort ?? ''));
    this.contextPreview.set(null);
    this.toast.info('Job-Auftrag im Composer übernommen — bereit zum Anpassen.');
  }

  escalateJobWithNeon(job: Job): void {
    const promptText = this.jobSummary(job);
    this.selectedProvider.set('antigravity');
    this.selectedModel.set('gemini-4-neon');
    this.selectedEffort.set('high');
    this.chatMode = job.mode || 'chat';
    this.chatPrompt = promptText;
    this.contextPreview.set(null);
    this.toast.info(
      'Auf Antigravity (gemini-4-neon · high) eskaliert — Auftrag im Composer bereit zum Starten.',
    );
  }

  async createQuickHandoff(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.creatingHandoff()) return;
    this.creatingHandoff.set(true);
    try {
      const res = await this.api.createHandoff(ws.id, {
        layerId: this.targetLayerId || undefined,
        trigger: this.contextPressure()?.recommendHandoff ? 'context_threshold' : 'manual',
      });
      const updatedPressure = await this.api.getContextPressure(ws.id, this.selectedModel() || '').catch(() => null);
      if (this.state.selectedWorkspaceIdResolved() === ws.id) {
        this.handoffContent.set(res.handoff.markdown);
        this.contextPressure.set(updatedPressure);
      }
      this.toast.success(
        `Handoff erstellt (~${res.handoff.tokenEstimate} Tokens). Öffne den Graph-/Handoff-Hub zum Fortsetzen in einer frischen Session.`,
      );
    } catch {
      this.toast.error('Handoff konnte nicht erstellt werden.');
    } finally {
      this.creatingHandoff.set(false);
    }
  }

  selectAgent(name: string): void {
    this.selectedAgentName.set(name);
    const found = this.subagents().find((a) => a.name === name);
    this.selectedAgentContent.set(found?.content ?? '');
  }

  createSubagent(): void {
    const raw = this.newAgentName.trim();
    if (!raw) return;
    const name = raw.endsWith('.md') ? raw : `${raw}.md`;
    this.newAgentName = '';
    const template = `# ${name.replace('.md', '')}\n\nDu berichtest ausschließlich an den Master-Orchestrator.\n`;
    this.subagents.update((list) => [...list, { name, path: `.agent/agents/${name}`, content: template }]);
    this.selectedAgentName.set(name);
    this.selectedAgentContent.set(template);
  }

  async saveDoc(name: 'HANDOFF.md' | 'CONTRACTS.md', content: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (this.docsWorkspaceId !== ws.id) {
      this.toast.error(`${name} ist noch nicht geladen — Speichern abgebrochen.`);
      return;
    }
    try {
      await this.api.writeDoc(ws.id, name, content);
      this.toast.success(`${name} gespeichert.`);
    } catch (err) {
      this.toast.error(`Speichern fehlgeschlagen: ${String(err)}`);
    }
  }

  async saveSubagent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedAgentName();
    if (!ws || !name) return;
    if (this.docsWorkspaceId !== ws.id) {
      this.toast.error('Subagents sind noch nicht geladen — Speichern abgebrochen.');
      return;
    }
    try {
      await this.api.saveSubagent(ws.id, name, this.selectedAgentContent());
      this.toast.success(`Subagent ${name} gespeichert.`);
      await this.loadDocs(ws.id);
    } catch (err) {
      this.toast.error(`Fehler beim Speichern: ${String(err)}`);
    }
  }

  async refreshSubagentRuns(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res = await this.api.listSubagentRuns(ws.id);
      if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
      this.subagentRuns.set(res.runs ?? []);
    } catch {
      // ignore transient errors
    }
  }

  async spawnSelectedSubagent(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedAgentName();
    const prompt = this.subagentSpawnPrompt.trim();
    if (!ws || !name) return;
    if (!prompt) {
      this.toast.error('Bitte einen Teilauftrag für den Subagenten eingeben.');
      return;
    }
    this.spawningSubagent.set(true);
    try {
      const subId = this.selectedAgentSpec()?.id || name.replace(/\.md$/i, '');
      const res = await this.api.spawnSubagent(ws.id, {
        subagent: subId,
        prompt,
        layerId: this.targetLayerId || undefined,
        useWorktree: this.subagentUseWorktree,
      });
      this.subagentSpawnPrompt = '';
      this.subagentRuns.update((list) => [res.run, ...list.filter((r) => r.id !== res.run.id)]);
      this.toast.success(`Subagent ${subId} (${res.run.id}) gestartet.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Subagent konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.spawningSubagent.set(false);
    }
  }

  async cancelSubagentRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.cancelSubagentRun(ws.id, runId);
      this.toast.show(`Subagent ${runId} gestoppt.`, { status: 'warning' });
      await this.refreshSubagentRuns();
    } catch {
      this.toast.error(`Subagent ${runId} konnte nicht gestoppt werden.`);
    }
  }

  applyQuickPrompt(mode: string, prompt: string): void {
    this.chatMode = mode;
    this.chatPrompt = prompt;
    this.contextPreview.set(null);
  }

  applyWorkflowTemplate(t: WorkflowTemplate): void {
    this.chatPrompt = t.prompt;
    if (t.mode) {
      this.chatMode = t.mode;
    }
    if (this.effectiveProvider() === 'antigravity' && t.recommendedModel) {
      this.selectedModel.set(t.recommendedModel);
      if (this.effortDisabled()) {
        this.selectedEffort.set('');
      } else if (t.recommendedEffort) {
        this.selectedEffort.set(t.recommendedEffort);
      }
    }
    this.contextPreview.set(null);
    this.toast.info(`Vorlage geladen: ${t.title}`);
  }

  buildContextOptions(): ContextOptions {
    return {
      includePolicies: this.ctxPolicies(),
      includeMemory: this.ctxMemory(),
      includeGraph: this.ctxGraph(),
      includeSSH: this.ctxSSH(),
    };
  }

  toggleContextOption(which: 'policies' | 'memory' | 'graph' | 'ssh', checked: boolean): void {
    switch (which) {
      case 'policies':
        this.ctxPolicies.set(checked);
        break;
      case 'memory':
        this.ctxMemory.set(checked);
        break;
      case 'graph':
        this.ctxGraph.set(checked);
        break;
      case 'ssh':
        this.ctxSSH.set(checked);
        break;
    }
    if (this.contextPreview()) {
      void this.loadContextPreview();
    }
  }

  async loadContextPreview(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.loadingPreview()) return;
    this.loadingPreview.set(true);
    try {
      const breakdown = await this.api.previewContext(ws.id, {
        prompt: this.chatPrompt,
        mode: this.chatMode,
        layerId: this.targetLayerId || undefined,
        context: this.buildContextOptions(),
      });
      if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
      this.contextPreview.set(breakdown);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Token-Vorschau konnte nicht geladen werden.';
      this.toast.error(msg);
    } finally {
      this.loadingPreview.set(false);
    }
  }

  clearComposer(): void {
    this.chatPrompt = '';
    this.contextPreview.set(null);
  }

  async sendChat(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.chatPrompt.trim() || this.sending()) return;
    this.sending.set(true);
    try {
      const provider = this.effectiveProvider();
      const model = this.selectedModel() || undefined;
      const effort = this.effortDisabled() ? undefined : (this.selectedEffort() || undefined);
      const context = this.buildContextOptions();

      if (this.targetLayerId) {
        await this.api.runLayerJob(ws.id, this.targetLayerId, {
          provider,
          model,
          effort,
          mode: this.chatMode,
          prompt: this.chatPrompt.trim(),
          context,
        });
        this.toast.success(`Auftrag direkt an Repo-Agent „${this.targetLayerId}“ übergeben.`);
      } else {
        await this.api.runJob(ws.id, {
          provider,
          model,
          effort,
          mode: this.chatMode,
          prompt: this.chatPrompt.trim(),
          context,
        });
        this.toast.success('Auftrag an Master-Orchestrator übergeben.');
      }
      this.chatPrompt = '';
      this.contextPreview.set(null);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Auftrag konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.sending.set(false);
    }
  }

  async startCrossRepoPipeline(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.chatPrompt.trim()) {
      this.toast.error('Bitte zuerst ein Feature oder eine Aufgabe im Textfeld beschreiben.');
      return;
    }
    if (this.sending()) return;
    this.sending.set(true);
    try {
      const startLayer =
        this.targetLayerId ||
        ws.layers?.find((l) => l.role === 'backend')?.id ||
        ws.layers?.[0]?.id ||
        '';
      const res = await this.api.startPipeline(ws.id, {
        startLayer,
        ticket: this.chatPrompt.trim(),
        autoRetry: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.chatPrompt = '';
      this.contextPreview.set(null);
      this.toast.success(`Cross-Repo-Pipeline ${res.run.id} gestartet!`);
      await this.router.navigateByUrl('/pipelines');
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pipeline konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.sending.set(false);
    }
  }

  async triggerQuickAction(mode: 'round' | 'verifier' | 'new_round'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.sending()) return;
    this.sending.set(true);
    try {
      await this.api.runJob(ws.id, {
        provider: this.effectiveProvider(),
        model: this.selectedModel() || undefined,
        effort: this.effortDisabled() ? undefined : (this.selectedEffort() || undefined),
        mode,
        prompt: '',
        context: this.buildContextOptions(),
      });
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
      this.toast.success(`Aktion „${mode}“ eingereiht.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Fehler beim Starten.';
      this.toast.error(msg);
    } finally {
      this.sending.set(false);
    }
  }

  async stopKill(clearQueue: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.stopWorkspace(ws.id, clearQueue);
      await this.state.refreshWorkspaces();
      void this.refreshJobHistory();
      this.toast.show(clearQueue ? 'Prozess & Warteschlange gestoppt.' : 'Aktiver Prozess gestoppt.', {
        status: 'warning',
      });
    } catch {
      this.toast.error('Kill-Switch fehlgeschlagen.');
    }
  }

  async cancelQueued(jobId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.cancelQueuedJob(ws.id, jobId);
      await this.state.refreshWorkspaces();
    } catch {
      this.toast.error('Job konnte nicht aus der Warteschlange entfernt werden.');
    }
  }

  exportSessionMarkdown(): void {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      this.toast.error('Kein aktiver Workspace für den Markdown-Export ausgewählt.');
      return;
    }

    const now = new Date();
    const dateDisplay = now.toLocaleString('de-DE', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
    const dateSlug = now.toISOString().replace(/[:.]/g, '-').slice(0, 19);
    const wsSlug =
      ws.name
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-+|-+$/g, '') || 'workspace';
    const filename = `zenit-ops-session-${wsSlug}-${dateSlug}.md`;

    const provider = this.effectiveProvider();
    const model = this.selectedModel() || 'Auto';
    const effort = !this.effortDisabled() && this.selectedEffort() ? ` (${this.selectedEffort()})` : '';
    const events = this.filteredEvents();
    const activeFilter = this.typeFilter();
    const query = this.searchQuery().trim();

    const lines: string[] = [
      `# Zenit Ops Session-Report: ${ws.name}`,
      '',
      `- **Datum:** ${dateDisplay} (${now.toISOString()})`,
      `- **Workspace-Pfad:** \`${ws.path}\``,
      `- **Gruppe:** ${ws.group || 'Standard'}`,
      `- **Aktiver Provider / Modell:** \`${provider}\` · \`${model}\`${effort}`,
      `- **Runtime-Status:** ${ws.runtime.status}`,
      `- **Gefilterte Events:** ${events.length} (Typ-Filter: \`${activeFilter}\`${query ? `, Suche: \`${query}\`` : ''})`,
      '',
      '## Live-Comms-Stream (Events)',
      '',
    ];

    if (events.length === 0) {
      lines.push('_Keine gefilterten Events in dieser Session vorhanden._', '');
    } else {
      const grouped = new Map<string, BusEvent[]>();
      for (const ev of events) {
        const key = `${ev.type || 'event'} · ${ev.agentName || 'master'}`;
        const bucket = grouped.get(key);
        if (bucket) {
          bucket.push(ev);
        } else {
          grouped.set(key, [ev]);
        }
      }

      for (const [groupLabel, groupEvents] of grouped.entries()) {
        lines.push(`### ${groupLabel} (${groupEvents.length})`, '');
        for (const ev of groupEvents) {
          const ts = this.formatTime(ev.timestamp);
          const agent = ev.agentName || 'master';
          const evProvider = ev.provider || provider;
          const cleanMessage = (ev.message || '').replace(/\r\n/g, '\n').trim();
          lines.push(`- **[${ts}]** \`${ev.type}\` · **${agent}** (\`${evProvider}\`)`);
          if (cleanMessage) {
            for (const msgLine of cleanMessage.split('\n')) {
              lines.push(`  > ${msgLine}`);
            }
          }
        }
        lines.push('');
      }
    }

    const handoffRaw = this.handoffContent().trim();
    if (handoffRaw) {
      const maxChars = 4000;
      const snippet =
        handoffRaw.length > maxChars
          ? `${handoffRaw.slice(0, maxChars)}\n\n... (gekürzt, vollständig in HANDOFF.md)`
          : handoffRaw;
      lines.push('## Aktuelles HANDOFF.md (Auszug)', '', snippet, '');
    }

    const markdown = lines.join('\n');
    const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    URL.revokeObjectURL(url);

    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(markdown).catch(() => undefined);
    }

    this.toast.success(`Session-Report exportiert (${filename}) & in Zwischenablage kopiert.`);
  }

  eventClass(ev: BusEvent): string {
    if (ev.type === 'error' || ev.type === 'stderr') return 'ops-event--error';
    if (ev.type === 'metric') return 'ops-event--metric';
    if (ev.agentName === 'user') return 'ops-event--user';
    switch (ev.provider) {
      case 'claude-code':
        return 'ops-event--claude';
      case 'antigravity':
        return 'ops-event--antigravity';
      case 'codex':
        return 'ops-event--codex';
      case 'gemini-cli':
        return 'ops-event--gemini';
      default:
        return '';
    }
  }

  eventBadgeStatus(ev: BusEvent): ZBadgeStatus {
    switch (ev.type) {
      case 'error':
      case 'stderr':
        return 'danger';
      case 'handoff':
        return 'success';
      case 'tool_call':
      case 'task':
        return 'info';
      case 'metric':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  formatTime(ts: string): string {
    try {
      return new Date(ts).toLocaleTimeString('de-DE');
    } catch {
      return ts;
    }
  }
}
