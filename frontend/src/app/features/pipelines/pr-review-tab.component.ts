import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZBadgeStatus,
  ZButton,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  PRReviewPolicy,
  PRReviewReport,
  WorkspaceOpenPR,
  WorkspacePRReviewConfigResponse,
} from '../../core/models';

type PRFilterMode = 'all' | 'external' | 'pipeline' | 'unreviewed';

@Component({
  selector: 'app-pipeline-pr-review-tab',
  imports: [
    FormsModule,
    ZAlert,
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
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .prr-bar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: var(--space-3);
      padding: var(--space-3) var(--space-4);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface);
    }
    .prr-filters {
      display: flex;
      flex-wrap: wrap;
      gap: var(--space-2);
    }
    .prr-card {
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
      padding: var(--space-3) var(--space-4);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      background: var(--surface);
    }
    .prr-card__head {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-start;
      justify-content: space-between;
      gap: var(--space-3);
    }
    .prr-card__meta {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: var(--space-2);
    }
    .prr-findings {
      display: flex;
      flex-direction: column;
      gap: var(--space-2);
      padding-top: var(--space-2);
      border-top: 1px solid var(--border);
    }
    .prr-finding {
      padding: var(--space-2) var(--space-3);
      border-left: 3px solid var(--border-control);
      border-radius: var(--radius-sm);
      background: var(--surface-raised);
    }
    .prr-finding--critical {
      border-left-color: var(--danger);
    }
    .prr-finding--warning {
      border-left-color: var(--warning);
    }
    .prr-config-grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
      gap: var(--space-3);
    }
  `,
  template: `
    <div class="z-stack" style="padding-top: var(--space-3);">
      <!-- Top Summary & Automation Bar -->
      <div class="prr-bar">
        <div class="z-cluster">
          <z-badge [status]="effectivePolicy().autoReviewPipelinePrs ? 'success' : 'neutral'" [dot]="true">
            Auto-Review Pipeline-MRs: {{ effectivePolicy().autoReviewPipelinePrs ? 'AN' : 'AUS' }}
          </z-badge>
          <z-badge status="info">
            Review-Modell: {{ effectiveModelLabel() }}
          </z-badge>
          @if (configResp()?.hasOverride) {
            <z-badge status="warning">Projekt-Override aktiv</z-badge>
          } @else {
            <z-badge status="neutral">Globaler Standard</z-badge>
          }
        </div>
        <div class="z-cluster">
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            (click)="showConfig.set(!showConfig())"
          >
            <z-icon name="tune" size="sm" />
            {{ showConfig() ? 'Einstellungen schließen' : 'Modell &amp; Regeln' }}
          </button>
          <button
            zBtn="secondary"
            size="sm"
            type="button"
            [loading]="loadingPRs()"
            (click)="refreshAll()"
          >
            <z-icon name="refresh" size="sm" />
            MRs/PRs laden
          </button>
          <button
            zBtn="primary"
            size="sm"
            type="button"
            [loading]="batchRunning()"
            [disabled]="unreviewedCount() === 0"
            (click)="runBatchReview()"
          >
            <z-icon name="auto_awesome" size="sm" />
            Alle neuen prüfen ({{ unreviewedCount() }})
          </button>
        </div>
      </div>

      <!-- Global + Per-Project Review Policy Config -->
      @if (showConfig()) {
        <z-panel title="KI-MR/PR-Review Konfiguration (Global &amp; pro Projekt)">
          <div class="z-cluster" zPanelActions>
            <button
              [zBtn]="configScope() === 'project' ? 'primary' : 'ghost'"
              size="sm"
              type="button"
              (click)="switchConfigScope('project')"
            >
              Dieses Projekt
            </button>
            <button
              [zBtn]="configScope() === 'global' ? 'primary' : 'ghost'"
              size="sm"
              type="button"
              (click)="switchConfigScope('global')"
            >
              Global (alle Projekte)
            </button>
          </div>

          <div class="z-stack">
            <div class="z-cluster">
              <z-toggle [(checked)]="editPolicy.autoReviewPipelinePrs" ariaLabel="Pipeline-MRs automatisch prüfen" />
              <span class="body-sm">Pipeline-erstellte MRs/PRs automatisch mit größerem Modell prüfen</span>
              <z-toggle [(checked)]="editPolicy.postComment" ariaLabel="Review auf GitLab/GitHub posten" />
              <span class="body-sm">Kommentar &amp; Inline-Befunde auf GitLab/GitHub posten</span>
              <z-toggle [(checked)]="editPolicy.autoApproveIfClean" ariaLabel="Auto-Approve bei PASS" />
              <span class="body-sm">Auto-Approve bei PASS (0 kritisch)</span>
            </div>

            <div class="prr-config-grid">
              <z-field label="Review-Provider" for="prr-provider" hint="Leer = Workspace-/Global-Standard">
                <z-select>
                  <select id="prr-provider" name="prrProvider" [(ngModel)]="editPolicy.provider">
                    <option value="">Standard (automatisch)</option>
                    <option value="antigravity">Antigravity (Gemini 4 Neon xhigh)</option>
                    <option value="claude-code">Claude Code (Opus 4.6)</option>
                    <option value="codex">Codex (o3)</option>
                    <option value="gemini-cli">Gemini CLI (2.5 Pro)</option>
                  </select>
                </z-select>
              </z-field>

              <z-field label="Stärkeres Review-Modell" for="prr-model" hint="Leer = automatisch stärkstes Review-Modell des Providers">
                <input
                  zInput
                  id="prr-model"
                  name="prrModel"
                  [mono]="true"
                  list="prr-model-presets"
                  [(ngModel)]="editPolicy.model"
                  placeholder="z. B. gemini-4-neon-xhigh / claude-opus-4-6 / o3"
                />
                <datalist id="prr-model-presets">
                  <option value="gemini-4-neon-xhigh"></option>
                  <option value="gemini-4-neon"></option>
                  <option value="claude-opus-4-6"></option>
                  <option value="claude-sonnet-4-6"></option>
                  <option value="o3"></option>
                  <option value="gemini-2.5-pro"></option>
                </datalist>
              </z-field>

              <z-field label="Thinking / Effort" for="prr-effort">
                <z-select>
                  <select id="prr-effort" name="prrEffort" [(ngModel)]="editPolicy.effort">
                    <option value="">Auto</option>
                    <option value="xhigh">xhigh (sehr tief)</option>
                    <option value="high">high (empfohlen)</option>
                    <option value="medium">medium</option>
                  </select>
                </z-select>
              </z-field>
            </div>

            <z-field
              label="Zusätzliche Review-Checkliste (optional)"
              for="prr-extra"
              hint="Wird bei jedem MR/PR-Review (Pipeline &amp; Team) an das Review-Modell übergeben."
            >
              <textarea
                zInput
                id="prr-extra"
                name="prrExtra"
                rows="2"
                [(ngModel)]="editPolicy.extraInstructions"
                placeholder="z. B. Prüfe besonders auf fehlende Auth-Checks, SQL-Injection, N+1 Queries und Breaking API Changes."
              ></textarea>
            </z-field>

            <div class="z-cluster">
              <button zBtn="primary" size="sm" type="button" [loading]="savingConfig()" (click)="saveConfig()">
                <z-icon name="save" size="sm" />
                {{ configScope() === 'global' ? 'Global speichern' : 'Für dieses Projekt speichern' }}
              </button>
              @if (configScope() === 'project' && configResp()?.hasOverride) {
                <button zBtn="ghost" size="sm" type="button" [loading]="savingConfig()" (click)="clearProjectOverride()">
                  Projekt-Override zurücksetzen (Global nutzen)
                </button>
              }
            </div>
          </div>
        </z-panel>
      }

      @if (errorMsg()) {
        <z-alert status="danger" title="Forge / MR-Review Hinweis">
          {{ errorMsg() }}
        </z-alert>
      }

      <!-- Open GitLab MRs & GitHub PRs across all repos of the workspace -->
      <z-panel title="Offene GitLab MRs &amp; GitHub PRs (Team &amp; Pipeline)">
        <div class="prr-filters" zPanelActions>
          <button [zBtn]="filter() === 'all' ? 'primary' : 'ghost'" size="sm" type="button" (click)="filter.set('all')">
            Alle ({{ openPRs().length }})
          </button>
          <button [zBtn]="filter() === 'external' ? 'primary' : 'ghost'" size="sm" type="button" (click)="filter.set('external')">
            Von anderen / Team ({{ externalCount() }})
          </button>
          <button [zBtn]="filter() === 'pipeline' ? 'primary' : 'ghost'" size="sm" type="button" (click)="filter.set('pipeline')">
            Pipeline-MRs ({{ pipelineCount() }})
          </button>
          <button [zBtn]="filter() === 'unreviewed' ? 'primary' : 'ghost'" size="sm" type="button" (click)="filter.set('unreviewed')">
            Ungeprüft ({{ unreviewedCount() }})
          </button>
        </div>

        @if (loadingPRs() && openPRs().length === 0) {
          <p class="body-sm z-muted">Scanne offene MRs/PRs über alle Repositories dieses Workspaces…</p>
        } @else if (filteredPRs().length === 0) {
          <z-empty-state title="Keine passenden offenen MRs/PRs">
            Entweder sind aktuell keine offenen Merge/Pull Requests in den verbundenen Repos vorhanden oder der Filter blendet sie aus.
          </z-empty-state>
        } @else {
          <div class="z-stack">
            @for (pr of filteredPRs(); track prKey(pr)) {
              <div class="prr-card">
                <div class="prr-card__head">
                  <div class="z-stack" style="gap: var(--space-1);">
                    <div class="prr-card__meta">
                      <z-badge [status]="pr.provider === 'gitlab' ? 'warning' : 'info'">
                        {{ pr.provider === 'gitlab' ? 'GitLab MR' : 'GitHub PR' }}
                      </z-badge>
                      <z-badge [status]="pr.isExternal ? 'neutral' : 'info'">
                        {{ pr.isExternal ? 'Team / Extern' : 'Pipeline' }}
                      </z-badge>
                      @if (pr.layerName || pr.layerId) {
                        <z-badge status="neutral">{{ pr.layerName || pr.layerId }}</z-badge>
                      }
                      @if (pr.draft) {
                        <z-badge status="neutral">Draft</z-badge>
                      }
                      @if (pr.lastReview; as rev) {
                        <z-badge [status]="verdictBadge(rev.verdict)" [dot]="true">
                          {{ rev.verdict }}
                          @if (pr.needsReReview) {
                            · neue Commits
                          }
                        </z-badge>
                      } @else {
                        <z-badge status="neutral">Noch ungeprüft</z-badge>
                      }
                    </div>
                    <div class="title-sm">
                      <span class="z-mono z-muted">#{{ pr.number }}</span>
                      {{ pr.title }}
                    </div>
                    <div class="caption z-muted">
                      <span class="z-mono">{{ pr.repoFullPath }}</span>
                      · Autor: <strong>{{ pr.author || 'unbekannt' }}</strong>
                      · <span class="z-mono">{{ pr.sourceBranch }} → {{ pr.targetBranch }}</span>
                    </div>
                  </div>

                  <div class="z-cluster">
                    <button
                      zBtn="primary"
                      size="sm"
                      type="button"
                      [loading]="reviewingKey() === prKey(pr)"
                      [disabled]="reviewingKey() !== null"
                      (click)="reviewSinglePR(pr)"
                    >
                      <z-icon name="fact_check" size="sm" />
                      {{ pr.lastReview ? 'Erneut prüfen' : 'KI-Review starten' }}
                    </button>
                    @if (pr.url) {
                      <a zBtn="ghost" size="sm" [href]="pr.url" target="_blank" rel="noopener">
                        <z-icon name="open_in_new" size="sm" />
                        Öffnen
                      </a>
                    }
                  </div>
                </div>

                @if (pr.lastReview; as rev) {
                  <div class="prr-findings">
                    <div class="z-cluster caption z-muted">
                      <span>Modell: <strong class="z-mono">{{ rev.reviewProvider }}/{{ rev.reviewModel || 'auto' }}</strong></span>
                      <span>· Kritisch: <strong>{{ rev.criticalCount }}</strong></span>
                      <span>· Warnungen: <strong>{{ rev.warningCount }}</strong></span>
                      @if (rev.postedToForge) {
                        <z-badge status="success">Auf {{ pr.provider === 'gitlab' ? 'GitLab' : 'GitHub' }} gepostet</z-badge>
                      }
                      @if (rev.postError) {
                        <z-badge status="warning">Post-Warnung: {{ rev.postError }}</z-badge>
                      }
                    </div>
                    <p class="body-sm">{{ rev.summary }}</p>
                    @if (rev.findings.length > 0) {
                      <z-disclosure [summary]="'Befunde anzeigen (' + rev.findings.length + ')'">
                        <div class="z-stack" style="gap: var(--space-2); padding-top: var(--space-2);">
                          @for (f of rev.findings; track $index) {
                            <div
                              class="prr-finding"
                              [class.prr-finding--critical]="f.severity === 'critical'"
                              [class.prr-finding--warning]="f.severity === 'warning'"
                            >
                              <div class="z-cluster">
                                <z-badge [status]="f.severity === 'critical' ? 'danger' : f.severity === 'warning' ? 'warning' : 'info'">
                                  {{ f.severity }}
                                </z-badge>
                                @if (f.file) {
                                  <span class="caption z-mono">{{ f.file }}@if (f.line) {:{{ f.line }}}</span>
                                }
                                @if (f.title) {
                                  <strong class="body-sm">{{ f.title }}</strong>
                                }
                              </div>
                              <p class="body-sm" style="margin-top: var(--space-1);">{{ f.message }}</p>
                              @if (f.suggestion) {
                                <p class="caption z-muted" style="margin-top: var(--space-1);">
                                  <strong>Vorschlag:</strong> {{ f.suggestion }}
                                </p>
                              }
                            </div>
                          }
                        </div>
                      </z-disclosure>
                    }
                  </div>
                }
              </div>
            }
          </div>
        }
      </z-panel>

      @if (reviewHistory().length > 0) {
        <z-disclosure [summary]="'Letzte KI-MR/PR-Reviews (' + reviewHistory().length + ')'">
          <div class="z-stack" style="padding-top: var(--space-2);">
            @for (rev of reviewHistory().slice(0, 15); track rev.id) {
              <div class="prr-card">
                <div class="prr-card__meta">
                  <z-badge [status]="verdictBadge(rev.verdict)">{{ rev.verdict }}</z-badge>
                  <z-badge [status]="rev.source === 'external' ? 'neutral' : 'info'">
                    {{ rev.source === 'external' ? 'Team' : 'Pipeline' }}
                  </z-badge>
                  <strong class="body-sm">#{{ rev.prNumber }} {{ rev.prTitle }}</strong>
                  <span class="caption z-mono z-muted">{{ rev.repoFullPath }}</span>
                  <span class="caption z-muted">· {{ rev.reviewProvider }}/{{ rev.reviewModel || 'auto' }}</span>
                </div>
                <p class="caption z-muted">{{ rev.summary }}</p>
              </div>
            }
          </div>
        </z-disclosure>
      }
    </div>
  `,
})
export class PipelinePrReviewTabComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input.required<string>();

  readonly openPRs = signal<WorkspaceOpenPR[]>([]);
  readonly reviewHistory = signal<PRReviewReport[]>([]);
  readonly configResp = signal<WorkspacePRReviewConfigResponse | null>(null);
  readonly loadingPRs = signal(false);
  readonly savingConfig = signal(false);
  readonly batchRunning = signal(false);
  readonly reviewingKey = signal<string | null>(null);
  readonly showConfig = signal(false);
  readonly configScope = signal<'project' | 'global'>('project');
  readonly filter = signal<PRFilterMode>('all');
  readonly errorMsg = signal<string | null>(null);

  editPolicy: PRReviewPolicy & { autoApproveIfClean: boolean } = {
    autoReviewPipelinePrs: true,
    autoReviewExternalPrs: false,
    provider: '',
    model: '',
    effort: 'high',
    postComment: true,
    autoApproveIfClean: false,
    extraInstructions: '',
  };

  readonly effectivePolicy = computed<PRReviewPolicy>(() => {
    return (
      this.configResp()?.effective ?? {
        autoReviewPipelinePrs: true,
        autoReviewExternalPrs: false,
        postComment: true,
      }
    );
  });

  readonly effectiveModelLabel = computed(() => {
    const p = this.effectivePolicy();
    const prov = p.provider || 'auto';
    const mod = p.model || 'strong-default';
    return `${prov} / ${mod}`;
  });

  readonly externalCount = computed(() => this.openPRs().filter((p) => p.isExternal).length);
  readonly pipelineCount = computed(() => this.openPRs().filter((p) => p.isPipelinePr).length);
  readonly unreviewedCount = computed(() => this.openPRs().filter((p) => !p.draft && p.needsReReview).length);

  readonly filteredPRs = computed(() => {
    const mode = this.filter();
    const list = this.openPRs();
    switch (mode) {
      case 'external':
        return list.filter((p) => p.isExternal);
      case 'pipeline':
        return list.filter((p) => p.isPipelinePr);
      case 'unreviewed':
        return list.filter((p) => p.needsReReview);
      default:
        return list;
    }
  });

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      if (wsId) {
        void this.refreshAll();
      }
    });
  }

  prKey(pr: WorkspaceOpenPR): string {
    return `${pr.repoFullPath}#${pr.number}`;
  }

  verdictBadge(verdict: string): ZBadgeStatus {
    const v = (verdict || '').toUpperCase();
    if (v === 'PASS' || v === 'APPROVED') return 'success';
    if (v === 'CHANGES_REQUESTED' || v === 'FAILED') return 'danger';
    return 'info';
  }

  async refreshAll(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.loadingPRs.set(true);
    this.errorMsg.set(null);
    try {
      const [cfg, openRes, histRes] = await Promise.all([
        this.api.getWorkspacePRReviewConfig(wsId),
        this.api.listWorkspaceOpenPRs(wsId).catch((err) => {
          this.errorMsg.set(err?.error?.error ?? err?.message ?? 'Offene MRs/PRs konnten nicht geladen werden.');
          return { prs: [] as WorkspaceOpenPR[], effective: this.effectivePolicy() };
        }),
        this.api.listWorkspacePRReviews(wsId).catch(() => ({ reviews: [] as PRReviewReport[] })),
      ]);
      this.configResp.set(cfg);
      this.syncEditPolicyFromConfig(cfg);
      this.openPRs.set(openRes.prs ?? []);
      this.reviewHistory.set(histRes.reviews ?? []);
    } catch (err: any) {
      this.errorMsg.set(err?.error?.error ?? err?.message ?? 'Fehler beim Laden der MR/PR-Review-Daten.');
    } finally {
      this.loadingPRs.set(false);
    }
  }

  switchConfigScope(scope: 'project' | 'global'): void {
    this.configScope.set(scope);
    const cfg = this.configResp();
    if (cfg) {
      this.syncEditPolicyFromConfig(cfg);
    }
  }

  private syncEditPolicyFromConfig(cfg: WorkspacePRReviewConfigResponse): void {
    const src = this.configScope() === 'global' ? cfg.global : cfg.override ?? cfg.effective;
    this.editPolicy = {
      autoReviewPipelinePrs: !!src.autoReviewPipelinePrs,
      autoReviewExternalPrs: !!src.autoReviewExternalPrs,
      provider: src.provider ?? '',
      model: src.model ?? '',
      effort: src.effort ?? '',
      postComment: !!src.postComment,
      autoApproveIfClean: !!src.autoApproveIfClean,
      extraInstructions: src.extraInstructions ?? '',
    };
  }

  async saveConfig(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.savingConfig.set(true);
    try {
      if (this.configScope() === 'global') {
        await this.api.updateGlobalPRReviewConfig(this.editPolicy);
        this.toast.success('Globale MR/PR-Review-Konfiguration gespeichert.');
      } else {
        await this.api.updateWorkspacePRReviewConfig(wsId, { policy: this.editPolicy });
        this.toast.success('Projekt-MR/PR-Review-Konfiguration gespeichert.');
      }
      const fresh = await this.api.getWorkspacePRReviewConfig(wsId);
      this.configResp.set(fresh);
      this.syncEditPolicyFromConfig(fresh);
    } catch (err: any) {
      this.toast.error(err?.error?.error ?? err?.message ?? 'Konfiguration konnte nicht gespeichert werden.');
    } finally {
      this.savingConfig.set(false);
    }
  }

  async clearProjectOverride(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.savingConfig.set(true);
    try {
      const fresh = await this.api.updateWorkspacePRReviewConfig(wsId, { clearOverride: true });
      this.configResp.set(fresh);
      this.syncEditPolicyFromConfig(fresh);
      this.toast.info('Projekt-Override entfernt — nutzt jetzt den globalen Standard.');
    } catch (err: any) {
      this.toast.error(err?.error?.error ?? err?.message ?? 'Override konnte nicht zurückgesetzt werden.');
    } finally {
      this.savingConfig.set(false);
    }
  }

  async reviewSinglePR(pr: WorkspaceOpenPR): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    const key = this.prKey(pr);
    this.reviewingKey.set(key);
    try {
      const res = await this.api.runWorkspacePRReview(wsId, {
        layerId: pr.layerId,
        repoPath: pr.repoPath,
        instanceId: pr.instanceId,
        repoFullPath: pr.repoFullPath,
        prNumber: pr.number,
        source: pr.isExternal ? 'external' : 'pipeline',
      });
      this.toast.success(`KI-Review für #${pr.number} abgeschlossen: ${res.review.verdict}`);
      await this.refreshAll();
    } catch (err: any) {
      this.toast.error(err?.error?.error ?? err?.message ?? `KI-Review für #${pr.number} fehlgeschlagen.`);
    } finally {
      this.reviewingKey.set(null);
    }
  }

  async runBatchReview(): Promise<void> {
    const wsId = this.workspaceId();
    if (!wsId) return;
    this.batchRunning.set(true);
    try {
      const onlyExternal = this.filter() === 'external';
      const res = await this.api.runWorkspaceBatchPRReview(wsId, {
        onlyExternal,
        onlyUnreviewed: true,
        maxCount: 5,
      });
      this.toast.success(`Batch-Review fertig: ${res.reviewed} geprüft, ${res.skipped} übersprungen, ${res.failed} fehlgeschlagen.`);
      await this.refreshAll();
    } catch (err: any) {
      this.toast.error(err?.error?.error ?? err?.message ?? 'Batch-Review fehlgeschlagen.');
    } finally {
      this.batchRunning.set(false);
    }
  }
}
