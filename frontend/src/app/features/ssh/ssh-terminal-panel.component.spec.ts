import { type WritableSignal, signal } from '@angular/core';
import { type ComponentFixture, TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ZToast, type ZToastOptions } from 'zenit-ui';
import { AuthService } from '../../core/auth.service';
import type { SSHHost } from '../../core/models';
import { SshTerminalPanelComponent } from './ssh-terminal-panel.component';
import {
  TERMINAL_DEFAULT_COLS,
  TERMINAL_DEFAULT_ROWS,
  computeTerminalGrid,
} from './ssh-ui.util';

interface MockAuthService {
  readonly isLocal: WritableSignal<boolean>;
  readonly authenticated: WritableSignal<boolean>;
  readonly token: WritableSignal<string>;
  readonly requestStreamTicket: ReturnType<typeof vi.fn<() => Promise<string>>>;
}

interface MockToast {
  readonly show: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
  readonly error: ReturnType<typeof vi.fn<(text: string, options?: ZToastOptions) => number>>;
}

interface QueuedRafCallback {
  readonly id: number;
  readonly cb: FrameRequestCallback;
}

function makeHost(overrides: Partial<SSHHost> = {}): SSHHost {
  return {
    id: 'ssh-1',
    name: 'Prod Node 01',
    host: '10.0.0.10',
    port: 22,
    user: 'deploy',
    keyPath: '~/.ssh/id_ed25519',
    createdAt: '2026-12-27T09:00:00.000Z',
    ...overrides,
  };
}

async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 6; i += 1) {
    await Promise.resolve();
  }
}

function setElementMetrics(
  el: HTMLElement,
  metrics: {
    readonly clientWidth?: number;
    readonly clientHeight?: number;
    readonly scrollHeight?: number;
  },
): void {
  if (metrics.clientWidth !== undefined) {
    Object.defineProperty(el, 'clientWidth', {
      configurable: true,
      value: metrics.clientWidth,
    });
  }
  if (metrics.clientHeight !== undefined) {
    Object.defineProperty(el, 'clientHeight', {
      configurable: true,
      value: metrics.clientHeight,
    });
  }
  if (metrics.scrollHeight !== undefined) {
    Object.defineProperty(el, 'scrollHeight', {
      configurable: true,
      value: metrics.scrollHeight,
    });
  }
}

describe('SshTerminalPanelComponent', () => {
  const defaultHost = makeHost();

  let fixture: ComponentFixture<SshTerminalPanelComponent>;
  let component: SshTerminalPanelComponent;
  let mockAuth: MockAuthService;
  let mockToast: MockToast;
  let createdSockets: MockWebSocket[];
  let createdObservers: MockResizeObserver[];
  let rafCallbacks: QueuedRafCallback[];
  let nextRafId: number;
  let originalWebSocket: typeof globalThis.WebSocket | undefined;
  let hasOriginalWebSocket: boolean;
  let originalResizeObserver: typeof globalThis.ResizeObserver | undefined;
  let hasOriginalResizeObserver: boolean;
  let originalRaf: typeof globalThis.requestAnimationFrame | undefined;
  let hasOriginalRaf: boolean;
  let closeBehavior: (() => void) | null;

  class MockWebSocket {
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSING = 2;
    static readonly CLOSED = 3;

    readonly url: string;
    readyState: number = MockWebSocket.CONNECTING;
    onopen: ((ev: Event) => void) | null = null;
    onmessage: ((ev: MessageEvent<unknown>) => void) | null = null;
    onerror: ((ev: Event) => void) | null = null;
    onclose: ((ev: CloseEvent) => void) | null = null;
    readonly send = vi.fn<(data: string) => void>();
    readonly close = vi.fn<() => void>(() => {
      closeBehavior?.();
    });

    constructor(url: string) {
      this.url = url;
      createdSockets.push(this);
    }

    emitOpen(): void {
      this.readyState = MockWebSocket.OPEN;
      this.onopen?.(new Event('open'));
    }

    emitMessage(data: unknown): void {
      this.onmessage?.(new MessageEvent<unknown>('message', { data }));
    }

    emitError(): void {
      this.onerror?.(new Event('error'));
    }

    emitClose(): void {
      this.readyState = MockWebSocket.CLOSED;
      this.onclose?.(new CloseEvent('close'));
    }
  }

  class MockResizeObserver implements ResizeObserver {
    private readonly callback: ResizeObserverCallback;
    readonly observe = vi.fn<(target: Element, options?: ResizeObserverOptions) => void>();
    readonly unobserve = vi.fn<(target: Element) => void>();
    readonly disconnect = vi.fn<() => void>();

    constructor(callback: ResizeObserverCallback) {
      this.callback = callback;
      createdObservers.push(this);
    }

    trigger(): void {
      this.callback([], this);
    }
  }

  const latestSocket = (): MockWebSocket => {
    const ws = createdSockets[createdSockets.length - 1];
    if (!ws) {
      throw new Error('Expected at least one MockWebSocket instance');
    }
    return ws;
  };

  const latestObserver = (): MockResizeObserver => {
    const observer = createdObservers[createdObservers.length - 1];
    if (!observer) {
      throw new Error('Expected at least one MockResizeObserver instance');
    }
    return observer;
  };

  const getEl = <T extends HTMLElement>(selector: string): T | null =>
    (fixture.nativeElement as HTMLElement).querySelector<T>(selector);

  const getAllEls = <T extends HTMLElement>(selector: string): T[] =>
    Array.from((fixture.nativeElement as HTMLElement).querySelectorAll<T>(selector));

  const findButton = (label: string, exact = false): HTMLButtonElement | undefined =>
    getAllEls<HTMLButtonElement>('button').find((btn) => {
      const text = (btn.textContent ?? '').trim();
      return exact ? text === label : text.includes(label);
    });

  const flushAnimationFrames = (maxRounds = 4): void => {
    for (let round = 0; round < maxRounds && rafCallbacks.length > 0; round += 1) {
      const batch = rafCallbacks.splice(0, rafCallbacks.length);
      for (const entry of batch) {
        entry.cb(0);
      }
    }
  };

  const getTerminalPre = (): HTMLPreElement => {
    const pre = getEl<HTMLPreElement>('pre.ops-terminal__out');
    if (!pre) {
      throw new Error('Expected terminal <pre> element');
    }
    return pre;
  };

  const getCommandInput = (): HTMLInputElement => {
    const inputEl = getEl<HTMLInputElement>('input[name="cmdInput"]');
    if (!inputEl) {
      throw new Error('Expected terminal command <input> element');
    }
    return inputEl;
  };

  const getCommandForm = (): HTMLFormElement => {
    const form = getEl<HTMLFormElement>('form.ops-inline-input');
    if (!form) {
      throw new Error('Expected terminal command <form> element');
    }
    return form;
  };

  const connectViaSeq = async (seq: number, host: SSHHost = defaultHost): Promise<MockWebSocket> => {
    fixture.componentRef.setInput('host', host);
    fixture.componentRef.setInput('sessionSeq', seq);
    fixture.detectChanges();
    await flushMicrotasks();
    return latestSocket();
  };

  const openSocket = (ws: MockWebSocket): void => {
    ws.emitOpen();
    flushAnimationFrames();
    fixture.detectChanges();
  };

  const submitCommand = (value: string): void => {
    component.cmdInput.set(value);
    fixture.detectChanges();
    getCommandForm().dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    fixture.detectChanges();
  };

  const dispatchKey = (target: HTMLElement, key: string): KeyboardEvent => {
    const ev = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
    target.dispatchEvent(ev);
    fixture.detectChanges();
    return ev;
  };

  const parseSentFrame = (payload: string): { type: string; data?: string; cols?: number; rows?: number } =>
    JSON.parse(payload) as { type: string; data?: string; cols?: number; rows?: number };

  beforeEach(async () => {
    createdSockets = [];
    createdObservers = [];
    rafCallbacks = [];
    nextRafId = 1;
    closeBehavior = null;

    hasOriginalWebSocket = 'WebSocket' in globalThis;
    originalWebSocket = globalThis.WebSocket;
    hasOriginalResizeObserver = 'ResizeObserver' in globalThis;
    originalResizeObserver = globalThis.ResizeObserver;
    hasOriginalRaf = 'requestAnimationFrame' in globalThis;
    originalRaf = globalThis.requestAnimationFrame;

    mockAuth = {
      isLocal: signal<boolean>(true),
      authenticated: signal<boolean>(true),
      token: signal<string>('MASTER_TOKEN'),
      requestStreamTicket: vi.fn<() => Promise<string>>().mockResolvedValue('stk-ssh-42'),
    };
    mockToast = {
      show: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(1),
      error: vi.fn<(text: string, options?: ZToastOptions) => number>().mockReturnValue(2),
    };

    await TestBed.configureTestingModule({
      imports: [SshTerminalPanelComponent],
      providers: [
        { provide: AuthService, useValue: mockAuth },
        { provide: ZToast, useValue: mockToast },
      ],
    }).compileComponents();

    vi.useFakeTimers();
    vi.stubGlobal('WebSocket', MockWebSocket);
    vi.stubGlobal('ResizeObserver', MockResizeObserver);
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback): number => {
      const id = nextRafId;
      nextRafId += 1;
      rafCallbacks.push({ id, cb });
      return id;
    });

    fixture = TestBed.createComponent(SshTerminalPanelComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('host', defaultHost);
    fixture.componentRef.setInput('sessionSeq', 0);
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture.destroy();
    rafCallbacks = [];
    vi.restoreAllMocks();
    vi.clearAllTimers();
    vi.useRealTimers();

    if (hasOriginalRaf && originalRaf !== undefined) {
      vi.stubGlobal('requestAnimationFrame', originalRaf);
    } else {
      Reflect.deleteProperty(globalThis, 'requestAnimationFrame');
    }
    if (hasOriginalResizeObserver && originalResizeObserver !== undefined) {
      vi.stubGlobal('ResizeObserver', originalResizeObserver);
    } else {
      Reflect.deleteProperty(globalThis, 'ResizeObserver');
    }
    if (hasOriginalWebSocket && originalWebSocket !== undefined) {
      vi.stubGlobal('WebSocket', originalWebSocket);
    } else {
      Reflect.deleteProperty(globalThis, 'WebSocket');
    }
  });

  describe('connection flow and stream-ticket URLs', () => {
    it('stays idle for sessionSeq <= 0 and ignores duplicate sessionSeq updates', async () => {
      expect(createdSockets).toHaveLength(0);
      expect(component.connected()).toBe(false);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain('Getrennt');
      expect(getCommandInput().disabled).toBe(true);
      expect(findButton('Ctrl+C', true)?.disabled).toBe(true);
      expect(findButton('Ctrl+D', true)?.disabled).toBe(true);
      expect(findButton('Senden', true)?.disabled).toBe(true);

      await connectViaSeq(1);
      expect(createdSockets).toHaveLength(1);

      fixture.componentRef.setInput('host', makeHost({ id: 'ssh-other' }));
      fixture.componentRef.setInput('sessionSeq', 1);
      fixture.detectChanges();
      await flushMicrotasks();

      expect(createdSockets).toHaveLength(1);
    });

    it('connects locally without requesting a stream ticket or attaching credentials', async () => {
      const hostWithSlash = makeHost({ id: 'host/1' });
      const ws = await connectViaSeq(1, hostWithSlash);

      expect(mockAuth.requestStreamTicket).not.toHaveBeenCalled();
      const parsed = new URL(ws.url);
      const expectedProto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
      expect(parsed.protocol).toBe(expectedProto);
      expect(parsed.host).toBe(window.location.host);
      expect(parsed.pathname).toBe('/api/ssh/host%2F1/ws');
      expect(parsed.searchParams.get('cols')).toBe(String(TERMINAL_DEFAULT_COLS));
      expect(parsed.searchParams.get('rows')).toBe(String(TERMINAL_DEFAULT_ROWS));
      expect(parsed.searchParams.get('ticket')).toBeNull();
      expect(parsed.searchParams.get('token')).toBeNull();
      expect(component.terminalOutput()).toContain('# Öffne WebSocket zu /api/ssh/host/1/ws ...');
      expect(getCommandInput().id).toBe('ssh-terminal-cmd-host/1');
    });

    it('requests a one-time stream ticket on remote sessions without leaking master token', async () => {
      mockAuth.isLocal.set(false);
      mockAuth.requestStreamTicket.mockResolvedValueOnce('stk-remote-99');

      const ws = await connectViaSeq(1);

      expect(mockAuth.requestStreamTicket).toHaveBeenCalledTimes(1);
      const parsed = new URL(ws.url);
      expect(parsed.pathname).toBe('/api/ssh/ssh-1/ws');
      expect(parsed.searchParams.get('ticket')).toBe('stk-remote-99');
      expect(parsed.searchParams.get('token')).toBeNull();
    });

    it('fails closed without opening a WebSocket when remote stream ticket resolves empty', async () => {
      mockAuth.isLocal.set(false);
      mockAuth.requestStreamTicket.mockResolvedValueOnce('');

      fixture.componentRef.setInput('sessionSeq', 1);
      fixture.detectChanges();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(createdSockets).toHaveLength(0);
      expect(component.connected()).toBe(false);
      expect(component.connectionError()).toContain('Stream-Ticket konnte nicht angefordert werden.');
      expect(component.terminalOutput()).toContain('[error] Stream-Ticket konnte nicht angefordert werden.');
      expect(mockToast.error).toHaveBeenCalledWith(component.connectionError());
      expect(getEl('z-alert.z-alert--danger[role="alert"]')).not.toBeNull();
    });

    it('fails closed without opening a WebSocket when remote stream ticket request rejects', async () => {
      mockAuth.isLocal.set(false);
      mockAuth.requestStreamTicket.mockRejectedValueOnce(new Error('ticket unavailable'));

      fixture.componentRef.setInput('sessionSeq', 1);
      fixture.detectChanges();
      await flushMicrotasks();
      fixture.detectChanges();

      expect(createdSockets).toHaveLength(0);
      expect(component.connected()).toBe(false);
      expect(component.connectionError()).toContain('Stream-Ticket konnte nicht angefordert werden.');
      expect(component.terminalOutput()).toContain('[error] Stream-Ticket konnte nicht angefordert werden.');
      expect(mockToast.error).toHaveBeenCalledWith(component.connectionError());
      expect(getEl('z-alert.z-alert--danger[role="alert"]')).not.toBeNull();
    });

    it('aborts pending WebSocket creation when disconnected before ticket resolves', async () => {
      mockAuth.isLocal.set(false);
      let resolveTicket!: (ticket: string) => void;
      mockAuth.requestStreamTicket.mockImplementationOnce(
        () =>
          new Promise<string>((resolve) => {
            resolveTicket = resolve;
          }),
      );

      fixture.componentRef.setInput('sessionSeq', 1);
      fixture.detectChanges();
      await flushMicrotasks();
      expect(createdSockets).toHaveLength(0);

      component.disconnect();
      resolveTicket('late-ticket');
      await flushMicrotasks();

      expect(createdSockets).toHaveLength(0);
      expect(component.connected()).toBe(false);
    });

    it('aborts pending WebSocket creation when auth becomes unauthenticated before ticket resolves', async () => {
      mockAuth.isLocal.set(false);
      let resolveTicket!: (ticket: string) => void;
      mockAuth.requestStreamTicket.mockImplementationOnce(
        () =>
          new Promise<string>((resolve) => {
            resolveTicket = resolve;
          }),
      );

      fixture.componentRef.setInput('sessionSeq', 1);
      fixture.detectChanges();
      await flushMicrotasks();

      mockAuth.authenticated.set(false);
      resolveTicket('late-ticket');
      await flushMicrotasks();

      expect(createdSockets).toHaveLength(0);
      expect(component.connected()).toBe(false);
    });
  });

  describe('sending input and resize frames', () => {
    it('sends command input frames, clears cmdInput, re-enables auto-scroll, and guards closed sockets', async () => {
      const ws = await connectViaSeq(1);
      const preEl = getTerminalPre();
      setElementMetrics(preEl, { scrollHeight: 480, clientHeight: 200 });

      submitCommand('whoami');
      expect(ws.send).not.toHaveBeenCalled();

      openSocket(ws);
      ws.send.mockClear();

      ws.readyState = MockWebSocket.CLOSING;
      submitCommand('ignored');
      expect(ws.send).not.toHaveBeenCalled();

      ws.readyState = MockWebSocket.OPEN;
      component.terminalAutoScroll.set(false);
      submitCommand('ls -la');
      flushAnimationFrames();

      expect(ws.send).toHaveBeenCalledTimes(1);
      expect(parseSentFrame(ws.send.mock.calls[0][0])).toEqual({
        type: 'input',
        data: 'ls -la\n',
      });
      expect(component.cmdInput()).toBe('');
      expect(component.terminalAutoScroll()).toBe(true);
      expect(preEl.scrollTop).toBe(480);
    });

    it('sends Ctrl+C and Ctrl+D control sequences and notifies via toast', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      ws.send.mockClear();

      const ctrlCBtn = findButton('Ctrl+C', true);
      const ctrlDBtn = findButton('Ctrl+D', true);
      expect(ctrlCBtn?.disabled).toBe(false);
      expect(ctrlDBtn?.disabled).toBe(false);

      ctrlCBtn?.click();
      expect(parseSentFrame(ws.send.mock.calls[0][0])).toEqual({
        type: 'input',
        data: '\x03',
      });
      expect(mockToast.show).toHaveBeenCalledWith('Ctrl+C an SSH-Sitzung gesendet.');

      ctrlDBtn?.click();
      expect(parseSentFrame(ws.send.mock.calls[1][0])).toEqual({
        type: 'input',
        data: '\x04',
      });
      expect(mockToast.show).toHaveBeenCalledWith('Ctrl+D an SSH-Sitzung gesendet.');
    });

    it('measures container on open, deduplicates identical resize frames, and debounces ResizeObserver updates', async () => {
      const preEl = getTerminalPre();
      preEl.style.paddingLeft = '10px';
      preEl.style.paddingRight = '10px';
      preEl.style.paddingTop = '10px';
      preEl.style.paddingBottom = '10px';
      preEl.style.fontSize = '13px';
      preEl.style.lineHeight = '20px';
      setElementMetrics(preEl, { clientWidth: 820, clientHeight: 420 });

      const initialGrid = computeTerminalGrid(820, 420, 20, 20, 13, 20);
      const resizedGrid = computeTerminalGrid(1020, 620, 20, 20, 13, 20);

      const ws = await connectViaSeq(1);
      openSocket(ws);

      expect(component.connected()).toBe(true);
      expect(component.terminalCols()).toBe(initialGrid.cols);
      expect(component.terminalRows()).toBe(initialGrid.rows);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain('Verbunden');
      expect((fixture.nativeElement as HTMLElement).textContent).toContain(
        `${initialGrid.cols}×${initialGrid.rows}`,
      );
      expect(ws.send).toHaveBeenCalledTimes(1);
      expect(parseSentFrame(ws.send.mock.calls[0][0])).toEqual({
        type: 'resize',
        cols: initialGrid.cols,
        rows: initialGrid.rows,
      });

      const observer = latestObserver();
      expect(observer.observe).toHaveBeenCalledWith(preEl);

      ws.send.mockClear();
      observer.trigger();
      await vi.advanceTimersByTimeAsync(120);
      expect(ws.send).not.toHaveBeenCalled();

      setElementMetrics(preEl, { clientWidth: 1020, clientHeight: 620 });
      observer.trigger();
      await vi.advanceTimersByTimeAsync(119);
      expect(ws.send).not.toHaveBeenCalled();

      await vi.advanceTimersByTimeAsync(1);
      fixture.detectChanges();
      expect(ws.send).toHaveBeenCalledTimes(1);
      expect(parseSentFrame(ws.send.mock.calls[0][0])).toEqual({
        type: 'resize',
        cols: resizedGrid.cols,
        rows: resizedGrid.rows,
      });
      expect(component.terminalCols()).toBe(resizedGrid.cols);
      expect(component.terminalRows()).toBe(resizedGrid.rows);
      expect((fixture.nativeElement as HTMLElement).textContent).toContain(
        `${resizedGrid.cols}×${resizedGrid.rows}`,
      );
    });

    it('debounces window resize events and sends updated grid dimensions', async () => {
      const preEl = getTerminalPre();
      preEl.style.paddingLeft = '10px';
      preEl.style.paddingRight = '10px';
      preEl.style.paddingTop = '10px';
      preEl.style.paddingBottom = '10px';
      preEl.style.fontSize = '13px';
      preEl.style.lineHeight = '20px';
      setElementMetrics(preEl, { clientWidth: 820, clientHeight: 420 });

      const ws = await connectViaSeq(1);
      openSocket(ws);
      ws.send.mockClear();

      const updatedGrid = computeTerminalGrid(1120, 540, 20, 20, 13, 20);
      setElementMetrics(preEl, { clientWidth: 1120, clientHeight: 540 });
      window.dispatchEvent(new Event('resize'));
      await vi.advanceTimersByTimeAsync(120);

      expect(ws.send).toHaveBeenCalledTimes(1);
      expect(parseSentFrame(ws.send.mock.calls[0][0])).toEqual({
        type: 'resize',
        cols: updatedGrid.cols,
        rows: updatedGrid.rows,
      });
    });
  });

  describe('receiving WebSocket frames', () => {
    it('renders ANSI-sanitized output, status, error, and plain-text frames', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);

      ws.emitMessage(JSON.stringify({ type: 'output', data: '\u001b[32mhello\u001b[0m\r\nworld\n' }));
      ws.emitMessage(JSON.stringify({ type: 'status', data: 'Session ready' }));
      ws.emitMessage(JSON.stringify({ type: 'error', data: 'stderr: permission denied' }));
      ws.emitMessage('raw fallback text\n');
      fixture.detectChanges();

      const rendered = getTerminalPre().textContent ?? '';
      expect(rendered).toContain('hello\nworld\n');
      expect(rendered).not.toContain('\u001b[32m');
      expect(rendered).toContain('[status] Session ready\n');
      expect(rendered).toContain('[error] stderr: permission denied\n');
      expect(rendered).toContain('raw fallback text\n');
    });

    it('appends error and close notices when socket closes without an exit frame', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      const observer = latestObserver();

      ws.emitError();
      ws.emitClose();
      fixture.detectChanges();

      expect(component.connected()).toBe(false);
      expect(observer.disconnect).toHaveBeenCalledTimes(1);
      const rendered = getTerminalPre().textContent ?? '';
      expect(rendered).toContain('[error] WebSocket-Verbindungsfehler aufgetreten.');
      expect(rendered).toContain('[Verbindung geschlossen]');
      expect(getEl('z-alert')).toBeNull();
    });

    it('handles exit code 0 with info alert, toast.show, Exit 0 badge, and suppresses close notice', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      const observer = latestObserver();

      ws.emitMessage(JSON.stringify({ type: 'exit', exitCode: 0, data: 'Sitzung sauber beendet' }));
      ws.emitClose();
      fixture.detectChanges();

      expect(component.connected()).toBe(false);
      expect(component.terminalExitCode()).toBe(0);
      expect(component.terminalExitMessage()).toBe('Sitzung sauber beendet');
      expect(observer.disconnect).toHaveBeenCalledTimes(1);
      expect(mockToast.show).toHaveBeenCalledWith('Sitzung sauber beendet');
      expect(mockToast.error).not.toHaveBeenCalled();

      const alert = getEl('.ssh-terminal-exit-banner z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--info')).toBe(true);
      expect(alert?.classList.contains('z-alert--warning')).toBe(false);
      expect(alert?.getAttribute('role')).toBe('status');
      expect(alert?.getAttribute('aria-live')).toBe('polite');
      expect(alert?.querySelector('.z-alert__title')?.textContent).toContain('Sitzung beendet (Exit-Code 0)');
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain('Sitzung sauber beendet');

      const hostText = (fixture.nativeElement as HTMLElement).textContent ?? '';
      expect(hostText).toContain('Exit 0');
      expect(hostText).toContain('Getrennt');

      const rendered = getTerminalPre().textContent ?? '';
      expect(rendered).toContain('[exit 0] Sitzung sauber beendet');
      expect(rendered).not.toContain('[Verbindung geschlossen]');
    });

    it('handles non-zero exit frame with warning alert, toast.error, and disabled controls', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);

      ws.emitMessage(JSON.stringify({ type: 'exit', exitCode: 137, data: 'Prozess beendet' }));
      fixture.detectChanges();

      expect(component.connected()).toBe(false);
      expect(component.terminalExitCode()).toBe(137);
      expect(mockToast.error).toHaveBeenCalledWith('Prozess beendet');
      expect(mockToast.show).not.toHaveBeenCalled();

      const alert = getEl('.ssh-terminal-exit-banner z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--warning')).toBe(true);
      expect(alert?.classList.contains('z-alert--info')).toBe(false);
      expect(alert?.querySelector('.z-alert__title')?.textContent).toContain('Sitzung beendet (Exit-Code 137)');
      expect(alert?.querySelector('.z-alert__body')?.textContent).toContain('Prozess beendet');
      expect((fixture.nativeElement as HTMLElement).textContent).toContain('Exit 137');
      expect(getCommandInput().disabled).toBe(true);
      expect(findButton('Ctrl+C', true)?.disabled).toBe(true);
      expect(findButton('Ctrl+D', true)?.disabled).toBe(true);
      expect(findButton('Senden', true)?.disabled).toBe(true);
    });

    it('defaults missing exitCode and blank exit message, and clears banner on reconnect', async () => {
      const firstWs = await connectViaSeq(1);
      openSocket(firstWs);

      firstWs.emitMessage(JSON.stringify({ type: 'exit', data: '   ' }));
      fixture.detectChanges();

      expect(component.terminalExitCode()).toBe(0);
      expect(component.terminalExitMessage()).toBe('SSH-Sitzung beendet (Exit-Code 0)');
      expect(mockToast.show).toHaveBeenCalledWith('SSH-Sitzung beendet (Exit-Code 0)');
      expect(getEl('.ssh-terminal-exit-banner z-alert')).not.toBeNull();

      await connectViaSeq(2);
      expect(component.terminalExitCode()).toBeNull();
      expect(component.terminalExitMessage()).toBe('');
      expect(getEl('.ssh-terminal-exit-banner z-alert')).toBeNull();
    });

    it('ignores callbacks from a superseded socket after reconnecting', async () => {
      const firstWs = await connectViaSeq(1);
      const savedOnMessage = firstWs.onmessage;
      const savedOnError = firstWs.onerror;
      const savedOnClose = firstWs.onclose;
      const savedOnOpen = firstWs.onopen;

      const secondWs = await connectViaSeq(2);
      openSocket(secondWs);
      const outputBefore = component.terminalOutput();

      savedOnOpen?.(new Event('open'));
      savedOnMessage?.(new MessageEvent<unknown>('message', { data: JSON.stringify({ type: 'output', data: 'stale' }) }));
      savedOnError?.(new Event('error'));
      savedOnClose?.(new CloseEvent('close'));
      fixture.detectChanges();

      expect(firstWs.close).toHaveBeenCalledTimes(1);
      expect(component.connected()).toBe(true);
      expect(component.terminalOutput()).toBe(outputBefore);
    });
  });

  describe('command history stepping', () => {
    it('steps up and down through deduplicated history while preserving the draft', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      const inputEl = getCommandInput();

      submitCommand('ls -la');
      submitCommand('ls -la');
      submitCommand('pwd');

      component.cmdInput.set('ec');
      fixture.detectChanges();

      const nonArrow = dispatchKey(inputEl, 'a');
      expect(nonArrow.defaultPrevented).toBe(false);
      expect(component.cmdInput()).toBe('ec');

      const downAtBottom = dispatchKey(inputEl, 'ArrowDown');
      expect(downAtBottom.defaultPrevented).toBe(false);
      expect(component.cmdInput()).toBe('ec');

      const up1 = dispatchKey(inputEl, 'ArrowUp');
      expect(up1.defaultPrevented).toBe(true);
      expect(component.cmdInput()).toBe('pwd');

      const up2 = dispatchKey(inputEl, 'ArrowUp');
      expect(up2.defaultPrevented).toBe(true);
      expect(component.cmdInput()).toBe('ls -la');

      const up3 = dispatchKey(inputEl, 'ArrowUp');
      expect(up3.defaultPrevented).toBe(true);
      expect(component.cmdInput()).toBe('ls -la');

      const down1 = dispatchKey(inputEl, 'ArrowDown');
      expect(down1.defaultPrevented).toBe(true);
      expect(component.cmdInput()).toBe('pwd');

      const down2 = dispatchKey(inputEl, 'ArrowDown');
      expect(down2.defaultPrevented).toBe(true);
      expect(component.cmdInput()).toBe('ec');
    });

    it('resets command history when starting a new session', async () => {
      const firstWs = await connectViaSeq(1);
      openSocket(firstWs);
      submitCommand('uptime');

      const secondWs = await connectViaSeq(2);
      openSocket(secondWs);
      component.cmdInput.set('draft');
      fixture.detectChanges();

      const up = dispatchKey(getCommandInput(), 'ArrowUp');
      expect(up.defaultPrevented).toBe(false);
      expect(component.cmdInput()).toBe('draft');
    });
  });

  describe('controls, scrolling, and copy output', () => {
    it('emits copyRequested, clears output, toggles auto-scroll, and ignores programmatic scroll events', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      const emitted: Array<{ text: string; label: string }> = [];
      component.copyRequested.subscribe((evt) => {
        emitted.push(evt);
      });

      const preEl = getTerminalPre();
      setElementMetrics(preEl, { scrollHeight: 500, clientHeight: 200 });

      ws.emitMessage(JSON.stringify({ type: 'output', data: 'line 1\n' }));
      flushAnimationFrames(1);
      expect(preEl.scrollTop).toBe(500);

      preEl.scrollTop = 100;
      preEl.dispatchEvent(new Event('scroll'));
      fixture.detectChanges();
      expect(component.terminalAutoScroll()).toBe(true);

      flushAnimationFrames(1);
      preEl.dispatchEvent(new Event('scroll'));
      fixture.detectChanges();
      expect(component.terminalAutoScroll()).toBe(false);
      expect(findButton('Auto-Scroll pausiert')?.getAttribute('aria-pressed')).toBe('false');

      preEl.scrollTop = 280;
      preEl.dispatchEvent(new Event('scroll'));
      fixture.detectChanges();
      expect(component.terminalAutoScroll()).toBe(true);
      expect(findButton('Auto-Scroll')?.getAttribute('aria-pressed')).toBe('true');

      findButton('Auto-Scroll')?.click();
      fixture.detectChanges();
      expect(component.terminalAutoScroll()).toBe(false);

      findButton('Kopieren')?.click();
      expect(emitted).toEqual([
        {
          text: component.terminalOutput(),
          label: 'Terminal-Ausgabe',
        },
      ]);

      findButton('Clear', true)?.click();
      fixture.detectChanges();
      expect(component.terminalOutput()).toBe('');
      expect(findButton('Kopieren')?.disabled).toBe(true);
    });
  });

  describe('cleanup on destroy and disconnect', () => {
    it('clears handlers, closes socket, disconnects ResizeObserver, removes window listener, and cancels resize timer on destroy', async () => {
      const addListenerSpy = vi.spyOn(window, 'addEventListener');
      const removeListenerSpy = vi.spyOn(window, 'removeEventListener');

      const ws = await connectViaSeq(1);
      openSocket(ws);
      const observer = latestObserver();
      const resizeListener = addListenerSpy.mock.calls.find(([type]) => type === 'resize')?.[1];
      expect(typeof resizeListener).toBe('function');

      ws.send.mockClear();
      observer.trigger();

      fixture.destroy();

      expect(ws.onopen).toBeNull();
      expect(ws.onmessage).toBeNull();
      expect(ws.onerror).toBeNull();
      expect(ws.onclose).toBeNull();
      expect(ws.close).toHaveBeenCalledTimes(1);
      expect(observer.disconnect).toHaveBeenCalledTimes(1);
      expect(removeListenerSpy).toHaveBeenCalledWith('resize', resizeListener);
      expect(component.connected()).toBe(false);

      await vi.advanceTimersByTimeAsync(200);
      expect(ws.send).not.toHaveBeenCalled();
    });

    it('disconnects via Trennen button and swallows close errors cleanly', async () => {
      const ws = await connectViaSeq(1);
      openSocket(ws);
      const observer = latestObserver();

      closeBehavior = () => {
        throw new Error('socket already closed');
      };

      expect(() => {
        findButton('Trennen', true)?.click();
        fixture.detectChanges();
      }).not.toThrow();

      expect(ws.close).toHaveBeenCalledTimes(1);
      expect(observer.disconnect).toHaveBeenCalledTimes(1);
      expect(component.connected()).toBe(false);
    });
  });
});
