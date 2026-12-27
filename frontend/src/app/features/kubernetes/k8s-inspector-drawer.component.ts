import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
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
  imports: [ZAlert, ZBadge, ZButton, ZEmptyState, ZIcon, ZSegment],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-inspector-drawer.component.html',
  styleUrl: './k8s-inspector-drawer.component.css',
})
export class K8sInspectorDrawerComponent {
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
}
