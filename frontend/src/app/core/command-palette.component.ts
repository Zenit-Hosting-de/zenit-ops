import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZBadgeStatus, ZIcon, ZToast } from 'zenit-ui';
import { NotificationsService } from './notifications.service';
import { WorkstationStateService } from './stream.service';

export type PaletteCategory = 'Navigation' | 'Workspace' | 'Aktion';

export interface PaletteCommand {
  id: string;
  label: string;
  subtitle: string;
  category: PaletteCategory;
  icon: string;
  keywords: string[];
  badge?: string;
  badgeStatus?: ZBadgeStatus;
  run: () => void | Promise<void>;
}

@Component({
  selector: 'app-command-palette',
  standalone: true,
  imports: [ZBadge, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(document:keydown)': 'onGlobalKeydown($event)',
  },
  template: `
    @if (isOpen()) {
      <div
        class="cp-backdrop"
        role="presentation"
        (click)="onBackdropClick($event)"
      >
        <div
          class="cp-dialog"
          role="dialog"
          aria-modal="true"
          aria-label="Befehlspalette"
          (click)="$event.stopPropagation()"
        >
          <div class="cp-search">
            <z-icon name="search" size="md" class="cp-search__icon" />
            <input
              #searchInput
              type="text"
              class="cp-search__input body-sm"
              role="combobox"
              aria-expanded="true"
              aria-autocomplete="list"
              aria-controls="cp-command-list"
              [attr.aria-activedescendant]="activeOptionId()"
              placeholder="Befehl, Route oder Workspace suchen…"
              [value]="query()"
              (input)="onQueryInput($event)"
            />
            <span class="cp-kbd mono-sm">ESC</span>
          </div>

          <div
            #listContainer
            id="cp-command-list"
            class="cp-list"
            role="listbox"
            aria-label="Verfügbare Befehle"
          >
            @if (filteredCommands().length === 0) {
              <div class="cp-empty">
                <z-icon name="search_off" size="md" />
                <p class="body-sm">Keine passenden Befehle für „{{ query() }}“ gefunden.</p>
              </div>
            } @else {
              @for (cmd of filteredCommands(); track cmd.id; let idx = $index) {
                <button
                  type="button"
                  class="cp-item"
                  [id]="'cp-opt-' + idx"
                  role="option"
                  [attr.aria-selected]="idx === activeIndex()"
                  [class.cp-item--active]="idx === activeIndex()"
                  (mouseenter)="setActiveIndex(idx)"
                  (click)="executeCommand(cmd)"
                >
                  <span class="cp-item__lead">
                    <span class="cp-item__icon">
                      <z-icon [name]="cmd.icon" size="sm" />
                    </span>
                    <span class="cp-item__text">
                      <span class="cp-item__label body-sm">{{ cmd.label }}</span>
                      <span class="cp-item__subtitle caption">{{ cmd.subtitle }}</span>
                    </span>
                  </span>

                  <span class="cp-item__meta">
                    @if (cmd.badge) {
                      <z-badge [status]="cmd.badgeStatus ?? 'neutral'">{{ cmd.badge }}</z-badge>
                    }
                    <span class="cp-category mono-sm">{{ cmd.category }}</span>
                  </span>
                </button>
              }
            }
          </div>

          <footer class="cp-footer caption">
            <span class="cp-footer__hint">
              <span class="cp-kbd mono-sm">↑↓</span> Navigieren
              <span class="cp-kbd mono-sm">↵</span> Ausführen
              <span class="cp-kbd mono-sm">Esc</span> Schließen
            </span>
            <span class="mono-sm">{{ filteredCommands().length }} Treffer</span>
          </footer>
        </div>
      </div>
    }
  `,
  styles: [
    `
      .cp-backdrop {
        position: fixed;
        inset: 0;
        z-index: var(--z-overlay);
        display: flex;
        align-items: flex-start;
        justify-content: center;
        padding: var(--space-8) var(--space-4) var(--space-4);
        background: var(--scrim);
      }

      .cp-dialog {
        width: 100%;
        max-width: calc(var(--space-9) * 6.5);
        display: grid;
        grid-template-rows: auto minmax(0, 1fr) auto;
        max-height: 72vh;
        background: var(--surface);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-overlay);
        color: var(--text);
        overflow: hidden;
      }

      .cp-search {
        display: flex;
        align-items: center;
        gap: var(--space-3);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border-bottom: 1px solid var(--border);
      }

      .cp-search__icon {
        color: var(--text-muted);
        flex-shrink: 0;
      }

      .cp-search__input {
        flex: 1 1 auto;
        min-width: 0;
        height: var(--control-sm);
        border: 0;
        outline: none;
        background: transparent;
        color: var(--text);
        font-family: var(--font-body);
      }

      .cp-search__input::placeholder {
        color: var(--text-subtle);
      }

      .cp-list {
        overflow-y: auto;
        padding: var(--space-2);
        display: grid;
        gap: var(--space-1);
        align-content: start;
      }

      .cp-empty {
        display: flex;
        flex-direction: column;
        align-items: center;
        justify-content: center;
        gap: var(--space-2);
        padding: var(--space-6) var(--space-4);
        color: var(--text-muted);
        text-align: center;
      }

      .cp-empty p {
        margin: 0;
      }

      .cp-item {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        width: 100%;
        padding: var(--space-2) var(--space-3);
        border: 1px solid transparent;
        border-radius: var(--radius-sm);
        background: transparent;
        color: var(--text);
        text-align: left;
        cursor: pointer;
        transition: background-color 100ms ease, border-color 100ms ease;
      }

      .cp-item:hover {
        background: var(--surface-hover);
      }

      .cp-item--active {
        background: var(--accent-subtle);
        border-color: var(--accent);
      }

      .cp-item:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: -2px;
      }

      .cp-item__lead {
        display: flex;
        align-items: center;
        gap: var(--space-3);
        min-width: 0;
      }

      .cp-item__icon {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: var(--control-sm);
        height: var(--control-sm);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        border: 1px solid var(--border);
        color: var(--text-muted);
        flex-shrink: 0;
      }

      .cp-item--active .cp-item__icon {
        border-color: var(--accent);
        color: var(--accent-text);
      }

      .cp-item__text {
        display: grid;
        min-width: 0;
      }

      .cp-item__label {
        font-weight: 500;
        color: var(--text);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }

      .cp-item__subtitle {
        color: var(--text-muted);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }

      .cp-item__meta {
        display: flex;
        align-items: center;
        gap: var(--space-2);
        flex-shrink: 0;
      }

      .cp-category {
        color: var(--text-subtle);
      }

      .cp-footer {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-4);
        background: var(--bg);
        border-top: 1px solid var(--border);
        color: var(--text-subtle);
      }

      .cp-footer__hint {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }

      .cp-kbd {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        padding: 0 var(--space-1);
        min-height: var(--space-4);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        color: var(--text-muted);
      }
    `,
  ],
})
export class CommandPaletteComponent {
  private readonly router = inject(Router);
  private readonly state = inject(WorkstationStateService);
  private readonly notifications = inject(NotificationsService);
  private readonly toast = inject(ZToast);

  private readonly searchInput = viewChild<ElementRef<HTMLInputElement>>('searchInput');
  private readonly listContainer = viewChild<ElementRef<HTMLDivElement>>('listContainer');

  readonly isOpen = signal<boolean>(false);
  readonly query = signal<string>('');
  readonly activeIndex = signal<number>(0);

  readonly allCommands = computed<PaletteCommand[]>(() => {
    const selectedWsId = this.state.selectedWorkspace()?.id ?? '';
    const notifyEnabled = this.notifications.enabled();

    const navCommands: PaletteCommand[] = [
      {
        id: 'nav-mission-control',
        label: 'Mission Control',
        subtitle: 'Live-Steuerzentrale, Chat-Stream & Agenten-Status',
        category: 'Navigation',
        icon: 'hub',
        keywords: ['mission', 'control', 'home', 'dashboard', 'chat', 'mc'],
        run: () => void this.router.navigateByUrl('/mission-control'),
      },
      {
        id: 'nav-setup',
        label: 'Projekt-Assistent',
        subtitle: 'Workspace oder Multi-Repo-Solution anlegen',
        category: 'Navigation',
        icon: 'add_circle',
        keywords: ['setup', 'wizard', 'projekt', 'assistent', 'neu', 'onboarding'],
        run: () => void this.router.navigateByUrl('/setup'),
      },
      {
        id: 'nav-git-client',
        label: 'Git Studio (Staging, Diff, Branches, Historie & Stash)',
        subtitle: 'Zentraler Git-Hub: Änderungen, Diff-Viewer, Commit/Amend, Historie, Branches, Merge/Rebase, Konflikte, Stash, Remotes & Klonen',
        category: 'Navigation',
        icon: 'commit',
        keywords: ['git', 'studio', 'client', 'clone', 'klonen', 'init', 'stage', 'unstage', 'commit', 'amend', 'diff', 'log', 'historie', 'branch', 'merge', 'rebase', 'konflikt', 'stash', 'cherry-pick', 'revert', 'reset', 'remote', 'submodule'],
        badge: 'Hub',
        badgeStatus: 'info',
        run: () => void this.router.navigateByUrl('/git-client'),
      },
      {
        id: 'nav-git-forge',
        label: 'GitHub & GitLab (Git Forge)',
        subtitle: 'GitHub.com, GitHub Enterprise & Self-Hosted GitLab: Instanzen, PRs/MRs, Issues, CI/CD & Remote-Klonen',
        category: 'Navigation',
        icon: 'hub',
        keywords: ['github', 'gitlab', 'forge', 'enterprise', 'custom', 'instance', 'pr', 'mr', 'merge', 'issues', 'ci', 'actions', 'pipelines', 'clone'],
        run: () => void this.router.navigateByUrl('/git-forge'),
      },
      {
        id: 'nav-repos',
        label: 'Workspaces & Repos (Harness & Skripte)',
        subtitle: 'Lokale Workspaces, Multi-Repo-Status, .agent/-Harness, Diff-Review & Projekt-Skripte',
        category: 'Navigation',
        icon: 'folder_copy',
        keywords: ['repos', 'workspaces', 'harness', 'scripts', 'git', 'diff'],
        run: () => void this.router.navigateByUrl('/repos'),
      },
      {
        id: 'nav-pipelines',
        label: 'Pipelines & Ebenen',
        subtitle: 'Multi-Layer-Pipelines, Freigaben & Linked PRs',
        category: 'Navigation',
        icon: 'alt_route',
        keywords: ['pipelines', 'ebenen', 'layers', 'workflow', 'pr', 'approval'],
        run: () => void this.router.navigateByUrl('/pipelines'),
      },
      {
        id: 'nav-tasks',
        label: 'Task-Board & Sprint-Queue',
        subtitle: 'Persistentes Kanban-Board mit 1-Klick-Pipeline-Start',
        category: 'Navigation',
        icon: 'view_kanban',
        keywords: ['tasks', 'kanban', 'board', 'tickets', 'sprint', 'aufgaben'],
        run: () => void this.router.navigateByUrl('/tasks'),
      },
      {
        id: 'nav-memory',
        label: 'Langzeit-Speicher & Blueprints',
        subtitle: 'ADRs, Projekt-Wissen, Auto-Extraktion & Projekt Export/Import',
        category: 'Navigation',
        icon: 'psychology',
        keywords: ['memory', 'langzeit', 'speicher', 'adr', 'wissen', 'blueprint', 'export', 'import'],
        run: () => void this.router.navigateByUrl('/memory'),
      },
      {
        id: 'nav-code',
        label: 'Code-Suche, TODO-Radar & Snippets',
        subtitle: 'Cross-Repo-Volltextsuche, Dateivorschau & Entwickler-Prompts',
        category: 'Navigation',
        icon: 'code',
        keywords: ['code', 'suche', 'search', 'todo', 'fixme', 'snippets', 'explorer'],
        run: () => void this.router.navigateByUrl('/code'),
      },
      {
        id: 'nav-rules',
        label: 'Regeln & Policies',
        subtitle: 'Workspace-Guardrails, .agent/rules & Projekt-Gedächtnis',
        category: 'Navigation',
        icon: 'gavel',
        keywords: ['regeln', 'rules', 'policies', 'guardrails', 'memory', 'sicherheit'],
        run: () => void this.router.navigateByUrl('/rules'),
      },
      {
        id: 'nav-providers',
        label: 'Provider & Setup',
        subtitle: 'CLI-Provider, Daemon-Autostart & Updates',
        category: 'Navigation',
        icon: 'tune',
        keywords: ['provider', 'claude', 'codex', 'gemini', 'daemon', 'update', 'einstellungen'],
        run: () => void this.router.navigateByUrl('/providers'),
      },
      {
        id: 'nav-telemetry',
        label: 'Auslastung & Kosten',
        subtitle: 'Token-Verbrauch, Tages-/Wochenbudgets & Systemmetriken',
        category: 'Navigation',
        icon: 'monitoring',
        keywords: ['telemetry', 'telemetrie', 'auslastung', 'kosten', 'budget', 'tokens', 'cpu'],
        run: () => void this.router.navigateByUrl('/telemetry'),
      },
      {
        id: 'nav-releases',
        label: 'Releases',
        subtitle: 'Release-Planung, Changelog & Checkliste',
        category: 'Navigation',
        icon: 'new_releases',
        keywords: ['releases', 'tags', 'changelog', 'version', 'deploy'],
        run: () => void this.router.navigateByUrl('/releases'),
      },
      {
        id: 'nav-kubernetes',
        label: 'Kubernetes',
        subtitle: 'Cluster-Kontexte, Namespaces, Pods & Live-Logs',
        category: 'Navigation',
        icon: 'dns',
        keywords: ['kubernetes', 'k8s', 'pods', 'cluster', 'kubectl', 'logs'],
        run: () => void this.router.navigateByUrl('/kubernetes'),
      },
      {
        id: 'nav-ssh',
        label: 'SSH & Keys',
        subtitle: 'SSH-Hosts, Schlüsselverwaltung, Gruppen & Terminal',
        category: 'Navigation',
        icon: 'terminal',
        keywords: ['ssh', 'keys', 'terminal', 'server', 'hosts', 'shell'],
        run: () => void this.router.navigateByUrl('/ssh'),
      },
      {
        id: 'nav-cockpit',
        label: 'Projekt-Cockpit (Start)',
        subtitle: 'Tages-Übersicht, AI-Readiness-Score, 6 Playbooks & 1-Klick Repo-Optimierung',
        category: 'Navigation',
        icon: 'dashboard',
        keywords: ['cockpit', 'start', 'home', 'dashboard', 'playbooks', 'übersicht', 'guide'],
        run: () => void this.router.navigateByUrl('/cockpit'),
      },
      {
        id: 'nav-graph',
        label: 'Graph, Repo-Setup & Handoff',
        subtitle: 'Code Knowledge Graph (Graphify-Stil), 1-Klick AI-Repo-Setup & Context-Guard Handoffs',
        category: 'Navigation',
        icon: 'account_tree',
        keywords: ['graph', 'graphify', 'knowledge', 'handoff', 'handout', 'context', 'optimize', 'setup', 'god nodes'],
        run: () => void this.router.navigateByUrl('/graph'),
      },
      {
        id: 'nav-automations',
        label: 'Automationen & Zeitpläne',
        subtitle: 'Periodischer Graph-Refresh, Qualitäts-Gate, Sicherheits-Handoffs & geplante KI-Checks',
        category: 'Navigation',
        icon: 'schedule',
        keywords: ['automations', 'zeitplan', 'cron', 'schedule', 'hintergrund', 'daemon', 'automatisch'],
        run: () => void this.router.navigateByUrl('/automations'),
      },
      {
        id: 'nav-browser',
        label: 'Browser & QA-Test-Agent',
        subtitle: 'Eingebauter Headless-Chromium (CDP), Live-DevTools, E2E-Tests & autonomer Browser-Test-Agent',
        category: 'Navigation',
        icon: 'travel_explore',
        keywords: ['browser', 'chrome', 'cdp', 'e2e', 'qa', 'test', 'screenshot', 'dom', 'mcp', 'console'],
        run: () => void this.router.navigateByUrl('/browser'),
      },
      {
        id: 'nav-env-setup',
        label: 'KI-Umgebungs-Architekt & Auto-MCP',
        subtitle: 'Automatische Stack-Erkennung (Angular, React, Go, Python), passende MCP-Server, Regeln & autonomer KI-Architekt',
        category: 'Navigation',
        icon: 'auto_awesome',
        keywords: ['env', 'umgebung', 'architekt', 'mcp', 'angular', 'react', 'stack', 'init-ai', 'kontext', 'regeln'],
        run: () => void this.router.navigateByUrl('/env-setup'),
      },
      {
        id: 'nav-services',
        label: 'Services, Docker & .env Hygiene',
        subtitle: 'Lokale Dev-Server starten/überwachen, Live-Logs, Port-Radar, Docker Compose & maskierte .env-Prüfung',
        category: 'Navigation',
        icon: 'deployed_code',
        keywords: ['services', 'devstack', 'server', 'docker', 'compose', 'env', 'secret', 'ports', 'logs'],
        run: () => void this.router.navigateByUrl('/services'),
      },
      {
        id: 'nav-worktrees',
        label: 'Git Worktree-Sandboxes',
        subtitle: 'Isolierte Parallel-Arbeitsverzeichnisse für KI-Agenten, Live-Diff, Prune & sicherer Merge',
        category: 'Navigation',
        icon: 'fork_right',
        keywords: ['worktree', 'worktrees', 'sandbox', 'git', 'branch', 'parallel', 'agent', 'merge'],
        run: () => void this.router.navigateByUrl('/worktrees'),
      },
      {
        id: 'nav-api-studio',
        label: 'API-Studio & Endpoint-Tester',
        subtitle: 'Auto-Route-Erkennung (Go, Express, FastAPI, OpenAPI), Live-HTTP-Runner, Assertions & KI-Debug',
        category: 'Navigation',
        icon: 'api',
        keywords: ['api', 'http', 'rest', 'endpoint', 'routes', 'postman', 'curl', 'assertions', 'openapi'],
        run: () => void this.router.navigateByUrl('/api-studio'),
      },
    ];

    const workspaceCommands: PaletteCommand[] = this.state.workspaces().map((ws) => ({
      id: `ws-${ws.id}`,
      label: `Workspace wechseln: ${ws.name}`,
      subtitle: `${ws.group || 'Standard'} · ${ws.path}`,
      category: 'Workspace',
      icon: 'folder_open',
      keywords: ['workspace', 'projekt', 'switch', ws.name, ws.group, ws.path],
      badge: ws.id === selectedWsId ? 'Aktiv' : undefined,
      badgeStatus: ws.id === selectedWsId ? 'success' : 'neutral',
      run: () => {
        this.state.selectWorkspace(ws.id);
        this.toast.show(`Workspace gewechselt: ${ws.name}`, { status: 'info' });
      },
    }));

    const quickActions: PaletteCommand[] = [
      {
        id: 'action-check-update',
        label: 'Update prüfen',
        subtitle: 'Auf neue Zenit Ops Releases prüfen',
        category: 'Aktion',
        icon: 'system_update_alt',
        keywords: ['update', 'release', 'version', 'prüfen', 'aktualisieren'],
        run: async () => {
          const res = await this.state.refreshUpdateStatus();
          if (!res) {
            this.toast.error('Update-Prüfung fehlgeschlagen.');
            return;
          }
          if (res.updateAvailable) {
            this.toast.show(`Neues Release v${res.latestVersion} verfügbar.`, { status: 'info' });
          } else if (res.error) {
            this.toast.show(res.error);
          } else {
            this.toast.success('Zenit Ops ist auf dem neuesten Stand.');
          }
        },
      },
      {
        id: 'action-toggle-notifications',
        label: 'Benachrichtigungen umschalten',
        subtitle: notifyEnabled
          ? 'Browser-Benachrichtigungen für Pipelines deaktivieren'
          : 'Browser-Benachrichtigungen für Pipelines aktivieren',
        category: 'Aktion',
        icon: notifyEnabled ? 'notifications_off' : 'notifications_active',
        keywords: ['benachrichtigungen', 'notifications', 'notify', 'alarm', 'browser', 'push'],
        badge: notifyEnabled ? 'An' : 'Aus',
        badgeStatus: notifyEnabled ? 'success' : 'neutral',
        run: async () => {
          const wasEnabled = this.notifications.enabled();
          const nowEnabled = await this.notifications.toggle();
          if (nowEnabled) {
            this.toast.success('Browser-Benachrichtigungen aktiviert.');
          } else if (wasEnabled) {
            this.toast.show('Browser-Benachrichtigungen deaktiviert.');
          } else if (!this.notifications.supported) {
            this.toast.error('Dieser Browser unterstützt keine Benachrichtigungen.');
          } else {
            this.toast.error('Benachrichtigungen wurden im Browser blockiert.');
          }
        },
      },
      {
        id: 'action-new-multi-repo',
        label: 'Neues Multi-Repo-Projekt einrichten',
        subtitle: 'Assistent für gekoppelte Repos & Pipeline-Ebenen öffnen',
        category: 'Aktion',
        icon: 'library_add',
        keywords: ['multi-repo', 'solution', 'neu', 'projekt', 'einrichten', 'wizard', 'setup'],
        run: () => void this.router.navigateByUrl('/setup'),
      },
    ];

    return [...navCommands, ...workspaceCommands, ...quickActions];
  });

  readonly filteredCommands = computed<PaletteCommand[]>(() => {
    const q = this.query().trim().toLowerCase();
    const commands = this.allCommands();
    if (!q) {
      return commands;
    }

    const scored: Array<{ cmd: PaletteCommand; score: number }> = [];
    for (const cmd of commands) {
      const score = this.scoreCommand(cmd, q);
      if (score > 0) {
        scored.push({ cmd, score });
      }
    }
    scored.sort((a, b) => b.score - a.score);
    return scored.map((entry) => entry.cmd);
  });

  readonly activeOptionId = computed<string | null>(() => {
    const list = this.filteredCommands();
    if (list.length === 0) {
      return null;
    }
    const idx = Math.min(Math.max(0, this.activeIndex()), list.length - 1);
    return `cp-opt-${idx}`;
  });

  constructor() {
    effect(() => {
      if (this.isOpen()) {
        queueMicrotask(() => {
          this.searchInput()?.nativeElement.focus();
        });
      }
    });
  }

  open(): void {
    this.query.set('');
    this.activeIndex.set(0);
    this.isOpen.set(true);
  }

  close(): void {
    this.isOpen.set(false);
  }

  toggle(): void {
    if (this.isOpen()) {
      this.close();
    } else {
      this.open();
    }
  }

  onGlobalKeydown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      this.toggle();
      return;
    }

    if (!this.isOpen()) {
      return;
    }

    switch (event.key) {
      case 'Escape':
        event.preventDefault();
        this.close();
        break;
      case 'ArrowDown':
        event.preventDefault();
        this.moveSelection(1);
        break;
      case 'ArrowUp':
        event.preventDefault();
        this.moveSelection(-1);
        break;
      case 'Enter':
        event.preventDefault();
        this.executeHighlighted();
        break;
      default:
        break;
    }
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget) {
      this.close();
    }
  }

  onQueryInput(event: Event): void {
    const value = (event.target as HTMLInputElement).value;
    this.query.set(value);
    this.activeIndex.set(0);
  }

  setActiveIndex(index: number): void {
    this.activeIndex.set(index);
  }

  executeCommand(cmd: PaletteCommand): void {
    this.close();
    void cmd.run();
  }

  private moveSelection(delta: number): void {
    const count = this.filteredCommands().length;
    if (count === 0) {
      this.activeIndex.set(0);
      return;
    }
    const next = (this.activeIndex() + delta + count) % count;
    this.activeIndex.set(next);
    queueMicrotask(() => {
      const container = this.listContainer()?.nativeElement;
      const activeEl = container?.querySelector<HTMLElement>(`#cp-opt-${next}`);
      activeEl?.scrollIntoView({ block: 'nearest' });
    });
  }

  private executeHighlighted(): void {
    const list = this.filteredCommands();
    if (list.length === 0) {
      return;
    }
    const idx = Math.min(Math.max(0, this.activeIndex()), list.length - 1);
    this.executeCommand(list[idx]);
  }

  private scoreCommand(cmd: PaletteCommand, query: string): number {
    const label = cmd.label.toLowerCase();
    const subtitle = cmd.subtitle.toLowerCase();
    const category = cmd.category.toLowerCase();
    const keywords = cmd.keywords.join(' ').toLowerCase();

    if (label === query) return 1000;
    if (label.startsWith(query)) return 800;
    if (label.includes(query)) return 600;
    if (keywords.includes(query)) return 450;
    if (subtitle.includes(query) || category.includes(query)) return 300;

    const haystack = `${label} ${keywords} ${subtitle} ${category}`;
    return this.fuzzySubsequenceScore(haystack, query);
  }

  private fuzzySubsequenceScore(haystack: string, needle: string): number {
    let hIdx = 0;
    let consecutive = 0;
    let score = 0;

    for (let nIdx = 0; nIdx < needle.length; nIdx++) {
      const ch = needle[nIdx];
      if (ch === ' ') {
        continue;
      }
      const found = haystack.indexOf(ch, hIdx);
      if (found === -1) {
        return 0;
      }
      if (found === hIdx) {
        consecutive += 1;
        score += 15 + consecutive * 5;
      } else {
        consecutive = 0;
        score += 10;
      }
      hIdx = found + 1;
    }
    return score;
  }
}
