import { ChangeDetectionStrategy, Component, computed, input, linkedSignal, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZSkeleton,
} from 'zenit-ui';
import type {
  PortInfo,
  ServiceLogLine,
  ServiceRuntime,
  WorkspaceServicesSnapshot,
} from '../../core/models';
import { ServiceLogConsoleComponent } from './service-log-console.component';
import {
  CustomServiceFormDraft,
  LogClearedMarker,
  RESTART_POLICY_OPTIONS,
  SERVICE_CATEGORIES,
  ServiceBusyAction,
  ServiceControlAction,
  categoryLabel,
  isRestartPolicy,
  isServiceActive,
  parseCsv,
  portBadgeStatus,
  portStatusLabel,
  serviceDependsOn,
  serviceMaxRestarts,
  serviceRestartCount,
  serviceRestartPolicy,
  serviceStatusBadge,
  serviceStatusLabel,
} from './services-ui.util';

@Component({
  selector: 'app-services-devstack-tab',
  imports: [
    FormsModule,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZSkeleton,
    ServiceLogConsoleComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './services-devstack-tab.component.html',
  styleUrl: './services-devstack-tab.component.css',
})
export class ServicesDevstackTabComponent {
  readonly workspacePath = input.required<string>();
  readonly snapshot = input<WorkspaceServicesSnapshot | null>(null);
  readonly loading = input<boolean>(false);
  readonly error = input<string>('');
  readonly busyServiceId = input<string>('');
  readonly busyServiceAction = input<ServiceBusyAction>('');
  readonly debuggingServiceId = input<string>('');

  readonly selectedServiceId = input<string>('');
  readonly serviceLogs = input<readonly ServiceLogLine[]>([]);
  readonly loadingLogs = input<boolean>(false);
  readonly logSearchQuery = input<string>('');
  readonly logErrorsOnly = input<boolean>(false);
  readonly autoRefreshLogs = input<boolean>(true);
  readonly logClearedMarker = input<LogClearedMarker | null>(null);
  readonly logResetNonce = input<number>(0);

  readonly customFormDraft = input.required<CustomServiceFormDraft>();
  readonly creatingService = input<boolean>(false);

  readonly reloadServices = output<void>();
  readonly controlService = output<{ service: ServiceRuntime; action: ServiceControlAction }>();
  readonly deleteService = output<ServiceRuntime>();
  readonly selectServiceLogs = output<ServiceRuntime>();
  readonly debugWithAi = output<{ service: ServiceRuntime; focus?: string }>();

  readonly logSearchQueryChange = output<string>();
  readonly logErrorsOnlyChange = output<boolean>();
  readonly autoRefreshChange = output<boolean>();
  readonly refreshLogs = output<string>();
  readonly clearLogs = output<void>();
  readonly copyLogs = output<readonly ServiceLogLine[]>();

  readonly customFormDraftChange = output<CustomServiceFormDraft>();
  readonly submitCustomService = output<void>();
  readonly resetCustomService = output<void>();

  readonly serviceCategories = SERVICE_CATEGORIES;
  readonly restartPolicyOptions = RESTART_POLICY_OPTIONS;

  readonly isServiceActive = isServiceActive;
  readonly serviceStatusBadge = serviceStatusBadge;
  readonly serviceStatusLabel = serviceStatusLabel;
  readonly categoryLabel = categoryLabel;
  readonly portBadgeStatus = portBadgeStatus;
  readonly portStatusLabel = portStatusLabel;
  readonly serviceRestartCount = serviceRestartCount;
  readonly serviceRestartPolicy = serviceRestartPolicy;
  readonly serviceMaxRestarts = serviceMaxRestarts;
  readonly serviceDependsOn = serviceDependsOn;

  readonly serviceList = computed<ServiceRuntime[]>(() => this.snapshot()?.services ?? []);
  readonly trackedPorts = computed<PortInfo[]>(() => this.snapshot()?.ports ?? []);
  readonly runningServicesCount = computed<number>(() => this.snapshot()?.runningCount ?? 0);
  readonly portConflictCount = computed<number>(
    () => this.serviceList().filter((s) => s.portConflict).length,
  );
  readonly selectedService = computed<ServiceRuntime | null>(() => {
    const id = this.selectedServiceId();
    if (!id) return null;
    return this.serviceList().find((s) => s.spec.id === id) ?? null;
  });

  private readonly localCustomFormDraft = linkedSignal(() => this.customFormDraft());

  updateDraft(patch: Partial<CustomServiceFormDraft>): void {
    const next = { ...this.localCustomFormDraft(), ...patch };
    this.localCustomFormDraft.set(next);
    this.customFormDraftChange.emit(next);
  }

  onNumericDraftChange(field: 'port' | 'maxRestarts', value: string | number | null): void {
    this.updateDraft({ [field]: String(value ?? '') });
  }

  onRestartPolicyChange(value: string): void {
    if (isRestartPolicy(value)) {
      this.updateDraft({ restartPolicy: value });
    }
  }

  appendDependsOn(serviceId: string): void {
    const existing = parseCsv(this.localCustomFormDraft().dependsOn);
    if (!existing.includes(serviceId)) {
      this.updateDraft({ dependsOn: [...existing, serviceId].join(', ') });
    }
  }
}
