import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToggle,
} from 'zenit-ui';
import type {
  DetectedForgeRepo,
  ForgeConnectionTestResult,
  ForgeInstance,
  ForgeProvider,
} from '../../core/forge.models';
import { GitForgeReposDetectedComponent } from './git-forge-repos-detected.component';
import { authSourceLabel, providerBadgeStatus, providerLabel } from './git-forge-ui.util';

export interface ForgeInstanceFormDraft {
  provider: ForgeProvider;
  name: string;
  baseUrl: string;
  apiBaseUrl: string;
  token: string;
  defaultNamespace: string;
  insecureSkipVerify: boolean;
  isDefault: boolean;
}

export function defaultForgeInstanceFormDraft(): ForgeInstanceFormDraft {
  return {
    provider: 'github',
    name: '',
    baseUrl: 'https://github.com',
    apiBaseUrl: '',
    token: '',
    defaultNamespace: '',
    insecureSkipVerify: false,
    isDefault: false,
  };
}

@Component({
  selector: 'app-git-forge-instances-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
    ZToggle,
    GitForgeReposDetectedComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-instances-tab.component.html',
  styleUrl: './git-forge-instances-tab.component.css',
})
export class GitForgeInstancesTabComponent {
  readonly instances = input.required<readonly ForgeInstance[]>();
  readonly loadingInstances = input.required<boolean>();
  readonly savingInstance = input.required<boolean>();
  readonly testingInstanceId = input<string | null>(null);
  readonly deletingInstanceId = input<string | null>(null);
  readonly lastTestResult = input<ForgeConnectionTestResult | null>(null);
  readonly editingInstanceId = input<string | null>(null);
  readonly instanceForm = input.required<ForgeInstanceFormDraft>();
  readonly workspaceId = input<string>('');
  readonly detectedRepos = input.required<readonly DetectedForgeRepo[]>();
  readonly detectingWorkspace = input.required<boolean>();
  readonly activeDetected = input<DetectedForgeRepo | null>(null);

  readonly dismissTestResult = output<void>();
  readonly providerChange = output<ForgeProvider>();
  readonly instanceFormPatch = output<Partial<ForgeInstanceFormDraft>>();
  readonly saveInstance = output<void>();
  readonly cancelEdit = output<void>();
  readonly reloadInstances = output<void>();
  readonly testInstance = output<ForgeInstance>();
  readonly editInstance = output<ForgeInstance>();
  readonly deleteInstance = output<ForgeInstance>();
  readonly redetectWorkspace = output<string>();
  readonly selectLayer = output<string>();

  readonly providerLabel = providerLabel;
  readonly providerBadgeStatus = providerBadgeStatus;
  readonly authSourceLabel = authSourceLabel;

  patchForm(update: Partial<ForgeInstanceFormDraft>): void {
    this.instanceFormPatch.emit(update);
  }
}
