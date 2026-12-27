import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSkeleton,
} from 'zenit-ui';
import { DoctorReport } from '../../core/models';
import {
  CLI_QUICK_SNIPPETS,
  CliSnippet,
  DoctorCategoryGroup,
  buildDoctorGroups,
  doctorStatusBadge,
  doctorStatusLabel,
  formatDoctorTimestamp,
} from './providers-ui.util';

@Component({
  selector: 'app-providers-doctor-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon, ZSkeleton, ZAlert, ZDisclosure],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers-doctor-panel.component.html',
  styleUrl: './providers-doctor-panel.component.css',
})
export class ProvidersDoctorPanelComponent {
  readonly doctorReport = input<DoctorReport | null>(null);
  readonly loadingDoctor = input.required<boolean>();
  readonly doctorError = input.required<string>();
  readonly copiedCliId = input<string | null>(null);
  readonly cliSnippets = input<readonly CliSnippet[]>(CLI_QUICK_SNIPPETS);

  readonly refreshDoctor = output<void>();
  readonly copySnippet = output<CliSnippet>();

  readonly doctorGroups = computed<DoctorCategoryGroup[]>(() =>
    buildDoctorGroups(this.doctorReport()),
  );

  readonly doctorStatusBadge = doctorStatusBadge;
  readonly doctorStatusLabel = doctorStatusLabel;
  readonly formatDoctorTimestamp = formatDoctorTimestamp;
}
