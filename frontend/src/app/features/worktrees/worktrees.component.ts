import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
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
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  Job,
  LayerConfig,
  ModelOption,
  ProviderStatus,
  WorktreeDiffSummary,
  WorktreeInfo,
  WorktreeListResponse,
  WorktreeMergeResult,
} from '../../core/models';

type WorktreeMergeStrategy = 'no-ff' | 'squash' | 'ff-only';

interface WorktreeDiffExtended extends WorktreeDiffSummary {
  baseBranch?: string;
  commitCount?: number;
}

interface WorktreeMergeResultExtended extends WorktreeMergeResult {
  strategy?: string;
  worktreeDeleted?: boolean;
  branchDeleted?: boolean;
  isConflict?: boolean;
  errorDetail?: string;
}

interface WorktreeMergeFormState {
  strategy: WorktreeMergeStrategy;
  deleteAfterMerge: boolean;
  deleteBranch: boolean;
}

interface WorktreePRResponse {
  pr?: {
    id?: string | number;
    number?: number;
    title?: string;
    url?: string;
    draft?: boolean;
    state?: string;
  };
  url?: string;
}

interface CreatedWorktreePR {
  worktreePath: string;
  branch: string;
  title: string;
  url: string;
  draft: boolean;
}

@Component({
  selector: 'app-worktrees',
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
    ZCheckbox,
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
    .wt-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 780px) {
      .wt-form-grid {
        grid-template-columns: repeat(3, minmax(0, 1fr));
      }
    }

    .wt-list {
      display: grid;
      gap: var(--space-3);
    }

    .wt-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .wt-card--main {
      border-left-color: var(--info);
    }

    .wt-card--managed {
      border-left-color: var(--accent);
    }

    .wt-card--dirty {
      border-left-color: var(--warning);
    }

    .wt-row-between {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .wt-path-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      min-width: 0;
    }

    .wt-path-text {
      flex: 1 1 200px;
      min-width: 0;
      word-break: break-all;
      color: var(--text-muted);
    }

    .wt-commit-line {
      margin: 0;
      color: var(--text-muted);
      word-break: break-word;
    }

    .wt-agent-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .wt-pr-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-sm);
    }

    .wt-pr-toggle {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
    }

    .wt-merge-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .wt-merge-controls {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .wt-actions-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .wt-remove-group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .wt-files-list {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .wt-wrap-pre {
      white-space: pre-wrap;
      word-break: break-word;
    }

    .wt-layer-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .wt-layer-select {
      min-width: 260px;
      flex: 0 1 360px;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Git Worktree Sandboxes"
        sub="Parallele, vollständig isolierte Git-Arbeitsverzeichnisse für KI-Agenten — ohne den Main-Branch zu verschmutzen"
      >
        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loading()"
            (click)="loadWorktrees()"
          >
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="pruning()"
            [disabled]="loading()"
            (click)="pruneWorktrees()"
          >
            <z-icon name="cleaning_services" size="sm" />
            Prune
          </button>
        }
      </z-page-header>

      @if (!state.selectedWorkspace()) {
        <z-empty-state title="Kein Projekt ausgewählt">
          Wähle links ein Projekt aus oder richte zuerst einen Workspace ein, um isolierte Git Worktrees für parallele Agenten-Läufe zu verwalten.
          <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
        </z-empty-state>
      } @else {
        @let ws = state.selectedWorkspace()!;

        <z-alert
          status="info"
          icon="account_tree"
          title="Isolierte Agenten-Sandboxes über Git Worktrees"
        >
          Jedes Worktree teilt sich die Git-Historie deines Repositories, besitzt aber ein eigenes Arbeitsverzeichnis und einen eigenen Branch (z.&nbsp;B. <span class="z-mono">agent/feature-auth</span>). So können mehrere KI-Agenten parallel entwickeln, du prüfst den Diff in Ruhe und mergst erst bei grünem Ergebnis in den Haupt-Branch.
        </z-alert>

        <!-- Multi-Repo Layer Selector & Metrics -->
        @if (workspaceLayers().length > 0) {
          <z-panel title="Ziel-Repository (Multi-Repo Layer)" headingLevel="2">
            <div class="wt-layer-bar">
              <div class="wt-layer-select">
                <z-field label="Repository / Layer auswählen" for="wt-layer-select">
                  <z-select size="sm">
                    <select
                      id="wt-layer-select"
                      name="layerId"
                      [ngModel]="selectedLayerId()"
                      (ngModelChange)="onLayerChange($event)"
                    >
                      <option value="">Workspace-Root ({{ ws.name }})</option>
                      @for (layer of workspaceLayers(); track layer.id) {
                        <option [value]="layer.id">
                          {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>
              @if (repoPath()) {
                <span class="mono-sm z-subtle">{{ repoPath() }}</span>
              }
            </div>
          </z-panel>
        }

        <z-metrics>
          <z-metric
            label="Worktrees gesamt"
            [value]="formatNumber(worktrees().length)"
            [sub]="selectedLayerLabel()"
          />
          <z-metric
            label="Zenit-verwaltete Sandboxes"
            [value]="formatNumber(managedCount())"
            sub="Isolierte Agent-Worktrees"
          />
          <z-metric
            label="Worktrees mit Änderungen"
            [value]="formatNumber(dirtyWorktreeCount())"
            [sub]="dirtyWorktreeCount() > 0 ? 'Diff prüfbar' : 'Alle sauber'"
          />
        </z-metrics>

        @if (errorMessage(); as err) {
          <z-alert status="danger" icon="error" title="Worktree-Fehler">
            {{ err }}
          </z-alert>
        }

        @if (launchedJob(); as launched) {
          <z-alert
            status="success"
            icon="rocket_launch"
            [title]="'Isolierter Agent im Worktree gestartet (' + launched.branch + ')'"
          >
            <div class="z-stack" style="gap: var(--space-2);">
              <span>
                Job <span class="z-mono">{{ launched.job.id }}</span> läuft auf
                <span class="z-mono">{{ launched.job.provider }}{{ launched.job.model ? ' · ' + launched.job.model : '' }}</span>
                im Pfad <span class="z-mono">{{ launched.worktreePath }}</span>.
              </span>
              <div class="z-cluster">
                <a zBtn="primary" size="sm" routerLink="/mission-control">
                  <z-icon name="terminal" size="sm" />
                  In Mission Control verfolgen
                </a>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="launchedJob.set(null)"
                >
                  Hinweis schließen
                </button>
              </div>
            </div>
          </z-alert>
        }

        @if (lastMergeResult(); as mergeRes) {
          <z-alert
            [status]="mergeRes.isConflict ? 'danger' : mergeRes.merged ? 'success' : 'warning'"
            [icon]="mergeRes.isConflict ? 'error' : mergeRes.merged ? 'merge' : 'warning'"
            [title]="
              mergeRes.isConflict
                ? 'Merge-Konflikt (HTTP 409) — Konflikt manuell lösen'
                : mergeRes.message || (mergeRes.merged ? 'Merge erfolgreich' : 'Merge-Hinweis')
            "
          >
            <div class="z-stack" style="gap: var(--space-2);">
              <div class="z-cluster">
                @if (mergeRes.sourceBranch || mergeRes.targetBranch) {
                  <z-badge status="info">{{ mergeRes.sourceBranch || '—' }} → {{ mergeRes.targetBranch || 'main' }}</z-badge>
                }
                @if (mergeRes.strategy) {
                  <z-badge status="neutral">Strategie: {{ mergeRes.strategy }}</z-badge>
                }
                @if (mergeRes.commitSha) {
                  <z-badge status="neutral">Commit {{ shortSha(mergeRes.commitSha) }}</z-badge>
                }
                @if (mergeRes.worktreeDeleted) {
                  <z-badge status="success">Worktree entfernt</z-badge>
                }
                @if (mergeRes.branchDeleted) {
                  <z-badge status="success">Branch gelöscht</z-badge>
                }
              </div>
              @if (mergeRes.errorDetail) {
                <p class="body-sm" style="margin: 0;">{{ mergeRes.errorDetail }}</p>
              }
              @if (mergeRes.output) {
                <pre class="ops-code-box mono-sm wt-wrap-pre">{{ mergeRes.output }}</pre>
              }
              <div class="z-cluster">
                @if (mergeRes.isConflict) {
                  <a zBtn="primary" size="sm" routerLink="/git-client">
                    <z-icon name="build" size="sm" />
                    Konflikt im Git Studio lösen
                  </a>
                }
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="lastMergeResult.set(null)"
                >
                  Ausblenden
                </button>
              </div>
            </div>
          </z-alert>
        }

        <!-- ================================================================= -->
        <!-- NEUES WORKTREE ANLEGEN                                            -->
        <!-- ================================================================= -->
        <z-panel title="Neues Worktree anlegen" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (effectiveBranchPreview()) {
              <z-badge status="info" [dot]="true">Branch: {{ effectiveBranchPreview() }}</z-badge>
            }
          </div>

          <div class="z-stack">
            <div class="wt-form-grid">
              <z-field
                label="Name / Slug"
                for="wt-create-name"
                hint="Wird als Sandbox-Ordnername genutzt (z. B. feature-auth)."
              >
                <input
                  zInput
                  id="wt-create-name"
                  name="createName"
                  [ngModel]="createName()"
                  (ngModelChange)="createName.set($event)"
                  placeholder="feature-auth"
                />
              </z-field>

              <z-field
                label="Branch (optional)"
                for="wt-create-branch"
                hint="Standard: agent/<name> — bei bestehendem Branch dessen Name."
              >
                <input
                  zInput
                  id="wt-create-branch"
                  name="createBranch"
                  [ngModel]="createBranch()"
                  (ngModelChange)="createBranch.set($event)"
                  [placeholder]="defaultBranchPlaceholder()"
                />
              </z-field>

              <z-field
                label="Base-Ref"
                for="wt-create-base"
                hint="Ausgangspunkt für den neuen Branch (Standard: HEAD)."
              >
                <input
                  zInput
                  id="wt-create-base"
                  name="createBaseRef"
                  [ngModel]="createBaseRef()"
                  (ngModelChange)="createBaseRef.set($event)"
                  [disabled]="createExisting()"
                  placeholder="HEAD"
                />
              </z-field>
            </div>

            <div class="wt-row-between">
              <z-checkbox
                [checked]="createExisting()"
                (checkedChange)="createExisting.set($event)"
              >
                Bestehenden Branch auschecken
              </z-checkbox>

              <button
                zBtn="primary"
                type="button"
                [loading]="creating()"
                [disabled]="!canCreateWorktree()"
                (click)="createWorktree()"
              >
                <z-icon name="add" size="sm" />
                Worktree anlegen
              </button>
            </div>
          </div>
        </z-panel>

        <!-- ================================================================= -->
        <!-- DIFF VIEWER PANEL (ON DEMAND)                                     -->
        <!-- ================================================================= -->
        @if (loadingDiff() || activeDiff()) {
          <z-panel title="Worktree Diff &amp; Änderungsübersicht" headingLevel="2">
            <div class="z-cluster" zPanelActions>
              @if (activeDiff(); as diff) {
                <z-badge status="info" [dot]="true">{{ diff.branch || 'Detached' }}</z-badge>
                @if (diff.baseBranch) {
                  <z-badge status="neutral">vs. {{ diff.baseBranch }}</z-badge>
                }
                @if (diff.commitCount) {
                  <z-badge status="info">{{ diff.commitCount }} Commit(s)</z-badge>
                }
                <z-badge status="neutral">{{ (diff.changedFiles ?? []).length }} Dateien</z-badge>
                @if (diff.truncated) {
                  <z-badge status="warning">Gekürzt</z-badge>
                }
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="copyText(diff.diff || diff.stat || '', 'Worktree-Diff')"
                >
                  <z-icon name="content_copy" size="sm" />
                  Diff kopieren
                </button>
              }
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                (click)="closeDiff()"
              >
                <z-icon name="close" size="sm" />
                Schließen
              </button>
            </div>

            @if (loadingDiff()) {
              <p class="body-sm z-muted" style="margin: 0;">Lade Git-Diff für Worktree…</p>
            } @else if (activeDiff(); as diff) {
              <div class="z-stack">
                <span class="mono-sm z-subtle">{{ diff.path }}</span>

                @if ((diff.changedFiles ?? []).length > 0) {
                  <div class="z-stack" style="gap: var(--space-1);">
                    <span class="title-sm">Geänderte Dateien ({{ diff.changedFiles.length }})</span>
                    <div class="wt-files-list">
                      @for (file of diff.changedFiles; track file) {
                        <z-badge status="neutral">{{ file }}</z-badge>
                      }
                    </div>
                  </div>
                } @else {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine uncommitteten oder abweichenden Dateien gefunden.
                  </p>
                }

                @if (diff.stat) {
                  <div class="z-stack" style="gap: var(--space-1);">
                    <span class="title-sm">Diff-Statistik</span>
                    <pre class="ops-code-box mono-sm">{{ diff.stat }}</pre>
                  </div>
                }

                @if (diff.diff) {
                  <div class="z-stack" style="gap: var(--space-1);">
                    <span class="title-sm">Vollständiger Diff</span>
                    <pre class="ops-code-box mono-sm">{{ diff.diff }}</pre>
                  </div>
                }
              </div>
            }
          </z-panel>
        }

        <!-- ================================================================= -->
        <!-- WORKTREE-LISTE                                                    -->
        <!-- ================================================================= -->
        <z-panel title="Aktive Git Worktrees" headingLevel="2">
          <div class="z-cluster" zPanelActions>
            @if (repoPath()) {
              <span class="mono-sm z-subtle">{{ repoPath() }}</span>
            }
            <z-badge status="neutral">{{ worktrees().length }} Einträge</z-badge>
          </div>

          @if (loading() && worktrees().length === 0) {
            <p class="body-sm z-muted" style="margin: 0;">Lade Git Worktrees für {{ ws.name }}…</p>
          } @else if (worktrees().length === 0) {
            <z-empty-state title="Keine Worktrees gefunden">
              Für dieses Repository wurden keine Git Worktrees gemeldet. Prüfe, ob das Verzeichnis ein Git-Repository ist, oder lege oben dein erstes Sandbox-Worktree an.
            </z-empty-state>
          } @else {
            <div class="wt-list">
              @for (wt of worktrees(); track wt.path) {
                @let agentOpen = agentFormPath() === wt.path;
                @let prOpen = prFormPath() === wt.path;
                @let createdPr = createdPrs()[wt.path];
                @let dirty = wt.dirtyCount > 0 || wt.untracked > 0;
                @let mergeCfg = getMergeConfig(wt.path);
                <article
                  class="wt-card"
                  [class.wt-card--main]="wt.isMain"
                  [class.wt-card--managed]="wt.isManaged && !wt.isMain"
                  [class.wt-card--dirty]="dirty && !wt.isMain"
                >
                  <!-- Header: Branch, SHA & Status Badges -->
                  <div class="wt-row-between">
                    <div class="z-cluster">
                      <z-icon name="account_tree" size="sm" />
                      <span class="title-sm z-mono">
                        {{ wt.branch || '(Detached HEAD)' }}
                      </span>
                      @if (wt.headSha) {
                        <z-badge status="neutral">{{ shortSha(wt.headSha) }}</z-badge>
                      }
                    </div>

                    <div class="z-cluster">
                      @if (wt.isMain) {
                        <z-badge status="info" [dot]="true">Main</z-badge>
                      }
                      @if (wt.isManaged) {
                        <z-badge status="success" [dot]="true">Managed</z-badge>
                      }
                      @if (wt.isDetached) {
                        <z-badge status="warning">Detached</z-badge>
                      }
                      @if (wt.locked) {
                        <z-badge status="warning">Gesperrt</z-badge>
                      }
                      @if (wt.prunable) {
                        <z-badge status="danger">Prunable</z-badge>
                      }

                      @if (wt.dirtyCount > 0) {
                        <z-badge status="warning" [dot]="true">
                          {{ wt.dirtyCount }} geändert
                        </z-badge>
                      }
                      @if (wt.untracked > 0) {
                        <z-badge status="neutral">
                          {{ wt.untracked }} untracked
                        </z-badge>
                      }
                      @if (wt.dirtyCount === 0 && wt.untracked === 0) {
                        <z-badge status="success">Sauber</z-badge>
                      }

                      @if (wt.ahead > 0) {
                        <z-badge status="info">↑ {{ wt.ahead }} voraus</z-badge>
                      }
                      @if (wt.behind > 0) {
                        <z-badge status="warning">↓ {{ wt.behind }} zurück</z-badge>
                      }
                    </div>
                  </div>

                  <!-- Path & Last Commit -->
                  <div class="wt-path-row">
                    <span class="mono-sm wt-path-text">{{ wt.path }}</span>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="copyText(wt.path, 'Worktree-Pfad')"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Pfad kopieren
                    </button>
                  </div>

                  @if (wt.lastCommitMsg || wt.updatedAt) {
                    <div class="wt-row-between">
                      @if (wt.lastCommitMsg) {
                        <p class="body-sm wt-commit-line">
                          <span class="z-subtle">Letzter Commit:</span> {{ wt.lastCommitMsg }}
                        </p>
                      }
                      @if (wt.updatedAt) {
                        <span class="caption z-muted">{{ formatTimestamp(wt.updatedAt) }}</span>
                      }
                    </div>
                  }

                  <!-- Inline Agent Launcher -->
                  @if (agentOpen) {
                    <div class="wt-agent-box">
                      <div class="wt-row-between">
                        <span class="title-sm">
                          Isolierten Agenten in <span class="z-mono">{{ wt.branch || wt.path }}</span> starten
                        </span>
                        <button
                          zBtn="ghost"
                          size="sm"
                          [iconOnly]="true"
                          type="button"
                          title="Agenten-Formular schließen"
                          aria-label="Agenten-Formular schließen"
                          (click)="closeAgentForm()"
                        >
                          <z-icon name="close" size="sm" />
                        </button>
                      </div>

                      <z-field
                        label="Aufgabe / Prompt für den Agenten"
                        [for]="'wt-prompt-' + wt.id"
                        hint="Der Agent arbeitet ausschließlich in diesem Worktree-Verzeichnis und auf diesem Branch."
                      >
                        <textarea
                          zInput
                          [id]="'wt-prompt-' + wt.id"
                          rows="3"
                          [ngModel]="agentPrompt()"
                          (ngModelChange)="agentPrompt.set($event)"
                          placeholder="z. B. Implementiere OAuth2-Login inkl. Unit-Tests und prüfe den Build."
                        ></textarea>
                      </z-field>

                      <div class="ops-form-row">
                        <z-field label="Provider (optional)" [for]="'wt-prov-' + wt.id">
                          <z-select size="sm">
                            <select
                              [id]="'wt-prov-' + wt.id"
                              [ngModel]="agentProvider()"
                              (ngModelChange)="onAgentProviderChange($event)"
                            >
                              <option value="">Workspace-Standard ({{ ws.defaultProvider || state.activeProvider() }})</option>
                              @for (prov of availableProviders(); track prov.id) {
                                <option [value]="prov.id">
                                  {{ prov.name }}{{ prov.found ? '' : ' (nicht gefunden)' }}
                                </option>
                              }
                            </select>
                          </z-select>
                        </z-field>

                        <z-field label="Modell (optional)" [for]="'wt-model-' + wt.id">
                          <z-select size="sm">
                            <select
                              [id]="'wt-model-' + wt.id"
                              [ngModel]="agentModel()"
                              (ngModelChange)="agentModel.set($event)"
                            >
                              <option value="">Provider-Standardmodell</option>
                              @for (m of activeAgentModels(); track m.id) {
                                <option [value]="m.id">{{ m.label }}</option>
                              }
                            </select>
                          </z-select>
                        </z-field>

                        <z-field label="Effort (optional)" [for]="'wt-effort-' + wt.id">
                          <z-select size="sm">
                            <select
                              [id]="'wt-effort-' + wt.id"
                              [ngModel]="agentEffort()"
                              (ngModelChange)="agentEffort.set($event)"
                            >
                              <option value="">Standard</option>
                              <option value="low">Low (schnell)</option>
                              <option value="medium">Medium</option>
                              <option value="high">High (gründlich)</option>
                            </select>
                          </z-select>
                        </z-field>
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="launchingAgentPath() === wt.path"
                          [disabled]="!agentPrompt().trim()"
                          (click)="launchAgent(wt)"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Agent im Worktree starten
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="closeAgentForm()"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </div>
                  }

                  <!-- Inline PR / MR Created Banner -->
                  @if (createdPr) {
                    <z-alert
                      status="success"
                      icon="merge_type"
                      [title]="createdPr.draft ? 'Draft PR / MR erstellt' : 'PR / MR erstellt'"
                    >
                      <div class="wt-row-between">
                        <span class="body-sm">{{ createdPr.title }}</span>
                        <div class="z-cluster">
                          @if (createdPr.url) {
                            <a
                              zBtn="secondary"
                              size="sm"
                              [href]="createdPr.url"
                              target="_blank"
                              rel="noopener noreferrer"
                            >
                              <z-icon name="open_in_new" size="sm" />
                              PR / MR öffnen
                            </a>
                          }
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="dismissCreatedPr(wt.path)"
                          >
                            Ausblenden
                          </button>
                        </div>
                      </div>
                    </z-alert>
                  }

                  <!-- Inline PR / MR Creation Panel -->
                  @if (prOpen && !wt.isMain) {
                    <div class="wt-pr-box">
                      <div class="wt-row-between">
                        <span class="title-sm">
                          PR / MR für <span class="z-mono">{{ wt.branch || wt.path }}</span> erstellen
                        </span>
                        <button
                          zBtn="ghost"
                          size="sm"
                          [iconOnly]="true"
                          type="button"
                          title="PR-Formular schließen"
                          aria-label="PR-Formular schließen"
                          (click)="closePrForm()"
                        >
                          <z-icon name="close" size="sm" />
                        </button>
                      </div>

                      <z-field label="Titel" [for]="'wt-pr-title-' + wt.id">
                        <input
                          zInput
                          [id]="'wt-pr-title-' + wt.id"
                          type="text"
                          [ngModel]="prTitle()"
                          (ngModelChange)="prTitle.set($event)"
                          placeholder="z. B. feat: OAuth2-Login implementieren"
                        />
                      </z-field>

                      <z-field label="Beschreibung (optional)" [for]="'wt-pr-body-' + wt.id">
                        <textarea
                          zInput
                          [id]="'wt-pr-body-' + wt.id"
                          rows="3"
                          [ngModel]="prBody()"
                          (ngModelChange)="prBody.set($event)"
                          placeholder="Zusammenfassung der Änderungen, Tests oder Hinweise für das Review…"
                        ></textarea>
                      </z-field>

                      <div class="wt-pr-toggle">
                        <z-toggle
                          [checked]="prDraft()"
                          (checkedChange)="prDraft.set($event)"
                          ariaLabel="Als Draft erstellen"
                        />
                        <span class="body-sm">Als Draft</span>
                      </div>

                      @if (prError()) {
                        <z-alert status="danger" icon="error" title="PR / MR fehlgeschlagen">
                          {{ prError() }}
                        </z-alert>
                      }

                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="button"
                          [loading]="creatingPrPath() === wt.path"
                          [disabled]="!prTitle().trim() || creatingPrPath() === wt.path"
                          (click)="createWorktreePr(wt)"
                        >
                          <z-icon name="merge_type" size="sm" />
                          PR / MR erstellen
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="closePrForm()"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </div>
                  }

                  <!-- Merge Options Bar (non-main branches) -->
                  @if (!wt.isMain && !wt.isDetached && wt.branch) {
                    <div class="wt-merge-bar">
                      <div class="wt-merge-controls">
                        <z-select size="sm">
                          <select
                            [attr.aria-label]="'Merge-Strategie für ' + wt.branch"
                            [ngModel]="mergeCfg.strategy"
                            (ngModelChange)="setMergeStrategy(wt.path, $event)"
                          >
                            <option value="no-ff">Merge-Commit (--no-ff)</option>
                            <option value="squash">Squash (--squash)</option>
                            <option value="ff-only">Fast-Forward (--ff-only)</option>
                          </select>
                        </z-select>

                        <z-checkbox
                          [checked]="mergeCfg.deleteAfterMerge"
                          (checkedChange)="setMergeDeleteAfter(wt.path, $event)"
                        >
                          <span class="caption">Worktree danach entfernen</span>
                        </z-checkbox>

                        <z-checkbox
                          [checked]="mergeCfg.deleteBranch"
                          (checkedChange)="setMergeDeleteBranch(wt.path, $event)"
                        >
                          <span class="caption">Branch danach löschen</span>
                        </z-checkbox>
                      </div>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="mergingBranch() === wt.branch"
                        (click)="mergeWorktree(wt)"
                      >
                        <z-icon name="merge" size="sm" />
                        In Main mergen
                      </button>
                    </div>
                  }

                  <!-- Action Bar -->
                  <div class="wt-actions-bar">
                    <div class="z-cluster">
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="loadingDiffPath() === wt.path"
                        (click)="openDiff(wt)"
                      >
                        <z-icon name="difference" size="sm" />
                        Diff ansehen
                      </button>

                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        (click)="toggleAgentForm(wt)"
                      >
                        <z-icon name="smart_toy" size="sm" />
                        {{ agentOpen ? 'Agent-Formular schließen' : 'Agent starten' }}
                      </button>

                      @if (!wt.isMain) {
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [disabled]="wt.isDetached || !wt.branch"
                          (click)="togglePrForm(wt)"
                        >
                          <z-icon name="merge_type" size="sm" />
                          {{ prOpen ? 'PR-Formular schließen' : 'PR / MR erstellen' }}
                        </button>

                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="lockingPath() === wt.path"
                          [disabled]="lockingPath() !== '' && lockingPath() !== wt.path"
                          (click)="toggleWorktreeLock(wt)"
                        >
                          <z-icon [name]="wt.locked ? 'lock_open' : 'lock'" size="sm" />
                          {{ wt.locked ? 'Entsperren' : 'Sperren' }}
                        </button>
                      }
                    </div>

                    <div class="wt-remove-group">
                      @if (!wt.isMain) {
                        <z-checkbox
                          [checked]="isForceRemove(wt.path)"
                          (checkedChange)="setForceRemove(wt.path, $event)"
                        >
                          <span class="caption">Force</span>
                        </z-checkbox>

                        @if (!wt.isDetached && wt.branch) {
                          <z-checkbox
                            [checked]="isRemoveDeleteBranch(wt.path)"
                            (checkedChange)="setRemoveDeleteBranch(wt.path, $event)"
                          >
                            <span class="caption">Branch löschen</span>
                          </z-checkbox>
                        }
                      }

                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [disabled]="wt.isMain || removingPath() === wt.path"
                        [loading]="removingPath() === wt.path"
                        (click)="removeWorktree(wt)"
                      >
                        <z-icon name="delete" size="sm" />
                        Entfernen
                      </button>
                    </div>
                  </div>
                </article>
              }
            </div>
          }
        </z-panel>
      }
    </div>
  `,
})
export class WorktreesComponent {
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  readonly state = inject(WorkstationStateService);

  // State signals
  readonly loading = signal(false);
  readonly pruning = signal(false);
  readonly creating = signal(false);
  readonly errorMessage = signal('');

  readonly selectedLayerId = signal('');
  readonly listResponse = signal<WorktreeListResponse | null>(null);

  // Create form signals
  readonly createName = signal('');
  readonly createBranch = signal('');
  readonly createBaseRef = signal('HEAD');
  readonly createExisting = signal(false);

  // Diff viewer state
  readonly loadingDiff = signal(false);
  readonly loadingDiffPath = signal('');
  readonly activeDiff = signal<WorktreeDiffExtended | null>(null);

  // Per-worktree actions state
  readonly mergingBranch = signal('');
  readonly lastMergeResult = signal<WorktreeMergeResultExtended | null>(null);
  readonly mergeConfigMap = signal<Record<string, WorktreeMergeFormState>>({});
  readonly lockingPath = signal('');
  readonly removingPath = signal('');
  readonly forceRemoveMap = signal<Record<string, boolean>>({});
  readonly removeDeleteBranchMap = signal<Record<string, boolean>>({});

  // Inline agent launcher state
  readonly agentFormPath = signal('');
  readonly agentPrompt = signal('');
  readonly agentProvider = signal('');
  readonly agentModel = signal('');
  readonly agentEffort = signal('');
  readonly launchingAgentPath = signal('');
  readonly launchedJob = signal<{ job: Job; worktreePath: string; branch: string } | null>(null);

  // Inline PR / MR creation state
  readonly prFormPath = signal('');
  readonly prTitle = signal('');
  readonly prBody = signal('');
  readonly prDraft = signal(false);
  readonly creatingPrPath = signal('');
  readonly prError = signal('');
  readonly createdPrs = signal<Record<string, CreatedWorktreePR>>({});

  private lastWorkspaceId = '';
  private loadEpoch = 0;
  private readonly numberFmt = new Intl.NumberFormat('de-DE');

  // Computed signals
  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  readonly worktrees = computed<WorktreeInfo[]>(() => this.listResponse()?.worktrees ?? []);
  readonly repoPath = computed<string>(() => this.listResponse()?.repoPath ?? '');
  readonly managedCount = computed<number>(() => this.listResponse()?.managedCount ?? 0);
  readonly dirtyWorktreeCount = computed<number>(() => this.listResponse()?.dirtyCount ?? 0);

  readonly selectedLayerLabel = computed<string>(() => {
    const id = this.selectedLayerId();
    if (!id) return 'Workspace-Root';
    const layer = this.workspaceLayers().find((l) => l.id === id);
    return layer ? `Layer: ${layer.name}` : id;
  });

  readonly defaultBranchPlaceholder = computed<string>(() => {
    const slug = this.slugify(this.createName());
    return slug ? `agent/${slug}` : 'agent/feature-auth';
  });

  readonly effectiveBranchPreview = computed<string>(() => {
    const custom = this.createBranch().trim();
    if (custom) return custom;
    const slug = this.slugify(this.createName());
    return slug ? `agent/${slug}` : '';
  });

  readonly canCreateWorktree = computed<boolean>(() => {
    if (this.creating()) return false;
    return this.createName().trim().length > 0;
  });

  readonly availableProviders = computed<ProviderStatus[]>(() => this.state.providers());

  readonly activeAgentModels = computed<ModelOption[]>(() => {
    const selectedProv =
      this.agentProvider() ||
      this.state.selectedWorkspace()?.defaultProvider ||
      this.state.activeProvider();
    const match = this.state.providers().find((p) => p.id === selectedProv);
    return match?.models ?? [];
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;

      untracked(() => {
        this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
        this.listResponse.set(null);
        this.errorMessage.set('');
        this.activeDiff.set(null);
        this.lastMergeResult.set(null);
        this.launchedJob.set(null);
        this.agentFormPath.set('');
        this.agentPrompt.set('');
        this.agentEffort.set('');
        this.prFormPath.set('');
        this.prTitle.set('');
        this.prBody.set('');
        this.prDraft.set(false);
        this.prError.set('');
        this.createdPrs.set({});
        this.mergeConfigMap.set({});
        this.forceRemoveMap.set({});
        this.removeDeleteBranchMap.set({});

        if (ws) {
          void this.loadWorktrees();
        }
      });
    });
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.activeDiff.set(null);
    this.lastMergeResult.set(null);
    this.agentFormPath.set('');
    this.closePrForm();
    this.createdPrs.set({});
    void this.loadWorktrees();
  }

  async loadWorktrees(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const epoch = ++this.loadEpoch;
    this.loading.set(true);
    this.errorMessage.set('');

    try {
      const res = await this.api.listWorktrees(ws.id, this.selectedLayerId());
      if (epoch !== this.loadEpoch) return;
      this.listResponse.set(res);
    } catch (err: unknown) {
      if (epoch !== this.loadEpoch) return;
      const msg = this.extractError(err, 'Worktrees konnten nicht geladen werden.');
      this.errorMessage.set(msg);
      this.toast.error(msg);
    } finally {
      if (epoch === this.loadEpoch) {
        this.loading.set(false);
      }
    }
  }

  async createWorktree(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.createName().trim();
    if (!ws || !name) return;

    this.creating.set(true);
    this.errorMessage.set('');

    const branch = this.createBranch().trim();
    const baseRef = this.createBaseRef().trim();

    try {
      const res = await this.api.createWorktree(ws.id, {
        name,
        branch: branch || undefined,
        baseRef: this.createExisting() ? undefined : baseRef || 'HEAD',
        existing: this.createExisting(),
        layerId: this.selectedLayerId() || undefined,
      });
      this.toast.success(`Worktree „${res.worktree.branch || name}“ angelegt.`);
      this.createName.set('');
      this.createBranch.set('');
      this.createBaseRef.set('HEAD');
      this.createExisting.set(false);
      await this.loadWorktrees();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Worktree konnte nicht erstellt werden.');
      this.errorMessage.set(msg);
      this.toast.error(msg);
    } finally {
      this.creating.set(false);
    }
  }

  async pruneWorktrees(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.pruning.set(true);
    try {
      const res = await this.api.pruneWorktrees(ws.id, this.selectedLayerId());
      const detail = res.output?.trim();
      this.toast.success(detail ? `Prune ausgeführt: ${detail}` : 'Verwaiste Worktree-Verweise bereinigt.');
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Worktree-Prune fehlgeschlagen.'));
    } finally {
      this.pruning.set(false);
    }
  }

  async openDiff(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.loadingDiff.set(true);
    this.loadingDiffPath.set(wt.path);
    try {
      const params = new URLSearchParams({ path: wt.path });
      const layerId = this.selectedLayerId().trim();
      if (layerId) {
        params.set('layerId', layerId);
      }
      const diff = await firstValueFrom(
        this.http.get<WorktreeDiffExtended>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/diff?${params.toString()}`,
        ),
      );
      this.activeDiff.set(diff);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Worktree-Diff konnte nicht geladen werden.'));
    } finally {
      this.loadingDiff.set(false);
      this.loadingDiffPath.set('');
    }
  }

  closeDiff(): void {
    this.activeDiff.set(null);
  }

  toggleAgentForm(wt: WorktreeInfo): void {
    if (this.agentFormPath() === wt.path) {
      this.closeAgentForm();
      return;
    }
    this.agentFormPath.set(wt.path);
    this.agentPrompt.set('');
  }

  closeAgentForm(): void {
    this.agentFormPath.set('');
    this.agentPrompt.set('');
  }

  togglePrForm(wt: WorktreeInfo): void {
    if (this.prFormPath() === wt.path) {
      this.closePrForm();
      return;
    }
    this.prFormPath.set(wt.path);
    this.prTitle.set((wt.lastCommitMsg || wt.branch || '').trim());
    this.prBody.set('');
    this.prDraft.set(false);
    this.prError.set('');
  }

  closePrForm(): void {
    this.prFormPath.set('');
    this.prTitle.set('');
    this.prBody.set('');
    this.prDraft.set(false);
    this.prError.set('');
  }

  dismissCreatedPr(path: string): void {
    this.createdPrs.update((prev) => {
      const next = { ...prev };
      delete next[path];
      return next;
    });
  }

  async createWorktreePr(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const title = this.prTitle().trim();
    if (!ws || wt.isMain || !title || this.creatingPrPath()) return;

    this.creatingPrPath.set(wt.path);
    this.prError.set('');
    try {
      const res = await firstValueFrom(
        this.http.post<WorktreePRResponse>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/pr`,
          {
            worktreePath: wt.path,
            layerId: this.selectedLayerId().trim() || undefined,
            title,
            body: this.prBody().trim(),
            draft: this.prDraft(),
          },
        ),
      );
      const url = (res.url || res.pr?.url || '').trim();
      const created: CreatedWorktreePR = {
        worktreePath: wt.path,
        branch: wt.branch || wt.path,
        title: (res.pr?.title || title).trim(),
        url,
        draft: res.pr?.draft ?? this.prDraft(),
      };
      this.createdPrs.update((prev) => ({ ...prev, [wt.path]: created }));
      this.toast.success(
        created.draft
          ? `Draft PR / MR „${created.title}“ erstellt.`
          : `PR / MR „${created.title}“ erstellt.`,
      );
      this.closePrForm();
    } catch (err: unknown) {
      const msg = this.extractError(err, 'PR / MR konnte nicht erstellt werden.');
      this.prError.set(msg);
      this.toast.error(msg);
    } finally {
      this.creatingPrPath.set('');
    }
  }

  onAgentProviderChange(providerId: string): void {
    this.agentProvider.set(providerId);
    this.agentModel.set('');
  }

  async launchAgent(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const prompt = this.agentPrompt().trim();
    if (!ws || !prompt) return;

    this.launchingAgentPath.set(wt.path);
    try {
      const res = await firstValueFrom(
        this.http.post<{ job: Job; worktreePath?: string; branch?: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/launch-agent`,
          {
            worktreePath: wt.path,
            branch: wt.branch,
            prompt,
            provider: this.agentProvider().trim() || undefined,
            model: this.agentModel().trim() || undefined,
            effort: this.agentEffort().trim() || undefined,
            layerId: this.selectedLayerId().trim() || undefined,
          },
        ),
      );
      this.launchedJob.set({
        job: res.job,
        worktreePath: wt.path,
        branch: wt.branch || 'Detached HEAD',
      });
      this.toast.success(`Agent-Job ${res.job.id} im Worktree gestartet.`);
      this.closeAgentForm();
      void this.state.refreshWorkspaces();
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Agent konnte im Worktree nicht gestartet werden.'));
    } finally {
      this.launchingAgentPath.set('');
    }
  }

  getMergeConfig(path: string): WorktreeMergeFormState {
    return (
      this.mergeConfigMap()[path] ?? {
        strategy: 'no-ff',
        deleteAfterMerge: false,
        deleteBranch: false,
      }
    );
  }

  setMergeStrategy(path: string, strategy: WorktreeMergeStrategy): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, strategy },
    }));
  }

  setMergeDeleteAfter(path: string, deleteAfterMerge: boolean): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, deleteAfterMerge },
    }));
  }

  setMergeDeleteBranch(path: string, deleteBranch: boolean): void {
    const prev = this.getMergeConfig(path);
    this.mergeConfigMap.update((map) => ({
      ...map,
      [path]: { ...prev, deleteBranch },
    }));
  }

  async mergeWorktree(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain || !wt.branch) return;

    const cfg = this.getMergeConfig(wt.path);
    this.mergingBranch.set(wt.branch);
    try {
      const res = await firstValueFrom(
        this.http.post<WorktreeMergeResultExtended>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/merge`,
          {
            branch: wt.branch,
            layerId: this.selectedLayerId().trim() || undefined,
            strategy: cfg.strategy,
            deleteAfterMerge: cfg.deleteAfterMerge,
            deleteBranch: cfg.deleteBranch,
          },
        ),
      );
      this.lastMergeResult.set(res);
      if (res.merged) {
        if (res.worktreeDeleted && this.activeDiff()?.path === wt.path) {
          this.activeDiff.set(null);
        }
        this.toast.success(res.message || `Branch „${res.sourceBranch}“ in „${res.targetBranch}“ gemergt.`);
      } else {
        this.toast.warning(res.message || 'Merge konnte nicht automatisch abgeschlossen werden.');
      }
      await this.loadWorktrees();
    } catch (err: unknown) {
      const conflictInfo = this.extractMergeConflict(err, wt.branch, cfg.strategy);
      if (conflictInfo) {
        this.lastMergeResult.set(conflictInfo);
        this.toast.error(
          conflictInfo.errorDetail || `Merge-Konflikt beim Mergen von „${wt.branch}“.`,
        );
      } else {
        this.toast.error(this.extractError(err, `Merge für Branch „${wt.branch}“ fehlgeschlagen.`));
      }
      await this.loadWorktrees();
    } finally {
      this.mergingBranch.set('');
    }
  }

  async toggleWorktreeLock(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain) return;

    const action = wt.locked ? 'unlock' : 'lock';
    this.lockingPath.set(wt.path);
    try {
      const payload = wt.locked
        ? {
            path: wt.path,
            layerId: this.selectedLayerId().trim() || undefined,
          }
        : {
            path: wt.path,
            reason: 'In Zenit Ops gesperrt',
            layerId: this.selectedLayerId().trim() || undefined,
          };

      await firstValueFrom(
        this.http.post<{ locked: boolean; path: string }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/${action}`,
          payload,
        ),
      );
      this.toast.success(
        wt.locked
          ? `Worktree „${wt.branch || wt.path}“ entsperrt.`
          : `Worktree „${wt.branch || wt.path}“ gesperrt.`,
      );
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(
          err,
          wt.locked ? 'Worktree konnte nicht entsperrt werden.' : 'Worktree konnte nicht gesperrt werden.',
        ),
      );
    } finally {
      this.lockingPath.set('');
    }
  }

  isForceRemove(path: string): boolean {
    return !!this.forceRemoveMap()[path];
  }

  setForceRemove(path: string, checked: boolean): void {
    this.forceRemoveMap.update((prev) => ({ ...prev, [path]: checked }));
  }

  isRemoveDeleteBranch(path: string): boolean {
    return !!this.removeDeleteBranchMap()[path];
  }

  setRemoveDeleteBranch(path: string, checked: boolean): void {
    this.removeDeleteBranchMap.update((prev) => ({ ...prev, [path]: checked }));
  }

  async removeWorktree(wt: WorktreeInfo): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || wt.isMain) return;

    const force = this.isForceRemove(wt.path);
    const deleteBranch = !wt.isDetached && Boolean(wt.branch) && this.isRemoveDeleteBranch(wt.path);
    if (force || deleteBranch) {
      const consequences = [
        force ? 'Uncommittete Änderungen im Worktree gehen verloren (Force).' : '',
        deleteBranch ? `Der Branch „${wt.branch}“ wird gelöscht.` : '',
      ].filter(Boolean);
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Worktree „${wt.branch || wt.path}“ entfernen?`,
          body: `Verzeichnis ${wt.path} wird entfernt. ${consequences.join(' ')} Das lässt sich nicht rückgängig machen.`,
          confirmLabel: 'Entfernen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed) return;
    }
    this.removingPath.set(wt.path);
    try {
      const res = await firstValueFrom(
        this.http.post<{ removed: string; branchDeleted?: boolean }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/worktrees/remove`,
          {
            path: wt.path,
            force,
            deleteBranch,
            layerId: this.selectedLayerId().trim() || undefined,
          },
        ),
      );
      if (this.activeDiff()?.path === wt.path) {
        this.activeDiff.set(null);
      }
      if (this.agentFormPath() === wt.path) {
        this.closeAgentForm();
      }
      if (this.prFormPath() === wt.path) {
        this.closePrForm();
      }
      this.dismissCreatedPr(wt.path);
      this.toast.success(
        res.branchDeleted
          ? `Worktree „${wt.branch || wt.path}“ inklusive Branch entfernt.`
          : `Worktree „${wt.branch || wt.path}“ entfernt.`,
      );
      await this.loadWorktrees();
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(
          err,
          'Worktree konnte nicht entfernt werden (bei ungespeicherten Änderungen ggf. Force aktivieren).',
        ),
      );
    } finally {
      this.removingPath.set('');
    }
  }

  shortSha(sha?: string): string {
    if (!sha) return '—';
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  formatNumber(value: number): string {
    return this.numberFmt.format(Number.isFinite(value) ? value : 0);
  }

  formatTimestamp(iso?: string): string {
    if (!iso) return '—';
    const dt = new Date(iso);
    if (Number.isNaN(dt.getTime())) return iso;
    return dt.toLocaleString('de-DE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  async copyText(text: string, label: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Konnte nicht in die Zwischenablage kopieren.');
    }
  }

  private slugify(raw: string): string {
    return raw
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9/_-]+/g, '-')
      .replace(/^-+|-+$/g, '');
  }

  private extractMergeConflict(
    err: unknown,
    fallbackBranch: string,
    strategy: WorktreeMergeStrategy,
  ): WorktreeMergeResultExtended | null {
    if (!(err instanceof HttpErrorResponse)) return null;
    const body = err.error;
    const isRecord = typeof body === 'object' && body !== null;
    const record = isRecord ? (body as Record<string, unknown>) : null;
    const resultObj =
      record && typeof record['result'] === 'object' && record['result'] !== null
        ? (record['result'] as Partial<WorktreeMergeResultExtended>)
        : null;
    const rawErr =
      record && typeof record['error'] === 'string'
        ? record['error'].trim()
        : typeof body === 'string'
          ? body.trim()
          : '';
    const isConflict =
      err.status === 409 ||
      rawErr.toLowerCase().includes('konflikt') ||
      rawErr.toLowerCase().includes('conflict');

    if (!isConflict && !resultObj) return null;

    return {
      merged: false,
      sourceBranch: resultObj?.sourceBranch || fallbackBranch,
      targetBranch: resultObj?.targetBranch || 'main',
      strategy: resultObj?.strategy || strategy,
      commitSha: resultObj?.commitSha,
      output: resultObj?.output || '',
      message: resultObj?.message || rawErr || 'Merge-Konflikt erkannt.',
      isConflict,
      errorDetail: rawErr || resultObj?.message || undefined,
    };
  }

  private extractError(err: unknown, fallback: string): string {
    if (typeof err === 'object' && err !== null) {
      const record = err as Record<string, unknown>;
      const nested = record['error'];
      if (typeof nested === 'object' && nested !== null) {
        const msg =
          (nested as Record<string, unknown>)['error'] ??
          (nested as Record<string, unknown>)['message'];
        if (typeof msg === 'string' && msg.trim()) return msg;
      }
      if (typeof nested === 'string' && nested.trim()) return nested;
      if (typeof record['message'] === 'string' && record['message'].trim()) {
        return record['message'];
      }
    }
    return fallback;
  }
}
