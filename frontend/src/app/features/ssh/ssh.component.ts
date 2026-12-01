import { ChangeDetectionStrategy, Component, OnDestroy, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPageHeader,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { AuthService } from '../../core/auth.service';
import { SSHHost } from '../../core/models';

@Component({
  selector: 'app-ssh',
  imports: [
    FormsModule,
    ZPageHeader,
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZField,
    ZInput,
    ZTableContainer,
    ZTable,
    ZAlert,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <z-page-header
      title="SSH-Client & Host-Verwaltung"
      sub="Persistente Server-Profile in ~/.zenit-ops/hosts.json (ausschließlich SSH-Key-Authentifizierung) + WebSocket-Terminal-Basis"
    />

    <z-alert status="info" title="Nur SSH-Key-Authentifizierung">
      Zenit Ops speichert niemals Passwörter im Klartext. Gib den lokalen Pfad zu deinem privaten SSH-Key an (z. B. ~/.ssh/id_ed25519).
    </z-alert>

    <z-panel title="Neuen SSH-Host anlegen">
      <form class="z-stack" (ngSubmit)="addHost()">
        <div class="ops-form-row">
          <z-field label="Anzeigename" for="ssh-name">
            <input zInput id="ssh-name" name="name" [(ngModel)]="name" placeholder="Prod Node 01" />
          </z-field>
          <z-field label="Host / IP" for="ssh-host">
            <input zInput id="ssh-host" name="host" [mono]="true" [(ngModel)]="host" placeholder="10.0.10.5" />
          </z-field>
          <z-field label="Port" for="ssh-port">
            <input zInput id="ssh-port" name="port" type="number" [mono]="true" [(ngModel)]="port" />
          </z-field>
          <z-field label="Benutzer" for="ssh-user">
            <input zInput id="ssh-user" name="user" [mono]="true" [(ngModel)]="user" placeholder="deploy" />
          </z-field>
          <z-field label="SSH-Key-Pfad" for="ssh-key">
            <input zInput id="ssh-key" name="keyPath" [mono]="true" [(ngModel)]="keyPath" placeholder="~/.ssh/id_ed25519" />
          </z-field>
        </div>
        <div>
          <button zBtn="primary" type="submit">
            <z-icon name="add" size="sm" />
            Host speichern
          </button>
        </div>
      </form>
    </z-panel>

    <z-panel title="Gespeicherte Hosts">
      <z-table-container ariaLabel="SSH Hosts">
        <table zTable>
          <thead>
            <tr>
              <th>Name</th>
              <th>Verbindung</th>
              <th>Key-Pfad</th>
              <th>Aktionen</th>
            </tr>
          </thead>
          <tbody>
            @if (hosts().length === 0) {
              <tr>
                <td colspan="4" class="z-muted">Noch keine SSH-Hosts gespeichert.</td>
              </tr>
            } @else {
              @for (h of hosts(); track h.id) {
                <tr>
                  <td class="title-sm">{{ h.name }}</td>
                  <td class="z-mono">{{ h.user }}&#64;{{ h.host }}:{{ h.port }}</td>
                  <td class="z-mono caption">{{ h.keyPath }}</td>
                  <td>
                    <div class="z-cluster">
                      <button zBtn="primary" size="sm" (click)="connectTerminal(h)">Terminal öffnen</button>
                      <button zBtn="danger" size="sm" (click)="deleteHost(h)">Entfernen</button>
                    </div>
                  </td>
                </tr>
              }
            }
          </tbody>
        </table>
      </z-table-container>
    </z-panel>

    @if (activeHost(); as ah) {
      <z-panel [title]="'WebSocket-Terminal — ' + ah.name + ' (' + ah.user + '@' + ah.host + ')'">
        <div class="z-cluster" zPanelActions>
          <z-badge [status]="connected() ? 'success' : 'neutral'" [dot]="true">
            {{ connected() ? 'Verbunden' : 'Getrennt' }}
          </z-badge>
          <button zBtn="danger" size="sm" (click)="disconnectTerminal()">Trennen</button>
        </div>

        <div class="ops-terminal">
          <pre class="ops-terminal__out mono-sm">{{ terminalOutput() }}</pre>
          <form class="ops-inline-input" (ngSubmit)="sendCommand()">
            <input
              zInput
              [mono]="true"
              name="cmdInput"
              [(ngModel)]="cmdInput"
              [disabled]="!connected()"
              placeholder="Befehl eingeben und Enter drücken..."
            />
            <button zBtn="primary" size="sm" type="submit" [disabled]="!connected()">Senden</button>
          </form>
        </div>
      </z-panel>
    }
  `,
})
export class SshComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly auth = inject(AuthService);
  private readonly toast = inject(ZToast);

  readonly hosts = signal<SSHHost[]>([]);
  readonly activeHost = signal<SSHHost | null>(null);
  readonly connected = signal<boolean>(false);
  readonly terminalOutput = signal<string>('');

  name = '';
  host = '';
  port = 22;
  user = 'root';
  keyPath = '~/.ssh/id_ed25519';
  cmdInput = '';

  private socket: WebSocket | null = null;

  ngOnInit(): void {
    void this.loadHosts();
  }

  ngOnDestroy(): void {
    this.disconnectTerminal();
  }

  async loadHosts(): Promise<void> {
    try {
      const res = await this.api.listSSHHosts();
      this.hosts.set(res.hosts ?? []);
    } catch {
      this.toast.error('SSH-Hosts konnten nicht geladen werden.');
    }
  }

  async addHost(): Promise<void> {
    if (!this.name.trim() || !this.host.trim() || !this.user.trim()) {
      this.toast.error('Name, Host und Benutzer sind Pflichtfelder.');
      return;
    }
    try {
      await this.api.addSSHHost({
        name: this.name.trim(),
        host: this.host.trim(),
        port: Number(this.port) || 22,
        user: this.user.trim(),
        keyPath: this.keyPath.trim() || '~/.ssh/id_ed25519',
      });
      this.name = '';
      this.host = '';
      await this.loadHosts();
      this.toast.success('SSH-Host gespeichert.');
    } catch {
      this.toast.error('Host konnte nicht gespeichert werden.');
    }
  }

  async deleteHost(h: SSHHost): Promise<void> {
    if (this.activeHost()?.id === h.id) {
      this.disconnectTerminal();
      this.activeHost.set(null);
    }
    try {
      await this.api.deleteSSHHost(h.id);
      await this.loadHosts();
      this.toast.show(`SSH-Host „${h.name}“ entfernt.`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  connectTerminal(h: SSHHost): void {
    this.disconnectTerminal();
    this.activeHost.set(h);
    this.terminalOutput.set(`# Öffne WebSocket zu /api/ssh/${h.id}/ws ...\n`);

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const tok = this.auth.token();
    const qs = tok ? `?token=${encodeURIComponent(tok)}` : '';
    const url = `${proto}//${window.location.host}/api/ssh/${encodeURIComponent(h.id)}/ws${qs}`;
    const ws = new WebSocket(url);
    this.socket = ws;

    ws.onopen = () => {
      this.connected.set(true);
    };

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data) as { type: string; data?: string };
        if (msg.type === 'output') {
          this.terminalOutput.update((prev) => prev + (msg.data ?? ''));
        } else if (msg.type === 'status') {
          this.terminalOutput.update((prev) => prev + `[status] ${msg.data ?? ''}\n`);
        } else if (msg.type === 'error') {
          this.terminalOutput.update((prev) => prev + `[error] ${msg.data ?? ''}\n`);
        }
      } catch {
        this.terminalOutput.update((prev) => prev + String(evt.data));
      }
    };

    ws.onclose = () => {
      this.connected.set(false);
      this.terminalOutput.update((prev) => prev + '\n[Verbindung geschlossen]\n');
    };
  }

  sendCommand(): void {
    if (!this.socket || !this.connected()) return;
    this.socket.send(JSON.stringify({ type: 'input', data: this.cmdInput + '\n' }));
    this.cmdInput = '';
  }

  disconnectTerminal(): void {
    if (this.socket) {
      this.socket.close();
      this.socket = null;
    }
    this.connected.set(false);
  }
}
