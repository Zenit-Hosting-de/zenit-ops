import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { AgentFile, BusEvent } from '../../core/models';

@Component({
  selector: 'app-mission-control',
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
    ZTabGroup,
    ZTabPanel,
    ZAlert,
    ZEmptyState,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Mission Control"
      [sub]="state.selectedWorkspace() ? state.selectedWorkspace()!.name + ' — ' + state.selectedWorkspace()!.path : 'Multi-Agent-Orchestrierung & Live-Comms-Bus'"
    >
      <a zBtn="secondary" size="sm" routerLink="/setup">
        <z-icon name="add_circle" size="sm" />
        Projekt &amp; Session
      </a>
      @if (state.selectedWorkspace(); as ws) {
        <button zBtn="primary" size="sm" (click)="triggerQuickAction('round')">
          <z-icon name="play_arrow" size="sm" />
          Runde starten
        </button>
        <button zBtn="secondary" size="sm" (click)="triggerQuickAction('verifier')">
          <z-icon name="verified" size="sm" />
          Verifier prüfen
        </button>
        <button zBtn="secondary" size="sm" (click)="triggerQuickAction('new_round')">
          <z-icon name="restart_alt" size="sm" />
          Neue Runde
        </button>
        <button
          zBtn="danger"
          size="sm"
          [disabled]="ws.runtime.status !== 'RUNNING' && ws.runtime.queue.length === 0"
          (click)="stopKill(false)"
        >
          <z-icon name="stop_circle" size="sm" />
          Stop / Kill
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Willkommen bei Zenit Ops">
        Richte dein erstes Projekt in 3 geführten Schritten ein — inkl. automatischer Git-Repo-Suche, Harness-Setup (ohne Claude-Dateien anzufassen) und fertiger Session-Vorlagen.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Geführte Einrichtung starten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;

      @if (ws.runtime.status === 'BLOCKED' && ws.runtime.blockReason) {
        <z-alert status="danger" title="Workspace pausiert (Budget-Wächter)">
          {{ ws.runtime.blockReason }}
        </z-alert>
      }

      <div class="ops-grid-2">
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
                [ngModel]="searchQuery()"
                (ngModelChange)="searchQuery.set($event)"
                placeholder="Stream filtern..."
              />
            </div>

            <div class="ops-stream" aria-live="polite">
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
                    <select id="mc-provider" name="chatProvider" [(ngModel)]="chatProvider">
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
              </div>

              <z-field
                label="Auftrag an den Agenten"
                for="mc-prompt"
                hint="Subagents antworten niemals direkt an den Nutzer — alle Rückfragen konsolidiert der Master."
              >
                <textarea
                  zInput
                  id="mc-prompt"
                  name="chatPrompt"
                  rows="3"
                  [(ngModel)]="chatPrompt"
                  placeholder="Beschreibe den nächsten Entwicklungsschritt oder ein Cross-Repo-Feature..."
                ></textarea>
              </z-field>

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
                <button zBtn="ghost" type="button" (click)="chatPrompt = ''">Leeren</button>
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
                  <div>
                    <div class="title-sm z-mono">{{ job.id }} · {{ job.provider }}</div>
                    <div class="caption z-muted">{{ job.mode }} ({{ job.agentName }})</div>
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
                      <div>
                        <div class="body-sm z-mono">{{ q.id }} · {{ q.provider }}</div>
                        <div class="caption z-muted">{{ q.mode }}</div>
                      </div>
                      <button zBtn="ghost" size="sm" (click)="cancelQueued(q.id)">Entfernen</button>
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>

          <z-panel title="Harness-Dateien & Subagents">
            <button zBtn="ghost" size="sm" zPanelActions (click)="loadDocs(ws.id)">Neu laden</button>

            <z-tab-group ariaLabel="Harness-Dokumente" [(value)]="activeDocTab">
              <z-tab-panel value="handoff" label="HANDOFF.md">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <textarea
                    zInput
                    class="ops-editor"
                    [ngModel]="handoffContent()"
                    (ngModelChange)="handoffContent.set($event)"
                    placeholder="# HANDOFF.md"
                  ></textarea>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" (click)="saveDoc('HANDOFF.md', handoffContent())">
                      HANDOFF.md speichern
                    </button>
                  </div>
                </div>
              </z-tab-panel>

              <z-tab-panel value="contracts" label="CONTRACTS.md">
                <div class="z-stack" style="padding-top: var(--space-3);">
                  <textarea
                    zInput
                    class="ops-editor"
                    [ngModel]="contractsContent()"
                    (ngModelChange)="contractsContent.set($event)"
                    placeholder="# CONTRACTS.md"
                  ></textarea>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" (click)="saveDoc('CONTRACTS.md', contractsContent())">
                      CONTRACTS.md speichern
                    </button>
                  </div>
                </div>
              </z-tab-panel>

              <z-tab-panel value="subagents" label="Subagents">
                <div class="z-stack" style="padding-top: var(--space-3);">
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

                  @if (selectedAgentName()) {
                    <textarea
                      zInput
                      class="ops-editor"
                      [ngModel]="selectedAgentContent()"
                      (ngModelChange)="selectedAgentContent.set($event)"
                    ></textarea>
                    <div class="z-cluster">
                      <button zBtn="primary" size="sm" (click)="saveSubagent()">
                        .agents/agents/{{ selectedAgentName() }} speichern
                      </button>
                    </div>
                  } @else {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine Subagent-Dateien gefunden. Führe das 1-Klick Harness-Setup unter „Repos &amp; Git“ aus oder lege einen neuen Subagent an.
                    </p>
                  }
                </div>
              </z-tab-panel>
            </z-tab-group>
          </z-panel>
        </div>
      </div>
    }
  `,
})
export class MissionControlComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly typeFilter = signal<string>('all');
  readonly searchQuery = signal<string>('');
  readonly sending = signal<boolean>(false);

  targetLayerId = '';
  chatProvider = 'claude-code';
  chatMode = 'chat';
  chatPrompt = '';

  activeDocTab = 'handoff';
  readonly handoffContent = signal<string>('');
  readonly contractsContent = signal<string>('');
  readonly subagents = signal<AgentFile[]>([]);
  readonly selectedAgentName = signal<string>('');
  readonly selectedAgentContent = signal<string>('');
  newAgentName = '';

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

  constructor() {
    effect(() => {
      const prov = this.state.activeProvider();
      if (prov) this.chatProvider = prov;
    });

    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        this.targetLayerId = '';
        void this.loadDocs(ws.id);
      }
    });
  }

  onTargetLayerChange(layerId: string): void {
    const ws = this.state.selectedWorkspace();
    const layer = ws?.layers?.find((l) => l.id === layerId);
    if (layer?.provider) {
      this.chatProvider = layer.provider;
    }
  }

  async loadDocs(workspaceId: string): Promise<void> {
    try {
      const [h, c, a] = await Promise.all([
        this.api.readDoc(workspaceId, 'HANDOFF.md'),
        this.api.readDoc(workspaceId, 'CONTRACTS.md'),
        this.api.listSubagents(workspaceId),
      ]);
      this.handoffContent.set(h.content ?? '');
      this.contractsContent.set(c.content ?? '');
      const list = a.agents ?? [];
      this.subagents.set(list);
      if (list.length > 0) {
        this.selectedAgentName.set(list[0].name);
        this.selectedAgentContent.set(list[0].content);
      } else {
        this.selectedAgentName.set('');
        this.selectedAgentContent.set('');
      }
    } catch {
      // ignore if workspace not initialized yet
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
    this.subagents.update((list) => [...list, { name, path: `.agents/agents/${name}`, content: template }]);
    this.selectedAgentName.set(name);
    this.selectedAgentContent.set(template);
  }

  async saveDoc(name: 'HANDOFF.md' | 'CONTRACTS.md', content: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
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
    try {
      await this.api.saveSubagent(ws.id, name, this.selectedAgentContent());
      this.toast.success(`Subagent ${name} gespeichert.`);
      await this.loadDocs(ws.id);
    } catch (err) {
      this.toast.error(`Fehler beim Speichern: ${String(err)}`);
    }
  }

  applyQuickPrompt(mode: string, prompt: string): void {
    this.chatMode = mode;
    this.chatPrompt = prompt;
  }

  async sendChat(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.chatPrompt.trim()) return;
    this.sending.set(true);
    try {
      if (this.targetLayerId) {
        await this.api.runLayerJob(ws.id, this.targetLayerId, {
          provider: this.chatProvider,
          mode: this.chatMode,
          prompt: this.chatPrompt.trim(),
        });
        this.toast.success(`Auftrag direkt an Repo-Agent „${this.targetLayerId}“ übergeben.`);
      } else {
        await this.api.runJob(ws.id, {
          provider: this.chatProvider,
          mode: this.chatMode,
          prompt: this.chatPrompt.trim(),
        });
        this.toast.success('Auftrag an Master-Orchestrator übergeben.');
      }
      this.chatPrompt = '';
      await this.state.refreshWorkspaces();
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
    if (!ws) return;
    try {
      await this.api.runJob(ws.id, {
        provider: this.chatProvider || this.state.activeProvider(),
        mode,
        prompt: '',
      });
      await this.state.refreshWorkspaces();
      this.toast.success(`Aktion „${mode}“ eingereiht.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Fehler beim Starten.';
      this.toast.error(msg);
    }
  }

  async stopKill(clearQueue: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.stopWorkspace(ws.id, clearQueue);
      await this.state.refreshWorkspaces();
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
