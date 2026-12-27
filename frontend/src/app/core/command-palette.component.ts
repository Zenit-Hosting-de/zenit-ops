import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  effect,
  inject,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZBadgeStatus, ZIcon, ZTheme, ZToast } from 'zenit-ui';
import { ApiService } from './api.service';
import { FavoritesService, normalizeFavoriteRoute } from './favorites.service';
import { GlobalSearchHit, UserFavorite } from './models';
import { NotificationsService } from './notifications.service';
import { SelfDevApiService } from './selfdev-api.service';
import { WorkstationStateService } from './stream.service';
import { extractError } from './utils/error.util';

export type PaletteCategory =
  | 'Favoriten'
  | 'Freigabe'
  | 'Zuletzt'
  | 'Suche'
  | 'Navigation'
  | 'Workspace'
  | 'Audit'
  | 'Provider'
  | 'Aktion';

export interface PaletteCommand {
  id: string;
  label: string;
  subtitle: string;
  category: PaletteCategory;
  icon: string;
  route?: string;
  keywords: string[];
  badge?: string;
  badgeStatus?: ZBadgeStatus;
  shortcut?: string;
  trackMru?: boolean;
  run: () => void | Promise<void>;
}

interface SpecialistAuditAction {
  id: 'security-auditor' | 'code-quality' | 'performance-analyst' | 'ui-ux-reviewer' | 'api-architect';
  label: string;
  subtitle: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  keywords: string[];
  prompt: string;
}

const MRU_STORAGE_KEY = 'zenit.palette.mru.v1';
const MAX_MRU_ITEMS = 6;
const LIVE_SEARCH_DEBOUNCE_MS = 180;
const THEME_CYCLE = ['dark', 'light', 'contrast', 'system'] as const;

const SPECIALIST_AUDIT_ACTIONS: readonly SpecialistAuditAction[] = [
  {
    id: 'security-auditor',
    label: 'Audit: Security-Auditor',
    subtitle: 'OWASP Top 10, Secrets, Auth/Session, SSRF & Injection prüfen',
    icon: 'shield',
    badge: 'AppSec',
    badgeStatus: 'danger',
    keywords: ['audit', 'security', 'sicherheit', 'owasp', 'secrets', 'subagent', 'spezialist'],
    prompt:
      'Führe eine vollständige Sicherheitsanalyse (OWASP Top 10, Secrets, Auth/Session, CORS/CSRF/SSRF, Path-Traversal & Injection) für diesen Workspace durch. Liefere priorisierte Findings (CRITICAL/HIGH/MEDIUM/LOW) mit Datei:Zeile und Fix-Vorschlag.',
  },
  {
    id: 'code-quality',
    label: 'Audit: Code-Qualität',
    subtitle: 'Komplexität, Duplikate, Architektur-Zyklen & Fehlerbehandlung prüfen',
    icon: 'verified',
    badge: 'Quality',
    badgeStatus: 'info',
    keywords: ['audit', 'code', 'quality', 'qualität', 'refactor', 'duplikate', 'subagent'],
    prompt:
      'Analysiere Code-Qualität, zyklomatische Komplexität, Duplikate/Clones, Architektur-Zyklen, Dead Code und Fehlerbehandlung in diesem Workspace. Liefere konkrete Refactoring-Prioritäten mit Datei:Zeile.',
  },
  {
    id: 'performance-analyst',
    label: 'Audit: Performance-Analyst',
    subtitle: 'Hotspots, Latenz, Memory & Bundle-Größe identifizieren',
    icon: 'speed',
    badge: 'Perf',
    badgeStatus: 'warning',
    keywords: ['audit', 'performance', 'latenz', 'memory', 'bundle', 'speed', 'subagent'],
    prompt:
      'Identifiziere Performance-Engpässe, N+1-Abfragen, unnötige Re-Renders, Speicher-Hotspots und Build-/Bundle-Bremsen. Liefere messbare Optimierungsvorschläge mit Datei:Zeile.',
  },
  {
    id: 'ui-ux-reviewer',
    label: 'Audit: UI/UX-Review',
    subtitle: 'Barrierefreiheit (A11y), Kontrast, Layout & Token-Konsistenz prüfen',
    icon: 'palette',
    badge: 'UI/UX',
    badgeStatus: 'success',
    keywords: ['audit', 'ui', 'ux', 'a11y', 'barrierefreiheit', 'design', 'subagent'],
    prompt:
      'Prüfe die Benutzeroberfläche auf Barrierefreiheit (A11y), Responsive-Verhalten, klare visuelle Hierarchie, Design-Token-Konsistenz und Bedienbarkeit. Nenne konkrete UI-Verbesserungen mit Datei:Zeile.',
  },
  {
    id: 'api-architect',
    label: 'Audit: API-Architekt',
    subtitle: 'Backend-Routen, Contract-Drift, Fehlercodes & Schema-Hygiene prüfen',
    icon: 'api',
    badge: 'API',
    badgeStatus: 'info',
    keywords: ['audit', 'api', 'contracts', 'drift', 'endpoints', 'schema', 'subagent'],
    prompt:
      'Prüfe alle Backend-Routen, Frontend-API-Aufrufe, Contract-Drift, Fehlercodes, Validierung und Rückwärtskompatibilität. Liefere konkrete Schnittstellen-Findings mit Datei:Zeile.',
  },
];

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
              aria-label="Befehle, Workspaces und Aktionen suchen"
              aria-expanded="true"
              aria-autocomplete="list"
              aria-controls="cp-command-list"
              [attr.aria-activedescendant]="activeOptionId()"
              [placeholder]="searchPlaceholder"
              [value]="query()"
              (input)="onQueryInput($event)"
            />
            <span class="cp-kbd mono-sm">{{ shortcutHint }}</span>
            <span class="cp-kbd mono-sm">ESC</span>
          </div>

          <div
            #listContainer
            id="cp-command-list"
            class="cp-list"
            role="listbox"
            aria-label="Verfügbare Befehle und Suchtreffer"
          >
            @if (filteredCommands().length === 0) {
              <div class="cp-empty">
                <z-icon name="search_off" size="md" />
                <p class="body-sm">Keine passenden Befehle oder Treffer für „{{ query() }}“ gefunden.</p>
              </div>
            } @else {
              @for (cmd of filteredCommands(); track cmd.id; let idx = $index) {
                @if (!query().trim() && cmd.category === 'Favoriten' && idx === 0) {
                  <div class="cp-section-label caption">★ Favoriten</div>
                }
                <div
                  class="cp-item"
                  [id]="'cp-opt-' + idx"
                  role="option"
                  tabindex="-1"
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
                    @if (cmd.shortcut) {
                      <kbd class="cp-kbd mono-sm">{{ cmd.shortcut }}</kbd>
                    }
                    <span class="cp-category mono-sm">{{ cmd.category }}</span>
                    @if (canFavorite(cmd)) {
                      <button
                        type="button"
                        class="cp-star-btn"
                        [class.cp-star-btn--active]="isFavorite(cmd)"
                        [disabled]="togglingFavoriteId() === cmd.id"
                        [attr.aria-label]="
                          isFavorite(cmd)
                            ? 'Aus Favoriten entfernen: ' + cmd.label
                            : 'Als Favorit merken: ' + cmd.label
                        "
                        [title]="isFavorite(cmd) ? 'Aus Favoriten entfernen' : 'Als Favorit merken'"
                        (click)="toggleFavorite($event, cmd)"
                      >
                        {{ isFavorite(cmd) ? '★' : '☆' }}
                      </button>
                    }
                  </span>
                </div>
                @if (
                  !query().trim() &&
                  cmd.category === 'Favoriten' &&
                  idx === favoriteSectionEndIndex()
                ) {
                  <div class="cp-section-divider" aria-hidden="true"></div>
                }
              }
            }
          </div>

          <footer class="cp-footer caption">
            <span class="cp-footer__hint">
              <span class="cp-kbd mono-sm">↑↓</span> Navigieren
              <span class="cp-kbd mono-sm">↵</span> Ausführen
              <span class="cp-kbd mono-sm">Esc</span> Schließen
            </span>
            <span class="mono-sm">
              @if (searchLoading()) {
                Live-Suche… ·
              } @else if (searchHits().length > 0) {
                {{ searchHits().length }} Live ·
              }
              {{ filteredCommands().length }} Treffer
            </span>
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
        max-width: calc(var(--space-9) * 7.2);
        display: grid;
        grid-template-rows: auto minmax(0, 1fr) auto;
        max-height: 74vh;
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
        gap: var(--space-2);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border-bottom: 2px solid var(--border);
        transition: border-color 120ms ease;
      }

      .cp-search:focus-within {
        border-bottom-color: var(--focus);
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
        background: transparent;
        color: var(--text);
        font-family: var(--font-body);
      }

      .cp-search__input:focus {
        outline: none;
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

      .cp-section-label {
        padding: var(--space-1) var(--space-3) 0;
        color: var(--text-subtle);
        font-weight: 600;
        letter-spacing: 0.02em;
      }

      .cp-section-divider {
        height: 1px;
        margin: var(--space-1) var(--space-2);
        background: var(--border);
      }

      .cp-star-btn {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: 24px;
        height: 24px;
        padding: 0;
        border: 1px solid transparent;
        border-radius: var(--radius-sm);
        background: transparent;
        color: var(--text-subtle);
        font-size: 14px;
        line-height: 1;
        cursor: pointer;
        transition: color 100ms ease, background-color 100ms ease, border-color 100ms ease;
      }

      .cp-star-btn:hover:not(:disabled) {
        background: var(--surface-raised);
        border-color: var(--border);
        color: var(--warning);
      }

      .cp-star-btn--active {
        color: var(--warning);
      }

      .cp-star-btn:disabled {
        opacity: 0.5;
        cursor: wait;
      }

      .cp-star-btn:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: 1px;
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
        font-family: var(--font-mono);
      }
    `,
  ],
})
export class CommandPaletteComponent {
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly favoritesService = inject(FavoritesService);
  private readonly selfDevApi = inject(SelfDevApiService);
  private readonly state = inject(WorkstationStateService);
  private readonly notifications = inject(NotificationsService);
  private readonly theme = inject(ZTheme);
  private readonly toast = inject(ZToast);
  private readonly destroyRef = inject(DestroyRef);

  private readonly searchInput = viewChild<ElementRef<HTMLInputElement>>('searchInput');
  private readonly listContainer = viewChild<ElementRef<HTMLDivElement>>('listContainer');

  readonly opened = output<void>();
  readonly openQuickLaunch = output<void>();
  readonly toggleSidebar = output<void>();

  readonly isMac =
    typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  readonly shortcutHint = this.isMac ? '⌘K' : 'Ctrl+K';
  readonly quickLaunchHint = this.isMac ? '⌘J' : 'Ctrl+J';
  readonly sidebarHint = this.isMac ? '⌘B' : 'Ctrl+B';
  readonly searchPlaceholder =
    'Befehl, Route, Workspace, Task, Pipeline, Symbol oder API-Route suchen…';

  readonly isOpen = signal<boolean>(false);
  readonly query = signal<string>('');
  readonly activeIndex = signal<number>(0);
  readonly searchLoading = signal<boolean>(false);
  readonly searchHits = signal<GlobalSearchHit[]>([]);
  readonly recentIds = signal<string[]>(this.readMruIds());
  readonly favorites = this.favoritesService.favorites.asReadonly();
  readonly togglingFavoriteId = signal<string>('');

  private searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  private searchSeq = 0;

  readonly allCommands = computed<PaletteCommand[]>(() => {
    const selectedWs = this.state.selectedWorkspace();
    const selectedWsId = selectedWs?.id ?? '';
    const notifyEnabled = this.notifications.enabled();
    const unreadCount = this.notifications.unreadCount();
    const currentScheme = this.theme.scheme();
    const activeProvider = this.state.activeProvider();

    const approvalCommands: PaletteCommand[] = this.state
      .activePipelineRuns()
      .filter((r) => r.status === 'AWAITING_APPROVAL' || r.status === 'BLOCKED')
      .map((run) => {
        const isApproval = run.status === 'AWAITING_APPROVAL';
        const req = run.pendingApproval;
        const label = isApproval
          ? req
            ? `Freigabe prüfen: ${req.fromLayer} → ${req.targetLayer}`
            : `Pipeline-Freigabe prüfen (${run.id})`
          : `Blockierte Pipeline beantworten (${run.blockedLayer || run.startLayer})`;
        const subtitle = isApproval
          ? req?.request || run.ticket
          : run.blockedReason || run.ticket;
        return {
          id: `approval-${run.id}`,
          label,
          subtitle,
          category: 'Freigabe',
          icon: isApproval ? 'pending_actions' : 'warning',
          keywords: ['freigabe', 'approval', 'blocked', 'pipeline', run.id, run.ticket],
          badge: isApproval ? 'Freigabe' : 'Blockiert',
          badgeStatus: 'warning',
          trackMru: false,
          run: () => void this.router.navigateByUrl('/pipelines'),
        };
      });

    const coreQuickActions: PaletteCommand[] = [
      {
        id: 'action-quick-launch',
        label: '+ Job / Pipeline starten',
        subtitle: 'Schnellstart-Modal für Pipelines, Agent-Prompts und Quick-Tasks öffnen',
        category: 'Aktion',
        icon: 'rocket_launch',
        keywords: ['job', 'pipeline', 'starten', 'prompt', 'task', 'quick', 'launch', 'neu'],
        shortcut: this.quickLaunchHint,
        badge: 'Neu',
        badgeStatus: 'info',
        run: () => this.openQuickLaunch.emit(),
      },
      {
        id: 'action-repo-chats-broadcast',
        label: 'Nachricht an alle Repo-Chats schreiben',
        subtitle: selectedWs
          ? `Multi-Repo-Composer für „${selectedWs.name}“ öffnen und direkt an alle ausgewählten Repos schreiben`
          : 'Multi-Repo-Composer öffnen und direkt an alle ausgewählten Repos schreiben',
        category: 'Aktion',
        icon: 'send',
        keywords: ['chat', 'chats', 'repo', 'repos', 'alle', 'broadcast', 'nachricht', 'schreiben', 'senden', 'multi-repo'],
        shortcut: 'g r',
        badge: 'Multi-Repo',
        badgeStatus: 'info',
        run: () => void this.router.navigate(['/chats'], { queryParams: { compose: '1' } }),
      },
      {
        id: 'action-toggle-sidebar',
        label: 'Sidebar umschalten',
        subtitle: 'Linke Navigationsleiste für mehr Platz (Kanban, Graph, Git Diff) ein-/ausblenden',
        category: 'Aktion',
        icon: 'menu_open',
        keywords: ['sidebar', 'navigation', 'layout', 'platz', 'collapse', 'ausblenden', 'einblenden'],
        shortcut: this.sidebarHint,
        run: () => this.toggleSidebar.emit(),
      },
      {
        id: 'action-cycle-theme',
        label: 'Design-Modus wechseln (Hell/Dunkel/Kontrast)',
        subtitle: `Aktuell: ${this.schemeLabel(currentScheme)} — wechselt zwischen Dunkel, Hell, Kontrast & System`,
        category: 'Aktion',
        icon: this.schemeIcon(currentScheme),
        keywords: ['theme', 'design', 'dark', 'light', 'hell', 'dunkel', 'kontrast', 'modus', 'farbe'],
        badge: this.schemeLabel(currentScheme),
        badgeStatus: 'neutral',
        run: () => {
          const idx = THEME_CYCLE.indexOf(currentScheme as (typeof THEME_CYCLE)[number]);
          const next = THEME_CYCLE[(idx + 1) % THEME_CYCLE.length];
          this.theme.setScheme(next);
          this.toast.show(`Design-Modus: ${this.schemeLabel(next)}`, { status: 'info' });
        },
      },
      {
        id: 'action-system-doctor',
        label: 'System-Doctor prüfen',
        subtitle: 'CLI-Provider, Git, Node, Daemon, Berechtigungen & Workspace-Gesundheit diagnostizieren',
        category: 'Aktion',
        icon: 'health_and_safety',
        keywords: ['doctor', 'diagnose', 'system', 'gesundheit', 'health', 'check', 'provider', 'prüfen'],
        shortcut: 'g d',
        run: async () => {
          try {
            const report = await this.api.getSystemDoctor();
            const pass = report.summary?.pass ?? 0;
            const warn = report.summary?.warn ?? 0;
            const fail = report.summary?.fail ?? 0;
            const total = pass + warn + fail || report.checks?.length || 0;
            const text = `${pass}/${total} Checks ok · ${warn} Warnungen · ${fail} Fehler`;
            if (fail > 0) {
              this.toast.error(text, {
                title: 'System-Doctor: Handlungsbedarf',
                actionLabel: 'Details',
                action: () => void this.router.navigateByUrl('/providers'),
                duration: 9000,
              });
            } else if (warn > 0) {
              this.toast.warning(text, {
                title: 'System-Doctor: Warnungen',
                actionLabel: 'Details',
                action: () => void this.router.navigateByUrl('/providers'),
              });
            } else {
              this.toast.success(text, {
                title: 'System-Doctor: Alles grün',
                actionLabel: 'Öffnen',
                action: () => void this.router.navigateByUrl('/providers'),
              });
            }
          } catch {
            void this.router.navigateByUrl('/providers');
          }
        },
      },
    ];

    const navCommands: PaletteCommand[] = [
      {
        id: 'nav-cockpit',
        label: 'Projekt-Cockpit (Start)',
        subtitle: 'Tages-Übersicht, Live Agent Brief, Spezialisten-Audits & Qualitäts-Gate',
        category: 'Navigation',
        icon: 'dashboard',
        route: '/cockpit',
        shortcut: 'g c',
        keywords: ['cockpit', 'start', 'home', 'dashboard', 'playbooks', 'übersicht', 'brief'],
        run: () => void this.router.navigateByUrl('/cockpit'),
      },
      {
        id: 'nav-repo-chats',
        label: 'Repo-Chats öffnen',
        subtitle: 'Persistente Chats pro Repository — Nachricht an alle oder einzelne Repos & Terminal-Fortsetzung',
        category: 'Navigation',
        icon: 'forum',
        route: '/chats',
        shortcut: 'g r',
        keywords: ['chat', 'chats', 'repo', 'repos', 'multi-repo', 'terminal', 'resume', 'nachricht', 'broadcast'],
        badge: 'Multi-Repo',
        badgeStatus: 'info',
        run: () => void this.router.navigateByUrl('/chats'),
      },
      {
        id: 'nav-mission-control',
        label: 'Mission Control',
        subtitle: 'Live-Steuerzentrale, Chat-Stream & Agenten-Status',
        category: 'Navigation',
        icon: 'hub',
        route: '/mission-control',
        shortcut: 'g m',
        keywords: ['mission', 'control', 'home', 'dashboard', 'chat', 'mc'],
        run: () => void this.router.navigateByUrl('/mission-control'),
      },
      {
        id: 'nav-agents',
        label: 'Subagent-Studio (Spezialisten & Runs)',
        subtitle: '12 kuratierte Spezialisten (Security, Code-Qualität, Performance, UI/UX, API), eigene Personas & Live-Runs',
        category: 'Navigation',
        icon: 'smart_toy',
        route: '/agents',
        shortcut: 'g a',
        keywords: ['agents', 'subagents', 'studio', 'spezialisten', 'security', 'audit', 'review', 'orchestrator', 'personas'],
        badge: 'Studio',
        badgeStatus: 'info',
        run: () => void this.router.navigateByUrl('/agents'),
      },
      {
        id: 'nav-pipelines',
        label: 'Pipelines & Ebenen',
        subtitle: 'Multi-Layer-Pipelines, Steuerer-Hub, Freigaben & Linked PRs',
        category: 'Navigation',
        icon: 'alt_route',
        route: '/pipelines',
        shortcut: 'g p',
        keywords: ['pipelines', 'ebenen', 'layers', 'workflow', 'pr', 'approval', 'steuerer'],
        run: () => void this.router.navigateByUrl('/pipelines'),
      },
      {
        id: 'nav-tasks',
        label: 'Task-Board & Sprint-Queue',
        subtitle: 'Persistentes Kanban-Board mit 1-Klick-Pipeline-Start',
        category: 'Navigation',
        icon: 'view_kanban',
        route: '/tasks',
        shortcut: 'g t',
        keywords: ['tasks', 'kanban', 'board', 'tickets', 'sprint', 'aufgaben'],
        run: () => void this.router.navigateByUrl('/tasks'),
      },
      {
        id: 'nav-automations',
        label: 'Automationen & Zeitpläne',
        subtitle: 'Periodischer Graph-Refresh, Qualitäts-Gate, Sicherheits-Handoffs & geplante KI-Checks',
        category: 'Navigation',
        icon: 'schedule',
        route: '/automations',
        keywords: ['automations', 'zeitplan', 'cron', 'schedule', 'hintergrund', 'daemon', 'automatisch'],
        run: () => void this.router.navigateByUrl('/automations'),
      },
      {
        id: 'nav-self-dev',
        label: 'Self-Improvement Studio',
        subtitle: 'Isolierter Dev-Stack (:3334/:4200), 6 Compiler-Gates, Autonomer Loop & Safe Self-Promote',
        category: 'Navigation',
        icon: 'auto_fix_high',
        route: '/self-dev',
        shortcut: 'g i',
        keywords: ['self', 'self-dev', 'self-improve', 'promote', 'verify', 'compiler', 'autoloop', 'zenit-ops'],
        badge: 'Self-Dev',
        badgeStatus: 'info',
        run: () => void this.router.navigateByUrl('/self-dev'),
      },
      {
        id: 'nav-graph',
        label: 'Graph & API-Map (Handoff & Setup)',
        subtitle: 'Code Knowledge Graph, Architektur-Analyse, 1-Klick AI-Repo-Setup & Context-Guard Handoffs',
        category: 'Navigation',
        icon: 'account_tree',
        route: '/graph',
        shortcut: 'g k',
        keywords: ['graph', 'graphify', 'knowledge', 'handoff', 'handout', 'context', 'optimize', 'setup', 'god nodes'],
        run: () => void this.router.navigateByUrl('/graph'),
      },
      {
        id: 'nav-graph-multi-project',
        label: 'Multi-Projekt-Graph (Workspace-Föderation)',
        subtitle: 'Übergreifende Architektur- und Abhängigkeitskarte über alle Workspaces & Layer',
        category: 'Navigation',
        icon: 'hub',
        keywords: ['graph', 'multi-project', 'federated', 'cross-repo', 'architektur', 'projekte', 'vernetzung'],
        badge: 'Graph',
        badgeStatus: 'info',
        run: () => void this.router.navigate(['/graph'], { queryParams: { tab: 'multi-project' } }),
      },
      {
        id: 'nav-graph-api',
        label: 'API-Verbindungen & Contract-Drift',
        subtitle: 'Frontend-Calls ↔ Backend-Routes abgleichen, gebrochene Endpoints & ungenutzte Routen erkennen',
        category: 'Navigation',
        icon: 'cable',
        keywords: ['graph', 'api', 'contracts', 'drift', 'verbindungen', 'endpoints', 'routes', 'map'],
        badge: 'API-Map',
        badgeStatus: 'info',
        run: () => void this.router.navigate(['/graph'], { queryParams: { tab: 'api' } }),
      },
      {
        id: 'nav-memory',
        label: 'Langzeit-Speicher & Blueprints',
        subtitle: 'ADRs, Projekt-Wissen, Auto-Extraktion & Projekt Export/Import',
        category: 'Navigation',
        icon: 'psychology',
        route: '/memory',
        keywords: ['memory', 'langzeit', 'speicher', 'adr', 'wissen', 'blueprint', 'export', 'import'],
        run: () => void this.router.navigateByUrl('/memory'),
      },
      {
        id: 'nav-code',
        label: 'Code-Suche, TODO-Radar & Snippets',
        subtitle: 'Cross-Repo-Volltextsuche, Dateivorschau & Entwickler-Prompts',
        category: 'Navigation',
        icon: 'code',
        route: '/code',
        keywords: ['code', 'suche', 'search', 'todo', 'fixme', 'snippets', 'explorer'],
        run: () => void this.router.navigateByUrl('/code'),
      },
      {
        id: 'nav-rules',
        label: 'Regeln & Policies',
        subtitle: 'Workspace-Guardrails, .agent/rules & Projekt-Gedächtnis',
        category: 'Navigation',
        icon: 'gavel',
        route: '/rules',
        keywords: ['regeln', 'rules', 'policies', 'guardrails', 'memory', 'sicherheit'],
        run: () => void this.router.navigateByUrl('/rules'),
      },
      {
        id: 'nav-env-setup',
        label: 'KI-Umgebung & Auto-MCP',
        subtitle: 'Automatische Stack-Erkennung (Angular, React, Go, Python), passende MCP-Server & Regeln',
        category: 'Navigation',
        icon: 'auto_awesome',
        route: '/env-setup',
        shortcut: 'g e',
        keywords: ['env', 'umgebung', 'architekt', 'mcp', 'angular', 'react', 'stack', 'init-ai', 'kontext', 'regeln'],
        run: () => void this.router.navigateByUrl('/env-setup'),
      },
      {
        id: 'nav-telemetry',
        label: 'Tokens & Kosten (Telemetrie)',
        subtitle: 'Token-Verbrauch, Tages-/Wochenbudgets & Systemmetriken',
        category: 'Navigation',
        icon: 'monitoring',
        route: '/telemetry',
        keywords: ['telemetry', 'telemetrie', 'auslastung', 'kosten', 'budget', 'tokens', 'cpu'],
        run: () => void this.router.navigateByUrl('/telemetry'),
      },
      {
        id: 'nav-git-client',
        label: 'Git Studio (Staging, Diff, Branches, Historie & Stash)',
        subtitle: 'Zentraler Git-Hub: Änderungen, Diff-Viewer, Commit/Amend, Historie, Branches, Merge/Rebase & Stash',
        category: 'Navigation',
        icon: 'commit',
        route: '/git-client',
        shortcut: 'g g',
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
        icon: 'merge_type',
        route: '/git-forge',
        keywords: ['github', 'gitlab', 'forge', 'enterprise', 'custom', 'instance', 'pr', 'mr', 'merge', 'issues', 'ci', 'actions', 'pipelines', 'clone'],
        run: () => void this.router.navigateByUrl('/git-forge'),
      },
      {
        id: 'nav-worktrees',
        label: 'Git Worktree-Sandboxes',
        subtitle: 'Isolierte Parallel-Arbeitsverzeichnisse für KI-Agenten, Live-Diff, Prune & sicherer Merge',
        category: 'Navigation',
        icon: 'fork_right',
        route: '/worktrees',
        keywords: ['worktree', 'worktrees', 'sandbox', 'git', 'branch', 'parallel', 'agent', 'merge'],
        run: () => void this.router.navigateByUrl('/worktrees'),
      },
      {
        id: 'nav-releases',
        label: 'Releases',
        subtitle: 'Release-Planung, Changelog & Checkliste',
        category: 'Navigation',
        icon: 'new_releases',
        route: '/releases',
        keywords: ['releases', 'tags', 'changelog', 'version', 'deploy'],
        run: () => void this.router.navigateByUrl('/releases'),
      },
      {
        id: 'nav-repos',
        label: 'Workspaces & Repos (Harness & Skripte)',
        subtitle: 'Lokale Workspaces, Multi-Repo-Status, .agent/-Harness, Diff-Review & Projekt-Skripte',
        category: 'Navigation',
        icon: 'folder_copy',
        route: '/repos',
        keywords: ['repos', 'workspaces', 'harness', 'scripts', 'git', 'diff'],
        run: () => void this.router.navigateByUrl('/repos'),
      },
      {
        id: 'nav-services',
        label: 'Services, Docker & .env Hygiene',
        subtitle: 'Lokale Dev-Server starten/überwachen, Live-Logs, Port-Radar, Docker Compose & .env-Prüfung',
        category: 'Navigation',
        icon: 'dns',
        route: '/services',
        shortcut: 'g s',
        keywords: ['services', 'devstack', 'server', 'docker', 'compose', 'env', 'secret', 'ports', 'logs'],
        run: () => void this.router.navigateByUrl('/services'),
      },
      {
        id: 'nav-api-studio',
        label: 'API-Studio & Endpoint-Tester',
        subtitle: 'Auto-Route-Erkennung (Go, Express, FastAPI, OpenAPI), Live-HTTP-Runner, Assertions & KI-Debug',
        category: 'Navigation',
        icon: 'api',
        route: '/api-studio',
        keywords: ['api', 'http', 'rest', 'endpoint', 'routes', 'postman', 'curl', 'assertions', 'openapi'],
        run: () => void this.router.navigateByUrl('/api-studio'),
      },
      {
        id: 'nav-browser',
        label: 'Browser & QA-Test-Agent',
        subtitle: 'Eingebauter Headless-Chromium (CDP), Live-DevTools, E2E-Tests & autonomer Browser-Test-Agent',
        category: 'Navigation',
        icon: 'travel_explore',
        route: '/browser',
        keywords: ['browser', 'chrome', 'cdp', 'e2e', 'qa', 'test', 'screenshot', 'dom', 'mcp', 'console'],
        run: () => void this.router.navigateByUrl('/browser'),
      },
      {
        id: 'nav-kubernetes',
        label: 'Kubernetes',
        subtitle: 'Cluster-Kontexte, Namespaces, Pods & Live-Logs',
        category: 'Navigation',
        icon: 'dns',
        route: '/kubernetes',
        keywords: ['kubernetes', 'k8s', 'pods', 'cluster', 'kubectl', 'logs'],
        run: () => void this.router.navigateByUrl('/kubernetes'),
      },
      {
        id: 'nav-ssh',
        label: 'SSH & Keys',
        subtitle: 'SSH-Hosts, Schlüsselverwaltung, Gruppen & Terminal',
        category: 'Navigation',
        icon: 'terminal',
        route: '/ssh',
        keywords: ['ssh', 'keys', 'terminal', 'server', 'hosts', 'shell'],
        run: () => void this.router.navigateByUrl('/ssh'),
      },
      {
        id: 'nav-providers',
        label: 'Provider & System-Doctor',
        subtitle: 'CLI-Provider, System-Doctor, Daemon-Autostart, Logs & Updates',
        category: 'Navigation',
        icon: 'tune',
        route: '/providers',
        shortcut: 'g d',
        keywords: ['provider', 'doctor', 'claude', 'codex', 'gemini', 'daemon', 'update', 'einstellungen', 'system'],
        run: () => void this.router.navigateByUrl('/providers'),
      },
      {
        id: 'nav-setup',
        label: 'Projekt-Assistent',
        subtitle: 'Workspace oder Multi-Repo-Solution anlegen',
        category: 'Navigation',
        icon: 'add_circle',
        route: '/setup',
        keywords: ['setup', 'wizard', 'projekt', 'assistent', 'neu', 'onboarding'],
        run: () => void this.router.navigateByUrl('/setup'),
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

    const providerCommands: PaletteCommand[] = this.state.providers().map((p) => {
      const displayName = p.name || p.id;
      const isActive = p.id === activeProvider;
      return {
        id: `provider-${p.id}`,
        label: `AI-Provider wechseln: ${displayName}`,
        subtitle: p.found
          ? `${p.binary}${p.version ? ' · ' + p.version : ''} — als aktiven Standard-Provider setzen`
          : `${p.binary} nicht im PATH gefunden`,
        category: 'Provider',
        icon: 'swap_horiz',
        keywords: ['provider', 'ai', 'ki', 'wechseln', 'switch', p.id, displayName, p.binary],
        badge: isActive ? 'Aktiv' : p.found ? 'Bereit' : 'Fehlt',
        badgeStatus: isActive ? 'success' : p.found ? 'neutral' : 'warning',
        run: async () => {
          await this.state.switchProvider(p.id);
          this.toast.show(`AI-Provider gewechselt: ${displayName}`, { status: 'info' });
        },
      };
    });

    const specialistCommands: PaletteCommand[] = selectedWs
      ? SPECIALIST_AUDIT_ACTIONS.map((spec) => ({
          id: `audit-${spec.id}`,
          label: `${spec.label} (${selectedWs.name})`,
          subtitle: spec.subtitle,
          category: 'Audit',
          icon: spec.icon,
          keywords: [...spec.keywords, selectedWs.name],
          badge: spec.badge,
          badgeStatus: spec.badgeStatus,
          run: async () => {
            try {
              await this.api.spawnSubagent(selectedWs.id, {
                subagent: spec.id,
                prompt: spec.prompt,
              });
              this.toast.success(`${spec.label} für „${selectedWs.name}“ gestartet`);
              void this.router.navigateByUrl('/agents');
            } catch (err: unknown) {
              this.toast.error(extractError(err, `${spec.label} konnte nicht gestartet werden.`));
            }
          },
        }))
      : [];

    const wsQuickActions: PaletteCommand[] = selectedWs
      ? [
          {
            id: 'action-services-start',
            label: `Services starten (${selectedWs.name})`,
            subtitle: 'Alle erkannten DevStack-Services für den aktiven Workspace starten',
            category: 'Aktion',
            icon: 'play_arrow',
            keywords: ['services', 'start', 'starten', 'devstack', 'server', 'dev', 'up'],
            run: async () => {
              try {
                const snap = await this.api.controlAllServices(selectedWs.id, 'start-all');
                this.toast.success(
                  `Services gestartet: ${snap.runningCount} aktiv (${selectedWs.name}).`,
                );
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Services konnten nicht gestartet werden.'));
              }
            },
          },
          {
            id: 'action-services-stop',
            label: `Services stoppen (${selectedWs.name})`,
            subtitle: 'Alle laufenden DevStack-Services für den aktiven Workspace stoppen',
            category: 'Aktion',
            icon: 'stop',
            keywords: ['services', 'stop', 'stoppen', 'devstack', 'server', 'down'],
            run: async () => {
              try {
                await this.api.controlAllServices(selectedWs.id, 'stop-all');
                this.toast.show(`Alle Services in „${selectedWs.name}“ gestoppt.`);
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Services konnten nicht gestoppt werden.'));
              }
            },
          },
          {
            id: 'action-stop-agent',
            label: `Aktiven Agent stoppen (${selectedWs.name})`,
            subtitle: 'Kill-Switch: laufenden Agenten-Prozess sofort abbrechen',
            category: 'Aktion',
            icon: 'cancel',
            keywords: ['agent', 'stop', 'stoppen', 'kill', 'abbrechen', 'cancel', 'job'],
            badge: selectedWs.runtime.status === 'RUNNING' ? 'Läuft' : undefined,
            badgeStatus: selectedWs.runtime.status === 'RUNNING' ? 'danger' : 'neutral',
            run: async () => {
              try {
                const res = await this.api.stopWorkspace(selectedWs.id, false);
                void this.state.refreshWorkspaces();
                if (res.stoppedActive) {
                  this.toast.show(`Aktiver Agent in „${selectedWs.name}“ gestoppt.`);
                } else {
                  this.toast.show(`Kein aktiver Agent in „${selectedWs.name}“ aktiv.`);
                }
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Agent konnte nicht gestoppt werden.'));
              }
            },
          },
          {
            id: 'action-quality-gate',
            label: `Quality Gate ausführen (${selectedWs.name})`,
            subtitle: 'Cross-Repo Tests & Builds für alle verknüpften Repositories starten',
            category: 'Aktion',
            icon: 'fact_check',
            keywords: ['quality', 'gate', 'tests', 'build', 'check', 'prüfen', 'ci'],
            run: async () => {
              this.toast.show(`Quality Gate für „${selectedWs.name}“ gestartet…`, { status: 'info' });
              try {
                const res = await this.api.runQualityChecks(selectedWs.id);
                if (res.report.passed) {
                  this.toast.success(
                    `Quality Gate bestanden: ${res.report.passedChecks}/${res.report.totalChecks} Checks.`,
                  );
                } else {
                  this.toast.error(
                    `Quality Gate: ${res.report.failedChecks} von ${res.report.totalChecks} Checks fehlgeschlagen.`,
                  );
                }
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Quality Gate fehlgeschlagen.'));
              }
            },
          },
          {
            id: 'action-create-handoff',
            label: `Handoff erstellen (${selectedWs.name})`,
            subtitle: 'Arbeitsstand in .agent/HANDOFF.md komprimieren für eine frische Session',
            category: 'Aktion',
            icon: 'compress',
            keywords: ['handoff', 'handout', 'kontext', 'komprimieren', 'context', 'guard', 'session'],
            run: async () => {
              try {
                const res = await this.api.createHandoff(selectedWs.id, { trigger: 'manual' });
                const saved = new Intl.NumberFormat('de-DE').format(
                  Math.round(res.handoff.savedTokensEstimate || 0),
                );
                this.toast.success(`Handoff gespeichert (~${saved} Tokens eingespart).`);
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Handoff konnte nicht erstellt werden.'));
              }
            },
          },
          {
            id: 'action-self-dev-verify',
            label: 'Self-Verify (6 Compiler-Gates) starten',
            subtitle: `CSS-Audit, ngc, Angular-Build+Embed, go vet, go test -race & Binary-Build für „${selectedWs.name}“ starten`,
            category: 'Aktion',
            icon: 'verified',
            keywords: ['self', 'self-dev', 'self-verify', 'verify', 'compiler', 'gates', 'ci', 'race', 'build', 'zenit-ops'],
            badge: '6 Gates',
            badgeStatus: 'info',
            run: async () => {
              try {
                await this.selfDevApi.startVerify(selectedWs.id, { withBrowser: false });
                this.toast.info(`Self-Verify (6 Compiler-Gates) für „${selectedWs.name}“ gestartet.`);
                void this.router.navigateByUrl('/self-dev');
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Self-Verify konnte nicht gestartet werden.'));
              }
            },
          },
          {
            id: 'action-self-dev-stack-start',
            label: 'Self-Dev-Stack (:3334 + :4200) starten',
            subtitle: `Isoliertes Go-Backend (:3334) & Angular Live-Reload (:4200) für „${selectedWs.name}“ starten`,
            category: 'Aktion',
            icon: 'play_circle',
            keywords: ['self', 'self-dev', 'devstack', 'dev-stack', '3334', '4200', 'starten', 'isoliert', 'zenit-ops'],
            badge: ':3334/:4200',
            badgeStatus: 'info',
            run: async () => {
              try {
                const res = await this.selfDevApi.startDevStack(selectedWs.id);
                const started = res.started ?? [];
                this.toast.success(
                  started.length > 0
                    ? `Self-Dev-Stack gestartet: ${started.join(', ')}`
                    : 'Self-Dev-Stack (:3334 + :4200) läuft bereits.',
                );
                void this.router.navigateByUrl('/self-dev');
              } catch (err: unknown) {
                this.toast.error(extractError(err, 'Self-Dev-Stack konnte nicht gestartet werden.'));
              }
            },
          },
        ]
      : [];

    const quickActions: PaletteCommand[] = [
      ...coreQuickActions,
      ...wsQuickActions,
      {
        id: 'action-open-notifications',
        label: 'Benachrichtigungs-Center öffnen',
        subtitle: 'Alle In-App Meldungen für Pipelines, Agenten, Services & Budgets anzeigen',
        category: 'Aktion',
        icon: 'notifications',
        keywords: ['benachrichtigungen', 'notifications', 'inbox', 'meldungen', 'glocke', 'alerts'],
        badge: unreadCount > 0 ? `${unreadCount} neu` : undefined,
        badgeStatus: unreadCount > 0 ? 'info' : 'neutral',
        run: () => this.notifications.openDrawer(),
      },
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
        label: 'Browser-Push umschalten',
        subtitle: notifyEnabled
          ? 'Desktop Browser-Benachrichtigungen deaktivieren'
          : 'Desktop Browser-Benachrichtigungen zusätzlich aktivieren',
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

    return [
      ...approvalCommands,
      ...quickActions,
      ...specialistCommands,
      ...navCommands,
      ...workspaceCommands,
      ...providerCommands,
    ];
  });

  readonly liveSearchCommands = computed<PaletteCommand[]>(() =>
    this.searchHits().map((hit, i) => ({
      id: `live-hit-${hit.kind}-${hit.id || i}`,
      label: hit.title,
      subtitle:
        hit.subtitle ||
        hit.snippet ||
        [hit.workspaceName, hit.route].filter(Boolean).join(' · ') ||
        hit.kind,
      category: 'Suche',
      icon: this.searchHitIcon(hit),
      keywords: [hit.title, hit.subtitle ?? '', hit.kind, hit.workspaceName ?? ''],
      badge: hit.badge || this.searchKindLabel(hit.kind),
      badgeStatus: this.searchKindBadgeStatus(hit.kind),
      trackMru: false,
      run: () => {
        if (hit.workspaceId && hit.workspaceId !== this.state.selectedWorkspaceIdResolved()) {
          if (this.state.workspaces().some((w) => w.id === hit.workspaceId)) {
            this.state.selectWorkspace(hit.workspaceId, false);
          }
        }
        const route = hit.route || '/cockpit';
        const queryParams = hit.queryParams ? { ...hit.queryParams } : undefined;
        if (queryParams) {
          void this.router.navigate([route], { queryParams });
        } else {
          void this.router.navigateByUrl(route);
        }
        void this.api
          .recordRecent({
            kind: hit.kind,
            label: hit.title,
            subtitle: hit.subtitle,
            route,
            workspaceId: hit.workspaceId,
            refId: hit.id,
            icon: this.searchHitIcon(hit),
          })
          .catch(() => {
            // best-effort recent tracking
          });
      },
    })),
  );

  readonly filteredCommands = computed<PaletteCommand[]>(() => {
    const q = this.query().trim().toLowerCase();
    const commands = this.allCommands();

    if (!q) {
      const mruOrder = this.recentIds();
      const byId = new Map(commands.map((c) => [c.id, c]));
      const byRoute = new Map<string, PaletteCommand>();
      for (const c of commands) {
        if (c.route) {
          const norm = normalizeFavoriteRoute(c.route);
          if (norm && !byRoute.has(norm)) {
            byRoute.set(norm, c);
          }
        }
      }
      const seen = new Set<string>();

      const favoriteItems: PaletteCommand[] = [];
      for (const fav of this.favorites()) {
        const refId = (fav.refId || '').trim();
        const favRoute = normalizeFavoriteRoute(fav.route);
        const found =
          (refId ? byId.get(refId) : undefined) ??
          (fav.kind === 'route' && favRoute ? byRoute.get(favRoute) : undefined);
        if (found && !seen.has(found.id)) {
          seen.add(found.id);
          favoriteItems.push({
            ...found,
            category: 'Favoriten',
          });
        } else if (!found && fav.route) {
          const syntheticId = `fav-${fav.id}`;
          if (!seen.has(syntheticId)) {
            seen.add(syntheticId);
            const route = fav.route;
            favoriteItems.push({
              id: syntheticId,
              label: fav.label,
              subtitle: fav.subtitle || route,
              category: 'Favoriten',
              icon: fav.icon || 'star',
              route,
              keywords: ['favorit', fav.label, fav.subtitle ?? '', route],
              trackMru: false,
              run: () => void this.router.navigateByUrl(route),
            });
          }
        }
      }

      const urgent = commands.filter((c) => c.category === 'Freigabe' && !seen.has(c.id));
      for (const item of urgent) {
        seen.add(item.id);
      }

      const mruItems: PaletteCommand[] = [];
      for (const id of mruOrder) {
        if (seen.has(id)) continue;
        const found = byId.get(id);
        if (found) {
          seen.add(id);
          mruItems.push({
            ...found,
            category: 'Zuletzt',
          });
        }
      }
      const rest = commands.filter((c) => !seen.has(c.id));
      return [...favoriteItems, ...urgent, ...mruItems, ...rest];
    }

    const scored: Array<{ cmd: PaletteCommand; score: number }> = [];
    for (const cmd of commands) {
      const score = this.scoreCommand(cmd, q);
      if (score > 0) {
        scored.push({ cmd, score });
      }
    }
    scored.sort((a, b) => b.score - a.score);
    const localMatches = scored.map((entry) => entry.cmd);
    const liveMatches = this.liveSearchCommands();
    return [...localMatches, ...liveMatches];
  });

  readonly favoriteSectionEndIndex = computed<number>(() => {
    const list = this.filteredCommands();
    let lastIdx = -1;
    for (let i = 0; i < list.length; i++) {
      if (list[i].category === 'Favoriten') {
        lastIdx = i;
      } else {
        break;
      }
    }
    return lastIdx >= 0 && lastIdx < list.length - 1 ? lastIdx : -1;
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

    this.destroyRef.onDestroy(() => {
      this.clearSearchDebounce();
    });
  }

  open(): void {
    this.opened.emit();
    this.query.set('');
    this.activeIndex.set(0);
    this.searchHits.set([]);
    this.searchLoading.set(false);
    this.clearSearchDebounce();
    this.isOpen.set(true);
    void this.favoritesService.load();
  }

  close(): void {
    this.clearSearchDebounce();
    this.searchSeq += 1;
    this.searchLoading.set(false);
    this.searchHits.set([]);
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
    this.scheduleLiveSearch(value);
  }

  setActiveIndex(index: number): void {
    this.activeIndex.set(index);
  }

  executeCommand(cmd: PaletteCommand): void {
    if (cmd.trackMru !== false) {
      this.recordMru(cmd.id);
    }
    this.close();
    void cmd.run();
  }

  canFavorite(cmd: PaletteCommand): boolean {
    return cmd.category !== 'Freigabe' && cmd.category !== 'Suche';
  }

  isFavorite(cmd: PaletteCommand): boolean {
    return Boolean(this.findFavoriteForCommand(cmd));
  }

  async toggleFavorite(event: MouseEvent, cmd: PaletteCommand): Promise<void> {
    event.stopPropagation();
    event.preventDefault();
    if (!this.canFavorite(cmd) || this.togglingFavoriteId()) return;

    const existing = this.findFavoriteForCommand(cmd);
    this.togglingFavoriteId.set(cmd.id);
    try {
      if (existing) {
        const removed = await this.favoritesService.remove(existing.id);
        if (removed) {
          this.toast.show(`Aus Favoriten entfernt: ${cmd.label}`);
        } else {
          this.toast.error('Favorit konnte nicht entfernt werden.');
        }
      } else {
        const kind = this.favoriteKindForCommand(cmd);
        const created = await this.favoritesService.add({
          kind,
          refId: cmd.id,
          label: cmd.label,
          subtitle: cmd.subtitle,
          route: cmd.route,
          icon: cmd.icon,
          workspaceId:
            kind === 'route'
              ? undefined
              : this.state.selectedWorkspaceIdResolved() || undefined,
        });
        if (created) {
          this.toast.success(`Als Favorit gespeichert: ${cmd.label}`);
        } else {
          this.toast.error('Favorit konnte nicht gespeichert werden.');
        }
      }
    } finally {
      this.togglingFavoriteId.set('');
    }
  }

  private findFavoriteForCommand(cmd: PaletteCommand): UserFavorite | undefined {
    const cmdRoute = cmd.route ? normalizeFavoriteRoute(cmd.route) : '';
    return this.favorites().find(
      (f) =>
        f.refId === cmd.id ||
        `fav-${f.id}` === cmd.id ||
        (Boolean(cmdRoute) &&
          f.kind === 'route' &&
          normalizeFavoriteRoute(f.route) === cmdRoute),
    );
  }

  private favoriteKindForCommand(cmd: PaletteCommand): UserFavorite['kind'] {
    if (cmd.id.startsWith('ws-')) return 'workspace';
    if (cmd.id.startsWith('audit-')) return 'agent';
    return 'route';
  }

  private scheduleLiveSearch(rawQuery: string): void {
    this.clearSearchDebounce();
    const q = rawQuery.trim();
    if (q.length < 2) {
      this.searchSeq += 1;
      this.searchLoading.set(false);
      this.searchHits.set([]);
      return;
    }

    const seq = ++this.searchSeq;
    this.searchLoading.set(true);
    this.searchDebounceTimer = setTimeout(() => {
      this.searchDebounceTimer = null;
      const wsId = this.state.selectedWorkspaceIdResolved() || undefined;
      void this.api
        .globalSearch(q, wsId, 12)
        .then((res) => {
          if (seq !== this.searchSeq || !this.isOpen()) return;
          const items = Array.isArray(res?.hits)
            ? res.hits
            : Array.isArray(res?.results)
              ? res.results
              : [];
          this.searchHits.set(items);
          this.searchLoading.set(false);
        })
        .catch(() => {
          if (seq !== this.searchSeq) return;
          this.searchHits.set([]);
          this.searchLoading.set(false);
        });
    }, LIVE_SEARCH_DEBOUNCE_MS);
  }

  private clearSearchDebounce(): void {
    if (this.searchDebounceTimer) {
      clearTimeout(this.searchDebounceTimer);
      this.searchDebounceTimer = null;
    }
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

  private searchHitIcon(hit: GlobalSearchHit): string {
    if (hit.icon) return hit.icon;
    switch (hit.kind) {
      case 'workspace':
        return 'folder_open';
      case 'task':
        return 'view_kanban';
      case 'pipeline':
        return 'alt_route';
      case 'subagent':
        return 'smart_toy';
      case 'symbol':
      case 'file':
        return 'code';
      case 'route':
        return 'api';
      case 'template':
        return 'bookmark';
      case 'memory':
        return 'psychology';
      case 'service':
        return 'dns';
      default:
        return 'search';
    }
  }

  private searchKindLabel(kind: string): string {
    switch (kind) {
      case 'workspace':
        return 'Workspace';
      case 'task':
        return 'Task';
      case 'pipeline':
        return 'Pipeline';
      case 'subagent':
        return 'Subagent';
      case 'symbol':
        return 'Symbol';
      case 'file':
        return 'Datei';
      case 'route':
        return 'API-Route';
      case 'template':
        return 'Vorlage';
      case 'memory':
        return 'Speicher';
      case 'service':
        return 'Service';
      default:
        return 'Treffer';
    }
  }

  private searchKindBadgeStatus(kind: string): ZBadgeStatus {
    switch (kind) {
      case 'pipeline':
      case 'route':
        return 'info';
      case 'workspace':
      case 'subagent':
        return 'success';
      case 'task':
        return 'warning';
      default:
        return 'neutral';
    }
  }

  private schemeLabel(scheme: string): string {
    switch (scheme) {
      case 'light':
        return 'Hell';
      case 'contrast':
        return 'Kontrast';
      case 'system':
        return 'System';
      default:
        return 'Dunkel';
    }
  }

  private schemeIcon(scheme: string): string {
    switch (scheme) {
      case 'light':
        return 'light_mode';
      case 'contrast':
        return 'contrast';
      case 'system':
        return 'brightness_auto';
      default:
        return 'dark_mode';
    }
  }

  private recordMru(id: string): void {
    const next = [id, ...this.recentIds().filter((x) => x !== id)].slice(0, MAX_MRU_ITEMS);
    this.recentIds.set(next);
    try {
      localStorage.setItem(MRU_STORAGE_KEY, JSON.stringify(next));
    } catch {
      // ignore storage errors
    }
  }

  private readMruIds(): string[] {
    try {
      const raw = localStorage.getItem(MRU_STORAGE_KEY);
      if (!raw) return [];
      const parsed = JSON.parse(raw) as unknown;
      if (!Array.isArray(parsed)) return [];
      return parsed.filter((x): x is string => typeof x === 'string').slice(0, MAX_MRU_ITEMS);
    } catch {
      return [];
    }
  }
}
