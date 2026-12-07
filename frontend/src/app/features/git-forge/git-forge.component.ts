import { HttpClient } from '@angular/common/http';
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
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDialog,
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
  ZTable,
  ZTableContainer,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { ForgeApiService } from '../../core/forge-api.service';
import {
  DetectedForgeRepo,
  ForgeAIFixResponse,
  ForgeAIReviewResponse,
  ForgeConnectionTestResult,
  ForgeInstance,
  ForgeIssue,
  ForgePRComment,
  ForgePRFileDiff,
  ForgePRReviewEvent,
  ForgeProvider,
  ForgePullRequest,
  ForgeReviewInlineComment,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { GitDiffViewerComponent } from '../git-client/git-diff-viewer.component';
import { GitForgeCiReposComponent } from './git-forge-ci-repos.component';
import { GitForgeReleaseStudioComponent } from './git-forge-release-studio.component';
import { GitForgeSyncComponent } from './git-forge-sync.component';

type ForgeStateFilter = 'open' | 'closed' | 'all';
type MergeMethod = 'merge' | 'squash' | 'rebase';

@Component({
  selector: 'app-git-forge',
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
    ZToggle,
    ZTabGroup,
    ZTabPanel,
    ZTable,
    ZTableContainer,
    ZAlert,
    ZAlertAction,
    ZEmptyState,
    ZEmptyAction,
    GitDiffViewerComponent,
    GitForgeCiReposComponent,
    GitForgeSyncComponent,
    GitForgeReleaseStudioComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .forge-status-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .forge-tab-body {
      display: grid;
      gap: var(--space-4);
      padding-top: var(--space-4);
    }

    .forge-toggle-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-4);
    }

    .forge-toggle-item {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
    }

    .forge-link {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text);
      text-decoration: none;
    }

    .forge-link:hover {
      text-decoration: underline;
    }

    .forge-title-btn {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
    }

    .forge-title-btn:hover {
      color: var(--accent-text);
      text-decoration: underline;
    }

    .forge-row--selected {
      background: var(--accent-subtle);
    }

    .forge-inline-comment {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-merge-row {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .forge-labels {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-1);
      margin-top: var(--space-1);
    }

    .forge-cell-stack {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .forge-pr-detail {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .forge-pr-meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-pr-body {
      margin: 0;
      padding: var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .forge-stat-add {
      color: var(--success);
      font-family: var(--font-mono);
      font-weight: 600;
    }

    .forge-stat-del {
      color: var(--danger);
      font-family: var(--font-mono);
      font-weight: 600;
    }

    .forge-files-stack {
      display: grid;
      gap: var(--space-2);
    }

    .forge-file-card {
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
      overflow: hidden;
    }

    .forge-file-toggle {
      width: 100%;
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      border: 0;
      background: transparent;
      color: var(--text);
      text-align: left;
      cursor: pointer;
    }

    .forge-file-toggle:hover {
      background: var(--surface-hover);
    }

    .forge-file-diff-wrap {
      padding: var(--space-2);
      border-top: 1px solid var(--border);
      background: var(--bg);
    }

    .forge-comments-list {
      display: grid;
      gap: var(--space-2);
    }

    .forge-comment-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-comment-body {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
      font-family: inherit;
    }

    .forge-review-form {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-ai-bar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-sm);
    }

    .forge-ai-finding-row {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: var(--space-2);
      padding: var(--space-2);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-inline-queue {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-inline-queue-item {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .forge-file-header-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-right: var(--space-2);
    }

    .forge-file-header-row .forge-file-toggle {
      flex: 1 1 auto;
      min-width: 0;
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="GitHub &amp; GitLab Integration"
        sub="GitHub.com, GitHub Enterprise, GitLab.com &amp; Self-Hosted Custom-Instanzen — PRs/MRs, Issues, CI &amp; Releases"
      >
        @if (layerOptions().length > 1) {
          <z-select>
            <select
              aria-label="Layer auswählen"
              [ngModel]="selectedLayerId()"
              (ngModelChange)="onLayerChange($event)"
            >
              @for (opt of layerOptions(); track opt.id) {
                <option [value]="opt.id">{{ opt.label }}</option>
              }
            </select>
          </z-select>
        }

        <button zBtn="secondary" size="sm" [loading]="refreshing()" (click)="refreshAll()">
          <z-icon name="refresh" size="sm" />
          Aktualisieren
        </button>
      </z-page-header>

      @if (state.selectedWorkspace(); as ws) {
        <section class="forge-status-bar" aria-label="Erkannte Forge-Verbindung">
          <div class="z-cluster">
            <span class="title-sm">{{ ws.name }}</span>
            @if (activeDetected(); as det) {
              @if (det.detected && det.provider) {
                <z-badge [status]="providerBadgeStatus(det.provider)">
                  {{ providerLabel(det.provider) }}
                </z-badge>
                <span class="body-sm z-muted">
                  {{ det.instanceName || hostFromUrl(det.baseUrl) }}
                </span>
                @if (det.fullPath) {
                  @if (det.webUrl) {
                    <a
                      class="forge-link mono-sm"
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
                <z-badge [status]="det.hasAuth ? 'success' : 'warning'" [dot]="true">
                  {{ det.hasAuth ? 'Authentifiziert' : 'Kein Token' }}
                </z-badge>
              } @else {
                <z-badge status="warning" [dot]="true">Kein Forge-Remote erkannt</z-badge>
                @if (det.error) {
                  <span class="caption z-muted">{{ det.error }}</span>
                }
              }
            } @else if (detectingWorkspace()) {
              <z-badge status="info">Erkenne Remote …</z-badge>
            } @else {
              <z-badge status="neutral">Noch nicht geprüft</z-badge>
            }
          </div>

          <div class="z-cluster">
            <span class="caption z-muted">
              {{ instances().length }} Instanz(en) konfiguriert
            </span>
          </div>
        </section>
      }

      <z-tab-group
        ariaLabel="GitHub und GitLab Bereiche"
        [value]="activeTab()"
        (valueChange)="onTabChange($event)"
      >
        <!-- TAB 1: Instances (GitHub & GitLab) -->
        <z-tab-panel value="instances" label="Instanzen (GitHub &amp; GitLab)">
          <div class="forge-tab-body">
            @if (lastTestResult(); as test) {
              <z-alert
                [status]="test.ok ? 'success' : 'danger'"
                [title]="
                  test.ok
                    ? 'Verbindung erfolgreich (' + providerLabel(test.provider) + ' · ' + test.baseUrl + ')'
                    : 'Verbindung fehlgeschlagen (' + test.baseUrl + ')'
                "
              >
                @if (test.ok) {
                  Benutzer:
                  <strong>{{ test.username || test.displayName || 'Anonym' }}</strong>
                  @if (test.displayName && test.username && test.displayName !== test.username) {
                    ({{ test.displayName }})
                  }
                  @if (test.version) {
                    · Version: <span class="z-mono">{{ test.version }}</span>
                  }
                  · Latenz: <span class="z-mono">{{ test.latencyMs }}&nbsp;ms</span>
                  @if (test.authSource) {
                    · Auth-Quelle: <span class="z-mono">{{ authSourceLabel(test.authSource) }}</span>
                  }
                } @else {
                  {{ test.error || 'Instanz nicht erreichbar oder Token ungültig.' }}
                  · Latenz: <span class="z-mono">{{ test.latencyMs }}&nbsp;ms</span>
                  @if (test.authSource) {
                    · Auth-Quelle: <span class="z-mono">{{ authSourceLabel(test.authSource) }}</span>
                  }
                }
                <button
                  zAlertAction
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  (click)="lastTestResult.set(null)"
                >
                  Schließen
                </button>
              </z-alert>
            }

            <z-panel
              [title]="
                editingInstanceId()
                  ? 'Forge-Instanz bearbeiten'
                  : 'Neue GitHub- oder GitLab-Instanz hinzufügen'
              "
            >
              <form class="z-stack" (ngSubmit)="saveInstance()">
                <div class="ops-form-row">
                  <z-field label="Provider" for="forge-provider">
                    <z-select>
                      <select
                        id="forge-provider"
                        name="provider"
                        [ngModel]="formProvider()"
                        (ngModelChange)="onProviderChange($event)"
                      >
                        <option value="github">GitHub / GitHub Enterprise</option>
                        <option value="gitlab">GitLab / Self-Hosted Custom</option>
                      </select>
                    </z-select>
                  </z-field>

                  <z-field label="Name" for="forge-name">
                    <input
                      zInput
                      id="forge-name"
                      name="name"
                      [ngModel]="formName()"
                      (ngModelChange)="formName.set($event)"
                      placeholder="z. B. Zenit GitLab oder GitHub Personal"
                    />
                  </z-field>

                  <z-field label="Base URL" for="forge-base-url">
                    <input
                      zInput
                      id="forge-base-url"
                      name="baseUrl"
                      [mono]="true"
                      [ngModel]="formBaseUrl()"
                      (ngModelChange)="formBaseUrl.set($event)"
                      [placeholder]="
                        formProvider() === 'gitlab'
                          ? 'https://git.example.com'
                          : 'https://github.com oder https://github.company.local'
                      "
                    />
                  </z-field>
                </div>

                <div class="ops-form-row">
                  <z-field
                    label="API Base URL (optional)"
                    for="forge-api-url"
                    hint="Leer lassen für automatische Ableitung (/api/v3 für GHE, /api/v4 für GitLab)."
                  >
                    <input
                      zInput
                      id="forge-api-url"
                      name="apiBaseUrl"
                      [mono]="true"
                      [ngModel]="formApiBaseUrl()"
                      (ngModelChange)="formApiBaseUrl.set($event)"
                      [placeholder]="
                        formProvider() === 'gitlab'
                          ? 'Automatisch: <baseUrl>/api/v4'
                          : 'Automatisch: https://api.github.com oder <baseUrl>/api/v3'
                      "
                    />
                  </z-field>

                  <z-field
                    label="Personal Access Token"
                    for="forge-token"
                    [hint]="
                      editingInstanceId()
                        ? 'Leer lassen beim Bearbeiten, um bestehenden Token zu behalten.'
                        : 'Wird lokal mit 0600 gespeichert (GitHub PAT oder GitLab api-Token).'
                    "
                  >
                    <input
                      zInput
                      id="forge-token"
                      name="token"
                      type="password"
                      autocomplete="new-password"
                      [mono]="true"
                      [ngModel]="formToken()"
                      (ngModelChange)="formToken.set($event)"
                      placeholder="ghp_... oder glpat-..."
                    />
                  </z-field>

                  <z-field
                    label="Standard-Namespace / Org / Gruppe (optional)"
                    for="forge-namespace"
                  >
                    <input
                      zInput
                      id="forge-namespace"
                      name="defaultNamespace"
                      [mono]="true"
                      [ngModel]="formDefaultNamespace()"
                      (ngModelChange)="formDefaultNamespace.set($event)"
                      placeholder="z. B. my-org oder team/backend"
                    />
                  </z-field>
                </div>

                <div class="forge-toggle-row">
                  <div class="forge-toggle-item">
                    <z-toggle
                      [checked]="formInsecureSkipVerify()"
                      (checkedChange)="formInsecureSkipVerify.set($event)"
                      ariaLabel="Self-Signed TLS erlauben"
                    />
                    <span class="body-sm">Self-Signed TLS erlauben</span>
                  </div>

                  <div class="forge-toggle-item">
                    <z-toggle
                      [checked]="formIsDefault()"
                      (checkedChange)="formIsDefault.set($event)"
                      ariaLabel="Standard-Instanz für diesen Provider"
                    />
                    <span class="body-sm">Standard-Instanz für diesen Provider</span>
                  </div>
                </div>

                <div class="z-cluster">
                  <button zBtn="primary" size="sm" type="submit" [loading]="savingInstance()">
                    <z-icon [name]="editingInstanceId() ? 'save' : 'add'" size="sm" />
                    {{ editingInstanceId() ? 'Änderungen speichern' : 'Instanz hinzufügen' }}
                  </button>
                  @if (editingInstanceId()) {
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="resetInstanceForm()"
                    >
                      Bearbeitung abbrechen
                    </button>
                  }
                </div>
              </form>
            </z-panel>

            <z-panel title="Konfigurierte Forge-Instanzen">
              <div class="z-cluster" zPanelActions>
                <button
                  zBtn="secondary"
                  size="sm"
                  type="button"
                  [loading]="loadingInstances()"
                  (click)="loadInstances()"
                >
                  <z-icon name="refresh" size="sm" />
                  Neu laden
                </button>
              </div>

              @if (instances().length === 0 && !loadingInstances()) {
                <z-empty-state title="Noch keine Forge-Instanzen konfiguriert">
                  Lege oben eine GitHub.com-, GitHub-Enterprise-, GitLab.com- oder Self-Hosted-GitLab-Instanz an.
                </z-empty-state>
              } @else {
                <z-table-container ariaLabel="Konfigurierte Forge-Instanzen">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Name</th>
                        <th>Provider</th>
                        <th>Base URL</th>
                        <th>Token</th>
                        <th>Benutzer</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (inst of instances(); track inst.id) {
                        <tr>
                          <td>
                            <div class="forge-cell-stack">
                              <div class="z-cluster">
                                <span class="title-sm">{{ inst.name }}</span>
                                @if (inst.isDefault) {
                                  <z-badge status="info">Standard</z-badge>
                                }
                                @if (inst.insecureSkipVerify) {
                                  <z-badge status="warning">Self-Signed TLS</z-badge>
                                }
                              </div>
                              @if (inst.defaultNamespace) {
                                <span class="caption z-mono z-muted">
                                  Namespace: {{ inst.defaultNamespace }}
                                </span>
                              }
                            </div>
                          </td>
                          <td>
                            <z-badge [status]="providerBadgeStatus(inst.provider)">
                              {{ providerLabel(inst.provider) }}
                            </z-badge>
                          </td>
                          <td>
                            <div class="forge-cell-stack">
                              <span class="mono-sm">{{ inst.baseUrl }}</span>
                              @if (inst.apiBaseUrl) {
                                <span class="caption z-mono z-muted">API: {{ inst.apiBaseUrl }}</span>
                              }
                            </div>
                          </td>
                          <td>
                            <div class="z-cluster">
                              @if (inst.hasToken) {
                                <z-badge status="success" [dot]="true">PAT aktiv</z-badge>
                                @if (inst.tokenHint) {
                                  <span class="mono-sm z-muted">{{ inst.tokenHint }}</span>
                                }
                              } @else {
                                <z-badge status="neutral">Kein PAT</z-badge>
                              }
                            </div>
                          </td>
                          <td class="mono-sm">{{ inst.username || '—' }}</td>
                          <td>
                            <div class="z-cluster">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="testingInstanceId() === inst.id"
                                (click)="testInstance(inst)"
                              >
                                <z-icon name="wifi_tethering" size="sm" />
                                Verbindung testen
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="startEditInstance(inst)"
                              >
                                <z-icon name="edit" size="sm" />
                                Bearbeiten
                              </button>
                              <button
                                zBtn="danger"
                                size="sm"
                                type="button"
                                [loading]="deletingInstanceId() === inst.id"
                                (click)="deleteInstance(inst)"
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
            </z-panel>

            <z-panel title="Workspace &amp; Layer Auto-Detection">
              <div class="z-cluster" zPanelActions>
                @if (state.selectedWorkspace(); as ws) {
                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="detectingWorkspace()"
                    (click)="detectWorkspace(ws.id)"
                  >
                    <z-icon name="radar" size="sm" />
                    Remotes neu erkennen
                  </button>
                }
              </div>

              @if (!state.selectedWorkspace()) {
                <z-empty-state title="Kein Workspace ausgewählt">
                  Wähle links einen Workspace aus, um Git-Remotes aller Ebenen automatisch zu erkennen.
                  <a zBtn="primary" routerLink="/repos" zEmptyAction>Workspaces verwalten</a>
                </z-empty-state>
              } @else if (detectedRepos().length === 0 && !detectingWorkspace()) {
                <z-empty-state title="Keine Repositories im Workspace erkannt">
                  Prüfe die lokalen Git-Remotes des ausgewählten Workspaces.
                </z-empty-state>
              } @else {
                <z-table-container ariaLabel="Erkannte Forge-Repositories im Workspace">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Layer / Lokaler Pfad</th>
                        <th>Provider</th>
                        <th>Zugeordnete Instanz</th>
                        <th>Repository</th>
                        <th>Auth</th>
                        <th>Auswahl</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (det of detectedRepos(); track det.layerId || det.repoPath) {
                        <tr>
                          <td>
                            <div class="forge-cell-stack">
                              <span class="title-sm">
                                {{ det.layerName || det.layerId || 'Workspace-Root' }}
                              </span>
                              <span class="caption z-mono z-muted">{{ det.repoPath }}</span>
                            </div>
                          </td>
                          <td>
                            @if (det.detected && det.provider) {
                              <z-badge [status]="providerBadgeStatus(det.provider)">
                                {{ providerLabel(det.provider) }}
                              </z-badge>
                            } @else {
                              <z-badge status="warning">Nicht erkannt</z-badge>
                            }
                          </td>
                          <td>
                            @if (det.instanceName || det.baseUrl) {
                              <div class="forge-cell-stack">
                                <span class="body-sm">{{ det.instanceName || 'Auto-Match' }}</span>
                                @if (det.baseUrl) {
                                  <span class="caption z-mono z-muted">{{ det.baseUrl }}</span>
                                }
                              </div>
                            } @else {
                              <span class="z-muted">—</span>
                            }
                          </td>
                          <td>
                            @if (det.fullPath) {
                              @if (det.webUrl) {
                                <a
                                  class="forge-link mono-sm"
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
                            } @else if (det.error) {
                              <span class="caption z-muted">{{ det.error }}</span>
                            } @else {
                              <span class="z-muted">—</span>
                            }
                          </td>
                          <td>
                            <z-badge [status]="det.hasAuth ? 'success' : 'warning'" [dot]="true">
                              {{ det.hasAuth ? 'Authentifiziert' : 'Kein Token' }}
                            </z-badge>
                          </td>
                          <td>
                            @if (isLayerActive(det)) {
                              <z-badge status="info">Aktiv</z-badge>
                            } @else {
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="onLayerChange(det.layerId ?? '')"
                              >
                                Auswählen
                              </button>
                            }
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }
            </z-panel>
          </div>
        </z-tab-panel>

        <!-- TAB 2: Pull & Merge Requests -->
        <z-tab-panel value="prs" label="Pull &amp; Merge Requests">
          <div class="forge-tab-body">
            @if (!state.selectedWorkspace()) {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle links einen Workspace aus, um Pull Requests oder Merge Requests zu verwalten.
                <a zBtn="primary" routerLink="/repos" zEmptyAction>Workspaces anzeigen</a>
              </z-empty-state>
            } @else {
              @if (activeDetected() && !activeDetected()!.detected) {
                <z-alert
                  status="warning"
                  title="Kein GitHub- oder GitLab-Remote für diese Ebene erkannt"
                >
                  {{ activeDetected()!.error || 'Prüfe die Git-Remote-URL oder lege eine passende Custom-Instanz im Tab „Instanzen“ an.' }}
                  <button
                    zAlertAction
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="onTabChange('instances')"
                  >
                    Instanzen öffnen
                  </button>
                </z-alert>
              }

              @if (prsError()) {
                <z-alert status="danger" title="Pull &amp; Merge Requests konnten nicht geladen werden">
                  {{ prsError() }}
                </z-alert>
              }

              <z-panel
                [title]="
                  activeDetected()?.fullPath
                    ? 'Pull & Merge Requests — ' + activeDetected()!.fullPath
                    : 'Pull & Merge Requests'
                "
              >
                <div class="z-cluster" zPanelActions>
                  <z-select>
                    <select
                      aria-label="PR-Status filtern"
                      [ngModel]="prStateFilter()"
                      (ngModelChange)="onPRFilterChange($event)"
                    >
                      <option value="open">Offen</option>
                      <option value="closed">Geschlossen / Gemergt</option>
                      <option value="all">Alle</option>
                    </select>
                  </z-select>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingPRs()"
                    (click)="loadPRs()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                </div>

                @if (prs().length === 0 && !loadingPRs()) {
                  <z-empty-state title="Keine Pull oder Merge Requests gefunden">
                    Für den aktuellen Filter ({{ filterLabel(prStateFilter()) }}) liegen keine Einträge vor.
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="Pull und Merge Requests">
                    <table zTable>
                      <thead>
                        <tr>
                          <th>Nr.</th>
                          <th>Titel</th>
                          <th>Branches</th>
                          <th>Autor</th>
                          <th>Status</th>
                          <th>Aktionen</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (pr of prs(); track pr.number) {
                          <tr [class.forge-row--selected]="selectedPRNumber() === pr.number">
                            <td class="mono-sm">{{ prPrefix(pr) }}{{ pr.number }}</td>
                            <td>
                              <div class="forge-cell-stack">
                                <div class="z-cluster">
                                  <button
                                    type="button"
                                    class="forge-title-btn title-sm"
                                    (click)="openPRDetail(pr)"
                                  >
                                    {{ pr.title }}
                                  </button>
                                  @if (pr.url) {
                                    <a
                                      class="forge-link caption z-muted"
                                      [href]="pr.url"
                                      target="_blank"
                                      rel="noopener noreferrer"
                                      title="Auf Forge öffnen"
                                      [attr.aria-label]="'Pull Request ' + prPrefix(pr) + pr.number + ' auf Forge öffnen'"
                                    >
                                      <z-icon name="open_in_new" size="sm" />
                                    </a>
                                  }
                                  @if (pr.draft) {
                                    <z-badge status="warning">Entwurf</z-badge>
                                  }
                                  @if (pr.mergeable) {
                                    <z-badge [status]="mergeableBadgeStatus(pr.mergeable)">
                                      {{ mergeableLabel(pr.mergeable) }}
                                    </z-badge>
                                  }
                                </div>
                                @if (pr.labels && pr.labels.length > 0) {
                                  <div class="forge-labels">
                                    @for (lbl of pr.labels; track lbl) {
                                      <z-badge status="neutral">{{ lbl }}</z-badge>
                                    }
                                  </div>
                                }
                              </div>
                            </td>
                            <td class="mono-sm">
                              {{ pr.sourceBranch }} → {{ pr.targetBranch }}
                            </td>
                            <td class="body-sm">{{ pr.author || '—' }}</td>
                            <td>
                              <z-badge [status]="prStateBadgeStatus(pr.state)" [dot]="true">
                                {{ pr.state }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="forge-merge-row">
                                <button
                                  [zBtn]="selectedPRNumber() === pr.number ? 'primary' : 'secondary'"
                                  size="sm"
                                  type="button"
                                  (click)="togglePRDetail(pr)"
                                >
                                  <z-icon name="rate_review" size="sm" />
                                  {{ selectedPRNumber() === pr.number ? 'Details schließen' : 'Review & Diff' }}
                                </button>
                                @if (pr.state === 'open') {
                                  <z-select>
                                    <select
                                      [attr.aria-label]="'Merge-Methode für Nr. ' + pr.number"
                                      [ngModel]="getMergeMethod(pr.number)"
                                      (ngModelChange)="setMergeMethod(pr.number, $event)"
                                    >
                                      <option value="merge">merge</option>
                                      <option value="squash">squash</option>
                                      <option value="rebase">rebase</option>
                                    </select>
                                  </z-select>
                                  <button
                                    zBtn="primary"
                                    size="sm"
                                    type="button"
                                    [loading]="mergingPRNumber() === pr.number"
                                    (click)="mergePR(pr)"
                                  >
                                    <z-icon name="merge" size="sm" />
                                    Merge
                                  </button>
                                }
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  (click)="togglePRComment(pr.number)"
                                >
                                  <z-icon name="comment" size="sm" />
                                  Kommentar
                                </button>
                              </div>
                            </td>
                          </tr>

                          @if (commentingPRNumber() === pr.number) {
                            <tr>
                              <td colspan="6">
                                <form
                                  class="forge-inline-comment"
                                  (ngSubmit)="submitPRComment(pr)"
                                >
                                  <z-field
                                    [label]="'Kommentar zu ' + prPrefix(pr) + pr.number"
                                    [for]="'pr-comment-' + pr.number"
                                  >
                                    <textarea
                                      zInput
                                      [id]="'pr-comment-' + pr.number"
                                      name="prCommentBody"
                                      rows="2"
                                      [ngModel]="prCommentBody()"
                                      (ngModelChange)="prCommentBody.set($event)"
                                      placeholder="Review-Hinweis oder Rückmeldung schreiben …"
                                    ></textarea>
                                  </z-field>
                                  <div class="z-cluster">
                                    <button
                                      zBtn="primary"
                                      size="sm"
                                      type="submit"
                                      [loading]="submittingPRComment()"
                                    >
                                      <z-icon name="send" size="sm" />
                                      Kommentar senden
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="cancelPRComment()"
                                    >
                                      Abbrechen
                                    </button>
                                  </div>
                                </form>
                              </td>
                            </tr>
                          }
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              </z-panel>

              <!-- Interactive PR / MR Detail & Review Panel -->
              @if (selectedPRDetail(); as activePR) {
                <z-panel
                  [title]="
                    'PR / MR Review — ' + prPrefix(activePR) + activePR.number + ' ' + activePR.title
                  "
                >
                  <div class="z-cluster" zPanelActions>
                    <z-badge [status]="prStateBadgeStatus(activePR.state)" [dot]="true">
                      {{ activePR.state }}
                    </z-badge>
                    @if (activePR.draft) {
                      <z-badge status="warning">Entwurf</z-badge>
                    }
                    @if (activePR.mergeable) {
                      <z-badge [status]="mergeableBadgeStatus(activePR.mergeable)" [dot]="true">
                        {{ mergeableLabel(activePR.mergeable) }}
                      </z-badge>
                    }
                    <span class="forge-stat-add">+{{ activePR.additions ?? totalPRAdditions() }}</span>
                    <span class="forge-stat-del">-{{ activePR.deletions ?? totalPRDeletions() }}</span>
                    <z-badge status="neutral">
                      {{ activePR.changedFiles ?? prFiles().length }} Datei(en)
                    </z-badge>
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="loadingPRDetail()"
                      (click)="reloadSelectedPRDetail()"
                    >
                      <z-icon name="refresh" size="sm" />
                      Aktualisieren
                    </button>
                    @if (activePR.url) {
                      <a
                        zBtn="ghost"
                        size="sm"
                        [href]="activePR.url"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        <z-icon name="open_in_new" size="sm" />
                        Extern
                      </a>
                    }
                    <button zBtn="ghost" size="sm" type="button" (click)="closePRDetail()">
                      <z-icon name="close" size="sm" />
                      Schließen
                    </button>
                  </div>

                  <div class="forge-pr-detail">
                    @if (prDetailError()) {
                      <z-alert status="danger" title="PR/MR Details teilweise nicht ladbar" icon="error">
                        {{ prDetailError() }}
                      </z-alert>
                    }

                    <div class="forge-pr-meta">
                      <div class="z-cluster">
                        <span class="mono-sm">
                          {{ activePR.sourceBranch }} → {{ activePR.targetBranch }}
                        </span>
                        @if (activePR.author) {
                          <span class="body-sm z-muted">von {{ activePR.author }}</span>
                        }
                        @if (activePR.headSha) {
                          <z-badge status="neutral">HEAD {{ shortSha(activePR.headSha) }}</z-badge>
                        }
                      </div>
                      @if (activePR.updatedAt) {
                        <span class="caption z-muted">
                          Aktualisiert: {{ formatDate(activePR.updatedAt) }}
                        </span>
                      }
                    </div>

                    @if (activePR.body?.trim()) {
                      <pre class="forge-pr-body body-sm">{{ activePR.body }}</pre>
                    }

                    <!-- AI PR / MR Review & Auto-Fix Toolbar -->
                    <div class="forge-ai-bar" role="region" aria-label="KI-Review und Auto-Fix">
                      <div class="forge-pr-meta" style="padding: 0; border: 0; background: transparent;">
                        <div class="z-cluster">
                          <z-icon name="smart_toy" size="sm" />
                          <span class="title-sm">KI-Review &amp; Auto-Fix</span>
                          @if (aiReviewResult(); as aiRev) {
                            <z-badge
                              [status]="
                                (aiRev.criticalCount ?? 0) > 0
                                  ? 'danger'
                                  : (aiRev.warningCount ?? 0) > 0
                                    ? 'warning'
                                    : 'success'
                              "
                              [dot]="true"
                            >
                              Statik-Check: {{ aiRev.criticalCount ?? 0 }} krit. /
                              {{ aiRev.warningCount ?? 0 }} Warn.
                              @if (aiRev.verdict) {
                                · {{ aiRev.verdict }}
                              }
                            </z-badge>
                          }
                          @if (prNeedsAttention(activePR)) {
                            <z-badge status="warning" [dot]="true">
                              Konflikte / Änderungen angefordert
                            </z-badge>
                          }
                        </div>

                        <div class="z-cluster">
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            [loading]="runningAIReview()"
                            (click)="runAIReviewPR(activePR)"
                          >
                            <z-icon name="auto_awesome" size="sm" />
                            Mit KI reviewen
                          </button>
                          <button
                            [zBtn]="prNeedsAttention(activePR) ? 'primary' : 'secondary'"
                            size="sm"
                            type="button"
                            [loading]="runningAIFix()"
                            (click)="toggleAIFixPanel()"
                          >
                            <z-icon name="build" size="sm" />
                            Mit KI fixen / Konflikte lösen
                          </button>
                        </div>
                      </div>

                      @if (showAIFixInput()) {
                        <div class="z-stack" style="gap: var(--space-2);">
                          <z-field
                            label="Optionale Anweisungen für den KI-Fix"
                            for="pr-ai-fix-instructions"
                            hint="z. B. Merge-Konflikte auflösen, Review-Feedback umsetzen oder fehlschlagende Tests reparieren."
                          >
                            <input
                              zInput
                              id="pr-ai-fix-instructions"
                              name="aiFixInstructions"
                              [ngModel]="aiFixInstructions()"
                              (ngModelChange)="aiFixInstructions.set($event)"
                              placeholder="Optionale Fix-Anweisungen …"
                            />
                          </z-field>
                          <div class="z-cluster">
                            <button
                              zBtn="primary"
                              size="sm"
                              type="button"
                              [loading]="runningAIFix()"
                              (click)="runAIFixPR(activePR)"
                            >
                              <z-icon name="play_arrow" size="sm" />
                              KI-Fix jetzt starten
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="showAIFixInput.set(false)"
                            >
                              Abbrechen
                            </button>
                          </div>
                        </div>
                      }

                      @if (aiReviewResult(); as aiRev) {
                        @if (aiRev.job?.id || aiRev.jobId) {
                          <z-alert status="info" title="KI-Reviewer-Job gestartet">
                            Job <code class="mono-sm">{{ aiRev.job?.id || aiRev.jobId }}</code> wurde in die Warteschlange eingereiht.
                            @if (aiRev.summary) {
                              {{ aiRev.summary }}
                            }
                          </z-alert>
                        } @else if (aiRev.summary) {
                          <p class="body-sm z-muted" style="margin: 0;">{{ aiRev.summary }}</p>
                        }

                        @if (aiRev.findings && aiRev.findings.length > 0) {
                          <div class="z-stack" style="gap: var(--space-1);">
                            <span class="caption z-muted">
                              <strong>Sofort-Befunde ({{ aiRev.findings.length }}):</strong>
                            </span>
                            @for (f of aiRev.findings.slice(0, 10); track $index) {
                              <div class="forge-ai-finding-row caption">
                                <z-badge
                                  [status]="
                                    f.severity === 'critical' || f.severity === 'high'
                                      ? 'danger'
                                      : f.severity === 'warning' || f.severity === 'medium'
                                        ? 'warning'
                                        : 'info'
                                  "
                                >
                                  {{ f.severity }}
                                </z-badge>
                                @if (f.file) {
                                  <span class="z-mono">
                                    {{ f.file }}{{ f.line ? ':' + f.line : '' }}
                                  </span>
                                }
                                <span>{{ f.message }}</span>
                              </div>
                            }
                          </div>
                        }
                      }

                      @if (aiFixResult(); as aiFix) {
                        <z-alert status="success" title="KI-Auto-Fix gestartet">
                          {{
                            aiFix.message ||
                              'Auto-Fix-Auftrag wurde gestartet (' +
                                (aiFix.job?.id || aiFix.jobId || aiFix.run?.id || aiFix.runId || 'aktiv') +
                                ').'
                          }}
                        </z-alert>
                      }
                    </div>

                    <!-- Changed Files with Expandable Patch Diffs -->
                    <div class="forge-files-stack">
                      <div class="forge-pr-meta" style="padding: var(--space-2) var(--space-3);">
                        <span class="title-sm">
                          Geänderte Dateien ({{ prFiles().length }})
                        </span>
                        @if (prFiles().length > 0) {
                          <div class="z-cluster">
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="expandAllPRFiles()"
                            >
                              Alle aufklappen
                            </button>
                            <button
                              zBtn="ghost"
                              size="sm"
                              type="button"
                              (click)="collapseAllPRFiles()"
                            >
                              Alle zuklappen
                            </button>
                          </div>
                        }
                      </div>

                      @if (loadingPRDetail() && prFiles().length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">Lade geänderte Dateien und Diffs …</p>
                      } @else if (prFiles().length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Keine geänderten Dateien gemeldet.
                        </p>
                      } @else {
                        @for (file of prFiles(); track file.path) {
                          @let expanded = isPRFileExpanded(file.path);
                          <div class="forge-file-card">
                            <div class="forge-file-header-row">
                              <button
                                type="button"
                                class="forge-file-toggle"
                                (click)="togglePRFileExpand(file.path)"
                              >
                                <div class="z-cluster">
                                  <z-icon [name]="expanded ? 'expand_more' : 'chevron_right'" size="sm" />
                                  <z-badge [status]="prFileStatusBadge(file.status)">
                                    {{ file.status }}
                                  </z-badge>
                                  <span class="mono-sm">
                                    @if (file.oldPath && file.oldPath !== file.path) {
                                      <span class="z-muted">{{ file.oldPath }} → </span>
                                    }
                                    {{ file.path }}
                                  </span>
                                  @if (file.binary) {
                                    <z-badge status="neutral">Binär</z-badge>
                                  }
                                  @if (file.truncated) {
                                    <z-badge status="warning">Gekürzt</z-badge>
                                  }
                                </div>
                                <div class="z-cluster">
                                  <span class="forge-stat-add mono-sm">+{{ file.additions }}</span>
                                  <span class="forge-stat-del mono-sm">-{{ file.deletions }}</span>
                                </div>
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                type="button"
                                (click)="prefillInlineComment(file.path)"
                                [title]="'Inline-Kommentar für ' + file.path + ' hinzufügen'"
                              >
                                <z-icon name="add_comment" size="sm" />
                                + Inline-Kommentar
                              </button>
                            </div>

                            @if (expanded) {
                              <div class="forge-file-diff-wrap">
                                @if (file.binary) {
                                  <p class="caption z-muted" style="margin: 0;">
                                    Binärdatei — kein Text-Diff verfügbar.
                                  </p>
                                } @else if (file.patch) {
                                  <app-git-diff-viewer
                                    [diff]="file.patch"
                                    [showLineNumbers]="false"
                                    [ariaLabel]="'PR Diff für ' + file.path"
                                    emptyTitle="Kein Patch verfügbar"
                                    emptyMessage="Für diese Datei wurde kein Patch-Ausschnitt geliefert."
                                  />
                                } @else {
                                  <p class="caption z-muted" style="margin: 0;">
                                    Kein Patch-Diff für diese Datei verfügbar (z. B. reine Umbenennung oder zu groß).
                                  </p>
                                }
                              </div>
                            }
                          </div>
                        }
                      }
                    </div>

                    <!-- Comments List -->
                    <div class="forge-comments-list">
                      <span class="title-sm">Kommentare &amp; Review-Verlauf ({{ prComments().length }})</span>
                      @if (loadingPRDetail() && prComments().length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">Lade Kommentare …</p>
                      } @else if (prComments().length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Noch keine Kommentare zu diesem Pull / Merge Request vorhanden.
                        </p>
                      } @else {
                        @for (comment of prComments(); track comment.id) {
                          <div class="forge-comment-card">
                            <div class="forge-pr-meta" style="padding: 0; border: 0; background: transparent;">
                              <div class="z-cluster">
                                <span class="title-sm">{{ comment.author || 'Unbekannt' }}</span>
                                @if (comment.path) {
                                  <z-badge status="info">
                                    {{ comment.path }}{{ comment.line ? ':' + comment.line : '' }}
                                  </z-badge>
                                }
                              </div>
                              <div class="z-cluster">
                                @if (comment.createdAt) {
                                  <span class="caption z-muted">{{ formatDate(comment.createdAt) }}</span>
                                }
                                @if (comment.url) {
                                  <a
                                    class="forge-link caption z-muted"
                                    [href]="comment.url"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    title="Kommentar auf Forge öffnen"
                                    aria-label="Kommentar auf Forge öffnen"
                                  >
                                    <z-icon name="open_in_new" size="sm" />
                                  </a>
                                }
                              </div>
                            </div>
                            <pre class="forge-comment-body body-sm">{{ comment.body }}</pre>
                          </div>
                        }
                      }
                    </div>

                    <!-- Formal Review Submission Form -->
                    <form class="forge-review-form" (ngSubmit)="submitPRReview(activePR)">
                      <span class="title-sm">Review abgeben</span>
                      <div class="z-cluster" role="group" aria-label="Review-Entscheidung">
                        <button
                          [zBtn]="prReviewEvent() === 'APPROVE' ? 'primary' : 'secondary'"
                          size="sm"
                          type="button"
                          (click)="prReviewEvent.set('APPROVE')"
                        >
                          <z-icon name="check_circle" size="sm" />
                          Approve
                        </button>
                        <button
                          [zBtn]="prReviewEvent() === 'REQUEST_CHANGES' ? 'danger' : 'secondary'"
                          size="sm"
                          type="button"
                          (click)="prReviewEvent.set('REQUEST_CHANGES')"
                        >
                          <z-icon name="edit_note" size="sm" />
                          Request Changes
                        </button>
                        <button
                          [zBtn]="prReviewEvent() === 'COMMENT' ? 'primary' : 'secondary'"
                          size="sm"
                          type="button"
                          (click)="prReviewEvent.set('COMMENT')"
                        >
                          <z-icon name="comment" size="sm" />
                          Comment
                        </button>
                      </div>

                      <z-field
                        label="Review-Nachricht"
                        for="pr-review-body"
                        [hint]="
                          prReviewEvent() === 'APPROVE'
                            ? 'Optional bei Approve — z. B. LGTM oder kurze Hinweise.'
                            : 'Erforderlich für Request Changes und Comment (oder mindestens 1 Inline-Kommentar).'
                        "
                      >
                        <textarea
                          zInput
                          id="pr-review-body"
                          name="prReviewBody"
                          rows="3"
                          [ngModel]="prReviewBody()"
                          (ngModelChange)="prReviewBody.set($event)"
                          placeholder="Review-Feedback, Änderungswünsche oder Freigabe-Notiz …"
                        ></textarea>
                      </z-field>

                      <!-- Inline Diff Comments Builder -->
                      <div class="forge-inline-queue">
                        <div class="forge-pr-meta" style="padding: 0; border: 0; background: transparent;">
                          <span class="title-sm">
                            Inline-Diff-Kommentare ({{ prInlineComments().length }})
                          </span>
                          <span class="caption z-muted">
                            Werden gesammelt mit diesem Review übermittelt
                          </span>
                        </div>

                        <div class="ops-form-row">
                          <z-field label="Dateipfad" for="pr-inline-path">
                            @if (prFiles().length > 0) {
                              <z-select size="sm">
                                <select
                                  id="pr-inline-path"
                                  name="inlineCommentPath"
                                  [ngModel]="inlineCommentPath()"
                                  (ngModelChange)="inlineCommentPath.set($event)"
                                >
                                  <option value="">Datei wählen …</option>
                                  @for (file of prFiles(); track file.path) {
                                    <option [value]="file.path">{{ file.path }}</option>
                                  }
                                </select>
                              </z-select>
                            } @else {
                              <input
                                zInput
                                size="sm"
                                id="pr-inline-path"
                                name="inlineCommentPath"
                                [mono]="true"
                                [ngModel]="inlineCommentPath()"
                                (ngModelChange)="inlineCommentPath.set($event)"
                                placeholder="z. B. src/app/main.ts"
                              />
                            }
                          </z-field>

                          <z-field label="Zeile" for="pr-inline-line">
                            <input
                              zInput
                              size="sm"
                              id="pr-inline-line"
                              name="inlineCommentLine"
                              type="number"
                              min="1"
                              [ngModel]="inlineCommentLine()"
                              (ngModelChange)="inlineCommentLine.set($event)"
                              placeholder="z. B. 42"
                            />
                          </z-field>

                          <z-field label="Inline-Kommentar" for="pr-inline-body">
                            <input
                              zInput
                              size="sm"
                              id="pr-inline-body"
                              name="inlineCommentBody"
                              [ngModel]="inlineCommentBody()"
                              (ngModelChange)="inlineCommentBody.set($event)"
                              placeholder="Hinweis zu dieser Zeile …"
                            />
                          </z-field>
                        </div>

                        <div class="z-cluster">
                          <button
                            zBtn="secondary"
                            size="sm"
                            type="button"
                            (click)="addInlineComment()"
                          >
                            <z-icon name="add_comment" size="sm" />
                            Inline-Kommentar vormerken
                          </button>
                        </div>

                        @if (prInlineComments().length > 0) {
                          <div class="z-stack" style="gap: var(--space-1);">
                            @for (ic of prInlineComments(); track $index) {
                              <div class="forge-inline-queue-item">
                                <div class="z-stack" style="gap: 2px; min-width: 0;">
                                  <div class="z-cluster">
                                    <z-badge status="info">{{ ic.path }}:{{ ic.line }}</z-badge>
                                  </div>
                                  <span class="body-sm">{{ ic.body }}</span>
                                </div>
                                <button
                                  zBtn="ghost"
                                  size="sm"
                                  type="button"
                                  aria-label="Inline-Kommentar entfernen"
                                  (click)="removeInlineComment($index)"
                                >
                                  <z-icon name="close" size="sm" />
                                </button>
                              </div>
                            }
                          </div>
                        }
                      </div>

                      <div class="z-cluster">
                        <button
                          zBtn="primary"
                          size="sm"
                          type="submit"
                          [loading]="submittingPRReview()"
                        >
                          <z-icon name="send" size="sm" />
                          Review absenden ({{ prReviewEventLabel(prReviewEvent()) }}
                          @if (prInlineComments().length > 0) {
                            · {{ prInlineComments().length }} Inline
                          }
                          )
                        </button>
                      </div>
                    </form>
                  </div>
                </z-panel>
              }

              <z-panel title="Neuen Pull / Merge Request erstellen">
                <form class="z-stack" (ngSubmit)="createPR()">
                  <div class="ops-form-row">
                    <z-field label="Titel" for="pr-new-title">
                      <input
                        zInput
                        id="pr-new-title"
                        name="newPRTitle"
                        [ngModel]="newPRTitle()"
                        (ngModelChange)="newPRTitle.set($event)"
                        placeholder="z. B. feat: GitLab Custom-Instanz unterstützen"
                      />
                    </z-field>

                    <z-field label="Source-Branch" for="pr-new-source">
                      <input
                        zInput
                        id="pr-new-source"
                        name="newPRSource"
                        [mono]="true"
                        [ngModel]="newPRSourceBranch()"
                        (ngModelChange)="newPRSourceBranch.set($event)"
                        placeholder="z. B. feat/forge-integration"
                      />
                    </z-field>

                    <z-field label="Target-Branch (optional)" for="pr-new-target">
                      <input
                        zInput
                        id="pr-new-target"
                        name="newPRTarget"
                        [mono]="true"
                        [ngModel]="newPRTargetBranch()"
                        (ngModelChange)="newPRTargetBranch.set($event)"
                        placeholder="z. B. main"
                      />
                    </z-field>
                  </div>

                  <z-field label="Beschreibung" for="pr-new-body">
                    <textarea
                      zInput
                      id="pr-new-body"
                      name="newPRBody"
                      rows="3"
                      [ngModel]="newPRBody()"
                      (ngModelChange)="newPRBody.set($event)"
                      placeholder="Zusammenfassung der Änderungen, Tests und Hinweise …"
                    ></textarea>
                  </z-field>

                  <div class="forge-toggle-row">
                    <div class="forge-toggle-item">
                      <z-toggle
                        [checked]="newPRDraft()"
                        (checkedChange)="newPRDraft.set($event)"
                        ariaLabel="Als Entwurf erstellen"
                      />
                      <span class="body-sm">Als Entwurf (Draft) erstellen</span>
                    </div>
                  </div>

                  <div>
                    <button zBtn="primary" size="sm" type="submit" [loading]="creatingPR()">
                      <z-icon name="add" size="sm" />
                      PR / MR erstellen
                    </button>
                  </div>
                </form>
              </z-panel>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 3: Issues -->
        <z-tab-panel value="issues" label="Issues">
          <div class="forge-tab-body">
            @if (!state.selectedWorkspace()) {
              <z-empty-state title="Kein Workspace ausgewählt">
                Wähle links einen Workspace aus, um Issues anzuzeigen oder per KI lösen zu lassen.
                <a zBtn="primary" routerLink="/repos" zEmptyAction>Workspaces anzeigen</a>
              </z-empty-state>
            } @else {
              @if (activeDetected() && !activeDetected()!.detected) {
                <z-alert
                  status="warning"
                  title="Kein GitHub- oder GitLab-Remote für diese Ebene erkannt"
                >
                  {{ activeDetected()!.error || 'Prüfe die Git-Remote-URL oder lege eine passende Custom-Instanz im Tab „Instanzen“ an.' }}
                  <button
                    zAlertAction
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    (click)="onTabChange('instances')"
                  >
                    Instanzen öffnen
                  </button>
                </z-alert>
              }

              @if (issuesError()) {
                <z-alert status="danger" title="Issues konnten nicht geladen werden">
                  {{ issuesError() }}
                </z-alert>
              }

              <z-panel
                [title]="
                  activeDetected()?.fullPath
                    ? 'Issues — ' + activeDetected()!.fullPath
                    : 'Issues'
                "
              >
                <div class="z-cluster" zPanelActions>
                  <z-select>
                    <select
                      aria-label="Issue-Status filtern"
                      [ngModel]="issueStateFilter()"
                      (ngModelChange)="onIssueFilterChange($event)"
                    >
                      <option value="open">Offen</option>
                      <option value="closed">Geschlossen</option>
                      <option value="all">Alle</option>
                    </select>
                  </z-select>

                  <button
                    zBtn="secondary"
                    size="sm"
                    type="button"
                    [loading]="loadingIssues()"
                    (click)="loadIssues()"
                  >
                    <z-icon name="refresh" size="sm" />
                    Aktualisieren
                  </button>
                </div>

                @if (issues().length === 0 && !loadingIssues()) {
                  <z-empty-state title="Keine Issues gefunden">
                    Für den aktuellen Filter ({{ filterLabel(issueStateFilter()) }}) liegen keine Issues vor.
                  </z-empty-state>
                } @else {
                  <z-table-container ariaLabel="Forge Issues">
                    <table zTable>
                      <thead>
                        <tr>
                          <th>Nr.</th>
                          <th>Titel &amp; Labels</th>
                          <th>Autor</th>
                          <th>Status</th>
                          <th>Aktionen</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (issue of issues(); track issue.number) {
                          <tr>
                            <td class="mono-sm">#{{ issue.number }}</td>
                            <td>
                              <div class="forge-cell-stack">
                                @if (issue.url) {
                                  <a
                                    class="forge-link title-sm"
                                    [href]="issue.url"
                                    target="_blank"
                                    rel="noopener noreferrer"
                                  >
                                    {{ issue.title }}
                                    <z-icon name="open_in_new" size="sm" />
                                  </a>
                                } @else {
                                  <span class="title-sm">{{ issue.title }}</span>
                                }
                                @if (issue.labels && issue.labels.length > 0) {
                                  <div class="forge-labels">
                                    @for (lbl of issue.labels; track lbl) {
                                      <z-badge status="neutral">{{ lbl }}</z-badge>
                                    }
                                  </div>
                                }
                              </div>
                            </td>
                            <td class="body-sm">{{ issue.author || '—' }}</td>
                            <td>
                              <z-badge
                                [status]="issue.state === 'open' ? 'success' : 'neutral'"
                                [dot]="true"
                              >
                                {{ issue.state }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="z-cluster">
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  [loading]="updatingIssueStateNumber() === issue.number"
                                  (click)="toggleIssueState(issue)"
                                >
                                  <z-icon
                                    [name]="issue.state === 'open' ? 'check_circle' : 'replay'"
                                    size="sm"
                                  />
                                  {{ issue.state === 'open' ? 'Schließen' : 'Wiederöffnen' }}
                                </button>
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  [loading]="creatingTaskIssueNumber() === issue.number"
                                  (click)="sendIssueToTaskBoard(issue)"
                                >
                                  <z-icon name="view_kanban" size="sm" />
                                  {{ isIssueSentToTasks(issue.number) ? 'Im Task-Board ✓' : '→ Task-Board' }}
                                </button>
                                <button
                                  zBtn="secondary"
                                  size="sm"
                                  type="button"
                                  (click)="toggleIssueComment(issue.number)"
                                >
                                  <z-icon name="comment" size="sm" />
                                  Kommentieren
                                </button>
                                <button
                                  zBtn="primary"
                                  size="sm"
                                  type="button"
                                  [loading]="solvingIssueNumber() === issue.number"
                                  (click)="solveIssueWithAI(issue)"
                                >
                                  <z-icon name="auto_fix_high" size="sm" />
                                  Mit KI lösen
                                </button>
                              </div>
                            </td>
                          </tr>

                          @if (commentingIssueNumber() === issue.number) {
                            <tr>
                              <td colspan="5">
                                <form
                                  class="forge-inline-comment"
                                  (ngSubmit)="submitIssueComment(issue)"
                                >
                                  <z-field
                                    [label]="'Kommentar zu Issue Nr. ' + issue.number"
                                    [for]="'issue-comment-' + issue.number"
                                  >
                                    <textarea
                                      zInput
                                      [id]="'issue-comment-' + issue.number"
                                      name="issueCommentBody"
                                      rows="2"
                                      [ngModel]="issueCommentBody()"
                                      (ngModelChange)="issueCommentBody.set($event)"
                                      placeholder="Status-Update oder Rückfrage zum Issue schreiben …"
                                    ></textarea>
                                  </z-field>
                                  <div class="z-cluster">
                                    <button
                                      zBtn="primary"
                                      size="sm"
                                      type="submit"
                                      [loading]="submittingIssueComment()"
                                    >
                                      <z-icon name="send" size="sm" />
                                      Kommentar senden
                                    </button>
                                    <button
                                      zBtn="ghost"
                                      size="sm"
                                      type="button"
                                      (click)="cancelIssueComment()"
                                    >
                                      Abbrechen
                                    </button>
                                  </div>
                                </form>
                              </td>
                            </tr>
                          }
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              </z-panel>

              <z-panel title="Neues Issue erstellen">
                <form class="z-stack" (ngSubmit)="createIssue()">
                  <div class="ops-form-row">
                    <z-field label="Titel" for="issue-new-title">
                      <input
                        zInput
                        id="issue-new-title"
                        name="newIssueTitle"
                        [ngModel]="newIssueTitle()"
                        (ngModelChange)="newIssueTitle.set($event)"
                        placeholder="z. B. Bug: Timeout bei Self-Hosted GitLab CI-Logs"
                      />
                    </z-field>

                    <z-field
                      label="Labels (kommagetrennt, optional)"
                      for="issue-new-labels"
                    >
                      <input
                        zInput
                        id="issue-new-labels"
                        name="newIssueLabels"
                        [ngModel]="newIssueLabels()"
                        (ngModelChange)="newIssueLabels.set($event)"
                        placeholder="z. B. bug, backend, high-priority"
                      />
                    </z-field>
                  </div>

                  <z-field label="Beschreibung" for="issue-new-body">
                    <textarea
                      zInput
                      id="issue-new-body"
                      name="newIssueBody"
                      rows="3"
                      [ngModel]="newIssueBody()"
                      (ngModelChange)="newIssueBody.set($event)"
                      placeholder="Schritte zur Reproduktion, Akzeptanzkriterien oder Details …"
                    ></textarea>
                  </z-field>

                  <div>
                    <button zBtn="primary" size="sm" type="submit" [loading]="creatingIssue()">
                      <z-icon name="add" size="sm" />
                      Issue erstellen
                    </button>
                  </div>
                </form>
              </z-panel>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 4: CI / Pipelines -->
        <z-tab-panel value="ci" label="CI / Pipelines">
          @if (activeTab() === 'ci') {
            <div class="forge-tab-body">
              <app-git-forge-ci-repos
                mode="ci"
                [workspaceId]="state.selectedWorkspaceIdResolved()"
                [layerId]="selectedLayerId()"
                [instances]="instances()"
                [detected]="activeDetected()"
              />
            </div>
          }
        </z-tab-panel>

        <!-- TAB 5: Git Sync (Pull / Push / Branches / Tags mit Token) -->
        <z-tab-panel value="sync" label="Git Sync (Pull &amp; Push)">
          @if (activeTab() === 'sync') {
            <div class="forge-tab-body">
              @if (state.selectedWorkspace(); as ws) {
                <app-git-forge-sync
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  [instances]="instances()"
                  [detected]="activeDetected()"
                />
              } @else {
                <z-empty-state title="Kein Workspace gewählt">
                  Wähle links ein Git-Repository aus, um mit deinem GitHub-/GitLab-Token zu fetchen, pullen, pushen und Branches/Tags zu verwalten.
                  <a zBtn="primary" routerLink="/repos" zEmptyAction>Repos verwalten</a>
                </z-empty-state>
              }
            </div>
          }
        </z-tab-panel>

        <!-- TAB 6: Release-Planung, Tags & Changelog -->
        <z-tab-panel value="release-studio" label="Release-Planung &amp; Changelog">
          @if (activeTab() === 'release-studio') {
            <div class="forge-tab-body">
              @if (state.selectedWorkspace(); as ws) {
                <app-git-forge-release-studio
                  [workspaceId]="ws.id"
                  [layerId]="selectedLayerId()"
                  [instances]="instances()"
                  [detected]="activeDetected()"
                />
              } @else {
                <z-empty-state title="Kein Workspace gewählt">
                  Wähle links ein Git-Repository aus, um SemVer-Tags, Conventional-Commits-Changelogs und GitHub-/GitLab-Releases in 1 Klick zu veröffentlichen.
                  <a zBtn="primary" routerLink="/repos" zEmptyAction>Repos verwalten</a>
                </z-empty-state>
              }
            </div>
          }
        </z-tab-panel>

        <!-- TAB 7: Remote-Repos & Klonen -->
        <z-tab-panel value="repos" label="Remote-Repos &amp; Klonen">
          @if (activeTab() === 'repos') {
            <div class="forge-tab-body">
              <app-git-forge-ci-repos
                mode="repos-releases"
                [workspaceId]="state.selectedWorkspaceIdResolved()"
                [layerId]="selectedLayerId()"
                [instances]="instances()"
                [detected]="activeDetected()"
              />
            </div>
          }
        </z-tab-panel>
      </z-tab-group>
    </div>
  `,
})
export class GitForgeComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  readonly activeTab = signal<string>('instances');
  readonly refreshing = signal<boolean>(false);

  // Instances state
  readonly instances = signal<ForgeInstance[]>([]);
  readonly loadingInstances = signal<boolean>(false);
  readonly savingInstance = signal<boolean>(false);
  readonly testingInstanceId = signal<string | null>(null);
  readonly deletingInstanceId = signal<string | null>(null);
  readonly lastTestResult = signal<ForgeConnectionTestResult | null>(null);

  // Instance form state
  readonly editingInstanceId = signal<string | null>(null);
  readonly formProvider = signal<ForgeProvider>('github');
  readonly formName = signal<string>('');
  readonly formBaseUrl = signal<string>('https://github.com');
  readonly formApiBaseUrl = signal<string>('');
  readonly formToken = signal<string>('');
  readonly formDefaultNamespace = signal<string>('');
  readonly formInsecureSkipVerify = signal<boolean>(false);
  readonly formIsDefault = signal<boolean>(false);

  // Workspace/Layer auto-detection state
  readonly detectedRepos = signal<DetectedForgeRepo[]>([]);
  readonly detectingWorkspace = signal<boolean>(false);
  readonly selectedLayerId = signal<string>('');

  // PRs / MRs state
  readonly prs = signal<ForgePullRequest[]>([]);
  readonly loadingPRs = signal<boolean>(false);
  readonly prsError = signal<string>('');
  readonly prStateFilter = signal<ForgeStateFilter>('open');
  readonly mergeMethodByPR = signal<Record<number, MergeMethod>>({});
  readonly mergingPRNumber = signal<number | null>(null);
  readonly commentingPRNumber = signal<number | null>(null);
  readonly prCommentBody = signal<string>('');
  readonly submittingPRComment = signal<boolean>(false);

  // PR / MR Detail & Review Panel state
  readonly selectedPRNumber = signal<number | null>(null);
  readonly selectedPRDetail = signal<ForgePullRequest | null>(null);
  readonly prFiles = signal<ForgePRFileDiff[]>([]);
  readonly prComments = signal<ForgePRComment[]>([]);
  readonly expandedPRFiles = signal<Record<string, boolean>>({});
  readonly loadingPRDetail = signal<boolean>(false);
  readonly prDetailError = signal<string>('');
  readonly prReviewEvent = signal<ForgePRReviewEvent>('APPROVE');
  readonly prReviewBody = signal<string>('');
  readonly submittingPRReview = signal<boolean>(false);

  // Inline diff comments & AI PR Review / Fix state
  readonly prInlineComments = signal<ForgeReviewInlineComment[]>([]);
  readonly inlineCommentPath = signal<string>('');
  readonly inlineCommentLine = signal<number | string>('');
  readonly inlineCommentBody = signal<string>('');
  readonly runningAIReview = signal<boolean>(false);
  readonly aiReviewResult = signal<ForgeAIReviewResponse | null>(null);
  readonly runningAIFix = signal<boolean>(false);
  readonly showAIFixInput = signal<boolean>(false);
  readonly aiFixInstructions = signal<string>('');
  readonly aiFixResult = signal<ForgeAIFixResponse | null>(null);

  // Create PR form state
  readonly newPRTitle = signal<string>('');
  readonly newPRSourceBranch = signal<string>('');
  readonly newPRTargetBranch = signal<string>('');
  readonly newPRBody = signal<string>('');
  readonly newPRDraft = signal<boolean>(false);
  readonly creatingPR = signal<boolean>(false);

  // Issues state
  readonly issues = signal<ForgeIssue[]>([]);
  readonly loadingIssues = signal<boolean>(false);
  readonly issuesError = signal<string>('');
  readonly issueStateFilter = signal<ForgeStateFilter>('open');
  readonly commentingIssueNumber = signal<number | null>(null);
  readonly issueCommentBody = signal<string>('');
  readonly submittingIssueComment = signal<boolean>(false);
  readonly updatingIssueStateNumber = signal<number | null>(null);
  readonly creatingTaskIssueNumber = signal<number | null>(null);
  readonly taskCreatedIssues = signal<Record<number, boolean>>({});
  readonly solvingIssueNumber = signal<number | null>(null);

  // Create Issue form state
  readonly newIssueTitle = signal<string>('');
  readonly newIssueLabels = signal<string>('');
  readonly newIssueBody = signal<string>('');
  readonly creatingIssue = signal<boolean>(false);

  readonly layerOptions = computed<Array<{ id: string; label: string }>>(() => {
    const ws = this.state.selectedWorkspace();
    const detected = this.detectedRepos();

    if (ws?.layers && ws.layers.length > 0) {
      return ws.layers.map((layer) => ({
        id: layer.id,
        label: layer.role ? `${layer.name} (${layer.role})` : layer.name,
      }));
    }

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
    const layerId = this.selectedLayerId();
    if (layerId) {
      return list.find((item) => item.layerId === layerId) ?? list[0];
    }
    return list[0];
  });

  readonly totalPRAdditions = computed<number>(() =>
    this.prFiles().reduce((sum, file) => sum + (file.additions || 0), 0),
  );

  readonly totalPRDeletions = computed<number>(() =>
    this.prFiles().reduce((sum, file) => sum + (file.deletions || 0), 0),
  );

  private lastWorkspaceId = '';
  private prsReqSeq = 0;
  private issuesReqSeq = 0;
  private prDetailReqSeq = 0;

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) {
        return;
      }
      this.lastWorkspaceId = wsId;
      this.prsReqSeq++;
      this.issuesReqSeq++;
      this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
      this.detectedRepos.set([]);
      this.prs.set([]);
      this.issues.set([]);
      this.prsError.set('');
      this.issuesError.set('');
      this.commentingPRNumber.set(null);
      this.commentingIssueNumber.set(null);
      this.taskCreatedIssues.set({});
      this.closePRDetail();

      if (wsId) {
        void this.detectWorkspace(wsId);
      }
    });
  }

  ngOnInit(): void {
    void this.loadInstances();
  }

  async refreshAll(): Promise<void> {
    this.refreshing.set(true);
    try {
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) {
        await this.detectWorkspace(ws.id);
        if (this.activeTab() === 'prs') {
          await this.loadPRs();
        } else if (this.activeTab() === 'issues') {
          await this.loadIssues();
        }
      }
    } finally {
      this.refreshing.set(false);
    }
  }

  onTabChange(tab: string): void {
    this.activeTab.set(tab);
    if (tab === 'prs' && this.state.selectedWorkspace()) {
      void this.loadPRs();
    } else if (tab === 'issues' && this.state.selectedWorkspace()) {
      void this.loadIssues();
    }
  }

  onLayerChange(layerId: string): void {
    this.selectedLayerId.set(layerId);
    this.prsReqSeq++;
    this.issuesReqSeq++;
    this.commentingPRNumber.set(null);
    this.commentingIssueNumber.set(null);
    this.taskCreatedIssues.set({});
    this.closePRDetail();
    if (this.activeTab() === 'prs') {
      void this.loadPRs();
    } else if (this.activeTab() === 'issues') {
      void this.loadIssues();
    }
  }

  isLayerActive(det: DetectedForgeRepo): boolean {
    const active = this.activeDetected();
    if (!active) return false;
    if (det.layerId || active.layerId) {
      return (det.layerId ?? '') === (active.layerId ?? '');
    }
    return det.repoPath === active.repoPath;
  }

  // ---- Instances ----

  async loadInstances(): Promise<void> {
    this.loadingInstances.set(true);
    try {
      const res = await this.forgeApi.listInstances();
      this.instances.set(res.instances ?? []);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Forge-Instanzen konnten nicht geladen werden.'));
    } finally {
      this.loadingInstances.set(false);
    }
  }

  onProviderChange(provider: ForgeProvider): void {
    const prev = this.formProvider();
    this.formProvider.set(provider);
    if (!this.editingInstanceId()) {
      const currentUrl = this.formBaseUrl().trim();
      if (
        !currentUrl ||
        (prev === 'github' && currentUrl === 'https://github.com') ||
        (prev === 'gitlab' && currentUrl === 'https://gitlab.com')
      ) {
        this.formBaseUrl.set(provider === 'gitlab' ? 'https://gitlab.com' : 'https://github.com');
      }
    }
  }

  startEditInstance(inst: ForgeInstance): void {
    this.editingInstanceId.set(inst.id);
    this.formProvider.set(inst.provider);
    this.formName.set(inst.name);
    this.formBaseUrl.set(inst.baseUrl);
    this.formApiBaseUrl.set(inst.apiBaseUrl ?? '');
    this.formToken.set('');
    this.formDefaultNamespace.set(inst.defaultNamespace ?? '');
    this.formInsecureSkipVerify.set(Boolean(inst.insecureSkipVerify));
    this.formIsDefault.set(Boolean(inst.isDefault));
  }

  resetInstanceForm(): void {
    this.editingInstanceId.set(null);
    this.formProvider.set('github');
    this.formName.set('');
    this.formBaseUrl.set('https://github.com');
    this.formApiBaseUrl.set('');
    this.formToken.set('');
    this.formDefaultNamespace.set('');
    this.formInsecureSkipVerify.set(false);
    this.formIsDefault.set(false);
  }

  async saveInstance(): Promise<void> {
    const name = this.formName().trim();
    const baseUrl = this.formBaseUrl().trim();
    if (!name || !baseUrl) {
      this.toast.warning('Bitte mindestens Name und Base URL angeben.');
      return;
    }

    const payload: Partial<ForgeInstance> = {
      name,
      provider: this.formProvider(),
      baseUrl,
      apiBaseUrl: this.formApiBaseUrl().trim() || undefined,
      defaultNamespace: this.formDefaultNamespace().trim() || undefined,
      insecureSkipVerify: this.formInsecureSkipVerify(),
      isDefault: this.formIsDefault(),
    };

    const rawToken = this.formToken().trim();
    if (rawToken) {
      payload.token = rawToken;
    }

    const editId = this.editingInstanceId();
    this.savingInstance.set(true);
    try {
      if (editId) {
        await this.forgeApi.updateInstance(editId, payload);
        this.toast.success(`Instanz „${name}“ aktualisiert.`);
      } else {
        await this.forgeApi.addInstance(payload);
        this.toast.success(`Instanz „${name}“ hinzugefügt.`);
      }
      this.resetInstanceForm();
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) {
        await this.detectWorkspace(ws.id);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Instanz konnte nicht gespeichert werden.'));
    } finally {
      this.savingInstance.set(false);
    }
  }

  async testInstance(inst: ForgeInstance): Promise<void> {
    this.testingInstanceId.set(inst.id);
    try {
      const result = await this.forgeApi.testInstance(inst.id);
      this.lastTestResult.set(result);
      if (result.ok) {
        this.toast.success(
          `Verbindung zu „${inst.name}“ erfolgreich (${result.latencyMs}\u00a0ms).`,
        );
        await this.loadInstances();
      } else {
        this.toast.error(result.error || `Verbindungstest für „${inst.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Verbindungstest fehlgeschlagen.'));
    } finally {
      this.testingInstanceId.set(null);
    }
  }

  async deleteInstance(inst: ForgeInstance): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Forge-Instanz „${inst.name}“ löschen?`,
        body: `Die konfigurierte ${this.providerLabel(inst.provider)}-Instanz (${inst.baseUrl}) inklusive gespeichertem Access Token wird dauerhaft entfernt.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingInstanceId.set(inst.id);
    try {
      await this.forgeApi.deleteInstance(inst.id);
      if (this.editingInstanceId() === inst.id) {
        this.resetInstanceForm();
      }
      if (this.lastTestResult()?.instanceId === inst.id) {
        this.lastTestResult.set(null);
      }
      this.toast.success(`Instanz „${inst.name}“ gelöscht.`);
      await this.loadInstances();
      const ws = this.state.selectedWorkspace();
      if (ws) {
        await this.detectWorkspace(ws.id);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Instanz konnte nicht gelöscht werden.'));
    } finally {
      this.deletingInstanceId.set(null);
    }
  }

  // ---- Workspace Detection ----

  async detectWorkspace(workspaceId: string): Promise<void> {
    if (!workspaceId) return;
    this.detectingWorkspace.set(true);
    try {
      const res = await this.forgeApi.detectWorkspace(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const repos = res.repos ?? [];
      this.detectedRepos.set(repos);

      const currentLayer = this.selectedLayerId();
      if (
        repos.length > 0 &&
        (!currentLayer || !repos.some((r) => (r.layerId ?? '') === currentLayer))
      ) {
        this.selectedLayerId.set(repos[0].layerId ?? '');
      }

      if (this.activeTab() === 'prs') {
        void this.loadPRs();
      } else if (this.activeTab() === 'issues') {
        void this.loadIssues();
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.toast.error(extractError(err, 'Workspace-Erkennung fehlgeschlagen.'));
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.detectingWorkspace.set(false);
      }
    }
  }

  // ---- Pull & Merge Requests ----

  onPRFilterChange(next: ForgeStateFilter): void {
    this.prStateFilter.set(next);
    void this.loadPRs();
  }

  async loadPRs(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const wsId = ws.id;
    const layerId = this.selectedLayerId() || undefined;
    const seq = ++this.prsReqSeq;
    this.loadingPRs.set(true);
    this.prsError.set('');
    try {
      const res = await this.forgeApi.listPRs(wsId, {
        layerId,
        state: this.prStateFilter(),
        limit: 50,
      });
      if (seq !== this.prsReqSeq || this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.prs.set(res.prs ?? []);
    } catch (err: unknown) {
      if (seq !== this.prsReqSeq || this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.prsError.set(extractError(err, 'Pull / Merge Requests konnten nicht geladen werden.'));
      this.prs.set([]);
    } finally {
      if (seq === this.prsReqSeq && this.state.selectedWorkspace()?.id === wsId) {
        this.loadingPRs.set(false);
      }
    }
  }

  togglePRDetail(pr: ForgePullRequest): void {
    if (this.selectedPRNumber() === pr.number) {
      this.closePRDetail();
    } else {
      void this.openPRDetail(pr);
    }
  }

  async openPRDetail(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const wsId = ws.id;
    const layerId = this.selectedLayerId() || undefined;
    const seq = ++this.prDetailReqSeq;

    this.selectedPRNumber.set(pr.number);
    this.selectedPRDetail.set(pr);
    this.prFiles.set([]);
    this.prComments.set([]);
    this.expandedPRFiles.set({});
    this.prDetailError.set('');
    this.aiReviewResult.set(null);
    this.aiFixResult.set(null);
    this.showAIFixInput.set(false);
    this.aiFixInstructions.set('');
    this.prInlineComments.set([]);
    this.inlineCommentPath.set('');
    this.inlineCommentLine.set('');
    this.inlineCommentBody.set('');
    this.loadingPRDetail.set(true);

    try {
      const [detailRes, filesRes, commentsRes] = await Promise.allSettled([
        this.forgeApi.getPRDetail(wsId, pr.number, { layerId }),
        this.forgeApi.getPRFiles(wsId, pr.number, { layerId }),
        this.forgeApi.getPRComments(wsId, pr.number, { layerId }),
      ]);

      if (seq !== this.prDetailReqSeq || this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }

      const errors: string[] = [];

      if (detailRes.status === 'fulfilled' && detailRes.value.pr) {
        this.selectedPRDetail.set(detailRes.value.pr);
      } else if (detailRes.status === 'rejected') {
        errors.push(extractError(detailRes.reason, 'PR-Metadaten konnten nicht geladen werden.'));
      }

      if (filesRes.status === 'fulfilled') {
        const files = filesRes.value.files ?? [];
        this.prFiles.set(files);
        const initialExpanded: Record<string, boolean> = {};
        const firstWithPatch = files.find((f) => Boolean(f.patch)) ?? files[0];
        if (firstWithPatch) {
          initialExpanded[firstWithPatch.path] = true;
        }
        this.expandedPRFiles.set(initialExpanded);
      } else {
        errors.push(extractError(filesRes.reason, 'Geänderte Dateien konnten nicht geladen werden.'));
      }

      if (commentsRes.status === 'fulfilled') {
        this.prComments.set(commentsRes.value.comments ?? []);
      } else {
        errors.push(extractError(commentsRes.reason, 'PR-Kommentare konnten nicht geladen werden.'));
      }

      if (errors.length > 0) {
        this.prDetailError.set(errors.join(' · '));
      }
    } finally {
      if (seq === this.prDetailReqSeq) {
        this.loadingPRDetail.set(false);
      }
    }
  }

  reloadSelectedPRDetail(): void {
    const active = this.selectedPRDetail();
    if (active) {
      void this.openPRDetail(active);
    }
  }

  closePRDetail(): void {
    this.prDetailReqSeq++;
    this.selectedPRNumber.set(null);
    this.selectedPRDetail.set(null);
    this.prFiles.set([]);
    this.prComments.set([]);
    this.expandedPRFiles.set({});
    this.loadingPRDetail.set(false);
    this.prDetailError.set('');
    this.prReviewEvent.set('APPROVE');
    this.prReviewBody.set('');
    this.prInlineComments.set([]);
    this.inlineCommentPath.set('');
    this.inlineCommentLine.set('');
    this.inlineCommentBody.set('');
    this.aiReviewResult.set(null);
    this.aiFixResult.set(null);
    this.showAIFixInput.set(false);
    this.aiFixInstructions.set('');
  }

  prNeedsAttention(pr: ForgePullRequest): boolean {
    const m = (pr.mergeable || '').toLowerCase();
    return (
      m === 'dirty' ||
      m === 'conflicting' ||
      m === 'conflict' ||
      m === 'cannot_be_merged' ||
      m === 'blocked' ||
      this.prReviewEvent() === 'REQUEST_CHANGES'
    );
  }

  prefillInlineComment(path: string): void {
    this.inlineCommentPath.set(path);
    if (!this.inlineCommentLine()) {
      this.inlineCommentLine.set(1);
    }
    this.toast.info(`Datei „${path}“ im Inline-Kommentar-Formular vorausgewählt.`);
  }

  addInlineComment(): void {
    const path = this.inlineCommentPath().trim();
    const lineNum = Number(this.inlineCommentLine());
    const body = this.inlineCommentBody().trim();
    if (!path || !Number.isInteger(lineNum) || lineNum < 1 || !body) {
      this.toast.warning('Bitte Dateipfad, gültige Zeilennummer (≥ 1) und Kommentartext angeben.');
      return;
    }
    this.prInlineComments.update((list) => [
      ...list,
      { path, line: lineNum, side: 'RIGHT', body },
    ]);
    this.inlineCommentBody.set('');
  }

  removeInlineComment(index: number): void {
    this.prInlineComments.update((list) => list.filter((_, idx) => idx !== index));
  }

  async runAIReviewPR(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.runningAIReview.set(true);
    try {
      const res = await this.forgeApi.aiReviewPR(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        launchAgent: true,
        provider: this.state.activeProvider(),
      });
      this.aiReviewResult.set(res);
      const jobId = res.job?.id || res.jobId;
      if (jobId) {
        this.toast.success(
          `KI-Review für ${this.prPrefix(pr)}${pr.number} gestartet (Job ${jobId}).`,
        );
      } else {
        this.toast.success(
          `Statische PR-Analyse für ${this.prPrefix(pr)}${pr.number} abgeschlossen.`,
        );
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Review konnte nicht gestartet werden.'));
    } finally {
      this.runningAIReview.set(false);
    }
  }

  toggleAIFixPanel(): void {
    this.showAIFixInput.update((open) => !open);
  }

  async runAIFixPR(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.runningAIFix.set(true);
    try {
      const res = await this.forgeApi.aiFixPR(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        instructions: this.aiFixInstructions().trim() || undefined,
        provider: this.state.activeProvider(),
      });
      this.aiFixResult.set(res);
      this.showAIFixInput.set(false);
      this.toast.success(
        `KI-Auto-Fix für ${this.prPrefix(pr)}${pr.number} gestartet.`,
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Auto-Fix konnte nicht gestartet werden.'));
    } finally {
      this.runningAIFix.set(false);
    }
  }

  isPRFileExpanded(path: string): boolean {
    return Boolean(this.expandedPRFiles()[path]);
  }

  togglePRFileExpand(path: string): void {
    this.expandedPRFiles.update((prev) => ({ ...prev, [path]: !prev[path] }));
  }

  expandAllPRFiles(): void {
    const next: Record<string, boolean> = {};
    for (const file of this.prFiles()) {
      next[file.path] = true;
    }
    this.expandedPRFiles.set(next);
  }

  collapseAllPRFiles(): void {
    this.expandedPRFiles.set({});
  }

  async submitPRReview(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const event = this.prReviewEvent();
    const body = this.prReviewBody().trim();
    const inlineComments = this.prInlineComments();
    if (event !== 'APPROVE' && !body && inlineComments.length === 0) {
      this.toast.warning(
        `Bitte eine Review-Nachricht oder mindestens einen Inline-Kommentar für „${this.prReviewEventLabel(event)}“ eingeben.`,
      );
      return;
    }

    this.submittingPRReview.set(true);
    try {
      const res = await this.forgeApi.submitPRReview(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        event,
        body: body || undefined,
        comments: inlineComments.length > 0 ? inlineComments : undefined,
      });
      this.toast.success(
        `Review (${res.review?.state || event}) für ${this.prPrefix(pr)}${pr.number} übermittelt.`,
      );
      this.prReviewBody.set('');
      this.prInlineComments.set([]);
      await this.openPRDetail(pr);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR-Review konnte nicht übermittelt werden.'));
    } finally {
      this.submittingPRReview.set(false);
    }
  }

  getMergeMethod(prNumber: number): MergeMethod {
    return this.mergeMethodByPR()[prNumber] ?? 'merge';
  }

  setMergeMethod(prNumber: number, method: MergeMethod): void {
    this.mergeMethodByPR.update((map) => ({ ...map, [prNumber]: method }));
  }

  async mergePR(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const method = this.getMergeMethod(pr.number);
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `${this.prPrefix(pr)}${pr.number} mergen?`,
        body: `„${pr.title}“ (${pr.sourceBranch} → ${pr.targetBranch}) wird auf dem Remote per „${method}“ gemergt. Das lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Mergen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;
    this.mergingPRNumber.set(pr.number);
    try {
      await this.forgeApi.mergePR(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        method,
      });
      this.toast.success(
        `${this.prPrefix(pr)}${pr.number} erfolgreich via „${method}“ gemergt.`,
      );
      if (this.selectedPRNumber() === pr.number) {
        this.closePRDetail();
      }
      await this.loadPRs();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Merge fehlgeschlagen.'));
    } finally {
      this.mergingPRNumber.set(null);
    }
  }

  togglePRComment(prNumber: number): void {
    if (this.commentingPRNumber() === prNumber) {
      this.cancelPRComment();
    } else {
      this.commentingPRNumber.set(prNumber);
      this.prCommentBody.set('');
    }
  }

  cancelPRComment(): void {
    this.commentingPRNumber.set(null);
    this.prCommentBody.set('');
  }

  async submitPRComment(pr: ForgePullRequest): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const body = this.prCommentBody().trim();
    if (!ws || !body) {
      this.toast.warning('Bitte einen Kommentartext eingeben.');
      return;
    }
    this.submittingPRComment.set(true);
    try {
      await this.forgeApi.commentPR(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        body,
      });
      this.toast.success(`Kommentar zu ${this.prPrefix(pr)}${pr.number} gesendet.`);
      this.cancelPRComment();
      if (this.selectedPRNumber() === pr.number) {
        void this.openPRDetail(pr);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Kommentar konnte nicht gesendet werden.'));
    } finally {
      this.submittingPRComment.set(false);
    }
  }

  async createPR(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const title = this.newPRTitle().trim();
    const sourceBranch = this.newPRSourceBranch().trim();
    if (!title || !sourceBranch) {
      this.toast.warning('Bitte Titel und Source-Branch angeben.');
      return;
    }
    this.creatingPR.set(true);
    try {
      const res = await this.forgeApi.createPR(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        title,
        sourceBranch,
        targetBranch: this.newPRTargetBranch().trim() || undefined,
        body: this.newPRBody().trim() || undefined,
        draft: this.newPRDraft(),
      });
      this.toast.success(
        `${this.prPrefix(res.pr)}${res.pr.number} „${res.pr.title}“ erstellt.`,
      );
      this.newPRTitle.set('');
      this.newPRSourceBranch.set('');
      this.newPRTargetBranch.set('');
      this.newPRBody.set('');
      this.newPRDraft.set(false);
      await this.loadPRs();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'PR / MR konnte nicht erstellt werden.'));
    } finally {
      this.creatingPR.set(false);
    }
  }

  // ---- Issues ----

  onIssueFilterChange(next: ForgeStateFilter): void {
    this.issueStateFilter.set(next);
    void this.loadIssues();
  }

  async loadIssues(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const wsId = ws.id;
    const layerId = this.selectedLayerId() || undefined;
    const seq = ++this.issuesReqSeq;
    this.loadingIssues.set(true);
    this.issuesError.set('');
    try {
      const res = await this.forgeApi.listIssues(wsId, {
        layerId,
        state: this.issueStateFilter(),
        limit: 50,
      });
      if (seq !== this.issuesReqSeq || this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.issues.set(res.issues ?? []);
    } catch (err: unknown) {
      if (seq !== this.issuesReqSeq || this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.issuesError.set(extractError(err, 'Issues konnten nicht geladen werden.'));
      this.issues.set([]);
    } finally {
      if (seq === this.issuesReqSeq && this.state.selectedWorkspace()?.id === wsId) {
        this.loadingIssues.set(false);
      }
    }
  }

  async toggleIssueState(issue: ForgeIssue): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const nextState: 'open' | 'closed' = issue.state === 'open' ? 'closed' : 'open';
    this.updatingIssueStateNumber.set(issue.number);
    try {
      await this.forgeApi.updateIssueState(ws.id, issue.number, {
        layerId: this.selectedLayerId() || undefined,
        state: nextState,
      });
      this.toast.success(
        nextState === 'closed'
          ? `Issue #${issue.number} geschlossen.`
          : `Issue #${issue.number} wiedergeöffnet.`,
      );
      await this.loadIssues();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Issue-Status konnte nicht geändert werden.'));
    } finally {
      this.updatingIssueStateNumber.set(null);
    }
  }

  isIssueSentToTasks(issueNumber: number): boolean {
    return Boolean(this.taskCreatedIssues()[issueNumber]);
  }

  async sendIssueToTaskBoard(issue: ForgeIssue): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.creatingTaskIssueNumber.set(issue.number);
    try {
      const targetLayer = this.selectedLayerId().trim() || undefined;
      await firstValueFrom(
        this.http.post<unknown>(`/api/workspaces/${encodeURIComponent(ws.id)}/tasks`, {
          title: `[#${issue.number}] ${issue.title}`,
          description:
            issue.body?.trim() ||
            `${this.providerLabel(issue.provider)} Issue #${issue.number}: ${issue.url}`,
          status: 'backlog',
          priority: 'medium',
          targetLayer,
          tags: issue.labels && issue.labels.length > 0 ? issue.labels : [issue.provider],
          githubIssue: issue.number,
          forgeIssueUrl: issue.url,
          forgeProvider: issue.provider,
        }),
      );
      this.taskCreatedIssues.update((prev) => ({ ...prev, [issue.number]: true }));
      this.toast.success(`Issue #${issue.number} ans Task-Board übergeben.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Task konnte nicht im Task-Board angelegt werden.'));
    } finally {
      this.creatingTaskIssueNumber.set(null);
    }
  }

  toggleIssueComment(issueNumber: number): void {
    if (this.commentingIssueNumber() === issueNumber) {
      this.cancelIssueComment();
    } else {
      this.commentingIssueNumber.set(issueNumber);
      this.issueCommentBody.set('');
    }
  }

  cancelIssueComment(): void {
    this.commentingIssueNumber.set(null);
    this.issueCommentBody.set('');
  }

  async submitIssueComment(issue: ForgeIssue): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const body = this.issueCommentBody().trim();
    if (!ws || !body) {
      this.toast.warning('Bitte einen Kommentartext eingeben.');
      return;
    }
    this.submittingIssueComment.set(true);
    try {
      await this.forgeApi.commentIssue(ws.id, issue.number, {
        layerId: this.selectedLayerId() || undefined,
        body,
      });
      this.toast.success(`Kommentar zu Issue Nr. ${issue.number} gesendet.`);
      this.cancelIssueComment();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Kommentar konnte nicht gesendet werden.'));
    } finally {
      this.submittingIssueComment.set(false);
    }
  }

  async solveIssueWithAI(issue: ForgeIssue): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.solvingIssueNumber.set(issue.number);
    try {
      const providerName = this.providerLabel(issue.provider);
      const det = this.activeDetected();
      const repoLine = det?.fullPath ? `\nRepository: ${det.fullPath}` : '';
      const layerLine = det?.layerName ? `\nLayer: ${det.layerName}` : '';
      const labelsLine =
        issue.labels && issue.labels.length > 0 ? `\nLabels: ${issue.labels.join(', ')}` : '';
      const bodySection = issue.body?.trim() ? `\n\nBeschreibung:\n${issue.body.trim()}` : '';
      const prompt =
        `${providerName} Issue Nr. ${issue.number}: ${issue.title}${repoLine}${layerLine}${labelsLine}\n` +
        `URL: ${issue.url}${bodySection}\n\n` +
        `Analysiere die Anforderungen aus diesem ${providerName}-Issue, implementiere die Lösung sauber im Repository und verifiziere alle Änderungen mit lokalen Tests.`;

      const activeLayerId = this.selectedLayerId().trim();
      if (activeLayerId) {
        await this.api.runLayerJob(ws.id, activeLayerId, {
          mode: 'task',
          prompt,
        });
      } else {
        await this.api.runJob(ws.id, {
          mode: 'task',
          prompt,
          agentName: `${issue.provider}-issue-${issue.number}`,
        });
      }
      await this.state.refreshWorkspaces();
      this.toast.success(`Issue Nr. ${issue.number} an KI-Agenten übergeben.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Job konnte nicht gestartet werden.'));
    } finally {
      this.solvingIssueNumber.set(null);
    }
  }

  async createIssue(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    const title = this.newIssueTitle().trim();
    if (!title) {
      this.toast.warning('Bitte einen Issue-Titel angeben.');
      return;
    }
    const labels = this.newIssueLabels()
      .split(',')
      .map((item) => item.trim())
      .filter((item) => item.length > 0);

    this.creatingIssue.set(true);
    try {
      const res = await this.forgeApi.createIssue(ws.id, {
        layerId: this.selectedLayerId() || undefined,
        title,
        body: this.newIssueBody().trim() || undefined,
        labels: labels.length > 0 ? labels : undefined,
      });
      this.toast.success(`Issue Nr. ${res.issue.number} „${res.issue.title}“ erstellt.`);
      this.newIssueTitle.set('');
      this.newIssueLabels.set('');
      this.newIssueBody.set('');
      await this.loadIssues();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Issue konnte nicht erstellt werden.'));
    } finally {
      this.creatingIssue.set(false);
    }
  }

  // ---- Helpers ----

  providerLabel(provider: ForgeProvider): string {
    return provider === 'gitlab' ? 'GitLab' : 'GitHub';
  }

  providerBadgeStatus(provider: ForgeProvider): ZBadgeStatus {
    return provider === 'gitlab' ? 'warning' : 'info';
  }

  prPrefix(pr: ForgePullRequest): string {
    return pr.provider === 'gitlab' ? '!' : '#';
  }

  prStateBadgeStatus(state: string): ZBadgeStatus {
    if (state === 'open') return 'success';
    if (state === 'merged') return 'info';
    return 'neutral';
  }

  mergeableBadgeStatus(mergeable?: string): ZBadgeStatus {
    const v = (mergeable || '').toLowerCase().trim();
    if (v === 'mergeable' || v === 'clean' || v === 'true' || v === 'can_be_merged') {
      return 'success';
    }
    if (
      v === 'conflicting' ||
      v === 'conflict' ||
      v === 'dirty' ||
      v === 'false' ||
      v === 'cannot_be_merged' ||
      v === 'blocked'
    ) {
      return 'danger';
    }
    if (v === 'checking' || v === 'unchecked' || v === 'unknown' || v === 'unstable') {
      return 'warning';
    }
    return 'neutral';
  }

  mergeableLabel(mergeable?: string): string {
    const v = (mergeable || '').toLowerCase().trim();
    if (v === 'mergeable' || v === 'clean' || v === 'true' || v === 'can_be_merged') {
      return 'Mergebar';
    }
    if (
      v === 'conflicting' ||
      v === 'conflict' ||
      v === 'dirty' ||
      v === 'false' ||
      v === 'cannot_be_merged'
    ) {
      return 'Konflikte';
    }
    if (v === 'checking' || v === 'unchecked') {
      return 'Prüfung…';
    }
    return mergeable || 'Unbekannt';
  }

  prFileStatusBadge(status: string): ZBadgeStatus {
    const s = (status || '').toLowerCase();
    if (s === 'added' || s === 'a') return 'success';
    if (s === 'removed' || s === 'deleted' || s === 'd') return 'danger';
    if (s === 'renamed' || s === 'r') return 'warning';
    return 'info';
  }

  prReviewEventLabel(event: ForgePRReviewEvent): string {
    if (event === 'APPROVE') return 'Approve';
    if (event === 'REQUEST_CHANGES') return 'Request Changes';
    return 'Comment';
  }

  shortSha(sha?: string): string {
    if (!sha) return '';
    return sha.length > 7 ? sha.slice(0, 7) : sha;
  }

  formatDate(iso?: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso;
    return new Intl.DateTimeFormat('de-DE', {
      dateStyle: 'short',
      timeStyle: 'short',
    }).format(d);
  }

  filterLabel(filter: ForgeStateFilter): string {
    if (filter === 'open') return 'Offen';
    if (filter === 'closed') return 'Geschlossen';
    return 'Alle';
  }

  authSourceLabel(source: string): string {
    if (source === 'pat') return 'Personal Access Token';
    if (source === 'gh-cli') return 'gh CLI';
    if (source === 'env') return 'Umgebungsvariable';
    if (source === 'anonymous') return 'Anonym';
    return source;
  }

  hostFromUrl(url?: string): string {
    if (!url) return '';
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  }
}

