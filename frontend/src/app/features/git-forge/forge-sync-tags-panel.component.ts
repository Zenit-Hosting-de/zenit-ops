import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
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
import type { TagResult } from '../../core/forge-sync.models';
import {
  authUsedBadgeStatus,
  authUsedLabel,
  shortSha,
} from './git-forge-ui.util';

@Component({
  selector: 'app-forge-sync-tags-panel',
  standalone: true,
  imports: [
    FormsModule,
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
  templateUrl: './forge-sync-tags-panel.component.html',
  styleUrl: './forge-sync-tags-panel.component.css',
})
export class ForgeSyncTagsPanelComponent {
  readonly localTags = input<string[]>([]);
  readonly latestTag = input<string>('');
  readonly tagName = input<string>('');
  readonly tagMessage = input<string>('');
  readonly tagAnnotated = input<boolean>(true);
  readonly tagPush = input<boolean>(true);
  readonly creatingTag = input<boolean>(false);
  readonly canCreateTag = input<boolean>(false);
  readonly lastTagResult = input<TagResult | null>(null);

  readonly tagNameChange = output<string>();
  readonly tagMessageChange = output<string>();
  readonly tagAnnotatedChange = output<boolean>();
  readonly tagPushChange = output<boolean>();
  readonly createTag = output<void>();
  readonly clearLastTagResult = output<void>();

  readonly authUsedBadgeStatus = authUsedBadgeStatus;
  readonly authUsedLabel = authUsedLabel;
  readonly shortSha = shortSha;
}
