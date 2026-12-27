import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ShortcutsModalComponent } from './shortcuts-modal.component';

interface MockRouter {
  navigateByUrl: ReturnType<typeof vi.fn<(url: string) => Promise<boolean>>>;
}

function setElementVisibility(el: HTMLElement, visible: boolean): void {
  Object.defineProperty(el, 'offsetParent', {
    configurable: true,
    get: () => (visible ? document.body : null),
  });
}

function dispatchWindowKeydown(init: KeyboardEventInit): KeyboardEvent {
  const event = new KeyboardEvent('keydown', {
    bubbles: true,
    cancelable: true,
    ...init,
  });
  window.dispatchEvent(event);
  return event;
}

function dispatchElementKeydown(target: HTMLElement, init: KeyboardEventInit): KeyboardEvent {
  const event = new KeyboardEvent('keydown', {
    bubbles: true,
    cancelable: true,
    ...init,
  });
  target.dispatchEvent(event);
  return event;
}

describe('ShortcutsModalComponent', () => {
  let fixture: ComponentFixture<ShortcutsModalComponent>;
  let component: ShortcutsModalComponent;
  let routerMock: MockRouter;
  let appendedNodes: HTMLElement[];

  function trackNode<T extends HTMLElement>(node: T): T {
    appendedNodes.push(node);
    document.body.appendChild(node);
    return node;
  }

  function createInput(attrs: Record<string, string>, visible = true): HTMLInputElement {
    const input = document.createElement('input');
    for (const [key, value] of Object.entries(attrs)) {
      input.setAttribute(key, value);
    }
    setElementVisibility(input, visible);
    return input;
  }

  beforeEach(async () => {
    vi.useFakeTimers();
    appendedNodes = [];
    routerMock = {
      navigateByUrl: vi.fn<(url: string) => Promise<boolean>>().mockResolvedValue(true),
    };

    await TestBed.configureTestingModule({
      imports: [ShortcutsModalComponent],
      providers: [{ provide: Router, useValue: routerMock }],
    }).compileComponents();

    fixture = TestBed.createComponent(ShortcutsModalComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  afterEach(() => {
    for (const node of appendedNodes) {
      node.remove();
    }
    appendedNodes = [];
    fixture.destroy();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  describe('dialog state and rendering', () => {
    it('starts closed with no dialog or chord indicator rendered', () => {
      const root = fixture.nativeElement as HTMLElement;
      expect(component.isOpen()).toBe(false);
      expect(component.chordPending()).toBe(false);
      expect(root.querySelector('[role="dialog"]')).toBeNull();
      expect(root.querySelector('.sm-chord-pill')).toBeNull();
    });

    it('opens, emits opened, clears pending chord, and renders shortcut sections', () => {
      const onOpened = vi.fn<() => void>();
      component.opened.subscribe(onOpened);

      dispatchWindowKeydown({ key: 'g' });
      expect(component.chordPending()).toBe(true);

      component.open();
      fixture.detectChanges();

      const root = fixture.nativeElement as HTMLElement;
      expect(onOpened).toHaveBeenCalledTimes(1);
      expect(component.isOpen()).toBe(true);
      expect(component.chordPending()).toBe(false);
      expect(root.querySelector('[role="dialog"]')).not.toBeNull();
      expect(root.querySelector('#sm-dialog-title')?.textContent).toContain(
        'Tastenkürzel & Schnellnavigation',
      );
      expect(component.generalShortcuts).toHaveLength(8);
      expect(component.navigationShortcuts).toHaveLength(12);
      expect(root.querySelectorAll('.sm-row--interactive')).toHaveLength(12);
    });

    it('toggles open and closed state and emits opened only when opening', () => {
      const onOpened = vi.fn<() => void>();
      component.opened.subscribe(onOpened);

      component.toggle();
      expect(component.isOpen()).toBe(true);
      expect(onOpened).toHaveBeenCalledTimes(1);

      component.toggle();
      expect(component.isOpen()).toBe(false);
      expect(onOpened).toHaveBeenCalledTimes(1);
    });

    it('closes when clicking the backdrop directly or the close button, but not inside the dialog', () => {
      component.open();
      fixture.detectChanges();

      const root = fixture.nativeElement as HTMLElement;
      const dialog = root.querySelector<HTMLElement>('.sm-dialog');
      const backdrop = root.querySelector<HTMLElement>('.sm-backdrop');
      expect(dialog).not.toBeNull();
      expect(backdrop).not.toBeNull();

      dialog?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(true);

      backdrop?.dispatchEvent(new MouseEvent('click', { bubbles: false }));
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);

      component.open();
      fixture.detectChanges();

      const closeButton = root.querySelector<HTMLButtonElement>(
        'button[aria-label="Tastenkürzel schließen"]',
      );
      expect(closeButton).not.toBeNull();
      closeButton?.click();
      fixture.detectChanges();
      expect(component.isOpen()).toBe(false);
    });

    it('navigates, closes the modal, and clears pending chord when clicking a navigation shortcut', () => {
      component.open();
      fixture.detectChanges();

      const root = fixture.nativeElement as HTMLElement;
      const buttons = root.querySelectorAll<HTMLButtonElement>('.sm-row--interactive');
      buttons[0].click();
      fixture.detectChanges();

      expect(component.isOpen()).toBe(false);
      expect(component.chordPending()).toBe(false);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/cockpit');
    });

    it('clears pending chord on navigateTo directly', () => {
      dispatchWindowKeydown({ key: 'g' });
      expect(component.chordPending()).toBe(true);

      component.open();
      component.navigateTo('/tasks');

      expect(component.isOpen()).toBe(false);
      expect(component.chordPending()).toBe(false);
      expect(routerMock.navigateByUrl).toHaveBeenCalledWith('/tasks');
    });
  });

  describe('keyboard handling and g-chords', () => {
    it('cancels pending chord and closes open dialog on Escape', () => {
      dispatchWindowKeydown({ key: 'g' });
      expect(component.chordPending()).toBe(true);

      const chordEsc = dispatchWindowKeydown({ key: 'Escape' });
      expect(component.chordPending()).toBe(false);
      expect(chordEsc.defaultPrevented).toBe(false);

      component.open();
      const modalEsc = dispatchWindowKeydown({ key: 'Escape' });
      expect(component.isOpen()).toBe(false);
      expect(modalEsc.defaultPrevented).toBe(true);
    });

    it('emits toggleSidebar on Ctrl+B and Cmd+B and ignores Alt/Shift variants', () => {
      const onToggleSidebar = vi.fn<() => void>();
      component.toggleSidebar.subscribe(onToggleSidebar);

      dispatchWindowKeydown({ key: 'g' });
      const ctrlB = dispatchWindowKeydown({ key: 'b', ctrlKey: true });
      expect(ctrlB.defaultPrevented).toBe(true);
      expect(component.chordPending()).toBe(false);
      expect(onToggleSidebar).toHaveBeenCalledTimes(1);

      const metaB = dispatchWindowKeydown({ key: 'B', metaKey: true });
      expect(metaB.defaultPrevented).toBe(true);
      expect(onToggleSidebar).toHaveBeenCalledTimes(2);

      const altB = dispatchWindowKeydown({ key: 'b', ctrlKey: true, altKey: true });
      const shiftB = dispatchWindowKeydown({ key: 'b', ctrlKey: true, shiftKey: true });
      expect(altB.defaultPrevented).toBe(false);
      expect(shiftB.defaultPrevented).toBe(false);
      expect(onToggleSidebar).toHaveBeenCalledTimes(2);
    });

    it('closes modal, clears chord, and emits openQuickLaunch on Ctrl+J and Cmd+J', () => {
      const onQuickLaunch = vi.fn<() => void>();
      component.openQuickLaunch.subscribe(onQuickLaunch);

      component.open();
      dispatchWindowKeydown({ key: 'g' });
      const ctrlJ = dispatchWindowKeydown({ key: 'j', ctrlKey: true });
      expect(ctrlJ.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);
      expect(component.chordPending()).toBe(false);
      expect(onQuickLaunch).toHaveBeenCalledTimes(1);

      const metaJ = dispatchWindowKeydown({ key: 'J', metaKey: true });
      expect(metaJ.defaultPrevented).toBe(true);
      expect(onQuickLaunch).toHaveBeenCalledTimes(2);

      const altJ = dispatchWindowKeydown({ key: 'j', ctrlKey: true, altKey: true });
      const shiftJ = dispatchWindowKeydown({ key: 'j', metaKey: true, shiftKey: true });
      expect(altJ.defaultPrevented).toBe(false);
      expect(shiftJ.defaultPrevented).toBe(false);
      expect(onQuickLaunch).toHaveBeenCalledTimes(2);
    });

    it('still allows Ctrl+B and Ctrl+J when focus is inside an editable field', () => {
      const onToggleSidebar = vi.fn<() => void>();
      const onQuickLaunch = vi.fn<() => void>();
      component.toggleSidebar.subscribe(onToggleSidebar);
      component.openQuickLaunch.subscribe(onQuickLaunch);

      const input = trackNode(createInput({ type: 'text' }));
      const evB = dispatchElementKeydown(input, { key: 'b', ctrlKey: true });
      const evJ = dispatchElementKeydown(input, { key: 'j', metaKey: true });

      expect(evB.defaultPrevented).toBe(true);
      expect(evJ.defaultPrevented).toBe(true);
      expect(onToggleSidebar).toHaveBeenCalledTimes(1);
      expect(onQuickLaunch).toHaveBeenCalledTimes(1);
    });

    it('toggles modal on ? without modifiers and ignores ? with Ctrl/Meta/Alt', () => {
      const openEvent = dispatchWindowKeydown({ key: '?', shiftKey: true });
      expect(openEvent.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(true);

      const ignoredCtrl = dispatchWindowKeydown({ key: '?', ctrlKey: true });
      const ignoredMeta = dispatchWindowKeydown({ key: '?', metaKey: true });
      const ignoredAlt = dispatchWindowKeydown({ key: '?', altKey: true });
      expect(ignoredCtrl.defaultPrevented).toBe(false);
      expect(ignoredMeta.defaultPrevented).toBe(false);
      expect(ignoredAlt.defaultPrevented).toBe(false);
      expect(component.isOpen()).toBe(true);

      const closeEvent = dispatchWindowKeydown({ key: '?' });
      expect(closeEvent.defaultPrevented).toBe(true);
      expect(component.isOpen()).toBe(false);
    });

    it('suppresses ?, /, and g inside input, textarea, select, and contenteditable targets', () => {
      const input = trackNode(createInput({ type: 'text' }));
      const textarea = trackNode(document.createElement('textarea'));
      const select = trackNode(document.createElement('select'));
      const editable = trackNode(document.createElement('div'));
      editable.setAttribute('contenteditable', 'true');
      const editableChild = document.createElement('span');
      editable.appendChild(editableChild);

      const targets: HTMLElement[] = [input, textarea, select, editable, editableChild];
      for (const target of targets) {
        dispatchWindowKeydown({ key: 'g' });
        expect(component.chordPending()).toBe(true);

        const qEv = dispatchElementKeydown(target, { key: '?' });
        expect(qEv.defaultPrevented).toBe(false);
        expect(component.chordPending()).toBe(false);
        expect(component.isOpen()).toBe(false);

        const slashEv = dispatchElementKeydown(target, { key: '/' });
        expect(slashEv.defaultPrevented).toBe(false);

        const gEv = dispatchElementKeydown(target, { key: 'g' });
        expect(gEv.defaultPrevented).toBe(false);
        expect(component.chordPending()).toBe(false);
      }
    });

    it('arms g-chord, renders chord pill, and expires after 900ms', () => {
      const start = dispatchWindowKeydown({ key: 'g' });
      fixture.detectChanges();

      const root = fixture.nativeElement as HTMLElement;
      expect(start.defaultPrevented).toBe(true);
      expect(component.chordPending()).toBe(true);
      expect(root.querySelector('.sm-chord-pill')).not.toBeNull();

      vi.advanceTimersByTime(899);
      expect(component.chordPending()).toBe(true);

      vi.advanceTimersByTime(1);
      fixture.detectChanges();
      expect(component.chordPending()).toBe(false);
      expect(root.querySelector('.sm-chord-pill')).toBeNull();
    });

    it('does not arm g-chord with Shift, Ctrl, Meta, or Alt modifiers', () => {
      const variants: KeyboardEventInit[] = [
        { key: 'G', shiftKey: true },
        { key: 'g', ctrlKey: true },
        { key: 'g', metaKey: true },
        { key: 'g', altKey: true },
      ];
      for (const variant of variants) {
        const event = dispatchWindowKeydown(variant);
        expect(event.defaultPrevented).toBe(false);
        expect(component.chordPending()).toBe(false);
      }
    });

    it('navigates for every mapped g-chord route including uppercase second key', () => {
      const expectedRoutes: ReadonlyArray<readonly [string, string]> = [
        ['c', '/cockpit'],
        ['r', '/chats'],
        ['m', '/mission-control'],
        ['p', '/pipelines'],
        ['a', '/agents'],
        ['t', '/tasks'],
        ['i', '/self-dev'],
        ['g', '/git-client'],
        ['k', '/graph'],
        ['s', '/services'],
        ['e', '/env-setup'],
        ['D', '/providers'],
      ];

      for (const [key, route] of expectedRoutes) {
        dispatchWindowKeydown({ key: 'g' });
        const second = dispatchWindowKeydown({ key });

        expect(second.defaultPrevented).toBe(true);
        expect(component.chordPending()).toBe(false);
        expect(routerMock.navigateByUrl).toHaveBeenLastCalledWith(route);
      }
      expect(routerMock.navigateByUrl).toHaveBeenCalledTimes(expectedRoutes.length);
    });

    it('clears pending chord on unknown second key without navigating', () => {
      dispatchWindowKeydown({ key: 'g' });
      const unknown = dispatchWindowKeydown({ key: 'z' });

      expect(unknown.defaultPrevented).toBe(false);
      expect(component.chordPending()).toBe(false);
      expect(routerMock.navigateByUrl).not.toHaveBeenCalled();
    });

    it('does not consume chord completion when Ctrl, Meta, or Alt is held', () => {
      dispatchWindowKeydown({ key: 'g' });
      const ctrlC = dispatchWindowKeydown({ key: 'c', ctrlKey: true });

      expect(ctrlC.defaultPrevented).toBe(false);
      expect(component.chordPending()).toBe(true);
      expect(routerMock.navigateByUrl).not.toHaveBeenCalled();
    });

    it('skips / and g when this modal or another modal dialog is open', () => {
      const searchInput = trackNode(createInput({ type: 'search' }));
      const selectSpy = vi.spyOn(searchInput, 'select');

      component.open();
      expect(dispatchWindowKeydown({ key: '/' }).defaultPrevented).toBe(false);
      expect(dispatchWindowKeydown({ key: 'g' }).defaultPrevented).toBe(false);
      expect(selectSpy).not.toHaveBeenCalled();
      expect(component.chordPending()).toBe(false);

      component.close();
      const externalDialog = trackNode(document.createElement('div'));
      externalDialog.setAttribute('role', 'dialog');
      externalDialog.setAttribute('aria-modal', 'true');

      expect(dispatchWindowKeydown({ key: '/' }).defaultPrevented).toBe(false);
      expect(dispatchWindowKeydown({ key: 'g' }).defaultPrevented).toBe(false);
      expect(selectSpy).not.toHaveBeenCalled();
      expect(component.chordPending()).toBe(false);
    });

    it('clears pending chord timer on destroy', () => {
      const clearTimeoutSpy = vi.spyOn(globalThis, 'clearTimeout');
      dispatchWindowKeydown({ key: 'g' });
      expect(component.chordPending()).toBe(true);

      fixture.destroy();
      expect(clearTimeoutSpy).toHaveBeenCalled();
      expect(component.chordPending()).toBe(false);
    });
  });

  describe('page search and filter input focus (/)', () => {
    it('prioritizes input[type="search"] over generic text inputs and selects its content', () => {
      const main = trackNode(document.createElement('main'));
      main.id = 'inhalt';
      const textInput = createInput({ type: 'text', placeholder: 'Name' });
      const searchInput = createInput({ type: 'search', placeholder: 'Globale Suche' });
      main.appendChild(textInput);
      main.appendChild(searchInput);

      const selectSpy = vi.spyOn(searchInput, 'select');
      const event = dispatchWindowKeydown({ key: '/' });

      expect(event.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(searchInput);
      expect(selectSpy).toHaveBeenCalledTimes(1);
    });

    it('scopes lookup to main#inhalt when present', () => {
      const outsideSearch = trackNode(createInput({ type: 'search', placeholder: 'Outside' }));
      const main = trackNode(document.createElement('main'));
      main.id = 'inhalt';
      const insideFilter = createInput({ type: 'text', placeholder: 'Logs filtern' });
      main.appendChild(insideFilter);

      const event = dispatchWindowKeydown({ key: '/' });

      expect(event.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(insideFilter);
      expect(document.activeElement).not.toBe(outsideSearch);
    });

    it('falls back to document.body and matches case-insensitive search/filter selectors', () => {
      const selectors: ReadonlyArray<Record<string, string>> = [
        { type: 'text', placeholder: 'Einträge durchsuchen' },
        { type: 'text', placeholder: 'Filter by name' },
        { type: 'text', placeholder: 'Quick search' },
        { type: 'text', 'aria-label': 'Aufgaben suchen' },
        { type: 'text', 'aria-label': 'Status Filter' },
        { type: 'text' },
      ];

      for (const attrs of selectors) {
        const input = trackNode(createInput(attrs));
        const selectSpy = vi.spyOn(input, 'select');

        const event = dispatchWindowKeydown({ key: '/' });

        expect(event.defaultPrevented).toBe(true);
        expect(document.activeElement).toBe(input);
        expect(selectSpy).toHaveBeenCalledTimes(1);

        input.remove();
      }
    });

    it('skips disabled, readOnly, and hidden search inputs before focusing the next visible match', () => {
      const disabledSearch = trackNode(createInput({ type: 'search', disabled: 'disabled' }));
      const readonlySearch = trackNode(createInput({ type: 'search', readonly: 'readonly' }));
      const hiddenSearch = trackNode(createInput({ type: 'search' }, false));
      const visibleFilter = trackNode(createInput({ type: 'text', 'aria-label': 'Liste filtern' }));

      const event = dispatchWindowKeydown({ key: '/' });

      expect(event.defaultPrevented).toBe(true);
      expect(document.activeElement).toBe(visibleFilter);
      expect(document.activeElement).not.toBe(disabledSearch);
      expect(document.activeElement).not.toBe(readonlySearch);
      expect(document.activeElement).not.toBe(hiddenSearch);
    });

    it('does not prevent default when no visible editable search or filter input exists', () => {
      trackNode(createInput({ type: 'search' }, false));
      const event = dispatchWindowKeydown({ key: '/' });

      expect(event.defaultPrevented).toBe(false);
    });

    it('ignores / when Ctrl, Meta, or Alt modifier is held', () => {
      const searchInput = trackNode(createInput({ type: 'search' }));
      const selectSpy = vi.spyOn(searchInput, 'select');

      expect(dispatchWindowKeydown({ key: '/', ctrlKey: true }).defaultPrevented).toBe(false);
      expect(dispatchWindowKeydown({ key: '/', metaKey: true }).defaultPrevented).toBe(false);
      expect(dispatchWindowKeydown({ key: '/', altKey: true }).defaultPrevented).toBe(false);
      expect(selectSpy).not.toHaveBeenCalled();
    });
  });
});
