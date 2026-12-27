import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZAlert, ZBadge, ZButton, ZField, ZInput } from 'zenit-ui';
import type { K8sExecResult } from '../../core/devops-deep-api.service';

@Component({
  selector: 'app-k8s-console-tab',
  standalone: true,
  imports: [FormsModule, ZAlert, ZBadge, ZButton, ZField, ZInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './k8s-console-tab.component.html',
  styleUrl: './k8s-console-tab.component.css',
})
export class K8sConsoleTabComponent {
  readonly testNamespace = input.required<string>();
  readonly protectedNamespacesText = input.required<string>();
  readonly configuredTestNamespace = input.required<string>();
  readonly effectiveTestNamespace = input.required<string>();
  readonly protectedNamespacesList = input.required<string[]>();
  readonly consoleCommand = input.required<string>();
  readonly runningConsole = input.required<boolean>();
  readonly consoleResult = input<K8sExecResult | null>(null);
  readonly consoleHistory = input.required<string[]>();

  readonly testNamespaceChange = output<string>();
  readonly protectedNamespacesTextChange = output<string>();
  readonly consoleCommandChange = output<string>();
  readonly runCommand = output<void>();
  readonly runPreset = output<string>();
}
