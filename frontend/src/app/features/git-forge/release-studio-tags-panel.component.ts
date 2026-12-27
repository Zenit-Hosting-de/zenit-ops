import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type { ForgeRelease } from '../../core/forge.models';
import { formatForgeDate, truncateText } from './git-forge-ui.util';

@Component({
  selector: 'app-release-studio-tags-panel',
  standalone: true,
  imports: [ZAlert, ZBadge, ZButton, ZIcon, ZPanel, ZPanelActions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './release-studio-tags-panel.component.html',
  styleUrl: './release-studio-tags-panel.component.css',
})
export class ReleaseStudioTagsPanelComponent {
  readonly localTags = input<readonly string[]>([]);
  readonly remoteReleases = input<readonly ForgeRelease[]>([]);
  readonly remoteReleasesError = input<string>('');

  readonly formatDate = formatForgeDate;
  readonly truncate = truncateText;

  readonly remoteReleaseTagSet = computed<Set<string>>(() => {
    return new Set(this.remoteReleases().map((r) => r.tagName));
  });

  readonly localTagSet = computed<Set<string>>(() => {
    return new Set(this.localTags());
  });

  readonly unpublishedLocalTagsCount = computed<number>(() => {
    const remoteSet = this.remoteReleaseTagSet();
    return this.localTags().filter((tag) => !remoteSet.has(tag)).length;
  });

  isTagPublishedRemotely(tag: string): boolean {
    return this.remoteReleaseTagSet().has(tag);
  }

  hasLocalTag(tag: string): boolean {
    return this.localTagSet().has(tag);
  }
}
