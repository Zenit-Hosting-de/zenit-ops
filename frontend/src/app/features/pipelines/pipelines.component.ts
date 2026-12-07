import {
  ChangeDetectionStrategy,
  Component,
  OnDestroy,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { CdkMenuTrigger } from '@angular/cdk/menu';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZDialog,
  ZDisclosure,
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
  Z_MENU,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { PipelinePrReviewTabComponent } from './pr-review-tab.component';
import {
  ApprovalRequest,
  BusEvent,
  DeployProfile,
  DiffFinding,
  DirEntry,
  LayerConfig,
  LayerExecution,
  LayerState,
  LinkedPRsResult,
  LiveLayerSnapshot,
  ModelOption,
  OrchestratorPlan,
  PipelineArtifactItem,
  PipelineArtifactsResponse,
  PipelineDeployLayerResult,
  PipelineDeployResponse,
  PipelineLiveSnapshot,
  PipelineMergeResponse,
  PipelineReview,
  PipelineRun,
  ProviderStatus,
  RunCostSummary,
  ScheduledTask,
  SSHGroup,
  SSHHost,
  SteuererHubEdge,
  SteuererHubNode,
  SteuererHubView,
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

interface RunLayerStats {
  total: number;
  done: number;
  failed: number;
  failedHook: number;
  awaitingApproval: number;
  running: number;
  skipped: number;
  blocked: number;
  doneLayerIds: string[];
  failedLayerIds: string[];
}

interface RunWorktreeChangesSummary {
  hasChanges: boolean;
  changedRepos: number;
  changedFiles: number;
  commitCount: number;
  source: 'review' | 'live' | 'none';
}

@Component({
  selector: 'app-pipelines',
  imports: [
    FormsModule,
    RouterLink,
    CdkMenuTrigger,
    Z_MENU,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZDisclosure,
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
    PipelinePrReviewTabComponent,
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

    .pipe-preplan-box {
      margin-top: var(--space-3);
      padding: var(--space-3);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
    }

    .pipe-run-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      margin-bottom: var(--space-3);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-partial-callout {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--success-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--success);
    }

    .pipe-pr-selection-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-form-section {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-form-section__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-bottom: var(--space-2);
      border-bottom: 1px solid var(--border);
    }

    .pipe-var-chips {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-1);
    }

    .pipe-deploy-preview-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
    }

    .pipe-deploy-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
      align-items: start;
      gap: var(--space-3);
      min-width: 0;
    }

    .pipe-flow-canvas {
      display: flex;
      flex-wrap: wrap;
      align-items: stretch;
      gap: var(--space-2);
      padding: var(--space-3);
      border-radius: var(--radius-md);
      background: var(--surface);
      border: 1px solid var(--border);
    }

    .pipe-flow-node {
      flex: 1 1 165px;
      min-width: 0;
      display: grid;
      align-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-top: 3px solid var(--border-control);
    }

    .pipe-flow-node--done {
      border-top-color: var(--success);
    }

    .pipe-flow-node--active {
      border-top-color: var(--info);
    }

    .pipe-flow-node--prod {
      border-top-color: var(--accent);
    }

    .pipe-flow-arrow {
      display: flex;
      align-items: center;
      color: var(--text-subtle);
      flex-shrink: 0;
    }

    .pipe-deploy-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      min-width: 0;
      overflow: hidden;
    }

    .pipe-deploy-card pre {
      max-width: 100%;
      max-height: 220px;
      overflow: auto;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .pipe-deploy-card--ssh {
      border-left-color: var(--warning);
    }

    .pipe-deploy-card--ci {
      border-left-color: var(--info);
    }

    .pipe-deploy-card--ok {
      border-left-color: var(--success);
    }

    .pipe-deploy-card--fail {
      border-left-color: var(--danger);
    }

    .pipe-deploy-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .pipe-deploy-card__meta {
      display: grid;
      gap: var(--space-1);
      color: var(--text-muted);
    }

    .pipe-cmd-clamp {
      display: -webkit-box;
      -webkit-line-clamp: 2;
      -webkit-box-orient: vertical;
      overflow: hidden;
      word-break: break-all;
    }

    .pipe-deploy-card__actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: flex-end;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .pipe-auto-strip {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .pipe-hub-topology {
      display: grid;
      gap: var(--space-3);
    }

    .pipe-hub-rationale {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .pipe-hub-root {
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

    .pipe-hub-spokes-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    }

    .pipe-hub-node {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      align-content: start;
      min-width: 0;
    }

    .pipe-hub-node--running {
      border-left-color: var(--info);
    }

    .pipe-hub-node--done {
      border-left-color: var(--success);
    }

    .pipe-hub-node--warning {
      border-left-color: var(--warning);
      background: var(--warning-subtle);
    }

    .pipe-hub-node--failed {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .pipe-hub-node--skipped {
      background: var(--surface);
    }

    .pipe-hub-edges {
      display: grid;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .pipe-edge-pill {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-mediation-queue {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--warning-subtle);
      border: 1px solid var(--border);
      border-left: 3px solid var(--warning);
      border-radius: var(--radius-sm);
    }

    .pipe-mediation-item {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .pipe-telemetry-box {
      gap: var(--space-1);
      padding: var(--space-2);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-kpi-bar {
      margin-bottom: var(--space-3);
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
    }

    .pipe-live-grid {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: var(--space-4);
      align-items: start;
    }

    @media (min-width: 1024px) {
      .pipe-live-grid {
        grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
      }
    }

    .pipe-stream-empty {
      padding: var(--space-3);
      border: 1px dashed var(--border);
      border-radius: var(--radius-sm);
    }

    .pipe-stream-list {
      max-height: 420px;
      overflow-y: auto;
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      padding: var(--space-2);
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
    }

    .pipe-stream-item {
      padding: var(--space-2);
      border-radius: var(--radius-sm);
      background: var(--surface);
      border: 1px solid var(--border);
      display: flex;
      flex-direction: column;
      gap: var(--space-1);
    }

    .pipe-worktree-card {
      padding: var(--space-2) var(--space-3);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
    }

    .pipe-pr-preview-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .pipe-layer-table {
      width: 100%;
    }

    .pipe-layer-table td {
      vertical-align: top;
    }

    .pipe-path-cell {
      max-width: 220px;
      word-break: break-all;
    }

    .pipe-hook-cell {
      max-width: 220px;
      word-break: break-word;
    }

    .pipe-actions-cell {
      white-space: nowrap;
      width: 1%;
    }

    .pipe-actions-row {
      display: flex;
      flex-direction: column;
      align-items: stretch;
      gap: var(--space-1);
    }

    .pipe-run-selector-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .pipe-run-selector-bar__control {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      flex: 1 1 320px;
      min-width: 0;
    }

    .pipe-run-selector-bar__select {
      flex: 1 1 260px;
      min-width: 220px;
      max-width: 560px;
    }

    .pipe-resume-compact {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .pipe-resume-compact__main {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
      flex: 1 1 300px;
    }

    .pipe-resume-compact__reason {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      min-width: 0;
      flex: 1 1 180px;
    }

    .pipe-subtask-prompt {
      display: grid;
      gap: var(--space-1);
    }

    .pipe-subtask-prompt__text {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .pipe-subtask-prompt__text--clamped {
      display: -webkit-box;
      -webkit-line-clamp: 3;
      -webkit-box-orient: vertical;
      overflow: hidden;
    }
  `,
  template: `
    <z-page-header
      title="Pipelines &amp; Multi-Agent-Workflow"
      [sub]="state.selectedWorkspace() ? 'Parallele Multi-Repo-Orchestrierung für ' + state.selectedWorkspace()!.name + ' (isolierte git worktrees + Cross-Repo PRs)' : 'Konfigurierbarer Layer-Graph & ephemere Multi-Agent-Pipelines'"
    >
      @if (state.selectedWorkspace(); as ws) {
        <button
          zBtn="primary"
          size="sm"
          type="button"
          [attr.aria-expanded]="isStartFormOpen()"
          (click)="toggleStartForm()"
        >
          <z-icon [name]="isStartFormOpen() && state.activePipelineRuns().length > 0 ? 'close' : 'add'" size="sm" />
          {{ isStartFormOpen() && state.activePipelineRuns().length > 0 ? 'Formular schließen' : 'Neue Pipeline' }}
        </button>
        <button zBtn="secondary" size="sm" type="button" [cdkMenuTriggerFor]="presetMenu">
          <z-icon name="hub" size="sm" />
          Topologie-Preset ▾
        </button>
        <ng-template #presetMenu>
          <z-menu>
            <button zMenuItem icon="hub" (triggered)="applySteuererHubPreset()">
              Multi-Repo Hub-&amp;-Spoke (Hub → 4 isolierte Repos)
            </button>
            <button zMenuItem icon="bolt" (triggered)="applyAntigravityNeonHydrogenPreset()">
              4 Agenten (Direkt: Backend → FE/Service)
            </button>
            <button zMenuItem icon="travel_explore" (triggered)="applyAntigravityWithBrowserQAPreset()">
              5 Agenten + Browser QA
            </button>
            <z-menu-separator />
            <button zMenuItem icon="auto_awesome" (triggered)="applyDefaultMultiRepoPreset()">
              4 Agenten (Workspace-Standard-Provider)
            </button>
          </z-menu>
        </ng-template>
        <button zBtn="ghost" size="sm" type="button" (click)="addQuickWorker()">
          <z-icon name="add" size="sm" />
          Worker
        </button>
        @if (activeRun(); as run) {
          @if (isRunActive(run)) {
            <button zBtn="danger" size="sm" type="button" (click)="abortRun(run.id)">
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
                        <z-badge [status]="isPrimary ? 'warning' : 'info'">
                          {{ isPrimary ? 'Gezielte Freigabe' : 'Parallel ausstehend' }}
                        </z-badge>
                      }
                    </div>
                  </div>

                  <p class="body-sm" style="margin: 0;">
                    <strong>Upstream-Anforderung:</strong> {{ ap.request }}
                  </p>

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="acting()"
                      (click)="decideApproval(run.id, true, ap.targetLayer)"
                    >
                      <z-icon name="check_circle" size="sm" />
                      {{ ap.targetLayer }} freigeben &amp; starten
                    </button>
                    <button
                      zBtn="danger"
                      size="sm"
                      type="button"
                      [loading]="acting()"
                      (click)="decideApproval(run.id, false, ap.targetLayer)"
                    >
                      <z-icon name="cancel" size="sm" />
                      Ablehnen
                    </button>
                  </div>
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
                      hint="Strg+Enter / Cmd+Enter zum schnellen Absenden."
                    >
                      <textarea
                        zInput
                        [id]="'hitl-answer-' + item.layerId"
                        [name]="'humanAnswer_' + item.layerId"
                        rows="2"
                        [ngModel]="getHumanAnswerDraft(item.layerId)"
                        (ngModelChange)="setHumanAnswerDraft(item.layerId, $event)"
                        (keydown.control.enter)="onHitlSubmitShortcut($event, run.id, item.layerId)"
                        (keydown.meta.enter)="onHitlSubmitShortcut($event, run.id, item.layerId)"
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
          @let failedBannerStats = runLayerStats(run);
          <section class="ops-approval-banner" role="region" aria-label="Pipeline-Lauf fortsetzen">
            <div class="pipe-resume-compact">
              <div class="pipe-resume-compact__main">
                @let budgetBlock = isBudgetBlock(run.blockedReason ?? '') || isBudgetBlock(resumeReason(run));
                <z-badge [status]="run.status === 'BLOCKED' ? 'warning' : 'danger'" [dot]="true">
                  {{
                    budgetBlock
                      ? 'BUDGET / KOSTENLIMIT'
                      : run.status === 'ABORTED'
                        ? 'UNTERBROCHEN'
                        : run.status === 'BLOCKED'
                          ? 'REVIEW / BLOCKIERT'
                          : 'FEHLGESCHLAGEN' + (isTimeoutReason(resumeReason(run)) ? ' / TIMEOUT' : '')
                  }}
                </z-badge>
                @if (failedBannerStats.total > 0) {
                  <z-badge [status]="failedBannerStats.done > 0 ? 'success' : 'neutral'">
                    {{ failedBannerStats.done }}/{{ failedBannerStats.total }} DONE
                  </z-badge>
                }
                @if (failedBannerStats.failed > 0) {
                  <z-badge status="danger">
                    {{ failedBannerStats.failed }} {{ failedBannerStats.failedHook === failedBannerStats.failed ? 'FAILED_HOOK' : 'FAILED' }}
                  </z-badge>
                }
                <span
                  class="body-sm pipe-resume-compact__reason"
                  [title]="resumeReason(run) || ('Lauf ' + run.id + ' bereit zum Fortsetzen auf Ebene ' + (firstResumableLayer(run) || run.startLayer))"
                >
                  @if (resumeReason(run)) {
                    {{ resumeReason(run) }}
                  } @else {
                    Lauf <span class="z-mono">{{ run.id }}</span> pausiert · Ebene {{ firstResumableLayer(run) || run.startLayer }}
                  }
                </span>
              </div>

              <div class="z-cluster">
                @if (failedBannerStats.done > 0 && !showResumeForm()) {
                  <button zBtn="secondary" size="sm" type="button" (click)="openReviewForDoneLayers(run)">
                    <z-icon name="difference" size="sm" />
                    Review ({{ failedBannerStats.done }} DONE)
                  </button>
                }
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  [attr.aria-expanded]="showResumeForm()"
                  (click)="toggleResumeForm()"
                >
                  <z-icon [name]="showResumeForm() ? 'expand_less' : 'expand_more'" size="sm" />
                  {{ showResumeForm() ? 'Hinweis ausblenden' : 'Hinweis &amp; Optionen' }}
                </button>
              </div>
            </div>

            @if (budgetBlock) {
              <p class="body-sm z-muted" style="margin: 0;">Budget in Telemetrie anheben und dann fortsetzen</p>
              @if (isRunCostCapBlock(run)) {
                <form class="z-cluster" (ngSubmit)="retryWithHigherCostCap(run)">
                  <z-field label="Neues Kostenlimit (USD)" for="retry-max-cost">
                    <input
                      zInput
                      id="retry-max-cost"
                      name="retryMaxCostUsd"
                      type="number"
                      min="0.01"
                      step="0.01"
                      [ngModel]="retryMaxCostUsd ?? (run.maxCostUsd ?? 0) * 2"
                      (ngModelChange)="retryMaxCostUsd = $event"
                    />
                  </z-field>
                  <button zBtn="primary" size="sm" type="submit" [loading]="acting()">
                    <z-icon name="play_arrow" size="sm" />
                    Mit höherem Limit fortsetzen
                  </button>
                </form>
              }
            }

            @if (showResumeForm()) {
              @if (failedBannerStats.done > 0) {
                <div class="pipe-partial-callout">
                  <div class="z-cluster">
                    <z-badge status="success" [dot]="true">Teil-Übernahme möglich</z-badge>
                    <span class="body-sm">
                      <strong>{{ failedBannerStats.done }}/{{ failedBannerStats.total }} Layer</strong> sind bereits <code>DONE</code> und können unabhängig vom fehlgeschlagenen Layer geprüft und als PR/MR übernommen werden.
                    </span>
                  </div>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" type="button" (click)="openReviewForDoneLayers(run)">
                      <z-icon name="difference" size="sm" />
                      Review &amp; PRs für {{ failedBannerStats.done }} DONE-Layer
                    </button>
                  </div>
                </div>
              }

              @if (failedHookOutput(run); as hookErr) {
                <pre class="ops-pipe-log mono-sm" style="max-height: 180px; overflow: auto;">{{ hookErr }}</pre>
              }

              <form class="z-stack" (ngSubmit)="continueRun(run.id, firstResumableLayer(run))">
                <z-field
                  label="Optionaler Fortsetzungshinweis (leer lassen zum direkten Weitermachen)"
                  for="resume-note"
                  [hint]="'Worktree & ' + (run.humanAnswers?.length ?? 0) + ' bisherige Antwort(en) werden automatisch übernommen · Strg+Enter / Cmd+Enter zum sofortigen Fortsetzen.'"
                >
                  <textarea
                    zInput
                    id="resume-note"
                    name="continuationNote"
                    rows="2"
                    [(ngModel)]="continuationNote"
                    (keydown.control.enter)="onContinueSubmitShortcut($event, run.id, firstResumableLayer(run))"
                    (keydown.meta.enter)="onContinueSubmitShortcut($event, run.id, firstResumableLayer(run))"
                    placeholder="Optional: z. B. Prüfe den bestehenden Worktree-Stand und setze direkt beim nächsten Schritt fort."
                  ></textarea>
                </z-field>
                <div class="z-cluster">
                  <button zBtn="primary" size="sm" type="submit" [loading]="acting()">
                    <z-icon name="play_arrow" size="sm" />
                    In diesem Lauf direkt weitermachen
                  </button>
                  @if (failedLayersCount(run) > 1) {
                    <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="retryAllFailed(run.id)">
                      <z-icon name="restart_alt" size="sm" />
                      Alle fehlgeschlagenen wiederholen ({{ failedLayersCount(run) }})
                    </button>
                  }
                  @if (hasFailedHook(run)) {
                    <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="retryLayerHook(run.id, firstFailedHookLayer(run))">
                      <z-icon name="terminal" size="sm" />
                      Nur Hook wiederholen
                    </button>
                    <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="skipHook(run.id, firstFailedHookLayer(run))">
                      <z-icon name="check" size="sm" />
                      postHook überspringen &amp; als DONE weiter
                    </button>
                  }
                  <button zBtn="ghost" size="sm" type="button" (click)="showResumeForm.set(false)">
                    Abbrechen
                  </button>
                </div>
              </form>
            }
          </section>
        }

        @if (run.autoPrError) {
          <z-alert status="danger" title="Auto-PR fehlgeschlagen" icon="error">
            {{ run.autoPrError }}
            <button zBtn="secondary" size="sm" type="button" zAlertAction (click)="openReviewTab()">Review &amp; PRs öffnen</button>
          </z-alert>
        }
        @if (run.autoMergeStatus === 'failed' || run.autoMergeStatus === 'skipped') {
          <z-alert
            status="danger"
            [title]="run.autoMergeStatus === 'failed' ? 'Auto-Merge fehlgeschlagen' : 'Auto-Merge übersprungen'"
            icon="error"
          >
            {{ run.autoMergeError }}
            <button zBtn="secondary" size="sm" type="button" zAlertAction (click)="openReviewTab()">Review &amp; PRs öffnen</button>
          </z-alert>
        }
      }

      @if (layersLoadError()) {
        <z-alert status="danger" title="Layer-Konfiguration konnte nicht geladen werden" icon="error">
          {{ layersLoadError() }} Speichern und Presets sind gesperrt, bis die Layer erfolgreich geladen wurden.
          <button zBtn="secondary" size="sm" type="button" (click)="loadWorkspacePipelineData(ws.id)">Erneut laden</button>
        </z-alert>
      }

      <z-tab-group ariaLabel="Pipeline Ansichten" [(value)]="activeTab" (valueChange)="onTabChange($event)">
        <!-- TAB 1: Live Pipeline View -->
        <z-tab-panel value="live" label="Live-Pipeline-View">
          <div class="z-stack" style="padding-top: var(--space-3);">
            @if (state.activePipelineRuns().length > 0) {
              <div class="pipe-run-selector-bar">
                <div class="pipe-run-selector-bar__control">
                  <label for="pipe-run-select" class="caption"><strong>Lauf</strong></label>
                  <div class="pipe-run-selector-bar__select">
                    <z-select size="sm">
                      <select
                        id="pipe-run-select"
                        [ngModel]="activeRun()?.id ?? ''"
                        (ngModelChange)="onSelectRun($event)"
                        name="selectedRun"
                      >
                        @if (actionableRuns().length > 0) {
                          <optgroup label="Aktion nötig / laufend">
                            @for (r of actionableRuns(); track r.id) {
                              @let rStats = runLayerStats(r);
                              <option [value]="r.id">{{ r.id }} · {{ r.status }} ({{ rStats.done }}/{{ rStats.total }} DONE) · {{ r.ticket.slice(0, 48) }}</option>
                            }
                          </optgroup>
                        }
                        @if (finishedRuns().length > 0) {
                          <optgroup label="Abgeschlossen">
                            @for (r of finishedRuns(); track r.id) {
                              @let rStats = runLayerStats(r);
                              <option [value]="r.id">{{ r.id }} · {{ r.status }} ({{ rStats.done }}/{{ rStats.total }} DONE) · {{ r.ticket.slice(0, 48) }}</option>
                            }
                          </optgroup>
                        }
                      </select>
                    </z-select>
                  </div>
                </div>
                <div class="z-cluster">
                  <z-badge status="neutral">{{ state.activePipelineRuns().length }} Runs</z-badge>
                  @if (actionableRuns().length > 0) {
                    <z-badge status="neutral">{{ actionableRuns().length }} brauchen Aktion</z-badge>
                  }
                  @if (activeRun(); as run) {
                    <z-badge [status]="runBadgeStatus(run.status)" [dot]="true">{{ run.status }}</z-badge>
                  }
                </div>
              </div>
            }

            <!-- Start New Pipeline Run (collapsed by default when runs exist) -->
            @if (isStartFormOpen()) {
              <z-panel title="Neue Multi-Layer-Pipeline starten">
                @if (state.activePipelineRuns().length > 0) {
                  <div class="z-cluster" zPanelActions>
                    <button zBtn="ghost" size="sm" type="button" (click)="showStartForm.set(false)">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                }
                @if (layers().length === 0) {
                  <z-alert status="info" title="Noch keine Ebenen konfiguriert">
                    Klicke oben auf „Topologie-Preset ▾“ (z. B. Steuerer-Hub für einen zentralen Steuerer mit isolierten Repos) oder wechsle zum Tab „Layer-Konfigurator“.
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
                        Strikte Repo-Isolation (Cross-Repo nur über <code>{{ hub.id }}</code>, Ausnahme: <code>frontend ↔ ui-lib</code>)
                      </span>
                    </div>
                  }

                  <form class="z-stack" (ngSubmit)="startPipeline()">
                    <z-field
                      label="Ticket / Aufgabenbeschreibung"
                      for="pipe-ticket"
                      [hint]="(hubLayer() ? 'Der Steuerer analysiert das Ticket Read-Only über alle Repos, überspringt irrelevante Repos und startet relevante Repos PARALLEL in eigenen Worktrees.' : 'Nachgelagerte Repos starten nach Abschluss automatisch PARALLEL in eigenen Worktrees.') + ' (Strg+Enter / Cmd+Enter zum Starten)'"
                    >
                      <textarea
                        zInput
                        id="pipe-ticket"
                        name="ticket"
                        rows="2"
                        [(ngModel)]="ticketPrompt"
                        (keydown.control.enter)="onTicketSubmitShortcut($event)"
                        (keydown.meta.enter)="onTicketSubmitShortcut($event)"
                        placeholder="z. B. Neuen API-Endpunkt im Backend bauen, im Service/Daemon umsetzen und im Frontend anzeigen"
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
                      @if (useWorktrees) {
                        <z-badge status="info">Worktrees</z-badge>
                      }
                      @if (autoPlan) {
                        <z-badge status="info">Auto-Plan</z-badge>
                      }
                      @if (enableVerifier) {
                        <z-badge status="success">Verifier{{ maxVerifierFixLoops > 0 ? ' · ' + maxVerifierFixLoops + '× Auto-Fix' : '' }}</z-badge>
                      }
                      @if (autoCreatePRs) {
                        <z-badge status="success">Auto-MR/PR + KI-Review</z-badge>
                      }
                      @if (autoMergeToDevelop) {
                        <z-badge status="warning">Auto-Merge → {{ autoMergeTargetBranch.trim() || 'develop' }}</z-badge>
                      }
                      <button zBtn="ghost" size="sm" type="button" (click)="activeTab = 'pr-review'">
                        <z-icon name="fact_check" size="sm" />
                        MR/PR-Review-Regeln
                      </button>
                    </div>

                    <z-disclosure summary="Erweiterte Pipeline-Optionen (Start-Ebene, Auto-MR/PR, Auto-Merge, Retries)">
                      <div class="z-stack" style="padding-top: var(--space-3);">
                        <z-field label="Start-Ebene" for="pipe-start-layer">
                          <z-select>
                            <select id="pipe-start-layer" name="startLayer" [(ngModel)]="startLayer">
                              @for (l of layers(); track l.id) {
                                <option [value]="l.id">{{ l.name }} ({{ l.role || l.id }})</option>
                              }
                            </select>
                          </z-select>
                        </z-field>

                        <div class="z-cluster">
                          <z-toggle [(checked)]="useWorktrees" ariaLabel="Isolierte Git-Worktrees verwenden" />
                          <span class="body-sm z-muted">Isolierte Git-Worktrees</span>
                          <z-toggle [(checked)]="autoRetry" ariaLabel="Automatischer Retry bei postHook-Fehler" />
                          <span class="body-sm z-muted">1× Auto-Retry</span>
                          <z-toggle [(checked)]="autoPlan" ariaLabel="Hybrid Organisator-Agent aktivieren" />
                          <span class="body-sm z-muted">Organisator-Planer</span>
                          <z-toggle [(checked)]="enableVerifier" ariaLabel="Read-Only Verifier-Gate am Ende aktivieren" />
                          <span class="body-sm z-muted">Read-Only Verifier-Gate</span>
                          <z-toggle [(checked)]="strictOutcome" ariaLabel="Striktes STATUS-Outcome erzwingen" />
                          <span class="body-sm z-muted">Striktes Outcome</span>
                        </div>

                        <div class="z-cluster">
                          <z-toggle [(checked)]="autoCreatePRs" ariaLabel="Auto-PRs/MRs nach Abschluss erstellen" />
                          <span class="body-sm z-muted">Auto-PRs/MRs erstellen (+ automatisches KI-Review)</span>
                          @if (autoCreatePRs) {
                            <z-checkbox [(checked)]="autoPRDraft" ariaLabel="Auto-PRs als Draft erstellen">
                              Als Draft
                            </z-checkbox>
                          }
                          <z-toggle
                            [(checked)]="autoMergeToDevelop"
                            ariaLabel="Nach Verifier-PASS automatisch in Ziel-Branch mergen (geschützte Branches gesperrt)"
                          />
                          <span class="body-sm z-muted">Auto-Merge → {{ autoMergeTargetBranch.trim() || 'develop' }}</span>
                          <div class="z-cluster" style="gap: var(--space-1);">
                            <label for="pipe-verifier-loops" class="body-sm z-muted">Verifier-Auto-Fix-Loop:</label>
                            <z-select size="sm" style="width: 110px;">
                              <select
                                id="pipe-verifier-loops"
                                name="maxVerifierFixLoops"
                                [(ngModel)]="maxVerifierFixLoops"
                              >
                                <option [ngValue]="0">0 (Aus)</option>
                                <option [ngValue]="1">1× Loop</option>
                                <option [ngValue]="2">2× Loops</option>
                                <option [ngValue]="3">3× Loops</option>
                              </select>
                            </z-select>
                          </div>
                        </div>

                        @if (autoMergeToDevelop) {
                          <div class="ops-form-row">
                            <z-field
                              label="Ziel-Branch (Auto-Merge)"
                              for="pipe-automerge-target"
                              hint="Branch, in den nach Verifier-PASS automatisch gemergt wird."
                            >
                              <input
                                zInput
                                id="pipe-automerge-target"
                                name="autoMergeTargetBranch"
                                [mono]="true"
                                [(ngModel)]="autoMergeTargetBranch"
                                placeholder="develop"
                              />
                            </z-field>
                            <z-field
                              label="Geschützte Branches (kommagetrennt)"
                              for="pipe-protected-branches"
                              hint="Diese Branches (inkl. Wildcards wie release/*) werden niemals automatisch gemergt."
                            >
                              <input
                                zInput
                                id="pipe-protected-branches"
                                name="protectedBranchesText"
                                [mono]="true"
                                [(ngModel)]="protectedBranchesText"
                                placeholder="main, master, prod, production, release/*, hotfix/*"
                              />
                            </z-field>
                          </div>
                        }
                      </div>
                    </z-disclosure>

                    @if (configuredDeployLayers().length > 0) {
                      <div class="pipe-deploy-preview-strip caption">
                        <z-icon name="rocket_launch" size="sm" />
                        <strong>Konfigurierte Release-Automation:</strong>
                        @for (dl of configuredDeployLayers(); track dl.id) {
                          <z-badge [status]="dl.deployMode === 'ssh' ? 'warning' : 'info'">
                            {{ dl.id }}:
                            @if (dl.deployMode === 'ssh') {
                              SSH → {{ dl.deployTarget || '?' }} ({{ dl.deployEnvironment || 'dev' }})
                            } @else {
                              GitLab CI ({{ dl.targetBranch || 'default' }})
                            }
                            {{ dl.autoDeploy ? ' · Auto' : '' }}
                          </z-badge>
                        }
                      </div>
                    }
                  </form>

                @if (prePlanPreview(); as pp) {
                  <div class="z-stack pipe-preplan-box">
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
            }

            <!-- Steuerer-Hub Topology, Dispatch Rationale & Mediation Queue -->
            @if (activeHubView(); as hubView) {
              @let hubRoot = hubRootNode(hubView);
              @let spokeNodes = hubSpokeNodes(hubView);
              @let directEdges = hubDirectEdges(hubView);
              @let mediationEdges = hubMediationEdges(hubView);
              @let hubPlan = activeRun()?.plan;
              <z-panel title="Steuerer-Hub Verteilung &amp; Vermittlung">
                <div class="z-cluster" zPanelActions>
                  <z-badge status="info" [dot]="true">Hub: {{ hubView.hubLayerId }}</z-badge>
                  <z-badge status="neutral">{{ spokeNodes.length }} Spokes</z-badge>
                  @if (hubPlan && shouldHideOrganisatorPlan(activeRun())) {
                    <z-badge status="info">{{ hubPlan.mode }}</z-badge>
                    @if (hubPlan.riskLevel) {
                      <z-badge [status]="hubPlan.riskLevel === 'high' ? 'danger' : hubPlan.riskLevel === 'medium' ? 'warning' : 'success'">
                        Risiko: {{ hubPlan.riskLevel }}
                      </z-badge>
                    }
                  }
                  @if (hubView.queuedMediations && hubView.queuedMediations.length > 0) {
                    <z-badge status="warning" [dot]="true">
                      {{ hubView.queuedMediations.length }} Vermittlung(en) in Warteschlange
                    </z-badge>
                  }
                  @if (hubView.parseWarning) {
                    <z-badge status="warning" [dot]="true">Plan-Warnung</z-badge>
                  }
                </div>

                <div class="pipe-hub-topology">
                  @if (hubView.parseWarning) {
                    <z-alert status="warning" title="Steuerer-Plan-Warnung (Fallback-Verteilung aktiv)">
                      {{ hubView.parseWarning }}
                    </z-alert>
                  }

                  @if (hubView.planRationale) {
                    <div class="pipe-hub-rationale">
                      <span class="caption z-subtle"><strong>Auswahl- &amp; Verteilungsbegründung:</strong></span>
                      <p class="body-sm" style="margin: 0;">{{ hubView.planRationale }}</p>
                    </div>
                  }

                  @if (hubRoot) {
                    <div class="pipe-hub-root">
                      <div class="z-cluster">
                        <z-icon name="hub" size="sm" />
                        <span class="title-sm">{{ hubRoot.name }}</span>
                        <span class="caption z-mono z-subtle">{{ hubRoot.id }}</span>
                        @if (hubRoot.role) {
                          <z-badge status="info">{{ hubRoot.role }}</z-badge>
                        }
                        @if (hubRoot.access) {
                          <z-badge [status]="hubRoot.access === 'read-only' ? 'warning' : 'neutral'">{{ hubRoot.access }}</z-badge>
                        }
                      </div>
                      <div class="z-cluster">
                        <span class="caption z-muted">↓ verteilt an {{ spokeNodes.length }} Repo-Spoke(s)</span>
                        <z-badge [status]="hubNodeBadgeStatus(hubRoot.status)" [dot]="isLayerActiveStatus(hubRoot.status)">
                          {{ hubRoot.status }}
                        </z-badge>
                      </div>
                    </div>
                  }

                  @if (spokeNodes.length > 0) {
                    <div class="pipe-hub-spokes-grid">
                      @for (node of spokeNodes; track node.id) {
                        @let dispatchStatus = hubDispatchStatus(hubView, node.id);
                        <div class="pipe-hub-node" [class]="hubNodeClass(node.status)">
                          <div class="ops-pipe-node__head">
                            <div class="z-cluster">
                              <span class="title-sm">{{ node.name }}</span>
                              <span class="caption z-mono z-subtle">{{ node.id }}</span>
                            </div>
                            <z-badge [status]="hubNodeBadgeStatus(node.status)" [dot]="isLayerActiveStatus(node.status)">
                              {{ node.status }}
                            </z-badge>
                          </div>

                          <div class="z-cluster">
                            @if (node.role) {
                              <z-badge status="info">{{ node.role }}</z-badge>
                            }
                            @if (node.access) {
                              <z-badge [status]="node.access === 'read-only' ? 'warning' : 'neutral'">{{ node.access }}</z-badge>
                            }
                            @if (dispatchStatus) {
                              <z-badge [status]="hubEdgeBadgeStatus(dispatchStatus)">Dispatch: {{ dispatchStatus }}</z-badge>
                            }
                          </div>

                          @if (node.skippedReason) {
                            <div class="caption z-muted">
                              <strong>Übersprungen:</strong> {{ node.skippedReason }}
                            </div>
                          }
                        </div>
                      }
                    </div>
                  }

                  @if (directEdges.length > 0 || mediationEdges.length > 0) {
                    <div class="pipe-hub-edges">
                      @if (directEdges.length > 0) {
                        <div class="z-cluster">
                          <span class="caption z-muted"><strong>Direkte Spoke-Ausnahmen:</strong></span>
                          @for (edge of directEdges; track edge.from + ':' + edge.to + ':' + (edge.status ?? '')) {
                            <span class="pipe-edge-pill caption z-mono">
                              <span>{{ edge.from }} ↔ {{ edge.to }}</span>
                              @if (edge.status) {
                                <z-badge [status]="hubEdgeBadgeStatus(edge.status)">{{ edge.status }}</z-badge>
                              }
                            </span>
                          }
                        </div>
                      }

                      @if (mediationEdges.length > 0) {
                        <div class="z-cluster">
                          <span class="caption z-muted"><strong>Aktive Hub-Vermittlungen:</strong></span>
                          @for (edge of mediationEdges; track edge.from + ':' + edge.to + ':' + (edge.status ?? '')) {
                            <span class="pipe-edge-pill caption z-mono">
                              <span>{{ edge.from }} → {{ edge.to }}</span>
                              @if (edge.status) {
                                <z-badge [status]="hubEdgeBadgeStatus(edge.status)">{{ edge.status }}</z-badge>
                              }
                            </span>
                          }
                        </div>
                      }
                    </div>
                  }

                  @if (hubView.queuedMediations && hubView.queuedMediations.length > 0) {
                    <div class="pipe-mediation-queue" role="region" aria-label="Warteschlange für Hub-Vermittlungen">
                      <div class="ops-pipe-node__head">
                        <div class="z-cluster">
                          <z-badge status="warning" [dot]="true">
                            Warteschlange für Hub-Vermittlungen ({{ hubView.queuedMediations.length }})
                          </z-badge>
                          <span class="caption z-muted">Spokes warten auf sequenzielle Vermittlung durch den Steuerer</span>
                        </div>
                      </div>
                      <div class="z-stack" style="gap: var(--space-2);">
                        @for (qm of hubView.queuedMediations; track qm.fromLayerId + ':' + qm.targetLayerId + ':' + $index) {
                          <div class="pipe-mediation-item">
                            <div class="z-cluster caption z-mono">
                              <z-badge status="neutral">#{{ $index + 1 }}</z-badge>
                              <strong>{{ qm.fromLayerId }} → {{ qm.targetLayerId }}</strong>
                            </div>
                            <p class="caption z-muted" style="margin: 0; white-space: pre-wrap; word-break: break-word;">{{ qm.request }}</p>
                          </div>
                        }
                      </div>
                    </div>
                  }
                </div>
              </z-panel>
            }

            <!-- Organisator Plan & Synthesis Banners when active run has plan/synthesis -->
            @if (activeRun(); as run) {
              @if (run.plan; as plan) {
                @if (!shouldHideOrganisatorPlan(run)) {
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
                    @if (plan.rationale && !isDuplicatePlanRationale(plan.rationale)) {
                      <p class="body-sm z-muted" style="margin: 0;">{{ plan.rationale }}</p>
                    }
                  </z-panel>
                }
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
                    } @else if (syn.verifierVerdict === 'UNVERIFIED') {
                      <z-alert status="warning" title="Verifier ohne gültiges Urteil — Auto-Merge, Auto-PR und Auto-Deploy gesperrt">
                        Der Verifier ist fehlgeschlagen oder hat kein VERDICT geliefert. Prüfe die Änderungen manuell, bevor du mergst, oder starte die letzte Ebene neu, damit der Verifier erneut läuft.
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
                  @let runStats = runLayerStats(run);
                  @let runTokens = liveRunTotalTokens(run);
                  @let runCost = liveRunCost(run);
                  <z-badge [status]="runBadgeStatus(run.status)" [dot]="true">{{ run.status }}</z-badge>
                  @if (runStats.total > 0) {
                    <z-badge [status]="runStats.done === runStats.total ? 'success' : runStats.done > 0 ? 'info' : 'neutral'">
                      {{ runStats.done }}/{{ runStats.total }} DONE
                    </z-badge>
                  }
                  @if (runStats.failed > 0) {
                    <z-badge status="danger" [dot]="true">
                      {{ runStats.failed }} {{ runStats.failedHook === runStats.failed ? 'FAILED_HOOK' : 'FAILED' }}
                    </z-badge>
                  }
                  @if (runStats.awaitingApproval > 0) {
                    <z-badge status="warning" [dot]="true">
                      {{ runStats.awaitingApproval }} AWAITING_APPROVAL
                    </z-badge>
                  }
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
                  @if (run.autoCreatePRs) {
                    <z-badge [status]="run.autoPrError ? 'danger' : 'info'">Auto-PRs{{ run.autoPRDraft ? ' (Draft)' : '' }}</z-badge>
                  }
                  @if (run.autoMergeToDevelop) {
                    <z-badge [status]="run.autoMergeStatus === 'failed' || run.autoMergeStatus === 'skipped' ? 'danger' : 'success'">Auto-Merge → {{ runAutoMergeTarget(run) }}</z-badge>
                  }
                  @if (run.maxVerifierFixLoops && run.maxVerifierFixLoops > 0) {
                    <z-badge status="neutral">
                      Fix-Loops: {{ run.verifierFixCount ?? 0 }}/{{ run.maxVerifierFixLoops }}
                    </z-badge>
                  }
                  <z-badge status="neutral">Hops: {{ run.hopCount }}/{{ run.maxHops }}</z-badge>
                  <z-badge status="neutral">{{ formatDuration(liveRunDurationSec(run)) }}</z-badge>
                  @if (runTokens > 0) {
                    <z-badge status="neutral">{{ formatTokens(runTokens) }}</z-badge>
                  }
                  <z-badge status="neutral">{{ formatCostUsd(runCost) }}</z-badge>
                  @if (canResumeRun(run)) {
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="acting()"
                      [attr.aria-expanded]="showResumeForm()"
                      (click)="toggleResumeForm()"
                    >
                      <z-icon name="play_arrow" size="sm" />
                      Fortsetzen (Resume)
                    </button>
                  }
                  @if (failedLayersCount(run) > 1) {
                    <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="retryAllFailed(run.id)">
                      <z-icon name="restart_alt" size="sm" />
                      Alle fehlgeschlagenen wiederholen
                    </button>
                  }
                  @if (!isRunActive(run)) {
                    <button zBtn="secondary" size="sm" type="button" [loading]="acting()" (click)="cloneRun(run)">
                      <z-icon name="content_copy" size="sm" />
                      Erneut ausführen (Klonen)
                    </button>
                    <button zBtn="ghost" size="sm" type="button" [loading]="acting()" (click)="deleteRun(run)">
                      <z-icon name="delete" size="sm" />
                      Lauf löschen
                    </button>
                  }
                  <button
                    [zBtn]="hasPartialSuccess(run) || (runStats.done > 0 && !isRunActive(run)) ? 'primary' : 'secondary'"
                    size="sm"
                    type="button"
                    (click)="hasPartialSuccess(run) ? openReviewForDoneLayers(run) : openReviewTab()"
                  >
                    <z-icon name="difference" size="sm" />
                    {{ hasPartialSuccess(run) ? 'Review & Teil-PRs (' + runStats.done + ' DONE)' : 'Review & PRs öffnen' }}
                  </button>
                </div>
              } @else {
                <div class="z-cluster" zPanelActions>
                  <z-badge status="neutral">{{ layers().length }} Agenten konfiguriert</z-badge>
                  <z-badge status="neutral">Hops: 0/{{ maxHopsPreview() }}</z-badge>
                </div>
              }

              @if (activeRun(); as run) {
                @let runStats = runLayerStats(run);
                @let wtChanges = runWorktreeChanges(run);
                @let runTokens = liveRunTotalTokens(run);
                @let runCost = liveRunCost(run);
                @let costSum = liveRunCostSummary(run);
                <div class="pipe-run-summary caption">
                  <div class="z-cluster">
                    <span class="z-mono">Lauf: <strong>{{ run.id }}</strong></span>
                    <z-badge [status]="runStats.done === runStats.total && runStats.total > 0 ? 'success' : runStats.done > 0 ? 'info' : 'neutral'">
                      {{ runStats.done }}/{{ runStats.total }} DONE
                    </z-badge>
                    @if (runStats.failed > 0) {
                      <z-badge status="danger">
                        {{ runStats.failed }} fehlgeschlagen
                      </z-badge>
                    }
                    @if (runStats.skipped > 0) {
                      <z-badge status="neutral">{{ runStats.skipped }} übersprungen</z-badge>
                    }
                    <span class="z-mono z-muted">Dauer: <strong>{{ formatDuration(liveRunDurationSec(run)) }}</strong></span>
                    @if (runTokens > 0) {
                      <span class="z-mono z-muted">Tokens: <strong>{{ formatTokens(runTokens) }}</strong></span>
                    }
                    <span class="z-mono z-muted">Gesamtkosten: <strong>{{ formatCostUsd(runCost) }}</strong></span>
                  </div>
                  <div class="z-cluster">
                    @if (wtChanges.hasChanges) {
                      <z-badge status="warning" [dot]="true">
                        Worktree-Änderungen: {{ wtChanges.changedRepos }} Repo(s){{ wtChanges.changedFiles > 0 ? ' · ' + wtChanges.changedFiles + ' Datei(en)' : wtChanges.commitCount > 0 ? ' · ' + wtChanges.commitCount + ' Commit(s)' : '' }}
                      </z-badge>
                    } @else if (run.useWorktrees) {
                      <z-badge status="neutral">Keine Worktree-Änderungen erkannt</z-badge>
                    } @else {
                      <z-badge status="neutral">Worktrees inaktiv</z-badge>
                    }
                    @if (costSum) {
                      @if (costSum.neonLayers > 0) {
                        <z-badge status="info">Neon: {{ costSum.neonLayers }}</z-badge>
                      }
                      @if (costSum.hydrogenLayers > 0) {
                        <z-badge status="success">Hydrogen: {{ costSum.hydrogenLayers }}</z-badge>
                      }
                      @if (costSum.otherLayers > 0) {
                        <z-badge status="neutral">Andere: {{ costSum.otherLayers }}</z-badge>
                      }
                      @if (costSum.estimatedQuotaSavedPct > 0) {
                        <z-badge status="success">~{{ roundPct(costSum.estimatedQuotaSavedPct) }}% Quota gespart</z-badge>
                      }
                    }
                  </div>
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
                    @let phase = liveLayerPhase(l.id, exec);
                    @let layerTokens = liveLayerTokens(l.id, exec);
                    @let layerCost = liveLayerCost(l.id, exec);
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
                          <div class="z-cluster">
                            @if (phase) {
                              <z-badge [status]="phaseBadgeStatus(phase)">{{ phaseLabel(phase) }}</z-badge>
                            }
                            <z-badge [status]="layerBadgeStatus(exec?.status ?? 'IDLE')" [dot]="true">
                              {{ exec?.status ?? 'IDLE' }}
                            </z-badge>
                          </div>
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
                            @if (liveLayerChangedCount(l.id, exec) > 0) {
                              <z-badge status="warning">{{ liveLayerChangedCount(l.id, exec) }} Datei(en) geändert</z-badge>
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
                            @if (layerTokens > 0) {
                              <z-badge status="neutral" [title]="layerTokensTooltip(l.id, exec)">
                                {{ formatTokens(layerTokens) }}
                              </z-badge>
                            }
                            @if (layerCost > 0) {
                              <z-badge status="neutral">{{ formatCostUsd(layerCost) }}</z-badge>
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
                          <div class="z-stack pipe-telemetry-box">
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

                        @if (exec?.subtaskPrompt; as subtask) {
                          <div class="pipe-subtask-prompt caption z-muted">
                            <div
                              class="pipe-subtask-prompt__text"
                              [class.pipe-subtask-prompt__text--clamped]="!isSubtaskExpanded(l.id)"
                            >
                              <strong>Teilauftrag:</strong> {{ subtask }}
                            </div>
                            @if (isLongSubtaskPrompt(subtask)) {
                              <div>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  [attr.aria-expanded]="isSubtaskExpanded(l.id)"
                                  (click)="toggleSubtaskExpanded(l.id)"
                                >
                                  <z-icon [name]="isSubtaskExpanded(l.id) ? 'expand_less' : 'expand_more'" size="sm" />
                                  {{ isSubtaskExpanded(l.id) ? 'Weniger anzeigen' : 'Details anzeigen' }}
                                </button>
                              </div>
                            }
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
                            @if (exec && exec.status === 'AWAITING_APPROVAL') {
                              <button zBtn="primary" size="sm" type="button" [loading]="acting()" (click)="decideApproval(run.id, true, l.id)">
                                <z-icon name="check_circle" size="sm" />
                                Freigeben
                              </button>
                              <button zBtn="danger" size="sm" type="button" [loading]="acting()" (click)="decideApproval(run.id, false, l.id)">
                                <z-icon name="cancel" size="sm" />
                                Ablehnen
                              </button>
                            }
                            @if (exec && (exec.status === 'FAILED_HOOK' || exec.status === 'FAILED' || exec.status === 'BLOCKED' || exec.status === 'ABORTED' || exec.status === 'NEEDS_REVIEW')) {
                              <button zBtn="primary" size="sm" type="button" [loading]="acting()" (click)="retryLayer(run.id, l.id)">
                                <z-icon name="replay" size="sm" />
                                {{ exec.status === 'FAILED_HOOK' ? 'Retry mit Fehler-Log' : 'Ebene direkt fortsetzen' }}
                              </button>
                            }
                            @if (exec && (exec.status === 'FAILED' || exec.status === 'FAILED_HOOK')) {
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="acting()"
                                title="Führt nur den postHook erneut aus — ohne LLM-Aufruf oder Token-Verbrauch"
                                (click)="retryLayerHook(run.id, l.id)"
                              >
                                <z-icon name="terminal" size="sm" />
                                Nur Hook wiederholen
                              </button>
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="acting()"
                                title="Wiederholt ausschließlich diesen Layer ohne Downstream-Fan-Out"
                                (click)="retryLayerOnly(run.id, l.id)"
                              >
                                <z-icon name="refresh" size="sm" />
                                Nur diesen Layer wiederholen
                              </button>
                            }
                            @if (exec && exec.status === 'FAILED_HOOK') {
                              <button zBtn="ghost" size="sm" type="button" [loading]="acting()" (click)="skipHook(run.id, l.id)">
                                <z-icon name="check" size="sm" />
                                Hook überspringen
                              </button>
                            }
                            @if (exec && (exec.status === 'RUNNING' || exec.status === 'HOOK_RUNNING' || exec.status === 'WAITING_UPSTREAM')) {
                              <button zBtn="danger" size="sm" type="button" [loading]="acting()" (click)="abortRun(run.id)">
                                Abbrechen
                              </button>
                            }
                            @if (exec && (exec.status === 'DONE' || liveLayerChangedCount(l.id, exec) > 0)) {
                              <button zBtn="secondary" size="sm" type="button" (click)="openReviewTab()">
                                <z-icon name="difference" size="sm" />
                                Review &amp; Diff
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
                  <button zBtn="secondary" size="sm" type="button" [loading]="loadingLive()" (click)="refreshLiveNow()">
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                </div>

                <!-- Live KPI Summary Bar -->
                <div class="z-cluster pipe-kpi-bar">
                  <z-badge [status]="runBadgeStatus(run.status)" [dot]="run.status === 'RUNNING'">
                    {{ run.status }}
                  </z-badge>
                  <span class="caption z-mono">Laufzeit: <strong>{{ formatDuration(liveRunDurationSec(run)) }}</strong></span>
                  <span class="caption z-mono">Events: <strong>{{ liveFeedEvents().length }}</strong></span>
                  <span class="caption z-mono">Tools: <strong>{{ totalRunToolCalls(run) }}</strong></span>
                  <span class="caption z-mono">Geänderte Dateien: <strong>{{ totalLiveChangedFiles() }}</strong></span>
                  @if (liveRunTotalTokens(run) > 0) {
                    <span class="caption z-mono">Tokens: <strong>{{ formatTokens(liveRunTotalTokens(run)) }}</strong></span>
                  }
                  <span class="caption z-mono">Kosten: <strong>{{ formatCostUsd(liveRunCost(run)) }}</strong></span>
                  @if (liveSnapshot()?.updatedAt; as upd) {
                    <span class="caption z-muted z-mono">Stand: {{ formatTime(upd) }}</span>
                  }
                </div>

                <!-- 2-Column Live Grid: Stream Left + Worktree Files & Commits Right (collapses < 1024px) -->
                <div class="pipe-live-grid">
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
                        <div class="caption z-muted pipe-stream-empty">
                          Noch keine Stream-Events für diesen Filter eingetroffen. Bei gepufferten CLIs (z. B. <code>agy</code>) erscheinen Worktree-Dateiänderungen und 5s-Heartbeats automatisch hier und rechts.
                        </div>
                      }
                    } @else {
                      <div class="pipe-stream-list">
                        @for (ev of filteredLiveEvents(); track ev.id) {
                          <div class="pipe-stream-item">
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
                        <div class="pipe-worktree-card">
                          <div class="ops-pipe-node__head">
                            <span class="title-sm">{{ ll.layerName }}</span>
                            <div class="z-cluster">
                              @if (ll.currentPhase) {
                                <z-badge [status]="phaseBadgeStatus(ll.currentPhase)">{{ phaseLabel(ll.currentPhase) }}</z-badge>
                              }
                              <z-badge [status]="layerBadgeStatus(ll.status)" [dot]="ll.status === 'RUNNING'">{{ ll.status }}</z-badge>
                            </div>
                          </div>

                          <div class="z-cluster">
                            @if (ll.branch) {
                              <span class="caption z-mono z-muted">{{ ll.branch }}</span>
                            }
                            <span class="caption z-mono z-muted">Laufzeit: {{ formatDuration(ll.elapsedSec) }}</span>
                            @if ((ll.totalTokens ?? 0) > 0) {
                              <span class="caption z-mono z-muted">{{ formatTokens(ll.totalTokens!) }}</span>
                            }
                            @if ((ll.costUsd ?? 0) > 0) {
                              <span class="caption z-mono z-muted">{{ formatCostUsd(ll.costUsd!) }}</span>
                            }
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

              <!-- Pipeline Artifacts (Collapsible Blackboard / Handoff Inspector) -->
              <z-panel title="Pipeline-Artefakte (Blackboard &amp; Handoffs)">
                <div class="z-cluster" zPanelActions>
                  @if (pipelineArtifacts(); as artRes) {
                    <z-badge status="neutral">{{ artRes.artifacts.length }} Datei(en)</z-badge>
                  }
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingArtifacts()"
                    (click)="loadPipelineArtifacts(run.id)"
                  >
                    <z-icon name="refresh" size="sm" />
                    Artefakte laden
                  </button>
                </div>

                <z-disclosure
                  [title]="
                    pipelineArtifacts()
                      ? 'Pipeline-Artefakte anzeigen (' + pipelineArtifacts()!.artifacts.length + ')'
                      : 'Pipeline-Artefakte inspizieren'
                  "
                  [open]="artifactsOpen()"
                  (openChange)="onArtifactsDisclosureChange($event, run.id)"
                >
                  <div class="z-stack" style="padding-top: var(--space-3);">
                    @if (artifactsError()) {
                      <z-alert status="danger" title="Artefakte konnten nicht geladen werden">
                        {{ artifactsError() }}
                      </z-alert>
                    } @else if (loadingArtifacts() && !pipelineArtifacts()) {
                      <p class="body-sm z-muted" style="margin: 0;">Lade Pipeline-Artefakte …</p>
                    } @else if (!pipelineArtifacts() || pipelineArtifacts()!.artifacts.length === 0) {
                      <p class="body-sm z-muted" style="margin: 0;">
                        Keine Blackboard- oder Handoff-Artefakte für diesen Lauf gefunden.
                      </p>
                    } @else {
                      @for (art of pipelineArtifacts()!.artifacts; track art.name + ':' + (art.layerId ?? '') + ':' + $index) {
                        <div class="pipe-worktree-card">
                          <div class="ops-pipe-node__head">
                            <div class="z-cluster">
                              <span class="title-sm z-mono">{{ art.name }}</span>
                              @if (art.layerId) {
                                <z-badge status="info">{{ art.layerId }}</z-badge>
                              }
                              @if (art.kind) {
                                <z-badge status="neutral">{{ art.kind }}</z-badge>
                              }
                              @if (art.sizeBytes !== undefined) {
                                <span class="caption z-mono z-muted">{{ formatBytes(art.sizeBytes) }}</span>
                              }
                            </div>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="toggleArtifactContent(art)"
                            >
                              <z-icon
                                [name]="isArtifactExpanded(art) ? 'expand_less' : 'expand_more'"
                                size="sm"
                              />
                              {{ isArtifactExpanded(art) ? 'Ausblenden' : 'Inhalt anzeigen' }}
                            </button>
                          </div>
                          @if (art.summary) {
                            <p class="caption z-muted" style="margin: 0;">{{ art.summary }}</p>
                          }
                          @if (isArtifactExpanded(art)) {
                            <pre class="ops-pipe-log mono-sm" style="max-height: 260px; overflow: auto;">{{ formatArtifactContent(art.content) }}</pre>
                          }
                        </div>
                      }
                    }
                  </div>
                </z-disclosure>
              </z-panel>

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
                Starte zuerst eine Pipeline im Tab „Live-Pipeline-View“, um hier alle geänderten Repos gemeinsam zu prüfen und verknüpfte PRs / MRs zu erstellen.
              </z-alert>
            } @else {
              @let run = activeRun()!;
              @let revStats = runLayerStats(run);
              @let revWt = runWorktreeChanges(run);
              <z-panel [title]="'Cross-Repo Review-Center — ' + run.id">
                <div class="z-cluster" zPanelActions>
                  <button zBtn="secondary" size="sm" type="button" [loading]="loadingReview()" (click)="loadReview(run.id)">
                    Diffs aktualisieren
                  </button>
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [disabled]="isRunActive(run)"
                    [loading]="mergingWorktrees()"
                    (click)="mergeWorktreesLocally(run.id)"
                  >
                    <z-icon name="merge" size="sm" />
                    Lokal mergen
                  </button>
                  <button zBtn="ghost" size="sm" type="button" [loading]="cleaningWorktrees()" (click)="cleanupWorktrees(run.id)">
                    Worktrees aufräumen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="pipe-run-summary caption" style="margin-bottom: 0;">
                    <div class="z-cluster">
                      <z-badge [status]="runBadgeStatus(run.status)" [dot]="true">{{ run.status }}</z-badge>
                      <z-badge [status]="revStats.done === revStats.total && revStats.total > 0 ? 'success' : revStats.done > 0 ? 'info' : 'neutral'">
                        {{ revStats.done }}/{{ revStats.total }} DONE
                      </z-badge>
                      @if (revStats.failed > 0) {
                        <z-badge status="danger" [dot]="true">
                          {{ revStats.failed }} {{ revStats.failedHook === revStats.failed ? 'FAILED_HOOK' : 'FAILED' }}
                        </z-badge>
                      }
                      @if (revStats.awaitingApproval > 0) {
                        <z-badge status="warning" [dot]="true">{{ revStats.awaitingApproval }} AWAITING_APPROVAL</z-badge>
                      }
                      <span class="z-mono z-muted">Gesamtkosten: <strong>{{ formatCostUsd(liveRunCost(run)) }}</strong></span>
                    </div>
                    <div class="z-cluster">
                      @if (revWt.hasChanges) {
                        <z-badge status="warning" [dot]="true">
                          Worktree-Änderungen: {{ revWt.changedRepos }} Repo(s){{ revWt.changedFiles > 0 ? ' · ' + revWt.changedFiles + ' Datei(en)' : '' }}
                        </z-badge>
                      } @else {
                        <z-badge status="neutral">Keine Worktree-Änderungen</z-badge>
                      }
                    </div>
                  </div>

                  @if (hasPartialSuccess(run)) {
                    <div class="pipe-partial-callout">
                      <div class="z-cluster">
                        <z-badge status="success" [dot]="true">Teil-Übernahme</z-badge>
                        <span class="body-sm">
                          <strong>{{ revStats.done }}/{{ revStats.total }} Layer</strong> sind <code>DONE</code>, während {{ revStats.failed > 0 ? revStats.failed + ' Layer fehlgeschlagen' : 'weitere Layer noch offen' }} sind. Grüne Layer mit Änderungen sind vorausgewählt — du kannst PRs/MRs gezielt ohne fehlgeschlagene Repos erstellen.
                        </span>
                      </div>
                    </div>
                  }

                  @if (reviewData(); as rev) {
                    @if (rev.changedRepos > 0) {
                      <div class="pipe-pr-selection-bar caption">
                        <div class="z-cluster">
                          <span class="z-mono">
                            Auswahl für PRs/MRs: <strong>{{ selectedPRLayerIds().length }} / {{ rev.changedRepos }}</strong> geänderte Repo(s)
                          </span>
                        </div>
                        <div class="z-cluster">
                          @if (doneChangedReviewLayersCount() > 0) {
                            <button zBtn="secondary" size="sm" type="button" (click)="selectDoneChangedLayers()">
                              Nur DONE auswählen ({{ doneChangedReviewLayersCount() }})
                            </button>
                          }
                          <button zBtn="ghost" size="sm" type="button" (click)="selectAllChangedLayers()">
                            Alle geänderten ({{ rev.changedRepos }})
                          </button>
                          <button zBtn="ghost" size="sm" type="button" (click)="clearPRLayerSelection()">
                            Keine
                          </button>
                        </div>
                      </div>
                    }
                  }

                  <div class="ops-form-row">
                    <z-field label="Optionales PR-Titel-Präfix" for="pr-prefix">
                      <input zInput id="pr-prefix" name="prTitlePrefix" [(ngModel)]="prTitlePrefix" placeholder="z. B. feat(app):" />
                    </z-field>
                    <div class="z-cluster" style="align-self: end;">
                      <z-toggle [(checked)]="prDraft" ariaLabel="Als Draft-PR erstellen" />
                      <span class="body-sm">Als Draft-PR</span>
                      <z-toggle [(checked)]="prAutoMergeWhenGreen" ariaLabel="Auto-Merge aktivieren wenn CI grün ist" />
                      <span class="body-sm">Auto-Merge wenn grün</span>
                      <button
                        zBtn="secondary"
                        type="button"
                        [disabled]="!canCreateOrPreviewPRs()"
                        [loading]="previewingPRs()"
                        (click)="previewLinkedPRs(run.id)"
                      >
                        <z-icon name="visibility" size="sm" />
                        PR-Vorschau (Dry-Run)
                      </button>
                      <button
                        zBtn="primary"
                        type="button"
                        [disabled]="!canCreateOrPreviewPRs()"
                        [loading]="creatingPRs()"
                        (click)="createLinkedPRs(run.id)"
                      >
                        <z-icon name="call_merge" size="sm" />
                        Verknüpfte PRs / MRs erstellen ({{ prActionTargetCount() }} Repos)
                      </button>
                      @if (hasConfiguredDeployLayers()) {
                        <button
                          zBtn="ghost"
                          type="button"
                          [disabled]="run.status === 'RUNNING'"
                          [loading]="deployingRun()"
                          (click)="deployPipelineRun(run.id, undefined, true)"
                        >
                          <z-icon name="visibility" size="sm" />
                          Deploy Dry-Run
                        </button>
                        <button
                          zBtn="secondary"
                          type="button"
                          [disabled]="run.status === 'RUNNING'"
                          [loading]="deployingRun()"
                          (click)="deployPipelineRun(run.id)"
                        >
                          <z-icon name="rocket_launch" size="sm" />
                          Alle deployen
                        </button>
                      }
                    </div>
                  </div>

                  @if (configuredDeployLayers().length > 0) {
                    <div class="z-stack" style="gap: var(--space-3);">
                      <div class="pipe-flow-canvas">
                        <div class="pipe-flow-node" [class.pipe-flow-node--done]="run.status === 'DONE'" [class.pipe-flow-node--active]="run.status === 'RUNNING'">
                          <div class="z-cluster" style="justify-content: space-between;">
                            <span class="caption z-muted">1. Pipeline</span>
                            <z-badge [status]="run.status === 'DONE' ? 'success' : run.status === 'FAILED' ? 'danger' : 'info'">{{ run.status }}</z-badge>
                          </div>
                          <strong class="body-sm">Code &amp; Verifier</strong>
                          <span class="caption z-muted">{{ runLayerStats(run).done }}/{{ runLayerStats(run).total }} Ebenen</span>
                        </div>

                        <div class="pipe-flow-arrow" aria-hidden="true">→</div>

                        <div class="pipe-flow-node pipe-flow-node--done">
                          <div class="z-cluster" style="justify-content: space-between;">
                            <span class="caption z-muted">2. Merge</span>
                            <z-badge status="success">Auto-Merge</z-badge>
                          </div>
                          <strong class="body-sm">GitLab MR / PR</strong>
                          <span class="caption z-muted">Merge bei grüner CI</span>
                        </div>

                        <div class="pipe-flow-arrow" aria-hidden="true">→</div>

                        <div class="pipe-flow-node" [class.pipe-flow-node--done]="hasDeployedEnv(run, 'dev')" [class.pipe-flow-node--active]="!hasDeployedEnv(run, 'dev')">
                          <div class="z-cluster" style="justify-content: space-between;">
                            <span class="caption z-muted">3. Dev</span>
                            <z-badge [status]="hasDeployedEnv(run, 'dev') ? 'success' : 'info'">
                              {{ hasDeployedEnv(run, 'dev') ? 'Deployed' : 'Auto' }}
                            </z-badge>
                          </div>
                          <strong class="body-sm">Dev-Release</strong>
                          <div class="z-cluster">
                            <button zBtn="ghost" size="sm" type="button" [disabled]="run.status === 'RUNNING'" [loading]="deployingRun()" (click)="deployPipelineRun(run.id, undefined, true, false, false, 'dev')">
                              Dry-Run
                            </button>
                            <button zBtn="secondary" size="sm" type="button" [disabled]="run.status === 'RUNNING'" [loading]="deployingRun()" (click)="deployPipelineRun(run.id, undefined, false, true, false, 'dev')">
                              Dev Deploy
                            </button>
                          </div>
                        </div>

                        <div class="pipe-flow-arrow" aria-hidden="true">→</div>

                        <div class="pipe-flow-node pipe-flow-node--prod">
                          <div class="z-cluster" style="justify-content: space-between;">
                            <span class="caption z-muted">4. Prod</span>
                            <z-badge [status]="hasDeployedEnv(run, 'prod') ? 'success' : 'warning'">
                              {{ hasDeployedEnv(run, 'prod') ? 'Released' : '1-Klick' }}
                            </z-badge>
                          </div>
                          <strong class="body-sm">Prod-Release</strong>
                          <input
                            zInput
                            name="prodReleaseTag"
                            [mono]="true"
                            [(ngModel)]="prodReleaseTag"
                            placeholder="Tag z. B. v1.0.0-rc.4"
                          />
                          <div class="z-cluster">
                            <button zBtn="ghost" size="sm" type="button" [disabled]="run.status === 'RUNNING'" [loading]="deployingRun()" (click)="triggerProdRelease(run.id, true)">
                              Dry-Run
                            </button>
                            <button zBtn="primary" size="sm" type="button" [disabled]="run.status === 'RUNNING'" [loading]="deployingRun()" (click)="triggerProdRelease(run.id, false)">
                              <z-icon name="rocket_launch" size="sm" />
                              Prod-Release
                            </button>
                            <a
                              zBtn="ghost"
                              size="sm"
                              [routerLink]="['/releases']"
                              [queryParams]="{ layerId: primaryProdLayerId() || undefined, tag: prodReleaseTag.trim() || undefined }"
                            >
                              <z-icon name="new_releases" size="sm" />
                              Release-Studio
                            </a>
                          </div>
                        </div>
                      </div>

                      @if (eventAutomations().length > 0) {
                        <div class="pipe-auto-strip" aria-label="Verknüpfte Event-Automationen">
                          <div class="z-cluster">
                            <z-icon name="bolt" size="sm" />
                            <span class="caption z-muted">Event-Automationen (n8n):</span>
                            @for (evAuto of eventAutomations(); track evAuto.id) {
                              <z-badge [status]="evAuto.lastStatus === 'error' ? 'danger' : evAuto.lastStatus === 'ok' ? 'success' : 'info'">
                                {{ evAuto.triggerEvent }} → {{ evAuto.name }}{{ evAuto.lastStatus === 'ok' ? ' · OK' : evAuto.lastStatus === 'error' ? ' · Fehler' : '' }}
                              </z-badge>
                            }
                          </div>
                          <a zBtn="ghost" size="sm" routerLink="/automations">
                            <z-icon name="hub" size="sm" />
                            Automationen
                          </a>
                        </div>
                      }

                      <div class="z-cluster" style="justify-content: space-between;">
                        <span class="title-sm">Release &amp; Deployment-Strategien ({{ configuredDeployLayers().length }} Ebenen)</span>
                        <div class="z-cluster">
                          <span class="caption z-muted">Ansicht:</span>
                          @for (envOpt of ['dev', 'staging', 'prod']; track envOpt) {
                            <button
                              [zBtn]="selectedDeployEnv() === envOpt ? 'secondary' : 'ghost'"
                              size="sm"
                              type="button"
                              (click)="selectedDeployEnv.set(envOpt)"
                            >
                              {{ envOpt }}
                            </button>
                          }
                        </div>
                      </div>
                      <div class="pipe-deploy-grid">
                        @for (dl of configuredDeployLayers(); track dl.id) {
                          @let dRes = deployResultForLayer(run, dl.id, selectedDeployEnv());
                          <div
                            class="pipe-deploy-card"
                            [class.pipe-deploy-card--ssh]="!dRes && dl.deployMode === 'ssh'"
                            [class.pipe-deploy-card--ci]="!dRes && dl.deployMode === 'gitlab-ci'"
                            [class.pipe-deploy-card--ok]="dRes && (dRes.status === 'deployed' || dRes.status === 'ci_triggered' || dRes.status === 'dry_run')"
                            [class.pipe-deploy-card--fail]="dRes && dRes.status === 'failed'"
                          >
                            <div class="pipe-deploy-card__head">
                              <div class="z-cluster">
                                <strong>{{ dl.name || dl.id }}</strong>
                                <z-badge status="neutral">{{ selectedDeployEnv() }}</z-badge>
                              </div>
                              <div class="z-cluster">
                                @if (dl.autoMergeWhenGreen) {
                                  <z-badge status="success">Auto-Merge</z-badge>
                                }
                                @if (dRes) {
                                  <z-badge
                                    [status]="
                                      dRes.status === 'failed'
                                        ? 'danger'
                                        : dRes.status === 'rolled_back'
                                          ? 'warning'
                                          : dRes.status === 'dry_run' || dRes.status === 'running'
                                            ? 'info'
                                            : 'success'
                                    "
                                  >
                                    {{ deployStatusLabel(dRes) }}
                                  </z-badge>
                                  @if (dRes.cleanupDone) {
                                    <z-badge status="neutral">Cleanup OK</z-badge>
                                  }
                                } @else {
                                  <z-badge [status]="dl.deployMode === 'ssh' ? 'warning' : 'info'">
                                    {{ dl.deployMode === 'ssh' ? 'SSH' : 'GitLab CI' }}
                                  </z-badge>
                                }
                              </div>
                            </div>

                            <div class="pipe-deploy-card__meta caption z-mono">
                              <div>
                                Ziel-Branch: <strong>{{ dl.targetBranch || 'Repo-Default' }}</strong>
                                @if (dl.deployMode === 'ssh') {
                                  · Server: <strong>{{ dl.deployTarget || 'nicht gesetzt' }}</strong>
                                } @else {
                                  · Merge &amp; Deploy über CI
                                }
                              </div>
                              @if (dl.deployMode === 'ssh' && dl.deployCommand) {
                                <div class="pipe-cmd-clamp" [title]="dl.deployCommand">Cmd: {{ dl.deployCommand }}</div>
                              }
                              @if (dl.deployHealthCheckUrl) {
                                <div>
                                  Health: {{ dl.deployHealthCheckUrl }}
                                  @if (dl.deployRollbackCommand) {
                                    · Auto-Rollback
                                  }
                                </div>
                              }
                              @if (dRes) {
                                <div>
                                  @if (dRes.error) {
                                    Fehler: {{ dRes.error }}
                                  } @else if (dRes.message) {
                                    {{ dRes.message }}
                                  }
                                  @if (deployDurationLabel(dRes); as dur) {
                                    <span class="z-muted"> · {{ dur }}</span>
                                  }
                                </div>
                              }
                            </div>

                            @if (dRes && (dRes.stdout || dRes.preCommandOutput || dRes.healthCheckOutput || dRes.rollbackOutput || dRes.command)) {
                              <z-disclosure
                                title="Deploy-Log &amp; Health-Check"
                                [summary]="dRes.healthCheckStatus === 'passed' ? 'Health OK' : dRes.healthCheckStatus === 'failed' ? 'Health FAIL' : ''"
                              >
                                <div class="z-stack caption z-mono" style="gap: var(--space-1);">
                                  @if (dRes.command) {
                                    <pre class="pipe-diff-pre">$ {{ dRes.command }}</pre>
                                  }
                                  @if (dRes.preCommandOutput) {
                                    <pre class="pipe-diff-pre">{{ dRes.preCommandOutput }}</pre>
                                  }
                                  @if (dRes.stdout) {
                                    <pre class="pipe-diff-pre">{{ dRes.stdout }}</pre>
                                  }
                                  @if (dRes.healthCheckOutput) {
                                    <div>Health-Check ({{ dRes.healthCheckStatus }}): {{ dRes.healthCheckOutput }}</div>
                                  }
                                  @if (dRes.rollbackOutput) {
                                    <div>Rollback ({{ dRes.rollbackStatus }}): {{ dRes.rollbackOutput }}</div>
                                  }
                                </div>
                              </z-disclosure>
                            }

                            <div class="pipe-deploy-card__actions">
                              @let layerPrUrl = dRes?.prUrl || run.layers[dl.id]?.prUrl;
                              @if (layerPrUrl) {
                                <a zBtn="ghost" size="sm" [href]="layerPrUrl" target="_blank" rel="noopener">
                                  {{ prLinkLabel(layerPrUrl) }}
                                </a>
                              }
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                [disabled]="run.status === 'RUNNING'"
                                [loading]="deployingRun()"
                                (click)="deployPipelineRun(run.id, [dl.id], true)"
                              >
                                Dry-Run
                              </button>
                              @if (dl.deployMode === 'ssh' && dl.deployAfterMerge) {
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  title="Deployed sofort den aktuellen Stand von {{ dl.targetBranch || 'main' }} ohne auf MR-Merge zu warten"
                                  [disabled]="run.status === 'RUNNING'"
                                  [loading]="deployingRun()"
                                  (click)="deployPipelineRun(run.id, [dl.id], false, true, false)"
                                >
                                  Sofort deployen
                                </button>
                              }
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [disabled]="run.status === 'RUNNING'"
                                [loading]="deployingRun()"
                                (click)="deployPipelineRun(run.id, [dl.id], false, false, !!dl.deployAfterMerge)"
                              >
                                <z-icon name="rocket_launch" size="sm" />
                                Deploy
                              </button>
                            </div>
                          </div>
                        }
                      </div>
                    </div>
                  }

                  @if (lastMergeResult(); as mergeRes) {
                    <z-alert
                      [status]="hasMergeErrors(mergeRes) ? 'warning' : 'success'"
                      title="Lokales Merge-Ergebnis (--no-ff)"
                    >
                      <div class="z-stack" style="gap: var(--space-1);">
                        @for (m of mergeRes.results; track m.layerId) {
                          <div class="z-cluster caption z-mono">
                            <z-badge [status]="m.error ? 'danger' : m.merged ? 'success' : 'neutral'">
                              {{ m.layerName || m.layerId }}
                            </z-badge>
                            <span>{{ m.sourceBranch }} → {{ m.targetBranch || 'main' }}</span>
                            @if (m.commitSha) {
                              <span class="z-subtle">{{ m.commitSha.slice(0, 8) }}</span>
                            }
                            @if (m.error) {
                              <span>{{ m.error }}</span>
                            } @else if (m.message) {
                              <span class="z-muted">{{ m.message }}</span>
                            }
                          </div>
                        }
                      </div>
                    </z-alert>
                  }

                  @if (lastPRResults(); as prRes) {
                    @if (prRes.dryRun) {
                      <z-alert status="info" title="PR-Vorschau (Dry-Run — noch nichts gepusht oder erstellt)">
                        <div class="z-stack" style="gap: var(--space-2);">
                          @if (prRes.preview && prRes.preview.length > 0) {
                            @for (item of prRes.preview; track item.layerId) {
                              <div class="pipe-pr-preview-card">
                                <div class="ops-pipe-node__head">
                                  <div class="z-cluster">
                                    <z-badge status="info">{{ item.layerName || item.layerId }}</z-badge>
                                    @if (item.role) {
                                      <z-badge status="neutral">{{ item.role }}</z-badge>
                                    }
                                    @if (item.draft) {
                                      <z-badge status="warning">Draft</z-badge>
                                    }
                                    <span class="caption z-mono">{{ item.branch }} → {{ item.baseBranch || 'main' }}</span>
                                  </div>
                                  <span class="caption z-mono z-muted">
                                    {{ item.changedFiles?.length ?? 0 }} Dateien · {{ item.commitCount ?? 0 }} Commits
                                  </span>
                                </div>
                                <div class="body-sm"><strong>{{ item.title }}</strong></div>
                                <div class="caption z-mono z-subtle">Repo: {{ item.repoPath }}</div>
                                @if (item.diffStat || item.body) {
                                  <z-disclosure title="PR-Body &amp; Diff-Stat anzeigen" [summary]="item.commitMsg || ''">
                                    <div class="z-stack" style="gap: var(--space-2);">
                                      @if (item.diffStat) {
                                        <pre class="ops-pipe-log mono-sm">{{ item.diffStat }}</pre>
                                      }
                                      @if (item.body) {
                                        <pre class="ops-pipe-log mono-sm">{{ item.body }}</pre>
                                      }
                                    </div>
                                  </z-disclosure>
                                }
                              </div>
                            }
                          }
                          @if (prRes.results && prRes.results.length > 0) {
                            @for (item of prRes.results; track item.layerId) {
                              @if (item.error || item.skipped) {
                                <div class="z-cluster caption z-mono">
                                  <z-badge [status]="item.error ? 'danger' : 'neutral'">{{ item.layerId }}</z-badge>
                                  <span>{{ item.error || item.message }}</span>
                                </div>
                              }
                            }
                          }
                          @if ((!prRes.preview || prRes.preview.length === 0) && (!prRes.results || prRes.results.length === 0)) {
                            <span class="caption z-muted">Keine geänderten Repositories für Pull Requests gefunden.</span>
                          }
                        </div>
                      </z-alert>
                    } @else {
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
                  }
                </div>
              </z-panel>

              @if (reviewData(); as rev) {
                @for (lr of rev.layers; track lr.layerId) {
                  @let revExec = run.layers?.[lr.layerId];
                  @let revLayerCost = liveLayerCost(lr.layerId, revExec);
                  <z-panel [title]="lr.layerName + ' (' + (lr.role || lr.layerId) + ')'">
                    <div class="z-cluster" zPanelActions>
                      @if (revExec) {
                        <z-badge [status]="layerBadgeStatus(revExec.status)" [dot]="true">{{ revExec.status }}</z-badge>
                      }
                      @if (revLayerCost > 0) {
                        <z-badge status="neutral">{{ formatCostUsd(revLayerCost) }}</z-badge>
                      }
                      @if (lr.branch) {
                        <z-badge status="info">{{ lr.branch }}</z-badge>
                      }
                      @if (lr.usingWorktree) {
                        <z-badge status="success">Worktree</z-badge>
                      }
                      @if (lr.hasChanges) {
                        <z-badge status="warning">{{ lr.changedFiles.length }} Dateien · {{ lr.commitCount }} Commits</z-badge>
                        <z-checkbox
                          [checked]="isPRLayerSelected(lr.layerId)"
                          (checkedChange)="togglePRLayerSelection(lr.layerId, $event)"
                          [ariaLabel]="'Layer ' + lr.layerName + ' für PR/MR auswählen'"
                        >
                          Für PR/MR
                        </z-checkbox>
                      } @else {
                        <z-badge status="neutral">Keine Änderungen</z-badge>
                      }
                      @if (lr.prUrl) {
                        <a zBtn="secondary" size="sm" [href]="lr.prUrl" target="_blank" rel="noopener noreferrer">
                          {{ prLinkLabel(lr.prUrl) }}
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

                      @if (revExec && (revExec.status === 'FAILED' || revExec.status === 'FAILED_HOOK') && lr.hasChanges && !isPRLayerSelected(lr.layerId)) {
                        <p class="caption z-muted" style="margin: 0;">
                          Status <strong>{{ revExec.status }}</strong> — standardmäßig für Teil-Übernahme abgewählt. Aktiviere „Für PR/MR“, um diesen Branch dennoch einzuschließen.
                        </p>
                      }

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

        <!-- TAB 3: MR / PR Review Workflow (GitLab MRs & GitHub PRs — Team & Pipeline) -->
        <z-tab-panel value="pr-review" label="MR / PR Review">
          <app-pipeline-pr-review-tab [workspaceId]="ws.id" />
        </z-tab-panel>

        <!-- TAB 4: No-Code Layer Configurator -->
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
                  Worker
                </button>
                <button zBtn="primary" size="sm" [loading]="savingLayers()" (click)="saveLayers()">
                  Änderungen speichern
                </button>
              </div>

              <z-table-container ariaLabel="Konfigurierte Ebenen">
                <table zTable class="pipe-layer-table">
                  <thead>
                    <tr>
                      <th>Ebene &amp; Pfad</th>
                      <th>Agent &amp; Hook</th>
                      <th>Routing</th>
                      <th>Schutz &amp; Deploy</th>
                      <th>Aktion</th>
                    </tr>
                  </thead>
                  <tbody>
                    @if (layers().length === 0) {
                      <tr>
                        <td colspan="5" class="z-muted">Noch keine Ebenen angelegt.</td>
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
                            <div class="caption z-mono z-subtle pipe-path-cell">{{ l.id }} · {{ l.path || '.' }}</div>
                          </td>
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
                            @if (l.postHook) {
                              <div class="caption z-mono z-muted pipe-hook-cell pipe-cmd-clamp" [title]="l.postHook">
                                Hook: {{ l.postHook }}
                              </div>
                            }
                          </td>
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
                              @if (l.autoMergeWhenGreen) {
                                <z-badge status="success">Auto-Merge (CI)</z-badge>
                              }
                              @if (l.deployMode === 'gitlab-ci') {
                                <z-badge status="info">Deploy: GitLab CI{{ l.autoDeploy ? ' (Auto)' : '' }}</z-badge>
                              } @else if (l.deployMode === 'ssh') {
                                <z-badge status="warning">Deploy: SSH{{ l.deployTarget ? ' → ' + l.deployTarget : '' }}{{ l.autoDeploy ? ' (Auto)' : '' }}</z-badge>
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
                    <input zInput id="lc-id" name="id" [mono]="true" [(ngModel)]="formId" placeholder="z. B. steuerer, backend, frontend, daemon, ui-lib" />
                  </z-field>
                  <z-field label="Anzeigename" for="lc-name">
                    <input zInput id="lc-name" name="name" [(ngModel)]="formName" placeholder="z. B. Hub Orchestrator" />
                  </z-field>
                  <z-field label="Rolle im Projekt" for="lc-role">
                    <z-select>
                      <select id="lc-role" name="role" [(ngModel)]="formRole">
                        <option value="">Keine spezifische Rolle</option>
                        <option value="orchestrator">Hub-Orchestrator / Steuerer (Read-Only)</option>
                        <option value="backend">Backend / API</option>
                        <option value="frontend">Frontend / Web-App</option>
                        <option value="daemon">Service / Daemon</option>
                        <option value="worker">Worker / Background-Service</option>
                        <option value="ui-lib">UI Library (z. B. ui-lib)</option>
                        <option value="qa-browser">Browser QA-Test-Agent (E2E / CDP)</option>
                        <option value="service">Microservice / Sonstiges</option>
                        <option value="infra">Infrastruktur / DevOps</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Lokaler Pfad (relativ oder absolut)" for="lc-path">
                    <input zInput id="lc-path" name="path" [mono]="true" [(ngModel)]="formPath" placeholder="z. B. /path/to/workspace oder ../backend" />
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
                  <z-field label="canRequest (kommagetrennte Upstream-IDs)" for="lc-req" hint="Upstream-Ebenen, die diese Ebene anfordern darf (z. B. Frontend → ui-lib, aber Backend/Daemon nicht).">
                    <input zInput id="lc-req" name="canRequest" [mono]="true" [(ngModel)]="formCanRequest" placeholder="ui-lib, backend" />
                  </z-field>
                  <z-field label="watchPatterns (API-/Contract-Pfade)" for="lc-watch" hint="Kommagetrennte Pfade/Muster für automatische API-Diff-Erkennung.">
                    <input zInput id="lc-watch" name="watchPatterns" [mono]="true" [(ngModel)]="formWatchPatterns" placeholder="api/, routes/, openapi, proto/, CONTRACTS.md" />
                  </z-field>
                </div>

                @if (availableDependsOnLayers().length > 0) {
                  <div class="z-stack" style="gap: var(--space-1);">
                    <span class="title-sm">Abhängigkeiten (<code>dependsOn</code> — wartet auf Abschluss dieser Ebenen)</span>
                    <div class="z-cluster">
                      @for (dep of availableDependsOnLayers(); track dep.id) {
                        <label class="z-cluster body-sm">
                          <z-checkbox
                            [checked]="formDependsOn.includes(dep.id)"
                            (checkedChange)="toggleFormDependsOn(dep.id, $event)"
                            [ariaLabel]="'Abhängigkeit ' + dep.id"
                          />
                          <span>{{ dep.name || dep.id }}</span>
                          <code class="caption z-muted">{{ dep.id }}</code>
                        </label>
                      }
                    </div>
                  </div>
                }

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

                <div class="pipe-form-section">
                  <div class="pipe-form-section__head">
                    <div class="z-cluster">
                      <z-icon name="rocket_launch" size="sm" />
                      <span class="title-sm">Merge &amp; Deployment-Strategie</span>
                    </div>
                    <div class="z-cluster">
                      <span class="caption z-muted">Schnellvorlage:</span>
                      <button zBtn="ghost" size="sm" type="button" (click)="applyDeployPreset('gitlab-ci')">
                        GitLab CI (Auto-Merge → develop)
                      </button>
                      <button zBtn="ghost" size="sm" type="button" (click)="applyDeployPreset('ssh-dev')">
                        SSH Dev-Server (zenitd)
                      </button>
                      <button zBtn="ghost" size="sm" type="button" (click)="applyDeployPreset('manual')">
                        Nur PR / Manuell
                      </button>
                    </div>
                  </div>
                  <div class="ops-form-row">
                    <z-field label="Ziel-Branch (PR/MR)" for="lc-target-branch" hint="z. B. main für zenitd, develop für backend/frontend (leer = Repo-Default).">
                      <input zInput id="lc-target-branch" name="targetBranch" [mono]="true" [(ngModel)]="formTargetBranch" placeholder="main oder develop" />
                    </z-field>
                    <z-field label="Deploy-Modus" for="lc-deploy-mode" hint="Wie diese Ebene nach grünem Abschluss deployed wird.">
                      <z-select>
                        <select id="lc-deploy-mode" name="deployMode" [(ngModel)]="formDeployMode">
                          <option value="">Kein automatisches Deploy</option>
                          <option value="gitlab-ci">GitLab CI / GitHub Actions (Auto-Merge &amp; CI-Deploy)</option>
                          <option value="ssh">SSH-Server Deploy (selbstständig auf Ziel-Server)</option>
                          <option value="release-tag">Git Release-Tag (triggert CI-Release &amp; zenitd update)</option>
                          <option value="webhook">Webhook POST (n8n / Slack / ArgoCD / Coolify)</option>
                        </select>
                      </z-select>
                    </z-field>
                    @if (formDeployMode === 'ssh' || formDeployMode === 'gitlab-ci') {
                      <z-field label="Umgebung (Environment)" for="lc-deploy-env" hint="z. B. dev, staging oder prod.">
                        <input zInput id="lc-deploy-env" name="deployEnvironment" [mono]="true" [(ngModel)]="formDeployEnvironment" placeholder="dev" />
                      </z-field>
                    }
                  </div>
                  @if (formDeployMode === 'ssh') {
                    <div class="ops-form-row">
                      <z-field label="Deploy-Server / SSH-Ziel" for="lc-deploy-target" hint="SSH-Host oder SSH-Gruppe aus /ssh (z. B. dev oder zenitd-dev).">
                        <input
                          zInput
                          id="lc-deploy-target"
                          name="deployTarget"
                          list="lc-ssh-targets"
                          [mono]="true"
                          [(ngModel)]="formDeployTarget"
                          placeholder="z. B. dev oder zenitd-dev"
                        />
                        <datalist id="lc-ssh-targets">
                          @for (h of sshHosts(); track h.id) {
                            <option [value]="h.name">{{ h.name }} ({{ h.host }})</option>
                          }
                          @for (g of sshGroups(); track g.id) {
                            <option [value]="g.name">Gruppe: {{ g.name }}</option>
                          }
                        </datalist>
                      </z-field>
                      <z-field label="Health-Check nach Deploy (optional)" for="lc-deploy-hc" hint="HTTP(S)-URL oder ssh:<befehl> (z. B. ssh:systemctl is-active zenitd).">
                        <input
                          zInput
                          id="lc-deploy-hc"
                          name="deployHealthCheckUrl"
                          [mono]="true"
                          [(ngModel)]="formDeployHealthCheckUrl"
                          placeholder="ssh:systemctl is-active zenitd"
                        />
                      </z-field>
                    </div>
                    <z-field
                      label="Lokaler Pre-Deploy-Befehl (optional)"
                      for="lc-deploy-pre"
                      hint="Wird lokal im Repo/Worktree vor dem SSH-Deploy ausgeführt (z. B. Cross-Build oder Upload)."
                    >
                      <input
                        zInput
                        id="lc-deploy-pre"
                        name="deployPreCommand"
                        [mono]="true"
                        [(ngModel)]="formDeployPreCommand"
                        placeholder="z. B. CGO_ENABLED=0 go build -o dist/zenitd ./cmd/zenitd"
                      />
                    </z-field>
                    <z-field
                      label="SSH Deploy-Befehl"
                      for="lc-deploy-cmd"
                      hint="Wird per SSH auf dem gewählten Deploy-Server ausgeführt. Platzhalter anklicken zum Einfügen:"
                    >
                      <input
                        zInput
                        id="lc-deploy-cmd"
                        name="deployCommand"
                        [mono]="true"
                        [(ngModel)]="formDeployCommand"
                        placeholder="z. B. cd /opt/zenitd &amp;&amp; git fetch &amp;&amp; git checkout {{ '{{targetBranch}}' }} &amp;&amp; git pull &amp;&amp; systemctl restart zenitd"
                      />
                    </z-field>
                    <z-field
                      label="Auto-Rollback-Befehl bei fehlgeschlagenem Health-Check (optional)"
                      for="lc-deploy-rollback"
                      hint="Wird automatisch per SSH ausgeführt, falls der Health-Check nach dem Deploy fehlschlägt."
                    >
                      <input
                        zInput
                        id="lc-deploy-rollback"
                        name="deployRollbackCommand"
                        [mono]="true"
                        [(ngModel)]="formDeployRollbackCommand"
                        placeholder="z. B. mv -f /usr/local/bin/zenitd.prev /usr/local/bin/zenitd &amp;&amp; systemctl restart zenitd"
                      />
                    </z-field>
                    <div class="pipe-var-chips caption">
                      <span class="z-muted">Variablen:</span>
                      <button zBtn="ghost" size="sm" type="button" (click)="appendDeployVar('branch')"><code>{{ '{{branch}}' }}</code></button>
                      <button zBtn="ghost" size="sm" type="button" (click)="appendDeployVar('targetBranch')"><code>{{ '{{targetBranch}}' }}</code></button>
                      <button zBtn="ghost" size="sm" type="button" (click)="appendDeployVar('commit')"><code>{{ '{{commit}}' }}</code></button>
                      <button zBtn="ghost" size="sm" type="button" (click)="appendDeployVar('env')"><code>{{ '{{env}}' }}</code></button>
                      <a zBtn="ghost" size="sm" routerLink="/ssh">SSH-Server verwalten</a>
                    </div>
                  }
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="z-cluster">
                      <z-toggle [(checked)]="formAutoMergeWhenGreen" ariaLabel="Auto-Merge bei grüner CI aktivieren" />
                      <span class="body-sm">MR/PR immer auf <strong>Auto-Merge</strong> setzen, sobald CI grün ist (<code>merge_when_pipeline_succeeds</code>)</span>
                    </div>
                    @if (formDeployMode === 'webhook') {
                      <z-field label="Webhook-URL (HTTP POST JSON)" for="lc-deploy-webhook" hint="Empfängt JSON-Payload (runId, layerId, environment, branch, commit, tag, prUrl).">
                        <input
                          zInput
                          id="lc-deploy-webhook"
                          name="deployTarget"
                          [mono]="true"
                          [(ngModel)]="formDeployTarget"
                          placeholder="https://n8n.example.com/webhook/zenit-deploy"
                        />
                      </z-field>
                    }
                    @if (formDeployMode === 'ssh') {
                      <div class="z-cluster">
                        <z-toggle [(checked)]="formDeployAfterMerge" ariaLabel="Vor SSH-Deploy auf MR-Merge warten" />
                        <span class="body-sm">Vor SSH-Deploy warten, bis der MR/PR auf GitLab/GitHub <strong>gemerged</strong> wurde (<code>deployAfterMerge</code>)</span>
                      </div>
                    }
                    @if (formDeployMode === 'ssh' || formDeployMode === 'gitlab-ci') {
                      <div class="z-cluster">
                        <z-toggle [(checked)]="formAutoDeploy" ariaLabel="Nach grünem Pipeline-Abschluss automatisch deployen" />
                        <span class="body-sm">Nach grünem Pipeline-Abschluss <strong>selbstständig deployen</strong> (<code>autoDeploy</code>)</span>
                      </div>
                      <div class="z-cluster">
                        <z-toggle [(checked)]="formAutoCleanupAfterDeploy" ariaLabel="Worktree nach erfolgreichem Deploy automatisch aufräumen" />
                        <span class="body-sm">Worktrees nach erfolgreichem Deploy <strong>automatisch aufräumen</strong> (<code>autoCleanupAfterDeploy</code>)</span>
                      </div>
                    }
                  </div>

                  <div class="z-stack" style="gap: var(--space-2); padding-top: var(--space-2); border-top: 1px solid var(--border);">
                    <div class="z-cluster" style="justify-content: space-between;">
                      <span class="title-sm">Zusätzliche Umgebungs-Profile (<code>staging</code> / <code>prod</code> / Webhooks)</span>
                      <div class="z-cluster">
                        <button zBtn="ghost" size="sm" type="button" (click)="addDeployProfilePreset('prod-ci')">+ Prod: GitLab CI</button>
                        <button zBtn="ghost" size="sm" type="button" (click)="addDeployProfilePreset('prod-tag')">+ Prod: Release-Tag</button>
                        <button zBtn="ghost" size="sm" type="button" (click)="addDeployProfilePreset('webhook')">+ Webhook (n8n)</button>
                      </div>
                    </div>
                    @if (formDeployProfiles().length === 0) {
                      <span class="caption z-muted">
                        Standard: Prod nutzt automatisch <code>develop → main</code> (GitLab CI) bzw. <code>release-tag</code> (Daemon). Hier kannst du eigene <code>staging</code>-/<code>prod</code>- oder Webhook-Profile hinterlegen.
                      </span>
                    } @else {
                      @for (prof of formDeployProfiles(); track $index; let pIdx = $index) {
                        <div class="pipe-deploy-card">
                          <div class="pipe-deploy-card__head">
                            <div class="z-cluster">
                              <z-badge status="info">{{ prof.environment || 'prod' }}</z-badge>
                              <z-badge status="neutral">{{ prof.mode }}</z-badge>
                            </div>
                            <button zBtn="danger" size="sm" type="button" (click)="removeDeployProfile(pIdx)">Entfernen</button>
                          </div>
                          <div class="ops-form-row">
                            <z-field label="Umgebung" [for]="'dp-env-' + pIdx">
                              <input zInput [id]="'dp-env-' + pIdx" [name]="'dpEnv' + pIdx" [mono]="true" [ngModel]="prof.environment" (ngModelChange)="updateDeployProfile(pIdx, { environment: $event })" placeholder="prod oder staging" />
                            </z-field>
                            <z-field label="Modus" [for]="'dp-mode-' + pIdx">
                              <z-select>
                                <select [id]="'dp-mode-' + pIdx" [name]="'dpMode' + pIdx" [ngModel]="prof.mode" (ngModelChange)="updateDeployProfile(pIdx, { mode: $event })">
                                  <option value="gitlab-ci">GitLab CI</option>
                                  <option value="ssh">SSH-Server</option>
                                  <option value="release-tag">Git Release-Tag</option>
                                  <option value="webhook">Webhook POST</option>
                                </select>
                              </z-select>
                            </z-field>
                            <z-field label="Ziel-Branch" [for]="'dp-branch-' + pIdx">
                              <input zInput [id]="'dp-branch-' + pIdx" [name]="'dpBranch' + pIdx" [mono]="true" [ngModel]="prof.targetBranch || ''" (ngModelChange)="updateDeployProfile(pIdx, { targetBranch: $event })" placeholder="main" />
                            </z-field>
                          </div>
                          @if (prof.mode === 'ssh' || prof.mode === 'webhook') {
                            <div class="ops-form-row">
                              <z-field [label]="prof.mode === 'webhook' ? 'Webhook-URL' : 'SSH-Ziel'" [for]="'dp-target-' + pIdx">
                                <input zInput [id]="'dp-target-' + pIdx" [name]="'dpTarget' + pIdx" [mono]="true" [ngModel]="prof.target || ''" (ngModelChange)="updateDeployProfile(pIdx, { target: $event })" [placeholder]="prof.mode === 'webhook' ? 'https://n8n.example.com/webhook/...' : 'zenitd-prod'" />
                              </z-field>
                              @if (prof.mode === 'ssh') {
                                <z-field label="SSH-Befehl" [for]="'dp-cmd-' + pIdx">
                                  <input zInput [id]="'dp-cmd-' + pIdx" [name]="'dpCmd' + pIdx" [mono]="true" [ngModel]="prof.command || ''" (ngModelChange)="updateDeployProfile(pIdx, { command: $event })" placeholder="zenitd update --ref {{ '{{tag}}' }}" />
                                </z-field>
                              }
                            </div>
                          }
                        </div>
                      }
                    }
                  </div>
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
                    <span class="body-sm">Freigabe vor Start erforderlich (<code>requireApproval</code> — empfohlen für Shared Libraries wie ui-lib)</span>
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
  private readonly dialog = inject(ZDialog);

  activeTab = 'live';
  readonly layers = signal<LayerConfig[]>([]);
  readonly providers = signal<ProviderStatus[]>([]);
  readonly sshGroups = signal<SSHGroup[]>([]);
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly formSSHGroups = signal<string[]>([]);
  readonly selectedRunId = signal<string>('');
  readonly showStartForm = signal<boolean>(false);
  readonly showResumeForm = signal<boolean>(false);
  readonly expandedSubtaskLayers = signal<Record<string, boolean>>({});
  readonly starting = signal<boolean>(false);
  readonly acting = signal<boolean>(false);
  readonly savingLayers = signal<boolean>(false);
  readonly layersLoadError = signal<string | null>(null);
  private layersLoadedFor: string | null = null;
  private layersLoadSeq = 0;
  readonly editingExisting = signal<boolean>(false);
  readonly loadingReview = signal<boolean>(false);
  readonly previewingPRs = signal<boolean>(false);
  readonly creatingPRs = signal<boolean>(false);
  readonly mergingWorktrees = signal<boolean>(false);
  readonly deployingRun = signal<boolean>(false);
  readonly cleaningWorktrees = signal<boolean>(false);
  readonly reviewData = signal<PipelineReview | null>(null);
  readonly selectedPRLayerIds = signal<string[]>([]);
  readonly prSelectionCustomized = signal<boolean>(false);
  readonly lastPRResults = signal<LinkedPRsResult | null>(null);
  readonly lastMergeResult = signal<PipelineMergeResponse | null>(null);
  readonly lastDeployResult = signal<PipelineDeployResponse | null>(null);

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
  autoRetry = true;
  useWorktrees = true;
  autoPlan = true;
  enableVerifier = true;
  strictOutcome = false;
  autoCreatePRs = true;
  autoPRDraft = false;
  autoMergeToDevelop = false;
  autoMergeTargetBranch = 'develop';
  protectedBranchesText = 'main, master, prod, production, release/*, hotfix/*';
  maxVerifierFixLoops = 1;

  runAutoMergeTarget(run: PipelineRun): string {
    return (run as PipelineRun & { autoMergeTargetBranch?: string }).autoMergeTargetBranch || 'develop';
  }

  // Pipeline Artifacts inspector state
  readonly artifactsOpen = signal<boolean>(false);
  readonly loadingArtifacts = signal<boolean>(false);
  readonly artifactsError = signal<string>('');
  readonly pipelineArtifacts = signal<PipelineArtifactsResponse | null>(null);
  readonly expandedArtifactKeys = signal<Record<string, boolean>>({});
  private artifactsRunId = '';
  readonly prePlanning = signal(false);
  readonly prePlanPreview = signal<OrchestratorPlan | null>(null);
  humanAnswer = '';
  continuationNote = '';
  retryMaxCostUsd: number | null = null;
  prTitlePrefix = '';
  prDraft = false;
  prAutoMergeWhenGreen = true;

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
  formTargetBranch = '';
  formAutoMergeWhenGreen = true;
  readonly selectedDeployEnv = signal<string>('dev');
  readonly eventAutomations = signal<ScheduledTask[]>([]);
  readonly formDeployProfiles = signal<DeployProfile[]>([]);
  formDeployMode: '' | 'none' | 'gitlab-ci' | 'ssh' | 'release-tag' | 'webhook' = '';
  prodReleaseTag = '';
  formDeployEnvironment = 'dev';
  formDeployTarget = '';
  formDeployPreCommand = '';
  formDeployCommand = '';
  formDeployHealthCheckUrl = '';
  formDeployRollbackCommand = '';
  formDeployAfterMerge = false;
  formAutoDeploy = false;
  formAutoCleanupAfterDeploy = false;
  formMaxHops = 2;

  readonly actionableRuns = computed(() =>
    this.state.activePipelineRuns().filter((r) => ['RUNNING', 'AWAITING_APPROVAL', 'BLOCKED', 'FAILED', 'ABORTED'].includes(r.status)),
  );
  readonly finishedRuns = computed(() => this.state.activePipelineRuns().filter((r) => r.status === 'DONE'));

  readonly configuredDeployLayers = computed<LayerConfig[]>(() =>
    this.layers().filter(
      (l) =>
        l.deployMode === 'ssh' ||
        l.deployMode === 'gitlab-ci' ||
        l.deployMode === 'release-tag' ||
        l.deployMode === 'webhook' ||
        (l.deployProfiles ?? []).some((p) => p.mode && p.mode !== 'none'),
    ),
  );

  readonly availableDependsOnLayers = computed<LayerConfig[]>(() => {
    const currentId = this.formId.trim();
    return this.layers().filter((l) => l.id !== currentId && (l.role ?? '').toLowerCase() !== 'orchestrator');
  });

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

  readonly isStartFormOpen = computed<boolean>(
    () => this.showStartForm() || this.state.activePipelineRuns().length === 0,
  );

  toggleStartForm(): void {
    if (this.state.activePipelineRuns().length === 0) {
      this.showStartForm.set(true);
      return;
    }
    this.showStartForm.update((open) => !open);
  }

  toggleResumeForm(): void {
    this.showResumeForm.update((open) => !open);
  }

  isSubtaskExpanded(layerId: string): boolean {
    return Boolean(this.expandedSubtaskLayers()[layerId]);
  }

  toggleSubtaskExpanded(layerId: string): void {
    this.expandedSubtaskLayers.update((prev) => ({
      ...prev,
      [layerId]: !prev[layerId],
    }));
  }

  isLongSubtaskPrompt(prompt: string | undefined): boolean {
    if (!prompt) return false;
    return prompt.length > 220 || prompt.split('\n').length > 3;
  }

  isDuplicatePlanRationale(planRationale: string | undefined): boolean {
    const hubRationale = this.activeHubView()?.planRationale?.trim();
    const candidate = planRationale?.trim();
    if (!hubRationale || !candidate) return false;
    return hubRationale === candidate;
  }

  shouldHideOrganisatorPlan(run: PipelineRun | null | undefined): boolean {
    if (!run?.plan) return false;
    const hubRationale = this.activeHubView()?.planRationale?.trim();
    if (!hubRationale) return false;
    const planRationale = run.plan.rationale?.trim();
    return !planRationale || planRationale === hubRationale;
  }

  readonly activeHubView = computed<SteuererHubView | null>(() => {
    const run = this.activeRun();
    if (!run) return null;
    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id && snap.hubView) {
      return snap.hubView;
    }
    return run.hubView ?? null;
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
        inputTokens: le.inputTokens,
        outputTokens: le.outputTokens,
        cacheTokens: le.cacheTokens,
        totalTokens: le.totalTokens,
        costUsd: le.costUsd,
        currentPhase: le.currentPhase,
        durationSec: le.durationSec,
        hookRuntimeSec: le.hookRuntimeSec,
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
      this.showStartForm.set(false);
      this.showResumeForm.set(false);
      this.expandedSubtaskLayers.set({});
      this.lastPRResults.set(null);
      this.lastMergeResult.set(null);
      this.selectedPRLayerIds.set([]);
      this.prSelectionCustomized.set(false);
      if (wsId) {
        void this.loadWorkspacePipelineData(wsId);
        void this.loadEventAutomations(wsId);
      } else {
        this.layers.set([]);
        this.eventAutomations.set([]);
        this.reviewData.set(null);
        this.liveSnapshot.set(null);
      }
    });

    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      const run = this.activeRun();
      const layerSig = run
        ? Object.entries(run.layers ?? {})
            .map(([id, le]) => `${id}:${le.status}:${le.hookStatus ?? ''}:${le.finishedAt ?? ''}`)
            .sort()
            .join(',')
        : '';
      const runKey = wsId && run ? `${wsId}:${run.id}:${run.status}:${layerSig}` : '';
      if (runKey === this.lastLiveRunKey) return;
      const isStatusTransition =
        Boolean(wsId && run) &&
        this.lastLiveRunKey.startsWith(`${wsId}:${run!.id}:`);
      this.lastLiveRunKey = runKey;
      if (wsId && run) {
        void this.loadLiveSnapshot(wsId, run.id, false, isStatusTransition);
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
    this.stopDeployPhasePolling();
    if (this.visibilityListenerAttached && typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.onVisibilityChange);
      this.visibilityListenerAttached = false;
    }
  }

  async loadLiveSnapshot(
    workspaceId: string,
    runId: string,
    showSpinner = false,
    force = false,
  ): Promise<void> {
    if (!workspaceId || !runId) return;
    if (!showSpinner && !force && this.livePollInFlight) return;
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

  liveLayerChangedCount(layerId: string, exec?: LayerExecution | null): number {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return Math.max(exec?.liveChangedFiles?.length ?? 0, ll?.changedFiles?.length ?? 0);
  }

  liveLayerActivityMsg(layerId: string, exec?: LayerExecution): string {
    const ll = this.liveSnapshot()?.layers?.find((x) => x.layerId === layerId);
    return exec?.lastActivityMsg || ll?.lastActivityMsg || '';
  }

  liveLayerPhase(layerId: string, exec?: LayerExecution | null): string {
    const snap = this.liveSnapshot();
    const run = this.activeRun();
    const ll = snap && run && snap.runId === run.id ? snap.layers?.find((x) => x.layerId === layerId) : undefined;
    return (exec?.currentPhase || ll?.currentPhase || '').trim();
  }

  phaseLabel(phase: string): string {
    switch (phase.toLowerCase()) {
      case 'worktree':
        return 'Phase: Worktree';
      case 'context':
        return 'Phase: Context';
      case 'agent':
        return 'Phase: Agent';
      case 'post_hook':
        return 'Phase: postHook';
      case 'diff_gate':
        return 'Phase: Diff-Gate';
      case 'verifier':
        return 'Phase: Verifier';
      default:
        return `Phase: ${phase}`;
    }
  }

  phaseBadgeStatus(phase: string): ZBadgeStatus {
    switch (phase.toLowerCase()) {
      case 'agent':
        return 'info';
      case 'post_hook':
      case 'verifier':
        return 'warning';
      case 'diff_gate':
        return 'success';
      default:
        return 'neutral';
    }
  }

  liveLayerTokens(layerId: string, exec?: LayerExecution | null): number {
    const snap = this.liveSnapshot();
    const run = this.activeRun();
    const ll = snap && run && snap.runId === run.id ? snap.layers?.find((x) => x.layerId === layerId) : undefined;
    const execSum = (exec?.inputTokens ?? 0) + (exec?.outputTokens ?? 0) + (exec?.cacheTokens ?? 0);
    const snapSum = (ll?.inputTokens ?? 0) + (ll?.outputTokens ?? 0) + (ll?.cacheTokens ?? 0);
    return Math.max(exec?.totalTokens ?? 0, ll?.totalTokens ?? 0, execSum, snapSum);
  }

  layerTokensTooltip(layerId: string, exec?: LayerExecution | null): string {
    const snap = this.liveSnapshot();
    const run = this.activeRun();
    const ll = snap && run && snap.runId === run.id ? snap.layers?.find((x) => x.layerId === layerId) : undefined;
    const inp = Math.max(exec?.inputTokens ?? 0, ll?.inputTokens ?? 0);
    const out = Math.max(exec?.outputTokens ?? 0, ll?.outputTokens ?? 0);
    const cache = Math.max(exec?.cacheTokens ?? 0, ll?.cacheTokens ?? 0);
    const parts: string[] = [];
    if (inp > 0) parts.push(`In: ${new Intl.NumberFormat('de-DE').format(inp)}`);
    if (out > 0) parts.push(`Out: ${new Intl.NumberFormat('de-DE').format(out)}`);
    if (cache > 0) parts.push(`Cache: ${new Intl.NumberFormat('de-DE').format(cache)}`);
    return parts.join(' · ');
  }

  liveLayerCost(layerId: string, exec?: LayerExecution | null): number {
    const snap = this.liveSnapshot();
    const run = this.activeRun();
    const ll = snap && run && snap.runId === run.id ? snap.layers?.find((x) => x.layerId === layerId) : undefined;
    return Math.max(exec?.costUsd ?? 0, ll?.costUsd ?? 0);
  }

  totalRunElapsedSec(run: PipelineRun): number {
    const now = this.nowTick();
    const start = run.createdAt ? new Date(run.createdAt).getTime() : now;
    const end = run.finishedAt ? new Date(run.finishedAt).getTime() : now;
    return Math.max(0, (end - start) / 1000);
  }

  liveRunDurationSec(run: PipelineRun): number {
    const snap = this.liveSnapshot();
    const snapMatch = snap && snap.runId === run.id ? snap : null;
    if (run.status === 'RUNNING') {
      return Math.max(this.totalRunElapsedSec(run), snapMatch?.durationSec ?? 0);
    }
    if ((run.durationSec ?? 0) > 0) return run.durationSec!;
    if ((snapMatch?.durationSec ?? 0) > 0) return snapMatch!.durationSec!;
    return this.totalRunElapsedSec(run);
  }

  liveRunTotalTokens(run: PipelineRun): number {
    const snap = this.liveSnapshot();
    const snapMatch = snap && snap.runId === run.id ? snap : null;
    let layerSum = 0;
    for (const lid of run.layerOrder ?? []) {
      layerSum += this.liveLayerTokens(lid, run.layers?.[lid]);
    }
    return Math.max(
      snapMatch?.totalTokens ?? 0,
      snapMatch?.costSummary?.totalTokens ?? 0,
      run.totalTokens ?? 0,
      run.costSummary?.totalTokens ?? 0,
      layerSum,
    );
  }

  liveRunCostSummary(run: PipelineRun): RunCostSummary | null {
    const snap = this.liveSnapshot();
    if (snap && snap.runId === run.id && snap.costSummary) {
      return snap.costSummary;
    }
    return run.costSummary ?? null;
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
    const snapMatch = snap && snap.runId === run.id ? snap : null;
    let layerSum = 0;
    for (const lid of run.layerOrder ?? []) {
      layerSum += this.liveLayerCost(lid, run.layers?.[lid]);
    }
    return Math.max(
      snapMatch?.runCostUsd ?? 0,
      snapMatch?.costUsd ?? 0,
      snapMatch?.costSummary?.totalCostUsd ?? 0,
      run.runCostUsd ?? 0,
      run.costUsd ?? 0,
      run.costSummary?.totalCostUsd ?? 0,
      layerSum,
    );
  }

  formatTokens(tokens: number): string {
    return `${new Intl.NumberFormat('de-DE').format(Math.max(0, Math.round(tokens || 0)))}\u00a0Tok`;
  }

  formatCostUsd(usd: number): string {
    return `$${Math.max(0, usd || 0).toFixed(4)}`;
  }

  roundPct(v: number): number {
    return Math.round(v || 0);
  }

  hubRootNode(hubView: SteuererHubView): SteuererHubNode | null {
    return (
      (hubView.nodes ?? []).find((n) => n.id === hubView.hubLayerId) ??
      (hubView.nodes ?? []).find((n) => (n.role ?? '').toLowerCase() === 'orchestrator') ??
      null
    );
  }

  hubSpokeNodes(hubView: SteuererHubView): SteuererHubNode[] {
    return (hubView.nodes ?? []).filter((n) => n.id !== hubView.hubLayerId);
  }

  hubDirectEdges(hubView: SteuererHubView): SteuererHubEdge[] {
    return (hubView.edges ?? []).filter((e) => e.kind === 'direct');
  }

  hubMediationEdges(hubView: SteuererHubView): SteuererHubEdge[] {
    return (hubView.edges ?? []).filter((e) => e.kind === 'mediation');
  }

  hubDispatchStatus(hubView: SteuererHubView, nodeId: string): string {
    const edge = (hubView.edges ?? []).find((e) => e.kind === 'dispatch' && e.to === nodeId);
    return edge?.status ?? '';
  }

  isLayerActiveStatus(status: string): boolean {
    const s = (status || '').toUpperCase();
    return s === 'RUNNING' || s === 'HOOK_RUNNING' || s === 'PLANNING' || s === 'QUEUED';
  }

  hubNodeBadgeStatus(status: string): ZBadgeStatus {
    return this.layerBadgeStatus((status || 'IDLE') as LayerState);
  }

  hubNodeClass(status: string): string {
    switch ((status || '').toUpperCase()) {
      case 'PLANNING':
      case 'RUNNING':
      case 'HOOK_RUNNING':
      case 'QUEUED':
        return 'pipe-hub-node--running';
      case 'DONE':
        return 'pipe-hub-node--done';
      case 'AWAITING_APPROVAL':
      case 'WAITING_UPSTREAM':
      case 'NEEDS_REVIEW':
      case 'BLOCKED':
        return 'pipe-hub-node--warning';
      case 'FAILED':
      case 'FAILED_HOOK':
      case 'ABORTED':
        return 'pipe-hub-node--failed';
      case 'SKIPPED':
        return 'pipe-hub-node--skipped';
      default:
        return '';
    }
  }

  hubEdgeBadgeStatus(status: string): ZBadgeStatus {
    switch ((status || '').toLowerCase()) {
      case 'done':
      case 'completed':
      case 'passed':
        return 'success';
      case 'active':
      case 'running':
      case 'dispatched':
      case 'allowed':
        return 'info';
      case 'queued':
      case 'awaiting_approval':
      case 'blocked':
      case 'waiting':
        return 'warning';
      case 'failed':
      case 'aborted':
        return 'danger';
      default:
        return 'neutral';
    }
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
    const seq = ++this.layersLoadSeq;
    this.layersLoadedFor = null;
    this.layersLoadError.set(null);
    try {
      const [layerRes, sshRes, hostRes] = await Promise.all([
        this.api.getLayers(workspaceId),
        this.api.listSSHGroups().catch(() => ({ groups: [] as SSHGroup[] })),
        this.api.listSSHHosts().catch(() => ({ hosts: [] as SSHHost[] })),
        this.state.loadPipelineRuns(workspaceId),
        this.providers().length === 0 ? this.loadProviders() : Promise.resolve(),
      ]);
      if (seq !== this.layersLoadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
      this.sshGroups.set(sshRes.groups ?? []);
      this.sshHosts.set(hostRes.hosts ?? []);
      const list = layerRes.layers ?? [];
      this.layers.set(list);
      if (list.length > 0 && !list.some((l) => l.id === this.startLayer)) {
        const hub = list.find((l) => (l.role ?? '').toLowerCase() === 'orchestrator');
        this.startLayer = hub ? hub.id : list[0].id;
      }
      this.layersLoadedFor = workspaceId;
    } catch {
      if (seq !== this.layersLoadSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) return;
      this.layers.set([]);
      this.layersLoadError.set('Die Layer dieses Workspaces konnten nicht vom Server geladen werden.');
    }
  }

  // Layer saves PUT the full list; refuse them unless the current workspace was loaded cleanly.
  private canSaveLayers(workspaceId: string): boolean {
    if (!this.layersLoadError() && this.layersLoadedFor === workspaceId) return true;
    this.toast.error('Speichern gesperrt: Layer dieses Workspaces sind nicht vollständig geladen.');
    return false;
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
    this.showResumeForm.set(false);
    this.expandedSubtaskLayers.set({});
    this.lastPRResults.set(null);
    this.lastMergeResult.set(null);
    this.selectedPRLayerIds.set([]);
    this.prSelectionCustomized.set(false);
    this.pipelineArtifacts.set(null);
    this.artifactsError.set('');
    this.expandedArtifactKeys.set({});
    this.artifactsRunId = '';
    if (this.artifactsOpen() && runId) {
      void this.loadPipelineArtifacts(runId);
    }
    if (this.activeTab === 'review' && runId) {
      void this.loadReview(runId);
    }
  }

  onArtifactsDisclosureChange(open: boolean, runId: string): void {
    this.artifactsOpen.set(open);
    if (open && runId && (this.artifactsRunId !== runId || !this.pipelineArtifacts())) {
      void this.loadPipelineArtifacts(runId);
    }
  }

  async loadPipelineArtifacts(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !runId) return;
    this.loadingArtifacts.set(true);
    this.artifactsError.set('');
    try {
      const res = await this.api.getPipelineArtifacts(ws.id, runId);
      this.artifactsRunId = runId;
      this.pipelineArtifacts.set(res);
    } catch (err: unknown) {
      const msg =
        (err as { error?: { error?: string } })?.error?.error ??
        'Pipeline-Artefakte konnten nicht geladen werden.';
      this.artifactsError.set(msg);
    } finally {
      this.loadingArtifacts.set(false);
    }
  }

  private artifactKey(art: PipelineArtifactItem): string {
    return `${art.layerId ?? ''}:${art.path ?? art.name}`;
  }

  isArtifactExpanded(art: PipelineArtifactItem): boolean {
    return Boolean(this.expandedArtifactKeys()[this.artifactKey(art)]);
  }

  toggleArtifactContent(art: PipelineArtifactItem): void {
    const key = this.artifactKey(art);
    this.expandedArtifactKeys.update((map) => ({ ...map, [key]: !map[key] }));
  }

  formatArtifactContent(content: unknown): string {
    if (content === undefined || content === null) {
      return '(leer)';
    }
    if (typeof content === 'string') {
      return content;
    }
    try {
      return JSON.stringify(content, null, 2);
    } catch {
      return String(content);
    }
  }

  formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  }

  openReviewTab(): void {
    this.activeTab = 'review';
    const run = this.activeRun();
    if (run) {
      void this.loadReview(run.id);
    }
  }

  openReviewForDoneLayers(run: PipelineRun): void {
    this.selectedRunId.set(run.id);
    this.prSelectionCustomized.set(false);
    this.activeTab = 'review';
    void this.loadReview(run.id, true);
  }

  runLayerStats(run: PipelineRun): RunLayerStats {
    const layersMap = run.layers ?? {};
    const idSet = new Set<string>();
    const orderedIds: string[] = [];
    for (const id of run.layerOrder ?? []) {
      if (id && !idSet.has(id)) {
        idSet.add(id);
        orderedIds.push(id);
      }
    }
    for (const id of Object.keys(layersMap)) {
      if (id && !idSet.has(id)) {
        idSet.add(id);
        orderedIds.push(id);
      }
    }
    if (orderedIds.length === 0) {
      for (const cfg of this.layers()) {
        if (cfg.id && !idSet.has(cfg.id)) {
          idSet.add(cfg.id);
          orderedIds.push(cfg.id);
        }
      }
    }

    let done = 0;
    let failed = 0;
    let failedHook = 0;
    let awaitingApproval = 0;
    let running = 0;
    let skipped = 0;
    let blocked = 0;
    const doneLayerIds: string[] = [];
    const failedLayerIds: string[] = [];

    for (const id of orderedIds) {
      const st = layersMap[id]?.status ?? 'IDLE';
      switch (st) {
        case 'DONE':
          done++;
          doneLayerIds.push(id);
          break;
        case 'FAILED_HOOK':
          failed++;
          failedHook++;
          failedLayerIds.push(id);
          break;
        case 'FAILED':
        case 'ABORTED':
          failed++;
          failedLayerIds.push(id);
          break;
        case 'AWAITING_APPROVAL':
          awaitingApproval++;
          break;
        case 'PLANNING':
        case 'RUNNING':
        case 'HOOK_RUNNING':
        case 'QUEUED':
          running++;
          break;
        case 'SKIPPED':
          skipped++;
          break;
        case 'BLOCKED':
        case 'NEEDS_REVIEW':
          blocked++;
          break;
        default:
          break;
      }
    }

    return {
      total: orderedIds.length,
      done,
      failed,
      failedHook,
      awaitingApproval,
      running,
      skipped,
      blocked,
      doneLayerIds,
      failedLayerIds,
    };
  }

  hasPartialSuccess(run: PipelineRun): boolean {
    const stats = this.runLayerStats(run);
    return stats.done > 0 && (stats.failed > 0 || stats.blocked > 0 || stats.awaitingApproval > 0);
  }

  runWorktreeChanges(run: PipelineRun): RunWorktreeChangesSummary {
    const rev = this.reviewData();
    if (rev && rev.runId === run.id) {
      let changedRepos = 0;
      let changedFiles = 0;
      let commitCount = 0;
      for (const lr of rev.layers ?? []) {
        if (lr.hasChanges) {
          changedRepos++;
          changedFiles += lr.changedFiles?.length ?? 0;
          commitCount += lr.commitCount ?? 0;
        }
      }
      return {
        hasChanges: changedRepos > 0 || rev.changedRepos > 0,
        changedRepos: Math.max(changedRepos, rev.changedRepos ?? 0),
        changedFiles,
        commitCount,
        source: 'review',
      };
    }

    const active = this.activeRun();
    if (active && active.id === run.id) {
      const liveLayers = this.liveLayersList();
      let changedRepos = 0;
      let changedFiles = 0;
      let commitCount = 0;
      for (const ll of liveLayers) {
        if (ll.status === 'SKIPPED') continue;
        const fc = ll.changedFiles?.length ?? 0;
        const cc = ll.recentCommits?.length ?? 0;
        if (fc > 0 || cc > 0) {
          changedRepos++;
          changedFiles += fc;
          commitCount += cc;
        }
      }
      if (changedRepos > 0) {
        return {
          hasChanges: true,
          changedRepos,
          changedFiles,
          commitCount,
          source: 'live',
        };
      }
    }

    let fallbackRepos = 0;
    let fallbackFiles = 0;
    for (const le of Object.values(run.layers ?? {})) {
      if (!le) continue;
      const fc = Math.max(le.liveChangedFiles?.length ?? 0, le.changedApiFiles?.length ?? 0);
      if (fc > 0) {
        fallbackRepos++;
        fallbackFiles += fc;
      }
    }
    return {
      hasChanges: fallbackRepos > 0,
      changedRepos: fallbackRepos,
      changedFiles: fallbackFiles,
      commitCount: 0,
      source: fallbackRepos > 0 ? 'live' : 'none',
    };
  }

  private syncDefaultPRLayerSelection(rev: PipelineReview, forceReset = false): void {
    const changedLayers = (rev.layers ?? []).filter((lr) => lr.hasChanges);
    const changedSet = new Set(changedLayers.map((lr) => lr.layerId));

    if (!forceReset && this.prSelectionCustomized()) {
      this.selectedPRLayerIds.update((ids) => ids.filter((id) => changedSet.has(id)));
      return;
    }

    const run = this.activeRun();
    const doneChangedIds = changedLayers
      .filter((lr) => run?.layers?.[lr.layerId]?.status === 'DONE')
      .map((lr) => lr.layerId);

    if (doneChangedIds.length > 0) {
      this.selectedPRLayerIds.set(doneChangedIds);
    } else {
      this.selectedPRLayerIds.set(changedLayers.map((lr) => lr.layerId));
    }
  }

  isPRLayerSelected(layerId: string): boolean {
    return this.selectedPRLayerIds().includes(layerId);
  }

  togglePRLayerSelection(layerId: string, checked: boolean): void {
    this.prSelectionCustomized.set(true);
    this.selectedPRLayerIds.update((list) => {
      if (checked) {
        return list.includes(layerId) ? list : [...list, layerId];
      }
      return list.filter((id) => id !== layerId);
    });
  }

  selectDoneChangedLayers(): void {
    const rev = this.reviewData();
    const run = this.activeRun();
    if (!rev || !run) return;
    this.prSelectionCustomized.set(true);
    const ids = (rev.layers ?? [])
      .filter((lr) => lr.hasChanges && run.layers?.[lr.layerId]?.status === 'DONE')
      .map((lr) => lr.layerId);
    this.selectedPRLayerIds.set(ids);
  }

  selectAllChangedLayers(): void {
    const rev = this.reviewData();
    if (!rev) return;
    this.prSelectionCustomized.set(true);
    const ids = (rev.layers ?? []).filter((lr) => lr.hasChanges).map((lr) => lr.layerId);
    this.selectedPRLayerIds.set(ids);
  }

  clearPRLayerSelection(): void {
    this.prSelectionCustomized.set(true);
    this.selectedPRLayerIds.set([]);
  }

  doneChangedReviewLayersCount(): number {
    const rev = this.reviewData();
    const run = this.activeRun();
    if (!rev || !run) return 0;
    return (rev.layers ?? []).filter((lr) => lr.hasChanges && run.layers?.[lr.layerId]?.status === 'DONE').length;
  }

  canCreateOrPreviewPRs(): boolean {
    const rev = this.reviewData();
    const run = this.activeRun();
    if (!rev || !run || rev.runId !== run.id) {
      return true;
    }
    return this.selectedPRLayerIds().length > 0;
  }

  prActionTargetCount(): number {
    const rev = this.reviewData();
    const run = this.activeRun();
    if (rev && run && rev.runId === run.id) {
      return this.selectedPRLayerIds().length;
    }
    return rev?.changedRepos ?? 0;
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

  onTicketSubmitShortcut(event: Event): void {
    event.preventDefault();
    if (this.starting()) return;
    void this.startPipeline();
  }

  onHitlSubmitShortcut(event: Event, runId: string, layerId: string): void {
    event.preventDefault();
    if (this.acting()) return;
    void this.submitHumanAnswer(runId, layerId);
  }

  onContinueSubmitShortcut(event: Event, runId: string, layerId: string): void {
    event.preventDefault();
    if (this.acting()) return;
    void this.continueRun(runId, layerId);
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
      const protectedBranches = this.protectedBranchesText
        .split(',')
        .map((b) => b.trim())
        .filter((b) => b.length > 0);
      const startPayload = {
        startLayer: this.startLayer || this.layers()[0]?.id || '',
        ticket: this.ticketPrompt.trim(),
        autoRetry: this.autoRetry,
        useWorktrees: this.useWorktrees,
        autoPlan: this.autoPlan,
        enableVerifier: this.enableVerifier,
        strictOutcome: this.strictOutcome,
        autoCreatePRs: this.autoCreatePRs,
        autoPRDraft: this.autoCreatePRs ? this.autoPRDraft : undefined,
        autoMergeToDevelop: this.autoMergeToDevelop,
        autoMergeTargetBranch: this.autoMergeToDevelop
          ? this.autoMergeTargetBranch.trim() || 'develop'
          : undefined,
        protectedBranches: this.autoMergeToDevelop && protectedBranches.length > 0
          ? protectedBranches
          : undefined,
        maxVerifierFixLoops: this.maxVerifierFixLoops,
      };
      const res = await this.api.startPipeline(ws.id, startPayload as Parameters<ApiService['startPipeline']>[1]);
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.showStartForm.set(false);
      this.showResumeForm.set(false);
      this.expandedSubtaskLayers.set({});
      this.lastPRResults.set(null);
      this.lastMergeResult.set(null);
      this.selectedPRLayerIds.set([]);
      this.prSelectionCustomized.set(false);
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
        if (lid && trimmed && !this.isBudgetBlock(trimmed)) {
          map.set(lid, trimmed);
        }
      }
    }
    if (run.status === 'BLOCKED' && run.blockedReason?.trim() && !this.isBudgetBlock(run.blockedReason)) {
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

  // Budget stops are not agent questions: an answer cannot lift the limit.
  isBudgetBlock(reason: string): boolean {
    return /budget|kostenlimit/i.test(reason);
  }

  isRunCostCapBlock(run: PipelineRun): boolean {
    return /kostenlimit/i.test(run.blockedReason ?? '') || /kostenlimit/i.test(this.resumeReason(run));
  }

  isTimeoutReason(reason: string): boolean {
    return /timeout|zeitüberschreitung|inaktiv\/stuck/i.test(reason);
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
    if (vv === 'WARN' || vv === 'UNVERIFIED') return 'warning';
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

  async decideApproval(runId: string, approved: boolean, layerId = ''): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!approved) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Anforderung${layerId ? ` (${layerId})` : ''} ablehnen?`,
          body: 'Ablehnen bricht den Lauf ab.',
          confirmLabel: 'Ablehnen',
          cancelLabel: 'Zurück',
          danger: true,
        }),
      );
      if (!confirmed) return;
    }
    this.acting.set(true);
    try {
      const res = await this.api.approvePipeline(ws.id, runId, approved, '', layerId);
      this.state.upsertPipelineRun(res.run);
      const targetSuffix = layerId ? ` (${layerId})` : '';
      this.toast.show(
        approved
          ? `Freigabe${targetSuffix} erteilt — Upstream-Session startet.`
          : `Upstream-Anforderung${targetSuffix} abgelehnt — Lauf abgebrochen.`,
        { status: approved ? 'success' : 'warning' },
      );
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Freigabe-Aktion fehlgeschlagen.';
      this.toast.error(msg);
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

  firstFailedHookLayer(run: PipelineRun): string {
    const order = run.layerOrder ?? [];
    for (const id of order) {
      if (run.layers?.[id]?.status === 'FAILED_HOOK') {
        return id;
      }
    }
    return this.firstResumableLayer(run);
  }

  failedLayersCount(run: PipelineRun): number {
    let count = 0;
    for (const le of Object.values(run.layers ?? {})) {
      if (le && (le.status === 'FAILED' || le.status === 'FAILED_HOOK')) {
        count++;
      }
    }
    return count;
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
      this.showResumeForm.set(false);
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

  async retryLayerOnly(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, layerId, this.continuationNote.trim(), {
        layerOnly: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.continuationNote = '';
      this.toast.success(`Nur Ebene ${layerId} wird isoliert wiederholt (ohne Downstream).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Isolierter Layer-Retry fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async retryLayerHook(runId: string, layerId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipelineHook(ws.id, runId, layerId);
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`postHook auf ${layerId || 'Ebene'} erneut gestartet (0 LLM-Tokens).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Hook-Wiederholung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async retryAllFailed(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, runId, '', this.continuationNote.trim(), {
        allFailed: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.continuationNote = '';
      this.showResumeForm.set(false);
      this.toast.success(`Alle fehlgeschlagenen Ebenen in Lauf ${runId} werden erneut ausgeführt.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Wiederholen aller fehlgeschlagenen Ebenen fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async retryWithHigherCostCap(run: PipelineRun): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const maxCostUsd = Number(this.retryMaxCostUsd ?? (run.maxCostUsd ?? 0) * 2);
    if (!ws) return;
    // The engine ignores caps that do not raise the current one, so the run would block again at once.
    if (!(maxCostUsd > (run.maxCostUsd ?? 0))) {
      this.toast.error(`Das neue Kostenlimit muss über dem bisherigen (${this.formatCostUsd(run.maxCostUsd ?? 0)}) liegen.`);
      return;
    }
    this.acting.set(true);
    try {
      const res = await this.api.retryPipeline(ws.id, run.id, this.firstResumableLayer(run), '', { maxCostUsd });
      this.state.upsertPipelineRun(res.run);
      this.retryMaxCostUsd = null;
      this.toast.success(`Lauf ${run.id} wird mit Kostenlimit ${this.formatCostUsd(maxCostUsd)} fortgesetzt.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Fortsetzen mit höherem Limit fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async cloneRun(run: PipelineRun): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.acting.set(true);
    try {
      const res = await this.api.clonePipeline(ws.id, run.id);
      this.state.upsertPipelineRun(res.run);
      this.selectedRunId.set(res.run.id);
      this.showStartForm.set(false);
      this.showResumeForm.set(false);
      this.expandedSubtaskLayers.set({});
      this.lastPRResults.set(null);
      this.lastMergeResult.set(null);
      this.selectedPRLayerIds.set([]);
      this.prSelectionCustomized.set(false);
      this.toast.success(`Lauf ${run.id} geklont → neuer Lauf ${res.run.id} gestartet.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Klonen des Laufs fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  async deleteRun(run: PipelineRun): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.isRunActive(run)) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Pipeline-Lauf „${run.id}“ löschen?`,
        body: `Der abgeschlossene Lauf (${run.status}) sowie seine gespeicherten Verlaufs- und Blackboard-Daten werden dauerhaft entfernt. Lokale Git-Branches und Commits bleiben unverändert.`,
        confirmLabel: 'Lauf löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.acting.set(true);
    try {
      await this.api.deletePipelineRun(ws.id, run.id);
      if (this.liveSnapshot()?.runId === run.id) {
        this.liveSnapshot.set(null);
      }
      if (this.reviewData()?.runId === run.id) {
        this.reviewData.set(null);
        this.selectedPRLayerIds.set([]);
        this.prSelectionCustomized.set(false);
      }
      if (this.lastPRResults()?.runId === run.id) {
        this.lastPRResults.set(null);
      }
      if (this.lastMergeResult()?.runId === run.id) {
        this.lastMergeResult.set(null);
      }
      await this.state.loadPipelineRuns(ws.id);
      const remaining = this.state.activePipelineRuns();
      this.selectedRunId.set(remaining[0]?.id ?? '');
      this.toast.success(`Pipeline-Lauf „${run.id}“ gelöscht.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Löschen des Laufs fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.acting.set(false);
    }
  }

  canResumeRun(run: PipelineRun | null | undefined): boolean {
    if (!run) return false;
    return run.status === 'FAILED' || run.status === 'ABORTED' || run.status === 'BLOCKED';
  }

  async abortRun(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Lauf „${runId}“ abbrechen?`,
        body: 'Laufende Agent-Sessions werden beendet; der Lauf kann später fortgesetzt werden.',
        confirmLabel: 'Abbrechen',
        cancelLabel: 'Weiterlaufen lassen',
        danger: true,
      }),
    );
    if (!confirmed) return;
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

  async loadReview(runId: string, resetSelection = false): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.loadingReview.set(true);
    try {
      const prevRunId = this.reviewData()?.runId;
      const rev = await this.api.getPipelineReview(ws.id, runId);
      this.reviewData.set(rev);
      this.syncDefaultPRLayerSelection(rev, resetSelection || prevRunId !== runId);
    } catch {
      this.toast.error('Cross-Repo-Diffs konnten nicht geladen werden.');
    } finally {
      this.loadingReview.set(false);
    }
  }

  private resolveSelectedPRLayerIds(runId: string): string[] | null {
    const rev = this.reviewData();
    if (rev && rev.runId === runId) {
      const selected = this.selectedPRLayerIds();
      if (selected.length === 0) {
        this.toast.error('Bitte mindestens einen geänderten Layer für PRs/MRs auswählen.');
        return null;
      }
      return selected;
    }
    return [];
  }

  async previewLinkedPRs(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const selectedIds = this.resolveSelectedPRLayerIds(runId);
    if (selectedIds === null) return;
    this.previewingPRs.set(true);
    try {
      const res = await this.api.createLinkedPRs(ws.id, runId, {
        titlePrefix: this.prTitlePrefix.trim(),
        draft: this.prDraft,
        layerIds: selectedIds.length > 0 ? selectedIds : undefined,
        dryRun: true,
      });
      this.lastPRResults.set(res);
      const count = res.preview?.length ?? res.results.filter((r) => !r.error && !r.skipped).length;
      this.toast.info(`PR-Vorschau (Dry-Run): ${count} Pull Request(s) geplant — noch nichts gepusht.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'PR-Vorschau fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.previewingPRs.set(false);
    }
  }

  async createLinkedPRs(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const selectedIds = this.resolveSelectedPRLayerIds(runId);
    if (selectedIds === null) return;
    this.creatingPRs.set(true);
    try {
      const res = await this.api.createLinkedPRs(ws.id, runId, {
        titlePrefix: this.prTitlePrefix.trim(),
        draft: this.prDraft,
        autoMergeWhenGreen: this.prAutoMergeWhenGreen,
        layerIds: selectedIds.length > 0 ? selectedIds : undefined,
      });
      this.lastPRResults.set(res);
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
      const okCount = res.results.filter((r) => !r.error && !r.skipped).length;
      this.toast.success(
        `${okCount} verknüpfte PR/MR(s) verarbeitet${this.prAutoMergeWhenGreen && !this.prDraft ? ' (Auto-Merge aktiv)' : ''}.`,
      );
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'PR-Erstellung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.creatingPRs.set(false);
    }
  }

  hasConfiguredDeployLayers(): boolean {
    return this.configuredDeployLayers().length > 0;
  }

  deployResultForLayer(run: PipelineRun, layerId: string, env = 'dev'): PipelineDeployLayerResult | null {
    const wanted = env.toLowerCase();
    const matchesEnv = (r: PipelineDeployLayerResult) =>
      r.layerId === layerId && (r.environment ?? 'dev').toLowerCase() === wanted;
    const live = this.lastDeployResult();
    if (live && live.runId === run.id) {
      const hit = live.results.find(matchesEnv);
      if (hit) return hit;
    }
    const persisted = (run as PipelineRun & { deployResults?: PipelineDeployLayerResult[] }).deployResults ?? [];
    return persisted.find(matchesEnv) ?? null;
  }

  addDeployProfilePreset(kind: 'prod-ci' | 'prod-tag' | 'webhook'): void {
    const next: DeployProfile =
      kind === 'prod-ci'
        ? {
            environment: 'prod',
            mode: 'gitlab-ci',
            targetBranch: 'main',
            autoMerge: true,
            autoTrigger: false,
            requireApproval: true,
          }
        : kind === 'prod-tag'
          ? {
              environment: 'prod',
              mode: 'release-tag',
              targetBranch: 'main',
              autoMerge: true,
              autoTrigger: false,
              requireApproval: true,
            }
          : {
              environment: 'prod',
              mode: 'webhook',
              targetBranch: 'main',
              target: '',
              autoTrigger: false,
              requireApproval: false,
            };
    this.formDeployProfiles.update((list) => [...list, next]);
  }

  updateDeployProfile(index: number, patch: Partial<DeployProfile>): void {
    this.formDeployProfiles.update((list) =>
      list.map((item, i) => (i === index ? { ...item, ...patch } : item)),
    );
  }

  removeDeployProfile(index: number): void {
    this.formDeployProfiles.update((list) => list.filter((_, i) => i !== index));
  }

  prLinkLabel(url?: string): string {
    const raw = (url ?? '').toLowerCase();
    if (raw.includes('merge_requests') || raw.includes('gitlab') || (raw && !raw.includes('github.com'))) {
      return 'MR auf GitLab ↗';
    }
    return 'PR auf GitHub ↗';
  }

  deployStatusLabel(dRes: PipelineDeployLayerResult): string {
    if (dRes.status === 'running') {
      switch (dRes.phase) {
        case 'waiting_for_mr':
          return 'Warte auf MR';
        case 'waiting_for_ci':
          return 'Warte auf CI-Build';
        case 'pre_command':
          return 'Pre-Command';
        case 'deploying_ssh':
          return 'SSH-Deploy';
        case 'health_check':
          return 'Health-Check';
        case 'rolling_back':
          return 'Auto-Rollback';
        default:
          return 'Läuft...';
      }
    }
    if (dRes.status === 'rolled_back') return 'Rollback OK';
    return dRes.status;
  }

  deployDurationLabel(dRes: PipelineDeployLayerResult): string {
    if (!dRes.startedAt || !dRes.finishedAt) return '';
    const ms = new Date(dRes.finishedAt).getTime() - new Date(dRes.startedAt).getTime();
    if (!Number.isFinite(ms) || ms <= 0) return '';
    if (ms < 1000) return `${Math.round(ms)} ms`;
    return `${(ms / 1000).toFixed(1)} s`;
  }

  private deployPollTimer: ReturnType<typeof setInterval> | null = null;

  private startDeployPhasePolling(workspaceId: string, runId: string): void {
    this.stopDeployPhasePolling();
    let ticks = 0;
    this.deployPollTimer = setInterval(async () => {
      ticks++;
      await this.state.loadPipelineRuns(workspaceId);
      const run = this.state.activePipelineRuns().find((r) => r.id === runId) as
        | (PipelineRun & { deployResults?: PipelineDeployLayerResult[] })
        | undefined;
      const stillRunning = (run?.deployResults ?? []).some((d) => d.status === 'running');
      if (!stillRunning || ticks >= 180) {
        this.stopDeployPhasePolling();
      }
    }, 4000);
  }

  private stopDeployPhasePolling(): void {
    if (this.deployPollTimer !== null) {
      clearInterval(this.deployPollTimer);
      this.deployPollTimer = null;
    }
  }

  hasDeployedEnv(run: PipelineRun, env: string): boolean {
    const target = env.toLowerCase();
    const persisted = (run as PipelineRun & { deployResults?: PipelineDeployLayerResult[] }).deployResults ?? [];
    const live = this.lastDeployResult();
    const all = live && live.runId === run.id ? [...live.results, ...persisted] : persisted;
    return all.some(
      (r) =>
        (r.environment ?? 'dev').toLowerCase() === target &&
        (r.status === 'deployed' || r.status === 'ci_triggered'),
    );
  }

  private async loadEventAutomations(workspaceId: string): Promise<void> {
    try {
      const res = await this.api.listAutomations(workspaceId);
      const list = (res.schedules ?? []).filter(
        (t) => t.enabled && !!(t.triggerEvent || '').trim(),
      );
      if (this.lastWorkspaceId === workspaceId) {
        this.eventAutomations.set(list);
      }
    } catch {
      if (this.lastWorkspaceId === workspaceId) {
        this.eventAutomations.set([]);
      }
    }
  }

  primaryProdLayerId(): string {
    const layers = this.configuredDeployLayers();
    const withProd = layers.find((l) =>
      (l.deployProfiles ?? []).some((p) => (p.environment || '').toLowerCase() === 'prod'),
    );
    if (withProd) return withProd.id;
    const sshLayer = layers.find((l) => l.deployMode === 'ssh');
    return sshLayer?.id ?? layers[0]?.id ?? '';
  }

  async triggerProdRelease(runId: string, dryRun = false): Promise<void> {
    const tag = this.prodReleaseTag.trim();
    if (!dryRun) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Prod-Release auslösen${tag ? ` (${tag})` : ''}?`,
          body: `Erstellt Prod-Release-MRs (develop → main mit Auto-Merge) für GitLab-CI-Ebenen sowie ${tag ? `Release-Tag „${tag}“` : 'einen Release-Tag'} bzw. konfigurierte Prod-Profile für alle abgeschlossenen Ebenen.`,
          confirmLabel: 'Prod-Release starten',
          cancelLabel: 'Abbrechen',
          danger: false,
        }),
      );
      if (!confirmed) return;
    }
    this.selectedDeployEnv.set('prod');
    await this.deployPipelineRun(runId, undefined, dryRun, false, false, 'prod', tag || undefined);
  }

  async deployPipelineRun(
    runId: string,
    layerIds?: string[],
    dryRun = false,
    skipWaitForMerge = false,
    asyncMode = false,
    environment?: string,
    releaseTag?: string,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.deployingRun.set(true);
    try {
      const res = await this.api.deployPipelineRun(ws.id, runId, {
        layerIds,
        environment,
        releaseTag,
        dryRun,
        skipWaitForMerge,
        async: asyncMode,
      });
      if (res.async && res.accepted) {
        this.lastDeployResult.set(null);
        this.toast.info('Deploy im Hintergrund gestartet — Live-Status erscheint direkt in der Release-Karte.');
        setTimeout(() => void this.state.loadPipelineRuns(ws.id), 1200);
        this.startDeployPhasePolling(ws.id, runId);
        return;
      }
      this.lastDeployResult.set(res);
      if (!dryRun) {
        await this.state.loadPipelineRuns(ws.id);
      }
      if (res.results.length === 0) {
        this.toast.info('Keine abgeschlossenen Ebenen mit konfiguriertem Deploy-Modus gefunden.');
      } else if (dryRun) {
        this.toast.info(`Deploy Dry-Run für ${res.results.length} Ebene(n) abgeschlossen.`);
      } else if (res.allOk) {
        this.toast.success(`Deploy für ${res.results.length} Ebene(n) erfolgreich ausgeführt.`);
      } else {
        this.toast.show('Deploy mit Fehlern abgeschlossen — Details in den Release-Karten.', { status: 'warning' });
      }
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Deploy fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.deployingRun.set(false);
    }
  }

  toggleFormDependsOn(layerId: string, checked: boolean): void {
    if (checked) {
      if (!this.formDependsOn.includes(layerId)) {
        this.formDependsOn = [...this.formDependsOn, layerId];
      }
    } else {
      this.formDependsOn = this.formDependsOn.filter((id) => id !== layerId);
    }
  }

  applyDeployPreset(preset: 'gitlab-ci' | 'ssh-dev' | 'manual'): void {
    if (preset === 'gitlab-ci') {
      this.formDeployMode = 'gitlab-ci';
      this.formTargetBranch = this.formTargetBranch || 'develop';
      this.formDeployEnvironment = 'dev';
      this.formAutoMergeWhenGreen = true;
      this.formAutoDeploy = true;
      this.formDeployAfterMerge = false;
    } else if (preset === 'ssh-dev') {
      this.formDeployMode = 'ssh';
      this.formTargetBranch = this.formTargetBranch || 'main';
      this.formDeployEnvironment = 'dev';
      if (!this.formDeployTarget) {
        const devHost = this.sshHosts().find((h) => h.name.toLowerCase().includes('dev'));
        this.formDeployTarget = devHost?.name || 'dev';
      }
      if (!this.formDeployCommand) {
        this.formDeployCommand =
          'cd /opt/zenitd && git fetch && git checkout {{targetBranch}} && git pull && systemctl restart zenitd';
      }
      if (!this.formDeployHealthCheckUrl) {
        this.formDeployHealthCheckUrl = 'ssh:systemctl is-active zenitd';
      }
      if (!this.formDeployRollbackCommand) {
        this.formDeployRollbackCommand =
          'mv -f /usr/local/bin/zenitd.prev /usr/local/bin/zenitd && systemctl restart zenitd';
      }
      this.formAutoMergeWhenGreen = true;
      this.formDeployAfterMerge = true;
      this.formAutoDeploy = true;
    } else {
      this.formDeployMode = '';
      this.formAutoDeploy = false;
      this.formDeployAfterMerge = false;
      this.formAutoMergeWhenGreen = true;
    }
  }

  appendDeployVar(varName: string): void {
    const token = `{{${varName}}}`;
    this.formDeployCommand = this.formDeployCommand ? `${this.formDeployCommand} ${token}` : token;
  }

  hasMergeErrors(res: PipelineMergeResponse): boolean {
    return (res.results ?? []).some((r) => Boolean(r.error));
  }

  async mergeWorktreesLocally(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const changedRepos = this.reviewData()?.changedRepos ?? 0;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Worktree-Branches lokal mergen?',
        body: `Alle geänderten Layer-Branches${changedRepos > 0 ? ` (${changedRepos} Repos)` : ''} dieses Laufs werden per --no-ff lokal in ihren jeweiligen Basis-Branch gemerged. Uncommittete Änderungen im Worktree werden vorab committet; die Worktrees bleiben erhalten.`,
        confirmLabel: 'Lokal mergen',
        cancelLabel: 'Abbrechen',
        danger: false,
      }),
    );
    if (!confirmed) return;

    this.mergingWorktrees.set(true);
    try {
      const res = await this.api.mergePipelineWorktrees(ws.id, runId, 'no-ff', false);
      this.lastMergeResult.set(res);
      const mergedRepos = (res.results ?? []).filter((r) => r.merged);
      const failedRepos = (res.results ?? []).filter((r) => Boolean(r.error));
      const mergedNames = mergedRepos.map((r) => r.layerName || r.layerId).join(', ');
      if (failedRepos.length > 0) {
        this.toast.show(
          `Lokal gemerged: ${mergedRepos.length} Repo(s)${mergedNames ? ` (${mergedNames})` : ''} · ${failedRepos.length} Fehler.`,
          { status: 'warning' },
        );
      } else if (mergedRepos.length > 0) {
        this.toast.success(`Lokal gemerged (${mergedRepos.length} Repo(s)): ${mergedNames}`);
      } else {
        this.toast.info(res.summary || 'Keine geänderten Branches zum Mergen vorhanden.');
      }
      await this.loadReview(runId);
      await this.state.loadPipelineRuns(ws.id);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Lokaler Merge fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.mergingWorktrees.set(false);
    }
  }

  async cleanupWorktrees(runId: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: 'Isolierte Worktrees aufräumen?',
        body: 'Alle isolierten Worktrees dieses Laufs werden entfernt. Uncommittete Änderungen werden vorab als WIP-Commit auf dem Layer-Branch gesichert; die Worktree-Verzeichnisse lassen sich nicht wiederherstellen.',
        confirmLabel: 'Aufräumen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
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

  private async confirmPresetOverwrite(presetLabel: string): Promise<boolean> {
    const wsId = this.state.selectedWorkspaceIdResolved();
    if (!this.canSaveLayers(wsId)) return false;
    const current = this.layers();
    if (current.length === 0) return true;
    const names = current.map((l) => l.name || l.id).join(', ');
    return firstValueFrom(
      this.dialog.confirm({
        title: 'Layer-Konfiguration überschreiben?',
        body: `Das Preset „${presetLabel}“ überschreibt alle ${current.length} bestehenden Layer (${names}). Existierende Repository-Pfade werden nach Rolle möglichst übernommen.`,
        confirmLabel: 'Preset anwenden',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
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
      return !trimmed || trimmed === '../frontend' || trimmed === '../daemon' || trimmed === '../ui-lib';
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
      matchExistingLayer('backend', ['backend', 'api', 'server']) ||
      matchDirectory(['backend', 'api', 'server'], ['Go', 'Node.js'], '') ||
      '.';
    const backendResolved = backendPath === '.' ? ws.path : backendPath;

    const frontendPath =
      matchExistingLayer('frontend', ['frontend', 'web', 'client']) ||
      matchDirectory(
        ['frontend', 'web', 'panel', 'client', 'app'],
        ['Angular', 'Node.js'],
        backendResolved,
      ) ||
      '../frontend';

    const daemonPath =
      matchExistingLayer('daemon', ['daemon', 'worker', 'service', 'agent']) ||
      matchDirectory(
        ['daemon', 'worker', 'nodeagent', 'agent', 'service'],
        ['Go', 'Rust', 'Node.js'],
        backendResolved,
      ) ||
      '../daemon';

    const uiLibPath =
      matchExistingLayer('ui-lib', ['ui-lib', 'design-system', 'ui']) ||
      matchDirectory(
        ['uilib', 'designsystem', 'components', 'ui'],
        ['Angular', 'Node.js'],
        backendResolved,
      ) ||
      '../ui-lib';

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
    if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
    let updatedCount = 0;
    const next = current.map((layer) => {
      const role = (layer.role ?? '').toLowerCase();
      const id = (layer.id ?? '').toLowerCase();
      let candidate = layer.path;
      if (role === 'orchestrator' || id === 'steuerer' || id === 'hub') {
        candidate = resolved.hub;
      } else if (role === 'frontend' || role === 'qa-browser' || id.includes('front')) {
        candidate = resolved.frontend;
      } else if (role === 'daemon' || id.includes('daemon') || id.includes('worker')) {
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
   * 1-Click Multi-Repo Hub-&-Spoke Preset:
   * - steuerer (Read-Only Hub Orchestrator) analyzes across all 4 repos & distributes targeted subtasks in parallel
   * - backend, daemon, ui-lib NEVER communicate directly with each other (canRequest: ["steuerer"])
   * - ONLY explicit exception: frontend <-> ui-lib (frontend canRequest: ["ui-lib", "steuerer"])
   */
  async applySteuererHubPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!(await this.confirmPresetOverwrite('Multi-Repo Hub-&-Spoke (Hub → 4 isolierte Repos)'))) return;
    const paths = await this.resolvePresetPaths(ws);
    if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
    const preset: LayerConfig[] = [
      {
        id: 'steuerer',
        name: 'Hub Orchestrator',
        role: 'orchestrator',
        agentProfile: 'architect',
        access: 'read-only',
        rolePrompt:
          'Du bist der zentrale Hub Orchestrator (Steuerer). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle 4 Repos (backend, frontend, daemon, ui-lib) und verteilst fokussierte Teilaufträge als JSON-Plan (irrelevante Repos mit skip=true markieren). Die 4 Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme: frontend ↔ ui-lib) — jede andere Cross-Repo-Abstimmung vermittelst ausschließlich du.',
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
        triggers: ['backend', 'frontend', 'daemon', 'ui-lib'],
        canRequest: ['backend', 'frontend', 'daemon', 'ui-lib'],
        requireApproval: false,
        autoBranchPrefix: '',
        maxHops: 6,
      },
      {
        id: 'backend',
        name: 'Backend',
        role: 'backend',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der isolierte Backend-API-Agent. Arbeite ausschließlich im Backend-Repository, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit frontend, daemon oder ui-lib — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.',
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
        name: 'Frontend',
        role: 'frontend',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der Frontend-Agent. Arbeite isoliert im Frontend-Repo, binde Backend-APIs typsicher an und halte dich strikt an das Design-System & CSS-Tokens. Einzige erlaubte direkte Repo-Kommunikation ist ui-lib (TARGET_LAYER: ui-lib); für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Hub Orchestrator (TARGET_LAYER: steuerer).',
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
        canRequest: ['ui-lib', 'steuerer'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      },
      {
        id: 'daemon',
        name: 'Service / Daemon',
        role: 'daemon',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der isolierte Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls stabil & getestet. Kommuniziere NIEMALS direkt mit backend, frontend oder ui-lib — melde Rückfragen oder API-Änderungsbedarf ausschließlich an TARGET_LAYER: steuerer.',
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
        id: 'ui-lib',
        name: 'UI Library',
        role: 'ui-lib',
        access: 'worktree-write',
        rolePrompt:
          'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün. Kommuniziere nicht direkt mit backend oder daemon — nutze bei Rückfragen TARGET_LAYER: steuerer.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'README.md',
        watchPatterns: ['src/', 'styles/', 'README.md'],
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
    this.toast.success('Multi-Repo Hub-&-Spoke Preset angewendet: steuerer → backend, frontend (↔ ui-lib), daemon, ui-lib.');
  }

  /**
   * 1-Click Direct Multi-Repo (4 Agents) Preset:
   * - backend  -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
   * - frontend -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["ui-lib"]
   * - ui-lib   -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
   * - daemon   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
   */
  async applyAntigravityNeonHydrogenPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!(await this.confirmPresetOverwrite('4 Agenten (Direkt: Backend → FE/Service)'))) return;
    const paths = await this.resolvePresetPaths(ws);
    if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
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
        name: 'Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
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
        canRequest: ['ui-lib'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'ui-lib',
        name: 'UI Library',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'README.md',
        watchPatterns: ['src/', 'styles/', 'README.md'],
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
        name: 'Service / Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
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
    this.toast.success('4-Agenten-Preset (Direkt: Backend → FE/Service) angewendet.');
  }

  /**
   * 1-Click Direct Multi-Repo + Browser QA (5 Agents) Preset:
   * - backend    -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
   * - frontend   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), triggers ["qa-browser"], canRequest ["ui-lib"]
   * - qa-browser -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggered by frontend, E2E Browser QA via MCP
   * - ui-lib     -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
   * - daemon     -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
   */
  async applyAntigravityWithBrowserQAPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!(await this.confirmPresetOverwrite('5 Agenten + Browser QA'))) return;
    const paths = await this.resolvePresetPaths(ws);
    if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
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
        name: 'Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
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
        canRequest: ['ui-lib'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'qa-browser',
        name: 'Browser QA-Agent',
        role: 'qa-browser',
        rolePrompt:
          'Du bist der autonome Browser QA-Test-Agent. Verifiziere die laufende Frontend-UI End-to-End mithilfe der Browser-MCP-Tools zenit_browser_navigate, zenit_browser_dom, zenit_browser_test und zenit_browser_console: navigiere relevante Routen, prüfe DOM-Struktur und Sichtbarkeit der neuen UI-Elemente, führe interaktive E2E-Testschritte aus und stelle sicher, dass zenit_browser_console keine Laufzeit- oder Netzwerkfehler meldet. Dokumentiere das Ergebnis als klaren PASS/FAIL-Bericht und melde bei reproduzierbaren UI-Fehlern STATUS: NEEDS_UPSTREAM an frontend.',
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
        id: 'ui-lib',
        name: 'UI Library',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: 'antigravity',
        model: 'gemini-4-neon',
        effort: 'high',
        retryModel: 'gemini-4-neon-xhigh',
        postHook: 'npm run build:lib',
        contractFile: 'README.md',
        watchPatterns: ['src/', 'styles/', 'README.md'],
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
        name: 'Service / Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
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
    this.toast.success('5-Agenten-Preset (inkl. Browser QA-Test-Agent) angewendet.');
  }

  /**
   * 1-Click Default Multi-Repo 4-Agent Workflow Preset (Workspace Default Provider):
   * - backend  -> triggers ["frontend", "daemon"] in TRUE PARALLEL on API/contract change (NO ui-lib!)
   * - frontend -> canRequest ["ui-lib", "backend"] (ONLY frontend depends on ui-lib!)
   * - daemon   -> canRequest ["backend"] (runs parallel with frontend, NO ui-lib!)
   * - ui-lib   -> requireApproval: true, isolated feature branch & worktree
   */
  async applyDefaultMultiRepoPreset(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    if (!(await this.confirmPresetOverwrite('4 Agenten (Workspace-Standard-Provider)'))) return;
    const paths = await this.resolvePresetPaths(ws);
    if (this.state.selectedWorkspaceIdResolved() !== ws.id) return;
    const preset: LayerConfig[] = [
      {
        id: 'backend',
        name: 'Backend',
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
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
        name: 'Frontend',
        role: 'frontend',
        rolePrompt:
          'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
        path: paths.frontend,
        provider: '',
        model: '',
        postHook: 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
        triggerOnlyOnContractChange: false,
        useWorktree: true,
        triggers: [],
        canRequest: ['ui-lib', 'backend'],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      },
      {
        id: 'daemon',
        name: 'Service / Daemon',
        role: 'daemon',
        rolePrompt:
          'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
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
        id: 'ui-lib',
        name: 'UI Library',
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
        path: paths.uiLib,
        provider: '',
        model: '',
        postHook: 'npm run build:lib',
        contractFile: 'README.md',
        watchPatterns: ['src/', 'styles/', 'README.md'],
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
    this.formTargetBranch = l.targetBranch ?? '';
    this.formAutoMergeWhenGreen = l.autoMergeWhenGreen !== false;
    this.formDeployMode = l.deployMode ?? '';
    this.formDeployEnvironment = l.deployEnvironment ?? 'dev';
    this.formDeployTarget = l.deployTarget ?? '';
    this.formDeployPreCommand = l.deployPreCommand ?? '';
    this.formDeployCommand = l.deployCommand ?? '';
    this.formDeployHealthCheckUrl = l.deployHealthCheckUrl ?? '';
    this.formDeployRollbackCommand = l.deployRollbackCommand ?? '';
    this.formDeployAfterMerge = Boolean(l.deployAfterMerge);
    this.formAutoDeploy = Boolean(l.autoDeploy);
    this.formAutoCleanupAfterDeploy = Boolean(l.autoCleanupAfterDeploy);
    this.formDeployProfiles.set((l.deployProfiles ?? []).map((p) => ({ ...p })));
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
      targetBranch: this.formTargetBranch.trim() || undefined,
      autoMergeWhenGreen: this.formAutoMergeWhenGreen,
      deployMode: this.formDeployMode || undefined,
      deployEnvironment:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci'
          ? this.formDeployEnvironment.trim() || 'dev'
          : undefined,
      deployTarget:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'webhook'
          ? this.formDeployTarget.trim() || undefined
          : undefined,
      deployPreCommand: this.formDeployMode === 'ssh' ? this.formDeployPreCommand.trim() || undefined : undefined,
      deployCommand: this.formDeployMode === 'ssh' ? this.formDeployCommand.trim() || undefined : undefined,
      deployHealthCheckUrl:
        this.formDeployMode === 'ssh' ? this.formDeployHealthCheckUrl.trim() || undefined : undefined,
      deployRollbackCommand:
        this.formDeployMode === 'ssh' ? this.formDeployRollbackCommand.trim() || undefined : undefined,
      deployAfterMerge: this.formDeployMode === 'ssh' ? this.formDeployAfterMerge : false,
      autoDeploy: this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci' ? this.formAutoDeploy : false,
      autoCleanupAfterDeploy:
        this.formDeployMode === 'ssh' || this.formDeployMode === 'gitlab-ci'
          ? this.formAutoCleanupAfterDeploy
          : false,
      deployProfiles:
        this.formDeployProfiles().length > 0
          ? this.formDeployProfiles().map((p) => ({
              ...p,
              environment: (p.environment ?? '').trim() || 'prod',
              targetBranch: (p.targetBranch ?? '').trim() || undefined,
              target: (p.target ?? '').trim() || undefined,
              command: (p.command ?? '').trim() || undefined,
            }))
          : undefined,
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

  async removeLayer(index: number): Promise<void> {
    const target = this.layers()[index];
    if (!target) return;
    const wsId = this.state.selectedWorkspaceIdResolved();
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Ebene „${target.name || target.id}“ löschen?`,
        body: `Die Layer-Konfiguration für „${target.id}“ (${target.path || '.'}) wird aus diesem Workspace entfernt und direkt gespeichert. Lokale Dateien und Repositories bleiben unverändert.`,
        confirmLabel: 'Ebene löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || this.state.selectedWorkspaceIdResolved() !== wsId) return;
    this.layers.update((list) =>
      list
        .filter((_, i) => i !== index)
        .map((layer) => ({
          ...layer,
          triggers: (layer.triggers ?? []).filter((id) => id !== target.id),
          canRequest: (layer.canRequest ?? []).filter((id) => id !== target.id),
          dependsOn: (layer.dependsOn ?? []).filter((id) => id !== target.id),
        })),
    );
    if (this.formId.trim() === target.id) {
      this.resetForm();
    } else {
      this.formDependsOn = this.formDependsOn.filter((id) => id !== target.id);
      this.formTriggers = this.splitCSV(this.formTriggers)
        .filter((id) => id !== target.id)
        .join(', ');
      this.formCanRequest = this.splitCSV(this.formCanRequest)
        .filter((id) => id !== target.id)
        .join(', ');
    }
    if (this.startLayer === target.id) {
      this.startLayer = this.layers()[0]?.id ?? '';
    }
    await this.saveLayers();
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
    this.formTargetBranch = '';
    this.formAutoMergeWhenGreen = true;
    this.formDeployMode = '';
    this.formDeployEnvironment = 'dev';
    this.formDeployTarget = '';
    this.formDeployPreCommand = '';
    this.formDeployCommand = '';
    this.formDeployHealthCheckUrl = '';
    this.formDeployRollbackCommand = '';
    this.formDeployAfterMerge = false;
    this.formAutoDeploy = false;
    this.formAutoCleanupAfterDeploy = false;
    this.formDeployProfiles.set([]);
    this.formMaxHops = 2;
  }

  async saveLayers(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.canSaveLayers(ws.id)) return;
    this.savingLayers.set(true);
    try {
      const res = await this.api.setLayers(ws.id, this.layers());
      if (this.state.selectedWorkspaceIdResolved() === ws.id) this.layers.set(res.layers ?? []);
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
