import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnDestroy,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { AuthService } from '../../core/auth.service';
import { SSHHost } from '../../core/models';
import {
  SSHTerminalSize,
  TERMINAL_DEFAULT_COLS,
  TERMINAL_DEFAULT_ROWS,
  buildTerminalWsUrl,
  capTerminalScrollback,
  computeTerminalGrid,
  nextHistoryStep,
  parseTerminalWsMessage,
  pushCommandHistory,
  sanitizeTerminalChunk,
} from './ssh-ui.util';

@Component({
  selector: 'app-ssh-terminal-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZIcon,
    ZAlert,
    ZInput,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh-terminal-panel.component.html',
  styleUrl: './ssh-terminal-panel.component.css',
})
export class SshTerminalPanelComponent implements OnDestroy {
  private readonly auth = inject(AuthService);
  private readonly toast = inject(ZToast);

  private readonly terminalOutRef = viewChild<ElementRef<HTMLPreElement>>('terminalOut');

  readonly host = input.required<SSHHost>();
  readonly sessionSeq = input.required<number>();
  readonly copyRequested = output<{ text: string; label: string }>();

  readonly connected = signal<boolean>(false);
  readonly terminalOutput = signal<string>('');
  readonly terminalAutoScroll = signal<boolean>(true);
  readonly terminalCols = signal<number>(TERMINAL_DEFAULT_COLS);
  readonly terminalRows = signal<number>(TERMINAL_DEFAULT_ROWS);
  readonly terminalExitCode = signal<number | null>(null);
  readonly terminalExitMessage = signal<string>('');
  readonly connectionError = signal<string>('');
  readonly cmdInput = signal<string>('');

  private commandHistory: string[] = [];
  private historyIndex = -1;
  private historyDraft = '';
  private terminalProgrammaticScroll = false;
  private socket: WebSocket | null = null;
  private connectSeq = 0;
  private lastSessionSeq = 0;
  private destroyed = false;
  private resizeObserver: ResizeObserver | null = null;
  private resizeTimer: ReturnType<typeof setTimeout> | null = null;
  private lastSentCols = 0;
  private lastSentRows = 0;
  private readonly onWindowResize = (): void => {
    this.scheduleTerminalResize();
  };

  constructor() {
    effect(() => {
      const target = this.host();
      const seq = this.sessionSeq();
      if (seq <= 0 || seq === this.lastSessionSeq) return;
      this.lastSessionSeq = seq;
      untracked(() => {
        void this.connect(target);
      });
    });
  }

  ngOnDestroy(): void {
    this.destroyed = true;
    this.disconnect();
  }

  async connect(h: SSHHost): Promise<void> {
    this.disconnect();
    const seq = ++this.connectSeq;
    this.terminalExitCode.set(null);
    this.terminalExitMessage.set('');
    this.connectionError.set('');
    this.terminalAutoScroll.set(true);
    this.commandHistory = [];
    this.historyIndex = -1;
    this.historyDraft = '';
    this.cmdInput.set('');
    this.terminalOutput.set(`# Öffne WebSocket zu /api/ssh/${h.id}/ws ...\n`);

    const initialSize = this.measureTerminalSize();
    this.terminalCols.set(initialSize.cols);
    this.terminalRows.set(initialSize.rows);

    let ticket = '';
    if (!this.auth.isLocal()) {
      try {
        const rawTicket = await this.auth.requestStreamTicket();
        ticket = typeof rawTicket === 'string' ? rawTicket.trim() : '';
      } catch {
        ticket = '';
      }
      if (seq !== this.connectSeq || this.destroyed || !this.auth.authenticated()) {
        return;
      }
      if (!ticket) {
        const msg =
          'Stream-Ticket konnte nicht angefordert werden. WebSocket-Verbindung wurde aus Sicherheitsgründen abgebrochen.';
        this.connected.set(false);
        this.connectionError.set(msg);
        this.appendTerminalOutput(`[error] ${msg}\n`);
        this.toast.error(msg);
        return;
      }
    }

    const url = buildTerminalWsUrl(
      window.location.protocol,
      window.location.host,
      h.id,
      initialSize,
      ticket,
    );
    const ws = new WebSocket(url);
    this.socket = ws;

    let receivedExitFrame = false;

    ws.onopen = () => {
      if (this.socket !== ws) return;
      this.connected.set(true);
      this.lastSentCols = 0;
      this.lastSentRows = 0;
      // Measure after Angular renders the terminal container, then observe container resizes.
      requestAnimationFrame(() => {
        if (this.socket !== ws) return;
        this.sendTerminalResize(true);
        this.startTerminalResizeObserver();
      });
    };

    ws.onmessage = (evt: MessageEvent) => {
      if (this.socket !== ws) return;
      const msg = parseTerminalWsMessage(evt.data);
      if (!msg) {
        this.appendTerminalOutput(String(evt.data));
        return;
      }
      if (msg.type === 'output') {
        this.appendTerminalOutput(msg.data ?? '');
      } else if (msg.type === 'status') {
        this.appendTerminalOutput(`[status] ${msg.data ?? ''}\n`);
      } else if (msg.type === 'error') {
        this.appendTerminalOutput(`[error] ${msg.data ?? ''}\n`);
      } else if (msg.type === 'exit') {
        receivedExitFrame = true;
        const code = typeof msg.exitCode === 'number' && Number.isFinite(msg.exitCode)
          ? msg.exitCode
          : 0;
        const statusMsg =
          (msg.data ?? '').trim() || `SSH-Sitzung beendet (Exit-Code ${code})`;
        this.terminalExitCode.set(code);
        this.terminalExitMessage.set(statusMsg);
        this.connected.set(false);
        this.stopTerminalResizeObserver();
        this.appendTerminalOutput(`\n[exit ${code}] ${statusMsg}\n`);
        if (code === 0) {
          this.toast.show(statusMsg);
        } else {
          this.toast.error(statusMsg);
        }
      }
    };

    ws.onerror = () => {
      if (this.socket !== ws) return;
      this.appendTerminalOutput('\n[error] WebSocket-Verbindungsfehler aufgetreten.\n');
    };

    ws.onclose = () => {
      if (this.socket !== ws) return;
      this.stopTerminalResizeObserver();
      this.connected.set(false);
      this.socket = null;
      if (!receivedExitFrame) {
        this.appendTerminalOutput('\n[Verbindung geschlossen]\n');
      }
    };
  }

  onTerminalInputKeydown(event: KeyboardEvent): void {
    const direction = event.key === 'ArrowUp' ? 'up' : event.key === 'ArrowDown' ? 'down' : null;
    if (!direction) return;
    const step = nextHistoryStep(
      this.commandHistory,
      this.historyIndex,
      this.historyDraft,
      this.cmdInput(),
      direction,
    );
    if (!step) return;
    event.preventDefault();
    this.historyIndex = step.index;
    this.historyDraft = step.draft;
    this.cmdInput.set(step.value);
  }

  sendCommand(): void {
    if (!this.socket || !this.connected() || this.socket.readyState !== WebSocket.OPEN) return;
    const raw = this.cmdInput();
    this.commandHistory = pushCommandHistory(this.commandHistory, raw);
    this.historyIndex = -1;
    this.historyDraft = '';
    this.socket.send(JSON.stringify({ type: 'input', data: raw + '\n' }));
    this.cmdInput.set('');
    this.terminalAutoScroll.set(true);
    this.scrollTerminalToBottom(true);
  }

  sendCtrlC(): void {
    this.sendControlSequence('\x03', 'Ctrl+C');
  }

  sendCtrlD(): void {
    this.sendControlSequence('\x04', 'Ctrl+D');
  }

  toggleTerminalAutoScroll(): void {
    const next = !this.terminalAutoScroll();
    this.terminalAutoScroll.set(next);
    if (next) {
      this.scrollTerminalToBottom(true);
    }
  }

  onCopyOutput(): void {
    this.copyRequested.emit({ text: this.terminalOutput(), label: 'Terminal-Ausgabe' });
  }

  onTerminalScroll(): void {
    const el = this.terminalOutRef()?.nativeElement;
    if (!el || this.terminalProgrammaticScroll) return;
    const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const nearBottom = distanceToBottom <= 24;
    if (!nearBottom && this.terminalAutoScroll()) {
      this.terminalAutoScroll.set(false);
    } else if (nearBottom && !this.terminalAutoScroll()) {
      this.terminalAutoScroll.set(true);
    }
  }

  clearTerminalOutput(): void {
    this.terminalOutput.set('');
  }

  disconnect(): void {
    this.connectSeq++;
    this.stopTerminalResizeObserver();
    const prev = this.socket;
    this.socket = null;
    if (prev) {
      prev.onopen = null;
      prev.onmessage = null;
      prev.onerror = null;
      prev.onclose = null;
      try {
        prev.close();
      } catch {
        // ignore close errors on already-closed sockets
      }
    }
    this.connected.set(false);
    this.connectionError.set('');
  }

  private sendControlSequence(seq: string, label: string): void {
    if (!this.socket || !this.connected() || this.socket.readyState !== WebSocket.OPEN) return;
    this.socket.send(JSON.stringify({ type: 'input', data: seq }));
    this.terminalAutoScroll.set(true);
    this.scrollTerminalToBottom(true);
    this.toast.show(`${label} an SSH-Sitzung gesendet.`);
  }

  private appendTerminalOutput(chunk: string): void {
    if (!chunk) return;
    const clean = sanitizeTerminalChunk(chunk);
    if (!clean) return;
    this.terminalOutput.update((prev) => capTerminalScrollback(prev + clean));
    if (this.terminalAutoScroll()) {
      this.scrollTerminalToBottom();
    }
  }

  private scrollTerminalToBottom(force = false): void {
    if (!force && !this.terminalAutoScroll()) return;
    requestAnimationFrame(() => {
      const el = this.terminalOutRef()?.nativeElement;
      if (!el) return;
      this.terminalProgrammaticScroll = true;
      el.scrollTop = el.scrollHeight;
      requestAnimationFrame(() => {
        this.terminalProgrammaticScroll = false;
      });
    });
  }

  private measureTerminalSize(): SSHTerminalSize {
    const el = this.terminalOutRef()?.nativeElement;
    if (!el || el.clientWidth <= 0 || el.clientHeight <= 0) {
      return { cols: TERMINAL_DEFAULT_COLS, rows: TERMINAL_DEFAULT_ROWS };
    }
    const style = window.getComputedStyle(el);
    const padX =
      (Number.parseFloat(style.paddingLeft) || 0) + (Number.parseFloat(style.paddingRight) || 0);
    const padY =
      (Number.parseFloat(style.paddingTop) || 0) + (Number.parseFloat(style.paddingBottom) || 0);
    const fontSize = Number.parseFloat(style.fontSize) || 13;
    const rawLineHeight = Number.parseFloat(style.lineHeight);
    return computeTerminalGrid(el.clientWidth, el.clientHeight, padX, padY, fontSize, rawLineHeight);
  }

  private sendTerminalResize(force = false): void {
    const ws = this.socket;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;

    const { cols, rows } = this.measureTerminalSize();
    this.terminalCols.set(cols);
    this.terminalRows.set(rows);
    if (!force && cols === this.lastSentCols && rows === this.lastSentRows) {
      return;
    }
    this.lastSentCols = cols;
    this.lastSentRows = rows;
    try {
      ws.send(JSON.stringify({ type: 'resize', cols, rows }));
    } catch {
      // ignore transient resize send failures
    }
  }

  private scheduleTerminalResize(): void {
    if (this.resizeTimer) {
      clearTimeout(this.resizeTimer);
    }
    this.resizeTimer = setTimeout(() => {
      this.resizeTimer = null;
      this.sendTerminalResize(false);
    }, 120);
  }

  private startTerminalResizeObserver(): void {
    this.stopTerminalResizeObserver();
    window.addEventListener('resize', this.onWindowResize);
    const el = this.terminalOutRef()?.nativeElement;
    if (el && typeof ResizeObserver !== 'undefined') {
      this.resizeObserver = new ResizeObserver(() => {
        this.scheduleTerminalResize();
      });
      this.resizeObserver.observe(el);
    }
  }

  private stopTerminalResizeObserver(): void {
    if (this.resizeTimer) {
      clearTimeout(this.resizeTimer);
      this.resizeTimer = null;
    }
    if (this.resizeObserver) {
      this.resizeObserver.disconnect();
      this.resizeObserver = null;
    }
    window.removeEventListener('resize', this.onWindowResize);
  }
}
