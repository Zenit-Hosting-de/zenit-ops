import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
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
import {
  DiffFinding,
  DiffReviewReport,
  GitHubIssue,
  GitHubRun,
  HarnessResult,
  LayerRepoStatus,
  ProjectScript,
  RepoStatus,
  ScriptRunResult,
  Workspace,
} from '../../core/models';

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
    <z-page-header
      title="Repos, Workspaces & Harness"
      sub="Lokale Git-Repositories & Multi-Repo-Projekte verwalten, 1-Klick Harness einrichten (Claude-Dateien geschützt) und Git-Aktionen ausführen"
    >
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
          <button zBtn="primary" type="submit" [loading]="adding()">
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
              <th>Harness / Schutz</th>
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
                      @if (ws.hasClaudeDir) {
                        <z-badge status="info">.claude geschützt</z-badge>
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
      <z-alert status="success" title="1-Klick Harness-Setup abgeschlossen (.claude/ & CLAUDE.md unberührt)">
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
                  <th>Harness / Schutz</th>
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
                      @if (repo.layer.triggers.length > 0) {
                        <div>→ {{ repo.layer.triggers.join(', ') }}</div>
                      }
                      @if (repo.layer.canRequest.length > 0) {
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
                            <z-badge status="warning" [dot]="true">{{ repo.git.changedFiles.length }} geändert</z-badge>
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
                        @if (repo.hasClaudeDir) {
                          <z-badge status="info">.claude geschützt</z-badge>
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
          <button zBtn="secondary" size="sm" [loading]="scanningDiff()" (click)="scanDiffReview(activeWs.id)">
            <z-icon name="fact_check" size="sm" />
            Diff prüfen
          </button>
          <button zBtn="primary" size="sm" [loading]="launchingAIReview()" (click)="launchAIDiffReview(activeWs.id)">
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
                Alle geprüften Repositories sind frei von erkannten Secret-Leaks, Debug-Resten und .claude/-Schutzverletzungen.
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
              geschützte <span class="z-mono">.claude/</span>-Pfade und erstellt eine passende Conventional Commit-Message.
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

          <z-table-container ariaLabel="Projekt-Skripte">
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

      <z-panel [title]="'GitHub Issues & CI-Diagnose — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <button zBtn="secondary" size="sm" [loading]="loadingGitHub()" (click)="loadGitHub(activeWs.id)">
            Laden
          </button>
        </div>

        <div class="z-stack">
          @if (githubIssuesError() && githubRunsError() && githubIssuesError() === githubRunsError()) {
            <z-alert status="warning" title="GitHub-Abfrage nicht verfügbar">
              {{ githubIssuesError() }}
            </z-alert>
          } @else {
            @if (githubIssuesError()) {
              <z-alert status="warning" title="GitHub Issues nicht verfügbar">
                {{ githubIssuesError() }}
              </z-alert>
            }
            @if (githubRunsError()) {
              <z-alert status="warning" title="GitHub Actions Runs nicht verfügbar">
                {{ githubRunsError() }}
              </z-alert>
            }
          }

          <div class="z-stack">
            <div class="title-sm">Offene GitHub Issues</div>
            <z-table-container ariaLabel="Offene GitHub Issues">
              <table zTable>
                <thead>
                  <tr>
                    <th>#</th>
                    <th>Titel &amp; Labels</th>
                    <th>Autor</th>
                    <th>Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @if (githubIssues().length === 0) {
                    <tr>
                      <td colspan="4" class="z-muted">
                        @if (loadingGitHub()) {
                          Lade offene GitHub Issues…
                        } @else {
                          Keine offenen Issues gefunden.
                        }
                      </td>
                    </tr>
                  } @else {
                    @for (issue of githubIssues(); track issue.number) {
                      <tr>
                        <td class="z-mono">#{{ issue.number }}</td>
                        <td>
                          <div class="z-stack">
                            <a [href]="issue.url" target="_blank" rel="noopener noreferrer">
                              {{ issue.title }}
                            </a>
                            @if (issue.labels.length > 0) {
                              <div class="z-cluster">
                                @for (label of issue.labels; track label) {
                                  <z-badge status="neutral">{{ label }}</z-badge>
                                }
                              </div>
                            }
                          </div>
                        </td>
                        <td class="z-mono caption">{{ issue.author || '—' }}</td>
                        <td>
                          <div class="z-cluster">
                            @if (activeWs.layers && activeWs.layers.length > 0) {
                              <button
                                zBtn="primary"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="startIssueAsPipeline(activeWs, issue)"
                              >
                                Als Pipeline starten
                              </button>
                              <button
                                zBtn="ghost"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="sendIssueToAgent(activeWs, issue)"
                              >
                                An Agent senden
                              </button>
                            } @else {
                              <button
                                zBtn="primary"
                                size="sm"
                                [loading]="workingIssue() === issue.number"
                                (click)="sendIssueToAgent(activeWs, issue)"
                              >
                                An Agent senden
                              </button>
                            }
                          </div>
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>

          <hr class="ops-divider" />

          <div class="z-stack">
            <div class="title-sm">Letzte GitHub Actions Runs</div>
            <z-table-container ariaLabel="GitHub Actions Runs">
              <table zTable>
                <thead>
                  <tr>
                    <th>Workflow / Titel</th>
                    <th>Branch</th>
                    <th>Status</th>
                    <th>Aktion</th>
                  </tr>
                </thead>
                <tbody>
                  @if (githubRuns().length === 0) {
                    <tr>
                      <td colspan="4" class="z-muted">
                        @if (loadingGitHub()) {
                          Lade GitHub Actions Runs…
                        } @else {
                          Keine GitHub Actions Runs vorhanden.
                        }
                      </td>
                    </tr>
                  } @else {
                    @for (run of githubRuns(); track run.databaseId) {
                      <tr>
                        <td>
                          <div class="z-stack">
                            <a [href]="run.url" target="_blank" rel="noopener noreferrer">
                              {{ run.displayTitle || run.workflowName }}
                            </a>
                            <span class="caption z-subtle z-mono">
                              {{ run.workflowName }} · #{{ run.databaseId }}
                            </span>
                          </div>
                        </td>
                        <td class="z-mono caption">{{ run.headBranch || '—' }}</td>
                        <td>
                          <z-badge [status]="runBadgeStatus(run)" [dot]="true">
                            {{ run.conclusion || run.status }}
                          </z-badge>
                        </td>
                        <td>
                          @if (isFailedRun(run)) {
                            <button
                              zBtn="danger"
                              size="sm"
                              [loading]="fixingRunId() === run.databaseId"
                              (click)="fixFailedRun(activeWs, run)"
                            >
                              CI-Fehler mit KI fixen
                            </button>
                          } @else {
                            <span class="caption z-subtle">—</span>
                          }
                        </td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </div>
        </div>
      </z-panel>
    }
  `,
})
export class ReposComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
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

  readonly diffReview = signal<DiffReviewReport | null>(null);
  readonly scanningDiff = signal<boolean>(false);
  readonly launchingAIReview = signal<boolean>(false);
  readonly diffReviewError = signal<string>('');

  readonly projectScripts = signal<ProjectScript[]>([]);
  readonly loadingScripts = signal<boolean>(false);
  readonly scriptsError = signal<string>('');
  readonly runningScriptId = signal<string | null>(null);
  readonly scriptResult = signal<ScriptRunResult | null>(null);

  readonly githubIssues = signal<GitHubIssue[]>([]);
  readonly githubRuns = signal<GitHubRun[]>([]);
  readonly githubIssuesError = signal<string>('');
  readonly githubRunsError = signal<string>('');
  readonly loadingGitHub = signal<boolean>(false);
  readonly workingIssue = signal<number | null>(null);
  readonly fixingRunId = signal<number | null>(null);

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        this.wipMessage.set('');
        this.diffReview.set(null);
        this.diffReviewError.set('');
        this.scanningDiff.set(false);
        this.scriptResult.set(null);
        this.runningScriptId.set(null);
        void this.loadGit(ws.id);
        void this.loadMultiGit(ws.id);
        void this.loadProjectScripts(ws.id);
        void this.loadGitHub(ws.id);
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
        this.githubIssues.set([]);
        this.githubRuns.set([]);
        this.githubIssuesError.set('');
        this.githubRunsError.set('');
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
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Workspace konnte nicht hinzugefügt werden.';
      this.toast.error(msg);
    } finally {
      this.adding.set(false);
    }
  }

  async removeWorkspace(ws: Workspace): Promise<void> {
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
      this.toast.success(`Harness für „${ws.name}“ eingerichtet (.claude/ geschützt).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Harness-Setup fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  async runLayerHarnessSetup(workspaceId: string, layerId: string, layerName: string): Promise<void> {
    this.settingUpLayer.set(layerId);
    try {
      const res = await this.api.setupLayerHarness(workspaceId, layerId);
      this.lastHarnessResult.set(res);
      await this.loadMultiGit(workspaceId);
      await this.state.refreshWorkspaces();
      this.toast.success(`Harness für Repo „${layerName}“ eingerichtet (.claude/ geschützt).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Layer-Harness fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.settingUpLayer.set(null);
    }
  }

  async loadMultiGit(workspaceId: string): Promise<void> {
    this.loadingMulti.set(true);
    try {
      const res = await this.api.getMultiGitStatus(workspaceId);
      this.multiRepos.set(res.repos ?? []);
    } catch {
      this.multiRepos.set([]);
    } finally {
      this.loadingMulti.set(false);
    }
  }

  async loadGit(workspaceId: string): Promise<void> {
    try {
      const st = await this.api.getGitStatus(workspaceId);
      this.gitStatus.set(st);
      this.diffOutput.set('');
    } catch {
      this.gitStatus.set(null);
    }
  }

  async loadDiff(workspaceId: string, file: string): Promise<void> {
    try {
      const res = await this.api.getGitDiff(workspaceId, file);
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
      const msg = (err as { error?: { output?: string; error?: string } })?.error?.output ?? 'Git-Aktion fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  async scanDiffReview(workspaceId: string): Promise<void> {
    this.scanningDiff.set(true);
    this.diffReviewError.set('');
    try {
      const report = await this.api.scanDiffReview(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.diffReview.set({ ...report, findings: report.findings ?? [] });
      if (report.safeToCommit) {
        this.toast.success('Diff geprüft — bereit für Commit.');
      } else {
        this.toast.error(`Diff geprüft — ${report.criticalCount} kritische Funde erkannt!`);
      }
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Diff-Prüfung fehlgeschlagen.';
      this.diffReviewError.set(msg);
      this.toast.error(msg);
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.scanningDiff.set(false);
      }
    }
  }

  async launchAIDiffReview(workspaceId: string): Promise<void> {
    this.launchingAIReview.set(true);
    this.diffReviewError.set('');
    try {
      const res = await this.api.launchAIDiffReview(workspaceId);
      if (res.report && this.state.selectedWorkspace()?.id === workspaceId) {
        this.diffReview.set({ ...res.report, findings: res.report.findings ?? [] });
      }
      await this.state.refreshWorkspaces();
      this.toast.success('KI Deep-Review gestartet — Weiterleitung zu Mission Control.');
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'KI Deep-Review konnte nicht gestartet werden.';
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
        return '.claude-Schutz';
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
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Projekt-Skripte konnten nicht geladen werden.';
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
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Skript-Ausführung fehlgeschlagen.';
      this.toast.error(msg);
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

  async loadGitHub(workspaceId: string): Promise<void> {
    this.loadingGitHub.set(true);
    this.githubIssuesError.set('');
    this.githubRunsError.set('');
    try {
      const [issuesRes, runsRes] = await Promise.all([
        this.api.listGitHubIssues(workspaceId, 20),
        this.api.listGitHubRuns(workspaceId, 15),
      ]);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.githubIssues.set(issuesRes.issues ?? []);
      this.githubIssuesError.set(issuesRes.error ?? '');
      this.githubRuns.set(runsRes.runs ?? []);
      this.githubRunsError.set(runsRes.error ?? '');
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'GitHub-Daten konnten nicht geladen werden.';
      this.githubIssues.set([]);
      this.githubRuns.set([]);
      this.githubIssuesError.set(msg);
      this.githubRunsError.set(msg);
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.loadingGitHub.set(false);
      }
    }
  }

  async startIssueAsPipeline(ws: Workspace, issue: GitHubIssue): Promise<void> {
    const startLayer = ws.layers?.[0]?.id;
    if (!startLayer) {
      await this.sendIssueToAgent(ws, issue);
      return;
    }
    this.workingIssue.set(issue.number);
    try {
      const labelsText = issue.labels.length > 0 ? ` [${issue.labels.join(', ')}]` : '';
      const ticket = `GitHub Issue #${issue.number}: ${issue.title}${labelsText}\nURL: ${issue.url}\n\nBitte analysiere und löse dieses GitHub Issue sauber inkl. Tests und Verifizierung.`;
      const res = await this.api.startPipeline(ws.id, {
        startLayer,
        ticket,
        autoRetry: true,
      });
      this.state.upsertPipelineRun(res.run);
      this.toast.success(`Pipeline für Issue #${issue.number} gestartet.`);
      await this.router.navigate(['/pipelines']);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Pipeline konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.workingIssue.set(null);
    }
  }

  async sendIssueToAgent(ws: Workspace, issue: GitHubIssue): Promise<void> {
    this.workingIssue.set(issue.number);
    try {
      const labelsText = issue.labels.length > 0 ? `\nLabels: ${issue.labels.join(', ')}` : '';
      const prompt = `GitHub Issue #${issue.number}: ${issue.title}${labelsText}\nURL: ${issue.url}\n\nAnalysiere die Anforderungen aus diesem GitHub Issue, implementiere die Lösung sauber im Repository und verifiziere die Änderungen mit lokalen Tests.`;
      await this.api.runJob(ws.id, {
        mode: 'task',
        prompt,
        agentName: `github-issue-#${issue.number}`,
      });
      await this.state.refreshWorkspaces();
      this.toast.success(`Issue #${issue.number} an Agent gesendet.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Agent-Job konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.workingIssue.set(null);
    }
  }

  async fixFailedRun(ws: Workspace, run: GitHubRun): Promise<void> {
    this.fixingRunId.set(run.databaseId);
    try {
      const usePipeline = (ws.layers?.length ?? 0) > 1;
      const res = await this.api.debugGitHubRun(ws.id, String(run.databaseId), { usePipeline });
      if (res.run) {
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`CI-Fix-Pipeline für Run #${run.databaseId} gestartet.`);
        await this.router.navigate(['/pipelines']);
      } else {
        await this.state.refreshWorkspaces();
        this.toast.success(`KI-CI-Diagnose für Run #${run.databaseId} gestartet.`);
        await this.router.navigate(['/mission-control']);
      }
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'CI-Fehler-Diagnose konnte nicht gestartet werden.';
      this.toast.error(msg);
    } finally {
      this.fixingRunId.set(null);
    }
  }

  isFailedRun(run: GitHubRun): boolean {
    const c = (run.conclusion || '').toLowerCase();
    return c === 'failure' || c === 'timed_out' || c === 'startup_failure';
  }

  runBadgeStatus(run: GitHubRun): ZBadgeStatus {
    const c = (run.conclusion || '').toLowerCase();
    if (c === 'success') return 'success';
    if (c === 'failure' || c === 'timed_out' || c === 'startup_failure') return 'danger';
    if (c === 'cancelled' || c === 'skipped') return 'neutral';
    return 'info';
  }
}

