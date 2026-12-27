import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDialog,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  HarnessResult,
  Job,
  LayerRepoStatus,
  ProjectScript,
  RepoStatus,
  ScriptRunResult,
  Workspace,
  WorkspaceRuntimeState,
} from '../../core/models';
import {
  DiffReviewScope,
  ExtendedDiffReviewReport,
  diffScopeLabel,
  extractGitActionOutput,
  findingCategoryLabel,
  findingCategoryStatus,
  findingSeverityLabel,
  findingSeverityStatus,
  formatDuration,
  normalizeDiffReviewReport,
  scriptSourceBadgeStatus,
} from './repos-ui.util';

@Component({
  selector: 'app-repos',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZSelect,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './repos.component.html',
  styleUrl: './repos.component.css',
})
export class ReposComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);
  private readonly router = inject(Router);

  readonly diffScopeLabel = diffScopeLabel;
  readonly findingSeverityStatus = findingSeverityStatus;
  readonly findingSeverityLabel = findingSeverityLabel;
  readonly findingCategoryStatus = findingCategoryStatus;
  readonly findingCategoryLabel = findingCategoryLabel;
  readonly scriptSourceBadgeStatus = scriptSourceBadgeStatus;
  readonly formatDuration = formatDuration;

  newName = '';
  newPath = '';
  newGroup = 'Core';
  newProvider = 'claude-code';
  readonly adding = signal(false);

  readonly gitStatus = signal<RepoStatus | null>(null);
  readonly multiRepos = signal<LayerRepoStatus[]>([]);
  readonly loadingMulti = signal(false);
  readonly settingUpLayer = signal<string | null>(null);
  readonly diffOutput = signal<string>('');
  readonly wipMessage = signal<string>('');
  readonly lastHarnessResult = signal<HarnessResult | null>(null);

  readonly diffScope = signal<DiffReviewScope>('working');
  readonly diffReview = signal<ExtendedDiffReviewReport | null>(null);
  readonly scanningDiff = signal<boolean>(false);
  readonly launchingAIReview = signal<boolean>(false);
  readonly diffReviewError = signal<string>('');

  readonly projectScripts = signal<ProjectScript[]>([]);
  readonly loadingScripts = signal<boolean>(false);
  readonly scriptsError = signal<string>('');
  readonly runningScriptId = signal<string | null>(null);
  readonly scriptResult = signal<ScriptRunResult | null>(null);

  private lastWorkspaceId: string | null = null;
  private diffScanSeq = 0;
  private multiGitReqSeq = 0;
  private gitReqSeq = 0;
  private diffReqSeq = 0;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.lastWorkspaceId) return;
        this.lastWorkspaceId = wsId;
        this.diffScanSeq++;
        this.multiGitReqSeq++;
        this.gitReqSeq++;
        this.diffReqSeq++;
        if (wsId) {
          this.wipMessage.set('');
          this.diffReview.set(null);
          this.diffReviewError.set('');
          this.scanningDiff.set(false);
          this.scriptResult.set(null);
          this.runningScriptId.set(null);
          void this.loadGit(wsId);
          void this.loadMultiGit(wsId);
          void this.loadProjectScripts(wsId);
        } else {
          this.gitStatus.set(null);
          this.multiRepos.set([]);
          this.loadingMulti.set(false);
          this.diffOutput.set('');
          this.wipMessage.set('');
          this.diffReview.set(null);
          this.diffReviewError.set('');
          this.scanningDiff.set(false);
          this.projectScripts.set([]);
          this.scriptsError.set('');
          this.loadingScripts.set(false);
          this.runningScriptId.set(null);
          this.scriptResult.set(null);
        }
      });
    });
  }

  async addWorkspace(): Promise<void> {
    if (!this.newPath.trim()) {
      this.toast.error('Bitte einen gültigen lokalen Ordnerpfad angeben.');
      return;
    }
    this.adding.set(true);
    try {
      const ws = await this.api.addWorkspace({
        name: this.newName.trim(),
        path: this.newPath.trim(),
        group: this.newGroup.trim() || 'Default',
        defaultProvider: this.newProvider,
      });
      this.newName = '';
      this.newPath = '';
      await this.state.refreshWorkspaces();
      this.state.selectWorkspace(ws.id);
      this.toast.success(`Workspace „${ws.name}“ hinzugefügt.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Workspace konnte nicht hinzugefügt werden.'));
    } finally {
      this.adding.set(false);
    }
  }

  async removeWorkspace(ws: Workspace): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `Workspace „${ws.name}“ entfernen?`,
        body: `Der Workspace (${ws.path}) wird aus der Zenit-Ops-Konfiguration entfernt. Lokale Dateien und Git-Repositories auf der Festplatte bleiben unverändert erhalten.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    try {
      await this.api.deleteWorkspace(ws.id);
      await this.state.refreshWorkspaces();
      this.toast.show(`Workspace „${ws.name}“ aus Konfiguration entfernt (Dateien bleiben erhalten).`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  async runHarnessSetup(ws: Workspace): Promise<void> {
    try {
      const res = await this.api.setupHarness(ws.id);
      this.lastHarnessResult.set(res);
      await this.state.refreshWorkspaces();
      await this.loadMultiGit(ws.id);
      this.toast.success(`Harness (.agent/) für „${ws.name}“ eingerichtet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Harness-Setup fehlgeschlagen.'));
    }
  }

  async runLayerHarnessSetup(workspaceId: string, layerId: string, layerName: string): Promise<void> {
    this.settingUpLayer.set(layerId);
    try {
      const res = await this.api.setupLayerHarness(workspaceId, layerId);
      this.lastHarnessResult.set(res);
      await this.loadMultiGit(workspaceId);
      await this.state.refreshWorkspaces();
      this.toast.success(`Harness (.agent/) für Repo „${layerName}“ eingerichtet.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Layer-Harness fehlgeschlagen.'));
    } finally {
      this.settingUpLayer.set(null);
    }
  }

  async loadMultiGit(workspaceId: string): Promise<void> {
    const seq = ++this.multiGitReqSeq;
    this.loadingMulti.set(true);
    try {
      const res = await this.api.getMultiGitStatus(workspaceId);
      if (seq !== this.multiGitReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.multiRepos.set(res.repos ?? []);
    } catch {
      if (seq !== this.multiGitReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.multiRepos.set([]);
    } finally {
      if (seq === this.multiGitReqSeq && this.state.selectedWorkspace()?.id === workspaceId) {
        this.loadingMulti.set(false);
      }
    }
  }

  async loadGit(workspaceId: string): Promise<void> {
    const seq = ++this.gitReqSeq;
    try {
      const st = await this.api.getGitStatus(workspaceId);
      if (seq !== this.gitReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.gitStatus.set(st);
      this.diffOutput.set('');
    } catch {
      if (seq !== this.gitReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.gitStatus.set(null);
    }
  }

  async loadDiff(workspaceId: string, file: string): Promise<void> {
    const seq = ++this.diffReqSeq;
    try {
      const res = await this.api.getGitDiff(workspaceId, file);
      if (seq !== this.diffReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.diffOutput.set(res.diff || 'Keine uncommitteten Diff-Änderungen vorhanden.');
    } catch {
      if (seq !== this.diffReqSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.toast.error('Diff konnte nicht geladen werden.');
    }
  }

  async runGitAction(action: 'wip' | 'pull' | 'push'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res =
        action === 'wip'
          ? await this.api.gitWipCommit(ws.id, this.wipMessage().trim())
          : action === 'pull'
            ? await this.api.gitPull(ws.id)
            : await this.api.gitPush(ws.id);
      if (action === 'wip') {
        this.wipMessage.set('');
      }
      this.toast.success(`Git ${res.action}: ${res.output || 'OK'}`);
      await this.loadGit(ws.id);
      await this.loadMultiGit(ws.id);
    } catch (err: unknown) {
      const output = extractGitActionOutput(err);
      this.toast.error(output || extractError(err, 'Git-Aktion fehlgeschlagen.'));
    }
  }

  onDiffScopeChange(scope: DiffReviewScope): void {
    this.diffScope.set(scope);
    const ws = this.state.selectedWorkspace();
    if (ws && this.diffReview() && !this.scanningDiff()) {
      void this.scanDiffReview(ws.id);
    }
  }

  async scanDiffReview(workspaceId: string): Promise<void> {
    const seq = ++this.diffScanSeq;
    const scope = this.diffScope();
    this.scanningDiff.set(true);
    this.diffReviewError.set('');
    try {
      const report = await firstValueFrom(
        this.http.get<ExtendedDiffReviewReport>(
          `/api/workspaces/${encodeURIComponent(workspaceId)}/review/diff?scope=${encodeURIComponent(scope)}`,
        ),
      );
      if (seq !== this.diffScanSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.diffReview.set(normalizeDiffReviewReport(report, scope));
      if (report.safeToCommit) {
        this.toast.success(`Diff (${diffScopeLabel(scope)}) geprüft — bereit für Commit.`);
      } else {
        this.toast.error(`Diff (${diffScopeLabel(scope)}) geprüft — ${report.criticalCount} kritische Funde erkannt!`);
      }
    } catch (err: unknown) {
      if (seq !== this.diffScanSeq || this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = extractError(err, 'Diff-Prüfung fehlgeschlagen.');
      this.diffReviewError.set(msg);
      this.toast.error(msg);
    } finally {
      if (seq === this.diffScanSeq && this.state.selectedWorkspace()?.id === workspaceId) {
        this.scanningDiff.set(false);
      }
    }
  }

  async launchAIDiffReview(workspaceId: string): Promise<void> {
    this.launchingAIReview.set(true);
    this.diffReviewError.set('');
    const scope = this.diffScope();
    try {
      const res = await firstValueFrom(
        this.http.post<{
          job: Job;
          report: ExtendedDiffReviewReport;
          runtime: WorkspaceRuntimeState;
        }>(`/api/workspaces/${encodeURIComponent(workspaceId)}/review/ai`, { scope }),
      );
      if (res.report && this.state.selectedWorkspace()?.id === workspaceId) {
        this.diffReview.set(normalizeDiffReviewReport(res.report, scope));
      }
      await this.state.refreshWorkspaces();
      this.toast.success('KI Deep-Review gestartet — Weiterleitung zu Mission Control.');
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      const msg = extractError(err, 'KI Deep-Review konnte nicht gestartet werden.');
      this.diffReviewError.set(msg);
      this.toast.error(msg);
    } finally {
      this.launchingAIReview.set(false);
    }
  }

  applySuggestedCommit(message: string): void {
    const trimmed = message.trim();
    if (!trimmed) return;
    this.wipMessage.set(trimmed);
    this.toast.success('Commit-Nachricht ins Commit-Feld übernommen.');
  }

  async copySuggestedCommit(message: string): Promise<void> {
    const trimmed = message.trim();
    if (!trimmed) return;
    try {
      await navigator.clipboard.writeText(trimmed);
      this.toast.success('Commit-Message in die Zwischenablage kopiert.');
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  async loadProjectScripts(workspaceId: string): Promise<void> {
    this.loadingScripts.set(true);
    this.scriptsError.set('');
    try {
      const res = await this.api.listProjectScripts(workspaceId);
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.projectScripts.set(res.scripts ?? []);
    } catch (err: unknown) {
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      const msg = extractError(err, 'Projekt-Skripte konnten nicht geladen werden.');
      this.projectScripts.set([]);
      this.scriptsError.set(msg);
    } finally {
      if (this.state.selectedWorkspace()?.id === workspaceId) {
        this.loadingScripts.set(false);
      }
    }
  }

  async runProjectScript(workspaceId: string, script: ProjectScript): Promise<void> {
    this.runningScriptId.set(script.id);
    try {
      const res = await this.api.runProjectScript(workspaceId, { scriptId: script.id });
      if (this.state.selectedWorkspace()?.id !== workspaceId) {
        return;
      }
      this.scriptResult.set(res);
      if (res.ok) {
        this.toast.success(`Skript „${script.name}“ erfolgreich (${formatDuration(res.durationSec)}).`);
      } else {
        this.toast.error(`Skript „${script.name}“ fehlgeschlagen (Exit ${res.exitCode}).`);
      }
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Skript-Ausführung fehlgeschlagen.'));
    } finally {
      if (this.runningScriptId() === script.id) {
        this.runningScriptId.set(null);
      }
    }
  }
}
