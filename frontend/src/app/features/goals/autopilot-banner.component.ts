import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZButton, ZField, ZIcon, ZInput, ZSelect, ZToggle } from 'zenit-ui';
import { AutopilotConfig } from '../../core/autopilot.models';
import {
  formatConfigSummary,
  formatProtectedBranches,
  parseProtectedBranches,
} from './goals-ui.util';

@Component({
  selector: 'app-autopilot-banner',
  standalone: true,
  imports: [FormsModule, ZBadge, ZButton, ZField, ZIcon, ZInput, ZSelect, ZToggle],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './autopilot-banner.component.html',
  styleUrl: './autopilot-banner.component.css',
})
export class AutopilotBannerComponent {
  readonly autopilot = input.required<AutopilotConfig>();
  readonly activeRuns = input.required<number>();
  readonly queuedTasks = input.required<number>();
  readonly activeGoalsCount = input.required<number>();
  readonly totalGoalsCount = input.required<number>();
  readonly lastActionMessage = input<string>('');
  readonly savingConfig = input<boolean>(false);
  readonly ticking = input<boolean>(false);
  readonly showConfig = input<boolean>(false);

  readonly toggleEnabled = output<boolean>();
  readonly configPatch = output<Partial<AutopilotConfig>>();
  readonly runTick = output<void>();
  readonly showConfigChange = output<boolean>();

  readonly configSummary = computed(() => formatConfigSummary(this.autopilot()));

  readonly formatProtectedBranches = formatProtectedBranches;

  onMaxConcurrentChange(value: number | string): void {
    this.configPatch.emit({ maxConcurrentPipelines: +value });
  }

  onMaxFixLoopsChange(value: number | string): void {
    this.configPatch.emit({ maxVerifierFixLoops: +value });
  }

  updateAutoMergeTarget(event: Event): void {
    const value = (event.target as HTMLInputElement | null)?.value?.trim() || 'develop';
    this.configPatch.emit({ autoMergeTargetBranch: value });
  }

  updateProtectedBranches(event: Event): void {
    const raw = (event.target as HTMLInputElement | null)?.value ?? '';
    this.configPatch.emit({ protectedBranches: parseProtectedBranches(raw) });
  }
}
