import { A11yModule } from '@angular/cdk/a11y';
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
  imports: [A11yModule, ZBadge, ZButton, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './shortcuts-modal.component.html',
  styleUrl: './shortcuts-modal.component.css',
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
  private openerElement: HTMLElement | null = null;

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
    this.destroyRef.onDestroy(() => {
      this.clearChord();
      this.openerElement = null;
    });
  }

  open(): void {
    if (!this.isOpen()) {
      this.captureOpenerFocus();
    }
    this.clearChord();
    this.opened.emit();
    this.isOpen.set(true);
  }

  close(): void {
    this.closeInternal(true);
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
    this.closeInternal(false);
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
      this.closeInternal(false);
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

  private closeInternal(restoreFocus: boolean): void {
    const wasOpen = this.isOpen();
    this.isOpen.set(false);
    if (!wasOpen) {
      return;
    }
    if (restoreFocus) {
      this.restoreOpenerFocus();
    } else {
      this.openerElement = null;
    }
  }

  private captureOpenerFocus(): void {
    if (typeof document === 'undefined') {
      this.openerElement = null;
      return;
    }
    const active = document.activeElement;
    if (
      active instanceof HTMLElement &&
      active !== document.body &&
      active !== document.documentElement
    ) {
      this.openerElement = active;
    } else {
      this.openerElement = null;
    }
  }

  private restoreOpenerFocus(): void {
    const opener = this.openerElement;
    this.openerElement = null;
    if (
      opener &&
      opener.isConnected &&
      typeof opener.focus === 'function' &&
      typeof document !== 'undefined' &&
      document.activeElement !== opener
    ) {
      opener.focus();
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
}
