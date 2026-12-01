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
  ZSelect,
  ZStepper,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { DirEntry, FSBrowseResult, LayerConfig } from '../../core/models';

interface SessionTemplate {
  id: string;
  label: string;
  mode: 'chat' | 'round' | 'verifier';
  description: string;
  prompt: string;
}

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
    ZSelect,
    ZStepper,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Projekt einrichten &amp; Session starten"
      sub="Geführte Einrichtung in 3 Schritten — ohne Pfad-Abtippen, mit automatischem Claude-Schutz"
    />

    <z-stepper [steps]="steps" [current]="step()" />

    <!-- STEP 0: Choose Project / Folder -->
    @if (step() === 0) {
      <div class="z-stack">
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
                    <z-badge status="info">Bereits eingerichtet</z-badge>
                  </div>
                  <span class="caption z-mono z-subtle">{{ ws.path }}</span>
                  <div class="z-cluster">
                    @if (ws.hasHarness) {
                      <z-badge status="success">Harness aktiv</z-badge>
                    }
                    @if (ws.hasClaudeDir) {
                      <z-badge status="neutral">.claude geschützt</z-badge>
                    }
                  </div>
                </button>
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
              {{ scanningRepos() ? 'Durchsuche typische Projekt-Ordner…' : 'Keine neuen Git-Repos automatisch gefunden — nutze einfach den Ordner-Browser darunter.' }}
            </p>
          } @else {
            <div class="ops-repo-grid">
              @for (repo of scannedRepos(); track repo.path) {
                <button
                  type="button"
                  class="ops-repo-card"
                  [class.ops-repo-card--selected]="selectedPath === repo.path"
                  (click)="selectDirEntry(repo)"
                >
                  <div class="ops-pipe-node__head">
                    <span class="title-sm">{{ repo.name }}</span>
                    @if (repo.registered) {
                      <z-badge status="info">Schon angelegt</z-badge>
                    } @else {
                      <z-badge status="success">Git-Repo</z-badge>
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
              <button zBtn="primary" size="sm" (click)="selectDirEntry(curr)">
                Diesen Ordner wählen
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
                  <div class="ops-repo-card" [class.ops-repo-card--selected]="selectedPath === dir.path">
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
                      <button zBtn="secondary" size="sm" type="button" (click)="selectDirEntry(dir)">Auswählen</button>
                    </div>
                  </div>
                }
              </div>
            }
          </div>
        </z-panel>

        @if (selectedPath) {
          <div class="z-cluster">
            <button zBtn="primary" (click)="step.set(1)">
              Weiter zu Schritt 2: Integration prüfen
              <z-icon name="arrow_forward" size="sm" />
            </button>
            <span class="caption z-mono z-muted">Gewählt: {{ selectedPath }}</span>
          </div>
        }
      </div>
    }

    <!-- STEP 1: Project Integration & Guide -->
    @if (step() === 1) {
      <div class="z-stack">
        <z-panel title="Schritt 2: Projekt-Integration &amp; Schutz-Check">
          <div class="z-stack">
            <z-alert status="info" title="Was Zenit Ops in deinem Projekt anlegt (und was geschützt bleibt)">
              Zenit Ops erstellt nur leichtgewichtige Koordinationsdateien (<span class="z-mono">AGENTS.md</span>,
              <span class="z-mono">HANDOFF.md</span>, <span class="z-mono">CONTRACTS.md</span>,
              <span class="z-mono">.agents/</span>) und ergänzt Ignore-Einträge. Bestehende
              <span class="z-mono">.claude/</span>-Ordner, <span class="z-mono">CLAUDE.md</span> und dein Quellcode werden
              <strong>niemals überschrieben oder gelöscht</strong>.
            </z-alert>

            <div class="ops-form-row">
              <z-field label="Projektname" for="wiz-name">
                <input zInput id="wiz-name" name="projectName" [(ngModel)]="projectName" />
              </z-field>
              <z-field label="Gruppe" for="wiz-group">
                <input zInput id="wiz-group" name="projectGroup" [(ngModel)]="projectGroup" placeholder="Core / Kunden / Infra" />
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

            <div class="ops-check-list">
              <div class="ops-check-row">
                <div class="z-cluster">
                  <z-checkbox [(checked)]="runHarness" ariaLabel="1-Klick Harness automatisch anlegen" />
                  <div>
                    <div class="title-sm">1-Klick Harness automatisch anlegen (Empfohlen)</div>
                    <div class="caption z-muted">
                      Erstellt AGENTS.md, HANDOFF.md, CONTRACTS.md, .agents/agents/*.md &amp; .geminiignore/.agentignore.
                    </div>
                  </div>
                </div>
                <z-badge status="success">.claude geschützt</z-badge>
              </div>

              <div class="ops-check-row">
                <div class="z-cluster">
                  <z-checkbox [(checked)]="applyPipelinePreset" ariaLabel="Multi-Layer Pipeline-Preset anlegen" />
                  <div>
                    <div class="title-sm">Multi-Layer Pipeline-Preset vorbelegen</div>
                    <div class="caption z-muted">
                      Richtet automatisch Ebenen (Backend → Frontend ↔ zenit-ui) inkl. Auto-Branch &amp; Zyklusschutz ein.
                    </div>
                  </div>
                </div>
                <z-badge status="neutral">Optional</z-badge>
              </div>
            </div>

            <div class="z-cluster">
              <button zBtn="secondary" (click)="step.set(0)">
                <z-icon name="arrow_back" size="sm" />
                Zurück
              </button>
              <button zBtn="primary" (click)="step.set(2)">
                Weiter zu Schritt 3: Erste Session
                <z-icon name="arrow_forward" size="sm" />
              </button>
            </div>
          </div>
        </z-panel>
      </div>
    }

    <!-- STEP 2: Start First Session -->
    @if (step() === 2) {
      <div class="z-stack">
        @if (!hasAnyAvailableProvider()) {
          <z-alert status="warning" title="Hinweis: Noch keine AI-CLI im PATH erkannt">
            Du kannst das Projekt trotzdem jetzt vollständig einrichten. Installiere danach z. B.
            <span class="z-mono">claude</span>, <span class="z-mono">codex</span>, <span class="z-mono">gemini</span>
            oder konfiguriere unter „Provider &amp; Setup“ eine Custom CLI.
          </z-alert>
        }

        <z-panel title="Schritt 3: Session-Vorlage wählen oder eigenen Auftrag eingeben">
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

            <div class="ops-form-row">
              <z-field label="Provider für diese Session" for="wiz-s-prov">
                <z-select>
                  <select id="wiz-s-prov" name="sessionProvider" [(ngModel)]="selectedProvider">
                    @for (p of state.providers(); track p.id) {
                      <option [value]="p.id">{{ p.name }} ({{ p.found ? 'verfügbar' : 'nicht gefunden' }})</option>
                    }
                  </select>
                </z-select>
              </z-field>

              <z-field label="Session-Modus" for="wiz-s-mode">
                <z-select>
                  <select id="wiz-s-mode" name="sessionMode" [(ngModel)]="sessionMode">
                    <option value="chat">Master-Chat</option>
                    <option value="round">Arbeitsrunde (HANDOFF.md)</option>
                    <option value="verifier">Verifier (Build &amp; Tests)</option>
                  </select>
                </z-select>
              </z-field>
            </div>

            <z-field
              label="Auftrag an den Master-Agenten (leer lassen, um Projekt nur einzurichten)"
              for="wiz-prompt"
            >
              <textarea
                zInput
                id="wiz-prompt"
                name="sessionPrompt"
                rows="3"
                [(ngModel)]="sessionPrompt"
                placeholder="Beschreibe kurz, was der Agent als Erstes tun soll..."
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

              <button zBtn="primary" [loading]="submitting()" (click)="finishAndStart(true)">
                <z-icon name="rocket_launch" size="sm" />
                {{ existingWorkspaceId ? 'Session jetzt starten' : 'Projekt einrichten & Session starten' }}
              </button>

              @if (!existingWorkspaceId) {
                <button zBtn="secondary" [loading]="submitting()" (click)="finishAndStart(false)">
                  Nur Projekt einrichten
                </button>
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

  readonly steps = ['1. Projekt wählen', '2. Integration & Schutz', '3. Session starten'];
  readonly step = signal<number>(0);
  readonly scanningRepos = signal<boolean>(false);
  readonly scannedRepos = signal<DirEntry[]>([]);
  readonly browseResult = signal<FSBrowseResult | null>(null);
  readonly submitting = signal<boolean>(false);

  manualPath = '';
  selectedPath = '';
  existingWorkspaceId = '';
  projectName = '';
  projectGroup = 'Core';
  selectedProvider = 'claude-code';
  runHarness = true;
  applyPipelinePreset = false;

  selectedTemplateId = 'analyze';
  sessionMode: 'chat' | 'round' | 'verifier' = 'chat';
  sessionPrompt =
    'Analysiere die Projektstruktur, lies AGENTS.md/CONTRACTS.md/HANDOFF.md und schlage einen klaren Plan für die nächsten Schritte vor.';

  readonly templates: SessionTemplate[] = [
    {
      id: 'analyze',
      label: 'Codebase analysieren & Plan',
      mode: 'chat',
      description: 'Ideal für den Einstieg: Überblick verschaffen, Architektur erfassen & nächste Aufgaben planen.',
      prompt:
        'Analysiere die Projektstruktur, lies AGENTS.md/CONTRACTS.md/HANDOFF.md und schlage einen klaren Plan für die nächsten Schritte vor.',
    },
    {
      id: 'round',
      label: 'Nächste Runde (HANDOFF.md)',
      mode: 'round',
      description: 'Liest HANDOFF.md & CONTRACTS.md, setzt den nächsten offenen Punkt um und aktualisiert HANDOFF.md.',
      prompt: 'Lies HANDOFF.md und CONTRACTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md.',
    },
    {
      id: 'verifier',
      label: 'Verifier: Build & Tests prüfen',
      mode: 'verifier',
      description: 'Prüft Build, Tests und git status/diff und liefert einen kompakten PASS/FAIL-Bericht.',
      prompt: 'Prüfe Build, Test-Suite und git status/diff und liefere einen strukturierten PASS/FAIL-Bericht.',
    },
    {
      id: 'feature',
      label: 'Feature / Bugfix umsetzen',
      mode: 'chat',
      description: 'Direkte Aufgabe für den Master-Orchestrator (Auftrag unten frei anpassen).',
      prompt: 'Setze folgende Änderung sauber und mit Unit-Tests um: ',
    },
  ];

  readonly hasAnyAvailableProvider = computed(() => this.state.providers().some((p) => p.found));

  async ngOnInit(): Promise<void> {
    // Pick first available provider automatically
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

  selectDirEntry(entry: DirEntry): void {
    this.existingWorkspaceId = '';
    this.selectedPath = entry.path;
    this.projectName = entry.name;
    this.applyPipelinePreset = entry.techStack.includes('Go') && entry.techStack.includes('Angular');
    this.step.set(1);
  }

  pickExistingWorkspace(wsId: string): void {
    this.existingWorkspaceId = wsId;
    const ws = this.state.workspaces().find((w) => w.id === wsId);
    if (ws) {
      this.projectName = ws.name;
      this.selectedPath = ws.path;
      this.state.selectWorkspace(ws.id);
    }
    this.step.set(2);
  }

  pickTemplate(tpl: SessionTemplate): void {
    this.selectedTemplateId = tpl.id;
    this.sessionMode = tpl.mode;
    this.sessionPrompt = tpl.prompt;
  }

  async finishAndStart(startSession: boolean): Promise<void> {
    this.submitting.set(true);
    try {
      let wsId = this.existingWorkspaceId;

      if (!wsId) {
        // Check if path is already registered
        const existing = this.state.workspaces().find((w) => w.path === this.selectedPath);
        if (existing) {
          wsId = existing.id;
        } else {
          const ws = await this.api.addWorkspace({
            name: this.projectName.trim(),
            path: this.selectedPath.trim(),
            group: this.projectGroup.trim() || 'Core',
            defaultProvider: this.selectedProvider,
          });
          wsId = ws.id;
        }

        if (this.runHarness) {
          await this.api.setupHarness(wsId);
        }

        if (this.applyPipelinePreset) {
          const preset: LayerConfig[] = [
            {
              id: 'backend',
              name: 'Backend',
              path: '.',
              postHook: 'go test ./...',
              contractFile: 'CONTRACTS.md',
              triggers: ['frontend'],
              canRequest: [],
              requireApproval: false,
              autoBranchPrefix: 'feat/agent-',
              maxHops: 2,
            },
            {
              id: 'frontend',
              name: 'Frontend',
              path: 'frontend',
              postHook: 'npm run build',
              contractFile: 'CONTRACTS.md',
              triggers: [],
              canRequest: ['zenit-ui'],
              requireApproval: false,
              autoBranchPrefix: 'feat/agent-',
              maxHops: 2,
            },
            {
              id: 'zenit-ui',
              name: 'zenit-ui',
              path: '../zenit-ui',
              postHook: 'npm run build:lib',
              contractFile: 'projects/zenit-ui/README.md',
              triggers: [],
              canRequest: [],
              requireApproval: true,
              autoBranchPrefix: 'feat/agent-',
              maxHops: 2,
            },
          ];
          await this.api.setLayers(wsId, preset);
        }

        await this.state.refreshWorkspaces();
        this.state.selectWorkspace(wsId);
      }

      if (startSession && this.sessionPrompt.trim()) {
        await this.api.runJob(wsId, {
          provider: this.selectedProvider,
          mode: this.sessionMode,
          prompt: this.sessionPrompt.trim(),
        });
        await this.state.refreshWorkspaces();
        this.toast.success('Projekt eingerichtet & Agent-Session gestartet!');
      } else {
        this.toast.success('Projekt erfolgreich eingerichtet!');
      }

      await this.router.navigateByUrl('/mission-control');
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Einrichtung oder Session-Start fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.submitting.set(false);
    }
  }
}
