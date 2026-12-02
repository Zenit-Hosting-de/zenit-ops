import {
  ChangeDetectionStrategy,
  Component,
  HostListener,
  inject,
  output,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { ZBadge, ZButton, ZIcon } from 'zenit-ui';

interface ShortcutEntry {
  keys: string[];
  label: string;
  description: string;
  route?: string;
  icon: string;
}

const NAVIGATION_ROUTES: Readonly<Record<string, string>> = {
  '1': '/cockpit',
  '2': '/mission-control',
  '3': '/agents',
  '4': '/pipelines',
  '5': '/tasks',
  '6': '/graph',
  '7': '/git-client',
  '8': '/git-forge',
  '9': '/services',
  '0': '/worktrees',
};

@Component({
  selector: 'app-shortcuts-modal',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (isOpen()) {
      <div
        class="sm-backdrop"
        role="presentation"
        (click)="onBackdropClick($event)"
      >
        <div
          class="sm-dialog"
          role="dialog"
          aria-modal="true"
          aria-labelledby="sm-dialog-title"
          (click)="$event.stopPropagation()"
        >
          <header class="sm-header">
            <div class="sm-header__lead">
              <span class="sm-header__icon">
                <z-icon name="keyboard" size="md" />
              </span>
              <div class="sm-header__titles">
                <h2 id="sm-dialog-title" class="title-sm sm-title">Tastenkürzel &amp; Schnellnavigation</h2>
                <p class="caption sm-subtitle">Globale Shortcuts für Zenit Ops — überall außerhalb von Eingabefeldern aktiv.</p>
              </div>
            </div>
            <button
              zBtn="ghost"
              size="sm"
              type="button"
              aria-label="Tastenkürzel schließen"
              (click)="close()"
            >
              <z-icon name="close" size="sm" />
            </button>
          </header>

          <div class="sm-body">
            <section class="sm-section" aria-label="Allgemeine Steuerung">
              <div class="sm-section__head">
                <span class="caption sm-section__title">Allgemein &amp; Overlays</span>
                <z-badge status="neutral">{{ generalShortcuts.length }}</z-badge>
              </div>
              <div class="sm-list">
                @for (item of generalShortcuts; track item.label) {
                  <div class="sm-row">
                    <div class="sm-row__lead">
                      <span class="sm-row__icon">
                        <z-icon [name]="item.icon" size="sm" />
                      </span>
                      <div class="sm-row__text">
                        <span class="body-sm sm-row__label">{{ item.label }}</span>
                        <span class="caption sm-row__desc">{{ item.description }}</span>
                      </div>
                    </div>
                    <div class="sm-keys">
                      @for (key of item.keys; track key) {
                        <kbd class="sm-kbd mono-sm">{{ key }}</kbd>
                      }
                    </div>
                  </div>
                }
              </div>
            </section>

            <section class="sm-section" aria-label="Direkte Bereichs-Navigation">
              <div class="sm-section__head">
                <span class="caption sm-section__title">Direkt-Navigation (Alt+1 bis Alt+0)</span>
                <z-badge status="info">{{ navigationShortcuts.length }} Bereiche</z-badge>
              </div>
              <div class="sm-list">
                @for (item of navigationShortcuts; track item.label) {
                  <button
                    type="button"
                    class="sm-row sm-row--interactive"
                    (click)="navigateTo(item.route!)"
                  >
                    <div class="sm-row__lead">
                      <span class="sm-row__icon">
                        <z-icon [name]="item.icon" size="sm" />
                      </span>
                      <div class="sm-row__text">
                        <span class="body-sm sm-row__label">{{ item.label }}</span>
                        <span class="caption sm-row__desc">{{ item.description }}</span>
                      </div>
                    </div>
                    <div class="sm-keys">
                      @for (key of item.keys; track key) {
                        <kbd class="sm-kbd mono-sm">{{ key }}</kbd>
                      }
                    </div>
                  </button>
                }
              </div>
            </section>
          </div>

          <footer class="sm-footer caption">
            <span class="sm-footer__hint">
              <kbd class="sm-kbd mono-sm">Shift</kbd>
              <span>+</span>
              <kbd class="sm-kbd mono-sm">?</kbd>
              <span>Übersicht umschalten</span>
              <kbd class="sm-kbd mono-sm">Esc</kbd>
              <span>Schließen</span>
            </span>
            <span class="mono-sm">Zenit Ops Shortcuts</span>
          </footer>
        </div>
      </div>
    }
  `,
  styles: [
    `
      .sm-backdrop {
        position: fixed;
        inset: 0;
        z-index: var(--z-overlay);
        display: flex;
        align-items: flex-start;
        justify-content: center;
        padding: var(--space-8) var(--space-4) var(--space-4);
        background: var(--scrim);
      }

      .sm-dialog {
        width: 100%;
        max-width: calc(var(--space-9) * 6.5);
        display: grid;
        grid-template-rows: auto minmax(0, 1fr) auto;
        max-height: 78vh;
        background: var(--surface);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-overlay);
        color: var(--text);
        overflow: hidden;
      }

      .sm-header {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        padding: var(--space-3) var(--space-4);
        background: var(--surface-raised);
        border-bottom: 1px solid var(--border);
      }

      .sm-header__lead {
        display: flex;
        align-items: center;
        gap: var(--space-3);
        min-width: 0;
      }

      .sm-header__icon {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: var(--control-md);
        height: var(--control-md);
        border-radius: var(--radius-sm);
        background: var(--accent-subtle);
        color: var(--accent-text);
        flex-shrink: 0;
      }

      .sm-header__titles {
        display: grid;
        gap: var(--space-1);
        min-width: 0;
      }

      .sm-title {
        margin: 0;
        color: var(--text);
      }

      .sm-subtitle {
        margin: 0;
        color: var(--text-muted);
      }

      .sm-body {
        overflow-y: auto;
        padding: var(--space-4);
        display: grid;
        gap: var(--space-4);
        align-content: start;
      }

      .sm-section {
        display: grid;
        gap: var(--space-2);
      }

      .sm-section__head {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-2);
      }

      .sm-section__title {
        font-weight: 600;
        text-transform: uppercase;
        letter-spacing: 0.04em;
        color: var(--text-subtle);
      }

      .sm-list {
        display: grid;
        gap: var(--space-1);
      }

      .sm-row {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: var(--space-3);
        width: 100%;
        padding: var(--space-2) var(--space-3);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        background: var(--surface-raised);
        color: var(--text);
        text-align: left;
      }

      .sm-row--interactive {
        cursor: pointer;
        transition: background-color 100ms ease, border-color 100ms ease;
      }

      .sm-row--interactive:hover {
        background: var(--surface-hover);
        border-color: var(--border-control);
      }

      .sm-row--interactive:focus-visible {
        outline: 2px solid var(--focus);
        outline-offset: -2px;
      }

      .sm-row__lead {
        display: flex;
        align-items: center;
        gap: var(--space-3);
        min-width: 0;
      }

      .sm-row__icon {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        width: var(--control-sm);
        height: var(--control-sm);
        border-radius: var(--radius-sm);
        background: var(--surface);
        border: 1px solid var(--border);
        color: var(--text-muted);
        flex-shrink: 0;
      }

      .sm-row__text {
        display: grid;
        min-width: 0;
      }

      .sm-row__label {
        font-weight: 500;
        color: var(--text);
      }

      .sm-row__desc {
        color: var(--text-muted);
      }

      .sm-keys {
        display: inline-flex;
        align-items: center;
        gap: var(--space-1);
        flex-shrink: 0;
      }

      .sm-kbd {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        padding: 0 var(--space-2);
        min-height: var(--space-4);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-sm);
        background: var(--surface);
        color: var(--text);
        font-family: var(--font-mono);
      }

      .sm-footer {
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

      .sm-footer__hint {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        gap: var(--space-2);
      }
    `,
  ],
})
export class ShortcutsModalComponent {
  private readonly router = inject(Router);

  readonly opened = output<void>();
  readonly isOpen = signal<boolean>(false);

  readonly generalShortcuts: readonly ShortcutEntry[] = [
    {
      keys: ['Ctrl', 'K'],
      label: 'Befehlspalette öffnen',
      description: 'Routen, Workspaces und Schnellaktionen per Suche ausführen (macOS: ⌘K)',
      icon: 'search',
    },
    {
      keys: ['Shift', '?'],
      label: 'Tastenkürzel-Übersicht',
      description: 'Dieses Shortcut-Overlay ein- oder ausblenden',
      icon: 'help',
    },
    {
      keys: ['Esc'],
      label: 'Overlay schließen',
      description: 'Aktives Modal, Befehlspalette oder Benachrichtigungs-Drawer schließen',
      icon: 'close',
    },
  ];

  readonly navigationShortcuts: readonly ShortcutEntry[] = [
    {
      keys: ['Alt', '1'],
      label: 'Projekt-Cockpit',
      description: 'Startseite, Live Agent Brief, Spezialisten & AI-Readiness (/cockpit)',
      route: '/cockpit',
      icon: 'dashboard',
    },
    {
      keys: ['Alt', '2'],
      label: 'Mission Control',
      description: 'Live-Comms-Stream, Master-Chat & Job-Historie (/mission-control)',
      route: '/mission-control',
      icon: 'hub',
    },
    {
      keys: ['Alt', '3'],
      label: 'Subagent-Studio',
      description: 'Spezialisten-Katalog, eigene Personas & Live-Subagent-Runs (/agents)',
      route: '/agents',
      icon: 'smart_toy',
    },
    {
      keys: ['Alt', '4'],
      label: 'Pipelines & Ebenen',
      description: 'Multi-Agent-Workflows, Presets & Cross-Repo-PRs (/pipelines)',
      route: '/pipelines',
      icon: 'alt_route',
    },
    {
      keys: ['Alt', '5'],
      label: 'Task-Board',
      description: 'Kanban-Board, Sprint-Queue & 1-Klick-Start (/tasks)',
      route: '/tasks',
      icon: 'view_kanban',
    },
    {
      keys: ['Alt', '6'],
      label: 'Graph & API-Map',
      description: 'Code Knowledge Graph, Multi-Projekt-Graph & API-Verbindungen (/graph)',
      route: '/graph',
      icon: 'account_tree',
    },
    {
      keys: ['Alt', '7'],
      label: 'Git Studio',
      description: 'Staging, Diff-Viewer, Branches, Historie, Merge & Stash (/git-client)',
      route: '/git-client',
      icon: 'commit',
    },
    {
      keys: ['Alt', '8'],
      label: 'GitHub & GitLab',
      description: 'PRs/MRs, Issues, CI/CD-Läufe & Remote-Repositories (/git-forge)',
      route: '/git-forge',
      icon: 'merge_type',
    },
    {
      keys: ['Alt', '9'],
      label: 'Services, Docker & .env',
      description: 'Lokale Dev-Server, Port-Radar, Docker Compose & Secret-Hygiene (/services)',
      route: '/services',
      icon: 'deployed_code',
    },
    {
      keys: ['Alt', '0'],
      label: 'Git Worktrees',
      description: 'Isolierte Parallel-Sandboxes für Agenten, Diff & sicherer Merge (/worktrees)',
      route: '/worktrees',
      icon: 'fork_right',
    },
  ];

  open(): void {
    this.opened.emit();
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

  navigateTo(route: string): void {
    this.close();
    void this.router.navigateByUrl(route);
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget) {
      this.close();
    }
  }

  @HostListener('window:keydown', ['$event'])
  onWindowKeydown(event: KeyboardEvent): void {
    if (event.key === 'Escape' && this.isOpen()) {
      event.preventDefault();
      this.close();
      return;
    }

    if (this.isEditableTarget(event.target)) {
      return;
    }

    if (event.key === '?' && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      this.toggle();
      return;
    }

    if (event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
      const digit = this.extractShortcutDigit(event);
      const targetRoute = digit ? NAVIGATION_ROUTES[digit] : undefined;
      if (targetRoute) {
        event.preventDefault();
        this.navigateTo(targetRoute);
      }
    }
  }

  private isEditableTarget(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
      return false;
    }
    const tag = target.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') {
      return true;
    }
    return target.isContentEditable || target.closest('[contenteditable="true"]') !== null;
  }

  private extractShortcutDigit(event: KeyboardEvent): string | null {
    if (event.key >= '0' && event.key <= '9') {
      return event.key;
    }
    if (event.code.startsWith('Digit') && event.code.length === 6) {
      const ch = event.code.charAt(5);
      if (ch >= '0' && ch <= '9') {
        return ch;
      }
    }
    return null;
  }
}
