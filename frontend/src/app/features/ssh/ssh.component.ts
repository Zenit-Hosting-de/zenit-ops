import {
  ChangeDetectionStrategy,
  Component,
  OnInit,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import {
  ZButton,
  ZDialog,
  ZIcon,
  ZPageHeader,
  ZTabGroup,
  ZTabPanel,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { DevOpsDeepApiService } from '../../core/devops-deep-api.service';
import { WorkstationStateService } from '../../core/stream.service';
import {
  DiscoveredSSHKey,
  SSHExecResult,
  SSHGroup,
  SSHHost,
  SSHKey,
} from '../../core/models';
import { SshGroupsTabComponent } from './ssh-groups-tab.component';
import { SshHostsTabComponent } from './ssh-hosts-tab.component';
import { SshKeysTabComponent } from './ssh-keys-tab.component';
import {
  DEFAULT_SSH_KEY_PATH,
  DEFAULT_SSH_PORT,
  SSHGroupFormDraft,
  SSHHostFormDraft,
  SSHHostHealthSummary,
  SSHKeyGenDraft,
  SSHKeyImportDraft,
  computeFleetSummary,
  computeGroupAssignmentsMap,
  defaultGroupFormDraft,
  defaultHostFormDraft,
  defaultKeyGenDraft,
  defaultKeyImportDraft,
  extractApiError,
  filterLockedKeys,
  groupToFormDraft,
  hostToFormDraft,
  hostsUsingKey,
  parseCsvList,
  toggleIdInList,
} from './ssh-ui.util';

@Component({
  selector: 'app-ssh',
  standalone: true,
  imports: [
    ZPageHeader,
    ZTabGroup,
    ZTabPanel,
    ZButton,
    ZIcon,
    SshHostsTabComponent,
    SshKeysTabComponent,
    SshGroupsTabComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './ssh.component.html',
  styleUrl: './ssh.component.css',
})
export class SshComponent implements OnInit {
  readonly state = inject(WorkstationStateService);
  private readonly api = inject(ApiService);
  private readonly deepApi = inject(DevOpsDeepApiService);
  private readonly router = inject(Router);
  private readonly toast = inject(ZToast);
  private readonly dialog = inject(ZDialog);

  readonly activeTab = signal<string>('hosts');
  readonly loadingAll = signal<boolean>(false);

  // Core data signals
  readonly hosts = signal<SSHHost[]>([]);
  readonly keys = signal<SSHKey[]>([]);
  readonly discoveredKeys = signal<DiscoveredSSHKey[]>([]);
  readonly groups = signal<SSHGroup[]>([]);

  // Tab 1: Host form, Test & Terminal
  readonly editingHostId = signal<string | null>(null);
  readonly savingHost = signal<boolean>(false);
  readonly testingHostId = signal<string | null>(null);
  readonly testingFleet = signal<boolean>(false);
  readonly openingK8sHostId = signal<string | null>(null);
  readonly hostHealth = signal<Record<string, SSHExecResult>>({});
  readonly resettingHostKeyId = signal<string | null>(null);
  readonly lastHostTest = signal<SSHExecResult | null>(null);
  readonly hostForm = signal<SSHHostFormDraft>(defaultHostFormDraft());
  readonly activeHost = signal<SSHHost | null>(null);
  readonly terminalSessionSeq = signal<number>(0);

  readonly lockedKeys = computed<SSHKey[]>(() => filterLockedKeys(this.keys()));
  readonly fleetSummary = computed<SSHHostHealthSummary | null>(() =>
    computeFleetSummary(this.hostHealth()),
  );

  // Tab 2: Key Vault
  readonly assigningKeyId = signal<string | null>(null);
  readonly assignHostSelection = signal<string[]>([]);
  readonly assigningKey = signal<boolean>(false);
  readonly unlockingKeyId = signal<string | null>(null);
  readonly unlockingKey = signal<boolean>(false);
  readonly unlockPassphrase = signal<string>('');
  readonly unlockRememberPassphrase = signal<boolean>(true);
  readonly generatingKey = signal<boolean>(false);
  readonly lastGeneratedKey = signal<SSHKey | null>(null);
  readonly discoveringKeys = signal<boolean>(false);
  readonly registeringKeyPath = signal<string | null>(null);
  readonly importingKey = signal<boolean>(false);
  readonly genForm = signal<SSHKeyGenDraft>(defaultKeyGenDraft());
  readonly importForm = signal<SSHKeyImportDraft>(defaultKeyImportDraft());

  // Tab 3: SSH Groups, Multi-Host Tester & Workspace Assignment
  readonly editingGroupId = signal<string | null>(null);
  readonly savingGroup = signal<boolean>(false);
  readonly groupForm = signal<SSHGroupFormDraft>(defaultGroupFormDraft());

  readonly testGroupId = signal<string>('');
  readonly testHostFilter = signal<string>('');
  readonly testCommand = signal<string>('uptime');
  readonly execRunning = signal<boolean>(false);
  readonly execError = signal<string>('');
  readonly execResults = signal<SSHExecResult[]>([]);

  readonly wsSelectedGroupIds = signal<string[]>([]);
  readonly savingWsGroups = signal<boolean>(false);

  readonly selectedTestGroup = computed<SSHGroup | null>(() => {
    const id = this.testGroupId();
    if (!id) return null;
    return this.groups().find((g) => g.id === id) ?? null;
  });

  readonly groupAssignmentsMap = computed<Record<string, string[]>>(() =>
    computeGroupAssignmentsMap(this.state.workspaces()),
  );

  private lastWorkspaceId: string | null = null;

  constructor() {
    effect(() => {
      const wsId = this.state.selectedWorkspaceIdResolved();
      untracked(() => {
        if (wsId === this.lastWorkspaceId) return;
        this.lastWorkspaceId = wsId;
        const ws = this.state.selectedWorkspace();
        this.wsSelectedGroupIds.set([...(ws?.sshGroups ?? [])]);
      });
    });
  }

  ngOnInit(): void {
    void this.loadAll();
  }

  async loadAll(): Promise<void> {
    this.loadingAll.set(true);
    try {
      const [hRes, kRes, gRes] = await Promise.all([
        this.api.listSSHHosts(),
        this.api.listSSHKeys(),
        this.api.listSSHGroups(),
      ]);
      this.hosts.set(hRes.hosts ?? []);
      this.keys.set(kRes.keys ?? []);
      const grps = gRes.groups ?? [];
      this.groups.set(grps);

      // Keep tester selection valid or auto-select first group
      const curTest = this.testGroupId();
      if (curTest && !grps.some((g) => g.id === curTest)) {
        this.testGroupId.set(grps[0]?.id ?? '');
        this.testHostFilter.set('');
      } else if (!curTest && grps.length > 0) {
        this.testGroupId.set(grps[0].id);
      }
    } catch {
      this.toast.error('SSH-Daten konnten nicht geladen werden.');
    } finally {
      this.loadingAll.set(false);
    }
  }

  async copyToClipboard(text: string, label: string): Promise<void> {
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } catch {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  // --- Tab 1: Hosts & Terminal ---

  patchHostForm(update: Partial<SSHHostFormDraft>): void {
    this.hostForm.update((prev) => ({ ...prev, ...update }));
  }

  toggleHostGroup(groupId: string, checked: boolean): void {
    this.hostForm.update((prev) => ({
      ...prev,
      groupIds: toggleIdInList(prev.groupIds, groupId, checked),
    }));
  }

  startEditHost(h: SSHHost): void {
    this.editingHostId.set(h.id);
    this.hostForm.set(hostToFormDraft(h));
  }

  cancelEditHost(): void {
    this.editingHostId.set(null);
    this.hostForm.set(defaultHostFormDraft());
  }

  async saveHost(): Promise<void> {
    const form = this.hostForm();
    if (!form.name.trim() || !form.host.trim() || !form.user.trim()) {
      this.toast.error('Name, Host und Benutzer sind Pflichtfelder.');
      return;
    }
    this.savingHost.set(true);
    try {
      const payload = {
        name: form.name.trim(),
        host: form.host.trim(),
        port: Number(form.port) || DEFAULT_SSH_PORT,
        user: form.user.trim(),
        keyId: form.keyId.trim(),
        keyPath: form.keyPath.trim() || DEFAULT_SSH_KEY_PATH,
        groupIds: form.groupIds,
        description: form.description.trim(),
      };
      const editId = this.editingHostId();
      if (editId) {
        await this.api.updateSSHHost(editId, payload);
        this.toast.success('SSH-Host aktualisiert.');
      } else {
        await this.api.addSSHHost(payload);
        this.toast.success('SSH-Host gespeichert.');
      }
      this.cancelEditHost();
      await this.loadAll();
    } catch (err) {
      this.toast.error(extractApiError(err, 'Host konnte nicht gespeichert werden.'));
    } finally {
      this.savingHost.set(false);
    }
  }

  async testHost(h: SSHHost): Promise<void> {
    this.testingHostId.set(h.id);
    try {
      const res = await this.api.testSSHHost(h.id);
      this.lastHostTest.set(res);
      this.hostHealth.update((m) => ({ ...m, [h.id]: res }));
      if (res.ok) {
        this.toast.success(`Verbindung zu „${h.name}“ OK (${res.latencyMs} ms).`);
      } else {
        this.toast.error(`Test für „${h.name}“ fehlgeschlagen: ${res.error || 'Unbekannter Fehler'}`);
      }
    } catch (err) {
      this.toast.error(extractApiError(err, `Test für „${h.name}“ fehlgeschlagen.`));
    } finally {
      this.testingHostId.set(null);
    }
  }

  async testAllHosts(): Promise<void> {
    const list = this.hosts();
    if (list.length === 0) return;
    this.testingFleet.set(true);
    try {
      const results = await Promise.allSettled(
        list.map(async (h) => ({ id: h.id, res: await this.api.testSSHHost(h.id) })),
      );
      const next: Record<string, SSHExecResult> = { ...this.hostHealth() };
      let okCount = 0;
      for (const r of results) {
        if (r.status === 'fulfilled') {
          next[r.value.id] = r.value.res;
          if (r.value.res.ok) okCount++;
        }
      }
      this.hostHealth.set(next);
      if (okCount === list.length) {
        this.toast.success(`Fleet-Check: Alle ${okCount}/${list.length} Server online.`);
      } else {
        this.toast.warning(`Fleet-Check: ${okCount}/${list.length} Server online.`);
      }
    } finally {
      this.testingFleet.set(false);
    }
  }

  jumpToUnlockKey(k: SSHKey): void {
    this.activeTab.set('keys');
    this.unlockingKeyId.set(k.id);
    this.unlockPassphrase.set('');
    this.unlockRememberPassphrase.set(true);
  }

  async openInKubernetes(h: SSHHost): Promise<void> {
    this.openingK8sHostId.set(h.id);
    try {
      await this.deepApi.setK8sTransport(h.id);
      this.toast.success(`Kubernetes-Transport auf SSH (${h.name}) gesetzt.`);
      void this.router.navigate(['/kubernetes']);
    } catch (err) {
      this.toast.error(extractApiError(err, `Kubernetes-Transport für „${h.name}“ fehlgeschlagen.`));
    } finally {
      this.openingK8sHostId.set(null);
    }
  }

  async resetHostKey(h: SSHHost): Promise<void> {
    if (this.resettingHostKeyId()) return;
    this.resettingHostKeyId.set(h.id);
    try {
      await this.deepApi.resetHostKey(h.id);
      this.toast.success(
        `Gepinnter Host-Key für „${h.name}“ zurückgesetzt — beim nächsten Verbindungsaufbau wird der Server neu gepinnt.`,
      );
      await this.loadAll();
    } catch (err) {
      this.toast.error(
        extractApiError(err, `Host-Key für „${h.name}“ konnte nicht zurückgesetzt werden.`),
      );
    } finally {
      this.resettingHostKeyId.set(null);
    }
  }

  async deleteHost(h: SSHHost): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Host „${h.name}“ entfernen?`,
        body: `Die Verbindung ${h.user}@${h.host}:${h.port} sowie der zugehörige Host-Eintrag werden dauerhaft entfernt. Aktive Terminal-Sitzungen werden dabei getrennt.`,
        confirmLabel: 'Entfernen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    if (this.activeHost()?.id === h.id) {
      this.activeHost.set(null);
    }
    if (this.editingHostId() === h.id) {
      this.cancelEditHost();
    }
    try {
      await this.api.deleteSSHHost(h.id);
      await this.loadAll();
      this.toast.show(`SSH-Host „${h.name}“ entfernt.`);
    } catch {
      this.toast.error('Entfernen fehlgeschlagen.');
    }
  }

  connectTerminal(h: SSHHost): void {
    this.activeHost.set(h);
    this.terminalSessionSeq.update((seq) => seq + 1);
  }

  // --- Tab 2: SSH Key Vault ---

  patchGenForm(update: Partial<SSHKeyGenDraft>): void {
    this.genForm.update((prev) => ({ ...prev, ...update }));
  }

  patchImportForm(update: Partial<SSHKeyImportDraft>): void {
    this.importForm.update((prev) => ({ ...prev, ...update }));
  }

  async generateKey(): Promise<void> {
    const form = this.genForm();
    if (!form.name.trim()) {
      this.toast.error('Bitte gib einen Namen für den neuen SSH-Key an.');
      return;
    }
    this.generatingKey.set(true);
    try {
      const created = await this.api.generateSSHKey(
        form.name.trim(),
        form.comment.trim(),
        form.passphrase,
        form.savePassphrase,
      );
      this.lastGeneratedKey.set(created);
      this.genForm.set(defaultKeyGenDraft());
      await this.loadAll();
      const suffix = created.hasSavedPassphrase
        ? ' (Passphrase verschlüsselt gespeichert)'
        : created.encrypted
          ? ' (Passphrase im RAM entsperrt)'
          : ' (0600)';
      this.toast.success(`Ed25519 Key „${created.name}“ erstellt${suffix}.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Key-Generierung fehlgeschlagen.'));
    } finally {
      this.generatingKey.set(false);
    }
  }

  async discoverKeys(): Promise<void> {
    this.discoveringKeys.set(true);
    try {
      const res = await this.api.discoverSSHKeys();
      const found = res.keys ?? [];
      this.discoveredKeys.set(found);
      this.toast.show(`${found.length} lokale(r) Key(s) in ~/.ssh gefunden.`);
    } catch {
      this.toast.error('Lokale ~/.ssh Keys konnten nicht gescannt werden.');
    } finally {
      this.discoveringKeys.set(false);
    }
  }

  async registerDiscoveredKey(dk: DiscoveredSSHKey): Promise<void> {
    if (dk.encrypted && !dk.publicKey) {
      this.importForm.set(
        defaultKeyImportDraft({
          name: dk.name,
          path: dk.privateKeyPath,
        }),
      );
      this.toast.show(`Pfad für „${dk.name}“ übernommen — bitte Passphrase im Import-Formular eingeben.`);
      return;
    }
    this.registeringKeyPath.set(dk.privateKeyPath);
    try {
      const created = await this.api.importSSHKey({
        name: dk.name,
        privateKeyPath: dk.privateKeyPath,
      });
      await this.loadAll();
      if (dk.encrypted) {
        this.unlockingKeyId.set(created.id);
        this.unlockPassphrase.set('');
        this.unlockRememberPassphrase.set(true);
        this.toast.success(`Key „${created.name}“ registriert — Passphrase jetzt eingeben & optional speichern.`);
      } else {
        this.toast.success(`Key „${created.name}“ im Vault registriert.`);
      }
    } catch (err) {
      this.toast.error(extractApiError(err, 'Key konnte nicht registriert werden.'));
    } finally {
      this.registeringKeyPath.set(null);
    }
  }

  async importKey(): Promise<void> {
    const form = this.importForm();
    const name = form.name.trim();
    const pem = form.pem.trim();
    const path = form.path.trim();
    const passphrase = form.passphrase;
    const savePassphrase = form.savePassphrase;
    if (!name) {
      this.toast.error('Bitte gib einen Key-Namen an.');
      return;
    }
    if (!pem && !path) {
      this.toast.error('Gib entweder einen lokalen Dateipfad oder einen PEM Private Key an.');
      return;
    }
    this.importingKey.set(true);
    try {
      const created = await this.api.importSSHKey({
        name,
        privateKey: pem || undefined,
        privateKeyPath: pem ? undefined : path,
        passphrase: passphrase || undefined,
        savePassphrase: passphrase ? savePassphrase : false,
      });
      this.importForm.set(defaultKeyImportDraft());
      await this.loadAll();
      const suffix = created.hasSavedPassphrase
        ? ' (Passphrase verschlüsselt gespeichert)'
        : created.unlocked
          ? ' (im RAM entsperrt)'
          : '';
      this.toast.success(`SSH-Key „${created.name}“ importiert${suffix}.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Key-Import fehlgeschlagen.'));
    } finally {
      this.importingKey.set(false);
    }
  }

  toggleUnlockKey(k: SSHKey): void {
    if (this.unlockingKeyId() === k.id) {
      this.cancelUnlockKey();
      return;
    }
    this.unlockingKeyId.set(k.id);
    this.unlockPassphrase.set('');
    this.unlockRememberPassphrase.set(true);
  }

  cancelUnlockKey(): void {
    this.unlockingKeyId.set(null);
    this.unlockPassphrase.set('');
  }

  async submitUnlockKey(k: SSHKey): Promise<void> {
    const passphrase = this.unlockPassphrase();
    if (!passphrase) return;
    this.unlockingKey.set(true);
    try {
      const res = await this.api.unlockSSHKey(k.id, passphrase, this.unlockRememberPassphrase());
      this.cancelUnlockKey();
      await this.loadAll();
      if (res.hasSavedPassphrase) {
        this.toast.success(`SSH-Key „${k.name}“ entsperrt und Passphrase verschlüsselt gespeichert.`);
      } else {
        this.toast.show(`SSH-Key „${k.name}“ im Arbeitsspeicher entsperrt.`);
      }
    } catch (err) {
      this.toast.error(extractApiError(err, 'Passphrase ungültig.'));
    } finally {
      this.unlockingKey.set(false);
    }
  }

  async lockKey(k: SSHKey): Promise<void> {
    try {
      await this.api.lockSSHKey(k.id);
      await this.loadAll();
      this.toast.show(`SSH-Key „${k.name}“ im RAM gesperrt.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Key konnte nicht gesperrt werden.'));
    }
  }

  async deleteSavedPassphrase(k: SSHKey): Promise<void> {
    try {
      await this.api.deleteSSHKeyPassphrase(k.id);
      await this.loadAll();
      this.toast.show(`Gespeicherte Passphrase für „${k.name}“ gelöscht und Key gesperrt.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Gespeicherte Passphrase konnte nicht gelöscht werden.'));
    }
  }

  toggleAssignKey(k: SSHKey): void {
    if (this.assigningKeyId() === k.id) {
      this.assigningKeyId.set(null);
      return;
    }
    this.assigningKeyId.set(k.id);
    this.assignHostSelection.set(hostsUsingKey(this.hosts(), k.id).map((h) => h.id));
  }

  toggleAssignHost(hostId: string, checked: boolean): void {
    this.assignHostSelection.update((cur) => toggleIdInList(cur, hostId, checked));
  }

  selectAllHostsForAssign(): void {
    this.assignHostSelection.set(this.hosts().map((h) => h.id));
  }

  async submitAssignKey(k: SSHKey): Promise<void> {
    const ids = this.assignHostSelection();
    if (ids.length === 0) return;
    this.assigningKey.set(true);
    try {
      const res = await this.api.assignSSHKeyToHosts(k.id, ids);
      await this.loadAll();
      this.assigningKeyId.set(null);
      this.toast.show(`SSH-Key „${k.name}“ auf ${res.count} Server(n) zugewiesen.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Key-Zuweisung fehlgeschlagen.'));
    } finally {
      this.assigningKey.set(false);
    }
  }

  newHostWithKey(k: SSHKey): void {
    this.editingHostId.set(null);
    this.hostForm.update((prev) => ({
      ...prev,
      keyId: k.id,
      keyPath: '',
    }));
    this.activeTab.set('hosts');
    this.toast.show(`Neuer Server nutzt SSH-Key „${k.name}“.`);
  }

  async deleteKey(k: SSHKey): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Key „${k.name}“ löschen?`,
        body: k.managed
          ? `Der verwaltete Private Key (${k.algorithm}) wird unwiderruflich aus dem Key-Vault entfernt. Hosts oder Gruppen, die diesen Key nutzen, verlieren den Zugriff.`
          : `Der Verweis auf den externen SSH-Key (${k.privateKeyPath}) wird aus dem Key-Vault entfernt. Die lokale Schlüsseldatei bleibt unverändert.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    try {
      await this.api.deleteSSHKey(k.id);
      if (this.lastGeneratedKey()?.id === k.id) {
        this.lastGeneratedKey.set(null);
      }
      await this.loadAll();
      this.toast.show(`SSH-Key „${k.name}“ gelöscht.`);
    } catch {
      this.toast.error('SSH-Key konnte nicht gelöscht werden.');
    }
  }

  // --- Tab 3: SSH Groups & Multi-Host Exec ---

  patchGroupForm(update: Partial<SSHGroupFormDraft>): void {
    this.groupForm.update((prev) => ({ ...prev, ...update }));
  }

  toggleGroupHost(hostId: string, checked: boolean): void {
    this.groupForm.update((prev) => ({
      ...prev,
      hostIds: toggleIdInList(prev.hostIds, hostId, checked),
    }));
  }

  startEditGroup(g: SSHGroup): void {
    this.editingGroupId.set(g.id);
    this.groupForm.set(groupToFormDraft(g));
  }

  cancelEditGroup(): void {
    this.editingGroupId.set(null);
    this.groupForm.set(defaultGroupFormDraft());
  }

  async saveGroup(): Promise<void> {
    const form = this.groupForm();
    if (!form.name.trim()) {
      this.toast.error('Bitte gib einen Gruppennamen an.');
      return;
    }
    this.savingGroup.set(true);
    try {
      const saved = await this.api.saveSSHGroup({
        id: this.editingGroupId() ?? undefined,
        name: form.name.trim(),
        description: form.description.trim(),
        defaultKeyId: form.defaultKeyId.trim() || undefined,
        hostIds: form.hostIds,
        accessMode: form.accessMode,
        allowedCommands: parseCsvList(form.allowedCsv),
        blockedCommands: parseCsvList(form.blockedCsv),
      });
      this.cancelEditGroup();
      await this.loadAll();
      this.toast.success(`SSH-Gruppe „${saved.name}“ gespeichert.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'SSH-Gruppe konnte nicht gespeichert werden.'));
    } finally {
      this.savingGroup.set(false);
    }
  }

  async deleteGroup(g: SSHGroup): Promise<void> {
    const confirmed = await firstValueFrom(
      this.dialog.confirm({
        title: `SSH-Gruppe „${g.name}“ löschen?`,
        body: `Die Gruppe (${g.hostIds.length} Host(s), Modus: ${g.accessMode}) und ihre Befehls-Policies werden dauerhaft gelöscht. Bestehende Hosts bleiben erhalten.`,
        confirmLabel: 'Löschen',
        cancelLabel: 'Abbrechen',
        danger: true,
      }),
    );
    if (!confirmed) return;

    if (this.editingGroupId() === g.id) {
      this.cancelEditGroup();
    }
    try {
      await this.api.deleteSSHGroup(g.id);
      await this.loadAll();
      this.toast.show(`SSH-Gruppe „${g.name}“ gelöscht.`);
    } catch {
      this.toast.error('SSH-Gruppe konnte nicht gelöscht werden.');
    }
  }

  selectGroupForTester(g: SSHGroup): void {
    this.testGroupId.set(g.id);
    this.testHostFilter.set('');
    this.execError.set('');
    this.execResults.set([]);
    this.toast.show(`Gruppe „${g.name}“ für den Befehlstester ausgewählt.`);
  }

  onTestGroupChange(groupId: string): void {
    this.testGroupId.set(groupId);
    this.testHostFilter.set('');
    this.execError.set('');
  }

  async runGroupCommand(): Promise<void> {
    const gid = this.testGroupId();
    const cmd = this.testCommand().trim();
    if (!gid) {
      this.toast.error('Bitte wähle zuerst eine SSH-Gruppe aus.');
      return;
    }
    if (!cmd) {
      this.toast.error('Bitte gib einen Befehl ein.');
      return;
    }
    this.execRunning.set(true);
    this.execError.set('');
    this.execResults.set([]);
    try {
      const res = await this.api.execSSHGroup(gid, cmd, this.testHostFilter());
      const list = res.results ?? [];
      this.execResults.set(list);
      const okCount = list.filter((r) => r.ok).length;
      if (list.length === 0) {
        this.toast.show('Diese SSH-Gruppe enthält noch keine Hosts.');
      } else if (okCount === list.length) {
        this.toast.success(`Befehl auf ${okCount}/${list.length} Hosts erfolgreich ausgeführt.`);
      } else {
        this.toast.show(`Ausführung abgeschlossen: ${okCount}/${list.length} Hosts OK.`);
      }
    } catch (err) {
      const msg = extractApiError(err, 'Gruppen-Befehl fehlgeschlagen.');
      this.execError.set(msg);
      this.toast.error(msg);
    } finally {
      this.execRunning.set(false);
    }
  }

  // --- Workspace SSH Group Assignment ---

  toggleWorkspaceGroup(groupId: string, checked: boolean): void {
    this.wsSelectedGroupIds.update((prev) => toggleIdInList(prev, groupId, checked));
  }

  async saveWorkspaceGroups(): Promise<void> {
    const ws = this.state.selectedWorkspace();
    if (!ws) return;
    this.savingWsGroups.set(true);
    try {
      await this.api.setWorkspaceSSHGroups(ws.id, this.wsSelectedGroupIds());
      await this.state.refreshWorkspaces();
      this.toast.success(`SSH-Freigaben für „${ws.name}“ gespeichert.`);
    } catch (err) {
      this.toast.error(extractApiError(err, 'Workspace-Freigaben konnten nicht gespeichert werden.'));
    } finally {
      this.savingWsGroups.set(false);
    }
  }
}
