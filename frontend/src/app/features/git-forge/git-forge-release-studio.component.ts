import { HttpClient } from '@angular/common/http';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { AutopilotApiService } from '../../core/autopilot-api.service';
import type { MultiRepoReleasePlan } from '../../core/autopilot.models';
import type { DetectedForgeRepo, ForgeInstance } from '../../core/forge.models';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type {
  AIReleasePlanResult,
  ChangelogResult,
  PublishReleaseResult,
  ReleasePreflightResult,
  TagResult,
  UnifiedReleasePlan,
} from '../../core/forge-sync.models';
import type { ChecklistItem, LayerConfig } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  buildBumpButtons,
  buildReleaseTitle,
  countEnabledPipelineSteps,
  formatForgeDate,
  hostFromUrl,
  looksLikePrerelease,
  providerBadgeStatus,
  providerLabel,
  shortSha,
} from './git-forge-ui.util';
import type { BumpChoiceKey, BumpOptionButton } from './git-forge-ui.util';
import { ReleaseStudioMultiRepoMatrixComponent } from './release-studio-multi-repo-matrix.component';
import { ReleaseStudioPipelinePanelComponent } from './release-studio-pipeline-panel.component';
import { ReleaseStudioPreflightPanelComponent } from './release-studio-preflight-panel.component';
import { ReleaseStudioTagsPanelComponent } from './release-studio-tags-panel.component';
import { ReleaseStudioVersionChangelogComponent } from './release-studio-version-changelog.component';

@Component({
  selector: 'app-git-forge-release-studio',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
    ReleaseStudioPreflightPanelComponent,
    ReleaseStudioMultiRepoMatrixComponent,
    ReleaseStudioVersionChangelogComponent,
    ReleaseStudioPipelinePanelComponent,
    ReleaseStudioTagsPanelComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-release-studio.component.html',
  styleUrl: './git-forge-release-studio.component.css',
})
export class GitForgeReleaseStudioComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly initialTag = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly detected = input<DetectedForgeRepo | null>(null);

  readonly activeLayerConfig = computed<LayerConfig | null>(() => {
    const ws = this.state.selectedWorkspace();
    const lid = this.layerId().trim();
    if (!ws?.layers?.length || !lid) return null;
    return ws.layers.find((l) => l.id === lid) ?? null;
  });

  readonly state = inject(WorkstationStateService);
  private readonly http = inject(HttpClient);
  private readonly syncApi = inject(ForgeSyncApiService);
  private readonly autopilotApi = inject(AutopilotApiService);
  private readonly toast = inject(ZToast);

  // Plan & Changelog state
  readonly plan = signal<UnifiedReleasePlan | null>(null);
  readonly activeChangelog = signal<ChangelogResult | null>(null);
  readonly loadingPlan = signal<boolean>(false);
  readonly planError = signal<string>('');
  readonly regeneratingChangelog = signal<boolean>(false);
  readonly refining = signal<boolean>(false);

  // Instance override
  readonly selectedInstanceId = signal<string>('');

  // Version & Release-Notes Editor state
  readonly selectedBump = signal<BumpChoiceKey>('recommended');
  readonly tagName = signal<string>('');
  readonly releaseName = signal<string>('');
  readonly targetRef = signal<string>('');
  readonly releaseBody = signal<string>('');
  readonly showExistingChangelog = signal<boolean>(false);

  // 1-Klick End-to-End Release-Pipeline options
  readonly writeChangelogFile = signal<boolean>(true);
  readonly commitChangelog = signal<boolean>(true);
  readonly commitMessage = signal<string>('');
  readonly pushBranch = signal<boolean>(true);
  readonly createTag = signal<boolean>(true);
  readonly pushTag = signal<boolean>(true);
  readonly publishForgeRelease = signal<boolean>(true);
  readonly draft = signal<boolean>(false);
  readonly prerelease = signal<boolean>(false);
  readonly useTokenHttps = signal<boolean>(false);

  // Publish & Tag execution state
  readonly publishing = signal<boolean>(false);
  readonly publishResult = signal<PublishReleaseResult | null>(null);
  readonly creatingTagOnly = signal<boolean>(false);
  readonly lastTagResult = signal<TagResult | null>(null);

  // Release Checklist state
  readonly checklist = signal<ChecklistItem[]>([]);
  readonly savingChecklist = signal<boolean>(false);

  // Release Preflight & AI Release Planner state
  readonly runningPreflight = signal<boolean>(false);
  readonly preflightResult = signal<ReleasePreflightResult | null>(null);
  readonly preflightError = signal<string>('');
  readonly launchingAIPlan = signal<boolean>(false);
  readonly aiPlanResult = signal<AIReleasePlanResult | null>(null);

  // Multi-Repo Release Matrix state
  readonly loadingMultiPlan = signal<boolean>(false);
  readonly multiPlan = signal<MultiRepoReleasePlan | null>(null);
  readonly multiPlanError = signal<string>('');
  readonly multiMatrixOpen = signal<boolean>(false);

  private planReqSeq = 0;
  private changelogReqSeq = 0;

  readonly providerLabel = providerLabel;
  readonly providerBadgeStatus = providerBadgeStatus;
  readonly hostFromUrl = hostFromUrl;
  readonly shortSha = shortSha;
  readonly formatDate = formatForgeDate;

  readonly effectiveDetected = computed<DetectedForgeRepo | null>(() => {
    const clDet = this.activeChangelog()?.detected;
    if (clDet && (clDet.detected || clDet.repoPath)) {
      return clDet;
    }
    return this.detected();
  });

  readonly bumpButtons = computed<BumpOptionButton[]>(() => {
    return buildBumpButtons(this.activeChangelog()?.bumpOptions);
  });

  readonly enabledPipelineStepCount = computed<number>(() => {
    return countEnabledPipelineSteps({
      writeChangelogFile: this.writeChangelogFile(),
      commitChangelog: this.commitChangelog(),
      pushBranch: this.pushBranch(),
      createTag: this.createTag(),
      pushTag: this.pushTag(),
      publishForgeRelease: this.publishForgeRelease(),
    });
  });

  readonly canPublish = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      this.enabledPipelineStepCount() > 0 &&
      !this.publishing()
    );
  });

  readonly canCreateTagOnly = computed<boolean>(() => {
    return (
      Boolean(this.workspaceId()) &&
      Boolean(this.tagName().trim()) &&
      !this.creatingTagOnly() &&
      !this.publishing()
    );
  });

  readonly completedChecklistCount = computed<number>(() => {
    return this.checklist().filter((item) => item.done).length;
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      untracked(() => {
        this.selectedInstanceId.set('');
        this.publishResult.set(null);
        this.lastTagResult.set(null);
        this.preflightResult.set(null);
        this.preflightError.set('');
        this.aiPlanResult.set(null);
        this.multiPlan.set(null);
        this.multiPlanError.set('');
        this.showExistingChangelog.set(false);

        if (wsId) {
          void this.loadPlan({ workspaceId: wsId, layerId: lid });
        } else {
          this.plan.set(null);
          this.activeChangelog.set(null);
          this.checklist.set([]);
          this.planError.set('');
        }
      });
    });
  }

  async loadMultiRepoReleasePlan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || this.loadingMultiPlan()) return;
    this.loadingMultiPlan.set(true);
    this.multiPlanError.set('');
    this.multiMatrixOpen.set(true);
    try {
      const res = await this.autopilotApi.getMultiRepoReleasePlan(wsId);
      this.multiPlan.set(res);
      if (res.allReady) {
        this.toast.success(`Alle ${res.layers.length} Repos sind release-bereit.`);
      } else {
        this.toast.show(
          `Multi-Repo-Analyse abgeschlossen (${res.layers.length} Repos geprüft).`,
          { status: 'info' },
        );
      }
    } catch (err: unknown) {
      this.multiPlanError.set(
        extractError(err, 'Multi-Repo Release-Matrix konnte nicht geladen werden.'),
      );
    } finally {
      this.loadingMultiPlan.set(false);
    }
  }

  async loadPlan(opts?: {
    workspaceId?: string;
    layerId?: string;
    fetchTags?: boolean;
    preserveResult?: boolean;
  }): Promise<void> {
    const wsId = opts?.workspaceId ?? this.workspaceId();
    const lid = opts?.layerId ?? this.layerId();
    if (!wsId) return;

    const seq = ++this.planReqSeq;
    this.loadingPlan.set(true);
    this.planError.set('');
    if (!opts?.preserveResult) {
      this.publishResult.set(null);
      this.lastTagResult.set(null);
    }

    try {
      const result = await this.syncApi.getUnifiedReleasePlan(wsId, {
        layerId: lid || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        fetchTags: opts?.fetchTags,
      });
      if (seq !== this.planReqSeq) return;

      this.plan.set(result);
      this.activeChangelog.set(result.changelog);
      this.checklist.set((result.checklist ?? []).map((item) => ({ ...item })));

      const requestedTag = this.initialTag().trim();
      const nextTag =
        requestedTag ||
        result.changelog?.nextTag ||
        result.changelog?.bumpOptions?.recommended ||
        '';
      this.selectedBump.set(requestedTag ? 'custom' : 'recommended');
      this.tagName.set(nextTag);
      this.releaseName.set(
        buildReleaseTitle(
          result.workspaceName,
          result.changelog?.repoName,
          nextTag,
          this.activeLayerConfig()?.name || '',
        ),
      );
      this.targetRef.set(result.branch || '');
      this.releaseBody.set(result.changelog?.markdown ?? '');
      this.prerelease.set(looksLikePrerelease(nextTag));

      if (requestedTag && requestedTag !== (result.changelog?.nextTag || '').trim()) {
        void this.runGenerateChangelog({ nextTag: requestedTag });
      }

      if (opts?.fetchTags) {
        this.toast.success('Tags vom Remote aktualisiert und Release-Plan neu berechnet.');
      }
    } catch (err: unknown) {
      if (seq !== this.planReqSeq) return;
      const msg = extractError(err, 'Release-Plan konnte nicht geladen werden.');
      this.planError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.planReqSeq) {
        this.loadingPlan.set(false);
      }
    }
  }

  onInstanceOverrideChange(instanceId: string): void {
    this.selectedInstanceId.set(instanceId);
    void this.loadPlan();
  }

  async selectBumpOption(opt: BumpOptionButton): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId || !opt.version) return;

    this.selectedBump.set(opt.key);
    this.tagName.set(opt.version);
    const p = this.plan();
    this.releaseName.set(
      buildReleaseTitle(
        p?.workspaceName,
        this.activeChangelog()?.repoName,
        opt.version,
        this.activeLayerConfig()?.name || '',
      ),
    );
    this.prerelease.set(opt.key === 'prerelease' || looksLikePrerelease(opt.version));

    await this.runGenerateChangelog({
      bump: opt.bumpParam || undefined,
      nextTag: opt.version,
    });
  }

  onTagNameInput(value: string): void {
    this.tagName.set(value);
    const trimmed = value.trim();
    const matched = this.bumpButtons().find((b) => b.version === trimmed);
    this.selectedBump.set(matched ? matched.key : 'custom');
    const p = this.plan();
    if (trimmed) {
      this.releaseName.set(
        buildReleaseTitle(
          p?.workspaceName,
          this.activeChangelog()?.repoName,
          trimmed,
          this.activeLayerConfig()?.name || '',
        ),
      );
      this.prerelease.set(looksLikePrerelease(trimmed));
    }
  }

  async regenerateForCurrentTag(): Promise<void> {
    const nextTag = this.tagName().trim();
    if (!nextTag) {
      this.toast.warning('Bitte zuerst einen Tag-Namen angeben.');
      return;
    }
    await this.runGenerateChangelog({ nextTag });
    this.toast.success(`Changelog für ${nextTag} neu generiert.`);
  }

  private async runGenerateChangelog(params: { bump?: string; nextTag?: string }): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const seq = ++this.changelogReqSeq;
    this.regeneratingChangelog.set(true);
    try {
      const updated = await this.syncApi.generateChangelog(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        bump: params.bump,
        nextTag: params.nextTag,
        repoName:
          this.activeChangelog()?.repoName ||
          this.activeLayerConfig()?.name ||
          this.plan()?.workspaceName ||
          undefined,
        useTokenHttps: this.useTokenHttps() || undefined,
      });
      if (seq !== this.changelogReqSeq) return;

      this.activeChangelog.set(updated);
      this.releaseBody.set(updated.markdown ?? '');
      if (updated.nextTag) {
        this.tagName.set(updated.nextTag);
      }
    } catch (err: unknown) {
      if (seq !== this.changelogReqSeq) return;
      this.toast.error(extractError(err, 'Changelog konnte nicht generiert werden.'));
    } finally {
      if (seq === this.changelogReqSeq) {
        this.regeneratingChangelog.set(false);
      }
    }
  }

  toggleExistingChangelog(): void {
    this.showExistingChangelog.update((open) => !open);
  }

  resetBodyToGenerated(): void {
    const cl = this.activeChangelog();
    if (!cl) return;
    this.releaseBody.set(cl.markdown ?? '');
    this.toast.info('Release-Notes auf den generierten Entwurf zurückgesetzt.');
  }

  onWriteChangelogChange(checked: boolean): void {
    this.writeChangelogFile.set(checked);
    if (!checked) {
      this.commitChangelog.set(false);
    }
  }

  async publishRelease(): Promise<void> {
    const wsId = this.workspaceId();
    const tag = this.tagName().trim();
    if (!wsId || !tag) {
      this.toast.warning('Workspace und Tag-Name sind erforderlich.');
      return;
    }

    const name = this.releaseName().trim() || tag;
    const ref = this.targetRef().trim();
    const commitMsg = this.commitMessage().trim();
    const shouldWriteChangelog = this.writeChangelogFile();
    const shouldCommitChangelog = shouldWriteChangelog && this.commitChangelog();

    this.publishing.set(true);
    this.publishResult.set(null);
    this.lastTagResult.set(null);

    try {
      const res = await this.syncApi.publishRelease(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: tag,
        targetRef: ref || undefined,
        name,
        body: this.releaseBody(),
        draft: this.draft(),
        prerelease: this.prerelease(),
        writeChangelogFile: shouldWriteChangelog,
        commitChangelog: shouldCommitChangelog,
        commitMessage: commitMsg || undefined,
        pushBranch: this.pushBranch(),
        createTag: this.createTag(),
        pushTag: this.pushTag(),
        publishForgeRelease: this.publishForgeRelease(),
        useTokenHttps: this.useTokenHttps(),
      });

      this.publishResult.set(res);
      if (res.ok) {
        this.toast.success(`Release ${res.tagName} wurde erfolgreich veröffentlicht.`);
        this.commitMessage.set('');
        await this.loadPlan({ preserveResult: true });
      } else {
        this.toast.error(res.error || 'Release-Pipeline mit Fehlern beendet.');
      }
    } catch (err: unknown) {
      const maybeResult = this.extractPublishResult(err);
      if (maybeResult) {
        this.publishResult.set(maybeResult);
        this.toast.error(maybeResult.error || 'Release-Pipeline fehlgeschlagen.');
      } else {
        this.toast.error(extractError(err, 'Release konnte nicht veröffentlicht werden.'));
      }
    } finally {
      this.publishing.set(false);
    }
  }

  async createTagOnly(): Promise<void> {
    const wsId = this.workspaceId();
    const tag = this.tagName().trim();
    if (!wsId || !tag) {
      this.toast.warning('Workspace und Tag-Name sind erforderlich.');
      return;
    }

    this.creatingTagOnly.set(true);
    this.lastTagResult.set(null);
    try {
      const res = await this.syncApi.createTag(wsId, {
        layerId: this.layerId() || undefined,
        instanceId: this.selectedInstanceId() || undefined,
        tagName: tag,
        targetRef: this.targetRef().trim() || undefined,
        message: this.releaseName().trim() || `Release ${tag}`,
        annotated: this.createTag(),
        push: this.pushTag(),
        useTokenHttps: this.useTokenHttps(),
      });
      this.lastTagResult.set(res);
      if (res.ok) {
        this.toast.success(
          res.pushed
            ? `Git-Tag ${res.tagName} erstellt und zum Remote gepusht.`
            : `Git-Tag ${res.tagName} lokal erstellt.`,
        );
        await this.loadPlan({ preserveResult: true });
      } else {
        this.toast.error(res.error || `Git-Tag ${tag} konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Git-Tag konnte nicht erstellt werden.'));
    } finally {
      this.creatingTagOnly.set(false);
    }
  }

  async refineWithAI(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const layerId = this.layerId().trim();
    const query = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';

    this.refining.set(true);
    try {
      await firstValueFrom(
        this.http.post<{ job: unknown }>(
          `/api/releases/${encodeURIComponent(wsId)}/refine${query}`,
          {
            provider: this.state.activeProvider(),
            layerId: layerId || undefined,
          },
        ),
      );
      this.toast.success(
        'KI-Verfeinerung in Mission Control gestartet — Ergebnis erscheint im Live-Stream.',
      );
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Verfeinerung fehlgeschlagen.'));
    } finally {
      this.refining.set(false);
    }
  }

  async runPreflight(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.runningPreflight.set(true);
    this.preflightError.set('');
    try {
      const res = await this.syncApi.runReleasePreflight(wsId, {
        layerId: this.layerId() || undefined,
        targetRef: this.targetRef().trim() || undefined,
        tag: this.tagName().trim() || undefined,
      });
      this.preflightResult.set(res);
      this.toast.success('Release-Preflight abgeschlossen.');
    } catch (err: unknown) {
      const msg = extractError(err, 'Preflight-Prüfung fehlgeschlagen.');
      this.preflightError.set(msg);
      this.toast.error(msg);
    } finally {
      this.runningPreflight.set(false);
    }
  }

  async launchAIPlan(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.launchingAIPlan.set(true);
    try {
      const res = await this.syncApi.launchAIReleasePlan(wsId, {
        layerId: this.layerId() || undefined,
        targetTag: this.tagName().trim() || undefined,
        provider: this.state.activeProvider(),
      });
      this.aiPlanResult.set(res);
      this.toast.success('KI-Release-Planer gestartet — Status erscheint in Mission Control.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Release-Planer konnte nicht gestartet werden.'));
    } finally {
      this.launchingAIPlan.set(false);
    }
  }

  async copyMarkdown(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.releaseBody());
      this.toast.success('Markdown in Zwischenablage kopiert.');
    } catch {
      this.toast.show('Kopieren nicht verfügbar.');
    }
  }

  toggleChecklistItem(index: number, checked: boolean): void {
    this.checklist.update((items) =>
      items.map((item, idx) => (idx === index ? { ...item, done: checked } : item)),
    );
  }

  async saveChecklist(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;

    const layerId = this.layerId().trim();
    const query = layerId ? `?layerId=${encodeURIComponent(layerId)}` : '';

    this.savingChecklist.set(true);
    try {
      const res = await firstValueFrom(
        this.http.put<{ checklist?: ChecklistItem[] }>(
          `/api/releases/${encodeURIComponent(wsId)}/checklist${query}`,
          {
            layerId: layerId || undefined,
            checklist: this.checklist(),
          },
        ),
      );
      if (res.checklist) {
        this.checklist.set(res.checklist.map((item) => ({ ...item })));
      }
      this.toast.success('Release-Checkliste gespeichert.');
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Checkliste konnte nicht gespeichert werden.'));
    } finally {
      this.savingChecklist.set(false);
    }
  }

  private extractPublishResult(err: unknown): PublishReleaseResult | null {
    if (!err || typeof err !== 'object' || !('error' in err)) {
      return null;
    }
    const body = err.error;
    if (body && typeof body === 'object' && 'steps' in body && Array.isArray(body.steps)) {
      return body as PublishReleaseResult;
    }
    return null;
  }
}
