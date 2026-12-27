import { A11yModule } from '@angular/cdk/a11y';
import {
  AfterViewInit,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  input,
  output,
  untracked,
  viewChild,
} from '@angular/core';
import { ZAlert, ZBadge, ZButton, ZEmptyState, ZIcon, ZSegment } from 'zenit-ui';
import {
  INSPECTOR_MODE_OPTIONS,
  K8sInspectorMode,
  K8sInspectorTarget,
  resourceKindLabel,
} from './kubernetes-ui.util';

@Component({
  selector: 'app-k8s-inspector-drawer',
  standalone: true,
  imports: [A11yModule, ZAlert, ZBadge, ZButton, ZEmptyState, ZIcon, ZSegment],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-inspector-drawer.component.html',
  styleUrl: './k8s-inspector-drawer.component.css',
})
export class K8sInspectorDrawerComponent implements AfterViewInit, OnDestroy {
  readonly target = input.required<K8sInspectorTarget>();
  readonly selectedContext = input.required<string>();
  readonly mode = input.required<K8sInspectorMode>();
  readonly loading = input.required<boolean>();
  readonly content = input.required<string>();
  readonly error = input.required<string>();

  readonly close = output<void>();
  readonly modeChange = output<string>();
  readonly refresh = output<void>();
  readonly copy = output<void>();

  readonly inspectorModeOptions = INSPECTOR_MODE_OPTIONS;
  readonly resourceKindLabel = resourceKindLabel;

  private readonly drawerPanel = viewChild<ElementRef<HTMLElement>>('drawerPanel');
  private readonly closeButton = viewChild('closeButton', {
    read: ElementRef<HTMLButtonElement>,
  });

  private openerElement: HTMLElement | null = null;
  private destroyed = false;

  constructor() {
    this.captureOpenerElement();
  }

  ngAfterViewInit(): void {
    queueMicrotask(() => {
      this.focusInitialElement();
    });
  }

  ngOnDestroy(): void {
    this.destroyed = true;
    this.restoreFocusToOpener();
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget) {
      this.close.emit();
    }
  }

  private captureOpenerElement(): void {
    if (typeof document === 'undefined') {
      this.openerElement = null;
      return;
    }
    const active = document.activeElement;
    this.openerElement =
      active instanceof HTMLElement &&
      active !== document.body &&
      active !== document.documentElement
        ? active
        : null;
  }

  private focusInitialElement(): void {
    if (this.destroyed || typeof document === 'undefined') {
      return;
    }
    const drawer = this.drawerPanel()?.nativeElement;
    const active = document.activeElement;
    if (active && drawer?.contains(active)) {
      return;
    }
    this.closeButton()?.nativeElement?.focus();
  }

  private restoreFocusToOpener(): void {
    const opener = this.openerElement;
    this.openerElement = null;
    if (!opener || !opener.isConnected || typeof document === 'undefined') {
      return;
    }
    const active = document.activeElement;
    const drawer = untracked(() => this.drawerPanel()?.nativeElement);
    const shouldRestore =
      !active ||
      active === document.body ||
      active === document.documentElement ||
      Boolean(drawer?.contains(active));
    if (shouldRestore) {
      opener.focus();
    }
  }
}
