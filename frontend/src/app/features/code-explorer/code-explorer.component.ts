import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
} from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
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
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  CodeFilePreview,
  CodeSearchMatch,
  CodeTodoItem,
  LayerConfig,
  TaskPriority,
  Workspace,
} from '../../core/models';

const PREVIEW_PAGE_SIZE = 400;

interface ExtendedCodeFilePreview extends CodeFilePreview {
  startLine?: number;
  totalLines?: number;
}

interface PreviewTargetMeta {
  file: string;
  layerId: string;
  layerName: string;
}

interface DevPowerPrompt {
  id: string;
  title: string;
  category: string;
  badgeStatus: ZBadgeStatus;
  icon: string;
  mode: 'round' | 'verifier' | 'chat';
  summary: string;
  prompt: string;
}

const DEV_POWER_PROMPTS: readonly DevPowerPrompt[] = [
  {
    id: 'code-review',
    title: 'Code Review & Diff-Qualität',
    category: 'Qualität',
    badgeStatus: 'info',
    icon: 'rate_review',
    mode: 'verifier',
    summary:
      'Prüft aktuelle Änderungen und Kernmodule auf Lesbarkeit, Typ-Sicherheit, Fehlerbehandlung, Edge-Cases und Projekt-Policies.',
    prompt:
      'Führe ein gründliches Code Review der aktuellen Änderungen (git diff / git status) sowie der betroffenen Module durch. Prüfe Typ-Sicherheit, Fehlerbehandlung, Edge-Cases, Architektur-Konsistenz und Projekt-Policies. Liste konkrete Verbesserungen mit Datei:Zeile auf und behebe offensichtliche Qualitätsmängel direkt.',
  },
  {
    id: 'security-audit',
    title: 'Security & Auth-Audit',
    category: 'Sicherheit',
    badgeStatus: 'danger',
    icon: 'security',
    mode: 'verifier',
    summary:
      'Untersucht Authentifizierung, Autorisierung, Eingabevalidierung, Path-Traversal, Command/SQL-Injection und Secrets-Handling.',
    prompt:
      'Führe ein umfassendes Security- und Auth-Audit durch. Prüfe insbesondere Authentifizierung, Autorisierung, Input-Validierung, Path-Traversal, Command- und SQL-Injection, Secrets-Handling, CORS/CSRF sowie Least-Privilege-Prinzipien. Dokumentiere Risiken nach Schweregrad (mit Datei:Zeile) und schließe kritische Sicherheitslücken direkt.',
  },
  {
    id: 'performance-races',
    title: 'Performance & Race-Condition-Check',
    category: 'Performance',
    badgeStatus: 'warning',
    icon: 'speed',
    mode: 'verifier',
    summary:
      'Analysiert Nebenläufigkeit, Locking/Mutexes, Speicher-/Goroutine-/Subscription-Leaks, N+1-Abfragen und Hot-Paths.',
    prompt:
      'Analysiere die Codebasis gezielt auf Performance-Engpässe und Race Conditions. Prüfe Concurrency, Locks/Mutexes, potenzielle Goroutine-/Memory-/Subscription-Leaks, N+1-Queries, unnötige Re-Renders und blockierende I/O-Pfade. Liefere einen priorisierten Befundbericht mit Datei:Zeile und optimiere eindeutige Bottlenecks direkt.',
  },
  {
    id: 'unit-integration-tests',
    title: 'Unit- & Integration-Tests ergänzen',
    category: 'Tests',
    badgeStatus: 'success',
    icon: 'science',
    mode: 'round',
    summary:
      'Identifiziert ungetestete kritische Pfade und Randfälle, ergänzt wartbare Unit- & Integration-Tests und führt die Testsuite aus.',
    prompt:
      'Identifiziere die wichtigsten ungetesteten oder schwach abgedeckten Codepfade, Fehlerfälle und Randbedingungen. Ergänze saubere, deterministische Unit- und Integration-Tests gemäß Projektkonventionen und führe anschließend Build und vollständige Testsuite aus, bis alle Tests grün sind.',
  },
  {
    id: 'refactoring-clean-code',
    title: 'Refactoring & Clean-Code',
    category: 'Architektur',
    badgeStatus: 'neutral',
    icon: 'cleaning_services',
    mode: 'round',
    summary:
      'Vereinfacht komplexe Funktionen, entfernt Duplikate und toten Code und verbessert Modularität bei unverändertem Verhalten.',
    prompt:
      'Analysiere gewachsene Module auf hohe Komplexität, Code-Duplikate, unklare Benennungen und toten Code. Führe ein gezieltes, sicheres Clean-Code-Refactoring durch, ohne bestehende öffentliche Schnittstellen oder Verhalten ungewollt zu brechen. Verifiziere das Ergebnis mit Build und Tests.',
  },
  {
    id: 'openapi-contracts-sync',
    title: 'OpenAPI / CONTRACTS.md synchronisieren',
    category: 'Contracts',
    badgeStatus: 'info',
    icon: 'api',
    mode: 'round',
    summary:
      'Gleicht Backend-Endpunkte, DTOs und Client-Typen mit OpenAPI / CONTRACTS.md ab und behebt Contract-Drift über Repos hinweg.',
    prompt:
      'Vergleiche die tatsächlich implementierten API-Endpunkte, Request/Response-DTOs, Fehlercodes und Events mit CONTRACTS.md bzw. vorhandenen OpenAPI-Definitionen sowie den konsumierenden Clients (Frontend/Daemon). Behebe Abweichungen (Contract-Drift), aktualisiere CONTRACTS.md vollständig und prüfe Typ- und Build-Kompatibilität.',
  },
];

@Component({
  selector: 'app-code-explorer',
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
    ZTabGroup,
    ZTabPanel,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZEmptyState,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .ce-tab-body {
      padding-top: var(--space-4);
    }

    .ce-search-toggles {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-4);
    }

    .ce-preview-pager {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ce-snippet {
      display: block;
      max-width: 520px;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
      color: var(--text);
    }

    .ce-todo-text {
      display: block;
      max-width: 480px;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .ce-prompt-grid {
      display: grid;
      gap: var(--space-4);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 900px) {
      .ce-prompt-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .ce-prompt-card {
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      min-width: 0;
    }

    .ce-prompt-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .ce-prompt-card__title {
      display: inline-flex;
      align-items: center;
      gap: var(--space-2);
      color: var(--text);
    }

    .ce-prompt-preview {
      margin: 0;
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
      color: var(--text-muted);
      white-space: pre-wrap;
      word-break: break-word;
    }

    .ce-prompt-card__foot {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding-top: var(--space-1);
    }

    .ce-search-actions {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }
  `,
  template: `
    <z-page-header
      title="Code-Explorer &amp; Dev-Snippets"
      [sub]="headerSubtitle()"
    >
      @if (state.selectedWorkspace()) {
        <a zBtn="ghost" size="sm" routerLink="/mission-control">
          <z-icon name="hub" size="sm" />
          Mission Control
        </a>
        <a zBtn="ghost" size="sm" routerLink="/pipelines">
          <z-icon name="alt_route" size="sm" />
          Pipelines
        </a>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Projekt ausgewählt">
        Wähle links ein Projekt aus oder starte den Einrichtungs-Assistenten, um Cross-Repo Code-Suche, TODO-Radar und Entwickler-Prompts zu nutzen.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
      </z-empty-state>
    } @else {
      @let ws = state.selectedWorkspace()!;

      <z-tab-group
        ariaLabel="Code-Explorer Bereiche"
        [(value)]="activeTab"
        (valueChange)="onTabChange($event)"
      >
        <!-- TAB 1: Cross-Repo Code-Suche -->
        <z-tab-panel value="search" label="Cross-Repo Code-Suche">
          <div class="z-stack ce-tab-body">
            <z-panel title="Code über alle Repositories durchsuchen">
              <form class="z-stack" (ngSubmit)="runSearch()">
                <div class="ops-form-row">
                  <z-field
                    label="Suchbegriff (Text, Symbol oder Regex — Enter zum Suchen)"
                    for="ce-search-query"
                  >
                    <input
                      zInput
                      id="ce-search-query"
                      name="searchQuery"
                      [mono]="true"
                      [(ngModel)]="searchQuery"
                      placeholder="z. B. runLayerJob, AuthMiddleware, TODO, /api/workspaces"
                    />
                  </z-field>

                  <z-field label="Repo / Layer-Filter" for="ce-search-layer">
                    <z-select>
                      <select
                        id="ce-search-layer"
                        name="selectedLayer"
                        [(ngModel)]="selectedLayer"
                      >
                        <option value="">
                          Alle Repos ({{ layers().length > 0 ? layers().length + ' Ebenen' : ws.name }})
                        </option>
                        @for (layer of layers(); track layer.id) {
                          <option [value]="layer.id">
                            {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>

                  <z-field
                    label="Pfad-Glob (optional)"
                    for="ce-search-glob"
                    hint="z. B. *.go, frontend/**/*.ts, internal/**"
                  >
                    <input
                      zInput
                      id="ce-search-glob"
                      name="searchPathGlob"
                      [mono]="true"
                      [(ngModel)]="searchPathGlob"
                      placeholder="*.go oder frontend/**/*.ts"
                    />
                  </z-field>
                </div>

                <div class="ce-search-toggles">
                  <z-checkbox
                    [checked]="searchRegex()"
                    (checkedChange)="searchRegex.set($event)"
                  >
                    Regex (Regulärer Ausdruck)
                  </z-checkbox>
                  <z-checkbox
                    [checked]="searchCaseSensitive()"
                    (checkedChange)="searchCaseSensitive.set($event)"
                  >
                    Groß-/Kleinschreibung beachten (Case-Sensitive)
                  </z-checkbox>
                </div>

                <div class="ce-search-actions">
                  <button
                    zBtn="primary"
                    type="submit"
                    [loading]="searching()"
                  >
                    <z-icon name="search" size="sm" />
                    Suchen
                  </button>
                  @if (searchPerformed() || searchQuery.trim().length > 0 || searchPathGlob.trim().length > 0 || searchRegex() || searchCaseSensitive()) {
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      (click)="clearSearch()"
                    >
                      Zurücksetzen
                    </button>
                  }
                  @if (searchPerformed()) {
                    <z-badge status="neutral">
                      {{ matches().length }} Treffer für „{{ lastSearchQuery() }}“
                    </z-badge>
                    @if (lastSearchRegex()) {
                      <z-badge status="info">Regex</z-badge>
                    }
                    @if (lastSearchCaseSensitive()) {
                      <z-badge status="info">Case-Sensitive</z-badge>
                    }
                    @if (lastSearchPathGlob(); as glob) {
                      <z-badge status="neutral">
                        <span class="z-mono">Glob: {{ glob }}</span>
                      </z-badge>
                    }
                  }
                </div>
              </form>
            </z-panel>

            @if (searchError(); as err) {
              <z-alert status="danger" title="Code-Suche fehlgeschlagen">
                {{ err }}
              </z-alert>
            }

            <z-panel
              [title]="searchPerformed() ? 'Suchergebnisse (' + matches().length + ' Treffer)' : 'Suchergebnisse'"
            >
              <z-table-container ariaLabel="Cross-Repo Code-Suchergebnisse">
                <table zTable>
                  <thead>
                    <tr>
                      <th>Repo / Layer</th>
                      <th>Datei : Zeile</th>
                      <th>Code-Treffer</th>
                      <th>Aktionen</th>
                    </tr>
                  </thead>
                  <tbody>
                    @if (!searchPerformed()) {
                      <tr>
                        <td colspan="4" class="z-muted">
                          Gib oben einen Suchbegriff ein und drücke Enter oder klicke auf „Suchen“, um alle Repos in {{ ws.name }} zu durchsuchen.
                        </td>
                      </tr>
                    } @else if (matches().length === 0) {
                      <tr>
                        <td colspan="4" class="z-muted">
                          Keine Treffer für „{{ lastSearchQuery() }}“ gefunden.
                        </td>
                      </tr>
                    } @else {
                      @for (m of matches(); track matchKey(m, $index)) {
                        <tr>
                          <td>
                            <z-badge [status]="layerBadgeStatus(m.layerId)">
                              {{ m.layerName || m.layerId || ws.name }}
                            </z-badge>
                          </td>
                          <td class="z-mono caption">
                            {{ m.file }}:{{ m.line }}
                          </td>
                          <td>
                            <code class="mono-sm ce-snippet" [title]="m.text">{{ m.text }}</code>
                          </td>
                          <td>
                            <div class="z-cluster">
                              <button
                                zBtn="secondary"
                                size="sm"
                                type="button"
                                [loading]="loadingPreviewKey() === previewKey(m.layerId, m.file)"
                                (click)="openPreview(m.file, m.layerId, m.layerName, m.line)"
                              >
                                <z-icon name="visibility" size="sm" />
                                Vorschau
                              </button>
                              <button
                                zBtn="primary"
                                size="sm"
                                type="button"
                                [loading]="dispatchingKey() === matchKey(m, $index)"
                                (click)="editMatchWithAgent(m, $index)"
                              >
                                <z-icon name="smart_toy" size="sm" />
                                Mit Agent bearbeiten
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

            @if (previewError(); as pErr) {
              <z-alert status="danger" title="Dateivorschau fehlgeschlagen">
                {{ pErr }}
              </z-alert>
            }

            @if (preview(); as pv) {
              <z-panel [title]="'Dateivorschau (Read-only) — ' + pv.file">
                <div class="z-cluster" zPanelActions>
                  <z-badge [status]="layerBadgeStatus(pv.layerId)">
                    {{ previewLayerLabel() || pv.layerId || ws.name }}
                  </z-badge>
                  <z-badge status="neutral">{{ previewRangeLabel() }}</z-badge>
                  @if (pv.truncated) {
                    <z-badge status="warning">Weitere Zeilen verfügbar</z-badge>
                  }
                  <button
                    zBtn="primary"
                    size="sm"
                    type="button"
                    [loading]="sendingPreviewToAgent()"
                    (click)="sendPreviewFileToAgent(pv)"
                  >
                    <z-icon name="send" size="sm" />
                    Datei an Agent senden
                  </button>
                  <button
                    zBtn="ghost"
                    size="sm"
                    type="button"
                    (click)="closePreview()"
                  >
                    Schließen
                  </button>
                </div>

                <div class="z-stack">
                  <div class="ce-preview-pager">
                    <div class="z-cluster caption z-muted">
                      <span class="z-mono">{{ pv.file }}</span>
                      @if (previewHighlightLine(); as hl) {
                        <span>· Fundstelle: Zeile {{ hl }}</span>
                      }
                      <span>· {{ previewRangeLabel() }}</span>
                    </div>

                    @if (previewStartLine() > 1 || pv.truncated) {
                      <div class="z-cluster">
                        @if (previewStartLine() > 1) {
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            [disabled]="loadingPreviewPage()"
                            (click)="loadPreviewPage(1)"
                          >
                            « Anfang
                          </button>
                        }
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [disabled]="previewStartLine() <= 1 || loadingPreviewPage()"
                          (click)="loadPreviousPreviewPage()"
                        >
                          <z-icon name="chevron_left" size="sm" />
                          Vorherige
                        </button>
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="loadingPreviewPage()"
                          [disabled]="!pv.truncated || loadingPreviewPage()"
                          (click)="loadNextPreviewPage()"
                        >
                          Nächste 400 Zeilen
                          <z-icon name="chevron_right" size="sm" />
                        </button>
                      </div>
                    }
                  </div>

                  <pre class="ops-code-box mono-sm">{{ formattedPreviewContent() }}</pre>

                  @if (previewStartLine() > 1 || pv.truncated) {
                    <div class="ce-preview-pager">
                      <span class="caption z-muted z-mono">{{ previewRangeLabel() }}</span>
                      <div class="z-cluster">
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [disabled]="previewStartLine() <= 1 || loadingPreviewPage()"
                          (click)="loadPreviousPreviewPage()"
                        >
                          <z-icon name="chevron_left" size="sm" />
                          Vorherige
                        </button>
                        <button
                          zBtn="secondary"
                          size="sm"
                          type="button"
                          [loading]="loadingPreviewPage()"
                          [disabled]="!pv.truncated || loadingPreviewPage()"
                          (click)="loadNextPreviewPage()"
                        >
                          Nächste 400 Zeilen
                          <z-icon name="chevron_right" size="sm" />
                        </button>
                      </div>
                    </div>
                  }
                </div>
              </z-panel>
            }
          </div>
        </z-tab-panel>

        <!-- TAB 2: TODO / FIXME Radar -->
        <z-tab-panel value="todos" label="TODO / FIXME Radar">
          <div class="z-stack ce-tab-body">
            <z-panel title="TODO / FIXME Radar über alle Repos">
              <div class="z-cluster" zPanelActions>
                <z-select size="sm">
                  <select
                    aria-label="Repo-Filter für TODO-Scan"
                    [ngModel]="selectedTodoLayer"
                    (ngModelChange)="onTodoLayerChange($event)"
                  >
                    <option value="">Alle Repos</option>
                    @for (layer of layers(); track layer.id) {
                      <option [value]="layer.id">
                        {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                      </option>
                    }
                  </select>
                </z-select>

                <z-select size="sm">
                  <select
                    aria-label="Marker-Typ filtern"
                    [ngModel]="todoKindFilter()"
                    (ngModelChange)="todoKindFilter.set($event)"
                  >
                    <option value="ALL">Alle Typen</option>
                    <option value="BUG">Nur BUG</option>
                    <option value="FIXME">Nur FIXME</option>
                    <option value="HACK">Nur HACK</option>
                    <option value="TODO">Nur TODO</option>
                  </select>
                </z-select>

                <button
                  zBtn="primary"
                  size="sm"
                  type="button"
                  [loading]="scanningTodos()"
                  (click)="scanTodos()"
                >
                  <z-icon name="radar" size="sm" />
                  Alle Repos scannen
                </button>
              </div>

              <div class="z-stack">
                <div class="z-cluster">
                  <z-badge status="danger" [dot]="true">BUG: {{ todoCounts().BUG }}</z-badge>
                  <z-badge status="danger" [dot]="true">FIXME: {{ todoCounts().FIXME }}</z-badge>
                  <z-badge status="warning" [dot]="true">HACK: {{ todoCounts().HACK }}</z-badge>
                  <z-badge status="info" [dot]="true">TODO: {{ todoCounts().TODO }}</z-badge>
                  <z-badge status="neutral">Gesamt: {{ todos().length }}</z-badge>
                </div>

                @if (todoError(); as tErr) {
                  <z-alert status="danger" title="TODO-Scan fehlgeschlagen">
                    {{ tErr }}
                  </z-alert>
                }

                <z-table-container ariaLabel="Gefundene TODO-, FIXME-, HACK- und BUG-Marker">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Marker</th>
                        <th>Repo / Layer</th>
                        <th>Datei : Zeile</th>
                        <th>Hinweis</th>
                        <th>Aktionen</th>
                      </tr>
                    </thead>
                    <tbody>
                      @if (scanningTodos() && !todosScanned()) {
                        <tr>
                          <td colspan="5" class="z-muted">
                            Scanne Repositories nach TODO-, FIXME-, HACK- und BUG-Markern…
                          </td>
                        </tr>
                      } @else if (filteredTodos().length === 0) {
                        <tr>
                          <td colspan="5" class="z-muted">
                            @if (todos().length === 0 && todosScanned()) {
                              Keine TODO-, FIXME-, HACK- oder BUG-Marker gefunden.
                            } @else if (todos().length > 0) {
                              Keine Marker für den aktiven Typ-Filter „{{ todoKindFilter() }}“.
                            } @else {
                              Klicke auf „Alle Repos scannen“, um offene Code-Marker zu erfassen.
                            }
                          </td>
                        </tr>
                      } @else {
                        @for (todo of filteredTodos(); track todoKey(todo, $index)) {
                          <tr>
                            <td>
                              <z-badge [status]="todoKindBadgeStatus(todo.kind)">
                                {{ todo.kind }}
                              </z-badge>
                            </td>
                            <td>
                              <z-badge [status]="layerBadgeStatus(todo.layerId)">
                                {{ todo.layerName || todo.layerId || ws.name }}
                              </z-badge>
                            </td>
                            <td class="z-mono caption">
                              {{ todo.file }}:{{ todo.line }}
                            </td>
                            <td>
                              <span class="body-sm ce-todo-text">{{ todo.text }}</span>
                            </td>
                            <td>
                              <div class="z-cluster">
                                @if (isTaskCreated(todo)) {
                                  <z-badge status="success">Task angelegt</z-badge>
                                } @else {
                                  <button
                                    zBtn="secondary"
                                    size="sm"
                                    type="button"
                                    [loading]="creatingTaskKey() === todoIdentity(todo)"
                                    (click)="createTaskFromTodo(todo)"
                                  >
                                    <z-icon name="add_task" size="sm" />
                                    Als Task anlegen
                                  </button>
                                }
                                <button
                                  zBtn="primary"
                                  size="sm"
                                  type="button"
                                  [loading]="fixingTodoKey() === todoIdentity(todo)"
                                  (click)="fixTodoImmediately(todo)"
                                >
                                  <z-icon name="build" size="sm" />
                                  Sofort fixen
                                </button>
                              </div>
                            </td>
                          </tr>
                        }
                      }
                    </tbody>
                  </table>
                </z-table-container>
              </div>
            </z-panel>
          </div>
        </z-tab-panel>

        <!-- TAB 3: Entwickler Prompt-Bibliothek -->
        <z-tab-panel value="prompts" label="Entwickler Prompt-Bibliothek">
          <div class="z-stack ce-tab-body">
            <z-panel title="Ausführungsziel für Power-Prompts">
              <div class="ops-form-row">
                <z-field
                  label="Ziel (Repo-Layer oder Multi-Repo Pipeline)"
                  for="ce-prompt-target"
                >
                  <z-select>
                    <select
                      id="ce-prompt-target"
                      name="promptTarget"
                      [(ngModel)]="promptTarget"
                    >
                      @if (layers().length > 0) {
                        <option value="__pipeline__">
                          Multi-Repo Pipeline ({{ layers().length }} Repos orchestriert)
                        </option>
                        @for (layer of layers(); track layer.id) {
                          <option [value]="layer.id">
                            Repo-Layer: {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                          </option>
                        }
                      }
                      <option value="__workspace__">
                        Master-Orchestrator ({{ ws.name }})
                      </option>
                    </select>
                  </z-select>
                </z-field>

                @if (promptTarget === '__pipeline__' && layers().length > 0) {
                  <z-field label="Pipeline Start-Ebene" for="ce-prompt-start-layer">
                    <z-select>
                      <select
                        id="ce-prompt-start-layer"
                        name="pipelineStartLayer"
                        [(ngModel)]="pipelineStartLayer"
                      >
                        @for (layer of layers(); track layer.id) {
                          <option [value]="layer.id">
                            {{ layer.name }}{{ layer.role ? ' (' + layer.role + ')' : '' }}
                          </option>
                        }
                      </select>
                    </z-select>
                  </z-field>
                }

                <z-field
                  label="Optionaler Fokus (Pfad, Modul oder Ticket-Hinweis)"
                  for="ce-prompt-focus"
                >
                  <input
                    zInput
                    id="ce-prompt-focus"
                    name="promptFocus"
                    [(ngModel)]="promptFocus"
                    placeholder="z. B. internal/server/ oder Auth-Flow"
                  />
                </z-field>
              </div>
            </z-panel>

            <z-panel title="Kuratierte 1-Klick Entwickler Power-Prompts">
              <div class="ce-prompt-grid">
                @for (item of powerPrompts; track item.id) {
                  <article class="ce-prompt-card">
                    <div class="z-stack" style="gap: var(--space-2);">
                      <div class="ce-prompt-card__head">
                        <span class="ce-prompt-card__title title-sm">
                          <z-icon [name]="item.icon" size="sm" />
                          {{ item.title }}
                        </span>
                        <z-badge [status]="item.badgeStatus">{{ item.category }}</z-badge>
                      </div>

                      <p class="body-sm z-muted" style="margin: 0;">
                        {{ item.summary }}
                      </p>

                      <p class="caption ce-prompt-preview">{{ item.prompt }}</p>
                    </div>

                    <div class="ce-prompt-card__foot">
                      <span class="caption z-mono z-subtle">
                        Ziel: {{ currentTargetLabel() }}
                      </span>
                      <button
                        zBtn="primary"
                        size="sm"
                        type="button"
                        [loading]="runningPromptId() === item.id"
                        (click)="runPowerPrompt(item)"
                      >
                        <z-icon name="play_arrow" size="sm" />
                        Jetzt ausführen
                      </button>
                    </div>
                  </article>
                }
              </div>
            </z-panel>
          </div>
        </z-tab-panel>
      </z-tab-group>
    }
  `,
})
export class CodeExplorerComponent {
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);
  readonly state = inject(WorkstationStateService);

  readonly powerPrompts = DEV_POWER_PROMPTS;

  activeTab = 'search';

  // Tab 1: Cross-Repo Code-Suche
  searchQuery = '';
  selectedLayer = '';
  searchPathGlob = '';
  readonly searchRegex = signal(false);
  readonly searchCaseSensitive = signal(false);
  readonly searching = signal(false);
  readonly searchPerformed = signal(false);
  readonly lastSearchQuery = signal('');
  readonly lastSearchRegex = signal(false);
  readonly lastSearchCaseSensitive = signal(false);
  readonly lastSearchPathGlob = signal('');
  readonly searchError = signal('');
  readonly matches = signal<CodeSearchMatch[]>([]);
  readonly dispatchingKey = signal('');

  // Read-only File Preview (paginated 400 lines per page)
  readonly preview = signal<ExtendedCodeFilePreview | null>(null);
  readonly previewTarget = signal<PreviewTargetMeta | null>(null);
  readonly previewStartLine = signal(1);
  readonly previewLayerLabel = signal('');
  readonly previewHighlightLine = signal<number | null>(null);
  readonly previewError = signal('');
  readonly loadingPreviewKey = signal('');
  readonly loadingPreviewPage = signal(false);
  readonly sendingPreviewToAgent = signal(false);

  // Tab 2: TODO / FIXME Radar
  selectedTodoLayer = '';
  readonly scanningTodos = signal(false);
  readonly todosScanned = signal(false);
  readonly todoError = signal('');
  readonly todos = signal<CodeTodoItem[]>([]);
  readonly todoKindFilter = signal<'ALL' | 'BUG' | 'FIXME' | 'HACK' | 'TODO'>('ALL');
  readonly creatingTaskKey = signal('');
  readonly fixingTodoKey = signal('');
  readonly createdTaskKeys = signal<Record<string, boolean>>({});

  // Tab 3: Entwickler Prompt-Bibliothek
  promptTarget = '__workspace__';
  pipelineStartLayer = '';
  promptFocus = '';
  readonly runningPromptId = signal('');

  private lastWorkspaceId = '';
  private searchSeq = 0;
  private previewSeq = 0;
  private todoSeq = 0;

  readonly layers = computed<LayerConfig[]>(() => this.state.selectedWorkspace()?.layers ?? []);

  readonly headerSubtitle = computed<string>(() => {
    const ws = this.state.selectedWorkspace();
    if (!ws) {
      return 'Cross-Repo Code-Suche, TODO / FIXME Radar & 1-Klick Entwickler-Prompts';
    }
    const count = ws.layers?.length ?? 0;
    const repoInfo = count > 0 ? ` (${count} Repos)` : '';
    return `Cross-Repo Code-Suche, TODO-Radar & Dev-Snippets für ${ws.name}${repoInfo}`;
  });

  readonly previewRangeLabel = computed<string>(() => {
    const pv = this.preview();
    if (!pv) return '';
    const start = pv.startLine && pv.startLine > 0 ? pv.startLine : this.previewStartLine();
    if (pv.lines <= 0) {
      return '0 Zeilen';
    }
    const end = start + pv.lines - 1;
    if (pv.totalLines && pv.totalLines > 0) {
      return `Zeilen ${start}–${end} von ${pv.totalLines}`;
    }
    return pv.truncated ? `Zeilen ${start}–${end}+` : `Zeilen ${start}–${end}`;
  });

  readonly formattedPreviewContent = computed<string>(() => {
    const pv = this.preview();
    if (!pv || pv.lines === 0) return '';
    const start = pv.startLine && pv.startLine > 0 ? pv.startLine : this.previewStartLine();
    const highlight = this.previewHighlightLine();
    const lines = pv.content.split('\n');
    const maxLineNo = start + lines.length - 1;
    const width = Math.max(3, String(maxLineNo).length);
    return lines
      .map((line, index) => {
        const lineNo = start + index;
        const marker = highlight === lineNo ? '>' : ' ';
        const num = String(lineNo).padStart(width, ' ');
        return `${marker} ${num} | ${line}`;
      })
      .join('\n');
  });

  readonly todoCounts = computed<Record<'TODO' | 'FIXME' | 'HACK' | 'BUG', number>>(() => {
    const counts = { TODO: 0, FIXME: 0, HACK: 0, BUG: 0 };
    for (const item of this.todos()) {
      counts[item.kind] += 1;
    }
    return counts;
  });

  readonly filteredTodos = computed<CodeTodoItem[]>(() => {
    const kind = this.todoKindFilter();
    const list = this.todos();
    if (kind === 'ALL') return list;
    return list.filter((item) => item.kind === kind);
  });

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      const wsId = ws?.id ?? '';
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      this.searchSeq++;
      this.previewSeq++;
      this.todoSeq++;
      this.scanningTodos.set(false);

      this.selectedLayer = '';
      this.selectedTodoLayer = '';
      this.searchPathGlob = '';
      this.searchRegex.set(false);
      this.searchCaseSensitive.set(false);
      this.matches.set([]);
      this.searchPerformed.set(false);
      this.lastSearchQuery.set('');
      this.lastSearchRegex.set(false);
      this.lastSearchCaseSensitive.set(false);
      this.lastSearchPathGlob.set('');
      this.searchError.set('');
      this.preview.set(null);
      this.previewTarget.set(null);
      this.previewStartLine.set(1);
      this.previewError.set('');
      this.previewHighlightLine.set(null);
      this.loadingPreviewKey.set('');
      this.loadingPreviewPage.set(false);

      this.todos.set([]);
      this.todosScanned.set(false);
      this.todoError.set('');
      this.createdTaskKeys.set({});

      const wsLayers = ws?.layers ?? [];
      if (wsLayers.length > 0) {
        this.promptTarget = '__pipeline__';
        this.pipelineStartLayer =
          wsLayers.find((l) => l.role === 'backend')?.id ?? wsLayers[0].id;
      } else {
        this.promptTarget = '__workspace__';
        this.pipelineStartLayer = '';
      }

      if (ws && this.activeTab === 'todos') {
        void this.scanTodos();
      }
    });
  }

  onTabChange(tab: string): void {
    this.activeTab = tab;
    if (tab === 'todos' && !this.todosScanned() && !this.scanningTodos()) {
      void this.scanTodos();
    }
  }

  // --- Tab 1: Cross-Repo Code-Suche ---

  async runSearch(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const q = this.searchQuery.trim();
    if (!ws) return;
    if (!q) {
      this.toast.error('Bitte einen Suchbegriff eingeben.');
      return;
    }

    const seq = ++this.searchSeq;
    const regex = this.searchRegex();
    const caseSensitive = this.searchCaseSensitive();
    const pathGlob = this.searchPathGlob.trim();

    const params = new URLSearchParams();
    params.set('q', q);
    params.set('limit', '100');
    if (this.selectedLayer) {
      params.set('layer', this.selectedLayer);
    }
    if (regex) {
      params.set('regex', 'true');
    }
    if (caseSensitive) {
      params.set('caseSensitive', 'true');
    }
    if (pathGlob) {
      params.set('pathGlob', pathGlob);
    }

    this.searching.set(true);
    this.searchError.set('');
    try {
      const res = await firstValueFrom(
        this.http.get<{ matches: CodeSearchMatch[] }>(
          `/api/workspaces/${encodeURIComponent(ws.id)}/code/search?${params.toString()}`,
        ),
      );
      if (seq !== this.searchSeq) return;
      this.matches.set(res.matches ?? []);
      this.lastSearchQuery.set(q);
      this.lastSearchRegex.set(regex);
      this.lastSearchCaseSensitive.set(caseSensitive);
      this.lastSearchPathGlob.set(pathGlob);
      this.searchPerformed.set(true);
    } catch (err: unknown) {
      if (seq !== this.searchSeq) return;
      this.searchError.set(this.extractError(err, 'Code-Suche konnte nicht ausgeführt werden.'));
      this.toast.error('Code-Suche fehlgeschlagen.');
    } finally {
      if (seq === this.searchSeq) {
        this.searching.set(false);
      }
    }
  }

  clearSearch(): void {
    this.searchSeq++;
    this.searchQuery = '';
    this.selectedLayer = '';
    this.searchPathGlob = '';
    this.searchRegex.set(false);
    this.searchCaseSensitive.set(false);
    this.matches.set([]);
    this.searchPerformed.set(false);
    this.lastSearchQuery.set('');
    this.lastSearchRegex.set(false);
    this.lastSearchCaseSensitive.set(false);
    this.lastSearchPathGlob.set('');
    this.searchError.set('');
    this.closePreview();
  }

  async openPreview(
    file: string,
    layerId: string,
    layerName: string,
    highlightLine?: number,
  ): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const initialStart =
      highlightLine && highlightLine > PREVIEW_PAGE_SIZE
        ? Math.floor((highlightLine - 1) / PREVIEW_PAGE_SIZE) * PREVIEW_PAGE_SIZE + 1
        : 1;

    this.previewTarget.set({ file, layerId, layerName });
    this.previewHighlightLine.set(highlightLine ?? null);

    const key = this.previewKey(layerId, file);
    this.loadingPreviewKey.set(key);
    try {
      await this.fetchPreviewChunk(ws.id, file, layerId, layerName, initialStart);
    } finally {
      if (this.loadingPreviewKey() === key) {
        this.loadingPreviewKey.set('');
      }
    }
  }

  async loadPreviewPage(startLine: number): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const target = this.previewTarget();
    if (!ws || !target) return;

    const safeStart = Math.max(1, Math.floor(startLine));
    this.loadingPreviewPage.set(true);
    try {
      await this.fetchPreviewChunk(ws.id, target.file, target.layerId, target.layerName, safeStart);
    } finally {
      this.loadingPreviewPage.set(false);
    }
  }

  async loadPreviousPreviewPage(): Promise<void> {
    const currentStart = this.previewStartLine();
    if (currentStart <= 1) return;
    await this.loadPreviewPage(Math.max(1, currentStart - PREVIEW_PAGE_SIZE));
  }

  async loadNextPreviewPage(): Promise<void> {
    const pv = this.preview();
    if (!pv || !pv.truncated) return;
    const currentStart = pv.startLine && pv.startLine > 0 ? pv.startLine : this.previewStartLine();
    const step = pv.lines > 0 ? pv.lines : PREVIEW_PAGE_SIZE;
    await this.loadPreviewPage(currentStart + step);
  }

  private async fetchPreviewChunk(
    workspaceId: string,
    file: string,
    layerId: string,
    layerName: string,
    startLine: number,
  ): Promise<void> {
    const seq = ++this.previewSeq;
    this.previewError.set('');

    const params = new URLSearchParams();
    params.set('path', file);
    if (layerId) {
      params.set('layer', layerId);
    }
    params.set('startLine', String(startLine));
    params.set('maxLines', String(PREVIEW_PAGE_SIZE));

    try {
      const res = await firstValueFrom(
        this.http.get<ExtendedCodeFilePreview>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/code/file?${params.toString()}`,
        ),
      );
      if (seq !== this.previewSeq) return;
      const effectiveStart = res.startLine && res.startLine > 0 ? res.startLine : startLine;
      this.preview.set(res);
      this.previewStartLine.set(effectiveStart);
      this.previewLayerLabel.set(layerName || layerId || this.state.selectedWorkspace()?.name || '');
    } catch (err: unknown) {
      if (seq !== this.previewSeq) return;
      this.previewError.set(this.extractError(err, 'Dateivorschau konnte nicht geladen werden.'));
      this.toast.error('Datei konnte nicht geladen werden.');
    }
  }

  closePreview(): void {
    this.previewSeq++;
    this.preview.set(null);
    this.previewTarget.set(null);
    this.previewStartLine.set(1);
    this.previewLayerLabel.set('');
    this.previewHighlightLine.set(null);
    this.previewError.set('');
    this.loadingPreviewPage.set(false);
  }

  async editMatchWithAgent(match: CodeSearchMatch, index: number): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const key = this.matchKey(match, index);
    this.dispatchingKey.set(key);
    try {
      const prompt = [
        `Bearbeite die Fundstelle in ${match.file}:${match.line} (${match.layerName || match.layerId || ws.name}).`,
        `Kontext-Zeile: ${match.text}`,
        'Analysiere den umliegenden Code, setze notwendige Korrekturen oder Verbesserungen sauber um und verifiziere Build & Tests.',
      ].join('\n');

      await this.dispatchToAgent(ws, match.layerId, 'round', prompt);
      this.toast.success(`Auftrag für ${match.file}:${match.line} an Agent gesendet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Auftrag konnte nicht an den Agenten gesendet werden.'));
    } finally {
      this.dispatchingKey.set('');
    }
  }

  async sendPreviewFileToAgent(pv: CodeFilePreview): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.sendingPreviewToAgent.set(true);
    try {
      const hl = this.previewHighlightLine();
      const location = hl ? `${pv.file}:${hl}` : pv.file;
      const prompt = [
        `Prüfe und bearbeite die Datei ${location} (${this.previewLayerLabel() || pv.layerId || ws.name}).`,
        'Lies die Datei im vollständigen Projektkontext, identifiziere konkrete Verbesserungen oder offene Probleme, setze Änderungen sauber um und führe relevante Tests aus.',
      ].join('\n');

      await this.dispatchToAgent(ws, pv.layerId, 'round', prompt);
      this.toast.success(`Datei ${pv.file} an Agent übergeben.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Datei konnte nicht an den Agenten gesendet werden.'));
    } finally {
      this.sendingPreviewToAgent.set(false);
    }
  }

  // --- Tab 2: TODO / FIXME Radar ---

  onTodoLayerChange(layerId: string): void {
    this.selectedTodoLayer = layerId;
    void this.scanTodos();
  }

  async scanTodos(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const seq = ++this.todoSeq;
    this.scanningTodos.set(true);
    this.todoError.set('');
    try {
      const res = await this.api.scanCodeTodos(ws.id, this.selectedTodoLayer);
      if (seq !== this.todoSeq) return;
      this.todos.set(res.todos ?? []);
      this.todosScanned.set(true);
    } catch (err: unknown) {
      if (seq !== this.todoSeq) return;
      this.todoError.set(this.extractError(err, 'TODO-Scan konnte nicht ausgeführt werden.'));
      this.toast.error('TODO-Scan fehlgeschlagen.');
    } finally {
      if (seq === this.todoSeq) {
        this.scanningTodos.set(false);
      }
    }
  }

  async createTaskFromTodo(todo: CodeTodoItem): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const idKey = this.todoIdentity(todo);
    this.creatingTaskKey.set(idKey);
    try {
      const summary = todo.text.trim();
      const shortSummary = summary.length > 90 ? `${summary.slice(0, 87)}...` : summary;
      const title = shortSummary
        ? `[${todo.kind}] ${shortSummary}`
        : `[${todo.kind}] ${todo.file}:${todo.line}`;
      const description = [
        `Fundstelle: ${todo.file}:${todo.line}`,
        `Repo / Layer: ${todo.layerName || todo.layerId || ws.name}`,
        `Marker: ${todo.kind}`,
        '',
        summary || 'Keine zusätzliche Beschreibung im Code-Kommentar.',
      ].join('\n');

      await this.api.createTask(ws.id, {
        title,
        description,
        priority: this.todoPriority(todo.kind),
        targetLayer: this.hasLayer(ws, todo.layerId) ? todo.layerId : undefined,
        tags: [todo.kind.toLowerCase()],
      });

      this.createdTaskKeys.update((map) => ({ ...map, [idKey]: true }));
      this.toast.success(`Task für ${todo.kind} in ${todo.file}:${todo.line} angelegt.`);
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Task konnte nicht angelegt werden.'));
    } finally {
      this.creatingTaskKey.set('');
    }
  }

  async fixTodoImmediately(todo: CodeTodoItem): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    const idKey = this.todoIdentity(todo);
    this.fixingTodoKey.set(idKey);
    try {
      const prompt = [
        `Behebe den ${todo.kind}-Marker in ${todo.file}:${todo.line} (${todo.layerName || todo.layerId || ws.name}).`,
        `Kommentar: ${todo.text}`,
        'Implementiere eine saubere, dauerhafte Lösung, entferne den erledigten Marker und verifiziere Build & Tests.',
      ].join('\n');

      await this.dispatchToAgent(ws, todo.layerId, 'round', prompt);
      this.toast.success(`${todo.kind}-Fix für ${todo.file}:${todo.line} gestartet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Sofort-Fix konnte nicht gestartet werden.'));
    } finally {
      this.fixingTodoKey.set('');
    }
  }

  // --- Tab 3: Entwickler Prompt-Bibliothek ---

  currentTargetLabel(): string {
    const ws = this.state.selectedWorkspace();
    if (!ws) return '—';
    if (this.promptTarget === '__pipeline__') {
      const start = this.layers().find((l) => l.id === this.pipelineStartLayer);
      return start ? `Pipeline (Start: ${start.name})` : 'Multi-Repo Pipeline';
    }
    if (this.promptTarget === '__workspace__') {
      return `Master-Orchestrator (${ws.name})`;
    }
    const layer = this.layers().find((l) => l.id === this.promptTarget);
    return layer ? `Repo-Layer: ${layer.name}` : this.promptTarget;
  }

  async runPowerPrompt(item: DevPowerPrompt): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;

    this.runningPromptId.set(item.id);
    try {
      const focus = this.promptFocus.trim();
      const fullPrompt = focus
        ? `${item.title}\n\nFokus: ${focus}\n\n${item.prompt}`
        : `${item.title}\n\n${item.prompt}`;

      if (this.promptTarget === '__pipeline__' && this.layers().length > 0) {
        const startLayer =
          this.pipelineStartLayer ||
          this.layers().find((l) => l.role === 'backend')?.id ||
          this.layers()[0].id;
        const res = await this.api.startPipeline(ws.id, {
          startLayer,
          ticket: fullPrompt,
          autoRetry: true,
          useWorktrees: true,
        });
        this.state.upsertPipelineRun(res.run);
        this.toast.success(`Pipeline ${res.run.id} für „${item.title}“ gestartet.`);
        await this.router.navigateByUrl('/pipelines');
        return;
      }

      const layerId = this.promptTarget === '__workspace__' ? '' : this.promptTarget;
      await this.dispatchToAgent(ws, layerId, item.mode, fullPrompt);
      this.toast.success(`Power-Prompt „${item.title}“ gestartet.`);
      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      this.toast.error(this.extractError(err, 'Prompt konnte nicht gestartet werden.'));
    } finally {
      this.runningPromptId.set('');
    }
  }

  // --- Helpers ---

  private async dispatchToAgent(
    ws: Workspace,
    layerId: string,
    mode: string,
    prompt: string,
  ): Promise<void> {
    const provider = this.state.activeProvider();
    if (layerId && this.hasLayer(ws, layerId)) {
      await this.api.runLayerJob(ws.id, layerId, { provider, mode, prompt });
    } else {
      await this.api.runJob(ws.id, { provider, mode, prompt });
    }
    await this.state.refreshWorkspaces();
  }

  private hasLayer(ws: Workspace, layerId: string): boolean {
    return Boolean(layerId && ws.layers?.some((l) => l.id === layerId));
  }

  matchKey(match: CodeSearchMatch, index: number): string {
    return `${match.layerId}:${match.file}:${match.line}:${index}`;
  }

  previewKey(layerId: string, file: string): string {
    return `${layerId}:${file}`;
  }

  todoKey(todo: CodeTodoItem, index: number): string {
    return `${todo.layerId}:${todo.file}:${todo.line}:${todo.kind}:${index}`;
  }

  todoIdentity(todo: CodeTodoItem): string {
    return `${todo.layerId}:${todo.file}:${todo.line}:${todo.kind}`;
  }

  isTaskCreated(todo: CodeTodoItem): boolean {
    return Boolean(this.createdTaskKeys()[this.todoIdentity(todo)]);
  }

  todoKindBadgeStatus(kind: CodeTodoItem['kind']): ZBadgeStatus {
    switch (kind) {
      case 'BUG':
      case 'FIXME':
        return 'danger';
      case 'HACK':
        return 'warning';
      default:
        return 'info';
    }
  }

  todoPriority(kind: CodeTodoItem['kind']): TaskPriority {
    switch (kind) {
      case 'BUG':
        return 'critical';
      case 'FIXME':
        return 'high';
      case 'HACK':
        return 'medium';
      default:
        return 'low';
    }
  }

  layerBadgeStatus(layerId: string): ZBadgeStatus {
    if (!layerId) return 'neutral';
    const lower = layerId.toLowerCase();
    if (lower.includes('backend') || lower.includes('api')) return 'info';
    if (lower.includes('frontend') || lower.includes('ui')) return 'success';
    if (lower.includes('daemon') || lower.includes('worker')) return 'warning';
    return 'neutral';
  }

  private extractError(err: unknown, fallback: string): string {
    return (err as { error?: { error?: string } })?.error?.error ?? fallback;
  }
}
