import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDialog,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZSegment,
  ZSegmentOption,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  EnvCredential,
  EnvDatabaseConfig,
  EnvHealthProbeResult,
  EnvKind,
  EnvKnowledgeEntry,
  EnvResourceLink,
  Environment,
  EnvironmentInput,
} from '../../core/environments.models';
import { K8sOverview, LayerConfig, SSHHost } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { EnvBrowserTabComponent } from './env-browser-tab.component';
import { EnvDatabaseTabComponent } from './env-database-tab.component';
import { EnvK8sTabComponent } from './env-k8s-tab.component';
import { EnvKnowledgeTabComponent } from './env-knowledge-tab.component';
import { EnvOverviewTabComponent } from './env-overview-tab.component';
import {
  EnvOverviewDraft,
  StudioTab,
  dbAccessLabel,
  defaultDbConfig,
  healthBadgeText,
  kindBadgeStatus,
  kindLabel,
  parseTestRoutesText,
  safeExternalUrl,
  slugifyEnvironmentName,
} from './environments-ui.util';

@Component({
  selector: 'app-environments',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPageHeader,
    ZSegment,
    EnvOverviewTabComponent,
    EnvK8sTabComponent,
    EnvBrowserTabComponent,
    EnvDatabaseTabComponent,
    EnvKnowledgeTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './environments.component.html',
  styleUrl: './environments.component.css',
})
export class EnvironmentsComponent {
  private readonly api = inject(EnvironmentsApiService);
  private readonly coreApi = inject(ApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  readonly kindLabel = kindLabel;
  readonly kindBadgeStatus = kindBadgeStatus;
  readonly dbAccessLabel = dbAccessLabel;
  readonly healthBadgeText = healthBadgeText;
  readonly safeExternalUrl = safeExternalUrl;

  readonly workspaceId = computed(() => this.state.selectedWorkspaceIdResolved());
  readonly workspaceLayers = computed<LayerConfig[]>(
    () => this.state.selectedWorkspace()?.layers ?? [],
  );

  // Core data
  readonly environments = signal<Environment[]>([]);
  readonly selectedEnvId = signal<string | null>(null);
  readonly isCreatingNew = signal<boolean>(false);
  readonly activeTab = signal<StudioTab>('overview');
  readonly visitedTabs = signal<readonly StudioTab[]>(['overview']);
  readonly tabResetToken = signal<number>(0);
  readonly loading = signal<boolean>(false);
  readonly savingEnv = signal<boolean>(false);
  readonly deletingEnv = signal<boolean>(false);
  readonly errorMsg = signal<string | null>(null);

  // Supporting infra data
  readonly sshHosts = signal<SSHHost[]>([]);
  readonly k8sOverview = signal<K8sOverview | null>(null);
  readonly k8sNamespaces = signal<string[]>([]);
  readonly k8sContexts = computed(() => this.k8sOverview()?.contexts ?? []);
  private k8sMetadataLoaded = false;
  private k8sNsReqSeq = 0;

  // Preset bootstrap form
  readonly showPresetForm = signal<boolean>(false);
  readonly creatingPreset = signal<boolean>(false);
  readonly presetProjectName = signal<string>('');
  readonly presetProdNs = signal<string>('prod');
  readonly presetDevNs = signal<string>('dev');
  readonly presetProdUrl = signal<string>('');
  readonly presetDevUrl = signal<string>('');

  // Editable draft for selected/new environment
  readonly draftName = signal<string>('');
  readonly draftSlug = signal<string>('');
  readonly draftKind = signal<EnvKind>('dev');
  readonly draftProtected = signal<boolean>(false);
  readonly draftDescription = signal<string>('');
  readonly draftBaseUrl = signal<string>('');
  readonly draftHealthUrl = signal<string>('');
  readonly draftLoginUrl = signal<string>('');
  readonly draftTestRoutesText = signal<string>('');
  readonly draftKubeContext = signal<string>('');
  readonly draftKubeNamespace = signal<string>('');
  readonly draftLinks = signal<EnvResourceLink[]>([]);
  readonly draftCredentials = signal<EnvCredential[]>([]);
  readonly draftDb = signal<EnvDatabaseConfig>(defaultDbConfig());

  // Live Health Check cache (per env.id)
  readonly healthByEnv = signal<Record<string, EnvHealthProbeResult>>({});
  readonly probingHealthFor = signal<string | null>(null);

  readonly overviewDraft = computed<EnvOverviewDraft>(() => ({
    name: this.draftName(),
    slug: this.draftSlug(),
    kind: this.draftKind(),
    protected: this.draftProtected(),
    description: this.draftDescription(),
    baseUrl: this.draftBaseUrl(),
    healthUrl: this.draftHealthUrl(),
    loginUrl: this.draftLoginUrl(),
    testRoutesText: this.draftTestRoutesText(),
    kubeContext: this.draftKubeContext(),
    kubeNamespace: this.draftKubeNamespace(),
    links: this.draftLinks(),
  }));

  readonly selectedEnv = computed<Environment | null>(() => {
    const id = this.selectedEnvId();
    if (!id) return null;
    return this.environments().find((e) => e.id === id) ?? null;
  });

  readonly selectedEnvHealth = computed<EnvHealthProbeResult | null>(() => {
    const env = this.selectedEnv();
    if (!env) return null;
    return this.healthByEnv()[env.id] ?? null;
  });

  readonly knowledgeEntries = computed<EnvKnowledgeEntry[]>(
    () => this.selectedEnv()?.knowledge ?? [],
  );

  readonly studioTabOptions = computed<readonly ZSegmentOption[]>(() => {
    const kbCount = this.knowledgeEntries().length;
    const credCount = this.draftCredentials().length;
    return [
      { value: 'overview', label: 'Übersicht & Konfiguration' },
      { value: 'k8s', label: 'Kubernetes & Live-Daten' },
      {
        value: 'browser',
        label: credCount > 0 ? `Browser-Test & Login (${credCount})` : 'Browser-Test & Login',
      },
      { value: 'database', label: 'PostgreSQL & Test-DB' },
      {
        value: 'knowledge',
        label: kbCount > 0 ? `Wissen (${kbCount})` : 'Wissen',
      },
    ];
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      untracked(() => {
        if (wsId) {
          void this.loadWorkspaceData();
        } else {
          this.environments.set([]);
          this.selectedEnvId.set(null);
          this.tabResetToken.update((n) => n + 1);
        }
      });
    });
  }

  isTabVisited(tab: StudioTab): boolean {
    return this.visitedTabs().includes(tab);
  }

  async loadWorkspaceData(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    this.loading.set(true);
    this.errorMsg.set(null);
    try {
      const [envRes, sshRes] = await Promise.all([
        this.api.listEnvironments(wsId),
        this.coreApi.listSSHHosts().catch(() => ({ hosts: [] as SSHHost[] })),
      ]);

      const envs = envRes.environments ?? [];
      this.environments.set(envs);
      this.sshHosts.set(sshRes.hosts ?? []);

      if (this.activeTab() === 'k8s') {
        void this.ensureK8sMetadataLoaded(true);
      }

      const currentId = this.selectedEnvId();
      const existing = currentId ? envs.find((e) => e.id === currentId) : undefined;
      if (existing) {
        this.applyEnvToDraft(existing);
      } else if (envs.length > 0) {
        this.selectEnvironment(envs[0].id);
      } else {
        this.selectedEnvId.set(null);
        this.tabResetToken.update((n) => n + 1);
      }
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.loading.set(false);
    }
  }

  private async ensureK8sMetadataLoaded(force = false): Promise<void> {
    if (this.k8sMetadataLoaded && !force) return;
    this.k8sMetadataLoaded = true;
    try {
      const k8sRes = await this.coreApi.getK8sOverview().catch(() => null);
      this.k8sOverview.set(k8sRes);
      if (k8sRes?.kubectlAvailable && k8sRes.currentContext) {
        await this.loadNamespacesForContext(k8sRes.currentContext);
      } else {
        this.k8sNsReqSeq++;
        this.k8sNamespaces.set([]);
      }
    } catch {
      this.k8sNsReqSeq++;
      this.k8sOverview.set(null);
      this.k8sNamespaces.set([]);
    }
  }

  private async loadNamespacesForContext(ctx: string): Promise<void> {
    const seq = ++this.k8sNsReqSeq;
    if (!ctx.trim()) {
      this.k8sNamespaces.set([]);
      return;
    }
    try {
      const res = await this.coreApi.getK8sNamespaces(ctx);
      if (seq !== this.k8sNsReqSeq) return;
      this.k8sNamespaces.set(res.namespaces ?? []);
    } catch {
      if (seq !== this.k8sNsReqSeq) return;
      this.k8sNamespaces.set([]);
    }
  }

  onKubeContextSelected(ctx: string): void {
    this.draftKubeContext.set(ctx);
    if (ctx) {
      void this.loadNamespacesForContext(ctx);
    }
  }

  togglePresetForm(): void {
    const next = !this.showPresetForm();
    if (next && !this.presetProjectName()) {
      this.presetProjectName.set(this.state.selectedWorkspace()?.name ?? '');
    }
    this.showPresetForm.set(next);
  }

  async bootstrapPreset(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    this.creatingPreset.set(true);
    this.errorMsg.set(null);
    try {
      const prodNs = this.presetProdNs().trim() || 'prod';
      const devNs = this.presetDevNs().trim() || 'dev';
      const res = await this.api.createPreset(wsId, {
        projectName: this.presetProjectName().trim() || undefined,
        prodNamespace: prodNs,
        devNamespace: devNs,
        prodUrl: this.presetProdUrl().trim() || undefined,
        devUrl: this.presetDevUrl().trim() || undefined,
      });
      this.showPresetForm.set(false);
      await this.loadWorkspaceData();
      const firstCreated = res.environments?.[0];
      if (firstCreated) {
        this.selectEnvironment(firstCreated.id);
      }
      this.toast.success(`Prod + Dev Preset (${prodNs} / ${devNs}) wurde erstellt.`);
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.creatingPreset.set(false);
    }
  }

  startCreateEnvironment(): void {
    this.isCreatingNew.set(true);
    this.activeTab.set('overview');
    this.draftName.set('');
    this.draftSlug.set('');
    this.draftKind.set('dev');
    this.draftProtected.set(false);
    this.draftDescription.set('');
    this.draftBaseUrl.set('');
    this.draftHealthUrl.set('');
    this.draftLoginUrl.set('');
    this.draftTestRoutesText.set('');
    this.draftKubeContext.set(this.k8sOverview()?.currentContext ?? '');
    this.draftKubeNamespace.set('');
    this.draftLinks.set([]);
    this.draftCredentials.set([]);
    this.draftDb.set(defaultDbConfig());
    this.tabResetToken.update((n) => n + 1);
  }

  cancelCreateEnvironment(): void {
    this.isCreatingNew.set(false);
    const current = this.selectedEnv() ?? this.environments()[0];
    if (current) {
      this.selectEnvironment(current.id);
    }
  }

  selectEnvironment(envId: string): void {
    const env = this.environments().find((e) => e.id === envId);
    if (!env) return;
    this.isCreatingNew.set(false);
    this.selectedEnvId.set(env.id);
    this.applyEnvToDraft(env);
    this.tabResetToken.update((n) => n + 1);
  }

  selectEnvironmentByTarget(target: string): void {
    const match = this.environments().find(
      (e) => e.id === target || e.slug === target || e.name === target,
    );
    if (match) {
      this.selectEnvironment(match.id);
    }
  }

  private applyEnvToDraft(env: Environment): void {
    this.draftName.set(env.name ?? '');
    this.draftSlug.set(env.slug ?? '');
    this.draftKind.set(env.kind ?? 'custom');
    this.draftProtected.set(Boolean(env.protected));
    this.draftDescription.set(env.description ?? '');
    this.draftBaseUrl.set(env.baseUrl ?? '');
    this.draftHealthUrl.set(env.healthUrl ?? '');
    this.draftLoginUrl.set(env.loginUrl ?? '');
    this.draftTestRoutesText.set((env.testRoutes ?? []).join('\n'));
    this.draftKubeContext.set(env.kubeContext ?? '');
    this.draftKubeNamespace.set(env.kubeNamespace ?? '');
    this.draftLinks.set([...(env.links ?? [])]);
    this.draftCredentials.set([...(env.credentials ?? [])]);
    this.draftDb.set({
      ...defaultDbConfig(),
      ...(env.database ?? {}),
      password: '',
    });
  }

  onTabChange(tab: string): void {
    const next = tab as StudioTab;
    this.visitedTabs.update((tabs) => (tabs.includes(next) ? tabs : [...tabs, next]));
    this.activeTab.set(next);
    if (next === 'k8s') {
      void this.ensureK8sMetadataLoaded();
    }
  }

  onDraftNameChange(val: string): void {
    this.draftName.set(val);
    if (this.isCreatingNew() && !this.draftSlug()) {
      this.draftSlug.set(slugifyEnvironmentName(val));
    }
  }

  onDraftKindChange(kind: EnvKind): void {
    this.draftKind.set(kind);
    if (kind === 'prod') {
      this.draftProtected.set(true);
      this.patchDb({ readOnly: true });
    }
  }

  patchOverviewDraft(patch: Partial<EnvOverviewDraft>): void {
    if (patch.name !== undefined) this.draftName.set(patch.name);
    if (patch.slug !== undefined) this.draftSlug.set(patch.slug);
    if (patch.kind !== undefined) this.draftKind.set(patch.kind);
    if (patch.protected !== undefined) this.draftProtected.set(patch.protected);
    if (patch.description !== undefined) this.draftDescription.set(patch.description);
    if (patch.baseUrl !== undefined) this.draftBaseUrl.set(patch.baseUrl);
    if (patch.healthUrl !== undefined) this.draftHealthUrl.set(patch.healthUrl);
    if (patch.loginUrl !== undefined) this.draftLoginUrl.set(patch.loginUrl);
    if (patch.testRoutesText !== undefined) this.draftTestRoutesText.set(patch.testRoutesText);
    if (patch.kubeContext !== undefined) this.draftKubeContext.set(patch.kubeContext);
    if (patch.kubeNamespace !== undefined) this.draftKubeNamespace.set(patch.kubeNamespace);
    if (patch.links !== undefined) this.draftLinks.set(patch.links);
  }

  patchDb(patch: Partial<EnvDatabaseConfig>): void {
    this.draftDb.update((cur) => ({ ...cur, ...patch }));
  }

  addLink(link: EnvResourceLink): void {
    this.draftLinks.update((list) => [...list, link]);
  }

  removeLink(id: string): void {
    this.draftLinks.update((list) => list.filter((l) => l.id !== id));
  }

  async saveCredentials(credentials: EnvCredential[]): Promise<void> {
    this.draftCredentials.set(credentials);
    await this.saveEnvironment();
  }

  replaceEnvironment(updated: Environment): void {
    this.environments.update((list) =>
      list.map((item) => (item.id === updated.id ? updated : item)),
    );
  }

  onKnowledgeAdded(event: { envId: string; entry: EnvKnowledgeEntry }): void {
    this.environments.update((list) =>
      list.map((item) =>
        item.id === event.envId
          ? { ...item, knowledge: [...(item.knowledge ?? []), event.entry] }
          : item,
      ),
    );
  }

  onKnowledgeDeleted(event: { envId: string; entryId: string }): void {
    this.environments.update((list) =>
      list.map((item) =>
        item.id === event.envId
          ? {
              ...item,
              knowledge: (item.knowledge ?? []).filter((k) => k.id !== event.entryId),
            }
          : item,
      ),
    );
  }

  private buildEnvironmentInput(): EnvironmentInput {
    const db = { ...this.draftDb() };
    if (!db.password) {
      delete db.password;
    }

    const credentials = this.draftCredentials().map((c) => {
      const copy = { ...c };
      if (!copy.password) {
        delete copy.password;
      }
      return copy;
    });

    return {
      name: this.draftName().trim(),
      slug: this.draftSlug().trim() || undefined,
      kind: this.draftKind(),
      protected: this.draftProtected(),
      description: this.draftDescription().trim() || undefined,
      baseUrl: this.draftBaseUrl().trim() || undefined,
      healthUrl: this.draftHealthUrl().trim() || undefined,
      loginUrl: this.draftLoginUrl().trim() || undefined,
      testRoutes: parseTestRoutesText(this.draftTestRoutesText()),
      kubeContext: this.draftKubeContext().trim() || undefined,
      kubeNamespace: this.draftKubeNamespace().trim() || undefined,
      links: this.draftLinks(),
      credentials,
      database: db,
    };
  }

  async saveEnvironment(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !this.draftName().trim()) return;

    this.savingEnv.set(true);
    this.errorMsg.set(null);
    try {
      const payload = this.buildEnvironmentInput();
      if (this.isCreatingNew()) {
        const created = await this.api.createEnvironment(wsId, payload);
        this.environments.update((list) => [...list, created]);
        this.isCreatingNew.set(false);
        this.selectedEnvId.set(created.id);
        this.applyEnvToDraft(created);
        this.toast.success(`Umgebung „${created.name}“ wurde angelegt.`);
      } else {
        const envId = this.selectedEnvId();
        if (!envId) return;
        const updated = await this.api.updateEnvironment(wsId, envId, payload);
        this.replaceEnvironment(updated);
        this.applyEnvToDraft(updated);
        this.toast.success(`Umgebung „${updated.name}“ gespeichert.`);
      }
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.savingEnv.set(false);
    }
  }

  async deleteSelectedEnvironment(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: env.protected
          ? `Geschützte Umgebung „${env.name}“ löschen?`
          : `Umgebung „${env.name}“ löschen?`,
        body: env.protected
          ? `ACHTUNG: „${env.name}“ ist geschützt! Wirklich dauerhaft löschen? Alle Verknüpfungen, Zugangsdaten, DB-Konfigurationen und Wissenseinträge dieser Umgebung werden entfernt.`
          : `Umgebung „${env.name}“ wirklich dauerhaft löschen? Diese Aktion lässt sich nicht rückgängig machen.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    this.deletingEnv.set(true);
    this.errorMsg.set(null);
    try {
      await this.api.deleteEnvironment(wsId, env.id);
      const remaining = this.environments().filter((e) => e.id !== env.id);
      this.environments.set(remaining);
      if (remaining.length > 0) {
        this.selectEnvironment(remaining[0].id);
      } else {
        this.selectedEnvId.set(null);
        this.tabResetToken.update((n) => n + 1);
      }
      this.toast.success(`Umgebung „${env.name}“ gelöscht.`);
    } catch (err: unknown) {
      this.errorMsg.set(extractError(err));
    } finally {
      this.deletingEnv.set(false);
    }
  }

  // --- Live Health Check ---
  async probeSelectedEnvHealth(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.probingHealthFor.set(env.id);
    try {
      const res = await this.api.probeHealth(wsId, env.id);
      this.healthByEnv.update((cache) => ({ ...cache, [env.id]: res }));
      if (res.ok) {
        this.toast.success(
          `${env.name}: ${res.statusCode} ${res.statusText || 'OK'} (${res.latencyMs} ms)`,
        );
      }
    } catch (err: unknown) {
      const fallback: EnvHealthProbeResult = {
        ok: false,
        url: env.healthUrl || env.baseUrl || '',
        statusCode: 0,
        statusText: 'Fehler',
        latencyMs: 0,
        error: extractError(err),
        checkedAt: new Date().toISOString(),
      };
      this.healthByEnv.update((cache) => ({ ...cache, [env.id]: fallback }));
    } finally {
      if (this.probingHealthFor() === env.id) {
        this.probingHealthFor.set(null);
      }
    }
  }
}
