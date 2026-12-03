import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZStepper,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { DetectedSolutionGroup, DirEntry, FSBrowseResult, LayerConfig } from '../../core/models';

interface DraftSolutionRepo {
  id: string;
  name: string;
  path: string;
  role: 'backend' | 'frontend' | 'daemon' | 'worker' | 'ui-lib' | 'service';
  provider: string;
  postHook: string;
  hasClaudeDir: boolean;
  techStack: string[];
}

interface SessionTemplate {
  id: string;
  label: string;
  mode: 'chat' | 'round' | 'verifier';
  description: string;
  prompt: string;
}

interface WizardStackChip {
  id: string;
  label: string;
}

interface ProvisionStep {
  id: string;
  label: string;
  status: 'pending' | 'running' | 'done' | 'skipped';
  detail?: string;
}

const WIZARD_STACK_CHIPS: readonly WizardStackChip[] = [
  { id: 'angular', label: 'Angular' },
  { id: 'angular-zenit-ui', label: 'Angular + zenit-ui' },
  { id: 'react', label: 'React' },
  { id: 'nextjs', label: 'Next.js' },
  { id: 'vue', label: 'Vue' },
  { id: 'go', label: 'Go' },
  { id: 'node', label: 'Node/TS' },
  { id: 'python', label: 'Python' },
  { id: 'rust', label: 'Rust' },
];

@Component({
  selector: 'app-project-wizard',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZDisclosure,
    ZField,
    ZInput,
    ZSegment,
    ZSelect,
    ZStepper,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .wiz-chip-group {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }

    .wiz-chip {
      display: inline-flex;
      align-items: center;
      gap: var(--space-1);
      padding: var(--space-1) var(--space-3);
      min-height: var(--control-sm);
      border: 1px solid var(--border);
      border-radius: var(--radius-full);
      background: var(--surface-raised);
      color: var(--text-muted);
      font-family: var(--font-body);
      font-weight: 500;
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease;
    }

    .wiz-chip:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
      color: var(--text);
    }

    .wiz-chip--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
      color: var(--text);
    }

    .wiz-check-row--disabled {
      opacity: 0.65;
    }

    .wiz-express-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    }

    .wiz-express-card {
      display: grid;
      gap: var(--space-3);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
      align-content: space-between;
    }

    .wiz-topo-grid {
      display: grid;
      gap: var(--space-3);
      grid-template-columns: minmax(0, 1fr);
    }

    @media (min-width: 780px) {
      .wiz-topo-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
      }
    }

    .wiz-topo-card {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      text-align: left;
      color: var(--text);
      cursor: pointer;
      transition: background-color 120ms ease, border-color 120ms ease;
    }

    .wiz-topo-card:hover {
      background: var(--surface-hover);
      border-color: var(--border-control);
    }

    .wiz-topo-card--active {
      background: var(--accent-subtle);
      border-color: var(--accent);
    }

    .wiz-express-summary {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
      padding: var(--space-3);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }

    .wiz-progress-panel {
      display: grid;
      gap: var(--space-2);
      padding: var(--space-4);
      background: var(--surface-raised);
      border: 1px solid var(--border);
      border-left: 3px solid var(--accent);
      border-radius: var(--radius-md);
    }

    .wiz-progress-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-2) var(--space-3);
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }
  `,
  template: `
    <z-page-header
      title="Projekt schnell einrichten"
      sub="1-Klick-Express-Setup für Multi-Repo-Projekte (Steuerer-Hub) &amp; Einzel-Repos — inkl. .agent/, CodeGraph, Auto-MCP &amp; Spezialisten"
    >
      <button zBtn="secondary" size="sm" type="button" [loading]="scanningRepos()" (click)="scanRepos()">
        <z-icon name="refresh" size="sm" />
        Lokale Repos neu scannen
      </button>
    </z-page-header>

    @if (submitting() && provisioningSteps().length > 0) {
      <section class="wiz-progress-panel" role="status" aria-live="polite">
        <div class="ops-pipe-node__head">
          <div class="z-cluster">
            <z-badge status="info" [dot]="true">EINRICHTUNG LÄUFT</z-badge>
            <span class="title-sm">{{ projectName || 'Projekt' }} wird automatisch vorbereitet…</span>
          </div>
          <span class="caption z-muted">Parallele Provisionierung (Graph + MCP gleichzeitig)</span>
        </div>
        @for (ps of provisioningSteps(); track ps.id) {
          <div class="wiz-progress-row">
            <div class="z-cluster">
              <z-badge
                [status]="ps.status === 'done' ? 'success' : ps.status === 'running' ? 'info' : 'neutral'"
                [dot]="ps.status === 'running'"
              >
                {{ ps.status === 'done' ? 'Fertig' : ps.status === 'running' ? 'Aktiv' : ps.status === 'skipped' ? 'Übersprungen' : 'Wartet' }}
              </z-badge>
              <span class="body-sm">{{ ps.label }}</span>
            </div>
            @if (ps.detail) {
              <span class="caption z-mono z-muted">{{ ps.detail }}</span>
            }
          </div>
        }
      </section>
    }

    <z-stepper [steps]="steps" [current]="step()" />

    <!-- STEP 0: 1-Click Express Discovery + Repo Selection -->
    @if (step() === 0) {
      <div class="z-stack">
        <!-- 1-Click Express Multi-Repo Groups (auto-clustered by shared parent folder) -->
        @if (solutionGroups().length > 0) {
          <z-panel title="1-Klick-Express-Setup: Erkannte Multi-Repo-Ordner">
            <span class="caption z-muted" zPanelActions>
              Automatisch nach gemeinsamen Elternordnern gruppiert
            </span>
            <div class="wiz-express-grid">
              @for (grp of solutionGroups(); track grp.parentPath) {
                <article class="wiz-express-card">
                  <div class="z-stack" style="gap: var(--space-2);">
                    <div class="ops-pipe-node__head">
                      <div class="z-cluster">
                        <span class="title-sm">{{ grp.name }}</span>
                        <z-badge status="info">{{ grp.repos.length }} Repos</z-badge>
                      </div>
                      @if (grp.alreadyRegistered) {
                        <z-badge status="success">Bereits aktiv</z-badge>
                      } @else {
                        <z-badge status="warning">Steuerer-Hub bereit</z-badge>
                      }
                    </div>
                    <span class="caption z-mono z-subtle">{{ grp.parentPath }}</span>
                    <div class="z-cluster">
                      @for (r of grp.repos; track r.path) {
                        <z-badge status="neutral">
                          {{ r.name }} · {{ r.suggestedRole || 'repo' }}
                        </z-badge>
                      }
                    </div>
                  </div>
                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="submitting()"
                      (click)="quickSetupSolutionGroup(grp)"
                    >
                      <z-icon name="bolt" size="sm" />
                      Sofort einrichten (Steuerer-Hub)
                    </button>
                    <button
                      zBtn="secondary"
                      size="sm"
                      type="button"
                      [disabled]="submitting()"
                      (click)="loadSolutionGroupIntoWizard(grp)"
                    >
                      Anpassen
                    </button>
                  </div>
                </article>
              }
            </div>
          </z-panel>
        }

        <div class="z-cluster">
          <z-segment
            [options]="modeOptions"
            [value]="wizardMode()"
            (valueChange)="wizardMode.set($event)"
            ariaLabel="Projekt-Modus wählen"
          />
          <span class="caption z-muted">
            @if (wizardMode() === 'solution') {
              Multi-Repo mit zentralem Read-Only-Steuerer (Hub-and-Spoke) oder direkter Kette.
            } @else {
              Einzelnes Git-Repository in wenigen Sekunden startklar machen.
            }
          </span>
        </div>

        @if (state.workspaces().length > 0) {
          <z-panel title="Schnellstart: Session für bestehendes Projekt">
            <div class="ops-repo-grid">
              @for (ws of state.workspaces(); track ws.id) {
                <button
                  type="button"
                  class="ops-repo-card"
                  (click)="pickExistingWorkspace(ws.id)"
                >
                  <div class="ops-pipe-node__head">
                    <span class="title-sm">{{ ws.name }}</span>
                    @if ((ws.layers?.length ?? 0) > 1) {
                      <z-badge status="info">{{ ws.layers!.length }} Ebenen</z-badge>
                    } @else {
                      <z-badge status="neutral">Bereits eingerichtet</z-badge>
                    }
                  </div>
                  <span class="caption z-mono z-subtle">{{ ws.path }}</span>
                </button>
              }
            </div>
          </z-panel>
        }

        <!-- Selected Multi-Repo Cart -->
        @if (wizardMode() === 'solution' && solutionRepos().length > 0) {
          <z-panel [title]="'Ausgewählte Repos für dieses Projekt (' + solutionRepos().length + ')'">
            <div class="z-cluster" zPanelActions>
              <button
                zBtn="primary"
                size="sm"
                type="button"
                [loading]="submitting()"
                (click)="expressFinishCurrentCart()"
              >
                <z-icon name="bolt" size="sm" />
                Sofort als Steuerer-Hub einrichten
              </button>
              <button zBtn="secondary" size="sm" type="button" (click)="proceedToIntegration()">
                Topologie &amp; Optionen anpassen
                <z-icon name="arrow_forward" size="sm" />
              </button>
            </div>
            <div class="ops-check-list">
              @for (repo of solutionRepos(); track repo.path; let idx = $index) {
                <div class="ops-check-row">
                  <div class="z-stack" style="gap: var(--space-1); flex: 1; min-width: 0;">
                    <div class="z-cluster">
                      <span class="title-sm">{{ repo.name }}</span>
                      <span class="caption z-mono z-subtle">{{ repo.path }}</span>
                    </div>
                  </div>

                  <div class="z-cluster">
                    <z-select size="sm">
                      <select
                        aria-label="Rolle"
                        [ngModel]="repo.role"
                        (ngModelChange)="updateRepoRole(idx, $event)"
                      >
                        <option value="backend">Backend (API / Control Plane)</option>
                        <option value="frontend">Frontend (Web-App)</option>
                        <option value="daemon">Daemon (zenitd / Node-Agent)</option>
                        <option value="worker">Worker (Background / Queue)</option>
                        <option value="ui-lib">UI-Library (zenit-ui, Freigabe)</option>
                        <option value="service">Service / Infra</option>
                      </select>
                    </z-select>

                    <z-select size="sm">
                      <select
                        aria-label="Agent-Provider"
                        [ngModel]="repo.provider"
                        (ngModelChange)="updateRepoProvider(idx, $event)"
                      >
                        @for (p of state.providers(); track p.id) {
                          <option [value]="p.id">{{ p.name }}</option>
                        }
                      </select>
                    </z-select>

                    <button zBtn="danger" size="sm" type="button" (click)="removeSolutionRepo(idx)">Entfernen</button>
                  </div>
                </div>
              }
            </div>
          </z-panel>
        }

        <z-panel title="Ordner-Browser (Pfad einfügen oder Unterordner öffnen)">
          <div class="z-cluster" zPanelActions>
            @if (browseResult()?.parentPath) {
              <button zBtn="secondary" size="sm" type="button" (click)="browse(browseResult()!.parentPath)">
                <z-icon name="arrow_upward" size="sm" />
                Ebene hoch
              </button>
            }
            @if (wizardMode() === 'solution' && browsedGitRepos().length >= 2) {
              <button
                zBtn="primary"
                size="sm"
                type="button"
                (click)="addAllBrowsedGitRepos()"
              >
                <z-icon name="playlist_add_check" size="sm" />
                + Alle {{ browsedGitRepos().length }} Git-Repos hier übernehmen
              </button>
            }
            @if (browseResult()?.current; as curr) {
              <button zBtn="secondary" size="sm" type="button" (click)="onPickDirEntry(curr)">
                {{ wizardMode() === 'solution' ? '+ Diesen Ordner hinzufügen' : 'Diesen Ordner wählen' }}
              </button>
            }
          </div>

          <div class="z-stack">
            <div class="ops-inline-input">
              <input
                zInput
                [mono]="true"
                [(ngModel)]="manualPath"
                name="manualPath"
                placeholder="Pfad einfügen (z. B. /home/kianh/Hosting) und Enter drücken..."
                (keyup.enter)="browse(manualPath)"
              />
              <button zBtn="secondary" size="sm" type="button" (click)="browse(manualPath)">Öffnen</button>
            </div>

            @if (browseResult(); as br) {
              <div class="caption z-mono z-muted">Aktuell: {{ br.currentPath }}</div>
              <div class="ops-repo-grid">
                @for (dir of br.directories; track dir.path) {
                  <div class="ops-repo-card" [class.ops-repo-card--selected]="isPathSelected(dir.path)">
                    <div class="ops-pipe-node__head">
                      <span class="title-sm">{{ dir.name }}</span>
                      <div class="z-cluster">
                        @if (dir.isGitRepo) {
                          <z-badge status="success">Git</z-badge>
                        }
                        @if (dir.isGitRepo && dir.suggestedRole) {
                          <z-badge status="info">{{ dir.suggestedRole }}</z-badge>
                        }
                      </div>
                    </div>
                    <div class="z-cluster">
                      @for (tech of dir.techStack; track tech) {
                        <z-badge status="neutral">{{ tech }}</z-badge>
                      }
                    </div>
                    <div class="z-cluster">
                      <button zBtn="ghost" size="sm" type="button" (click)="browse(dir.path)">Öffnen</button>
                      <button zBtn="secondary" size="sm" type="button" (click)="onPickDirEntry(dir)">
                        {{ isPathSelected(dir.path) ? 'Entfernen' : wizardMode() === 'solution' ? '+ Hinzufügen' : 'Auswählen' }}
                      </button>
                    </div>
                  </div>
                }
              </div>
            }
          </div>
        </z-panel>

        <z-panel [title]="'Alle gefundenen Git-Repositories (' + filteredScannedRepos().length + ')'">
          <div class="z-cluster" zPanelActions>
            <input
              zInput
              size="sm"
              name="repoFilter"
              aria-label="Repositories filtern"
              [ngModel]="repoFilter()"
              (ngModelChange)="repoFilter.set($event)"
              placeholder="Filtern nach Name, Pfad oder Rolle..."
            />
          </div>

          @if (filteredScannedRepos().length === 0) {
            <p class="body-sm z-muted" style="margin: 0;">
              {{ scanningRepos() ? 'Durchsuche lokale Projekt-Ordner…' : 'Keine passenden Git-Repos gefunden — nutze einfach den Ordner-Browser oben.' }}
            </p>
          } @else {
            <div class="ops-repo-grid">
              @for (repo of filteredScannedRepos(); track repo.path) {
                <button
                  type="button"
                  class="ops-repo-card"
                  [class.ops-repo-card--selected]="isPathSelected(repo.path)"
                  (click)="onPickDirEntry(repo)"
                >
                  <div class="ops-pipe-node__head">
                    <span class="title-sm">{{ repo.name }}</span>
                    @if (isPathSelected(repo.path)) {
                      <z-badge status="success" [dot]="true">Ausgewählt</z-badge>
                    } @else if (repo.suggestedRole) {
                      <z-badge status="info">{{ repo.suggestedRole }}</z-badge>
                    } @else {
                      <z-badge status="neutral">Git-Repo</z-badge>
                    }
                  </div>
                  <span class="caption z-mono z-subtle">{{ repo.path }}</span>
                  <div class="z-cluster">
                    @for (tech of repo.techStack; track tech) {
                      <z-badge status="neutral">{{ tech }}</z-badge>
                    }
                  </div>
                </button>
              }
            </div>
          }
        </z-panel>
      </div>
    }

    <!-- STEP 1: Streamlined Architecture & Express Options -->
    @if (step() === 1) {
      <div class="z-stack">
        <z-panel title="Schritt 2: Architektur &amp; Standard-Einstellungen">
          <div class="z-stack">
            <div class="ops-form-row">
              <z-field label="Projektname (z. B. Zenit-Hosting)" for="wiz-name">
                <input zInput id="wiz-name" name="projectName" [(ngModel)]="projectName" placeholder="Zenit-Hosting" />
              </z-field>
              <z-field label="Gruppe" for="wiz-group">
                <input zInput id="wiz-group" name="projectGroup" [(ngModel)]="projectGroup" placeholder="Produkte / Kunden" />
              </z-field>
              <z-field label="Standard AI-Provider" for="wiz-provider">
                <z-select>
                  <select id="wiz-provider" name="selectedProvider" [(ngModel)]="selectedProvider">
                    @for (p of state.providers(); track p.id) {
                      <option [value]="p.id">{{ p.name }} ({{ p.found ? 'verfügbar' : 'nicht im PATH' }})</option>
                    }
                  </select>
                </z-select>
              </z-field>
            </div>

            @if (wizardMode() === 'solution') {
              <div class="z-stack" style="gap: var(--space-2);">
                <div class="title-sm">Orchestrierungs-Topologie wählen</div>
                <div class="wiz-topo-grid">
                  <button
                    type="button"
                    class="wiz-topo-card"
                    [class.wiz-topo-card--active]="solutionTopology() === 'steuerer-hub'"
                    (click)="solutionTopology.set('steuerer-hub')"
                  >
                    <div class="ops-pipe-node__head">
                      <span class="title-sm">Steuerer-Hub (Hub-and-Spoke)</span>
                      <z-badge status="success">Empfohlen</z-badge>
                    </div>
                    <p class="body-sm z-muted" style="margin: 0;">
                      Ein zentraler <strong>Read-Only-Steuerer</strong> analysiert alle Repos, überspringt irrelevante Repos und verteilt gezielte Aufgaben parallel. Repos kommunizieren <strong>nie direkt untereinander</strong> — nur über den Steuerer.
                    </p>
                  </button>

                  <button
                    type="button"
                    class="wiz-topo-card"
                    [class.wiz-topo-card--active]="solutionTopology() === 'direct'"
                    (click)="solutionTopology.set('direct')"
                  >
                    <div class="ops-pipe-node__head">
                      <span class="title-sm">Direkte Kette (Backend → FE/Daemon)</span>
                      <z-badge status="neutral">Klassisch</z-badge>
                    </div>
                    <p class="body-sm z-muted" style="margin: 0;">
                      Startet im Backend und triggert nachgelagerte Repos direkt nach API-/Contract-Änderungen.
                    </p>
                  </button>
                </div>

                @if (solutionTopology() === 'steuerer-hub') {
                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox
                        [(checked)]="allowFrontendToUILib"
                        ariaLabel="Ausnahme erlauben: Frontend darf UI-Library direkt anfragen"
                      />
                      <div>
                        <div class="title-sm">Direkte Ausnahme erlauben: Frontend ↔ UI-Library (zenit-ui)</div>
                        <div class="caption z-muted">
                          Alle anderen Repos bleiben strikt über den Steuerer isoliert; die UI-Library bleibt per Freigabe geschützt.
                        </div>
                      </div>
                    </div>
                    <z-badge status="info">Hub-Isolation</z-badge>
                  </div>
                } @else {
                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox [(checked)]="triggerOnlyOnAPI" ariaLabel="Downstream nur bei echten API-Änderungen triggern" />
                      <div>
                        <div class="title-sm">Smart-Trigger: Nachgelagerte Repos nur bei API-/Contract-Änderung starten</div>
                        <div class="caption z-muted">
                          Spart Tokens bei internen Backend-Refaktorings ohne API-Änderung.
                        </div>
                      </div>
                    </div>
                    <z-badge status="info">API-Diff</z-badge>
                  </div>
                }
              </div>

              <div class="z-stack" style="gap: var(--space-2);">
                <div class="title-sm">Vorschau der automatisch verdrahteten Ebenen ({{ computedSolutionLayers().length }})</div>
                <div class="ops-pipe-chain">
                  @for (l of computedSolutionLayers(); track l.id; let last = $last) {
                    <div class="ops-pipe-step">
                      <article class="ops-pipe-node">
                        <div class="ops-pipe-node__head">
                          <span class="title-sm">{{ l.name }}</span>
                          <z-badge [status]="l.role === 'orchestrator' ? 'warning' : 'info'">
                            {{ l.role === 'orchestrator' ? 'Hub / Steuerer' : (l.role || 'repo') }}
                          </z-badge>
                        </div>
                        <span class="caption z-mono z-subtle">{{ l.path }}</span>
                        <div class="z-cluster caption z-mono">
                          <z-badge status="neutral">{{ l.provider || selectedProvider }}{{ l.model ? ' · ' + l.model : '' }}</z-badge>
                          @if (l.access === 'read-only') {
                            <z-badge status="info">Read-Only</z-badge>
                          }
                          @if (l.useWorktree) {
                            <z-badge status="success">Worktree</z-badge>
                          }
                          @if (l.requireApproval) {
                            <z-badge status="warning">Freigabe</z-badge>
                          }
                        </div>
                        <div class="caption z-mono z-muted">
                          @if (l.triggers.length > 0) {
                            <div>→ Verteilt an: {{ l.triggers.join(', ') }}</div>
                          }
                          @if (l.canRequest.length > 0) {
                            <div>↔ Darf anfragen: {{ l.canRequest.join(', ') }}</div>
                          }
                        </div>
                      </article>
                      @if (!last) {
                        <span class="ops-pipe-connector" aria-hidden="true">→</span>
                      }
                    </div>
                  }
                </div>
              </div>
            }

            <!-- Express Defaults Summary + Collapsible Advanced Options -->
            <div class="wiz-express-summary">
              <z-badge status="success" [dot]="true">Automatisch inklusive</z-badge>
              <span class="caption">
                @if (runHarness) { <span>.agent/ Harness · </span> }
                @if (useWorktrees && wizardMode() === 'solution') { <span>Isolierte Worktrees · </span> }
                @if (autoOptimizeRepos) { <span>CodeGraph &amp; AI-Readiness · </span> }
                @if (autoProvisionAIEnv) { <span>Auto-MCP ({{ autoTargetClientLabels() }}) · </span> }
                @if (installRecommendedSubagents) { <span>Empfohlene Spezialisten-Subagents</span> }
              </span>
            </div>

            <z-disclosure
              title="Erweiterte Setup-, Stack- &amp; KI-Optionen anpassen"
              summary="Harness, Worktrees, MCP-Provisionierung, Stack-Chips &amp; KI-Architekt"
              [open]="advancedOpen()"
              (openChange)="advancedOpen.set($event)"
            >
              <div class="z-stack" style="padding-top: var(--space-3);">
                <div class="ops-check-list">
                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox [(checked)]="runHarness" ariaLabel="1-Klick Harness in allen Repos anlegen" />
                      <div>
                        <div class="title-sm">1-Klick Harness (.agent/, AGENTS.md, HANDOFF.md, CONTRACTS.md)</div>
                        <div class="caption z-muted">Nicht-destruktive Standard-Dateien in allen beteiligten Repos anlegen.</div>
                      </div>
                    </div>
                    <z-badge status="success">.agent/</z-badge>
                  </div>

                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox [(checked)]="autoOptimizeRepos" ariaLabel="Code Knowledge Graph und AI-Readiness einrichten" />
                      <div>
                        <div class="title-sm">Code Knowledge Graph &amp; AI-Readiness (.zenit-graph/, .agentignore)</div>
                        <div class="caption z-muted">Baut den Graph direkt parallel beim Einrichten auf.</div>
                      </div>
                    </div>
                    <z-badge status="info">Graph</z-badge>
                  </div>

                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox [(checked)]="installRecommendedSubagents" ariaLabel="Empfohlene Spezialisten-Subagents installieren" />
                      <div>
                        <div class="title-sm">Empfohlene Spezialisten-Subagents automatisch installieren</div>
                        <div class="caption z-muted">Installiert Security-Auditor, Code-Quality, API-Architekt &amp; Co. nach .agent/agents/.</div>
                      </div>
                    </div>
                    <z-badge status="info">Subagents</z-badge>
                  </div>

                  @if (wizardMode() === 'solution') {
                    <div class="ops-check-row">
                      <div class="z-cluster">
                        <z-checkbox [(checked)]="useWorktrees" ariaLabel="Isolierte git worktrees pro Agent aktivieren" />
                        <div>
                          <div class="title-sm">Isolierte git worktrees + echte Parallelität pro Repo</div>
                          <div class="caption z-muted">Dein lokaler Editor bleibt sauber während mehrere Agenten parallel arbeiten.</div>
                        </div>
                      </div>
                      <z-badge status="success">Worktrees</z-badge>
                    </div>
                  }

                  <div class="ops-check-row">
                    <div class="z-cluster">
                      <z-checkbox [(checked)]="autoProvisionAIEnv" ariaLabel="MCP-Server und Stack-Regeln automatisch einrichten" />
                      <div>
                        <div class="title-sm">MCP-Server, Stack-Regeln &amp; Memory automatisch einrichten</div>
                        <div class="caption z-muted">Konfiguriert .agent/, Cursor und automatisch alle erkannten lokalen AI-CLIs ({{ autoTargetClientLabels() }}).</div>
                      </div>
                    </div>
                    <z-badge status="success">Auto-MCP</z-badge>
                  </div>

                  <div class="ops-check-row" [class.wiz-check-row--disabled]="!autoProvisionAIEnv">
                    <div class="z-cluster">
                      <z-checkbox
                        [(checked)]="launchAIArchitect"
                        [disabled]="!autoProvisionAIEnv"
                        ariaLabel="Zusätzlich autonomen KI-Architekt starten"
                      />
                      <div>
                        <div class="title-sm">Zusätzlich autonomen KI-Architekt (<span class="z-mono">env-architect</span>) starten</div>
                        <div class="caption z-muted">Verfeinert CONTRACTS.md und Stack-Regeln per Hintergrund-Agent.</div>
                      </div>
                    </div>
                    <z-badge status="neutral">Optional</z-badge>
                  </div>
                </div>

                <div class="z-stack" style="gap: var(--space-2);">
                  <div class="ops-pipe-node__head">
                    <span class="caption z-muted">Optional Projekt-Stack markieren (leer = Auto-Erkennung):</span>
                    @if (selectedWizardStacks().length > 0) {
                      <button zBtn="ghost" size="sm" type="button" (click)="clearWizardStacks()">Zurücksetzen</button>
                    }
                  </div>
                  <div class="wiz-chip-group" role="group" aria-label="Projekt-Stack auswählen">
                    @for (chip of wizardStackChips; track chip.id) {
                      <button
                        type="button"
                        class="wiz-chip body-sm"
                        [class.wiz-chip--active]="isWizardStackSelected(chip.id)"
                        [attr.aria-pressed]="isWizardStackSelected(chip.id)"
                        (click)="toggleWizardStack(chip.id)"
                      >
                        @if (isWizardStackSelected(chip.id)) {
                          <z-icon name="check" size="sm" />
                        }
                        <span>{{ chip.label }}</span>
                      </button>
                    }
                  </div>
                </div>

                <z-field label="Projekt-Hinweis (optional)" for="wiz-project-hint">
                  <input
                    zInput
                    id="wiz-project-hint"
                    name="projectHint"
                    [(ngModel)]="projectHint"
                    placeholder="z. B. Angular 22 Frontend + Go REST API + zenitd Daemon — leer lassen für Auto-Erkennung"
                  />
                </z-field>
              </div>
            </z-disclosure>

            <div class="z-cluster">
              <button zBtn="secondary" type="button" (click)="step.set(0)">
                <z-icon name="arrow_back" size="sm" />
                Zurück
              </button>
              <button zBtn="primary" type="button" [loading]="submitting()" (click)="finishAndStart('none')">
                <z-icon name="bolt" size="sm" />
                Jetzt komplett einrichten
              </button>
              <button zBtn="secondary" type="button" [disabled]="submitting()" (click)="step.set(2)">
                Weiter: Direkt ersten Auftrag starten
                <z-icon name="arrow_forward" size="sm" />
              </button>
            </div>
          </div>
        </z-panel>
      </div>
    }

    <!-- STEP 2: Start First Session or Steuerer-Hub Pipeline -->
    @if (step() === 2) {
      <div class="z-stack">
        @if (!hasAnyAvailableProvider()) {
          <z-alert status="warning" title="Hinweis: Noch keine AI-CLI im PATH erkannt">
            Du kannst das Projekt trotzdem vollständig einrichten und später unter „Provider &amp; Setup“ eine CLI hinzufügen.
          </z-alert>
        }

        <z-panel title="Schritt 3: Ersten Auftrag starten (optional)">
          <div class="z-stack">
            <div class="ops-repo-grid">
              @for (tpl of templates; track tpl.id) {
                <button
                  type="button"
                  class="ops-repo-card"
                  [class.ops-repo-card--selected]="selectedTemplateId === tpl.id"
                  (click)="pickTemplate(tpl)"
                >
                  <div class="ops-pipe-node__head">
                    <span class="title-sm">{{ tpl.label }}</span>
                    <z-badge status="info">{{ tpl.mode }}</z-badge>
                  </div>
                  <span class="caption z-muted">{{ tpl.description }}</span>
                </button>
              }
            </div>

            <z-field
              label="Auftrag / Feature-Ticket (leer lassen, um Projekt nur einzurichten)"
              for="wiz-prompt"
            >
              <textarea
                zInput
                id="wiz-prompt"
                name="sessionPrompt"
                rows="3"
                [(ngModel)]="sessionPrompt"
                placeholder="z. B. Überprüfe die zenitd Integration über Backend, Daemon und Frontend"
              ></textarea>
            </z-field>

            <div class="z-cluster">
              @if (!existingWorkspaceId) {
                <button zBtn="secondary" type="button" (click)="step.set(1)">
                  <z-icon name="arrow_back" size="sm" />
                  Zurück
                </button>
              } @else {
                <button zBtn="secondary" type="button" (click)="existingWorkspaceId = ''; step.set(0)">
                  <z-icon name="arrow_back" size="sm" />
                  Anderes Projekt wählen
                </button>
              }

              @if (wizardMode() === 'solution' && !existingWorkspaceId) {
                <button zBtn="primary" type="button" [loading]="submitting()" (click)="finishAndStart('pipeline')">
                  <z-icon name="hub" size="sm" />
                  {{ solutionTopology() === 'steuerer-hub' ? 'Einrichten & Steuerer-Hub starten' : 'Einrichten & Pipeline starten' }}
                </button>
                <button zBtn="secondary" type="button" [loading]="submitting()" (click)="finishAndStart('none')">
                  Nur Projekt einrichten
                </button>
              } @else {
                <button zBtn="primary" type="button" [loading]="submitting()" (click)="finishAndStart('chat')">
                  <z-icon name="rocket_launch" size="sm" />
                  {{ existingWorkspaceId ? 'Session jetzt starten' : 'Projekt einrichten & Session starten' }}
                </button>
                @if (!existingWorkspaceId) {
                  <button zBtn="secondary" type="button" [loading]="submitting()" (click)="finishAndStart('none')">
                    Nur Projekt einrichten
                  </button>
                }
              }
            </div>
          </div>
        </z-panel>
      </div>
    }
  `,
})
export class ProjectWizardComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly modeOptions: ZSegmentOption[] = [
    { value: 'solution', label: 'Multi-Repo Projekt (Steuerer-Hub / Pipeline)' },
    { value: 'single', label: 'Einzelnes Repository' },
  ];

  readonly wizardMode = signal<string>('solution');
  readonly solutionTopology = signal<'steuerer-hub' | 'direct'>('steuerer-hub');
  readonly steps = ['1. Repos wählen', '2. Topologie & Setup', '3. Starten'];
  readonly step = signal<number>(0);
  readonly scanningRepos = signal<boolean>(false);
  readonly scannedRepos = signal<DirEntry[]>([]);
  readonly solutionGroups = signal<DetectedSolutionGroup[]>([]);
  readonly repoFilter = signal<string>('');
  readonly browseResult = signal<FSBrowseResult | null>(null);
  readonly submitting = signal<boolean>(false);
  readonly advancedOpen = signal<boolean>(false);
  readonly provisioningSteps = signal<ProvisionStep[]>([]);

  readonly solutionRepos = signal<DraftSolutionRepo[]>([]);
  readonly wizardStackChips: readonly WizardStackChip[] = WIZARD_STACK_CHIPS;
  readonly selectedWizardStacks = signal<string[]>([]);

  manualPath = '';
  selectedSinglePath = '';
  existingWorkspaceId = '';
  projectName = '';
  projectGroup = 'Produkte';
  selectedProvider = 'antigravity';
  runHarness = true;
  autoOptimizeRepos = true;
  installRecommendedSubagents = true;
  useWorktrees = true;
  allowFrontendToUILib = true;
  triggerOnlyOnAPI = false;
  projectHint = '';
  autoProvisionAIEnv = true;
  launchAIArchitect = false;

  selectedTemplateId = 'steuerer-check';
  sessionMode: 'chat' | 'round' | 'verifier' = 'chat';
  sessionPrompt =
    'Analysiere alle beteiligten Repos über den Steuerer, prüfe die API-Verbindungen & Integration und erstelle einen klaren Befund- bzw. Umsetzungsplan.';

  readonly templates: SessionTemplate[] = [
    {
      id: 'steuerer-check',
      label: 'Steuerer-Hub: Integration & Architektur prüfen',
      mode: 'chat',
      description: 'Der Steuerer prüft alle angebundenen Repos Read-Only und verteilt gezielte Prüf- oder Fix-Aufträge parallel.',
      prompt: 'Analysiere alle beteiligten Repos über den Steuerer, prüfe die API-Verbindungen & Integration und erstelle einen klaren Befund- bzw. Umsetzungsplan.',
    },
    {
      id: 'cross-repo',
      label: 'Cross-Repo API + Daemon + UI Feature',
      mode: 'chat',
      description: 'Zerlegt ein neues Feature über Backend, Frontend, Daemon & UI-Lib mit isolierten Worktrees.',
      prompt: 'Setze folgendes Cross-Repo-Feature sauber in Backend, Frontend, Daemon und bei Bedarf zenit-ui inkl. Tests um: ',
    },
    {
      id: 'round',
      label: 'Nächste Runde (HANDOFF.md)',
      mode: 'round',
      description: 'Bearbeitet den nächsten offenen Punkt aus HANDOFF.md sauber und aktualisiert den Handoff.',
      prompt: 'Lies HANDOFF.md und CONTRACTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md.',
    },
    {
      id: 'verifier',
      label: 'Verifier: Build & Tests prüfen',
      mode: 'verifier',
      description: 'Prüft Build, Test-Suite und git diff und liefert einen klaren PASS/FAIL-Bericht.',
      prompt: 'Prüfe Build, Test-Suite und git status/diff und liefere einen strukturierten PASS/FAIL-Bericht.',
    },
  ];

  readonly hasAnyAvailableProvider = computed(() => this.state.providers().some((p) => p.found));

  readonly browsedGitRepos = computed<DirEntry[]>(() => {
    const dirs = this.browseResult()?.directories ?? [];
    return dirs.filter((d) => d.isGitRepo);
  });

  readonly filteredScannedRepos = computed<DirEntry[]>(() => {
    const q = this.repoFilter().trim().toLowerCase();
    const list = this.scannedRepos();
    if (!q) return list;
    return list.filter(
      (r) =>
        r.name.toLowerCase().includes(q) ||
        r.path.toLowerCase().includes(q) ||
        (r.suggestedRole ?? '').toLowerCase().includes(q) ||
        r.techStack.some((t) => t.toLowerCase().includes(q)),
    );
  });

  /**
   * Automatically wires multi-repo layers in either:
   * 1. Steuerer-Hub (Hub-and-Spoke, default):
   *    - steuerer (read-only orchestrator at common parent dir) dispatches to all repos
   *    - all repos strictly isolated via steuerer, with optional exception frontend -> ui-lib
   * 2. Direct Pipeline:
   *    - backend triggers downstream repos directly
   */
  readonly computedSolutionLayers = computed<LayerConfig[]>(() => {
    const repos = this.solutionRepos();
    const useHub = this.solutionTopology() === 'steuerer-hub' && repos.length >= 2;
    const isAgy = (prov: string) => (prov || this.selectedProvider) === 'antigravity';

    const uiLibIds = repos.filter((r) => r.role === 'ui-lib').map((r) => r.id);
    const backendIds = repos.filter((r) => r.role === 'backend').map((r) => r.id);
    const downstreamIds = repos
      .filter((r) => r.role === 'frontend' || r.role === 'daemon' || r.role === 'worker' || r.role === 'service')
      .map((r) => r.id);

    if (useHub) {
      const hubPath = this.computeCommonParent(repos.map((r) => r.path)) || repos[0]?.path || '.';
      const allSpokeIds = repos.map((r) => r.id);
      const hubProvider = this.selectedProvider;
      const hubLayer: LayerConfig = {
        id: 'steuerer',
        name: 'Zenit Steuerer (Hub)',
        role: 'orchestrator',
        agentProfile: 'architect',
        access: 'read-only',
        rolePrompt:
          'Du bist der zentrale Steuerer (Hub-Orchestrator). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle Repos und verteilst fokussierte Teilaufträge als JSON-Plan (irrelevante Repos mit skip=true markieren). Die Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme sofern erlaubt: frontend ↔ ui-lib) — jede andere Cross-Repo-Abstimmung vermittelst ausschließlich du.',
        path: hubPath,
        provider: hubProvider,
        model: isAgy(hubProvider) ? 'gemini-4-neon' : '',
        effort: isAgy(hubProvider) ? 'high' : '',
        retryModel: isAgy(hubProvider) ? 'gemini-4-neon-xhigh' : '',
        postHook: '',
        contractFile: '',
        watchPatterns: [],
        triggerOnlyOnContractChange: false,
        useWorktree: false,
        triggers: allSpokeIds,
        canRequest: allSpokeIds,
        requireApproval: false,
        autoBranchPrefix: '',
        maxHops: 6,
      };

      const spokeLayers: LayerConfig[] = repos.map((r) => {
        const prov = r.provider || this.selectedProvider;
        const agy = isAgy(prov);
        const isPlanner = r.role === 'backend' || r.role === 'ui-lib';
        const canReq =
          r.role === 'frontend' && this.allowFrontendToUILib && uiLibIds.length > 0
            ? [...uiLibIds, 'steuerer']
            : ['steuerer'];

        return {
          id: r.id,
          name: r.name,
          role: r.role,
          access: 'worktree-write',
          rolePrompt: this.buildHubSpokeRolePrompt(r.role, uiLibIds),
          path: r.path,
          provider: prov,
          model: agy ? (isPlanner ? 'gemini-4-neon' : 'gemini-4-hydrogen') : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? (isPlanner ? 'gemini-4-neon-xhigh' : 'gemini-4-neon') : '',
          postHook: r.postHook || this.defaultHookForRole(r.role, r.techStack),
          contractFile: r.role === 'ui-lib' ? 'README.md' : 'CONTRACTS.md',
          watchPatterns: this.defaultWatchPatternsForRole(r.role),
          triggerOnlyOnContractChange: false,
          useWorktree: this.useWorktrees,
          triggers: [],
          canRequest: canReq,
          requireApproval: r.role === 'ui-lib',
          autoBranchPrefix: 'feat/agent-',
          maxHops: 6,
        };
      });

      return [hubLayer, ...spokeLayers];
    }

    return repos.map((r) => {
      const prov = r.provider || this.selectedProvider;
      const agy = isAgy(prov);
      if (r.role === 'backend') {
        return {
          id: r.id,
          name: r.name,
          role: 'backend',
          rolePrompt:
            'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, aktualisiere CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder UI-Lib-Code zu.',
          path: r.path,
          provider: prov,
          model: agy ? 'gemini-4-neon' : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? 'gemini-4-neon-xhigh' : '',
          postHook: r.postHook || this.defaultHookForRole('backend', r.techStack),
          contractFile: 'CONTRACTS.md',
          watchPatterns: this.defaultWatchPatternsForRole('backend'),
          triggerOnlyOnContractChange: this.triggerOnlyOnAPI,
          useWorktree: this.useWorktrees,
          triggers: [...downstreamIds],
          canRequest: [],
          requireApproval: false,
          autoBranchPrefix: 'feat/agent-',
          maxHops: 2,
        };
      }
      if (r.role === 'frontend') {
        return {
          id: r.id,
          name: r.name,
          role: 'frontend',
          rolePrompt:
            'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an die UI-Lib.',
          path: r.path,
          provider: prov,
          model: agy ? 'gemini-4-hydrogen' : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? 'gemini-4-neon' : '',
          postHook: r.postHook || 'npm run build',
          contractFile: 'CONTRACTS.md',
          watchPatterns: this.defaultWatchPatternsForRole('frontend'),
          useWorktree: this.useWorktrees,
          triggers: [],
          canRequest: [...uiLibIds, ...backendIds],
          requireApproval: false,
          autoBranchPrefix: 'feat/agent-',
          maxHops: 2,
        };
      }
      if (r.role === 'daemon') {
        return {
          id: r.id,
          name: r.name,
          role: 'daemon',
          rolePrompt:
            'Du bist der Node-Daemon-Agent. Synchronisiere Protokoll-, Event- und API-Änderungen aus dem Backend sauber, achte auf Ausfallsicherheit und Tests. Keine UI-Abhängigkeiten.',
          path: r.path,
          provider: prov,
          model: agy ? 'gemini-4-hydrogen' : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? 'gemini-4-neon' : '',
          postHook: r.postHook || this.defaultHookForRole('daemon', r.techStack),
          contractFile: 'CONTRACTS.md',
          watchPatterns: this.defaultWatchPatternsForRole('daemon'),
          useWorktree: this.useWorktrees,
          triggers: [],
          canRequest: [...backendIds],
          requireApproval: false,
          autoBranchPrefix: 'feat/agent-',
          maxHops: 2,
        };
      }
      if (r.role === 'worker') {
        return {
          id: r.id,
          name: r.name,
          role: 'worker',
          rolePrompt:
            'Du bist ein spezialisierter Background-Worker-Agent. Halte Jobs, Queues und Payload-Schemas synchron mit den Backend-Contracts und sichere Idempotenz sowie Fehlerbehandlung mit Tests ab.',
          path: r.path,
          provider: prov,
          model: agy ? 'gemini-4-hydrogen' : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? 'gemini-4-neon' : '',
          postHook: r.postHook || this.defaultHookForRole('worker', r.techStack),
          contractFile: 'CONTRACTS.md',
          useWorktree: this.useWorktrees,
          triggers: [],
          canRequest: [...backendIds],
          requireApproval: false,
          autoBranchPrefix: 'feat/agent-',
          maxHops: 2,
        };
      }
      if (r.role === 'ui-lib') {
        return {
          id: r.id,
          name: r.name,
          role: 'ui-lib',
          rolePrompt:
            'Du bist der Maintainer der Shared UI-Library. Setze angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Breaking Changes) auf dem Feature-Branch um und baue die Library grün.',
          path: r.path,
          provider: prov,
          model: agy ? 'gemini-4-neon' : '',
          effort: agy ? 'high' : '',
          retryModel: agy ? 'gemini-4-neon-xhigh' : '',
          postHook: r.postHook || 'npm run build:lib',
          contractFile: 'README.md',
          watchPatterns: this.defaultWatchPatternsForRole('ui-lib'),
          useWorktree: this.useWorktrees,
          triggers: [],
          canRequest: [],
          requireApproval: true,
          autoBranchPrefix: 'feat/agent-',
          maxHops: 2,
        };
      }
      return {
        id: r.id,
        name: r.name,
        role: 'service',
        rolePrompt: 'Du bist der Service-Agent für dieses Repository. Halte Schnittstellen konsistent zum Backend-Contract.',
        path: r.path,
        provider: prov,
        postHook: r.postHook || '',
        contractFile: 'CONTRACTS.md',
        useWorktree: this.useWorktrees,
        triggers: [],
        canRequest: [...backendIds],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    });
  });

  async ngOnInit(): Promise<void> {
    const provs = this.state.providers();
    const preferred =
      provs.find((p) => p.id === 'antigravity' && p.found) ??
      provs.find((p) => p.found);
    this.selectedProvider = preferred?.id ?? this.state.activeProvider() ?? 'antigravity';
    await Promise.all([this.scanRepos(), this.browse('')]);
  }

  async scanRepos(): Promise<void> {
    this.scanningRepos.set(true);
    try {
      const res = await this.api.scanLocalRepos();
      this.scannedRepos.set(res.repos ?? []);
      this.solutionGroups.set(res.solutionGroups ?? []);
    } catch {
      this.scannedRepos.set([]);
      this.solutionGroups.set([]);
    } finally {
      this.scanningRepos.set(false);
    }
  }

  async browse(path: string): Promise<void> {
    try {
      const res = await this.api.browseDirectory(path);
      this.browseResult.set(res);
      this.manualPath = res.currentPath;
    } catch {
      this.toast.error('Ordner konnte nicht geöffnet werden.');
    }
  }

  /**
   * 1-Click Express Setup for an auto-detected multi-repo folder (e.g. /home/kianh/Hosting).
   */
  async quickSetupSolutionGroup(grp: DetectedSolutionGroup): Promise<void> {
    this.loadSolutionReposFromEntries(grp.repos, grp.name);
    this.wizardMode.set('solution');
    this.solutionTopology.set('steuerer-hub');
    await this.finishAndStart('none', true);
  }

  loadSolutionGroupIntoWizard(grp: DetectedSolutionGroup): void {
    this.loadSolutionReposFromEntries(grp.repos, grp.name);
    this.wizardMode.set('solution');
    this.solutionTopology.set('steuerer-hub');
    this.step.set(1);
  }

  addAllBrowsedGitRepos(): void {
    const gitRepos = this.browsedGitRepos();
    if (gitRepos.length === 0) return;
    const folderName = this.browseResult()?.current?.name ?? '';
    this.loadSolutionReposFromEntries(gitRepos, folderName);
    this.toast.success(`${gitRepos.length} Git-Repos aus „${folderName || 'Ordner'}“ übernommen.`);
  }

  async expressFinishCurrentCart(): Promise<void> {
    if (this.solutionRepos().length === 0) {
      this.toast.error('Bitte mindestens ein Repository auswählen.');
      return;
    }
    if (!this.projectName.trim()) {
      this.projectName = this.guessSolutionName(this.solutionRepos()[0].name);
    }
    this.solutionTopology.set('steuerer-hub');
    await this.finishAndStart('none', true);
  }

  private loadSolutionReposFromEntries(entries: DirEntry[], suggestedName: string): void {
    this.existingWorkspaceId = '';
    const usedIds = new Set<string>();
    const drafts: DraftSolutionRepo[] = entries.map((entry) => {
      const role = this.guessRole(entry);
      const id = this.makeUniqueLayerId(entry.name, role, usedIds);
      usedIds.add(id);
      return {
        id,
        name: entry.name,
        path: entry.path,
        role,
        provider: this.selectedProvider,
        postHook: this.defaultHookForRole(role, entry.techStack),
        hasClaudeDir: entry.hasClaudeDir,
        techStack: entry.techStack,
      };
    });
    this.solutionRepos.set(drafts);
    if (suggestedName.trim()) {
      this.projectName = suggestedName.trim();
    } else if (!this.projectName.trim() && drafts.length > 0) {
      this.projectName = this.guessSolutionName(drafts[0].name);
    }
  }

  isPathSelected(path: string): boolean {
    if (this.wizardMode() === 'solution') {
      return this.solutionRepos().some((r) => r.path === path);
    }
    return this.selectedSinglePath === path;
  }

  onPickDirEntry(entry: DirEntry): void {
    this.existingWorkspaceId = '';
    if (this.wizardMode() === 'single') {
      this.selectedSinglePath = entry.path;
      this.projectName = entry.name;
      this.step.set(1);
      return;
    }

    if (this.solutionRepos().some((r) => r.path === entry.path)) {
      this.solutionRepos.update((list) => list.filter((r) => r.path !== entry.path));
      return;
    }

    const role = this.guessRole(entry);
    const existingIds = new Set(this.solutionRepos().map((r) => r.id));
    const baseId = this.makeUniqueLayerId(entry.name, role, existingIds);

    this.solutionRepos.update((list) => [
      ...list,
      {
        id: baseId,
        name: entry.name,
        path: entry.path,
        role,
        provider: this.selectedProvider,
        postHook: this.defaultHookForRole(role, entry.techStack),
        hasClaudeDir: entry.hasClaudeDir,
        techStack: entry.techStack,
      },
    ]);

    if (!this.projectName) {
      this.projectName = this.guessSolutionName(entry.name);
    }
  }

  proceedToIntegration(): void {
    if (this.solutionRepos().length === 0) {
      this.toast.error('Bitte mindestens ein Repository auswählen.');
      return;
    }
    if (!this.projectName.trim()) {
      this.projectName = this.guessSolutionName(this.solutionRepos()[0].name);
    }
    this.step.set(1);
  }

  updateRepoRole(idx: number, role: DraftSolutionRepo['role']): void {
    this.solutionRepos.update((list) =>
      list.map((item, i) => (i === idx ? { ...item, role } : item)),
    );
  }

  updateRepoProvider(idx: number, provider: string): void {
    this.solutionRepos.update((list) =>
      list.map((item, i) => (i === idx ? { ...item, provider } : item)),
    );
  }

  removeSolutionRepo(idx: number): void {
    this.solutionRepos.update((list) => list.filter((_, i) => i !== idx));
  }

  pickExistingWorkspace(wsId: string): void {
    this.existingWorkspaceId = wsId;
    const ws = this.state.workspaces().find((w) => w.id === wsId);
    if (ws) {
      this.projectName = ws.name;
      this.selectedSinglePath = ws.path;
      this.state.selectWorkspace(ws.id);
    }
    this.step.set(2);
  }

  pickTemplate(tpl: SessionTemplate): void {
    this.selectedTemplateId = tpl.id;
    this.sessionMode = tpl.mode;
    this.sessionPrompt = tpl.prompt;
  }

  isWizardStackSelected(stackId: string): boolean {
    return this.selectedWizardStacks().includes(stackId);
  }

  toggleWizardStack(stackId: string): void {
    this.selectedWizardStacks.update((current) =>
      current.includes(stackId)
        ? current.filter((id) => id !== stackId)
        : [...current, stackId],
    );
  }

  clearWizardStacks(): void {
    this.selectedWizardStacks.set([]);
  }

  private autoTargetClients(): string[] {
    const clients = ['agents', 'cursor'];
    for (const p of this.state.providers()) {
      if (!p.found) continue;
      if (p.id === 'antigravity' && !clients.includes('antigravity')) clients.push('antigravity');
      if (p.id === 'gemini-cli' && !clients.includes('gemini_cli')) clients.push('gemini_cli');
      if (p.id === 'codex' && !clients.includes('codex')) clients.push('codex');
    }
    return clients;
  }

  autoTargetClientLabels(): string {
    const map: Record<string, string> = {
      agents: '.agent/',
      cursor: 'Cursor',
      antigravity: 'Antigravity',
      gemini_cli: 'Gemini CLI',
      codex: 'Codex',
    };
    return this.autoTargetClients()
      .map((id) => map[id] ?? id)
      .join(', ');
  }

  private setStepState(id: string, status: ProvisionStep['status'], detail?: string): void {
    this.provisioningSteps.update((list) =>
      list.map((s) => (s.id === id ? { ...s, status, detail: detail ?? s.detail } : s)),
    );
  }

  async finishAndStart(action: 'none' | 'chat' | 'pipeline', redirectToPipelines = false): Promise<void> {
    this.submitting.set(true);
    const initialSteps: ProvisionStep[] = [
      { id: 'workspace', label: 'Workspace, Topologie & .agent/ Harness anlegen', status: 'running' },
      {
        id: 'graph',
        label: 'Code Knowledge Graph & AI-Readiness aufbauen',
        status: this.autoOptimizeRepos && !this.existingWorkspaceId ? 'pending' : 'skipped',
      },
      {
        id: 'mcp',
        label: `MCP-Server & Stack-Regeln einrichten (${this.autoTargetClientLabels()})`,
        status: this.autoProvisionAIEnv && !this.existingWorkspaceId ? 'pending' : 'skipped',
      },
    ];
    if (action !== 'none') {
      initialSteps.push({
        id: 'launch',
        label: action === 'pipeline' ? 'Multi-Repo Pipeline starten' : 'Erste Agent-Session starten',
        status: 'pending',
      });
    }
    this.provisioningSteps.set(initialSteps);

    try {
      let wsId = this.existingWorkspaceId;
      let optimizeSuffix = '';
      let envArchSuffix = '';
      let subagentSuffix = '';

      if (!wsId) {
        if (this.wizardMode() === 'solution') {
          const layers = this.computedSolutionLayers();
          if (layers.length === 0) {
            this.toast.error('Bitte mindestens ein Repository auswählen.');
            return;
          }
          const res = await this.api.createSolution({
            name: this.projectName.trim() || layers[0].name,
            group: this.projectGroup.trim() || 'Produkte',
            defaultProvider: this.selectedProvider,
            setupHarnessAll: this.runHarness,
            installRecommendedSubagents: this.installRecommendedSubagents,
            layers,
          });
          wsId = res.workspace.id;
          if ((res.installedSubagents ?? 0) > 0) {
            subagentSuffix = ` · ${res.installedSubagents} Subagents`;
          }
          this.setStepState('workspace', 'done', `${layers.length} Ebenen${subagentSuffix}`);
        } else {
          const existing = this.state.workspaces().find((w) => w.path === this.selectedSinglePath);
          if (existing) {
            wsId = existing.id;
          } else {
            const ws = await this.api.addWorkspace({
              name: this.projectName.trim(),
              path: this.selectedSinglePath.trim(),
              group: this.projectGroup.trim() || 'Core',
              defaultProvider: this.selectedProvider,
            });
            wsId = ws.id;
          }
          if (this.runHarness) {
            await this.api.setupHarness(wsId);
          }
          if (this.installRecommendedSubagents) {
            try {
              const subRes = await this.api.installSubagentTemplates(wsId, {
                templateIds: ['recommended'],
                overwrite: false,
              });
              if ((subRes.installed?.length ?? 0) > 0) {
                subagentSuffix = ` · ${subRes.installed.length} Subagents`;
              }
            } catch {
              // Non-blocking
            }
          }
          this.setStepState('workspace', 'done', `Bereit${subagentSuffix}`);
        }

        // Run CodeGraph/AI-Readiness optimization and Auto-MCP provisioning IN PARALLEL (2x faster!)
        const parallelTasks: Promise<void>[] = [];

        if (this.autoOptimizeRepos) {
          this.setStepState('graph', 'running');
          parallelTasks.push(
            this.api
              .optimizeWorkspaceAll(wsId, {
                rebuildGraph: true,
                installGitHook: false,
              })
              .then((report) => {
                const score = Math.round(report.averageScoreAfter);
                const grade = report.gradeAfter ? ` (${report.gradeAfter})` : '';
                optimizeSuffix = ` · Readiness ${score}/100${grade}`;
                this.setStepState('graph', 'done', `${score}/100${grade} · ${report.totalNodes} Knoten`);
              })
              .catch(() => {
                this.setStepState('graph', 'skipped', 'Übersprungen');
              }),
          );
        }

        if (this.autoProvisionAIEnv) {
          this.setStepState('mcp', 'running');
          const envPayload = {
            projectHint: this.projectHint.trim() || undefined,
            selectedStacks: this.selectedWizardStacks(),
            targetClients: this.autoTargetClients(),
            buildCodeGraph: !this.autoOptimizeRepos,
            seedMemory: true,
            applyPolicyPreset: true,
          };
          const envCall = this.launchAIArchitect
            ? this.api.launchAIEnvSetup(wsId, envPayload).then((res) => {
                const mcpCount = res.apply?.appliedMcps?.length ?? 0;
                envArchSuffix = ` · ${mcpCount} MCPs · KI-Architekt gestartet`;
                this.setStepState('mcp', 'done', `${mcpCount} MCP-Server + KI-Architekt`);
              })
            : this.api.applyEnvArch(wsId, envPayload).then((res) => {
                const mcpCount = res.appliedMcps?.length ?? 0;
                envArchSuffix = ` · ${mcpCount} MCPs`;
                this.setStepState('mcp', 'done', `${mcpCount} MCP-Server aktiv`);
              });
          parallelTasks.push(
            envCall.catch(() => {
              this.setStepState('mcp', 'skipped', 'Übersprungen');
            }),
          );
        }

        if (parallelTasks.length > 0) {
          await Promise.allSettled(parallelTasks);
        }

        await this.state.refreshWorkspaces();
        this.state.selectWorkspace(wsId);
      } else {
        this.setStepState('workspace', 'done', 'Vorhandener Workspace');
      }

      const summarySuffix = `${subagentSuffix}${optimizeSuffix}${envArchSuffix}`;

      if (action === 'pipeline' && this.sessionPrompt.trim()) {
        this.setStepState('launch', 'running');
        const layers = this.computedSolutionLayers();
        const start =
          layers.find((l) => l.role === 'orchestrator')?.id ??
          layers.find((l) => l.role === 'backend')?.id ??
          layers[0]?.id ??
          '';
        const runRes = await this.api.startPipeline(wsId, {
          startLayer: start,
          ticket: this.sessionPrompt.trim(),
          autoRetry: true,
          useWorktrees: this.useWorktrees,
        });
        this.state.upsertPipelineRun(runRes.run);
        this.setStepState('launch', 'done', `Start-Ebene: ${start}`);
        this.toast.success(`Projekt angelegt & Pipeline auf „${start}“ gestartet!${summarySuffix}`);
        await this.router.navigateByUrl('/pipelines');
        return;
      }

      if (action === 'chat' && this.sessionPrompt.trim()) {
        this.setStepState('launch', 'running');
        await this.api.runJob(wsId, {
          provider: this.selectedProvider,
          mode: this.sessionMode,
          prompt: this.sessionPrompt.trim(),
        });
        await this.state.refreshWorkspaces();
        this.setStepState('launch', 'done', 'Session aktiv');
        this.toast.success(`Session gestartet!${summarySuffix}`);
        await this.router.navigateByUrl('/mission-control');
        return;
      }

      this.toast.success(`Projekt blitzschnell eingerichtet!${summarySuffix}`);
      await this.router.navigateByUrl(
        redirectToPipelines || this.wizardMode() === 'solution' ? '/pipelines' : '/cockpit',
      );
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Einrichtung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.submitting.set(false);
    }
  }

  private buildHubSpokeRolePrompt(role: DraftSolutionRepo['role'], uiLibIds: string[]): string {
    switch (role) {
      case 'backend':
        return 'Du bist der isolierte Backend-API-Agent. Arbeite ausschließlich im Backend-Repo, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit anderen Repos — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.';
      case 'frontend':
        return this.allowFrontendToUILib && uiLibIds.length > 0
          ? `Du bist der Angular/Web-Frontend-Agent. Arbeite isoliert im Frontend-Repo. Einzige erlaubte direkte Repo-Kommunikation ist ${uiLibIds.join(', ')}; für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Steuerer (TARGET_LAYER: steuerer).`
          : 'Du bist der isolierte Frontend-Agent. Melde jeden Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.';
      case 'daemon':
        return 'Du bist der isolierte Node-Daemon-Agent (zenitd). Halte Host-/Container-Protokolle & Tests stabil. Kommuniziere NIEMALS direkt mit anderen Repos — melde Rückfragen ausschließlich an TARGET_LAYER: steuerer.';
      case 'ui-lib':
        return 'Du bist der Maintainer der Shared UI-Library. Implementiere Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder Overrides) und baue die Library grün. Nutze bei Rückfragen TARGET_LAYER: steuerer.';
      case 'worker':
        return 'Du bist ein isolierter Background-Worker-Agent. Halte Jobs, Queues und Tests sauber. Melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: steuerer.';
      default:
        return 'Du bist ein isolierter Service-Agent. Melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: steuerer.';
    }
  }

  private defaultHookForRole(role: DraftSolutionRepo['role'], techStack: string[]): string {
    if (role === 'ui-lib') return 'npm run build:lib';
    if (role === 'frontend') return 'npm run build';
    if (techStack.includes('Go')) return 'go test ./...';
    if (techStack.includes('Rust')) return 'cargo test';
    if (techStack.includes('Python')) return 'pytest';
    if (techStack.includes('Node.js') || techStack.includes('Angular')) return 'npm test';
    return role === 'backend' || role === 'daemon' ? 'go test ./...' : '';
  }

  private defaultWatchPatternsForRole(role: DraftSolutionRepo['role']): string[] {
    switch (role) {
      case 'backend':
        return ['api/', 'internal/server/', 'routes/', 'handlers/', 'dto/', 'proto/', 'openapi', 'swagger', 'CONTRACTS.md'];
      case 'frontend':
        return ['src/app/core/', 'CONTRACTS.md'];
      case 'daemon':
        return ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'];
      case 'ui-lib':
        return ['projects/zenit-ui/', 'src/', 'styles/', 'public-api', 'README.md'];
      default:
        return ['CONTRACTS.md'];
    }
  }

  private computeCommonParent(paths: string[]): string {
    const absPaths = paths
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
  }

  private guessRole(entry: DirEntry): DraftSolutionRepo['role'] {
    const suggested = (entry.suggestedRole ?? '').toLowerCase();
    if (
      suggested === 'backend' ||
      suggested === 'frontend' ||
      suggested === 'daemon' ||
      suggested === 'worker' ||
      suggested === 'ui-lib' ||
      suggested === 'service'
    ) {
      return suggested;
    }
    const n = entry.name.toLowerCase();
    const norm = n.replace(/[^a-z0-9]/g, '');
    if (n.includes('ui-lib') || n.includes('-ui') || norm.endsWith('ui') || n.includes('design') || n.includes('components')) {
      return 'ui-lib';
    }
    if (norm === 'zenitd' || n.includes('daemon') || n.includes('agent') || n.includes('wings')) {
      return 'daemon';
    }
    if (n.includes('worker') || n.includes('queue') || n.includes('job') || n.includes('cron') || n.includes('billing')) {
      return 'worker';
    }
    if (n.includes('front') || n.includes('web') || n.includes('panel') || entry.techStack.includes('Angular')) {
      return 'frontend';
    }
    if (n.includes('back') || n.includes('api') || n.includes('server') || entry.techStack.includes('Go') || entry.techStack.includes('Rust')) {
      return 'backend';
    }
    return 'service';
  }

  private makeUniqueLayerId(name: string, role: string, existing: Set<string>): string {
    if (role === 'daemon' && !existing.has('daemon') && (name.toLowerCase() === 'zenitd' || name.toLowerCase().includes('daemon'))) {
      return 'daemon';
    }
    const candidate = name.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-|-$/g, '') || role;
    if (!existing.has(candidate)) return candidate;
    let n = 2;
    while (existing.has(`${candidate}-${n}`)) n++;
    return `${candidate}-${n}`;
  }

  private guessSolutionName(repoName: string): string {
    return repoName.replace(/-(backend|frontend|daemon|worker|api|web|ui)$/i, '') || repoName;
  }
}
