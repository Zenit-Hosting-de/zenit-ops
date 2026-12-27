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
  ZSpecList,
} from 'zenit-ui';
import {
  ExtendedDaemonStatus,
  buildDaemonSpecs,
  daemonModeLabel,
  daemonStatusBadgeStatus,
  daemonStatusBadgeText,
  formatDaemonLogsSummary,
  isBackgroundDaemonRunning,
} from './providers-ui.util';

@Component({
  selector: 'app-providers-daemon-panel',
  standalone: true,
  imports: [
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZSpecList,
    ZDisclosure,
    ZAlert,
    ZSkeleton,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers-daemon-panel.component.html',
  styleUrl: './providers-daemon-panel.component.css',
})
export class ProvidersDaemonPanelComponent {
  readonly daemonStatus = input<ExtendedDaemonStatus | null>(null);
  readonly togglingAutostart = input.required<boolean>();
  readonly daemonLogsOpen = input.required<boolean>();
  readonly daemonLogs = input.required<string>();
  readonly daemonLogsLineCount = input.required<number>();
  readonly daemonLogsPath = input.required<string>();
  readonly daemonLogsLoaded = input.required<boolean>();
  readonly loadingDaemonLogs = input.required<boolean>();
  readonly daemonLogsError = input.required<string>();

  readonly refreshDaemon = output<void>();
  readonly toggleAutostart = output<boolean>();
  readonly logsToggle = output<boolean>();
  readonly refreshLogs = output<void>();

  readonly logsSummary = computed<string>(() =>
    formatDaemonLogsSummary({
      loading: this.loadingDaemonLogs(),
      error: this.daemonLogsError(),
      loaded: this.daemonLogsLoaded(),
      lineCount: this.daemonLogsLineCount(),
    }),
  );

  readonly isBackgroundDaemonRunning = isBackgroundDaemonRunning;
  readonly daemonModeLabel = daemonModeLabel;
  readonly daemonStatusBadgeStatus = daemonStatusBadgeStatus;
  readonly daemonStatusBadgeText = daemonStatusBadgeText;
  readonly buildDaemonSpecs = buildDaemonSpecs;
}
