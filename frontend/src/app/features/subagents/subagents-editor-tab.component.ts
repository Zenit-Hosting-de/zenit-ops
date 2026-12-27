import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  linkedSignal,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToggle,
} from 'zenit-ui';
import {
  SUBAGENT_CATEGORY_META,
  SubagentAgentFile,
} from '../../core/subagents-api.service';
import { RuleFile } from '../../core/models';
import {
  ICON_PRESETS,
  MCP_TOOL_PRESETS,
  MODEL_QUICK_PRESETS,
  SubagentEditorDraft,
  accessBadgeStatus,
  filterInstalledAgents,
  mergeUniqueStrings,
  modelBadgeStatus,
  parseCommaList,
  stripMd,
} from './subagents-ui.util';

@Component({
  selector: 'app-subagents-editor-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZField,
    ZInput,
    ZSelect,
    ZToggle,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subagents-editor-tab.component.html',
  styleUrl: './subagents-editor-tab.component.css',
})
export class SubagentsEditorTabComponent {
  readonly workspaceAgents = input.required<readonly SubagentAgentFile[]>();
  readonly availableRuleFiles = input.required<readonly RuleFile[]>();
  readonly editorSearch = input.required<string>();
  readonly selectedAgentId = input.required<string>();
  readonly isNewDraft = input.required<boolean>();
  readonly draft = input.required<SubagentEditorDraft>();
  readonly draftRevision = input<number>(0);
  readonly savingSpec = input.required<boolean>();
  readonly deletingSpec = input.required<boolean>();
  readonly testingSpec = input.required<boolean>();

  readonly editorSearchChange = output<string>();
  readonly goToCatalog = output<void>();
  readonly startNew = output<void>();
  readonly selectAgent = output<SubagentAgentFile>();
  readonly draftChange = output<SubagentEditorDraft>();
  readonly saveSpec = output<void>();
  readonly duplicateSpec = output<void>();
  readonly testSpec = output<void>();
  readonly deleteSpec = output<void>();

  readonly allCategories = SUBAGENT_CATEGORY_META;
  readonly iconPresets = ICON_PRESETS;
  readonly mcpToolPresets = MCP_TOOL_PRESETS;
  readonly modelQuickPresets = MODEL_QUICK_PRESETS;

  readonly mcpToolDraft = signal<string>('');
  readonly ruleDraft = signal<string>('');

  readonly filteredInstalledAgents = computed<SubagentAgentFile[]>(() =>
    filterInstalledAgents(this.workspaceAgents(), this.editorSearch()),
  );

  readonly stripMd = stripMd;
  readonly accessBadgeStatus = accessBadgeStatus;
  readonly modelBadgeStatus = modelBadgeStatus;

  constructor() {
    effect(() => {
      this.draftRevision();
      untracked(() => {
        this.mcpToolDraft.set('');
        this.ruleDraft.set('');
      });
    });
  }

  private readonly localDraft = linkedSignal(() => this.draft());

  patchDraft(patch: Partial<SubagentEditorDraft>): void {
    const next = { ...this.localDraft(), ...patch };
    this.localDraft.set(next);
    this.draftChange.emit(next);
  }

  onAccessChange(access: string): void {
    if (access === 'read-only') {
      this.patchDraft({ access, worktree: false });
    } else if (access === 'worktree-write') {
      this.patchDraft({ access, worktree: true });
    } else {
      this.patchDraft({ access });
    }
  }

  applyModelPreset(provider: string, model: string, effort: string): void {
    this.patchDraft({ provider, model, effort });
  }

  addMcpToolDraft(): void {
    const parts = parseCommaList(this.mcpToolDraft());
    if (parts.length === 0) return;
    this.patchDraft({
      allowedMcpTools: mergeUniqueStrings(this.draft().allowedMcpTools, parts),
    });
    this.mcpToolDraft.set('');
  }

  removeMcpTool(tool: string): void {
    this.patchDraft({
      allowedMcpTools: this.draft().allowedMcpTools.filter((t) => t !== tool),
    });
  }

  clearMcpTools(): void {
    this.patchDraft({ allowedMcpTools: [] });
  }

  applyMcpToolPreset(tools: readonly string[]): void {
    this.patchDraft({
      allowedMcpTools: mergeUniqueStrings(this.draft().allowedMcpTools, tools),
    });
  }

  addRuleDraft(): void {
    const parts = parseCommaList(this.ruleDraft());
    if (parts.length === 0) return;
    this.patchDraft({
      rules: mergeUniqueStrings(this.draft().rules, parts),
    });
    this.ruleDraft.set('');
  }

  addRule(ruleName: string): void {
    const trimmed = ruleName.trim();
    if (!trimmed) return;
    this.patchDraft({
      rules: mergeUniqueStrings(this.draft().rules, [trimmed]),
    });
  }

  removeRule(ruleName: string): void {
    this.patchDraft({
      rules: this.draft().rules.filter((r) => r !== ruleName),
    });
  }

  onEditorKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
      event.preventDefault();
      if (!this.savingSpec()) {
        this.saveSpec.emit();
      }
    }
  }
}
