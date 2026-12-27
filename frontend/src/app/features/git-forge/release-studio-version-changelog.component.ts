import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type { ChangelogResult } from '../../core/forge-sync.models';
import type { BumpChoiceKey, BumpOptionButton } from './git-forge-ui.util';

@Component({
  selector: 'app-release-studio-version-changelog',
  standalone: true,
  imports: [
    FormsModule,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './release-studio-version-changelog.component.html',
  styleUrl: './release-studio-version-changelog.component.css',
})
export class ReleaseStudioVersionChangelogComponent {
  readonly changelog = input.required<ChangelogResult>();
  readonly branch = input<string>('');
  readonly bumpButtons = input.required<readonly BumpOptionButton[]>();
  readonly selectedBump = input.required<BumpChoiceKey>();
  readonly tagName = input.required<string>();
  readonly releaseName = input.required<string>();
  readonly targetRef = input.required<string>();
  readonly releaseBody = input.required<string>();
  readonly regeneratingChangelog = input<boolean>(false);
  readonly showExistingChangelog = input<boolean>(false);

  readonly selectBump = output<BumpOptionButton>();
  readonly tagNameChange = output<string>();
  readonly releaseNameChange = output<string>();
  readonly targetRefChange = output<string>();
  readonly releaseBodyChange = output<string>();
  readonly regenerate = output<void>();
  readonly toggleExistingChangelog = output<void>();
  readonly closeExistingChangelog = output<void>();
  readonly resetBody = output<void>();
}
