import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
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

const CHORD_TIMEOUT_MS = 900;

const GO_CHORD_ROUTES: Readonly<Record<string, string>> = {
  c: '/cockpit',
  r: '/chats',
  m: '/mission-control',
  p: '/pipelines',
  a: '/agents',
  t: '/tasks',
  i: '/self-dev',
  g: '/git-client',
  k: '/graph',
  s: '/services',
  e: '/env-setup',
  d: '/providers',
};

@Component({
  selector: 'app-shortcuts-modal',
  standalone: true,
  imports: [ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (chordPending()) {
      <div class="sm-chord-pill caption" role="status" aria-live="polite">
        <kbd class="sm-kbd mono-sm">g</kbd>
        <span>Gehe zu…</span>
        <span class="mono-sm z-subtle">c · r · m · p · a · t · i · g · k · s · e · d</span>
      </div>
    }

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
                <p class="caption sm-subtitle">
                  Konfliktfreie globale Shortcuts für macOS &amp; Linux (DE/EN-Tastaturen) — ohne Browser-Kollisionen.
                </p>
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
                <span class="caption sm-section__title">Allgemein, Overlays &amp; Editoren</span>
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

            <section class="sm-section" aria-label="Schnellnavigation mit g-Chords">
              <div class="sm-section__head">
                <span class="caption sm-section__title">Schnellnavigation (g + Taste)</span>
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
                      @for (key of item.keys; track key; let isLast = $last) {
                        <kbd class="sm-kbd mono-sm">{{ key }}</kbd>
                        @if (!isLast) {
                          <span class="caption z-subtle">dann</span>
                        }
                      }
                    </div>
                  </button>
                }
              </div>
            </section>
          </div>

          <footer class="sm-footer caption">
            <span class="sm-footer__hint">
              <kbd class="sm-kbd mono-sm">?</kbd>
              <span>Übersicht umschalten</span>
              <kbd class="sm-kbd mono-sm">g</kbd>
              <span>+ Taste für Navigation</span>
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
      .sm-chord-pill {
        position: fixed;
        left: var(--space-4);
        bottom: var(--space-4);
        z-index: var(--z-overlay);
        display: inline-flex;
        align-items: center;
        gap: var(--space-2);
        padding: var(--space-2) var(--space-3);
        background: var(--surface-raised);
        border: 1px solid var(--border-control);
        border-radius: var(--radius-md);
        box-shadow: var(--shadow-overlay);
        color: var(--text);
      }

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
        max-width: calc(var(--space-9) * 6.8);
        display: grid;
        grid-template-rows: auto minmax(0, 1fr) auto;
        max-height: 80vh;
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
  private readonly destroyRef = inject(DestroyRef);

  readonly opened = output<void>();
  readonly toggleSidebar = output<void>();
  readonly openQuickLaunch = output<void>();

  readonly isOpen = signal<boolean>(false);
  readonly chordPending = signal<boolean>(false);

  private readonly isMac =
    typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  private readonly modLabel = this.isMac ? '⌘' : 'Ctrl';

  private chordTimer: ReturnType<typeof setTimeout> | null = null;

  readonly generalShortcuts: readonly ShortcutEntry[] = [
    {
      keys: [this.modLabel, 'K'],
      label: 'Befehlspalette & Live-Suche',
      description: 'Routen, Workspaces, Tasks, Pipelines, Code-Symbole, API-Routen & Schnellaktionen suchen',
      icon: 'search',
    },
    {
      keys: [this.modLabel, 'J'],
      label: 'Quick-Launch (Schnellstart)',
      description: 'Pipeline starten, Agent-Prompt absenden oder Quick-Task direkt von überall anlegen',
      icon: 'rocket_launch',
    },
    {
      keys: [this.modLabel, 'B'],
      label: 'Sidebar ein-/ausblenden',
      description: 'Linke Navigationsleiste einklappen für maximale Breite in Kanban, Graph, Diff & Streams',
      icon: 'menu_open',
    },
    {
      keys: ['/'],
      label: 'Seiten-Suche fokussieren',
      description: 'Springt direkt in das erste sichtbare Such- oder Filterfeld der aktuellen Seite',
      icon: 'search',
    },
    {
      keys: [this.modLabel, 'Enter'],
      label: 'Formular / Prompt absenden',
      description: 'Startet Pipeline, Agent-Prompt oder Quick-Task direkt aus dem Textfeld',
      icon: 'play_arrow',
    },
    {
      keys: [this.modLabel, 'S'],
      label: 'Aktiven Editor speichern',
      description: 'Speichert geöffnete Regel-, Memory-, Subagent- oder Konfigurationsdateien',
      icon: 'description',
    },
    {
      keys: ['?'],
      label: 'Tastenkürzel-Übersicht',
      description: 'Dieses Shortcut-Overlay ein- oder ausblenden',
      icon: 'keyboard',
    },
    {
      keys: ['Esc'],
      label: 'Overlay schließen',
      description: 'Aktives Modal, Schnellstart, Befehlspalette oder Benachrichtigungs-Drawer schließen',
      icon: 'close',
    },
  ];

  readonly navigationShortcuts: readonly ShortcutEntry[] = [
    {
      keys: ['g', 'c'],
      label: 'Projekt-Cockpit',
      description: 'Startseite, Live Agent Brief, Spezialisten & AI-Readiness (/cockpit)',
      route: '/cockpit',
      icon: 'dashboard',
    },
    {
      keys: ['g', 'r'],
      label: 'Repo-Chats',
      description: 'Persistente Multi-Repo-Chats, Broadcast & 1-Klick-Terminal (/chats)',
      route: '/chats',
      icon: 'forum',
    },
    {
      keys: ['g', 'm'],
      label: 'Mission Control',
      description: 'Live-Comms-Stream, Master-Chat & Job-Historie (/mission-control)',
      route: '/mission-control',
      icon: 'hub',
    },
    {
      keys: ['g', 'p'],
      label: 'Pipelines & Ebenen',
      description: 'Multi-Agent-Workflows, Steuerer-Hub, Freigaben & Cross-Repo-PRs (/pipelines)',
      route: '/pipelines',
      icon: 'alt_route',
    },
    {
      keys: ['g', 'a'],
      label: 'Subagent-Studio',
      description: 'Spezialisten-Katalog, eigene Personas & Live-Subagent-Runs (/agents)',
      route: '/agents',
      icon: 'smart_toy',
    },
    {
      keys: ['g', 't'],
      label: 'Task-Board',
      description: 'Kanban-Board, Sprint-Queue & 1-Klick-Start (/tasks)',
      route: '/tasks',
      icon: 'view_kanban',
    },
    {
      keys: ['g', 'i'],
      label: 'Self-Improvement Studio',
      description: 'Isolierter Dev-Stack (:3334/:4200), 6 Compiler-Gates, Autonomer Loop & Safe Self-Promote (/self-dev)',
      route: '/self-dev',
      icon: 'auto_fix_high',
    },
    {
      keys: ['g', 'g'],
      label: 'Git Studio',
      description: 'Staging, Diff-Viewer, Branches, Historie, Merge & Stash (/git-client)',
      route: '/git-client',
      icon: 'commit',
    },
    {
      keys: ['g', 'k'],
      label: 'Graph & API-Map',
      description: 'Code Knowledge Graph, Multi-Projekt-Graph & API-Verbindungen (/graph)',
      route: '/graph',
      icon: 'account_tree',
    },
    {
      keys: ['g', 's'],
      label: 'Services, Docker & .env',
      description: 'Lokale Dev-Server, Port-Radar, Docker Compose & Secret-Hygiene (/services)',
      route: '/services',
      icon: 'dns',
    },
    {
      keys: ['g', 'e'],
      label: 'KI-Umgebung & MCPs',
      description: 'Automatische Stack-Erkennung, MCP-Server & Kontext-Artefakte (/env-setup)',
      route: '/env-setup',
      icon: 'auto_awesome',
    },
    {
      keys: ['g', 'd'],
      label: 'Provider & System-Doctor',
      description: 'CLI-Provider, System-Doctor, Daemon-Status, Logs & Updates (/providers)',
      route: '/providers',
      icon: 'tune',
    },
  ];

  constructor() {
    this.destroyRef.onDestroy(() => this.clearChord());
  }

  open(): void {
    this.clearChord();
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
    this.clearChord();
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
    const keyLower = event.key.toLowerCase();

    if (event.key === 'Escape') {
      if (this.chordPending()) {
        this.clearChord();
      }
      if (this.isOpen()) {
        event.preventDefault();
        this.close();
      }
      return;
    }

    // Ctrl+B / Cmd+B toggles desktop sidebar collapse
    if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && keyLower === 'b') {
      event.preventDefault();
      this.clearChord();
      this.toggleSidebar.emit();
      return;
    }

    // Ctrl+J / Cmd+J toggles universal Quick-Launch modal
    if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && keyLower === 'j') {
      event.preventDefault();
      this.clearChord();
      this.close();
      this.openQuickLaunch.emit();
      return;
    }

    if (this.isEditableTarget(event.target)) {
      this.clearChord();
      return;
    }

    // Complete pending `g <key>` navigation chord
    if (this.chordPending() && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const targetRoute = GO_CHORD_ROUTES[keyLower];
      this.clearChord();
      if (targetRoute) {
        event.preventDefault();
        this.navigateTo(targetRoute);
      }
      return;
    }

    // Toggle shortcuts help on `?`
    if (event.key === '?' && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      this.toggle();
      return;
    }

    // Skip single-key page actions while another modal/dialog is open
    if (this.isOpen() || this.hasOpenDialog()) {
      return;
    }

    // Focus first visible search input on `/`
    if (event.key === '/' && !event.ctrlKey && !event.metaKey && !event.altKey) {
      if (this.focusPageSearchInput()) {
        event.preventDefault();
      }
      return;
    }

    // Begin `g <key>` navigation chord
    if (keyLower === 'g' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey) {
      event.preventDefault();
      this.armChord();
    }
  }

  private armChord(): void {
    this.clearChord();
    this.chordPending.set(true);
    this.chordTimer = setTimeout(() => {
      this.chordTimer = null;
      this.chordPending.set(false);
    }, CHORD_TIMEOUT_MS);
  }

  private clearChord(): void {
    if (this.chordTimer) {
      clearTimeout(this.chordTimer);
      this.chordTimer = null;
    }
    if (this.chordPending()) {
      this.chordPending.set(false);
    }
  }

  private hasOpenDialog(): boolean {
    if (typeof document === 'undefined') return false;
    return document.querySelector('[role="dialog"][aria-modal="true"]') !== null;
  }

  private focusPageSearchInput(): boolean {
    if (typeof document === 'undefined') return false;
    const main = document.querySelector<HTMLElement>('main#inhalt') ?? document.body;
    const selectors = [
      'input[type="search"]',
      'input[placeholder*="Such" i]',
      'input[placeholder*="Filter" i]',
      'input[placeholder*="Search" i]',
      'input[aria-label*="Such" i]',
      'input[aria-label*="Filter" i]',
      'input[type="text"]',
    ];

    for (const sel of selectors) {
      const candidates = main.querySelectorAll<HTMLInputElement>(sel);
      for (const input of candidates) {
        if (input.disabled || input.readOnly) continue;
        if (input.offsetParent === null) continue;
        input.focus();
        input.select();
        return true;
      }
    }
    return false;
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
}
