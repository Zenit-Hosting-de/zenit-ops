import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZSetting,
  ZTabGroup,
  ZTabPanel,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { PolicyConfig, RuleFile, RuleItem } from '../../core/models';

@Component({
  selector: 'app-rules',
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
    ZSetting,
    ZToggle,
    ZTabGroup,
    ZTabPanel,
    ZAlert,
    ZEmptyState,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Regeln &amp; Policies"
      [sub]="state.selectedWorkspace() ? 'Einstellbare Guardrails, Verbote & .agent/rules/*.md für ' + state.selectedWorkspace()!.name : 'Agent-Regeln, Sicherheits-Guardrails und Markdown-Regeldateien verwalten'"
    >
      @if (state.selectedWorkspace()) {
        <button zBtn="primary" size="sm" [loading]="saving()" (click)="savePolicy()">
          <z-icon name="save" size="sm" />
          Policies speichern &amp; synchronisieren
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Projekt ausgewählt">
        Wähle links ein Projekt aus oder starte den Einrichtungs-Assistenten, um individuelle Regeln &amp; Policies zu konfigurieren.
        <a zBtn="primary" routerLink="/setup" zEmptyAction>Projekt einrichten</a>
      </z-empty-state>
    } @else if (loadError()) {
      <z-alert status="danger" title="Regeln &amp; Policies konnten nicht geladen werden" icon="error">
        {{ loadError() }} Speichern ist gesperrt, bis die Daten erfolgreich geladen wurden.
        <button zBtn="secondary" size="sm" (click)="reload()">Erneut laden</button>
      </z-alert>
    } @else {
      <z-tab-group ariaLabel="Regel-Bereiche" [(value)]="activeTab">
        <!-- TAB 1: Structured No-Code Policies -->
        <z-tab-panel value="policies" label="Guardrails & Policies">
          <div class="z-stack" style="padding-top: var(--space-4);" (keydown)="onPoliciesKeydown($event)">
            <z-alert status="info" title="Generischer .agent/-Standard · Sicherheits- &amp; Geheimnisschutz aktiv">
              Sensible System- &amp; Geheimnispfade (<strong>.env, .git/</strong>) sind dauerhaft geschützt und
              <strong>Single-Point-of-Contact (SPOC)</strong> über den Master-Orchestrator ist fest verankert.
              Alle unten konfigurierten Regeln werden live in jede Session &amp; Pipeline injiziert und nach
              <span class="z-mono">.agent/rules/10-zenit-ops-policies.md</span> synchronisiert.
            </z-alert>

            <div class="ops-grid-equal">
              <z-panel title="Arbeitsweise &amp; Qualitäts-Gates">
                <div class="z-stack">
                  <z-setting
                    title="Tests vor Abschluss verlangen"
                    key="requireTestsBeforeDone"
                    description="Agent muss vor DONE Build- und Unit-Tests ausführen und das Ergebnis melden."
                  >
                    <z-toggle
                      [checked]="policy().requireTestsBeforeDone"
                      (checkedChange)="patchPolicy({ requireTestsBeforeDone: $event })"
                      ariaLabel="Tests vor Abschluss verlangen"
                    />
                  </z-setting>

                  <z-setting
                    title="HANDOFF.md automatisch pflegen"
                    key="requireHandoffUpdate"
                    description="Agent dokumentiert erledigte Schritte & offene Punkte am Ende jeder Runde in HANDOFF.md."
                  >
                    <z-toggle
                      [checked]="policy().requireHandoffUpdate"
                      (checkedChange)="patchPolicy({ requireHandoffUpdate: $event })"
                      ariaLabel="HANDOFF.md automatisch pflegen"
                    />
                  </z-setting>

                  <z-setting
                    title="Eigenständiges git push erlauben"
                    key="allowDirectPush"
                    description="Standardmäßig deaktiviert — Agent pusht nicht selbstständig auf Remote-Branches."
                  >
                    <z-toggle
                      [checked]="policy().allowDirectPush"
                      (checkedChange)="patchPolicy({ allowDirectPush: $event })"
                      ariaLabel="Eigenständiges git push erlauben"
                    />
                  </z-setting>

                  <div class="ops-form-row">
                    <z-field label="Antwort- &amp; Doku-Sprache" for="pol-lang">
                      <z-select>
                        <select
                          id="pol-lang"
                          [ngModel]="policy().responseLanguage"
                          (ngModelChange)="patchPolicy({ responseLanguage: $event })"
                        >
                          <option value="de">Deutsch</option>
                          <option value="en">Englisch</option>
                        </select>
                      </z-select>
                    </z-field>

                    <z-field label="Git Commit-Stil" for="pol-commit">
                      <z-select>
                        <select
                          id="pol-commit"
                          [ngModel]="policy().commitStyle"
                          (ngModelChange)="patchPolicy({ commitStyle: $event })"
                        >
                          <option value="conventional">Conventional Commits (feat/fix/chore)</option>
                          <option value="freeform">Frei</option>
                        </select>
                      </z-select>
                    </z-field>
                  </div>
                </div>
              </z-panel>

              <z-panel title="Schutzlisten (Pfade &amp; blockierte Befehle)">
                <div class="z-stack">
                  <z-field
                    label="Geschützte Pfade (kommagetrennt, z. B. .env, .git/, secrets/)"
                    for="pol-paths"
                  >
                    <input
                      zInput
                      id="pol-paths"
                      [mono]="true"
                      [(ngModel)]="protectedPathsText"
                      placeholder=".env, .git/, secrets/"
                    />
                  </z-field>

                  <z-field
                    label="Blockierte Shell-Befehle (kommagetrennt — auch im Pipeline-postHook aktiv blockiert)"
                    for="pol-cmds"
                  >
                    <input
                      zInput
                      id="pol-cmds"
                      [mono]="true"
                      [(ngModel)]="blockedCommandsText"
                      placeholder="rm -rf /, git push --force, DROP TABLE"
                    />
                  </z-field>

                  <div>
                    <button zBtn="primary" size="sm" [loading]="saving()" (click)="savePolicy()" title="Speichern (Strg+S / Cmd+S)">
                      Schutzlisten speichern
                    </button>
                  </div>
                </div>
              </z-panel>
            </div>

            <!-- Rule Presets Library -->
            <z-panel title="1-Klick Regel-Presets (Vorlagen-Bibliothek)">
              <div class="ops-repo-grid">
                @for (preset of presets(); track preset.id) {
                  <div class="ops-repo-card">
                    <div class="ops-pipe-node__head">
                      <span class="title-sm">{{ preset.title }}</span>
                      <z-badge [status]="preset.severity === 'must' ? 'warning' : 'neutral'">
                        {{ preset.severity === 'must' ? 'MUSS' : 'SOLL' }}
                      </z-badge>
                    </div>
                    <span class="caption z-muted">{{ preset.instruction }}</span>
                    <div class="z-cluster">
                      <z-badge status="neutral">{{ preset.category }}</z-badge>
                      @if (hasRule(preset.id)) {
                        <z-badge status="success">Aktiv</z-badge>
                      } @else {
                        <button zBtn="secondary" size="sm" type="button" (click)="addPreset(preset)">
                          + Hinzufügen
                        </button>
                      }
                    </div>
                  </div>
                }
              </div>
            </z-panel>

            <!-- Custom Rules List + Form -->
            <div class="ops-grid-2">
              <z-panel [title]="'Aktive Workspace-Regeln (' + policy().customRules.length + ')'">
                @if (policy().customRules.length === 0) {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Noch keine eigenen Regeln hinzugefügt. Nutze oben ein 1-Klick-Preset oder erstelle rechts eine eigene Regel.
                  </p>
                } @else {
                  <div class="ops-check-list">
                    @for (rule of policy().customRules; track rule.id; let idx = $index) {
                      <div class="ops-check-row">
                        <div class="z-stack" style="gap: var(--space-1); flex: 1;">
                          <div class="z-cluster">
                            <span class="title-sm">{{ rule.title }}</span>
                            <z-badge [status]="rule.severity === 'must' ? 'warning' : 'neutral'">
                              {{ rule.severity === 'must' ? 'MUSS' : 'SOLL' }}
                            </z-badge>
                            <z-badge status="neutral">{{ rule.category }}</z-badge>
                          </div>
                          <span class="caption z-muted">{{ rule.instruction }}</span>
                        </div>
                        <div class="z-cluster">
                          <z-toggle
                            [checked]="rule.enabled"
                            (checkedChange)="toggleCustomRule(idx, $event)"
                            [ariaLabel]="'Regel ' + rule.title + ' umschalten'"
                          />
                          <button zBtn="danger" size="sm" (click)="removeCustomRule(idx)">Entfernen</button>
                        </div>
                      </div>
                    }
                  </div>
                }
              </z-panel>

              <z-panel title="Eigene Regel hinzufügen">
                <form class="z-stack" (ngSubmit)="addCustomRule()">
                  <z-field label="Titel" for="nr-title">
                    <input zInput id="nr-title" name="title" [(ngModel)]="newTitle" placeholder="z. B. Keine externen CDN-Fonts" />
                  </z-field>
                  <div class="ops-form-row">
                    <z-field label="Kategorie" for="nr-cat">
                      <z-select>
                        <select id="nr-cat" name="category" [(ngModel)]="newCategory">
                          <option value="architecture">Architektur</option>
                          <option value="security">Sicherheit</option>
                          <option value="code-quality">Code-Qualität</option>
                          <option value="testing">Testing</option>
                          <option value="git">Git</option>
                          <option value="custom">Sonstiges</option>
                        </select>
                      </z-select>
                    </z-field>
                    <z-field label="Verbindlichkeit" for="nr-sev">
                      <z-select>
                        <select id="nr-sev" name="severity" [(ngModel)]="newSeverity">
                          <option value="must">MUSS (hart)</option>
                          <option value="should">SOLL (Empfehlung)</option>
                        </select>
                      </z-select>
                    </z-field>
                  </div>
                  <z-field label="Konkrete Anweisung an den Agenten" for="nr-inst" hint="Strg+Enter zum Hinzufügen · Strg+S zum Speichern">
                    <textarea
                      zInput
                      id="nr-inst"
                      name="instruction"
                      rows="3"
                      [(ngModel)]="newInstruction"
                      (keydown)="onCustomRuleKeydown($event)"
                      placeholder="Beschreibe klar, was der Agent einhalten oder vermeiden muss..."
                    ></textarea>
                  </z-field>
                  <button zBtn="primary" type="submit">Regel hinzufügen &amp; speichern</button>
                </form>
              </z-panel>
            </div>

            <!-- Live Prompt Preview -->
            <z-panel title="Live-Vorschau (wird automatisch in jede Agent-Session injiziert)">
              <pre class="ops-code-box mono-sm">{{ promptPreview() }}</pre>
            </z-panel>
          </div>
        </z-tab-panel>

        <!-- TAB 2: .agent/rules/*.md Editor -->
        <z-tab-panel value="files" label="Markdown-Dateien (.agent/rules/)">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <z-panel title="Regel-Dateien im Workspace (.agent/rules/*.md)">
              <button zBtn="ghost" size="sm" zPanelActions (click)="loadRuleFiles()">Neu laden</button>
              <div class="z-stack">
                <div class="ops-inline-input">
                  <z-select size="sm">
                    <select
                      aria-label="Regeldatei auswählen"
                      [ngModel]="selectedFileName()"
                      (ngModelChange)="selectRuleFile($event)"
                    >
                      @for (f of ruleFiles(); track f.name) {
                        <option [value]="f.name">{{ f.name }}{{ f.protected ? ' (geschützt)' : '' }}</option>
                      }
                    </select>
                  </z-select>
                  <input
                    zInput
                    size="sm"
                    [(ngModel)]="newRuleFileName"
                    placeholder="20-projekt-regeln.md"
                  />
                  <button zBtn="secondary" size="sm" type="button" (click)="createRuleFile()">Neue Datei</button>
                </div>

                @if (selectedFileName()) {
                  <textarea
                    zInput
                    class="ops-editor"
                    [ngModel]="selectedFileContent()"
                    (ngModelChange)="selectedFileContent.set($event)"
                    (keydown)="onRuleFileEditorKeydown($event)"
                  ></textarea>
                  <div class="z-cluster">
                    <button zBtn="primary" size="sm" (click)="saveCurrentRuleFile()" title="Speichern (Strg+S / Cmd+S)">
                      .agent/rules/{{ selectedFileName() }} speichern
                    </button>
                    @if (!selectedFileProtected()) {
                      <button zBtn="danger" size="sm" (click)="deleteCurrentRuleFile()">Datei löschen</button>
                    } @else {
                      <z-badge status="info">Kern-Regel geschützt</z-badge>
                    }
                    <span class="caption z-subtle">Strg+S / Cmd+S zum Speichern</span>
                  </div>
                } @else {
                  <p class="body-sm z-muted" style="margin: 0;">
                    Keine Regeldateien gefunden. Lege oben eine neue Datei an oder richte das 1-Klick Harness ein.
                  </p>
                }
              </div>
            </z-panel>
          </div>
        </z-tab-panel>

        <!-- TAB 4: Persistent Project Memory (.agent/memory.md) -->
        <z-tab-panel value="memory" label="Projekt-Gedächtnis (Memory)">
          <div class="z-stack" style="padding-top: var(--space-4);">
            <z-alert status="info" title="Persistentes Wissen für ephemere Agent-Sessions">
              Alle Einträge in <span class="z-mono">.agent/memory.md</span> werden automatisch kompakt in jede
              Session und Multi-Repo-Pipeline injiziert — so vergessen ephemere Agenten keine Architektur-Entscheidungen
              oder Build-Besonderheiten nach dem generischen <span class="z-mono">.agent/</span>-Standard.
            </z-alert>

            <z-panel title="Schnell-Learning merken">
              <form class="z-stack" (ngSubmit)="appendMemory()">
                <div class="ops-form-row">
                  <z-field label="Kategorie" for="mem-cat">
                    <z-select>
                      <select id="mem-cat" name="memCategory" [(ngModel)]="memCategory">
                        <option value="Architektur">Architektur</option>
                        <option value="API-Contract">API-Contract</option>
                        <option value="Build & Tests">Build &amp; Tests</option>
                        <option value="UI / Design-System">UI / Design-System</option>
                        <option value="Infrastruktur / SSH">Infrastruktur / SSH</option>
                      </select>
                    </z-select>
                  </z-field>
                  <z-field label="Erkenntnis / Konvention" for="mem-entry">
                    <input
                      zInput
                      id="mem-entry"
                      name="memEntry"
                      [(ngModel)]="memEntry"
                      placeholder="z. B. Daemon-API nutzt gRPC auf Port 9090, immer mit go test -race prüfen"
                    />
                  </z-field>
                </div>
                <div>
                  <button zBtn="primary" size="sm" type="submit" [loading]="savingMemory()">
                    <z-icon name="add" size="sm" />
                    Ins Projekt-Gedächtnis übernehmen
                  </button>
                </div>
              </form>
            </z-panel>

            <z-panel title=".agent/memory.md bearbeiten">
              <div class="z-cluster" zPanelActions>
                <button zBtn="secondary" size="sm" (click)="loadMemory()">Neu laden</button>
                <button zBtn="primary" size="sm" [loading]="savingMemory()" (click)="saveMemory()" title="Speichern (Strg+S / Cmd+S)">
                  Memory speichern
                </button>
              </div>
              <textarea
                zInput
                class="ops-editor"
                [ngModel]="memoryContent()"
                (ngModelChange)="memoryContent.set($event)"
                (keydown)="onMemoryEditorKeydown($event)"
                placeholder="# Projekt-Gedächtnis&#10;&#10;- Wichtige Architektur-Entscheidungen, Build-Tipps und Konventionen..."
              ></textarea>
            </z-panel>
          </div>
        </z-tab-panel>
      </z-tab-group>
    }
  `,
})
export class RulesComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  activeTab = 'policies';
  readonly saving = signal(false);
  readonly savingMemory = signal(false);
  readonly presets = signal<RuleItem[]>([]);
  readonly promptPreview = signal<string>('');
  readonly ruleFiles = signal<RuleFile[]>([]);
  readonly selectedFileName = signal<string>('');
  readonly selectedFileContent = signal<string>('');
  readonly selectedFileProtected = signal<boolean>(false);
  readonly memoryContent = signal<string>('');
  readonly loadError = signal<string | null>(null);
  private loadedWorkspaceId: string | null = null;
  private loadSeq = 0;

  readonly policy = signal<PolicyConfig>({
    protectClaudeFiles: true,
    enforceSpoc: true,
    responseLanguage: 'de',
    commitStyle: 'conventional',
    requireTestsBeforeDone: true,
    requireHandoffUpdate: true,
    allowDirectPush: false,
    protectedPaths: ['.env', '.git/', 'secrets/'],
    blockedCommands: ['rm -rf /', 'git push --force'],
    customRules: [],
  });

  protectedPathsText = '.env, .git/, secrets/';
  blockedCommandsText = 'rm -rf /, git push --force';

  newTitle = '';
  newCategory = 'architecture';
  newSeverity: 'must' | 'should' = 'must';
  newInstruction = '';
  newRuleFileName = '';
  memCategory = 'Architektur';
  memEntry = '';

  private lastWorkspaceId: string | null = null;

  constructor() {
    void this.loadPresets();
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      if (wsId === this.lastWorkspaceId) return;
      this.lastWorkspaceId = wsId;
      if (wsId) {
        void this.loadAll(wsId);
      }
    });
  }

  async loadPresets(): Promise<void> {
    try {
      const res = await this.api.getRulePresets();
      this.presets.set(res.presets ?? []);
    } catch {
      // ignore
    }
  }

  async loadAll(workspaceId: string): Promise<void> {
    const seq = ++this.loadSeq;
    this.loadedWorkspaceId = null;
    this.loadError.set(null);
    try {
      const [polRes] = await Promise.all([
        this.api.getPolicies(workspaceId),
        this.loadRuleFiles(workspaceId, seq),
        this.loadMemory(workspaceId, seq),
      ]);
      if (seq !== this.loadSeq || !this.isCurrent(workspaceId)) return;
      this.applyLoadedPolicy(polRes.policy, polRes.promptPreview);
      this.loadedWorkspaceId = workspaceId;
    } catch {
      this.failLoad(workspaceId, 'Policies konnten nicht vom Server geladen werden.', seq);
    }
  }

  reload(): void {
    const id = this.state.selectedWorkspaceIdResolved();
    if (id) void this.loadAll(id);
  }

  private isCurrent(workspaceId: string): boolean {
    return this.state.selectedWorkspaceIdResolved() === workspaceId;
  }

  // Only the latest load may raise the banner; standalone sub-loads pass the current seq.
  private failLoad(workspaceId: string, message: string, seq: number): void {
    if (seq === this.loadSeq && this.isCurrent(workspaceId)) this.loadError.set(message);
  }

  // Saves PUT the full object; refuse them unless the current workspace was loaded cleanly.
  private canSave(workspaceId: string): boolean {
    if (!this.loadError() && this.loadedWorkspaceId === workspaceId) return true;
    this.toast.error('Speichern gesperrt: Daten dieses Workspaces sind nicht vollständig geladen.');
    return false;
  }

  async loadMemory(workspaceId?: string, seq = this.loadSeq): Promise<void> {
    const id = workspaceId ?? this.state.selectedWorkspace()?.id;
    if (!id) return;
    try {
      const mem = await this.api.getWorkspaceMemory(id);
      if (this.isCurrent(id)) this.memoryContent.set(mem.content ?? '');
    } catch {
      this.failLoad(id, 'Projekt-Gedächtnis (.agent/memory.md) konnte nicht geladen werden.', seq);
    }
  }

  async saveMemory(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.canSave(ws.id)) return;
    this.savingMemory.set(true);
    try {
      const mem = await this.api.saveWorkspaceMemory(ws.id, this.memoryContent());
      if (this.isCurrent(ws.id)) this.memoryContent.set(mem.content ?? '');
      this.toast.success('Projekt-Gedächtnis (.agent/memory.md) gespeichert.');
    } catch {
      this.toast.error('Memory konnte nicht gespeichert werden.');
    } finally {
      this.savingMemory.set(false);
    }
  }

  async appendMemory(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.memEntry.trim()) {
      this.toast.error('Bitte eine Erkenntnis eingeben.');
      return;
    }
    this.savingMemory.set(true);
    try {
      const mem = await this.api.appendWorkspaceMemory(ws.id, this.memCategory, this.memEntry.trim());
      if (this.isCurrent(ws.id)) this.memoryContent.set(mem.content ?? '');
      this.memEntry = '';
      this.toast.success('Learning im Projekt-Gedächtnis gespeichert.');
    } catch {
      this.toast.error('Eintrag konnte nicht hinzugefügt werden.');
    } finally {
      this.savingMemory.set(false);
    }
  }

  private applyLoadedPolicy(pol: PolicyConfig, preview: string): void {
    this.policy.set(pol);
    this.protectedPathsText = (pol.protectedPaths ?? []).join(', ');
    this.blockedCommandsText = (pol.blockedCommands ?? []).join(', ');
    this.promptPreview.set(preview);
  }

  patchPolicy(partial: Partial<PolicyConfig>): void {
    this.policy.update((curr) => ({ ...curr, ...partial }));
  }

  hasRule(id: string): boolean {
    return this.policy().customRules.some((r) => r.id === id);
  }

  addPreset(preset: RuleItem): void {
    if (this.hasRule(preset.id)) return;
    this.policy.update((curr) => ({
      ...curr,
      customRules: [...curr.customRules, { ...preset, enabled: true }],
    }));
    void this.savePolicy();
  }

  addCustomRule(): void {
    if (!this.newTitle.trim() || !this.newInstruction.trim()) {
      this.toast.error('Bitte Titel und Anweisung angeben.');
      return;
    }
    const item: RuleItem = {
      id: 'rule-' + Date.now().toString(36),
      title: this.newTitle.trim(),
      category: this.newCategory,
      severity: this.newSeverity,
      enabled: true,
      instruction: this.newInstruction.trim(),
    };
    this.policy.update((curr) => ({
      ...curr,
      customRules: [...curr.customRules, item],
    }));
    this.newTitle = '';
    this.newInstruction = '';
    void this.savePolicy();
  }

  toggleCustomRule(index: number, enabled: boolean): void {
    this.policy.update((curr) => ({
      ...curr,
      customRules: curr.customRules.map((r, i) => (i === index ? { ...r, enabled } : r)),
    }));
    void this.savePolicy();
  }

  async removeCustomRule(index: number): Promise<void> {
    const rule = this.policy().customRules[index];
    if (!rule) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Regel „${rule.title}“ entfernen?`,
        body: `Die aktive Workspace-Regel (${rule.severity === 'must' ? 'MUSS' : 'SOLL'} · ${rule.category}) wird aus den Policies entfernt und aus .agent/rules/ synchronisiert.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.policy.update((curr) => ({
      ...curr,
      customRules: curr.customRules.filter((r) => r.id !== rule.id),
    }));
    void this.savePolicy();
  }

  onPoliciesKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      if (!this.saving()) {
        void this.savePolicy();
      }
    }
  }

  onCustomRuleKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      event.preventDefault();
      this.addCustomRule();
    }
  }

  onRuleFileEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      void this.saveCurrentRuleFile();
    }
  }

  onMemoryEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      if (!this.savingMemory()) {
        void this.saveMemory();
      }
    }
  }

  async savePolicy(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws || !this.canSave(ws.id)) return;
    this.saving.set(true);
    try {
      const payload: PolicyConfig = {
        ...this.policy(),
        protectedPaths: this.splitCSV(this.protectedPathsText),
        blockedCommands: this.splitCSV(this.blockedCommandsText),
      };
      const res = await this.api.setPolicies(ws.id, payload);
      if (this.isCurrent(ws.id)) this.applyLoadedPolicy(res.policy, res.promptPreview);
      await this.loadRuleFiles(ws.id);
      this.toast.success('Regeln & Policies gespeichert und synchronisiert.');
    } catch {
      this.toast.error('Policies konnten nicht gespeichert werden.');
    } finally {
      this.saving.set(false);
    }
  }

  async loadRuleFiles(workspaceId?: string, seq = this.loadSeq): Promise<void> {
    const id = workspaceId ?? this.state.selectedWorkspace()?.id;
    if (!id) return;
    try {
      const res = await this.api.listRuleFiles(id);
      if (!this.isCurrent(id)) return;
      const list = res.rules ?? [];
      this.ruleFiles.set(list);
      if (list.length > 0) {
        const cur = list.find((f) => f.name === this.selectedFileName()) ?? list[0];
        this.selectedFileName.set(cur.name);
        this.selectedFileContent.set(cur.content);
        this.selectedFileProtected.set(cur.protected);
      } else {
        this.selectedFileName.set('');
        this.selectedFileContent.set('');
        this.selectedFileProtected.set(false);
      }
    } catch {
      this.failLoad(id, 'Regeldateien (.agent/rules/) konnten nicht geladen werden.', seq);
    }
  }

  selectRuleFile(name: string): void {
    this.selectedFileName.set(name);
    const found = this.ruleFiles().find((f) => f.name === name);
    this.selectedFileContent.set(found?.content ?? '');
    this.selectedFileProtected.set(Boolean(found?.protected));
  }

  createRuleFile(): void {
    const raw = this.newRuleFileName.trim();
    if (!raw) return;
    const name = raw.endsWith('.md') ? raw : `${raw}.md`;
    this.newRuleFileName = '';
    const template = `# ${name.replace('.md', '')}\n\n- Definiere hier verbindliche Projektregeln für alle Agenten.\n`;
    this.ruleFiles.update((list) => [...list, { name, path: `.agent/rules/${name}`, content: template, protected: false }]);
    this.selectedFileName.set(name);
    this.selectedFileContent.set(template);
    this.selectedFileProtected.set(false);
  }

  async saveCurrentRuleFile(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedFileName();
    if (!ws || !name || !this.canSave(ws.id)) return;
    try {
      await this.api.saveRuleFile(ws.id, name, this.selectedFileContent());
      await this.loadRuleFiles(ws.id);
      this.toast.success(`Regeldatei ${name} gespeichert.`);
    } catch {
      this.toast.error('Regeldatei konnte nicht gespeichert werden.');
    }
  }

  async deleteCurrentRuleFile(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedFileName();
    if (!ws || !name) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Regeldatei „${name}“ löschen?`,
        body: `Die Datei .agent/rules/${name} wird dauerhaft aus dem Workspace gelöscht. Dies lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    try {
      await this.api.deleteRuleFile(ws.id, name);
      this.selectedFileName.set('');
      await this.loadRuleFiles(ws.id);
      this.toast.show(`Regeldatei ${name} gelöscht.`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Löschen fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  private splitCSV(raw: string): string[] {
    return raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
  }
}
