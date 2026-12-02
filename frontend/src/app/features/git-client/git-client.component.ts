import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZCheckbox,
  ZEmptyAction,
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
import { ForgeApiService } from '../../core/forge-api.service';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import { GitSyncResult, GitSyncStatus } from '../../core/forge-sync.models';
import { DetectedForgeRepo, ForgeInstance, ForgeProvider } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import { GitFileChange, WorkingTreeStatus } from '../../core/git-client.models';
import { WorkstationStateService } from '../../core/stream.service';
import { GitClonePanelComponent } from './git-clone-panel.component';
import { GitHistoryBranchesComponent } from './git-history-branches.component';

interface DiffLine {
  index: number;
  text: string;
  kind: 'add' | 'del' | 'hunk' | 'meta' | 'ctx';
}

@Component({
  selector: 'app-git-client',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZIcon,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZTabGroup,
    ZTabPanel,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    GitClonePanelComponent,
    GitHistoryBranchesComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .git-status-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .git-status-bar__row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .git-status-bar__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }

    .git-link {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--info);
      text-decoration: none;
    }

    .git-link:hover {
      text-decoration: underline;
    }

    .git-conflict-banner {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--danger-subtle);
      border: 1px solid var(--border);
      border-left: 4px solid var(--danger);
      border-radius: var(--radius-md);
    }

    .git-conflict-banner__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .git-conflict-list {
      display: grid;
      gap: var(--space-2);
    }

    .git-conflict-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .git-conflict-path {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      background: transparent;
      border: 0;
      padding: 0;
      color: var(--text);
      font-family: var(--font-mono);
      text-align: left;
      cursor: pointer;
      word-break: break-all;
    }

    .git-conflict-path:hover {
      text-decoration: underline;
    }

    .git-sync-pre {
      margin: var(--space-2) 0 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      white-space: pre-wrap;
      word-break: break-word;
      overflow: auto;
      max-height: calc(var(--space-9) * 3);
      color: var(--text);
    }

    .git-tab-body {
      display: grid;
      gap: var(--space-4);
      padding-top: var(--space-4);
      min-width: 0;
    }

    .ops-git-split {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
      align-items: start;
      min-width: 0;
    }

    @media (min-width: 960px) {
      .ops-git-split {
        grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr);
      }
    }

    .git-col-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .git-file-list {
      display: grid;
      gap: var(--space-1);
      max-height: calc(var(--space-9) * 4.2);
      overflow-y: auto;
    }

    .git-file-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-1) var(--space-2);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      transition: background-color 120ms ease, border-color 120ms ease;
      min-width: 0;
    }

    .git-file-row:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .git-file-row--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
    }

    .git-file-select {
      flex: 1 1 auto;
      display: flex;
      align-items: center;
      gap: var(--space-2);
      min-width: 0;
      padding: var(--space-1) 0;
      border: 0;
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
    }

    .git-file-path {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      font-family: var(--font-mono);
    }

    .git-file-actions {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      flex-shrink: 0;
    }

    .git-confirm-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      margin-bottom: var(--space-2);
      background: var(--danger-subtle);
      border: 1px solid var(--danger);
      border-radius: var(--radius-sm);
    }

    .git-composer {
      display: grid;
      gap: var(--space-3);
    }

    .git-composer-textarea {
      width: 100%;
      min-height: calc(var(--space-9) * 1.6);
      resize: vertical;
      font-family: var(--font-mono);
    }

    .git-checks-stack {
      display: grid;
      gap: var(--space-2);
    }

    .git-diff-panel {
      position: sticky;
      top: var(--space-4);
      min-width: 0;
    }

    .git-diff-viewer {
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 9.5);
      min-height: calc(var(--space-9) * 4);
    }

    .git-diff-line {
      display: grid;
      grid-template-columns: 3.5rem minmax(0, 1fr);
      gap: var(--space-2);
      padding: 0 var(--space-3);
      line-height: 1.5;
      white-space: pre;
      color: var(--text);
    }

    .git-diff-line__num {
      color: var(--text-muted);
      text-align: right;
      user-select: none;
      padding-right: var(--space-2);
      border-right: 1px solid var(--border);
    }

    .git-diff-line__code {
      white-space: pre;
    }

    .git-diff-line--add {
      background: var(--success-subtle);
      color: var(--success);
    }

    .git-diff-line--del {
      background: var(--danger-subtle);
      color: var(--danger);
    }

    .git-diff-line--hunk {
      background: var(--info-subtle);
      color: var(--info);
    }

    .git-diff-line--meta {
      color: var(--text-muted);
      font-weight: 600;
    }

    .git-empty-inline {
      margin: 0;
      padding: var(--space-3);
      color: var(--text-muted);
      background: var(--surface-raised);
      border: 1px dashed var(--border);
      border-radius: var(--radius-sm);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Git-Client"
        sub="Klonen, Staging, Diff, Commits, Historie, Branches, Merge/Rebase, Konflikte, Stashes, Remotes &amp; Token-Pull/Push"
      >
        @if (layerOptions().length > 0) {
          <z-select>
            <select
              aria-label="Multi-Repo Layer auswählen"
              [ngModel]="selectedLayerId()"
              (ngModelChange)="onLayerChange($event)"
            >
              @for (opt of layerOptions(); track opt.id) {
                <option [value]="opt.id">{{ opt.label }}</option>
              }
            </select>
          </z-select>
        }

        @if (state.selectedWorkspace()) {
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="fetching()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runFetch()"
          >
            <z-icon name="cloud_download" size="sm" />
            Fetch
          </button>

          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="pulling()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runPull()"
          >
            <z-icon name="download" size="sm" />
            Pull
          </button>

          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="pushing()"
            [disabled]="busySync() || !isGitRepoReady()"
            (click)="runPush()"
          >
            <z-icon name="upload" size="sm" />
            Push
          </button>
        }

        <button
          zBtn="secondary"
          size="sm"
          type="button"
          [loading]="refreshing() || loadingStatus()"
          (click)="refreshAll()"
        >
          <z-icon name="refresh" size="sm" />
          Neu laden
        </button>

        <a zBtn="ghost" size="sm" routerLink="/git-forge">
          <z-icon name="code" size="sm" />
          GitHub &amp; GitLab
        </a>
      </z-page-header>

      <!-- Status & Conflict Bar (when workspace selected) -->
      @if (state.selectedWorkspace(); as ws) {
        <section class="git-status-bar" aria-label="Git-Status-Übersicht">
          <div class="git-status-bar__row">
            <div class="z-cluster">
              <span class="title-sm">{{ ws.name }}</span>

              @if (status(); as st) {
                @if (st.isGitRepo) {
                  <z-badge status="info">
                    Branch: {{ st.branch || 'HEAD detached' }}
                  </z-badge>

                  @if (st.headSha) {
                    <z-badge status="neutral">
                      HEAD {{ shortSha(st.headSha) }}
                    </z-badge>
                  }

                  <z-badge [status]="st.upstream ? 'neutral' : 'warning'">
                    {{ st.upstream || 'Kein Upstream' }}
                  </z-badge>

                  <z-badge [status]="st.ahead > 0 ? 'info' : 'neutral'">
                    ↑ {{ st.ahead }}
                  </z-badge>

                  <z-badge [status]="st.behind > 0 ? 'warning' : 'neutral'">
                    ↓ {{ st.behind }}
                  </z-badge>

                  <z-badge [status]="st.staged.length > 0 ? 'success' : 'neutral'">
                    Staged: {{ st.staged.length }}
                  </z-badge>

                  <z-badge [status]="st.unstaged.length > 0 ? 'warning' : 'neutral'">
                    Unstaged: {{ st.unstaged.length }}
                  </z-badge>

                  <z-badge [status]="st.untracked.length > 0 ? 'info' : 'neutral'">
                    Untracked: {{ st.untracked.length }}
                  </z-badge>

                  @if (st.clean && st.conflicted.length === 0) {
                    <z-badge status="success" [dot]="true">Sauber</z-badge>
                  }
                } @else {
                  <z-badge status="warning" [dot]="true">Kein Git-Repository</z-badge>
                }
              } @else if (loadingStatus()) {
                <z-badge status="info">Lade Git-Status …</z-badge>
              }
            </div>

            <div class="z-cluster">
              @if (activeDetected(); as det) {
                @if (det.detected && det.provider) {
                  <z-badge [status]="providerBadgeStatus(det.provider)">
                    {{ providerLabel(det.provider) }}
                  </z-badge>
                  @if (det.instanceName) {
                    <span class="caption z-muted">{{ det.instanceName }}</span>
                  }
                  @if (det.fullPath) {
                    @if (det.webUrl) {
                      <a
                        class="git-link mono-sm"
                        [href]="det.webUrl"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        {{ det.fullPath }}
                        <z-icon name="open_in_new" size="sm" />
                      </a>
                    } @else {
                      <span class="mono-sm">{{ det.fullPath }}</span>
                    }
                  }
                }
              }

              <z-badge [status]="tokenAuthBadgeStatus()" [dot]="true">
                {{ tokenAuthLabel() }}
              </z-badge>
            </div>
          </div>

          @if (status()?.repoPath || status()?.lastCommitSubject) {
            <div class="git-status-bar__meta">
              @if (status()?.repoPath; as rp) {
                <span class="caption z-mono z-muted">{{ rp }}</span>
              }
              @if (status()?.lastCommitSubject; as subj) {
                <span class="caption z-muted">Letzter Commit: {{ subj }}</span>
              }
            </div>
          }
        </section>

        @if (statusError()) {
          <z-alert status="danger" title="Git-Status konnte nicht geladen werden" icon="error">
            {{ statusError() }}
            <button
              zAlertAction
              zBtn="secondary"
              size="sm"
              type="button"
              (click)="loadStatus()"
            >
              Erneut versuchen
            </button>
          </z-alert>
        }

        @if (lastSyncResult(); as res) {
          <z-alert
            [status]="res.ok ? 'success' : 'danger'"
            [title]="syncResultTitle(res)"
          >
            <div class="z-cluster">
              @if (res.branch) {
                <z-badge status="info">Branch: {{ res.branch }}</z-badge>
              }
              @if (res.remote) {
                <z-badge status="neutral">Remote: {{ res.remote }}</z-badge>
              }
              @if (res.authUsed) {
                <z-badge status="success">Auth: {{ authUsedLabel(res.authUsed) }}</z-badge>
              }
              @if (res.commitSha) {
                <z-badge status="neutral">SHA: {{ shortSha(res.commitSha) }}</z-badge>
              }
            </div>
            @if (res.error) {
              <p class="body-sm">{{ res.error }}</p>
            }
            @if (res.output) {
              <pre class="git-sync-pre mono-sm">{{ res.output }}</pre>
            }
            <button
              zAlertAction
              zBtn="secondary"
              size="sm"
              type="button"
              (click)="lastSyncResult.set(null)"
            >
              Schließen
            </button>
          </z-alert>
        }

        <!-- Active Merge / Rebase / Cherry-Pick / Revert Conflict Banner -->
        @if (hasConflictOrOp() && status(); as st) {
          <section class="git-conflict-banner" role="alert" aria-label="Aktive Git-Konflikte">
            <div class="git-conflict-banner__head">
              <div class="z-cluster">
                <z-icon name="warning" size="sm" />
                <span class="title-sm">
                  {{ conflictBannerTitle(st) }}
                </span>
                @if (st.inProgressOp) {
                  <z-badge status="danger">{{ opLabel(st.inProgressOp) }} aktiv</z-badge>
                }
                <z-badge status="warning">
                  {{ st.conflicted.length }} Konfliktdatei(en)
                </z-badge>
              </div>

              <div class="z-cluster">
                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="controllingOp() === 'continue'"
                  [disabled]="controllingOp() !== ''"
                  (click)="runControlOp('continue')"
                >
                  <z-icon name="play_arrow" size="sm" />
                  Fortsetzen (--continue)
                </button>

                <button
                  zBtn="danger"
                  size="sm"
                  type="button"
                  [loading]="controllingOp() === 'abort'"
                  [disabled]="controllingOp() !== ''"
                  (click)="runControlOp('abort')"
                >
                  <z-icon name="close" size="sm" />
                  Abbrechen (--abort)
                </button>
              </div>
            </div>

            @if (st.conflicted.length > 0) {
              <div class="git-conflict-list">
                @for (cf of st.conflicted; track cf.path) {
                  <div class="git-conflict-row">
                    <button
                      type="button"
                      class="git-conflict-path mono-sm"
                      (click)="selectDiffFile(cf.path, false)"
                    >
                      <z-badge status="danger">U</z-badge>
                      <span>{{ cf.path }}</span>
                    </button>

                    <div class="z-cluster">
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="resolvingConflict() === cf.path + '::ours'"
                        [disabled]="resolvingConflict() !== ''"
                        (click)="resolveConflictFile(cf.path, 'ours')"
                      >
                        Ours
                      </button>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="resolvingConflict() === cf.path + '::theirs'"
                        [disabled]="resolvingConflict() !== ''"
                        (click)="resolveConflictFile(cf.path, 'theirs')"
                      >
                        Theirs
                      </button>

                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="resolvingConflict() === cf.path + '::mark_resolved'"
                        [disabled]="resolvingConflict() !== ''"
                        (click)="resolveConflictFile(cf.path, 'mark_resolved')"
                      >
                        <z-icon name="check" size="sm" />
                        Als gelöst markieren
                      </button>

                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="solvingConflictAI() === cf.path"
                        [disabled]="solvingConflictAI() !== ''"
                        (click)="solveConflictWithAI(cf.path)"
                      >
                        <z-icon name="auto_awesome" size="sm" />
                        Mit KI lösen
                      </button>
                    </div>
                  </div>
                }
              </div>
            } @else {
              <p class="body-sm">
                Alle Konflikte wurden als gelöst markiert. Klicke auf
                <strong>Fortsetzen (--continue)</strong>, um den Vorgang abzuschließen.
              </p>
            }
          </section>
        }
      }

      <!-- 5 Main Tabs -->
      <z-tab-group
        ariaLabel="Git-Client Bereiche"
        [value]="activeTab()"
        (valueChange)="onTabChange($event)"
      >
        <!-- TAB 1: Changes & Commit -->
        <z-tab-panel value="changes" label="Änderungen &amp; Commit">
          <div class="git-tab-body">
            @if (!state.selectedWorkspace()) {
              <z-empty-state title="Kein Workspace ausgewählt">
                Klone direkt ein Repository im Tab „Klonen &amp; Neues Repo“ oder wähle links einen bestehenden Workspace aus.
                <button
                  zBtn="primary"
                  type="button"
                  zEmptyAction
                  (click)="onTabChange('clone')"
                >
                  Repository klonen / erstellen
                </button>
              </z-empty-state>
            } @else if (status() && !status()!.isGitRepo) {
              <z-alert status="warning" title="Kein initialisiertes Git-Repository" icon="warning">
                Der aktuelle Pfad ({{ status()!.repoPath }}) ist kein Git-Repository. Du kannst im Tab „Klonen &amp; Neues Repo“ ein neues Repository initialisieren oder klonen.
                <button
                  zAlertAction
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="onTabChange('clone')"
                >
                  Zum Klonen-Tab
                </button>
              </z-alert>
            } @else {
              <div class="ops-git-split">
                <!-- Left Column: Staged, Unstaged & Untracked, Commit Composer -->
                <div class="git-col-stack">
                  <!-- Staged Changes -->
                  <z-panel
                    [title]="'Staged Änderungen (' + (status()?.staged?.length ?? 0) + ')'"
                  >
                    <div class="z-cluster" zPanelActions>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="mutatingFile() === 'unstage-all'"
                        [disabled]="(status()?.staged?.length ?? 0) === 0 || mutatingFile() !== ''"
                        (click)="unstageAll()"
                      >
                        Alle unstagen
                      </button>
                    </div>

                    @if ((status()?.staged?.length ?? 0) === 0) {
                      <p class="caption git-empty-inline">
                        Keine gestagten Änderungen. Wähle unten Dateien aus oder aktiviere „Alle Änderungen automatisch stagen“.
                      </p>
                    } @else {
                      <div class="git-file-list" role="list" aria-label="Staged Dateien">
                        @for (file of status()!.staged; track file.path) {
                          <div
                            class="git-file-row"
                            [class.git-file-row--active]="isDiffSelected(file.path, true)"
                            role="listitem"
                          >
                            <button
                              type="button"
                              class="git-file-select"
                              [title]="file.oldPath ? file.oldPath + ' → ' + file.path : file.path"
                              (click)="selectDiffFile(file.path, true)"
                            >
                              <z-badge [status]="statusCodeBadge(file.indexStatus || 'M')">
                                {{ file.indexStatus || 'M' }}
                              </z-badge>
                              <span class="git-file-path mono-sm">
                                {{ file.oldPath ? file.oldPath + ' → ' + file.path : file.path }}
                              </span>
                            </button>

                            <div class="git-file-actions">
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                [attr.aria-label]="'Unstage ' + file.path"
                                [loading]="mutatingFile() === 'unstage::' + file.path"
                                [disabled]="mutatingFile() !== ''"
                                (click)="unstageFile(file.path)"
                              >
                                -
                              </button>
                            </div>
                          </div>
                        }
                      </div>
                    }
                  </z-panel>

                  <!-- Unstaged & Untracked Changes -->
                  <z-panel
                    [title]="'Unstaged & Untracked (' + unstagedAndUntracked().length + ')'"
                  >
                    <div class="z-cluster" zPanelActions>
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        [loading]="mutatingFile() === 'stage-all'"
                        [disabled]="unstagedAndUntracked().length === 0 || mutatingFile() !== ''"
                        (click)="stageAll()"
                      >
                        Alle stagen
                      </button>

                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [disabled]="unstagedAndUntracked().length === 0 || mutatingFile() !== ''"
                        (click)="confirmDiscardAll.set(true)"
                      >
                        Alle verwerfen
                      </button>
                    </div>

                    @if (confirmDiscardAll()) {
                      <div class="git-confirm-bar" role="alert">
                        <span class="body-sm">
                          Alle unstaged &amp; untracked Änderungen unwiderruflich verwerfen?
                        </span>
                        <div class="z-cluster">
                          <button
                            zBtn="danger"
                            size="sm"
                            type="button"
                            [loading]="mutatingFile() === 'discard-all'"
                            (click)="discardAllConfirmed()"
                          >
                            Ja, alle verwerfen
                          </button>
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            (click)="confirmDiscardAll.set(false)"
                          >
                            Abbrechen
                          </button>
                        </div>
                      </div>
                    }

                    @if (unstagedAndUntracked().length === 0) {
                      <p class="caption git-empty-inline">
                        Arbeitsverzeichnis ohne offene Änderungen.
                      </p>
                    } @else {
                      <div class="git-file-list" role="list" aria-label="Unstaged und Untracked Dateien">
                        @for (file of unstagedAndUntracked(); track file.path) {
                          <div
                            class="git-file-row"
                            [class.git-file-row--active]="isDiffSelected(file.path, false)"
                            role="listitem"
                          >
                            <button
                              type="button"
                              class="git-file-select"
                              [title]="file.path"
                              (click)="selectDiffFile(file.path, false)"
                            >
                              <z-badge
                                [status]="
                                  file.untracked
                                    ? 'info'
                                    : statusCodeBadge(file.worktreeStatus || 'M')
                                "
                              >
                                {{ file.untracked ? '?' : file.worktreeStatus || 'M' }}
                              </z-badge>
                              <span class="git-file-path mono-sm">{{ file.path }}</span>
                            </button>

                            <div class="git-file-actions">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [attr.aria-label]="'Stage ' + file.path"
                                [loading]="mutatingFile() === 'stage::' + file.path"
                                [disabled]="mutatingFile() !== ''"
                                (click)="stageFile(file.path)"
                              >
                                +
                              </button>

                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                [attr.aria-label]="'Verwerfen ' + file.path"
                                [loading]="mutatingFile() === 'discard::' + file.path"
                                [disabled]="mutatingFile() !== ''"
                                (click)="discardFile(file)"
                              >
                                Verwerfen
                              </button>
                            </div>
                          </div>
                        }
                      </div>
                    }
                  </z-panel>

                  <!-- Commit Composer -->
                  <z-panel title="Commit-Composer">
                    <form class="git-composer" (ngSubmit)="submitCommit(false)">
                      <z-field
                        label="Commit-Betreff (Subject)"
                        for="git-commit-subject"
                        [hint]="commitHint()"
                      >
                        <input
                          zInput
                          id="git-commit-subject"
                          name="commitSubject"
                          type="text"
                          placeholder="z. B. feat: neues Feature implementiert"
                          [ngModel]="commitSubject()"
                          (ngModelChange)="commitSubject.set($event)"
                        />
                      </z-field>

                      <z-field label="Beschreibung (Body, optional)" for="git-commit-body">
                        <textarea
                          zInput
                          id="git-commit-body"
                          name="commitBody"
                          class="git-composer-textarea"
                          rows="4"
                          placeholder="Optionale Details, Kontext oder Breaking Changes …"
                          [ngModel]="commitBody()"
                          (ngModelChange)="commitBody.set($event)"
                        ></textarea>
                      </z-field>

                      <div class="git-checks-stack" role="group" aria-label="Commit-Optionen">
                        <z-checkbox
                          [checked]="commitAmend()"
                          (checkedChange)="onAmendToggle($event)"
                        >
                          Letzten Commit ändern (--amend)
                        </z-checkbox>

                        <z-checkbox
                          [checked]="commitStageAll()"
                          (checkedChange)="commitStageAll.set($event)"
                        >
                          Alle Änderungen automatisch stagen
                        </z-checkbox>

                        <z-checkbox
                          [checked]="useTokenHttps()"
                          (checkedChange)="useTokenHttps.set($event)"
                        >
                          Token-Auth über HTTPS erzwingen
                        </z-checkbox>
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          type="submit"
                          [loading]="committing()"
                          [disabled]="!canCommit() || committingAndPushing()"
                        >
                          <z-icon name="check_circle" size="sm" />
                          Commit
                        </button>

                        <button
                          zBtn="primary"
                          type="button"
                          [loading]="committingAndPushing()"
                          [disabled]="!canCommit() || committing()"
                          (click)="submitCommit(true)"
                        >
                          <z-icon name="upload" size="sm" />
                          Commit &amp; Push (Token)
                        </button>
                      </div>
                    </form>
                  </z-panel>
                </div>

                <!-- Right Column: Live File Diff -->
                <div class="git-diff-panel">
                  <z-panel [title]="diffPanelTitle()">
                    <div class="z-cluster" zPanelActions>
                      @if (selectedDiffPath()) {
                        <z-badge [status]="selectedDiffStaged() ? 'success' : 'warning'">
                          {{ selectedDiffStaged() ? 'Staged' : 'Unstaged' }}
                        </z-badge>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [loading]="loadingDiff()"
                          (click)="reloadSelectedDiff()"
                        >
                          <z-icon name="refresh" size="sm" />
                        </button>
                      }
                    </div>

                    @if (!selectedDiffPath()) {
                      <z-empty-state title="Live Datei-Diff">
                        Klicke links auf eine gestagte, geänderte, neue oder konfliktbehaftete Datei, um den farbigen Unified-Diff anzuzeigen.
                      </z-empty-state>
                    } @else if (diffError()) {
                      <z-alert status="danger" title="Diff konnte nicht geladen werden" icon="error">
                        {{ diffError() }}
                      </z-alert>
                    } @else if (loadingDiff() && diffLines().length === 0) {
                      <p class="caption git-empty-inline">Lade Diff für {{ selectedDiffPath() }} …</p>
                    } @else if (diffLines().length === 0) {
                      <z-empty-state title="Keine Diff-Ausgabe">
                        Für {{ selectedDiffPath() }} gibt es im Modus „{{ selectedDiffStaged() ? 'Staged' : 'Unstaged' }}“ keine textuelle Differenz (z. B. leere oder binäre Datei).
                      </z-empty-state>
                    } @else {
                      <div
                        class="git-diff-viewer mono-sm"
                        role="region"
                        [attr.aria-label]="'Unified Diff für ' + selectedDiffPath()"
                      >
                        @for (line of diffLines(); track line.index) {
                          <div
                            class="git-diff-line"
                            [class.git-diff-line--add]="line.kind === 'add'"
                            [class.git-diff-line--del]="line.kind === 'del'"
                            [class.git-diff-line--hunk]="line.kind === 'hunk'"
                            [class.git-diff-line--meta]="line.kind === 'meta'"
                          >
                            <span class="git-diff-line__num">{{ line.index }}</span>
                            <span class="git-diff-line__code">{{ line.text }}</span>
                          </div>
                        }
                      </div>
                    }
                  </z-panel>
                </div>
              </div>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 2: History & Commits -->
        <z-tab-panel value="history" label="Historie &amp; Commits">
          <div class="git-tab-body">
            @if (state.selectedWorkspace(); as ws) {
              <app-git-history-branches
                mode="history"
                [workspaceId]="ws.id"
                [layerId]="selectedLayerId()"
                [instances]="instances()"
                (mutated)="refreshAll()"
              />
            } @else {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle links einen Workspace aus oder klone ein Repository, um Commit-Historie, Diffs, Cherry-Pick, Revert und Reset zu nutzen.
                <button
                  zBtn="primary"
                  type="button"
                  zEmptyAction
                  (click)="onTabChange('clone')"
                >
                  Repository klonen
                </button>
              </z-empty-state>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 3: Branches, Merge & Stashes -->
        <z-tab-panel value="branches" label="Branches, Merge &amp; Stashes">
          <div class="git-tab-body">
            @if (state.selectedWorkspace(); as ws) {
              <app-git-history-branches
                mode="branches-stash"
                [workspaceId]="ws.id"
                [layerId]="selectedLayerId()"
                [instances]="instances()"
                (mutated)="refreshAll()"
              />
            } @else {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle links einen Workspace aus oder klone ein Repository, um Branches zu wechseln, zu mergen, zu rebasen und Stashes zu verwalten.
                <button
                  zBtn="primary"
                  type="button"
                  zEmptyAction
                  (click)="onTabChange('clone')"
                >
                  Repository klonen
                </button>
              </z-empty-state>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 4: Clone & New Repo (ALWAYS usable even with 0 workspaces) -->
        <z-tab-panel value="clone" label="Klonen &amp; Neues Repo">
          <div class="git-tab-body">
            <app-git-clone-panel
              [instances]="instances()"
              (cloned)="onCloned($event)"
            />
          </div>
        </z-tab-panel>

        <!-- TAB 5: Remotes, Submodules & Tags -->
        <z-tab-panel value="remotes" label="Remotes, Submodules &amp; Tags">
          <div class="git-tab-body">
            @if (state.selectedWorkspace(); as ws) {
              <app-git-history-branches
                mode="remotes-tags"
                [workspaceId]="ws.id"
                [layerId]="selectedLayerId()"
                [instances]="instances()"
                (mutated)="refreshAll()"
              />
            } @else {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle links einen Workspace aus oder klone ein Repository, um Remotes, Submodules und Tags zu verwalten.
                <button
                  zBtn="primary"
                  type="button"
                  zEmptyAction
                  (click)="onTabChange('clone')"
                >
                  Repository klonen
                </button>
              </z-empty-state>
            }
          </div>
        </z-tab-panel>
      </z-tab-group>
    </div>
  `,
})
export class GitClientComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly gitApi = inject(GitClientApiService);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  // Navigation & layout state
  readonly activeTab = signal<string>(this.state.selectedWorkspace() ? 'changes' : 'clone');
  readonly selectedLayerId = signal<string>('');
  readonly refreshing = signal<boolean>(false);

  // Forge & Sync metadata
  readonly instances = signal<ForgeInstance[]>([]);
  readonly detectedRepos = signal<DetectedForgeRepo[]>([]);
  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly lastSyncResult = signal<GitSyncResult | null>(null);
  readonly fetching = signal<boolean>(false);
  readonly pulling = signal<boolean>(false);
  readonly pushing = signal<boolean>(false);

  // Working tree status
  readonly status = signal<WorkingTreeStatus | null>(null);
  readonly loadingStatus = signal<boolean>(false);
  readonly statusError = signal<string>('');

  // Staging, discard, conflict operations
  readonly mutatingFile = signal<string>('');
  readonly confirmDiscardAll = signal<boolean>(false);
  readonly controllingOp = signal<'continue' | 'abort' | ''>('');
  readonly resolvingConflict = signal<string>('');
  readonly solvingConflictAI = signal<string>('');

  // Commit composer
  readonly commitSubject = signal<string>('');
  readonly commitBody = signal<string>('');
  readonly commitAmend = signal<boolean>(false);
  readonly commitStageAll = signal<boolean>(false);
  readonly useTokenHttps = signal<boolean>(true);
  readonly committing = signal<boolean>(false);
  readonly committingAndPushing = signal<boolean>(false);

  // Live Diff viewer
  readonly selectedDiffPath = signal<string>('');
  readonly selectedDiffStaged = signal<boolean>(false);
  readonly diffText = signal<string>('');
  readonly loadingDiff = signal<boolean>(false);
  readonly diffError = signal<string>('');

  readonly layerOptions = computed<Array<{ id: string; label: string }>>(() => {
    const ws = this.state.selectedWorkspace();
    if (ws?.layers && ws.layers.length > 0) {
      return ws.layers.map((layer) => ({
        id: layer.id,
        label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
      }));
    }
    const detected = this.detectedRepos();
    if (detected.length > 1) {
      return detected.map((d) => ({
        id: d.layerId ?? '',
        label: d.layerName || d.layerId || d.fullPath || d.repoPath,
      }));
    }
    return [];
  });

  readonly activeDetected = computed<DetectedForgeRepo | null>(() => {
    const list = this.detectedRepos();
    if (list.length === 0) return null;
    const lid = this.selectedLayerId();
    if (lid) {
      return list.find((item) => item.layerId === lid) ?? list[0];
    }
    return list[0];
  });

  readonly isGitRepoReady = computed<boolean>(() => {
    const st = this.status();
    return st ? st.isGitRepo : true;
  });

  readonly busySync = computed<boolean>(() => {
    return this.fetching() || this.pulling() || this.pushing();
  });

  readonly unstagedAndUntracked = computed<GitFileChange[]>(() => {
    const st = this.status();
    if (!st) return [];
    const seen = new Set<string>();
    const combined: GitFileChange[] = [];
    for (const item of st.unstaged ?? []) {
      if (!seen.has(item.path)) {
        seen.add(item.path);
        combined.push(item);
      }
    }
    for (const item of st.untracked ?? []) {
      if (!seen.has(item.path)) {
        seen.add(item.path);
        combined.push(item);
      }
    }
    return combined;
  });

  readonly hasConflictOrOp = computed<boolean>(() => {
    const st = this.status();
    return Boolean(st && (st.inProgressOp || (st.conflicted && st.conflicted.length > 0)));
  });

  readonly canCommit = computed<boolean>(() => {
    const ws = this.state.selectedWorkspace();
    const st = this.status();
    if (!ws || !st || !st.isGitRepo) return false;
    const hasMessage = this.commitSubject().trim().length > 0;
    if (!hasMessage && !this.commitAmend()) return false;
    const hasChangesToCommit =
      this.commitAmend() ||
      this.commitStageAll() ||
      (st.staged && st.staged.length > 0);
    return hasChangesToCommit;
  });

  readonly commitHint = computed<string>(() => {
    const st = this.status();
    if (this.commitAmend()) {
      return st?.lastCommitSubject
        ? `Ändert den letzten Commit („${st.lastCommitSubject}“).`
        : 'Ändert den letzten lokalen Commit (--amend).';
    }
    const stagedCount = st?.staged?.length ?? 0;
    if (stagedCount > 0) {
      return `${stagedCount} Datei(en) zum Commit vorgemerkt.`;
    }
    if (this.commitStageAll()) {
      return 'Alle offenen Änderungen werden vor dem Commit automatisch gestaged.';
    }
    return 'Stage mindestens eine Datei oder aktiviere „Alle Änderungen automatisch stagen“.';
  });

  readonly diffPanelTitle = computed<string>(() => {
    const p = this.selectedDiffPath();
    return p ? `Live Datei-Diff — ${p}` : 'Live Datei-Diff';
  });

  readonly diffLines = computed<DiffLine[]>(() => {
    const raw = this.diffText();
    if (!raw) return [];
    const rawLines = raw.replace(/\r\n/g, '\n').split('\n');
    if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
      rawLines.pop();
    }
    return rawLines.map((text, idx) => {
      let kind: DiffLine['kind'] = 'ctx';
      if (text.startsWith('@@')) {
        kind = 'hunk';
      } else if (
        text.startsWith('diff --git') ||
        text.startsWith('index ') ||
        text.startsWith('--- ') ||
        text.startsWith('+++ ') ||
        text.startsWith('new file mode') ||
        text.startsWith('deleted file mode') ||
        text.startsWith('rename from') ||
        text.startsWith('rename to')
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

  readonly tokenAuthLabel = computed<string>(() => {
    const ss = this.syncStatus();
    if (ss?.authMode === 'pat-https') return 'Token-Auth aktiv';
    if (ss?.authMode === 'pat-https-fallback') return 'Token-HTTPS bereit';
    if (ss?.hasToken || this.activeDetected()?.hasAuth) return 'Token-Auth aktiv';
    if (ss?.authMode === 'ssh') return 'SSH-Auth';
    return 'Kein Token';
  });

  readonly tokenAuthBadgeStatus = computed<ZBadgeStatus>(() => {
    const ss = this.syncStatus();
    if (ss?.authMode === 'pat-https' || ss?.hasToken || this.activeDetected()?.hasAuth) {
      return 'success';
    }
    if (ss?.authMode === 'pat-https-fallback' || ss?.authMode === 'ssh') {
      return 'info';
    }
    return 'warning';
  });

  private lastWorkspaceId = '';
  private userPickedTab = false;
  private statusSeq = 0;
  private diffSeq = 0;

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';

      if (!this.userPickedTab) {
        this.activeTab.set(wsId ? 'changes' : 'clone');
      } else if (!wsId && this.activeTab() !== 'clone') {
        this.activeTab.set('clone');
      }

      if (wsId === this.lastWorkspaceId) {
        return;
      }
      this.lastWorkspaceId = wsId;
      this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
      this.status.set(null);
      this.statusError.set('');
      this.detectedRepos.set([]);
      this.syncStatus.set(null);
      this.lastSyncResult.set(null);
      this.confirmDiscardAll.set(false);
      this.clearDiff();

      if (wsId) {
        void this.loadWorkspaceContext(wsId, ws?.layers?.[0]?.id ?? '');
      }
    });
  }

  ngOnInit(): void {
    void this.loadInstances();
  }

  onTabChange(tab: string): void {
    this.userPickedTab = true;
    this.activeTab.set(tab);
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.confirmDiscardAll.set(false);
    this.lastSyncResult.set(null);
    this.clearDiff();
    const ws = this.state.selectedWorkspace();
    if (ws) {
      void this.loadStatus(ws.id, layerId);
      void this.loadSyncStatus(ws.id, layerId);
    }
  }

  async onCloned(workspaceId?: string): Promise<void> {
    await this.state.refreshWorkspaces();
    if (workspaceId) {
      this.state.selectWorkspace(workspaceId);
    }
    await this.refreshAll();
    if (this.state.selectedWorkspace()) {
      this.userPickedTab = true;
      this.activeTab.set('changes');
    }
  }

  async refreshAll(): Promise<void> {
    this.refreshing.set(true);
    try {
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) {
        await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
      }
    } finally {
      this.refreshing.set(false);
    }
  }

  private async loadWorkspaceContext(workspaceId: string, layerId: string): Promise<void> {
    await Promise.all([
      this.loadStatus(workspaceId, layerId),
      this.detectWorkspace(workspaceId),
      this.loadSyncStatus(workspaceId, layerId),
    ]);
  }

  async loadInstances(): Promise<void> {
    try {
      const res = await this.forgeApi.listInstances();
      this.instances.set(res.instances ?? []);
    } catch {
      // Non-fatal: clone panel and status bar still work without forge instances
    }
  }

  private async detectWorkspace(workspaceId: string): Promise<void> {
    try {
      const res = await this.forgeApi.detectWorkspace(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.detectedRepos.set(res.repos ?? []);
    } catch {
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.detectedRepos.set([]);
    }
  }

  private async loadSyncStatus(
    workspaceId = this.state.selectedWorkspace()?.id ?? '',
    layerId = this.selectedLayerId(),
  ): Promise<void> {
    if (!workspaceId) return;
    try {
      const res = await this.syncApi.getSyncStatus(workspaceId, {
        layerId: layerId || undefined,
      });
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.syncStatus.set(res);
    } catch {
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.syncStatus.set(null);
    }
  }

  async loadStatus(
    workspaceId = this.state.selectedWorkspace()?.id ?? '',
    layerId = this.selectedLayerId(),
  ): Promise<void> {
    if (!workspaceId) return;
    const seq = ++this.statusSeq;
    this.loadingStatus.set(true);
    this.statusError.set('');
    try {
      const st = await this.gitApi.getStatus(workspaceId, layerId || undefined);
      if (seq !== this.statusSeq) return;
      this.status.set({
        ...st,
        staged: st.staged ?? [],
        unstaged: st.unstaged ?? [],
        untracked: st.untracked ?? [],
        conflicted: st.conflicted ?? [],
        files: st.files ?? [],
      });
      this.syncSelectedDiffAfterStatus(st);
    } catch (err: unknown) {
      if (seq !== this.statusSeq) return;
      this.statusError.set(this.extractError(err, 'Git-Status konnte nicht abgerufen werden.'));
    } finally {
      if (seq === this.statusSeq) {
        this.loadingStatus.set(false);
      }
    }
  }

  private syncSelectedDiffAfterStatus(st: WorkingTreeStatus): void {
    const currentPath = this.selectedDiffPath();
    if (!currentPath) return;
    const isStaged = this.selectedDiffStaged();
    const stillInStaged = (st.staged ?? []).some((f) => f.path === currentPath);
    const stillInUnstaged =
      (st.unstaged ?? []).some((f) => f.path === currentPath) ||
      (st.untracked ?? []).some((f) => f.path === currentPath) ||
      (st.conflicted ?? []).some((f) => f.path === currentPath);

    if (isStaged && stillInStaged) {
      void this.loadFileDiff(currentPath, true);
    } else if (!isStaged && stillInUnstaged) {
      void this.loadFileDiff(currentPath, false);
    } else if (stillInStaged) {
      this.selectedDiffStaged.set(true);
      void this.loadFileDiff(currentPath, true);
    } else if (stillInUnstaged) {
      this.selectedDiffStaged.set(false);
      void this.loadFileDiff(currentPath, false);
    } else {
      this.clearDiff();
    }
  }

  // ---- Header Sync Actions (ForgeSyncApiService with Token Auth) ----

  async runFetch(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.busySync()) return;
    this.fetching.set(true);
    try {
      const res = await this.syncApi.fetch(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        prune: true,
        tags: true,
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastSyncResult.set(res);
      if (res.ok) {
        this.toast.success('Fetch erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Fetch fehlgeschlagen.');
      }
      await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Fetch konnte nicht ausgeführt werden.');
      this.lastSyncResult.set({ ok: false, operation: 'fetch', error: msg });
      this.toast.error(msg);
    } finally {
      this.fetching.set(false);
    }
  }

  async runPull(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.busySync()) return;
    this.pulling.set(true);
    try {
      const res = await this.syncApi.pull(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastSyncResult.set(res);
      if (res.ok) {
        this.toast.success('Pull erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Pull fehlgeschlagen.');
      }
      await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Pull konnte nicht ausgeführt werden.');
      this.lastSyncResult.set({ ok: false, operation: 'pull', error: msg });
      this.toast.error(msg);
    } finally {
      this.pulling.set(false);
    }
  }

  async runPush(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || this.busySync()) return;
    this.pushing.set(true);
    try {
      const res = await this.syncApi.push(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        instanceId: this.activeDetected()?.instanceId || undefined,
        setUpstream: !this.status()?.upstream,
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastSyncResult.set(res);
      if (res.ok) {
        this.toast.success('Push erfolgreich abgeschlossen.');
      } else {
        this.toast.error(res.error || 'Push fehlgeschlagen.');
      }
      await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Push konnte nicht ausgeführt werden.');
      this.lastSyncResult.set({ ok: false, operation: 'push', error: msg });
      this.toast.error(msg);
    } finally {
      this.pushing.set(false);
    }
  }

  // ---- Staging, Unstaging & Discarding ----

  async stageFile(path: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set(`stage::${path}`);
    try {
      const res = await this.gitApi.stage(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        paths: [path],
      });
      if (!res.success) {
        this.toast.error(res.error || `Konnte ${path} nicht stagen.`);
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Konnte ${path} nicht stagen.`));
    } finally {
      this.mutatingFile.set('');
    }
  }

  async stageAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set('stage-all');
    try {
      const res = await this.gitApi.stage(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        all: true,
      });
      if (res.success) {
        this.toast.success('Alle Änderungen gestaged.');
      } else {
        this.toast.error(res.error || 'Alle stagen fehlgeschlagen.');
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Alle stagen fehlgeschlagen.'));
    } finally {
      this.mutatingFile.set('');
    }
  }

  async unstageFile(path: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set(`unstage::${path}`);
    try {
      const res = await this.gitApi.unstage(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        paths: [path],
      });
      if (!res.success) {
        this.toast.error(res.error || `Konnte ${path} nicht unstagen.`);
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Konnte ${path} nicht unstagen.`));
    } finally {
      this.mutatingFile.set('');
    }
  }

  async unstageAll(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set('unstage-all');
    try {
      const res = await this.gitApi.unstage(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        all: true,
      });
      if (res.success) {
        this.toast.success('Alle gestagten Änderungen zurückgesetzt.');
      } else {
        this.toast.error(res.error || 'Alle unstagen fehlgeschlagen.');
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Alle unstagen fehlgeschlagen.'));
    } finally {
      this.mutatingFile.set('');
    }
  }

  async discardFile(file: GitFileChange): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set(`discard::${file.path}`);
    try {
      const res = await this.gitApi.discard(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        paths: [file.path],
        includeUntracked: file.untracked,
      });
      if (res.success) {
        this.toast.success(`Änderungen in „${file.path}“ verworfen.`);
      } else {
        this.toast.error(res.error || `Verwerfen von „${file.path}“ fehlgeschlagen.`);
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Verwerfen von „${file.path}“ fehlgeschlagen.`));
    } finally {
      this.mutatingFile.set('');
    }
  }

  async discardAllConfirmed(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.mutatingFile.set('discard-all');
    try {
      const res = await this.gitApi.discard(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        includeUntracked: true,
      });
      if (res.success) {
        this.confirmDiscardAll.set(false);
        this.toast.success('Alle unstaged & untracked Änderungen verworfen.');
      } else {
        this.toast.error(res.error || 'Verwerfen fehlgeschlagen.');
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Verwerfen fehlgeschlagen.'));
    } finally {
      this.mutatingFile.set('');
    }
  }

  // ---- Commit & Commit+Push ----

  onAmendToggle(checked: boolean): void {
    this.commitAmend.set(checked);
    if (checked && !this.commitSubject().trim()) {
      const prev = this.status()?.lastCommitSubject;
      if (prev) {
        this.commitSubject.set(prev);
      }
    }
  }

  async submitCommit(push: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.canCommit()) return;

    const subject = this.commitSubject().trim() || this.status()?.lastCommitSubject || '';
    if (!subject) {
      this.toast.warning('Bitte einen Commit-Betreff angeben.');
      return;
    }

    if (push) {
      this.committingAndPushing.set(true);
    } else {
      this.committing.set(true);
    }

    try {
      const res = await this.gitApi.commit(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        message: subject,
        body: this.commitBody().trim() || undefined,
        amend: this.commitAmend(),
        stageAll: this.commitStageAll(),
        push,
        instanceId: this.activeDetected()?.instanceId || undefined,
        useTokenHttps: this.useTokenHttps(),
      });

      if (res.pushResult) {
        this.lastSyncResult.set(res.pushResult);
      }

      if (res.commit?.ok) {
        this.commitSubject.set('');
        this.commitBody.set('');
        this.commitAmend.set(false);
        const short = res.commit.short ? ` (${res.commit.short})` : '';
        if (push) {
          if (res.pushResult?.ok) {
            this.toast.success(`Commit${short} erstellt und erfolgreich gepusht.`);
          } else {
            this.toast.warning(
              `Commit${short} lokal erstellt, aber Push fehlgeschlagen: ${res.pushResult?.error || 'Siehe Details'}`,
            );
          }
        } else {
          this.toast.success(`Commit${short} erstellt.`);
        }
      } else {
        this.toast.error(res.commit?.error || 'Commit fehlgeschlagen.');
      }

      await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(
        this.extractError(err, push ? 'Commit & Push fehlgeschlagen.' : 'Commit fehlgeschlagen.'),
      );
    } finally {
      this.committing.set(false);
      this.committingAndPushing.set(false);
    }
  }

  // ---- Conflict Resolution & In-Progress Ops ----

  async runControlOp(action: 'continue' | 'abort'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const st = this.status();
    if (!ws || !st) return;
    const op = st.inProgressOp || 'merge';
    this.controllingOp.set(action);
    try {
      const res = await this.gitApi.controlOp(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        op,
        action,
      });
      if (res.success) {
        this.toast.success(
          action === 'continue'
            ? `${this.opLabel(op)} erfolgreich fortgesetzt.`
            : `${this.opLabel(op)} abgebrochen.`,
        );
      } else {
        this.toast.error(res.error || `Aktion „--${action}“ fehlgeschlagen.`);
      }
      await this.loadWorkspaceContext(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Aktion „--${action}“ fehlgeschlagen.`));
    } finally {
      this.controllingOp.set('');
    }
  }

  async resolveConflictFile(
    path: string,
    strategy: 'ours' | 'theirs' | 'mark_resolved',
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.resolvingConflict.set(`${path}::${strategy}`);
    try {
      const res = await this.gitApi.resolveConflict(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        path,
        strategy,
      });
      if (res.success) {
        const label =
          strategy === 'ours'
            ? 'Ours übernommen'
            : strategy === 'theirs'
              ? 'Theirs übernommen'
              : 'Als gelöst markiert';
        this.toast.success(`${path}: ${label}.`);
      } else {
        this.toast.error(res.error || `Konfliktlösung für „${path}“ fehlgeschlagen.`);
      }
      await this.loadStatus(ws.id, this.selectedLayerId());
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Konfliktlösung für „${path}“ fehlgeschlagen.`));
    } finally {
      this.resolvingConflict.set('');
    }
  }

  async solveConflictWithAI(filePath: string): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const st = this.status();
    if (!ws) return;
    this.solvingConflictAI.set(filePath);
    try {
      const opText = st?.inProgressOp ? this.opLabel(st.inProgressOp) : 'Git-Merge';
      const allConflicted = (st?.conflicted ?? []).map((c) => c.path);
      const layerLabel = this.layerOptions().find((l) => l.id === this.selectedLayerId())?.label;
      const layerLine = layerLabel ? `\nLayer: ${layerLabel}` : '';
      const repoLine = st?.repoPath ? `\nRepository-Pfad: ${st.repoPath}` : '';
      const otherList =
        allConflicted.length > 1
          ? `\nAlle aktuellen Konfliktdateien:\n- ${allConflicted.join('\n- ')}`
          : '';

      const prompt =
        `Löse den aktiven ${opText}-Konflikt in Datei "${filePath}".${repoLine}${layerLine}\n` +
        `Aktiver Branch: ${st?.branch || 'unbekannt'}${otherList}\n\n` +
        `Aufgabe:\n` +
        `1. Lies die Datei "${filePath}" inklusive aller Konfliktmarker (<<<<<<<, =======, >>>>>>>) und prüfe den umgebenden Kontext.\n` +
        `2. Führe beide Seiten inhaltlich sauber und korrekt zusammen, ohne Funktionalität oder Formatierung zu beschädigen.\n` +
        `3. Stelle sicher, dass keine Konfliktmarker verbleiben, führe passende lokale Checks/Tests aus und markiere die Datei mit "git add" als gelöst.`;

      await this.api.runJob(ws.id, {
        mode: 'task',
        prompt,
        agentName: 'git-conflict-resolver',
      });
      await this.state.refreshWorkspaces();
      this.toast.success(`Konfliktlösung für „${filePath}“ an KI-Agenten übergeben.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'KI-Konfliktlösung konnte nicht gestartet werden.'));
    } finally {
      this.solvingConflictAI.set('');
    }
  }

  // ---- Live Diff Viewer ----

  isDiffSelected(path: string, staged: boolean): boolean {
    return this.selectedDiffPath() === path && this.selectedDiffStaged() === staged;
  }

  selectDiffFile(path: string, staged: boolean): void {
    this.selectedDiffPath.set(path);
    this.selectedDiffStaged.set(staged);
    void this.loadFileDiff(path, staged);
  }

  reloadSelectedDiff(): void {
    const path = this.selectedDiffPath();
    if (!path) return;
    void this.loadFileDiff(path, this.selectedDiffStaged());
  }

  private clearDiff(): void {
    this.selectedDiffPath.set('');
    this.selectedDiffStaged.set(false);
    this.diffText.set('');
    this.diffError.set('');
    this.loadingDiff.set(false);
  }

  private async loadFileDiff(path: string, staged: boolean): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !path) return;
    const seq = ++this.diffSeq;
    this.loadingDiff.set(true);
    this.diffError.set('');
    try {
      const res = await this.gitApi.getFileDiff(
        ws.id,
        path,
        staged,
        this.selectedLayerId() || undefined,
      );
      if (seq !== this.diffSeq) return;
      this.diffText.set(res.diff ?? '');
    } catch (err: unknown) {
      if (seq !== this.diffSeq) return;
      this.diffText.set('');
      this.diffError.set(this.extractError(err, 'Datei-Diff konnte nicht geladen werden.'));
    } finally {
      if (seq === this.diffSeq) {
        this.loadingDiff.set(false);
      }
    }
  }

  // ---- Presentation Helpers ----

  shortSha(sha?: string): string {
    if (!sha) return '';
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  providerLabel(provider: ForgeProvider): string {
    return provider === 'gitlab' ? 'GitLab' : 'GitHub';
  }

  providerBadgeStatus(provider: ForgeProvider): ZBadgeStatus {
    return provider === 'gitlab' ? 'warning' : 'info';
  }

  statusCodeBadge(code: string): ZBadgeStatus {
    switch (code) {
      case 'A':
        return 'success';
      case 'D':
        return 'danger';
      case 'R':
      case 'C':
        return 'info';
      case 'U':
        return 'danger';
      case '?':
        return 'info';
      default:
        return 'warning';
    }
  }

  opLabel(op: string): string {
    switch (op) {
      case 'merge':
        return 'Merge';
      case 'rebase':
        return 'Rebase';
      case 'cherry-pick':
        return 'Cherry-Pick';
      case 'revert':
        return 'Revert';
      default:
        return op || 'Git-Operation';
    }
  }

  conflictBannerTitle(st: WorkingTreeStatus): string {
    if (st.inProgressOp) {
      return `${this.opLabel(st.inProgressOp)} unterbrochen — Konflikte lösen oder Vorgang abbrechen`;
    }
    return 'Dateikonflikte im Arbeitsverzeichnis erkannt';
  }

  syncResultTitle(res: GitSyncResult): string {
    const opName =
      res.operation === 'fetch'
        ? 'Fetch'
        : res.operation === 'pull'
          ? 'Pull'
          : res.operation === 'push'
            ? 'Push'
            : res.operation || 'Git-Sync';
    return res.ok ? `${opName} erfolgreich` : `${opName} fehlgeschlagen`;
  }

  authUsedLabel(authUsed: string): string {
    switch (authUsed) {
      case 'pat-https':
        return 'PAT (HTTPS)';
      case 'pat-https-override':
        return 'PAT-HTTPS Override';
      case 'ssh':
        return 'SSH';
      case 'anonymous':
        return 'Anonym';
      default:
        return authUsed;
    }
  }

  private extractError(err: unknown, fallback: string): string {
    const candidate = err as { error?: { error?: string; message?: string }; message?: string } | null;
    return candidate?.error?.error || candidate?.error?.message || candidate?.message || fallback;
  }
}
