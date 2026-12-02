import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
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
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import { GitSyncStatus } from '../../core/forge-sync.models';
import { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import {
  CommitDetail,
  CommitLogEntry,
  LocalBranchInfo,
  RemoteEntry,
  StashEntry,
  SubmoduleEntry,
} from '../../core/git-client.models';

export type GitHistoryBranchesMode = 'history' | 'branches-stash' | 'remotes-tags';
type ResetMode = 'soft' | 'mixed' | 'hard';
type DiffLineKind = 'add' | 'del' | 'hunk' | 'meta' | 'ctx';

interface DiffLine {
  index: number;
  text: string;
  kind: DiffLineKind;
}

interface ActionFeedback {
  title: string;
  ok: boolean;
  output?: string;
  error?: string;
}

interface RefBadge {
  label: string;
  status: ZBadgeStatus;
}

@Component({
  selector: 'app-git-history-branches',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ghc-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .ghc-section {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .ghc-filter-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 760px) {
      .ghc-filter-grid {
        grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
      }
    }

    .ghc-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .ghc-form-grid {
        grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
      }
    }

    .ghc-row-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .ghc-checks-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-3);
    }

    .ghc-toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ghc-clickable-row {
      cursor: pointer;
    }

    .ghc-clickable-row:hover {
      background: var(--surface-hover);
    }

    .ghc-clickable-row--selected {
      background: var(--surface-raised);
    }

    .ghc-meta-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ghc-meta-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 760px) {
      .ghc-meta-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ghc-meta-item {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .ghc-hash-full {
      word-break: break-all;
      color: var(--text);
    }

    .ghc-commit-body {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .ghc-action-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ghc-reset-group {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding-left: var(--space-2);
      border-left: 1px solid var(--border);
    }

    .ghc-inline-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ghc-inline-box--danger {
      border-left: 3px solid var(--danger);
      background: var(--danger-subtle);
    }

    .ghc-inline-box--warning {
      border-left: 3px solid var(--warning);
      background: var(--warning-subtle);
    }

    .ghc-stat-add {
      color: var(--success);
      font-family: var(--font-mono);
      font-weight: 600;
    }

    .ghc-stat-del {
      color: var(--danger);
      font-family: var(--font-mono);
      font-weight: 600;
    }

    .ghc-diff-viewer {
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      overflow: auto;
      max-height: calc(var(--space-9) * 6);
      font-family: var(--font-mono);
    }

    .ghc-diff-line {
      margin: 0;
      padding: 0 var(--space-3);
      white-space: pre;
      min-width: max-content;
      color: var(--text);
    }

    .ghc-diff-line--add {
      color: var(--success);
      background: var(--success-subtle);
    }

    .ghc-diff-line--del {
      color: var(--danger);
      background: var(--danger-subtle);
    }

    .ghc-diff-line--hunk {
      color: var(--info);
      background: var(--info-subtle);
      font-weight: 600;
    }

    .ghc-diff-line--meta {
      color: var(--text-muted);
      font-weight: 600;
    }

    .ghc-output-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .ghc-output-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ghc-output-pre {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      font-family: var(--font-mono);
      overflow: auto;
      max-height: calc(var(--space-9) * 3.5);
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .ghc-cell-stack {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .ghc-url-text {
      color: var(--text-muted);
      word-break: break-all;
    }

    .ghc-hint {
      margin: 0;
      color: var(--text-muted);
    }

    .ghc-parent-btn {
      padding: 0 var(--space-2);
    }

    .ghc-auth-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }
  `,
  template: `
    <div class="ghc-stack">
      @if (!workspaceId()) {
        <z-panel title="Git-Verwaltung">
          <z-empty-state title="Kein Workspace ausgewählt">
            Wähle zuerst einen Workspace aus, um Commit-Historie, Branches, Stashes, Remotes, Submodules und Tags zu verwalten.
          </z-empty-state>
        </z-panel>
      } @else {
        <!-- ================================================================ -->
        <!-- MODE 1: COMMIT-HISTORIE & DIFF-INSPEKTOR                         -->
        <!-- ================================================================ -->
        @if (mode() === 'history') {
          <z-panel title="Commit-Historie">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ commits().length }} Commit(s)</z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingLog()"
                (click)="loadLog()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              <form class="ghc-filter-grid" (ngSubmit)="loadLog()">
                <z-field label="Suche" for="ghc-log-query">
                  <input
                    zInput
                    id="ghc-log-query"
                    name="logQuery"
                    type="text"
                    placeholder="Nachricht oder Stichwort..."
                    [ngModel]="logQuery()"
                    (ngModelChange)="logQuery.set($event)"
                  />
                </z-field>

                <z-field label="Branch-Filter" for="ghc-log-branch">
                  <z-select>
                    <select
                      id="ghc-log-branch"
                      name="logBranch"
                      [ngModel]="logBranch()"
                      (ngModelChange)="onLogBranchChange($event)"
                    >
                      <option value="">Aktueller Branch (HEAD)</option>
                      <option value="--all">Alle Branches (--all)</option>
                      @for (b of branches(); track b.fullRef) {
                        <option [value]="b.name">
                          {{ b.name }}{{ b.current ? ' (aktiv)' : '' }}{{ b.remote ? ' [remote]' : '' }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <z-field label="Autor" for="ghc-log-author">
                  <input
                    zInput
                    id="ghc-log-author"
                    name="logAuthor"
                    type="text"
                    placeholder="Name oder E-Mail..."
                    [ngModel]="logAuthor()"
                    (ngModelChange)="logAuthor.set($event)"
                  />
                </z-field>

                <z-field label="Anzahl Commits" for="ghc-log-limit">
                  <z-select>
                    <select
                      id="ghc-log-limit"
                      name="logLimit"
                      [ngModel]="logLimit()"
                      (ngModelChange)="onLogLimitChange($event)"
                    >
                      <option [ngValue]="30">30 Commits</option>
                      <option [ngValue]="60">60 Commits</option>
                      <option [ngValue]="120">120 Commits</option>
                    </select>
                  </z-select>
                </z-field>

                <div class="ghc-row-actions">
                  <button zBtn="primary" size="sm" type="submit" [loading]="loadingLog()">
                    <z-icon name="search" size="sm" />
                    Filtern
                  </button>
                  @if (hasLogFilters()) {
                    <button zBtn="ghost" size="sm" type="button" (click)="resetLogFilters()">
                      <z-icon name="close" size="sm" />
                      Zurücksetzen
                    </button>
                  }
                </div>
              </form>

              @if (logError()) {
                <z-alert status="danger" title="Commit-Historie konnte nicht geladen werden" icon="error">
                  {{ logError() }}
                </z-alert>
              }

              @if (commits().length === 0 && !loadingLog()) {
                <z-empty-state title="Keine Commits gefunden">
                  Für die aktuellen Filterkriterien wurden keine Commits gefunden.
                </z-empty-state>
              } @else if (commits().length > 0) {
                <z-table-container ariaLabel="Commit-Historie">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>SHA</th>
                        <th>Refs</th>
                        <th>Nachricht</th>
                        <th>Autor</th>
                        <th>Datum</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (entry of commits(); track entry.hash) {
                        <tr
                          class="ghc-clickable-row"
                          [class.ghc-clickable-row--selected]="selectedCommitSha() === entry.hash"
                          (click)="selectCommit(entry.hash)"
                        >
                          <td class="mono-sm" [title]="entry.hash">{{ entry.short || shortSha(entry.hash) }}</td>
                          <td>
                            <div class="ghc-row-actions">
                              @for (refBadge of parseRefBadges(entry.refs); track refBadge.label) {
                                <z-badge [status]="refBadge.status">{{ refBadge.label }}</z-badge>
                              }
                            </div>
                          </td>
                          <td>
                            <div class="ghc-row-actions">
                              <span>{{ entry.subject }}</span>
                              @if ((entry.parents?.length ?? 0) > 1) {
                                <z-badge status="neutral">Merge</z-badge>
                              }
                            </div>
                          </td>
                          <td class="body-sm z-muted" [title]="entry.email || entry.author">
                            {{ entry.author }}
                          </td>
                          <td class="body-sm z-muted" [title]="entry.date">
                            {{ entry.relativeDate || entry.date }}
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>
          </z-panel>

          <!-- Commit-Inspektor -->
          @if (selectedCommitSha()) {
            <z-panel title="Commit-Inspektor &amp; Diff">
              <div class="z-cluster" zPanelActions>
                <z-badge status="info">{{ shortSha(selectedCommitSha()) }}</z-badge>
                <button
                  zBtn="ghost"
                  size="sm"
                  type="button"
                  (click)="copySha(selectedCommitSha())"
                  title="Vollständigen SHA kopieren"
                >
                  <z-icon name="content_copy" size="sm" />
                  SHA kopieren
                </button>
                <button zBtn="ghost" size="sm" type="button" (click)="closeCommitInspector()">
                  <z-icon name="close" size="sm" />
                  Schließen
                </button>
              </div>

              <div class="ghc-section">
                @if (commitDetailError()) {
                  <z-alert status="danger" title="Commit-Details konnten nicht geladen werden" icon="error">
                    {{ commitDetailError() }}
                  </z-alert>
                }

                @if (loadingCommitDetail() && !commitDetail()) {
                  <p class="body-sm ghc-hint">Lade Commit-Details und Diff…</p>
                }

                @if (commitDetail(); as detail) {
                  <!-- Commit-Metadaten -->
                  <div class="ghc-meta-card">
                    <div class="ghc-row-actions">
                      <span class="title-sm">{{ detail.commit.subject }}</span>
                      @for (refBadge of parseRefBadges(detail.commit.refs); track refBadge.label) {
                        <z-badge [status]="refBadge.status">{{ refBadge.label }}</z-badge>
                      }
                    </div>

                    <div class="ghc-meta-grid">
                      <div class="ghc-meta-item">
                        <span class="caption z-muted">Commit-Hash</span>
                        <span class="mono-sm ghc-hash-full">{{ detail.commit.hash }}</span>
                      </div>

                      <div class="ghc-meta-item">
                        <span class="caption z-muted">Autor &amp; Datum</span>
                        <span class="body-sm">
                          {{ detail.commit.author }}
                          @if (detail.commit.email) {
                            <span class="z-muted">&lt;{{ detail.commit.email }}&gt;</span>
                          }
                          · {{ detail.commit.date }}
                          @if (detail.commit.relativeDate) {
                            <span class="z-muted">({{ detail.commit.relativeDate }})</span>
                          }
                        </span>
                      </div>

                      @if ((detail.commit.parents?.length ?? 0) > 0) {
                        <div class="ghc-meta-item">
                          <span class="caption z-muted">Eltern-Commits</span>
                          <div class="ghc-row-actions">
                            @for (parent of detail.commit.parents; track parent) {
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                class="ghc-parent-btn mono-sm"
                                [title]="parent"
                                (click)="selectCommit(parent)"
                              >
                                {{ shortSha(parent) }}
                              </button>
                            }
                          </div>
                        </div>
                      }
                    </div>

                    @if (detail.commit.body) {
                      <pre class="ghc-commit-body mono-sm">{{ detail.commit.body }}</pre>
                    }
                  </div>

                  <!-- 1-Klick Commit-Aktionen -->
                  <div class="ghc-action-bar" role="region" aria-label="Commit-Aktionen">
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="commitActionBusy() === 'cherry-pick'"
                      [disabled]="!!commitActionBusy()"
                      (click)="runCherryPick(detail.commit.hash)"
                    >
                      <z-icon name="call_split" size="sm" />
                      Cherry-Pick
                    </button>

                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="commitActionBusy() === 'revert'"
                      [disabled]="!!commitActionBusy()"
                      (click)="runRevert(detail.commit.hash)"
                    >
                      <z-icon name="undo" size="sm" />
                      Revert
                    </button>

                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!!commitActionBusy()"
                      (click)="toggleCommitBranchForm()"
                    >
                      <z-icon name="account_tree" size="sm" />
                      Branch ab Commit erstellen
                    </button>

                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="!!commitActionBusy()"
                      (click)="toggleCommitTagForm()"
                    >
                      <z-icon name="local_offer" size="sm" />
                      Tag ab Commit erstellen
                    </button>

                    <div class="ghc-reset-group">
                      <z-select>
                        <select
                          aria-label="Reset-Modus"
                          name="resetMode"
                          [ngModel]="resetMode()"
                          (ngModelChange)="resetMode.set($event)"
                        >
                          <option value="soft">Reset: soft</option>
                          <option value="mixed">Reset: mixed</option>
                          <option value="hard">Reset: hard</option>
                        </select>
                      </z-select>

                      <button
                        zBtn="danger"
                        size="sm"
                        type="button"
                        [disabled]="!!commitActionBusy()"
                        (click)="openResetConfirm()"
                      >
                        <z-icon name="restore" size="sm" />
                        Reset ausführen
                      </button>
                    </div>
                  </div>

                  <!-- Inline Reset-Bestätigung -->
                  @if (confirmResetOpen()) {
                    <div
                      class="ghc-inline-box"
                      [class.ghc-inline-box--danger]="resetMode() === 'hard'"
                      [class.ghc-inline-box--warning]="resetMode() !== 'hard'"
                      role="alertdialog"
                      aria-label="Reset bestätigen"
                    >
                      <span class="title-sm">
                        Reset (--{{ resetMode() }}) auf {{ shortSha(detail.commit.hash) }} bestätigen
                      </span>
                      <p class="body-sm ghc-hint">
                        {{ resetModeDescription(resetMode()) }}
                      </p>
                      <div class="ghc-row-actions">
                        <button
                          zBtn="danger"
                          size="sm"
                          type="button"
                          [loading]="commitActionBusy() === 'reset'"
                          (click)="confirmReset(detail.commit.hash)"
                        >
                          <z-icon name="restore" size="sm" />
                          Reset (--{{ resetMode() }}) jetzt ausführen
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          [disabled]="commitActionBusy() === 'reset'"
                          (click)="confirmResetOpen.set(false)"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </div>
                  }

                  <!-- Inline Branch ab Commit erstellen -->
                  @if (commitBranchFormOpen()) {
                    <form class="ghc-inline-box" (ngSubmit)="createBranchFromCommit(detail.commit.hash)">
                      <span class="title-sm">
                        Neuen Branch ab Commit {{ shortSha(detail.commit.hash) }} erstellen
                      </span>
                      <div class="ghc-form-grid">
                        <z-field label="Branch-Name" for="ghc-commit-branch-name">
                          <input
                            zInput
                            id="ghc-commit-branch-name"
                            name="commitBranchName"
                            type="text"
                            placeholder="z. B. hotfix/from-commit"
                            [ngModel]="commitBranchName()"
                            (ngModelChange)="commitBranchName.set($event)"
                          />
                        </z-field>
                        <div class="ghc-row-actions">
                          <button
                            zBtn="primary"
                            size="sm"
                            type="submit"
                            [loading]="commitActionBusy() === 'branch'"
                            [disabled]="!commitBranchName().trim() || !!commitActionBusy()"
                          >
                            <z-icon name="add" size="sm" />
                            Branch erstellen &amp; wechseln
                          </button>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="commitBranchFormOpen.set(false)"
                          >
                            Abbrechen
                          </button>
                        </div>
                      </div>
                    </form>
                  }

                  <!-- Inline Tag ab Commit erstellen -->
                  @if (commitTagFormOpen()) {
                    <form class="ghc-inline-box" (ngSubmit)="createTagFromCommit(detail.commit.hash)">
                      <span class="title-sm">
                        Tag ab Commit {{ shortSha(detail.commit.hash) }} erstellen
                      </span>
                      <div class="ghc-form-grid">
                        <z-field label="Tag-Name" for="ghc-commit-tag-name">
                          <input
                            zInput
                            id="ghc-commit-tag-name"
                            name="commitTagName"
                            type="text"
                            placeholder="z. B. v1.2.3"
                            [ngModel]="commitTagName()"
                            (ngModelChange)="commitTagName.set($event)"
                          />
                        </z-field>

                        <z-field label="Tag-Nachricht (optional)" for="ghc-commit-tag-msg">
                          <input
                            zInput
                            id="ghc-commit-tag-msg"
                            name="commitTagMessage"
                            type="text"
                            placeholder="Release-Hinweis"
                            [ngModel]="commitTagMessage()"
                            (ngModelChange)="commitTagMessage.set($event)"
                          />
                        </z-field>
                      </div>

                      <div class="ghc-checks-row">
                        <z-checkbox
                          [checked]="commitTagAnnotated()"
                          (checkedChange)="commitTagAnnotated.set($event)"
                        >
                          Annotated Tag (-a)
                        </z-checkbox>
                        <z-checkbox
                          [checked]="commitTagPush()"
                          (checkedChange)="commitTagPush.set($event)"
                        >
                          Direkt zum Remote pushen
                        </z-checkbox>
                      </div>

                      <div class="ghc-row-actions">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="submit"
                          [loading]="commitActionBusy() === 'tag'"
                          [disabled]="!commitTagName().trim() || !!commitActionBusy()"
                        >
                          <z-icon name="local_offer" size="sm" />
                          Tag erstellen
                        </button>
                        <button
                          zBtn="ghost"
                          size="sm"
                          type="button"
                          (click)="commitTagFormOpen.set(false)"
                        >
                          Abbrechen
                        </button>
                      </div>
                    </form>
                  }

                  @if (historyFeedback(); as fb) {
                    <div class="ghc-output-box" role="region" aria-label="Aktionsausgabe">
                      <div class="ghc-output-head">
                        <div class="z-cluster">
                          <z-icon name="terminal" size="sm" />
                          <span class="title-sm">{{ fb.title }}</span>
                          <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                            {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                          </z-badge>
                        </div>
                        <button zBtn="ghost" size="sm" type="button" (click)="historyFeedback.set(null)">
                          <z-icon name="close" size="sm" />
                          Schließen
                        </button>
                      </div>
                      @if (fb.error) {
                        <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
                      }
                      @if (fb.output) {
                        <pre class="ghc-output-pre mono-sm">{{ fb.output }}</pre>
                      }
                    </div>
                  }

                  <!-- Geänderte Dateien -->
                  <div class="ghc-section">
                    <div class="ghc-output-head">
                      <span class="title-sm">Geänderte Dateien ({{ detail.files.length }})</span>
                      <div class="ghc-row-actions">
                        <span class="ghc-stat-add">+{{ commitTotalAdditions() }}</span>
                        <span class="ghc-stat-del">-{{ commitTotalDeletions() }}</span>
                      </div>
                    </div>

                    @if (detail.files.length === 0) {
                      <p class="body-sm ghc-hint">Keine Dateiänderungen in diesem Commit enthalten.</p>
                    } @else {
                      <z-table-container ariaLabel="Geänderte Dateien im Commit">
                        <table zTable>
                          <thead>
                            <tr>
                              <th>Status</th>
                              <th>Dateipfad</th>
                              <th>Zeilen</th>
                            </tr>
                          </thead>
                          <tbody>
                            @for (file of detail.files; track file.path) {
                              <tr>
                                <td>
                                  <z-badge [status]="fileStatusBadge(file.status)">
                                    {{ file.status }}
                                  </z-badge>
                                </td>
                                <td class="mono-sm">
                                  @if (file.oldPath && file.oldPath !== file.path) {
                                    <span class="z-muted">{{ file.oldPath }} → </span>
                                  }
                                  {{ file.path }}
                                </td>
                                <td>
                                  <div class="ghc-row-actions">
                                    <span class="ghc-stat-add">+{{ file.additions }}</span>
                                    <span class="ghc-stat-del">-{{ file.deletions }}</span>
                                  </div>
                                </td>
                              </tr>
                            }
                          </tbody>
                        </table>
                      </z-table-container>
                    }
                  </div>

                  <!-- Unified Diff -->
                  <div class="ghc-section">
                    <span class="title-sm">Unified Diff</span>
                    @if (commitDiffLines().length === 0) {
                      <z-empty-state title="Kein Diff verfügbar">
                        Für diesen Commit liegt keine Text-Differenz vor (z. B. leerer Commit oder Binärdateien).
                      </z-empty-state>
                    } @else {
                      <div class="ghc-diff-viewer" role="region" aria-label="Commit Unified Diff">
                        @for (line of commitDiffLines(); track line.index) {
                          <pre
                            class="ghc-diff-line mono-sm"
                            [class.ghc-diff-line--add]="line.kind === 'add'"
                            [class.ghc-diff-line--del]="line.kind === 'del'"
                            [class.ghc-diff-line--hunk]="line.kind === 'hunk'"
                            [class.ghc-diff-line--meta]="line.kind === 'meta'"
                          >{{ line.text || ' ' }}</pre>
                        }
                      </div>
                    }
                  </div>
                }
              </div>
            </z-panel>
          }
        }

        <!-- ================================================================ -->
        <!-- MODE 2: BRANCHES, MERGE, REBASE & STASH-MANAGER                  -->
        <!-- ================================================================ -->
        @if (mode() === 'branches-stash') {
          <!-- Branch-Erstellung -->
          <z-panel title="Neuen Branch erstellen">
            <form class="ghc-form-grid" (ngSubmit)="createAndCheckoutBranch()">
              <z-field
                label="Neuer Branch-Name"
                for="ghc-new-branch-name"
                hint="Erstellt den Branch lokal und checkt ihn direkt aus"
              >
                <input
                  zInput
                  id="ghc-new-branch-name"
                  name="newBranchName"
                  type="text"
                  placeholder="feature/mein-feature"
                  [ngModel]="newBranchName()"
                  (ngModelChange)="newBranchName.set($event)"
                />
              </z-field>

              <z-field
                label="Startpunkt / Basis-Ref (optional)"
                for="ghc-new-branch-start"
                hint="Leer lassen für aktuellen HEAD"
              >
                <input
                  zInput
                  id="ghc-new-branch-start"
                  name="newBranchStartPoint"
                  type="text"
                  placeholder="main"
                  [ngModel]="newBranchStartPoint()"
                  (ngModelChange)="newBranchStartPoint.set($event)"
                />
              </z-field>

              <div class="ghc-row-actions">
                <button
                  zBtn="primary"
                  type="submit"
                  [loading]="creatingBranch()"
                  [disabled]="!newBranchName().trim() || creatingBranch() || !!branchActionKey()"
                >
                  <z-icon name="add" size="sm" />
                  Erstellen &amp; auschecken
                </button>
              </div>
            </form>
          </z-panel>

          <!-- Branch-Tabelle mit Merge, Rebase, Umbenennen & Löschen -->
          <z-panel title="Branches, Merge &amp; Rebase">
            <div class="z-cluster" zPanelActions>
              @if (currentBranchName()) {
                <z-badge status="success" [dot]="true">Aktiv: {{ currentBranchName() }}</z-badge>
              }
              <z-badge status="neutral">{{ filteredBranches().length }} Branch(es)</z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingBranches()"
                (click)="loadBranches()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              <div class="ghc-toolbar">
                <div class="ghc-row-actions">
                  <input
                    zInput
                    aria-label="Branches filtern"
                    name="branchSearch"
                    type="text"
                    placeholder="Branches durchsuchen..."
                    [ngModel]="branchSearch()"
                    (ngModelChange)="branchSearch.set($event)"
                  />
                  <z-checkbox
                    [checked]="showRemoteBranches()"
                    (checkedChange)="showRemoteBranches.set($event)"
                  >
                    Remote-Branches anzeigen
                  </z-checkbox>
                </div>

                <div class="ghc-checks-row" role="group" aria-label="Merge-Optionen">
                  <span class="caption z-muted">Merge-Optionen:</span>
                  <z-checkbox
                    [checked]="mergeNoFf()"
                    (checkedChange)="onMergeNoFfChange($event)"
                  >
                    --no-ff
                  </z-checkbox>
                  <z-checkbox
                    [checked]="mergeSquash()"
                    (checkedChange)="onMergeSquashChange($event)"
                  >
                    --squash
                  </z-checkbox>
                </div>
              </div>

              @if (branchesError()) {
                <z-alert status="danger" title="Branches konnten nicht geladen werden" icon="error">
                  {{ branchesError() }}
                </z-alert>
              }

              <!-- Inline Umbenennen -->
              @if (renamingBranch(); as oldName) {
                <form class="ghc-inline-box" (ngSubmit)="submitRenameBranch()">
                  <span class="title-sm">Branch „{{ oldName }}“ umbenennen</span>
                  <div class="ghc-form-grid">
                    <z-field label="Neuer Branch-Name" for="ghc-rename-branch-input">
                      <input
                        zInput
                        id="ghc-rename-branch-input"
                        name="renameBranchTarget"
                        type="text"
                        [ngModel]="renameBranchTarget()"
                        (ngModelChange)="renameBranchTarget.set($event)"
                      />
                    </z-field>
                    <div class="ghc-row-actions">
                      <button
                        zBtn="primary"
                        size="sm"
                        type="submit"
                        [loading]="branchActionKey() === 'rename:' + oldName"
                        [disabled]="!renameBranchTarget().trim() || renameBranchTarget().trim() === oldName"
                      >
                        <z-icon name="check" size="sm" />
                        Umbenennen speichern
                      </button>
                      <button zBtn="ghost" size="sm" type="button" (click)="cancelRenameBranch()">
                        Abbrechen
                      </button>
                    </div>
                  </div>
                </form>
              }

              <!-- Inline Löschen mit Force & Remote-Token Option -->
              @if (deletingBranch(); as delBranch) {
                <div class="ghc-inline-box ghc-inline-box--danger" role="alertdialog" aria-label="Branch löschen">
                  <span class="title-sm">Branch „{{ delBranch.name }}“ löschen</span>
                  <p class="body-sm ghc-hint">
                    Lokaler Branch wird entfernt. Mit aktivierter Remote-Option wird der Branch zusätzlich per Forge-Token auf dem Remote gelöscht.
                  </p>
                  <div class="ghc-checks-row">
                    <z-checkbox
                      [checked]="deleteBranchForce()"
                      (checkedChange)="deleteBranchForce.set($event)"
                    >
                      Force löschen (-D)
                    </z-checkbox>
                    <z-checkbox
                      [checked]="deleteBranchRemote()"
                      (checkedChange)="deleteBranchRemote.set($event)"
                    >
                      Auch auf Remote löschen (Token)
                    </z-checkbox>
                    @if (deleteBranchRemote()) {
                      <z-checkbox
                        [checked]="useTokenHttps()"
                        (checkedChange)="useTokenHttps.set($event)"
                      >
                        Token-Auth über HTTPS erzwingen
                      </z-checkbox>
                    }
                  </div>
                  @if (deleteBranchRemote() && instances().length > 0) {
                    <div class="ghc-form-grid">
                      <z-field label="Forge-Instanz (Override)" for="ghc-del-branch-inst">
                        <z-select>
                          <select
                            id="ghc-del-branch-inst"
                            name="selectedInstanceIdBranch"
                            [ngModel]="selectedInstanceId()"
                            (ngModelChange)="selectedInstanceId.set($event)"
                          >
                            <option value="">Automatisch erkannt</option>
                            @for (inst of instances(); track inst.id) {
                              <option [value]="inst.id">
                                {{ inst.name }} ({{ inst.provider }})
                              </option>
                            }
                          </select>
                        </z-select>
                      </z-field>
                    </div>
                  }
                  <div class="ghc-row-actions">
                    <button
                      zBtn="danger"
                      size="sm"
                      type="button"
                      [loading]="branchActionKey() === 'delete:' + delBranch.fullRef"
                      (click)="confirmDeleteBranch()"
                    >
                      <z-icon name="delete" size="sm" />
                      Branch endgültig löschen
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="cancelDeleteBranch()">
                      Abbrechen
                    </button>
                  </div>
                </div>
              }

              @if (branchFeedback(); as fb) {
                <div class="ghc-output-box" role="region" aria-label="Branch-Aktionsausgabe">
                  <div class="ghc-output-head">
                    <div class="z-cluster">
                      <z-icon name="terminal" size="sm" />
                      <span class="title-sm">{{ fb.title }}</span>
                      <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                        {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                      </z-badge>
                    </div>
                    <button zBtn="ghost" size="sm" type="button" (click)="branchFeedback.set(null)">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                  @if (fb.error) {
                    <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
                  }
                  @if (fb.output) {
                    <pre class="ghc-output-pre mono-sm">{{ fb.output }}</pre>
                  }
                </div>
              }

              @if (filteredBranches().length === 0 && !loadingBranches()) {
                <z-empty-state title="Keine Branches gefunden">
                  Es wurden keine passenden lokalen oder Remote-Branches gefunden.
                </z-empty-state>
              } @else if (filteredBranches().length > 0) {
                <z-table-container ariaLabel="Lokale und Remote-Branches">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Branch</th>
                        <th>Upstream &amp; Tracking</th>
                        <th>Letzter Commit</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (b of filteredBranches(); track b.fullRef) {
                        <tr>
                          <td>
                            <div class="ghc-row-actions">
                              <span class="mono-sm">{{ b.name }}</span>
                              @if (b.current) {
                                <z-badge status="success" [dot]="true">Aktiv</z-badge>
                              }
                              <z-badge [status]="b.remote ? 'neutral' : 'info'">
                                {{ b.remote ? 'Remote' : 'Lokal' }}
                              </z-badge>
                            </div>
                          </td>
                          <td>
                            <div class="ghc-cell-stack">
                              <span class="mono-sm z-muted">{{ b.upstream || '—' }}</span>
                              @if (b.trackStatus) {
                                <div>
                                  <z-badge [status]="trackStatusBadge(b.trackStatus)">
                                    {{ b.trackStatus }}
                                  </z-badge>
                                </div>
                              }
                            </div>
                          </td>
                          <td>
                            <div class="ghc-cell-stack">
                              <div class="ghc-row-actions">
                                @if (b.commitSha) {
                                  <span class="mono-sm">{{ shortSha(b.commitSha) }}</span>
                                }
                                <span class="body-sm">{{ b.commitSubject || '—' }}</span>
                              </div>
                              @if (b.commitDate) {
                                <span class="caption z-muted">{{ b.commitDate }}</span>
                              }
                            </div>
                          </td>
                          <td>
                            <div class="ghc-row-actions">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="branchActionKey() === 'checkout:' + b.fullRef"
                                [disabled]="b.current || !!branchActionKey()"
                                (click)="checkoutBranch(b)"
                              >
                                <z-icon name="swap_horiz" size="sm" />
                                Checkout
                              </button>

                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="branchActionKey() === 'merge:' + b.fullRef"
                                [disabled]="b.current || !!branchActionKey()"
                                (click)="runMergeBranch(b)"
                              >
                                <z-icon name="call_merge" size="sm" />
                                Merge
                              </button>

                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="branchActionKey() === 'rebase:' + b.fullRef"
                                [disabled]="b.current || !!branchActionKey()"
                                (click)="runRebaseBranch(b)"
                              >
                                <z-icon name="compare_arrows" size="sm" />
                                Rebase darauf
                              </button>

                              @if (!b.remote) {
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  [disabled]="!!branchActionKey()"
                                  (click)="startRenameBranch(b.name)"
                                >
                                  <z-icon name="edit" size="sm" />
                                  Umbenennen
                                </button>
                              }

                              <button
                                zBtn="danger"
                                size="sm"
                                type="button"
                                [disabled]="b.current || !!branchActionKey()"
                                (click)="startDeleteBranch(b)"
                              >
                                <z-icon name="delete" size="sm" />
                                Löschen
                              </button>
                            </div>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>
          </z-panel>

          <!-- Stash-Manager -->
          <z-panel title="Stash-Manager">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ stashes().length }} Stash(es)</z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingStashes()"
                (click)="loadStashes()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              <form class="ghc-section" (ngSubmit)="runCreateStash()">
                <div class="ghc-form-grid">
                  <z-field
                    label="Stash-Nachricht (optional)"
                    for="ghc-stash-message"
                    hint="Hilft beim späteren Wiederfinden gespeicherter Arbeitsstände"
                  >
                    <input
                      zInput
                      id="ghc-stash-message"
                      name="stashMessage"
                      type="text"
                      placeholder="WIP: Zwischenstand vor Branch-Wechsel"
                      [ngModel]="stashMessage()"
                      (ngModelChange)="stashMessage.set($event)"
                    />
                  </z-field>

                  <div class="ghc-row-actions">
                    <button
                      zBtn="primary"
                      type="submit"
                      [loading]="creatingStash()"
                      [disabled]="creatingStash() || !!stashActionKey()"
                    >
                      <z-icon name="archive" size="sm" />
                      Änderungen stashen
                    </button>
                  </div>
                </div>

                <div class="ghc-checks-row" role="group" aria-label="Stash-Optionen">
                  <z-checkbox
                    [checked]="stashIncludeUntracked()"
                    (checkedChange)="stashIncludeUntracked.set($event)"
                  >
                    Untracked-Dateien einschließen (-u)
                  </z-checkbox>
                  <z-checkbox
                    [checked]="stashKeepIndex()"
                    (checkedChange)="stashKeepIndex.set($event)"
                  >
                    Gestagte Änderungen im Index behalten (--keep-index)
                  </z-checkbox>
                </div>
              </form>

              @if (stashesError()) {
                <z-alert status="danger" title="Stashes konnten nicht geladen werden" icon="error">
                  {{ stashesError() }}
                </z-alert>
              }

              @if (confirmDropStashRef(); as dropRef) {
                <div class="ghc-inline-box ghc-inline-box--danger" role="alertdialog" aria-label="Stash verwerfen">
                  <span class="title-sm">Stash {{ dropRef }} dauerhaft verwerfen?</span>
                  <p class="body-sm ghc-hint">
                    Der gespeicherte Stash wird unwiderruflich aus der Stash-Liste gelöscht.
                  </p>
                  <div class="ghc-row-actions">
                    <button
                      zBtn="danger"
                      size="sm"
                      type="button"
                      [loading]="stashActionKey() === 'drop:' + dropRef"
                      (click)="runStashAction(dropRef, 'drop')"
                    >
                      <z-icon name="delete" size="sm" />
                      Drop bestätigen
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="confirmDropStashRef.set('')">
                      Abbrechen
                    </button>
                  </div>
                </div>
              }

              @if (stashFeedback(); as fb) {
                <div class="ghc-output-box" role="region" aria-label="Stash-Aktionsausgabe">
                  <div class="ghc-output-head">
                    <div class="z-cluster">
                      <z-icon name="terminal" size="sm" />
                      <span class="title-sm">{{ fb.title }}</span>
                      <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                        {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                      </z-badge>
                    </div>
                    <button zBtn="ghost" size="sm" type="button" (click)="stashFeedback.set(null)">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                  @if (fb.error) {
                    <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
                  }
                  @if (fb.output) {
                    <pre class="ghc-output-pre mono-sm">{{ fb.output }}</pre>
                  }
                </div>
              }

              @if (stashes().length === 0 && !loadingStashes()) {
                <z-empty-state title="Keine Stashes vorhanden">
                  Aktuell sind keine zwischengespeicherten Arbeitsstände in diesem Repository vorhanden.
                </z-empty-state>
              } @else if (stashes().length > 0) {
                <z-table-container ariaLabel="Git-Stashes">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Ref</th>
                        <th>Branch</th>
                        <th>Nachricht</th>
                        <th>Datum</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (st of stashes(); track st.ref) {
                        <tr>
                          <td class="mono-sm">{{ st.ref }}</td>
                          <td>
                            @if (st.branch) {
                              <z-badge status="info">{{ st.branch }}</z-badge>
                            } @else {
                              <span class="z-muted">—</span>
                            }
                          </td>
                          <td>{{ st.message }}</td>
                          <td class="body-sm z-muted">{{ st.date || '—' }}</td>
                          <td>
                            <div class="ghc-row-actions">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="loadingStashDiff() && selectedStashRef() === st.ref"
                                (click)="viewStashDiff(st.ref)"
                              >
                                <z-icon name="visibility" size="sm" />
                                Diff ansehen
                              </button>

                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="stashActionKey() === 'apply:' + st.ref"
                                [disabled]="!!stashActionKey()"
                                (click)="runStashAction(st.ref, 'apply')"
                              >
                                <z-icon name="unarchive" size="sm" />
                                Apply
                              </button>

                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                [loading]="stashActionKey() === 'pop:' + st.ref"
                                [disabled]="!!stashActionKey()"
                                (click)="runStashAction(st.ref, 'pop')"
                              >
                                <z-icon name="play_arrow" size="sm" />
                                Pop
                              </button>

                              <button
                                zBtn="danger"
                                size="sm"
                                type="button"
                                [disabled]="!!stashActionKey()"
                                (click)="confirmDropStashRef.set(st.ref)"
                              >
                                <z-icon name="delete" size="sm" />
                                Drop
                              </button>
                            </div>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <!-- Stash Diff Viewer -->
              @if (selectedStashRef()) {
                <div class="ghc-inline-box" role="region" aria-label="Stash-Diff">
                  <div class="ghc-output-head">
                    <div class="z-cluster">
                      <span class="title-sm">Stash-Diff</span>
                      <z-badge status="info">{{ selectedStashRef() }}</z-badge>
                    </div>
                    <button zBtn="ghost" size="sm" type="button" (click)="closeStashDiff()">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>

                  @if (stashDiffError()) {
                    <z-alert status="danger" title="Stash-Diff konnte nicht geladen werden" icon="error">
                      {{ stashDiffError() }}
                    </z-alert>
                  } @else if (loadingStashDiff()) {
                    <p class="body-sm ghc-hint">Lade Stash-Diff…</p>
                  } @else if (stashDiffLines().length === 0) {
                    <p class="body-sm ghc-hint">Keine Diff-Ausgabe für diesen Stash vorhanden.</p>
                  } @else {
                    <div class="ghc-diff-viewer">
                      @for (line of stashDiffLines(); track line.index) {
                        <pre
                          class="ghc-diff-line mono-sm"
                          [class.ghc-diff-line--add]="line.kind === 'add'"
                          [class.ghc-diff-line--del]="line.kind === 'del'"
                          [class.ghc-diff-line--hunk]="line.kind === 'hunk'"
                          [class.ghc-diff-line--meta]="line.kind === 'meta'"
                        >{{ line.text || ' ' }}</pre>
                      }
                    </div>
                  }
                </div>
              }
            </div>
          </z-panel>
        }

        <!-- ================================================================ -->
        <!-- MODE 3: REMOTES, SUBMODULES & TAGS                               -->
        <!-- ================================================================ -->
        @if (mode() === 'remotes-tags') {
          <!-- Remotes -->
          <z-panel title="Remotes verwalten">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ remotes().length }} Remote(s)</z-badge>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingRemotes()"
                (click)="loadRemotes()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              <form class="ghc-section" (ngSubmit)="runSaveRemote()">
                <div class="ghc-form-grid">
                  <z-field label="Remote-Name" for="ghc-remote-name" hint="z. B. origin oder upstream">
                    <input
                      zInput
                      id="ghc-remote-name"
                      name="remoteName"
                      type="text"
                      placeholder="upstream"
                      [ngModel]="remoteName()"
                      (ngModelChange)="onRemoteNameChange($event)"
                    />
                  </z-field>

                  <z-field
                    label="Remote-URL"
                    for="ghc-remote-url"
                    hint="HTTPS- oder SSH-Repository-URL"
                  >
                    <input
                      zInput
                      id="ghc-remote-url"
                      name="remoteUrl"
                      type="text"
                      placeholder="https://github.com/org/repo.git"
                      [ngModel]="remoteUrl()"
                      (ngModelChange)="remoteUrl.set($event)"
                    />
                  </z-field>

                  <div class="ghc-row-actions">
                    <button
                      zBtn="primary"
                      type="submit"
                      [loading]="savingRemote()"
                      [disabled]="!remoteName().trim() || !remoteUrl().trim() || savingRemote()"
                    >
                      <z-icon [name]="remoteUpdateMode() ? 'edit' : 'add'" size="sm" />
                      {{ remoteUpdateMode() ? 'Remote aktualisieren' : 'Remote hinzufügen' }}
                    </button>
                    @if (remoteUpdateMode()) {
                      <button zBtn="ghost" size="sm" type="button" (click)="resetRemoteForm()">
                        Abbrechen
                      </button>
                    }
                  </div>
                </div>

                <div class="ghc-checks-row">
                  <z-checkbox
                    [checked]="remoteUpdateMode()"
                    (checkedChange)="remoteUpdateMode.set($event)"
                  >
                    Bestehendes Remote überschreiben (git remote set-url)
                  </z-checkbox>
                </div>
              </form>

              @if (remotesError()) {
                <z-alert status="danger" title="Remotes konnten nicht geladen werden" icon="error">
                  {{ remotesError() }}
                </z-alert>
              }

              @if (confirmDeleteRemoteName(); as delRemote) {
                <div class="ghc-inline-box ghc-inline-box--danger" role="alertdialog" aria-label="Remote entfernen">
                  <span class="title-sm">Remote „{{ delRemote }}“ wirklich entfernen?</span>
                  <p class="body-sm ghc-hint">
                    Das Remote und dessen Tracking-Referenzen werden aus der lokalen Git-Konfiguration entfernt.
                  </p>
                  <div class="ghc-row-actions">
                    <button
                      zBtn="danger"
                      size="sm"
                      type="button"
                      [loading]="deletingRemoteName() === delRemote"
                      (click)="confirmDeleteRemote(delRemote)"
                    >
                      <z-icon name="delete" size="sm" />
                      Remote entfernen
                    </button>
                    <button zBtn="ghost" size="sm" type="button" (click)="confirmDeleteRemoteName.set('')">
                      Abbrechen
                    </button>
                  </div>
                </div>
              }

              @if (remotes().length === 0 && !loadingRemotes()) {
                <z-empty-state title="Keine Remotes konfiguriert">
                  Füge über das Formular oben ein Git-Remote (z. B. origin oder upstream) hinzu.
                </z-empty-state>
              } @else if (remotes().length > 0) {
                <z-table-container ariaLabel="Konfigurierte Git-Remotes">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Name</th>
                        <th>Fetch-URL</th>
                        <th>Push-URL</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (rem of remotes(); track rem.name) {
                        <tr>
                          <td>
                            <div class="ghc-row-actions">
                              <span class="mono-sm">{{ rem.name }}</span>
                              @if (rem.name === 'origin') {
                                <z-badge status="info">Standard</z-badge>
                              }
                            </div>
                          </td>
                          <td class="mono-sm ghc-url-text">{{ rem.fetchUrl || '—' }}</td>
                          <td class="mono-sm ghc-url-text">{{ rem.pushUrl || rem.fetchUrl || '—' }}</td>
                          <td>
                            <div class="ghc-row-actions">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                (click)="editRemote(rem)"
                              >
                                <z-icon name="edit" size="sm" />
                                Bearbeiten
                              </button>
                              <button
                                zBtn="danger"
                                size="sm"
                                type="button"
                                [disabled]="!!deletingRemoteName()"
                                (click)="confirmDeleteRemoteName.set(rem.name)"
                              >
                                <z-icon name="delete" size="sm" />
                                Entfernen
                              </button>
                            </div>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>
          </z-panel>

          <!-- Submodules -->
          <z-panel title="Submodules">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ submodules().length }} Submodule(s)</z-badge>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="updatingSubmodules()"
                [disabled]="updatingSubmodules()"
                (click)="runUpdateSubmodules()"
              >
                <z-icon name="sync" size="sm" />
                Submodules aktualisieren (--init --recursive)
              </button>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingSubmodules()"
                (click)="loadSubmodules()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              @if (submodulesError()) {
                <z-alert status="danger" title="Submodules konnten nicht geladen werden" icon="error">
                  {{ submodulesError() }}
                </z-alert>
              }

              @if (submoduleFeedback(); as fb) {
                <div class="ghc-output-box" role="region" aria-label="Submodule-Ausgabe">
                  <div class="ghc-output-head">
                    <div class="z-cluster">
                      <z-icon name="terminal" size="sm" />
                      <span class="title-sm">{{ fb.title }}</span>
                      <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                        {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                      </z-badge>
                    </div>
                    <button zBtn="ghost" size="sm" type="button" (click)="submoduleFeedback.set(null)">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                  @if (fb.error) {
                    <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
                  }
                  @if (fb.output) {
                    <pre class="ghc-output-pre mono-sm">{{ fb.output }}</pre>
                  }
                </div>
              }

              @if (submodules().length === 0 && !loadingSubmodules()) {
                <z-empty-state title="Keine Submodules erkannt">
                  Dieses Repository enthält derzeit keine konfigurierten Git-Submodules.
                </z-empty-state>
              } @else if (submodules().length > 0) {
                <z-table-container ariaLabel="Git-Submodules">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Pfad</th>
                        <th>Commit</th>
                        <th>Status</th>
                        <th>Beschreibung</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (sub of submodules(); track sub.path) {
                        <tr>
                          <td class="mono-sm">{{ sub.path }}</td>
                          <td class="mono-sm z-muted" [title]="sub.sha">{{ shortSha(sub.sha) }}</td>
                          <td>
                            <z-badge [status]="submoduleStatusBadge(sub.status)" [dot]="true">
                              {{ submoduleStatusLabel(sub.status) }}
                            </z-badge>
                          </td>
                          <td class="body-sm z-muted">{{ sub.desc || '—' }}</td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>
          </z-panel>

          <!-- Tags -->
          <z-panel title="Git-Tags erstellen, pushen &amp; löschen">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">{{ localTags().length }} Tag(s) lokal</z-badge>
              @if (syncStatus()?.latestTag; as latest) {
                <z-badge status="info">Aktuellster Tag: {{ latest }}</z-badge>
              }
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingSyncStatus()"
                (click)="loadSyncStatus()"
              >
                <z-icon name="refresh" size="sm" />
                Aktualisieren
              </button>
            </div>

            <div class="ghc-section">
              @if (syncStatusError()) {
                <z-alert status="danger" title="Tag-Status konnte nicht geladen werden" icon="error">
                  {{ syncStatusError() }}
                </z-alert>
              }

              <!-- Token / Forge-Instanz Optionen für Remote-Push & Remote-Delete -->
              <div class="ghc-form-grid">
                <z-field
                  label="Forge-Instanz (Override für Remote-Aktionen)"
                  for="ghc-tag-instance-override"
                  hint="Wird beim Tag-Push und beim Remote-Löschen mit Token verwendet"
                >
                  <z-select>
                    <select
                      id="ghc-tag-instance-override"
                      name="selectedInstanceIdTag"
                      [ngModel]="selectedInstanceId()"
                      (ngModelChange)="selectedInstanceId.set($event)"
                    >
                      <option value="">Standard: Automatisch erkannt</option>
                      @for (inst of instances(); track inst.id) {
                        <option [value]="inst.id">
                          {{ inst.name }} ({{ inst.provider }} · {{ inst.baseUrl }}){{ inst.hasToken ? '' : ' · ohne Token' }}
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>

                <div class="ghc-auth-box">
                  <z-checkbox
                    [checked]="useTokenHttps()"
                    (checkedChange)="useTokenHttps.set($event)"
                  >
                    Token-Auth über HTTPS erzwingen
                  </z-checkbox>
                  <p class="caption ghc-hint">
                    Ermöglicht Tag-Push und Remote-Tag-Löschung auch für SSH-Remotes direkt über den gespeicherten Forge-PAT.
                  </p>
                </div>
              </div>

              <!-- Tag erstellen & pushen -->
              <form class="ghc-section" (ngSubmit)="runCreateTag()">
                <div class="ghc-form-grid">
                  <z-field label="Tag-Name" for="ghc-tag-name" hint="z. B. v1.4.0">
                    <input
                      zInput
                      id="ghc-tag-name"
                      name="tagName"
                      type="text"
                      placeholder="v1.0.0"
                      [ngModel]="tagName()"
                      (ngModelChange)="tagName.set($event)"
                    />
                  </z-field>

                  <z-field
                    label="Ziel-Ref / Commit (optional)"
                    for="ghc-tag-target"
                    hint="Leer lassen für aktuellen HEAD"
                  >
                    <input
                      zInput
                      id="ghc-tag-target"
                      name="tagTargetRef"
                      type="text"
                      placeholder="HEAD"
                      [ngModel]="tagTargetRef()"
                      (ngModelChange)="tagTargetRef.set($event)"
                    />
                  </z-field>

                  <z-field
                    label="Tag-Nachricht (optional)"
                    for="ghc-tag-message"
                    hint="Empfohlen für Annotated Tags"
                  >
                    <input
                      zInput
                      id="ghc-tag-message"
                      name="tagMessage"
                      type="text"
                      placeholder="Release v1.0.0"
                      [ngModel]="tagMessage()"
                      (ngModelChange)="tagMessage.set($event)"
                    />
                  </z-field>
                </div>

                <div class="ghc-checks-row" role="group" aria-label="Tag-Optionen">
                  <z-checkbox
                    [checked]="tagAnnotated()"
                    (checkedChange)="tagAnnotated.set($event)"
                  >
                    Annotated Tag (-a)
                  </z-checkbox>
                  <z-checkbox
                    [checked]="tagPush()"
                    (checkedChange)="tagPush.set($event)"
                  >
                    Direkt zum Remote pushen (mit Token)
                  </z-checkbox>
                </div>

                <div class="ghc-row-actions">
                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="creatingTag()"
                    [disabled]="!tagName().trim() || creatingTag()"
                  >
                    <z-icon name="local_offer" size="sm" />
                    {{ tagPush() ? 'Tag erstellen &amp; pushen' : 'Tag lokal erstellen' }}
                  </button>
                </div>
              </form>

              <!-- Inline Tag-Löschung -->
              @if (deletingTagName(); as delTag) {
                <div class="ghc-inline-box ghc-inline-box--danger" role="alertdialog" aria-label="Tag löschen">
                  <span class="title-sm">Tag „{{ delTag }}“ löschen</span>
                  <div class="ghc-checks-row">
                    <z-checkbox
                      [checked]="deleteTagRemote()"
                      (checkedChange)="deleteTagRemote.set($event)"
                    >
                      Auch auf Remote löschen (mit Token)
                    </z-checkbox>
                  </div>
                  @if (deleteTagRemote()) {
                    <div class="ghc-form-grid">
                      <z-field label="Remote-Name" for="ghc-del-tag-remote">
                        <input
                          zInput
                          id="ghc-del-tag-remote"
                          name="deleteTagRemoteName"
                          type="text"
                          placeholder="origin"
                          [ngModel]="deleteTagRemoteName()"
                          (ngModelChange)="deleteTagRemoteName.set($event)"
                        />
                      </z-field>
                    </div>
                  }
                  <div class="ghc-row-actions">
                    <button
                      zBtn="danger"
                      size="sm"
                      type="button"
                      [loading]="deletingTagBusy()"
                      (click)="confirmDeleteTag(delTag)"
                    >
                      <z-icon name="delete" size="sm" />
                      Tag löschen bestätigen
                    </button>
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [disabled]="deletingTagBusy()"
                      (click)="cancelDeleteTag()"
                    >
                      Abbrechen
                    </button>
                  </div>
                </div>
              }

              @if (tagFeedback(); as fb) {
                <div class="ghc-output-box" role="region" aria-label="Tag-Aktionsausgabe">
                  <div class="ghc-output-head">
                    <div class="z-cluster">
                      <z-icon name="local_offer" size="sm" />
                      <span class="title-sm">{{ fb.title }}</span>
                      <z-badge [status]="fb.ok ? 'success' : 'danger'" [dot]="true">
                        {{ fb.ok ? 'Erfolgreich' : 'Fehlgeschlagen' }}
                      </z-badge>
                    </div>
                    <button zBtn="ghost" size="sm" type="button" (click)="tagFeedback.set(null)">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>
                  @if (fb.error) {
                    <z-alert status="danger" title="Fehler" icon="error">{{ fb.error }}</z-alert>
                  }
                  @if (fb.output) {
                    <pre class="ghc-output-pre mono-sm">{{ fb.output }}</pre>
                  }
                </div>
              }

              @if (localTags().length === 0 && !loadingSyncStatus()) {
                <z-empty-state title="Keine lokalen Tags vorhanden">
                  Erstelle oben einen neuen Git-Tag, um Releases oder Meilensteine zu markieren.
                </z-empty-state>
              } @else if (localTags().length > 0) {
                <z-table-container ariaLabel="Lokale Git-Tags">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Tag</th>
                        <th>Hinweis</th>
                        <th>Aktion</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (tag of localTags(); track tag) {
                        <tr>
                          <td class="mono-sm">{{ tag }}</td>
                          <td>
                            @if (tag === syncStatus()?.latestTag) {
                              <z-badge status="info">Neuester Tag</z-badge>
                            } @else {
                              <z-badge status="neutral">Lokal</z-badge>
                            }
                          </td>
                          <td>
                            <button
                              zBtn="danger"
                              size="sm"
                              type="button"
                              [disabled]="deletingTagBusy()"
                              (click)="startDeleteTag(tag)"
                            >
                              <z-icon name="delete" size="sm" />
                              Löschen
                            </button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </div>
          </z-panel>
        }
      }
    </div>
  `,
})
export class GitHistoryBranchesComponent {
  readonly mode = input<GitHistoryBranchesMode>('history');
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  // Shared auth override state for remote operations (branch/tag push & delete)
  readonly selectedInstanceId = signal<string>('');
  readonly useTokenHttps = signal<boolean>(false);

  // ============================================================================
  // Mode 1: History & Commit Inspector state
  // ============================================================================
  readonly logQuery = signal<string>('');
  readonly logBranch = signal<string>('');
  readonly logAuthor = signal<string>('');
  readonly logLimit = signal<number>(30);
  readonly commits = signal<CommitLogEntry[]>([]);
  readonly loadingLog = signal<boolean>(false);
  readonly logError = signal<string>('');

  readonly selectedCommitSha = signal<string>('');
  readonly commitDetail = signal<CommitDetail | null>(null);
  readonly loadingCommitDetail = signal<boolean>(false);
  readonly commitDetailError = signal<string>('');

  readonly commitActionBusy = signal<string>('');
  readonly resetMode = signal<ResetMode>('mixed');
  readonly confirmResetOpen = signal<boolean>(false);
  readonly commitBranchFormOpen = signal<boolean>(false);
  readonly commitBranchName = signal<string>('');
  readonly commitTagFormOpen = signal<boolean>(false);
  readonly commitTagName = signal<string>('');
  readonly commitTagMessage = signal<string>('');
  readonly commitTagAnnotated = signal<boolean>(true);
  readonly commitTagPush = signal<boolean>(false);
  readonly historyFeedback = signal<ActionFeedback | null>(null);

  // ============================================================================
  // Mode 2: Branches, Merge, Rebase & Stashes state
  // ============================================================================
  readonly branches = signal<LocalBranchInfo[]>([]);
  readonly loadingBranches = signal<boolean>(false);
  readonly branchesError = signal<string>('');
  readonly branchSearch = signal<string>('');
  readonly showRemoteBranches = signal<boolean>(true);

  readonly newBranchName = signal<string>('');
  readonly newBranchStartPoint = signal<string>('');
  readonly creatingBranch = signal<boolean>(false);

  readonly mergeNoFf = signal<boolean>(false);
  readonly mergeSquash = signal<boolean>(false);
  readonly branchActionKey = signal<string>('');
  readonly branchFeedback = signal<ActionFeedback | null>(null);

  readonly renamingBranch = signal<string>('');
  readonly renameBranchTarget = signal<string>('');

  readonly deletingBranch = signal<LocalBranchInfo | null>(null);
  readonly deleteBranchForce = signal<boolean>(false);
  readonly deleteBranchRemote = signal<boolean>(false);

  readonly stashes = signal<StashEntry[]>([]);
  readonly loadingStashes = signal<boolean>(false);
  readonly stashesError = signal<string>('');
  readonly stashMessage = signal<string>('');
  readonly stashIncludeUntracked = signal<boolean>(false);
  readonly stashKeepIndex = signal<boolean>(false);
  readonly creatingStash = signal<boolean>(false);
  readonly stashActionKey = signal<string>('');
  readonly confirmDropStashRef = signal<string>('');
  readonly stashFeedback = signal<ActionFeedback | null>(null);

  readonly selectedStashRef = signal<string>('');
  readonly stashDiffText = signal<string>('');
  readonly loadingStashDiff = signal<boolean>(false);
  readonly stashDiffError = signal<string>('');

  // ============================================================================
  // Mode 3: Remotes, Submodules & Tags state
  // ============================================================================
  readonly remotes = signal<RemoteEntry[]>([]);
  readonly loadingRemotes = signal<boolean>(false);
  readonly remotesError = signal<string>('');
  readonly remoteName = signal<string>('');
  readonly remoteUrl = signal<string>('');
  readonly remoteUpdateMode = signal<boolean>(false);
  readonly savingRemote = signal<boolean>(false);
  readonly confirmDeleteRemoteName = signal<string>('');
  readonly deletingRemoteName = signal<string>('');

  readonly submodules = signal<SubmoduleEntry[]>([]);
  readonly loadingSubmodules = signal<boolean>(false);
  readonly submodulesError = signal<string>('');
  readonly updatingSubmodules = signal<boolean>(false);
  readonly submoduleFeedback = signal<ActionFeedback | null>(null);

  readonly syncStatus = signal<GitSyncStatus | null>(null);
  readonly loadingSyncStatus = signal<boolean>(false);
  readonly syncStatusError = signal<string>('');
  readonly tagName = signal<string>('');
  readonly tagTargetRef = signal<string>('');
  readonly tagMessage = signal<string>('');
  readonly tagAnnotated = signal<boolean>(true);
  readonly tagPush = signal<boolean>(true);
  readonly creatingTag = signal<boolean>(false);
  readonly deletingTagName = signal<string>('');
  readonly deleteTagRemote = signal<boolean>(false);
  readonly deleteTagRemoteName = signal<string>('origin');
  readonly deletingTagBusy = signal<boolean>(false);
  readonly tagFeedback = signal<ActionFeedback | null>(null);

  // ============================================================================
  // Computed signals
  // ============================================================================
  readonly hasLogFilters = computed<boolean>(() => {
    return (
      Boolean(this.logQuery().trim()) ||
      Boolean(this.logBranch()) ||
      Boolean(this.logAuthor().trim()) ||
      this.logLimit() !== 30
    );
  });

  readonly commitDiffLines = computed<DiffLine[]>(() => {
    return this.parseDiffLines(this.commitDetail()?.diff ?? '');
  });

  readonly commitTotalAdditions = computed<number>(() => {
    const files = this.commitDetail()?.files ?? [];
    return files.reduce((sum, f) => sum + (f.additions || 0), 0);
  });

  readonly commitTotalDeletions = computed<number>(() => {
    const files = this.commitDetail()?.files ?? [];
    return files.reduce((sum, f) => sum + (f.deletions || 0), 0);
  });

  readonly currentBranchName = computed<string>(() => {
    return this.branches().find((b) => b.current)?.name ?? '';
  });

  readonly filteredBranches = computed<LocalBranchInfo[]>(() => {
    const q = this.branchSearch().trim().toLowerCase();
    const showRemote = this.showRemoteBranches();
    return this.branches()
      .filter((b) => (showRemote ? true : !b.remote))
      .filter((b) => {
        if (!q) return true;
        return (
          b.name.toLowerCase().includes(q) ||
          (b.upstream ?? '').toLowerCase().includes(q) ||
          (b.commitSubject ?? '').toLowerCase().includes(q)
        );
      })
      .sort((a, b) => {
        if (a.current !== b.current) return a.current ? -1 : 1;
        if (a.remote !== b.remote) return a.remote ? 1 : -1;
        return a.name.localeCompare(b.name);
      });
  });

  readonly stashDiffLines = computed<DiffLine[]>(() => {
    return this.parseDiffLines(this.stashDiffText());
  });

  readonly localTags = computed<string[]>(() => {
    return this.syncStatus()?.localTags ?? [];
  });

  // Sequence guards to avoid stale async overwrites
  private logReqSeq = 0;
  private detailReqSeq = 0;
  private branchesReqSeq = 0;
  private stashesReqSeq = 0;
  private stashDiffReqSeq = 0;
  private remotesReqSeq = 0;
  private submodulesReqSeq = 0;
  private syncStatusReqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const list = this.instances();
      const selected = this.selectedInstanceId();
      if (selected && !list.some((inst) => inst.id === selected)) {
        this.selectedInstanceId.set('');
      }
    });

    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const activeMode = this.mode();

      const contextKey = `${wsId}::${lid}`;
      if (contextKey !== this.lastContextKey) {
        this.lastContextKey = contextKey;
        this.resetTransientState();
      }

      if (!wsId) {
        return;
      }

      if (activeMode === 'history') {
        void this.loadLog(wsId, lid);
        void this.loadBranches(wsId, lid);
      } else if (activeMode === 'branches-stash') {
        void this.loadBranches(wsId, lid);
        void this.loadStashes(wsId, lid);
      } else if (activeMode === 'remotes-tags') {
        void this.loadRemotes(wsId, lid);
        void this.loadSubmodules(wsId, lid);
        void this.loadSyncStatus(wsId, lid);
      }
    });
  }

  private resetTransientState(): void {
    this.selectedCommitSha.set('');
    this.commitDetail.set(null);
    this.commitDetailError.set('');
    this.confirmResetOpen.set(false);
    this.commitBranchFormOpen.set(false);
    this.commitTagFormOpen.set(false);
    this.historyFeedback.set(null);

    this.renamingBranch.set('');
    this.renameBranchTarget.set('');
    this.deletingBranch.set(null);
    this.branchFeedback.set(null);

    this.confirmDropStashRef.set('');
    this.selectedStashRef.set('');
    this.stashDiffText.set('');
    this.stashDiffError.set('');
    this.stashFeedback.set(null);

    this.confirmDeleteRemoteName.set('');
    this.submoduleFeedback.set(null);
    this.deletingTagName.set('');
    this.tagFeedback.set(null);
  }

  // ============================================================================
  // Mode 1: History & Commit Inspector actions
  // ============================================================================
  onLogBranchChange(branch: string): void {
    this.logBranch.set(branch);
    void this.loadLog();
  }

  onLogLimitChange(limit: number | string): void {
    const parsed = Number(limit);
    this.logLimit.set(Number.isFinite(parsed) && parsed > 0 ? parsed : 30);
    void this.loadLog();
  }

  resetLogFilters(): void {
    this.logQuery.set('');
    this.logBranch.set('');
    this.logAuthor.set('');
    this.logLimit.set(30);
    void this.loadLog();
  }

  async loadLog(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.logReqSeq;
    this.loadingLog.set(true);
    this.logError.set('');
    try {
      const res = await this.gitClient.getLog(wsId, {
        layerId: lid || undefined,
        q: this.logQuery().trim() || undefined,
        branch: this.logBranch() || undefined,
        author: this.logAuthor().trim() || undefined,
        limit: this.logLimit(),
      });
      if (seq !== this.logReqSeq) return;
      this.commits.set(res.commits ?? []);
    } catch (err: unknown) {
      if (seq !== this.logReqSeq) return;
      this.logError.set(this.extractError(err, 'Commit-Historie konnte nicht geladen werden.'));
    } finally {
      if (seq === this.logReqSeq) {
        this.loadingLog.set(false);
      }
    }
  }

  async selectCommit(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !sha) return;

    this.selectedCommitSha.set(sha);
    this.confirmResetOpen.set(false);
    this.commitBranchFormOpen.set(false);
    this.commitTagFormOpen.set(false);
    this.historyFeedback.set(null);

    const seq = ++this.detailReqSeq;
    this.loadingCommitDetail.set(true);
    this.commitDetailError.set('');
    try {
      const detail = await this.gitClient.getCommitDetail(wsId, sha, this.layerId() || undefined);
      if (seq !== this.detailReqSeq) return;
      this.commitDetail.set(detail);
    } catch (err: unknown) {
      if (seq !== this.detailReqSeq) return;
      this.commitDetail.set(null);
      this.commitDetailError.set(
        this.extractError(err, 'Commit-Details konnten nicht geladen werden.'),
      );
    } finally {
      if (seq === this.detailReqSeq) {
        this.loadingCommitDetail.set(false);
      }
    }
  }

  closeCommitInspector(): void {
    this.selectedCommitSha.set('');
    this.commitDetail.set(null);
    this.commitDetailError.set('');
    this.confirmResetOpen.set(false);
    this.commitBranchFormOpen.set(false);
    this.commitTagFormOpen.set(false);
    this.historyFeedback.set(null);
  }

  async copySha(sha: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(sha);
      this.toast.success(`SHA ${this.shortSha(sha)} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.warning('Zwischenablage nicht verfügbar.');
    }
  }

  async runCherryPick(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.commitActionBusy()) return;

    this.commitActionBusy.set('cherry-pick');
    try {
      const res = await this.gitClient.cherryPick(wsId, {
        layerId: this.layerId() || undefined,
        sha,
      });
      this.historyFeedback.set({
        title: `Cherry-Pick (${this.shortSha(sha)})`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`Commit ${this.shortSha(sha)} erfolgreich per Cherry-Pick übernommen.`);
        this.mutated.emit();
        await this.loadLog();
      } else {
        this.toast.error(res.error || 'Cherry-Pick fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Cherry-Pick fehlgeschlagen.');
      this.historyFeedback.set({ title: `Cherry-Pick (${this.shortSha(sha)})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.commitActionBusy.set('');
    }
  }

  async runRevert(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.commitActionBusy()) return;

    this.commitActionBusy.set('revert');
    try {
      const res = await this.gitClient.revertCommit(wsId, {
        layerId: this.layerId() || undefined,
        sha,
      });
      this.historyFeedback.set({
        title: `Revert (${this.shortSha(sha)})`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`Commit ${this.shortSha(sha)} erfolgreich zurückgerollt (Revert).`);
        this.mutated.emit();
        await this.loadLog();
      } else {
        this.toast.error(res.error || 'Revert fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Revert fehlgeschlagen.');
      this.historyFeedback.set({ title: `Revert (${this.shortSha(sha)})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.commitActionBusy.set('');
    }
  }

  openResetConfirm(): void {
    this.commitBranchFormOpen.set(false);
    this.commitTagFormOpen.set(false);
    this.confirmResetOpen.set(true);
  }

  async confirmReset(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    const mode = this.resetMode();
    if (!wsId || this.commitActionBusy()) return;

    this.commitActionBusy.set('reset');
    try {
      const res = await this.gitClient.resetTo(wsId, {
        layerId: this.layerId() || undefined,
        target: sha,
        mode,
      });
      this.confirmResetOpen.set(false);
      this.historyFeedback.set({
        title: `Reset --${mode} (${this.shortSha(sha)})`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`HEAD per --${mode} auf ${this.shortSha(sha)} zurückgesetzt.`);
        this.mutated.emit();
        await Promise.all([this.loadLog(), this.loadBranches()]);
      } else {
        this.toast.error(res.error || 'Reset fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Reset fehlgeschlagen.');
      this.historyFeedback.set({ title: `Reset --${mode}`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.commitActionBusy.set('');
    }
  }

  toggleCommitBranchForm(): void {
    this.confirmResetOpen.set(false);
    this.commitTagFormOpen.set(false);
    this.commitBranchFormOpen.update((v) => !v);
  }

  async createBranchFromCommit(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    const branch = this.commitBranchName().trim();
    if (!wsId || !branch || this.commitActionBusy()) return;

    this.commitActionBusy.set('branch');
    try {
      const res = await this.forgeSync.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: sha,
      });
      this.historyFeedback.set({
        title: `Branch „${branch}“ ab ${this.shortSha(sha)}`,
        ok: res.ok,
        output: res.output,
        error: res.error,
      });
      if (res.ok) {
        this.commitBranchName.set('');
        this.commitBranchFormOpen.set(false);
        this.toast.success(`Branch „${branch}“ ab ${this.shortSha(sha)} erstellt und ausgecheckt.`);
        this.mutated.emit();
        await Promise.all([this.loadLog(), this.loadBranches()]);
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.historyFeedback.set({ title: `Branch „${branch}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.commitActionBusy.set('');
    }
  }

  toggleCommitTagForm(): void {
    this.confirmResetOpen.set(false);
    this.commitBranchFormOpen.set(false);
    this.commitTagFormOpen.update((v) => !v);
  }

  async createTagFromCommit(sha: string): Promise<void> {
    const wsId = this.workspaceId();
    const name = this.commitTagName().trim();
    const message = this.commitTagMessage().trim();
    if (!wsId || !name || this.commitActionBusy()) return;

    this.commitActionBusy.set('tag');
    try {
      const res = await this.forgeSync.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        targetRef: sha,
        message: message || undefined,
        annotated: this.commitTagAnnotated(),
        push: this.commitTagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.historyFeedback.set({
        title: `Tag „${name}“ ab ${this.shortSha(sha)}`,
        ok: res.ok,
        output: res.output,
        error: res.error,
      });
      if (res.ok) {
        this.commitTagName.set('');
        this.commitTagMessage.set('');
        this.commitTagFormOpen.set(false);
        this.toast.success(
          res.pushed
            ? `Tag „${res.tagName}“ erstellt und gepusht.`
            : `Tag „${res.tagName}“ auf ${this.shortSha(sha)} erstellt.`,
        );
        this.mutated.emit();
        await this.loadLog();
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.historyFeedback.set({ title: `Tag „${name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.commitActionBusy.set('');
    }
  }

  // ============================================================================
  // Mode 2: Branches, Merge, Rebase & Stash actions
  // ============================================================================
  async loadBranches(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.branchesReqSeq;
    this.loadingBranches.set(true);
    this.branchesError.set('');
    try {
      const res = await this.gitClient.listBranches(wsId, lid || undefined);
      if (seq !== this.branchesReqSeq) return;
      this.branches.set(res.branches ?? []);
    } catch (err: unknown) {
      if (seq !== this.branchesReqSeq) return;
      this.branchesError.set(this.extractError(err, 'Branches konnten nicht geladen werden.'));
    } finally {
      if (seq === this.branchesReqSeq) {
        this.loadingBranches.set(false);
      }
    }
  }

  onMergeNoFfChange(checked: boolean): void {
    this.mergeNoFf.set(checked);
    if (checked && this.mergeSquash()) {
      this.mergeSquash.set(false);
    }
  }

  onMergeSquashChange(checked: boolean): void {
    this.mergeSquash.set(checked);
    if (checked && this.mergeNoFf()) {
      this.mergeNoFf.set(false);
    }
  }

  async createAndCheckoutBranch(): Promise<void> {
    const wsId = this.workspaceId();
    const branch = this.newBranchName().trim();
    const startPoint = this.newBranchStartPoint().trim();
    if (!wsId || !branch || this.creatingBranch()) return;

    this.creatingBranch.set(true);
    try {
      const res = await this.forgeSync.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: startPoint || undefined,
      });
      this.branchFeedback.set({
        title: `Branch „${branch}“ erstellen`,
        ok: res.ok,
        output: res.output,
        error: res.error,
      });
      if (res.ok) {
        this.newBranchName.set('');
        this.newBranchStartPoint.set('');
        this.toast.success(`Branch „${branch}“ erstellt und ausgecheckt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.branchFeedback.set({ title: `Branch „${branch}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingBranch.set(false);
    }
  }

  async checkoutBranch(b: LocalBranchInfo): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || b.current || this.branchActionKey()) return;

    const targetBranch = b.remote ? this.stripRemotePrefix(b.name) : b.name;
    this.branchActionKey.set(`checkout:${b.fullRef}`);
    try {
      const res = await this.forgeSync.switchBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch: targetBranch,
        create: false,
      });
      this.branchFeedback.set({
        title: `Checkout „${targetBranch}“`,
        ok: res.ok,
        output: res.output,
        error: res.error,
      });
      if (res.ok) {
        this.toast.success(`Auf Branch „${targetBranch}“ gewechselt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Checkout „${targetBranch}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runMergeBranch(b: LocalBranchInfo): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || b.current || this.branchActionKey()) return;

    this.branchActionKey.set(`merge:${b.fullRef}`);
    try {
      const res = await this.gitClient.mergeBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch: b.name,
        noFf: this.mergeNoFf(),
        squash: this.mergeSquash(),
      });
      this.branchFeedback.set({
        title: `Merge „${b.name}“`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`Branch „${b.name}“ erfolgreich gemergt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Merge von „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Merge von „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Merge „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runRebaseBranch(b: LocalBranchInfo): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || b.current || this.branchActionKey()) return;

    this.branchActionKey.set(`rebase:${b.fullRef}`);
    try {
      const res = await this.gitClient.rebaseBranch(wsId, {
        layerId: this.layerId() || undefined,
        onto: b.name,
      });
      this.branchFeedback.set({
        title: `Rebase auf „${b.name}“`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success(`Aktueller Branch erfolgreich auf „${b.name}“ rebased.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Rebase auf „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Rebase auf „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Rebase auf „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  startRenameBranch(name: string): void {
    this.deletingBranch.set(null);
    this.renamingBranch.set(name);
    this.renameBranchTarget.set(name);
  }

  cancelRenameBranch(): void {
    this.renamingBranch.set('');
    this.renameBranchTarget.set('');
  }

  async submitRenameBranch(): Promise<void> {
    const wsId = this.workspaceId();
    const oldName = this.renamingBranch();
    const newName = this.renameBranchTarget().trim();
    if (!wsId || !oldName || !newName || oldName === newName || this.branchActionKey()) return;

    this.branchActionKey.set(`rename:${oldName}`);
    try {
      const res = await this.gitClient.renameBranch(wsId, {
        layerId: this.layerId() || undefined,
        oldName,
        newName,
      });
      this.branchFeedback.set({
        title: `Branch „${oldName}“ → „${newName}“`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.cancelRenameBranch();
        this.toast.success(`Branch „${oldName}“ in „${newName}“ umbenannt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || 'Umbenennen fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Branch konnte nicht umbenannt werden.');
      this.branchFeedback.set({ title: `Branch „${oldName}“ umbenennen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  startDeleteBranch(b: LocalBranchInfo): void {
    this.renamingBranch.set('');
    this.deletingBranch.set(b);
    this.deleteBranchForce.set(false);
    this.deleteBranchRemote.set(b.remote);
  }

  cancelDeleteBranch(): void {
    this.deletingBranch.set(null);
    this.deleteBranchForce.set(false);
    this.deleteBranchRemote.set(false);
  }

  async confirmDeleteBranch(): Promise<void> {
    const wsId = this.workspaceId();
    const target = this.deletingBranch();
    if (!wsId || !target || this.branchActionKey()) return;

    const remoteName = target.remote ? this.extractRemoteName(target.name) : undefined;
    const branchName = target.remote ? this.stripRemotePrefix(target.name) : target.name;

    this.branchActionKey.set(`delete:${target.fullRef}`);
    try {
      const res = await this.gitClient.deleteBranch(wsId, {
        layerId: this.layerId() || undefined,
        branch: branchName,
        force: this.deleteBranchForce(),
        deleteRemote: this.deleteBranchRemote(),
        remote: remoteName,
        instanceId: this.selectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      const localOk = res.local?.success ?? true;
      const remoteOk = res.remote ? res.remote.ok : true;
      const overallOk = localOk && remoteOk;
      const outputs = [res.local?.output, res.remote?.output].filter(Boolean).join('\n');
      const errors = [res.local?.error, res.remote?.error].filter(Boolean).join('\n');

      this.branchFeedback.set({
        title: `Branch „${target.name}“ löschen`,
        ok: overallOk,
        output: outputs || undefined,
        error: errors || undefined,
      });

      if (overallOk) {
        this.cancelDeleteBranch();
        this.toast.success(
          this.deleteBranchRemote()
            ? `Branch „${branchName}“ lokal und auf Remote gelöscht.`
            : `Branch „${branchName}“ gelöscht.`,
        );
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(errors || `Branch „${target.name}“ konnte nicht vollständig gelöscht werden.`);
        await this.loadBranches();
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Branch „${target.name}“ konnte nicht gelöscht werden.`);
      this.branchFeedback.set({ title: `Branch „${target.name}“ löschen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  // ============================================================================
  // Mode 2: Stash-Manager actions
  // ============================================================================
  async loadStashes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.stashesReqSeq;
    this.loadingStashes.set(true);
    this.stashesError.set('');
    try {
      const res = await this.gitClient.listStashes(wsId, lid || undefined);
      if (seq !== this.stashesReqSeq) return;
      this.stashes.set(res.stashes ?? []);
    } catch (err: unknown) {
      if (seq !== this.stashesReqSeq) return;
      this.stashesError.set(this.extractError(err, 'Stashes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.stashesReqSeq) {
        this.loadingStashes.set(false);
      }
    }
  }

  async runCreateStash(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.creatingStash()) return;

    this.creatingStash.set(true);
    try {
      const res = await this.gitClient.createStash(wsId, {
        layerId: this.layerId() || undefined,
        message: this.stashMessage().trim() || undefined,
        includeUntracked: this.stashIncludeUntracked(),
        keepIndex: this.stashKeepIndex(),
      });
      this.stashFeedback.set({
        title: 'Stash erstellen',
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.stashMessage.set('');
        this.toast.success('Änderungen erfolgreich im Stash gespeichert.');
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || 'Stash konnte nicht erstellt werden.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Stash konnte nicht erstellt werden.');
      this.stashFeedback.set({ title: 'Stash erstellen', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingStash.set(false);
    }
  }

  async viewStashDiff(ref: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !ref) return;

    this.selectedStashRef.set(ref);
    const seq = ++this.stashDiffReqSeq;
    this.loadingStashDiff.set(true);
    this.stashDiffError.set('');
    try {
      const res = await this.gitClient.getStashDiff(wsId, ref, this.layerId() || undefined);
      if (seq !== this.stashDiffReqSeq) return;
      this.stashDiffText.set(res.diff ?? '');
    } catch (err: unknown) {
      if (seq !== this.stashDiffReqSeq) return;
      this.stashDiffText.set('');
      this.stashDiffError.set(this.extractError(err, 'Stash-Diff konnte nicht geladen werden.'));
    } finally {
      if (seq === this.stashDiffReqSeq) {
        this.loadingStashDiff.set(false);
      }
    }
  }

  closeStashDiff(): void {
    this.selectedStashRef.set('');
    this.stashDiffText.set('');
    this.stashDiffError.set('');
  }

  async runStashAction(ref: string, action: 'apply' | 'pop' | 'drop'): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.stashActionKey()) return;

    this.stashActionKey.set(`${action}:${ref}`);
    try {
      const res = await this.gitClient.stashAction(wsId, {
        layerId: this.layerId() || undefined,
        ref,
        action,
      });
      const label = action === 'apply' ? 'Apply' : action === 'pop' ? 'Pop' : 'Drop';
      this.stashFeedback.set({
        title: `Stash ${label} (${ref})`,
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        if (action === 'drop') {
          this.confirmDropStashRef.set('');
        }
        if ((action === 'drop' || action === 'pop') && this.selectedStashRef() === ref) {
          this.closeStashDiff();
        }
        this.toast.success(`Stash ${ref}: ${label} erfolgreich ausgeführt.`);
        this.mutated.emit();
        await this.loadStashes();
      } else {
        this.toast.error(res.error || `Stash-${label} fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Stash-Aktion (${action}) fehlgeschlagen.`);
      this.stashFeedback.set({ title: `Stash ${action} (${ref})`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.stashActionKey.set('');
    }
  }

  // ============================================================================
  // Mode 3: Remotes, Submodules & Tags actions
  // ============================================================================
  async loadRemotes(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.remotesReqSeq;
    this.loadingRemotes.set(true);
    this.remotesError.set('');
    try {
      const res = await this.gitClient.listRemotes(wsId, lid || undefined);
      if (seq !== this.remotesReqSeq) return;
      this.remotes.set(res.remotes ?? []);
    } catch (err: unknown) {
      if (seq !== this.remotesReqSeq) return;
      this.remotesError.set(this.extractError(err, 'Remotes konnten nicht geladen werden.'));
    } finally {
      if (seq === this.remotesReqSeq) {
        this.loadingRemotes.set(false);
      }
    }
  }

  onRemoteNameChange(name: string): void {
    this.remoteName.set(name);
    const trimmed = name.trim();
    const exists = this.remotes().some((r) => r.name === trimmed);
    if (exists) {
      this.remoteUpdateMode.set(true);
    }
  }

  editRemote(rem: RemoteEntry): void {
    this.remoteName.set(rem.name);
    this.remoteUrl.set(rem.fetchUrl || rem.pushUrl || '');
    this.remoteUpdateMode.set(true);
  }

  resetRemoteForm(): void {
    this.remoteName.set('');
    this.remoteUrl.set('');
    this.remoteUpdateMode.set(false);
  }

  async runSaveRemote(): Promise<void> {
    const wsId = this.workspaceId();
    const name = this.remoteName().trim();
    const url = this.remoteUrl().trim();
    if (!wsId || !name || !url || this.savingRemote()) return;

    const update = this.remoteUpdateMode() || this.remotes().some((r) => r.name === name);
    this.savingRemote.set(true);
    try {
      const res = await this.gitClient.saveRemote(wsId, {
        layerId: this.layerId() || undefined,
        name,
        url,
        update,
      });
      if (res.success) {
        this.resetRemoteForm();
        this.toast.success(
          update
            ? `Remote „${name}“ erfolgreich aktualisiert.`
            : `Remote „${name}“ erfolgreich hinzugefügt.`,
        );
        this.mutated.emit();
        await Promise.all([this.loadRemotes(), this.loadSyncStatus()]);
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht gespeichert werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Remote „${name}“ konnte nicht gespeichert werden.`));
    } finally {
      this.savingRemote.set(false);
    }
  }

  async confirmDeleteRemote(name: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !name || this.deletingRemoteName()) return;

    this.deletingRemoteName.set(name);
    try {
      const res = await this.gitClient.deleteRemote(wsId, name, this.layerId() || undefined);
      if (res.success) {
        this.confirmDeleteRemoteName.set('');
        this.toast.success(`Remote „${name}“ entfernt.`);
        this.mutated.emit();
        await Promise.all([this.loadRemotes(), this.loadSyncStatus()]);
      } else {
        this.toast.error(res.error || `Remote „${name}“ konnte nicht entfernt werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, `Remote „${name}“ konnte nicht entfernt werden.`));
    } finally {
      this.deletingRemoteName.set('');
    }
  }

  async loadSubmodules(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.submodulesReqSeq;
    this.loadingSubmodules.set(true);
    this.submodulesError.set('');
    try {
      const res = await this.gitClient.listSubmodules(wsId, lid || undefined);
      if (seq !== this.submodulesReqSeq) return;
      this.submodules.set(res.submodules ?? []);
    } catch (err: unknown) {
      if (seq !== this.submodulesReqSeq) return;
      this.submodulesError.set(this.extractError(err, 'Submodules konnten nicht geladen werden.'));
    } finally {
      if (seq === this.submodulesReqSeq) {
        this.loadingSubmodules.set(false);
      }
    }
  }

  async runUpdateSubmodules(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.updatingSubmodules()) return;

    this.updatingSubmodules.set(true);
    try {
      const res = await this.gitClient.updateSubmodules(wsId, this.layerId() || undefined);
      this.submoduleFeedback.set({
        title: 'Submodules aktualisieren (--init --recursive)',
        ok: res.success,
        output: res.output,
        error: res.error,
      });
      if (res.success) {
        this.toast.success('Submodules erfolgreich aktualisiert.');
        this.mutated.emit();
        await this.loadSubmodules();
      } else {
        this.toast.error(res.error || 'Submodule-Update fehlgeschlagen.');
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, 'Submodule-Update fehlgeschlagen.');
      this.submoduleFeedback.set({ title: 'Submodules aktualisieren', ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.updatingSubmodules.set(false);
    }
  }

  async loadSyncStatus(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.syncStatusReqSeq;
    this.loadingSyncStatus.set(true);
    this.syncStatusError.set('');
    try {
      const status = await this.forgeSync.getSyncStatus(wsId, {
        layerId: lid || undefined,
        instanceId: this.selectedInstanceId() || undefined,
      });
      if (seq !== this.syncStatusReqSeq) return;
      this.syncStatus.set(status);
    } catch (err: unknown) {
      if (seq !== this.syncStatusReqSeq) return;
      this.syncStatusError.set(this.extractError(err, 'Tag-Status konnte nicht geladen werden.'));
    } finally {
      if (seq === this.syncStatusReqSeq) {
        this.loadingSyncStatus.set(false);
      }
    }
  }

  async runCreateTag(): Promise<void> {
    const wsId = this.workspaceId();
    const name = this.tagName().trim();
    const targetRef = this.tagTargetRef().trim();
    const message = this.tagMessage().trim();
    if (!wsId || !name || this.creatingTag()) return;

    this.creatingTag.set(true);
    try {
      const res = await this.forgeSync.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: name,
        targetRef: targetRef || undefined,
        message: message || undefined,
        annotated: this.tagAnnotated(),
        push: this.tagPush(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.tagFeedback.set({
        title: `Tag „${name}“ erstellen`,
        ok: res.ok,
        output: res.output,
        error: res.error,
      });
      if (res.ok) {
        this.tagName.set('');
        this.tagTargetRef.set('');
        this.tagMessage.set('');
        this.toast.success(
          res.pushed
            ? `Tag „${res.tagName}“ erstellt und zum Remote gepusht.`
            : `Tag „${res.tagName}“ lokal erstellt.`,
        );
        this.mutated.emit();
        await this.loadSyncStatus();
      } else {
        this.toast.error(res.error || `Tag „${name}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Tag „${name}“ konnte nicht erstellt werden.`);
      this.tagFeedback.set({ title: `Tag „${name}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingTag.set(false);
    }
  }

  startDeleteTag(tag: string): void {
    this.deletingTagName.set(tag);
    this.deleteTagRemote.set(false);
    this.deleteTagRemoteName.set(this.syncStatus()?.remoteName || 'origin');
  }

  cancelDeleteTag(): void {
    this.deletingTagName.set('');
    this.deleteTagRemote.set(false);
  }

  async confirmDeleteTag(tag: string): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !tag || this.deletingTagBusy()) return;

    this.deletingTagBusy.set(true);
    try {
      const res = await this.gitClient.deleteTag(wsId, {
        layerId: this.layerId() || undefined,
        tagName: tag,
        deleteRemote: this.deleteTagRemote(),
        remote: this.deleteTagRemoteName().trim() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        useTokenHttps: this.useTokenHttps(),
      });
      const localOk = res.local?.success ?? true;
      const remoteOk = res.remote ? res.remote.ok : true;
      const overallOk = localOk && remoteOk;
      const outputs = [res.local?.output, res.remote?.output].filter(Boolean).join('\n');
      const errors = [res.local?.error, res.remote?.error].filter(Boolean).join('\n');

      this.tagFeedback.set({
        title: `Tag „${tag}“ löschen`,
        ok: overallOk,
        output: outputs || undefined,
        error: errors || undefined,
      });

      if (overallOk) {
        this.cancelDeleteTag();
        this.toast.success(
          this.deleteTagRemote()
            ? `Tag „${tag}“ lokal und auf Remote gelöscht.`
            : `Tag „${tag}“ lokal gelöscht.`,
        );
        this.mutated.emit();
        await this.loadSyncStatus();
      } else {
        this.toast.error(errors || `Tag „${tag}“ konnte nicht vollständig gelöscht werden.`);
        await this.loadSyncStatus();
      }
    } catch (err: unknown) {
      const msg = this.extractError(err, `Tag „${tag}“ konnte nicht gelöscht werden.`);
      this.tagFeedback.set({ title: `Tag „${tag}“ löschen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.deletingTagBusy.set(false);
    }
  }

  // ============================================================================
  // Formatting & UI helpers
  // ============================================================================
  shortSha(sha: string): string {
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  parseRefBadges(refs?: string[]): RefBadge[] {
    if (!refs || refs.length === 0) return [];
    return refs
      .map((raw) => raw.trim())
      .filter(Boolean)
      .map((label) => {
        if (label.startsWith('HEAD ->') || label === 'HEAD') {
          return { label, status: 'success' as ZBadgeStatus };
        }
        if (label.startsWith('tag:')) {
          return { label, status: 'warning' as ZBadgeStatus };
        }
        if (label.includes('/')) {
          return { label, status: 'neutral' as ZBadgeStatus };
        }
        return { label, status: 'info' as ZBadgeStatus };
      });
  }

  fileStatusBadge(status: string): ZBadgeStatus {
    switch (status.toUpperCase()) {
      case 'A':
        return 'success';
      case 'D':
        return 'danger';
      case 'R':
      case 'C':
        return 'warning';
      case 'M':
      default:
        return 'info';
    }
  }

  resetModeDescription(mode: ResetMode): string {
    switch (mode) {
      case 'soft':
        return 'Soft-Reset setzt nur den Branch-Zeiger (HEAD) zurück. Alle Änderungen bleiben gestaged im Index erhalten.';
      case 'mixed':
        return 'Mixed-Reset setzt HEAD und den Index zurück. Änderungen bleiben ungestaged im Arbeitsverzeichnis erhalten.';
      case 'hard':
        return 'Achtung: Hard-Reset verwirft alle lokalen und gestagten Änderungen unwiderruflich und setzt das Arbeitsverzeichnis hart auf diesen Commit zurück.';
    }
  }

  trackStatusBadge(trackStatus: string): ZBadgeStatus {
    const lower = trackStatus.toLowerCase();
    if (lower.includes('gone')) return 'danger';
    if (lower.includes('behind')) return 'warning';
    if (lower.includes('ahead')) return 'info';
    return 'neutral';
  }

  submoduleStatusBadge(status: string): ZBadgeStatus {
    switch (status) {
      case 'clean':
        return 'success';
      case 'uninitialized':
        return 'warning';
      case 'conflict':
        return 'danger';
      case 'modified':
      default:
        return 'info';
    }
  }

  submoduleStatusLabel(status: string): string {
    switch (status) {
      case 'clean':
        return 'Sauber';
      case 'uninitialized':
        return 'Nicht initialisiert';
      case 'modified':
        return 'Geändert';
      case 'conflict':
        return 'Konflikt';
      default:
        return status || 'Unbekannt';
    }
  }

  private parseDiffLines(diff: string): DiffLine[] {
    if (!diff || !diff.trim()) return [];
    const lines = diff.split('\n');
    return lines.map((text, index) => {
      let kind: DiffLineKind = 'ctx';
      if (text.startsWith('@@')) {
        kind = 'hunk';
      } else if (
        text.startsWith('diff --git ') ||
        text.startsWith('index ') ||
        text.startsWith('+++ ') ||
        text.startsWith('--- ') ||
        text.startsWith('new file mode') ||
        text.startsWith('deleted file mode') ||
        text.startsWith('rename from ') ||
        text.startsWith('rename to ')
      ) {
        kind = 'meta';
      } else if (text.startsWith('+')) {
        kind = 'add';
      } else if (text.startsWith('-')) {
        kind = 'del';
      }
      return { index, text, kind };
    });
  }

  private stripRemotePrefix(name: string): string {
    const slashIdx = name.indexOf('/');
    return slashIdx > 0 ? name.slice(slashIdx + 1) : name;
  }

  private extractRemoteName(name: string): string | undefined {
    const slashIdx = name.indexOf('/');
    return slashIdx > 0 ? name.slice(0, slashIdx) : undefined;
  }

  private extractError(err: unknown, fallback: string): string {
    const candidate = err as { error?: { error?: string; message?: string }; message?: string };
    return candidate?.error?.error || candidate?.error?.message || candidate?.message || fallback;
  }
}
