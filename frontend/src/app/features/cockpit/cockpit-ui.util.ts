import { ZAlertStatus, ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import {
  AgentBriefReport,
  ContextPressure,
  DetectedSolutionGroup,
  DirEntry,
  DoctorReport,
  LayerConfig,
  PipelineRun,
  ProjectTask,
  ProviderStatus,
  QualityReport,
  Workspace,
  WorkspaceAuditReport,
  WorkspaceBundle,
} from '../../core/models';
import { SelfDevStatus } from '../../core/selfdev.models';

export type CockpitQuickMode = 'pipeline' | 'prompt' | 'task';

export const QUICK_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'pipeline', label: 'Pipeline' },
  { value: 'prompt', label: 'Agent-Prompt' },
  { value: 'task', label: 'Quick-Task' },
];

export interface SpecialistShortcut {
  id: 'security-auditor' | 'code-quality' | 'performance-analyst' | 'ui-ux-reviewer' | 'api-architect';
  title: string;
  tagline: string;
  icon: string;
  badge: string;
  badgeStatus: ZBadgeStatus;
  defaultPrompt: string;
}

export interface QuickNavTile {
  id: string;
  icon: string;
  title: string;
  description: string;
  route: string;
  queryParams?: Record<string, string>;
  badge?: string;
  badgeStatus?: ZBadgeStatus;
}

export interface CliCommandItem {
  command: string;
  description: string;
}

export interface DailyLoopStep {
  step: string;
  title: string;
  detail: string;
}

export interface SetupGap {
  id: string;
  label: string;
}

export const SPECIALIST_AUDITS: readonly SpecialistShortcut[] = [
  {
    id: 'security-auditor',
    title: 'Security-Auditor',
    tagline: 'OWASP Top 10, Secrets, Auth & Injection',
    icon: 'shield',
    badge: 'AppSec',
    badgeStatus: 'danger',
    defaultPrompt:
      'Führe eine vollständige Sicherheitsanalyse (OWASP Top 10, Secrets, Auth/Session, CORS/CSRF/SSRF, Path-Traversal & Injection) für diesen Workspace durch. Liefere priorisierte Findings (CRITICAL/HIGH/MEDIUM/LOW) mit Datei:Zeile und Fix-Vorschlag.',
  },
  {
    id: 'code-quality',
    title: 'Code-Qualität',
    tagline: 'Komplexität, Clones, Zyklen & Error-Handling',
    icon: 'verified',
    badge: 'Quality',
    badgeStatus: 'info',
    defaultPrompt:
      'Analysiere Code-Qualität, zyklomatische Komplexität, Duplikate/Clones, Architektur-Zyklen, Dead Code und Fehlerbehandlung in diesem Workspace. Liefere konkrete Refactoring-Prioritäten mit Datei:Zeile.',
  },
  {
    id: 'performance-analyst',
    title: 'Performance',
    tagline: 'Hotspots, Latenz, Memory & Bundle-Größe',
    icon: 'speed',
    badge: 'Perf',
    badgeStatus: 'warning',
    defaultPrompt:
      'Identifiziere Performance-Engpässe, N+1-Abfragen, unnötige Re-Renders, Speicher-Hotspots und Build-/Bundle-Bremsen. Liefere messbare Optimierungsvorschläge mit Datei:Zeile.',
  },
  {
    id: 'ui-ux-reviewer',
    title: 'UI/UX-Review',
    tagline: 'A11y, Kontrast, Layout & Design-Konsistenz',
    icon: 'palette',
    badge: 'UI/UX',
    badgeStatus: 'success',
    defaultPrompt:
      'Prüfe die Benutzeroberfläche auf Barrierefreiheit (A11y), Responsive-Verhalten, klare visuelle Hierarchie, Design-Token-Konsistenz und Bedienbarkeit. Nenne konkrete UI-Verbesserungen mit Datei:Zeile.',
  },
  {
    id: 'api-architect',
    title: 'API-Architekt',
    tagline: 'Endpoints, Contract-Drift & Schema-Hygiene',
    icon: 'api',
    badge: 'API',
    badgeStatus: 'info',
    defaultPrompt:
      'Prüfe alle Backend-Routen, Frontend-API-Aufrufe, Contract-Drift, Fehlercodes, Validierung und Rückwärtskompatibilität. Liefere konkrete Schnittstellen-Findings mit Datei:Zeile.',
  },
];

export const COMPACT_NAV_TILES: readonly QuickNavTile[] = [
  {
    id: 'mission-control',
    icon: 'hub',
    title: 'Mission Control',
    description: 'Live-Agenten-Chat, Stream & Job-Steuerung',
    route: '/mission-control',
    badge: 'Live',
    badgeStatus: 'info',
  },
  {
    id: 'pipelines',
    icon: 'alt_route',
    title: 'Multi-Repo Pipelines',
    description: 'Koordinierte Layer-Runs & Linked PRs',
    route: '/pipelines',
    badge: 'Flow',
    badgeStatus: 'info',
  },
  {
    id: 'env-setup',
    icon: 'auto_awesome',
    title: 'KI-Umgebung & MCPs',
    description: 'Stack-Erkennung & Auto-MCP-Provisionierung',
    route: '/env-setup',
    badge: 'Auto-MCP',
    badgeStatus: 'success',
  },
  {
    id: 'tasks',
    icon: 'view_kanban',
    title: 'Task-Board',
    description: 'Sprint-Queue mit 1-Klick-Agentenstart',
    route: '/tasks',
    badge: 'Kanban',
    badgeStatus: 'neutral',
  },
];

export const DAILY_LOOP_STEPS: readonly DailyLoopStep[] = [
  {
    step: '1',
    title: 'Repo optimieren',
    detail: 'Code Knowledge Graph, .agentignore, Contracts & .agent/HANDOFF.md mit 1 Klick aufbauen.',
  },
  {
    step: '2',
    title: 'Spezialist / Pipeline starten',
    detail: 'Gezielt im Subagent-Studio, Mission-Control-Chat oder als Multi-Repo-Pipeline umsetzen.',
  },
  {
    step: '3',
    title: 'Kontext-Wächter & Handoff',
    detail: 'Bei hohem Kontext-Druck per 1 Klick komprimieren und ohne Qualitätsverlust frisch weiterarbeiten.',
  },
  {
    step: '4',
    title: 'Quality Gate & Linked PRs',
    detail: 'Tests & Builds je Repository prüfen und Änderungen direkt im Git Studio oder als PR abschließen.',
  },
];

export const CLI_COMMANDS: readonly CliCommandItem[] = [
  {
    command: 'zenit-ops doctor',
    description: 'Prüft Provider-CLIs, Git, Daemon-Status und Projekt-Gesundheit',
  },
  {
    command: 'zenit-ops optimize . --hook',
    description: 'Richtet AI-Readiness, Graph, .agentignore und Git-Hook lokal ein',
  },
  {
    command: 'zenit-ops graph .',
    description: 'Baut den Code Knowledge Graph für das aktuelle Repository neu auf',
  },
  {
    command: 'zenit-ops handoff .',
    description: 'Erzeugt ein frisches .agent/HANDOFF.md für kompakte Sessions',
  },
];

const numberFmt = new Intl.NumberFormat('de-DE');
const decimalFmt = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 0,
  maximumFractionDigits: 1,
});
const currencyFmt = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

export function isCockpitQuickMode(value: string): value is CockpitQuickMode {
  return value === 'pipeline' || value === 'prompt' || value === 'task';
}

export function isOrchestratorLayer(layer: LayerConfig): boolean {
  const role = (layer.role ?? '').trim().toLowerCase();
  const id = (layer.id ?? '').trim().toLowerCase();
  return role === 'orchestrator' || role === 'hub' || role === 'controller' || id === 'steuerer';
}

export function defaultQuickLayerId(layers: readonly LayerConfig[]): string {
  if (layers.length === 0) return '';
  const hub = layers.find((l) => isOrchestratorLayer(l));
  if (hub) return hub.id;
  const backend = layers.find((l) => (l.role ?? '').trim().toLowerCase() === 'backend');
  if (backend) return backend.id;
  return layers[0].id;
}

export function quickComposerPlaceholder(mode: CockpitQuickMode, isHubSelected: boolean): string {
  switch (mode) {
    case 'pipeline':
      return isHubSelected
        ? 'Ticket oder Cross-Repo-Feature für den Steuerer-Hub beschreiben (Strg+Enter zum Starten)…'
        : 'Ticket oder Aufgabe für die Pipeline beschreiben (Strg+Enter zum Starten)…';
    case 'prompt':
      return 'Direkte Anweisung an den Agenten oder Steuerer eingeben (Strg+Enter zum Starten)…';
    case 'task':
      return 'Aufgabe fürs Sprint-Board — Zeile 1 = Titel, weitere Zeilen = Beschreibung (Strg+Enter)…';
  }
}

export function quickSubmitLabel(mode: CockpitQuickMode): string {
  return mode === 'task' ? 'Anlegen' : 'Starten';
}

export function quickSubmitIcon(mode: CockpitQuickMode): string {
  switch (mode) {
    case 'pipeline':
      return 'alt_route';
    case 'task':
      return 'add_task';
    default:
      return 'play_arrow';
  }
}

export function quickTargetHint(
  mode: CockpitQuickMode,
  layer: LayerConfig | undefined,
  workspaceName: string,
): string {
  if (mode === 'task') {
    return layer ? `Task-Board · Layer ${layer.name}` : 'Task-Board · Gesamt-Projekt';
  }
  if (layer) {
    return isOrchestratorLayer(layer)
      ? `Steuerer-Hub (${layer.name}) plant & delegiert`
      : `Ziel: ${layer.name}`;
  }
  return `Master-Orchestrator (${workspaceName || 'Workspace'})`;
}

export function parseQuickTaskInput(text: string): { title: string; description?: string } {
  const lines = text.trim().split('\n');
  const title = (lines[0] ?? '').trim();
  const description = lines.slice(1).join('\n').trim() || undefined;
  return { title, description };
}

export function filterActivePipelineRuns(
  fetched: readonly PipelineRun[],
  live: readonly PipelineRun[],
): PipelineRun[] {
  const merged = new Map<string, PipelineRun>();
  for (const run of fetched) {
    merged.set(run.id, run);
  }
  for (const run of live) {
    merged.set(run.id, run);
  }
  return Array.from(merged.values()).filter((r) => {
    const status = String(r.status ?? '').toUpperCase();
    return status === 'RUNNING' || status === 'AWAITING_APPROVAL' || status === 'QUEUED';
  });
}

export function needsSteuererHub(ws: Workspace | null): boolean {
  if (!ws) return false;
  const layers = ws.layers ?? [];
  if (layers.length < 2) return false;
  return !layers.some((l) => isOrchestratorLayer(l));
}

export function computeSetupGaps(
  ws: Workspace | null,
  audit: WorkspaceAuditReport | null,
  needsHubHint: boolean,
): SetupGap[] {
  if (!ws) return [];
  const gaps: SetupGap[] = [];
  if (!ws.hasAgentDir) {
    gaps.push({ id: 'agent-dir', label: '.agent/ Standard fehlt' });
  }
  if (audit !== null && audit.averageScore < 75) {
    gaps.push({ id: 'readiness', label: `AI-Readiness ${audit.averageScore}/100` });
  }
  if (needsHubHint) {
    gaps.push({ id: 'hub', label: 'Steuerer-Hub noch nicht aktiv' });
  }
  return gaps;
}

export function detectMCPTargetClients(providers: readonly ProviderStatus[]): string[] {
  const clients = ['agents', 'cursor'];
  for (const p of providers) {
    if (!p.found) continue;
    if (p.id === 'antigravity' && !clients.includes('antigravity')) clients.push('antigravity');
    if (p.id === 'gemini-cli' && !clients.includes('gemini_cli')) clients.push('gemini_cli');
    if (p.id === 'codex' && !clients.includes('codex')) clients.push('codex');
  }
  return clients;
}

export function buildExpressSolutionLayers(
  grp: DetectedSolutionGroup,
  preferredProvider: string,
): LayerConfig[] {
  const isAgy = preferredProvider === 'antigravity';
  const usedIds = new Set<string>();
  const makeId = (entry: DirEntry): string => {
    const role = (entry.suggestedRole ?? 'service').toLowerCase();
    if (role === 'daemon' && !usedIds.has('daemon') && entry.name.toLowerCase().includes('daemon')) {
      usedIds.add('daemon');
      return 'daemon';
    }
    const base = entry.name.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-|-$/g, '') || role;
    let cand = base;
    let n = 2;
    while (usedIds.has(cand)) cand = `${base}-${n++}`;
    usedIds.add(cand);
    return cand;
  };

  const spokeMeta = grp.repos.map((r) => ({
    entry: r,
    id: makeId(r),
    role: (r.suggestedRole ?? 'service').toLowerCase(),
  }));
  const uiIds = spokeMeta.filter((s) => s.role === 'ui-lib').map((s) => s.id);
  const spokeIds = spokeMeta.map((s) => s.id);

  return [
    {
      id: 'steuerer',
      name: 'Hub Orchestrator',
      role: 'orchestrator',
      agentProfile: 'architect',
      access: 'read-only',
      path: grp.parentPath,
      provider: preferredProvider,
      model: isAgy ? 'gemini-4-neon' : '',
      effort: isAgy ? 'high' : '',
      retryModel: isAgy ? 'gemini-4-neon-xhigh' : '',
      useWorktree: false,
      triggers: spokeIds,
      canRequest: spokeIds,
      requireApproval: false,
      maxHops: 6,
    },
    ...spokeMeta.map((s): LayerConfig => {
      const isPlanner = s.role === 'backend' || s.role === 'ui-lib';
      const hook =
        s.role === 'ui-lib'
          ? 'npm run build:lib'
          : s.role === 'frontend'
            ? 'npm run build'
            : s.entry.techStack.includes('Go')
              ? 'go test ./...'
              : '';
      return {
        id: s.id,
        name: s.entry.name,
        role: s.role,
        access: 'worktree-write',
        path: s.entry.path,
        provider: preferredProvider,
        model: isAgy ? (isPlanner ? 'gemini-4-neon' : 'gemini-4-hydrogen') : '',
        effort: isAgy ? 'high' : '',
        retryModel: isAgy ? (isPlanner ? 'gemini-4-neon-xhigh' : 'gemini-4-neon') : '',
        postHook: hook,
        contractFile: s.role === 'ui-lib' ? 'README.md' : 'CONTRACTS.md',
        useWorktree: true,
        triggers: [],
        canRequest: s.role === 'frontend' && uiIds.length > 0 ? [...uiIds, 'steuerer'] : ['steuerer'],
        requireApproval: s.role === 'ui-lib',
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      };
    }),
  ];
}

export function selfDevVersionBadge(sd: SelfDevStatus): string {
  const parts: string[] = [];
  if (sd.gitBranch?.trim()) {
    parts.push(sd.gitBranch.trim());
  }
  const rawVer = (sd.currentVersion ?? '').trim();
  if (rawVer) {
    parts.push(rawVer.startsWith('v') || rawVer === 'dev' ? rawVer : `v${rawVer}`);
  }
  return parts.length > 0 ? parts.join(' · ') : 'zenit-ops';
}

export function isSelfDevStackRunning(sd: SelfDevStatus): boolean {
  return Boolean(sd.devStack?.backendRunning && sd.devStack?.frontendRunning);
}

export function selfDevStackBadgeStatus(sd: SelfDevStatus): ZBadgeStatus {
  if (sd.devStack.backendHealthy && sd.devStack.frontendHealthy) return 'success';
  if (sd.devStack.backendRunning || sd.devStack.frontendRunning) return 'warning';
  return 'neutral';
}

export function selfDevStackBadgeLabel(sd: SelfDevStatus): string {
  if (sd.devStack.backendHealthy && sd.devStack.frontendHealthy) return 'bereit';
  if (sd.devStack.backendRunning || sd.devStack.frontendRunning) return 'startet';
  return 'inaktiv';
}

export function doctorIssueCount(doc: DoctorReport | null): number {
  if (!doc) return 0;
  return (doc.summary?.fail ?? 0) + (doc.summary?.warn ?? 0);
}

export function doctorPillStatus(doc: DoctorReport | null): ZBadgeStatus {
  if (!doc) return 'neutral';
  if ((doc.summary?.fail ?? 0) > 0) return 'danger';
  if (!doc.ok || (doc.summary?.warn ?? 0) > 0) return 'warning';
  return 'success';
}

export function doctorPillLabel(doc: DoctorReport | null): string {
  if (!doc) return 'System';
  const issues = doctorIssueCount(doc);
  if (doc.ok && issues === 0) return 'System OK';
  return `${issues} ${issues === 1 ? 'System-Hinweis' : 'System-Hinweise'}`;
}

export function qualityDisclosureSummary(qr: QualityReport | null): string {
  if (!qr) return 'Tests & Builds je Repository auf Knopfdruck ausführen';
  const statusLabel = qr.passed ? 'Bestanden' : 'Fehlgeschlagen';
  return `${statusLabel} · ${qr.passedChecks}/${qr.totalChecks} Checks (${formatDurationSec(qr.durationSec)})`;
}

export function diagnosticsBadgeStatus(
  qr: QualityReport | null,
  doc: DoctorReport | null,
): ZBadgeStatus {
  if (qr) {
    return qr.passed ? 'success' : 'danger';
  }
  if (doc) {
    return doctorPillStatus(doc);
  }
  return 'neutral';
}

export function diagnosticsHeaderSummary(
  qr: QualityReport | null,
  doc: DoctorReport | null,
): string {
  const docIssues = doctorIssueCount(doc);
  if (qr) {
    const hintSuffix = docIssues > 0 ? ` · ${docIssues} Hinweise` : '';
    return `Diagnose: ${qr.passedChecks}/${qr.totalChecks} OK${hintSuffix}`;
  }
  if (doc) {
    const total = (doc.summary?.pass ?? 0) + (doc.summary?.warn ?? 0) + (doc.summary?.fail ?? 0);
    return `Diagnose: ${doc.summary?.pass ?? 0}/${total} OK · ${docIssues} Hinweise`;
  }
  return 'Diagnose: Bereit';
}

export function diagnosticsCollapsedSummary(qr: QualityReport | null): string {
  if (qr) {
    return `${qualityDisclosureSummary(qr)} · Team-Blueprint & CLI-Werkzeuge`;
  }
  return 'Qualitäts-Checks, Team-Blueprint (Export/Import) & CLI-Werkzeuge eingeklappt.';
}

export function formatHeaderSubtitle(
  ws: Workspace | null,
  audit: WorkspaceAuditReport | null,
): string {
  if (!ws) {
    return 'Dein ruhiger Startpunkt für Spezialisten-Audits, Live Agent Brief, Pipelines & Kontext-Hygiene.';
  }
  const repoCount = audit?.totalRepos ?? Math.max(1, ws.layers?.length ?? 0);
  const repoLabel = repoCount === 1 ? '1 Repository' : `${repoCount} Repositories`;
  const groupLabel = ws.group?.trim() || 'Standard';
  return `${ws.name} · ${groupLabel} · ${repoLabel}`;
}

export function formatAgentBriefSummary(
  brief: AgentBriefReport | null,
  loading: boolean,
): string {
  if (!brief) {
    if (loading) return 'Live Agent Brief wird geladen…';
    return 'Noch kein Code-Graph-Brief — zum Anzeigen oder Bauen aufklappen.';
  }
  return `${formatNumber(brief.totalFiles)} Dateien · ${formatNumber(brief.totalNodes)} Knoten · ${brief.cycleCount} Zyklen · API-Coverage ${brief.contractCoverage}\u00a0%`;
}

export function formatReadinessSub(
  audit: WorkspaceAuditReport | null,
  loading: boolean,
): string {
  if (!audit) {
    return loading ? 'Prüfe Repositories…' : 'Noch nicht geprüft';
  }
  return `Note ${audit.grade} · ${audit.readyRepos}/${audit.totalRepos} Repos optimal`;
}

export function formatPressureSub(
  pressure: ContextPressure | null,
  loading: boolean,
): string {
  if (!pressure) {
    return loading ? 'Prüfe Kontext-Druck…' : 'Keine aktive Session';
  }
  const levelLabel = pressureLevelLabel(pressure.level);
  return pressure.recommendHandoff
    ? `${levelLabel} · Handoff empfohlen`
    : `${levelLabel} · ${formatNumber(pressure.estimatedTokens)} / ${formatNumber(pressure.contextWindow)} Tok`;
}

export function formatTasksSub(tasks: readonly ProjectTask[]): string {
  const total = tasks.length;
  if (total === 0) return 'Keine Aufgaben im Kanban-Board';
  const open = tasks.filter((t) => t.status !== 'done').length;
  const active = tasks.filter((t) => t.status === 'in_progress').length;
  if (open === 0) return `Alle ${total} Aufgaben erledigt`;
  return active > 0 ? `${active} in Arbeit · ${total} gesamt` : `${total} Aufgaben gesamt`;
}

export function formatReadinessAlertTitle(audit: WorkspaceAuditReport): string {
  const remaining = audit.totalRepos - audit.readyRepos;
  const repoWord = remaining === 1 ? 'Repo' : 'Repos';
  return `AI-Readiness bei ${audit.averageScore}\u00a0% (Note ${audit.grade}) — Potenzial in ${remaining} ${repoWord}`;
}

export function slugifyFilename(name: string): string {
  const slug = (name || '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'workspace';
}

export function blueprintDownloadFilename(workspaceName: string | undefined): string {
  return `${slugifyFilename(workspaceName || 'workspace')}-blueprint.json`;
}

export function parseBlueprintBundleJson(
  raw: string,
): { bundle: WorkspaceBundle } | { error: string } {
  const trimmed = raw.trim();
  if (!trimmed) {
    return { error: 'Bitte lade eine Blueprint-JSON-Datei oder füge JSON ein.' };
  }
  try {
    const parsed = JSON.parse(trimmed) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { error: 'JSON konnte nicht geparst werden: Ungültiges JSON-Objekt.' };
    }
    return { bundle: parsed as WorkspaceBundle };
  } catch (err: unknown) {
    const detail = err instanceof Error && err.message ? err.message : 'Ungültiges JSON-Format im Team-Blueprint.';
    return { error: `JSON konnte nicht geparst werden: ${detail}` };
  }
}

export function readinessBadgeStatus(score: number): ZBadgeStatus {
  if (score >= 80) return 'success';
  if (score >= 60) return 'info';
  if (score >= 40) return 'warning';
  return 'danger';
}

export function readinessAlertStatus(score: number): ZAlertStatus {
  return score < 60 ? 'warning' : 'info';
}

export function pressureBadgeStatus(level: ContextPressure['level']): ZBadgeStatus {
  if (level === 'healthy') return 'success';
  if (level === 'warning') return 'warning';
  return 'danger';
}

export function pressureAlertStatus(level: ContextPressure['level']): ZAlertStatus {
  return level === 'critical' ? 'danger' : 'warning';
}

export function pressureLevelLabel(level: ContextPressure['level']): string {
  if (level === 'healthy') return 'Gesund';
  if (level === 'warning') return 'Erhöht';
  return 'Kritisch';
}

export function formatNumber(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '0';
  return numberFmt.format(Math.round(value));
}

export function formatPercent(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '0';
  return decimalFmt.format(value);
}

export function formatCurrencyUsd(value: number | undefined | null): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '0,00';
  return currencyFmt.format(value);
}

export function formatHours(hours: number): string {
  if (hours < 1) {
    const mins = Math.max(1, Math.round(hours * 60));
    return `${mins}\u00a0Min.`;
  }
  return `${decimalFmt.format(hours)}\u00a0Std.`;
}

export function formatDurationSec(seconds: number | undefined | null): string {
  if (seconds === undefined || seconds === null || !Number.isFinite(seconds) || seconds < 0) {
    return '0\u00a0s';
  }
  if (seconds < 60) {
    return `${decimalFmt.format(seconds)}\u00a0s`;
  }
  const mins = Math.floor(seconds / 60);
  const rem = Math.round(seconds % 60);
  return rem > 0 ? `${mins}\u00a0m\u00a0${rem}\u00a0s` : `${mins}\u00a0m`;
}

export function formatTimestamp(ts: string | undefined | null): string {
  if (!ts) return '—';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString('de-DE', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

export function clampPercent(value: number): number {
  return Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
}
