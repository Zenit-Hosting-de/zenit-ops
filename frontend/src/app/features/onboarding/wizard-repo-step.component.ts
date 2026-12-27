import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
} from 'zenit-ui';
import {
  DetectedSolutionGroup,
  DirEntry,
  FSBrowseResult,
  ProviderStatus,
  Workspace,
} from '../../core/models';
import {
  DraftSolutionRepo,
  RepoProviderChangeEvent,
  RepoRoleChangeEvent,
  SolutionRepoRole,
  filterScannedRepos,
  isPathSelected,
} from './onboarding-ui.util';

@Component({
  selector: 'app-wizard-repo-step',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZInput,
    ZSegment,
    ZSelect,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './wizard-repo-step.component.html',
  styleUrl: './wizard-repo-step.component.css',
})
export class WizardRepoStepComponent {
  readonly modeOptions = input.required<ZSegmentOption[]>();
  readonly wizardMode = input.required<string>();
  readonly solutionGroups = input.required<readonly DetectedSolutionGroup[]>();
  readonly workspaces = input.required<readonly Workspace[]>();
  readonly providers = input.required<readonly ProviderStatus[]>();
  readonly solutionRepos = input.required<readonly DraftSolutionRepo[]>();
  readonly browseResult = input.required<FSBrowseResult | null>();
  readonly manualPath = input.required<string>();
  readonly repoFilter = input.required<string>();
  readonly scannedRepos = input.required<readonly DirEntry[]>();
  readonly scanningRepos = input.required<boolean>();
  readonly submitting = input.required<boolean>();
  readonly selectedSinglePath = input.required<string>();

  readonly wizardModeChange = output<string>();
  readonly manualPathChange = output<string>();
  readonly repoFilterChange = output<string>();
  readonly quickSetupGroup = output<DetectedSolutionGroup>();
  readonly loadGroupIntoWizard = output<DetectedSolutionGroup>();
  readonly pickExistingWorkspace = output<string>();
  readonly expressFinishCart = output<void>();
  readonly proceedToIntegration = output<void>();
  readonly repoRoleChange = output<RepoRoleChangeEvent>();
  readonly repoProviderChange = output<RepoProviderChangeEvent>();
  readonly removeRepo = output<number>();
  readonly browsePath = output<string>();
  readonly addAllBrowsedRepos = output<void>();
  readonly pickDirEntry = output<DirEntry>();

  readonly browsedGitRepos = computed<DirEntry[]>(() => {
    const dirs = this.browseResult()?.directories ?? [];
    return dirs.filter((d) => d.isGitRepo);
  });

  readonly filteredScannedRepos = computed<DirEntry[]>(() =>
    filterScannedRepos(this.scannedRepos(), this.repoFilter()),
  );

  checkPathSelected(path: string): boolean {
    return isPathSelected(
      path,
      this.wizardMode(),
      this.solutionRepos(),
      this.selectedSinglePath(),
    );
  }

  onRoleChange(index: number, role: SolutionRepoRole): void {
    this.repoRoleChange.emit({ index, role });
  }

  onProviderChange(index: number, provider: string): void {
    this.repoProviderChange.emit({ index, provider });
  }
}
