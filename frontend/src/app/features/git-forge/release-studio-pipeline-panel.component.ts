import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type {
  PublishReleaseResult,
  TagResult,
} from '../../core/forge-sync.models';
import type { LayerConfig } from '../../core/models';
import {
  authUsedLabel,
  shortSha,
  stepBadgeStatus,
  stepLabel,
  stepStatusLabel,
} from './git-forge-ui.util';

@Component({
  selector: 'app-release-studio-pipeline-panel',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './release-studio-pipeline-panel.component.html',
  styleUrl: './release-studio-pipeline-panel.component.css',
})
export class ReleaseStudioPipelinePanelComponent {
  readonly dirtyCount = input<number>(0);
  readonly activeLayerConfig = input<LayerConfig | null>(null);
  readonly tagName = input<string>('');
  readonly enabledStepCount = input<number>(0);
  readonly writeChangelogFile = input<boolean>(true);
  readonly commitChangelog = input<boolean>(true);
  readonly pushBranch = input<boolean>(true);
  readonly createTag = input<boolean>(true);
  readonly pushTag = input<boolean>(true);
  readonly publishForgeRelease = input<boolean>(true);
  readonly draft = input<boolean>(false);
  readonly prerelease = input<boolean>(false);
  readonly useTokenHttps = input<boolean>(false);
  readonly commitMessage = input<string>('');
  readonly publishing = input<boolean>(false);
  readonly canPublish = input<boolean>(false);
  readonly creatingTagOnly = input<boolean>(false);
  readonly canCreateTagOnly = input<boolean>(false);
  readonly lastTagResult = input<TagResult | null>(null);
  readonly publishResult = input<PublishReleaseResult | null>(null);

  readonly writeChangelogFileChange = output<boolean>();
  readonly commitChangelogChange = output<boolean>();
  readonly pushBranchChange = output<boolean>();
  readonly createTagChange = output<boolean>();
  readonly pushTagChange = output<boolean>();
  readonly publishForgeReleaseChange = output<boolean>();
  readonly draftChange = output<boolean>();
  readonly prereleaseChange = output<boolean>();
  readonly useTokenHttpsChange = output<boolean>();
  readonly commitMessageChange = output<string>();
  readonly publish = output<void>();
  readonly createTagOnly = output<void>();

  readonly shortSha = shortSha;
  readonly authLabel = authUsedLabel;
  readonly stepBadgeStatus = stepBadgeStatus;
  readonly stepStatusLabel = stepStatusLabel;
  readonly stepLabel = stepLabel;
}
