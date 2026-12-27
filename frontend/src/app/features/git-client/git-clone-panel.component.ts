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
  ZSelect,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { ForgeApiService } from '../../core/forge-api.service';
import type {
  ForgeCloneResult,
  ForgeInstance,
  ForgeRemoteRepo,
} from '../../core/forge.models';
import { GitClientApiService } from '../../core/git-client-api.service';
import type {
  AdvancedCloneRequest,
  InitRepoRequest,
  InitRepoResult,
} from '../../core/git-client.models';
import type { DirEntry, FSBrowseResult } from '../../core/models';
import { WorkstationStateService } from '../../core/stream.service';
import { extractError } from '../../core/utils/error.util';
import { truncateText } from './git-client-ui.util';

type FolderBrowserTarget = 'clone' | 'init' | null;

interface CloneSuccessInfo {
  clone: ForgeCloneResult;
  workspaceId?: string;
}

@Component({
  selector: 'app-git-clone-panel',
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
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './git-clone-panel.component.html',
  styleUrl: './git-clone-panel.component.css',
})
export class GitClonePanelComponent {
  readonly instances = input<ForgeInstance[]>([]);
  readonly cloned = output<string>();

  private readonly api = inject(ApiService);
  private readonly forgeApi = inject(ForgeApiService);
  private readonly gitClientApi = inject(GitClientApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly toast = inject(ZToast);

  // Quick-Browser state
  readonly browserInstanceId = signal<string>('');
  readonly repoSearch = signal<string>('');
  readonly remoteRepos = signal<ForgeRemoteRepo[]>([]);
  readonly loadingRepos = signal<boolean>(false);
  readonly reposLoadedOnce = signal<boolean>(false);
  readonly reposError = signal<string>('');

  // Clone form state
  readonly cloneUrl = signal<string>('');
  readonly cloneTargetDir = signal<string>('~/projects');
  readonly cloneFolderName = signal<string>('');
  readonly cloneBranch = signal<string>('');
  readonly cloneDepth = signal<string>('');
  readonly cloneInstanceId = signal<string>('');
  readonly cloneRecursive = signal<boolean>(false);
  readonly cloneUseTokenHttps = signal<boolean>(false);
  readonly cloneAddAsWorkspace = signal<boolean>(true);
  readonly cloning = signal<boolean>(false);
  readonly cloneError = signal<string>('');
  readonly lastCloneSuccess = signal<CloneSuccessInfo | null>(null);

  // Init repo form state
  readonly initParentDir = signal<string>('~/projects');
  readonly initFolderName = signal<string>('');
  readonly initDefaultBranch = signal<string>('main');
  readonly initGitignoreKind = signal<string>('');
  readonly initRemoteUrl = signal<string>('');
  readonly initCreateReadme = signal<boolean>(true);
  readonly initInitialCommit = signal<boolean>(true);
  readonly initAddAsWorkspace = signal<boolean>(true);
  readonly initializing = signal<boolean>(false);
  readonly initError = signal<string>('');
  readonly lastInitResult = signal<InitRepoResult | null>(null);

  // Inline visual folder browser state (shared between Clone & Init panels)
  readonly activeBrowser = signal<FolderBrowserTarget>(null);
  readonly browsing = signal<boolean>(false);
  readonly browseError = signal<string>('');
  readonly browseResult = signal<FSBrowseResult | null>(null);

  readonly canClone = computed<boolean>(() => {
    return (
      Boolean(this.cloneUrl().trim()) &&
      Boolean(this.cloneTargetDir().trim()) &&
      !this.cloning()
    );
  });

  readonly canInitRepo = computed<boolean>(() => {
    return (
      Boolean(this.initParentDir().trim()) &&
      Boolean(this.initFolderName().trim()) &&
      !this.initializing()
    );
  });

  private browseReqSeq = 0;
  private instanceReposReqSeq = 0;

  constructor() {
    effect(() => {
      const list = this.instances();
      untracked(() => {
        const current = this.browserInstanceId();
        if (list.length === 0) {
          if (current) {
            this.browserInstanceId.set('');
          }
          return;
        }
        if (!current || !list.some((inst) => inst.id === current)) {
          const preferred = list.find((inst) => inst.isDefault) ?? list[0];
          this.browserInstanceId.set(preferred.id);
        }
      });
    });
  }

  onBrowserInstanceChange(instanceId: string): void {
    this.instanceReposReqSeq++;
    this.browserInstanceId.set(instanceId);
    this.loadingRepos.set(false);
    this.reposError.set('');
  }

  async loadInstanceRepos(): Promise<void> {
    const forgeId = this.browserInstanceId();
    if (!forgeId) {
      this.toast.warning('Bitte zuerst eine Git-Forge-Instanz auswählen.');
      return;
    }
    const seq = ++this.instanceReposReqSeq;
    this.loadingRepos.set(true);
    this.reposError.set('');
    try {
      const res = await this.forgeApi.listInstanceRepos(forgeId, this.repoSearch().trim(), 40);
      if (seq !== this.instanceReposReqSeq || this.browserInstanceId() !== forgeId) return;
      this.remoteRepos.set(res.repos ?? []);
      this.reposLoadedOnce.set(true);
    } catch (err: unknown) {
      if (seq !== this.instanceReposReqSeq || this.browserInstanceId() !== forgeId) return;
      this.remoteRepos.set([]);
      this.reposError.set(
        extractError(err, 'Remote-Repositories konnten nicht geladen werden.'),
      );
    } finally {
      if (seq === this.instanceReposReqSeq) {
        this.loadingRepos.set(false);
      }
    }
  }

  selectRemoteRepo(repo: ForgeRemoteRepo): void {
    this.cloneUrl.set(repo.cloneUrl || repo.sshUrl || '');
    this.cloneFolderName.set(repo.name || '');
    this.cloneInstanceId.set(repo.instanceId || this.browserInstanceId());
    this.cloneError.set('');
    this.lastCloneSuccess.set(null);
    this.toast.info(`Repository „${repo.fullPath}“ in das Clone-Formular übernommen.`);
  }

  onDepthChange(value: string | number | null): void {
    this.cloneDepth.set(value === null || value === undefined ? '' : String(value));
  }

  async toggleFolderBrowser(target: 'clone' | 'init'): Promise<void> {
    if (this.activeBrowser() === target) {
      this.closeFolderBrowser();
      return;
    }
    this.activeBrowser.set(target);
    const startPath = target === 'clone' ? this.cloneTargetDir().trim() : this.initParentDir().trim();
    await this.browsePath(startPath, true);
  }

  closeFolderBrowser(): void {
    this.activeBrowser.set(null);
    this.browseError.set('');
  }

  async browsePath(path: string, fallbackToHome = false): Promise<void> {
    const seq = ++this.browseReqSeq;
    this.browsing.set(true);
    this.browseError.set('');
    try {
      const res = await this.api.browseDirectory(path);
      if (seq !== this.browseReqSeq) return;
      this.browseResult.set(res);
    } catch (err: unknown) {
      if (seq !== this.browseReqSeq) return;
      if (fallbackToHome && path) {
        try {
          const homeRes = await this.api.browseDirectory('');
          if (seq !== this.browseReqSeq) return;
          this.browseResult.set(homeRes);
          return;
        } catch {
          // fall through to show original error
        }
      }
      this.browseError.set(
        extractError(err, 'Ordner konnte nicht geöffnet werden.'),
      );
    } finally {
      if (seq === this.browseReqSeq) {
        this.browsing.set(false);
      }
    }
  }

  openSubfolder(dir: DirEntry): void {
    void this.browsePath(dir.path);
  }

  applyBrowsedFolder(): void {
    const currentPath = this.browseResult()?.currentPath;
    if (!currentPath) return;
    if (this.activeBrowser() === 'clone') {
      this.cloneTargetDir.set(currentPath);
    } else if (this.activeBrowser() === 'init') {
      this.initParentDir.set(currentPath);
    }
    this.closeFolderBrowser();
  }

  async submitClone(): Promise<void> {
    const url = this.cloneUrl().trim();
    const targetDir = this.cloneTargetDir().trim();
    const folderName = this.cloneFolderName().trim();
    const branch = this.cloneBranch().trim();
    const depthRaw = this.cloneDepth().trim();
    const parsedDepth = depthRaw ? Number.parseInt(depthRaw, 10) : 0;

    if (!url || !targetDir) {
      this.toast.warning('Clone-URL und Zielverzeichnis sind erforderlich.');
      return;
    }

    const req: AdvancedCloneRequest = {
      instanceId: this.cloneInstanceId() || undefined,
      cloneUrl: url,
      targetDir,
      folderName: folderName || undefined,
      branch: branch || undefined,
      depth: Number.isFinite(parsedDepth) && parsedDepth > 0 ? parsedDepth : undefined,
      recursive: this.cloneRecursive(),
      useTokenHttps: this.cloneUseTokenHttps(),
      addAsWorkspace: this.cloneAddAsWorkspace(),
      workspaceName: folderName || undefined,
    };

    this.cloning.set(true);
    this.cloneError.set('');
    this.lastCloneSuccess.set(null);
    try {
      const res = await this.gitClientApi.cloneRepo(req);
      const workspaceId = res.workspace?.id;
      this.lastCloneSuccess.set({ clone: res.clone, workspaceId });
      await this.state.refreshWorkspaces();
      if (workspaceId) {
        this.state.selectWorkspace(workspaceId);
      }
      this.toast.success(`Repository erfolgreich geklont nach ${res.clone.repoPath}`);
      this.cloned.emit(workspaceId || res.clone.repoPath);
    } catch (err: unknown) {
      const msg = extractError(err, 'Repository konnte nicht geklont werden.');
      this.cloneError.set(msg);
      this.toast.error(msg);
    } finally {
      this.cloning.set(false);
    }
  }

  async submitInitRepo(): Promise<void> {
    const parentDir = this.initParentDir().trim();
    const folderName = this.initFolderName().trim();
    const defaultBranch = this.initDefaultBranch().trim() || 'main';
    const remoteUrl = this.initRemoteUrl().trim();

    if (!parentDir || !folderName) {
      this.toast.warning('Übergeordnetes Verzeichnis und Ordnername sind erforderlich.');
      return;
    }

    const req: InitRepoRequest = {
      parentDir,
      folderName,
      defaultBranch,
      createReadme: this.initCreateReadme(),
      gitignoreKind: this.initGitignoreKind() || undefined,
      initialCommit: this.initInitialCommit(),
      remoteUrl: remoteUrl || undefined,
      addAsWorkspace: this.initAddAsWorkspace(),
    };

    this.initializing.set(true);
    this.initError.set('');
    this.lastInitResult.set(null);
    try {
      const res = await this.gitClientApi.initRepo(req);
      if (!res.ok) {
        const errMsg = res.error || 'Repository konnte nicht initialisiert werden.';
        this.initError.set(errMsg);
        this.toast.error(errMsg);
        return;
      }
      this.lastInitResult.set(res);
      await this.state.refreshWorkspaces();
      if (res.workspaceId) {
        this.state.selectWorkspace(res.workspaceId);
      }
      this.toast.success(`Git-Repository erstellt: ${res.repoPath}`);
      this.initFolderName.set('');
      this.initRemoteUrl.set('');
      this.cloned.emit(res.workspaceId || res.repoPath);
    } catch (err: unknown) {
      const msg = extractError(err, 'Repository konnte nicht initialisiert werden.');
      this.initError.set(msg);
      this.toast.error(msg);
    } finally {
      this.initializing.set(false);
    }
  }

  readonly truncate = truncateText;
}
