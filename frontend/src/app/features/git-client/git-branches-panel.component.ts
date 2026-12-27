import {
  ChangeDetectionStrategy,
  Component,
  computed,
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
  ZCheckbox,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ForgeSyncApiService } from '../../core/forge-sync-api.service';
import type { ForgeInstance } from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type { LocalBranchInfo } from '../../core/git-client.models';
import { extractError } from '../../core/utils/error.util';
import { GitBranchDialogsComponent } from './git-branch-dialogs.component';
import {
  filterAndSortBranches,
  shortSha,
  stripRemotePrefix,
  trackStatusBadge,
} from './git-client-ui.util';
import type { ActionFeedback } from './git-client-ui.util';

@Component({
  selector: 'app-git-branches-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZTable,
    ZTableContainer,
    GitBranchDialogsComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-branches-panel.component.html',
  styleUrl: './git-branches-panel.component.css',
})
export class GitBranchesPanelComponent {
  readonly workspaceId = input.required<string>();
  readonly layerId = input<string>('');
  readonly instances = input<ForgeInstance[]>([]);
  readonly mutated = output<void>();

  private readonly gitClient = inject(GitClientApiService);
  private readonly forgeSync = inject(ForgeSyncApiService);
  private readonly toast = inject(ZToast);

  readonly branches = signal<LocalBranchInfo[]>([]);
  readonly loadingBranches = signal<boolean>(false);
  readonly branchesError = signal<string>('');
  readonly branchSearch = signal<string>('');
  readonly showRemoteBranches = signal<boolean>(true);

  readonly newBranchName = signal<string>('');
  readonly newBranchStartPoint = signal<string>('');
  readonly creatingBranch = signal<boolean>(false);

  readonly mergeNoFf = signal<boolean>(false);
  readonly mergeSquash = signal<boolean>(false);
  readonly branchActionKey = signal<string>('');
  readonly branchFeedback = signal<ActionFeedback | null>(null);

  readonly renamingBranch = signal<string>('');
  readonly deletingBranch = signal<LocalBranchInfo | null>(null);

  readonly shortShaFn = shortSha;
  readonly trackBadgeFn = trackStatusBadge;

  readonly currentBranchName = computed<string>(() => this.branches().find((b) => b.current)?.name ?? '');

  readonly filteredBranches = computed<LocalBranchInfo[]>(() =>
    filterAndSortBranches(this.branches(), this.branchSearch(), this.showRemoteBranches()),
  );

  private reqSeq = 0;
  private lastContextKey = '';

  constructor() {
    effect(() => {
      const wsId = this.workspaceId();
      const lid = this.layerId();
      const key = `${wsId}::${lid}`;
      if (key === this.lastContextKey) return;
      this.lastContextKey = key;
      untracked(() => {
        this.renamingBranch.set('');
        this.deletingBranch.set(null);
        this.branchFeedback.set(null);
        if (wsId) void this.loadBranches(wsId, lid);
        else this.branches.set([]);
      });
    });
  }

  startRename(name: string): void {
    this.deletingBranch.set(null);
    this.renamingBranch.set(name);
  }

  startDelete(b: LocalBranchInfo): void {
    this.renamingBranch.set('');
    this.deletingBranch.set(b);
  }

  onDialogCompleted(): void {
    this.mutated.emit();
    void this.loadBranches();
  }

  async loadBranches(wsId = this.workspaceId(), lid = this.layerId()): Promise<void> {
    if (!wsId) return;
    const seq = ++this.reqSeq;
    this.loadingBranches.set(true);
    this.branchesError.set('');
    try {
      const res = await this.gitClient.listBranches(wsId, lid || undefined);
      if (seq !== this.reqSeq) return;
      this.branches.set(res.branches ?? []);
    } catch (err: unknown) {
      if (seq !== this.reqSeq) return;
      this.branchesError.set(extractError(err, 'Branches konnten nicht geladen werden.'));
    } finally {
      if (seq === this.reqSeq) this.loadingBranches.set(false);
    }
  }

  onMergeNoFfChange(checked: boolean): void {
    this.mergeNoFf.set(checked);
    if (checked && this.mergeSquash()) this.mergeSquash.set(false);
  }

  onMergeSquashChange(checked: boolean): void {
    this.mergeSquash.set(checked);
    if (checked && this.mergeNoFf()) this.mergeNoFf.set(false);
  }

  async createAndCheckoutBranch(): Promise<void> {
    const branch = this.newBranchName().trim();
    const startPoint = this.newBranchStartPoint().trim();
    if (!this.workspaceId() || !branch || this.creatingBranch()) return;
    this.creatingBranch.set(true);
    try {
      const res = await this.forgeSync.switchBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch,
        create: true,
        startPoint: startPoint || undefined,
      });
      this.branchFeedback.set({ title: `Branch „${branch}“ erstellen`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.newBranchName.set('');
        this.newBranchStartPoint.set('');
        this.toast.success(`Branch „${branch}“ erstellt und ausgecheckt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Branch „${branch}“ konnte nicht erstellt werden.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Branch „${branch}“ konnte nicht erstellt werden.`);
      this.branchFeedback.set({ title: `Branch „${branch}“ erstellen`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.creatingBranch.set(false);
    }
  }

  async checkoutBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    const targetBranch = b.remote ? stripRemotePrefix(b.name) : b.name;
    this.branchActionKey.set(`checkout:${b.fullRef}`);
    try {
      const res = await this.forgeSync.switchBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch: targetBranch,
        create: false,
      });
      this.branchFeedback.set({ title: `Checkout „${targetBranch}“`, ok: res.ok, output: res.output, error: res.error });
      if (res.ok) {
        this.toast.success(`Auf Branch „${targetBranch}“ gewechselt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Checkout von „${targetBranch}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Checkout „${targetBranch}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runMergeBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    this.branchActionKey.set(`merge:${b.fullRef}`);
    try {
      const res = await this.gitClient.mergeBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        branch: b.name,
        noFf: this.mergeNoFf(),
        squash: this.mergeSquash(),
      });
      this.branchFeedback.set({ title: `Merge „${b.name}“`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Branch „${b.name}“ erfolgreich gemergt.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Merge von „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Merge von „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Merge „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }

  async runRebaseBranch(b: LocalBranchInfo): Promise<void> {
    if (!this.workspaceId() || b.current || this.branchActionKey()) return;
    this.branchActionKey.set(`rebase:${b.fullRef}`);
    try {
      const res = await this.gitClient.rebaseBranch(this.workspaceId(), {
        layerId: this.layerId() || undefined,
        onto: b.name,
      });
      this.branchFeedback.set({ title: `Rebase auf „${b.name}“`, ok: res.success, output: res.output, error: res.error });
      if (res.success) {
        this.toast.success(`Aktueller Branch erfolgreich auf „${b.name}“ rebased.`);
        this.mutated.emit();
        await this.loadBranches();
      } else {
        this.toast.error(res.error || `Rebase auf „${b.name}“ fehlgeschlagen.`);
      }
    } catch (err: unknown) {
      const msg = extractError(err, `Rebase auf „${b.name}“ fehlgeschlagen.`);
      this.branchFeedback.set({ title: `Rebase auf „${b.name}“`, ok: false, error: msg });
      this.toast.error(msg);
    } finally {
      this.branchActionKey.set('');
    }
  }
}
