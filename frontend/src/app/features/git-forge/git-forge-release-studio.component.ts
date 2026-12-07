import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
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
  ZEmptyAction,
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
import { AutopilotApiService } from '../../core/autopilot-api.service';
import { MultiRepoReleaseLayerPlan, MultiRepoReleasePlan } from '../../core/autopilot.models';
import { DetectedForgeRepo, ForgeInstance, ForgeProvider } from '../../core/forge.models';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import {
  AIReleasePlanResult,
  ChangelogResult,
  PublishReleaseResult,
  ReleasePreflightCheck,
  ReleasePreflightResult,
  ReleaseStepStatus,
  TagResult,
  UnifiedReleasePlan,
} from '../../core/forge-sync.models';
import { ChecklistItem, LayerConfig } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';

type BumpChoiceKey = 'recommended' | 'patch' | 'minor' | 'major' | 'prerelease' | 'custom';

interface BumpOptionButton {
  key: Exclude<BumpChoiceKey, 'custom'>;
  label: string;
  version: string;
  bumpParam: string;
}

@Component({
  selector: 'app-git-forge-release-studio',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZDisclosure,
    ZEmptyAction,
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
    .rel-stack {
      display: grid;
      gap: var(--space-4);
      min-width: 0;
    }

    .rel-section {
      display: grid;
      gap: var(--space-3);
      min-width: 0;
    }

    .rel-toolbar {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .rel-toolbar-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
    }

    .rel-toolbar-controls {
      display: flex;
      flex-wrap: wrap;
      align-items: end;
      gap: var(--space-2);
    }

    .rel-instance-field {
      min-width: calc(var(--space-9) * 2.4);
      flex: 1 1 220px;
    }

    .rel-link {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      color: var(--text);
      text-decoration: none;
    }

    .rel-link:hover {
      text-decoration: underline;
    }

    .rel-bump-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .rel-reason-box {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .rel-form-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
      align-items: end;
    }

    @media (min-width: 720px) {
      .rel-form-grid {
        grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
      }
    }

    .rel-pipeline-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 680px) {
      .rel-pipeline-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .rel-check-card {
      display: flex;
      align-items: flex-start;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .rel-check-card--disabled {
      opacity: 0.6;
    }

    .rel-check-text {
      display: grid;
      gap: var(--space-1);
      min-width: 0;
    }

    .rel-step-list {
      display: grid;
      gap: var(--space-2);
    }

    .rel-step-row {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .rel-step-row--ok {
      border-left-color: var(--success);
    }

    .rel-step-row--failed {
      border-left-color: var(--danger);
    }

    .rel-step-row--skipped {
      border-left-color: var(--text-muted);
    }

    .rel-result-box {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .rel-release-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .rel-release-head {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-2);
    }

    .rel-release-body {
      margin: 0;
      white-space: pre-wrap;
      word-break: break-word;
      color: var(--text-muted);
    }

    .rel-existing-box {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
    }

    .rel-tag-wrap {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .rel-preflight-grid {
      display: grid;
      gap: var(--space-2);
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    }

    .rel-preflight-item {
      display: grid;
      gap: var(--space-1);
      padding: var(--space-2) var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .rel-preflight-item--pass {
      border-left-color: var(--success);
    }

    .rel-preflight-item--warn {
      border-left-color: var(--warning);
    }

    .rel-preflight-item--fail {
      border-left-color: var(--danger);
    }

    .rel-matrix-notes {
      display: grid;
      gap: 4px;
      margin: 0;
      padding: 0;
      list-style: none;
    }

    .rel-matrix-blocker {
      color: var(--danger);
    }

    .rel-matrix-warning {
      color: var(--warning);
    }

    .rel-commits-scroll {
      max-height: 360px;
      overflow-y: auto;
      border-radius: var(--radius-sm);
    }

    .rel-commits-scroll thead th {
      position: sticky;
      top: 0;
      z-index: 1;
      background: var(--surface-raised);
    }

    .rel-col-nowrap {
      white-space: nowrap;
      width: 1%;
      min-width: 76px;
    }

    .rel-commit-cell {
      display: grid;
      gap: 2px;
      min-width: 0;
    }

    .rel-commit-subject {
      overflow-wrap: anywhere;
    }

    .rel-commit-meta {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }

    .rel-deploy-bar {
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
  `,
  template: `
    <div class="rel-stack">
      @if (!workspaceId()) {
        <z-empty-state title="Kein Workspace ausgewählt">
          Wähle zuerst einen Workspace aus, um Versionen zu planen, Changelogs zu generieren und Releases direkt auf GitHub oder GitLab zu veröffentlichen.
        </z-empty-state>
      } @else {
        <!-- 1. Header / Toolbar -->
        <section class="rel-toolbar" aria-label="Release-Studio Übersicht und Steuerung">
          <div class="rel-toolbar-row">
            <div class="z-cluster">
              @if (effectiveDetected(); as det) {
                @if (det.detected && det.provider) {
                  <z-badge [status]="providerBadgeStatus(det.provider)">
                    {{ providerLabel(det.provider) }}
                  </z-badge>
                  @if (det.instanceName || det.baseUrl) {
                    <span class="body-sm z-muted">
                      {{ det.instanceName || hostFromUrl(det.baseUrl) }}
                    </span>
                  }
                  @if (det.fullPath) {
                    @if (det.webUrl) {
                      <a
                        class="rel-link mono-sm"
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
                }
              } @else {
                <z-badge status="neutral">Forge-Erkennung ausstehend</z-badge>
              }

              @if (plan(); as p) {
                <z-badge status="info">
                  Branch: {{ p.branch || 'unbekannt' }}
                </z-badge>
                <z-badge [status]="p.dirtyCount > 0 ? 'warning' : 'success'" [dot]="true">
                  {{
                    p.dirtyCount > 0
                      ? p.dirtyCount + ' uncommittete Änderungen'
                      : 'Arbeitsbaum sauber'
                  }}
                </z-badge>
                <z-badge status="neutral">
                  Letzter Tag: {{ activeChangelog()?.latestTag || 'keiner' }}
                </z-badge>
              }
            </div>

            <div class="z-cluster">
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="loadingPlan()"
                (click)="loadPlan({ fetchTags: true })"
              >
                <z-icon name="sync" size="sm" />
                Tags vom Remote fetchen &amp; neu planen
              </button>
              <button
                zBtn="secondary"
                size="sm"
                type="button"
                [loading]="refining()"
                (click)="refineWithAI()"
              >
                <z-icon name="auto_awesome" size="sm" />
                Per KI verfeinern ({{ state.activeProvider() }})
              </button>
              <button
                zBtn="ghost"
                size="sm"
                type="button"
                [disabled]="!releaseBody().trim()"
                (click)="copyMarkdown()"
              >
                <z-icon name="content_copy" size="sm" />
                Markdown kopieren
              </button>
            </div>
          </div>

          @if (instances().length > 0) {
            <div class="rel-toolbar-controls">
              <div class="rel-instance-field">
                <z-field label="Instanz-Override (optional)" for="rel-instance-override">
                  <z-select>
                    <select
                      id="rel-instance-override"
                      name="selectedInstanceId"
                      [ngModel]="selectedInstanceId()"
                      (ngModelChange)="onInstanceOverrideChange($event)"
                    >
                      <option value="">Automatisch erkannt</option>
                      @for (inst of instances(); track inst.id) {
                        <option [value]="inst.id">
                          {{ inst.name }} ({{ inst.provider }} · {{ inst.baseUrl }})
                        </option>
                      }
                    </select>
                  </z-select>
                </z-field>
              </div>
              <span class="caption z-muted">
                Überschreibt bei Bedarf die automatisch aus dem Git-Remote ermittelte GitHub-/GitLab-Instanz für Fetch, Push &amp; Release.
              </span>
            </div>
          }
        </section>

        @if (planError()) {
          <z-alert status="danger" title="Release-Plan konnte nicht geladen werden" icon="error">
            {{ planError() }}
          </z-alert>
        }

        <!-- 1b. Release Preflight & KI-Planung -->
        <z-panel title="Release Preflight &amp; KI-Planung">
          <div class="z-cluster" zPanelActions>
            @if (preflightResult(); as pf) {
              @let score = pf.readinessScore ?? pf.score;
              @if (score !== undefined) {
                <z-badge
                  [status]="score >= 80 ? 'success' : score >= 50 ? 'warning' : 'danger'"
                  [dot]="true"
                >
                  Readiness: {{ score }}%
                </z-badge>
              }
              @if (pf.verdict) {
                <z-badge [status]="preflightVerdictStatus(pf.verdict)">
                  {{ pf.verdict }}
                </z-badge>
              }
            }
            <button
              zBtn="secondary"
              size="sm"
              type="button"
              [loading]="runningPreflight()"
              (click)="runPreflight()"
            >
              <z-icon name="verified" size="sm" />
              Preflight prüfen
            </button>
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="launchingAIPlan()"
              (click)="launchAIPlan()"
            >
              <z-icon name="smart_toy" size="sm" />
              KI-Release-Planer starten
            </button>
          </div>

          <div class="rel-section">
            @if (preflightError()) {
              <z-alert status="danger" title="Preflight-Prüfung fehlgeschlagen" icon="error">
                {{ preflightError() }}
              </z-alert>
            }

            @if (aiPlanResult(); as aiPlan) {
              <z-alert status="success" title="KI-Release-Planer gestartet" icon="smart_toy">
                {{
                  aiPlan.message ||
                    'Release-Planungs-Job ' +
                      (aiPlan.job?.id || aiPlan.jobId || '') +
                      ' wurde in Mission Control eingereiht.'
                }}
              </z-alert>
            }

            @if (preflightResult(); as pf) {
              @if (pf.summary) {
                <p class="body-sm z-muted" style="margin: 0;">{{ pf.summary }}</p>
              }

              @if (pf.checks && pf.checks.length > 0) {
                <div class="rel-preflight-grid">
                  @for (chk of pf.checks; track chk.id || chk.name) {
                    <div
                      class="rel-preflight-item"
                      [class.rel-preflight-item--pass]="chk.status === 'pass' || chk.status === 'ok'"
                      [class.rel-preflight-item--warn]="chk.status === 'warn' || chk.status === 'warning'"
                      [class.rel-preflight-item--fail]="chk.status === 'fail' || chk.status === 'error'"
                    >
                      <div class="rel-release-head">
                        <span class="title-sm">{{ chk.name }}</span>
                        <z-badge [status]="preflightCheckStatus(chk)">
                          {{ chk.status }}
                        </z-badge>
                      </div>
                      @if (chk.message || chk.detail) {
                        <span class="caption z-muted">{{ chk.message || chk.detail }}</span>
                      }
                    </div>
                  }
                </div>
              }

              @if ((pf.mergedPRs?.length ?? 0) > 0 || (pf.completedTasks?.length ?? 0) > 0) {
                <div class="z-cluster">
                  @if (pf.mergedPRs && pf.mergedPRs.length > 0) {
                    <z-badge status="info">{{ pf.mergedPRs.length }} gemergte PRs / MRs enthalten</z-badge>
                  }
                  @if (pf.completedTasks && pf.completedTasks.length > 0) {
                    <z-badge status="success">{{ pf.completedTasks.length }} abgeschlossene Tasks</z-badge>
                  }
                </div>
              }
            } @else if (!preflightError()) {
              <p class="body-sm z-muted" style="margin: 0;">
                Prüfe Arbeitsbaum, Checkliste, Security-Scan, CI-Status und offene Commits vor dem Release oder starte den KI-Release-Planer.
              </p>
            }
          </div>
        </z-panel>

        <!-- 1c. Multi-Repo Release-Matrix -->
        <z-panel title="Multi-Repo Release-Matrix">
          <div class="z-cluster" zPanelActions>
            @if (multiPlan(); as mp) {
              <z-badge [status]="mp.allReady ? 'success' : 'warning'" [dot]="true">
                {{ mp.allReady ? 'Alle Repos bereit' : 'Blocker vorhanden' }}
              </z-badge>
              <z-badge status="neutral">{{ mp.layers.length }} Repos</z-badge>
            }
            <button
              zBtn="primary"
              size="sm"
              type="button"
              [loading]="loadingMultiPlan()"
              (click)="loadMultiRepoReleasePlan()"
            >
              <z-icon name="hub" size="sm" />
              Alle Repos analysieren
            </button>
          </div>

          <z-disclosure
            title="Release-Reihenfolge &amp; Bereitschafts-Matrix"
            [summary]="multiMatrixSummary()"
            [(open)]="multiMatrixOpen"
          >
            <div class="rel-section" style="padding-top: var(--space-2);">
              @if (multiPlanError()) {
                <z-alert status="danger" title="Multi-Repo-Analyse fehlgeschlagen" icon="error">
                  {{ multiPlanError() }}
                </z-alert>
              }

              @if (multiPlan(); as mp) {
                @if (mp.layers.length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine Multi-Repo-Layer in diesem Workspace gefunden.
                  </p>
                } @else {
                  <z-table-container>
                    <table zTable aria-label="Multi-Repo Release-Matrix">
                      <thead>
                        <tr>
                          <th>#</th>
                          <th>Repo &amp; Rolle</th>
                          <th>Aktueller Tag</th>
                          <th>Vorschlag &amp; Bump</th>
                          <th>Commits</th>
                          <th>Dirty Files</th>
                          <th>Readiness</th>
                          <th>Blocker &amp; Warnungen</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (layer of mp.layers; track layer.layerId; let idx = $index) {
                          <tr>
                            <td class="z-mono">{{ idx + 1 }}</td>
                            <td>
                              <div class="z-stack" style="gap: 2px;">
                                <span class="title-sm">{{ layer.name || layer.layerId }}</span>
                                @if (layer.role) {
                                  <z-badge status="neutral">{{ layer.role }}</z-badge>
                                }
                              </div>
                            </td>
                            <td class="z-mono">{{ layer.currentTag || '—' }}</td>
                            <td>
                              <div class="z-cluster">
                                <span class="z-mono"><strong>{{ layer.suggestedTag || '—' }}</strong></span>
                                @if (layer.bumpType) {
                                  <z-badge [status]="bumpTypeBadgeStatus(layer.bumpType)">
                                    {{ layer.bumpType }}
                                  </z-badge>
                                }
                              </div>
                            </td>
                            <td class="z-mono">{{ layer.commitsCount }}</td>
                            <td>
                              <z-badge [status]="layer.dirtyFiles > 0 ? 'warning' : 'success'">
                                {{ layer.dirtyFiles }}
                              </z-badge>
                            </td>
                            <td>
                              <div class="z-cluster">
                                <z-badge
                                  [status]="layer.ready ? 'success' : layer.score >= 50 ? 'warning' : 'danger'"
                                  [dot]="true"
                                >
                                  {{ layer.score }}%
                                </z-badge>
                                <span class="caption z-muted">
                                  {{ layer.ready ? 'Bereit' : 'Blockiert' }}
                                </span>
                              </div>
                            </td>
                            <td>
                              @if ((layer.blockers?.length ?? 0) === 0 && (layer.warnings?.length ?? 0) === 0) {
                                <span class="caption z-muted">Keine</span>
                              } @else {
                                <ul class="rel-matrix-notes caption">
                                  @for (b of layer.blockers ?? []; track b) {
                                    <li class="rel-matrix-blocker">• {{ b }}</li>
                                  }
                                  @for (w of layer.warnings ?? []; track w) {
                                    <li class="rel-matrix-warning">• {{ w }}</li>
                                  }
                                </ul>
                              }
                            </td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  </z-table-container>
                }
              } @else if (!multiPlanError()) {
                <p class="body-sm z-muted" style="margin: 0;">
                  Klicke auf „Alle Repos analysieren“, um alle Workspace-Repos in Release-Reihenfolge (z. B. ui-lib → backend → frontend) auf Tags, Commits, Dirty Files und Blocker zu prüfen.
                </p>
              }
            </div>
          </z-disclosure>
        </z-panel>

        @if (!plan() && !loadingPlan() && !planError()) {
          <z-empty-state title="Noch kein Release-Plan geladen">
            Lade den aktuellen Git- und Forge-Status, um Version, Changelog und Release-Pipeline vorzubereiten.
            <button zEmptyAction zBtn="primary" type="button" (click)="loadPlan()">
              Release-Plan laden
            </button>
          </z-empty-state>
        }

        @if (plan(); as p) {
          @if (activeChangelog(); as cl) {
            <div class="ops-grid-2">
              <!-- LEFT COLUMN: Version-Picker, Changelog Editor, 1-Klick Release-Pipeline, Commits -->
              <div class="rel-stack">
                <!-- 2. Version-Picker & SemVer-Vorschläge -->
                <z-panel title="Version-Picker &amp; SemVer-Vorschläge">
                  <div class="z-cluster" zPanelActions>
                    @if (cl.compareUrl) {
                      <a
                        zBtn="ghost"
                        size="sm"
                        [href]="cl.compareUrl"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        <z-icon name="compare_arrows" size="sm" />
                        Compare-Diff öffnen
                      </a>
                    }
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [loading]="regeneratingChangelog()"
                      [disabled]="!tagName().trim()"
                      (click)="regenerateForCurrentTag()"
                    >
                      <z-icon name="refresh" size="sm" />
                      Changelog aktualisieren
                    </button>
                  </div>

                  <div class="rel-section">
                    <div class="rel-bump-row" role="group" aria-label="SemVer-Vorschläge">
                      @for (opt of bumpButtons(); track opt.key) {
                        <button
                          [zBtn]="selectedBump() === opt.key ? 'primary' : 'secondary'"
                          size="sm"
                          type="button"
                          [disabled]="!opt.version || regeneratingChangelog()"
                          (click)="selectBumpOption(opt)"
                        >
                          {{ opt.label }}: {{ opt.version }}
                        </button>
                      }
                    </div>

                    <div class="rel-reason-box">
                      <div class="z-cluster">
                        <z-icon name="lightbulb" size="sm" />
                        <span class="body-sm">
                          {{ cl.bumpOptions.reason || 'SemVer-Analyse anhand der Commits seit dem letzten Tag.' }}
                        </span>
                      </div>
                      <div class="z-cluster">
                        <z-badge [status]="cl.breakingCount > 0 ? 'danger' : 'neutral'">
                          Breaking: {{ cl.breakingCount }}
                        </z-badge>
                        <z-badge [status]="cl.featureCount > 0 ? 'info' : 'neutral'">
                          Features: {{ cl.featureCount }}
                        </z-badge>
                        <z-badge [status]="cl.fixCount > 0 ? 'success' : 'neutral'">
                          Fixes: {{ cl.fixCount }}
                        </z-badge>
                        <z-badge status="neutral">
                          Gesamt: {{ cl.commits.length }}
                        </z-badge>
                      </div>
                    </div>

                    <div class="rel-form-grid">
                      <z-field label="Tag-Name (SemVer)" for="rel-tag-name" hint="z. B. v1.12.0">
                        <input
                          zInput
                          id="rel-tag-name"
                          name="tagName"
                          type="text"
                          placeholder="v1.12.0"
                          [ngModel]="tagName()"
                          (ngModelChange)="onTagNameInput($event)"
                        />
                      </z-field>

                      <z-field label="Release-Titel" for="rel-release-name" hint="Anzeigename auf GitHub / GitLab">
                        <input
                          zInput
                          id="rel-release-name"
                          name="releaseName"
                          type="text"
                          placeholder="Zenit Ops v1.12.0"
                          [ngModel]="releaseName()"
                          (ngModelChange)="releaseName.set($event)"
                        />
                      </z-field>

                      <z-field
                        label="Ziel-Branch / Ref (optional)"
                        for="rel-target-ref"
                        [hint]="'Standard: ' + (p.branch || 'aktueller Branch')"
                      >
                        <input
                          zInput
                          id="rel-target-ref"
                          name="targetRef"
                          type="text"
                          [placeholder]="p.branch || 'main'"
                          [ngModel]="targetRef()"
                          (ngModelChange)="targetRef.set($event)"
                        />
                      </z-field>
                    </div>
                  </div>
                </z-panel>

                <!-- 3. Release-Notes & Changelog Editor -->
                <z-panel title="Release-Notes &amp; Changelog Editor">
                  <div class="z-cluster" zPanelActions>
                    @if (cl.hasChangelogFile) {
                      <button
                        zBtn="secondary"
                        size="sm"
                        type="button"
                        (click)="toggleExistingChangelog()"
                      >
                        <z-icon name="description" size="sm" />
                        {{
                          showExistingChangelog()
                            ? 'Bestehende CHANGELOG.md ausblenden'
                            : 'Bestehende CHANGELOG.md anzeigen'
                        }}
                      </button>
                    }
                    <button
                      zBtn="ghost"
                      size="sm"
                      type="button"
                      [disabled]="releaseBody() === cl.markdown"
                      (click)="resetBodyToGenerated()"
                    >
                      <z-icon name="undo" size="sm" />
                      Entwurf zurücksetzen
                    </button>
                  </div>

                  <div class="rel-section">
                    <z-field
                      label="Release-Notes (Markdown)"
                      for="rel-changelog-editor"
                      hint="Wird als Body für das GitHub-/GitLab-Release sowie optional als neuer Abschnitt in CHANGELOG.md verwendet"
                    >
                      <textarea
                        zInput
                        id="rel-changelog-editor"
                        name="releaseBody"
                        class="ops-editor"
                        rows="12"
                        placeholder="Release-Notes und Änderungen im Markdown-Format..."
                        [ngModel]="releaseBody()"
                        (ngModelChange)="releaseBody.set($event)"
                      ></textarea>
                    </z-field>

                    @if (cl.hasChangelogFile && showExistingChangelog()) {
                      <div class="rel-existing-box">
                        <div class="rel-release-head">
                          <div class="z-cluster">
                            <z-icon name="article" size="sm" />
                            <span class="title-sm">Bestehende CHANGELOG.md</span>
                            @if (cl.changelogFilePath) {
                              <span class="mono-sm z-muted">{{ cl.changelogFilePath }}</span>
                            }
                          </div>
                          <button
                            zBtn="ghost"
                            size="sm"
                            type="button"
                            (click)="showExistingChangelog.set(false)"
                          >
                            <z-icon name="close" size="sm" />
                            Schließen
                          </button>
                        </div>
                        <pre class="ops-code-box mono-sm">{{
                          cl.existingChangelog || 'Datei ist leer.'
                        }}</pre>
                      </div>
                    }
                  </div>
                </z-panel>

                <!-- 4. 1-Klick End-to-End Release-Pipeline -->
                <z-panel title="1-Klick End-to-End Release-Pipeline">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="info">
                      {{ enabledPipelineStepCount() }} Schritte aktiv
                    </z-badge>
                  </div>

                  <div class="rel-section">
                    @if (activeLayerConfig(); as lcfg) {
                      @if ((lcfg.deployMode && lcfg.deployMode !== 'none') || (lcfg.deployProfiles?.length ?? 0) > 0) {
                        <div class="rel-deploy-bar">
                          <div class="z-cluster">
                            <span class="caption z-muted">Deploy-Strategie:</span>
                            @if (lcfg.deployMode && lcfg.deployMode !== 'none') {
                              <z-badge status="info">
                                {{ lcfg.deployEnvironment || 'dev' }}: {{ lcfg.deployMode }}{{ lcfg.deployTarget ? ' → ' + lcfg.deployTarget : '' }}
                              </z-badge>
                            }
                            @for (prof of lcfg.deployProfiles ?? []; track prof.environment + '-' + prof.mode) {
                              <z-badge [status]="prof.environment === 'prod' ? 'warning' : 'neutral'">
                                {{ prof.environment }}: {{ prof.mode }}{{ prof.target ? ' → ' + prof.target : '' }}
                              </z-badge>
                            }
                            @if (lcfg.autoMergeWhenGreen) {
                              <z-badge status="success">Auto-Merge</z-badge>
                            }
                            @if (lcfg.deployRollbackCommand) {
                              <z-badge status="success">Rollback bereit</z-badge>
                            }
                          </div>
                          <a zBtn="ghost" size="sm" routerLink="/pipelines">
                            <z-icon name="rocket_launch" size="sm" />
                            Im Release-Flow deployen
                          </a>
                        </div>
                      }
                    }

                    @if (p.dirtyCount > 0) {
                      <z-alert
                        status="warning"
                        [title]="p.dirtyCount + ' uncommittete Datei(en) im Arbeitsbaum'"
                        icon="warning"
                      >
                        Prüfe offene Änderungen vor dem Veröffentlichen, damit der Release-Commit sauber bleibt.
                      </z-alert>
                    }

                    <div class="rel-pipeline-grid">
                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="writeChangelogFile()"
                          (checkedChange)="onWriteChangelogChange($event)"
                          ariaLabel="CHANGELOG.md erstellen oder aktualisieren"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">CHANGELOG.md erstellen/aktualisieren</span>
                          <span class="caption z-muted">
                            Schreibt den neuen Versionsabschnitt an den Anfang der CHANGELOG.md
                          </span>
                        </div>
                      </div>

                      <div
                        class="rel-check-card"
                        [class.rel-check-card--disabled]="!writeChangelogFile()"
                      >
                        <z-checkbox
                          [checked]="commitChangelog()"
                          [disabled]="!writeChangelogFile()"
                          (checkedChange)="commitChangelog.set($event)"
                          ariaLabel="CHANGELOG.md committen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">CHANGELOG.md committen</span>
                          <span class="caption z-muted">
                            Erstellt einen sauberen Release-Commit für die aktualisierte CHANGELOG.md
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="pushBranch()"
                          (checkedChange)="pushBranch.set($event)"
                          ariaLabel="Branch mit Token zum Remote pushen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Branch mit Token zum Remote pushen</span>
                          <span class="caption z-muted">
                            Überträgt den Ziel-Branch vor dem Tagging zum Remote-Repository
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="createTag()"
                          (checkedChange)="createTag.set($event)"
                          ariaLabel="Annotierten Git-Tag erstellen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Annotierten Git-Tag erstellen</span>
                          <span class="caption z-muted">
                            Erzeugt lokal einen annotierten Git-Tag für {{ tagName() || 'die Zielversion' }}
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="pushTag()"
                          (checkedChange)="pushTag.set($event)"
                          ariaLabel="Git-Tag mit Token zum Remote pushen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Git-Tag mit Token zum Remote pushen</span>
                          <span class="caption z-muted">
                            Pusht den neuen Git-Tag authentifiziert zum Remote
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="publishForgeRelease()"
                          (checkedChange)="publishForgeRelease.set($event)"
                          ariaLabel="GitHub oder GitLab Release veröffentlichen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">GitHub / GitLab Release veröffentlichen</span>
                          <span class="caption z-muted">
                            Erstellt das offizielle Release inkl. Markdown-Changelog über die Forge-API
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="draft()"
                          (checkedChange)="draft.set($event)"
                          ariaLabel="Als Draft speichern"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Als Draft speichern</span>
                          <span class="caption z-muted">
                            Release zunächst unveröffentlicht als Entwurf anlegen
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="prerelease()"
                          (checkedChange)="prerelease.set($event)"
                          ariaLabel="Als Pre-Release markieren"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Als Pre-Release markieren</span>
                          <span class="caption z-muted">
                            Kennzeichnet die Version als Vorabversion (z. B. rc / beta)
                          </span>
                        </div>
                      </div>

                      <div class="rel-check-card">
                        <z-checkbox
                          [checked]="useTokenHttps()"
                          (checkedChange)="useTokenHttps.set($event)"
                          ariaLabel="Token-Auth über HTTPS erzwingen"
                        />
                        <div class="rel-check-text">
                          <span class="body-sm">Token-Auth über HTTPS erzwingen</span>
                          <span class="caption z-muted">
                            Nutzt den gespeicherten PAT per HTTPS auch bei konfiguriertem SSH-Remote
                          </span>
                        </div>
                      </div>
                    </div>

                    @if (writeChangelogFile() && commitChangelog()) {
                      <z-field
                        label="Commit-Nachricht für CHANGELOG.md (optional)"
                        for="rel-commit-msg"
                        [hint]="'Standard: chore(release): ' + (tagName() || 'v1.0.0')"
                      >
                        <input
                          zInput
                          id="rel-commit-msg"
                          name="commitMessage"
                          type="text"
                          [placeholder]="'chore(release): ' + (tagName() || 'v1.0.0')"
                          [ngModel]="commitMessage()"
                          (ngModelChange)="commitMessage.set($event)"
                        />
                      </z-field>
                    }

                    <div class="z-cluster">
                      <button
                        zBtn="primary"
                        type="button"
                        [loading]="publishing()"
                        [disabled]="!canPublish()"
                        (click)="publishRelease()"
                      >
                        <z-icon name="rocket_launch" size="sm" />
                        Release jetzt veröffentlichen
                      </button>

                      <button
                        zBtn="secondary"
                        type="button"
                        [loading]="creatingTagOnly()"
                        [disabled]="!canCreateTagOnly()"
                        (click)="createTagOnly()"
                      >
                        <z-icon name="local_offer" size="sm" />
                        Nur Git-Tag erstellen{{ pushTag() ? ' & pushen' : '' }}
                      </button>
                    </div>

                    @if (lastTagResult(); as tagRes) {
                      <z-alert
                        [status]="tagRes.ok ? 'success' : 'danger'"
                        [title]="
                          tagRes.ok
                            ? 'Git-Tag ' + tagRes.tagName + ' erstellt'
                            : 'Git-Tag ' + tagRes.tagName + ' fehlgeschlagen'
                        "
                        [icon]="tagRes.ok ? 'check_circle' : 'error'"
                      >
                        @if (tagRes.ok) {
                          Commit <code class="mono-sm">{{ shortSha(tagRes.commitSha || '') || 'HEAD' }}</code>
                          · {{ tagRes.annotated ? 'Annotiert' : 'Lightweight' }}
                          · {{ tagRes.pushed ? 'Zum Remote gepusht' : 'Nur lokal erstellt' }}
                          @if (tagRes.authUsed) {
                            · Auth: <code class="mono-sm">{{ authLabel(tagRes.authUsed) }}</code>
                          }
                        } @else {
                          {{ tagRes.error || tagRes.output || 'Unbekannter Fehler beim Tagging.' }}
                        }
                      </z-alert>
                    }

                    @if (publishResult(); as res) {
                      <div class="rel-result-box">
                        <z-alert
                          [status]="res.ok ? 'success' : 'danger'"
                          [title]="
                            res.ok
                              ? 'Release ' + res.tagName + ' erfolgreich veröffentlicht'
                              : 'Release-Pipeline für ' + res.tagName + ' mit Fehlern beendet'
                          "
                          [icon]="res.ok ? 'check_circle' : 'error'"
                        >
                          @if (res.ok) {
                            Alle ausgewählten Schritte für <strong>{{ res.releaseName || res.tagName }}</strong> wurden abgeschlossen.
                          } @else {
                            {{ res.error || 'Ein oder mehrere Pipeline-Schritte sind fehlgeschlagen.' }}
                          }
                        </z-alert>

                        <div class="rel-release-head">
                          <div class="z-cluster">
                            <z-badge status="info">{{ res.tagName }}</z-badge>
                            @if (res.branch) {
                              <z-badge status="neutral">Branch: {{ res.branch }}</z-badge>
                            }
                            @if (res.commitSha) {
                              <z-badge status="neutral">
                                Commit: {{ shortSha(res.commitSha) }}
                              </z-badge>
                            }
                            @if (res.authUsed) {
                              <z-badge status="success">
                                Auth: {{ authLabel(res.authUsed) }}
                              </z-badge>
                            }
                          </div>

                          @if (res.webUrl) {
                            <a
                              zBtn="primary"
                              size="sm"
                              [href]="res.webUrl"
                              target="_blank"
                              rel="noopener noreferrer"
                            >
                              <z-icon name="open_in_new" size="sm" />
                              Release auf GitHub / GitLab öffnen
                            </a>
                          }
                        </div>

                        @if (res.steps && res.steps.length > 0) {
                          <div class="rel-step-list">
                            @for (step of res.steps; track step.step + '-' + $index) {
                              <div
                                class="rel-step-row"
                                [class.rel-step-row--ok]="step.status === 'ok'"
                                [class.rel-step-row--failed]="step.status === 'failed'"
                                [class.rel-step-row--skipped]="step.status === 'skipped'"
                              >
                                <div class="z-cluster">
                                  <span class="title-sm">{{ stepLabel(step.step) }}</span>
                                  @if (step.message) {
                                    <span class="body-sm z-muted">{{ step.message }}</span>
                                  }
                                </div>
                                <z-badge [status]="stepBadgeStatus(step)">
                                  {{ stepStatusLabel(step.status) }}
                                </z-badge>
                              </div>
                            }
                          </div>
                        }
                      </div>
                    }
                  </div>
                </z-panel>

                <!-- 5a. Commits seit letztem Tag -->
                <z-panel
                  [title]="
                    'Commits seit ' +
                    (cl.latestTag || 'Repository-Start') +
                    ' (' +
                    cl.commits.length +
                    ')'
                  "
                >
                  <div class="rel-commits-scroll">
                    <z-table-container ariaLabel="Commits seit letztem Tag">
                      <table zTable>
                        <thead>
                          <tr>
                            <th class="rel-col-nowrap">Hash</th>
                            <th>Nachricht &amp; Metadaten</th>
                          </tr>
                        </thead>
                        <tbody>
                          @if (cl.commits.length === 0) {
                            <tr>
                              <td colspan="2" class="z-muted">
                                Keine neuen Commits seit dem letzten Tag vorhanden.
                              </td>
                            </tr>
                          } @else {
                            @for (c of cl.commits; track c.hash) {
                              <tr>
                                <td class="z-mono mono-sm rel-col-nowrap">{{ c.short || shortSha(c.hash) }}</td>
                                <td>
                                  <div class="rel-commit-cell">
                                    <span class="body-sm rel-commit-subject">{{ c.subject }}</span>
                                    <div class="rel-commit-meta caption z-muted">
                                      <span>{{ c.author }}</span>
                                      <span aria-hidden="true">·</span>
                                      <span class="mono-sm">{{ formatDate(c.date) }}</span>
                                    </div>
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

              <!-- RIGHT COLUMN: Release-Checkliste & Lokale Git-Tags vs. Veröffentlichte Releases -->
              <div class="rel-stack">
                <!-- 5b. Release-Checkliste -->
                <z-panel title="Release-Checkliste">
                  <div class="z-cluster" zPanelActions>
                    <z-badge
                      [status]="
                        checklist().length > 0 && completedChecklistCount() === checklist().length
                          ? 'success'
                          : 'neutral'
                      "
                    >
                      {{ completedChecklistCount() }} / {{ checklist().length }} erledigt
                    </z-badge>
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="savingChecklist()"
                      (click)="saveChecklist()"
                    >
                      <z-icon name="save" size="sm" />
                      Speichern
                    </button>
                  </div>

                  @if (checklist().length === 0) {
                    <p class="body-sm z-muted" style="margin: 0;">
                      Keine Checklisten-Einträge für diesen Workspace vorhanden.
                    </p>
                  } @else {
                    <div class="ops-check-list">
                      @for (item of checklist(); track item.id; let i = $index) {
                        <div class="ops-check-row">
                          <div class="ops-check-row__label">
                            <z-checkbox
                              [checked]="item.done"
                              (checkedChange)="toggleChecklistItem(i, $event)"
                              [ariaLabel]="item.label"
                            />
                            <span class="body-sm">{{ item.label }}</span>
                          </div>
                          @if (item.done) {
                            <z-badge status="success">Erledigt</z-badge>
                          } @else {
                            <z-badge status="neutral">Offen</z-badge>
                          }
                        </div>
                      }
                    </div>
                  }
                </z-panel>

                <!-- 5c. Lokale Git-Tags vs. Veröffentlichte GitHub/GitLab Releases -->
                <z-panel title="Lokale Git-Tags vs. Veröffentlichte Releases">
                  <div class="z-cluster" zPanelActions>
                    <z-badge status="neutral">Lokale Tags: {{ cl.tags.length }}</z-badge>
                    <z-badge status="info">
                      Remote Releases: {{ p.remoteReleases.length }}
                    </z-badge>
                    @if (unpublishedLocalTagsCount() > 0) {
                      <z-badge status="warning">
                        {{ unpublishedLocalTagsCount() }} nur lokal
                      </z-badge>
                    }
                  </div>

                  <div class="rel-section">
                    <div class="rel-section">
                      <span class="title-sm">Lokale Git-Tags</span>
                      @if (cl.tags.length === 0) {
                        <p class="body-sm z-muted" style="margin: 0;">
                          Noch keine lokalen Git-Tags in diesem Repository vorhanden.
                        </p>
                      } @else {
                        <div class="rel-tag-wrap">
                          @for (tag of cl.tags; track tag) {
                            <z-badge [status]="isTagPublishedRemotely(tag) ? 'success' : 'neutral'">
                              {{ tag }}{{ isTagPublishedRemotely(tag) ? ' · veröffentlicht' : '' }}
                            </z-badge>
                          }
                        </div>
                      }
                    </div>

                    <hr class="ops-divider" />

                    <div class="rel-section">
                      <span class="title-sm">Veröffentlichte GitHub / GitLab Releases</span>

                      @if (p.remoteReleasesError) {
                        <z-alert
                          status="warning"
                          title="Remote-Releases nicht abrufbar"
                          icon="warning"
                        >
                          {{ p.remoteReleasesError }}
                        </z-alert>
                      }

                      @if (p.remoteReleases.length === 0) {
                        @if (!p.remoteReleasesError) {
                          <p class="body-sm z-muted" style="margin: 0;">
                            Noch keine Releases auf GitHub oder GitLab veröffentlicht.
                          </p>
                        }
                      } @else {
                        <div class="rel-section">
                          @for (rel of p.remoteReleases; track rel.id || rel.tagName) {
                            <div class="rel-release-card">
                              <div class="rel-release-head">
                                <div class="z-cluster">
                                  <z-badge status="info">{{ rel.tagName }}</z-badge>
                                  <span class="title-sm">{{ rel.name || rel.tagName }}</span>
                                  @if (rel.draft) {
                                    <z-badge status="warning">Entwurf</z-badge>
                                  }
                                  @if (rel.prerelease) {
                                    <z-badge status="neutral">Pre-Release</z-badge>
                                  }
                                  @if (!hasLocalTag(rel.tagName)) {
                                    <z-badge status="warning">Fehlt lokal</z-badge>
                                  }
                                </div>
                                <div class="z-cluster">
                                  @if (rel.publishedAt) {
                                    <span class="mono-sm z-muted">
                                      {{ formatDate(rel.publishedAt) }}
                                    </span>
                                  }
                                  @if (rel.url) {
                                    <a
                                      zBtn="ghost"
                                      size="sm"
                                      [href]="rel.url"
                                      target="_blank"
                                      rel="noopener noreferrer"
                                    >
                                      <z-icon name="open_in_new" size="sm" />
                                      Öffnen
                                    </a>
                                  }
                                </div>
                              </div>
                              @if (rel.body) {
                                <p class="body-sm rel-release-body">
                                  {{ truncate(rel.body, 260) }}
                                </p>
                              }
                            </div>
                          }
                        </div>
                      }
                    </div>
                  </div>
                </z-panel>
              </div>
            </div>
          }
        }
      }
    </div>
  `,
})
export class GitForgeReleaseStudioComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly initialTag = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  readonly activeLayerConfig = computed<LayerConfig | null>(() => {
    const ws = this.state.selectedWorkspace();
    const lid = this.layerId().trim();
    if (!ws?.layers?.length || !lid) return null;
    return ws.layers.find((l) => l.id === lid) ?? null;
  });

  readonly state = inject(WorkstationStateService);
  private readonly http = inject(HttpClient);
  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  // Plan & Changelog state
  readonly plan = signal<UnifiedReleasePlan | null>(null);
  readonly activeChangelog = signal<ChangelogResult | null>(null);
  readonly loadingPlan = signal<boolean>(false);
  readonly planError = signal<string>('');
  readonly regeneratingChangelog = signal<boolean>(false);
  readonly refining = signal<boolean>(false);

  // Instance override
  readonly selectedInstanceId = signal<string>('');

  // Version & Release-Notes Editor state
  readonly selectedBump = signal<BumpChoiceKey>('recommended');
  readonly tagName = signal<string>('');
  readonly releaseName = signal<string>('');
  readonly targetRef = signal<string>('');
  readonly releaseBody = signal<string>('');
  readonly showExistingChangelog = signal<boolean>(false);

  // 1-Klick End-to-End Release-Pipeline options
  readonly writeChangelogFile = signal<boolean>(true);
  readonly commitChangelog = signal<boolean>(true);
  readonly commitMessage = signal<string>('');
  readonly pushBranch = signal<boolean>(true);
  readonly createTag = signal<boolean>(true);
  readonly pushTag = signal<boolean>(true);
  readonly publishForgeRelease = signal<boolean>(true);
  readonly draft = signal<boolean>(false);
  readonly prerelease = signal<boolean>(false);
  readonly useTokenHttps = signal<boolean>(false);

  // Publish & Tag execution state
  readonly publishing = signal<boolean>(false);
  readonly publishResult = signal<PublishReleaseResult | null>(null);
  readonly creatingTagOnly = signal<boolean>(false);
  readonly lastTagResult = signal<TagResult | null>(null);

  // Release Checklist state
  readonly checklist = signal<ChecklistItem[]>([]);
  readonly savingChecklist = signal<boolean>(false);

  // Release Preflight & AI Release Planner state
  readonly runningPreflight = signal<boolean>(false);
  readonly preflightResult = signal<ReleasePreflightResult | null>(null);
  readonly preflightError = signal<string>('');
  readonly launchingAIPlan = signal<boolean>(false);
  readonly aiPlanResult = signal<AIReleasePlanResult | null>(null);

  // Multi-Repo Release Matrix state
  readonly loadingMultiPlan = signal<boolean>(false);
  readonly multiPlan = signal<MultiRepoReleasePlan | null>(null);
  readonly multiPlanError = signal<string>('');
  multiMatrixOpen = false;

  readonly multiMatrixSummary = computed<string>(() => {
    const mp = this.multiPlan();
    if (!mp) return 'Noch nicht analysiert';
    const readyCount = mp.layers.filter((l: MultiRepoReleaseLayerPlan) => l.ready).length;
    return `${readyCount}/${mp.layers.length} Repos bereit`;
  });

  private planReqSeq = 0;
  private changelogReqSeq = 0;

  readonly effectiveDetected = computed<DetectedForgeRepo | null>(() => {
    const clDet = this.activeChangelog()?.detected;
    if (clDet && (clDet.detected || clDet.repoPath)) {
      return clDet;
    }
    return this.detected();
  });

  readonly bumpButtons = computed<BumpOptionButton[]>(() => {
    const opts = this.activeChangelog()?.bumpOptions;
    if (!opts) return [];
    const raw: BumpOptionButton[] = [
      { key: 'recommended', label: 'Empfohlen', version: opts.recommended, bumpParam: '' },
      { key: 'patch', label: 'Patch', version: opts.patch, bumpParam: 'patch' },
      { key: 'minor', label: 'Minor', version: opts.minor, bumpParam: 'minor' },
      { key: 'major', label: 'Major', version: opts.major, bumpParam: 'major' },
      { key: 'prerelease', label: 'Pre-Release', version: opts.prerelease, bumpParam: 'prerelease' },
    ];
    const seen = new Set<string>();
    return raw.filter((item) => {
      const v = (item.version || '').trim();
      if (!v || seen.has(v)) {
        return false;
      }
      seen.add(v);
      return true;
    });
  });

  readonly enabledPipelineStepCount = computed<number>(() => {
    let count = 0;
    if (this.writeChangelogFile()) count++;
    if (this.writeChangelogFile() && this.commitChangelog()) count++;
    if (this.pushBranch()) count++;
    if (this.createTag()) count++;
    if (this.pushTag()) count++;
    if (this.publishForgeRelease()) count++;
    return count;
  });

  readonly canPublish = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      this.enabledPipelineStepCount() > 0 &&
      !this.publishing()
    );
  });

  readonly canCreateTagOnly = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      !this.creatingTagOnly() &&
      !this.publishing()
    );
  });

  readonly completedChecklistCount = computed<number>(() => {
    return this.checklist().filter((item) => item.done).length;
  });

  readonly remoteReleaseTagSet = computed<Set<string>>(() => {
    const releases = this.plan()?.remoteReleases ?? [];
    return new Set(releases.map((r) => r.tagName));
  });

  readonly localTagSet = computed<Set<string>>(() => {
    const tags = this.activeChangelog()?.tags ?? [];
    return new Set(tags);
  });

  readonly unpublishedLocalTagsCount = computed<number>(() => {
    const tags = this.activeChangelog()?.tags ?? [];
    const remoteSet = this.remoteReleaseTagSet();
    return tags.filter((tag) => !remoteSet.has(tag)).length;
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      // loadPlan reads selectedInstanceId synchronously; tracking it would reset every instance override.
      untracked(() => this.resetForWorkspace(wsId, lid));
    });
  }

  private resetForWorkspace(wsId: string, lid: string): void {
    this.selectedInstanceId.set('');
    this.publishResult.set(null);
    this.lastTagResult.set(null);
    this.preflightResult.set(null);
    this.preflightError.set('');
    this.aiPlanResult.set(null);
    this.multiPlan.set(null);
    this.multiPlanError.set('');
    this.showExistingChangelog.set(false);

    // Clear the previous workspace's plan so a failed load cannot leave it publishable under the new one.
    this.plan.set(null);
    this.activeChangelog.set(null);
    this.checklist.set([]);
    this.planError.set('');
    if (wsId) {
      void this.loadPlan({ workspaceId: wsId, layerId: lid });
    }
  }

  async loadMultiRepoReleasePlan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.loadingMultiPlan()) return;
    this.loadingMultiPlan.set(true);
    this.multiPlanError.set('');
    this.multiMatrixOpen = true;
    try {
      const res = await this.autopilotApi.getMultiRepoReleasePlan(wsId);
      this.multiPlan.set(res);
      if (res.allReady) {
        this.toast.success(`Alle ${res.layers.length} Repos sind release-bereit.`);
      } else {
        this.toast.show(
          `Multi-Repo-Analyse abgeschlossen (${res.layers.length} Repos geprüft).`,
          { status: 'info' },
        );
      }
    } catch (err: unknown) {
      this.multiPlanError.set(
        extractError(err, 'Multi-Repo Release-Matrix konnte nicht geladen werden.'),
      );
    } finally {
      this.loadingMultiPlan.set(false);
    }
  }

  bumpTypeBadgeStatus(bumpType: string): ZBadgeStatus {
    switch ((bumpType || '').toLowerCase()) {
      case 'major':
        return 'danger';
      case 'minor':
        return 'info';
      case 'patch':
        return 'success';
      default:
        return 'neutral';
    }
  }

  async loadPlan(opts?: {
    workspaceId?: string;
    layerId?: string;
    fetchTags?: boolean;
    preserveResult?: boolean;
  }): Promise<void> {
    const wsId = opts?.workspaceId ?? this.workspaceId();
    const lid = opts?.layerId ?? this.layerId();
    if (!wsId) return;

    const seq = ++this.planReqSeq;
    this.loadingPlan.set(true);
    this.planError.set('');
    if (!opts?.preserveResult) {
      this.publishResult.set(null);
      this.lastTagResult.set(null);
    }

    try {
      const result = await this.syncApi.getUnifiedReleasePlan(wsId, {
        layerId: lid || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        fetchTags: opts?.fetchTags,
      });
      if (seq !== this.planReqSeq) return;

      this.plan.set(result);
      this.activeChangelog.set(result.changelog);
      this.checklist.set((result.checklist ?? []).map((item) => ({ ...item })));

      const requestedTag = this.initialTag().trim();
      const nextTag =
        requestedTag ||
        result.changelog?.nextTag ||
        result.changelog?.bumpOptions?.recommended ||
        '';
      this.selectedBump.set(requestedTag ? 'custom' : 'recommended');
      this.tagName.set(nextTag);
      this.releaseName.set(
        this.buildReleaseTitle(result.workspaceName, result.changelog?.repoName, nextTag),
      );
      this.targetRef.set(result.branch || '');
      this.releaseBody.set(result.changelog?.markdown ?? '');
      this.prerelease.set(this.looksLikePrerelease(nextTag));

      if (requestedTag && requestedTag !== (result.changelog?.nextTag || '').trim()) {
        void this.runGenerateChangelog({ nextTag: requestedTag });
      }

      if (opts?.fetchTags) {
        this.toast.success('Tags vom Remote aktualisiert und Release-Plan neu berechnet.');
      }
    } catch (err: unknown) {
      if (seq !== this.planReqSeq) return;
      const msg = extractError(err, 'Release-Plan konnte nicht geladen werden.');
      this.planError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.planReqSeq) {
        this.loadingPlan.set(false);
      }
    }
  }

  onInstanceOverrideChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
    void this.loadPlan();
  }

  async selectBumpOption(opt: BumpOptionButton): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !opt.version) return;

    this.selectedBump.set(opt.key);
    this.tagName.set(opt.version);
    const p = this.plan();
    this.releaseName.set(
      this.buildReleaseTitle(p?.workspaceName, this.activeChangelog()?.repoName, opt.version),
    );
    this.prerelease.set(opt.key === 'prerelease' || this.looksLikePrerelease(opt.version));

    await this.runGenerateChangelog({
      bump: opt.bumpParam || undefined,
      nextTag: opt.version,
    });
  }

  onTagNameInput(value: string): void {
    this.tagName.set(value);
    const trimmed = value.trim();
    const matched = this.bumpButtons().find((b) => b.version === trimmed);
    this.selectedBump.set(matched ? matched.key : 'custom');
    const p = this.plan();
    if (trimmed) {
      this.releaseName.set(
        this.buildReleaseTitle(p?.workspaceName, this.activeChangelog()?.repoName, trimmed),
      );
      this.prerelease.set(this.looksLikePrerelease(trimmed));
    }
  }

  async regenerateForCurrentTag(): Promise<void> {
    const nextTag = this.tagName().trim();
    if (!nextTag) {
      this.toast.warning('Bitte zuerst einen Tag-Namen angeben.');
      return;
    }
    await this.runGenerateChangelog({ nextTag });
    this.toast.success(`Changelog für ${nextTag} neu generiert.`);
  }

  private async runGenerateChangelog(params: { bump?: string; nextTag?: string }): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.changelogReqSeq;
    this.regeneratingChangelog.set(true);
    try {
      const updated = await this.syncApi.generateChangelog(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        bump: params.bump,
        nextTag: params.nextTag,
        repoName: this.activeChangelog()?.repoName || this.activeLayerConfig()?.name || this.plan()?.workspaceName || undefined,
        useTokenHttps: this.useTokenHttps() || undefined,
      });
      if (seq !== this.changelogReqSeq || wsId !== this.workspaceId()) return;

      this.activeChangelog.set(updated);
      this.releaseBody.set(updated.markdown ?? '');
      if (updated.nextTag) {
        this.tagName.set(updated.nextTag);
      }
    } catch (err: unknown) {
      if (seq !== this.changelogReqSeq) return;
      this.toast.error(extractError(err, 'Changelog konnte nicht generiert werden.'));
    } finally {
      if (seq === this.changelogReqSeq) {
        this.regeneratingChangelog.set(false);
      }
    }
  }

  toggleExistingChangelog(): void {
    this.showExistingChangelog.update((open) => !open);
  }

  resetBodyToGenerated(): void {
    const cl = this.activeChangelog();
    if (!cl) return;
    this.releaseBody.set(cl.markdown ?? '');
    this.toast.info('Release-Notes auf den generierten Entwurf zurückgesetzt.');
  }

  onWriteChangelogChange(checked: boolean): void {
    this.writeChangelogFile.set(checked);
    if (!checked) {
      this.commitChangelog.set(false);
    }
  }

  async publishRelease(): Promise<void> {
    const wsId = this.workspaceId();
    const tag = this.tagName().trim();
    if (!wsId || !tag) {
      this.toast.warning('Workspace und Tag-Name sind erforderlich.');
      return;
    }

    const name = this.releaseName().trim() || tag;
    const ref = this.targetRef().trim();
    const commitMsg = this.commitMessage().trim();
    const shouldWriteChangelog = this.writeChangelogFile();
    const shouldCommitChangelog = shouldWriteChangelog && this.commitChangelog();

    const steps = [
      shouldWriteChangelog && 'CHANGELOG.md schreiben',
      shouldCommitChangelog && 'committen',
      this.pushBranch() && 'Branch pushen',
      this.createTag() && `Tag ${tag} erstellen`,
      this.pushTag() && 'Tag pushen',
      this.publishForgeRelease() && (this.draft() ? 'Draft-Release anlegen' : 'Release veröffentlichen'),
    ].filter(Boolean);
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Release ${tag} veröffentlichen?`,
        body: `Folgende Schritte werden ausgeführt: ${steps.join(', ')}. Gepushte Tags und veröffentlichte Releases lassen sich nicht automatisch zurücknehmen.`,
        confirmLabel: 'Veröffentlichen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed || this.publishing() || wsId !== this.workspaceId()) return;

    this.publishing.set(true);
    this.publishResult.set(null);
    this.lastTagResult.set(null);

    try {
      const res = await this.syncApi.publishRelease(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: tag,
        targetRef: ref || undefined,
        name,
        body: this.releaseBody(),
        draft: this.draft(),
        prerelease: this.prerelease(),
        writeChangelogFile: shouldWriteChangelog,
        commitChangelog: shouldCommitChangelog,
        commitMessage: commitMsg || undefined,
        pushBranch: this.pushBranch(),
        createTag: this.createTag(),
        pushTag: this.pushTag(),
        publishForgeRelease: this.publishForgeRelease(),
        useTokenHttps: this.useTokenHttps(),
      });

      this.publishResult.set(res);
      if (res.ok) {
        this.toast.success(`Release ${res.tagName} wurde erfolgreich veröffentlicht.`);
        this.commitMessage.set('');
        await this.loadPlan({ preserveResult: true });
      } else {
        this.toast.error(res.error || 'Release-Pipeline mit Fehlern beendet.');
      }
    } catch (err: unknown) {
      const maybeResult = this.extractPublishResult(err);
      if (maybeResult) {
        this.publishResult.set(maybeResult);
        this.toast.error(maybeResult.error || 'Release-Pipeline fehlgeschlagen.');
      } else {
        this.toast.error(extractError(err, 'Release konnte nicht veröffentlicht werden.'));
      }
    } finally {
      this.publishing.set(false);
    }
  }

  async createTagOnly(): Promise<void> {
    const wsId = this.workspaceId();
    const tag = this.tagName().trim();
    if (!wsId || !tag) {
      this.toast.warning('Workspace und Tag-Name sind erforderlich.');
      return;
    }

    if (this.pushTag()) {
      const confirmed = await firstValueFrom(
        this.dialog.confirm({
          title: `Git-Tag ${tag} erstellen und pushen?`,
          body: 'Der Tag wird zum Remote gepusht und ist danach für alle sichtbar.',
          confirmLabel: 'Erstellen & pushen',
          cancelLabel: 'Abbrechen',
          danger: true,
        }),
      );
      if (!confirmed || this.creatingTagOnly() || wsId !== this.workspaceId()) return;
    }

    this.creatingTagOnly.set(true);
    this.lastTagResult.set(null);
    try {
      const res = await this.syncApi.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: tag,
        targetRef: this.targetRef().trim() || undefined,
        message: this.releaseName().trim() || `Release ${tag}`,
        annotated: this.createTag(),
        push: this.pushTag(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastTagResult.set(res);
      if (res.ok) {
        this.toast.success(
          res.pushed
            ? `Git-Tag ${res.tagName} erstellt und zum Remote gepusht.`
            : `Git-Tag ${res.tagName} lokal erstellt.`,
        );
        await this.loadPlan({ preserveResult: true });
      } else {
        this.toast.error(res.error || `Git-Tag ${tag} konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Git-Tag konnte nicht erstellt werden.'));
    } finally {
      this.creatingTagOnly.set(false);
    }
  }

  async refineWithAI(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const layerId = this.layerId().trim();
    const query = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';

    this.refining.set(true);
    try {
      await firstValueFrom(
        this.http.post<{ job: unknown }>(
          `/api/releases/${encodeURIComponent(wsId)}/refine${query}`,
          {
            provider: this.state.activeProvider(),
            layerId: layerId || undefined,
          },
        ),
      );
      this.toast.success(
        'KI-Verfeinerung in Mission Control gestartet — Ergebnis erscheint im Live-Stream.',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Verfeinerung fehlgeschlagen.'));
    } finally {
      this.refining.set(false);
    }
  }

  async runPreflight(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.runningPreflight.set(true);
    this.preflightError.set('');
    try {
      const res = await this.syncApi.runReleasePreflight(wsId, {
        layerId: this.layerId() || undefined,
        targetRef: this.targetRef().trim() || undefined,
        tag: this.tagName().trim() || undefined,
      });
      if (wsId !== this.workspaceId()) return;
      this.preflightResult.set(res);
      this.toast.success('Release-Preflight abgeschlossen.');
    } catch (err: unknown) {
      const msg = extractError(err, 'Preflight-Prüfung fehlgeschlagen.');
      this.preflightError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningPreflight.set(false);
    }
  }

  async launchAIPlan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.launchingAIPlan.set(true);
    try {
      const res = await this.syncApi.launchAIReleasePlan(wsId, {
        layerId: this.layerId() || undefined,
        targetTag: this.tagName().trim() || undefined,
        provider: this.state.activeProvider(),
      });
      this.aiPlanResult.set(res);
      this.toast.success('KI-Release-Planer gestartet — Status erscheint in Mission Control.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Release-Planer konnte nicht gestartet werden.'));
    } finally {
      this.launchingAIPlan.set(false);
    }
  }

  preflightCheckStatus(check: ReleasePreflightCheck): ZBadgeStatus {
    const s = (check.status || '').toLowerCase();
    if (s === 'pass' || s === 'ok' || s === 'success') return 'success';
    if (s === 'warn' || s === 'warning') return 'warning';
    if (s === 'fail' || s === 'failed' || s === 'error') return 'danger';
    return 'neutral';
  }

  preflightVerdictStatus(verdict: string): ZBadgeStatus {
    const v = (verdict || '').toUpperCase();
    if (v === 'READY' || v === 'PASS' || v === 'OK') return 'success';
    if (v === 'WARN' || v === 'WARNING') return 'warning';
    if (v === 'BLOCKED' || v === 'FAIL' || v === 'FAILED') return 'danger';
    return 'neutral';
  }

  async copyMarkdown(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.releaseBody());
      this.toast.success('Markdown in Zwischenablage kopiert.');
    } catch {
      this.toast.show('Kopieren nicht verfügbar.');
    }
  }

  toggleChecklistItem(index: number, checked: boolean): void {
    this.checklist.update((items) =>
      items.map((item, idx) => (idx === index ? { ...item, done: checked } : item)),
    );
  }

  async saveChecklist(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const layerId = this.layerId().trim();
    const query = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';

    this.savingChecklist.set(true);
    try {
      const res = await firstValueFrom(
        this.http.put<{ checklist?: ChecklistItem[] }>(
          `/api/releases/${encodeURIComponent(wsId)}/checklist${query}`,
          {
            layerId: layerId || undefined,
            checklist: this.checklist(),
          },
        ),
      );
      if (res.checklist) {
        this.checklist.set(res.checklist.map((item) => ({ ...item })));
      }
      this.toast.success('Release-Checkliste gespeichert.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Checkliste konnte nicht gespeichert werden.'));
    } finally {
      this.savingChecklist.set(false);
    }
  }

  isTagPublishedRemotely(tag: string): boolean {
    return this.remoteReleaseTagSet().has(tag);
  }

  hasLocalTag(tag: string): boolean {
    return this.localTagSet().has(tag);
  }

  providerLabel(provider: ForgeProvider): string {
    return provider === 'github' ? 'GitHub' : 'GitLab';
  }

  providerBadgeStatus(provider: ForgeProvider): ZBadgeStatus {
    return provider === 'github' ? 'neutral' : 'warning';
  }

  stepBadgeStatus(step: ReleaseStepStatus): ZBadgeStatus {
    switch (step.status) {
      case 'ok':
        return 'success';
      case 'failed':
        return 'danger';
      default:
        return 'neutral';
    }
  }

  stepStatusLabel(status: string): string {
    switch (status) {
      case 'ok':
        return 'Erfolgreich';
      case 'skipped':
        return 'Übersprungen';
      case 'failed':
        return 'Fehlgeschlagen';
      default:
        return status || 'Unbekannt';
    }
  }

  stepLabel(step: string): string {
    switch (step) {
      case 'changelog':
        return 'CHANGELOG.md aktualisieren';
      case 'commit':
        return 'CHANGELOG.md committen';
      case 'push_branch':
        return 'Branch zum Remote pushen';
      case 'create_tag':
        return 'Annotierten Git-Tag erstellen';
      case 'push_tag':
        return 'Git-Tag zum Remote pushen';
      case 'forge_release':
        return 'GitHub / GitLab Release';
      default:
        return step;
    }
  }

  authLabel(authUsed: string): string {
    switch (authUsed) {
      case 'pat-https':
        return 'PAT (HTTPS)';
      case 'pat-https-override':
        return 'PAT (HTTPS Override)';
      case 'ssh':
        return 'SSH';
      case 'anonymous':
        return 'Anonym';
      default:
        return authUsed;
    }
  }

  hostFromUrl(url?: string): string {
    if (!url) return '';
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  }

  shortSha(sha: string): string {
    const trimmed = (sha || '').trim();
    return trimmed.length > 7 ? trimmed.slice(0, 7) : trimmed;
  }

  truncate(text: string, maxLen: number): string {
    const trimmed = text.trim();
    if (trimmed.length <= maxLen) return trimmed;
    return `${trimmed.slice(0, maxLen).trimEnd()}…`;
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

  private buildReleaseTitle(
    workspaceName?: string,
    repoName?: string,
    version?: string,
  ): string {
    const layerName = this.activeLayerConfig()?.name || '';
    const base = (repoName || layerName || workspaceName || '').trim();
    const ver = (version || '').trim();
    if (base && ver) return `${base} ${ver}`;
    return ver || base;
  }

  private looksLikePrerelease(tag: string): boolean {
    return /-(alpha|beta|rc|pre|next|dev)/i.test(tag);
  }

  private extractPublishResult(err: unknown): PublishReleaseResult | null {
    const body = (err as { error?: unknown })?.error as Partial<PublishReleaseResult> | undefined;
    if (body && typeof body === 'object' && Array.isArray(body.steps)) {
      return body as PublishReleaseResult;
    }
    return null;
  }

}
