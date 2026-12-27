import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZToast,
  ZToggle,
} from 'zenit-ui';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  DBQueryResult,
  DBTableInfo,
  EnvDatabaseConfig,
  EnvSQLSnippet,
  Environment,
} from '../../core/environments.models';
import { SSHHost } from '../../core/models';
import { extractError } from '../../core/utils/error.util';
import {
  DEFAULT_SQL_QUERY,
  formatSqlCell,
  isBuiltInSnippet,
} from './environments-ui.util';

@Component({
  selector: 'app-env-database-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZToggle,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-database-tab.component.html',
  styleUrl: './env-database-tab.component.css',
})
export class EnvDatabaseTabComponent {
  private readonly api = inject(EnvironmentsApiService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input.required<string>();
  readonly selectedEnv = input<Environment | null>(null);
  readonly isCreatingNew = input.required<boolean>();
  readonly savingEnv = input.required<boolean>();
  readonly draftDb = input.required<EnvDatabaseConfig>();
  readonly sshHosts = input.required<readonly SSHHost[]>();
  readonly isActive = input.required<boolean>();
  readonly resetToken = input<number>(0);

  readonly dbPatch = output<Partial<EnvDatabaseConfig>>();
  readonly saveDb = output<void>();

  readonly testingDb = signal<boolean>(false);
  readonly dbTestResult = signal<DBQueryResult | null>(null);
  readonly loadingTables = signal<boolean>(false);
  readonly dbTables = signal<DBTableInfo[]>([]);
  readonly dbTablesAccessPath = signal<string>('');
  readonly dbTablesError = signal<string | null>(null);
  readonly sqlQuery = signal<string>(DEFAULT_SQL_QUERY);
  readonly sqlMaxRows = signal<number>(100);
  readonly runningQuery = signal<boolean>(false);
  readonly queryResult = signal<DBQueryResult | null>(null);
  readonly dbSnippets = signal<EnvSQLSnippet[]>([]);
  readonly loadingSnippets = signal<boolean>(false);
  readonly snippetsError = signal<string | null>(null);
  readonly showSaveSnippetForm = signal<boolean>(false);
  readonly savingSnippet = signal<boolean>(false);
  readonly snippetName = signal<string>('');
  readonly snippetCategory = signal<string>('custom');
  readonly snippetDescription = signal<string>('');
  readonly deletingSnippetId = signal<string | null>(null);

  readonly formatCell = formatSqlCell;
  readonly isBuiltInSnippet = isBuiltInSnippet;

  private lastResetToken = -1;
  private lastLoadedKey = '';
  private tablesReqSeq = 0;
  private queryReqSeq = 0;
  private snippetsReqSeq = 0;

  constructor() {
    effect(() => {
      const reset = this.resetToken();
      const active = this.isActive();
      const creating = this.isCreatingNew();
      const wsId = this.workspaceId();
      const envId = this.selectedEnv()?.id ?? '';

      untracked(() => {
        if (reset !== this.lastResetToken) {
          this.lastResetToken = reset;
          this.resetTransientState();
          this.lastLoadedKey = '';
        }
        if (!active) {
          this.lastLoadedKey = '';
          return;
        }
        if (!creating && wsId && envId) {
          const key = `${wsId}:${envId}`;
          if (key !== this.lastLoadedKey) {
            this.lastLoadedKey = key;
            void this.loadDbSnippets();
          }
        }
      });
    });
  }

  private resetTransientState(): void {
    this.tablesReqSeq++;
    this.queryReqSeq++;
    this.snippetsReqSeq++;
    this.loadingTables.set(false);
    this.runningQuery.set(false);
    this.loadingSnippets.set(false);
    this.dbTestResult.set(null);
    this.dbTables.set([]);
    this.dbTablesAccessPath.set('');
    this.dbTablesError.set(null);
    this.queryResult.set(null);
    this.dbSnippets.set([]);
    this.snippetsError.set(null);
    this.showSaveSnippetForm.set(false);
  }

  patchDb(patch: Partial<EnvDatabaseConfig>): void {
    this.dbPatch.emit(patch);
  }

  async testDbConnection(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.testingDb.set(true);
    this.dbTestResult.set(null);
    try {
      const res = await this.api.testDatabase(wsId, env.id);
      if (this.selectedEnv()?.id === env.id) {
        this.dbTestResult.set(res);
      }
    } catch (err: unknown) {
      if (this.selectedEnv()?.id === env.id) {
        this.dbTestResult.set({ ok: false, error: extractError(err) });
      }
    } finally {
      this.testingDb.set(false);
    }
  }

  async loadDbTables(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    const seq = ++this.tablesReqSeq;
    this.loadingTables.set(true);
    this.dbTablesError.set(null);
    try {
      const res = await this.api.listDatabaseTables(wsId, env.id);
      if (seq !== this.tablesReqSeq || this.selectedEnv()?.id !== env.id) return;
      this.dbTables.set(res.tables ?? []);
      this.dbTablesAccessPath.set(res.accessPath ?? '');
      if (res.error) {
        this.dbTablesError.set(res.error);
      }
    } catch (err: unknown) {
      if (seq === this.tablesReqSeq && this.selectedEnv()?.id === env.id) {
        this.dbTablesError.set(extractError(err));
      }
    } finally {
      if (seq === this.tablesReqSeq) {
        this.loadingTables.set(false);
      }
    }
  }

  selectDbTable(tbl: DBTableInfo): void {
    const schema = tbl.schema || 'public';
    this.sqlQuery.set(`SELECT * FROM "${schema}"."${tbl.name}" LIMIT 50;`);
  }

  onSqlKeydown(ev: KeyboardEvent): void {
    if ((ev.ctrlKey || ev.metaKey) && ev.key === 'Enter') {
      ev.preventDefault();
      void this.runSqlQuery();
    }
  }

  async runSqlQuery(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const query = this.sqlQuery().trim();
    if (!wsId || !env || !query) return;

    const seq = ++this.queryReqSeq;
    this.runningQuery.set(true);
    try {
      const res = await this.api.queryDatabase(wsId, env.id, {
        query,
        maxRows: this.sqlMaxRows() || 100,
      });
      if (seq === this.queryReqSeq && this.selectedEnv()?.id === env.id) {
        this.queryResult.set(res);
      }
    } catch (err: unknown) {
      if (seq === this.queryReqSeq && this.selectedEnv()?.id === env.id) {
        this.queryResult.set({ ok: false, error: extractError(err) });
      }
    } finally {
      if (seq === this.queryReqSeq) {
        this.runningQuery.set(false);
      }
    }
  }

  async loadDbSnippets(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    const seq = ++this.snippetsReqSeq;
    this.loadingSnippets.set(true);
    this.snippetsError.set(null);
    try {
      const res = await this.api.listDBSnippets(wsId, env.id);
      if (seq === this.snippetsReqSeq && this.selectedEnv()?.id === env.id) {
        this.dbSnippets.set(res.snippets ?? []);
      }
    } catch (err: unknown) {
      if (seq === this.snippetsReqSeq && this.selectedEnv()?.id === env.id) {
        this.snippetsError.set(extractError(err));
      }
    } finally {
      if (seq === this.snippetsReqSeq) {
        this.loadingSnippets.set(false);
      }
    }
  }

  applySnippet(snippet: EnvSQLSnippet): void {
    this.sqlQuery.set(snippet.query);
  }

  applyAndRunSnippet(snippet: EnvSQLSnippet): void {
    this.sqlQuery.set(snippet.query);
    void this.runSqlQuery();
  }

  toggleSaveSnippetForm(): void {
    const next = !this.showSaveSnippetForm();
    if (next) {
      this.snippetName.set('');
      this.snippetDescription.set('');
      this.snippetCategory.set('custom');
    }
    this.showSaveSnippetForm.set(next);
  }

  async saveCurrentQueryAsSnippet(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const name = this.snippetName().trim();
    const query = this.sqlQuery().trim();
    if (!wsId || !env || !name || !query) return;

    this.savingSnippet.set(true);
    this.snippetsError.set(null);
    try {
      const created = await this.api.createDBSnippet(wsId, env.id, {
        name,
        description: this.snippetDescription().trim() || undefined,
        query,
        category: this.snippetCategory().trim() || 'custom',
      });
      if (this.selectedEnv()?.id !== env.id) return;
      this.dbSnippets.update((list) => [...list, created]);
      this.showSaveSnippetForm.set(false);
      this.snippetName.set('');
      this.snippetDescription.set('');
      this.toast.success(`Snippet „${created.name}“ gespeichert.`);
    } catch (err: unknown) {
      if (this.selectedEnv()?.id === env.id) {
        this.snippetsError.set(extractError(err));
      }
    } finally {
      this.savingSnippet.set(false);
    }
  }

  async deleteDbSnippet(snippet: EnvSQLSnippet): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    this.deletingSnippetId.set(snippet.id);
    this.snippetsError.set(null);
    try {
      await this.api.deleteDBSnippet(wsId, env.id, snippet.id);
      if (this.selectedEnv()?.id !== env.id) return;
      this.dbSnippets.update((list) => list.filter((s) => s.id !== snippet.id));
      this.toast.success(`Snippet „${snippet.name}“ gelöscht.`);
    } catch (err: unknown) {
      if (this.selectedEnv()?.id === env.id) {
        this.snippetsError.set(extractError(err));
      }
    } finally {
      if (this.deletingSnippetId() === snippet.id) {
        this.deletingSnippetId.set(null);
      }
    }
  }
}
