import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDialog,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  DiffFinding,
  DiffReviewReport,
  HarnessResult,
  Job,
  LayerRepoStatus,
  ProjectScript,
  RepoStatus,
  ScriptRunResult,
  Workspace,
  WorkspaceRuntimeState,
} from '../../core/models';

type DiffReviewScope = 'working' | 'staged';

interface ExtendedDiffReviewReport extends DiffReviewReport {
  scope?: string;
}

@Component({
  selector: 'app-repos',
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
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .repos-hub-banner {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--info);
      border-radius: var(--radius-md);
    }

    .repos-hub-banner__text {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
      flex: 1 1 280px;
    }

    .repos-summary-bar {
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

    .repos-diff-add {
      color: var(--success);
    }

    .repos-diff-del {
      color: var(--danger);
    }

    .repos-commit-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .repos-commit-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .repos-commit-msg {
      margin: 0;
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text);
      white-space: pre-wrap;
      word-break: break-word;
    }

    .repos-findings {
      display: grid;
      gap: var(--space-2);
    }

    .repos-finding {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-md);
    }

    .repos-finding--critical {
      border-left-color: var(--danger);
      background: var(--danger-subtle);
    }

    .repos-finding--warning {
      border-left-color: var(--warning);
    }

    .repos-finding--info {
      border-left-color: var(--info);
    }

    .repos-snippet {
      margin: 0;
      padding: var(--space-2) var(--space-3);
      background: var(--bg);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      overflow: auto;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text);
    }

    .repos-scripts-scroll {
      max-height: 360px;
      overflow-y: auto;
    }

    .repos-script-out {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .repos-script-out--ok {
      border-left: 3px solid var(--success);
    }

    .repos-script-out--fail {
      border-left: 3px solid var(--danger);
    }

    .repos-script-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }
  `,
  template: `
    <div class="ops-page">
      <z-page-header
        title="Repos, Workspaces & Harness"
        sub="Lokale Git-Repositories & Multi-Repo-Projekte verwalten, 1-Klick .agent/-Harness einrichten und Git-Aktionen ausführen"
      >
      <a zBtn="secondary" size="sm" routerLink="/git-client">
        <z-icon name="commit" size="sm" />
        Git Studio
      </a>
      <a zBtn="secondary" size="sm" routerLink="/git-forge">
        <z-icon name="hub" size="sm" />
        GitHub &amp; GitLab
      </a>
      <a zBtn="primary" size="sm" routerLink="/setup">
        <z-icon name="account_tree" size="sm" />
        Multi-Repo-Projekt einrichten
      </a>
    </z-page-header>

    <z-panel title="Einzelnes Repository / Workspace schnell hinzufügen">
      <form class="z-stack" (ngSubmit)="addWorkspace()">
        <div class="ops-form-row">
          <z-field label="Name" for="ws-name">
            <input zInput id="ws-name" name="name" [(ngModel)]="newName" placeholder="z. B. zenit-ops" />
          </z-field>
          <z-field label="Lokaler Pfad" for="ws-path">
            <input zInput id="ws-path" name="path" [mono]="true" [(ngModel)]="newPath" placeholder="/pfad/zum/git-repo" />
          </z-field>
          <z-field label="Gruppe" for="ws-group">
            <input zInput id="ws-group" name="group" [(ngModel)]="newGroup" placeholder="Core / Kunden / Infra" />
          </z-field>
          <z-field label="Standard-Provider" for="ws-prov">
            <z-select>
              <select id="ws-prov" name="defaultProvider" [(ngModel)]="newProvider">
                <option value="claude-code">Claude Code</option>
                <option value="antigravity">Antigravity</option>
                <option value="codex">Codex CLI</option>
                <option value="gemini-cli">Gemini CLI</option>
                <option value="custom">Custom CLI</option>
              </select>
            </z-select>
          </z-field>
        </div>
        <div>
          <button zBtn="primary" size="sm" type="submit" [loading]="adding()">
            <z-icon name="add" size="sm" />
            Workspace registrieren
          </button>
        </div>
      </form>
    </z-panel>

    <z-panel title="Registrierte Projekte & Workspaces">
      <z-table-container ariaLabel="Workspaces">
        <table zTable>
          <thead>
            <tr>
              <th>Projekt / Workspace</th>
              <th>Gruppe</th>
              <th>Pfad / Repos</th>
              <th>Harness / .agent/</th>
              <th>Aktionen</th>
            </tr>
          </thead>
          <tbody>
            @if (state.workspaces().length === 0) {
              <tr>
                <td colspan="5" class="z-muted">Noch keine Workspaces vorhanden.</td>
              </tr>
            } @else {
              @for (ws of state.workspaces(); track ws.id) {
                <tr>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="ghost" size="sm" (click)="state.selectWorkspace(ws.id)">
                        {{ ws.name }}
                      </button>
                      @if (ws.layers && ws.layers.length > 1) {
                        <z-badge status="info">{{ ws.layers.length }} Repos</z-badge>
                      }
                    </div>
                  </td>
                  <td>{{ ws.group }}</td>
                  <td class="z-mono caption">{{ ws.path }}</td>
                  <td>
                    <div class="z-cluster">
                      @if (ws.hasHarness) {
                        <z-badge status="success">Harness OK</z-badge>
                      } @else {
                        <z-badge status="neutral">Ohne Harness</z-badge>
                      }
                      @if (ws.hasAgentDir) {
                        <z-badge status="info">.agent/</z-badge>
                      }
                      @if (ws.needsAgentMigration) {
                        <z-badge status="warning">Migration empfohlen</z-badge>
                      }
                    </div>
                  </td>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="secondary" size="sm" (click)="runHarnessSetup(ws)">
                        1-Klick Harness
                      </button>
                      <button zBtn="danger" size="sm" (click)="removeWorkspace(ws)">
                        Entfernen
                      </button>
                    </div>
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>

    @if (lastHarnessResult(); as res) {
      <z-alert status="success" title="1-Klick Harness-Setup abgeschlossen (Generischer .agent/-Standard)">
        Pfad: {{ res.workspacePath }} · Erstellt: {{ res.created.join(', ') || 'keine' }} · Aktualisiert: {{ res.updated.join(', ') || 'keine' }} · Übersprungen: {{ res.skipped.length }}
      </z-alert>
    }

    @if (state.selectedWorkspace(); as activeWs) {
      @if (multiRepos().length > 0) {
        <z-panel [title]="'Verknüpfte Repos im Projekt — ' + activeWs.name + ' (' + multiRepos().length + ' Ebenen)'">
          <div class="z-cluster" zPanelActions>
            <button zBtn="secondary" size="sm" [loading]="loadingMulti()" (click)="loadMultiGit(activeWs.id)">
              Alle Repos aktualisieren
            </button>
            <a zBtn="ghost" size="sm" routerLink="/pipelines">Abhängigkeiten bearbeiten</a>
          </div>

          <z-table-container ariaLabel="Verknüpfte Repositories im Multi-Repo-Projekt">
            <table zTable>
              <thead>
                <tr>
                  <th>Repo / Rolle</th>
                  <th>Eigener Agent</th>
                  <th>Abhängigkeiten</th>
                  <th>Git-Status</th>
                  <th>Harness / .agent/</th>
                  <th>Aktion</th>
                </tr>
              </thead>
              <tbody>
                @for (repo of multiRepos(); track repo.layer.id) {
                  <tr>
                    <td>
                      <div class="z-cluster">
                        <span class="title-sm">{{ repo.layer.name }}</span>
                        @if (repo.layer.role) {
                          <z-badge status="info">{{ repo.layer.role }}</z-badge>
                        }
                      </div>
                      <div class="caption z-mono z-subtle">{{ repo.resolvedPath }}</div>
                    </td>
                    <td class="z-mono caption">
                      {{ repo.layer.provider || activeWs.defaultProvider }}
                      @if (repo.layer.model) {
                        <div class="z-subtle">{{ repo.layer.model }}</div>
                      }
                    </td>
                    <td class="z-mono caption">
                      @if ((repo.layer.triggers?.length ?? 0) > 0) {
                        <div>→ {{ repo.layer.triggers.join(', ') }}</div>
                      }
                      @if ((repo.layer.canRequest?.length ?? 0) > 0) {
                        <div>↔ req: {{ repo.layer.canRequest.join(', ') }}</div>
                      }
                      @if (repo.layer.triggerOnlyOnContractChange) {
                        <z-badge status="neutral">Nur bei API-Änderung</z-badge>
                      }
                      @if (repo.layer.requireApproval) {
                        <z-badge status="warning">Freigabe nötig</z-badge>
                      }
                    </td>
                    <td>
                      @if (!repo.git.isGitRepo) {
                        <z-badge status="warning">Kein Git</z-badge>
                      } @else {
                        <div class="z-cluster">
                          <z-badge status="info">{{ repo.git.branch }}</z-badge>
                          @if (repo.git.clean) {
                            <z-badge status="success" [dot]="true">Sauber</z-badge>
                          } @else {
                            <z-badge status="warning" [dot]="true">{{ repo.git.changedFiles?.length ?? 0 }} geändert</z-badge>
                          }
                        </div>
                        @if (repo.git.lastCommit; as c) {
                          <div class="caption z-mono z-subtle">{{ c.short }} — {{ c.subject }}</div>
                        }
                      }
                    </td>
                    <td>
                      <div class="z-cluster">
                        @if (repo.hasHarness) {
                          <z-badge status="success">Harness OK</z-badge>
                        } @else {
                          <z-badge status="neutral">Ohne Harness</z-badge>
                        }
                      </div>
                    </td>
                    <td>
                      <button
                        zBtn="secondary"
                        size="sm"
                        [loading]="settingUpLayer() === repo.layer.id"
                        (click)="runLayerHarnessSetup(activeWs.id, repo.layer.id, repo.layer.name)"
                      >
                        Harness
                      </button>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </z-table-container>
        </z-panel>
      }

      <!-- Workspace Navigation Banner for Git, Forge, Worktrees & Subagents -->
      <section class="repos-hub-banner" aria-label="Weiterführende Git- und Studio-Bereiche">
        <div class="repos-hub-banner__text">
          <span class="title-sm">Spezialisierte Git-, Worktree- &amp; Agent-Studios für {{ activeWs.name }}</span>
          <span class="body-sm z-muted">
            Hier verwaltest du Workspaces, Harness (<span class="z-mono">.agent/</span>) und schnelle Pre-Commit-Checks. Für vollwertiges Staging, Issues/PRs, parallele Branches und Subagents nutze die spezialisierten Studios:
          </span>
        </div>
        <div class="z-cluster">
          <a zBtn="primary" size="sm" routerLink="/git-client">
            <z-icon name="commit" size="sm" />
            Git Studio
          </a>
          <a zBtn="secondary" size="sm" routerLink="/git-forge">
            <z-icon name="hub" size="sm" />
            GitHub &amp; GitLab
          </a>
          <a zBtn="secondary" size="sm" routerLink="/worktrees">
            <z-icon name="account_tree" size="sm" />
            Worktrees
          </a>
          <a zBtn="secondary" size="sm" routerLink="/agents">
            <z-icon name="smart_toy" size="sm" />
            Subagent-Studio
          </a>
        </div>
      </section>

      <z-panel [title]="'Primäres Git-Repository — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <button zBtn="secondary" size="sm" (click)="loadGit(activeWs.id)">Status laden</button>
          <button zBtn="primary" size="sm" (click)="runGitAction('wip')">WIP-Commit</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('pull')">Pull</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('push')">Push</button>
        </div>

        @if (gitStatus(); as st) {
          @if (!st.isGitRepo) {
            <z-alert status="warning" title="Kein Git-Repository erkannt">
              Der Ordner <span class="z-mono">{{ activeWs.path }}</span> enthält kein <span class="z-mono">.git</span>-Verzeichnis.
            </z-alert>
          } @else {
            <div class="z-stack">
              <div class="z-cluster">
                <z-badge status="info">{{ st.branch }}</z-badge>
                @if (st.clean) {
                  <z-badge status="success" [dot]="true">Working Tree sauber</z-badge>
                } @else {
                  <z-badge status="warning" [dot]="true">{{ st.changedFiles.length }} geänderte Dateien</z-badge>
                }
                @if (st.lastCommit; as c) {
                  <span class="caption z-muted z-mono">{{ c.short }} — {{ c.subject }} ({{ c.author }})</span>
                }
              </div>

              <z-field label="Commit-Nachricht (optional für WIP-Commit)" for="git-wip-message">
                <div class="ops-inline-input">
                  <input
                    zInput
                    id="git-wip-message"
                    name="wipMessage"
                    [mono]="true"
                    [ngModel]="wipMessage()"
                    (ngModelChange)="wipMessage.set($event)"
                    placeholder="feat(scope): kurze Beschreibung (leer = automatische WIP-Nachricht)"
                  />
                  @if (wipMessage()) {
                    <button zBtn="ghost" size="sm" type="button" (click)="wipMessage.set('')">Leeren</button>
                  }
                  <button zBtn="primary" size="sm" type="button" (click)="runGitAction('wip')">Commit</button>
                </div>
              </z-field>

              @if (st.changedFiles.length > 0) {
                <z-table-container ariaLabel="Geänderte Dateien">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Status</th>
                        <th>Datei</th>
                        <th>Diff</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (f of st.changedFiles; track f.path) {
                        <tr>
                          <td class="z-mono">{{ f.status }}</td>
                          <td class="z-mono">{{ f.path }}</td>
                          <td>
                            <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, f.path)">Diff</button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <div class="z-cluster">
                <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, '')">Gesamten Diff anzeigen</button>
              </div>

              @if (diffOutput()) {
                <pre class="ops-code-box mono-sm">{{ diffOutput() }}</pre>
              }
            </div>
          }
        }
      </z-panel>

      <z-panel [title]="'Pre-Commit Sicherheits- & Diff-Review — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <z-select size="sm">
            <select
              aria-label="Diff-Scope für Pre-Commit-Prüfung"
              [ngModel]="diffScope()"
              (ngModelChange)="onDiffScopeChange($event)"
            >
              <option value="working">Arbeitsverzeichnis</option>
              <option value="staged">Nur Gestaged (--cached)</option>
            </select>
          </z-select>
          <button zBtn="secondary" size="sm" type="button" [loading]="scanningDiff()" (click)="scanDiffReview(activeWs.id)">
            <z-icon name="fact_check" size="sm" />
            Diff prüfen
          </button>
          <button zBtn="primary" size="sm" type="button" [loading]="launchingAIReview()" (click)="launchAIDiffReview(activeWs.id)">
            <z-icon name="smart_toy" size="sm" />
            KI Deep-Review starten
          </button>
        </div>

        <div class="z-stack">
          @if (diffReviewError()) {
            <z-alert status="warning" title="Pre-Commit-Prüfung fehlgeschlagen">
              {{ diffReviewError() }}
            </z-alert>
          }

          @if (diffReview(); as review) {
            <div class="repos-summary-bar">
              <div class="z-cluster">
                @if (review.safeToCommit) {
                  <z-badge status="success" [dot]="true">Bereit für Commit</z-badge>
                } @else {
                  <z-badge status="danger" [dot]="true">Kritische Funde!</z-badge>
                }
                <z-badge status="neutral">
                  Scope: {{ diffScopeLabel(review.scope || diffScope()) }}
                </z-badge>
                <span class="caption z-muted z-mono">
                  {{ review.scannedRepos }} Repos · {{ review.changedFiles }} geänderte Dateien
                </span>
                <span class="caption z-mono">
                  <span class="repos-diff-add">+{{ review.additions }}</span>
                  /
                  <span class="repos-diff-del">-{{ review.deletions }}</span>
                </span>
              </div>
              <div class="z-cluster">
                <z-badge [status]="review.criticalCount > 0 ? 'danger' : 'neutral'">
                  Kritisch: {{ review.criticalCount }}
                </z-badge>
                <z-badge [status]="review.warningCount > 0 ? 'warning' : 'neutral'">
                  Warnungen: {{ review.warningCount }}
                </z-badge>
                <z-badge [status]="review.infoCount > 0 ? 'info' : 'neutral'">
                  Hinweise: {{ review.infoCount }}
                </z-badge>
              </div>
            </div>

            @if (review.suggestedCommit) {
              <div class="repos-commit-box">
                <div class="repos-commit-head">
                  <span class="title-sm">Vorgeschlagene Conventional Commit-Message</span>
                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      (click)="applySuggestedCommit(review.suggestedCommit)"
                    >
                      <z-icon name="check_circle" size="sm" />
                      In Commit-Feld übernehmen
                    </button>
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      (click)="copySuggestedCommit(review.suggestedCommit)"
                    >
                      <z-icon name="content_copy" size="sm" />
                      Kopieren
                    </button>
                  </div>
                </div>
                <pre class="repos-commit-msg mono-sm">{{ review.suggestedCommit }}</pre>
              </div>
            }

            @if (review.findings.length === 0) {
              <z-alert status="success" title="Keine Sicherheits- oder Qualitätsfunde im Diff">
                Alle geprüften Repositories sind frei von erkannten Secret-Leaks, Debug-Resten und Schutzpfad-Verletzungen.
              </z-alert>
            } @else {
              <div class="repos-findings">
                @for (finding of review.findings; track $index) {
                  <div
                    class="repos-finding"
                    [class.repos-finding--critical]="finding.severity === 'critical'"
                    [class.repos-finding--warning]="finding.severity === 'warning'"
                    [class.repos-finding--info]="finding.severity === 'info'"
                  >
                    <div class="z-cluster">
                      <z-badge [status]="findingSeverityStatus(finding.severity)">
                        {{ findingSeverityLabel(finding.severity) }}
                      </z-badge>
                      <z-badge [status]="findingCategoryStatus(finding.category)">
                        {{ findingCategoryLabel(finding.category) }}
                      </z-badge>
                      <span class="caption z-mono z-muted">
                        {{ finding.repo }} · {{ finding.file }}@if (finding.line) {:{{ finding.line }}}
                      </span>
                    </div>
                    <div class="body-sm">{{ finding.message }}</div>
                    @if (finding.snippet) {
                      <pre class="repos-snippet mono-sm">{{ finding.snippet }}</pre>
                    }
                  </div>
                }
              </div>
            }
          } @else if (!scanningDiff()) {
            <p class="body-sm z-muted">
              Prüft alle Repositories des Workspaces lokal (0 Tokens) auf Secret-Leaks, Debug-Reste, große Dateien und
              geschützte System-/Geheimnispfade (<span class="z-mono">.env</span>, <span class="z-mono">.git/</span>) und erstellt eine passende Conventional Commit-Message.
            </p>
          }
        </div>
      </z-panel>

      <z-panel [title]="'Projekt-Skripte (1-Klick-Runner) — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          @if (projectScripts().length > 0) {
            <z-badge status="neutral">{{ projectScripts().length }} Skripte</z-badge>
          }
          <button zBtn="secondary" size="sm" [loading]="loadingScripts()" (click)="loadProjectScripts(activeWs.id)">
            <z-icon name="refresh" size="sm" />
            Aktualisieren
          </button>
        </div>

        <div class="z-stack">
          @if (scriptsError()) {
            <z-alert status="warning" title="Projekt-Skripte konnten nicht geladen werden">
              {{ scriptsError() }}
            </z-alert>
          }

          <z-table-container class="repos-scripts-scroll" ariaLabel="Projekt-Skripte">
            <table zTable>
              <thead>
                <tr>
                  <th>Ebene</th>
                  <th>Quelle</th>
                  <th>Skript</th>
                  <th>Befehl</th>
                  <th>Aktion</th>
                </tr>
              </thead>
              <tbody>
                @if (projectScripts().length === 0) {
                  <tr>
                    <td colspan="5" class="z-muted">
                      @if (loadingScripts()) {
                        Suche Projekt-Skripte…
                      } @else {
                        Keine Projekt-Skripte (npm, make, go, cargo, python, docker, hook) erkannt.
                      }
                    </td>
                  </tr>
                } @else {
                  @for (s of projectScripts(); track s.id) {
                    <tr>
                      <td>
                        <span class="title-sm">{{ s.layerName }}</span>
                      </td>
                      <td>
                        <z-badge [status]="scriptSourceBadgeStatus(s.source)">{{ s.source }}</z-badge>
                      </td>
                      <td>
                        <div class="title-sm">{{ s.name }}</div>
                        @if (s.description) {
                          <div class="caption z-subtle">{{ s.description }}</div>
                        }
                      </td>
                      <td class="z-mono mono-sm">{{ s.command }}</td>
                      <td>
                        <button
                          zBtn="primary"
                          size="sm"
                          [loading]="runningScriptId() === s.id"
                          [disabled]="runningScriptId() !== null && runningScriptId() !== s.id"
                          (click)="runProjectScript(activeWs.id, s)"
                        >
                          <z-icon name="play_arrow" size="sm" />
                          Starten
                        </button>
                      </td>
                    </tr>
                  }
                }
              </tbody>
            </table>
          </z-table-container>

          @if (scriptResult(); as res) {
            <div
              class="repos-script-out"
              [class.repos-script-out--ok]="res.ok"
              [class.repos-script-out--fail]="!res.ok"
            >
              <div class="repos-script-head">
                <div class="z-cluster">
                  @if (res.ok) {
                    <z-badge status="success" [dot]="true">Erfolgreich</z-badge>
                  } @else {
                    <z-badge status="danger" [dot]="true">Fehlgeschlagen</z-badge>
                  }
                  <span class="title-sm">{{ res.name }}</span>
                  <span class="caption z-mono z-muted">{{ res.command }}</span>
                </div>
                <div class="z-cluster">
                  <z-badge [status]="res.exitCode === 0 ? 'success' : 'danger'">Exit {{ res.exitCode }}</z-badge>
                  <z-badge status="neutral">{{ formatDuration(res.durationSec) }}</z-badge>
                  <button zBtn="ghost" size="sm" type="button" (click)="scriptResult.set(null)">Schließen</button>
                </div>
              </div>
              <pre class="ops-code-box mono-sm">{{ res.output || '(Keine Ausgabe)' }}</pre>
            </div>
          }
        </div>
      </z-panel>
    }
    </div>
  `,
})
export class ReposComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  newName = '';
  newPath = '';
  newGroup = 'Core';
  newProvider = 'claude-code';
  readonly adding = signal(false);

  readonly gitStatus = signal<RepoStatus | null>(null);
  readonly multiRepos = signal<LayerRepoStatus[]>([]);
  readonly loadingMulti = signal(false);
  readonly settingUpLayer = signal<string | null>(null);
  readonly diffOutput = signal<string>('');
  readonly wipMessage = signal<string>('');
  readonly lastHarnessResult = signal<HarnessResult | null>(null);

  readonly diffScope = signal<DiffReviewScope>('working');
  readonly diffReview = signal<ExtendedDiffReviewReport | null>(null);
  readonly scanningDiff = signal<boolean>(false);
  readonly launchingAIReview = signal<boolean>(false);
  readonly diffReviewError = signal<string>('');

  readonly projectScripts = signal<ProjectScript[]>([]);
  readonly loadingScripts = signal<boolean>(false);
  readonly scriptsError = signal<string>('');
  readonly runningScriptId = signal<string | null>(null);
  readonly scriptResult = signal<ScriptRunResult | null>(null);

  private lastWorkspaceId: string | null = null;
  private diffScanSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.diffScanSeq++;
      if (wsId) {
        this.wipMessage.set('');
        this.diffReview.set(null);
        this.diffReviewError.set('');
        this.scanningDiff.set(false);
        this.scriptResult.set(null);
        this.runningScriptId.set(null);
        void this.loadGit(wsId);
        void this.loadMultiGit(wsId);
        void this.loadProjectScripts(wsId);
      } else {
        this.gitStatus.set(null);
        this.multiRepos.set([]);
        this.diffOutput.set('');
        this.wipMessage.set('');
        this.diffReview.set(null);
        this.diffReviewError.set('');
        this.scanningDiff.set(false);
        this.projectScripts.set([]);
        this.scriptsError.set('');
        this.loadingScripts.set(false);
        this.runningScriptId.set(null);
        this.scriptResult.set(null);
      }
    });
  }

  async addWorkspace(): Promise<void> {
    if (!this.newPath.trim()) {
      this.toast.error('Bitte einen gültigen lokalen Ordnerpfad angeben.');
      return;
    }
    this.adding.set(true);
    try {
      const ws = await this.api.addWorkspace({
        name: this.newName.trim(),
        path: this.newPath.trim(),
        group: this.newGroup.trim() || 'Default',
        defaultProvider: this.newProvider,
      });
      this.newName = '';
      this.newPath = '';
      await this.state.refreshWorkspaces();
      this.state.selectWorkspace(ws.id);
      this.toast.success(`Workspace „${ws.name}“ hinzugefügt.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Workspace konnte nicht hinzugefügt werden.'));
    } finally {
      this.adding.set(false);
    }
  }

  async removeWorkspace(ws: Workspace): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Workspace „${ws.name}“ entfernen?`,
        body: `Der Workspace (${ws.path}) wird aus der Zenit-Ops-Konfiguration entfernt. Lokale Dateien und Git-Repositories auf der Festplatte bleiben unverändert erhalten.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    try {
      await this.api.deleteWorkspace(ws.id);
      await this.state.refreshWorkspaces();
      this.toast.show(`Workspace „${ws.name}“ aus Konfiguration entfernt (Dateien bleiben erhalten).`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  async runHarnessSetup(ws: Workspace): Promise<void> {
    try {
      const res = await this.api.setupHarness(ws.id);
      this.lastHarnessResult.set(res);
      await this.state.refreshWorkspaces();
      await this.loadMultiGit(ws.id);
      this.toast.success(`Harness (.agent/) für „${ws.name}“ eingerichtet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Harness-Setup fehlgeschlagen.'));
    }
  }

  async runLayerHarnessSetup(workspaceId: string, layerId: string, layerName: string): Promise<void> {
    this.settingUpLayer.set(layerId);
    try {
      const res = await this.api.setupLayerHarness(workspaceId, layerId);
      this.lastHarnessResult.set(res);
      await this.loadMultiGit(workspaceId);
      await this.state.refreshWorkspaces();
      this.toast.success(`Harness (.agent/) für Repo „${layerName}“ eingerichtet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Layer-Harness fehlgeschlagen.'));
    } finally {
      this.settingUpLayer.set(null);
    }
  }

  async loadMultiGit(workspaceId: string): Promise<void> {
    this.loadingMulti.set(true);
    try {
      const res = await this.api.getMultiGitStatus(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.multiRepos.set(res.repos ?? []);
    } catch {
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.multiRepos.set([]);
    } finally {
      this.loadingMulti.set(false);
    }
  }

  async loadGit(workspaceId: string): Promise<void> {
    try {
      const st = await this.api.getGitStatus(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.gitStatus.set(st);
      this.diffOutput.set('');
    } catch {
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.gitStatus.set(null);
    }
  }

  async loadDiff(workspaceId: string, file: string): Promise<void> {
    try {
      const res = await this.api.getGitDiff(workspaceId, file);
      if (this.state.selectedWorkspace()?.id !== workspaceId) return;
      this.diffOutput.set(res.diff || 'Keine uncommitteten Diff-Änderungen vorhanden.');
    } catch {
      this.toast.error('Diff konnte nicht geladen werden.');
    }
  }

  async runGitAction(action: 'wip' | 'pull' | 'push'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res =
        action === 'wip'
          ? await this.api.gitWipCommit(ws.id, this.wipMessage().trim())
          : action === 'pull'
            ? await this.api.gitPull(ws.id)
            : await this.api.gitPush(ws.id);
      if (action === 'wip') {
        this.wipMessage.set('');
      }
      this.toast.success(`Git ${res.action}: ${res.output || 'OK'}`);
      await this.loadGit(ws.id);
      await this.loadMultiGit(ws.id);
    } catch (err: unknown) {
      const output = (err as { error?: { output?: string } })?.error?.output;
      this.toast.error(output || extractError(err, 'Git-Aktion fehlgeschlagen.'));
    }
  }

  onDiffScopeChange(scope: DiffReviewScope): void {
    this.diffScope.set(scope);
    const ws = this.state.selectedWorkspace();
    if (ws && this.diffReview() && !this.scanningDiff()) {
      void this.scanDiffReview(ws.id);
    }
  }

  diffScopeLabel(scope?: string): string {
    return scope === 'staged' ? 'Nur Gestaged (--cached)' : 'Arbeitsverzeichnis';
  }

  async scanDiffReview(workspaceId: string): Promise<void> {
    const seq = ++this.diffScanSeq;
    const scope = this.diffScope();
    this.scanningDiff.set(true);
    this.diffReviewError.set('');
    try {
      const report = await firstValueFrom(
        this.http.get<ExtendedDiffReviewReport>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/review/diff?scope=${encodeURIComponent(scope)}`,
        ),
      );
      if (seq !== this.diffScanSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.diffReview.set({ ...report, scope: report.scope || scope, findings: report.findings ?? [] });
      if (report.safeToCommit) {
        this.toast.success(`Diff (${this.diffScopeLabel(scope)}) geprüft — bereit für Commit.`);
      } else {
        this.toast.error(`Diff (${this.diffScopeLabel(scope)}) geprüft — ${report.criticalCount} kritische Funde erkannt!`);
      }
    } catch (err: unknown) {
      if (seq !== this.diffScanSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = extractError(err, 'Diff-Prüfung fehlgeschlagen.');
      this.diffReviewError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.diffScanSeq && this.state.selectedWorkspace()?.id === workspaceId) {
        this.scanningDiff.set(false);
      }
    }
  }

  async launchAIDiffReview(workspaceId: string): Promise<void> {
    this.launchingAIReview.set(true);
    this.diffReviewError.set('');
    const scope = this.diffScope();
    try {
      const res = await firstValueFrom(
        this.http.post<{
          job: Job;
          report: ExtendedDiffReviewReport;
          runtime: WorkspaceRuntimeState;
        }>(`/api/workspaces/${encodeURIComponent(workspaceId)}/review/ai`, { scope }),
      );
      if (res.report && this.state.selectedWorkspace()?.id === workspaceId) {
        this.diffReview.set({
          ...res.report,
          scope: res.report.scope || scope,
          findings: res.report.findings ?? [],
        });
      }
      await this.state.refreshWorkspaces();
      this.toast.success('KI Deep-Review gestartet — Weiterleitung zu Mission Control.');
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = extractError(err, 'KI Deep-Review konnte nicht gestartet werden.');
      this.diffReviewError.set(msg);
      this.toast.error(msg);
    } finally {
      this.launchingAIReview.set(false);
    }
  }

  applySuggestedCommit(message: string): void {
    const trimmed = message.trim();
    if (!trimmed) return;
    this.wipMessage.set(trimmed);
    this.toast.success('Commit-Nachricht ins Commit-Feld übernommen.');
  }

  async copySuggestedCommit(message: string): Promise<void> {
    const trimmed = message.trim();
    if (!trimmed) return;
    try {
      await navigator.clipboard.writeText(trimmed);
      this.toast.success('Commit-Message in die Zwischenablage kopiert.');
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  findingSeverityStatus(severity: DiffFinding['severity']): ZBadgeStatus {
    if (severity === 'critical') return 'danger';
    if (severity === 'warning') return 'warning';
    return 'info';
  }

  findingSeverityLabel(severity: DiffFinding['severity']): string {
    if (severity === 'critical') return 'Kritisch';
    if (severity === 'warning') return 'Warnung';
    return 'Hinweis';
  }

  findingCategoryStatus(category: DiffFinding['category']): ZBadgeStatus {
    if (category === 'secret' || category === 'protection') return 'danger';
    if (category === 'debug' || category === 'large_file') return 'warning';
    return 'info';
  }

  findingCategoryLabel(category: DiffFinding['category']): string {
    switch (category) {
      case 'secret':
        return 'Secret';
      case 'protection':
        return 'Pfad-Schutz';
      case 'debug':
        return 'Debug';
      case 'large_file':
        return 'Große Datei';
      case 'quality':
        return 'Qualität';
    }
  }

  async loadProjectScripts(workspaceId: string): Promise<void> {
    this.loadingScripts.set(true);
    this.scriptsError.set('');
    try {
      const res = await this.api.listProjectScripts(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.projectScripts.set(res.scripts ?? []);
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = extractError(err, 'Projekt-Skripte konnten nicht geladen werden.');
      this.projectScripts.set([]);
      this.scriptsError.set(msg);
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.loadingScripts.set(false);
      }
    }
  }

  async runProjectScript(workspaceId: string, script: ProjectScript): Promise<void> {
    this.runningScriptId.set(script.id);
    try {
      const res = await this.api.runProjectScript(workspaceId, { scriptId: script.id });
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.scriptResult.set(res);
      if (res.ok) {
        this.toast.success(`Skript „${script.name}“ erfolgreich (${this.formatDuration(res.durationSec)}).`);
      } else {
        this.toast.error(`Skript „${script.name}“ fehlgeschlagen (Exit ${res.exitCode}).`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Skript-Ausführung fehlgeschlagen.'));
    } finally {
      if (this.runningScriptId() === script.id) {
        this.runningScriptId.set(null);
      }
    }
  }

  scriptSourceBadgeStatus(source: ProjectScript['source']): ZBadgeStatus {
    switch (source) {
      case 'npm':
      case 'go':
      case 'docker':
        return 'info';
      case 'cargo':
      case 'hook':
        return 'warning';
      case 'python':
        return 'success';
      case 'make':
        return 'neutral';
    }
  }

  formatDuration(seconds: number): string {
    if (!Number.isFinite(seconds) || seconds < 0) {
      return '0,00\u00a0s';
    }
    return `${seconds.toFixed(2).replace('.', ',')}\u00a0s`;
  }
}

