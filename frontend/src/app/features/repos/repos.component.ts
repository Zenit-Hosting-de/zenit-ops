import { ChangeDetectionStrategy, Component, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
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
import { HarnessResult, RepoStatus, Workspace } from '../../core/models';

@Component({
  selector: 'app-repos',
  imports: [
    FormsModule,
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
  template: `
    <z-page-header
      title="Repos, Workspaces & Harness"
      sub="Lokale Git-Repositories verwalten, 1-Klick Harness einrichten (Claude-Dateien geschützt) und Git-Aktionen ausführen"
    />

    <z-panel title="Lokales Repository / Workspace hinzufügen">
      <form class="z-stack" (ngSubmit)="addWorkspace()">
        <div class="ops-form-row">
          <z-field label="Name" for="ws-name">
            <input zInput id="ws-name" name="name" [(ngModel)]="newName" placeholder="z. B. zenit-ops" />
          </z-field>
          <z-field label="Lokaler Pfad" for="ws-path">
            <input zInput id="ws-path" name="path" [mono]="true" [(ngModel)]="newPath" placeholder="/pfad/zum/git-repo" />
          </z-field>
          <z-field label="Gruppe" for="ws-group">
            <input zInput id="ws-group" name="group" [(ngModel)]="newGroup" placeholder="Core / Kunden / Infra" />
          </z-field>
          <z-field label="Standard-Provider" for="ws-prov">
            <z-select>
              <select id="ws-prov" name="defaultProvider" [(ngModel)]="newProvider">
                <option value="claude-code">Claude Code</option>
                <option value="antigravity">Antigravity</option>
                <option value="codex">Codex CLI</option>
                <option value="gemini-cli">Gemini CLI</option>
                <option value="custom">Custom CLI</option>
              </select>
            </z-select>
          </z-field>
        </div>
        <div>
          <button zBtn="primary" type="submit" [loading]="adding()">
            <z-icon name="add" size="sm" />
            Workspace registrieren
          </button>
        </div>
      </form>
    </z-panel>

    <z-panel title="Registrierte Workspaces">
      <z-table-container ariaLabel="Workspaces">
        <table zTable>
          <thead>
            <tr>
              <th>Workspace</th>
              <th>Gruppe</th>
              <th>Pfad</th>
              <th>Harness / Schutz</th>
              <th>Aktionen</th>
            </tr>
          </thead>
          <tbody>
            @if (state.workspaces().length === 0) {
              <tr>
                <td colspan="5" class="z-muted">Noch keine Workspaces vorhanden.</td>
              </tr>
            } @else {
              @for (ws of state.workspaces(); track ws.id) {
                <tr>
                  <td>
                    <button zBtn="ghost" size="sm" (click)="state.selectWorkspace(ws.id)">
                      {{ ws.name }}
                    </button>
                  </td>
                  <td>{{ ws.group }}</td>
                  <td class="z-mono caption">{{ ws.path }}</td>
                  <td>
                    <div class="z-cluster">
                      @if (ws.hasHarness) {
                        <z-badge status="success">Harness OK</z-badge>
                      } @else {
                        <z-badge status="neutral">Ohne Harness</z-badge>
                      }
                      @if (ws.hasClaudeDir) {
                        <z-badge status="info">.claude geschützt</z-badge>
                      }
                    </div>
                  </td>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="secondary" size="sm" (click)="runHarnessSetup(ws)">
                        1-Klick Harness
                      </button>
                      <button zBtn="danger" size="sm" (click)="removeWorkspace(ws)">
                        Entfernen
                      </button>
                    </div>
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>

    @if (lastHarnessResult(); as res) {
      <z-alert status="success" title="1-Klick Harness-Setup abgeschlossen (.claude/ & CLAUDE.md unberührt)">
        Erstellt: {{ res.created.join(', ') || 'keine' }} · Aktualisiert: {{ res.updated.join(', ') || 'keine' }} · Übersprungen: {{ res.skipped.length }}
      </z-alert>
    }

    @if (state.selectedWorkspace(); as activeWs) {
      <z-panel [title]="'Git-Integration — ' + activeWs.name">
        <div class="z-cluster" zPanelActions>
          <button zBtn="secondary" size="sm" (click)="loadGit(activeWs.id)">Status laden</button>
          <button zBtn="primary" size="sm" (click)="runGitAction('wip')">WIP-Commit</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('pull')">Pull</button>
          <button zBtn="secondary" size="sm" (click)="runGitAction('push')">Push</button>
        </div>

        @if (gitStatus(); as st) {
          @if (!st.isGitRepo) {
            <z-alert status="warning" title="Kein Git-Repository erkannt">
              Der Ordner <span class="z-mono">{{ activeWs.path }}</span> enthält kein <span class="z-mono">.git</span>-Verzeichnis.
            </z-alert>
          } @else {
            <div class="z-stack">
              <div class="z-cluster">
                <z-badge status="info">{{ st.branch }}</z-badge>
                @if (st.clean) {
                  <z-badge status="success" [dot]="true">Working Tree sauber</z-badge>
                } @else {
                  <z-badge status="warning" [dot]="true">{{ st.changedFiles.length }} geänderte Dateien</z-badge>
                }
                @if (st.lastCommit; as c) {
                  <span class="caption z-muted z-mono">{{ c.short }} — {{ c.subject }} ({{ c.author }})</span>
                }
              </div>

              @if (st.changedFiles.length > 0) {
                <z-table-container ariaLabel="Geänderte Dateien">
                  <table zTable>
                    <thead>
                      <tr>
                        <th>Status</th>
                        <th>Datei</th>
                        <th>Diff</th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (f of st.changedFiles; track f.path) {
                        <tr>
                          <td class="z-mono">{{ f.status }}</td>
                          <td class="z-mono">{{ f.path }}</td>
                          <td>
                            <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, f.path)">Diff</button>
                          </td>
                        </tr>
                      }
                    </tbody>
                  </table>
                </z-table-container>
              }

              <div class="z-cluster">
                <button zBtn="ghost" size="sm" (click)="loadDiff(activeWs.id, '')">Gesamten Diff anzeigen</button>
              </div>

              @if (diffOutput()) {
                <pre class="ops-code-box mono-sm">{{ diffOutput() }}</pre>
              }
            </div>
          }
        }
      </z-panel>
    }
  `,
})
export class ReposComponent {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  newName = '';
  newPath = '';
  newGroup = 'Core';
  newProvider = 'claude-code';
  readonly adding = signal(false);

  readonly gitStatus = signal<RepoStatus | null>(null);
  readonly diffOutput = signal<string>('');
  readonly lastHarnessResult = signal<HarnessResult | null>(null);

  constructor() {
    effect(() => {
      const ws = this.state.selectedWorkspace();
      if (ws) {
        void this.loadGit(ws.id);
      } else {
        this.gitStatus.set(null);
        this.diffOutput.set('');
      }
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
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Workspace konnte nicht hinzugefügt werden.';
      this.toast.error(msg);
    } finally {
      this.adding.set(false);
    }
  }

  async removeWorkspace(ws: Workspace): Promise<void> {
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
      this.toast.success(`Harness für „${ws.name}“ eingerichtet (.claude/ geschützt).`);
    } catch (err: unknown) {
      const msg = (err as { error?: { error?: string } })?.error?.error ?? 'Harness-Setup fehlgeschlagen.';
      this.toast.error(msg);
    }
  }

  async loadGit(workspaceId: string): Promise<void> {
    try {
      const st = await this.api.getGitStatus(workspaceId);
      this.gitStatus.set(st);
      this.diffOutput.set('');
    } catch {
      this.gitStatus.set(null);
    }
  }

  async loadDiff(workspaceId: string, file: string): Promise<void> {
    try {
      const res = await this.api.getGitDiff(workspaceId, file);
      this.diffOutput.set(res.diff || 'Keine uncommitteten Diff-Änderungen vorhanden.');
    } catch {
      this.toast.error('Diff konnte nicht geladen werden.');
    }
  }

  async runGitAction(action: 'wip' | 'pull' | 'push'): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    try {
      const res =
        action === 'wip'
          ? await this.api.gitWipCommit(ws.id)
          : action === 'pull'
            ? await this.api.gitPull(ws.id)
            : await this.api.gitPush(ws.id);
      this.toast.success(`Git ${res.action}: ${res.output || 'OK'}`);
      await this.loadGit(ws.id);
    } catch (err: unknown) {
      const msg = (err as { error?: { output?: string; error?: string } })?.error?.output ?? 'Git-Aktion fehlgeschlagen.';
      this.toast.error(msg);
    }
  }
}
