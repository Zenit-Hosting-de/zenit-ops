import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  effect,
  inject,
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
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
} from 'zenit-ui';
import { BusEvent } from '../../core/models';
import {
  STREAM_SCROLL_BOTTOM_THRESHOLD_PX,
  STREAM_SCROLL_MAX_THRESHOLD_PX,
  STREAM_SCROLL_UP_THRESHOLD_PX,
  eventBadgeStatus,
  eventClass,
  formatTime,
} from './mission-control-ui.util';

@Component({
  selector: 'app-mission-control-stream-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZInput,
    ZButton,
    ZIcon,
    ZBadge,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mission-control-stream-panel.component.html',
  styleUrl: './mission-control-stream-panel.component.css',
})
export class MissionControlStreamPanelComponent {
  private readonly destroyRef = inject(DestroyRef);
  private readonly streamContainer = viewChild<ElementRef<HTMLDivElement>>('streamEl');

  readonly workspaceId = input.required<string>();
  readonly events = input.required<readonly BusEvent[]>();
  readonly typeFilter = input.required<string>();
  readonly searchQuery = input.required<string>();
  readonly followLive = input.required<boolean>();

  readonly typeFilterChange = output<string>();
  readonly searchQueryChange = output<string>();
  readonly followLiveChange = output<boolean>();
  readonly exportMarkdown = output<void>();

  readonly streamScrolledUp = signal<boolean>(false);
  readonly pausedNewEvents = signal<number>(0);

  readonly eventClass = eventClass;
  readonly eventBadgeStatus = eventBadgeStatus;
  readonly formatTime = formatTime;

  private lastStreamWorkspaceId = '';
  private lastStreamEventCount = 0;
  private isProgrammaticScroll = false;
  private streamScrollRaf: number | null = null;
  private programmaticScrollTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const events = this.events();
      const shouldFollow = this.followLive();

      untracked(() => {
        if (this.lastStreamWorkspaceId !== wsId) {
          this.lastStreamWorkspaceId = wsId;
          this.lastStreamEventCount = events.length;
          this.pausedNewEvents.set(0);
          this.streamScrolledUp.set(false);
          if (shouldFollow && events.length > 0) {
            this.scrollStreamToBottom();
          }
          return;
        }

        const delta = Math.max(0, events.length - this.lastStreamEventCount);
        this.lastStreamEventCount = events.length;

        if (shouldFollow) {
          if (events.length > 0) {
            this.scrollStreamToBottom();
          }
        } else if (delta > 0) {
          this.pausedNewEvents.update((n) => n + delta);
        }
      });
    });

    this.destroyRef.onDestroy(() => {
      this.clearStreamScrollTimers();
    });
  }

  onStreamScroll(): void {
    if (this.isProgrammaticScroll) return;
    const el = this.streamContainer()?.nativeElement;
    if (!el) return;
    const maxScroll = el.scrollHeight - el.clientHeight;
    if (maxScroll <= STREAM_SCROLL_MAX_THRESHOLD_PX) {
      this.streamScrolledUp.set(false);
      return;
    }
    const distFromBottom = maxScroll - el.scrollTop;
    if (distFromBottom > STREAM_SCROLL_UP_THRESHOLD_PX) {
      this.streamScrolledUp.set(true);
      if (this.followLive()) {
        this.followLiveChange.emit(false);
      }
    } else if (distFromBottom <= STREAM_SCROLL_BOTTOM_THRESHOLD_PX) {
      this.streamScrolledUp.set(false);
      if (!this.followLive()) {
        this.followLiveChange.emit(true);
        this.pausedNewEvents.set(0);
      }
    }
  }

  toggleFollowLive(): void {
    const next = !this.followLive();
    this.followLiveChange.emit(next);
    if (next) {
      this.pausedNewEvents.set(0);
      this.streamScrolledUp.set(false);
      this.scrollStreamToBottom();
    }
  }

  jumpToStreamBottom(): void {
    this.followLiveChange.emit(true);
    this.streamScrolledUp.set(false);
    this.pausedNewEvents.set(0);
    this.scrollStreamToBottom();
  }

  private clearStreamScrollTimers(): void {
    if (this.streamScrollRaf !== null && typeof cancelAnimationFrame === 'function') {
      cancelAnimationFrame(this.streamScrollRaf);
      this.streamScrollRaf = null;
    }
    if (this.programmaticScrollTimer !== null) {
      clearTimeout(this.programmaticScrollTimer);
      this.programmaticScrollTimer = null;
    }
  }

  private scrollStreamToBottom(): void {
    this.clearStreamScrollTimers();
    const run = (): void => {
      this.streamScrollRaf = null;
      const el = this.streamContainer()?.nativeElement;
      if (!el) return;
      this.isProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      this.streamScrolledUp.set(false);
      this.programmaticScrollTimer = setTimeout(() => {
        this.programmaticScrollTimer = null;
        this.isProgrammaticScroll = false;
      }, 60);
    };
    if (typeof requestAnimationFrame === 'function') {
      this.streamScrollRaf = requestAnimationFrame(run);
    } else {
      queueMicrotask(run);
    }
  }
}
