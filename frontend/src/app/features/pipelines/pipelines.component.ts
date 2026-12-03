import {
  ChangeDetectionStrategy,
  Component,
  OnDestroy,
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
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  ApprovalRequest,
  BusEvent,
  DiffFinding,
  DirEntry,
  LayerConfig,
  LayerExecution,
  LayerState,
  LinkedPRsResult,
  LiveLayerSnapshot,
  ModelOption,
  OrchestratorPlan,
  PipelineLiveSnapshot,
  PipelineReview,
  PipelineRun,
  ProviderStatus,
  SSHGroup,
  SynthesisReport,
  Workspace,
} from '../../core/models';

type ParallelPipelineRun = PipelineRun & {
  pendingApprovals?: Record<string, ApprovalRequest>;
  blockedLayers?: Record<string, string>;
};

interface BlockedLayerItem {
  layerId: string;
  layerName: string;
  reason: string;
  isVerifierReview: boolean;
}

interface LayerReviewFindingItem {
  layerId: string;
  layerName: string;
  finding: DiffFinding;
}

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
    ZCheckbox,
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
  styles: `
    .ops-model-combo {
      display: grid;
      gap: var(--space-2);
    }

    .pipe-verifier-banner {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-left: 4px solid var(--danger);
      border-radius: var(--radius-md);
    }

    .pipe-parallel-stack {
      display: grid;
      gap: var(--space-3);
    }

    .pipe-parallel-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .pipe-parallel-card--danger {
      border-left: 3px solid var(--danger);
    }

    .pipe-finding-row {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .pipe-hub-callout {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--accent-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .pipe-layer-table td {
      vertical-align: top;
    }

    .pipe-path-cell {
      max-width: 220px;
      word-break: break-all;
    }

    .pipe-hook-cell {
      max-width: 150px;
      word-break: break-word;
    }

    .pipe-actions-cell {
      white-space: nowrap;
    }

    .pipe-actions-row {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
    }
  `,
  template: `
    <z-page-header
      title="Pipelines &amp; Multi-Agent-Workflow"
      [sub]="state.selectedWorkspace() ? 'Parallele Multi-Repo-Orchestrierung für ' + state.selectedWorkspace()!.name + ' (isolierte git worktrees + Cross-Repo PRs)' : 'Konfigurierbarer Layer-Graph & ephemere Multi-Agent-Pipelines'"
    >
      @if (state.selectedWorkspace(); as ws) {
        <button zBtn="primary" size="sm" (click)="applySteuererHubPreset()">
          <z-icon name="hub" size="sm" />
          Steuerer-Hub (Steuerer → 4 isolierte Repos)
        </button>
        <button zBtn="secondary" size="sm" (click)="applyAntigravityNeonHydrogenPreset()">
          <z-icon name="bolt" size="sm" />
          4 Agenten (Direkt: Backend → FE/Daemon)
        </button>
        <button zBtn="secondary" size="sm" (click)="applyAntigravityWithBrowserQAPreset()">
          <z-icon name="travel_explore" size="sm" />
          5 Agenten + Browser QA
        </button>
        <button zBtn="ghost" size="sm" (click)="addQuickWorker()">
          <z-icon name="add" size="sm" />
          + Worker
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
        Wähle links einen Workspace aus oder richte ein Multi-Repo-Projekt im Assistenten ein.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Multi-Repo Projekt einrichten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;

      <!-- Prominent Banners: Parallel Approvals, Verifier CHANGES_REQUESTED & Parallel HITL Blocked Layers -->
      @if (activeRun(); as run) {
        @let approvals = pendingApprovalsList(run);
        @if (approvals.length > 0) {
          <section class="ops-approval-banner" role="region" aria-label="Upstream-Freigabe erforderlich">
            <div class="ops-pipe-node__head">
              <div class="z-cluster">
                <z-badge status="warning" [dot]="true">
                  {{ approvals.length > 1 ? approvals.length + ' PARALLELE FREIGABEN ERFORDERLICH' : 'FREIGABE ERFORDERLICH' }}
                </z-badge>
                @if (approvals.length === 1) {
                  <span class="title-sm">
                    {{ approvals[0].fromLayer }} → {{ approvals[0].targetLayer }}
                  </span>
                }
              </div>
              <span class="caption z-mono">Hops: {{ run.hopCount }}/{{ run.maxHops }}</span>
            </div>

            <div class="pipe-parallel-stack">
              @for (ap of approvals; track ap.targetLayer + ':' + ap.id; let idx = $index) {
                @let isPrimary = isPrimaryApproval(run, ap, idx);
                <div class="pipe-parallel-card">
                  <div class="ops-pipe-node__head">
                    <div class="z-cluster">
                      <span class="title-sm">{{ ap.fromLayer }} → {{ ap.targetLayer }}</span>
                      @if (ap.targetBranch) {
                        <span class="caption z-mono z-muted">Ziel-Branch: {{ ap.targetBranch }}</span>
                      }
                      @if (approvals.length > 1) {
                        <z-badge [status]="isPrimary ? 'warning' : 'neutral'">
                          {{ isPrimary ? 'Nächste Freigabe' : 'In paralleler Warteschlange' }}
                        </z-badge>
                      }
                    </div>
                  </div>

                  <p class="body-sm" style="margin: 0;">
                    <strong>Upstream-Anforderung:</strong> {{ ap.request }}
                  </p>

                  @if (isPrimary) {
                    <div class="z-cluster">
                      <button zBtn="primary" size="sm" [loading]="acting()" (click)="decideApproval(run.id, true)">
                        <z-icon name="check_circle" size="sm" />
                        Auf Feature-Branch / Worktree starten
                      </button>
                      <button zBtn="danger" size="sm" [loading]="acting()" (click)="decideApproval(run.id, false)">
                        <z-icon name="cancel" size="sm" />
                        Ablehnen
                      </button>
                    </div>
                  }
                </div>
              }
            </div>
          </section>
        }

        <!-- Prominent Verifier CHANGES_REQUESTED Gate Callout -->
        @if (isVerifierChangesRequested(run) && run.synthesis; as syn) {
          @let findings = runReviewFindings(run);
          <section class="pipe-verifier-banner" role="region" aria-label="Verifier fordert Änderungen an">
            <div class="ops-pipe-node__head">
              <div class="z-cluster">
                <z-badge status="danger" [dot]="true">
                  VERIFIER: {{ syn.verifierVerdict || syn.verdict || 'CHANGES_REQUESTED' }}
                </z-badge>
                @if (syn.verifierAgent) {
                  <span class="title-sm">Qualitäts-Gate ({{ syn.verifierAgent }}) fordert Nachbesserung</span>
                } @else {
                  <span class="title-sm">Verifier-Gate fordert Änderungen an</span>
                }
              </div>
              <div class="z-cluster">
                <z-badge [status]="syn.criticalFindings > 0 ? 'danger' : 'neutral'">
                  {{ syn.criticalFindings }} kritisch
                </z-badge>
                <z-badge [status]="syn.warningFindings > 0 ? 'warning' : 'neutral'">
                  {{ syn.warningFindings }} Warnungen
                </z-badge>
              </div>
            </div>

            @if (syn.summary) {
              <p class="body-sm" style="margin: 0;"><strong>Zusammenfassung:</strong> {{ syn.summary }}</p>
            }

            @if (syn.verifierOutput) {
              <pre class="ops-pipe-log mono-sm" style="max-height: 220px; overflow: auto;">{{ syn.verifierOutput }}</pre>
            }

            @if (findings.length > 0) {
              <div class="z-stack" style="gap: var(--space-1);">
                <span class="caption"><strong>Aufgedeckte Findings ({{ findings.length }}):</strong></span>
                @for (item of findings.slice(0, 8); track item.layerId + ':' + item.finding.file + ':' + (item.finding.line ?? 0) + ':' + item.finding.message) {
                  <div class="pipe-finding-row caption">
                    <z-badge [status]="item.finding.severity === 'critical' ? 'danger' : item.finding.severity === 'warning' ? 'warning' : 'info'">
                      {{ item.finding.severity }}
                    </z-badge>
                    <z-badge status="neutral">{{ item.layerName }}</z-badge>
                    <span class="z-mono">{{ item.finding.file }}{{ item.finding.line ? ':' + item.finding.line : '' }}</span>
                    <span>{{ item.finding.message }}</span>
                  </div>
                }
              </div>
            }

            <div class="z-cluster">
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="acting()"
                (click)="retryLayer(run.id, firstResumableLayer(run))"
              >
                <z-icon name="build" size="sm" />
                Mit Verifier-Feedback nachbessern ({{ firstResumableLayer(run) || run.startLayer }})
              </button>
              <button zBtn="secondary" size="sm" type="button" (click)="openReviewTab()">
                <z-icon name="difference" size="sm" />
                Cross-Repo Review &amp; Diffs öffnen
              </button>
            </div>
          </section>
        }

        <!-- Interactive Parallel Human-in-the-Loop Banner when 1+ fan-out layers are BLOCKED -->
        @let blockedList = blockedLayersList(run);
        @if (blockedList.length > 0) {
          <section class="ops-approval-banner" role="region" aria-label="Blockierte Ebenen und Agent-Rückfragen">
            <div class="ops-pipe-node__head">
              <div class="z-cluster">
                <z-badge status="warning" [dot]="true">
                  {{ blockedList.length > 1 ? blockedList.length + ' PARALLELE EBENEN BLOCKIERT (HITL)' : 'RÜCKFRAGE (HUMAN-IN-THE-LOOP)' }}
                </z-badge>
                @if (blockedList.length === 1) {
                  <span class="title-sm">Ebene: {{ blockedList[0].layerName }}</span>
                }
              </div>
              <span class="caption z-muted">Antwort pro Ebene senden → Session läuft unabhängig weiter</span>
            </div>

            <div class="pipe-parallel-stack">
              @for (item of blockedList; track item.layerId) {
                <div class="pipe-parallel-card" [class.pipe-parallel-card--danger]="item.isVerifierReview">
                  <div class="ops-pipe-node__head">
                    <div class="z-cluster">
                      <span class="title-sm">{{ item.layerName }}</span>
                      <span class="caption z-mono z-subtle">{{ item.layerId }}</span>
                      @if (item.isVerifierReview) {
                        <z-badge status="danger">CHANGES_REQUESTED</z-badge>
                      }
                    </div>
                  </div>

                  <p class="body-sm" style="margin: 0; white-space: pre-wrap; word-break: break-word;">
                    <strong>{{ item.isVerifierReview ? 'Verifier-Befund:' : 'Frage des Agenten:' }}</strong> {{ item.reason }}
                  </p>

                  <form class="z-stack" (ngSubmit)="submitHumanAnswer(run.id, item.layerId)">
                    <z-field
                      [label]="'Deine Antwort / Anweisung für ' + item.layerName"
                      [for]="'hitl-answer-' + item.layerId"
                    >
                      <textarea
                        zInput
                        [id]="'hitl-answer-' + item.layerId"
                        [name]="'humanAnswer_' + item.layerId"
                        rows="2"
                        [ngModel]="getHumanAnswerDraft(item.layerId)"
                        (ngModelChange)="setHumanAnswerDraft(item.layerId, $event)"
                        placeholder="z. B. Nutze 5s Heartbeat-Intervall mit Exponential Backoff und dokumentiere das Feld in CONTRACTS.md"
                      ></textarea>
                    </z-field>
                    <div class="z-cluster">
                      <button zBtn="primary" size="sm" type="submit" [loading]="acting()">
                        <z-icon name="send" size="sm" />
                        Antwort senden &amp; {{ item.layerName }} fortsetzen
                      </button>
                      <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="retryLayer(run.id, item.layerId)">
                        Ohne Antwort neu versuchen
                      </button>
                    </div>
                  </form>
                </div>
              }
            </div>
          </section>
        }

        @if (run.status === 'FAILED' || run.status === 'ABORTED' || (run.status === 'BLOCKED' && blockedList.length === 0)) {
          <section class="ops-approval-banner" role="region" aria-label="Pipeline-Lauf direkt fortsetzen">
            <div class="ops-pipe-node__head">
              <div class="z-cluster">
                <z-badge [status]="run.status === 'BLOCKED' ? 'warning' : 'danger'" [dot]="true">
                  {{ run.status === 'ABORTED' ? 'UNTERBROCHEN' : run.status === 'BLOCKED' ? 'REVIEW / BLOCKIERT' : 'FEHLGESCHLAGEN / TIMEOUT' }}
                </z-badge>
                <span class="title-sm">Lauf {{ run.id }} direkt fortsetzen (Ebene: {{ firstResumableLayer(run) || run.startLayer }})</span>
              </div>
              <span class="caption z-muted">
                Worktree &amp; {{ run.humanAnswers?.length ?? 0 }} bisherige Antwort(en) werden automatisch übernommen
              </span>
            </div>

            @if (resumeReason(run)) {
              <p class="body-sm" style="margin: 0;">
                <strong>Letzter Status:</strong> {{ resumeReason(run) }}
              </p>
            }

            @if (failedHookOutput(run); as hookErr) {
              <pre class="ops-pipe-log mono-sm" style="max-height: 180px; overflow: auto;">{{ hookErr }}</pre>
            }

            <form class="z-stack" (ngSubmit)="continueRun(run.id, firstResumableLayer(run))">
              <z-field label="Optionaler Fortsetzungshinweis (leer lassen zum direkten Weitermachen)" for="resume-note">
                <textarea
                  zInput
                  id="resume-note"
                  name="continuationNote"
                  rows="2"
                  [(ngModel)]="continuationNote"
                  placeholder="Optional: z. B. Prüfe den bestehenden Worktree-Stand und setze direkt beim nächsten Schritt fort."
                ></textarea>
              </z-field>
              <div class="z-cluster">
                <button zBtn="primary" size="sm" type="submit" [loading]="acting()">
                  <z-icon name="play_arrow" size="sm" />
                  In diesem Lauf direkt weitermachen
                </button>
                @if (hasFailedHook(run)) {
                  <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="skipHook(run.id, firstResumableLayer(run))">
                    <z-icon name="check" size="sm" />
                    postHook überspringen &amp; als DONE weiter
                  </button>
                }
              </div>
            </form>
          </section>
        }
      }

      <z-tab-group ariaLabel="Pipeline Ansichten" [(value)]="activeTab" (valueChange)="onTabChange($event)">
        <!-- TAB 1: Live Pipeline View -->
        <z-tab-panel value="live" label="Live-Pipeline-View">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <!-- Start New Pipeline Run -->
            <z-panel title="Neue Multi-Layer-Pipeline starten">
              @if (layers().length === 0) {
                <z-alert status="info" title="Noch keine Ebenen konfiguriert">
                  Klicke oben auf „Steuerer-Hub (Steuerer → 4 isolierte Repos)“ für einen zentralen Steuerer mit isolierten Repos oder wechsle zum Tab „Layer-Konfigurator“.
                </z-alert>
              } @else {
                @if (hubLayer(); as hub) {
                  <div class="pipe-hub-callout" style="margin-bottom: var(--space-3);">
                    <div class="z-cluster">
                      <z-badge status="info" [dot]="true">STEUERER-HUB AKTIV</z-badge>
                      <span class="body-sm">
                        <strong>{{ hub.name }}</strong> (Read-Only) verteilt Aufgaben gezielt &amp; parallel an:
                        <span class="z-mono">{{ hub.triggers.join(', ') || 'alle Spokes' }}</span>
                      </span>
                    </div>
                    <span class="caption z-muted">
                      Strikte Repo-Isolation (Cross-Repo nur über <code>{{ hub.id }}</code>, Ausnahme: <code>frontend ↔ zenit-ui</code>)
                    </span>
                  </div>
                }

                <form class="z-stack" (ngSubmit)="startPipeline()">
                  <div class="ops-form-row">
                    <z-field label="Start-Ebene" for="pipe-start-layer">
                      <z-select>
                        <select id="pipe-start-layer" name="startLayer" [(ngModel)]="startLayer">
                          @for (l of layers(); track l.id) {
                            <option [value]="l.id">{{ l.name }} ({{ l.role || l.id }})</option>
                          }
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Aktiven Run anzeigen" for="pipe-run-select">
                      <z-select>
                        <select
                          id="pipe-run-select"
                          [ngModel]="selectedRunId()"
                          (ngModelChange)="onSelectRun($event)"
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
                    [hint]="hubLayer() ? 'Der Steuerer analysiert das Ticket Read-Only über alle Repos, überspringt irrelevante Repos und startet relevante Repos PARALLEL in eigenen Worktrees.' : 'Nachgelagerte Repos (Frontend, Daemon & alle Worker) starten nach Abschluss automatisch PARALLEL in eigenen Worktrees.'"
                  >
                    <textarea
                      zInput
                      id="pipe-ticket"
                      name="ticket"
                      rows="2"
                      [(ngModel)]="ticketPrompt"
                      placeholder="z. B. Neuen Endpunkt für Server-Snapshots im Backend bauen, im Node-Daemon umsetzen und im Frontend mit zenit-ui anzeigen"
                    ></textarea>
                  </z-field>

                  <div class="z-cluster">
                    <button zBtn="primary" type="submit" [loading]="starting()">
                      <z-icon name="play_arrow" size="sm" />
                      Pipeline starten
                    </button>
                    <button zBtn="secondary" type="button" size="sm" [loading]="prePlanning()" (click)="previewPrePlan()">
                      <z-icon name="account_tree" size="sm" />
                      Pre-Plan (0 Tokens)
                    </button>
                    <z-toggle [(checked)]="useWorktrees" ariaLabel="Isolierte git worktrees verwenden" />
                    <span class="body-sm z-muted">Isolierte <code>git worktree</code>s</span>
                    <z-toggle [(checked)]="autoRetry" ariaLabel="Automatischer Retry bei postHook-Fehler" />
                    <span class="body-sm z-muted">1× Auto-Retry</span>
                    <z-toggle [(checked)]="autoPlan" ariaLabel="Hybrid Organisator-Agent aktivieren" />
                    <span class="body-sm z-muted">Organisator-Planer (Auto-Zerlegung)</span>
                    <z-toggle [(checked)]="enableVerifier" ariaLabel="Read-Only Verifier-Gate am Ende aktivieren" />
                    <span class="body-sm z-muted">Read-Only Verifier-Gate</span>
                    <z-toggle [(checked)]="strictOutcome" ariaLabel="Striktes STATUS-Outcome erzwingen" />
                    <span class="body-sm z-muted">Striktes Outcome</span>
                  </div>
                </form>

                @if (prePlanPreview(); as pp) {
                  <div class="z-stack" style="margin-top: var(--space-3); padding: var(--space-3); border: 1px solid var(--border-subtle); border-radius: var(--radius-md);">
                    <div class="z-cluster">
                      <z-badge status="info">{{ pp.mode }}</z-badge>
                      <span class="title-sm">Zero-LLM Pre-Plan Vorschau</span>
                      @if (pp.riskLevel) {
                        <z-badge [status]="pp.riskLevel === 'high' ? 'danger' : pp.riskLevel === 'medium' ? 'warning' : 'success'">
                          Risiko: {{ pp.riskLevel }} ({{ pp.riskScore ?? 0 }})
                        </z-badge>
                      }
                    </div>
                    @if (pp.rationale) {
                      <p class="caption z-muted" style="margin: 0;">{{ pp.rationale }}</p>
                    }
                  </div>
                }
              }
            </z-panel>

            <!-- Organisator Plan & Synthesis Banners when active run has plan/synthesis -->
            @if (activeRun(); as run) {
              @if (run.plan; as plan) {
                <z-panel title="Organisator-Agent Plan">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="info">{{ plan.mode }}</z-badge>
                    @if (plan.riskLevel) {
                      <z-badge [status]="plan.riskLevel === 'high' ? 'danger' : plan.riskLevel === 'medium' ? 'warning' : 'success'">
                        Risiko: {{ plan.riskLevel }}
                      </z-badge>
                    }
                    <z-badge status="neutral">{{ plan.selectedLayers.length }} aktive Ebenen</z-badge>
                  </div>
                  @if (plan.rationale) {
                    <p class="body-sm z-muted" style="margin: 0;">{{ plan.rationale }}</p>
                  }
                </z-panel>
              }

              @if (run.synthesis; as syn) {
                @let synFindings = runReviewFindings(run);
                <z-panel title="Organisator-Synthese &amp; Qualitäts-Gate (SPOC)">
                  <div class="z-cluster" zPanelActions>
                    <z-badge
                      [status]="syn.verdict === 'PASS' ? 'success' : syn.verdict === 'WARN' ? 'warning' : 'danger'"
                      [dot]="true"
                    >
                      {{ syn.verdict }}
                    </z-badge>
                    @if (syn.verifierAgent || syn.verifierVerdict) {
                      <z-badge [status]="verifierBadgeStatus(syn)" [dot]="isVerifierChangesRequested(run)">
                        Verifier: {{ syn.verifierAgent || 'verifier' }} ({{ syn.verifierVerdict || syn.verdict || 'OK' }})
                      </z-badge>
                    }
                    <z-badge [status]="syn.criticalFindings > 0 ? 'danger' : syn.warningFindings > 0 ? 'warning' : 'success'">
                      Diff-Gate: {{ syn.criticalFindings }} krit. / {{ syn.warningFindings }} Warn.
                    </z-badge>
                  </div>
                  <div class="z-stack">
                    @if (isVerifierChangesRequested(run)) {
                      <z-alert status="danger" title="Verifier-Gate meldet CHANGES_REQUESTED — Pipeline pausiert zur Nachbesserung">
                        Bitte prüfe die untenstehenden Verifier-Findings und starte die betroffene Ebene nach Behebung bzw. mit Anweisung neu.
                      </z-alert>
                    }
                    <p class="body-sm" style="margin: 0;">{{ syn.summary }}</p>
                    @if (syn.verifierOutput) {
                      <pre class="ops-pipe-log mono-sm">{{ syn.verifierOutput }}</pre>
                    }
                    @if (synFindings.length > 0) {
                      <div class="z-stack" style="gap: var(--space-1);">
                        <span class="caption"><strong>Diff-Review Findings ({{ synFindings.length }}):</strong></span>
                        @for (item of synFindings; track item.layerId + ':' + item.finding.file + ':' + (item.finding.line ?? 0) + ':' + item.finding.message) {
                          <div class="pipe-finding-row caption">
                            <z-badge [status]="item.finding.severity === 'critical' ? 'danger' : item.finding.severity === 'warning' ? 'warning' : 'info'">
                              {{ item.finding.severity }}
                            </z-badge>
                            <z-badge status="neutral">{{ item.layerName }}</z-badge>
                            <span class="z-mono">{{ item.finding.file }}{{ item.finding.line ? ':' + item.finding.line : '' }}</span>
                            <span>{{ item.finding.message }}</span>
                          </div>
                        }
                      </div>
                    }
                  </div>
                </z-panel>
              }
            }

            <!-- Visual Connected Layer Chain -->
            <z-panel title="Visueller Multi-Agent-Graph (DAG · Fan-Out &amp; Fan-In)">
              @if (activeRun(); as run) {
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="runBadgeStatus(run.status)" [dot]="true">{{ run.status }}</z-badge>
                  @if (run.activeLayers && run.activeLayers.length > 1) {
                    <z-badge status="info">{{ run.activeLayers.length }} parallel aktiv</z-badge>
                  }
                  @if (run.useWorktrees) {
                    <z-badge status="success">Worktrees aktiv</z-badge>
                  }
                  @if (run.autoPlan) {
                    <z-badge status="info">Auto-Plan</z-badge>
                  }
                  @if (run.enableVerifier) {
                    <z-badge status="info">Verifier-Gate</z-badge>
                  }
                  <z-badge status="neutral">Hops: {{ run.hopCount }}/{{ run.maxHops }}</z-badge>
                  <button zBtn="secondary" size="sm" (click)="openReviewTab()">
                    Review &amp; PRs öffnen
                  </button>
                </div>
              } @else {
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">{{ layers().length }} Agenten konfiguriert</z-badge>
                  <z-badge status="neutral">Hops: 0/{{ maxHopsPreview() }}</z-badge>
                </div>
              }

              @if (layers().length === 0) {
                <p class="body-sm z-muted" style="margin: 0;">Keine Ebenen definiert.</p>
              } @else {
                <div class="ops-pipe-chain">
                  @for (l of layers(); track l.id; let idx = $index; let last = $last) {
                    @let exec = layerExec(l.id);
                    @let activeModel = exec?.model || l.model || '';
                    @let activeEffort = exec?.effort || l.effort || '';
                    <div class="ops-pipe-step">
                      <article class="ops-pipe-node" [class]="nodeClass(exec?.status ?? 'IDLE')">
                        <div class="ops-pipe-node__head">
                          <div>
                            <div class="z-cluster">
                              <span class="title-sm">{{ l.name }}</span>
                              @if (l.role || exec?.role) {
                                <z-badge status="info">{{ exec?.role || l.role }}</z-badge>
                              }
                              @if (exec?.agentProfile || l.agentProfile) {
                                <z-badge status="neutral">Persona: {{ exec?.agentProfile || l.agentProfile }}</z-badge>
                              }
                              @if ((exec?.access || l.access) === 'read-only') {
                                <z-badge status="warning">Read-Only</z-badge>
                              }
                              @if (activeModel || activeEffort) {
                                <z-badge
                                  [status]="modelBadgeStatus(activeModel)"
                                  [title]="exec?.routingReason || ''"
                                >
                                  {{ formatModelEffort(activeModel, activeEffort) }}
                                </z-badge>
                              }
                            </div>
                            <div class="caption z-mono z-subtle">{{ l.id }} · {{ exec?.provider || l.provider || ws.defaultProvider }}</div>
                            <div class="caption z-mono z-subtle">{{ exec?.repoPath || l.path }}</div>
                            @if (exec?.routingReason) {
                              <div class="caption z-subtle" [title]="exec!.routingReason">
                                Routing: {{ exec!.routingReason }}
                              </div>
                            }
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
                            @if (exec?.usingWorktree || l.useWorktree) {
                              <z-badge status="success">Worktree</z-badge>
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
                            @if (exec?.reviewSafe === true) {
                              <z-badge status="success">Diff-Gate OK</z-badge>
                            } @else if (exec?.reviewSafe === false) {
                              <z-badge status="danger">Diff-Gate blockiert</z-badge>
                            }
                            @if (exec?.missingOutcomeMarker) {
                              <z-badge status="warning">Kein STATUS-Marker</z-badge>
                            }
                            @if (exec?.prUrl) {
                              <a [href]="exec!.prUrl" target="_blank" rel="noopener noreferrer" class="caption z-mono">PR öffnen ↗</a>
                            }
                          </div>

                          <div class="z-cluster z-muted">
                            @if (exec && exec.runtimeSec > 0) {
                              <span class="z-mono">Laufzeit: {{ formatSec(exec.runtimeSec) }}&nbsp;s</span>
                            }
                            @if (l.postHook) {
                              <span class="z-mono">Hook: {{ l.postHook }}</span>
                            }
                            @if (l.retryModel) {
                              <span class="z-mono">Retry → {{ l.retryModel }}</span>
                            }
                            @if (exec?.hookStatus) {
                              <z-badge [status]="exec!.hookStatus === 'PASSED' ? 'success' : exec!.hookStatus === 'FAILED' ? 'danger' : 'info'">
                                Hook {{ exec!.hookStatus }}
                              </z-badge>
                            }
                          </div>

                          @if (l.triggers.length > 0 || l.canRequest.length > 0 || (l.dependsOn && l.dependsOn.length > 0)) {
                            <div class="z-cluster z-subtle z-mono">
                              @if (l.dependsOn && l.dependsOn.length > 0) {
                                <span>⇐ Fan-In: {{ l.dependsOn.join(', ') }}</span>
                              }
                              @if (l.triggers.length > 0) {
                                <span>→ parallel: {{ l.triggers.join(', ') }}</span>
                              }
                              @if (l.canRequest.length > 0) {
                                <span>↔ req: {{ l.canRequest.join(', ') }}</span>
                              }
                            </div>
                          }
                        </div>

                        @if (exec && (exec.status === 'RUNNING' || exec.status === 'HOOK_RUNNING' || (exec.eventCount ?? 0) > 0 || (exec.liveChangedFiles?.length ?? 0) > 0)) {
                          <div class="z-stack" style="gap: var(--space-1); padding: var(--space-2); border-radius: var(--radius-sm); background: var(--surface-2); border: 1px solid var(--border-subtle);">
                            <div class="z-cluster">
                              <z-badge [status]="exec.status === 'RUNNING' ? 'info' : 'neutral'" [dot]="exec.status === 'RUNNING'">
                                {{ formatDuration(liveElapsedSec(l.id, exec)) }}
                              </z-badge>
                              @if (exec.status === 'RUNNING') {
                                <z-badge [status]="liveIdleSec(l.id, exec) > 120 ? 'warning' : 'success'">
                                  Aktiv · vor {{ formatDuration(liveIdleSec(l.id, exec)) }}
                                </z-badge>
                              }
                              <span class="caption z-mono z-muted">Events: {{ liveLayerEventCount(l.id, exec) }}</span>
                              <span class="caption z-mono z-muted">Tools: {{ liveLayerToolCount(l.id, exec) }}</span>
                              <span class="caption z-mono z-muted">Dateien: {{ liveLayerChangedCount(l.id, exec) }}</span>
                            </div>
                            @if (liveLayerActivityMsg(l.id, exec); as actMsg) {
                              <div class="caption z-mono z-muted" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
                                {{ actMsg }}
                              </div>
                            }
                          </div>
                        }

                        @if (exec?.subtaskPrompt) {
                          <div class="caption z-muted">
                            <strong>Teilauftrag:</strong> {{ exec!.subtaskPrompt }}
                          </div>
                        }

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
                            @if (exec && (exec.status === 'FAILED_HOOK' || exec.status === 'FAILED' || exec.status === 'BLOCKED' || exec.status === 'ABORTED' || exec.status === 'NEEDS_REVIEW')) {
                              <button zBtn="primary" size="sm" [loading]="acting()" (click)="retryLayer(run.id, l.id)">
                                <z-icon name="replay" size="sm" />
                                {{ exec.status === 'FAILED_HOOK' ? 'Retry mit Fehler-Log' : 'Ebene direkt fortsetzen' }}
                              </button>
                            }
                            @if (exec && exec.status === 'FAILED_HOOK') {
                              <button zBtn="secondary" size="sm" [loading]="acting()" (click)="skipHook(run.id, l.id)">
                                <z-icon name="check" size="sm" />
                                Hook überspringen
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

            <!-- Live Telemetry, Agent Stream & Worktree Files -->
            @if (activeRun(); as run) {
              <z-panel title="Live-Daten: Agent-Stream, Tool-Calls &amp; Worktree-Dateien">
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="state.wsConnected() ? 'success' : 'warning'" [dot]="true">
                    {{ state.wsConnected() ? 'WebSocket Live' : 'Polling' }}
                  </z-badge>
                  <z-select>
                    <select
                      aria-label="Ebene filtern"
                      [ngModel]="liveLayerFilter()"
                      (ngModelChange)="liveLayerFilter.set($event)"
                    >
                      <option value="">Alle Ebenen</option>
                      @for (lid of run.layerOrder; track lid) {
                        <option [value]="lid">{{ lid }}</option>
                      }
                    </select>
                  </z-select>
                  <z-select>
                    <select
                      aria-label="Event-Typ filtern"
                      [ngModel]="liveTypeFilter()"
                      (ngModelChange)="liveTypeFilter.set($event)"
                    >
                      <option value="all">Alle Events</option>
                      <option value="tools">Tool-Calls</option>
                      <option value="output">Chat &amp; Output</option>
                      <option value="files">Worktree-Dateien</option>
                      <option value="errors">Fehler &amp; Stderr</option>
                      <option value="metrics">Heartbeats &amp; Metriken</option>
                    </select>
                  </z-select>
                  <button zBtn="secondary" size="sm" [loading]="loadingLive()" (click)="refreshLiveNow()">
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                </div>

                <!-- Live KPI Summary Bar -->
                <div class="z-cluster" style="margin-bottom: var(--space-3); padding: var(--space-2) var(--space-3); border-radius: var(--radius-sm); background: var(--surface-2); border: 1px solid var(--border-subtle);">
                  <z-badge [status]="runBadgeStatus(run.status)" [dot]="run.status === 'RUNNING'">
                    {{ run.status }}
                  </z-badge>
                  <span class="caption z-mono">Laufzeit: <strong>{{ formatDuration(totalRunElapsedSec(run)) }}</strong></span>
                  <span class="caption z-mono">Events: <strong>{{ liveFeedEvents().length }}</strong></span>
                  <span class="caption z-mono">Tools: <strong>{{ totalRunToolCalls(run) }}</strong></span>
                  <span class="caption z-mono">Geänderte Dateien: <strong>{{ totalLiveChangedFiles() }}</strong></span>
                  <span class="caption z-mono">Kosten: <strong>\${{ liveRunCost(run).toFixed(4) }}</strong></span>
                  @if (liveSnapshot()?.updatedAt; as upd) {
                    <span class="caption z-muted z-mono">Stand: {{ formatTime(upd) }}</span>
                  }
                </div>

                <!-- 2-Column Live Grid: Stream Left + Worktree Files & Commits Right -->
                <div style="display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: var(--space-4); align-items: start;">
                  <!-- Left: Real-Time Agent Stream -->
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="ops-pipe-node__head">
                      <span class="title-sm">Live Agent-Stream ({{ filteredLiveEvents().length }})</span>
                      <span class="caption z-muted">Neueste Events zuerst · Echtzeit via Event-Bus</span>
                    </div>

                    @if (filteredLiveEvents().length === 0) {
                      @if (liveOutputTailLines().length > 0) {
                        <pre class="ops-pipe-log mono-sm" style="max-height: 360px; overflow: auto;">{{ liveOutputTailLines().join('\n') }}</pre>
                      } @else {
                        <div class="caption z-muted" style="padding: var(--space-3); border: 1px dashed var(--border-subtle); border-radius: var(--radius-sm);">
                          Noch keine Stream-Events für diesen Filter eingetroffen. Bei gepufferten CLIs (z. B. <code>agy</code>) erscheinen Worktree-Dateiänderungen und 5s-Heartbeats automatisch hier und rechts.
                        </div>
                      }
                    } @else {
                      <div style="max-height: 420px; overflow-y: auto; border: 1px solid var(--border-subtle); border-radius: var(--radius-sm); background: var(--surface-2); padding: var(--space-2); display: flex; flex-direction: column; gap: var(--space-2);">
                        @for (ev of filteredLiveEvents(); track ev.id) {
                          <div style="padding: var(--space-2); border-radius: var(--radius-sm); background: var(--surface-1); border: 1px solid var(--border-subtle); display: flex; flex-direction: column; gap: var(--space-1);">
                            <div class="z-cluster">
                              <span class="caption z-mono z-muted">{{ formatTime(ev.timestamp) }}</span>
                              <z-badge [status]="liveEventBadgeStatus(ev)">{{ liveEventLabel(ev) }}</z-badge>
                              @if (eventLayerId(ev); as lid) {
                                <span class="caption z-mono">{{ lid }}</span>
                              }
                              @if (ev.subagent) {
                                <span class="caption z-muted">· {{ ev.subagent }}</span>
                              }
                            </div>
                            <div class="caption z-mono" style="white-space: pre-wrap; word-break: break-word;">{{ ev.message }}</div>
                          </div>
                        }
                      </div>
                    }
                  </div>

                  <!-- Right: Live Worktree Files, Watchdog & Commits -->
                  <div class="z-stack" style="gap: var(--space-3);">
                    <span class="title-sm">Worktree-Status &amp; Dateien (Live)</span>

                    @if (liveLayersList().length === 0) {
                      <div class="caption z-muted">Lade Live-Worktree-Daten…</div>
                    } @else {
                      @for (ll of liveLayersList(); track ll.layerId) {
                        <div style="padding: var(--space-2) var(--space-3); border-radius: var(--radius-sm); background: var(--surface-2); border: 1px solid var(--border-subtle); display: flex; flex-direction: column; gap: var(--space-2);">
                          <div class="ops-pipe-node__head">
                            <span class="title-sm">{{ ll.layerName }}</span>
                            <z-badge [status]="layerBadgeStatus(ll.status)" [dot]="ll.status === 'RUNNING'">{{ ll.status }}</z-badge>
                          </div>

                          <div class="z-cluster">
                            @if (ll.branch) {
                              <span class="caption z-mono z-muted">{{ ll.branch }}</span>
                            }
                            <span class="caption z-mono z-muted">Laufzeit: {{ formatDuration(ll.elapsedSec) }}</span>
                            @if (ll.status === 'RUNNING' && (ll.timeoutSec ?? 0) > 0) {
                              <span class="caption z-mono z-muted">
                                Watchdog: {{ formatDuration(ll.idleSec) }} / {{ formatDuration(ll.timeoutSec!) }}
                              </span>
                            }
                          </div>

                          @if (ll.lastActivityMsg) {
                            <div class="caption z-mono" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
                              {{ ll.lastActivityMsg }}
                            </div>
                          }

                          @if (ll.changedFiles.length > 0) {
                            <div class="z-stack" style="gap: var(--space-1);">
                              <span class="caption"><strong>Geänderte Dateien ({{ ll.changedFiles.length }}):</strong></span>
                              <div style="max-height: 160px; overflow-y: auto; display: flex; flex-direction: column; gap: 2px;">
                                @for (f of ll.changedFiles; track f.status + f.path) {
                                  <div class="caption z-mono" style="word-break: break-all;">
                                    <z-badge [status]="f.status === '?' || f.status === 'A' ? 'success' : f.status === 'D' ? 'danger' : 'info'">{{ f.status }}</z-badge>
                                    {{ f.path }}
                                  </div>
                                }
                              </div>
                            </div>
                          } @else {
                            <span class="caption z-muted">Keine uncommitteten Dateiänderungen im Worktree.</span>
                          }

                          @if (ll.recentCommits.length > 0) {
                            <div class="z-stack" style="gap: var(--space-1);">
                              <span class="caption"><strong>Letzte Commits:</strong></span>
                              @for (c of ll.recentCommits; track c) {
                                <div class="caption z-mono z-muted" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">{{ c }}</div>
                              }
                            </div>
                          }
                        </div>
                      }
                    }
                  </div>
                </div>
              </z-panel>
            }

            <!-- Human-in-the-Loop Q&A Log -->
            @if (activeRun(); as run) {
              @if (run.humanAnswers && run.humanAnswers.length > 0) {
                <z-panel title="Beantwortete Agent-Rückfragen (Human-in-the-Loop)">
                  <z-table-container ariaLabel="Beantwortete Rückfragen">
                    <table zTable>
                      <thead>
                        <tr>
                          <th>Zeit</th>
                          <th>Ebene</th>
                          <th>Rückfrage</th>
                          <th>Deine Antwort</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (qa of run.humanAnswers; track qa.timestamp + qa.layerId) {
                          <tr>
                            <td class="z-mono caption">{{ formatTime(qa.timestamp) }}</td>
                            <td class="z-mono">{{ qa.layerId }}</td>
                            <td>{{ qa.question }}</td>
                            <td><strong>{{ qa.answer }}</strong></td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                </z-panel>
              }

              <!-- Transition History -->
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

        <!-- TAB 2: Cross-Repo Review Center & 1-Click Linked PRs -->
        <z-tab-panel value="review" label="Cross-Repo Review & PRs">
          <div class="z-stack" style="padding-top: var(--space-4);">
            @if (!activeRun()) {
              <z-alert status="info" title="Noch kein Pipeline-Run ausgewählt">
                Starte zuerst eine Pipeline im Tab „Live-Pipeline-View“, um hier alle geänderten Repos gemeinsam zu prüfen und verknüpfte GitHub-PRs zu erstellen.
              </z-alert>
            } @else {
              @let run = activeRun()!;
              <z-panel [title]="'Cross-Repo Review-Center — ' + run.id">
                <div class="z-cluster" zPanelActions>
                  <button zBtn="secondary" size="sm" [loading]="loadingReview()" (click)="loadReview(run.id)">
                    Diffs aktualisieren
                  </button>
                  <button zBtn="ghost" size="sm" [loading]="cleaningWorktrees()" (click)="cleanupWorktrees(run.id)">
                    Worktrees aufräumen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="ops-form-row">
                    <z-field label="Optionales PR-Titel-Präfix" for="pr-prefix">
                      <input zInput id="pr-prefix" name="prTitlePrefix" [(ngModel)]="prTitlePrefix" placeholder="z. B. feat(zenit-hosting):" />
                    </z-field>
                    <div class="z-cluster" style="align-self: end;">
                      <z-toggle [(checked)]="prDraft" ariaLabel="Als Draft-PR erstellen" />
                      <span class="body-sm">Als Draft-PR erstellen</span>
                      <button zBtn="primary" [loading]="creatingPRs()" (click)="createLinkedPRs(run.id)">
                        <z-icon name="call_merge" size="sm" />
                        Verknüpfte GitHub-PRs erstellen ({{ reviewData()?.changedRepos ?? 0 }} Repos)
                      </button>
                    </div>
                  </div>

                  @if (lastPRResults(); as prRes) {
                    <z-alert status="success" title="Cross-Repo PR-Ergebnis">
                      <div class="z-stack" style="gap: var(--space-1);">
                        @for (item of prRes.results; track item.layerId) {
                          <div class="z-cluster caption z-mono">
                            <z-badge [status]="item.error ? 'danger' : item.skipped ? 'neutral' : 'success'">
                              {{ item.layerId }}
                            </z-badge>
                            @if (item.url) {
                              <a [href]="item.url" target="_blank" rel="noopener noreferrer">{{ item.url }}</a>
                            } @else {
                              <span>{{ item.error || item.message }}</span>
                            }
                          </div>
                        }
                      </div>
                    </z-alert>
                  }
                </div>
              </z-panel>

              @if (reviewData(); as rev) {
                @for (lr of rev.layers; track lr.layerId) {
                  <z-panel [title]="lr.layerName + ' (' + (lr.role || lr.layerId) + ')'">
                    <div class="z-cluster" zPanelActions>
                      @if (lr.branch) {
                        <z-badge status="info">{{ lr.branch }}</z-badge>
                      }
                      @if (lr.usingWorktree) {
                        <z-badge status="success">Worktree</z-badge>
                      }
                      @if (lr.hasChanges) {
                        <z-badge status="warning">{{ lr.changedFiles.length }} Dateien · {{ lr.commitCount }} Commits</z-badge>
                      } @else {
                        <z-badge status="neutral">Keine Änderungen</z-badge>
                      }
                      @if (lr.prUrl) {
                        <a zBtn="secondary" size="sm" [href]="lr.prUrl" target="_blank" rel="noopener noreferrer">
                          PR auf GitHub ↗
                        </a>
                      }
                    </div>

                    <div class="z-stack">
                      <div class="caption z-mono z-subtle">
                        Repo: {{ lr.repoPath }}
                        @if (lr.usingWorktree) {
                          · Worktree: {{ lr.workDir }}
                        }
                      </div>

                      @if (lr.error) {
                        <p class="caption z-muted" style="margin: 0;">{{ lr.error }}</p>
                      } @else if (!lr.hasChanges) {
                        <p class="caption z-muted" style="margin: 0;">In diesem Repository wurden bisher keine Änderungen vorgenommen.</p>
                      } @else {
                        @if (lr.diffStat) {
                          <pre class="ops-pipe-log mono-sm">{{ lr.diffStat }}</pre>
                        }
                        @if (lr.diff) {
                          <pre class="ops-code-box mono-sm">{{ lr.diff }}</pre>
                        }
                      }
                    </div>
                  </z-panel>
                }
              }
            }
          </div>
        </z-tab-panel>

        <!-- TAB 3: No-Code Layer Configurator -->
        <z-tab-panel value="config" label="Layer-Konfigurator">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <z-panel title="Konfigurierte Agent-Ebenen (~/.zenit-ops/config.json)">
              <div class="z-cluster" zPanelActions>
                <button zBtn="secondary" size="sm" (click)="autoDetectLayerPaths()">
                  <z-icon name="folder_open" size="sm" />
                  Pfade automatisch erkennen
                </button>
                <button zBtn="secondary" size="sm" (click)="addQuickWorker()">
                  <z-icon name="add" size="sm" />
                  + Worker
                </button>
                <button zBtn="primary" size="sm" [loading]="savingLayers()" (click)="saveLayers()">
                  Änderungen speichern
                </button>
              </div>

              <z-table-container ariaLabel="Konfigurierte Ebenen">
                <table zTable class="pipe-layer-table">
                  <thead>
                    <tr>
                      <th>ID / Rolle</th>
                      <th>Pfad</th>
                      <th>Eigener Agent</th>
                      <th>postHook</th>
                      <th>Triggers / canRequest</th>
                      <th>Schutz &amp; Isolation</th>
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
                                <z-badge [status]="l.role === 'orchestrator' ? 'warning' : 'info'">
                                  {{ l.role === 'orchestrator' ? 'Hub / Steuerer' : l.role }}
                                </z-badge>
                              }
                            </div>
                            <div class="caption z-mono z-subtle">{{ l.id }}</div>
                          </td>
                          <td class="z-mono caption pipe-path-cell">{{ l.path || '.' }}</td>
                          <td>
                            <div class="z-cluster">
                              <span class="z-mono caption">{{ l.provider || 'Standard' }}</span>
                              @if (l.model || l.effort) {
                                <z-badge [status]="modelBadgeStatus(l.model)">
                                  {{ formatModelEffort(l.model, l.effort) }}
                                </z-badge>
                              }
                            </div>
                            @if (l.retryModel) {
                              <div class="caption z-mono z-subtle">Retry → {{ l.retryModel }}</div>
                            }
                          </td>
                          <td class="z-mono caption pipe-hook-cell">{{ l.postHook || '—' }}</td>
                          <td class="z-mono caption">
                            → {{ l.triggers.join(', ') || '—' }}<br />
                            ↔ {{ l.canRequest.join(', ') || '—' }}
                          </td>
                          <td>
                            <div class="z-cluster">
                              @if (l.access === 'read-only' || l.role === 'orchestrator') {
                                <z-badge status="info">Read-Only</z-badge>
                              }
                              @if (l.useWorktree) {
                                <z-badge status="success">Worktree</z-badge>
                              }
                              @if (l.requireApproval) {
                                <z-badge status="warning">Approval</z-badge>
                              }
                              @if (l.triggerOnlyOnContractChange) {
                                <z-badge status="info">API-Trigger</z-badge>
                              }
                              @if (l.sshGroups && l.sshGroups.length > 0) {
                                <z-badge status="info">SSH: {{ sshGroupNames(l.sshGroups) }}</z-badge>
                              }
                              <z-badge status="neutral">Hops {{ l.maxHops }}</z-badge>
                            </div>
                          </td>
                          <td class="pipe-actions-cell">
                            <div class="pipe-actions-row">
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

            <z-panel [title]="editingExisting() ? 'Ebene bearbeiten: ' + formId : 'Neue Ebene / weiteren Worker hinzufügen'">
              <form class="z-stack" (ngSubmit)="upsertLayerFromForm()">
                <datalist id="lc-model-datalist">
                  @for (m of modelsForProvider(formProvider); track m.id) {
                    <option [value]="m.id">{{ m.label }}</option>
                  }
                </datalist>

                <div class="ops-form-row">
                  <z-field label="Layer-ID" for="lc-id">
                    <input zInput id="lc-id" name="id" [mono]="true" [(ngModel)]="formId" placeholder="z. B. steuerer, backend, frontend, daemon, zenit-ui" />
                  </z-field>
                  <z-field label="Anzeigename" for="lc-name">
                    <input zInput id="lc-name" name="name" [(ngModel)]="formName" placeholder="z. B. Zenit Steuerer (Hub)" />
                  </z-field>
                  <z-field label="Rolle im Projekt" for="lc-role">
                    <z-select>
                      <select id="lc-role" name="role" [(ngModel)]="formRole">
                        <option value="">Keine spezifische Rolle</option>
                        <option value="orchestrator">Steuerer / Hub-Orchestrator (Read-Only)</option>
                        <option value="backend">Backend / API</option>
                        <option value="frontend">Frontend / Web-App</option>
                        <option value="daemon">Daemon / Node-Agent</option>
                        <option value="worker">Worker / Background-Service</option>
                        <option value="ui-lib">UI-Bibliothek (z. B. zenit-ui)</option>
                        <option value="qa-browser">Browser QA-Test-Agent (E2E / CDP)</option>
                        <option value="service">Microservice / Sonstiges</option>
                        <option value="infra">Infrastruktur / DevOps</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Lokaler Pfad (relativ oder absolut)" for="lc-path">
                    <input zInput id="lc-path" name="path" [mono]="true" [(ngModel)]="formPath" placeholder="z. B. /home/kianh/Hosting oder /home/kianh/Hosting/zenitd" />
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

                  <z-field
                    label="Modell"
                    for="lc-model"
                    hint="Preset wählen oder beliebigen agy-models-Slug direkt eingeben."
                  >
                    <div class="ops-model-combo">
                      <z-select>
                        <select id="lc-model" name="modelPreset" [(ngModel)]="formModel">
                          <option value="">Auto (Smart Routing)</option>
                          @for (m of modelsForProvider(formProvider); track m.id) {
                            <option [value]="m.id">{{ m.label }} ({{ m.id }})</option>
                          }
                          @if (formModel && !hasPresetModel(formProvider, formModel)) {
                            <option [value]="formModel">Custom: {{ formModel }}</option>
                          }
                        </select>
                      </z-select>
                      <input
                        zInput
                        id="lc-model-custom"
                        name="model"
                        aria-label="Eigener Modell-Slug"
                        list="lc-model-datalist"
                        [mono]="true"
                        [(ngModel)]="formModel"
                        placeholder="Auto (Smart Routing) oder eigener Slug, z. B. gemini-4-neon"
                      />
                    </div>
                  </z-field>

                  <z-field
                    label="Effort"
                    for="lc-effort"
                    hint="Reasoning-Tiefe für Antigravity / unterstützte CLIs."
                  >
                    <z-select>
                      <select id="lc-effort" name="effort" [(ngModel)]="formEffort">
                        <option value="">Auto</option>
                        <option value="low">low</option>
                        <option value="medium">medium</option>
                        <option value="high">high</option>
                        <option value="xhigh">xhigh</option>
                      </select>
                    </z-select>
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field
                    label="Retry-Eskalationsmodell"
                    for="lc-retry-model"
                    hint="Wird bei Hook-/Lauf-Retries verwendet (z. B. Hydrogen → Neon)."
                  >
                    <div class="ops-model-combo">
                      <z-select>
                        <select id="lc-retry-model" name="retryModelPreset" [(ngModel)]="formRetryModel">
                          <option value="">Auto (Neon / xhigh)</option>
                          @for (m of modelsForProvider(formProvider); track m.id) {
                            <option [value]="m.id">{{ m.label }} ({{ m.id }})</option>
                          }
                          @if (formRetryModel && !hasPresetModel(formProvider, formRetryModel)) {
                            <option [value]="formRetryModel">Custom: {{ formRetryModel }}</option>
                          }
                        </select>
                      </z-select>
                      <input
                        zInput
                        id="lc-retry-model-custom"
                        name="retryModel"
                        aria-label="Eigener Retry-Eskalationsmodell-Slug"
                        list="lc-model-datalist"
                        [mono]="true"
                        [(ngModel)]="formRetryModel"
                        placeholder="Auto (Neon / xhigh) oder Slug, z. B. gemini-4-neon-xhigh"
                      />
                    </div>
                  </z-field>

                  <z-field label="Contract-Datei (optional)" for="lc-contract">
                    <input zInput id="lc-contract" name="contractFile" [mono]="true" [(ngModel)]="formContractFile" placeholder="CONTRACTS.md" />
                  </z-field>

                  <z-field label="postHook Shell-Befehl" for="lc-hook">
                    <input zInput id="lc-hook" name="postHook" [mono]="true" [(ngModel)]="formPostHook" placeholder="go test ./... oder npm run build" />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field label="Zugriffsmodus (access)" for="lc-access" hint="Read-Only empfohlen für den Steuerer-Hub.">
                    <z-select>
                      <select id="lc-access" name="access" [(ngModel)]="formAccess">
                        <option value="">Auto (Rolle / Subagent)</option>
                        <option value="read-only">read-only (nur lesen, kein Worktree)</option>
                        <option value="worktree-write">worktree-write (isolierter Worktree)</option>
                        <option value="workspace-write">workspace-write (direkt im Repo)</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Auto-Branch-Prefix (schützt main)" for="lc-branch">
                    <input zInput id="lc-branch" name="autoBranchPrefix" [mono]="true" [(ngModel)]="formAutoBranchPrefix" placeholder="feat/agent-" />
                  </z-field>
                  <z-field label="maxHops (Zyklusschutz)" for="lc-hops">
                    <input zInput id="lc-hops" name="maxHops" type="number" min="1" max="10" [mono]="true" [(ngModel)]="formMaxHops" />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field label="triggers (kommagetrennte Layer-IDs)" for="lc-triggers" hint="Alle aufgeführten Ebenen starten nach DONE + grünem postHook PARALLEL.">
                    <input zInput id="lc-triggers" name="triggers" [mono]="true" [(ngModel)]="formTriggers" placeholder="frontend, daemon" />
                  </z-field>
                  <z-field label="canRequest (kommagetrennte Upstream-IDs)" for="lc-req" hint="Upstream-Ebenen, die diese Ebene anfordern darf (z. B. Frontend → zenit-ui, aber Backend/Daemon nicht).">
                    <input zInput id="lc-req" name="canRequest" [mono]="true" [(ngModel)]="formCanRequest" placeholder="zenit-ui, backend" />
                  </z-field>
                  <z-field label="watchPatterns (API-/Contract-Pfade)" for="lc-watch" hint="Kommagetrennte Pfade/Muster für automatische API-Diff-Erkennung.">
                    <input zInput id="lc-watch" name="watchPatterns" [mono]="true" [(ngModel)]="formWatchPatterns" placeholder="api/, routes/, openapi, proto/, CONTRACTS.md" />
                  </z-field>
                </div>

                <z-field
                  label="Rollen-System-Prompt für diesen Agenten (optional)"
                  for="lc-role-prompt"
                  hint="Wird bei jeder Session dieser Ebene direkt als spezifische Rollenanweisung injiziert."
                >
                  <textarea
                    zInput
                    id="lc-role-prompt"
                    name="rolePrompt"
                    rows="2"
                    [(ngModel)]="formRolePrompt"
                    placeholder="z. B. Du bist der Node-Daemon-Agent. Achte auf Ausfallsicherheit, Protokoll-Kompatibilität zum Backend und saubere Unit-Tests."
                  ></textarea>
                </z-field>

                <div class="z-stack">
                  <div class="z-cluster">
                    <span class="title-sm">Freigegebene SSH-Gruppen für diesen Agenten</span>
                    <a zBtn="ghost" size="sm" routerLink="/ssh">SSH-Gruppen verwalten</a>
                  </div>
                  @if (sshGroups().length === 0) {
                    <span class="caption z-muted">Noch keine SSH-Gruppen angelegt — erstelle unter „SSH“ Gruppen, um sie gezielt Agenten (z. B. Daemon/Backend) freizugeben.</span>
                  } @else {
                    <div class="z-cluster">
                      @for (g of sshGroups(); track g.id) {
                        <label class="z-cluster body-sm">
                          <z-checkbox
                            [checked]="formSSHGroups().includes(g.id)"
                            (checkedChange)="toggleFormSSHGroup(g.id, $event)"
                            [ariaLabel]="'SSH-Gruppe ' + g.name + ' freigeben'"
                          />
                          <span>{{ g.name }}</span>
                          <z-badge [status]="g.accessMode === 'read-write' ? 'warning' : 'success'">{{ g.accessMode }}</z-badge>
                        </label>
                      }
                    </div>
                  }
                </div>

                <div class="z-stack">
                  <div class="z-cluster">
                    <z-toggle [(checked)]="formUseWorktree" ariaLabel="Isolierten git worktree verwenden" />
                    <span class="body-sm">Isolierten <code>git worktree</code> verwenden (<code>useWorktree</code> — Editor bleibt sauber, echte Parallelität)</span>
                  </div>
                  <div class="z-cluster">
                    <z-toggle [(checked)]="formTriggerOnlyOnContractChange" ariaLabel="Downstream nur bei API-Änderung starten" />
                    <span class="body-sm">Downstream nur bei API-/Contract-Änderung triggern (<code>triggerOnlyOnContractChange</code>)</span>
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
export class PipelinesComponent implements OnDestroy {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  activeTab = 'live';
  readonly layers = signal<LayerConfig[]>([]);
  readonly providers = signal<ProviderStatus[]>([]);
  readonly sshGroups = signal<SSHGroup[]>([]);
  readonly formSSHGroups = signal<string[]>([]);
  readonly selectedRunId = signal<string>('');
  readonly starting = signal<boolean>(false);
  readonly acting = signal<boolean>(false);
  readonly savingLayers = signal<boolean>(false);
  readonly editingExisting = signal<boolean>(false);
  readonly loadingReview = signal<boolean>(false);
  readonly creatingPRs = signal<boolean>(false);
  readonly cleaningWorktrees = signal<boolean>(false);
  readonly reviewData = signal<PipelineReview | null>(null);
  readonly lastPRResults = signal<LinkedPRsResult | null>(null);

  // Live observability state
  readonly liveSnapshot = signal<PipelineLiveSnapshot | null>(null);
  readonly loadingLive = signal<boolean>(false);
  readonly liveLayerFilter = signal<string>('');
  readonly liveTypeFilter = signal<'all' | 'tools' | 'output' | 'files' | 'errors' | 'metrics'>('all');
  readonly nowTick = signal<number>(Date.now());
  private liveClockTimer: ReturnType<typeof setInterval> | null = null;
  private livePollTimer: ReturnType<typeof setInterval> | null = null;

  startLayer = '';
  ticketPrompt = '';
  autoRetry = false;
  useWorktrees = true;
  autoPlan = false;
  enableVerifier = false;
  strictOutcome = false;
  readonly prePlanning = signal(false);
  readonly prePlanPreview = signal<OrchestratorPlan | null>(null);
  humanAnswer = '';
  continuationNote = '';
  prTitlePrefix = '';
  prDraft = false;

  // Layer editor form fields
  formId = '';
  formName = '';
  formRole = '';
  formRolePrompt = '';
  formAccess = '';
  formAgentProfile = '';
  formDependsOn: string[] = [];
  formPath = '.';
  formProvider = '';
  formModel = '';
  formEffort = '';
  formRetryModel = '';
  formPostHook = '';
  formContractFile = 'CONTRACTS.md';
  formWatchPatterns = '';
  formTriggerOnlyOnContractChange = false;
  formUseWorktree = true;
  formTriggers = '';
  formCanRequest = '';
  formRequireApproval = false;
  formAutoBranchPrefix = 'feat/agent-';
  formMaxHops = 2;

  readonly hubLayer = computed<LayerConfig | null>(() => {
    return (
      this.layers().find((l) => {
        const r = (l.role ?? '').toLowerCase();
        return r === 'orchestrator' || r === 'hub' || r === 'controller' || r === 'master';
      }) ?? null
    );
  });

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

  readonly liveLayersList = computed<LiveLayerSnapshot[]>(() => {
    const snap = this.liveSnapshot();
    const run = this.activeRun();
    if (!run) return [];
    if (snap && snap.runId === run.id && snap.layers?.length) {
      return snap.layers;
    }
    return (run.layerOrder ?? [])
      .map((id) => run.layers?.[id])
      .filter((le): le is LayerExecution => !!le)
      .map((le) => ({
        layerId: le.layerId,
        layerName: le.layerName,
        status: le.status,
        provider: le.provider,
        model: le.model,
        effort: le.effort,
        branch: le.branch,
        workDir: le.workDir,
        elapsedSec: this.liveElapsedSec(le.layerId, le),
        idleSec: this.liveIdleSec(le.layerId, le),
        timeoutSec: le.timeoutSec,
        eventCount: le.eventCount ?? 0,
        toolCallCount: le.toolCallCount ?? 0,
        lastActivityAt: le.lastActivityAt,
        lastActivityMsg: le.lastActivityMsg,
        changedFiles: (le.liveChangedFiles ?? []).map((entry) => {
          const m = /^\[([^\]]+)\]\s*(.+)$/.exec(entry);
          return m ? { status: m[1], path: m[2] } : { status: 'M', path: entry };
        }),
        recentCommits: [],
        outputTail: [],
      }));
  });

  readonly totalLiveChangedFiles = computed<number>(() => {
    return this.liveLayersList().reduce((acc, l) => acc + (l.changedFiles?.length ?? 0), 0);
  });

  readonly liveOutputTailLines = computed<string[]>(() => {
    const filterLayer = this.liveLayerFilter();
    const layers = this.liveLayersList();
    const lines: string[] = [];
    for (const ll of layers) {
      if (filterLayer && ll.layerId !== filterLayer) continue;
      for (const line of ll.outputTail ?? []) {
        lines.push(`[${ll.layerId}] ${line}`);
      }
    }
    return lines.slice(-60);
  });

  readonly liveFeedEvents = computed<BusEvent[]>(() => {
    const run = this.activeRun();
    if (!run) return [];
    const byId = new Map<string, BusEvent>();

    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id) {
      for (const ev of snap.recentEvents ?? []) {
        if (ev?.id) byId.set(ev.id, ev);
      }
    }

    for (const ev of this.state.activeEvents()) {
      if (!ev?.id) continue;
      if (this.eventBelongsToRun(ev, run.id)) {
        byId.set(ev.id, ev);
      }
    }

    return Array.from(byId.values())
      .sort((a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime())
      .slice(0, 200);
  });

  readonly filteredLiveEvents = computed<BusEvent[]>(() => {
    const layerFilter = this.liveLayerFilter();
    const typeFilter = this.liveTypeFilter();
    return this.liveFeedEvents().filter((ev) => {
      if (layerFilter && this.eventLayerId(ev) !== layerFilter) {
        return false;
      }
      switch (typeFilter) {
        case 'tools':
          return ev.type === 'tool_call' || Boolean(ev.data?.['toolName']);
        case 'output':
          return ev.type === 'chat' || ev.type === 'stdout';
        case 'files':
          return Boolean(ev.data?.['liveFiles']) || Boolean(ev.data?.['changedFiles']);
        case 'errors':
          return ev.type === 'error' || ev.type === 'stderr';
        case 'metrics':
          return ev.type === 'metric' || Boolean(ev.data?.['liveHeartbeat']);
        default:
          return true;
      }
    });
  });

  private lastWorkspaceId: string | null = null;
  private lastLiveRunKey = '';
  private livePollInFlight = false;
  private liveSnapshotSeq = 0;
  private visibilityListenerAttached = false;

  private readonly onVisibilityChange = (): void => {
    if (typeof document === 'undefined') return;
    if (document.hidden) {
      this.stopLiveTimers();
    } else {
      this.nowTick.set(Date.now());
      this.startLiveTimers();
      const ws = this.state.selectedWorkspace();
      const run = this.activeRun();
      if (ws && run && run.status === 'RUNNING' && !this.livePollInFlight) {
        void this.loadLiveSnapshot(ws.id, run.id, false);
      }
    }
  };

  constructor() {
    void this.loadProviders();
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      if (wsId) {
        void this.loadWorkspacePipelineData(wsId);
      } else {
        this.layers.set([]);
        this.reviewData.set(null);
        this.liveSnapshot.set(null);
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const run = this.activeRun();
      const runKey = wsId && run ? `${wsId}:${run.id}` : '';
      if (runKey === this.lastLiveRunKey) return;
      this.lastLiveRunKey = runKey;
      if (wsId && run) {
        void this.loadLiveSnapshot(wsId, run.id, false);
      } else {
        this.liveSnapshot.set(null);
      }
    });

    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.onVisibilityChange);
      this.visibilityListenerAttached = true;
    }
    if (typeof document === 'undefined' || !document.hidden) {
      this.startLiveTimers();
    }
  }

  private startLiveTimers(): void {
    if (typeof document !== 'undefined' && document.hidden) return;
    if (!this.liveClockTimer) {
      this.liveClockTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.activeRun()?.status === 'RUNNING') {
          this.nowTick.set(Date.now());
        }
      }, 1000);
    }

    if (!this.livePollTimer) {
      this.livePollTimer = setInterval(() => {
        if (typeof document !== 'undefined' && document.hidden) return;
        if (this.livePollInFlight) return;
        const ws = this.state.selectedWorkspace();
        const run = this.activeRun();
        if (ws && run && run.status === 'RUNNING') {
          void this.loadLiveSnapshot(ws.id, run.id, false);
        }
      }, 4000);
    }
  }

  private stopLiveTimers(): void {
    if (this.liveClockTimer) {
      clearInterval(this.liveClockTimer);
      this.liveClockTimer = null;
    }
    if (this.livePollTimer) {
      clearInterval(this.livePollTimer);
      this.livePollTimer = null;
    }
  }

  ngOnDestroy(): void {
    this.stopLiveTimers();
    if (this.visibilityListenerAttached && typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.onVisibilityChange);
      this.visibilityListenerAttached = false;
    }
  }

  async loadLiveSnapshot(workspaceId: string, runId: string, showSpinner = false): Promise<void> {
    if (!workspaceId || !runId) return;
    if (!showSpinner && this.livePollInFlight) return;
    const seq = ++this.liveSnapshotSeq;
    this.livePollInFlight = true;
    if (showSpinner) this.loadingLive.set(true);
    try {
      const snap = await this.api.getPipelineLive(workspaceId, runId);
      if (seq === this.liveSnapshotSeq && this.activeRun()?.id === runId) {
        this.liveSnapshot.set(snap);
      }
    } catch {
      // keep previous snapshot on transient errors
    } finally {
      if (seq === this.liveSnapshotSeq) {
        this.livePollInFlight = false;
      }
      if (showSpinner) this.loadingLive.set(false);
    }
  }

  async refreshLiveNow(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const run = this.activeRun();
    if (!ws || !run) return;
    this.nowTick.set(Date.now());
    await this.loadLiveSnapshot(ws.id, run.id, true);
  }

  private eventBelongsToRun(ev: BusEvent, runId: string): boolean {
    if (ev.runId === runId) return true;
    const d = ev.data;
    if (!d) return false;
    if (d['pipelineRunId'] === runId) return true;
    const pr = d['pipelineRun'] as { id?: string } | undefined;
    return pr?.id === runId;
  }

  eventLayerId(ev: BusEvent): string {
    const fromData = ev.data?.['layerId'];
    if (typeof fromData === 'string' && fromData.trim()) return fromData;
    if (ev.agentName?.startsWith('pipeline:')) return ev.agentName.slice('pipeline:'.length);
    return '';
  }

  liveEventLabel(ev: BusEvent): string {
    if (ev.data?.['liveFiles']) return 'DATEIEN';
    if (ev.data?.['liveHeartbeat']) return 'HEARTBEAT';
    if (ev.type === 'tool_call' || ev.data?.['toolName']) {
      const tn = ev.data?.['toolName'];
      return typeof tn === 'string' && tn ? `TOOL: ${tn}` : 'TOOL';
    }
    switch (ev.type) {
      case 'chat':
        return 'AGENT';
      case 'stdout':
        return 'STDOUT';
      case 'stderr':
        return 'STDERR';
      case 'error':
        return 'FEHLER';
      case 'metric':
        return 'METRIK';
      case 'task':
        return 'STATUS';
      default:
        return (ev.type || 'EVENT').toUpperCase();
    }
  }

  liveEventBadgeStatus(ev: BusEvent): ZBadgeStatus {
    if (ev.data?.['liveFiles']) return 'success';
    if (ev.data?.['liveHeartbeat']) return 'neutral';
    if (ev.type === 'error' || ev.type === 'stderr') return 'danger';
    if (ev.type === 'tool_call' || ev.data?.['toolName']) return 'info';
    if (ev.type === 'chat') return 'success';
    if (ev.type === 'metric') return 'neutral';
    return 'info';
  }

  liveElapsedSec(layerId: string, exec?: LayerExecution): number {
    const now = this.nowTick();
    if (exec?.startedAt && !exec.finishedAt && (exec.status === 'RUNNING' || exec.status === 'HOOK_RUNNING' || exec.status === 'PLANNING')) {
      const diff = (now - new Date(exec.startedAt).getTime()) / 1000;
      if (diff >= 0) return diff;
    }
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    if (ll && ll.elapsedSec > 0) return ll.elapsedSec;
    return exec?.runtimeSec ?? 0;
  }

  liveIdleSec(layerId: string, exec?: LayerExecution): number {
    const now = this.nowTick();
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    const refTs = exec?.lastActivityAt || ll?.lastActivityAt || exec?.startedAt;
    if (refTs && exec?.status === 'RUNNING') {
      const diff = (now - new Date(refTs).getTime()) / 1000;
      if (diff >= 0) return diff;
    }
    return ll?.idleSec ?? 0;
  }

  liveLayerEventCount(layerId: string, exec?: LayerExecution): number {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return Math.max(exec?.eventCount ?? 0, ll?.eventCount ?? 0);
  }

  liveLayerToolCount(layerId: string, exec?: LayerExecution): number {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return Math.max(exec?.toolCallCount ?? 0, ll?.toolCallCount ?? 0);
  }

  liveLayerChangedCount(layerId: string, exec?: LayerExecution): number {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return Math.max(exec?.liveChangedFiles?.length ?? 0, ll?.changedFiles?.length ?? 0);
  }

  liveLayerActivityMsg(layerId: string, exec?: LayerExecution): string {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return exec?.lastActivityMsg || ll?.lastActivityMsg || '';
  }

  totalRunElapsedSec(run: PipelineRun): number {
    const now = this.nowTick();
    const start = run.createdAt ? new Date(run.createdAt).getTime() : now;
    const end = run.finishedAt ? new Date(run.finishedAt).getTime() : now;
    return Math.max(0, (end - start) / 1000);
  }

  totalRunToolCalls(run: PipelineRun): number {
    let total = 0;
    for (const lid of run.layerOrder ?? []) {
      total += this.liveLayerToolCount(lid, run.layers?.[lid]);
    }
    return total;
  }

  liveRunCost(run: PipelineRun): number {
    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id && snap.runCostUsd > 0) {
      return snap.runCostUsd;
    }
    return run.runCostUsd ?? 0;
  }

  formatDuration(sec: number): string {
    const s = Math.max(0, Math.floor(sec || 0));
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const r = s % 60;
    if (h > 0) {
      return `${h}:${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
    }
    if (m > 0) {
      return `${m}m ${String(r).padStart(2, '0')}s`;
    }
    return `${r}s`;
  }

  async loadProviders(): Promise<void> {
    try {
      const res = await this.api.getProviders();
      this.providers.set(res.providers ?? []);
    } catch {
      const cached = this.state.providers();
      if (cached.length > 0) {
        this.providers.set(cached);
      }
    }
  }

  modelsForProvider(providerId?: string): ModelOption[] {
    const effectiveId =
      providerId?.trim() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider() ||
      '';
    const list = this.providers().length > 0 ? this.providers() : this.state.providers();
    const match = list.find((p) => p.id === effectiveId);
    if (match?.models && match.models.length > 0) {
      return match.models;
    }
    if (effectiveId === 'antigravity') {
      return [
        {
          id: 'gemini-4-neon',
          label: 'Gemini 4 Neon',
          tier: 'planner',
          description: 'Architektur, Backend & Contracts',
        },
        {
          id: 'gemini-4-neon-xhigh',
          label: 'Gemini 4 Neon (xhigh)',
          tier: 'deep',
          description: 'Deep Reasoning & Eskalation',
        },
        {
          id: 'gemini-4-hydrogen',
          label: 'Gemini 4 Hydrogen',
          tier: 'fast',
          description: 'Schnell & ~4x Quota für Frontend/Daemon/Worker',
        },
      ];
    }
    return [];
  }

  hasPresetModel(providerId: string, modelId: string): boolean {
    const target = modelId.trim();
    if (!target) return true;
    return this.modelsForProvider(providerId).some((m) => m.id === target);
  }

  modelBadgeStatus(model?: string): ZBadgeStatus {
    const m = (model ?? '').toLowerCase();
    if (m.includes('hydrogen')) return 'success';
    if (m.includes('neon')) return 'info';
    return 'neutral';
  }

  formatModelEffort(model?: string, effort?: string): string {
    if (model && effort) return `${model} · ${effort}`;
    if (model) return model;
    if (effort) return `Auto · ${effort}`;
    return '';
  }

  async loadWorkspacePipelineData(workspaceId: string): Promise<void> {
    try {
      const [layerRes, sshRes] = await Promise.all([
        this.api.getLayers(workspaceId),
        this.api.listSSHGroups().catch(() => ({ groups: [] as SSHGroup[] })),
        this.state.loadPipelineRuns(workspaceId),
        this.providers().length === 0 ? this.loadProviders() : Promise.resolve(),
      ]);
      this.sshGroups.set(sshRes.groups ?? []);
      const list = layerRes.layers ?? [];
      this.layers.set(list);
      if (list.length > 0 && !list.some((l) => l.id === this.startLayer)) {
        const hub = list.find((l) => (l.role ?? '').toLowerCase() === 'orchestrator');
        this.startLayer = hub ? hub.id : list[0].id;
      }
    } catch {
      this.layers.set([]);
    }
  }

  toggleFormSSHGroup(groupId: string, checked: boolean): void {
    this.formSSHGroups.update((list) => {
      if (checked) {
        return list.includes(groupId) ? list : [...list, groupId];
      }
      return list.filter((id) => id !== groupId);
    });
  }

  sshGroupNames(ids: string[]): string {
    const groups = this.sshGroups();
    return ids
      .map((id) => groups.find((g) => g.id === id)?.name ?? id)
      .join(', ');
  }

  onTabChange(tab: string): void {
    this.activeTab = tab;
    if (tab === 'review') {
      const run = this.activeRun();
      if (run) {
        void this.loadReview(run.id);
      }
    }
  }

  onSelectRun(runId: string): void {
    this.selectedRunId.set(runId);
    this.lastPRResults.set(null);
    if (this.activeTab === 'review' && runId) {
      void this.loadReview(runId);
    }
  }

  openReviewTab(): void {
    this.activeTab = 'review';
    const run = this.activeRun();
    if (run) {
      void this.loadReview(run.id);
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

  async previewPrePlan(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!this.ticketPrompt.trim()) {
      this.toast.error('Bitte zuerst ein Ticket / eine Aufgabenbeschreibung eingeben.');
      return;
    }
    this.prePlanning.set(true);
    try {
      const res = await this.api.prePlanPipeline(ws.id, this.ticketPrompt.trim());
      this.prePlanPreview.set(res.plan);
      this.toast.success(`Zero-LLM Pre-Plan erstellt (Risiko: ${res.plan.riskLevel || 'low'}).`);
    } catch {
      this.toast.error('Pre-Plan konnte nicht berechnet werden.');
    } finally {
      this.prePlanning.set(false);
    }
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
        useWorktrees: this.useWorktrees,
        autoPlan: this.autoPlan,
        enableVerifier: this.enableVerifier,
        strictOutcome: this.strictOutcome,
      });
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.lastPRResults.set(null);
      this.prePlanPreview.set(null);
      this.toast.success(`Pipeline ${res.run.id} gestartet${this.useWorktrees ? ' (isolierte Worktrees)' : ''}.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pipeline konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.starting.set(false);
    }
  }

  private readonly humanAnswerDrafts: Record<string, string> = {};

  pendingApprovalsList(run: PipelineRun): ApprovalRequest[] {
    const ext = run as ParallelPipelineRun;
    const byTarget = new Map<string, ApprovalRequest>();
    if (ext.pendingApprovals) {
      for (const [key, ap] of Object.entries(ext.pendingApprovals)) {
        if (ap) {
          byTarget.set(ap.targetLayer || key, ap);
        }
      }
    }
    if (run.pendingApproval) {
      const key = run.pendingApproval.targetLayer || run.pendingApproval.id;
      if (!byTarget.has(key)) {
        byTarget.set(key, run.pendingApproval);
      }
    }
    if (byTarget.size === 0) return [];

    const ordered: ApprovalRequest[] = [];
    const seen = new Set<string>();
    for (const lid of run.layerOrder ?? []) {
      const ap = byTarget.get(lid);
      if (ap) {
        ordered.push(ap);
        seen.add(lid);
      }
    }
    for (const key of Array.from(byTarget.keys()).sort()) {
      if (!seen.has(key)) {
        ordered.push(byTarget.get(key)!);
      }
    }
    return ordered;
  }

  isPrimaryApproval(run: PipelineRun, ap: ApprovalRequest, idx: number): boolean {
    if (run.pendingApproval) {
      return ap.targetLayer === run.pendingApproval.targetLayer && ap.id === run.pendingApproval.id;
    }
    return idx === 0;
  }

  blockedLayersList(run: PipelineRun): BlockedLayerItem[] {
    const ext = run as ParallelPipelineRun;
    const map = new Map<string, string>();
    if (ext.blockedLayers) {
      for (const [lid, reason] of Object.entries(ext.blockedLayers)) {
        const trimmed = (reason ?? '').trim();
        if (lid && trimmed) {
          map.set(lid, trimmed);
        }
      }
    }
    if (run.status === 'BLOCKED' && run.blockedReason?.trim()) {
      const key = run.blockedLayer || this.firstResumableLayer(run) || 'agent';
      if (!map.has(key)) {
        map.set(key, run.blockedReason.trim());
      }
    }
    if (map.size === 0) return [];

    const keys: string[] = [];
    const seen = new Set<string>();
    for (const lid of run.layerOrder ?? []) {
      if (map.has(lid)) {
        keys.push(lid);
        seen.add(lid);
      }
    }
    for (const lid of Array.from(map.keys()).sort()) {
      if (!seen.has(lid)) {
        keys.push(lid);
      }
    }

    const changesRequested = this.isVerifierChangesRequested(run);
    return keys.map((layerId) => {
      const exec = run.layers?.[layerId];
      return {
        layerId,
        layerName: exec?.layerName || layerId,
        reason: map.get(layerId) ?? '',
        isVerifierReview: exec?.status === 'NEEDS_REVIEW' || (changesRequested && layerId === run.blockedLayer),
      };
    });
  }

  isVerifierChangesRequested(run: PipelineRun): boolean {
    const syn = run.synthesis;
    if (!syn) return false;
    const v = (syn.verdict ?? '').toUpperCase();
    const vv = (syn.verifierVerdict ?? '').toUpperCase();
    return v === 'CHANGES_REQUESTED' || vv === 'CHANGES_REQUESTED' || v === 'FAILED' || vv === 'FAILED';
  }

  verifierBadgeStatus(syn: SynthesisReport): ZBadgeStatus {
    const vv = (syn.verifierVerdict || syn.verdict || '').toUpperCase();
    if (vv === 'CHANGES_REQUESTED' || vv === 'FAILED' || vv === 'FAIL') return 'danger';
    if (vv === 'WARN') return 'warning';
    if (vv === 'PASS' || vv === 'OK') return 'success';
    return 'info';
  }

  runReviewFindings(run: PipelineRun): LayerReviewFindingItem[] {
    const out: LayerReviewFindingItem[] = [];
    const layers = run.layers ?? {};
    const order = run.layerOrder?.length ? run.layerOrder : Object.keys(layers);
    const seen = new Set<string>();
    for (const lid of order) {
      const exec = layers[lid];
      if (!exec?.reviewFindings?.length) continue;
      for (const finding of exec.reviewFindings) {
        const key = `${lid}|${finding.severity}|${finding.file}|${finding.line ?? 0}|${finding.message}`;
        if (seen.has(key)) continue;
        seen.add(key);
        out.push({
          layerId: lid,
          layerName: exec.layerName || lid,
          finding,
        });
      }
    }
    return out;
  }

  getHumanAnswerDraft(layerId: string): string {
    const key = layerId || '__default__';
    if (key in this.humanAnswerDrafts) {
      return this.humanAnswerDrafts[key];
    }
    return layerId ? '' : this.humanAnswer;
  }

  setHumanAnswerDraft(layerId: string, value: string): void {
    const key = layerId || '__default__';
    this.humanAnswerDrafts[key] = value;
    if (!layerId) {
      this.humanAnswer = value;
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

  async submitHumanAnswer(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const answerText = this.getHumanAnswerDraft(layerId).trim();
    if (!answerText) {
      this.toast.error('Bitte eine Antwort für den blockierten Agenten eingeben.');
      return;
    }
    this.acting.set(true);
    try {
      const res = await this.api.respondPipeline(ws.id, runId, layerId, answerText);
      this.state.upsertPipelineRun(res.run);
      delete this.humanAnswerDrafts[layerId || '__default__'];
      this.humanAnswer = '';
      this.toast.success(`Antwort für ${layerId || 'Agent'} gesendet — Ebene läuft nahtlos weiter.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Antwort konnte nicht übermittelt werden.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  firstResumableLayer(run: PipelineRun): string {
    const order = run.layerOrder ?? [];
    for (const id of order) {
      const st = run.layers?.[id]?.status;
      if (st === 'FAILED' || st === 'FAILED_HOOK' || st === 'ABORTED' || st === 'BLOCKED' || st === 'NEEDS_REVIEW') {
        return id;
      }
    }
    return run.blockedLayer || run.startLayer || order[0] || '';
  }

  resumeReason(run: PipelineRun): string {
    const lid = this.firstResumableLayer(run);
    const le = lid ? run.layers?.[lid] : undefined;
    return le?.lastError || run.blockedReason || run.abortReason || '';
  }

  hasFailedHook(run: PipelineRun): boolean {
    const lid = this.firstResumableLayer(run);
    if (lid && run.layers?.[lid]?.status === 'FAILED_HOOK') return true;
    return Object.values(run.layers ?? {}).some((le) => le?.status === 'FAILED_HOOK');
  }

  failedHookOutput(run: PipelineRun): string {
    const lid = this.firstResumableLayer(run);
    const le = lid ? run.layers?.[lid] : undefined;
    const out = le?.hookStatus === 'FAILED' ? le?.hookOutput?.trim() ?? '' : '';
    if (!out) return '';
    return out.length > 1400 ? out.slice(-1400) : out;
  }

  async skipHook(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.skipPipelineHook(ws.id, runId, layerId);
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`postHook auf ${layerId || 'Ebene'} übersprungen — Pipeline läuft weiter.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Überspringen fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async continueRun(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, layerId, this.continuationNote.trim());
      this.state.upsertPipelineRun(res.run);
      this.continuationNote = '';
      this.toast.success(`Lauf ${runId} auf Ebene ${layerId || res.run.startLayer} direkt fortgesetzt (Worktree & Antworten übernommen).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Fortsetzen des Laufs fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayer(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, layerId, this.continuationNote.trim());
      this.state.upsertPipelineRun(res.run);
      this.continuationNote = '';
      this.toast.success(`Ebene ${layerId} im bestehenden Lauf fortgesetzt.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Fortsetzen fehlgeschlagen.';
      this.toast.error(msg);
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

  async loadReview(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.loadingReview.set(true);
    try {
      const rev = await this.api.getPipelineReview(ws.id, runId);
      this.reviewData.set(rev);
    } catch {
      this.toast.error('Cross-Repo-Diffs konnten nicht geladen werden.');
    } finally {
      this.loadingReview.set(false);
    }
  }

  async createLinkedPRs(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.creatingPRs.set(true);
    try {
      const res = await this.api.createLinkedPRs(ws.id, runId, {
        titlePrefix: this.prTitlePrefix.trim(),
        draft: this.prDraft,
      });
      this.lastPRResults.set(res);
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
      const okCount = res.results.filter((r) => !r.error && !r.skipped).length;
      this.toast.success(`${okCount} verknüpfte GitHub-PR(s) verarbeitet.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'PR-Erstellung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.creatingPRs.set(false);
    }
  }

  async cleanupWorktrees(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.cleaningWorktrees.set(true);
    try {
      const res = await this.api.cleanupPipelineWorktrees(ws.id, runId);
      this.toast.success(`${res.removed} isolierte Worktree(s) aufgeräumt.`);
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Aufräumen fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.cleaningWorktrees.set(false);
    }
  }

  /**
   * Resolves actual repository paths for preset roles by:
   * 1. Preserving existing configured layer paths for matching roles (e.g. from the Multi-Repo Wizard),
   * 2. Inspecting sibling and child directories of ws.path via browseDirectory + registered workspaces,
   * 3. Falling back to sensible relative defaults only if no matching existing directory is found.
   */
  private async resolvePresetPaths(ws: Workspace): Promise<{
    hub: string;
    backend: string;
    frontend: string;
    daemon: string;
    uiLib: string;
  }> {
    const existing = this.layers();
    const normalize = (s: string): string => s.toLowerCase().replace(/[^a-z0-9]+/g, '');
    const isPlaceholder = (p: string): boolean => {
      const trimmed = (p ?? '').trim();
      return !trimmed || trimmed === '../zenit-frontend' || trimmed === '../zenit-daemon' || trimmed === '../zenit-ui';
    };

    const dirEntries: DirEntry[] = [];
    const seenPaths = new Set<string>();
    const addEntry = (e: DirEntry) => {
      if (!e?.path || seenPaths.has(e.path)) return;
      seenPaths.add(e.path);
      dirEntries.push(e);
    };

    try {
      const wsBrowse = await this.api.browseDirectory(ws.path);
      for (const d of wsBrowse.directories ?? []) addEntry(d);
      if (wsBrowse.parentPath) {
        const parentBrowse = await this.api.browseDirectory(wsBrowse.parentPath);
        for (const d of parentBrowse.directories ?? []) addEntry(d);
      }
    } catch {
      // Fallback gracefully if directory browsing is unavailable
    }

    for (const other of this.state.workspaces()) {
      if (!other.path) continue;
      addEntry({
        name: other.name,
        path: other.path,
        isGitRepo: true,
        hasHarness: false,
        hasClaudeDir: false,
        techStack: [],
        registered: true,
      });
    }

    const matchExistingLayer = (role: string, idHints: string[]): string => {
      const found = existing.find((l) => {
        const lr = (l.role ?? '').toLowerCase();
        const lid = (l.id ?? '').toLowerCase();
        return (lr === role || idHints.includes(lid)) && !isPlaceholder(l.path);
      });
      return found?.path?.trim() ?? '';
    };

    const matchDirectory = (
      keywords: string[],
      preferredStacks: string[],
      excludePath: string,
    ): string => {
      let bestPath = '';
      let bestScore = 0;
      for (const entry of dirEntries) {
        if (excludePath && entry.path === excludePath) continue;
        const norm = normalize(entry.name);
        let score = 0;
        for (let i = 0; i < keywords.length; i++) {
          const kw = keywords[i];
          if (norm === kw) {
            score = Math.max(score, i === 0 ? 100 : 85);
          } else if (kw.length > 2 && norm.endsWith(kw)) {
            score = Math.max(score, 70);
          } else if (kw.length > 2 && norm.includes(kw)) {
            score = Math.max(score, 55);
          }
        }
        if (score === 0) continue;
        if (entry.isGitRepo) score += 10;
        if (preferredStacks.some((s) => (entry.techStack ?? []).includes(s))) {
          score += 15;
        }
        if (score > bestScore) {
          bestScore = score;
          bestPath = entry.path;
        }
      }
      return bestPath;
    };

    const backendPath =
      matchExistingLayer('backend', ['backend', 'zenit-backend', 'api']) ||
      matchDirectory(['zenitbackend', 'backend', 'api', 'server'], ['Go', 'Node.js'], '') ||
      '.';
    const backendResolved = backendPath === '.' ? ws.path : backendPath;

    const frontendPath =
      matchExistingLayer('frontend', ['frontend', 'zenit-frontend', 'web']) ||
      matchDirectory(
        ['zenitfrontend', 'frontend', 'zenitweb', 'zenitpanel', 'web', 'panel', 'client'],
        ['Angular', 'Node.js'],
        backendResolved,
      ) ||
      '../zenit-frontend';

    const daemonPath =
      matchExistingLayer('daemon', ['daemon', 'zenitd', 'zenit-daemon', 'zenitdaemon']) ||
      matchDirectory(
        ['zenitd', 'zenitdaemon', 'daemon', 'wings', 'nodeagent'],
        ['Go', 'Rust', 'Node.js'],
        backendResolved,
      ) ||
      '../zenit-daemon';

    const uiLibPath =
      matchExistingLayer('ui-lib', ['zenit-ui', 'ui-lib', 'ui']) ||
      matchDirectory(
        ['zenitui', 'uilib', 'designsystem', 'components'],
        ['Angular', 'Node.js'],
        backendResolved,
      ) ||
      '../zenit-ui';

    const computeCommonParent = (candidates: string[]): string => {
      const absPaths = candidates
        .map((p) => (p ?? '').trim())
        .filter((p) => p.startsWith('/') || /^[A-Za-z]:[\\/]/.test(p));
      if (absPaths.length < 2) return '';
      const sep = absPaths[0].includes('\\') ? '\\' : '/';
      const parents = absPaths.map((p) => {
        const clean = p.replace(/[\\/]+$/, '');
        const idx = clean.lastIndexOf(sep);
        return idx > 0 ? clean.slice(0, idx) : '';
      });
      let common = parents[0];
      for (let i = 1; i < parents.length; i++) {
        while (common && parents[i] !== common && !parents[i].startsWith(common + sep)) {
          const idx = common.lastIndexOf(sep);
          common = idx > 0 ? common.slice(0, idx) : '';
        }
      }
      if (!common || common === '/' || /^[A-Za-z]:$/.test(common)) return '';
      return common;
    };

    const hubPath =
      matchExistingLayer('orchestrator', ['steuerer', 'hub', 'orchestrator']) ||
      computeCommonParent([backendResolved, frontendPath, daemonPath, uiLibPath]) ||
      ws.path ||
      '.';

    return {
      hub: hubPath,
      backend: backendPath,
      frontend: frontendPath,
      daemon: daemonPath,
      uiLib: uiLibPath,
    };
  }

  async autoDetectLayerPaths(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const current = this.layers();
    if (current.length === 0) {
      this.toast.info('Noch keine Layer konfiguriert — wähle zuerst ein Preset.');
      return;
    }
    const resolved = await this.resolvePresetPaths(ws);
    let updatedCount = 0;
    const next = current.map((layer) => {
      const role = (layer.role ?? '').toLowerCase();
      const id = (layer.id ?? '').toLowerCase();
      let candidate = layer.path;
      if (role === 'orchestrator' || id === 'steuerer' || id === 'hub') {
        candidate = resolved.hub;
      } else if (role === 'frontend' || role === 'qa-browser' || id.includes('front')) {
        candidate = resolved.frontend;
      } else if (role === 'daemon' || id.includes('daemon') || id.includes('zenitd')) {
        candidate = resolved.daemon;
      } else if (role === 'ui-lib' || id.includes('ui')) {
        candidate = resolved.uiLib;
      } else if (role === 'backend' || id.includes('back')) {
        candidate = resolved.backend;
      }
      if (candidate && candidate !== layer.path) {
        updatedCount++;
        return { ...layer, path: candidate };
      }
      return layer;
    });
    this.layers.set(next);
    await this.saveLayers();
    if (updatedCount > 0) {
      this.toast.success(`${updatedCount} Layer-Pfad(e) automatisch erkannt und gespeichert.`);
    } else {
      this.toast.info('Layer-Pfade wurden geprüft und gespeichert.');
    }
  }

  /**
   * 1-Click Steuerer-Hub (Strict Hub-and-Spoke) Preset:
   * - steuerer (Read-Only Hub Orchestrator) analyzes across all 4 repos & distributes targeted subtasks in parallel
   * - backend, daemon (zenitd), zenit-ui NEVER communicate directly with each other (canRequest: ["steuerer"])
   * - ONLY explicit exception: frontend <-> zenit-ui (frontend canRequest: ["zenit-ui", "steuerer"])
   */
  async applySteuererHubPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const paths = await this.resolvePresetPaths(ws);
    const preset: LayerConfig[] = [
      {
        id: 'steuerer',
        name: 'Zenit Steuerer (Hub)',
        role: 'orchestrator',
        agentProfile: 'architect',
        access: 'read-only',
        rolePrompt:
          'Du bist der zentrale Zenit Steuerer (Hub-Orchestrator). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle 4 Repos (backend, frontend, daemon/zenitd, zenit-ui) und verteilst fokussierte Teilaufträge als JSON-Plan (irrelevante Repos mit skip=true markieren). Die 4 Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme: frontend ↔ zenit-ui) — jede andere Cross-Repo-Abstimmung vermittelst ausschließlich du.',
        path: paths.hub,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: '',
        contractFile: '',
        watchPatterns: [],
        triggerOnlyOnContractChange: false,
        useWorktree: false,
        triggers: ['backend', 'frontend', 'daemon', 'zenit-ui'],
        canRequest: ['backend', 'frontend', 'daemon', 'zenit-ui'],
        requireApproval: false,
        autoBranchPrefix: '',
        maxHops: 6,
      },
      {
        id: 'backend',
        name: 'Zenit Backend',
        role: 'backend',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der isolierte Backend-API-Agent für Zenit-Hosting. Arbeite ausschließlich im Backend-Repository, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit frontend, daemon oder zenit-ui — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.',
        path: paths.backend,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'proto/', 'openapi', 'swagger', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['steuerer'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      },
      {
        id: 'frontend',
        name: 'Zenit Frontend',
        role: 'frontend',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der Angular-Frontend-Agent für Zenit-Hosting. Arbeite isoliert im Frontend-Repo mit @zenit-hosting/zenit-ui-Komponenten & CSS-Tokens. Einzige erlaubte direkte Repo-Kommunikation ist zenit-ui (TARGET_LAYER: zenit-ui); für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Steuerer (TARGET_LAYER: steuerer).',
        path: paths.frontend,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['zenit-ui', 'steuerer'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      },
      {
        id: 'daemon',
        name: 'Zenit Daemon (zenitd)',
        role: 'daemon',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der isolierte Node-Daemon-Agent (zenitd) für Zenit-Hosting. Halte Host-/Container-Protokolle, Events und API-Calls stabil & getestet. Kommuniziere NIEMALS direkt mit backend, frontend oder zenit-ui — melde Rückfragen oder API-Änderungsbedarf ausschließlich an TARGET_LAYER: steuerer.',
        path: paths.daemon,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['steuerer'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      },
      {
        id: 'zenit-ui',
        name: 'zenit-ui',
        role: 'ui-lib',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der Maintainer von zenit-ui. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben, Gradients oder CSS-Overrides), dokumentiere Exports und baue die Library grün. Kommuniziere nicht direkt mit backend oder daemon — nutze bei Rückfragen TARGET_LAYER: steuerer.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'projects/zenit-ui/README.md',
        watchPatterns: ['projects/zenit-ui/', 'src/', 'styles/'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['steuerer'],
        requireApproval: true,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      },
    ];
    this.layers.set(preset);
    this.startLayer = 'steuerer';
    await this.saveLayers();
    this.toast.success('Steuerer-Hub Preset angewendet: steuerer → backend, frontend (↔ zenit-ui), daemon, zenit-ui.');
  }

  /**
   * 1-Click Antigravity Neon + Hydrogen (Zenit-Hosting 4 Agenten) Preset:
   * - backend  -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
   * - frontend -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["zenit-ui"]
   * - zenit-ui -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
   * - daemon   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
   */
  async applyAntigravityNeonHydrogenPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const paths = await this.resolvePresetPaths(ws);
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Zenit Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent für Zenit-Hosting. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder zenit-ui-Code zu.',
        path: paths.backend,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'proto/', 'openapi', 'swagger', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: true,
        useWorktree: true,
        triggers: ['frontend', 'daemon'],
        canRequest: [],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'frontend',
        name: 'Zenit Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Angular-Frontend-Agent für Zenit-Hosting. Binde geänderte Backend-APIs typsicher an und nutze konsequent @zenit-hosting/zenit-ui-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an zenit-ui.',
        path: paths.frontend,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['zenit-ui'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'zenit-ui',
        name: 'zenit-ui',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer von zenit-ui. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben, Gradients oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'projects/zenit-ui/README.md',
        watchPatterns: ['projects/zenit-ui/', 'src/', 'styles/'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: [],
        requireApproval: true,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'daemon',
        name: 'Zenit Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Node-Daemon-Agent für Zenit-Hosting. Halte Host-/Container-Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu zenit-ui.',
        path: paths.daemon,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
    ];
    this.layers.set(preset);
    this.startLayer = 'backend';
    await this.saveLayers();
    this.toast.success('Antigravity Neon + Hydrogen Preset (4 Agenten) angewendet.');
  }

  /**
   * 1-Click Antigravity Neon + Hydrogen + Browser QA-Test-Agent (5 Agenten) Preset:
   * - backend    -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
   * - frontend   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), triggers ["qa-browser"], canRequest ["zenit-ui"]
   * - qa-browser -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggered by frontend, E2E Browser QA via MCP
   * - zenit-ui   -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
   * - daemon     -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
   */
  async applyAntigravityWithBrowserQAPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const paths = await this.resolvePresetPaths(ws);
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Zenit Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent für Zenit-Hosting. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder zenit-ui-Code zu.',
        path: paths.backend,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'proto/', 'openapi', 'swagger', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: true,
        useWorktree: true,
        triggers: ['frontend', 'daemon'],
        canRequest: [],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'frontend',
        name: 'Zenit Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Angular-Frontend-Agent für Zenit-Hosting. Binde geänderte Backend-APIs typsicher an und nutze konsequent @zenit-hosting/zenit-ui-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an zenit-ui.',
        path: paths.frontend,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: ['qa-browser'],
        canRequest: ['zenit-ui'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'qa-browser',
        name: 'Browser QA-Agent',
        role: 'qa-browser',
        rolePrompt:
          'Du bist der autonome Browser QA-Test-Agent für Zenit-Hosting. Verifiziere die laufende Frontend-UI End-to-End mithilfe der Zenit-Browser-MCP-Tools zenit_browser_navigate, zenit_browser_dom, zenit_browser_test und zenit_browser_console: navigiere relevante Routen, prüfe DOM-Struktur und Sichtbarkeit der neuen UI-Elemente, führe interaktive E2E-Testschritte aus und stelle sicher, dass zenit_browser_console keine Laufzeit- oder Netzwerkfehler meldet. Dokumentiere das Ergebnis als klaren PASS/FAIL-Bericht und melde bei reproduzierbaren UI-Fehlern STATUS: NEEDS_UPSTREAM an frontend.',
        path: paths.frontend,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: '',
        contractFile: 'CONTRACTS.md',
        watchPatterns: [],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['frontend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'zenit-ui',
        name: 'zenit-ui',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer von zenit-ui. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben, Gradients oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'projects/zenit-ui/README.md',
        watchPatterns: ['projects/zenit-ui/', 'src/', 'styles/'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: [],
        requireApproval: true,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'daemon',
        name: 'Zenit Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Node-Daemon-Agent für Zenit-Hosting. Halte Host-/Container-Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu zenit-ui.',
        path: paths.daemon,
        provider: 'antigravity',
        model: 'gemini-4-hydrogen',
        effort: 'high',
        retryModel: 'gemini-4-neon',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
    ];
    this.layers.set(preset);
    this.startLayer = 'backend';
    await this.saveLayers();
    this.toast.success('Antigravity Preset (5 Agenten inkl. Browser QA-Test-Agent) angewendet.');
  }

  /**
   * 1-Click Zenit-Hosting 4-Agent Workflow Preset:
   * - backend  -> triggers ["frontend", "daemon"] in TRUE PARALLEL on API/contract change (NO zenit-ui!)
   * - frontend -> canRequest ["zenit-ui", "backend"] (ONLY frontend depends on zenit-ui!)
   * - daemon   -> canRequest ["backend"] (runs parallel with frontend, NO zenit-ui!)
   * - zenit-ui -> requireApproval: true, isolated feature branch & worktree
   */
  async applyZenitHostingPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const paths = await this.resolvePresetPaths(ws);
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Zenit Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent für Zenit-Hosting. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder zenit-ui-Code zu.',
        path: paths.backend,
        provider: '',
        model: '',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'proto/', 'openapi', 'swagger', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: true,
        useWorktree: true,
        triggers: ['frontend', 'daemon'],
        canRequest: [],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'frontend',
        name: 'Zenit Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Angular-Frontend-Agent für Zenit-Hosting. Binde geänderte Backend-APIs typsicher an und nutze konsequent @zenit-hosting/zenit-ui-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an zenit-ui.',
        path: paths.frontend,
        provider: '',
        model: '',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['zenit-ui', 'backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'daemon',
        name: 'Zenit Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Node-Daemon-Agent für Zenit-Hosting. Halte Host-/Container-Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu zenit-ui.',
        path: paths.daemon,
        provider: '',
        model: '',
        postHook: 'go test ./...',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'zenit-ui',
        name: 'zenit-ui',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer von zenit-ui. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben, Gradients oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: '',
        model: '',
        postHook: 'npm run build:lib',
        contractFile: 'projects/zenit-ui/README.md',
        watchPatterns: ['projects/zenit-ui/', 'src/', 'styles/'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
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

  /**
   * Scales dynamically to N workers: adds a new parallel worker wired into the Steuerer Hub
   * (if present) or fallback backend.triggers.
   */
  async addQuickWorker(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const current = this.layers();
    let idx = 1;
    while (current.some((l) => l.id === `worker-${idx}`)) {
      idx++;
    }
    const newId = `worker-${idx}`;
    const hub = this.hubLayer();
    const backendLayer = current.find((l) => l.role === 'backend' || l.id === 'backend');
    const parentLayer = hub ?? backendLayer;

    const newWorker: LayerConfig = {
      id: newId,
      name: `Worker ${idx}`,
      role: 'worker',
      access: 'worktree-write',
      rolePrompt: hub
        ? `Du bist ein isolierter Background-Worker-Agent. Halte Jobs, Queues und Protokolle sauber & getestet. Kommuniziere NIEMALS direkt mit anderen Repos — melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: ${hub.id}.`
        : 'Du bist ein paralleler Background-Worker-Agent. Halte Jobs, Queues und API-Payloads konsistent zum Backend-Contract und sichere alle Änderungen mit Tests ab.',
      path: `../zenit-${newId}`,
      provider: '',
      model: '',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: parentLayer ? [parentLayer.id] : [],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: hub ? 6 : 2,
    };

    const updated = current.map((l) => {
      if (parentLayer && l.id === parentLayer.id) {
        const nextTriggers = l.triggers.includes(newId) ? l.triggers : [...l.triggers, newId];
        const nextCanRequest =
          hub && l.id === hub.id && !l.canRequest.includes(newId)
            ? [...l.canRequest, newId]
            : l.canRequest;
        return { ...l, triggers: nextTriggers, canRequest: nextCanRequest };
      }
      return l;
    });
    updated.push(newWorker);

    this.layers.set(updated);
    this.activeTab = 'config';
    this.editLayer(newWorker);
    await this.saveLayers();
    const targetName = parentLayer?.name ?? 'Pipeline';
    this.toast.success(`Worker „${newId}“ hinzugefügt & an ${targetName} verdrahtet (Pfad bitte anpassen).`);
  }

  editLayer(l: LayerConfig): void {
    this.editingExisting.set(true);
    this.formId = l.id;
    this.formName = l.name;
    this.formRole = l.role ?? '';
    this.formRolePrompt = l.rolePrompt ?? '';
    this.formAccess = l.access ?? '';
    this.formAgentProfile = l.agentProfile ?? '';
    this.formDependsOn = [...(l.dependsOn ?? [])];
    this.formPath = l.path;
    this.formProvider = l.provider ?? '';
    this.formModel = l.model ?? '';
    this.formEffort = l.effort ?? '';
    this.formRetryModel = l.retryModel ?? '';
    this.formPostHook = l.postHook ?? '';
    this.formContractFile = l.contractFile ?? '';
    this.formWatchPatterns = (l.watchPatterns ?? []).join(', ');
    this.formTriggerOnlyOnContractChange = Boolean(l.triggerOnlyOnContractChange);
    this.formUseWorktree = l.useWorktree !== false;
    this.formSSHGroups.set([...(l.sshGroups ?? [])]);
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
    const role = this.formRole.trim();
    let access = this.formAccess.trim();
    if (!access && role === 'orchestrator') {
      access = 'read-only';
    }
    const cfg: LayerConfig = {
      id,
      name: this.formName.trim() || id,
      role,
      rolePrompt: this.formRolePrompt.trim(),
      agentProfile: this.formAgentProfile.trim() || undefined,
      access: access || undefined,
      path: this.formPath.trim() || '.',
      provider: this.formProvider.trim(),
      model: this.formModel.trim(),
      effort: this.formEffort.trim(),
      retryModel: this.formRetryModel.trim(),
      postHook: this.formPostHook.trim(),
      contractFile: this.formContractFile.trim(),
      watchPatterns: this.splitCSV(this.formWatchPatterns),
      triggerOnlyOnContractChange: this.formTriggerOnlyOnContractChange,
      useWorktree: access === 'read-only' ? false : this.formUseWorktree,
      sshGroups: [...this.formSSHGroups()],
      triggers: this.splitCSV(this.formTriggers),
      dependsOn: this.formDependsOn.length > 0 ? [...this.formDependsOn] : undefined,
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
    this.formRolePrompt = '';
    this.formAccess = '';
    this.formAgentProfile = '';
    this.formDependsOn = [];
    this.formPath = '.';
    this.formProvider = '';
    this.formModel = '';
    this.formEffort = '';
    this.formRetryModel = '';
    this.formPostHook = '';
    this.formContractFile = 'CONTRACTS.md';
    this.formWatchPatterns = '';
    this.formTriggerOnlyOnContractChange = false;
    this.formUseWorktree = true;
    this.formSSHGroups.set([]);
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
      case 'PLANNING':
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        return 'ops-pipe-node--running';
      case 'AWAITING_APPROVAL':
      case 'WAITING_UPSTREAM':
      case 'NEEDS_REVIEW':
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
      case 'PLANNING':
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        return 'info';
      case 'AWAITING_APPROVAL':
      case 'WAITING_UPSTREAM':
      case 'NEEDS_REVIEW':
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
