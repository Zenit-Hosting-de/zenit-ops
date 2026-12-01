import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZEmptyState,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { WorkstationStateService } from '../../core/stream.service';
import { ChecklistItem, ReleasePlan } from '../../core/models';

@Component({
  selector: 'app-releases',
  imports: [
    FormsModule,
    RouterLink,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZCheckbox,
    ZInput,
    ZEmptyState,
    ZTableContainer,
    ZTable,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="Release-Planung"
      sub="Git-Tags & Commits seit dem letzten Tag analysieren, Changelog-Entwurf erstellen und Release-Checkliste pflegen"
    >
      @if (state.selectedWorkspace(); as ws) {
        <button zBtn="secondary" size="sm" (click)="loadPlan(ws.id)">Neu einlesen</button>
        <button zBtn="primary" size="sm" [loading]="refining()" (click)="refineWithAI(ws.id)">
          <z-icon name="auto_awesome" size="sm" />
          Per KI verfeinern ({{ state.activeProvider() }})
        </button>
      }
    </z-page-header>

    @if (!state.selectedWorkspace()) {
      <z-empty-state title="Kein Workspace gewählt">
        Wähle in der Seitenleiste ein Git-Repository aus, um Tags und Commits für das nächste Release zu analysieren.
        <a zBtn="primary" routerLink="/repos" zEmptyAction>Repos verwalten</a>
      </z-empty-state>
    } @else if (plan(); as p) {
      <div class="ops-grid-2">
        <div class="z-stack">
          <z-panel title="Release-Notes & Changelog-Entwurf">
            <div class="z-cluster" zPanelActions>
              <z-badge status="neutral">Letzter Tag: {{ p.latestTag || 'keiner' }}</z-badge>
              <z-badge status="info">Vorschlag: {{ p.suggestedNext }}</z-badge>
            </div>
            <div class="z-stack">
              <textarea
                zInput
                class="ops-editor"
                [ngModel]="draftText()"
                (ngModelChange)="draftText.set($event)"
              ></textarea>
              <div class="z-cluster">
                <button zBtn="secondary" size="sm" (click)="copyDraft()">Markdown kopieren</button>
              </div>
            </div>
          </z-panel>

          <z-panel [title]="'Commits seit ' + (p.latestTag || 'Repository-Start') + ' (' + p.commits.length + ')'">
            <z-table-container ariaLabel="Commits seit letztem Tag">
              <table zTable>
                <thead>
                  <tr>
                    <th>Hash</th>
                    <th>Nachricht</th>
                    <th>Autor</th>
                  </tr>
                </thead>
                <tbody>
                  @if (p.commits.length === 0) {
                    <tr>
                      <td colspan="3" class="z-muted">Keine neuen Commits seit dem letzten Tag.</td>
                    </tr>
                  } @else {
                    @for (c of p.commits; track c.hash) {
                      <tr>
                        <td class="z-mono">{{ c.short }}</td>
                        <td>{{ c.subject }}</td>
                        <td class="z-muted">{{ c.author }}</td>
                      </tr>
                    }
                  }
                </tbody>
              </table>
            </z-table-container>
          </z-panel>
        </div>

        <div class="z-stack">
          <z-panel title="Release-Checkliste">
            <button zBtn="primary" size="sm" zPanelActions (click)="saveChecklist()">Speichern</button>
            <div class="ops-check-list">
              @for (item of checklist(); track item.id; let i = $index) {
                <div class="ops-check-row">
                  <div class="z-cluster">
                    <z-checkbox
                      [checked]="item.done"
                      (checkedChange)="toggleItem(i, $event)"
                      [ariaLabel]="item.label"
                    />
                    <span class="body-sm">{{ item.label }}</span>
                  </div>
                  @if (item.done) {
                    <z-badge status="success">Erledigt</z-badge>
                  } @else {
                    <z-badge status="neutral">Offen</z-badge>
                  }
                </div>
              }
            </div>
          </z-panel>

          <z-panel title="Vorhandene Git-Tags">
            @if (p.tags.length === 0) {
              <p class="body-sm z-muted" style="margin: 0;">Noch keine Git-Tags in diesem Repository.</p>
            } @else {
              <div class="z-cluster">
                @for (tag of p.tags; track tag) {
                  <z-badge status="neutral">{{ tag }}</z-badge>
                }
              </div>
            }
          </z-panel>
        </div>
      </div>
    }
  `,
})
export class ReleasesComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly plan = signal<ReleasePlan | null>(null);
  readonly draftText = signal<string>('');
  readonly checklist = signal<ChecklistItem[]>([]);
  readonly refining = signal<boolean>(false);

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        void this.loadPlan(ws.id);
      } else {
        this.plan.set(null);
      }
    });
  }

  async loadPlan(workspaceId: string): Promise<void> {
    try {
      const p = await this.api.getReleasePlan(workspaceId);
      this.plan.set(p);
      this.draftText.set(p.draftMarkdown);
      this.checklist.set(p.checklist.map((i) => ({ ...i })));
    } catch {
      this.toast.error('Release-Plan konnte nicht geladen werden.');
    }
  }

  toggleItem(index: number, checked: boolean): void {
    this.checklist.update((items) =>
      items.map((item, idx) => (idx === index ? { ...item, done: checked } : item)),
    );
  }

  async saveChecklist(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      await this.api.updateReleaseChecklist(ws.id, this.checklist());
      this.toast.success('Release-Checkliste gespeichert.');
    } catch {
      this.toast.error('Checkliste konnte nicht gespeichert werden.');
    }
  }

  async refineWithAI(workspaceId: string): Promise<void> {
    this.refining.set(true);
    try {
      await this.api.refineReleaseNotes(workspaceId, this.state.activeProvider());
      this.toast.success('KI-Verfeinerung in Mission Control gestartet — Ergebnis erscheint im Live-Stream.');
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'KI-Verfeinerung fehlgeschlagen.';
      this.toast.error(msg);
    } finally {
      this.refining.set(false);
    }
  }

  async copyDraft(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.draftText());
      this.toast.success('Markdown in Zwischenablage kopiert.');
    } catch {
      this.toast.show('Kopieren nicht verfügbar.');
    }
  }
}
