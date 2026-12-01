import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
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
import { DirEntry, FSBrowseResult, LayerConfig } from '../../core/models';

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
  `,
  template: `
    <z-page-header
      title="Projekt einrichten &amp; Session starten"
      sub="Verbinde beliebig viele Git-Repos (z. B. Backend, Frontend, Daemon, Worker &amp; zenit-ui) zu EINEM Projekt — mit parallelen Agenten &amp; isolierten Worktrees"
    />

    <z-stepper [steps]="steps" [current]="step()" />

    <!-- STEP 0: Choose Mode + Repos -->
    @if (step() === 0) {
      <div class="z-stack">
        <div class="z-cluster">
          <z-segment
            [options]="modeOptions"
            [value]="wizardMode()"
            (valueChange)="wizardMode.set($event)"
            ariaLabel="Projekt-Modus wählen"
          />
          <span class="caption z-muted">
            @if (wizardMode() === 'solution') {
              Beliebig viele Git-Repos (Backend + Frontend + Daemon + N Worker + UI-Lib) als EIN zusammenhängendes Projekt mit parallelen Agenten!
            } @else {
              Ein einzelnes Git-Repository schnell einrichten.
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
                      <z-badge status="info">{{ ws.layers!.length }} Repos</z-badge>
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
            <button zBtn="primary" size="sm" zPanelActions (click)="proceedToIntegration()">
              Weiter zu Schritt 2: Abhängigkeiten prüfen
              <z-icon name="arrow_forward" size="sm" />
            </button>
            <div class="ops-check-list">
              @for (repo of solutionRepos(); track repo.path; let idx = $index) {
                <div class="ops-check-row">
                  <div class="z-stack" style="gap: var(--space-1); flex: 1; min-width: 0;">
                    <div class="z-cluster">
                      <span class="title-sm">{{ repo.name }}</span>
                      <span class="caption z-mono z-subtle">{{ repo.path }}</span>
                      @if (repo.hasClaudeDir) {
                        <z-badge status="info">.claude geschützt</z-badge>
                      }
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
                        <option value="daemon">Daemon (Node-Agent)</option>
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

        <z-panel title="Automatisch gefundene lokale Git-Repositories">
          <button zBtn="secondary" size="sm" zPanelActions [loading]="scanningRepos()" (click)="scanRepos()">
            <z-icon name="search" size="sm" />
            Neu scannen
          </button>

          @if (scannedRepos().length === 0) {
            <p class="body-sm z-muted" style="margin: 0;">
              {{ scanningRepos() ? 'Durchsuche typische Projekt-Ordner…' : 'Keine Git-Repos automatisch gefunden — nutze einfach den Ordner-Browser darunter.' }}
            </p>
          } @else {
            <div class="ops-repo-grid">
              @for (repo of scannedRepos(); track repo.path) {
                <button
                  type="button"
                  class="ops-repo-card"
                  [class.ops-repo-card--selected]="isPathSelected(repo.path)"
                  (click)="onPickDirEntry(repo)"
                >
                  <div class="ops-pipe-node__head">
                    <span class="title-sm">{{ repo.name }}</span>
                    @if (isPathSelected(repo.path)) {
                      <z-badge status="success" [dot]="true">Hinzugefügt</z-badge>
                    } @else {
                      <z-badge status="neutral">Git-Repo</z-badge>
                    }
                  </div>
                  <span class="caption z-mono z-subtle">{{ repo.path }}</span>
                  <div class="z-cluster">
                    @for (tech of repo.techStack; track tech) {
                      <z-badge status="neutral">{{ tech }}</z-badge>
                    }
                    @if (repo.hasClaudeDir) {
                      <z-badge status="info">.claude geschützt</z-badge>
                    }
                  </div>
                </button>
              }
            </div>
          }
        </z-panel>

        <z-panel title="Ordner-Browser (lokales Dateisystem)">
          <div class="z-cluster" zPanelActions>
            @if (browseResult()?.parentPath) {
              <button zBtn="secondary" size="sm" (click)="browse(browseResult()!.parentPath)">
                <z-icon name="arrow_upward" size="sm" />
                Ebene hoch
              </button>
            }
            @if (browseResult()?.current; as curr) {
              <button zBtn="primary" size="sm" (click)="onPickDirEntry(curr)">
                {{ wizardMode() === 'solution' ? '+ Diesen Ordner zum Projekt hinzufügen' : 'Diesen Ordner wählen' }}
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
                placeholder="Pfad eingeben oder unten anklicken..."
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
                      @if (dir.isGitRepo) {
                        <z-badge status="success">Git</z-badge>
                      }
                    </div>
                    <div class="z-cluster">
                      @for (tech of dir.techStack; track tech) {
                        <z-badge status="neutral">{{ tech }}</z-badge>
                      }
                    </div>
                    <div class="z-cluster">
                      <button zBtn="ghost" size="sm" type="button" (click)="browse(dir.path)">Öffnen</button>
                      <button zBtn="secondary" size="sm" type="button" (click)="onPickDirEntry(dir)">
                        {{ wizardMode() === 'solution' ? '+ Hinzufügen' : 'Auswählen' }}
                      </button>
                    </div>
                  </div>
                }
              </div>
            }
          </div>
        </z-panel>
      </div>
    }

    <!-- STEP 1: Project Integration, Dependency Graph & Protection -->
    @if (step() === 1) {
      <div class="z-stack">
        <z-panel title="Schritt 2: Projekt-Architektur, Abhängigkeiten &amp; Schutz-Check">
          <div class="z-stack">
            <z-alert status="info" title="Saubere Trennung mit parallelen Agenten &amp; isolierten Worktrees">
              Jedes Repo bekommt seinen eigenen Agenten in einem isolierten <span class="z-mono">git worktree</span> (dein
              Editor bleibt sauber). Ändert das <strong>Backend</strong> eine API, starten <strong>Frontend</strong>,
              <strong>Daemon</strong> und alle weiteren <strong>Worker</strong> automatisch <strong>parallel</strong> mit
              dem kompakten API-Diff. Nur das Frontend darf <strong>zenit-ui</strong> anfordern (erst nach Freigabe).
              Bestehende <span class="z-mono">.claude/</span>-Dateien bleiben überall 100&nbsp;% unberührt.
            </z-alert>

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
              <div class="z-stack">
                <div class="title-sm">Automatisch verdrahteter Abhängigkeits-Graph (skaliert für N Worker)</div>
                <div class="ops-pipe-chain">
                  @for (l of computedSolutionLayers(); track l.id; let last = $last) {
                    <div class="ops-pipe-step">
                      <article class="ops-pipe-node">
                        <div class="ops-pipe-node__head">
                          <span class="title-sm">{{ l.name }}</span>
                          <z-badge status="info">{{ l.role || 'repo' }}</z-badge>
                        </div>
                        <span class="caption z-mono z-subtle">{{ l.path }}</span>
                        <div class="z-cluster caption z-mono">
                          <z-badge status="neutral">Agent: {{ l.provider }}</z-badge>
                          @if (l.useWorktree) {
                            <z-badge status="success">Worktree</z-badge>
                          }
                          @if (l.requireApproval) {
                            <z-badge status="warning">Freigabe nötig</z-badge>
                          }
                        </div>
                        <div class="caption z-mono z-muted">
                          @if (l.triggers.length > 0) {
                            <div>→ Triggert parallel bei API-Änderung: {{ l.triggers.join(', ') }}</div>
                          }
                          @if (l.canRequest.length > 0) {
                            <div>↔ Darf anfordern: {{ l.canRequest.join(', ') }}</div>
                          }
                          @if (l.triggers.length === 0 && l.canRequest.length === 0) {
                            <div>Isolierte Shared-Ebene (reagiert nur auf Freigabe)</div>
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

            <div class="ops-check-list">
              <div class="ops-check-row">
                <div class="z-cluster">
                  <z-checkbox [(checked)]="runHarness" ariaLabel="1-Klick Harness in allen Repos anlegen" />
                  <div>
                    <div class="title-sm">1-Klick Harness in allen beteiligten Repos anlegen</div>
                    <div class="caption z-muted">
                      Erstellt AGENTS.md, HANDOFF.md, CONTRACTS.md &amp; .agents/ — schützt .claude/ &amp; CLAUDE.md.
                    </div>
                  </div>
                </div>
                <z-badge status="success">.claude geschützt</z-badge>
              </div>

              <div class="ops-check-row">
                <div class="z-cluster">
                  <z-checkbox
                    [(checked)]="autoOptimizeRepos"
                    ariaLabel="Code Knowledge Graph und optimales AI-Repo-Setup direkt mit einrichten"
                  />
                  <div>
                    <div class="title-sm">
                      Code Knowledge Graph &amp; optimales AI-Repo-Setup direkt mit einrichten (.zenit-graph/, .agentsignore, HANDOFF.md)
                    </div>
                    <div class="caption z-muted">
                      Erstellt den Code-Knowledge-Graph und fehlende AI-Readiness-Dateien in allen Repos automatisch nach dem Anlegen — schützt .claude/ &amp; CLAUDE.md.
                    </div>
                  </div>
                </div>
                <z-badge status="info">AI-Readiness</z-badge>
              </div>

              @if (wizardMode() === 'solution') {
                <div class="ops-check-row">
                  <div class="z-cluster">
                    <z-checkbox [(checked)]="useWorktrees" ariaLabel="Isolierte git worktrees pro Agent aktivieren" />
                    <div>
                      <div class="title-sm">Isolierte git worktrees + echte Parallelität pro Repo</div>
                      <div class="caption z-muted">
                        Jeder Agent arbeitet in einem eigenen Worktree unter ~/.zenit-ops/worktrees/ — dein lokaler Editor bleibt unberührt und Frontend, Daemon &amp; Worker laufen gleichzeitig.
                      </div>
                    </div>
                  </div>
                  <z-badge status="success">Parallel &amp; Sicher</z-badge>
                </div>

                <div class="ops-check-row">
                  <div class="z-cluster">
                    <z-checkbox [(checked)]="triggerOnlyOnAPI" ariaLabel="Downstream nur bei echten API-Änderungen triggern" />
                    <div>
                      <div class="title-sm">Smart-Trigger: Nachgelagerte Repos nur bei API-/Contract-Änderungen starten</div>
                      <div class="caption z-muted">
                        Bei internen Backend-Refaktorings ohne API-Änderung werden Frontend, Daemon &amp; Worker automatisch übersprungen (spart Tokens).
                      </div>
                    </div>
                  </div>
                  <z-badge status="info">Smart API-Diff</z-badge>
                </div>
              }
            </div>
          </div>
        </z-panel>

        <z-panel title="KI-Umgebung &amp; Projekt-Stack">
          <div class="z-cluster" zPanelActions>
            @if (selectedWizardStacks().length > 0) {
              <z-badge status="info">{{ selectedWizardStacks().length }} gewählt</z-badge>
              <button zBtn="ghost" size="sm" type="button" (click)="clearWizardStacks()">
                Zurücksetzen
              </button>
            } @else {
              <z-badge status="neutral">Auto-Erkennung aktiv</z-badge>
            }
          </div>

          <div class="z-stack">
            <div class="z-stack" style="gap: var(--space-2);">
              <div class="caption z-muted">
                Optional Projekt-Stack markieren (oder leer lassen für automatische Erkennung aus deinen Repositories):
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
                placeholder="z. B. Angular 22 Frontend + Go REST API + Postgres — leer lassen für Auto-Erkennung"
              />
            </z-field>

            <div class="ops-check-list">
              <div class="ops-check-row">
                <div class="z-cluster">
                  <z-checkbox
                    [(checked)]="autoProvisionAIEnv"
                    ariaLabel="Passende MCP-Server, Stack-Regeln, Subagents und Kontext automatisch einrichten"
                  />
                  <div>
                    <div class="title-sm">
                      Passende MCP-Server, Stack-Regeln, Subagents &amp; Kontext automatisch einrichten
                    </div>
                    <div class="caption z-muted">
                      Richtet passende MCP-Server (.agents/ &amp; Cursor), stack-spezifische Regeln, Subagents, Code-Graph &amp; Memory-Seed ein — schützt .claude/ &amp; CLAUDE.md.
                    </div>
                  </div>
                </div>
                <z-badge status="success">Auto-MCP</z-badge>
              </div>

              <div class="ops-check-row" [class.wiz-check-row--disabled]="!autoProvisionAIEnv">
                <div class="z-cluster">
                  <z-checkbox
                    [(checked)]="launchAIArchitect"
                    [disabled]="!autoProvisionAIEnv"
                    ariaLabel="Zusätzlich autonomen KI-Architekt (env-architect) starten"
                  />
                  <div>
                    <div class="title-sm">
                      Zusätzlich autonomen KI-Architekt (<span class="z-mono">env-architect</span>) starten, der Codebase tief analysiert &amp; CONTRACTS/Regeln verfeinert
                    </div>
                    <div class="caption z-muted">
                      Startet nach dem Anlegen direkt den KI-Architekt-Agenten zur tiefen Kalibrierung von CONTRACTS.md, Stack-Regeln und Architektur-Kontext.
                    </div>
                  </div>
                </div>
                <z-badge status="info">KI-Architekt</z-badge>
              </div>
            </div>

            <div class="z-cluster">
              <button zBtn="secondary" type="button" (click)="step.set(0)">
                <z-icon name="arrow_back" size="sm" />
                Zurück
              </button>
              <button zBtn="primary" type="button" (click)="step.set(2)">
                Weiter zu Schritt 3: Erste Session
                <z-icon name="arrow_forward" size="sm" />
              </button>
            </div>
          </div>
        </z-panel>
      </div>
    }

    <!-- STEP 2: Start First Session or Cross-Repo Pipeline -->
    @if (step() === 2) {
      <div class="z-stack">
        @if (!hasAnyAvailableProvider()) {
          <z-alert status="warning" title="Hinweis: Noch keine AI-CLI im PATH erkannt">
            Du kannst das Projekt trotzdem vollständig einrichten und später unter „Provider &amp; Setup“ eine CLI hinzufügen.
          </z-alert>
        }

        <z-panel title="Schritt 3: Erste Session oder Cross-Repo-Feature starten">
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
                placeholder="z. B. Neuen API-Endpunkt für Server-Snapshots im Backend ergänzen und im Frontend anbinden"
              ></textarea>
            </z-field>

            <div class="z-cluster">
              @if (!existingWorkspaceId) {
                <button zBtn="secondary" (click)="step.set(1)">
                  <z-icon name="arrow_back" size="sm" />
                  Zurück
                </button>
              } @else {
                <button zBtn="secondary" (click)="existingWorkspaceId = ''; step.set(0)">
                  <z-icon name="arrow_back" size="sm" />
                  Anderes Projekt wählen
                </button>
              }

              @if (wizardMode() === 'solution' && !existingWorkspaceId) {
                <button zBtn="primary" [loading]="submitting()" (click)="finishAndStart('pipeline')">
                  <z-icon name="alt_route" size="sm" />
                  Multi-Repo Projekt anlegen &amp; Pipeline starten
                </button>
                <button zBtn="secondary" [loading]="submitting()" (click)="finishAndStart('none')">
                  Nur Multi-Repo Projekt anlegen
                </button>
              } @else {
                <button zBtn="primary" [loading]="submitting()" (click)="finishAndStart('chat')">
                  <z-icon name="rocket_launch" size="sm" />
                  {{ existingWorkspaceId ? 'Session jetzt starten' : 'Projekt einrichten & Session starten' }}
                </button>
                @if (!existingWorkspaceId) {
                  <button zBtn="secondary" [loading]="submitting()" (click)="finishAndStart('none')">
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
    { value: 'solution', label: 'Multi-Repo Projekt (Backend + Frontend + Daemon/Worker + UI-Lib)' },
    { value: 'single', label: 'Einzelnes Repository' },
  ];

  readonly wizardMode = signal<string>('solution');
  readonly steps = ['1. Repos wählen', '2. Abhängigkeiten & Schutz', '3. Starten'];
  readonly step = signal<number>(0);
  readonly scanningRepos = signal<boolean>(false);
  readonly scannedRepos = signal<DirEntry[]>([]);
  readonly browseResult = signal<FSBrowseResult | null>(null);
  readonly submitting = signal<boolean>(false);

  readonly solutionRepos = signal<DraftSolutionRepo[]>([]);
  readonly wizardStackChips: readonly WizardStackChip[] = WIZARD_STACK_CHIPS;
  readonly selectedWizardStacks = signal<string[]>([]);

  manualPath = '';
  selectedSinglePath = '';
  existingWorkspaceId = '';
  projectName = '';
  projectGroup = 'Produkte';
  selectedProvider = 'claude-code';
  runHarness = true;
  autoOptimizeRepos = true;
  useWorktrees = true;
  triggerOnlyOnAPI = true;
  projectHint = '';
  autoProvisionAIEnv = true;
  launchAIArchitect = false;

  selectedTemplateId = 'cross-repo';
  sessionMode: 'chat' | 'round' | 'verifier' = 'chat';
  sessionPrompt =
    'Analysiere die Projekt-Repos, prüfe bestehende API-Contracts und schlage einen klaren Umsetzungsplan für das nächste Feature vor.';

  readonly templates: SessionTemplate[] = [
    {
      id: 'cross-repo',
      label: 'Cross-Repo API + Daemon + UI Feature',
      mode: 'chat',
      description: 'Startet im Backend, erkennt API-Änderungen und triggert Frontend, Daemon & alle Worker parallel im eigenen Worktree.',
      prompt: 'Erweitere die Backend-API um folgendes Feature und aktualisiere anschließend Frontend, Daemon und betroffene Worker inkl. Tests: ',
    },
    {
      id: 'analyze',
      label: 'Codebase analysieren & Plan',
      mode: 'chat',
      description: 'Verschafft Überblick über Struktur, Contracts und schlägt die nächsten Aufgaben vor.',
      prompt: 'Analysiere die Projektstruktur, lies AGENTS.md/CONTRACTS.md/HANDOFF.md und erstelle einen klaren Plan.',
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

  /**
   * Automatically wires multi-repo dependencies based on role (scales cleanly to N workers/daemons):
   * - backend        -> triggers ALL frontends, daemons, workers, services IN PARALLEL; canRequest: [] (NO zenit-ui!)
   * - frontend       -> canRequest: [ui-libs..., backends...] (ONLY frontend depends on ui-lib!)
   * - daemon/worker  -> canRequest: [backends...] (runs parallel with frontend, NO zenit-ui!)
   * - ui-lib         -> requireApproval: true, autoBranchPrefix: feat/agent-
   */
  readonly computedSolutionLayers = computed<LayerConfig[]>(() => {
    const repos = this.solutionRepos();
    const downstreamIds = repos
      .filter((r) => r.role === 'frontend' || r.role === 'daemon' || r.role === 'worker' || r.role === 'service')
      .map((r) => r.id);
    const uiLibIds = repos.filter((r) => r.role === 'ui-lib').map((r) => r.id);
    const backendIds = repos.filter((r) => r.role === 'backend').map((r) => r.id);

    return repos.map((r) => {
      if (r.role === 'backend') {
        return {
          id: r.id,
          name: r.name,
          role: 'backend',
          rolePrompt:
            'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, aktualisiere CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder UI-Lib-Code zu.',
          path: r.path,
          provider: r.provider || this.selectedProvider,
          postHook: r.postHook || 'go test ./...',
          contractFile: 'CONTRACTS.md',
          watchPatterns: ['CONTRACTS.md', 'openapi', 'swagger', 'api/', 'routes/', 'handlers/', 'dto/', 'schema', 'proto/'],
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
            'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent zenit-ui-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an die UI-Lib.',
          path: r.path,
          provider: r.provider || this.selectedProvider,
          postHook: r.postHook || 'npm run build',
          contractFile: 'CONTRACTS.md',
          watchPatterns: ['CONTRACTS.md', 'models', 'api.service'],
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
            'Du bist der Node-Daemon-Agent (System/Host-Agent). Synchronisiere Protokoll-, Event- und API-Änderungen aus dem Backend sauber, achte auf Ausfallsicherheit, Ressourcenlimits und Tests. Keine UI-Abhängigkeiten.',
          path: r.path,
          provider: r.provider || this.selectedProvider,
          postHook: r.postHook || 'go test ./...',
          contractFile: 'CONTRACTS.md',
          watchPatterns: ['CONTRACTS.md', 'proto/', 'rpc/', 'api/'],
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
          provider: r.provider || this.selectedProvider,
          postHook: r.postHook || 'go test ./...',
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
            'Du bist der Maintainer der Shared UI-Library (zenit-ui). Setze angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Breaking Changes) auf dem Feature-Branch um und baue die Library grün.',
          path: r.path,
          provider: r.provider || this.selectedProvider,
          postHook: r.postHook || 'npm run build:lib',
          contractFile: 'README.md',
          watchPatterns: ['public-api', 'tokens.css', 'README.md'],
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
        provider: r.provider || this.selectedProvider,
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
    const available = this.state.providers().find((p) => p.found);
    this.selectedProvider = available?.id ?? this.state.activeProvider() ?? 'claude-code';
    await Promise.all([this.scanRepos(), this.browse('')]);
  }

  async scanRepos(): Promise<void> {
    this.scanningRepos.set(true);
    try {
      const res = await this.api.scanLocalRepos();
      this.scannedRepos.set(res.repos ?? []);
    } catch {
      this.scannedRepos.set([]);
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

    // Multi-Repo Solution Mode: toggle/add repo with smart role inference
    if (this.solutionRepos().some((r) => r.path === entry.path)) {
      this.solutionRepos.update((list) => list.filter((r) => r.path !== entry.path));
      return;
    }

    const role = this.guessRole(entry);
    const baseId = this.makeLayerId(entry.name, role);
    const defaultHook =
      role === 'backend'
        ? entry.techStack.includes('Go')
          ? 'go test ./...'
          : 'npm test'
        : role === 'ui-lib'
          ? 'npm run build:lib'
          : 'npm run build';

    this.solutionRepos.update((list) => [
      ...list,
      {
        id: baseId,
        name: entry.name,
        path: entry.path,
        role,
        provider: this.selectedProvider,
        postHook: defaultHook,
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

  async finishAndStart(action: 'none' | 'chat' | 'pipeline'): Promise<void> {
    this.submitting.set(true);
    try {
      let wsId = this.existingWorkspaceId;
      let optimizeSuffix = '';
      let envArchSuffix = '';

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
            layers,
          });
          wsId = res.workspace.id;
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
        }

        if (this.autoOptimizeRepos) {
          try {
            const report = await this.api.optimizeWorkspaceAll(wsId, {
              rebuildGraph: true,
              installGitHook: false,
            });
            const score = Math.round(report.averageScoreAfter);
            const grade = report.gradeAfter ? ` (${report.gradeAfter})` : '';
            optimizeSuffix = ` · AI-Readiness ${score}/100${grade}, ${report.totalNodes} Graph-Knoten`;
          } catch {
            // Setup succeeds even if graph/optimizer encounters an unusual directory
          }
        }

        if (this.autoProvisionAIEnv) {
          const envPayload = {
            projectHint: this.projectHint.trim() || undefined,
            selectedStacks: this.selectedWizardStacks(),
            targetClients: ['agents', 'cursor'],
            buildCodeGraph: true,
            seedMemory: true,
            applyPolicyPreset: true,
          };
          try {
            if (this.launchAIArchitect) {
              const res = await this.api.launchAIEnvSetup(wsId, envPayload);
              const detectedStack =
                res.apply?.profile?.projectType || res.apply?.profile?.summary || '';
              const mcpCount = res.apply?.appliedMcps?.length ?? 0;
              const parts: string[] = [];
              if (detectedStack) parts.push(`Stack: ${detectedStack}`);
              parts.push(`${mcpCount} MCP-Server`);
              parts.push('KI-Architekt (env-architect) gestartet');
              envArchSuffix = ` · ${parts.join(' · ')}`;
            } else {
              const res = await this.api.applyEnvArch(wsId, envPayload);
              const detectedStack =
                res.profile?.projectType || res.profile?.summary || '';
              const mcpCount = res.appliedMcps?.length ?? 0;
              const parts: string[] = [];
              if (detectedStack) parts.push(`Stack: ${detectedStack}`);
              parts.push(`${mcpCount} MCP-Server`);
              envArchSuffix = ` · ${parts.join(' · ')}`;
            }
          } catch {
            // Setup succeeds even if AI environment provisioning encounters an unusual repository
          }
        }

        await this.state.refreshWorkspaces();
        this.state.selectWorkspace(wsId);
      }

      const summarySuffix = `${optimizeSuffix}${envArchSuffix}`;

      if (action === 'pipeline' && this.sessionPrompt.trim()) {
        const layers = this.computedSolutionLayers();
        const start = layers.find((l) => l.role === 'backend')?.id ?? layers[0]?.id ?? '';
        const runRes = await this.api.startPipeline(wsId, {
          startLayer: start,
          ticket: this.sessionPrompt.trim(),
          autoRetry: true,
          useWorktrees: this.useWorktrees,
        });
        this.state.upsertPipelineRun(runRes.run);
        this.toast.success(`Multi-Repo Projekt angelegt & Cross-Repo-Pipeline gestartet!${summarySuffix}`);
        await this.router.navigateByUrl('/pipelines');
        return;
      }

      if (action === 'chat' && this.sessionPrompt.trim()) {
        await this.api.runJob(wsId, {
          provider: this.selectedProvider,
          mode: this.sessionMode,
          prompt: this.sessionPrompt.trim(),
        });
        await this.state.refreshWorkspaces();
        this.toast.success(`Session gestartet!${summarySuffix}`);
      } else {
        this.toast.success(`Projekt erfolgreich eingerichtet!${summarySuffix}`);
      }

      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Einrichtung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.submitting.set(false);
    }
  }

  private guessRole(entry: DirEntry): DraftSolutionRepo['role'] {
    const n = entry.name.toLowerCase();
    if (n.includes('ui') || n.includes('design') || n.includes('components')) return 'ui-lib';
    if (n.includes('daemon') || n.includes('agent') || n.includes('wings') || n.includes('node')) return 'daemon';
    if (n.includes('worker') || n.includes('queue') || n.includes('job') || n.includes('cron') || n.includes('billing')) return 'worker';
    if (n.includes('front') || n.includes('web') || n.includes('app') || entry.techStack.includes('Angular')) return 'frontend';
    if (n.includes('back') || n.includes('api') || n.includes('server') || entry.techStack.includes('Go') || entry.techStack.includes('Rust')) return 'backend';
    return 'service';
  }

  private makeLayerId(name: string, role: string): string {
    const existing = new Set(this.solutionRepos().map((r) => r.id));
    let candidate = name.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-|-$/g, '') || role;
    if (!existing.has(candidate)) return candidate;
    let n = 2;
    while (existing.has(`${candidate}-${n}`)) n++;
    return `${candidate}-${n}`;
  }

  private guessSolutionName(repoName: string): string {
    return repoName.replace(/-(backend|frontend|daemon|worker|api|web|ui)$/i, '') || repoName;
  }
}
