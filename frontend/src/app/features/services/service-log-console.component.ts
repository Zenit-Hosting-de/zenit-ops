import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  computed,
  effect,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSkeleton,
} from 'zenit-ui';
import type { ServiceLogLine, ServiceRuntime } from '../../core/models';
import {
  LogClearedMarker,
  buildAiDebugFocus,
  filterServiceLogs,
  filterVisibleServiceLogs,
  formatTimeDe,
  logLevelBadge,
  logLevelLabel,
  logStreamBadge,
  serviceStatusBadge,
  serviceStatusLabel,
} from './services-ui.util';

@Component({
  selector: 'app-service-log-console',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZSkeleton,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './service-log-console.component.html',
  styleUrl: './service-log-console.component.css',
})
export class ServiceLogConsoleComponent implements OnDestroy {
  readonly service = input<ServiceRuntime | null>(null);
  readonly logs = input<readonly ServiceLogLine[]>([]);
  readonly loading = input<boolean>(false);
  readonly debugging = input<boolean>(false);
  readonly autoRefresh = input<boolean>(true);
  readonly searchQuery = input<string>('');
  readonly errorsOnly = input<boolean>(false);
  readonly clearedMarker = input<LogClearedMarker | null>(null);
  readonly scrollResetNonce = input<number>(0);

  readonly searchQueryChange = output<string>();
  readonly errorsOnlyChange = output<boolean>();
  readonly autoRefreshChange = output<boolean>();
  readonly refreshLogs = output<string>();
  readonly clearLogs = output<void>();
  readonly copyLogs = output<readonly ServiceLogLine[]>();
  readonly sendErrorsToAi = output<{ service: ServiceRuntime; focus: string }>();

  private readonly logConsoleRef = viewChild<ElementRef<HTMLDivElement>>('logConsole');

  readonly logAutoScroll = signal<boolean>(true);
  readonly logAtBottom = signal<boolean>(true);

  private logProgrammaticScroll = false;
  private outerRafId: number | null = null;
  private innerRafId: number | null = null;
  private lastServiceId = '';
  private lastResetNonce = 0;

  readonly serviceStatusBadge = serviceStatusBadge;
  readonly serviceStatusLabel = serviceStatusLabel;
  readonly logStreamBadge = logStreamBadge;
  readonly logLevelBadge = logLevelBadge;
  readonly logLevelLabel = logLevelLabel;
  readonly formatTime = formatTimeDe;

  readonly visibleLogs = computed<ServiceLogLine[]>(() =>
    filterVisibleServiceLogs(this.logs(), this.clearedMarker()),
  );

  readonly filteredLogs = computed<ServiceLogLine[]>(() =>
    filterServiceLogs(this.visibleLogs(), this.searchQuery(), this.errorsOnly()),
  );

  constructor() {
    effect(() => {
      const nextId = this.service()?.spec.id ?? '';
      const nextNonce = this.scrollResetNonce();
      if (nextId === this.lastServiceId && nextNonce === this.lastResetNonce) return;
      this.lastServiceId = nextId;
      this.lastResetNonce = nextNonce;
      untracked(() => {
        this.logAutoScroll.set(true);
        this.logAtBottom.set(true);
      });
    });

    effect(() => {
      const count = this.filteredLogs().length;
      const shouldFollow = this.logAutoScroll();
      if (count > 0 && shouldFollow) {
        untracked(() => this.scrollLogsToBottom(false));
      }
    });
  }

  ngOnDestroy(): void {
    this.cancelPendingFrames();
  }

  onLogAutoScrollToggle(enabled: boolean): void {
    this.logAutoScroll.set(enabled);
    if (enabled) {
      this.scrollLogsToBottom(false);
    }
  }

  onLogConsoleScroll(): void {
    const el = this.logConsoleRef()?.nativeElement;
    if (!el || this.logProgrammaticScroll) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const nearBottom = distanceToBottom <= 28;
    this.logAtBottom.set(nearBottom);
    if (!nearBottom && this.logAutoScroll()) {
      this.logAutoScroll.set(false);
    }
  }

  scrollLogsToBottom(enableFollow = false): void {
    if (enableFollow) {
      this.logAutoScroll.set(true);
    }
    this.cancelPendingFrames();
    this.outerRafId = requestAnimationFrame(() => {
      this.outerRafId = null;
      const el = this.logConsoleRef()?.nativeElement;
      if (!el) return;
      this.logProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      this.logAtBottom.set(true);
      this.innerRafId = requestAnimationFrame(() => {
        this.innerRafId = null;
        this.logProgrammaticScroll = false;
      });
    });
  }

  onClearClick(): void {
    this.logAtBottom.set(true);
    this.clearLogs.emit();
  }

  onSendErrorsToAi(svc: ServiceRuntime): void {
    const focus = buildAiDebugFocus(svc, this.logs(), this.searchQuery());
    this.sendErrorsToAi.emit({ service: svc, focus });
  }

  private cancelPendingFrames(): void {
    if (this.outerRafId !== null) {
      cancelAnimationFrame(this.outerRafId);
      this.outerRafId = null;
    }
    if (this.innerRafId !== null) {
      cancelAnimationFrame(this.innerRafId);
      this.innerRafId = null;
    }
  }
}
