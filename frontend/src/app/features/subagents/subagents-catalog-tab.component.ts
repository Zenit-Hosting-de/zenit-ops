import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { SubagentCategoryMeta, SubagentTemplate } from '../../core/subagents-api.service';
import {
  accessBadgeStatus,
  filterCatalogTemplates,
  formatModelEffort,
  modelBadgeStatus,
  resolveCategoryLabel,
} from './subagents-ui.util';

@Component({
  selector: 'app-subagents-catalog-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZInput,
    ZEmptyState,
    ZEmptyAction,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './subagents-catalog-tab.component.html',
  styleUrl: './subagents-catalog-tab.component.css',
})
export class SubagentsCatalogTabComponent {
  readonly templates = input.required<readonly SubagentTemplate[]>();
  readonly categories = input.required<readonly SubagentCategoryMeta[]>();
  readonly installedIds = input.required<ReadonlySet<string>>();
  readonly loading = input.required<boolean>();
  readonly category = input.required<string>();
  readonly search = input.required<string>();
  readonly installingBulk = input.required<'' | 'analysis' | 'all'>();
  readonly installingTemplateId = input.required<string>();
  readonly quickLaunchingId = input.required<string>();

  readonly categoryChange = output<string>();
  readonly searchChange = output<string>();
  readonly resetFilters = output<void>();
  readonly installAnalysis = output<void>();
  readonly installAll = output<void>();
  readonly installTemplate = output<SubagentTemplate>();
  readonly configureTemplate = output<SubagentTemplate>();
  readonly openAgentEditor = output<string>();
  readonly quickLaunch = output<SubagentTemplate>();

  readonly filteredTemplates = computed<SubagentTemplate[]>(() =>
    filterCatalogTemplates(this.templates(), this.category(), this.search()),
  );

  readonly accessBadgeStatus = accessBadgeStatus;
  readonly modelBadgeStatus = modelBadgeStatus;
  readonly formatModelEffort = formatModelEffort;
  readonly categoryLabel = resolveCategoryLabel;

  isInstalled(id: string): boolean {
    return this.installedIds().has(id.toLowerCase());
  }

  categoryCount(catId: string): number {
    return this.templates().filter((t) => t.category === catId).length;
  }
}
