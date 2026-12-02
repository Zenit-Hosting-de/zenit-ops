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
  ForgeConnectionTestResult,
  ForgeInstance,
  ForgeIssue,
  ForgeProvider,
  ForgePullRequest,
} from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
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
                          ? 'https://git.zenit-hosting.de'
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
                      placeholder="z. B. Zenit-Hosting-de oder team/backend"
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
                          <tr>
                            <td class="mono-sm">{{ prPrefix(pr) }}{{ pr.number }}</td>
                            <td>
                              <div class="forge-cell-stack">
                                <div class="z-cluster">
                                  @if (pr.url) {
                                    <a
                                      class="forge-link title-sm"
                                      [href]="pr.url"
                                      target="_blank"
                                      rel="noopener noreferrer"
                                    >
                                      {{ pr.title }}
                                      <z-icon name="open_in_new" size="sm" />
                                    </a>
                                  } @else {
                                    <span class="title-sm">{{ pr.title }}</span>
                                  }
                                  @if (pr.draft) {
                                    <z-badge status="warning">Entwurf</z-badge>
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
  private readonly forgeApi = inject(ForgeApiService);
  private readonly toast = inject(ZToast);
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

  private lastWorkspaceId = '';

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) {
        return;
      }
      this.lastWorkspaceId = wsId;
      this.selectedLayerId.set(ws?.layers?.[0]?.id ?? '');
      this.detectedRepos.set([]);
      this.prs.set([]);
      this.issues.set([]);
      this.prsError.set('');
      this.issuesError.set('');
      this.commentingPRNumber.set(null);
      this.commentingIssueNumber.set(null);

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
    this.commentingPRNumber.set(null);
    this.commentingIssueNumber.set(null);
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
    this.loadingPRs.set(true);
    this.prsError.set('');
    try {
      const res = await this.forgeApi.listPRs(wsId, {
        layerId,
        state: this.prStateFilter(),
        limit: 50,
      });
      if (this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.prs.set(res.prs ?? []);
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.prsError.set(extractError(err, 'Pull / Merge Requests konnten nicht geladen werden.'));
      this.prs.set([]);
    } finally {
      if (this.state.selectedWorkspace()?.id === wsId) {
        this.loadingPRs.set(false);
      }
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
    this.mergingPRNumber.set(pr.number);
    try {
      await this.forgeApi.mergePR(ws.id, pr.number, {
        layerId: this.selectedLayerId() || undefined,
        method,
      });
      this.toast.success(
        `${this.prPrefix(pr)}${pr.number} erfolgreich via „${method}“ gemergt.`,
      );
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
    this.loadingIssues.set(true);
    this.issuesError.set('');
    try {
      const res = await this.forgeApi.listIssues(wsId, {
        layerId,
        state: this.issueStateFilter(),
        limit: 50,
      });
      if (this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.issues.set(res.issues ?? []);
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== wsId) {
        return;
      }
      this.issuesError.set(extractError(err, 'Issues konnten nicht geladen werden.'));
      this.issues.set([]);
    } finally {
      if (this.state.selectedWorkspace()?.id === wsId) {
        this.loadingIssues.set(false);
      }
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

      await this.api.runJob(ws.id, {
        mode: 'task',
        prompt,
        agentName: `${issue.provider}-issue-${issue.number}`,
      });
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
