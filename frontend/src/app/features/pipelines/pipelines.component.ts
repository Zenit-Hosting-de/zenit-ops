import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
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
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { LayerConfig, LayerExecution, LayerState, PipelineRun } from '../../core/models';

@Component({
  selector: 'app-pipelines',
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
    ZToggle,
    ZAlert,
    ZEmptyState,
    ZTabGroup,
    ZTabPanel,
    ZTableContainer,
    ZTable,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Pipelines & Ebenen"
      [sub]="state.selectedWorkspace() ? 'Multi-Layer-Orchestrierung für ' + state.selectedWorkspace()!.name + ' (ephemere Agent-Sessions)' : 'Konfigurierbarer Layer-Graph & ephemere Multi-Agent-Pipelines'"
    >
      @if (state.selectedWorkspace(); as ws) {
        <button zBtn="secondary" size="sm" (click)="applyFullstackPreset()">
          <z-icon name="auto_fix_high" size="sm" />
          Preset: Fullstack + UI-Lib (Backend → Frontend ↔ zenit-ui)
        </button>
        @if (activeRun(); as run) {
          @if (isRunActive(run)) {
            <button zBtn="danger" size="sm" (click)="abortRun(run.id)">
              <z-icon name="stop_circle" size="sm" />
              Pipeline abbrechen
            </button>
          }
        }
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Workspace ausgewählt">
        Wähle links einen Workspace aus oder lege unter „Repos &amp; Git“ ein lokales Repository an.
        <a zBtn="primary" routerLink="/repos" zEmptyAction>Workspace hinzufügen</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;

      <!-- Prominent Approval Banner when a layer awaits explicit approval -->
      @if (activeRun(); as run) {
        @if (run.status === 'AWAITING_APPROVAL' && run.pendingApproval; as ap) {
          <section class="ops-approval-banner" role="region" aria-label="Upstream-Freigabe erforderlich">
            <div class="ops-pipe-node__head">
              <div class="z-cluster">
                <z-badge status="warning" [dot]="true">FREIGABE ERFORDERLICH</z-badge>
                <span class="title-sm">
                  {{ ap.fromLayer }} → {{ ap.targetLayer }}
                </span>
                @if (ap.targetBranch) {
                  <span class="caption z-mono z-muted">Ziel-Branch: {{ ap.targetBranch }}</span>
                }
              </div>
              <span class="caption z-mono">Hops: {{ run.hopCount }}/{{ run.maxHops }}</span>
            </div>

            <p class="body-sm" style="margin: 0;">
              <strong>Upstream-Anforderung:</strong> {{ ap.request }}
            </p>

            <div class="z-cluster">
              <button zBtn="primary" size="sm" [loading]="acting()" (click)="decideApproval(run.id, true)">
                <z-icon name="check_circle" size="sm" />
                Auf Feature-Branch starten
              </button>
              <button zBtn="danger" size="sm" [loading]="acting()" (click)="decideApproval(run.id, false)">
                <z-icon name="cancel" size="sm" />
                Ablehnen
              </button>
            </div>
          </section>
        }

        @if (run.status === 'BLOCKED' && run.blockedReason) {
          <z-alert status="warning" [title]="'Pipeline blockiert auf Ebene ' + (run.blockedLayer || '')">
            {{ run.blockedReason }}
          </z-alert>
        }

        @if (run.status === 'ABORTED' && run.abortReason) {
          <z-alert status="danger" title="Pipeline abgebrochen">
            {{ run.abortReason }}
          </z-alert>
        }
      }

      <z-tab-group ariaLabel="Pipeline Ansichten" [(value)]="activeTab">
        <!-- TAB 1: Live Pipeline View -->
        <z-tab-panel value="live" label="Live-Pipeline-View">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <!-- Start New Pipeline Run -->
            <z-panel title="Neue Multi-Layer-Pipeline starten">
              @if (layers().length === 0) {
                <z-alert status="info" title="Noch keine Ebenen konfiguriert">
                  Nutze oben das 1-Klick-Preset „Fullstack + UI-Lib (Backend → Frontend ↔ zenit-ui)“ oder wechsle zum Tab „Layer-Konfigurator“.
                </z-alert>
              } @else {
                <form class="z-stack" (ngSubmit)="startPipeline()">
                  <div class="ops-form-row">
                    <z-field label="Start-Ebene" for="pipe-start-layer">
                      <z-select>
                        <select id="pipe-start-layer" name="startLayer" [(ngModel)]="startLayer">
                          @for (l of layers(); track l.id) {
                            <option [value]="l.id">{{ l.name }} ({{ l.id }})</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Aktiven Run anzeigen" for="pipe-run-select">
                      <z-select>
                        <select
                          id="pipe-run-select"
                          [ngModel]="selectedRunId()"
                          (ngModelChange)="selectedRunId.set($event)"
                          name="selectedRun"
                        >
                          @if (state.activePipelineRuns().length === 0) {
                            <option value="">Noch kein Run gestartet</option>
                          } @else {
                            @for (r of state.activePipelineRuns(); track r.id) {
                              <option [value]="r.id">{{ r.id }} · {{ r.status }} · {{ r.ticket.slice(0, 40) }}</option>
                            }
                          }
                        </select>
                      </z-select>
                    </z-field>
                  </div>

                  <z-field
                    label="Ticket / Aufgabenbeschreibung"
                    for="pipe-ticket"
                    hint="Jede Ebene startet eine frische, isolierte Agent-Session nur mit Ticket + kompaktem Contract-Diff."
                  >
                    <textarea
                      zInput
                      id="pipe-ticket"
                      name="ticket"
                      rows="2"
                      [(ngModel)]="ticketPrompt"
                      placeholder="z. B. Neuen Endpunkt für Server-Snapshots im Backend bauen und im Frontend mit Danger-Dialog anbinden"
                    ></textarea>
                  </z-field>

                  <div class="z-cluster">
                    <button zBtn="primary" type="submit" [loading]="starting()">
                      <z-icon name="play_arrow" size="sm" />
                      Pipeline starten
                    </button>
                    <z-toggle [(checked)]="autoRetry" ariaLabel="Automatischer Retry bei postHook-Fehler" />
                    <span class="body-sm z-muted">Optional: 1× Auto-Retry bei fehlgeschlagenem postHook</span>
                  </div>
                </form>
              }
            </z-panel>

            <!-- Visual Connected Layer Chain -->
            <z-panel title="Visuelle Ebenen-Kette">
              @if (activeRun(); as run) {
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="runBadgeStatus(run.status)" [dot]="true">{{ run.status }}</z-badge>
                  <z-badge status="neutral">Hops: {{ run.hopCount }}/{{ run.maxHops }}</z-badge>
                  <span class="caption z-mono z-muted">{{ run.id }}</span>
                </div>
              } @else {
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">Hops: 0/{{ maxHopsPreview() }}</z-badge>
                </div>
              }

              @if (layers().length === 0) {
                <p class="body-sm z-muted" style="margin: 0;">Keine Ebenen definiert.</p>
              } @else {
                <div class="ops-pipe-chain">
                  @for (l of layers(); track l.id; let idx = $index; let last = $last) {
                    @let exec = layerExec(l.id);
                    <div class="ops-pipe-step">
                      <article class="ops-pipe-node" [class]="nodeClass(exec?.status ?? 'IDLE')">
                        <div class="ops-pipe-node__head">
                          <div>
                            <div class="z-cluster">
                              <span class="title-sm">{{ l.name }}</span>
                              @if (l.role || exec?.role) {
                                <z-badge status="neutral">{{ exec?.role || l.role }}</z-badge>
                              }
                            </div>
                            <div class="caption z-mono z-subtle">{{ l.id }} · {{ exec?.provider || l.provider || ws.defaultProvider }}</div>
                            <div class="caption z-mono z-subtle">{{ exec?.repoPath || l.path }}</div>
                          </div>
                          <z-badge [status]="layerBadgeStatus(exec?.status ?? 'IDLE')" [dot]="true">
                            {{ exec?.status ?? 'IDLE' }}
                          </z-badge>
                        </div>

                        <div class="ops-pipe-meta caption">
                          <div class="z-cluster">
                            @if (exec?.branch) {
                              <z-badge status="info">{{ exec!.branch }}</z-badge>
                            } @else if (l.autoBranchPrefix) {
                              <span class="z-mono z-subtle">Auto-Branch: {{ l.autoBranchPrefix }}*</span>
                            }
                            @if (exec?.dirtyWarning) {
                              <z-badge status="warning">Dirty Tree</z-badge>
                            }
                            @if (l.requireApproval) {
                              <z-badge status="warning">Freigabe nötig</z-badge>
                            }
                            @if (l.triggerOnlyOnContractChange) {
                              <z-badge status="neutral">Nur bei API-Änderung</z-badge>
                            }
                            @if (exec?.contractChanged) {
                              <z-badge status="info">API geändert ({{ exec!.changedApiFiles?.length ?? 0 }})</z-badge>
                            }
                          </div>

                          <div class="z-cluster z-muted">
                            @if (exec && exec.runtimeSec > 0) {
                              <span class="z-mono">Laufzeit: {{ formatSec(exec.runtimeSec) }}&nbsp;s</span>
                            }
                            @if (l.postHook) {
                              <span class="z-mono">Hook: {{ l.postHook }}</span>
                            }
                            @if (exec?.hookStatus) {
                              <z-badge [status]="exec!.hookStatus === 'PASSED' ? 'success' : exec!.hookStatus === 'FAILED' ? 'danger' : 'info'">
                                Hook {{ exec!.hookStatus }}
                              </z-badge>
                            }
                          </div>

                          @if (l.triggers.length > 0 || l.canRequest.length > 0) {
                            <div class="z-cluster z-subtle z-mono">
                              @if (l.triggers.length > 0) {
                                <span>→ {{ l.triggers.join(', ') }}</span>
                              }
                              @if (l.canRequest.length > 0) {
                                <span>↔ req: {{ l.canRequest.join(', ') }}</span>
                              }
                            </div>
                          }
                        </div>

                        @if (exec?.changedApiFiles && exec!.changedApiFiles!.length > 0) {
                          <div class="caption z-mono z-muted">
                            API-Dateien: {{ exec!.changedApiFiles!.join(', ') }}
                          </div>
                        }

                        @if (exec?.contractChanged && exec?.contractSnippet) {
                          <pre class="ops-pipe-log mono-sm">{{ exec!.contractSnippet }}</pre>
                        }

                        @if (exec?.summary) {
                          <p class="caption z-muted" style="margin: 0;">{{ exec!.summary }}</p>
                        }

                        @if (exec?.lastError) {
                          <p class="caption" style="margin: 0;">{{ exec!.lastError }}</p>
                        }

                        @if (exec?.hookOutput && exec?.hookStatus === 'FAILED') {
                          <pre class="ops-pipe-log mono-sm">{{ exec!.hookOutput }}</pre>
                        }

                        @if (activeRun(); as run) {
                          <div class="z-cluster">
                            @if (exec && (exec.status === 'FAILED_HOOK' || exec.status === 'FAILED' || exec.status === 'BLOCKED')) {
                              <button zBtn="primary" size="sm" [loading]="acting()" (click)="retryLayer(run.id, l.id)">
                                <z-icon name="replay" size="sm" />
                                Mit Fehler-Log neu versuchen (Retry)
                              </button>
                            }
                            @if (exec && (exec.status === 'RUNNING' || exec.status === 'HOOK_RUNNING' || exec.status === 'WAITING_UPSTREAM')) {
                              <button zBtn="danger" size="sm" [loading]="acting()" (click)="abortRun(run.id)">
                                Abbrechen
                              </button>
                            }
                          </div>
                        }
                      </article>

                      @if (!last) {
                        <span class="ops-pipe-connector" aria-hidden="true">{{ connectorSymbol(l, layers()[idx + 1]) }}</span>
                      }
                    </div>
                  }
                </div>
              }
            </z-panel>

            <!-- Transition History -->
            @if (activeRun(); as run) {
              @if (run.history.length > 0) {
                <z-panel title="Zustandsübergänge (Event-Bus-Protokoll)">
                  <z-table-container ariaLabel="Pipeline Zustandsübergänge">
                    <table zTable>
                      <thead>
                        <tr>
                          <th>Zeit</th>
                          <th>Ebene</th>
                          <th>Status</th>
                          <th>Meldung</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (h of run.history; track h.timestamp + h.layerId + h.state + h.message) {
                          <tr>
                            <td class="z-mono caption">{{ formatTime(h.timestamp) }}</td>
                            <td class="z-mono">{{ h.layerId }}</td>
                            <td>
                              <z-badge [status]="layerBadgeStatus(h.state)">{{ h.state }}</z-badge>
                            </td>
                            <td>{{ h.message }}</td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                </z-panel>
              }
            }
          </div>
        </z-tab-panel>

        <!-- TAB 2: No-Code Layer Configurator -->
        <z-tab-panel value="config" label="Layer-Konfigurator">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <z-panel title="Konfigurierte Ebenen (~/.zenit-ops/config.json)">
              <div class="z-cluster" zPanelActions>
                <button zBtn="secondary" size="sm" (click)="applyFullstackPreset()">
                  1-Klick-Preset: Fullstack + UI-Lib
                </button>
                <button zBtn="primary" size="sm" [loading]="savingLayers()" (click)="saveLayers()">
                  Änderungen speichern
                </button>
              </div>

              <z-table-container ariaLabel="Konfigurierte Ebenen">
                <table zTable>
                  <thead>
                    <tr>
                      <th>ID / Name</th>
                      <th>Pfad</th>
                      <th>Provider / Modell</th>
                      <th>postHook</th>
                      <th>Triggers / canRequest</th>
                      <th>Schutz</th>
                      <th>Aktion</th>
                    </tr>
                  </thead>
                  <tbody>
                    @if (layers().length === 0) {
                      <tr>
                        <td colspan="7" class="z-muted">Noch keine Ebenen angelegt.</td>
                      </tr>
                    } @else {
                      @for (l of layers(); track l.id; let idx = $index) {
                        <tr>
                          <td>
                            <div class="z-cluster">
                              <span class="title-sm">{{ l.name }}</span>
                              @if (l.role) {
                                <z-badge status="info">{{ l.role }}</z-badge>
                              }
                            </div>
                            <div class="caption z-mono z-subtle">{{ l.id }}</div>
                          </td>
                          <td class="z-mono caption">{{ l.path || '.' }}</td>
                          <td class="z-mono caption">{{ l.provider || 'Standard' }}{{ l.model ? ' / ' + l.model : '' }}</td>
                          <td class="z-mono caption">{{ l.postHook || '—' }}</td>
                          <td class="z-mono caption">
                            → {{ l.triggers.join(', ') || '—' }}<br />
                            ↔ {{ l.canRequest.join(', ') || '—' }}
                          </td>
                          <td>
                            <div class="z-cluster">
                              @if (l.requireApproval) {
                                <z-badge status="warning">Approval</z-badge>
                              }
                              @if (l.triggerOnlyOnContractChange) {
                                <z-badge status="info">API-Trigger</z-badge>
                              }
                              <z-badge status="neutral">Hops {{ l.maxHops }}</z-badge>
                            </div>
                          </td>
                          <td>
                            <div class="z-cluster">
                              <button zBtn="ghost" size="sm" (click)="editLayer(l)">Bearbeiten</button>
                              <button zBtn="danger" size="sm" (click)="removeLayer(idx)">Löschen</button>
                            </div>
                          </td>
                        </tr>
                      }
                    }
                  </tbody>
                </table>
              </z-table-container>
            </z-panel>

            <z-panel [title]="editingExisting() ? 'Ebene bearbeiten: ' + formId : 'Neue Ebene hinzufügen'">
              <form class="z-stack" (ngSubmit)="upsertLayerFromForm()">
                <div class="ops-form-row">
                  <z-field label="Layer-ID" for="lc-id">
                    <input zInput id="lc-id" name="id" [mono]="true" [(ngModel)]="formId" placeholder="z. B. backend, frontend, zenit-ui" />
                  </z-field>
                  <z-field label="Anzeigename" for="lc-name">
                    <input zInput id="lc-name" name="name" [(ngModel)]="formName" placeholder="z. B. Backend API" />
                  </z-field>
                  <z-field label="Rolle im Projekt" for="lc-role">
                    <z-select>
                      <select id="lc-role" name="role" [(ngModel)]="formRole">
                        <option value="">Keine spezifische Rolle</option>
                        <option value="backend">Backend / API</option>
                        <option value="frontend">Frontend / Web-App</option>
                        <option value="ui-lib">UI-Bibliothek (z. B. zenit-ui)</option>
                        <option value="service">Microservice / Worker</option>
                        <option value="infra">Infrastruktur / DevOps</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Lokaler Pfad (relativ oder absolut)" for="lc-path">
                    <input zInput id="lc-path" name="path" [mono]="true" [(ngModel)]="formPath" placeholder="z. B. /pfad/zu/backend oder ../zenit-ui" />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field label="Provider-Override (eigener Agent)" for="lc-provider">
                    <z-select>
                      <select id="lc-provider" name="provider" [(ngModel)]="formProvider">
                        <option value="">Workspace-Standard verwenden</option>
                        <option value="antigravity">Antigravity (agy)</option>
                        <option value="claude-code">Claude Code (claude)</option>
                        <option value="codex">Codex CLI (codex)</option>
                        <option value="gemini-cli">Gemini CLI (gemini)</option>
                        <option value="custom">Custom CLI</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Modell-Override (optional)" for="lc-model">
                    <input zInput id="lc-model" name="model" [mono]="true" [(ngModel)]="formModel" placeholder="z. B. claude-sonnet-4-5" />
                  </z-field>
                  <z-field label="Contract-Datei (optional)" for="lc-contract">
                    <input zInput id="lc-contract" name="contractFile" [mono]="true" [(ngModel)]="formContractFile" placeholder="CONTRACTS.md" />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field label="postHook Shell-Befehl" for="lc-hook">
                    <input zInput id="lc-hook" name="postHook" [mono]="true" [(ngModel)]="formPostHook" placeholder="go test ./... oder npm run build" />
                  </z-field>
                  <z-field label="Auto-Branch-Prefix (schützt main)" for="lc-branch">
                    <input zInput id="lc-branch" name="autoBranchPrefix" [mono]="true" [(ngModel)]="formAutoBranchPrefix" placeholder="feat/agent-" />
                  </z-field>
                  <z-field label="maxHops (Zyklusschutz)" for="lc-hops">
                    <input zInput id="lc-hops" name="maxHops" type="number" min="1" max="10" [mono]="true" [(ngModel)]="formMaxHops" />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field label="triggers (kommagetrennte Layer-IDs)" for="lc-triggers" hint="Startet diese Ebenen automatisch nach DONE + grünem postHook.">
                    <input zInput id="lc-triggers" name="triggers" [mono]="true" [(ngModel)]="formTriggers" placeholder="frontend" />
                  </z-field>
                  <z-field label="canRequest (kommagetrennte Upstream-IDs)" for="lc-req" hint="Upstream-Ebenen, die diese Ebene anfordern darf (z. B. Frontend → zenit-ui, aber Backend nicht).">
                    <input zInput id="lc-req" name="canRequest" [mono]="true" [(ngModel)]="formCanRequest" placeholder="zenit-ui, backend" />
                  </z-field>
                  <z-field label="watchPatterns (API-/Contract-Pfade)" for="lc-watch" hint="Kommagetrennte Pfade/Muster für automatische API-Diff-Erkennung (z. B. api/, openapi, dto).">
                    <input zInput id="lc-watch" name="watchPatterns" [mono]="true" [(ngModel)]="formWatchPatterns" placeholder="api/, routes/, openapi, dto, CONTRACTS.md" />
                  </z-field>
                </div>

                <div class="z-stack">
                  <div class="z-cluster">
                    <z-toggle [(checked)]="formTriggerOnlyOnContractChange" ariaLabel="Downstream nur bei API-Änderung starten" />
                    <span class="body-sm">Downstream nur bei API-/Contract-Änderung triggern (<code>triggerOnlyOnContractChange</code> — spart Tokens bei rein internen Refactorings)</span>
                  </div>
                  <div class="z-cluster">
                    <z-toggle [(checked)]="formRequireApproval" ariaLabel="Freigabe vor Start erforderlich" />
                    <span class="body-sm">Freigabe vor Start erforderlich (<code>requireApproval</code> — empfohlen für Shared Libraries wie zenit-ui)</span>
                  </div>
                </div>

                <div class="z-cluster">
                  <button zBtn="primary" type="submit">
                    {{ editingExisting() ? 'Ebene aktualisieren' : 'Ebene zur Liste hinzufügen' }}
                  </button>
                  <button zBtn="ghost" type="button" (click)="resetForm()">Formular zurücksetzen</button>
                </div>
              </form>
            </z-panel>
          </div>
        </z-tab-panel>
      </z-tab-group>
    }
  `,
})
export class PipelinesComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  activeTab = 'live';
  readonly layers = signal<LayerConfig[]>([]);
  readonly selectedRunId = signal<string>('');
  readonly starting = signal<boolean>(false);
  readonly acting = signal<boolean>(false);
  readonly savingLayers = signal<boolean>(false);
  readonly editingExisting = signal<boolean>(false);

  startLayer = '';
  ticketPrompt = '';
  autoRetry = false;

  // Layer editor form fields
  formId = '';
  formName = '';
  formRole = '';
  formPath = '.';
  formProvider = '';
  formModel = '';
  formPostHook = '';
  formContractFile = 'CONTRACTS.md';
  formWatchPatterns = '';
  formTriggerOnlyOnContractChange = false;
  formTriggers = '';
  formCanRequest = '';
  formRequireApproval = false;
  formAutoBranchPrefix = 'feat/agent-';
  formMaxHops = 2;

  readonly activeRun = computed<PipelineRun | null>(() => {
    const runs = this.state.activePipelineRuns();
    if (!runs.length) return null;
    const id = this.selectedRunId();
    return runs.find((r) => r.id === id) ?? runs[0];
  });

  readonly maxHopsPreview = computed<number>(() => {
    const list = this.layers();
    if (!list.length) return 2;
    return list[0].maxHops || 2;
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        void this.loadWorkspacePipelineData(ws.id);
      } else {
        this.layers.set([]);
      }
    });
  }

  async loadWorkspacePipelineData(workspaceId: string): Promise<void> {
    try {
      const [layerRes] = await Promise.all([
        this.api.getLayers(workspaceId),
        this.state.loadPipelineRuns(workspaceId),
      ]);
      const list = layerRes.layers ?? [];
      this.layers.set(list);
      if (list.length > 0 && !list.some((l) => l.id === this.startLayer)) {
        this.startLayer = list[0].id;
      }
    } catch {
      this.layers.set([]);
    }
  }

  layerExec(layerId: string): LayerExecution | null {
    const run = this.activeRun();
    if (!run?.layers) return null;
    return run.layers[layerId] ?? null;
  }

  connectorSymbol(curr: LayerConfig, next: LayerConfig): string {
    const bidir = curr.canRequest.includes(next.id) || next.canRequest.includes(curr.id);
    if (bidir) return '↔';
    if (curr.triggers.includes(next.id)) return '→';
    return '·';
  }

  isRunActive(run: PipelineRun): boolean {
    return run.status === 'RUNNING' || run.status === 'AWAITING_APPROVAL' || run.status === 'BLOCKED';
  }

  async startPipeline(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!this.ticketPrompt.trim()) {
      this.toast.error('Bitte ein Ticket / eine Aufgabenbeschreibung eingeben.');
      return;
    }
    this.starting.set(true);
    try {
      const res = await this.api.startPipeline(ws.id, {
        startLayer: this.startLayer || this.layers()[0]?.id || '',
        ticket: this.ticketPrompt.trim(),
        autoRetry: this.autoRetry,
      });
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.toast.success(`Pipeline ${res.run.id} gestartet.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pipeline konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.starting.set(false);
    }
  }

  async decideApproval(runId: string, approved: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.approvePipeline(ws.id, runId, approved);
      this.state.upsertPipelineRun(res.run);
      this.toast.show(approved ? 'Freigabe erteilt — Upstream-Session startet.' : 'Upstream-Anforderung abgelehnt.', {
        status: approved ? 'success' : 'warning',
      });
    } catch {
      this.toast.error('Freigabe-Aktion fehlgeschlagen.');
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayer(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, layerId);
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`Retry für ${layerId} mit Fehler-Log gestartet.`);
    } catch {
      this.toast.error('Retry fehlgeschlagen.');
    } finally {
      this.acting.set(false);
    }
  }

  async abortRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.abortPipeline(ws.id, runId);
      this.state.upsertPipelineRun(res.run);
      this.toast.show(`Pipeline ${runId} abgebrochen.`, { status: 'warning' });
    } catch {
      this.toast.error('Abbruch fehlgeschlagen.');
    } finally {
      this.acting.set(false);
    }
  }

  async applyFullstackPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Backend',
        role: 'backend',
        path: '.',
        provider: '',
        model: '',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'openapi', 'swagger', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: true,
        triggers: ['frontend'],
        canRequest: [],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'frontend',
        name: 'Frontend',
        role: 'frontend',
        path: 'frontend',
        provider: '',
        model: '',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        triggers: [],
        canRequest: ['zenit-ui', 'backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'zenit-ui',
        name: 'zenit-ui',
        role: 'ui-lib',
        path: '../zenit-ui',
        provider: '',
        model: '',
        postHook: 'npm run build:lib',
        contractFile: 'projects/zenit-ui/README.md',
        watchPatterns: ['projects/zenit-ui/', 'src/', 'styles/'],
        triggerOnlyOnContractChange: false,
        triggers: [],
        canRequest: [],
        requireApproval: true,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
    ];
    this.layers.set(preset);
    this.startLayer = 'backend';
    await this.saveLayers();
  }

  editLayer(l: LayerConfig): void {
    this.editingExisting.set(true);
    this.formId = l.id;
    this.formName = l.name;
    this.formRole = l.role ?? '';
    this.formPath = l.path;
    this.formProvider = l.provider ?? '';
    this.formModel = l.model ?? '';
    this.formPostHook = l.postHook ?? '';
    this.formContractFile = l.contractFile ?? '';
    this.formWatchPatterns = (l.watchPatterns ?? []).join(', ');
    this.formTriggerOnlyOnContractChange = Boolean(l.triggerOnlyOnContractChange);
    this.formTriggers = (l.triggers ?? []).join(', ');
    this.formCanRequest = (l.canRequest ?? []).join(', ');
    this.formRequireApproval = l.requireApproval;
    this.formAutoBranchPrefix = l.autoBranchPrefix ?? '';
    this.formMaxHops = l.maxHops || 2;
  }

  upsertLayerFromForm(): void {
    const id = this.formId.trim();
    if (!id) {
      this.toast.error('Bitte eine eindeutige Layer-ID angeben.');
      return;
    }
    const cfg: LayerConfig = {
      id,
      name: this.formName.trim() || id,
      role: this.formRole.trim(),
      path: this.formPath.trim() || '.',
      provider: this.formProvider.trim(),
      model: this.formModel.trim(),
      postHook: this.formPostHook.trim(),
      contractFile: this.formContractFile.trim(),
      watchPatterns: this.splitCSV(this.formWatchPatterns),
      triggerOnlyOnContractChange: this.formTriggerOnlyOnContractChange,
      triggers: this.splitCSV(this.formTriggers),
      canRequest: this.splitCSV(this.formCanRequest),
      requireApproval: this.formRequireApproval,
      autoBranchPrefix: this.formAutoBranchPrefix.trim(),
      maxHops: Number(this.formMaxHops) || 2,
    };

    this.layers.update((list) => {
      const idx = list.findIndex((item) => item.id === id);
      if (idx >= 0) {
        return list.map((item, i) => (i === idx ? cfg : item));
      }
      return [...list, cfg];
    });
    if (!this.startLayer) {
      this.startLayer = id;
    }
    this.resetForm();
    void this.saveLayers();
  }

  removeLayer(index: number): void {
    this.layers.update((list) => list.filter((_, i) => i !== index));
    void this.saveLayers();
  }

  resetForm(): void {
    this.editingExisting.set(false);
    this.formId = '';
    this.formName = '';
    this.formRole = '';
    this.formPath = '.';
    this.formProvider = '';
    this.formModel = '';
    this.formPostHook = '';
    this.formContractFile = 'CONTRACTS.md';
    this.formWatchPatterns = '';
    this.formTriggerOnlyOnContractChange = false;
    this.formTriggers = '';
    this.formCanRequest = '';
    this.formRequireApproval = false;
    this.formAutoBranchPrefix = 'feat/agent-';
    this.formMaxHops = 2;
  }

  async saveLayers(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.savingLayers.set(true);
    try {
      const res = await this.api.setLayers(ws.id, this.layers());
      this.layers.set(res.layers ?? []);
      await this.state.refreshWorkspaces();
      this.toast.success('Layer-Konfiguration gespeichert.');
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Speichern fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.savingLayers.set(false);
    }
  }

  private splitCSV(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }

  nodeClass(status: LayerState): string {
    switch (status) {
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        return 'ops-pipe-node--running';
      case 'AWAITING_APPROVAL':
      case 'WAITING_UPSTREAM':
      case 'BLOCKED':
        return 'ops-pipe-node--approval';
      case 'DONE':
        return 'ops-pipe-node--done';
      case 'FAILED':
      case 'FAILED_HOOK':
      case 'ABORTED':
        return 'ops-pipe-node--failed';
      case 'SKIPPED':
      default:
        return '';
    }
  }

  layerBadgeStatus(status: LayerState): ZBadgeStatus {
    switch (status) {
      case 'DONE':
        return 'success';
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        return 'info';
      case 'AWAITING_APPROVAL':
      case 'WAITING_UPSTREAM':
      case 'BLOCKED':
        return 'warning';
      case 'FAILED':
      case 'FAILED_HOOK':
      case 'ABORTED':
        return 'danger';
      case 'SKIPPED':
      default:
        return 'neutral';
    }
  }

  runBadgeStatus(status: PipelineRun['status']): ZBadgeStatus {
    switch (status) {
      case 'DONE':
        return 'success';
      case 'RUNNING':
        return 'info';
      case 'AWAITING_APPROVAL':
      case 'BLOCKED':
        return 'warning';
      default:
        return 'danger';
    }
  }

  formatSec(s: number): string {
    return new Intl.NumberFormat('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(s);
  }

  formatTime(ts: string): string {
    try {
      return new Date(ts).toLocaleTimeString('de-DE');
    } catch {
      return ts;
    }
  }
}
