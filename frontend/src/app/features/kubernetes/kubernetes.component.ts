import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  DeepK8sPodInfo,
  DeepK8sPodLogs,
  DevOpsDeepApiService,
  K8sDeploymentInfo,
  K8sExecResult,
  K8sIngressInfo,
  K8sNodeInfo,
  K8sServiceInfo,
  K8sWorkloadList,
} from '../../core/devops-deep-api.service';
import { K8sOverview, LayerConfig, SSHHost, Workspace } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { K8sConsoleTabComponent } from './k8s-console-tab.component';
import { K8sInspectorDrawerComponent } from './k8s-inspector-drawer.component';
import { K8sNodesTabComponent } from './k8s-nodes-tab.component';
import { K8sPodLogsPanelComponent } from './k8s-pod-logs-panel.component';
import { K8sPodsTabComponent } from './k8s-pods-tab.component';
import { K8sWorkloadsTabComponent } from './k8s-workloads-tab.component';
import {
  DEFAULT_CONSOLE_COMMAND,
  DEFAULT_PROTECTED_NAMESPACES,
  DEFAULT_TEST_NAMESPACE,
  INSPECTOR_MODE_OPTIONS,
  K8sInspectorMode,
  K8sInspectorOpenEvent,
  K8sInspectorTarget,
  K8sResourceKind,
  K8sScaleDeploymentEvent,
  K8sViewTab,
  buildViewTabOptions,
  deploymentStatus,
  isBadRequestError,
  isK8sInspectorMode,
  isK8sViewTab,
  isMutatingKubectlCommand,
  isSamePod,
  parseProtectedNamespaces,
  podKey,
  podPhaseStatus,
  prependConsoleHistory,
  resolveConfiguredTestNamespace,
  resolveEffectiveTestNamespace,
  resourceKey,
  resourceKindLabel,
} from './kubernetes-ui.util';

@Component({
  selector: 'app-kubernetes',
  standalone: true,
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZSegment,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
    K8sPodsTabComponent,
    K8sWorkloadsTabComponent,
    K8sNodesTabComponent,
    K8sConsoleTabComponent,
    K8sPodLogsPanelComponent,
    K8sInspectorDrawerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown.escape)': 'onEscapeKey()',
  },
  templateUrl: './kubernetes.component.html',
  styleUrl: './kubernetes.component.css',
})
export class KubernetesComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly inspectorModeOptions = INSPECTOR_MODE_OPTIONS;

  readonly podKey = podKey;
  readonly resourceKey = resourceKey;
  readonly isSamePod = isSamePod;
  readonly resourceKindLabel = resourceKindLabel;
  readonly deploymentStatus = deploymentStatus;
  readonly podPhaseStatus = podPhaseStatus;

  // Cluster & context state
  readonly overview = signal<K8sOverview | null>(null);
  readonly loadingOverview = signal<boolean>(false);
  readonly showContextsTable = signal<boolean>(false);
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly selectedSSHHostId = signal<string>('');
  readonly switchingTransport = signal<boolean>(false);
  readonly selectedContext = signal<string>('');
  readonly switchingContext = signal<string>('');
  readonly namespaces = signal<string[]>([]);
  readonly selectedNamespace = signal<string>('_all');
  readonly activeView = signal<K8sViewTab>('pods');
  readonly loadingResources = signal<boolean>(false);
  readonly isRefreshing = computed<boolean>(() => this.loadingOverview() || this.loadingResources());

  // Namespace creation & guardrail config state
  readonly testNamespace = signal<string>(DEFAULT_TEST_NAMESPACE);
  readonly protectedNamespacesText = signal<string>(DEFAULT_PROTECTED_NAMESPACES);
  readonly showCreateNamespace = signal<boolean>(false);
  readonly newNamespaceName = signal<string>(DEFAULT_TEST_NAMESPACE);
  readonly creatingNamespace = signal<boolean>(false);

  // Nodes & Interactive kubectl Console state
  readonly nodes = signal<K8sNodeInfo[]>([]);
  readonly consoleCommand = signal<string>(DEFAULT_CONSOLE_COMMAND);
  readonly runningConsole = signal<boolean>(false);
  readonly consoleResult = signal<K8sExecResult | null>(null);
  readonly consoleHistory = signal<string[]>([]);

  // Pods & Workloads state
  readonly pods = signal<DeepK8sPodInfo[]>([]);
  readonly podError = signal<string>('');
  readonly workloads = signal<K8sWorkloadList | null>(null);
  readonly workloadError = signal<string>('');
  readonly deletingPodKey = signal<string>('');
  readonly restartingDepKey = signal<string>('');
  readonly scalingDepKey = signal<string>('');

  // Pod Logs & AI Debug state
  readonly selectedPod = signal<DeepK8sPodInfo | null>(null);
  readonly selectedContainer = signal<string>('');
  readonly logPrevious = signal<boolean>(false);
  readonly podLogs = signal<DeepK8sPodLogs | null>(null);
  readonly logTail = signal<number>(150);
  readonly loadingLogs = signal<boolean>(false);
  readonly logError = signal<string>('');

  readonly debugWorkspaceId = signal<string>('');
  readonly debugLayerId = signal<string>('');
  readonly startingDebug = signal<boolean>(false);

  // Describe / YAML Inspector Drawer state
  readonly inspectorTarget = signal<K8sInspectorTarget | null>(null);
  readonly inspectorMode = signal<K8sInspectorMode>('describe');
  readonly inspectorLoading = signal<boolean>(false);
  readonly inspectorContent = signal<string>('');
  readonly inspectorError = signal<string>('');

  // Stale-request sequence counters
  private contextSeq = 0;
  private nsDataSeq = 0;
  private logsSeq = 0;
  private inspectorSeq = 0;

  readonly deployments = computed<K8sDeploymentInfo[]>(() => this.workloads()?.deployments ?? []);
  readonly services = computed<K8sServiceInfo[]>(() => this.workloads()?.services ?? []);
  readonly ingresses = computed<K8sIngressInfo[]>(() => this.workloads()?.ingresses ?? []);

  readonly totalWorkloadsCount = computed<number>(
    () => this.deployments().length + this.services().length + this.ingresses().length,
  );

  readonly viewTabOptions = computed<readonly ZSegmentOption[]>(() =>
    buildViewTabOptions(this.pods().length, this.totalWorkloadsCount(), this.nodes().length),
  );

  readonly configuredTestNamespace = computed<string>(() =>
    resolveConfiguredTestNamespace(this.testNamespace()),
  );

  readonly protectedNamespacesList = computed<string[]>(() =>
    parseProtectedNamespaces(this.protectedNamespacesText()),
  );

  readonly effectiveTestNamespace = computed<string>(() =>
    resolveEffectiveTestNamespace(
      this.selectedNamespace(),
      this.testNamespace(),
      this.namespaces(),
    ),
  );

  readonly debugWorkspace = computed<Workspace | null>(() => {
    const id = this.debugWorkspaceId();
    const list = this.state.workspaces();
    return list.find((w) => w.id === id) ?? null;
  });

  readonly debugWorkspaceLayers = computed<LayerConfig[]>(() => {
    return this.debugWorkspace()?.layers ?? [];
  });

  constructor() {
    effect(() => {
      const selected = this.state.selectedWorkspace();
      const all = this.state.workspaces();
      untracked(() => {
        const currentId = this.debugWorkspaceId();
        if (!currentId && selected) {
          this.debugWorkspaceId.set(selected.id);
        } else if (currentId && !all.some((w) => w.id === currentId)) {
          this.debugWorkspaceId.set(selected?.id ?? '');
          this.debugLayerId.set('');
        }
      });
    });
  }

  ngOnInit(): void {
    void this.loadSSHHosts();
    void this.loadOverview();
  }

  private async loadSSHHosts(): Promise<void> {
    try {
      const res = await this.api.listSSHHosts();
      this.sshHosts.set(res.hosts ?? []);
    } catch {
      // optional
    }
  }

  toggleContextsTable(): void {
    this.showContextsTable.update((v) => !v);
  }

  async refreshAll(): Promise<void> {
    await this.loadOverview();
  }

  async switchTransport(sshHostId: string): Promise<void> {
    const target = (sshHostId ?? '').trim();
    const seq = ++this.contextSeq;
    this.switchingTransport.set(true);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();

    try {
      const res = await this.deepApi.setK8sTransport(target);
      if (seq !== this.contextSeq) return;
      this.selectedSSHHostId.set(res.sshHostId ?? '');
      if (res.overview) {
        this.overview.set(res.overview);
      }
      const ov = res.overview ?? this.overview();
      const label = target ? `SSH: ${ov?.sshHostName || target}` : 'Lokal (kubectl)';
      this.toast.success(`Kubernetes-Transport gewechselt: ${label}`);
      if (ov?.kubectlAvailable && (ov.currentContext || ov.contexts?.[0]?.name || ov.transport === 'ssh')) {
        const ctx = ov.currentContext || ov.contexts?.[0]?.name || '';
        await this.loadContextResources(ctx, seq);
      } else {
        this.selectedContext.set('');
        this.namespaces.set([]);
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.loadingResources.set(false);
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.loadingResources.set(false);
      this.toast.error(extractError(err, 'SSH-Transport konnte nicht gewechselt werden.'));
    } finally {
      if (seq === this.contextSeq) {
        this.switchingTransport.set(false);
      }
    }
  }

  onTestNamespaceChange(value: string): void {
    this.testNamespace.set(value);
    const trimmed = value.trim().toLowerCase();
    if (trimmed) {
      this.newNamespaceName.set(trimmed);
    }
  }

  toggleCreateNamespace(): void {
    this.showCreateNamespace.update((v) => {
      const next = !v;
      if (next) {
        this.newNamespaceName.set(this.configuredTestNamespace());
      }
      return next;
    });
  }

  async createNamespace(): Promise<void> {
    const name = this.newNamespaceName().trim().toLowerCase();
    if (!name) return;
    this.creatingNamespace.set(true);
    try {
      const res = await this.deepApi.createK8sNamespace(name, { purpose: 'testing' });
      if (res.namespaces?.length) {
        this.namespaces.set(res.namespaces);
      } else if (!this.namespaces().includes(res.name)) {
        this.namespaces.update((list) => [...list, res.name].sort());
      }
      this.selectedNamespace.set(res.name);
      this.showCreateNamespace.set(false);
      this.toast.success(`Namespace „${res.name}“ bereit & ausgewählt.`);
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(extractError(err, `Namespace „${name}“ konnte nicht angelegt werden.`));
    } finally {
      this.creatingNamespace.set(false);
    }
  }

  runConsolePreset(command: string): void {
    this.consoleCommand.set(command);
    void this.runConsoleCommand();
  }

  async runConsoleCommand(): Promise<void> {
    const cmd = this.consoleCommand().trim();
    if (!cmd) return;
    this.runningConsole.set(true);
    try {
      const ns = this.effectiveTestNamespace();
      const sshHostId = this.selectedSSHHostId().trim();
      const protectedNamespaces = this.protectedNamespacesList();
      const res = await firstValueFrom(
        this.http.post<K8sExecResult>('/api/k8s/exec', {
          command: cmd,
          ...(ns ? { namespace: ns } : {}),
          ...(sshHostId ? { sshHostId } : {}),
          ...(protectedNamespaces.length > 0 ? { protectedNamespaces } : {}),
        }),
      );
      this.consoleResult.set(res);
      this.consoleHistory.update((hist) => prependConsoleHistory(hist, cmd));
      if (res.ok && isMutatingKubectlCommand(cmd)) {
        void this.refreshNamespaceData();
      }
    } catch (err: unknown) {
      const msg = extractError(err, 'kubectl-Ausführung fehlgeschlagen.');
      this.consoleResult.set({
        command: cmd,
        transport: this.selectedSSHHostId() ? 'ssh' : 'local',
        sshHostId: this.selectedSSHHostId() || undefined,
        ok: false,
        output: '',
        error: msg,
        durationMs: 0,
      });
      this.toast.error(msg);
    } finally {
      this.runningConsole.set(false);
    }
  }

  onEscapeKey(): void {
    if (this.inspectorTarget()) {
      this.closeInspector();
    }
  }

  async loadOverview(): Promise<void> {
    const seq = ++this.contextSeq;
    this.loadingOverview.set(true);
    try {
      const ov = await this.api.getK8sOverview();
      if (seq !== this.contextSeq) return;
      this.overview.set(ov);
      this.selectedSSHHostId.set(ov.sshHostId ?? '');
      const targetCtx = ov.currentContext || ov.contexts?.[0]?.name || '';
      if (ov.kubectlAvailable && (targetCtx || ov.transport === 'ssh')) {
        await this.loadContextResources(targetCtx, seq);
      } else {
        this.selectedContext.set('');
        this.namespaces.set([]);
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.podError.set('');
        this.workloadError.set('');
        this.loadingResources.set(false);
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.loadingResources.set(false);
      this.toast.error(extractError(err, 'Kubernetes-Übersicht konnte nicht geladen werden.'));
    } finally {
      if (seq === this.contextSeq) {
        this.loadingOverview.set(false);
      }
    }
  }

  async switchContext(ctxName: string): Promise<void> {
    const trimmed = (ctxName ?? '').trim();
    if (!trimmed) return;

    const seq = ++this.contextSeq;
    this.switchingContext.set(trimmed);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();

    try {
      const res = await this.deepApi.switchContext(trimmed);
      if (seq !== this.contextSeq) return;

      const nextCtx = res.currentContext || res.context || trimmed;
      if (res.overview) {
        this.overview.set(res.overview);
      } else {
        try {
          const freshOv = await this.api.getK8sOverview();
          if (seq !== this.contextSeq) return;
          this.overview.set(freshOv);
        } catch {
          // keep current overview
        }
      }

      this.selectedNamespace.set('_all');
      this.toast.success(`Kubernetes-Kontext gewechselt: ${nextCtx}`);
      await this.loadContextResources(nextCtx, seq);
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      const msg = extractError(err, `Kontext-Wechsel zu „${trimmed}“ fehlgeschlagen.`);
      this.podError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.contextSeq) {
        this.switchingContext.set('');
      }
    }
  }

  private async loadContextResources(ctxName: string, seq: number): Promise<void> {
    this.selectedContext.set(ctxName);
    this.podError.set('');
    this.workloadError.set('');
    this.closePodLogs();
    this.closeInspector();
    this.loadingResources.set(true);

    try {
      const nsRes = await this.api.getK8sNamespaces(ctxName);
      if (seq !== this.contextSeq) return;
      const list = nsRes.namespaces ?? [];
      this.namespaces.set(list);
      const curNs = this.selectedNamespace();
      if (curNs !== '_all' && !list.includes(curNs)) {
        this.selectedNamespace.set('_all');
      }
    } catch (err: unknown) {
      if (seq !== this.contextSeq) return;
      this.namespaces.set([]);
      const msg = extractError(
        err,
        'Cluster oder Kontext nicht erreichbar — bitte Kontext oder SSH-Transport prüfen.',
      );
      this.podError.set(msg);
      if (isBadRequestError(err)) {
        this.pods.set([]);
        this.nodes.set([]);
        this.workloads.set(null);
        this.workloadError.set(msg);
        this.loadingResources.set(false);
        return;
      }
    }

    if (seq !== this.contextSeq) {
      this.loadingResources.set(false);
      return;
    }
    await this.refreshNamespaceData();
  }

  onViewChange(value: string): void {
    if (isK8sViewTab(value)) {
      this.activeView.set(value);
    }
  }

  onNamespaceChange(ns: string): void {
    this.selectedNamespace.set(ns);
    void this.refreshNamespaceData();
  }

  async refreshNamespaceData(): Promise<void> {
    const ctx = this.selectedContext();
    const isSSH = this.overview()?.transport === 'ssh';
    if (!ctx && !isSSH) {
      this.loadingResources.set(false);
      return;
    }

    const ns = this.selectedNamespace();
    const seq = ++this.nsDataSeq;
    const ctxEpoch = this.contextSeq;

    this.loadingResources.set(true);
    this.podError.set('');
    this.workloadError.set('');

    try {
      const [podsOutcome, workloadsOutcome, nodesOutcome] = await Promise.allSettled([
        this.api.getK8sPods(ctx, ns),
        this.deepApi.listWorkloads(ctx, ns),
        this.deepApi.listK8sNodes(ctx),
      ]);

      if (seq !== this.nsDataSeq || ctxEpoch !== this.contextSeq) return;

      if (nodesOutcome.status === 'fulfilled') {
        this.nodes.set(nodesOutcome.value.nodes ?? []);
      } else {
        this.nodes.set([]);
      }

      if (podsOutcome.status === 'fulfilled') {
        const list = (podsOutcome.value.pods ?? []) as DeepK8sPodInfo[];
        this.pods.set(list);
        const curPod = this.selectedPod();
        if (curPod) {
          const refreshed = list.find(
            (p) => p.name === curPod.name && p.namespace === curPod.namespace,
          );
          if (refreshed) {
            this.selectedPod.set(refreshed);
          }
        }
      } else {
        this.pods.set([]);
        this.podError.set(
          extractError(
            podsOutcome.reason,
            'Pods konnten nicht geladen werden — bitte Kontext oder SSH-Transport prüfen.',
          ),
        );
      }

      if (workloadsOutcome.status === 'fulfilled') {
        this.workloads.set(workloadsOutcome.value);
      } else {
        this.workloads.set({
          namespace: ns,
          deployments: [],
          services: [],
          ingresses: [],
        });
        this.workloadError.set(
          extractError(
            workloadsOutcome.reason,
            'Workloads konnten nicht geladen werden — bitte Kontext oder SSH-Transport prüfen.',
          ),
        );
      }
    } finally {
      if (seq === this.nsDataSeq) {
        this.loadingResources.set(false);
      }
    }
  }

  // --- Pod Logs & Pod Actions ---

  selectPodForLogs(pod: DeepK8sPodInfo): void {
    const switchingPod = !isSamePod(this.selectedPod(), pod);
    this.selectedPod.set(pod);
    if (switchingPod) {
      this.selectedContainer.set('');
      this.logPrevious.set(false);
    }
    void this.loadPodLogs(pod);
  }

  async loadPodLogs(pod: DeepK8sPodInfo): Promise<void> {
    const ctx = this.selectedContext();
    const seq = ++this.logsSeq;
    const ctxEpoch = this.contextSeq;
    this.selectedPod.set(pod);
    this.loadingLogs.set(true);
    this.logError.set('');

    try {
      const diag = await this.deepApi.getPodLogsOptions(pod.namespace, pod.name, {
        context: ctx,
        container: this.selectedContainer() || undefined,
        previous: this.logPrevious(),
        tail: this.logTail(),
      });
      if (seq !== this.logsSeq || ctxEpoch !== this.contextSeq) return;
      this.podLogs.set(diag);
    } catch (err: unknown) {
      if (seq !== this.logsSeq || ctxEpoch !== this.contextSeq) return;
      this.podLogs.set(null);
      const msg = extractError(err, 'Pod-Logs konnten nicht geladen werden.');
      this.logError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.logsSeq && ctxEpoch === this.contextSeq) {
        this.loadingLogs.set(false);
      }
    }
  }

  onContainerChange(container: string): void {
    this.selectedContainer.set((container ?? '').trim());
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  onPreviousChange(previous: boolean): void {
    this.logPrevious.set(Boolean(previous));
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  onTailChange(tail: number): void {
    this.logTail.set(Number(tail) || 150);
    const pod = this.selectedPod();
    if (pod) {
      void this.loadPodLogs(pod);
    }
  }

  async deletePod(pod: DeepK8sPodInfo): Promise<void> {
    const key = podKey(pod);
    if (this.deletingPodKey()) return;

    this.deletingPodKey.set(key);
    try {
      await this.deepApi.deletePod(pod.namespace, pod.name, this.selectedContext());
      this.toast.success(
        `Pod „${pod.namespace}/${pod.name}“ gelöscht — Controller startet ihn neu.`,
      );
      if (isSamePod(this.selectedPod(), pod)) {
        this.closePodLogs();
      }
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Pod „${pod.name}“ konnte nicht gelöscht werden.`),
      );
    } finally {
      this.deletingPodKey.set('');
    }
  }

  // --- Deployment Rollout Restart & Scale ---

  onScaleDeployment(event: K8sScaleDeploymentEvent): void {
    void this.scaleDeployment(event.dep, event.replicas);
  }

  async rolloutRestart(dep: K8sDeploymentInfo): Promise<void> {
    const key = resourceKey(dep.namespace, dep.name);
    if (this.restartingDepKey()) return;

    this.restartingDepKey.set(key);
    try {
      await this.deepApi.rolloutRestart(dep.namespace, dep.name, this.selectedContext());
      this.toast.success(`Rollout Restart für Deployment „${dep.namespace}/${dep.name}“ ausgelöst.`);
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Rollout Restart für „${dep.name}“ fehlgeschlagen.`),
      );
    } finally {
      this.restartingDepKey.set('');
    }
  }

  async scaleDeployment(dep: K8sDeploymentInfo, targetReplicas: number): Promise<void> {
    const replicas = Math.max(0, Math.floor(targetReplicas));
    const key = resourceKey(dep.namespace, dep.name);
    if (this.scalingDepKey()) return;

    this.scalingDepKey.set(key);
    try {
      await this.deepApi.scaleDeployment(dep.namespace, dep.name, replicas, this.selectedContext());
      this.toast.success(
        `Deployment „${dep.namespace}/${dep.name}“ auf ${replicas} Replica(s) skaliert.`,
      );
      await this.refreshNamespaceData();
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Skalierung für „${dep.name}“ fehlgeschlagen.`),
      );
    } finally {
      this.scalingDepKey.set('');
    }
  }

  // --- Describe / YAML Inspector Drawer ---

  onInspect(event: K8sInspectorOpenEvent): void {
    this.openInspector(event.kind, event.namespace, event.name, event.mode);
  }

  openInspector(
    kind: K8sResourceKind,
    namespace: string,
    name: string,
    mode: K8sInspectorMode = 'describe',
  ): void {
    this.inspectorTarget.set({ kind, namespace, name });
    this.inspectorMode.set(mode);
    void this.loadInspectorContent();
  }

  onInspectorModeChange(mode: string): void {
    if (isK8sInspectorMode(mode)) {
      this.inspectorMode.set(mode);
      void this.loadInspectorContent();
    }
  }

  async loadInspectorContent(): Promise<void> {
    const target = this.inspectorTarget();
    if (!target) return;

    const seq = ++this.inspectorSeq;
    const ctx = this.selectedContext();
    const mode = this.inspectorMode();

    this.inspectorLoading.set(true);
    this.inspectorError.set('');
    this.inspectorContent.set('');

    try {
      if (mode === 'yaml') {
        const res = await this.deepApi.getResourceYAML(
          target.kind,
          target.namespace,
          target.name,
          ctx,
        );
        if (seq !== this.inspectorSeq) return;
        this.inspectorContent.set(res.yaml || res.output || '');
      } else {
        const res = await this.deepApi.describeResource(
          target.kind,
          target.namespace,
          target.name,
          ctx,
        );
        if (seq !== this.inspectorSeq) return;
        this.inspectorContent.set(res.describe || res.output || '');
      }
    } catch (err: unknown) {
      if (seq !== this.inspectorSeq) return;
      this.inspectorError.set(
        extractError(err, `${mode === 'yaml' ? 'YAML' : 'Describe'} konnte nicht geladen werden.`),
      );
    } finally {
      if (seq === this.inspectorSeq) {
        this.inspectorLoading.set(false);
      }
    }
  }

  closeInspector(): void {
    this.inspectorSeq += 1;
    this.inspectorTarget.set(null);
    this.inspectorLoading.set(false);
    this.inspectorContent.set('');
    this.inspectorError.set('');
  }

  async copyInspectorContent(): Promise<void> {
    const text = this.inspectorContent();
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(
        `${this.inspectorMode() === 'yaml' ? 'YAML' : 'Describe-Ausgabe'} in die Zwischenablage kopiert.`,
      );
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- AI Debug & Helpers ---

  onDebugWorkspaceChange(wsId: string): void {
    this.debugWorkspaceId.set(wsId);
    this.debugLayerId.set('');
  }

  closePodLogs(): void {
    this.logsSeq += 1;
    this.selectedPod.set(null);
    this.selectedContainer.set('');
    this.logPrevious.set(false);
    this.podLogs.set(null);
    this.logError.set('');
    this.loadingLogs.set(false);
  }

  async debugSelectedPod(): Promise<void> {
    const pod = this.selectedPod();
    const wsId = this.debugWorkspaceId();
    if (!pod || !wsId) {
      this.toast.error('Bitte einen Pod und einen Ziel-Workspace auswählen.');
      return;
    }

    this.startingDebug.set(true);
    try {
      await this.api.debugK8sPod({
        context: this.selectedContext(),
        namespace: pod.namespace,
        pod: pod.name,
        workspaceId: wsId,
        layerId: this.debugLayerId() || undefined,
        tail: this.logTail(),
      });
      this.state.selectWorkspace(wsId);
      await this.state.refreshWorkspaces();
      this.toast.success(`KI-Debugging für Pod „${pod.name}“ gestartet.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Debugging konnte nicht gestartet werden.'));
    } finally {
      this.startingDebug.set(false);
    }
  }
}
