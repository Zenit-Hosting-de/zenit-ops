import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { ForgeApiService } from '../../core/forge-api.service';
import type { DetectedForgeRepo, ForgeIssue } from '../../core/forge.models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import {
  type ForgeStateFilter,
  filterLabel,
  parseLabelsCsv,
  providerLabel,
} from './git-forge-ui.util';

export interface ForgeNewIssueFormDraft {
  title: string;
  labels: string;
  body: string;
}

export function defaultForgeNewIssueFormDraft(): ForgeNewIssueFormDraft {
  return {
    title: '',
    labels: '',
    body: '',
  };
}

@Component({
  selector: 'app-git-forge-issues-tab',
  standalone: true,
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-forge-issues-tab.component.html',
  styleUrl: './git-forge-issues-tab.component.css',
})
export class GitForgeIssuesTabComponent {
  private readonly forgeApi = inject(ForgeApiService);
  private readonly api = inject(ApiService);
  private readonly http = inject(HttpClient);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly workspaceId = input<string>('');
  readonly layerId = input<string>('');
  readonly activeDetected = input<DetectedForgeRepo | null>(null);

  readonly openInstancesTab = output<void>();

  readonly issues = signal<ForgeIssue[]>([]);
  readonly loadingIssues = signal<boolean>(false);
  readonly issuesError = signal<string>('');
  readonly issueStateFilter = signal<ForgeStateFilter>('open');
  readonly commentingIssueNumber = signal<number | null>(null);
  readonly issueCommentBody = signal<string>('');
  readonly submittingIssueComment = signal<boolean>(false);
  readonly updatingIssueStateNumber = signal<number | null>(null);
  readonly creatingTaskIssueNumber = signal<number | null>(null);
  readonly taskCreatedIssues = signal<Record<number, boolean>>({});
  readonly solvingIssueNumber = signal<number | null>(null);
  readonly newIssueForm = signal<ForgeNewIssueFormDraft>(defaultForgeNewIssueFormDraft());
  readonly creatingIssue = signal<boolean>(false);

  readonly filterLabel = filterLabel;

  private issuesReqSeq = 0;

  resetForWorkspaceChange(): void {
    this.issuesReqSeq++;
    this.issues.set([]);
    this.issuesError.set('');
    this.commentingIssueNumber.set(null);
    this.issueCommentBody.set('');
    this.taskCreatedIssues.set({});
  }

  resetForLayerChange(): void {
    this.issuesReqSeq++;
    this.commentingIssueNumber.set(null);
    this.issueCommentBody.set('');
    this.taskCreatedIssues.set({});
  }

  onIssueFilterChange(next: ForgeStateFilter): void {
    this.issueStateFilter.set(next);
    void this.loadIssues();
  }

  async loadIssues(wsIdOverride?: string, layerIdOverride?: string): Promise<void> {
    const wsId = wsIdOverride ?? this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const layerId = (layerIdOverride !== undefined ? layerIdOverride : this.layerId()) || undefined;
    const seq = ++this.issuesReqSeq;
    this.loadingIssues.set(true);
    this.issuesError.set('');
    try {
      const res = await this.forgeApi.listIssues(wsId, {
        layerId,
        state: this.issueStateFilter(),
        limit: 50,
      });
      if (seq !== this.issuesReqSeq || this.state.selectedWorkspace()?.id !== wsId) return;
      this.issues.set(res.issues ?? []);
    } catch (err: unknown) {
      if (seq !== this.issuesReqSeq || this.state.selectedWorkspace()?.id !== wsId) return;
      this.issuesError.set(extractError(err, 'Issues konnten nicht geladen werden.'));
      this.issues.set([]);
    } finally {
      if (seq === this.issuesReqSeq && this.state.selectedWorkspace()?.id === wsId) {
        this.loadingIssues.set(false);
      }
    }
  }

  async toggleIssueState(issue: ForgeIssue): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const nextState: 'open' | 'closed' = issue.state === 'open' ? 'closed' : 'open';
    this.updatingIssueStateNumber.set(issue.number);
    try {
      await this.forgeApi.updateIssueState(wsId, issue.number, {
        layerId: this.layerId() || undefined,
        state: nextState,
      });
      this.toast.success(
        nextState === 'closed'
          ? `Issue #${issue.number} geschlossen.`
          : `Issue #${issue.number} wiedergeöffnet.`,
      );
      await this.loadIssues();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Issue-Status konnte nicht geändert werden.'));
    } finally {
      this.updatingIssueStateNumber.set(null);
    }
  }

  isIssueSentToTasks(issueNumber: number): boolean {
    return Boolean(this.taskCreatedIssues()[issueNumber]);
  }

  async sendIssueToTaskBoard(issue: ForgeIssue): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    this.creatingTaskIssueNumber.set(issue.number);
    try {
      const targetLayer = this.layerId().trim() || undefined;
      await firstValueFrom(
        this.http.post<unknown>(`/api/workspaces/${encodeURIComponent(wsId)}/tasks`, {
          title: `[#${issue.number}] ${issue.title}`,
          description:
            issue.body?.trim() ||
            `${providerLabel(issue.provider)} Issue #${issue.number}: ${issue.url}`,
          status: 'backlog',
          priority: 'medium',
          targetLayer,
          tags: issue.labels && issue.labels.length > 0 ? issue.labels : [issue.provider],
          githubIssue: issue.number,
          forgeIssueUrl: issue.url,
          forgeProvider: issue.provider,
        }),
      );
      this.taskCreatedIssues.update((prev) => ({ ...prev, [issue.number]: true }));
      this.toast.success(`Issue #${issue.number} ans Task-Board übergeben.`);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Task konnte nicht im Task-Board angelegt werden.'));
    } finally {
      this.creatingTaskIssueNumber.set(null);
    }
  }

  toggleIssueComment(issueNumber: number): void {
    if (this.commentingIssueNumber() === issueNumber) {
      this.cancelIssueComment();
    } else {
      this.commentingIssueNumber.set(issueNumber);
      this.issueCommentBody.set('');
    }
  }

  cancelIssueComment(): void {
    this.commentingIssueNumber.set(null);
    this.issueCommentBody.set('');
  }

  async submitIssueComment(issue: ForgeIssue): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    const body = this.issueCommentBody().trim();
    if (!wsId || !body) {
      this.toast.warning('Bitte einen Kommentartext eingeben.');
      return;
    }
    this.submittingIssueComment.set(true);
    try {
      await this.forgeApi.commentIssue(wsId, issue.number, {
        layerId: this.layerId() || undefined,
        body,
      });
      this.toast.success(`Kommentar zu Issue Nr. ${issue.number} gesendet.`);
      this.cancelIssueComment();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Kommentar konnte nicht gesendet werden.'));
    } finally {
      this.submittingIssueComment.set(false);
    }
  }

  async solveIssueWithAI(issue: ForgeIssue): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    this.solvingIssueNumber.set(issue.number);
    try {
      const providerName = providerLabel(issue.provider);
      const det = this.activeDetected();
      const repoLine = det?.fullPath ? `\nRepository: ${det.fullPath}` : '';
      const layerLine = det?.layerName ? `\nLayer: ${det.layerName}` : '';
      const labelsLine =
        issue.labels && issue.labels.length > 0 ? `\nLabels: ${issue.labels.join(', ')}` : '';
      const bodySection = issue.body?.trim() ? `\n\nBeschreibung:\n${issue.body.trim()}` : '';
      const prompt =
        `${providerName} Issue Nr. ${issue.number}: ${issue.title}${repoLine}${layerLine}${labelsLine}\n` +
        `URL: ${issue.url}${bodySection}\n\n` +
        `Analysiere die Anforderungen aus diesem ${providerName}-Issue, implementiere die Lösung sauber im Repository und verifiziere alle Änderungen mit lokalen Tests.`;

      const activeLayerId = this.layerId().trim();
      if (activeLayerId) {
        await this.api.runLayerJob(wsId, activeLayerId, { mode: 'task', prompt });
      } else {
        await this.api.runJob(wsId, {
          mode: 'task',
          prompt,
          agentName: `${issue.provider}-issue-${issue.number}`,
        });
      }
      await this.state.refreshWorkspaces();
      this.toast.success(`Issue Nr. ${issue.number} an KI-Agenten übergeben.`);
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'KI-Job konnte nicht gestartet werden.'));
    } finally {
      this.solvingIssueNumber.set(null);
    }
  }

  patchNewIssue(update: Partial<ForgeNewIssueFormDraft>): void {
    this.newIssueForm.update((prev) => ({ ...prev, ...update }));
  }

  async createIssue(): Promise<void> {
    const wsId = this.state.selectedWorkspace()?.id ?? '';
    if (!wsId) return;
    const form = this.newIssueForm();
    const title = form.title.trim();
    if (!title) {
      this.toast.warning('Bitte einen Issue-Titel angeben.');
      return;
    }
    const labels = parseLabelsCsv(form.labels);

    this.creatingIssue.set(true);
    try {
      const res = await this.forgeApi.createIssue(wsId, {
        layerId: this.layerId() || undefined,
        title,
        body: form.body.trim() || undefined,
        labels: labels.length > 0 ? labels : undefined,
      });
      this.toast.success(`Issue Nr. ${res.issue.number} „${res.issue.title}“ erstellt.`);
      this.newIssueForm.set(defaultForgeNewIssueFormDraft());
      await this.loadIssues();
    } catch (err: unknown) {
      this.toast.error(extractError(err, 'Issue konnte nicht erstellt werden.'));
    } finally {
      this.creatingIssue.set(false);
    }
  }
}
