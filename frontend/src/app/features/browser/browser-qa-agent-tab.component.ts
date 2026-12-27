import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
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
} from 'zenit-ui';
import {
  LayerConfig,
  ModelOption,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  EFFORT_OPTIONS,
  MCP_BROWSER_TOOLS,
  QA_FOCUS_CHIPS,
  isQaModelInList,
  resolveQaAvailableModels,
} from './browser.constants';

@Component({
  selector: 'app-browser-qa-agent-tab',
  imports: [
    FormsModule,
    RouterLink,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './browser-qa-agent-tab.component.html',
  styleUrl: './browser-qa-agent-tab.component.css',
})
export class BrowserQaAgentTabComponent {
  readonly workspace = input<Workspace | null>(null);
  readonly providers = input<readonly ProviderStatus[]>([]);
  readonly activeProvider = input<string>('');
  readonly qaUrl = input.required<string>();
  readonly qaLayerId = input<string>('');
  readonly qaFocus = input<string>('');
  readonly qaProvider = input<string>('');
  readonly qaModel = input<string>('');
  readonly qaEffort = input<string>('');
  readonly qaRunSmokeFirst = input<boolean>(true);
  readonly launchingQa = input<boolean>(false);

  readonly qaUrlChange = output<string>();
  readonly qaLayerIdChange = output<string>();
  readonly qaFocusChange = output<string>();
  readonly qaProviderChange = output<string>();
  readonly qaModelChange = output<string>();
  readonly qaEffortChange = output<string>();
  readonly qaRunSmokeFirstChange = output<boolean>();
  readonly launchRequest = output<void>();

  readonly qaFocusChips = QA_FOCUS_CHIPS;
  readonly mcpBrowserTools = MCP_BROWSER_TOOLS;
  readonly effortOptions = EFFORT_OPTIONS;

  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.workspace()?.layers ?? [],
  );

  readonly effectiveQaProvider = computed<string>(() => {
    const explicit = this.qaProvider().trim();
    if (explicit) return explicit;
    return this.workspace()?.defaultProvider || this.activeProvider() || '';
  });

  readonly qaAvailableModels = computed<ModelOption[]>(() =>
    resolveQaAvailableModels(this.providers(), this.effectiveQaProvider()),
  );

  readonly qaModelInList = computed<boolean>(() =>
    isQaModelInList(this.qaAvailableModels(), this.qaModel()),
  );

  applyFocusChip(chip: string): void {
    this.qaFocusChange.emit(chip);
  }

  onQaProviderChange(provider: string): void {
    this.qaProviderChange.emit(provider);
    const effective =
      provider.trim() ||
      this.workspace()?.defaultProvider ||
      this.activeProvider() ||
      '';
    const models = resolveQaAvailableModels(this.providers(), effective);
    if (provider === 'antigravity') {
      const hasNeon = models.some((m) => m.id === 'gemini-4-neon');
      this.qaModelChange.emit(hasNeon ? 'gemini-4-neon' : models[0]?.id ?? '');
      if (!this.qaEffort()) {
        this.qaEffortChange.emit('high');
      }
      return;
    }
    if (
      this.qaModel() &&
      models.length > 0 &&
      !models.some((m) => m.id === this.qaModel())
    ) {
      this.qaModelChange.emit('');
    }
  }
}
