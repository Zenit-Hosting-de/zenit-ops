import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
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
  ZSetting,
  ZTabGroup,
  ZTabPanel,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { PolicyConfig, RuleFile, RuleItem } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  MEMORY_CATEGORY_OPTIONS,
  RULE_CATEGORY_OPTIONS,
  RULE_SEVERITY_OPTIONS,
  RuleSeverity,
  RulesTab,
  addPresetRule,
  buildPolicySavePayload,
  createCustomRule,
  createDefaultPolicy,
  createRuleFileDraft,
  formatCsvList,
  formatRulesPageSubtitle,
  hasRuleById,
  isCommitStyle,
  isResponseLanguage,
  isRulesTab,
  isSaveShortcut,
  isSubmitShortcut,
  removeRuleById,
  resolveSelectedRuleFile,
  ruleSeverityBadgeStatus,
  ruleSeverityLabel,
  toggleRuleAt,
} from './rules-ui.util';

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
    ZEmptyAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './rules.component.html',
  styleUrl: './rules.component.css',
})
export class RulesComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  readonly categoryOptions = RULE_CATEGORY_OPTIONS;
  readonly severityOptions = RULE_SEVERITY_OPTIONS;
  readonly memoryCategoryOptions = MEMORY_CATEGORY_OPTIONS;
  readonly severityBadge = ruleSeverityBadgeStatus;
  readonly severityLabel = ruleSeverityLabel;

  readonly activeTab = signal<RulesTab>('policies');
  readonly saving = signal(false);
  readonly savingMemory = signal(false);
  readonly presets = signal<RuleItem[]>([]);
  readonly promptPreview = signal<string>('');
  readonly ruleFiles = signal<RuleFile[]>([]);
  readonly selectedFileName = signal<string>('');
  readonly selectedFileContent = signal<string>('');
  readonly selectedFileProtected = signal<boolean>(false);
  readonly memoryContent = signal<string>('');
  readonly policy = signal<PolicyConfig>(createDefaultPolicy());

  readonly pageSubtitle = computed(() => formatRulesPageSubtitle(this.state.selectedWorkspace()));
  readonly activeRulesCount = computed(() => this.policy().customRules.length);

  protectedPathsText = formatCsvList(this.policy().protectedPaths);
  blockedCommandsText = formatCsvList(this.policy().blockedCommands);

  newTitle = '';
  newCategory = 'architecture';
  newSeverity: RuleSeverity = 'must';
  newInstruction = '';
  newRuleFileName = '';
  memCategory = 'Architektur';
  memEntry = '';

  private lastWorkspaceId: string | null = null;
  private policiesReqSeq = 0;
  private ruleFilesReqSeq = 0;
  private memoryReqSeq = 0;

  constructor() {
    void this.loadPresets();
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.lastWorkspaceId) return;
        this.lastWorkspaceId = wsId;
        this.policiesReqSeq++;
        this.ruleFilesReqSeq++;
        this.memoryReqSeq++;
        if (wsId) {
          void this.loadAll(wsId);
        }
      });
    });
  }

  onTabChange(value: string): void {
    if (isRulesTab(value)) {
      this.activeTab.set(value);
    }
  }

  onResponseLanguageChange(value: string): void {
    if (isResponseLanguage(value)) {
      this.patchPolicy({ responseLanguage: value });
    }
  }

  onCommitStyleChange(value: string): void {
    if (isCommitStyle(value)) {
      this.patchPolicy({ commitStyle: value });
    }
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
    const seq = ++this.policiesReqSeq;
    try {
      const [polRes] = await Promise.all([
        this.api.getPolicies(workspaceId),
        this.loadRuleFiles(workspaceId),
        this.loadMemory(workspaceId),
      ]);
      if (seq !== this.policiesReqSeq || this.state.selectedWorkspaceIdResolved() !== workspaceId) {
        return;
      }
      this.applyLoadedPolicy(polRes.policy, polRes.promptPreview);
    } catch {
      // ignore
    }
  }

  async loadMemory(workspaceId?: string): Promise<void> {
    const id = workspaceId ?? this.state.selectedWorkspace()?.id;
    if (!id) return;
    const seq = ++this.memoryReqSeq;
    try {
      const mem = await this.api.getWorkspaceMemory(id);
      if (seq !== this.memoryReqSeq || this.state.selectedWorkspaceIdResolved() !== id) {
        return;
      }
      this.memoryContent.set(mem.content ?? '');
    } catch {
      if (seq !== this.memoryReqSeq || this.state.selectedWorkspaceIdResolved() !== id) {
        return;
      }
      this.memoryContent.set('');
    }
  }

  async saveMemory(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.savingMemory.set(true);
    try {
      const mem = await this.api.saveWorkspaceMemory(ws.id, this.memoryContent());
      this.memoryContent.set(mem.content ?? '');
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
      this.memoryContent.set(mem.content ?? '');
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
    this.protectedPathsText = formatCsvList(pol.protectedPaths);
    this.blockedCommandsText = formatCsvList(pol.blockedCommands);
    this.promptPreview.set(preview);
  }

  patchPolicy(partial: Partial<PolicyConfig>): void {
    this.policy.update((curr) => ({ ...curr, ...partial }));
  }

  hasRule(id: string): boolean {
    return hasRuleById(this.policy().customRules, id);
  }

  addPreset(preset: RuleItem): void {
    if (this.hasRule(preset.id)) return;
    this.policy.update((curr) => ({
      ...curr,
      customRules: addPresetRule(curr.customRules, preset),
    }));
    void this.savePolicy();
  }

  addCustomRule(): void {
    const item = createCustomRule({
      title: this.newTitle,
      category: this.newCategory,
      severity: this.newSeverity,
      instruction: this.newInstruction,
    });
    if (!item) {
      this.toast.error('Bitte Titel und Anweisung angeben.');
      return;
    }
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
      customRules: toggleRuleAt(curr.customRules, index, enabled),
    }));
    void this.savePolicy();
  }

  async removeCustomRule(index: number): Promise<void> {
    const rule = this.policy().customRules[index];
    if (!rule) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Regel „${rule.title}“ entfernen?`,
        body: `Die aktive Workspace-Regel (${ruleSeverityLabel(rule.severity)} · ${rule.category}) wird aus den Policies entfernt und aus .agent/rules/ synchronisiert.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.policy.update((curr) => ({
      ...curr,
      customRules: removeRuleById(curr.customRules, rule.id),
    }));
    void this.savePolicy();
  }

  onPoliciesKeydown(event: KeyboardEvent): void {
    if (isSaveShortcut(event)) {
      event.preventDefault();
      if (!this.saving()) {
        void this.savePolicy();
      }
    }
  }

  onCustomRuleKeydown(event: KeyboardEvent): void {
    if (isSubmitShortcut(event)) {
      event.preventDefault();
      this.addCustomRule();
    }
  }

  onRuleFileEditorKeydown(event: KeyboardEvent): void {
    if (isSaveShortcut(event)) {
      event.preventDefault();
      void this.saveCurrentRuleFile();
    }
  }

  onMemoryEditorKeydown(event: KeyboardEvent): void {
    if (isSaveShortcut(event)) {
      event.preventDefault();
      if (!this.savingMemory()) {
        void this.saveMemory();
      }
    }
  }

  async savePolicy(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.saving.set(true);
    try {
      const payload = buildPolicySavePayload(
        this.policy(),
        this.protectedPathsText,
        this.blockedCommandsText,
      );
      const res = await this.api.setPolicies(ws.id, payload);
      this.applyLoadedPolicy(res.policy, res.promptPreview);
      await this.loadRuleFiles(ws.id);
      this.toast.success('Regeln & Policies gespeichert und synchronisiert.');
    } catch {
      this.toast.error('Policies konnten nicht gespeichert werden.');
    } finally {
      this.saving.set(false);
    }
  }

  async loadRuleFiles(workspaceId?: string): Promise<void> {
    const id = workspaceId ?? this.state.selectedWorkspace()?.id;
    if (!id) return;
    const seq = ++this.ruleFilesReqSeq;
    try {
      const res = await this.api.listRuleFiles(id);
      if (seq !== this.ruleFilesReqSeq || this.state.selectedWorkspaceIdResolved() !== id) {
        return;
      }
      const list = res.rules ?? [];
      this.ruleFiles.set(list);
      const cur = resolveSelectedRuleFile(list, this.selectedFileName());
      if (cur) {
        this.selectedFileName.set(cur.name);
        this.selectedFileContent.set(cur.content);
        this.selectedFileProtected.set(cur.protected);
      } else {
        this.selectedFileName.set('');
        this.selectedFileContent.set('');
        this.selectedFileProtected.set(false);
      }
    } catch {
      // ignore
    }
  }

  selectRuleFile(name: string): void {
    this.selectedFileName.set(name);
    const found = this.ruleFiles().find((f) => f.name === name);
    this.selectedFileContent.set(found?.content ?? '');
    this.selectedFileProtected.set(Boolean(found?.protected));
  }

  createRuleFile(): void {
    const draft = createRuleFileDraft(this.newRuleFileName);
    if (!draft) return;
    this.newRuleFileName = '';
    this.ruleFiles.update((list) => [...list, draft]);
    this.selectedFileName.set(draft.name);
    this.selectedFileContent.set(draft.content);
    this.selectedFileProtected.set(false);
  }

  async saveCurrentRuleFile(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    const name = this.selectedFileName();
    if (!ws || !name) return;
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
      this.toast.error(extractError(err, 'Löschen fehlgeschlagen.'));
    }
  }
}
